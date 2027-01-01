"""Models -> Train: make a LoRA from your own conversations, on one of your cards.

The training itself runs in the argos-train container (docker/train): PyTorch for gfx906 cannot live in Argos's
image. This side holds the settings, gets the conversations (from Overseer, or a file you upload), frees the card
through the engine's scheduler, sends the job, and when it is done writes a note on the new LoRA so the LoRAs tab
says what it is. Nothing starts training but the Train button, and only while **Training allowed** is on.

Settings live in the store under ``SETTINGS_KEY``; the key itself never does: only the name of the environment
variable that holds it.
"""
from __future__ import annotations

import json
import os
import re
import time
import urllib.error
import urllib.parse
import urllib.request
from typing import Any, Callable, Optional

SETTINGS_KEY = "train"
JOBS_KEY = "train_jobs"
KEEP_JOBS = 30
MAX_DATA_BYTES = 256 * 2 ** 20

# Gemma 4 12B: vision (and audio) in, about 10 GB served as Q4 with its mmproj, apache-2.0. Wizard's pick for
# FAITH's main model (2026-12-13). Training it in fp16 needs most of a 32 GB MI50; E4B is the fallback.
DEFAULTS: dict[str, Any] = {
    "enabled": False,          # Training allowed: off until the cards have the cooling for hours at full load
    "trainer_url": "http://argos-train:8196",
    "key_env": "ARGOS_TRAIN_KEY",
    "base_repo": "google/gemma-4-12B-it",
    "card": "0",               # the GPU number (rocm-smi / HIP numbering) training uses
    "free_card": True,         # unload the models on that card before training
    "nodes": "",               # more training nodes, one per line: name url KEY_ENV [remote]
    "node": "argos",           # the node a run goes to when none is named
    "max_temp": 85,            # pause between steps above this (deg C); the MI50 is fine to 85-90
    "rank": 16,
    "epochs": 2,
    "lr": 0.0001,
    "ctx": 2048,
    "accum": 8,
    "dtype": "fp16",
    "overseer_url": "",        # e.g. http://overseer:8099
    "overseer_token_env": "OVERSEER_TOKEN",
    "overseer_source": "",     # only conversations from this source (faith, argos, hermes...); blank = all
}
SUGGESTED_BASES = [
    {"repo": "google/gemma-4-12B-it", "label": "Gemma 4 12B (vision + audio)",
     "about": "About 10 GB served at Q4 with its mmproj. Needs most of one 32 GB MI50 to train."},
    {"repo": "google/gemma-4-E4B-it", "label": "Gemma 4 E4B (vision + audio)",
     "about": "About 6-8 GB served. Trains with room to spare: use it if 12B runs out of memory."},
    {"repo": "google/gemma-4-E2B-it", "label": "Gemma 4 E2B (vision + audio)", "about": "Phones and quick tests."},
    {"repo": "Qwen/Qwen3-4B", "label": "Qwen3 4B (text)", "about": "Text only; quick to train."},
]
NAME_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$")
REPO_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]{0,95}/[A-Za-z0-9][A-Za-z0-9._-]{0,95}$")
URL_RE = re.compile(r"^https?://[^\s/]+(/[^\s]*)?$")
ENV_RE = re.compile(r"^[A-Z_][A-Z0-9_]{0,63}$")
NUMS = {"max_temp": (0, 110), "rank": (1, 256), "epochs": (0.05, 20), "lr": (1e-7, 1e-2), "ctx": (128, 32768),
        "accum": (1, 256)}


class TrainError(ValueError):
    """Something the person can fix; the message says what."""


MAIN_NODE = "argos"  # the trainer in trainer_url / key_env
NODE_RE = re.compile(r"^[a-z0-9][a-z0-9_-]{0,31}$")


def parse_nodes(text: str) -> list[dict]:
    """The extra training nodes: ``name url KEY_ENV [remote]`` per line. ``remote``: on another PC, so this
    machine's card is left alone when a run goes there."""
    out, seen = [], {MAIN_NODE}
    for line in str(text or "").splitlines():
        parts = line.split()
        if not parts:
            continue
        if len(parts) not in (3, 4) or (len(parts) == 4 and parts[3] != "remote"):
            raise TrainError(f"training node “{line.strip()}”: write name, address, key env name, and "
                             "remote if it is on another PC")
        name, url, key_env = parts[0], parts[1].rstrip("/"), parts[2]
        if not NODE_RE.match(name) or name in seen:
            raise TrainError(f"training node name “{name}”: small letters, digits, - and _, each used once "
                             f"({MAIN_NODE} is the built-in one)")
        if not URL_RE.match(url):
            raise TrainError(f"training node {name}: an http:// or https:// address")
        if not ENV_RE.match(key_env):
            raise TrainError(f"training node {name}: the NAME of an environment variable, not the key")
        seen.add(name)
        out.append({"name": name, "url": url, "key_env": key_env, "remote": len(parts) == 4})
    return out


