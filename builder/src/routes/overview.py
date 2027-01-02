"""The Overview page: the whole Argos on one screen, read only.

    GET /api/overview     serving, engine, PCs and their cards, models loaded, waiting, requests, traffic, problems,
                          callers

It only reads what the other pages already store or ask the engine for. Each part is filled on its own: an engine
that does not answer leaves its parts empty and says so in ``engine.error``, the rest still shows.
"""
from __future__ import annotations

import time

from flask import Blueprint, request

from .. import callers
from ..web import ctx, ok

bp = Blueprint("overview", __name__)

PROBLEM_LEVELS = ("warn", "error")


def _same_card(cards: list[dict], r: dict):
    """This PC's reading of the card a node on this PC reports: the same model name (one card of that name), else
    the one card of the same size."""
    name = (r.get("name") or "").strip().lower()
    total = r.get("mem_total_mb") or 0
    by_name = [g for g in cards if name and name in (g.get("raw_name") or g.get("name") or "").lower()]
    if len(by_name) == 1:
        return by_name[0]
    by_size = [g for g in cards if total and abs((g.get("mem_total_mb") or 0) - total) < 512]
    return by_size[0] if len(by_size) == 1 else None


def _pcs(c, nodes: list[dict] = ()) -> list[dict]:
    """This PC first, then each other PC with the cards it reported in the last 30 s, and each PC's CPU and RAM:
    this PC's from its own readings, a node's from its last heartbeat (an online node only)."""
    from .logs import gpu_names, node_pcs
    from .. import places
    names = gpu_names(c)
    this_name = (names.get("@this") or "").strip() or "This PC"
    called = places.now(c.store, c.settings.get("integrations").get("engine_url") or "")["short"]
    cpu = c.store.cpu_latest() or {}
    fresh = bool(cpu.get("ts")) and time.time() - cpu["ts"] < 60

    def card(r: dict, own: bool) -> dict:
        gid = str(r.get("gpu"))
        key = gid if own else f"{r.get('machine')}:{gid}"
        return {"id": gid, "name": called.get(key) or r.get("name") or f"GPU {gid}", "raw_name": r.get("name") or "",
                "util": r.get("util"), "mem_used_mb": r.get("mem_used_mb"), "mem_total_mb": r.get("mem_total_mb"),
                "temp_c": r.get("temp_c"), "power_w": r.get("power_w")}

    from .. import training_live
    training = training_live.on_cards(c.store)
    this = {"name": this_name, "this": True,
            "gpus": [{**card(r, True), "training": training.get(str(r.get("gpu")))} for r in c.store.gpu_latest()],
            "cpu": {k: cpu.get(k) for k in ("util", "cores", "mem_used_mb", "mem_total_mb", "power_w")} if fresh else None}
    out = [this]
    try:
        pc_of = node_pcs(c)
    except Exception:  # noqa: BLE001 - then each node is its own PC
        pc_of = {}
    # what else runs on each node card (the node reads it: "unmanic: ffmpeg x4"), by node and card id
    procs = {(n.get("name"), str(g.get("id"))): g.get("procs") or [] for n in nodes for g in (n.get("gpus") or [])}
    this_keys = {this_name.lower(), (names.get("@this") or "").strip().lower()} - {""}
    for r in c.store.node_gpu_latest():
        pc = pc_of.get(r["machine"]) or r["machine"]
        mine = procs.get((r["machine"], str(r.get("gpu")))) or []
        if pc.lower() in this_keys and pc:
            # a node on this PC: its cards are already in this PC's readings; give its card there what runs on it
            twin = _same_card(this["gpus"], r)
            if twin is not None and mine:
                twin["procs"] = mine
            continue
        group = next((m for m in out if m["name"].lower() == pc.lower()), None)
        if group is None:
            group = {"name": pc, "this": False, "gpus": [], "cpu": None}
            out.append(group)
        group["gpus"].append({**card(r, False), "procs": mine})
    for n in nodes:
        sys_ = n.get("system") or {}
        if not n.get("online") or not sys_.get("cores"):
            continue
        pc = pc_of.get(n["name"]) or n["name"]
        if pc.lower() in this_keys:
            continue  # a node on this PC (the P4's): this PC's own reading already counts its CPU
        group = next((m for m in out if m["name"].lower() == pc.lower()), None)
        if group is None:
            group = {"name": pc, "this": False, "gpus": [], "cpu": None}
            out.append(group)
        if group["cpu"] is None:
            group["cpu"] = {"util": sys_.get("cpu_percent"), "cores": sys_.get("cores"), "power_w": None,
                            "mem_used_mb": round((sys_.get("ram_used_gib") or 0) * 1024),
                            "mem_total_mb": round((sys_.get("ram_total_gib") or 0) * 1024)}
    for pc in out:
        pc["power_w"] = round(sum(g["power_w"] or 0 for g in pc["gpus"]), 1)
        pc["vram_used_mb"] = sum(g["mem_used_mb"] or 0 for g in pc["gpus"])
        pc["vram_total_mb"] = sum(g["mem_total_mb"] or 0 for g in pc["gpus"])
    return out


