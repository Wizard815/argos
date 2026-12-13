#!/usr/bin/env python3
"""argos-convert: turn Hugging Face safetensors models and LoRAs into GGUF, next to Argos.

Argos (the builder) downloads a repo into the models folder, then asks this service to convert it:

  model: convert_hf_to_gguf.py <folder> -> <name>-F16.gguf, then llama-quantize to each picked quant
  lora:  convert_lora_to_gguf.py <folder> [--base <base model config folder>] -> <name>-F16.gguf or -Q8_0.gguf

The scripts and llama-quantize come from the llama.cpp this image was built from (Wizard's mx-llama.cpp fork by
default), so the files match the llama-server that runs them. Only the Python standard library is used here; the
scripts bring torch, transformers and gguf.

Rules:
- every path is relative to CONVERT_MODELS_DIR and must stay inside it;
- a source folder is deleted afterwards only when it is under .convert/ (where Argos downloads), never yours;
- files are written as <name>.part and renamed when complete, so no scan sees half a GGUF;
- one job at a time; every request needs the bearer token (CONVERT_TOKEN), unless CONVERT_TOKEN is empty and
  CONVERT_OPEN=1;
- no shell: every program gets an argument list.

API: GET /health, GET /jobs, GET /jobs/<id>, POST /jobs, POST /jobs/<id>/cancel.
"""
from __future__ import annotations

import hmac
import json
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
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

MODELS = os.path.realpath(os.environ.get("CONVERT_MODELS_DIR", "/models"))
LLAMA = os.environ.get("LLAMA_CPP_DIR", "/opt/llama.cpp")
QUANTIZE = os.environ.get("QUANTIZE_BIN", "llama-quantize")
PYTHON = os.environ.get("CONVERT_PYTHON", sys.executable)
TOKEN = os.environ.get("CONVERT_TOKEN", "")
OPEN = os.environ.get("CONVERT_OPEN", "") == "1"
THREADS = int(os.environ.get("CONVERT_THREADS", "0") or 0) or max(1, (os.cpu_count() or 2) - 1)
DISK_MARGIN = float(os.environ.get("CONVERT_DISK_MARGIN", "1.1"))
DOWNLOAD_ROOT = ".convert"
NAME = re.compile(r"^[A-Za-z0-9][\w.+-]{0,150}$")
# llama-quantize types worth offering; F16 / BF16 keep the converted file itself
MODEL_QUANTS = ("Q2_K", "Q3_K_M", "Q4_0", "Q4_K_S", "Q4_K_M", "Q5_K_S", "Q5_K_M", "Q6_K", "Q8_0", "IQ4_XS", "IQ4_NL", "F16", "BF16")
LORA_QUANTS = ("F16", "BF16", "Q8_0")
LOG_LINES = 300


class Refused(Exception):
    pass


def inside(rel: str, must_exist: bool = True) -> str:
    """The absolute path of ``rel`` under the models folder, or Refused."""
    rel = str(rel or "").strip()
    if not rel or os.path.isabs(rel) or "\x00" in rel:
        raise Refused(f"not a path relative to the models folder: {rel!r}")
    real = os.path.realpath(os.path.join(MODELS, rel))
    if real != MODELS and not real.startswith(MODELS + os.sep):
        raise Refused(f"outside the models folder: {rel}")
    if must_exist and not os.path.exists(real):
        raise Refused(f"not in the models folder: {rel}")
    return real


def folder_size(path: str) -> int:
    total = 0
    for root, _, files in os.walk(path):
        for f in files:
            try:
                total += os.path.getsize(os.path.join(root, f))
            except OSError:
                pass
    return total


