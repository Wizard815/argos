"""Playground -> Auto-tune: give a model and what you want from it; Argos launches it many ways, tests each one,
and saves the best as profiles named after what you asked for.

A tune has three stages:

1. **Default**: the model as Settings -> Prefab would launch it, tested once. Every later run is compared with it.
2. **Search**: up to N runs (5-100). Each one changes one setting of the best run so far (cache type, context,
   batch sizes, one card or two, split mode, MTP draft length, ...), launches it fresh and tests it. A change that
   helps is kept. Two passes over the settings, then the assistant's ideas, if any are left to try.
3. **Final**: the best K configs (1-10) are launched again and tested harder: the same prompt three times, longer
   speed tests, a long prompt that fills half the context, and the final tests. A config passes only if every
   one of them works.

A run counts only when the model loads, answers within the time limit and does not loop. Anything else is
killed, written down with the reason, and the next config is tried. **The watcher** does that: it kills a launch
that exits, stops writing to its log, or prints an out-of-memory or GPU error; an answer that takes too long to
start, never writes anything, or repeats itself; and a benchmark or checklist that runs past its time or whose
numbers make no sense. A setting that fails twice is not tried again. Six failures in a row end the search, and the
tune itself when nothing has worked yet: the starting setup is broken then.

The assistant (Settings -> Assistant) plans the tune from what you wrote, suggests a few configs of its own after
the search, and names the profiles. Everything it says is checked in code, and without it the tune runs on the
rules here. Tests are **Simple** (speed: prompt reading, writing, time to first token), **Advanced** (checklists
you pick, graded item by item by the model under test) or both; the final stage uses the same tests or its own.
"""
from __future__ import annotations

import base64
import json
import math
import os
import queue
import re
import shlex
import struct
import threading
import time
import urllib.error
import urllib.request
import zlib
from dataclasses import dataclass, field
from typing import Any, Callable, Optional

from .command import LaunchCommand, parse_command

# ----- what the person asks for -------------------------------------------------------------------------------
# bubble -> what it adds to the weights (1 = "yes", doubled for "more") and the prompt its sanity check asks
FRAMES: dict[str, dict] = {
    "coding": {"label": "Coding", "w": {"prefill": 0.4, "ctx": 0.3, "quality": 0.5},
               "prompt": "Write a Python function is_prime(n) that returns True for prime numbers. Only the code.",
               "words": ("code", "coding", "program", "python", "debug", "repo", "developer", "script")},
    "creative": {"label": "Creative writing", "w": {"decode": 0.5},
                 "prompt": "Write a four-line poem about a lighthouse in winter.",
                 "words": ("story", "creative", "poem", "write", "writing", "fiction", "roleplay")},
    "chat": {"label": "Chat", "w": {"ttft": 0.5, "decode": 0.3},
             "prompt": "In two sentences, what does a graphics card do?",
             "words": ("chat", "talk", "assistant", "conversation", "questions")},
    "agent": {"label": "Tools / agents", "w": {"prefill": 0.5, "ttft": 0.4, "ctx": 0.3},
              "prompt": "List three steps to rename every .txt file in a folder to .md, one per line.",
              "words": ("agent", "tool", "tools", "hermes", "mcp", "function", "automation")},
    "long": {"label": "Long documents", "w": {"ctx": 0.8, "prefill": 0.6},
             "prompt": "Summarise in one sentence: The harbor master logged every ship that came in from the sea.",
             "words": ("long", "document", "documents", "pdf", "rag", "summar", "book", "context")},
    "reasoning": {"label": "Reasoning", "w": {"decode": 0.5, "quality": 0.5},
                  "prompt": "A shop sells pens at 3 for $2. How much do 18 pens cost? Answer in one line.",
                  "words": ("reason", "math", "think", "logic", "puzzle", "plan")},
}
BASE_W = {"decode": 1.0, "prefill": 0.5, "ttft": 0.3, "ctx": 0.3, "quality": 1.0}
FAST_WORDS = ("fast", "speed", "quick", "snappy", "tok/s", "t/s")

LIMITS = {"search": (5, 100, 20), "final": (1, 10, 3)}
ERROR_LINES = re.compile(
    r"out of memory|cudaMalloc failed|hipMalloc|failed to allocate|unable to allocate|Segmentation fault|"
    r"GGML_ASSERT|core dumped|unspecified launch failure|illegal memory access|HSA_STATUS_ERROR|"
    r"error loading model|failed to load model|terminate called", re.IGNORECASE)
KEEP_TUNES = 50


class TuneError(ValueError):
    pass


def _num(v, lo=None, hi=None) -> Optional[float]:
    try:
        x = float(v)
    except (TypeError, ValueError):
        return None
    if math.isnan(x) or x <= 0:
        return None
    if lo is not None:
        x = max(lo, x)
    if hi is not None:
        x = min(hi, x)
    return x


def _int(v, lo: int, hi: int, default: int) -> int:
    try:
        return max(lo, min(hi, int(float(v))))
    except (TypeError, ValueError):
        return default


def frames_from_text(text: str) -> dict[str, int]:
    """The bubbles a plain sentence implies ("fast coding help on long files" -> coding, long)."""
    low = (text or "").lower()
    return {k: 1 for k, f in FRAMES.items() if any(w in low for w in f["words"])}


def weights_for(frames: dict[str, int], text: str = "") -> dict[str, float]:
    """How much each measure counts, from the bubbles (1 yes, 2 more) and the words of the request."""
    w = dict(BASE_W)
    for k, level in (frames or {}).items():
        if k in FRAMES and level:
            for m, add in FRAMES[k]["w"].items():
                w[m] += add * (2 if level >= 2 else 1)
    if any(x in (text or "").lower() for x in FAST_WORDS):
        w["decode"] += 0.5
    return {k: round(v, 2) for k, v in w.items()}


def normalize(d: dict) -> dict:
    """The request as the form (or the assistant) sent it, checked and clamped."""
    models = [str(m).strip() for m in (d.get("models") or ([d["model"]] if d.get("model") else [])) if str(m).strip()]
    if not models and not str(d.get("base_command") or "").strip():
        raise TuneError("pick a model (and one or more of its quants)")
    frames = {k: _int(v, 0, 2, 0) for k, v in (d.get("frames") or {}).items() if k in FRAMES}
    text = str(d.get("text") or "").strip()[:2000]
    if not any(frames.values()):
        frames = frames_from_text(text) or frames
    gpus = str(d.get("gpus") or "any")
    if gpus not in ("any", "1", "2"):
        gpus = "any"
    tests = d.get("tests") or {}

    def test_set(t: dict, default_speed: bool) -> dict:
        t = t or {}
        return {"speed": bool(t.get("speed", default_speed)),
                "checklists": [str(c) for c in (t.get("checklists") or []) if str(c).strip()][:8]}
    search_tests = test_set(tests.get("search"), True)
    if not search_tests["speed"] and not search_tests["checklists"]:
        search_tests["speed"] = True  # a run needs at least one test
    final_same = bool((tests.get("final") or {}).get("same", True))
    final_tests = dict(search_tests) if final_same else test_set(tests.get("final"), True)
    if not final_tests["speed"] and not final_tests["checklists"]:
        final_tests["speed"] = True
    name = re.sub(r"\s+", " ", str(d.get("name") or "")).strip()[:60]
    mtp = d.get("mtp")
    mtp = "both" if mtp == "both" else "on" if mtp in (True, "on", "1", 1) else "off"
    return {
        "models": list(dict.fromkeys(models))[:6], "text": text, "frames": frames,
        "base_command": str(d.get("base_command") or "").strip(), "base_profile": str(d.get("base_profile") or ""),
        "vision": bool(d.get("vision")), "mtp": mtp, "gpus": gpus,
        "ngram": bool(d.get("ngram")), "moe": bool(d.get("moe")), "extras": parse_extras(d.get("extras")),
        "cache_gib": _num(d.get("cache_gib"), 0.1, 512), "min_ctx": int(_num(d.get("min_ctx"), 512, 4_194_304) or 0),
        "target_decode": _num(d.get("target_decode"), 0.1, 100000), "min_prefill": _num(d.get("min_prefill"), 0.1, 1e6),
        "max_ttft_ms": _num(d.get("max_ttft_ms"), 10, 3_600_000),
        "search_runs": _int(d.get("search_runs"), *LIMITS["search"]), "final_runs": _int(d.get("final_runs"), *LIMITS["final"]),
        "tests": {"search": search_tests, "final": final_tests, "final_same": final_same},
        "use_assistant": bool(d.get("use_assistant", True)), "unload_engine": bool(d.get("unload_engine", True)),
        "save": _int(d.get("save"), 1, 3, 3), "name": name,
        "time_limit_min": _int(d.get("time_limit_min"), 0, 24 * 60, 0),
        # the watcher's limits, in seconds (the tests use small ones)
        "load_s": _int(d.get("load_s"), 5, 3600, 0), "ttft_limit_s": _int(d.get("ttft_limit_s"), 2, 1800, 0),
        "stall_s": _int(d.get("stall_s"), 5, 3600, 240),
    }


# Extra settings to try on and off, one per entry: an environment variable ("HSA_ENABLE_SDMA=0") or a flag
# ("--no-mmap", "--mlock", "-nkvo"). Checked strictly: they end up in a command line.
EXTRA_ENV = re.compile(r"^([A-Z][A-Z0-9_]{1,63})=([\w.,:/+-]{0,120})$")
EXTRA_FLAG = re.compile(r"^(--?[a-z][a-z0-9-]{0,47})(?:[ =]([\w.,:/+=-]{1,120}))?$")
SUGGESTED_EXTRAS = [
    {"value": "HSA_ENABLE_SDMA=0", "about": "AMD: copies with shader kernels instead of the SDMA engines (often helps MI50s)"},
    {"value": "HIP_FORCE_DEV_KERNARG=1", "about": "AMD: kernel arguments in device memory, quicker kernel launches (writing speed)"},
    {"value": "HSA_FORCE_FINE_GRAIN_PCIE=1", "about": "AMD, two cards: direct card-to-card access over PCIe"},
    {"value": "GGML_SCHED_N_COPIES=1", "about": "Two cards: no pipelining copies, saves VRAM, may read slower"},
    {"value": "GGML_CUDA_DISABLE_GRAPHS=1", "about": "NVIDIA: CUDA graphs off (for odd slowdowns)"},
    {"value": "--no-mmap", "about": "Read the whole model into memory instead of mapping it"},
    {"value": "--mlock", "about": "Pin the model in system RAM (MoE experts on the CPU)"},
    {"value": "--kv-unified", "about": "Parallel chats share one KV cache"},
]


