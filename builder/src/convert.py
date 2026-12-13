"""Safetensors to GGUF: download a Hugging Face repo (or take a folder in the models folder) and have argos-convert
(docker/convert) turn it into GGUF files: a model in the quants you pick, or a LoRA.

Argos does the downloading (the same resumable downloads as Models -> Download, into the models folder's hidden
``.convert/`` folder, which no scan lists), then hands argos-convert paths relative to the models folder. Both
containers mount the same models folder. Argos never runs the converter scripts itself: they need torch and
transformers, several GB that the Argos image does not carry.
"""
from __future__ import annotations

import json
import logging
import os
import re
import threading
import time
import urllib.error
import urllib.request
from typing import Callable, Optional

from .db import new_id
from .downloader import REPO_ID, DownloadError

log = logging.getLogger("argos.convert")
JOBS_KEY = "convert_jobs"
DOWNLOAD_ROOT = ".convert"
MODEL_QUANTS = ("Q2_K", "Q3_K_M", "Q4_0", "Q4_K_S", "Q4_K_M", "Q5_K_S", "Q5_K_M", "Q6_K", "Q8_0", "IQ4_XS", "IQ4_NL", "F16", "BF16")
LORA_QUANTS = ("F16", "BF16", "Q8_0")
# files a conversion needs from a model repo: weights, configs and the tokenizer, top level only
MODEL_FILE = re.compile(r"(?i)^(.+\.safetensors|.+\.json|tokenizer\.model|.+\.tiktoken|vocab\.txt|merges\.txt|.+\.jinja)$")
LORA_FILES = ("adapter_config.json", "adapter_model.safetensors")
BASE_FILES = ("config.json", "tokenizer.json", "tokenizer_config.json", "tokenizer.model", "special_tokens_map.json",
              "generation_config.json")
NAME_OK = re.compile(r"[^\w.+-]+")
POLL_S = 2.0


class ConvertError(Exception):
    pass


def clean_name(text: str) -> str:
    """A file name from a repo name: no -safetensors / -hf suffix, only letters, digits and . _ + -."""
    name = re.sub(r"(?i)[-_](safetensors|hf|pt|pytorch)$", "", text.split("/")[-1])
    return NAME_OK.sub("-", name).strip("-.") or "model"


def kind_of_files(names: list[str]) -> str:
    top = {n for n in names if "/" not in n}
    if "adapter_config.json" in top and any(n.endswith(".safetensors") for n in top):
        return "lora"
    if "config.json" in top and any(n.endswith(".safetensors") for n in top):
        return "model"
    return ""