def trainer_nodes(s: dict) -> list[dict]:
    """Every training node, the built-in one first."""
    main = {"name": MAIN_NODE, "url": s["trainer_url"], "key_env": s["key_env"], "remote": False}
    return [main] + parse_nodes(s.get("nodes") or "")


def node_settings(s: dict, name: str) -> dict:
    """The settings pointed at one training node."""
    for n in trainer_nodes(s):
        if n["name"] == name:
            return {**s, "trainer_url": n["url"], "key_env": n["key_env"]}
    raise TrainError(f"no training node called {name}")


def clean_settings(d: dict, old: Optional[dict] = None) -> dict:
    out = dict(DEFAULTS)
    out.update({k: v for k, v in (old or {}).items() if k in DEFAULTS})
    for k, v in (d or {}).items():
        if k not in DEFAULTS:
            continue
        if k in ("enabled", "free_card"):
            out[k] = bool(v)
        elif k in NUMS:
            lo, hi = NUMS[k]
            try:
                n = float(v)
            except (TypeError, ValueError):
                raise TrainError(f"{k}: a number")
            if not lo <= n <= hi:
                raise TrainError(f"{k}: between {lo:g} and {hi:g}")
            out[k] = int(n) if k in ("rank", "ctx", "accum") else n
        elif k == "dtype":
            if v not in ("fp16", "fp32", "bf16"):
                raise TrainError("dtype: fp16, fp32 or bf16 (the MI50 has no bf16 hardware: use fp16)")
            out[k] = v
        elif k == "card":
            v = str(v).strip()
            if not re.match(r"^\d{1,2}$", v):
                raise TrainError("card: the GPU number, like 0 or 1")
            out[k] = v
        elif k == "base_repo":
            v = str(v).strip()
            if not REPO_RE.match(v) or ".." in v:
                raise TrainError("base model: a Hugging Face repo id like google/gemma-4-12B-it")
            out[k] = v
        elif k in ("trainer_url", "overseer_url"):
            v = str(v).strip().rstrip("/")
            if v and not URL_RE.match(v):
                raise TrainError(f"{k}: an http:// or https:// address")
            out[k] = v
        elif k in ("key_env", "overseer_token_env"):
            v = str(v).strip()
            if v and not ENV_RE.match(v):
                raise TrainError(f"{k}: the NAME of an environment variable (capitals, digits, _), not the key")
            out[k] = v
        elif k == "nodes":
            parse_nodes(v)
            out[k] = str(v or "").strip()
        elif k == "node":
            v = str(v or "").strip() or MAIN_NODE
            if not NODE_RE.match(v):
                raise TrainError("training node: one of the node names")
            out[k] = v
        elif k == "overseer_source":
            v = str(v).strip()
            if v and not re.match(r"^[a-z0-9:_-]{1,40}$", v):
                raise TrainError("overseer source: one source name like faith")
            out[k] = v
    # the picked node may have been removed from the list: go back to the built-in one
    if out["node"] != MAIN_NODE and out["node"] not in [n["name"] for n in parse_nodes(out["nodes"])]:
        out["node"] = MAIN_NODE
    return out


def count_rows(text: str) -> tuple[int, int]:
    """(conversations, lines that are not one) in a JSONL text."""
    good = bad = 0
    for line in text.splitlines():
        line = line.strip()
        if not line:
            continue
        try:
            r = json.loads(line)
        except ValueError:
            bad += 1
            continue
        if isinstance(r, dict) and isinstance(r.get("messages"), list) and r["messages"]:
            good += 1
        else:
            bad += 1
    return good, bad


# ----- HTTP ---------------------------------------------------------------------------------------------------
def _http(method: str, url: str, payload: Any = None, token: str = "", timeout: float = 10.0,
          raw: bool = False) -> Any:
    data = None
    headers = {"Accept": "application/json"}
    if payload is not None:
        data = json.dumps(payload).encode()
        headers["Content-Type"] = "application/json"
    if token:
        headers["Authorization"] = f"Bearer {token}"
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            body = r.read(MAX_DATA_BYTES + 1)
            if raw:
                return body
            return json.loads(body or b"null")
    except urllib.error.HTTPError as e:
        try:
            msg = json.loads(e.read() or b"{}").get("error") or e.reason
        except ValueError:
            msg = e.reason
        raise TrainError(f"{msg} (HTTP {e.code})") from None