def parse_extras(items) -> list[dict]:
    """[{"kind": "env"|"flag", "name", "value", "text"}] from the form's list; anything else is dropped."""
    out, seen = [], set()
    for raw in (items or [])[:12]:
        t = re.sub(r"\s+", " ", str(raw or "")).strip()
        m = EXTRA_ENV.match(t)
        if m:
            e = {"kind": "env", "name": m.group(1), "value": m.group(2), "text": t}
        else:
            m = EXTRA_FLAG.match(t)
            if not m:
                continue
            e = {"kind": "flag", "name": m.group(1), "value": m.group(2) or "", "text": t}
        if e["name"] not in seen and e["name"].lstrip("-") not in ("model", "m", "port", "host"):
            seen.add(e["name"])
            out.append(e)
    return out


# Words in the speed test's prompt when a MoE model with many experts is tuned: about 8000 tokens. A micro-batch larger
# than the prompt is never filled, so with the usual 800 words -ub 2048 and 4096 would test the same.
WIDE_MOE_WORDS = 7000


# ----- one way to launch the model ----------------------------------------------------------------------------
KEYS = ("model", "gpus", "split", "ctx", "ctk", "fa", "b", "ub", "np", "draft", "cpu_moe")
LABELS = {"model": "quant", "gpus": "GPUs", "split": "split", "ctx": "context", "ctk": "KV cache", "fa": "flash attention",
          "b": "batch", "ub": "ubatch", "np": "parallel chats", "draft": "drafting", "cpu_moe": "MoE experts on CPU %"}


def keys_for(extras: list) -> tuple:
    """The config's keys: the fixed ones and one per extra setting ("x0", "x1", ...)."""
    return KEYS + tuple(f"x{i}" for i in range(len(extras or [])))


def describe(cfg: dict, models: dict, extras: Optional[list] = None) -> str:
    """One line a person can read: "Q4_K_M · 2 GPUs layer · 64K q8_0 · ub 1024"."""
    m = models.get(cfg.get("model")) or {}
    parts = [m.get("quant") or m.get("name") or "model"]
    if cfg.get("gpus"):
        parts.append(f"{len(cfg['gpus'])} GPU{'s' if len(cfg['gpus']) > 1 else ''}" + (f" {cfg.get('split')}" if len(cfg["gpus"]) > 1 else ""))
    if cfg.get("ctx"):
        parts.append(f"{cfg['ctx'] // 1024}K {cfg.get('ctk') or 'f16'}")
    if cfg.get("fa") == "off":
        parts.append("no flash-attn")
    if cfg.get("ub"):
        parts.append(f"b {cfg.get('b')} / ub {cfg['ub']}")
    if (cfg.get("np") or 1) > 1:
        parts.append(f"{cfg['np']} chats")
    d = cfg.get("draft")
    if isinstance(d, int) and d:
        parts.append(f"MTP {d}")
    elif d == "off":
        parts.append("no MTP")
    elif isinstance(d, str) and d.startswith("ngram"):
        parts.append(d)
    if cfg.get("cpu_moe"):
        parts.append(f"{cfg['cpu_moe']}% experts on CPU")
    for i, e in enumerate(extras or []):
        if cfg.get(f"x{i}"):
            parts.append(e["text"])
    return " · ".join(parts)


def change_label(cfg: dict, base: Optional[dict], models: dict, extras: Optional[list] = None) -> str:
    if base is None:
        return "starting point"
    diff = [k for k in keys_for(extras) if cfg.get(k) != base.get(k)]
    if not diff:
        return "same as best"
    out = []
    for k in diff:
        v = cfg.get(k)
        if k == "model":
            v = (models.get(v) or {}).get("quant") or v
        elif k == "gpus":
            v = ",".join(str(g) for g in v) if v else "default"
        elif k == "ctx":
            v = f"{int(v) // 1024}K"
        elif k.startswith("x"):
            out.append(f"{(extras or [])[int(k[1:])]['text']} {'on' if v else 'off'}")
            continue
        out.append(f"{LABELS[k]} {v}")
    return ", ".join(out)


def has_extra(cmd: LaunchCommand, e: dict) -> bool:
    """Whether a command already runs with this extra setting, at this value."""
    if e["kind"] == "env":
        return cmd.env.get(e["name"]) == e["value"]
    return cmd.get(e["name"]) == (e["value"] or "")


def apply(base: LaunchCommand, cfg: dict, model: dict, extras: Optional[list] = None) -> LaunchCommand:
    """The launch command for a config: the model's starting command with the config's settings on it."""
    cmd = base.copy()
    if model.get("path"):
        cmd.set("model", model["path"])
    if cfg.get("ctx"):
        cmd.set("ctx-size", cfg["ctx"])
    if cfg.get("ctk") and cfg["ctk"] != cmd.get("cache-type-k"):  # else its own -ctv stays (turbo3 beside q8_0)
        cmd.set("cache-type-k", cfg["ctk"])
        cmd.set("cache-type-v", cfg["ctk"])
    if cfg.get("fa"):
        cmd.set("flash-attn", cfg["fa"])
    if cfg.get("ub"):
        cmd.set("ubatch-size", cfg["ub"])
        cmd.set("batch-size", max(int(cfg.get("b") or 2048), int(cfg["ub"])))
    if cfg.get("np"):
        cmd.set("parallel", cfg["np"])
    d = cfg.get("draft")
    if isinstance(d, int) and d:
        cmd.set("spec-draft-n-max", d)
    elif isinstance(d, str) and d:  # "off", or an n-gram drafter instead of the MTP head (no draft model needed)
        for f in ("model-draft", "spec-type", "spec-draft-n-max", "spec-draft-device"):
            cmd.remove(f)
        cmd.env.pop("LLAMA_ENABLE_MTP_OPT", None)
        if d.startswith("ngram"):
            cmd.set("spec-type", d)
            if d == "ngram-simple":
                cmd.set("spec-draft-n-max", 64)
    pct = int(cfg.get("cpu_moe") or 0)
    moe = model.get("_moe")
    if pct and moe:
        from .moe import layers_for
        n, everything = layers_for(moe, pct)
        cmd.remove("n-cpu-moe")
        cmd.remove("cpu-moe")
        if everything:
            cmd.set("cpu-moe", True)
        elif n:
            cmd.set("n-cpu-moe", n)
    elif "cpu_moe" in cfg and cfg.get("cpu_moe") == 0 and moe:
        cmd.remove("n-cpu-moe")
        cmd.remove("cpu-moe")
    for i, e in enumerate(extras or []):
        if not cfg.get(f"x{i}"):
            if cfg.get(f"x{i}") is False and has_extra(base, e):  # off: taken out of a command that came with it
                if e["kind"] == "env":
                    cmd.env.pop(e["name"], None)
                else:
                    cmd.remove(e["name"])
            continue
        if e["kind"] == "env":
            cmd.env[e["name"]] = e["value"]
        else:
            cmd.set(e["name"], e["value"] or True)
    if cfg.get("gpus"):
        from .gpu_pick import PICK_VAR, SELECTORS
        for var in SELECTORS:
            cmd.env.pop(var, None)
        cmd.env[PICK_VAR] = ",".join(str(g) for g in cfg["gpus"])
        if len(cfg["gpus"]) > 1:
            cmd.set("split-mode", cfg.get("split") or "layer")
        else:
            cmd.remove("split-mode")
            cmd.remove("tensor-split")
    cmd.set("port", "${PORT}")
    return cmd


# ----- watching a model answer ---------------------------------------------------------------------------------
def repeats_itself(text: str) -> str:
    """Why an answer looks like a loop, or ""."""
    from .checklists import loops
    hit = loops(text, min_len=12, times=4)
    if hit:
        return f"it repeats itself: “{hit[:80]}”"
    words = text.split()
    if len(words) >= 40 and len(set(words)) / len(words) < 0.15:
        return f"it repeats the same few words ({len(set(words))} different in {len(words)})"
    if len(text) >= 60 and max(text.count(ch) for ch in set(text)) / len(text) > 0.6:
        return "it writes the same character over and over"
    return ""


def red_png(size: int = 32) -> str:
    """A small solid red PNG as a data URL, for the vision check (no files, no network)."""
    raw = b"".join(b"\x00" + b"\xdc\x14\x14" * size for _ in range(size))

    def chunk(tag: bytes, data: bytes) -> bytes:
        return struct.pack(">I", len(data)) + tag + data + struct.pack(">I", zlib.crc32(tag + data) & 0xFFFFFFFF)
    png = b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", size, size, 8, 2, 0, 0, 0)) + \
        chunk(b"IDAT", zlib.compress(raw)) + chunk(b"IEND", b"")
    return "data:image/png;base64," + base64.b64encode(png).decode()


