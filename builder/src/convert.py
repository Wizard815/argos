"""Safetensors to GGUF: download a Hugging Face repo (or take a folder in the models folder) and turn it into GGUF
files: a model in the quants you pick, or a LoRA.

Argos does the downloading (the same resumable downloads as Models -> Download, into the models folder's hidden
``.convert/`` folder, which no scan lists), then runs the conversion itself (src/convert_service.py) with the
converter add-on: Models -> Convert -> Install puts a Python with torch, llama.cpp's convert scripts and
llama-quantize in runners/convert. The Argos image itself stays small.

A failed job says why in plain words (``explain``) and, when Argos knows a fix, offers Fix and retry.
"""
from __future__ import annotations

import json
import logging
import os
import re
import shutil
import threading
import time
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


def source_dir(repo: str) -> str:
    """The download folder of a repo, its owner included: two people's "my-lora" are two folders."""
    return NAME_OK.sub("-", repo.replace("/", "--")).strip("-.") or "model"


def kind_of_files(names: list[str]) -> str:
    top = {n for n in names if "/" not in n}
    if "adapter_config.json" in top and any(n.endswith(".safetensors") for n in top):
        return "lora"
    if "config.json" in top and any(n.endswith(".safetensors") for n in top):
        return "model"
    return ""


BAD_TOKEN = re.compile(r"invalid value for special token type (\w+): (-\d+)")
FAILS = (  # (pattern in the error or log, plain reason, fix Argos can make or "")
    (BAD_TOKEN, "The repo's own config gives the {0} token the id {1}, which is not a real token. Many test and "
                "old repos do this. Argos can drop the bad id from the downloaded config.json and generation_config.json "
                "and try again.", "bad_token_ids"),
    (re.compile(r"(?i)not enough free disk"), "The disk is full. Free some space in the models folder, then Retry.", ""),
    (re.compile(r"(?i)(Model|architecture) \S+ is not supported|NotImplementedError: Architecture"),
     "This llama.cpp does not know this kind of model yet, so it cannot be turned into GGUF. Look for a GGUF "
     "someone else made, or wait for a newer llama.cpp.", ""),
    (re.compile(r"(?i)exit -9|exit 137|Killed|MemoryError"),
     "The converter ran out of memory (RAM). Close other big jobs or models, then Retry.", ""),
    (re.compile(r"(?i)download (failed|error|cancelled)|a download went missing"),
     "The download from Hugging Face stopped. Retry picks up where it stopped.", ""),
    (re.compile(r"(?i)restarted while this ran"), "Argos restarted in the middle. Retry starts it again.", ""),
    (re.compile(r"(?i)base model|--base|base_model"),
     "The LoRA's base model could not be read. Check that the base repo exists and that your Hugging Face token can "
     "see it, then Retry.", ""),
)


def explain(error: str, log_lines) -> dict:
    """A failed job in plain words, and the fix Argos can make (``fix``: "" when only a retry or you can help)."""
    # "$ ..." lines are the commands Argos ran: their own "--base" is not an error about the base model
    text = (error or "") + "\n" + "\n".join(ln for ln in log_lines or [] if not ln.startswith("$ "))
    for pat, why, fix in FAILS:
        m = pat.search(text)
        if m:
            return {"why": why.format(*m.groups()) if m.groups() else why, "fix": fix}
    return {"why": "The converter stopped with an error it does not explain well. The last lines of the log say "
                   "the most. Retry once; if it fails the same way, the repo itself is likely broken.", "fix": ""}


def fix_bad_token_ids(folder: str) -> list[str]:
    """Drop negative *_token_id values from a model folder's config files (a copy is kept as <name>.orig)."""
    changed = []
    for name in ("config.json", "generation_config.json", "tokenizer_config.json"):
        path = os.path.join(folder, name)
        try:
            with open(path, encoding="utf-8") as f:
                data = json.load(f)
        except (OSError, ValueError):
            continue
        if not isinstance(data, dict):
            continue
        bad = [k for k, v in data.items() if k.endswith("_token_id") and isinstance(v, int) and v < 0]
        if not bad:
            continue
        if not os.path.exists(path + ".orig"):
            shutil.copy2(path, path + ".orig")
        for k in bad:
            data.pop(k)
        with open(path + ".tmp", "w", encoding="utf-8") as f:
            json.dump(data, f, indent=2)
        os.replace(path + ".tmp", path)
        changed.append(f"{name}: {', '.join(bad)}")
    return changed


