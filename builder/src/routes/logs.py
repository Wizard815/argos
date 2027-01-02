"""Long-term logs: events, GPU history, Argos request history."""
from __future__ import annotations

import re
import time

from flask import Blueprint, request

from ..gpu_pick import note_cards
from ..web import body, ctx, err, ok

bp = Blueprint("logs", __name__)
NODE_CARD = re.compile(r"^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}:[A-Za-z0-9_.-]{1,32}$")  # pc2:0, another PC's card

# range -> (seconds, bucket seconds)
RANGES = {"30s": (30, 2), "1m": (60, 2), "2m": (120, 2), "15m": (900, 10), "5m": (300, 5), "10m": (600, 10), "30m": (1800, 15), "1h": (3600, 30), "6h": (6 * 3600, 120), "24h": (86400, 300), "7d": (7 * 86400, 3600),
          "30d": (30 * 86400, 3 * 3600), "90d": (90 * 86400, 86400), "1y": (365 * 86400, 86400)}


@bp.get("/api/events")
def events():
    a = request.args
    since = time.time() - a.get("hours", 0, type=float) * 3600 if a.get("hours") else None
    return ok(events=ctx().store.list_events(kind=a.get("kind") or None, level=a.get("level") or None,
                                             since=since, q=a.get("q") or None,
                                             limit=max(1, min(a.get("limit", 300, type=int), 5000))))