def stream_chat(base_url: str, messages: list, max_tokens: int, first_s: float, total_s: float,
                alive: Callable[[], bool] = lambda: True, stop: Optional[threading.Event] = None,
                on_text: Optional[Callable[[str, float, int], None]] = None) -> dict:
    """One streamed chat request, timed: {"ttft_ms", "text", "seconds", "error"}.

    The request runs in its own thread, so the watcher can give up on it: no first token within ``first_s``,
    the whole answer past ``total_s``, or the server process gone."""
    q: "queue.Queue[tuple]" = queue.Queue()
    body = json.dumps({"model": "tune", "messages": messages, "stream": True, "max_tokens": max_tokens,
                       "temperature": 0.3, "chat_template_kwargs": {"enable_thinking": False}}).encode()

    def work():
        try:
            req = urllib.request.Request(base_url.rstrip("/") + "/chat/completions", data=body,
                                         headers={"Content-Type": "application/json"})
            with urllib.request.urlopen(req, timeout=total_s + 5) as r:  # noqa: S310 - our own launch
                for raw in r:
                    line = raw.decode("utf-8", "replace").strip()
                    if not line.startswith("data:"):
                        continue
                    data = line[5:].strip()
                    if data == "[DONE]":
                        break
                    try:
                        delta = (json.loads(data).get("choices") or [{}])[0].get("delta") or {}
                    except ValueError:
                        continue
                    piece = (delta.get("content") or "") + (delta.get("reasoning_content") or "")
                    if piece:
                        q.put(("tok", piece))
            q.put(("end", None))
        except urllib.error.HTTPError as exc:
            q.put(("err", f"HTTP {exc.code}: {exc.read().decode('utf-8', 'replace')[:200]}"))
        except Exception as exc:  # noqa: BLE001 - reported as the run's failure
            q.put(("err", str(exc)))

    t0 = time.time()
    threading.Thread(target=work, daemon=True, name="tune-chat").start()
    text, first, pieces = "", None, 0
    while True:
        now = time.time()
        if stop is not None and stop.is_set():
            return {"ttft_ms": None, "text": text, "seconds": now - t0, "error": "stopped"}
        if first is None and now - t0 > first_s:
            return {"ttft_ms": None, "text": text, "seconds": now - t0,
                    "error": f"no first token after {first_s:.0f} s"}
        if now - t0 > total_s:
            return {"ttft_ms": round((first - t0) * 1000) if first else None, "text": text, "seconds": now - t0,
                    "error": f"the answer was still going after {total_s:.0f} s"}
        if not alive():
            return {"ttft_ms": None, "text": text, "seconds": now - t0, "error": "the server died while answering"}
        try:
            kind, val = q.get(timeout=0.2)
        except queue.Empty:
            continue
        if kind == "tok":
            if first is None:
                first = time.time()
            text += val
            pieces += 1  # one streamed piece is about one token
            if on_text is not None:
                on_text(text, first, pieces)
            if len(text) > 400 and repeats_itself(text):  # a loop: no need to wait for the rest of it
                return {"ttft_ms": round((first - t0) * 1000), "text": text, "seconds": time.time() - t0, "error": ""}
        elif kind == "err":
            return {"ttft_ms": None, "text": text, "seconds": time.time() - t0, "error": val}
        else:
            return {"ttft_ms": round((first - t0) * 1000) if first else None, "text": text,
                    "seconds": time.time() - t0, "error": ""}


# ----- scoring -------------------------------------------------------------------------------------------------
def score(metrics: dict, ref: dict, weights: dict, req: dict) -> tuple[float, list[str]]:
    """A run's score against the reference run (the default launch), and the targets it misses.
    1.0 per measure means "as good as the default"; speeds past a target count only a little more."""
    total, wsum, misses = 0.0, 0.0, []

    def part(name: str, rel: Optional[float]) -> None:
        nonlocal total, wsum
        if rel is None:
            return
        total += weights.get(name, 0) * rel
        wsum += weights.get(name, 0)
    d, rd = metrics.get("decode"), ref.get("decode")
    if d:
        goal = req.get("target_decode") or rd
        rel = d / goal if goal else 1.0
        part("decode", min(rel, 1.1 + 0.1 * (rel - 1.1)) if req.get("target_decode") and rel > 1.1 else rel)
        if req.get("target_decode") and d < req["target_decode"]:
            misses.append(f"writes {d:.1f} t/s, aim {req['target_decode']:.0f}")
    p, rp = metrics.get("prefill"), ref.get("prefill")
    if p:
        part("prefill", p / rp if rp else 1.0)
        if req.get("min_prefill") and p < req["min_prefill"]:
            misses.append(f"reads {p:.0f} t/s, minimum {req['min_prefill']:.0f}")
            total -= 0.5 * weights.get("prefill", 0)
    t, rt = metrics.get("ttft_ms"), ref.get("ttft_ms")
    if t:
        # +150 ms on both sides: a few milliseconds either way is noise, not a faster setup
        part("ttft", min(((rt + 150) / (t + 150)) if rt else 1.0, 3.0))
        if req.get("max_ttft_ms") and t > req["max_ttft_ms"]:
            misses.append(f"first token {t:.0f} ms, limit {req['max_ttft_ms']:.0f}")
            total -= 0.5 * weights.get("ttft", 0)
    c, rc = metrics.get("ctx"), ref.get("ctx")
    if c:
        part("ctx", math.sqrt(c / rc) if rc else 1.0)
    q = metrics.get("quality")
    if q is not None:
        rq = ref.get("quality")
        part("quality", (q / rq) if rq else q / 100 * 1.5)
    return (round(total / wsum, 4) if wsum else 0.0), misses


# ----- the tune ------------------------------------------------------------------------------------------------
@dataclass
class Tune:
    tune_id: str
    request: dict
    weights: dict
    started_at: float = field(default_factory=time.time)
    ended_at: Optional[float] = None
    state: str = "running"  # running | done | failed | stopped
    stage: str = "default"  # default | search | final | naming | done
    step: str = ""
    error: str = ""
    runs: list = field(default_factory=list)
    log: list = field(default_factory=list)
    profiles: list = field(default_factory=list)
    summary: str = ""
    plan: dict = field(default_factory=dict)
    model_names: dict = field(default_factory=dict)
    # what the current run is doing, for the live board: phase, the answer as it streams, speeds so far
    live: dict = field(default_factory=dict)
    stop_event: Any = field(default_factory=threading.Event)

    def note(self, text: str, level: str = "info") -> None:
        self.log.append({"t": time.time(), "level": level, "text": text})
        self.log = self.log[-400:]

    def to_dict(self, full: bool = True) -> dict:
        good = [r for r in self.runs if r["status"] == "ok"]
        d = {"tune_id": self.tune_id, "request": self.request, "weights": self.weights, "started_at": self.started_at,
             "ended_at": self.ended_at, "state": self.state, "running": self.state == "running", "stage": self.stage,
             "step": self.step, "error": self.error, "profiles": self.profiles, "summary": self.summary, "plan": self.plan,
             "counts": {s: {"ok": sum(1 for r in self.runs if r["stage"] == s and r["status"] == "ok"),
                            "failed": sum(1 for r in self.runs if r["stage"] == s and r["status"] == "failed"),
                            "skipped": sum(1 for r in self.runs if r["stage"] == s and r["status"] == "skipped")}
                        for s in ("default", "search", "final")},
             "best": self.best_run(good), "live": self.live,
             "title": self.title()}
        if full:
            d["runs"], d["log"] = self.runs, self.log
        else:
            d["runs"] = [{k: r.get(k) for k in ("n", "stage", "status", "score")} for r in self.runs]
        return d

    def best_run(self, good: list) -> Optional[int]:
        """The run to show as best: the saved winner, else the best final test, else the best run so far."""
        if self.profiles:
            return self.profiles[0].get("run")
        finals = [r for r in good if r["stage"] == "final"]
        pool = finals or good
        return max(pool, key=lambda r: r.get("score") or 0)["n"] if pool else None

    def title(self) -> str:
        if self.request.get("name"):
            return self.request["name"]
        names = [self.model_names.get(m) or m for m in self.request.get("models") or []]
        if len(names) > 1:  # the quants of one model: its name without the quant
            names = [re.sub(r"[-_. ]*(i?q\d\w*|f16|bf16|f32|mxfp4)$", "", names[0], flags=re.I).strip(" -_.") or names[0]]
        bubbles = [FRAMES[k]["label"].lower() for k, v in (self.request.get("frames") or {}).items() if v]
        return " · ".join(x for x in [names[0] if names else "custom command", ", ".join(bubbles)] if x)


class Rig:
    """What a tune needs from the rest of Argos. The routes build the real one; tests build one on the fake
    llama-server. Every method may raise; the tuner turns that into a failed run with the reason."""
    launch: Callable[[str, str], Any]           # (command, label) -> Run (runner.Run)
    health: Callable[[Any], bool]
    stop: Callable[[Any], None]
    read_log: Callable[[Any, int], str]
    base_url: Callable[[Any], str]              # "http://host:port"
    bench: Callable[[str, int, int, float], dict]   # (completion url, prompt words, n_predict, timeout) -> timings
    record: Callable[[Any, dict, str], Optional[str]]  # (run, timings, note) -> Benchmarks run id
    checklist: Callable[[str, dict, threading.Event, float], dict]  # (checklist id, target, stop, timeout) -> result
    estimate: Callable[[str], dict]             # command -> {"gib", "kv_gib", ...}
    cards: Callable[[], list]                   # [{"gpu": 0, "gib": 32.0}]
    model: Callable[[str], Optional[dict]]      # library model by id
    base_command: Callable[[dict, dict], str]   # (model, {"vision", "mtp"}) -> starting command
    unload_engine: Callable[[], None]
    ask: Optional[Callable[[str, str], Any]] = None   # (system, user) -> parsed JSON from the assistant
    save_profile: Callable[[str, str, dict, str], dict]  # (name, command, model, notes) -> profile
    profile_names: Callable[[], set]
    event: Callable[..., None] = lambda *a, **k: None
    close: Optional[Callable[[str], Any]] = None  # the tune ended (its state): close its log


PLAN_SYSTEM = ("You plan an automatic tuning of a llama.cpp model for a person. Reply with JSON only: "
               '{"weights": {"decode": n, "prefill": n, "ttft": n, "ctx": n, "quality": n}, '
               '"order": [setting names, most important first], "notes": "one or two short sentences"}. '
               "Weights are 0 to 3: how much each measure matters for what the person wants (decode = writing "
               "speed, prefill = reading speed, ttft = time to first token, ctx = context length, quality = test "
               "scores). Use only the setting names given.")
REVIEW_SYSTEM = ("You review the runs of an automatic llama.cpp tuning and suggest up to 3 more configs worth "
                 'trying. Reply with JSON only: {"ideas": [{"change": {setting: value}, "why": "short"}]}. '
                 "Change only the settings listed, to values from their lists. Do not repeat a config already run.")
NAME_SYSTEM = ("You name saved llama.cpp launch profiles after what the person asked for. When the keys are quants, "
               "each profile is a different quant of the model and its name must include that quant. Reply with JSON only: "
               '{"names": {key: "name"}, "summary": "three short sentences: what was found, what to use when, '
               'what failed"}. A name is at most 48 characters on one line: model, quant, what it is for, '
               "and what makes this one different (fast, long context, two GPUs).")


