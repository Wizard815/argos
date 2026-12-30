"""Who calls Argos for models, and the switches that stop them (sidebar switch, Callers page).

- **Serving switch**: off, no model request on Argos's port reaches a model. It is either turned away with a clear
  refusal (503, ``argos_paused``) or, in ``hold`` mode, kept waiting until the switch is back on and then answered
  (engine_proxy.py). Loaded models stay loaded, so turning it back on answers at once. The page, its API and the GPU
  nodes' heartbeats keep working: only model requests are stopped.
- **Endpoints**: groups of model paths (chat, embeddings, audio, ...) can be switched off one by one (503,
  ``endpoint_off``).
- **Machines**: a caller's address can be blocked (403, ``caller_blocked``) and given a name.
- **Caller log**: every model request, answered or refused, is kept with who sent it (address, key, app,
  User-Agent), the model, the path, the status and why it was refused. The newest ``LOG_KEEP`` stay.

These rules sit on the public port only (engine_proxy.py). Argos's own tools that talk to the engine inside the
container (the Assistant, temperature tests, benchmarks) are not model requests from outside and pass.
"""
from __future__ import annotations

import concurrent.futures
import ipaddress
import re
import socket
import threading
import time
from typing import Any, Optional

SERVING_KEY = "_serving"  # {"on": bool, "since": ts, "note": str, "mode": str, "hold_minutes": int}
MODES = ("refuse", "hold")  # what a model request gets while serving is off
HOLD_MINUTES = 30  # the longest a held request waits, unless set otherwise
MAX_HOLD_MINUTES = 720
ENDPOINTS_KEY = "_endpoints_off"  # [group id, ...]
BLOCKED_KEY = "_callers_blocked"  # [address, ...]
NAMES_KEY = "_caller_names"  # {address: name}

LOG_KEEP = 20000  # requests kept in the caller log; older ones are dropped
MAX_BLOCKED = 500
MAX_NAMES = 1000

# (id, label, path prefixes). The first group whose prefix matches a path is the path's group.
ENDPOINTS: tuple[tuple[str, str, tuple[str, ...]], ...] = (
    ("chat", "Chat (/v1/chat/completions)", ("/v1/chat/completions", "/chat/completions")),
    ("responses", "Responses (/v1/responses)", ("/v1/responses", "/responses")),
    ("messages", "Anthropic messages (/v1/messages)", ("/v1/messages",)),
    ("completions", "Text completions (/v1/completions, /completion, /infill)",
     ("/v1/completions", "/completions", "/completion", "/infill")),
    ("embeddings", "Embeddings (/v1/embeddings)", ("/v1/embeddings", "/embeddings")),
    ("rerank", "Rerank (/v1/rerank)", ("/v1/rerank", "/rerank", "/reranking", "/v1/reranking")),
    ("audio_in", "Speech to text (/v1/audio/transcriptions)",
     ("/v1/audio/transcriptions", "/v1/audio/translations", "/audioapi/")),
    ("audio_out", "Text to speech (/v1/audio/speech)", ("/v1/audio/speech",)),
    ("images", "Images (/v1/images, /sdapi)", ("/v1/images", "/sdapi/", "/comfyui")),
    ("upstream", "Direct to a model's server (/upstream/<model>)", ("/upstream/",)),
)
ENDPOINT_IDS = tuple(e[0] for e in ENDPOINTS)

# the model API paths a caller is logged for (security.MODEL_API_PREFIXES): only the ones that run a model
_LIST_PATHS = ("/v1/models", "/models", "/props", "/v1/props")


def endpoint_of(path: str) -> str:
    """The endpoint group a path belongs to, "" for none (a model list, the engine's admin paths)."""
    for gid, _label, prefixes in ENDPOINTS:
        for p in prefixes:
            if path == p or path.startswith(p.rstrip("/") + "/") or (p.endswith("/") and path.startswith(p)):
                return gid
    return ""


def is_model_call(method: str, path: str) -> bool:
    """A request that asks a model for something: what the switches stop and the log records."""
    if path.rstrip("/") in _LIST_PATHS or path.startswith("/v1/models/"):
        return False
    if path.startswith("/upstream/"):
        return True
    return method == "POST" and bool(endpoint_of(path) or path.startswith("/v1/"))


# ----- the switches ----------------------------------------------------------------------------------------------
def _settings(store) -> dict:
    return store.get_settings() if store is not None else {}


def serving(store, settings: Optional[dict] = None) -> dict:
    """{"on", "since", "note", "mode", "hold_minutes", "mode_set"}: on unless switched off. ``mode`` is what
    requests get while off; ``mode_set`` says whether anyone has picked one."""
    v = (settings if settings is not None else _settings(store)).get(SERVING_KEY)
    v = v if isinstance(v, dict) else {}
    mode = v.get("mode")
    return {"on": v.get("on") is not False, "since": float(v.get("since") or 0), "note": str(v.get("note") or ""),
            "mode": mode if mode in MODES else "refuse", "mode_set": mode in MODES,
            "hold_minutes": int(v.get("hold_minutes") or HOLD_MINUTES)}