@bp.get("/api/gpu/series")
def gpu_series():
    c = ctx()
    rng = request.args.get("range", "24h")
    if rng not in RANGES:
        return err(f"range must be one of {', '.join(RANGES)}")
    span, bucket = RANGES[rng]
    if request.args.get("live") == "1":  # the page is live: read the GPUs every 2 s while it polls
        c.collector.watch_live()
    since = time.time() - span
    # the page keeps what it has and asks only for what is newer, in buckets of its choosing
    if request.args.get("since"):
        since = max(since, request.args.get("since", type=float) or since)
    bucket = max(1, min(request.args.get("bucket", bucket, type=int), 86400))
    keep_s = int(c.settings.get("telemetry").get("keep_minutes") or 120) * 60
    if span > keep_s:
        # past the raw readings: the hourly summaries, then this hour so far from the raw ones
        bucket = max(bucket, 3600)
        hour = int(time.time() // 3600) * 3600
        rows = [r for r in c.store.gpu_rollup_series(since, bucket) if r["t"] < hour]
        rows += [{**r, "t": hour} for r in c.store.gpu_series(hour, 3600)]
        others = [r for r in c.store.node_gpu_rollup_series(since, bucket) if r["t"] < hour]
        others += [{**r, "t": hour} for r in c.store.node_gpu_series(hour, 3600)]
        source = "hourly"
    else:
        rows, source = c.store.gpu_series(since, bucket), "raw"
        others = c.store.node_gpu_series(since, bucket)
    # a node on this PC (the P4's CUDA node) reads cards this PC already reads itself: counted once, as this PC's
    pc_of, this = node_pcs(c), (gpu_names(c).get(THIS_PC) or "").strip().lower()
    here = lambda m: bool(this) and (pc_of.get(m) or m).strip().lower() == this  # noqa: E731
    others = [r for r in others if not here(r.get("machine") or "")]
    # one list, each card with the PC it is in: "" is this PC, else the node's or peer's name
    rows = [{**r, "machine": ""} for r in rows] + others
    # the other PCs' CPU and RAM, from their nodes' heartbeats (the raw readings only, like this PC's)
    cpu_nodes = [] if source == "hourly" else [r for r in c.store.node_cpu_series(since, bucket) if not here(r["machine"])]
    cpu_models = []  # what runs on the CPU now: Usage shows the CPU while there is any
    url = c.settings.get("integrations")["engine_url"]
    if url:
        from ..integrations import engine_api
        try:
            cpu_models = [m["id"] for m in (engine_api.pool_state(url, timeout=1.0).get("models") or [])
                          if m.get("on_cpu") and m.get("state") != "stopped"]
        except Exception:  # noqa: BLE001 - another router or a busy engine: none known
            pass
    latest = [{**r, "machine": ""} for r in c.store.gpu_latest()] + [r for r in c.store.node_gpu_latest() if not here(r["machine"])]
    return ok(range=rng, bucket=bucket, source=source, rows=rows, latest=latest, machines=machine_names(rows),
              cpu=c.store.cpu_series(since, bucket), cpu_latest=c.store.cpu_latest(), cpu_models=cpu_models,
              cpu_nodes=cpu_nodes, node_pcs=pc_of,
              collector={"source": c.collector.last_source,
                         "enabled": c.settings.get("telemetry")["enabled"]})


@bp.get("/api/gpu/latest")
def gpu_latest():
    """Just the newest reading per GPU: what the header bars need, without the whole series."""
    c = ctx()
    latest = c.store.gpu_latest()
    note_cards(latest)
    cpu = c.store.cpu_latest() or {}
    fresh = cpu.get("ts") and time.time() - cpu["ts"] < 60
    try:  # edge, junction and memory temperature per card, read now (rocm-smi, else sysfs)
        from ..telemetry import gpu_sensors
        sensors = {str(k): v for k, v in gpu_sensors().items()}
    except Exception:  # noqa: BLE001 - the header shows the stored temperature then
        sensors = {}
    others = c.store.node_gpu_latest()
    names = gpu_names(c)
    pc_of = node_pcs(c)
    this = (names.get("@this") or "").strip().lower()
    machines = []  # the other PCs, each with its cards, for the header's per-PC groups
    for r in others:
        pc = pc_of.get(r["machine"]) or r["machine"]
        if this and pc.lower() == this:
            continue  # a node on this PC (the P4's CUDA node): its cards are already in this PC's own readings
        group = next((m for m in machines if m["name"].lower() == pc.lower()), None)
        if group is None:
            group = {"name": pc, "gpus": []}
            machines.append(group)
        group["gpus"].append(r)
    from .. import places
    return ok(latest=latest, sensors=sensors, names=names, machines=machines,
              places=places.now(c.store, c.settings.get("integrations").get("engine_url") or ""),
              cpu={"power_w": cpu.get("power_w") if fresh else None, "util": cpu.get("util") if fresh else None,
                   "models": list(c.schedule_state.get("cpu_models") or [])})


def machine_names(rows: list[dict]) -> list[str]:
    """The PCs in a series: this one ("") first, then the others by name."""
    return sorted({r.get("machine") or "" for r in rows}, key=lambda m: (m != "", m))


GPU_NAMES_KEY = "_gpu_names"  # {"<gpu number>": "the name you gave it"}: the header shows it instead of GPU<n>
THIS_PC = "@this"  # in the same names: what to call the PC this Argos runs on ("This PC" when unset)


def node_pcs(c) -> dict:
    """Each GPU node's PC, as the node names it (ARGOS_NODE_PC; a bare container id names none), cached a minute."""
    import re
    url = c.settings.get("integrations").get("engine_url") or ""
    cached = c.export_state.get("_node_pcs")
    if cached and cached["url"] == url and time.time() - cached["at"] < 60:
        return cached["value"]
    value = {}
    if url:
        try:
            from ..integrations import engine_api
            for n in engine_api.nodes(url, timeout=1.5).get("nodes") or []:
                host = str(n.get("host") or "")
                if host and not re.fullmatch(r"[0-9a-f]{12}", host):
                    value[str(n.get("name"))] = host
        except Exception:  # noqa: BLE001 - the engine did not answer: each node is its own PC this time
            pass
    c.export_state["_node_pcs"] = {"at": time.time(), "url": url, "value": value}
    return value


def gpu_names(c) -> dict:
    names = c.store.get_settings().get(GPU_NAMES_KEY) or {}
    return {str(k): str(v) for k, v in names.items() if str(v).strip()} if isinstance(names, dict) else {}


@bp.put("/api/gpu/names")
def gpu_names_set():
    """Your own names for the cards: {"names": {"0": "MI50 A", "2": "P4"}}. An empty name goes back to GPU<n>.
    "pc2:0" names another PC's card; "@this" names this PC (Schedule shows "This PC" without one)."""
    c, d = ctx(), body()
    given = d.get("names")
    if not isinstance(given, dict):
        return err('send {"names": {"<gpu number>": "<name>"}}')
    names = gpu_names(c)
    for k, v in given.items():
        k = str(k)
        if k.isdigit():
            k = str(int(k))
        elif k != THIS_PC and not NODE_CARD.match(k):
            return err(f"{k!r} is not a GPU number, or <pc>:<gpu id> for another PC's card")
        v = str(v or "").strip()[:24]
        if "\n" in v or "\r" in v:
            return err("a name is one line")
        if v:
            names[k] = v
        else:
            names.pop(k, None)
    c.store.set_setting(GPU_NAMES_KEY, names)
    from .. import places
    places.forget()
    return ok(names=names)


@bp.get("/api/debug/threads")
def debug_threads():
    """What every thread is doing and how much CPU it has used: for finding the one that keeps the process busy.
    Only answers from the machine the app runs on (docker exec ... curl), never from the network."""
    import sys
    import threading
    import traceback
    if request.remote_addr not in ("127.0.0.1", "::1"):
        return err("this is only for the machine the app runs on", 403)
    ticks = float(__import__("os").sysconf("SC_CLK_TCK"))
    names = {t.ident: t for t in threading.enumerate()}
    out = []
    for ident, frame in sys._current_frames().items():
        t = names.get(ident)
        cpu = None
        try:
            with open(f"/proc/self/task/{t.native_id}/stat") as fh:
                f = fh.read().rsplit(")", 1)[1].split()
                cpu = round((int(f[11]) + int(f[12])) / ticks, 1)  # utime + stime, seconds
        except (OSError, AttributeError, IndexError, ValueError):
            pass
        out.append({"thread": t.name if t else str(ident), "cpu_s": cpu,
                    "stack": [f"{fs.filename.split('/src/')[-1]}:{fs.lineno} {fs.name}" for fs in traceback.extract_stack(frame)][-8:]})
    out.sort(key=lambda x: -(x["cpu_s"] or 0))
    return ok(threads=out)


@bp.get("/api/requests/recent")
def requests_recent():
    """The newest requests, live from the engine (the store's copy when the engine is not there), and how
    many each model is working on right now."""
    from ..integrations import engine_api
    from ..telemetry import recent_requests
    c = ctx()
    limit = max(1, min(request.args.get("limit", 25, type=int), 200))
    url = c.settings.get("integrations")["engine_url"]
    in_flight, running_now = {}, []
    try:
        rows, source = (recent_requests(url, limit), "engine") if url else (c.store.list_requests(limit=limit), "stored")
        if url:
            pool = engine_api.pool_state(url)
            in_flight = {m["id"]: m["in_flight"] for m in pool.get("models") or [] if m.get("in_flight")}
            try:  # still running: shown while they work. An older engine has none to say
                running_now = engine_api.inflight(url)
            except Exception:  # noqa: BLE001
                running_now = []
    except Exception:  # noqa: BLE001 - fall back to what was synced
        rows, source = c.store.list_requests(limit=limit), "stored"
    return ok(requests=rows, in_flight=in_flight, running=running_now, source=source, at=time.time())


@bp.post("/api/requests/<inflight_id>/next")
def request_next(inflight_id):
    """A waiting request goes first (Schedule -> Live)."""
    from ..integrations import engine_api
    url = ctx().settings.get("integrations")["engine_url"]
    if not url:
        return err("the engine is not running")
    try:
        engine_api.request_next(url, inflight_id)
    except Exception as exc:  # noqa: BLE001
        code = getattr(exc, "code", 0)
        return err("that request is not waiting any more" if code == 404 else f"the engine refused: {exc}", 404 if code == 404 else 502)
    return ok()


@bp.post("/api/requests/<inflight_id>/<action>")
def request_action(inflight_id, action):
    """Cancel a request, or hold or release one waiting for a model to load (Schedule -> Live)."""
    from ..integrations import engine_api
    if action not in ("cancel", "hold", "release"):
        return err("action is cancel, hold or release", 404)
    url = ctx().settings.get("integrations")["engine_url"]
    if not url:
        return err("the engine is not running")
    try:
        if action == "cancel":
            engine_api.request_cancel(url, inflight_id)
        else:
            engine_api.request_hold(url, inflight_id, action == "hold")
    except Exception as exc:  # noqa: BLE001
        code = getattr(exc, "code", 0)
        return err("that request is not running any more" if code == 404 else f"the engine refused: {exc}", 404 if code == 404 else 502)
    return ok()


@bp.get("/api/usage")
def usage_summary():
    """Totals, per model, per app and a timeline of requests over ``range`` (the Usage page)."""
    from ..usage import summarize
    a = request.args
    span = RANGES.get(a.get("range", "24h"), RANGES["24h"])[0]
    now = time.time()
    rows = ctx().store.list_requests(since=now - span, limit=100000)
    return ok(range=a.get("range", "24h"), **summarize(rows, now - span, now))


@bp.get("/api/requests")
def requests_list():
    a = request.args
    since = time.time() - RANGES.get(a.get("range", "24h"), RANGES["24h"])[0]
    return ok(requests=ctx().store.list_requests(model=a.get("model") or None, since=since,
                                                 limit=max(1, min(a.get("limit", 300, type=int), 5000))),
              stats=ctx().store.request_stats(since))


# ----- what is really on the GPUs ------------------------------------------------------
def _gpu_listing() -> dict:
    from .. import others_vram
    c = ctx()
    out = gpu_listing_for(c)
    try:  # name the memory the runners outside Argos hold (Engines -> Others)
        others_vram.measure(c.runners, c.servers, out)
    except Exception:  # noqa: BLE001 - the list is still useful without it
        pass
    return out


def gpu_listing_for(c) -> dict:
    """Every GPU process, tagged with the engine model or launch that owns it. Needs no request."""
    from .. import gpu_procs
    from ..integrations import engine_api
    running, pool = [], []
    url = c.settings.get("integrations")["engine_url"]
    if url:
        try:
            running = engine_api.running(url)
        except Exception:  # noqa: BLE001 - the list is still useful without owners
            pass
        try:  # sizes and cards: what names a model the engine started in another container
            pool = engine_api.pool_state(url).get("models") or []
        except Exception:  # noqa: BLE001
            pass
    launches = [{"port": r.port, "running": r.running, "profile_name": r.profile_name, "base_model": r.base_model,
                 "launch_id": r.launch_id} for r in c.runner.list()]
    from .. import training_live
    out = training_live.claim(gpu_procs.listing(running, launches, pool), training_live.on_cards(c.store))
    from .. import places
    names, local = places.now(c.store, url), c.store.gpu_latest()
    for p in out.get("processes") or []:
        p["where"] = places.process_where(p.get("gpu"), names, local)
    return out


@bp.get("/api/gpu/processes")
def gpu_processes():
    return ok(**_gpu_listing())


@bp.get("/api/gpu/processes/<int:pid>")
def gpu_process_watch(pid):
    """One process in detail: what it is, what started it, what it serves and whether it is busy. Read only."""
    from .. import gpu_procs
    row = next((p for p in _gpu_listing()["processes"] if p["pid"] == pid or p.get("host_pid") == pid), None)
    if row is None:
        return err("that process is not using a GPU any more", 404)
    return ok(process=gpu_procs.watch(row["pid"], row))


@bp.post("/api/gpu/processes/<int:pid>/kill")
def gpu_process_kill(pid):
    """Stop a process that is using a GPU. One the engine owns must be unloaded from Schedule instead,
    unless ``force`` says otherwise: killing it behind the engine's back leaves the engine thinking it runs."""
    from .. import gpu_procs
    from ..web import body
    data = _gpu_listing()
    row = next((p for p in data["processes"] if p["pid"] == pid), None)
    if row is None:
        return err("that process is not using a GPU as far as this app can see", 404)
    b = body()
    if b.get("dry_run"):  # say what would happen, touch nothing
        return ok(dry_run=True, **gpu_procs.kill_plan(pid, row, bool(b.get("hard"))))
    if not row.get("visible", True) and (row.get("owner") or "").startswith("model "):
        return err(f"{row['owner']} is loaded by the engine in another container: unload it from Schedule → Live", 409)
    if not row.get("visible", True):
        # its number is the host's; inside this container the same number can be another process entirely
        return err(f"PID {pid} is outside this container, so Argos cannot stop it. On the host: kill {row.get('host_pid', pid)} "
                   "(or give Argos the host's PID namespace, pid: host)", 409)
    if (row.get("owner") or "").startswith("model ") and not b.get("force"):
        return err(f"{row['owner']} is loaded by the engine: unload it from Schedule → Live instead", 409)
    try:
        result = gpu_procs.kill(pid, {p["pid"] for p in data["processes"]}, bool(b.get("hard")))
    except PermissionError as exc:
        return err(str(exc), 403)
    except OSError as exc:
        return err(f"could not stop it: {exc}", 500)
    ctx().event("launch", f"{result}: PID {pid} ({row['name']}), which held {row['vram_gib'] or '?'} GiB of GPU memory",
                level="warn", data={"pid": pid})
    return ok(result=result)


# ----- Logs -> Saved runs: engine output on persistent disk (runlogs.py, the engine's internal/enginelog) -----
@bp.get("/api/runlogs")
def runlogs_list():
    """The kept logs, by set: model runs, benchmarks, checklist runs (newest first)."""
    from .. import runlogs
    return ok(dir=runlogs.root(), keep=runlogs.keep(), labels=runlogs.LABELS, logs=runlogs.list_logs())


@bp.get("/api/runlogs/<category>/<name>")
def runlogs_read(category, name):
    """One log as text: ``?tail=<bytes>`` for its end (with its header), ``?download=1`` for the whole file."""
    from flask import abort, current_app
    from .. import runlogs
    path = runlogs.file_path(category, name)
    if not path:
        abort(404)
    if request.args.get("download") == "1":
        # the file may still grow (a running engine): send it as it is now, to that length
        import os
        size = os.path.getsize(path)

        def chunks():
            left = size
            with open(path, "rb") as f:
                while left > 0:
                    b = f.read(min(left, 1 << 20))
                    if not b:
                        return
                    left -= len(b)
                    yield b
        return current_app.response_class(chunks(), mimetype="text/plain", headers={
            "Content-Disposition": f'attachment; filename="argos-{category}-{name}"', "Content-Length": str(size),
            "Cache-Control": "no-store"})
    tail = max(0, min(request.args.get("tail", 0, type=int), 64 << 20))
    try:
        text = runlogs.read(path, tail)
    except OSError:
        abort(404)
    from .core import ANSI
    return current_app.response_class(ANSI.sub("", text), mimetype="text/plain", headers={"Cache-Control": "no-store"})
