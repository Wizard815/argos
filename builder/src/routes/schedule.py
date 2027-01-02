"""Scheduling: the plan, a simulator, VRAM measuring, and the live pool. Saving the plan applies it to the engine."""
from __future__ import annotations

import os
import time
from typing import Optional

from flask import Blueprint, request

from .. import training_live
from ..telemetry import recent_requests
from ..always import apply_always
from ..command import parse_command
from ..integrations import engine_api
from ..library import scan_models
from .. import scheduler
from ..scheduler import (DEFAULT_PLAN, Engine, PlanError, clean_plan, effective_size, engine_file, render_fragment, simulate,
                         write_fragment)
from ..schedule_rows import build_rows, plan_sizes
from ..web import body, check_id, ctx, err, ok
from . import core

from ..model_procs import ModelProcs
bp = Blueprint("schedule", __name__)
APPLY_CHECK_S = 300  # how often the background tick re-checks the engine's copy (it scans the library)
APPLY_RETRY_S = 60   # ...and how often while models are left out because the engine does not list them yet
KNOWN_TTL_S = 30


# ----- shared pieces -----------------------------------------------------------------
def known_ids() -> tuple[Optional[set[str]], str]:
    """Model ids the engine lists at /v1/models, or (None, "") when it cannot be asked.

    Only the live list is trusted: the engine makes models from files and from profiles itself, so
    they are not in its config file. Without it nothing is filtered. Cached for a few seconds because
    this is an HTTP call and the Schedule view loads often.
    """
    c = ctx()
    url = c.settings.get("integrations")["engine_url"]
    cached = c.schedule_state.get("_known")
    if cached and cached["key"] == url and time.time() - cached["at"] < KNOWN_TTL_S:
        return cached["value"]
    value: tuple[Optional[set[str]], str] = (None, "")
    if url:
        try:
            ids = engine_api.model_ids(url)
            # profile variants are left out of /v1/models but the pool plans them, so its list counts too;
            # trusting /v1/models alone marked every profile "not in the engine" and sent it no size
            try:
                ids |= {str(m["id"]) for m in engine_api.pool_state(url).get("models") or [] if m.get("id")}
            except Exception:  # noqa: BLE001 - another router: /v1/models is all there is
                pass
            value = (ids, "live")
        except Exception:  # noqa: BLE001 - the Live view and Integrations page show connection problems
            pass
    c.schedule_state["_known"] = {"at": time.time(), "key": url, "value": value}
    return value


def cpu_fallback_models() -> list[str]:
    """The assistant's models whose fallback is to run on the CPU themselves when the GPUs are full (Settings ->
    Assistant: "When the GPUs are full" for the chat, escalation and embedding models)."""
    c = ctx()
    st, a = c.settings, c.assistant
    out = []
    if st.get("assistant").get("mode", "engine") == "engine":
        if a.fallback("chat") == "same":
            out.append(st.get("assistant").get("model") or "")
        if a.fallback("escalate") == "same":
            out.append(st.get("assistant").get("escalate_model") or "")
    m = st.get("memory")
    if m.get("enabled") and not (m.get("endpoint") or "").strip() and a.fallback("embed") == "same":
        out.append(m.get("model") or "")  # blank endpoint = the engine's own /v1
    return [x for x in out if x]


def compute(plan: Optional[dict] = None) -> dict:
    c = ctx()
    plan = plan or c.plans.get()
    known, known_from = known_ids()
    core._custom_cache()
    library = scan_models(c.settings.get("paths")["models_dir"])
    presets = core.cookbook_state()["presets"]
    rows, commands = build_rows(library, presets, plan, c.settings.get("prefab"), known)
    sizes = plan_sizes(rows)
    # a model the engine serves that has no row here (not in the library, no profile) still gets its
    # measured size, otherwise the engine keeps its own rougher guess for it
    for mid, m in plan["measured"].items():
        if mid not in sizes and m.get("gib"):
            sizes[mid] = m["gib"]
    text, skipped = render_fragment(plan, sizes, known, cpu_fallback_models())
    return {"plan": plan, "rows": rows, "commands": commands, "sizes": sizes, "fragment": text,
            "skipped": skipped, "known_from": known_from}


def detected_cards() -> list[dict]:
    """The GPUs the telemetry has seen, with their VRAM in GiB."""
    return [{"gpu": g["gpu"], "name": g.get("name") or f"GPU {g['gpu']}",
             "total_gib": round((g.get("mem_total_mb") or 0) / 1024, 2)} for g in ctx().store.gpu_latest()]