class Tuner:
    """Auto-tunes, one at a time (two would measure each other), kept as JSON files in ``folder``."""

    def __init__(self, folder: str, rig_factory: Callable[[], Rig], on_done: Optional[Callable[[Tune], None]] = None,
                 context: Optional[Callable[[], Any]] = None):
        self.folder = folder
        self.rig_factory = rig_factory
        self.on_done = on_done
        self.context = context  # the Flask app context, for the thread
        self._lock = threading.Lock()
        self._current: Optional[Tune] = None
        os.makedirs(folder, exist_ok=True)

    # ----- the list ----------------------------------------------------------------------------------------
    def current(self) -> Optional[Tune]:
        with self._lock:
            return self._current if self._current and self._current.state == "running" else None

    def _path(self, tune_id: str) -> str:
        if not re.fullmatch(r"tune-[\w-]+", tune_id or ""):
            raise TuneError("bad tune id")
        return os.path.join(self.folder, f"{tune_id}.json")

    def save(self, tune: Tune) -> None:
        tmp = self._path(tune.tune_id) + ".tmp"
        with open(tmp, "w", encoding="utf-8") as f:
            json.dump(tune.to_dict(), f)
        os.replace(tmp, self._path(tune.tune_id))

    def get(self, tune_id: str) -> Optional[dict]:
        with self._lock:
            if self._current and self._current.tune_id == tune_id:
                return self._current.to_dict()
        try:
            with open(self._path(tune_id), encoding="utf-8") as f:
                t = json.load(f)
            if t.get("state") == "running":  # no longer: Argos stopped in the middle of it
                t.update(state="stopped", running=False, stage="done", step="", error="Argos restarted while this ran",
                         ended_at=t.get("ended_at") or os.path.getmtime(self._path(tune_id)))
            return t
        except (OSError, ValueError):
            return None

    def list(self) -> list[dict]:
        out = []
        for name in sorted(os.listdir(self.folder), reverse=True):
            if name.endswith(".json"):
                t = self.get(name[:-5])
                if t:
                    out.append({k: t.get(k) for k in ("tune_id", "title", "state", "stage", "started_at", "ended_at",
                                                      "counts", "profiles", "error", "running")})
        return sorted(out, key=lambda t: t.get("started_at") or 0, reverse=True)

    def delete(self, tune_id: str) -> bool:
        if self.current() and self.current().tune_id == tune_id:
            return False
        try:
            os.remove(self._path(tune_id))
            return True
        except OSError:
            return False

    def stop(self, tune_id: str) -> bool:
        t = self.current()
        if not t or t.tune_id != tune_id:
            return False
        t.stop_event.set()
        return True

    def _prune(self) -> None:
        files = sorted((f for f in os.listdir(self.folder) if f.endswith(".json")), key=lambda f: os.path.getmtime(os.path.join(self.folder, f)))
        for f in files[:-KEEP_TUNES]:
            try:
                os.remove(os.path.join(self.folder, f))
            except OSError:
                pass

    # ----- starting --------------------------------------------------------------------------------------------
    def start(self, request: dict, wait: bool = False) -> Tune:
        req = normalize(request)
        with self._lock:
            if self._current and self._current.state == "running":
                raise RuntimeError("an auto-tune is already running: stop it first, or wait for it")
            tune = Tune(tune_id=f"tune-{int(time.time() * 1000)}-{os.urandom(2).hex()}", request=req,
                        weights=weights_for(req["frames"], req["text"]))
            self._current = tune
        th = threading.Thread(target=self._wrap, args=(tune,), daemon=True, name=f"autotune-{tune.tune_id}")
        th.start()
        if wait:
            th.join()
        return tune

    def _wrap(self, tune: Tune) -> None:
        if self.context is not None:
            with self.context():
                return self._work(tune)
        return self._work(tune)

    def _work(self, tune: Tune) -> None:
        rig = None
        try:
            rig = self.rig_factory()
            Session(tune, rig, lambda: self.save(tune)).run()
            tune.state = "stopped" if tune.stop_event.is_set() else "done"
        except InterruptedError:
            tune.state = "stopped"
        except Exception as exc:  # noqa: BLE001 - shown on the tune
            tune.state, tune.error = "failed", str(exc)
            tune.note(f"the tune stopped: {exc}", "error")
        tune.ended_at, tune.stage, tune.step = time.time(), "done", ""
        if rig is not None and getattr(rig, "close", None):
            try:
                rig.close(tune.state)  # its log in Logs -> Benchmarks
            except Exception:  # noqa: BLE001
                pass
        try:
            self.save(tune)
            self._prune()
        except OSError:
            pass
        if self.on_done:
            try:
                self.on_done(tune)
            except Exception:  # noqa: BLE001
                pass


