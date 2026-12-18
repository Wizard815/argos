"""The Usage page's numbers: what the models were asked for over a range, by model, by app and over time.

Read from the request history the collector copies from the engine (``requests``). Nothing here asks the engine.
"""
from __future__ import annotations

import math
from collections import Counter, defaultdict
from typing import Any

TOP_MODELS = 8  # the timeline stacks these; the rest is "other"


def _app(r: dict) -> str:
    """The app that sent it: its User-Agent's first word ("overseer / curl" -> "overseer"), else its address."""
    c = (r.get("client") or "").strip()
    if c:
        return c.split("/")[0].strip().split(" ")[0] or c
    return (r.get("src") or "?").replace("ip:", "")


def _p95(values: list[float]) -> float | None:
    if not values:
        return None
    v = sorted(values)
    return v[min(len(v) - 1, math.ceil(0.95 * len(v)) - 1)]


def _n(v: Any) -> float:
    try:
        f = float(v)
    except (TypeError, ValueError):
        return 0.0
    return f if f > 0 else 0.0


def summarize(rows: list[dict], since: float, until: float, buckets: int = 48) -> dict:
    """``rows``: request rows newer than ``since``. Returns totals, per model, per app and a timeline."""
    rows = [r for r in rows if r.get("ts") and since <= float(r["ts"]) <= until]
    per_model: dict[str, dict] = {}
    per_app: dict[str, dict] = {}
    durations: dict[str, list[float]] = defaultdict(list)
    for r in rows:
        m = r.get("model") or "?"
        err = bool(r.get("error")) or (r.get("status") or 200) >= 400
        pm = per_model.setdefault(m, {"model": m, "requests": 0, "errors": 0, "input_tokens": 0, "output_tokens": 0,
                                      "tps": [], "apps": Counter(), "last_ts": 0.0})
        pm["requests"] += 1
        pm["errors"] += err
        pm["input_tokens"] += _n(r.get("input_tokens"))
        pm["output_tokens"] += _n(r.get("output_tokens"))
        if _n(r.get("tokens_per_second")):
            pm["tps"].append(_n(r["tokens_per_second"]))
        if _n(r.get("duration_ms")):
            durations[m].append(_n(r["duration_ms"]) / 1000)
        pm["last_ts"] = max(pm["last_ts"], float(r["ts"]))
        app = _app(r)
        pm["apps"][app] += 1
        pa = per_app.setdefault(app, {"app": app, "requests": 0, "errors": 0, "tokens": 0, "models": Counter(), "last_ts": 0.0})
        pa["requests"] += 1
        pa["errors"] += err
        pa["tokens"] += _n(r.get("input_tokens")) + _n(r.get("output_tokens"))
        pa["models"][m] += 1
        pa["last_ts"] = max(pa["last_ts"], float(r["ts"]))
    models = []
    for m, pm in per_model.items():
        tps = pm.pop("tps")
        apps = pm.pop("apps")
        d = durations.get(m) or []
        models.append({**pm, "input_tokens": int(pm["input_tokens"]), "output_tokens": int(pm["output_tokens"]),
                       "tps_avg": round(sum(tps) / len(tps), 1) if tps else None,
                       "seconds_avg": round(sum(d) / len(d), 2) if d else None, "seconds_p95": round(_p95(d), 2) if d else None,
                       "apps": [a for a, _ in apps.most_common(3)]})
    models.sort(key=lambda x: -x["requests"])
    apps = [{**pa, "tokens": int(pa["tokens"]), "models": [{"model": m, "requests": n} for m, n in pa["models"].most_common(4)]}
            for pa in per_app.values()]
    apps.sort(key=lambda x: -x["requests"])
    # timeline: requests per bucket, stacked by the busiest models
    span = max(until - since, 1.0)
    step = span / buckets
    top = [m["model"] for m in models[:TOP_MODELS]]
    series = {m: [0] * buckets for m in top}
    other = [0] * buckets
    for r in rows:
        i = min(int((float(r["ts"]) - since) / step), buckets - 1)
        (series[r["model"]] if r.get("model") in series else other)[i] += 1
    timeline = {"start": since, "step": step, "series": [{"model": m, "counts": series[m]} for m in top]
                + ([{"model": "other", "counts": other}] if any(other) else [])}
    total = {"requests": len(rows), "errors": sum(m["errors"] for m in models),
             "input_tokens": sum(m["input_tokens"] for m in models), "output_tokens": sum(m["output_tokens"] for m in models),
             "models": len(models), "apps": len(apps), "busiest": models[0]["model"] if models else None}
    return {"total": total, "models": models, "apps": apps, "timeline": timeline}