class Conversions:
    def __init__(self, store, settings, downloads, on_event: Callable[..., None], parts: Callable[[], dict]):
        """``parts``: the converter add-on's files (runners.convert_parts), or {"installed": False}."""
        self.store, self.settings, self.downloads, self.on_event, self.parts = store, settings, downloads, on_event, parts
        self._worker, self._worker_key = None, None
        self._lock = threading.RLock()
        self._jobs: dict[str, dict] = {}
        for j in (store.get_settings().get(JOBS_KEY) or [])[:30]:
            if isinstance(j, dict) and j.get("id"):
                if j.get("status") in ("downloading", "queued", "converting", "sending"):
                    j.update(status="interrupted", step="", error="Argos restarted while this ran: start it again")
                self._jobs[j["id"]] = j

    # ----- the converter add-on ---------------------------------------------------------------------------
    def _parts(self) -> dict:
        try:
            return self.parts() or {}
        except Exception as exc:  # noqa: BLE001 - shown on the tab
            return {"installed": False, "detail": str(exc)}

    def worker(self):
        """The in-process converter, made once the add-on is installed (and again when its files move)."""
        p = self._parts()
        if not p.get("installed"):
            raise ConvertError("the converter is not installed: Models -> Convert -> Install")
        models = self.settings.get("paths")["models_dir"]
        key = (os.path.realpath(models), p["llama_dir"], p["quantize"], p["program"])
        with self._lock:
            if self._worker is None or self._worker_key != key:
                from .convert_service import Worker
                self._worker = Worker(models, p["llama_dir"], p["quantize"], p["program"], ref=p.get("ref", ""))
                self._worker_key = key
            return self._worker

    def _need_converter(self) -> None:
        self.worker()

    def health(self) -> dict:
        p = self._parts()
        if not p.get("installed"):
            return {"installed": False, "ok": False, "detail": p.get("detail", "")}
        try:
            return {"installed": True, "detail": p.get("detail", ""), **self.worker().health()}
        except ConvertError as exc:
            return {"installed": True, "ok": False, "error": str(exc)}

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
               "remote_id": "", "downloads": [], "fixed": [], "repo": "", "source": "", "base": "", "about": "", **kw}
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
        src = os.path.join(DOWNLOAD_ROOT, source_dir(p["repo"]))
        dls = [self.downloads.start(p["repo"], p["files"], subdir=src)["id"]]
        base_rel = ""
        if p["kind"] == "lora" and p["base_files"]:
            base_rel = os.path.join(DOWNLOAD_ROOT, "_base", source_dir(p["base"]))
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
                    base_rel = os.path.join(DOWNLOAD_ROOT, "_base", source_dir(base))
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
        if job.get("remote_id") and self._worker is not None:
            self._worker.cancel(job["remote_id"])
        return True

    def _abs(self, rel: str) -> str:
        root = os.path.realpath(self.settings.get("paths")["models_dir"])
        real = os.path.realpath(os.path.join(root, rel or ""))
        if not rel or not real.startswith(root + os.sep):
            raise ConvertError("that folder is outside the models folder")
        return real

    def retry(self, job_id: str, fix: bool = False) -> dict:
        """Start a failed (or cancelled) job again. Files already downloaded are reused; with ``fix``, Argos first
        makes the fix ``explain`` offered."""
        old = self._jobs.get(job_id)
        if not old or old["status"] not in ("failed", "cancelled", "interrupted"):
            raise ConvertError("only a failed, cancelled or interrupted job can be retried")
        self._need_converter()
        src = self._abs(old["source"])
        have = os.path.isdir(src) and bool(kind_of_files(os.listdir(src)))
        if not have and old.get("repo"):
            if fix:
                raise ConvertError("the downloaded files are gone: Retry downloads them again first")
            job = self.start_repo(old["repo"], old["quants"], old["name"], old.get("delete_source"))
        elif not have:
            raise ConvertError(f"{old['source']} is gone")
        else:
            notes = []
            if fix:
                what = (old.get("help") or explain(old.get("error", ""), old.get("log") or [])).get("fix")
                if what != "bad_token_ids":
                    raise ConvertError("Argos knows no fix for this one: Retry, or read the log")
                notes = fix_bad_token_ids(src)
                if not notes:
                    raise ConvertError("found no bad token ids to fix in config.json")
            dls = []
            if old["kind"] == "lora" and old.get("base") and not os.path.isdir(self._abs(old["base"])):
                raise ConvertError("the LoRA's base model files are gone: clear this job and start it again")
            job = self._new(old["kind"], old["name"], old["quants"], repo=old.get("repo", ""), source=old["source"],
                            base=old.get("base", ""), downloads=dls, about=old.get("about", ""),
                            delete_source=old.get("delete_source", False), status="sending", retry_of=job_id,
                            fixed=notes)
            threading.Thread(target=self._run, args=(job,), daemon=True, name="convert-job").start()
        with self._lock:
            self._jobs.pop(job_id, None)
        self._save()
        return dict(job)

    def clear(self, job_id: str) -> dict:
        """Forget a finished job; for a failed one, also delete what it downloaded (only under .convert/)."""
        job = self._jobs.get(job_id)
        if not job:
            raise ConvertError("no such job")
        if job["status"] in ("downloading", "sending", "converting"):
            raise ConvertError("cancel it first")
        removed = []
        if job["status"] != "done":
            for rel in (job.get("source"), job.get("base")):
                if rel and (rel + os.sep).startswith(DOWNLOAD_ROOT + os.sep):
                    path = self._abs(rel)
                    if os.path.isdir(path) and not self._used_by_other(job_id, rel):
                        shutil.rmtree(path, ignore_errors=True)
                        removed.append(rel)
        with self._lock:
            self._jobs.pop(job_id, None)
        self._save()
        return {"removed": removed}

    def _used_by_other(self, job_id: str, rel: str) -> bool:
        return any(j["id"] != job_id and rel in (j.get("source"), j.get("base")) and j["status"] != "done"
                   for j in self._jobs.values())

    def delete_folder(self, rel: str) -> dict:
        """Delete a safetensors folder once it has been converted (its GGUF files are still there)."""
        path = self._abs(rel)
        done = converted_from(self.list()).get(os.path.normpath(rel))
        root = os.path.realpath(self.settings.get("paths")["models_dir"])
        if not done or not all(os.path.isfile(os.path.join(root, o)) for o in done):
            raise ConvertError("only a folder Argos has converted (and whose GGUF files are still there) can be deleted here")
        if not os.path.isdir(path) or not kind_of_files(os.listdir(path)):
            raise ConvertError("that is not a safetensors folder")
        size = sum(os.path.getsize(os.path.join(d, f)) for d, _, fs in os.walk(path) for f in fs)
        shutil.rmtree(path)
        from .library import forget_scans
        forget_scans()
        return {"removed": rel, "freed": size}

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
            self._set(job, status="sending", step="starting the converter")
            w = self.worker()
            try:
                r = w.submit({"kind": job["kind"], "source": job["source"], "name": job["name"], "quants": job["quants"],
                              "out_dir": job["out_dir"], "base": job["base"] or None,
                              "delete_source": job.get("delete_source", False)})
            except Exception as exc:  # convert_service.Refused: a plain reason
                raise ConvertError(str(exc)) from exc
            self._set(job, status="converting", remote_id=r["id"], step="waiting for the converter")
            while True:
                time.sleep(POLL_S)
                rj = w.get(r["id"]) or {"status": "failed", "error": "the converter lost this job"}
                self._set(job, step=rj.get("step") or rj.get("status"), log=(rj.get("log") or job.get("log") or [])[-40:])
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
            if job.get("delete_source") and (job.get("base") or "").startswith(DOWNLOAD_ROOT + os.sep) and not self._used_by_other(job["id"], job["base"]):
                shutil.rmtree(self._abs(job["base"]), ignore_errors=True)
            self.on_event("convert", f"converted {job['repo'] or job['source']}: {', '.join(job['outputs'])}", data={"id": job["id"]})
        except (ConvertError, DownloadError) as exc:
            status = "cancelled" if job.get("cancel") else "failed"
            self._set(job, status=status, step="", error=str(exc), finished_at=time.time(),
                      help=explain(str(exc), job.get("log") or []) if status == "failed" else None)
            self.on_event("convert", f"conversion {status}: {job['repo'] or job['source']}: {exc}", level="warn", data={"id": job["id"]})
        except Exception as exc:  # noqa: BLE001
            log.exception("conversion failed")
            msg = f"{type(exc).__name__}: {exc}"
            self._set(job, status="failed", step="", error=msg, finished_at=time.time(), help=explain(msg, job.get("log") or []))


