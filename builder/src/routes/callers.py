"""The serving switch (sidebar), endpoint switches, blocked machines and the caller log (callers.py).

    GET  /api/serving                      the switches: {"serving": {...}, "endpoints": [...], "blocked": [...]}
    PUT  /api/serving                      {"on": false, "mode": "hold" | "refuse", "hold_minutes": 30,
                                            "unload": true, "note": "..."}
    PUT  /api/serving/endpoints/<id>       {"on": false}
    GET  /api/callers                      machines seen (?days=7) and the newest requests (?limit, addr, model, before_id)
    PUT  /api/callers/<addr>               {"name": "Den PC"} and/or {"blocked": true}
"""
from __future__ import annotations

import http.client
import time
import urllib.parse

from flask import Blueprint, request

from .. import callers
from ..engine_proxy import holds
from ..web import body, ctx, err, ok

bp = Blueprint("callers", __name__)


def _unload_all(engine_url: str) -> str:
    """Unload every model the engine has loaded; "" when done, else what went wrong."""
    if not engine_url:
        return "no engine in this container"
    parts = urllib.parse.urlsplit(engine_url)
    conn = http.client.HTTPConnection(parts.hostname, parts.port or 80, timeout=120)
    try:
        conn.request("POST", "/api/models/unload", body=b"", headers={"Content-Length": "0"})
        r = conn.getresponse()
        r.read()
        return "" if r.status < 300 else f"the engine answered {r.status}"
    except OSError as exc:
        return f"could not reach the engine: {exc}"
    finally:
        conn.close()


def _state(store) -> dict:
    """The switches, plus how many requests are being held right now."""
    return {**callers.state(store), "held": holds().count}


@bp.get("/api/serving")
def serving_get():
    return ok(**_state(ctx().store))


@bp.put("/api/serving")
def serving_put():
    c, d = ctx(), body()
    if "on" not in d:
        return err("send {\"on\": true} or {\"on\": false}")
    on = bool(d.get("on"))
    try:
        now = callers.set_serving(c.store, on, str(d.get("note") or ""), d.get("mode"), d.get("hold_minutes"))
    except ValueError as exc:
        return err(str(exc))
    off = "held until it is on again" if now["mode"] == "hold" else "refused"
    c.event("serving", "model serving switched on" if on else f"model serving switched off: model requests are {off}",
            level="info" if on else "warn")
    unload_problem = ""
    if not on and d.get("unload"):
        unload_problem = _unload_all(c.settings.get("integrations").get("engine_url") or "")
        if not unload_problem:
            c.event("serving", "unloaded every model (serving switched off)")
    return ok(**_state(c.store), unload_problem=unload_problem)


@bp.put("/api/serving/endpoints/<gid>")
def endpoint_put(gid: str):
    c, d = ctx(), body()
    try:
        callers.set_endpoint(c.store, gid, bool(d.get("on")))
    except ValueError as exc:
        return err(str(exc), 404)
    c.event("serving", f"endpoint {gid} switched {'on' if d.get('on') else 'off'}")
    return ok(**_state(c.store))


@bp.get("/api/callers")
def callers_get():
    store = ctx().store
    days = request.args.get("days", 7, type=float) or 7
    since = time.time() - max(0.01, min(days, 3650)) * 86400
    rows = callers.recent(store, request.args.get("limit", 200, type=int), request.args.get("addr", ""),
                          request.args.get("model", ""), request.args.get("before_id", 0, type=int))
    return ok(machines=callers.machines(store, since), requests=rows, keep=callers.LOG_KEEP,
              **_state(store))


@bp.put("/api/callers/<addr>")
def caller_put(addr: str):
    c, d = ctx(), body()
    try:
        addr = callers.clean_address(addr)
        if "name" in d:
            callers.set_name(c.store, addr, str(d.get("name") or ""))
        if "blocked" in d:
            callers.set_blocked(c.store, addr, bool(d.get("blocked")))
            c.event("serving", f"{'blocked' if d.get('blocked') else 'unblocked'} model requests from {addr}",
                    level="warn" if d.get("blocked") else "info")
    except ValueError as exc:
        return err(str(exc))
    return ok(name=callers.names(c.store).get(addr, ""), blocked=addr in callers.blocked(c.store))
