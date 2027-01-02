"""What this machine's trainers are doing now, by card, so the memory a training run holds is shown as that run and
not as "other apps".

It asks each trainer itself (its ``/health``), so a job counts however it was started: the Train page, or a request
sent straight to the trainer, which Argos keeps no record of. Trainers on another PC are left out: their card numbers
are that PC's.
"""
from __future__ import annotations

import os
import threading
import time
import weakref
from typing import Callable, Optional

from . import training as T

CACHE_S = 10  # the live pages ask every few seconds
_cache: "weakref.WeakKeyDictionary" = weakref.WeakKeyDictionary()  # store -> (time, reading)
_lock = threading.Lock()


def read(settings: dict, env: Optional[dict] = None, http: Callable = T._http) -> dict[str, dict]:
    """card -> {"name", "node", "step", "steps"} for every trainer on this machine that is running a job."""
    out: dict[str, dict] = {}
    for n in T.trainer_nodes(settings):
        if n["remote"]:
            continue
        health = T.Trainer(T.node_settings(settings, n["name"]), env=env, http=http).health()
        job = health.get("job") or {}
        card = str(job.get("card") if job.get("card") is not None else "")
        if not health.get("busy") or not card:
            continue
        last = job.get("last") or {}
        out[card] = {"name": str(job.get("name") or "a LoRA")[:80], "node": n["name"],
                     "step": last.get("step"), "steps": last.get("steps")}
    return out


def on_cards(store) -> dict[str, dict]:
    """``read`` for this Argos, at most every ``CACHE_S`` seconds. Never raises: a card just stays "other apps"."""
    with _lock:
        hit = _cache.get(store)
        if hit and time.time() - hit[0] < CACHE_S:
            return hit[1]
    try:
        got = read(T.clean_settings({}, store.get_settings().get(T.SETTINGS_KEY) or {}), env=os.environ)
    except Exception:  # noqa: BLE001 - monitoring never stops a page
        got = {}
    with _lock:
        _cache[store] = (time.time(), got)
    return got


def claim(listing: dict, cards: dict[str, dict], min_gib: float = 1.0) -> dict:
    """Name the training's process in ``gpu_procs.listing()``: the one process on its card that nothing else owns.
    With several such processes none is named, since there is no telling which one trains. A container that cannot
    tell which card a process is on (the kernel's own long GPU id is all it has) names it only when there is one
    training and one such process at all."""
    def free() -> list[dict]:
        return [p for p in listing.get("processes") or [] if not p.get("owner") and not p.get("self")
                and (p.get("vram_gib") or 0) >= min_gib]

    for card, job in cards.items():
        mine = [p for p in free() if card in str(p.get("gpu") or "").split(",")]
        if not mine and len(cards) == 1:
            mine = [p for p in free() if len(str(p.get("gpu") or "")) > 2 and str(p.get("gpu")).isdigit()]
        if len(mine) == 1:
            mine[0].update(owner=f"training {job['name']} ({job['node']})", argos=True)
    return listing