def check_job(d: dict) -> dict:
    kind = d.get("kind")
    if kind not in ("model", "lora"):
        raise Refused("kind must be model or lora")
    src = inside(d.get("source"))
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
    out_dir = inside(d.get("out_dir"), must_exist=False)
    base = inside(d["base"]) if d.get("base") else ""
    if base and not os.path.isfile(os.path.join(base, "config.json")):
        raise Refused("base: that folder has no config.json")
    delete_source = bool(d.get("delete_source"))
    rel_src = os.path.relpath(src, MODELS)
    if delete_source and not (rel_src + os.sep).startswith(DOWNLOAD_ROOT + os.sep):
        raise Refused(f"only folders under {DOWNLOAD_ROOT}/ (Argos's downloads) are deleted afterwards")
    return {"kind": kind, "source": src, "name": name, "quants": list(dict.fromkeys(quants)), "out_dir": out_dir,
            "base": base, "delete_source": delete_source}


class Jobs:
    def __init__(self):
        self.lock = threading.Lock()
        self.jobs: dict[str, dict] = {}
        self.order: deque = deque(maxlen=50)
        self.queue: deque = deque()
        self.wake = threading.Event()
        self.proc = None
        threading.Thread(target=self._loop, daemon=True, name="convert").start()

    def add(self, spec: dict) -> dict:
        job = {"id": uuid.uuid4().hex[:12], "status": "queued", "step": "", "error": "", "outputs": [],
               "created_at": time.time(), "started_at": None, "finished_at": None,
               "kind": spec["kind"], "name": spec["name"], "quants": spec["quants"],
               "source": os.path.relpath(spec["source"], MODELS), "out_dir": os.path.relpath(spec["out_dir"], MODELS),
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
            except Exception as exc:  # noqa: BLE001 - one job's failure never stops the service
                job.update(status="failed", error=f"{type(exc).__name__}: {exc}")
            job["finished_at"] = time.time()
            job["step"] = ""

    def _sh(self, job: dict, step: str, argv: list[str], env: dict | None = None) -> None:
        if job["_cancel"]:
            raise Refused("cancelled")
        job["step"] = step
        job["_log"].append(f"$ {' '.join(argv)}")
        proc = subprocess.Popen(argv, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, errors="replace",
                                start_new_session=True, env={**os.environ, **(env or {})}, cwd=LLAMA if os.path.isdir(LLAMA) else None)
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
        need = folder_size(s["source"]) * (DISK_MARGIN + (1.0 if s["kind"] == "model" else 0))
        os.makedirs(s["out_dir"], exist_ok=True)
        free = shutil.disk_usage(s["out_dir"]).free
        if need > free:
            raise Refused(f"not enough free disk: needs about {need / 1e9:.1f} GB, {free / 1e9:.1f} GB free")
        script = os.path.join(LLAMA, "convert_lora_to_gguf.py" if s["kind"] == "lora" else "convert_hf_to_gguf.py")
        made: list[str] = []
        try:
            if s["kind"] == "lora":
                q = s["quants"][0]
                final = os.path.join(s["out_dir"], f"{s['name']}-{q}.gguf")
                argv = [PYTHON, script, s["source"], "--outfile", final + ".part", "--outtype", q.lower()]
                if s["base"]:
                    argv += ["--base", s["base"]]
                self._sh(job, "converting the LoRA", argv, env={"HF_HUB_OFFLINE": "1"} if s["base"] else None)
                os.replace(final + ".part", final)
                made.append(final)
            else:
                f16 = "BF16" if "BF16" in s["quants"] and "F16" not in s["quants"] else "F16"
                full = os.path.join(s["out_dir"], f"{s['name']}-{f16}.gguf")
                self._sh(job, f"converting to {f16}", [PYTHON, script, s["source"], "--outfile", full + ".part", "--outtype", f16.lower()])
                os.replace(full + ".part", full)
                keep_full = f16 in s["quants"]
                if keep_full:
                    made.append(full)
                quants = [q for q in s["quants"] if q not in ("F16", "BF16")]
                for i, q in enumerate(quants, 1):
                    out = os.path.join(s["out_dir"], f"{s['name']}-{q}.gguf")
                    self._sh(job, f"quantizing {q} ({i}/{len(quants)})", [QUANTIZE, full, out + ".part", q, str(THREADS)])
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
            job["outputs"] = [os.path.relpath(p, MODELS) for p in made]
        if s["delete_source"]:
            job["step"] = "removing the downloaded safetensors"
            shutil.rmtree(s["source"], ignore_errors=True)
            if s["base"] and (os.path.relpath(s["base"], MODELS) + os.sep).startswith(DOWNLOAD_ROOT + os.sep):
                shutil.rmtree(s["base"], ignore_errors=True)


JOBS = None


def health() -> dict:
    return {"ok": True, "models_dir": MODELS, "llama_cpp": os.environ.get("LLAMA_CPP_REF", ""),
            "convert_hf": os.path.isfile(os.path.join(LLAMA, "convert_hf_to_gguf.py")),
            "convert_lora": os.path.isfile(os.path.join(LLAMA, "convert_lora_to_gguf.py")),
            "quantize": bool(shutil.which(QUANTIZE) or os.path.isfile(QUANTIZE)),
            "model_quants": list(MODEL_QUANTS), "lora_quants": list(LORA_QUANTS), "threads": THREADS,
            "free_bytes": shutil.disk_usage(MODELS).free if os.path.isdir(MODELS) else 0}


class Handler(BaseHTTPRequestHandler):
    server_version = "argos-convert"

    def log_message(self, fmt, *args):
        sys.stderr.write("argos-convert: " + (fmt % args) + "\n")

    def _send(self, obj, code=200):
        body = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def _authed(self) -> bool:
        if not TOKEN:
            if OPEN:
                return True
            self._send({"error": "CONVERT_TOKEN is not set: set it (and the same token in Argos), or CONVERT_OPEN=1"}, 503)
            return False
        got = self.headers.get("Authorization", "")
        if hmac.compare_digest(got.encode(), f"Bearer {TOKEN}".encode()):
            return True
        self._send({"error": "wrong or missing token"}, 401)
        return False

    def do_GET(self):
        if not self._authed():
            return
        path = self.path.split("?", 1)[0].rstrip("/")
        if path == "/health":
            return self._send(health())
        if path == "/jobs":
            return self._send({"jobs": JOBS.list()})
        m = re.fullmatch(r"/jobs/([0-9a-f]{12})", path)
        if m:
            j = JOBS.get(m.group(1))
            return self._send(j) if j else self._send({"error": "no such job"}, 404)
        self._send({"error": "not found"}, 404)

    def do_POST(self):
        if not self._authed():
            return
        path = self.path.split("?", 1)[0].rstrip("/")
        m = re.fullmatch(r"/jobs/([0-9a-f]{12})/cancel", path)
        if m:
            return self._send({"ok": JOBS.cancel(m.group(1))})
        if path != "/jobs":
            return self._send({"error": "not found"}, 404)
        try:
            n = int(self.headers.get("Content-Length") or 0)
            if n > 64 * 1024:
                raise Refused("request too big")
            data = json.loads(self.rfile.read(n) or b"{}")
            if not isinstance(data, dict):
                raise Refused("send a JSON object")
            job = JOBS.add(check_job(data))
        except Refused as exc:
            return self._send({"error": str(exc)}, 400)
        except ValueError:
            return self._send({"error": "send JSON"}, 400)
        self._send(job, 201)


def main() -> None:
    global JOBS
    JOBS = Jobs()
    port = int(os.environ.get("PORT", "8190"))
    host = os.environ.get("HOST", "0.0.0.0")
    if not TOKEN and not OPEN:
        sys.stderr.write("argos-convert: CONVERT_TOKEN is not set; every request is refused until it is\n")
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
    sys.stderr.write(f"argos-convert on {host}:{port}, models in {MODELS}, llama.cpp in {LLAMA}\n")
    ThreadingHTTPServer((host, port), Handler).serve_forever()


if __name__ == "__main__":
    main()