class Conversions:
    def __init__(self, store, settings, downloads, on_event: Callable[..., None]):
        self.store, self.settings, self.downloads, self.on_event = store, settings, downloads, on_event
        self._lock = threading.Lock()
        self._jobs: dict[str, dict] = {}
        for j in (store.get_settings().get(JOBS_KEY) or [])[:30]:
            if isinstance(j, dict) and j.get("id"):
                if j.get("status") in ("downloading", "queued", "converting", "sending"):
                    j.update(status="interrupted", step="", error="Argos restarted while this ran: start it again")
                self._jobs[j["id"]] = j

    # ----- argos-convert ------------------------------------------------------------------------------------
    def _conf(self) -> tuple[str, str]:
        c = self.settings.get("convert")
        return (c.get("url") or "").rstrip("/"), c.get("token") or ""

    def _call(self, method: str, path: str, data: Optional[dict] = None, timeout: float = 15):
        url, token = self._conf()
        if not url:
            raise ConvertError("no converter set: add argos-convert's address under Models -> Convert (docker/convert)")
        req = urllib.request.Request(url + path, method=method, data=json.dumps(data).encode() if data is not None else None,
                                     headers={"Content-Type": "application/json", "User-Agent": "Argos",
                                              **({"Authorization": f"Bearer {token}"} if token else {})})
        try:
            with urllib.request.urlopen(req, timeout=timeout) as r:  # noqa: S310 - the converter's own address
                return json.loads(r.read().decode("utf-8") or "{}")
        except urllib.error.HTTPError as exc:
            try:
                msg = json.loads(exc.read().decode("utf-8")).get("error") or ""
            except Exception:  # noqa: BLE001
                msg = ""
            raise ConvertError(f"argos-convert: {msg or f'HTTP {exc.code}'}") from exc
        except (urllib.error.URLError, OSError, ValueError) as exc:
            raise ConvertError(f"argos-convert is not answering at {url}: {getattr(exc, 'reason', exc)}") from exc

    def _need_converter(self) -> None:
        if not self._conf()[0]:
            raise ConvertError("no converter set: add argos-convert's address under Models -> Convert (docker/convert)")

    def health(self) -> dict:
        url, _ = self._conf()
        if not url:
            return {"configured": False, "ok": False}
        try:
            return {"configured": True, **self._call("GET", "/health", timeout=5)}
        except ConvertError as exc:
            return {"configured": True, "ok": False, "error": str(exc)}

    # ----- what a repo needs --------------------------------------------------------------------------------
    def plan(self, repo: str) -> dict:
        """What converting a repo means: its kind, the files to download, their size, a LoRA's base model."""
        client = self.downloads.client()
        info = client.repo(repo)
        every = info.get("all") or []
        names = [f["name"] for f in every]
        kind = kind_of_files(names)
        if not kind:
            if info.get("files"):
                raise ConvertError("this repo already has GGUF files: download one from Models -> Download")
            raise ConvertError("no safetensors model or LoRA at the top of this repo (needs config.json or "
                               "adapter_config.json beside the .safetensors files)")
        if kind == "lora":
            files = [f for f in every if f["name"] in LORA_FILES]
        else:
            files = [f for f in every if "/" not in f["name"] and MODEL_FILE.match(f["name"])]
        out = {"repo": info["id"], "kind": kind, "files": files, "size": sum(int(f.get("size") or 0) for f in files),
               "name": clean_name(info["id"]), "gguf_too": bool(info.get("files")), "base": "", "base_files": []}
        if kind == "lora":
            try:
                cfg = client.raw_json(info["id"], "adapter_config.json")
            except DownloadError as exc:
                raise ConvertError(f"could not read adapter_config.json: {exc}") from exc
            base = str((cfg or {}).get("base_model_name_or_path") or "")
            out["base"] = base if REPO_ID.match(base) else ""
            out["lora_rank"] = (cfg or {}).get("r")
            if out["base"]:
                try:
                    binfo = client.repo(out["base"])
                    out["base_files"] = [f for f in binfo.get("all") or [] if f["name"] in BASE_FILES]
                except DownloadError as exc:
                    out["base_error"] = f"{out['base']}: {exc}"
        try:
            out["about"] = client.card_summary(info["id"])
        except DownloadError:
            out["about"] = ""
        return out

    # ----- jobs ---------------------------------------------------------------------------------------------
    def _save(self) -> None:
        with self._lock:
            rows = sorted(self._jobs.values(), key=lambda j: j["created_at"], reverse=True)[:30]
            self._jobs = {j["id"]: j for j in rows}
            snapshot = [dict(j) for j in rows]
        try:
            self.store.set_setting(JOBS_KEY, snapshot)
        except Exception:  # noqa: BLE001 - the list is a convenience; the job carries on
            log.exception("could not save the conversion list")

    def _set(self, job: dict, **kw) -> None:
        with self._lock:
            job.update(kw)
        self._save()

    def list(self) -> list[dict]:
        with self._lock:
            return sorted((dict(j) for j in self._jobs.values()), key=lambda j: j["created_at"], reverse=True)

    def _quants(self, kind: str, quants) -> list[str]:
        allowed = LORA_QUANTS if kind == "lora" else MODEL_QUANTS
        q = [str(x).upper() for x in (quants or [])] or (["Q8_0"] if kind == "lora" else
                                                         [x.strip().upper() for x in (self.settings.get("convert").get("quants") or "Q4_K_M").split(",") if x.strip()])
        bad = [x for x in q if x not in allowed]
        if bad:
            raise ConvertError(f"pick from {', '.join(allowed)}")
        if kind == "lora" and len(q) != 1:
            raise ConvertError("a LoRA takes one type: F16, BF16 or Q8_0")
        return list(dict.fromkeys(q))

    def _new(self, kind: str, name: str, quants: list[str], **kw) -> dict:
        name = clean_name(name)
        out_dir = os.path.join("loras", name) if kind == "lora" else f"{name}-GGUF"
        job = {"id": new_id("cv"), "kind": kind, "name": name, "quants": quants, "out_dir": out_dir,
               "status": "downloading", "step": "", "error": "", "outputs": [], "log": [], "created_at": time.time(),
               "remote_id": "", "downloads": [], "repo": "", "source": "", "base": "", "about": "", **kw}
        with self._lock:
            self._jobs[job["id"]] = job
        self._save()
        return job

    def start_repo(self, repo: str, quants=None, name: str = "", delete_sources: Optional[bool] = None) -> dict:
        self._need_converter()
        p = self.plan(repo)
        if p["kind"] == "lora" and p["base"] and not p["base_files"]:
            raise ConvertError(p.get("base_error") or f"no config files in the base model {p['base']}")
        quants = self._quants(p["kind"], quants)
        keep = self.settings.get("convert").get("delete_sources") if delete_sources is None else delete_sources
        src = os.path.join(DOWNLOAD_ROOT, clean_name(p["repo"]))
        dls = [self.downloads.start(p["repo"], p["files"], subdir=src)["id"]]
        base_rel = ""
        if p["kind"] == "lora" and p["base_files"]:
            base_rel = os.path.join(DOWNLOAD_ROOT, "_base", clean_name(p["base"]))
            dls.append(self.downloads.start(p["base"], p["base_files"], subdir=base_rel)["id"])
        job = self._new(p["kind"], name or p["name"], quants, repo=p["repo"], source=src, base=base_rel,
                        downloads=dls, about=p.get("about") or "", delete_source=bool(keep))
        self.on_event("convert", f"converting {p['repo']} to GGUF ({', '.join(quants)})", data={"id": job["id"]})
        threading.Thread(target=self._run, args=(job,), daemon=True, name="convert-job").start()
        return dict(job)

    def start_folder(self, rel: str, quants=None, name: str = "", base_repo: str = "") -> dict:
        self._need_converter()
        root = self.settings.get("paths")["models_dir"]
        real = os.path.realpath(os.path.join(root, rel))
        if not (real + os.sep).startswith(os.path.realpath(root) + os.sep) or not os.path.isdir(real):
            raise ConvertError("no such folder in the models folder")
        kind = kind_of_files(os.listdir(real))
        if not kind:
            raise ConvertError("that folder has no safetensors model (config.json) or LoRA (adapter_config.json)")
        quants = self._quants(kind, quants)
        dls, base_rel = [], ""
        if kind == "lora":
            try:
                with open(os.path.join(real, "adapter_config.json"), encoding="utf-8") as f:
                    base = base_repo or str(json.load(f).get("base_model_name_or_path") or "")
            except (OSError, ValueError):
                base = base_repo
            local = os.path.realpath(os.path.join(root, base)) if base and not os.path.isabs(base) else ""
            if local and os.path.isfile(os.path.join(local, "config.json")) and local.startswith(os.path.realpath(root) + os.sep):
                base_rel = os.path.relpath(local, root)
            elif REPO_ID.match(base):
                binfo = self.downloads.client().repo(base)
                files = [f for f in binfo.get("all") or [] if f["name"] in BASE_FILES]
                if files:
                    base_rel = os.path.join(DOWNLOAD_ROOT, "_base", clean_name(base))
                    dls.append(self.downloads.start(base, files, subdir=base_rel)["id"])
        job = self._new(kind, name or os.path.basename(real), quants, source=os.path.relpath(real, root), base=base_rel,
                        downloads=dls, delete_source=False, status="downloading" if dls else "sending")
        threading.Thread(target=self._run, args=(job,), daemon=True, name="convert-job").start()
        return dict(job)

    def cancel(self, job_id: str) -> bool:
        job = self._jobs.get(job_id)
        if not job or job["status"] not in ("downloading", "sending", "converting"):
            return False
        self._set(job, cancel=True)
        for d in job.get("downloads") or []:
            self.downloads.cancel(d)
        if job.get("remote_id"):
            try:
                self._call("POST", f"/jobs/{job['remote_id']}/cancel", {})
            except ConvertError:
                pass
        return True

    def _wait_downloads(self, job: dict) -> None:
        while job.get("downloads"):
            if job.get("cancel"):
                raise ConvertError("cancelled")
            rows = {d["id"]: d for d in self.downloads.list()}
            mine = [rows.get(i) for i in job["downloads"]]
            if any(d is None for d in mine):
                raise ConvertError("a download went missing")
            bad = next((d for d in mine if d["status"] not in ("queued", "running", "done")), None)
            if bad:
                raise ConvertError(f"download {bad['status']}: {bad.get('error') or bad['repo']}")
            done, total = sum(d["bytes_done"] for d in mine), sum(d["bytes_total"] for d in mine)
            self._set(job, step=f"downloading {done * 100 // max(1, total)}%")
            if all(d["status"] == "done" for d in mine):
                return
            time.sleep(1.0)

    def _run(self, job: dict) -> None:
        try:
            self._wait_downloads(job)
            self._set(job, status="sending", step="handing it to argos-convert")
            r = self._call("POST", "/jobs", {"kind": job["kind"], "source": job["source"], "name": job["name"],
                                             "quants": job["quants"], "out_dir": job["out_dir"], "base": job["base"] or None,
                                             "delete_source": job.get("delete_source", False)})
            self._set(job, status="converting", remote_id=r["id"], step="queued in argos-convert")
            misses = 0
            while True:
                time.sleep(POLL_S)
                try:
                    rj = self._call("GET", f"/jobs/{r['id']}")
                    misses = 0
                except ConvertError:
                    misses += 1
                    if misses > 30:
                        raise
                    continue
                self._set(job, step=rj.get("step") or rj.get("status"), log=(rj.get("log") or [])[-40:])
                if rj["status"] in ("done", "failed", "cancelled"):
                    break
            if rj["status"] != "done":
                raise ConvertError(rj.get("error") or rj["status"])
            from .library import LORA_INFO_KEY, forget_scans
            forget_scans()
            if job["kind"] == "lora" and (job.get("repo") or job.get("about")):
                info = self.store.get_settings().get(LORA_INFO_KEY) or {}
                for rel in rj.get("outputs") or []:
                    info[rel] = {k: v for k, v in {"repo": job.get("repo"), "about": job.get("about"),
                                                    "about_at": time.time() if job.get("about") else None}.items() if v}
                self.store.set_setting(LORA_INFO_KEY, info)
            self._set(job, status="done", step="", outputs=rj.get("outputs") or [], finished_at=time.time())
            self.on_event("convert", f"converted {job['repo'] or job['source']}: {', '.join(job['outputs'])}", data={"id": job["id"]})
        except (ConvertError, DownloadError) as exc:
            status = "cancelled" if job.get("cancel") else "failed"
            self._set(job, status=status, step="", error=str(exc), finished_at=time.time())
            self.on_event("convert", f"conversion {status}: {job['repo'] or job['source']}: {exc}", level="warn", data={"id": job["id"]})
        except Exception as exc:  # noqa: BLE001
            log.exception("conversion failed")
            self._set(job, status="failed", step="", error=f"{type(exc).__name__}: {exc}", finished_at=time.time())


def folders(models_dir: str, limit: int = 200) -> list[dict]:
    """Folders in the models folder with a safetensors model or LoRA, for Convert -> From a folder here."""
    out = []
    if not os.path.isdir(models_dir):
        return out
    for root, dirs, files in os.walk(models_dir, followlinks=True):
        dirs[:] = sorted(d for d in dirs if not d.startswith("."))
        kind = kind_of_files(files)
        if kind:
            size = sum(os.path.getsize(os.path.join(root, f)) for f in files if os.path.isfile(os.path.join(root, f)))
            out.append({"rel": os.path.relpath(root, models_dir), "kind": kind, "size": size, "name": clean_name(os.path.basename(root))})
            if len(out) >= limit:
                break
    return out
