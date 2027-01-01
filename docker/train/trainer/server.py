#!/usr/bin/env python3
"""argos-train: the small service Argos's Train tab talks to. One job at a time.

Argos sends the conversations and the settings; this fetches the base model from Hugging Face (once, into
/models/hf/<repo>), runs train.py on the card it was given, and writes the LoRA to /models/loras/house/<name>.gguf,
where Models -> LoRAs finds it. Nothing here decides when to train: Argos does (its Training allowed switch).

    GET  /health                 {"ok", "busy", "engine", "job"}
    GET  /jobs                   the last jobs, newest first (no logs)
    POST /jobs                   {"name", "base_repo", "card", "data" (JSONL text), "settings": {...}} -> the job
    GET  /jobs/<id>              the job with its steps and the end of its log
    POST /jobs/<id>/stop         stop it (nothing is saved)

With TRAIN_KEY set, every call but /health needs "Authorization: Bearer <key>".
Stdlib only, so the image needs nothing past what train.py needs.
"""
from __future__ import annotations

import hmac
import json
import os
import re
import subprocess
import sys
import threading
import time
import uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

HERE = os.path.dirname(os.path.abspath(__file__))
MODELS = os.environ.get("MODELS_DIR", "/models")
WORK = os.environ.get("WORK_DIR", "/work")
KEY = os.environ.get("TRAIN_KEY", "")
OUT_SUBDIR = os.environ.get("TRAIN_OUT_SUBDIR", "loras/house")
MAX_BODY = int(os.environ.get("TRAIN_MAX_BODY_MB", "512")) * 2 ** 20
KEEP_JOBS = 30
LOG_TAIL = 200
# what train.py trains with: "peft" (argos-train) or "unsloth" (argos-train-unsloth)
ENGINE = os.environ.get("TRAIN_ENGINE", "peft")

NAME_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$")
REPO_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]{0,95}/[A-Za-z0-9][A-Za-z0-9._-]{0,95}$")
# what train.py takes from a job's settings, with the bounds that keep a typo from eating the card for a week
SETTINGS = {
    "rank": (int, 1, 256), "alpha": (int, 0, 512), "epochs": (float, 0.05, 20), "lr": (float, 1e-7, 1e-2),
    "ctx": (int, 128, 32768), "accum": (int, 1, 256), "max_temp": (float, 0, 110), "resume_temp": (float, 0, 110),
    "val_share": (float, 0, 0.5), "max_steps": (int, 0, 1_000_000), "seed": (int, 0, 2 ** 31),
}
DTYPES = ("fp16", "fp32", "bf16")


class BadJob(ValueError):
    pass


def clean_job(d: dict) -> dict:
    """The parts of a POST /jobs body that are used, checked. Raises BadJob with what to fix."""
    if not isinstance(d, dict):
        raise BadJob("send a JSON object")
    name = str(d.get("name") or "").strip()
    if not NAME_RE.match(name):
        raise BadJob("name: letters, digits, dot, dash and underscore only (up to 80)")
    repo = str(d.get("base_repo") or "").strip()
    if not REPO_RE.match(repo) or ".." in repo:
        raise BadJob("base_repo: a Hugging Face repo id like google/gemma-4-12B-it")
    card = str(d.get("card", "0")).strip()
    if not re.match(r"^\d{1,2}$", card):
        raise BadJob("card: the GPU number, like 0")
    data = d.get("data")
    if not isinstance(data, str) or not data.strip():
        raise BadJob("data: the conversations, one JSON object per line")
    s_in = d.get("settings") or {}
    if not isinstance(s_in, dict):
        raise BadJob("settings: an object")
    s = {}
    for k, (typ, lo, hi) in SETTINGS.items():
        if k in s_in and s_in[k] not in (None, ""):
            try:
                v = typ(s_in[k])
            except (TypeError, ValueError):
                raise BadJob(f"settings.{k}: a number")
            if not lo <= v <= hi:
                raise BadJob(f"settings.{k}: between {lo} and {hi}")
            s[k] = v
    dt = s_in.get("dtype") or "fp16"
    if dt not in DTYPES:
        raise BadJob("settings.dtype: fp16, fp32 or bf16")
    s["dtype"] = dt
    return {"name": name, "base_repo": repo, "card": card, "data": data, "settings": s,
            "replace": bool(d.get("replace"))}


def out_path(name: str) -> str:
    return os.path.join(MODELS, OUT_SUBDIR, name + ".gguf")


def base_dir(repo: str) -> str:
    return os.path.join(MODELS, "hf", *repo.split("/"))


def has_weights(folder: str) -> bool:
    try:
        names = os.listdir(folder)
    except OSError:
        return False
    return "config.json" in names and any(n.endswith(".safetensors") for n in names)