def apply_plan(force: bool = True, data: Optional[dict] = None) -> None:
    """Give the plan to the engine: write its routing block into the engine's config folder, which the engine
    watches. Called on every save and profile change; the background tick passes force=False.

    ``data`` is a compute() result the caller already has, to avoid scanning the library twice.
    """
    c = ctx()
    path = engine_file()
    if not path:
        return
    plan = data["plan"] if data else c.plans.get()
    wait = APPLY_RETRY_S if c.schedule_state.get("_retry") else APPLY_CHECK_S
    if not force and time.time() - c.schedule_state.get("_checked", 0.0) < wait:
        return
    c.schedule_state["_checked"] = time.time()
    try:
        data = data or compute(plan)
        c.schedule_state["_retry"] = bool(data["skipped"])  # a new profile reaches the engine within its refresh
        if write_fragment(path, data["fragment"]):
            c.schedule_state.update(written_at=time.time(), error="")
            c.event("schedule", "applied the scheduling plan to the engine",
                    data={"models": len(data["sizes"]), "skipped": data["skipped"], "file": path})
        c.schedule_state.update(error="")
    except OSError as exc:
        if c.schedule_state.get("error") != str(exc):
            c.event("schedule", f"could not apply the plan to the engine ({path}): {exc}", level="error")
        c.schedule_state.update(error=str(exc))


def _payload(data: dict) -> dict:
    c = ctx()
    return {"plan": data["plan"], "rows": data["rows"], "fragment": data["fragment"], "skipped": data["skipped"],
            "known_from": data["known_from"], "detected_cards": detected_cards(),
            # the rules' defaults, for Plan's "Reset to defaults" (not the cards, sizes or model lists)
            "defaults": {k: v for k, v in DEFAULT_PLAN.items() if not isinstance(v, (list, dict)) and k != "enabled"},
            "applied": {"connected": bool(engine_file()), "at": c.schedule_state.get("written_at"),
                        "error": c.schedule_state.get("error", "")},
            "live_configured": bool(c.settings.get("integrations")["engine_url"])}


# ----- plan --------------------------------------------------------------------------
@bp.get("/api/schedule")
def schedule_get():
    return ok(**_payload(compute()))


@bp.put("/api/schedule")
def schedule_put():
    c = ctx()
    try:
        c.plans.update(body())
    except PlanError as exc:
        return err(str(exc))
    c.event("schedule", "saved the scheduling plan")
    data = compute()
    apply_plan(data=data)
    return ok(**_payload(data))


# ----- simulator ---------------------------------------------------------------------
@bp.post("/api/schedule/simulate")
def schedule_simulate():
    """Run steps through the same rules the pool router uses. ``plan`` overrides the saved plan for this run."""
    c, d = ctx(), body()
    steps = d.get("steps")
    if not isinstance(steps, list) or not steps or not all(isinstance(s, dict) for s in steps):
        return err("steps must be a non-empty list of {op, model}")
    if len(steps) > 200:
        return err("at most 200 steps")
    try:
        plan = {**c.plans.get(), **clean_plan(d.get("plan") or {})}
        overrides = {str(k): float(v) for k, v in (d.get("sizes") or {}).items()}
    except (PlanError, TypeError, ValueError) as exc:
        return err(str(exc))
    url = c.settings.get("integrations").get("engine_url") or ""
    saved = c.plans.get()
    # draft card sizes or placement mode are the builder's own question: the engine plans with its real cards
    own_cards = plan["cards"] != saved["cards"] or plan["placement"] != saved["placement"]
    if url and not own_cards:
        # the engine's own router: node picks, node cards, CPU models and eviction exactly as a real swap
        engine_overrides = {"reserve_gib": scheduler.reserve_gib(plan), "protect_seconds": plan["protect_seconds"],
                            "persistent": list(plan["persistent"]),
                            "sizes": {**{k: float(v) for k, v in plan["sizes"].items()}, **overrides},
                            "live": bool(d.get("live"))}  # start from what is loaded now
        try:
            results = engine_api.simulate(url, [{"op": s.get("op"), "model": (s.get("model") or "").strip(),
                                                 "minutes": float(s.get("minutes") or 0)} for s in steps],
                                          engine_overrides)
            first = results[0]["state"] if results else {}
            return ok(results=results, source="engine",
                      cards=[{"id": x["id"], "node": x.get("node") or "", "cap_gib": x["cap_gib"]}
                             for x in first.get("cards") or []],
                      budget_gib=first.get("budget_gib", 0), placement=bool(first.get("cards")), unknown=[])
        except Exception:  # noqa: BLE001 - an older engine or another router: the builder's own copy below
            pass
    data = compute(plan)
    sizes = {r["id"]: r["effective_gib"] for r in data["rows"]}
    sizes.update(plan["sizes"])  # models Argos has that this app has no file or profile for
    for mid, m in plan["measured"].items():
        sizes.setdefault(mid, m["gib"])
    sizes.update(overrides)
    cards = [x["total_gib"] for x in detected_cards()]
    if not plan["cards"] and not cards:
        return err("no cards: set the card sizes in the plan, or let the GPU telemetry see them first")
    eng = Engine(plan, sizes, detected_gib=cards)
    measured = {k: v["load_seconds"] for k, v in plan["measured"].items() if v.get("load_seconds")}
    return ok(results=simulate(eng, steps, measured), source="builder", cards=[{"id": i, "cap_gib": round(cap, 2)}
                                                              for i, cap in eng.cards],
              budget_gib=round(eng.budget, 2), placement=bool(eng.cards),
              unknown=[m for m in sizes if not sizes[m]][:50])