class Session:
    """One tune from start to end (in the tuner's thread)."""

    def __init__(self, tune: Tune, rig: Rig, save: Callable[[], None]):
        self.t, self.rig, self._save = tune, rig, save
        self.req = tune.request
        self.models: dict[str, dict] = {}
        self.bases: dict[str, LaunchCommand] = {}
        self.ref: dict = {}
        self.best: Optional[dict] = None
        self.tried: set = set()
        self.default_cfg: Optional[dict] = None
        self.ref_rechecked = False
        self.bad: dict[tuple, int] = {}
        self.fail_streak = 0
        self.deadline = time.time() + self.req["time_limit_min"] * 60 if self.req["time_limit_min"] else None
        self.extras = self.req.get("extras") or []
        self.keys = keys_for(self.extras)

    # ----- small helpers ---------------------------------------------------------------------------------
    def step(self, text: str) -> None:
        self.t.step = text
        if self.t.live.get("status") == "running":
            self.t.live["what"] = re.sub(r"^#\d+: ", "", text)
        self.checkpoint()

    def checkpoint(self) -> None:
        if self.t.stop_event.is_set():
            raise InterruptedError
        if self.deadline and time.time() > self.deadline:
            self.t.note(f"the time limit ({self.req['time_limit_min']} min) is up: finishing with what was found", "warn")
            self.deadline = None
            raise TimeoutError
        try:
            self._save()
        except OSError:
            pass

    def ask(self, system: str, user: str):
        if not (self.req["use_assistant"] and self.rig.ask):
            return None
        try:
            return self.rig.ask(system, user)
        except Exception as exc:  # noqa: BLE001 - the tune goes on with the rules in code
            self.t.note(f"the assistant could not answer ({exc}); going on with the rules in code", "warn")
            return None

    def key(self, cfg: dict) -> str:
        return json.dumps({k: cfg.get(k) for k in self.keys}, sort_keys=True)

    # ----- setup -----------------------------------------------------------------------------------------
    def load_models(self) -> None:
        from .moe import is_wide
        for mid in self.req["models"]:
            m = self.rig.model(mid)
            if not m:
                raise TuneError(f"{mid} is not in the models folder")
            self.models[mid] = m
            self.t.model_names[mid] = m.get("name") or mid
            if self.req["vision"] and not m.get("mmproj"):
                self.t.note(f"{m.get('name') or mid} has no vision file (mmproj): it runs without vision", "warn")
            if self.req["mtp"] != "off" and not (m.get("mtp_head") or m.get("kind") == "mtp"):
                self.t.note(f"{m.get('name') or mid} has no MTP head: it runs without MTP", "warn")
            if self.req["base_command"]:
                cmd = self.req["base_command"]
            else:
                cmd = self.rig.base_command(m, {"vision": self.req["vision"], "mtp": self.req["mtp"] != "off"})
            if self.req["moe"]:
                from .gguf import read_moe
                m["_moe"] = read_moe(m["path"]) if m.get("path") else None
                if not m["_moe"]:
                    self.t.note(f"{m.get('name') or mid} is not a MoE model: experts on the CPU are not tried", "warn")
            self.bases[mid] = parse_command(cmd)
            m["_wide_moe"] = is_wide(m.get("path") or self.bases[mid].summary().get("model") or "")
        if not self.models:  # a command only (a profile): its model file stands in for the library model
            cmd = parse_command(self.req["base_command"])
            path = cmd.summary().get("model") or "model"
            self.models["command"] = {"id": "command", "name": os.path.basename(path), "path": "", "quant": "", "size": 0,
                                      "_wide_moe": is_wide(path)}
            self.t.model_names["command"] = os.path.basename(path)
            self.bases["command"] = cmd
            self.req["models"] = ["command"]

    def start_config(self, mid: str) -> dict:
        """The config the search starts from: the default command's own settings, with what was asked for."""
        s = self.bases[mid].summary()
        cards = self.cards()
        gpus = None
        if cards and self.req["gpus"] in ("1", "2"):
            n = int(self.req["gpus"])
            gpus = [c["gpu"] for c in sorted(cards, key=lambda c: -c["gib"])[:n]] if len(cards) >= n else None
            if gpus is None:
                self.t.note(f"asked for {n} GPUs, but {len(cards)} found: using what the command says", "warn")
        elif cards and len(cards) > 1:
            gpus = [sorted(cards, key=lambda c: -c["gib"])[0]["gpu"]]
        cfg = {"model": mid, "gpus": sorted(gpus) if gpus else None, "split": "layer" if gpus and len(gpus) > 1 else None,
               "ctx": s.get("ctx_size") or 8192, "ctk": s.get("cache_type_k") or "q8_0", "fa": "on",
               "b": s.get("batch_size") or 2048, "ub": s.get("ubatch_size") or 512, "np": s.get("parallel") or 1,
               "draft": (s.get("spec_draft_n_max") or 3) if self.req["mtp"] != "off" and self.has_mtp(mid) else 0,
               "cpu_moe": 0 if (self.models.get(mid) or {}).get("_moe") else None}
        cfg.update({f"x{i}": has_extra(self.bases[mid], e) for i, e in enumerate(self.extras)})
        options = self.ctx_options(mid, cfg)
        if options:
            cfg["ctx"] = options[0]
        return cfg

    def has_mtp(self, mid: str) -> bool:
        m = self.models.get(mid) or {}
        return bool(m.get("mtp_head") or m.get("kind") == "mtp" or self.bases[mid].get("spec-draft-n-max"))

    def cards(self) -> list:
        if not hasattr(self, "_cards"):
            try:
                self._cards = [c for c in self.rig.cards() if c.get("gib")]
            except Exception:  # noqa: BLE001 - no fit checks then
                self._cards = []
        return self._cards

    def command(self, cfg: dict) -> LaunchCommand:
        return apply(self.bases[cfg["model"]], cfg, self.models[cfg["model"]], self.extras)

    def ctx_options(self, mid: str, cfg: dict) -> list[int]:
        """Context lengths to try, biggest first: what the KV cache limit allows, down to the minimum asked for."""
        steps = [4096, 8192, 16384, 32768, 49152, 65536, 98304, 131072, 196608, 262144]
        train = 0
        try:
            est = self.rig.estimate(self.command({**cfg, "ctx": 4096}).to_string())
            train = int(est.get("train_ctx") or 0)
            kv4k = float(est.get("kv_gib") or 0)
        except Exception:  # noqa: BLE001
            kv4k = 0.0
        if train:
            steps = [s for s in steps if s <= train] + ([train] if train not in steps and train <= 1_048_576 else [])
        elif not kv4k:  # no model header to go on: stay near what the command asks for
            here = int(cfg.get("ctx") or 8192)
            steps = [s for s in steps if s <= max(here, 32768)]
        limit = self.req.get("cache_gib")
        if limit and kv4k:
            steps = [s for s in steps if kv4k * s / 4096 <= limit * 1.02] or steps[:1]
        if self.req["min_ctx"]:
            steps = [s for s in steps if s >= self.req["min_ctx"]] or [self.req["min_ctx"]]
        steps = sorted(set(steps), reverse=True)
        return steps[:3]

    def dims(self, cfg: dict) -> list[tuple[str, list]]:
        """Each setting the search changes, with its values to try, in the order it tries them."""
        mid = cfg["model"]
        out: list[tuple[str, list]] = []
        if len(self.req["models"]) > 1:
            out.append(("model", list(self.req["models"])))
        cards = self.cards()
        if cards and len(cards) > 1 and self.req["gpus"] == "any":
            big = [c["gpu"] for c in sorted(cards, key=lambda c: -c["gib"])]
            out.append(("gpus", [sorted(big[:1]), sorted(big[:2])]))
        if cfg.get("gpus") and len(cfg["gpus"]) > 1 or self.req["gpus"] == "2":
            # tensor: builds with tensor-parallel splitting only; a build without it fails the run, and that is all
            out.append(("split", ["layer", "row", "tensor"]))
        if (self.models.get(mid) or {}).get("_moe"):
            out.append(("cpu_moe", [0, 25, 50, 75, 100]))
        wide = bool((self.models.get(mid) or {}).get("_wide_moe"))
        ctx = int(cfg.get("ctx") or 0)
        ubs = [v for v in ([512, 1024, 2048, 4096] if wide else [256, 512, 1024, 2048]) if v <= 2048 or v <= ctx]
        if wide:  # often its largest gain, so it comes before the settings that may use up the runs
            out.append(("ub", ubs))
        out.append(("ctk", ["q8_0", "f16", "q4_0"]))
        out.append(("ctx", self.ctx_options(mid, cfg)))
        if not wide:
            out.append(("ub", ubs))
        out.append(("b", [v for v in (2048, 4096) if v >= int(cfg.get("ub") or 0)]))  # below ub it is raised to ub
        out.append(("fa", ["on", "off"]))
        if self.t.weights.get("ttft", 0) >= 0.7 or self.req["frames"].get("agent"):
            out.append(("np", [1, 2]))
        drafts: list = []
        if self.req["mtp"] != "off" and self.has_mtp(mid):
            drafts += [2, 3, 4] + (["off"] if self.req["mtp"] == "both" else [])
        if self.req["ngram"]:  # n-gram drafting: no draft model, helps answers that repeat their input (code edits)
            drafts += ["ngram-simple", "ngram-mod"]
        if drafts:
            out.append(("draft", drafts))
        for i in range(len(self.extras)):
            out.append((f"x{i}", [False, True]))
        order = [o for o in (self.t.plan.get("order") or []) if o in self.keys]
        if order:
            out.sort(key=lambda d: order.index(d[0]) if d[0] in order else len(order))
        return [(k, v) for k, v in out if len(v) > 1 or k == "ctx"]

    def fits(self, cfg: dict) -> tuple[bool, str, Optional[float]]:
        """Whether a config fits the cards it would use, from the VRAM estimate (no cards known: assume it does)."""
        if cfg.get("fa") == "off" and cfg.get("ctk") not in (None, "f16"):
            return False, "a quantized KV cache needs flash attention on", None
        try:
            est = self.rig.estimate(self.command(cfg).to_string())
        except Exception:  # noqa: BLE001
            return True, "", None
        need = float(est.get("gib") or 0)
        kv = float(est.get("kv_gib") or 0)
        if self.req.get("cache_gib") and kv > self.req["cache_gib"] * 1.05:
            return False, f"KV cache {kv:.1f} GiB is over your limit of {self.req['cache_gib']:.1f} GiB", need
        cards = self.cards()
        if not cards or not need:
            return True, "", need or None
        use = [c for c in cards if c["gpu"] in cfg["gpus"]] if cfg.get("gpus") else cards
        have = sum(c["gib"] for c in use) * 0.97
        if need > have:
            return False, f"needs about {need:.1f} GiB, the {len(use)} card(s) have {have:.1f}", need
        return True, "", need

    # ----- one run -----------------------------------------------------------------------------------------
    def add_run(self, stage: str, cfg: dict, label: str) -> dict:
        cmd = self.command(cfg)
        from .gpu_pick import resolve
        shown = cmd.copy()
        try:
            resolve(shown)
        except Exception:  # noqa: BLE001
            pass
        r = {"n": len(self.t.runs) + 1, "stage": stage, "label": label, "config": dict(cfg),
             "desc": describe(cfg, self.models, self.extras), "command": shown.to_string(), "status": "running", "reason": "",
             "metrics": {}, "tests": [], "score": None, "misses": [], "started_at": time.time(), "ended_at": None,
             "launch_id": "", "bench_ids": [], "checklist_runs": [], "log_tail": ""}
        self.t.runs.append(r)
        return r

    def skip(self, stage: str, cfg: dict, label: str, why: str) -> None:
        r = self.add_run(stage, cfg, label)
        r.update(status="skipped", reason=why, ended_at=time.time())
        self.tried.add(self.key(cfg))

    def execute(self, stage: str, cfg: dict, label: str, final: bool = False) -> dict:
        """Launch one config, test it, stop it: the run, ok or failed with the reason."""
        self.tried.add(self.key(cfg))
        r = self.add_run(stage, cfg, label)
        self.t.live = {"n": r["n"], "stage": stage, "label": label, "desc": r["desc"], "phase": "starting",
                       "started": time.time(), "what": "", "text": "", "tok_s": None, "ttft_ms": None, "speeds": [],
                       "checks": [], "lines": [], "status": "running", "reason": ""}
        run = None
        try:
            if self.req["unload_engine"]:
                self.step(f"#{r['n']}: freeing the GPUs (the engine unloads its models)")
                try:
                    self.rig.unload_engine()
                except Exception as exc:  # noqa: BLE001 - the launch may still fit
                    self.t.note(f"could not unload the engine's models: {exc}", "warn")
            self.step(f"#{r['n']}: launching {r['desc']}")
            self.t.live["phase"] = "loading"
            run = self.rig.launch(r["command"], self.t.title())
            r["launch_id"] = getattr(run, "launch_id", "")
            r["metrics"]["load_s"] = self.watch_load(run, r)
            self.test(run, r, final)
            r["status"] = "ok"
            self.fail_streak = 0
        except (InterruptedError, TimeoutError):
            r.update(status="stopped", reason="stopped")
            raise
        except RunFailed as exc:
            r.update(status="failed", reason=str(exc), haywire=isinstance(exc, Haywire))
            self.fail_streak += 1
            self.t.note(f"#{r['n']} {r['label']}: {exc}", "warn")
            self.rig.event("bench", f"auto-tune #{r['n']} failed: {exc}", level="warn")
        except Exception as exc:  # noqa: BLE001 - any surprise fails this run, not the tune
            r.update(status="failed", reason=f"unexpected error: {exc}")
            self.fail_streak += 1
            self.t.note(f"#{r['n']} {r['label']}: unexpected error: {exc}", "warn")
        finally:
            if run is not None:
                if r["status"] != "ok":
                    try:
                        r["log_tail"] = (self.rig.read_log(run, 6000) or "")[-6000:]
                    except Exception:  # noqa: BLE001
                        pass
                try:
                    self.rig.stop(run)
                except Exception:  # noqa: BLE001
                    pass
            r["ended_at"] = time.time()
            if r["status"] == "ok":
                r["score"], r["misses"] = score(r["metrics"], self.ref or r["metrics"], self.t.weights, self.req)
            self.t.live.update(status=r["status"], reason=r["reason"], phase="ended", ended=r["ended_at"],
                               score=r["score"], metrics=dict(r["metrics"]))
            try:
                self._save()
            except OSError:
                pass
        if r["status"] == "failed" and stage == "search":
            for k in self.keys:  # remember which change it was: the same value failing twice is not tried again
                if self.best and cfg.get(k) != self.best["config"].get(k):
                    bk = (k, json.dumps(cfg.get(k)))
                    self.bad[bk] = self.bad.get(bk, 0) + 1
        if self.fail_streak >= 6 and self.best is not None and stage == "search":
            self.t.note("six changes in a row failed: the search ends here, with the best found so far", "warn")
            self.fail_streak = 0
            raise TimeoutError
        if self.fail_streak >= 6 and self.best is None:
            raise TuneError("six runs in a row failed: the starting setup itself does not work. Open the failed "
                            "runs for their logs, fix the profile or Settings -> Prefab, and try again")
        return r

    def watch_load(self, run, r: dict) -> float:
        """Wait for the server to answer /health; kill it if it exits, stalls or logs a GPU error."""
        size_gib = float((self.models.get(r["config"]["model"]) or {}).get("size") or 0) / 2 ** 30
        limit = self.req["load_s"] or int(120 + size_gib * 12)
        t0, last_log, last_change = time.time(), None, time.time()
        while True:
            self.checkpoint_quiet()
            if self.rig.health(run):
                return round(time.time() - t0, 1)
            log = self.rig.read_log(run, 20000) or ""
            self.t.live["lines"] = [ln[:160] for ln in log.strip().splitlines() if ln.strip()][-8:]
            bad = ERROR_LINES.search(log)
            if bad:
                raise RunFailed(f"it failed to load: {_line_of(log, bad)}")
            if not getattr(run, "running", True):
                tail = [ln for ln in log.strip().splitlines() if ln.strip()]
                raise RunFailed(f"the server exited while loading (code {getattr(run, 'exit_code', '?')})"
                                + (f": {tail[-1][:200]}" if tail else ""))
            if log != last_log:  # the text, not its length: the tail of a long log is always as long
                last_log, last_change = log, time.time()
            elif time.time() - last_change > self.req["stall_s"]:
                raise RunFailed(f"the load stalled: no new log lines for {self.req['stall_s']} s")
            if time.time() - t0 > limit:
                raise RunFailed(f"not ready after {limit} s")
            time.sleep(0.25)

    def checkpoint_quiet(self) -> None:
        if self.t.stop_event.is_set():
            raise InterruptedError

    def alive(self, run) -> Callable[[], bool]:
        return lambda: bool(getattr(run, "running", True))

    def check_log(self, run, since: int) -> None:
        log = self.rig.read_log(run, 0) or ""
        bad = ERROR_LINES.search(log[since:]) if len(log) > since else None
        if bad:
            raise RunFailed(f"the server logged an error while testing: {_line_of(log[since:], bad)}")
        if not getattr(run, "running", True):
            raise RunFailed("the server died while testing")

    def test(self, run, r: dict, final: bool) -> None:
        url = self.rig.base_url(run)
        log_start = len(self.rig.read_log(run, 0) or "")
        tests = self.req["tests"]["final" if final else "search"]
        frames = [k for k, v in self.req["frames"].items() if v] or ["chat"]
        prompt = FRAMES[frames[0]]["prompt"]
        ttft_limit = self.req["ttft_limit_s"] or max(60, int((self.req.get("max_ttft_ms") or 0) / 1000 * 3))
        # 1. it answers, soon, and makes sense: the sanity check every run must pass (three times in the final)
        ttfts = []
        for i in range(3 if final else 1):
            self.step(f"#{r['n']}: first answer" + (f" ({i + 1}/3)" if final else ""))
            t_ask = time.time()
            self.t.live.update(phase="answer", prompt=prompt, text="", tok_s=None, ttft_ms=None)

            def on_text(text, first, n, t_ask=t_ask):
                el = time.time() - first
                self.t.live.update(text=text[-1500:], ttft_ms=round((first - t_ask) * 1000),
                                   tok_s=round(n / el, 1) if el > 0.3 else None)
            a = stream_chat(url + "/v1", [{"role": "user", "content": prompt}], 256, ttft_limit, ttft_limit + 180,
                            self.alive(run), self.t.stop_event, on_text)
            if a["error"] == "stopped":
                raise InterruptedError
            test = {"test": "first answer", "ttft_ms": a["ttft_ms"], "seconds": round(a["seconds"], 2),
                    "answer": a["text"][-1500:], "passed": False, "why": ""}
            r["tests"].append(test)
            if a["error"]:
                test["why"] = a["error"]
                raise RunFailed(f"first answer: {a['error']}")
            if not a["text"].strip():
                test["why"] = "it wrote nothing"
                raise RunFailed("first answer: it wrote nothing (a dead start)")
            loop = repeats_itself(a["text"])
            if loop:
                test["why"] = loop
                raise RunFailed(f"first answer: {loop}")
            test["passed"] = True
            ttfts.append(a["ttft_ms"])
        r["metrics"]["ttft_ms"] = sorted(ttfts)[len(ttfts) // 2]
        if self.req["vision"] and self.models[r["config"]["model"]].get("mmproj"):
            self.step(f"#{r['n']}: vision check")
            a = stream_chat(url + "/v1", [{"role": "user", "content": [
                {"type": "text", "text": "What colour is this picture? One word."},
                {"type": "image_url", "image_url": {"url": red_png()}}]}], 32, ttft_limit, ttft_limit + 60,
                self.alive(run), self.t.stop_event)
            ok = not a["error"] and "red" in a["text"].lower()
            r["tests"].append({"test": "vision", "passed": ok, "answer": a["text"][-300:],
                               "why": a["error"] or ("" if ok else "it did not see a red picture")})
            if a["error"]:
                raise RunFailed(f"vision: {a['error']}")
        self.check_log(run, log_start)
        # 2. speed, the Playground's benchmark (saved to Benchmarks -> Speed like any other)
        ctx = int(r["config"].get("ctx") or 8192)
        per_chat = ctx // max(int(r["config"].get("np") or 1), 1)
        if tests["speed"]:
            words = 3000 if self.req["frames"].get("long") else 1500 if self.req["frames"].get("coding") else 800
            if any(m.get("_wide_moe") for m in self.models.values()):  # every run of the tune, so they compare
                words = WIDE_MOE_WORDS
            words = min(words, int(per_chat * 0.6))
            sizes = [(words, 128)] * (3 if final else 1)
            if final:
                sizes.append((min(int(per_chat * 0.5 * 0.75), 24000), 64))  # half the context: does it really hold it
            decodes, prefills = [], []
            for i, (w, n) in enumerate(sizes):
                self.step(f"#{r['n']}: speed test {i + 1}/{len(sizes)} ({w} words in, {n} out)")
                self.t.live.update(phase="speed", speed_of=[i + 1, len(sizes)])
                timings = self.timed(lambda: self.rig.bench(url + "/completion", w, n, 900), 900 + 30, run, "speed test")
                d, p = float(timings.get("tokens_per_second") or 0), float(timings.get("prompt_per_second") or 0)
                test = {"test": f"speed {w} words", "decode": round(d, 2), "prefill": round(p, 1),
                        "input_tokens": timings.get("input_tokens"), "passed": bool(d > 0 and p > 0), "why": ""}
                r["tests"].append(test)
                self.t.live["speeds"].append({"test": test["test"], "decode": test["decode"], "prefill": test["prefill"]})
                if not test["passed"]:
                    test["why"] = "no speed came back"
                    raise RunFailed("speed test: the server gave no timings")
                if self.ref.get("decode") and d > self.ref["decode"] * 25:
                    test["why"] = "a speed 25 times the default's is not real"
                    raise Haywire(f"speed test went haywire: {d:.0f} t/s")
                try:
                    rid = self.rig.record(run, timings, f"auto-tune {self.t.title()} #{r['n']}: {r['label']}")
                    if rid:
                        r["bench_ids"].append(rid)
                except Exception as exc:  # noqa: BLE001 - the number still counts here
                    self.t.note(f"could not save #{r['n']}'s speed to Benchmarks: {exc}", "warn")
                if i < (3 if final else 1):
                    decodes.append(d)
                    prefills.append(p)
                self.check_log(run, log_start)
            r["metrics"]["decode"] = round(sorted(decodes)[len(decodes) // 2], 2)
            r["metrics"]["prefill"] = round(sorted(prefills)[len(prefills) // 2], 1)
            if final and len(decodes) > 1 and max(decodes) > 2 * min(decodes):
                r["misses"].append("its speed changed a lot between tries")
        r["metrics"]["ctx"] = per_chat
        # 3. checklists: graded tasks, by the model under test (no second model needs room on the GPUs)
        if tests["checklists"]:
            passed = total = 0
            for cid in tests["checklists"]:
                self.step(f"#{r['n']}: checklist {cid}")
                self.t.live.update(phase="checklist", checklist=cid)
                res = self.timed(lambda cid=cid: self.rig.checklist(cid, {"model": "tune", "base_url": url + "/v1", "label": f"auto-tune #{r['n']}",
                                                                         "profile_name": self.t.title(), "command": r["command"], "judge_url": url + "/v1"},
                                                                self.t.stop_event, 1800), 1830, run, f"checklist {cid}")
                sc = res.get("score") or {}
                r["checklist_runs"].append(res.get("run_id"))
                r["tests"].append({"test": f"checklist {res.get('name') or cid}", "passed": res.get("state") == "done",
                                   "score": sc, "run_id": res.get("run_id"), "why": res.get("error") or ""})
                self.t.live["checks"].append({"name": res.get("name") or cid, "passed": int(sc.get("passed") or 0),
                                              "total": int(sc.get("total") or 0), "ok": res.get("state") == "done"})
                if res.get("state") not in ("done",):
                    raise RunFailed(f"checklist {cid}: {res.get('error') or res.get('state')}")
                passed += int(sc.get("passed") or 0)
                total += int(sc.get("total") or 0)
                self.check_log(run, log_start)
            if total:
                r["metrics"]["quality"] = round(100 * passed / total, 1)

    def timed(self, fn: Callable[[], Any], limit: float, run, what: str):
        """Run a test in a thread, watched: give up when it runs past ``limit``, the server dies, the person stops
        the tune, or the log shows a GPU error."""
        box: dict = {}

        def work():
            try:
                box["v"] = fn()
            except Exception as exc:  # noqa: BLE001
                box["e"] = exc
        th = threading.Thread(target=work, daemon=True, name="tune-test")
        th.start()
        t0 = time.time()
        while th.is_alive():
            th.join(0.25)
            if self.t.stop_event.is_set():
                raise InterruptedError
            if not getattr(run, "running", True):
                raise RunFailed(f"{what}: the server died")
            if time.time() - t0 > limit:
                raise RunFailed(f"{what} was still going after {limit:.0f} s")
        if "e" in box:
            raise RunFailed(f"{what}: {box['e']}")
        return box["v"]

    # ----- the stages --------------------------------------------------------------------------------------
    def run(self) -> None:
        t = self.t
        self.step("reading the models")
        self.load_models()
        self.plan()
        try:
            self.default_stage()
            self.search_stage()
        except TimeoutError:
            pass
        try:
            self.final_stage()
        except TimeoutError:
            pass
        self.name_and_save()
        t.note("done")

    def plan(self) -> None:
        mid = self.req["models"][0]
        m = self.models[mid]
        facts = {"model": m.get("name"), "quants": [self.models[x].get("quant") for x in self.req["models"]],
                 "size_gib": round(float(m.get("size") or 0) / 2 ** 30, 1), "cards_gib": [c["gib"] for c in self.cards()],
                 "settings": [d[0] for d in self.dims(self.start_config(mid))]}
        user = (f"What the person wants: {self.req['text'] or '(nothing written)'}\n"
                f"Bubbles: {', '.join(FRAMES[k]['label'] + (' (more)' if v > 1 else '') for k, v in self.req['frames'].items() if v) or 'none'}\n"
                f"Targets: writing {self.req['target_decode'] or '-'} t/s, reading at least {self.req['min_prefill'] or '-'} t/s, "
                f"first token under {self.req['max_ttft_ms'] or '-'} ms\nFacts: {json.dumps(facts)}\n"
                f"Weights from the bubbles: {json.dumps(self.t.weights)}")
        self.step("the assistant plans the tune")
        p = self.ask(PLAN_SYSTEM, user)
        if isinstance(p, dict):
            w = p.get("weights") if isinstance(p.get("weights"), dict) else {}
            for k in BASE_W:
                v = _num(w.get(k), 0, 3) if w.get(k) not in (0, "0") else 0.0
                if v is not None:  # blend: the bubbles stay half of it, so one odd answer cannot undo them
                    self.t.weights[k] = round((self.t.weights[k] + v) / 2, 2)
            order = [str(o) for o in (p.get("order") or []) if str(o) in self.keys]
            self.t.plan = {"order": order, "notes": str(p.get("notes") or "")[:400], "from": "assistant"}
            self.t.note("assistant's plan: " + (self.t.plan["notes"] or "weights " + json.dumps(self.t.weights)))
        else:
            self.t.plan = {"order": [], "notes": "", "from": "rules"}

    def default_stage(self) -> None:
        self.t.stage = "default"
        mid = self.req["models"][0]
        s = self.bases[mid].summary()
        cfg = {"model": mid, "gpus": None, "split": None, "ctx": s.get("ctx_size") or None, "ctk": s.get("cache_type_k"),
               "fa": None, "b": s.get("batch_size"), "ub": None, "np": s.get("parallel"), "draft": 0, "cpu_moe": None}
        self.default_cfg = cfg
        r = self.execute("default", cfg, "default launch (Settings -> Prefab, nothing changed)")
        if r["status"] == "ok":
            self.ref = dict(r["metrics"])
            r["score"], r["misses"] = score(r["metrics"], self.ref, self.t.weights, self.req)
        else:
            self.t.note("the default launch failed: runs are compared with the first one that works instead", "warn")

    def recheck_default(self) -> bool:
        """A run came out 25 times faster than the default. Once per tune, measure
        the default again: a first launch on a busy machine (cold disk, another
        model loading) can be the slow one. True when the new default speed is
        believable and the reference changed."""
        if self.ref_rechecked or not self.default_cfg or not self.ref.get("decode"):
            return False
        self.ref_rechecked = True
        old = self.ref["decode"]
        self.t.note(f"a run came out more than 25 times faster than the default ({old} t/s): measuring the default again")
        self.tried.discard(self.key(self.default_cfg))
        saved, self.ref = self.ref, {}  # no haywire check against the number being checked
        try:
            r = self.execute("default", self.default_cfg, "default launch again (its first speed looked too slow)")
        finally:
            self.ref = saved
        if r["status"] != "ok" or not r["metrics"].get("decode") or r["metrics"]["decode"] <= old * 3:
            self.t.note("the default is just as slow the second time: fast runs still count as haywire", "warn")
            return False
        self.ref = dict(r["metrics"])
        for x in self.t.runs:
            if x["status"] == "ok":
                x["score"], x["misses"] = score(x["metrics"], self.ref, self.t.weights, self.req)
        self.t.note(f"the default now writes {self.ref['decode']} t/s: runs are compared with that")
        return True

    def try_config(self, cfg: dict, label: str) -> Optional[dict]:
        if self.key(cfg) in self.tried:
            return None
        for k in self.keys:
            if self.best and cfg.get(k) != self.best["config"].get(k) and self.bad.get((k, json.dumps(cfg.get(k))), 0) >= 2:
                what = self.extras[int(k[1:])]["text"] if k.startswith("x") else f"{LABELS[k]} {cfg.get(k)}"
                self.skip("search", cfg, label, f"{what} failed twice already")
                return None
        ok, why, _ = self.fits(cfg)
        if not ok:
            self.skip("search", cfg, label, why)
            return None
        r = self.execute("search", cfg, label)
        if r.get("haywire") and self.recheck_default():
            self.tried.discard(self.key(cfg))  # the default was the odd one: this config gets a fair go
            r = self.execute("search", cfg, label + " (again, after the default was measured again)")
        if r["status"] == "ok":
            if not self.ref:
                self.ref = dict(r["metrics"])
                for x in self.t.runs:
                    if x["status"] == "ok":
                        x["score"], x["misses"] = score(x["metrics"], self.ref, self.t.weights, self.req)
            if self.best is None or (r["score"] or 0) > (self.best["score"] or 0):
                if self.best is not None:
                    self.t.note(f"#{r['n']} is the new best ({r['label']}: score {r['score']:.2f})")
                self.best = r
        return r

    def search_stage(self) -> None:
        self.t.stage = "search"
        budget = self.req["search_runs"]
        attempts = budget * 2 + 5
        done = lambda: sum(1 for r in self.t.runs if r["stage"] == "search" and r["status"] == "ok")  # noqa: E731
        tries = lambda: sum(1 for r in self.t.runs if r["stage"] == "search" and r["status"] in ("ok", "failed"))  # noqa: E731
        start = self.start_config(self.req["models"][0])
        if (self.models[start["model"]].get("_moe")) and not self.fits(start)[0]:
            for pct in (25, 50, 75, 100):  # too big for the cards: move experts to the CPU until it fits
                if self.fits({**start, "cpu_moe": pct})[0]:
                    start = {**start, "cpu_moe": pct}
                    self.t.note(f"it does not fit the cards as it is: starting with {pct}% of the experts on the CPU")
                    break
        self.try_config(start, "starting point: " + describe(start, self.models, self.extras))
        if self.best is None:  # make the start fit: smaller context first
            for c in self.ctx_options(start["model"], start)[1:] + [8192, 4096]:
                if done() or tries() >= attempts:
                    break
                self.try_config({**start, "ctx": c}, f"starting point at {c // 1024}K")
        if self.best is None:
            started = any(x.get("launch_id") or x["metrics"].get("load_s") for x in self.t.runs if x["stage"] == "search")
            raise TuneError(("every starting config failed its tests" if started else "no config even started")
                            + ": open the failed runs for the reason")
        reserve = min(3, max(1, budget // 5)) if self.req["use_assistant"] and self.rig.ask else 0
        for _pass in range(2):
            improved = False
            for name, values in self.dims(self.best["config"]):
                for v in values:
                    if done() >= budget - reserve or tries() >= attempts:
                        break
                    base = self.best
                    cfg = {**base["config"], name: v}
                    if name == "gpus":
                        cfg["split"] = "layer" if len(v) > 1 else None
                    if name == "ub":  # a micro-batch is never larger than the batch
                        cfg["b"] = max(int(cfg.get("b") or 2048), v)
                    r = self.try_config(cfg, change_label(cfg, base["config"], self.models, self.extras))
                    improved = improved or (r is not None and r is self.best)
            if not improved:
                break
        # the assistant's ideas, then pairs of the best changes, while runs are left
        if done() < budget and tries() < attempts:
            self.review()
        if done() < budget and tries() < attempts:
            self.combine(budget, attempts, done, tries)

    def review(self) -> None:
        good = sorted((r for r in self.t.runs if r["status"] == "ok"), key=lambda r: -(r["score"] or 0))[:8]
        failed = [r for r in self.t.runs if r["status"] == "failed"][-5:]
        dims = {k: v for k, v in self.dims(self.best["config"])}
        user = ("Runs (best first): " + json.dumps([{"config": {k: r["config"].get(k) for k in self.keys}, "score": r["score"],
                                                     "metrics": r["metrics"]} for r in good])
                + "\nFailed: " + json.dumps([{"config": {k: r["config"].get(k) for k in self.keys}, "why": r["reason"]} for r in failed])
                + "\nSettings and values: " + json.dumps(dims) + f"\nWeights: {json.dumps(self.t.weights)}")
        self.step("the assistant reads the runs")
        ans = self.ask(REVIEW_SYSTEM, user)
        ideas = (ans or {}).get("ideas") if isinstance(ans, dict) else None
        for idea in (ideas or [])[:3]:
            change = idea.get("change") if isinstance(idea, dict) else None
            if not isinstance(change, dict):
                continue
            cfg = dict(self.best["config"])
            for k, v in change.items():
                if k in dims and (v in dims[k] or str(v) in [str(x) for x in dims[k]]):
                    cfg[k] = next(x for x in dims[k] if str(x) == str(v))
            if self.key(cfg) in self.tried:
                continue
            why = str(idea.get("why") or "")[:120]
            r = self.try_config(cfg, "assistant: " + change_label(cfg, self.best["config"], self.models, self.extras) + (f" ({why})" if why else ""))
            if r:
                r["by"] = "assistant"

    def combine(self, budget, attempts, done, tries) -> None:
        """Pairs of the changes that came closest to the best, for the runs that are left."""
        base = self.best["config"]
        near = sorted((r for r in self.t.runs if r["status"] == "ok" and r is not self.best), key=lambda r: -(r["score"] or 0))[:5]
        changes = [{k: r["config"][k] for k in self.keys if r["config"].get(k) != base.get(k)} for r in near]
        for i in range(len(changes)):
            for j in range(i + 1, len(changes)):
                if done() >= budget or tries() >= attempts:
                    return
                if set(changes[i]) & set(changes[j]):
                    continue
                cfg = {**base, **changes[i], **changes[j]}
                self.try_config(cfg, "together: " + change_label(cfg, base, self.models, self.extras))

    def final_stage(self) -> None:
        self.t.stage = "final"
        good = sorted((r for r in self.t.runs if r["status"] == "ok" and r["stage"] in ("search", "default")),
                      key=lambda r: -(r["score"] or 0))
        picks, seen = [], set()
        for r in good:
            k = self.key(r["config"])
            if k not in seen:
                seen.add(k)
                picks.append(r)
        # the fastest writer and the longest context get a place too, when they are not already in
        for extra in (max(good, key=lambda r: r["metrics"].get("decode") or 0, default=None),
                      max(good, key=lambda r: r["metrics"].get("ctx") or 0, default=None)):
            if extra is not None and extra in picks[self.req["final_runs"]:]:
                picks.remove(extra)
                picks.insert(max(self.req["final_runs"] - 1, 0), extra)
        count = self.req["final_runs"]
        if len(self.req["models"]) > 1:  # every quant is its own model with its own profile: its best goes first
            per = []
            for mid in self.req["models"]:
                top = next((r for r in picks if r["config"]["model"] == mid), None)
                if top is not None:
                    per.append(top)
            picks = per + [r for r in picks if r not in per]
            count = max(count, len(per))
        picks = picks[:count]
        for src in picks:
            r = self.execute("final", src["config"], f"final test of #{src['n']}: {src['desc']}", final=True)
            r["from"] = src["n"]
            r["perfect"] = r["status"] == "ok" and all(x.get("passed") for x in r["tests"])
            if r["status"] == "ok" and not r["perfect"]:
                r["misses"].append("not every test passed")

    def name_and_save(self) -> None:
        self.t.stage = "naming"
        finals = [r for r in self.t.runs if r["stage"] == "final" and r["status"] == "ok"]
        pool = [r for r in finals if r.get("perfect")] or finals
        if not pool:
            self.t.note("no config passed the final tests, so no profile was saved", "warn")
            self.t.summary = self.t.summary or "No config passed the final tests. Open the failed runs for the reasons."
            return
        multi = len(self.req["models"]) > 1
        roles: list[tuple[str, dict]] = []
        if multi:  # two quants are two models: the best of each, as its own profile
            for mid in self.req["models"]:
                mine = [r for r in finals if r["config"]["model"] == mid]
                mine = [r for r in mine if r.get("perfect")] or mine
                q = self.models[mid].get("quant") or mid
                if mine:
                    roles.append((q, max(mine, key=lambda r: r["score"] or 0)))
                else:
                    self.t.note(f"{q}: no config passed the final tests, so it has no profile", "warn")
        else:
            roles.append(("best", max(pool, key=lambda r: r["score"] or 0)))
            fastest = max(pool, key=lambda r: r["metrics"].get("decode") or 0)
            longest = max(pool, key=lambda r: r["metrics"].get("ctx") or 0)
            for role, r in (("fastest", fastest), ("context", longest)):
                if all(self.key(r["config"]) != self.key(x["config"]) for _, x in roles):
                    roles.append((role, r))
            roles = roles[:self.req["save"]]
        names = {role: self.code_name(role, r) for role, r in roles}
        self.step("the assistant names the profiles")
        ans = self.ask(NAME_SYSTEM, "Asked for: " + (self.req["text"] or self.t.title()) + "\nProfiles: " + json.dumps(
            [{"key": role, "config": r["desc"], "metrics": r["metrics"], "score": r["score"], "suggested": names[role]} for role, r in roles])
            + "\nFailed runs: " + json.dumps([r["reason"] for r in self.t.runs if r["status"] == "failed"][:6]))
        if isinstance(ans, dict):
            for role, n in (ans.get("names") or {}).items() if isinstance(ans.get("names"), dict) else []:
                n = re.sub(r"\s+", " ", str(n)).strip()
                if role in names and 3 <= len(n) <= 60 and "\n" not in n:
                    if multi and role.lower() not in n.lower():
                        n = f"{n} {role}"[:60]  # the quant stays in the name: it is what tells the two apart
                    names[role] = n
            if isinstance(ans.get("summary"), str):
                self.t.summary = ans["summary"].strip()[:1200]
        if not self.t.summary:
            self.t.summary = self.code_summary(roles)
        taken = set(self.rig.profile_names())
        for role, r in roles:
            name = names[role]
            base, i = name, 2
            while name in taken:
                name, i = f"{base} {i}", i + 1
            taken.add(name)
            cmd = self.command(r["config"])
            from .gpu_pick import resolve
            try:
                resolve(cmd)
            except Exception:  # noqa: BLE001
                pass
            m = r["metrics"]
            notes = (f"Auto-tune {time.strftime('%Y-%m-%d')} for: {self.req['text'] or self.t.title()}. "
                     f"{role}: writes {m.get('decode', '-')} t/s, reads {m.get('prefill', '-')} t/s, first token "
                     f"{m.get('ttft_ms', '-')} ms, {m.get('ctx', 0) // 1024}K context per chat"
                     + (f", checklists {m['quality']}%" if m.get("quality") is not None else "") + ".")
            try:
                p = self.rig.save_profile(name, cmd.to_string(), self.models[r["config"]["model"]], notes)
                self.t.profiles.append({"role": "best" if multi else role, "quant": self.models[r["config"]["model"]].get("quant") or "",
                                        "name": p.get("name") or name, "profile_id": p.get("profile_id"),
                                        "run": r["n"], "metrics": m, "desc": r["desc"], "command": cmd.to_string()})
                self.t.note(f"saved profile “{name}” ({role})")
            except Exception as exc:  # noqa: BLE001 - shown; the person can save it from the run
                self.t.note(f"could not save the profile {name}: {exc}", "error")

    def code_name(self, role: str, r: dict) -> str:
        m = self.models[r["config"]["model"]]
        model = re.sub(r"[-_. ]*(i?q\d[\w]*|f16|bf16|f32|mxfp4)$", "", m.get("name") or "model", flags=re.I).strip(" -_.")
        quant = m.get("quant") or ""
        frames = [k for k, v in sorted(self.req["frames"].items(), key=lambda kv: -kv[1]) if v][:2]
        what = " ".join(FRAMES[k]["label"].split(" /")[0].split()[0].lower() for k in frames)
        tag = {"fastest": "fast", "context": f"{(r['metrics'].get('ctx') or 0) // 1024}K"}.get(role, "")
        gpus = r["config"].get("gpus")
        bits = [model[:24], quant, what, tag, f"{len(gpus)}GPU" if gpus and len(gpus) > 1 else ""]
        if self.req["name"]:  # your name, with the quant when there are several (each is its own profile)
            own = self.req["name"] + (f" {quant}" if len(self.req["models"]) > 1 and quant else "")
            return own + (f" {tag}" if tag else "")
        return " · ".join(b for b in bits if b)[:60]

    def code_summary(self, roles) -> str:
        best = roles[0][1]
        m, ref = best["metrics"], self.ref
        out = [f"Best: {best['desc']}, writing {m.get('decode', '-')} t/s and reading {m.get('prefill', '-')} t/s"
               + (f" (the default wrote {ref['decode']} t/s)" if ref.get("decode") else "") + "."]
        failed = [r for r in self.t.runs if r["status"] == "failed"]
        if failed:
            out.append(f"{len(failed)} run(s) failed, for example: {failed[0]['label']}: {failed[0]['reason']}.")
        return " ".join(out)


class RunFailed(Exception):
    pass


class Haywire(RunFailed):
    """A speed far above the default's: the number, or the default, is wrong."""


def _line_of(text: str, m: "re.Match") -> str:
    start = text.rfind("\n", 0, m.start()) + 1
    end = text.find("\n", m.end())
    return text[start:end if end >= 0 else len(text)].strip()[:240]


def shell_quote(s: str) -> str:
    return shlex.quote(s)


__all__ = ["FRAMES", "Rig", "RunFailed", "Session", "Tune", "TuneError", "Tuner", "apply", "describe", "frames_from_text",
           "normalize", "repeats_itself", "score", "stream_chat", "weights_for"]


# ----- memory: what each tune found, for the assistant ---------------------------------------------------------
def memory_records(t: dict) -> list[tuple[str, str, float, str]]:
    """A finished tune as memory records: one for the tune (request, default, best, what helped, what broke, the
    profiles), and one per run that counted or was killed, so "what's the best ubatch for qwen on two MI50s" or
    "why did q4_0 cache fail" finds it."""
    from datetime import datetime
    tid, req, runs = t.get("tune_id") or "", t.get("request") or {}, t.get("runs") or []
    when = datetime.fromtimestamp(t.get("started_at") or 0).strftime("%Y-%m-%d")
    ended = float(t.get("ended_at") or t.get("started_at") or 0)
    bubbles = ", ".join(k + ("+" if v == 2 else "") for k, v in (req.get("frames") or {}).items() if v)

    def nums(m: dict) -> str:
        bits = []
        if m.get("decode") is not None:
            bits.append(f"writes {m['decode']:.1f} t/s")
        if m.get("prefill") is not None:
            bits.append(f"reads {m['prefill']:.0f} t/s")
        if m.get("ttft_ms") is not None:
            bits.append(f"first token {m['ttft_ms']:.0f} ms")
        if m.get("ctx"):
            bits.append(f"{m['ctx']} context per chat")
        if m.get("quality") is not None:
            bits.append(f"checklists {m['quality']:.0f}%")
        if m.get("load_s") is not None:
            bits.append(f"loads in {m['load_s']:.0f} s")
        return ", ".join(bits)

    out = []
    done = [r for r in runs if r.get("status") in ("ok", "failed")]
    default = next((r for r in done if r.get("stage") == "default" and r.get("status") == "ok"), None)
    best = next((r for r in done if r.get("n") == t.get("best")), None)
    helped = sorted((r for r in done if r.get("stage") == "search" and r.get("status") == "ok" and r.get("score") is not None),
                    key=lambda r: -r["score"])
    killed = [r for r in done if r.get("status") == "failed"]
    text = (f"Auto-tune {when} of {', '.join(req.get('models') or []) or 'a custom command'}"
            + (f" for “{req['text'][:200]}”" if req.get("text") else "") + (f" ({bubbles})" if bubbles else "")
            + f": {t.get('state')}, {len(done)} runs, {len(killed)} killed."
            + (f" Default: {default['desc']}, {nums(default.get('metrics') or {})}." if default else "")
            + (f" Best (score {best.get('score')} x the default): {best['desc']}, {nums(best.get('metrics') or {})}." if best else "")
            + (" Changes by score: " + "; ".join(f"{r['label']} {r['score']:.2f}" for r in helped[:6]) + "." if helped else "")
            + (" Worst changes: " + "; ".join(f"{r['label']} {r['score']:.2f}" for r in helped[-3:]) + "." if len(helped) > 6 else "")
            + (" Killed: " + "; ".join(f"{r['label']}: {(r.get('reason') or '')[:120]}" for r in killed[:6]) + "." if killed else "")
            + (" Saved profiles: " + "; ".join(f"{p.get('name')} ({p.get('desc')})" for p in t.get("profiles") or []) + "." if t.get("profiles") else "")
            + (f" Error: {t['error']}" if t.get("error") else ""))
    out.append(("autotune", tid, ended, text))
    for r in done:
        m = r.get("metrics") or {}
        rt = (f"Auto-tune run {when} #{r.get('n')} ({r.get('stage')}, {r.get('label')}): {r.get('desc')}. "
              + (f"Counted: {nums(m)}, score {r.get('score')} x the default" + (f"; misses: {'; '.join(r['misses'])}" if r.get("misses") else "")
                 if r.get("status") == "ok" else f"Killed: {r.get('reason')}")
              + f". Command: {(r.get('command') or '')[:300]}")
        out.append(("autotune-run", f"{tid}|{r.get('n')}", float(r.get("ended_at") or ended), rt))
    return out


def memory_source(tuner: "Tuner") -> Callable[[], list]:
    """Finished tunes as memory records. A finished tune's file never changes, so each is read once."""
    seen: dict[str, list] = {}

    def tunes() -> list:
        try:
            names = {n[:-5] for n in os.listdir(tuner.folder) if n.endswith(".json")}
        except OSError:
            return []
        for gone in set(seen) - names:
            seen.pop(gone, None)
        cur = tuner.current()
        for tid in names - set(seen):
            if cur is not None and cur.tune_id == tid:
                continue
            t = tuner.get(tid)
            if not t or t.get("state") == "running":
                continue
            seen[tid] = memory_records(t)
        return [rec for recs in seen.values() for rec in recs]

    return tunes