class Job:
    def __init__(self, spec: dict):
        self.id = time.strftime("%Y%m%d-%H%M%S") + "-" + uuid.uuid4().hex[:6]
        self.spec = {k: v for k, v in spec.items() if k != "data"}
        self.state = "queued"  # queued | downloading | running | done | failed | stopped
        self.stage = ""
        self.message = ""
        self.started = time.time()
        self.ended = None
        self.steps: list[dict] = []  # {"step", "loss", "temp", "t"}
        self.info: dict = {}  # data counts, trainable, val_loss, out, ...
        self.log: list[str] = []
        self.proc = None
        self.work = os.path.join(WORK, "jobs", self.id)
        self.stop_file = os.path.join(self.work, "STOP")

    def view(self, full: bool = False) -> dict:
        d = {"id": self.id, "name": self.spec["name"], "base_repo": self.spec["base_repo"], "card": self.spec["card"],
             "settings": self.spec["settings"], "state": self.state, "stage": self.stage, "message": self.message,
             "started": self.started, "ended": self.ended, "info": self.info,
             "last": self.steps[-1] if self.steps else None}
        if full:
            d["steps"] = self.steps
            d["log"] = self.log[-LOG_TAIL:]
        return d

    def note(self, line: str) -> None:
        self.log.append(line.rstrip()[:2000])
        if len(self.log) > 4 * LOG_TAIL:
            del self.log[: len(self.log) - 2 * LOG_TAIL]


class Trainer:
    def __init__(self, run_train=None, download=None):
        self.lock = threading.Lock()
        self.jobs: list[Job] = []
        self.current: Job | None = None
        self.run_train = run_train or self._run_train
        self.download = download or self._download

    def start(self, spec: dict) -> Job:
        with self.lock:
            if self.current and self.current.state in ("queued", "downloading", "running"):
                raise RuntimeError(f"already training {self.current.spec['name']} ({self.current.id})")
            if os.path.exists(out_path(spec["name"])) and not spec.get("replace"):
                raise FileExistsError(f"a LoRA named {spec['name']} is already there; pick another name")
            job = Job(spec)
            os.makedirs(job.work, exist_ok=True)
            with open(os.path.join(job.work, "sft.jsonl"), "w", encoding="utf-8") as f:
                f.write(spec["data"] if spec["data"].endswith("\n") else spec["data"] + "\n")
            self.jobs.insert(0, job)
            del self.jobs[KEEP_JOBS:]
            self.current = job
        threading.Thread(target=self._go, args=(job,), daemon=True, name=f"train-{job.id}").start()
        return job

    def get(self, jid: str) -> Job | None:
        return next((j for j in self.jobs if j.id == jid), None)

    def stop(self, jid: str) -> bool:
        j = self.get(jid)
        if not j or j.state not in ("queued", "downloading", "running"):
            return False
        open(j.stop_file, "w").close()
        j.message = "stopping after this step"
        return True

    def _go(self, job: Job) -> None:
        try:
            folder = base_dir(job.spec["base_repo"])
            if not has_weights(folder):
                job.state, job.stage = "downloading", "download"
                job.message = f"downloading {job.spec['base_repo']} from Hugging Face (once)"
                self.download(job.spec["base_repo"], folder, job)
            if os.path.exists(job.stop_file):
                job.state, job.message = "stopped", "stopped before training"
                return
            job.state = "running"
            rc = self.run_train(job, folder)
            if job.state == "running":
                job.state = {0: "done", 3: "stopped"}.get(rc, "failed")
                if job.state == "failed" and not job.message.startswith("failed"):
                    job.message = f"failed (exit {rc}): " + (job.message or "see the log")
        except Exception as e:  # noqa: BLE001
            job.state, job.message = "failed", f"failed: {e}"
            job.note(f"error: {e}")
        finally:
            job.ended = time.time()

    # ----- the real work (replaced in tests) ------------------------------------------------------------------
    def _download(self, repo: str, folder: str, job: Job) -> None:
        from huggingface_hub import snapshot_download
        snapshot_download(repo, local_dir=folder, token=os.environ.get("HF_TOKEN") or None,
                          allow_patterns=["*.json", "*.safetensors", "*.model", "*.txt", "*.jinja", "README.md"])
        if not has_weights(folder):
            raise RuntimeError(f"{repo} has no safetensors weights to train on")

    def _run_train(self, job: Job, folder: str) -> int:
        s = job.spec["settings"]
        argv = [sys.executable, os.path.join(HERE, "train.py"), "--base", folder, "--base-repo", job.spec["base_repo"],
                "--data", os.path.join(job.work, "sft.jsonl"), "--out", out_path(job.spec["name"]),
                "--work", job.work, "--stop-file", job.stop_file, "--dtype", s.get("dtype", "fp16"),
                "--engine", ENGINE]
        for k in SETTINGS:
            if k in s:
                argv += ["--" + k.replace("_", "-"), str(s[k])]
        env = dict(os.environ, HIP_VISIBLE_DEVICES=job.spec["card"], CUDA_VISIBLE_DEVICES=job.spec["card"],
                   PYTHONUNBUFFERED="1")
        job.proc = subprocess.Popen(argv, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, env=env,
                                    bufsize=1)
        with open(os.path.join(job.work, "train.log"), "w", encoding="utf-8") as log:
            for line in job.proc.stdout:
                log.write(line)
                read_line(job, line)
        return job.proc.wait()