def converted_from(jobs: list[dict]) -> dict[str, list[str]]:
    """Source folder -> the GGUF files a done job made from it."""
    out: dict[str, list[str]] = {}
    for j in jobs:
        if j.get("status") == "done" and j.get("source") and j.get("outputs"):
            out.setdefault(os.path.normpath(j["source"]), []).extend(j["outputs"])
    return out


def folders(models_dir: str, limit: int = 200, jobs: Optional[list] = None) -> list[dict]:
    """Folders in the models folder with a safetensors model or LoRA, for Convert -> From a folder here. A folder
    already converted carries ``converted``: its GGUF files that are still there."""
    done = converted_from(jobs or [])
    out = []
    if not os.path.isdir(models_dir):
        return out
    for root, dirs, files in os.walk(models_dir, followlinks=True):
        dirs[:] = sorted(d for d in dirs if not d.startswith("."))
        kind = kind_of_files(files)
        if kind:
            size = sum(os.path.getsize(os.path.join(root, f)) for f in files if os.path.isfile(os.path.join(root, f)))
            rel = os.path.relpath(root, models_dir)
            made = [o for o in done.get(os.path.normpath(rel), []) if os.path.isfile(os.path.join(models_dir, o))]
            out.append({"rel": rel, "kind": kind, "size": size, "name": clean_name(os.path.basename(root)), "converted": made})
            if len(out) >= limit:
                break
    return out