def set_serving(store, on: bool, note: str = "", mode: Optional[str] = None, hold_minutes: Any = None) -> dict:
    """Flip the switch. ``mode`` and ``hold_minutes`` left out keep what was picked before."""
    old = serving(store)
    if mode is None:
        mode = old["mode"] if old["mode_set"] else None
    elif mode not in MODES:
        raise ValueError(f"mode must be one of {', '.join(MODES)}")
    if hold_minutes is None:
        hold_minutes = old["hold_minutes"]
    else:
        try:
            hold_minutes = int(hold_minutes)
        except (TypeError, ValueError, OverflowError):
            raise ValueError("hold_minutes must be a whole number") from None
        if not 1 <= hold_minutes <= MAX_HOLD_MINUTES:
            raise ValueError(f"hold_minutes must be 1 to {MAX_HOLD_MINUTES}")
    store.set_setting(SERVING_KEY, {"on": bool(on), "since": time.time(), "note": str(note or "")[:200],
                                    "mode": mode, "hold_minutes": hold_minutes})
    return serving(store)


def endpoints_off(store, settings: Optional[dict] = None) -> list[str]:
    v = (settings if settings is not None else _settings(store)).get(ENDPOINTS_KEY)
    return [e for e in (v if isinstance(v, list) else []) if e in ENDPOINT_IDS]


def set_endpoint(store, gid: str, on: bool) -> list[str]:
    if gid not in ENDPOINT_IDS:
        raise ValueError(f"no endpoint {gid!r}: one of {', '.join(ENDPOINT_IDS)}")
    off = [e for e in endpoints_off(store) if e != gid]
    if not on:
        off.append(gid)
    store.set_setting(ENDPOINTS_KEY, off or None)
    return off


def clean_address(addr: str) -> str:
    """An IP address as written in the log, or ValueError."""
    addr = str(addr or "").strip()
    try:
        return str(ipaddress.ip_address(addr))
    except ValueError:
        raise ValueError(f"{addr!r} is not an IP address") from None


def blocked(store, settings: Optional[dict] = None) -> list[str]:
    v = (settings if settings is not None else _settings(store)).get(BLOCKED_KEY)
    return [str(a) for a in (v if isinstance(v, list) else [])]


def set_blocked(store, addr: str, block: bool) -> list[str]:
    addr = clean_address(addr)
    out = [a for a in blocked(store) if a != addr]
    if block:
        if len(out) >= MAX_BLOCKED:
            raise ValueError(f"at most {MAX_BLOCKED} blocked machines")
        out.append(addr)
    store.set_setting(BLOCKED_KEY, out or None)
    return out


def names(store) -> dict[str, str]:
    v = _settings(store).get(NAMES_KEY)
    return {str(k): str(n) for k, n in (v.items() if isinstance(v, dict) else [])}


def set_name(store, addr: str, name: str) -> dict[str, str]:
    addr = clean_address(addr)
    name = re.sub(r"[\x00-\x1f\x7f]+", " ", str(name or "")).strip()[:60]
    out = names(store)
    out.pop(addr, None)
    if name:
        if len(out) >= MAX_NAMES:
            raise ValueError(f"at most {MAX_NAMES} named machines")
        out[addr] = name
    store.set_setting(NAMES_KEY, out or None)
    return out


def refusal(store, path: str, addr: str) -> Optional[tuple[int, str, str]]:
    """(status, code, message) when this model request must be refused, else None."""
    s = _settings(store)
    gid = endpoint_of(path)
    if gid and gid in endpoints_off(store, s):
        label = next(e[1] for e in ENDPOINTS if e[0] == gid)
        return (503, "endpoint_off",
                f"this endpoint is switched off in Argos: {label} (Callers -> Endpoints). Nothing was sent to a model.")
    if addr and addr in blocked(store, s):
        return (403, "caller_blocked",
                f"this machine ({addr}) is blocked from Argos's models (Callers -> Machines). Ask the owner to unblock it.")
    # last: a blocked machine or a switched-off endpoint is turned away at once, never held
    if not serving(store, s)["on"]:
        return (503, "argos_paused",
                "Argos is not serving models right now: model serving is switched off in Argos (the switch in its "
                "sidebar). Nothing was sent to a model. Try again once it is switched back on.")
    return None


