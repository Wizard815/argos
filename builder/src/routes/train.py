"""Models -> Train: settings, the conversations, start and stop, and the new LoRA's note. See training.py."""
from __future__ import annotations

import os

from flask import Blueprint

from .. import training as T
from ..integrations import engine_api
from ..library import LORA_INFO_KEY, forget_scans
from ..web import body, ctx, err, ok

bp = Blueprint("train", __name__)
# swapped in tests: where the key and token come from
ENV = os.environ


def _settings() -> dict:
    return T.clean_settings({}, ctx().store.get_settings().get(T.SETTINGS_KEY) or {})


def _trainer(s=None) -> T.Trainer:
    return T.Trainer(s or _settings(), env=ENV)


def _node_of(jid: str) -> str:
    """The training node a recorded job went to."""
    row = next((j for j in T.recorded(ctx().store) if j.get("id") == jid), None)
    return (row or {}).get("node") or T.MAIN_NODE


def _nodes(s: dict) -> list[dict]:
    """Each training node with its health and whether Argos has its key."""
    out = []
    for n in T.trainer_nodes(s):
        t = _trainer(T.node_settings(s, n["name"]))
        out.append({"name": n["name"], "url": n["url"], "key_env": n["key_env"], "remote": n["remote"],
                    "key_set": bool(t.key()), **t.health()})
    return out


def _engine() -> str:
    return (ctx().settings.get("integrations") or {}).get("engine_url") or ""


@bp.get("/api/train")
def train_state():
    """Settings, the trainer's state (up, busy, its current job) and the jobs run so far."""
    s = _settings()
    nodes = _nodes(s)
    chosen = next((n for n in nodes if n["name"] == s["node"]), nodes[0])
    return ok(settings=s, suggested=T.SUGGESTED_BASES, trainer=chosen, nodes=nodes, key_set=chosen["key_set"],
              overseer_token_set=bool(ENV.get(s.get("overseer_token_env") or "", "")),
              jobs=T.recorded(ctx().store))


@bp.put("/api/train/settings")
def train_settings():
    try:
        s = T.clean_settings(body(), ctx().store.get_settings().get(T.SETTINGS_KEY) or {})
    except T.TrainError as e:
        return err(str(e))
    ctx().store.set_setting(T.SETTINGS_KEY, s)
    if s["enabled"]:
        ctx().event("train", f"training allowed on card {s['card']}")
    return ok(settings=s)


def _data(d: dict, s: dict) -> tuple[str, str]:
    """(JSONL text, where it came from) for a start or a preview."""
    src = d.get("source") or "overseer"
    if src == "upload":
        text = d.get("data")
        if not isinstance(text, str) or not text.strip():
            raise T.TrainError("pick a .jsonl file with one conversation per line")
        if len(text.encode()) > T.MAX_DATA_BYTES:
            raise T.TrainError("the file is over 256 MB")
        return text, "uploaded file" + (f" {d.get('filename')}" if d.get("filename") else "")
    if src != "overseer":
        raise T.TrainError("source is overseer or upload")
    try:
        text = T.overseer_data(s, env=ENV)
    except OSError as e:
        raise T.TrainError(f"Overseer isn't answering at {s['overseer_url']} ({e})") from None
    return text, "Overseer" + (f", source {s['overseer_source']}" if s.get("overseer_source") else "")


@bp.post("/api/train/preview")
def train_preview():
    """{source, data?}: how many conversations the run would learn from, before anything starts."""
    s = _settings()
    try:
        text, where = _data(body(), s)
    except T.TrainError as e:
        return err(str(e))
    good, bad = T.count_rows(text)
    return ok(conversations=good, bad_lines=bad, source=where, bytes=len(text.encode()))