def read_line(job: Job, line: str) -> None:
    """Fold one line of train.py's output into the job."""
    line = line.rstrip("\n")
    try:
        ev = json.loads(line) if line.startswith("{") else None
    except ValueError:
        ev = None
    if not isinstance(ev, dict) or "event" not in ev:
        if line.strip():
            job.note(line)
            if "out of memory" in line.lower() or "HIP out of memory" in line:
                job.message = ("failed: the card ran out of memory. Lower Context, pick a smaller base model, "
                               "or free the card first")
        return
    kind = ev.pop("event")
    ev.pop("t", None)
    if kind == "step":
        job.steps.append({k: ev.get(k) for k in ("step", "steps", "loss", "temp", "epoch", "eta", "seconds")})
        job.message = f"step {ev.get('step')} of {ev.get('steps')}, loss {ev.get('loss')}"
    elif kind == "stage":
        job.stage = ev.get("stage", "")
        job.message = ev.get("message", "")
        if "steps" in ev:
            job.info["steps"] = ev["steps"]
    elif kind in ("data", "model", "eval"):
        job.info.update(ev)
    elif kind == "paused":
        job.message = ev.get("message", "paused: the card is hot")
        job.info["paused"] = True
    elif kind == "resumed":
        job.info["paused"] = False
    elif kind == "done":
        job.info.update({"out": ev.get("out"), "bytes": ev.get("bytes"), "val_loss": ev.get("val_loss"),
                         "seconds": ev.get("seconds")})
        job.message = "done"
    elif kind == "error":
        job.message = "failed: " + ev.get("message", "")
    elif kind == "stopped":
        job.message = ev.get("message", "stopped")
    if kind in ("warn", "error"):
        job.note(f"{kind}: {ev.get('message', '')}")


def make_handler(trainer: Trainer):
    class H(BaseHTTPRequestHandler):
        server_version = "argos-train"

        def log_message(self, fmt, *args):  # quiet: Argos polls
            pass

        def _send(self, code: int, obj) -> None:
            b = json.dumps(obj).encode()
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(b)))
            self.end_headers()
            self.wfile.write(b)

        def _authed(self) -> bool:
            if not KEY:
                return True
            got = self.headers.get("Authorization", "")
            return hmac.compare_digest(got.encode(), f"Bearer {KEY}".encode())

        def do_GET(self):
            p = self.path.split("?", 1)[0].rstrip("/")
            if p == "/health":
                cur = trainer.current
                busy = bool(cur and cur.state in ("queued", "downloading", "running"))
                return self._send(200, {"ok": True, "busy": busy, "engine": ENGINE,
                                        "job": cur.view() if busy else None})
            if not self._authed():
                return self._send(401, {"error": "send the trainer key (TRAIN_KEY)"})
            if p == "/jobs":
                return self._send(200, {"jobs": [j.view() for j in trainer.jobs]})
            m = re.match(r"^/jobs/([\w-]+)$", p)
            if m:
                j = trainer.get(m.group(1))
                return self._send(200, j.view(full=True)) if j else self._send(404, {"error": "no such job"})
            self._send(404, {"error": "not found"})

        def do_POST(self):
            p = self.path.split("?", 1)[0].rstrip("/")
            if not self._authed():
                return self._send(401, {"error": "send the trainer key (TRAIN_KEY)"})
            m = re.match(r"^/jobs/([\w-]+)/stop$", p)
            if m:
                return self._send(200, {"ok": trainer.stop(m.group(1))})
            if p != "/jobs":
                return self._send(404, {"error": "not found"})
            n = int(self.headers.get("Content-Length") or 0)
            if n <= 0 or n > MAX_BODY:
                return self._send(413, {"error": f"send the job as JSON, up to {MAX_BODY // 2 ** 20} MB"})
            try:
                spec = clean_job(json.loads(self.rfile.read(n)))
                job = trainer.start(spec)
            except (ValueError, BadJob) as e:
                return self._send(400, {"error": str(e)})
            except FileExistsError as e:
                return self._send(409, {"error": str(e)})
            except RuntimeError as e:
                return self._send(409, {"error": str(e)})
            self._send(200, job.view())

    return H


def main() -> None:
    port = int(os.environ.get("TRAIN_PORT", "8196"))
    srv = ThreadingHTTPServer(("0.0.0.0", port), make_handler(Trainer()))
    print(f"argos-train on :{port}, models {MODELS}, work {WORK}, key {'set' if KEY else 'NOT set'}", flush=True)
    srv.serve_forever()


if __name__ == "__main__":
    main()
