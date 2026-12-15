"""The GGUF converter: turn Hugging Face safetensors models and LoRAs into GGUF.

Argos runs it inside its own container once the converter add-on is installed (Models -> Convert -> Install: a
Python with torch and the llama.cpp scripts in runners/convert). Argos downloads a repo into the models folder, then
hands the folder to the worker:

  model: convert_hf_to_gguf.py <folder> -> <name>-F16.gguf, then llama-quantize to each picked quant
  lora:  convert_lora_to_gguf.py <folder> [--base <base model config folder>] -> <name>-F16.gguf or -Q8_0.gguf

The scripts and llama-quantize come from Wizard's mx-llama.cpp fork (the add-on downloads and builds a pinned
commit), so the files match the llama-server that runs them. Only the Python standard library is used here; the
scripts bring torch, transformers and gguf.

Rules:
- every path is relative to CONVERT_MODELS_DIR and must stay inside it;
- a source folder is deleted afterwards only when it is under .convert/ (where Argos downloads), never yours;
- files are written as <name>.part and renamed when complete, so no scan sees half a GGUF;
- one job at a time;
- no shell: every program gets an argument list.
"""
from __future__ import annotations

import os
import re
import shutil
import signal
import subprocess
import sys
import threading
import time
import uuid
from collections import deque

DOWNLOAD_ROOT = ".convert"
NAME = re.compile(r"^[A-Za-z0-9][\w.+-]{0,150}$")
# llama-quantize types worth offering; F16 / BF16 keep the converted file itself
MODEL_QUANTS = ("Q2_K", "Q3_K_M", "Q4_0", "Q4_K_S", "Q4_K_M", "Q5_K_S", "Q5_K_M", "Q6_K", "Q8_0", "IQ4_XS", "IQ4_NL", "F16", "BF16")
LORA_QUANTS = ("F16", "BF16", "Q8_0")
LOG_LINES = 300


class Refused(Exception):
    pass


def folder_size(path: str) -> int:
    total = 0
    for root, _, files in os.walk(path):
        for f in files:
            try:
                total += os.path.getsize(os.path.join(root, f))
            except OSError:
                pass
    return total