@bp.post("/api/train/start")
def train_start():
    """{name, source: overseer|upload, data?, filename?, replace?, node?}: free the card, send the job."""
    c = ctx()
    s = _settings()
    if not s["enabled"]:
        return err("Training is switched off. Turn on Training allowed in Train -> Settings once the card's "
                   "cooling can take hours at full load.", 409)
    d = body()
    name = str(d.get("name") or "").strip()
    if not T.NAME_RE.match(name):
        return err("name: letters, digits, dot, dash and underscore only, like house-faith-1")
    nodes = T.trainer_nodes(s)
    node = next((n for n in nodes if n["name"] == str(d.get("node") or s["node"])), None)
    if node is None:
        return err(f"no training node called {d.get('node') or s['node']}")
    ns = T.node_settings(s, node["name"])
    t = _trainer(ns)
    h = t.health()
    if not h.get("up"):
        return err(h.get("error") or "the trainer isn't answering", 502)
    if h.get("busy"):
        return err(f"{node['name']} is already training; stop that job or wait for it", 409)
    # two trainers on this machine must not end up on the same card
    if not node["remote"]:
        for other in nodes:
            if other["remote"] or other["name"] == node["name"]:
                continue
            busy = _trainer(T.node_settings(s, other["name"])).health()
            if busy.get("busy") and str((busy.get("job") or {}).get("card")) == s["card"]:
                return err(f"{other['name']} is training on card {s['card']}; stop that job or wait for it", 409)
    if not t.key():
        return err(f"No trainer key: set {ns['key_env']} in the Argos container to that trainer's TRAIN_KEY", 400)
    try:
        text, where = _data(d, s)
    except T.TrainError as e:
        return err(str(e))
    good, bad = T.count_rows(text)
    if good == 0:
        return err("no conversations to learn from" + (f" ({bad} lines were not conversations)" if bad else ""))
    freed, note = [], ""
    if s["free_card"] and not node["remote"]:
        try:
            freed = T.free_card(_engine(), s["card"], engine_api.pool_state, engine_api.unload_model)
            if _engine() and not freed:
                note = "no models were on that card"
        except Exception as e:  # noqa: BLE001 - say it and go on: the trainer stops with a plain error if it is full
            note = f"couldn't ask the engine which models are on card {s['card']}: {e}"
    spec = {"name": name, "base_repo": s["base_repo"], "card": s["card"], "data": text, "replace": bool(d.get("replace")),
            "settings": {k: s[k] for k in ("rank", "epochs", "lr", "ctx", "accum", "dtype", "max_temp")}}
    try:
        job = t.start(spec)
    except T.TrainError as e:
        return err(str(e), 409 if "already" in str(e) else 400)
    T.record(c.store, job, source=where, node=node["name"])
    c.event("train", f"training LoRA “{name}” on card {s['card']} from {good} conversations ({where})",
            data={"job": job.get("id"), "freed": freed, "node": node["name"]})
    return ok(job=job, conversations=good, bad_lines=bad, freed=freed, note=note)


@bp.get("/api/train/jobs/<jid>")
def train_job(jid: str):
    """One job, live from the trainer (steps and log). When it has just finished, its LoRA gets a note."""
    c = ctx()
    try:
        job = _trainer(T.node_settings(_settings(), _node_of(jid))).job(jid)
    except T.TrainError as e:
        row = next((j for j in T.recorded(c.store) if j.get("id") == jid), None)
        if row:
            return ok(job={**row, "steps": [], "log": [], "gone": True})
        return err(str(e), 404)
    except OSError as e:
        return err(f"the trainer isn't answering ({e})", 502)
    old = next((j for j in T.recorded(c.store) if j.get("id") == jid), {})
    row = T.record(c.store, job)
    if job.get("state") == "done" and not old.get("noted"):
        _note_lora(job, old.get("source") or "")
        T.record(c.store, job, noted=True)
        c.event("train", f"LoRA “{job.get('name')}” is ready in Models -> LoRAs", data={"job": jid})
    elif job.get("state") in ("failed", "stopped") and old.get("state") != job.get("state"):
        c.event("train", f"training “{job.get('name')}” {job.get('state')}: {job.get('message')}",
                level="warn" if job.get("state") == "failed" else "info", data={"job": jid})
    return ok(job=job, record=row)


def _note_lora(job: dict, source: str) -> None:
    out = (job.get("info") or {}).get("out") or ""
    rel = os.path.join("loras", "house", os.path.basename(out)) if out else ""
    if not rel:
        return
    info = ctx().store.get_settings().get(LORA_INFO_KEY)
    info = dict(info) if isinstance(info, dict) else {}
    entry = dict(info.get(rel) or {})
    entry.setdefault("note", T.lora_note(job, source))
    entry["repo"] = entry.get("repo") or ""
    info[rel] = {k: v for k, v in entry.items() if v}
    ctx().store.set_setting(LORA_INFO_KEY, info)
    forget_scans()
    try:
        if _engine():
            engine_api.rescan(_engine())
    except Exception:  # noqa: BLE001 - the next rescan finds it
        pass


@bp.post("/api/train/jobs/<jid>/stop")
def train_stop(jid: str):
    try:
        r = _trainer(T.node_settings(_settings(), _node_of(jid))).stop(jid)
    except (T.TrainError, OSError) as e:
        return err(str(e), 502)
    return ok(stopping=bool((r or {}).get("ok")))
