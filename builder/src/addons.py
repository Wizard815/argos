"""Add-ons: apps that go along with Argos (drawtoasset, L.A.B, Workshop...), listed on Settings -> Add-ons and
shown in the sidebar as links with a health dot. Argos only links to them and asks their health path; it never
sends them anything else.
"""
from __future__ import annotations

import threading
import time
import urllib.error
import urllib.parse
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from typing import Optional

KEY = "_addons"
MAX = 30
TTL_S = 20.0
TIMEOUT_S = 2.5

# One click to add the ones Wizard's homelab runs; the URL is how the Argos container reaches it (compose names).
SUGGESTED = [
    {"name": "drawtoasset", "url": "http://drawtoasset:8160", "health": "/api/me",
     "about": "Your drawings into rigged 3D models in Blender"},
    # L.A.B was called benchboard; its container keeps that name, so the address does too.
    {"name": "L.A.B", "url": "http://benchboard:9740", "health": "/", "was": ["benchboard"],
     "about": "Live Argos Board: live benchmarks for the Argos PCs"},
    {"name": "Workshop", "url": "http://workshop:8175", "health": "/",
     "about": "Throwaway test jobs and workspaces"},
]


def suggested(adds: list) -> list:
    """The suggestions not added yet: one counts as added under its name, an old name, or its address."""
    names = {a["name"] for a in adds}
    urls = {a["url"].rstrip("/") for a in adds}
    return [{k: v for k, v in s.items() if k != "was"} for s in SUGGESTED
            if s["name"] not in names and not names & set(s.get("was", [])) and s["url"] not in urls]


def _one_line(v, field: str, limit: int) -> str:
    s = str(v or "").strip()
    if "\n" in s or "\r" in s:
        raise ValueError(f"{field} must be one line")
    if len(s) > limit:
        raise ValueError(f"{field} is longer than {limit} characters")
    return s


def _http_url(v, field: str) -> str:
    s = _one_line(v, field, 500).rstrip("/")
    u = urllib.parse.urlsplit(s)
    if u.scheme not in ("http", "https") or not u.netloc or u.username or u.password:
        raise ValueError(f"{field} must be an http:// or https:// address without a login in it")
    return s


def clean(d: dict) -> dict:
    name = _one_line(d.get("name"), "name", 40)
    if not name:
        raise ValueError("give the add-on a name")
    url = _http_url(d.get("url"), "URL")
    link = _http_url(d.get("link"), "link") if str(d.get("link") or "").strip() else ""
    health = _one_line(d.get("health") or "/", "health path", 200)
    if not health.startswith("/") or "://" in health:
        raise ValueError("the health path starts with / (for example /api/me)")
    return {"name": name, "url": url, "link": link, "health": health,
            "about": _one_line(d.get("about"), "about", 200), "enabled": d.get("enabled", True) is not False}


def listed(store) -> list[dict]:
    out = []
    for a in (store.get_settings() or {}).get(KEY) or []:
        try:
            out.append(clean(a))
        except (ValueError, AttributeError):
            continue
    return out


def save(store, d: dict, replace: str = "") -> list[dict]:
    a = clean(d)
    have = listed(store)
    rest = [x for x in have if x["name"] not in (a["name"], replace)]
    if len(rest) >= MAX:
        raise ValueError(f"at most {MAX} add-ons")
    store.set_setting(KEY, rest + [a])
    return listed(store)


def remove(store, name: str) -> list[dict]:
    store.set_setting(KEY, [a for a in listed(store) if a["name"] != name])
    return listed(store)


_cache: dict[str, tuple[float, dict]] = {}
_lock = threading.Lock()
_NO_PROXY = urllib.request.build_opener(urllib.request.ProxyHandler({}))  # add-ons are on the LAN or the Docker net


def check(a: dict) -> dict:
    """{state: up|down|off, status, ms, why}. Any answer below 500 but 404 counts as up: a login page (401/403)
    means it is running."""
    if not a["enabled"]:
        return {"state": "off", "status": 0, "ms": 0, "why": "turned off"}
    t0 = time.time()
    req = urllib.request.Request(a["url"] + a["health"], headers={"User-Agent": "argos-addons", "Accept": "*/*"})
    try:
        with _NO_PROXY.open(req, timeout=TIMEOUT_S) as r:
            code = r.status
    except urllib.error.HTTPError as exc:
        code = exc.code
    except Exception as exc:  # noqa: BLE001 - down, whatever the reason
        reason = getattr(exc, "reason", exc)
        return {"state": "down", "status": 0, "ms": round((time.time() - t0) * 1000), "why": str(reason)[:200]}
    ms = round((time.time() - t0) * 1000)
    up = code < 500 and code != 404
    return {"state": "up" if up else "down", "status": code, "ms": ms,
            "why": "" if up else f"{a['health']} answered {code}"}


def health(adds: list[dict], fresh: bool = False, now: Optional[float] = None) -> dict[str, dict]:
    now = time.time() if now is None else now
    out, todo = {}, []
    with _lock:
        for a in adds:
            k = f"{a['name']}|{a['url']}|{a['health']}|{a['enabled']}"
            hit = _cache.get(k)
            if hit and not fresh and now - hit[0] < TTL_S:
                out[a["name"]] = hit[1]
            else:
                todo.append((k, a))
    if todo:
        with ThreadPoolExecutor(max_workers=min(8, len(todo))) as ex:
            for (k, a), res in zip(todo, ex.map(lambda t: check(t[1]), todo)):
                res = {**res, "checked": now}
                with _lock:
                    _cache[k] = (now, res)
                out[a["name"]] = res
    return out