def replay_steps(rows: list[dict], since: float, gap_s: float = 60.0, max_steps: int = 480) -> tuple[list[dict], dict]:
    """Real requests as simulator steps. Back-to-back requests to one model (less than ``gap_s`` apart) are one
    busy stretch, so an hour of embeddings is a few steps, not thousands: each stretch is a request when it
    starts and a finish when it ends, with waits for the time between. Returns the steps and what went in."""
    spans: dict[str, list[list[float]]] = {}
    n = 0
    for r in sorted((r for r in rows if r.get("model") and r.get("ts") and r["ts"] >= since), key=lambda r: r["ts"]):
        start, end = float(r["ts"]), float(r["ts"]) + max(float(r.get("duration_ms") or 0) / 1000, 0.5)
        n += 1
        mine = spans.setdefault(r["model"], [])
        if mine and start - mine[-1][1] < gap_s:
            mine[-1][1] = max(mine[-1][1], end)
        else:
            mine.append([start, end])
    events = sorted([(a, "request", m) for m, ss in spans.items() for a, _ in ss] +
                    [(b, "finish", m) for m, ss in spans.items() for _, b in ss], key=lambda e: (e[0], e[1] != "finish"))
    steps: list[dict] = []
    clock = since
    for t, op, model in events:
        if t - clock >= 30:
            steps.append({"op": "wait", "minutes": round((t - clock) / 60, 2)})
        clock = max(clock, t)
        steps.append({"op": op, "model": model})
    trimmed = len(steps) > max_steps
    return steps[:max_steps], {"requests": n, "stretches": sum(len(v) for v in spans.values()),
                               "models": sorted(spans), "trimmed": trimmed}


def _sim_summary(results: list[dict]) -> dict:
    loads = [r for r in results if r.get("result") == "loaded"]
    return {"loads": len(loads), "evictions": sum(len(r.get("evicted") or []) for r in results),
            "waits": sum(1 for r in results if r.get("result") == "queued"),
            "load_seconds": round(sum(r.get("load_seconds") or 0 for r in loads), 1),
            "on_cpu": sum(1 for r in loads if r.get("on_cpu"))}