class Worker:
    """One conversion at a time, in a background thread."""

    def __init__(self, models_dir: str, llama_dir: str, quantize: str, python: str = sys.executable,
                 threads: int = 0, disk_margin: float = 1.2, ref: str = ""):
        self.models = os.path.realpath(models_dir)
        self.llama = llama_dir
        self.quantize = quantize
        self.python = python
        self.threads = threads or max(1, (os.cpu_count() or 2) - 1)
        self.disk_margin = disk_margin
        self.ref = ref
        self.lock = threading.Lock()
        self.jobs: dict[str, dict] = {}
        self.order: deque = deque(maxlen=50)
        self.queue: deque = deque()
        self.wake = threading.Event()
        self.proc = None
        threading.Thread(target=self._loop, daemon=True, name="convert").start()

    # --- paths and checks -------------------------------------------------------------------------------------
    def inside(self, rel: str, must_exist: bool = True) -> str:
        """The absolute path of ``rel`` under the models folder, or Refused."""
        rel = str(rel or "").strip()
        if not rel or os.path.isabs(rel) or "\x00" in rel:
            raise Refused(f"not a path relative to the models folder: {rel!r}")
        real = os.path.realpath(os.path.join(self.models, rel))
        if real != self.models and not real.startswith(self.models + os.sep):
            raise Refused(f"outside the models folder: {rel}")
        if must_exist and not os.path.exists(real):
            raise Refused(f"not in the models folder: {rel}")
        return real

    def check_job(self, d: dict) -> dict:
        kind = d.get("kind")
        if kind not in ("model", "lora"):
            raise Refused("kind must be model or lora")
        src = self.inside(d.get("source"))
        if not os.path.isdir(src):
            raise Refused("source must be a folder")
        files = os.listdir(src)
        if not any(f.endswith(".safetensors") for f in files):
            raise Refused("no .safetensors files in that folder")
        if kind == "lora" and "adapter_config.json" not in files:
            raise Refused("a LoRA folder needs adapter_config.json (a PEFT adapter)")
        if kind == "model" and "config.json" not in files:
            raise Refused("a model folder needs config.json")
        name = str(d.get("name") or "")
        if not NAME.match(name):
            raise Refused("name: letters, digits and . _ + - only")
        allowed = LORA_QUANTS if kind == "lora" else MODEL_QUANTS
        quants = [str(q).upper() for q in d.get("quants") or ["Q8_0" if kind == "lora" else "Q4_K_M"]]
        bad = [q for q in quants if q not in allowed]
        if bad or not quants:
            raise Refused(f"quants must be from {', '.join(allowed)}")
        if kind == "lora" and len(quants) != 1:
            raise Refused("a LoRA takes one type: F16, BF16 or Q8_0")
        out_dir = self.inside(d.get("out_dir"), must_exist=False)
        base = self.inside(d["base"]) if d.get("base") else ""
        if base and not os.path.isfile(os.path.join(base, "config.json")):
            raise Refused("base: that folder has no config.json")
        delete_source = bool(d.get("delete_source"))
        rel_src = os.path.relpath(src, self.models)
        if delete_source and not (rel_src + os.sep).startswith(DOWNLOAD_ROOT + os.sep):
            raise Refused(f"only folders under {DOWNLOAD_ROOT}/ (Argos's downloads) are deleted afterwards")
        return {"kind": kind, "source": src, "name": name, "quants": list(dict.fromkeys(quants)), "out_dir": out_dir,
                "base": base, "delete_source": delete_source}

    def health(self) -> dict:
        return {"ok": True, "models_dir": self.models, "llama_cpp": self.ref,
                "convert_hf": os.path.isfile(os.path.join(self.llama, "convert_hf_to_gguf.py")),
                "convert_lora": os.path.isfile(os.path.join(self.llama, "convert_lora_to_gguf.py")),
                "quantize": bool(shutil.which(self.quantize) or os.path.isfile(self.quantize)),
                "model_quants": list(MODEL_QUANTS), "lora_quants": list(LORA_QUANTS), "threads": self.threads,
                "free_bytes": shutil.disk_usage(self.models).free if os.path.isdir(self.models) else 0}

    # --- jobs -----------------------------------------------------------------------------------------------------
    def submit(self, data: dict) -> dict:
        return self.add(self.check_job(data))

    def add(self, spec: dict) -> dict:
        job = {"id": uuid.uuid4().hex[:12], "status": "queued", "step": "", "error": "", "outputs": [],
               "created_at": time.time(), "started_at": None, "finished_at": None,
               "kind": spec["kind"], "name": spec["name"], "quants": spec["quants"],
               "source": os.path.relpath(spec["source"], self.models),
               "out_dir": os.path.relpath(spec["out_dir"], self.models),
               "_spec": spec, "_log": deque(maxlen=LOG_LINES), "_cancel": False}
        with self.lock:
            self.jobs[job["id"]] = job
            self.order.append(job["id"])
            self.queue.append(job["id"])
            for old in list(self.jobs):
                if old not in self.order:
                    del self.jobs[old]
        self.wake.set()
        return self.public(job)

    @staticmethod
    def public(job: dict, log: bool = False) -> dict:
        out = {k: v for k, v in job.items() if not k.startswith("_")}
        if log:
            out["log"] = list(job["_log"])
        return out

    def list(self) -> list[dict]:
        with self.lock:
            return [self.public(self.jobs[i]) for i in reversed(self.order) if i in self.jobs]

    def get(self, job_id: str):
        with self.lock:
            j = self.jobs.get(job_id)
            return self.public(j, log=True) if j else None

    def cancel(self, job_id: str) -> bool:
        with self.lock:
            j = self.jobs.get(job_id)
            if not j or j["status"] not in ("queued", "running"):
                return False
            j["_cancel"] = True
            if j["status"] == "queued":
                j.update(status="cancelled", finished_at=time.time())
                return True
            proc = self.proc
        if proc and proc.poll() is None:
            try:
                os.killpg(proc.pid, signal.SIGTERM)
            except OSError:
                pass
        return True

    def _loop(self):
        while True:
            self.wake.wait()
            with self.lock:
                job_id = self.queue.popleft() if self.queue else None
                if not self.queue:
                    self.wake.clear()
                job = self.jobs.get(job_id) if job_id else None
            if not job or job["status"] != "queued":
                continue
            job.update(status="running", started_at=time.time())
            try:
                self._run(job)
                job.update(status="done")
            except Refused as exc:
                job.update(status="cancelled" if job["_cancel"] else "failed", error=str(exc))
            except Exception as exc:  # noqa: BLE001 - one job's failure never stops the worker
                job.update(status="failed", error=f"{type(exc).__name__}: {exc}")
            job["finished_at"] = time.time()
            job["step"] = ""

    def _sh(self, job: dict, step: str, argv: list[str], env: dict | None = None) -> None:
        if job["_cancel"]:
            raise Refused("cancelled")
        job["step"] = step
        job["_log"].append(f"$ {' '.join(argv)}")
        proc = subprocess.Popen(argv, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, errors="replace",
                                start_new_session=True, env={**os.environ, **(env or {})},
                                cwd=self.llama if os.path.isdir(self.llama) else None)
        with self.lock:
            self.proc = proc
        for line in proc.stdout:
            line = line.rstrip()
            if line:
                job["_log"].append(line[:500])
        code = proc.wait()
        with self.lock:
            self.proc = None
        if job["_cancel"]:
            raise Refused("cancelled")
        if code != 0:
            tail = next((ln for ln in reversed(job["_log"]) if "error" in ln.lower()), "")
            raise Refused(f"{step} failed (exit {code}){': ' + tail if tail else ''}")

    def _run(self, job: dict) -> None:
        s = job["_spec"]
        need = folder_size(s["source"]) * (self.disk_margin + (1.0 if s["kind"] == "model" else 0))
        os.makedirs(s["out_dir"], exist_ok=True)
        free = shutil.disk_usage(s["out_dir"]).free
        if need > free:
            raise Refused(f"not enough free disk: needs about {need / 1e9:.1f} GB, {free / 1e9:.1f} GB free")
        script = os.path.join(self.llama, "convert_lora_to_gguf.py" if s["kind"] == "lora" else "convert_hf_to_gguf.py")
        made: list[str] = []
        try:
            if s["kind"] == "lora":
                q = s["quants"][0]
                final = os.path.join(s["out_dir"], f"{s['name']}-{q}.gguf")
                argv = [self.python, script, s["source"], "--outfile", final + ".part", "--outtype", q.lower()]
                if s["base"]:
                    argv += ["--base", s["base"]]
                self._sh(job, "converting the LoRA", argv, env={"HF_HUB_OFFLINE": "1"} if s["base"] else None)
                os.replace(final + ".part", final)
                made.append(final)
            else:
                f16 = "BF16" if "BF16" in s["quants"] and "F16" not in s["quants"] else "F16"
                full = os.path.join(s["out_dir"], f"{s['name']}-{f16}.gguf")
                self._sh(job, f"converting to {f16}",
                         [self.python, script, s["source"], "--outfile", full + ".part", "--outtype", f16.lower()])
                os.replace(full + ".part", full)
                keep_full = f16 in s["quants"]
                if keep_full:
                    made.append(full)
                quants = [q for q in s["quants"] if q not in ("F16", "BF16")]
                for i, q in enumerate(quants, 1):
                    out = os.path.join(s["out_dir"], f"{s['name']}-{q}.gguf")
                    self._sh(job, f"quantizing {q} ({i}/{len(quants)})",
                             [self.quantize, full, out + ".part", q, str(self.threads)])
                    os.replace(out + ".part", out)
                    made.append(out)
                if not keep_full:
                    os.remove(full)
        finally:
            for f in os.listdir(s["out_dir"]) if os.path.isdir(s["out_dir"]) else []:
                if f.endswith(".gguf.part"):
                    try:
                        os.remove(os.path.join(s["out_dir"], f))
                    except OSError:
                        pass
            job["outputs"] = [os.path.relpath(p, self.models) for p in made]
        if s["delete_source"]:
            job["step"] = "removing the downloaded safetensors"
            shutil.rmtree(s["source"], ignore_errors=True)
            if s["base"] and (os.path.relpath(s["base"], self.models) + os.sep).startswith(DOWNLOAD_ROOT + os.sep):
                shutil.rmtree(s["base"], ignore_errors=True)
