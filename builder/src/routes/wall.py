"""The wall page: Overview and Schedule for a wall tablet or a dashboard iframe.

    GET /wall/<token>        the page
    GET /wall/<token>/data   what it shows
    POST /wall/<token>/do/<model>/<action>   the Schedule menu: load, unload, keep, one_at_a_time, answer_first

Off unless ARGOS_WALL_TOKEN (24 characters or more) is set. It is not an API key: it opens
these reads and that model menu, nothing else. Whoever has the address can load and unload models. It
needs no login cookie, which a browser does not send to a frame on another address.
"""
from __future__ import annotations

import hmac
import os
import time

from flask import Blueprint, abort, send_from_directory

from .. import callers, places
from ..integrations import engine_api
from ..telemetry import recent_requests
from ..web import ctx, ok
from .overview import PROBLEM_LEVELS, _engine, _pcs, _requests
from .schedule import live_action

bp = Blueprint("wall", __name__)

ACTIONS = ("load", "unload", "keep", "one_at_a_time", "answer_first")

UI_DIR = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "ui")


def _check(token: str) -> None:
    want = (os.environ.get("ARGOS_WALL_TOKEN") or "").strip()
    if len(want) < 24 or not hmac.compare_digest(token.encode(), want.encode()):
        abort(404)


@bp.get("/wall/<token>")
def page(token: str):
    _check(token)
    resp = send_from_directory(UI_DIR, "wall.html")
    resp.headers["Cache-Control"] = "no-store"
    resp.headers["Referrer-Policy"] = "no-referrer"  # the address holds the token
    return resp


@bp.get("/wall/<token>/data")
def data(token: str):
    _check(token)
    c = ctx()
    engine = _engine(c)
    url = c.settings.get("integrations").get("engine_url") or ""
    running, recent = [], []
    if url:
        try:
            running = [{k: r[k] for k in ("model", "app", "key", "seconds", "held")}
                       for r in engine_api.inflight_by_app(url)]
        except Exception:  # noqa: BLE001 - the list is empty rather than the page broken
            pass
        try:
            recent = [{k: r.get(k) for k in ("ts", "model", "client", "status", "duration_ms", "tokens_per_second")}
                      for r in recent_requests(url, 12)]
        except Exception:  # noqa: BLE001
            pass
    since = time.time() - 24 * 3600
    problems = [e for lvl in PROBLEM_LEVELS for e in c.store.list_events(level=lvl, since=since, limit=5)]
    problems.sort(key=lambda e: -(e["ts"] or 0))
    pcs = [{"name": p["name"], "cpu": p["cpu"], "power_w": p["power_w"],
            "gpus": [{k: g.get(k) for k in ("name", "util", "mem_used_mb", "mem_total_mb", "temp_c", "power_w", "training")}
                     for g in p["gpus"]]} for p in _pcs(c, engine["nodes"])]
    names = places.now(c.store, url)["cards"]
    return ok(at=time.time(), serving=callers.serving(c.store)["on"], connected=engine["connected"],
              models=engine["models"], stopped=engine["stopped"], queue=engine["queue"], loading=engine["loading"], pcs=pcs,
              running=running, recent=recent, last_hour=_requests(c, 1), day=_requests(c, 24),
              schedule=[{"ts": e["ts"], "level": e["level"], "message": places.rewrite(e["message"], names)}
                        for e in c.store.list_events(kind="schedule", limit=8)],
              problems=[{"ts": e["ts"], "message": places.rewrite(e["message"], names)} for e in problems[:5]])


@bp.post("/wall/<token>/do/<path:model_id>/<action>")
def do(token: str, model_id: str, action: str):
    _check(token)
    if action not in ACTIONS:
        abort(404)
    return live_action(model_id, action)  # the same code the Schedule page's menu runs