@bp.post("/api/schedule/replay")
def schedule_replay():
    """Replay the engine's real requests from the last ``minutes`` through its own pool router, twice: with the
    saved plan, and with ``plan`` (the Plan tab as it is now) when given. Nothing loads."""
    from ..telemetry import fetch_activity
    c, d = ctx(), body()
    url = c.settings.get("integrations").get("engine_url") or ""
    if not url:
        return err("the engine is not connected: replay needs its request history and its router")
    try:
        minutes = max(1.0, min(float(d.get("minutes") or 60), 24 * 60))
        draft = {**c.plans.get(), **clean_plan(d.get("plan") or {})}
    except (PlanError, TypeError, ValueError) as exc:
        return err(str(exc))
    since = time.time() - minutes * 60
    rows: list[dict] = []
    try:
        page = fetch_activity(url, 0, limit=999, order="desc")
        rows = page
        # older pages until the window is covered (the engine keeps a few thousand)
        while page and min(r["ts"] or 0 for r in page) > since and len(rows) < 20000:
            low = min(r["source_id"] for r in page if r.get("source_id"))
            page = [r for r in fetch_activity(url, max(low - 1000, 0), limit=999, order="asc") if r["source_id"] < low]
            if not page:
                break
            rows += page
    except Exception as exc:  # noqa: BLE001
        return err(f"could not read the engine's requests: {exc}", 502)
    steps, info = replay_steps(rows, since)
    if not steps:
        return ok(info=info, steps=0, saved=None, draft=None, note=f"No requests in the last {minutes:g} minutes.")
    def run(plan):
        ov = {"reserve_gib": scheduler.reserve_gib(plan), "protect_seconds": plan["protect_seconds"], "persistent": list(plan["persistent"]),
              "sizes": {k: float(v) for k, v in plan["sizes"].items()}}
        res = engine_api.simulate(url, steps, ov, timeout=60)
        return {"summary": _sim_summary(res), "results": res}
    try:
        saved = run(c.plans.get())
        changed = d.get("plan") is not None
        other = run(draft) if changed else None
    except Exception as exc:  # noqa: BLE001
        return err(f"the engine could not simulate: {exc}", 502)
    return ok(info=info, steps=len(steps), saved=saved, draft=other, minutes=minutes)


# ----- measure -----------------------------------------------------------------------
@bp.post("/api/schedule/measure")
def measure_start():
    c, d = ctx(), body()
    row_id = (d.get("id") or "").strip()
    data = compute()
    command = data["commands"].get(row_id)
    if not command:
        return err("unknown model: save it as a profile or put the file in the models folder first", 404)
    try:
        parse_command(command)
        timeout = max(10.0, min(float(d.get("timeout_s", 900)), 3600.0))
    except (ValueError, TypeError) as exc:
        return err(str(exc))
    if any(j["state"] in ("queued", "baseline", "loading", "settling") for j in c.measurer.jobs.values()):
        return err("a measurement is already running; wait for it or cancel it", 409)
    always = c.settings.get("always")
    command = apply_always(command, always if always["on_launch"] else {})[0]  # env presets either way
    job = c.measurer.start(command, row_id, label=row_id, timeout_s=timeout,
                           settle_s=float(d.get("settle_s", 6.0)))
    return ok(job=c.measurer.get(job))


@bp.get("/api/schedule/measure/<job_id>")
def measure_status(job_id):
    job = ctx().measurer.get(check_id(job_id))
    return ok(job=job) if job else err("not found", 404)


@bp.post("/api/schedule/measure/<job_id>/cancel")
def measure_cancel(job_id):
    return ok(cancelled=ctx().measurer.cancel(check_id(job_id)))


@bp.post("/api/schedule/measured/<path:model_id>/use")
def measure_use(model_id):
    """Copy a measurement into the plan as a size set by hand."""
    c = ctx()
    plan = c.plans.get()
    m = plan["measured"].get(model_id)
    if not m:
        return err("nothing measured for this model", 404)
    c.plans.update({"sizes": {**plan["sizes"], model_id: m["gib"]}})
    data = compute()
    apply_plan(data=data)
    return ok(**_payload(data))