# ----- the caller log --------------------------------------------------------------------------------------------
def log_call(store, addr: str, method: str, path: str, model: str, status: int, key_name: str = "", app: str = "",
             agent: str = "", outcome: str = "", now: Optional[float] = None) -> None:
    """Remember one model request. Never raises: the answer matters more than its log line."""
    if store is None:
        return
    try:
        store._x("INSERT INTO model_callers (ts, addr, method, path, model, status, key_name, app, agent, outcome) "
                 "VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
                 (now or time.time(), (addr or "")[:64], (method or "")[:10], (path or "")[:300], (model or "")[:200],
                  int(status or 0), (key_name or "")[:100], (app or "")[:100], (agent or "")[:200], (outcome or "")[:40]))
        if int(time.time() * 1000) % 100 == 0:  # now and then: keep the table small
            store._x("DELETE FROM model_callers WHERE id <= (SELECT MAX(id) FROM model_callers) - ?", (LOG_KEEP,))
    except Exception:  # noqa: BLE001
        pass


def recent(store, limit: int = 200, addr: str = "", model: str = "", before_id: int = 0) -> list[dict]:
    q, args = "SELECT * FROM model_callers WHERE 1=1", []
    if addr:
        q += " AND addr=?"
        args.append(addr)
    if model:
        q += " AND model=?"
        args.append(model)
    if before_id:
        q += " AND id<?"
        args.append(int(before_id))
    rows = [dict(r) for r in store._q(q + " ORDER BY id DESC LIMIT ?", (*args, max(1, min(int(limit), 2000))))]
    nm = names(store)
    for r in rows:
        r["name"] = nm.get(r["addr"], "")
    return rows


def machines(store, since: float = 0) -> list[dict]:
    """Every address seen since ``since``, newest first: requests, refusals, models, keys and apps."""
    rows = store._q("SELECT addr, COUNT(*) AS n, MIN(ts) AS first_ts, MAX(ts) AS last_ts, "
                    "SUM(CASE WHEN outcome<>'' THEN 1 ELSE 0 END) AS refused "
                    "FROM model_callers WHERE ts>=? GROUP BY addr", (since,))
    out = {r["addr"]: {"addr": r["addr"], "requests": int(r["n"]), "first_ts": r["first_ts"], "last_ts": r["last_ts"],
                       "refused": int(r["refused"] or 0), "models": {}, "keys": [], "apps": []} for r in rows}
    for r in store._q("SELECT addr, model, COUNT(*) AS n FROM model_callers WHERE ts>=? GROUP BY addr, model", (since,)):
        if r["addr"] in out and r["model"]:
            out[r["addr"]]["models"][r["model"]] = int(r["n"])
    for col, field in (("key_name", "keys"), ("app", "apps")):
        for r in store._q(f"SELECT DISTINCT addr, {col} AS v FROM model_callers WHERE ts>=? AND {col}<>''", (since,)):
            if r["addr"] in out and len(out[r["addr"]][field]) < 20:
                out[r["addr"]][field].append(r["v"])
    nm, blk = names(store), set(blocked(store))
    for a in blk:  # a blocked machine stays listed, so it can be unblocked
        out.setdefault(a, {"addr": a, "requests": 0, "first_ts": None, "last_ts": None, "refused": 0, "models": {},
                           "keys": [], "apps": []})
    for m in out.values():
        m["name"] = nm.get(m["addr"], "")
        m["blocked"] = m["addr"] in blk
        m["host"] = hostname(m["addr"])
        m["models"] = sorted(({"model": k, "requests": v} for k, v in m["models"].items()), key=lambda x: -x["requests"])
    return sorted(out.values(), key=lambda m: -(m["last_ts"] or 0))


# ----- names from DNS (looked up off the request path, cached) -----------------------------------------------------
_DNS: dict[str, tuple[float, str]] = {}
_DNS_LOCK = threading.Lock()
_DNS_POOL = concurrent.futures.ThreadPoolExecutor(max_workers=4, thread_name_prefix="callers-dns")
_DNS_TTL = 3600.0


def _lookup(addr: str) -> None:
    try:
        name = socket.gethostbyaddr(addr)[0]
    except (OSError, UnicodeError):
        name = ""
    with _DNS_LOCK:
        _DNS[addr] = (time.time(), name)


def hostname(addr: str) -> str:
    """The address's DNS name when known; an unknown one is looked up in the background for the next read."""
    if not addr:
        return ""
    if addr in ("127.0.0.1", "::1"):
        return "this container"
    with _DNS_LOCK:
        got = _DNS.get(addr)
        if got and time.time() - got[0] < _DNS_TTL:
            return got[1]
        _DNS[addr] = (time.time(), got[1] if got else "")  # one lookup at a time per address
    _DNS_POOL.submit(_lookup, addr)
    return got[1] if got else ""


def state(store) -> dict[str, Any]:
    """Everything the sidebar switch and the Callers page show about the switches."""
    off = endpoints_off(store)
    return {"serving": serving(store),
            "endpoints": [{"id": gid, "label": label, "on": gid not in off} for gid, label, _p in ENDPOINTS],
            "blocked": blocked(store)}