def _engine(c) -> dict:
    """What the engine has loaded, what waits, and its GPU nodes."""
    from ..integrations import engine_api
    out = {"connected": False, "error": "", "pool": False, "models": [], "queue": [], "loading": [], "nodes": [], "stopped": []}
    url = c.settings.get("integrations").get("engine_url") or ""
    if not url:
        out["error"] = "the engine is not running"
        return out
    try:
        pool = engine_api.pool_state(url)
    except Exception as exc:  # noqa: BLE001
        pool = None
        out["error"] = f"could not reach the engine: {exc}"
    if pool is not None:
        out["connected"] = True
        out["pool"] = bool(pool.get("enabled"))
        node_of = {str(cd.get("id")): cd.get("node") or "" for cd in pool.get("cards") or []}
        for m in pool.get("models") or []:
            flags = {"persistent": bool(m.get("persistent")), "one_at_a_time": bool(m.get("one_at_a_time")),
                     "answer_first": bool(m.get("answer_first"))}
            if m.get("state") in (None, "", "stopped"):  # not loaded: the page can load it from its menu
                out["stopped"].append({"id": m.get("id"), "state": "stopped", "size_gib": m.get("size_gib") or 0, **flags})
                continue
            cards = [str(x) for x in m.get("cards") or []]
            crash = m.get("crash") or None
            out["models"].append({"id": m.get("id"), "state": m.get("state"), "size_gib": m.get("size_gib") or 0,
                                  "cards": cards, "nodes": sorted({node_of.get(x, "") for x in cards} - {""}),
                                  "busy": m.get("in_flight") or 0, "kept": bool(m.get("persistent")),
                                  "on_cpu": bool(m.get("on_cpu")), "crashed": bool(crash), **flags})
        out["queue"] = [{"model": q.get("model"), "waited_seconds": q.get("waited_seconds") or 0}
                        for q in pool.get("queue") or []]
        out["loading"] = [{"model": w.get("model"), "seconds": w.get("elapsed_seconds") or 0}
                          for w in pool.get("swaps") or []]
    if not out["pool"]:
        try:  # another router: what /running lists
            for m in engine_api.running(url):
                if not any(x["id"] == m["model"] for x in out["models"]):
                    out["models"].append({"id": m["model"], "state": m.get("state") or "", "size_gib": 0, "cards": [],
                                          "nodes": [], "busy": 0, "kept": False, "on_cpu": False, "crashed": False})
            out["connected"], out["error"] = True, ""
        except Exception as exc:  # noqa: BLE001
            out["error"] = out["error"] or f"could not reach the engine: {exc}"
    try:
        nodes = engine_api.nodes(url, timeout=1.5).get("nodes") or []
        out["nodes"] = [{"name": n.get("name"), "online": bool(n.get("online")), "disabled": bool(n.get("disabled")),
                         "system": n.get("system") if isinstance(n.get("system"), dict) else None,
                         "gpus": [{"id": str(g.get("id")), "procs": g.get("procs") or []} for g in (n.get("gpus") or [])
                                  if isinstance(g, dict)]} for n in nodes]
    except Exception:  # noqa: BLE001 - no nodes, or an engine without them
        pass
    out["models"].sort(key=lambda m: (-m["busy"], m["id"] or ""))
    blocked = set(engine_api.blocked_models(url))
    for m in [*out["models"], *out["stopped"]]:
        m["blocked"] = m["id"] in blocked
    from .. import places
    names = places.now(c.store, url)
    for m in out["models"]:
        m["where"] = places.where(m, names)
    out["stopped"].sort(key=lambda m: m["id"] or "")
    return out


def _requests(c, hours: float) -> dict:
    since = time.time() - hours * 3600
    rows = c.store.request_stats(since)
    total = sum(int(r["requests"] or 0) for r in rows)
    return {"hours": hours, "total": total, "errors": sum(int(r["errors"] or 0) for r in rows),
            "output_tokens": sum(int(r["output_tokens"] or 0) for r in rows),
            "models": [{"model": r["model"], "requests": int(r["requests"] or 0), "errors": int(r["errors"] or 0),
                        "tg_avg": r["tg_avg"], "last_ts": r["last_ts"]} for r in rows[:6]]}