# ----- live --------------------------------------------------------------------------
@bp.get("/api/schedule/live")
def schedule_live():
    """The engine's /api/pool, passed through so the browser needs no access to the engine."""
    url = ctx().settings.get("integrations")["engine_url"]
    if not url:
        return ok(connected=False, error="the engine is not running", pool=None)
    took: dict[str, float] = {}  # seconds each part took: the page shows the total, and the slowest on hover
    t0 = time.monotonic()

    def lap(name: str, since: float) -> float:
        now = time.monotonic()
        took[name] = round(now - since, 3)
        return now

    try:
        t = time.monotonic()
        real = {str(g["gpu"]): round((g.get("mem_used_mb") or 0) / 1024, 2) for g in ctx().store.gpu_latest()}
        activity = [{"ts": e["ts"], "level": e["level"], "message": e["message"]}
                    for e in ctx().store.list_events(kind="schedule", limit=40)]
        t = lap("database", t)
        runners = {}
        try:  # which runner serves each model; anything not listed is llama.cpp
            runners = {mid: e.get("metadata", {}).get("argos", {}) for mid, e in ctx().runners.entries().items()}
        except Exception:  # noqa: BLE001 - the column falls back to llama.cpp
            pass
        t = lap("runners", t)
        try:  # the requests the GPUs are working on, newest first, straight from the engine
            requests = recent_requests(url, max(1, min(request.args.get("requests", 25, type=int), 200)))
        except Exception:  # noqa: BLE001 - the feed is empty rather than the page broken
            requests = []
        t = lap("requests", t)
        gone: list = []
        try:  # and the ones still running, so they show while they work, not once they finish
            running_now, gone = engine_api.inflight_and_gone(url)
        except Exception:  # noqa: BLE001
            running_now = []
        t = lap("running requests", t)
        pool = engine_api.pool_state(url)
        t = lap("engine pool", t)
        procs, proc_errors, launched = {}, {}, []
        if any(m.get("on_cpu") and m.get("state") != "stopped" for m in pool.get("models") or []):
            try:  # what each model on the CPU really uses: its own process's RAM and cores busy
                launched = _with_launch_env(url, engine_api.running(url))
                procs = _model_procs.sample(launched)
                proc_errors = dict(_model_procs.errors)
            except Exception as exc:  # noqa: BLE001 - the card shows the estimate then
                procs, proc_errors = {}, {"*": f"could not read the processes: {exc}"}
            t = lap("CPU model processes", t)
        try:  # which PC each card, model and request is on: this one, a GPU node, or a peer
            from ..live_pcs import machines
            from .logs import gpu_names
            pcs = machines(ctx(), url, gpu_names(ctx()))
        except Exception:  # noqa: BLE001 - the page labels by card id alone then
            pcs = None
        cpu_pcs = cpu_model_pcs(launched, (pcs or {}).get("nodes") or [],
                                {m.get("id") for m in pool.get("models") or [] if m.get("on_cpu")})
        t = lap("PCs", t)
        took["total"] = round(time.monotonic() - t0, 3)
        return ok(connected=True, error="", pool=pool, at=time.time(), real_gib=real, activity=activity, machines=pcs,
                  cpu=ctx().store.cpu_latest(), procs=procs, proc_errors=proc_errors, embedder=_embedder_now(),
                  runners=runners, requests=requests, running=running_now, gone=gone, took=took, cpu_pcs=cpu_pcs,
                  blocked=engine_api.blocked_models(url), training=training_live.on_cards(ctx().store))
    except Exception as exc:  # noqa: BLE001
        return ok(connected=False, error=str(exc), pool=None, took={"total": round(time.monotonic() - t0, 3)})


def cpu_model_pcs(running: list[dict], nodes: list[dict], on_cpu: set) -> dict[str, str]:
    """{model: PC} for the models on the CPU of another PC. The engine says only "on the CPU", and means its own:
    one started over SSH (remote-llama codebox ..., remote-llama root@host ...) runs on that host's CPU instead.
    The launch's ARGOS_PC names the PC; else the wrapper's backend or host, when a GPU node or its PC has that
    name. A model left out runs on this PC."""
    names: dict[str, str] = {}
    for n in nodes:
        pc = str(n.get("pc") or n.get("name") or "")
        for k in (n.get("pc"), n.get("name")):
            if k:
                names.setdefault(str(k).lower(), pc)
    out: dict[str, str] = {}
    for r in running:
        model = r.get("model")
        if model not in on_cpu:
            continue
        env = dict(str(e).partition("=")[::2] for e in r.get("env") or [])
        if env.get("ARGOS_PC"):
            out[model] = env["ARGOS_PC"]
            continue
        try:
            pc = parse_command(r.get("cmd") or "")
        except ValueError:
            continue
        if os.path.basename(pc.program or "") not in ("remote-llama", "docker-llama") or not pc.args or pc.args[0].flag:
            continue
        target = (pc.args[0].value or "").split("@")[-1].split(":")[0].lower()
        if target in names:
            out[model] = names[target]
    return out