class Trainer:
    """The argos-train service, as the routes use it. ``env`` and ``http`` are swapped in tests."""

    def __init__(self, settings: dict, env: Optional[dict] = None, http: Callable = _http):
        self.s = settings
        self.env = os.environ if env is None else env
        self.http = http

    @property
    def url(self) -> str:
        return self.s["trainer_url"].rstrip("/")

    def key(self) -> str:
        return self.env.get(self.s.get("key_env") or "", "")

    def health(self) -> dict:
        try:
            h = self.http("GET", self.url + "/health", timeout=3.0)
            return {"up": True, **(h if isinstance(h, dict) else {})}
        except (TrainError, OSError, ValueError) as e:
            return {"up": False, "error": f"the trainer isn't answering at {self.url} ({e}). "
                                          "Start its container."}

    def job(self, jid: str) -> dict:
        return self.http("GET", f"{self.url}/jobs/{urllib.parse.quote(jid)}", token=self.key(), timeout=5.0)

    def jobs(self) -> list:
        return (self.http("GET", self.url + "/jobs", token=self.key(), timeout=5.0) or {}).get("jobs") or []

    def start(self, spec: dict) -> dict:
        return self.http("POST", self.url + "/jobs", spec, token=self.key(), timeout=120.0)

    def stop(self, jid: str) -> dict:
        return self.http("POST", f"{self.url}/jobs/{urllib.parse.quote(jid)}/stop", {}, token=self.key(), timeout=5.0)


def overseer_data(s: dict, env: Optional[dict] = None, http: Callable = _http) -> str:
    """Overseer's SFT set as JSONL (personal data taken out, judged when it has a decision model)."""
    env = os.environ if env is None else env
    if not s.get("overseer_url"):
        raise TrainError("Overseer's address isn't set: Train -> Settings -> Overseer, e.g. http://overseer:8099")
    token = env.get(s.get("overseer_token_env") or "", "")
    if not token:
        raise TrainError(f"No Overseer token: put a read token in the {s.get('overseer_token_env')} environment "
                         "variable of the Argos container (docker exec overseer /overseer token add argos read)")
    q = {"split": "sft", "format": "jsonl"}
    if s.get("overseer_source"):
        q["source"] = s["overseer_source"]
    raw = http("GET", s["overseer_url"].rstrip("/") + "/api/dataset?" + urllib.parse.urlencode(q), token=token,
               timeout=600.0, raw=True)
    if len(raw) > MAX_DATA_BYTES:
        raise TrainError("Overseer's training set is over 256 MB; narrow it with a source")
    return raw.decode("utf-8", errors="replace")


def free_card(engine_url: str, card: str, pool: Callable, unload: Callable) -> list[str]:
    """Unload the models the engine placed on this card (this machine's card, not a node's). Returns their ids.

    With the pool off the engine has no placement to read: then nothing is unloaded here, and the caller says so.
    """
    if not engine_url:
        return []
    state = pool(engine_url)
    if not state.get("enabled"):
        return []
    gone = []
    for c in state.get("cards") or []:
        if str(c.get("id")) == str(card) and not c.get("node"):
            for mid in c.get("models") or []:
                unload(engine_url, mid)
                gone.append(mid)
    return gone


def lora_note(job: dict, source: str) -> str:
    info = job.get("info") or {}
    parts = [f"Trained here on {time.strftime('%Y-%m-%d', time.localtime(job.get('ended') or time.time()))}",
             f"from {info.get('conversations', '?')} conversations ({source})",
             f"on {job.get('base_repo')}"]
    if info.get("steps"):
        parts.append(f"{info['steps']} steps")
    last = (job.get("steps") or [{}])[-1] if job.get("steps") else job.get("last") or {}
    if last.get("loss") is not None:
        parts.append(f"loss {last['loss']}")
    if info.get("val_loss") is not None:
        parts.append(f"held-out loss {info['val_loss']}")
    return ", ".join(parts) + "."


def record(store, job: dict, **extra) -> dict:
    """Keep a short line per job in the store (the trainer forgets them when it restarts)."""
    jobs = store.get_settings().get(JOBS_KEY)
    jobs = jobs if isinstance(jobs, list) else []
    row = next((j for j in jobs if j.get("id") == job.get("id")), None)
    keep = {k: job.get(k) for k in ("id", "name", "base_repo", "card", "state", "message", "started", "ended")}
    keep["info"] = {k: v for k, v in (job.get("info") or {}).items()
                    if k in ("conversations", "learned_tokens", "steps", "val_loss", "out", "bytes", "seconds")}
    if job.get("last"):
        keep["last"] = job["last"]
    if row is None:
        row = {}
        jobs.insert(0, row)
    row.update({k: v for k, v in keep.items() if v is not None})
    row.update(extra)
    store.set_setting(JOBS_KEY, jobs[:KEEP_JOBS])
    return row


def recorded(store) -> list[dict]:
    jobs = store.get_settings().get(JOBS_KEY)
    return jobs if isinstance(jobs, list) else []