TRAFFIC_RECENT = 15


def _traffic(c) -> dict:
    """What is going through Argos now: requests per minute over the last hour, the busiest callers in it, and
    the newest requests straight from the engine (the stored history lags the collector's sync)."""
    now = time.time()
    out: dict = {"minutes": [], "apps": [], "recent": [], "error": ""}
    try:
        start = int((now - 3600) // 60) * 60
        got = {int(r["t"]): r for r in c.store.request_minutes(start)}
        out["minutes"] = [{"t": t, "requests": int((got.get(t) or {}).get("requests") or 0),
                           "errors": int((got.get(t) or {}).get("errors") or 0)} for t in range(start, int(now) + 1, 60)]
        out["apps"] = [{"client": r["client"] or "", "requests": int(r["requests"] or 0), "errors": int(r["errors"] or 0),
                        "models": int(r["models"] or 0), "last_ts": r["last_ts"]} for r in c.store.request_apps(now - 3600)]
    except Exception as exc:  # noqa: BLE001 - the panel says so, the rest still shows
        out["error"] = str(exc)
    url = c.settings.get("integrations").get("engine_url") or ""
    if url:
        try:
            from ..telemetry import recent_requests
            keep = ("ts", "model", "client", "src", "path", "status", "error", "duration_ms", "input_tokens",
                    "output_tokens", "tokens_per_second", "cards")
            out["recent"] = [{k: r.get(k) for k in keep} for r in recent_requests(url, TRAFFIC_RECENT)]
        except Exception as exc:  # noqa: BLE001
            out["error"] = out["error"] or f"the engine's request feed did not answer ({exc})"
    return out


def _callers(c, hours: float) -> list[dict]:
    rows = callers.machines(c.store, time.time() - hours * 3600)
    rows = [m for m in rows if m["requests"]]
    rows.sort(key=lambda m: -m["requests"])
    return [{"addr": m["addr"], "name": m["name"] or m["host"] or m["addr"], "requests": m["requests"],
             "refused": m["refused"], "blocked": m["blocked"], "apps": m["apps"][:3], "last_ts": m["last_ts"],
             "models": [x["model"] for x in m["models"][:3]]} for m in rows[:6]]


def _tests(c) -> dict:
    """The newest benchmark runs (Benchmarks page) and checklist runs (Playground -> Checklists), five each."""
    out = {"benchmarks": [], "checklists": []}
    try:
        for r in c.store.list_runs(limit=5):
            out["benchmarks"].append({"run_id": r.get("run_id"), "at": r.get("created_at"), "model": r.get("base_model") or "",
                                      "profile": r.get("profile_name") or "", "tg": r.get("tokens_per_second"),
                                      "pp": r.get("prompt_per_second")})
    except Exception:  # noqa: BLE001 - the card says there are none
        pass
    try:
        cur = c.checklists.current()
        runs = c.checklists.library.runs()
        if cur:
            runs = [cur.to_dict(full=False)] + [r for r in runs if r["run_id"] != cur.run_id]
        for r in runs[:5]:
            t, cl = r.get("target") or {}, r.get("checklist") or {}
            out["checklists"].append({"run_id": r.get("run_id"), "at": r.get("ended_at") or r.get("started_at"),
                                      "checklist": cl.get("name") or cl.get("id") or "", "model": t.get("label") or t.get("model") or "",
                                      "state": r.get("state") or "", "score": r.get("score") or {}})
    except Exception:  # noqa: BLE001
        pass
    return out


@bp.get("/api/overview")
def overview():
    c = ctx()
    hours = max(1.0, min(request.args.get("hours", 24, type=float) or 24, 24 * 30))
    since = time.time() - hours * 3600
    problems = [e for lvl in PROBLEM_LEVELS for e in c.store.list_events(level=lvl, since=since, limit=8)]
    problems.sort(key=lambda e: -(e["ts"] or 0))
    engine = _engine(c)
    from .. import places
    url = c.settings.get("integrations").get("engine_url") or ""
    called = places.now(c.store, url)["cards"]
    return ok(at=time.time(), hours=hours, serving=callers.state(c.store), engine=engine, pcs=_pcs(c, engine["nodes"]),
              tests=_tests(c), last_hour=_requests(c, 1), traffic=_traffic(c), period=_requests(c, hours), callers=_callers(c, hours),
              problems=[{"ts": e["ts"], "kind": e["kind"], "level": e["level"], "message": places.rewrite(e["message"], called)}
                        for e in problems[:8]])