@bp.get("/api/schedule/status")
def schedule_status():
    """One small answer for apps that plan their own calls (T.I.T.A.N, FAITH, a script): what is loaded or loading,
    which app is using each model right now, what waits, what is kept loaded, and who called in the last minutes.

    ?minutes=10 sets how far back ``recent`` looks (1 to 1440). An API key reads it with scheduler access "read"
    (the default). To act on it: POST /api/schedule/live/<model>/load|unload|keep and /api/inflight/<id>/hold|next
    need "control"; X-Argos-Priority on a model request needs nothing for low and "control" for high."""
    from .. import callers as callers_mod
    c = ctx()
    minutes = max(1.0, min(request.args.get("minutes", 10, type=float) or 10, 1440.0))
    plan = c.plans.get()
    kept, one = set(plan.get("persistent") or []), set(plan.get("one_at_a_time") or [])
    since = time.time() - minutes * 60
    recent = c.store._q(
        "SELECT COALESCE(NULLIF(app, ''), NULLIF(key_name, ''), addr) AS who, model, COUNT(*) AS calls, MAX(ts) AS last_at,"
        " SUM(CASE WHEN status >= 400 THEN 1 ELSE 0 END) AS refused FROM model_callers WHERE ts >= ? AND model != ''"
        " GROUP BY who, model ORDER BY last_at DESC LIMIT 100", (since,))
    out = {"at": time.time(), "serving": callers_mod.serving(c.store)["on"], "pool": False, "models": [], "requests": [],
           "queue": [], "loading": [], "recent": recent, "minutes": minutes}
    url = c.settings.get("integrations").get("engine_url") or ""
    if not url:
        return ok(connected=False, error="the engine is not running", **out)
    try:
        running = engine_api.running(url)
        requests = engine_api.inflight_by_app(url)
    except Exception as exc:  # noqa: BLE001
        return ok(connected=False, error=f"could not reach the engine: {exc}", **out)
    try:
        pool = engine_api.pool_state(url)
    except Exception:  # noqa: BLE001 - without the pool there is still /running
        pool = {}
    by_model: dict[str, list[dict]] = {}
    for r in requests:
        by_model.setdefault(r["model"], []).append(r)
    rows: dict[str, dict] = {}
    for m in running:
        rows[m["model"]] = {"id": m["model"], "state": m.get("state") or "", "kept": m["model"] in kept}
    if pool.get("enabled"):
        out["pool"] = True
        for m in pool.get("models") or []:
            if m.get("state") in (None, "", "stopped") and m.get("id") not in by_model:
                continue
            row = rows.setdefault(m["id"], {"id": m["id"], "state": m.get("state") or "", "kept": m["id"] in kept})
            row.update(kept=bool(m.get("persistent")) or row["kept"], recently_used=bool(m.get("protected")),
                       last_used=m.get("last_used"), load_seconds=m.get("load_seconds") or 0, cards=m.get("cards") or [])
        out["queue"] = [{"model": q.get("model"), "position": q.get("position"), "waited_seconds": q.get("waited_seconds")}
                        for q in pool.get("queue") or []]
        out["loading"] = [{"model": w.get("model"), "unloading": w.get("evict") or [], "waiting": w.get("waiters") or 0,
                           "seconds": w.get("elapsed_seconds") or 0} for w in pool.get("swaps") or []]
    for mid, row in rows.items():
        mine = by_model.get(mid, [])
        row.update(busy=len(mine), apps=sorted({r["app"] or r["key"] for r in mine if r["app"] or r["key"]}),
                   one_at_a_time=mid in one)
    out["models"] = sorted(rows.values(), key=lambda r: r["id"])
    out["requests"] = requests
    return ok(connected=True, error="", **out)


@bp.get("/api/guard")
def guard_state():
    """The loop guard: loops seen (flagged, stopped, let run) and its settings, with the engine's blocks."""
    c = ctx()
    url = c.settings.get("integrations").get("engine_url") or ""
    state = c.schedule_state.setdefault("loops", {})
    blocked = set()
    if url:
        try:
            blocked = {f"ip:{b['src']}|{b.get('client') or ''}|{b['model']}" for b in engine_api.guard_blocks(url)}
        except Exception:  # noqa: BLE001 - what the builder knows
            blocked = {k for k, v in state.items() if v.get("status") == "stopped"}
    for k, v in state.items():  # an engine restart lifts its blocks
        if v.get("status") == "stopped" and url and k not in blocked:
            v["status"] = "flagged"
    rows = sorted(state.values(), key=lambda v: -(v.get("last") or 0))
    return ok(loops=[{k: v for k, v in r.items()} for r in rows if time.time() - (r.get("last") or 0) < 6 * 3600],
              settings=c.settings.get("guard"))


@bp.post("/api/guard/<action>")
def guard_act(action):
    """{src, model}: "stop" its requests now, "allow" (let it run, and do not flag the same loop again), "forget"."""
    c, d = ctx(), body()
    src, model, app = str(d.get("src") or ""), str(d.get("model") or ""), str(d.get("client") or "")
    key = f"{src}|{app}|{model}"
    state = c.schedule_state.setdefault("loops", {})
    entry = state.setdefault(key, {"src": src, "client": app, "model": model, "in": 0, "out": 0, "count": 0, "last": time.time()})
    url = c.settings.get("integrations").get("engine_url") or ""
    if not src.startswith("ip:"):
        return err("only a client known by its address can be stopped")
    try:
        if action == "stop":
            if not url:
                return err("the engine is not running")
            engine_api.guard_block(url, src[3:], model, entry.get("reason") or "stopped from Schedule -> Live", client=app)
            entry["status"] = "stopped"
        elif action in ("allow", "forget"):
            if url:
                engine_api.guard_lift(url, src[3:], model, client=app)
            if action == "forget":
                state.pop(key, None)
            else:
                entry["status"] = "allowed"
        else:
            return err("action must be stop, allow or forget", 404)
    except Exception as exc:  # noqa: BLE001
        return err(f"the engine did not take it: {exc}", 502)
    c.event("schedule", f"loop guard: {action} {src}{f' ({app})' if app else ''} to {model}")
    return ok(loop=state.get(key))


_launch_env: dict = {}  # model -> (when, env list), the engine's env for its launch


def _with_launch_env(url: str, running: list[dict]) -> list[dict]:
    """The running rows with each wrapper launch's env (its Servers host and key ride there), a minute old at most."""
    out = []
    for r in running:
        cmd = r.get("cmd") or ""
        if "remote-llama" in cmd or "docker-llama" in cmd:
            hit = _launch_env.get(r["model"])
            if not hit or time.time() - hit[0] > 60:
                try:
                    hit = (time.time(), engine_api.model_launch(url, r["model"], timeout=2.0).get("env") or [])
                except Exception:  # noqa: BLE001 - without it the wrapper's own defaults
                    hit = (time.time(), [])
                _launch_env[r["model"]] = hit
            r = {**r, "env": hit[1]}
        out.append(r)
    return out


def _embedder_now() -> dict:
    """What the assistant's embedding model is doing: its model, when it embeds, and its work now or last."""
    c = ctx()
    if c.memory is None or not c.memory.vectors_on():
        return {}
    a = c.memory.activity
    return {"model": c.memory.config().get("model") or "", "embed_when": c.memory.embed_when(),
            "now": a.get("now"), "last": a.get("last")}


# ----- one model in the Live view: load, unload, keep loaded, its log, its launch command --------
_model_procs = ModelProcs()


def _engine_url():
    url = ctx().settings.get("integrations")["engine_url"]
    if not url:
        raise ValueError("the engine is not running")
    return url


@bp.post("/api/schedule/live/<path:model_id>/<action>")
def live_action(model_id, action):
    """load (in the background; it can take minutes), unload, or keep (body {"on": bool}: never evict it)."""
    import threading
    c = ctx()
    if action == "one_at_a_time":
        on = bool(body().get("on", True))
        models = [m for m in c.plans.get()["one_at_a_time"] if m != model_id] + ([model_id] if on else [])
        c.plans.update({"one_at_a_time": models})
        c.event("schedule", f"one at a time {'on' if on else 'off'} for {model_id}: "
                + ("one request goes in, the rest wait in order" if on else "requests go in together again"))
        apply_plan()
        return ok(one_at_a_time=on)
    if action == "answer_first":
        on = bool(body().get("on", True))
        models = [m for m in c.plans.get()["answer_first"] if m != model_id] + ([model_id] if on else [])
        c.plans.update({"answer_first": models})
        c.event("schedule", f"answer first {'on' if on else 'off'} for {model_id}: "
                + ("a long new prompt waits while another chat on it is answering" if on else "every request goes straight in"))
        apply_plan()
        return ok(answer_first=on)
    if action == "keep":
        on = bool(body().get("on", True))
        persistent = [m for m in c.plans.get()["persistent"] if m != model_id] + ([model_id] if on else [])
        c.plans.update({"persistent": persistent})
        c.event("schedule", f"{'keep ' + model_id + ' loaded' if on else model_id + ' may be unloaded again'} (never evict: {'on' if on else 'off'})")
        apply_plan()
        return ok(persistent=on)
    try:
        url = _engine_url()
    except ValueError as exc:
        return err(str(exc), 409)
    if action == "block":
        on = bool(body().get("on", True))
        try:
            engine_api.set_blocked(url, model_id, on)
        except Exception as exc:  # noqa: BLE001
            return err(f"the engine could not {'block' if on else 'unblock'} {model_id}: {exc}", 502)
        c.event("schedule", f"{model_id} {'blocked: nothing may load it' if on else 'unblocked'}", data={"model": model_id})
        return ok(blocked=on)
    if action == "dismiss":  # the crash note goes; the model is not started
        try:
            engine_api.clear_crashes(url, model_id)
        except Exception as exc:  # noqa: BLE001
            return err(f"could not reach the engine: {exc}", 502)
        return ok()
    # say what is true: unloading a model that is not loaded, or loading one the engine has never heard of,
    # used to answer "ok" and leave a misleading event behind
    try:
        states = {r["model"]: r.get("state") for r in engine_api.running(url)}
        known = set(engine_api.model_ids(url))
    except Exception as exc:  # noqa: BLE001
        return err(f"could not reach the engine: {exc}", 502)
    if action == "unload" and model_id not in states:
        return ok(already=True, message=f"{model_id} is not loaded")
    if action == "load":
        if model_id in engine_api.blocked_models(url):
            return err(f"{model_id} is blocked: unblock it first", 409)
        if model_id not in known:
            return err(f"the engine has no model called {model_id}", 404)
        if states.get(model_id) in ("ready", "starting"):
            return ok(already=True, message=f"{model_id} is already {states[model_id]}")
    if action == "unload":
        try:
            engine_api.unload_model(url, model_id)
        except Exception as exc:  # noqa: BLE001
            return err(f"the engine could not unload {model_id}: {exc}", 502)
        c.event("schedule", f"unloaded {model_id} by hand", data={"model": model_id})
        return ok()
    if action == "load":
        def run():
            try:
                engine_api.clear_crashes(url, model_id)  # loading by hand is the retry after a crash loop
                engine_api.load_model(url, model_id)
            except Exception as exc:  # noqa: BLE001 - reported as an event
                c.event("schedule", f"could not load {model_id}: {exc}", level="error", data={"model": model_id})
        threading.Thread(target=run, daemon=True).start()
        c.event("schedule", f"loading {model_id} by hand", data={"model": model_id})
        return ok(started=True)
    return err("use load, unload or keep", 404)


@bp.get("/api/schedule/live/<path:model_id>/log")
def live_log(model_id):
    try:
        return ok(log=engine_api.model_log(_engine_url(), model_id))
    except ValueError as exc:
        return err(str(exc), 409)
    except Exception as exc:  # noqa: BLE001
        return err(f"could not read the log: {exc}", 502)


@bp.get("/api/schedule/live/<path:model_id>/command")
def live_command(model_id):
    """What starts this model, for editing: the profile it comes from, else the library model's prefab, else the
    command the engine is running."""
    from ..cookbook import variant_id
    from ..library import prefab_command, prefab_with_launcher
    c = ctx()
    for p in core.cookbook_state()["presets"]:
        if variant_id(p) == model_id:
            pid = (p.get("fields") or {}).get("profile_id")
            prof = c.store.get_profile(pid) if pid else None
            if prof:
                return ok(source="profile", profile_id=prof["profile_id"], name=prof["name"], base_model=prof.get("base_model") or "",
                          command=prof["launch_command"])
            return ok(source="odysseus", name=p.get("label") or model_id, base_model="", command=p["cmd"])
    lib = next((m for m in scan_models(c.settings.get("paths")["models_dir"]) if m["id"] == model_id), None)
    if lib:
        return ok(source="prefab", name="", base_model=lib["name"], command=core._render(prefab_command(lib, prefab_with_launcher(c.settings.get("prefab"), c.servers.default_launcher())), "odysseus")["command"])
    try:
        cmd = next((m.get("cmd") for m in engine_api.running(_engine_url()) if m.get("model") == model_id), "")
    except Exception:  # noqa: BLE001
        cmd = ""
    if not cmd:
        return err(f"no profile, library model or running command for {model_id}", 404)
    return ok(source="engine", name="", base_model=model_id, command=cmd)


__all__ = ["bp", "apply_plan", "compute"]
