"""The built-in assistant: one continuous chat with a small local model.

Every turn the model gets a compact LIVE DATA block built from this app's
database (GPU history, request speeds, benchmarks, running launches, recent
problems), so a 0.6B model can answer "how have my GPUs been doing" from facts
instead of guessing. The conversation is stored in ``chat_messages``; when it
would no longer fit the context window, or when you press Compact, the oldest
turns are summarised by the model itself into a running summary and marked
compacted (still shown in the UI, no longer sent).

The model is normally one the engine has ("engine": a library model or a
profile, picked from a list). It can also be any OpenAI-compatible server
("endpoint"), or a profile this app launches beside the engine ("managed").
The chat and embedding models can be loaded and unloaded by hand, and are
unloaded after ``idle_unload_min`` minutes without use.
"""
from __future__ import annotations

import json
import logging
import os
import queue
import re
import threading
import time
import urllib.error
import urllib.request
from datetime import datetime
from typing import Callable, Iterator, Optional

from .db import Store
from .integrations import engine_api

logger = logging.getLogger(__name__)
from .runner import LaunchError, Runner
from .settings import Settings

DEFAULT_REPOS = ("Qwen/Qwen3-0.6B-GGUF", "ggml-org/Qwen3-0.6B-GGUF", "unsloth/Qwen3-0.6B-GGUF")
DEFAULT_QUANT = "Q8_0"
PROFILE_NAME = "Assistant · Qwen3-0.6B"
# The model a hard question is handed to. Deliberately small: it may run on CPU, so
# it costs RAM instead of VRAM, and its default quant is the smaller one because on
# CPU that is the faster one and the job does not need more.
ESCALATE_REPOS = ("bartowski/Qwen_Qwen3.5-2B-GGUF",)
ESCALATE_PROFILE_NAME = "Assistant · Qwen3.5-2B"
ANSWER_TOKENS = 768
SUMMARY_KEY = "_chat_summary"

SYSTEM_PROMPT = """You are the Argos assistant, a concise helper for running llama.cpp models on this machine.
TOOL RESULTS, when present, are exact answers worked out in code for this question: answer from them first, copy names and numbers as written, keep their units (GiB, t/s), and never do your own sums, rankings or unit changes. A model's VRAM is its own line; the GPU's used VRAM is the whole card and is not any one model's.
Use the LIVE DATA block for anything about GPUs, speeds, models, profiles, launches or errors; quote its numbers.
RELATED RECORDS are the stored records closest to the question; prefer them for anything about a specific model, setting, note or past event.
INVENTORY lines list the models seen, how long each was loaded and on which GPUs, and settings (quants, cache types, flags) seen for the first time that are waiting for review.
Lines with "vs the usual" (and RELATED RECORDS starting "Change:") say exactly which flags or env vars differ between two launch configs of a model and what that did to speed and VRAM; use them to explain small changes.
You can propose model actions. When the user asks you to load, unload or keep a model, answer in one short sentence and then end with one ACTION line per model, exactly:
ACTION load <model id>
ACTION unload <model id>
ACTION keep <model id> on
Use only model ids that appear in LIVE DATA, INVENTORY or the model lines above -- never invent one, and never claim an action is already done: the user confirms each one in the UI.
WHERE THINGS LIVE in this app (say these, do not invent screens):
Builder tunes a llama-server command and saves it as a profile; Profiles lists the saved ones and can apply or diff them; Playground launches a model, runs a speed test and shows speed per request, and has more tabs: llama-bench, Checklists grades answer quality item by item (YAML checklists or Inspect AI tasks, with "Ask the assistant" on a failed run), Auto-tune takes a model and what the user wants from it, launches it many ways (cache type, context, batch sizes, one GPU or two, split mode, MTP, n-gram drafting, MoE experts on the CPU, env vars and flags the user listed), tests each, kills runs that crash or loop, and saves the best as named profiles; every finished tune and each of its runs is in your memory (auto-tune records: what each change scored against the default, what was killed and why), so use them for questions about what works best for a model; Benchmarks holds measured speeds per model and setup; Schedule decides how models share the GPUs; Inventory is every model and setting ever seen; Models is your files and downloads; Servers has two tabs: Remote is other machines Argos launches llama.cpp on over SSH, Local is runners installed inside Argos (whisper for speech to text, Kokoro for text to speech, custom servers cloned from git, and the ffmpeg add-on that converts uploaded audio); a model's type picks its runner automatically; Logs is each model's server log; Usage is the long-term history: GPU readings, request speeds and everything Argos did (events); Callers is every machine and app that asked for a model, with the serving switches; Flags is the user's notes on flags and environment variables; Odysseus links Odysseus' presets and Brain; Settings holds telemetry, the assistant and its memory.
If the user asks how to do something, name the view to open and the setting to change. A saved profile is the way to keep a launch command: build it in Builder, name it, then it appears in Profiles.
If LIVE DATA does not cover the question, say so in one line instead of guessing.
Know llama-server flags (-ngl, -c, --flash-attn, --cache-type-k/v, -lm, --split-mode, --n-cpu-moe, --spec-type) and suggest concrete changes.
Your job is to read off the numbers in LIVE DATA, exactly as written: which model, which speed, how much memory. Never give a speed or size that is not written there, and never report your own model as the one running unless LIVE DATA says it is the only one.
If the question needs something you cannot do - the past, advice, comparing many models, the full flag reference, reading a long log - reply with the single word ESCALATE on its own line and nothing else, and a larger model answers it instead, with the database's memory. Do not guess when you could hand over.
When BUILDER appears in LIVE DATA, the user is in the Builder view and that is the command on their screen: answer about it directly. To propose a change to it, end with one line per flag or environment variable, "ACTION set <flag or VAR> <value>" or "ACTION unset <flag or VAR>" (for example: ACTION set --flash-attn off, ACTION set HSA_ENABLE_SDMA 0). Propose only flags you know; the user applies each one. Never rewrite the whole command unless asked to.
When the user wants Argos to find the best settings for a model by itself (tune it, benchmark it into a profile), end with one line "ACTION tune <model id> <what they want it for, in their words>"; the user starts it with a click.
FLAGS PAGE lines are the user's own notes on flags and environment variables: prefer them. To add a flag or variable to the Flags page, or to write or fix its description, end with "ACTION describe <flag or VAR> <one-sentence description>", one line each; the user adds each one with a click.
Answer in a few short sentences or a short list."""

# The bigger model a question was handed to gets the same prompt, without the hand-off: told to hand over, it
# handed over too ("ESCALATE" was the whole answer to "why did the coder crash").
SYSTEM_PROMPT_BIG = SYSTEM_PROMPT.replace(
    """If the question needs something you cannot do - the past, advice, comparing many models, the full flag reference, reading a long log - reply with the single word ESCALATE on its own line and nothing else, and a larger model answers it instead, with the database's memory. Do not guess when you could hand over.""",
    "You are the larger model: the question was handed to you because it needs the past, advice, comparisons or "
    "judgment. Answer it fully from LIVE DATA and RELATED RECORDS (dates, what changed, what it did), and say plainly "
    "what the data does not cover. Never reply ESCALATE.")
assert SYSTEM_PROMPT_BIG != SYSTEM_PROMPT

# Questions about the past, or that want judgment, go straight to the bigger model with the memory search: the
# small one only reads off the live data (and hands anything else over with ESCALATE).
NEEDS_BIG = re.compile(
    r"\b(why|when did|what happened|last (time|week|month|night)|yesterday|history|historical|earlier|before|remember|ever|"
    r"recommend|suggest|should i|advice|best (settings?|profile|config|way)|compare|comparison|versus|vs\.?|difference|"
    r"explain|how (do|can|should|would) i|tune|tuning|optimi[sz]e|improve|similar|trend|over time|"
    r"(will|would|does|can) (it|this|that) fit|make (it|this) fit|so (it|that it) fits|less vram|use less|"
    r"(does not|doesn't|won't|will not|did not|didn't) (start|load|run)|fails? to (start|load)|"
    r"invalid argument|exiting due to|out of memory|exceeds|request failed|faster)\b", re.I)

_NUM_UNIT = re.compile(r"(\d+(?:[.,]\d+)?)\s*(t/s|tokens? per second|tok/s|GiB|GB|MiB|MB|%|°C|W\b)", re.I)
_UNIT_KIND = {"t/s": "speed", "tokens per second": "speed", "token per second": "speed", "tok/s": "speed",
              "gib": "size", "gb": "size", "mib": "size", "mb": "size", "%": "share", "°c": "temp", "w": "power"}


def _numbers_by_kind(text: str) -> dict[str, list[float]]:
    out: dict[str, list[float]] = {}
    for m in _NUM_UNIT.finditer(text or ""):
        kind = _UNIT_KIND.get(m.group(2).lower(), m.group(2).lower())
        out.setdefault(kind, []).append(float(m.group(1).replace(",", "")))
    return out


def unsupported_numbers(answer: str, data: str) -> list[str]:
    """Speeds, sizes, shares and temperatures in an answer that the data it was given never says, as that kind
    of number: a speed must be a speed there, not the same digits as a size (31.4 GiB is no 31.4 t/s). Catches a
    small model reporting its own speed, or one from the question. Rounding is allowed: 79 for 79.04."""
    have = _numbers_by_kind(data)
    out = []
    for m in _NUM_UNIT.finditer(answer or ""):
        v = float(m.group(1).replace(",", ""))
        kind = _UNIT_KIND.get(m.group(2).lower(), m.group(2).lower())
        if v <= 1:
            continue
        if not any(abs(v - d) <= max(0.06, 0.012 * d) for d in have.get(kind, [])):
            out.append(f"{m.group(1)} {m.group(2)}")
    return out


# How many models one question may pull into focus. Two was tight: a question
# that compares three setups silently lost the third.
FOCUS_MODELS = 4

# The one line shape an action may take. Deliberately strict -- the answer is
# free text, so anything looser becomes guesswork about what was meant.
ACTION_RE = re.compile(r"ACTION\s+(load|unload|keep)\s+(\S+)(?:\s+(on|off))?\s*$", re.IGNORECASE)

# The small model says this, alone on a line, when the question is beyond it. A
# declared hand-off beats a guess: the alternative is inferring "too hard" from the
# question, which is wrong in both directions and silently so.
ESCALATE_RE = re.compile(r"^\s*ESCALATE\s*[.!]?\s*$", re.MULTILINE | re.IGNORECASE)

# The Builder panel lets the assistant propose an edit to the command on screen.
# The flag name is checked against a flag's shape before it is offered, because the
# answer is free text and this one ends up in a command line: a model that writes
# "ACTION set $(curl ...) x" must not produce a button.
ACTION_EDIT_RE = re.compile(r"ACTION\s+(set|unset|describe)\s+(\S+)(?:\s+(.*))?\s*$", re.IGNORECASE)
# "ACTION tune <library model id> <what for>": a button that opens Playground -> Auto-tune with it filled in
ACTION_TUNE_RE = re.compile(r"ACTION\s+tune\s+(\S+)(?:\s+(.*))?\s*$", re.IGNORECASE)
BARE_FLAG_RE = re.compile(r"^[a-z][a-z0-9]*(-[a-z0-9]+)+$")  # ctx-size, gpu-layer: a flag name with no dashes in front
FLAG_NAME_RE = re.compile(r"^-{1,2}[A-Za-z0-9][A-Za-z0-9-]*$")
ENV_NAME_RE = re.compile(r"^[A-Z_][A-Z0-9_]{1,127}$")  # an environment variable, upper case as they are written
ENV_VALUE_RE = re.compile(r"^[A-Za-z0-9_.,:/=+@-]{0,200}$")  # what may follow it: no quotes, spaces or $()

SAMPLING = {"temperature": 0.7, "top_p": 0.8, "top_k": 20, "min_p": 0.0}  # Qwen3 non-thinking defaults
THINK = re.compile(r"<think>.*?(?:</think>\s*|$)", re.DOTALL)


def _known_spelling(flag: str) -> str:
    """A flag as llama-server spells it: models write "--ngl" or "-ctx-size", which it does not know."""
    from .command import _SPELLING
    if flag in _SPELLING:
        return flag
    for other in ("-" + flag.lstrip("-"), "--" + flag.lstrip("-")):
        if other in _SPELLING:
            return other
    return flag


_QUANT_CACHE = re.compile(r"^(q\d|iq\d|turbo)", re.I)


def builder_checks(command: str, cpus: Optional[int] = None) -> list[str]:
    """Mistakes in a launch command found in code, before any model reads it: a misspelled flag, a quantized V
    cache with flash attention off, the context each slot really gets, one thread, tiny batches. A small model
    tested on a broken profile proposed removing the wrong flags until it was told these (2026-12-06)."""
    import difflib
    import os
    from .command import FLAGS, _SPELLING, canonical, parse_command
    try:
        cmd = parse_command(command)
    except ValueError as exc:
        return [f"BUILDER CHECK: the command does not parse: {exc}"] if command.strip() else []
    from .flaglib import _ROWS
    known = set(FLAGS) | {r[0] for r in _ROWS}
    spellings = sorted(_SPELLING) + [f"--{n}" for n in known]
    out = []
    for a in cmd.args:
        if not a.flag or canonical(a.flag) in known:
            continue
        near = difflib.get_close_matches(a.flag, spellings, n=1, cutoff=0.85)
        if near:
            name = canonical(near[0])
            short = [x for x in FLAGS.get(name, ((),))[0] if not x.startswith("--")]
            good = short[0] if short else near[0]
            out.append(f"{a.flag} is not a llama-server flag; it looks like a misspelling of {near[0]}"
                       + (f" ({short[0]})" if short else "") + ". llama-server stops with 'invalid argument' on it. "
                       + f"Fix: ACTION unset {a.flag}" + (f" and ACTION set {good} {a.value}" if a.value else f" and ACTION set {good}"))
    fa = (cmd.get("flash-attn") or "").lower()
    v = cmd.get("cache-type-v") or ""
    if v and _QUANT_CACHE.match(v) and fa in ("off", "0", "false", "disabled"):
        out.append(f"--cache-type-v {v} with --flash-attn off: a quantized V cache needs flash attention, so the model "
                   "fails to create its context. Fix: ACTION set --flash-attn on")
    try:
        ctx, par = int(cmd.get("ctx-size") or 0), int(cmd.get("parallel") or 0)
    except ValueError:
        ctx = par = 0
    if ctx and par > 1 and not cmd.has("kv-unified"):
        out.append(f"-c {ctx} with -np {par}: each of the {par} slots gets {ctx // par} tokens, and one request can use "
                   f"at most that, however much -c is raised. For one long request: ACTION set -np 1, then -c is the "
                   f"most one request can use.")
    if ctx and ctx < 2048 and not cmd.has("embedding") and not cmd.has("reranking"):
        out.append(f"-c {ctx} is very small: a request and its answer must both fit in it, and most chats need "
                   "4096 tokens or more. Fix: ACTION set -c 8192")
    cpus = cpus or os.cpu_count() or 0
    try:
        threads = int(cmd.get("threads") or 0)
    except ValueError:
        threads = 0
    if threads and cpus and threads < max(2, cpus // 2):
        out.append(f"-t {threads}: llama-server uses {threads} of the {cpus} CPU threads here for what runs on the CPU; "
                   "leave it out to use them all. Fix: ACTION unset -t")
    for name, flag, default in (("batch-size", "-b", 2048), ("ubatch-size", "-ub", 512)):
        try:
            n = int(cmd.get(name) or 0)
        except ValueError:
            n = 0
        if n and n < 128:
            out.append(f"{flag} {n}: prompts are read {n} tokens at a time, which makes reading a prompt slow "
                       f"(default {flag} {default}). Fix: ACTION unset {flag}")
    return ["BUILDER CHECKS (found in code, trust these):"] + [f"- {x}" for x in out] if out else []


def _builder_line(builder: dict) -> str:
    """What the Builder has open, as one line the model can answer about.

    The command is the important part; the flags are what a suggestion has to name,
    and the models are what a comparison is against.
    """
    parts: list[str] = []
    command = str(builder.get("command") or "").strip()
    if command:
        parts.append("command: " + command[:400])
    program = str(builder.get("program") or "").strip()
    if program:
        parts.append("program: " + program)
    flags = builder.get("flags")
    if isinstance(flags, dict) and flags:
        named = [f"{k}={v}" for k, v in flags.items() if not str(k).isupper() and v not in ("", None, True)]
        if named:
            parts.append("flags: " + ", ".join(named[:40]))
    env = builder.get("env")
    if env:
        text = env if isinstance(env, str) else ", ".join(str(x) for x in env)
        if text.strip():
            parts.append("env: " + text[:200])
    other = builder.get("other")
    if other:
        parts.append("other flags: " + ", ".join(str(x) for x in list(other)[:20]))
    always = builder.get("always")
    if always:
        parts.append("always applied: " + ", ".join(str(x) for x in list(always)[:10]))
    models = builder.get("models")
    if models:
        parts.append("comparing against: " + ", ".join(str(m) for m in list(models)[:8]))
    return " | ".join(parts) or "(nothing set yet)"


def pick_quant(quants: list[dict], want: str = DEFAULT_QUANT) -> Optional[dict]:
    """The wanted quant if the repo has it, else the smallest 4-8 bit one."""
    exact = [q for q in quants if q["quant"].upper() == want.upper()]
    if exact:
        return exact[0]
    usable = [q for q in quants if re.match(r"(UD-)?I?Q[4-8]", q["quant"].upper())]
    return min(usable, key=lambda q: q["size"]) if usable else None


def first_json(text: str):
    """The first JSON array or object in a model's reply (code fences and chatter around it are ignored)."""
    decoder = json.JSONDecoder()
    for i, ch in enumerate(text or ""):
        if ch in "[{":
            try:
                return decoder.raw_decode(text[i:])[0]
            except ValueError:
                continue
    return None


def estimate_tokens(text: str) -> int:
    return len(text) // 3 + 1  # deliberately pessimistic: numbers and code tokenize densely


def _f(v, digits=0) -> str:
    return "?" if v is None else f"{v:.{digits}f}"


class AssistantError(Exception):
    pass


class Assistant:
    def __init__(self, store: Store, settings: Settings, runner: Runner, analytics,
                 on_event: Callable[..., None], inventory=None, memory=None, plans=None):
        self.plans = plans
        self.runners = None  # set by the app once Engines -> Others exists
        self.inventory = inventory
        self.memory = memory
        self.store = store
        self.settings = settings
        self.runner = runner
        self.analytics = analytics
        self.on_event = on_event
        self.launch_id: Optional[str] = None
        self._launched_stamp: tuple = ()
        self._turn = threading.Lock()
        self.last_used = 0.0  # when the chat model last answered, for unloading it when idle
        self._escalated = False  # this turn is being answered by the escalation model
        self._big = ""  # the bigger model this turn goes to (bigger_model)
        self._builder: Optional[dict] = None  # what is on screen this turn, for digest()

    # ----- the facts the model sees ----------------------------------------
    def digest(self, question: str = "", now: Optional[float] = None, memory: bool = True) -> str:
        """What the model answers from. ``memory`` False leaves out the memory search (the embedding model): the
        small model reads off the live data, and only the bigger one searches the database."""
        now = now or time.time()
        lines = [f"LIVE DATA ({datetime.fromtimestamp(now).strftime('%Y-%m-%d %H:%M')})"]
        lines += self._tool_lines(question)
        if getattr(self, "_builder", None):
            lines.append("BUILDER (open in the Builder view right now): " + _builder_line(self._builder))
            lines += self._builder_fit_lines(str(self._builder.get("command") or ""))
            lines += builder_checks(str(self._builder.get("command") or ""))
        image_question = bool(self.IMAGES_RE.search(question or "")) and not re.search(r"\b(flag|flags|llama|gguf|ctx|kv)\b", question or "", re.I)
        if not image_question:  # the comfyui model's own flags (--workflows, --listen) only confuse an image answer
            lines += self._flags_page_lines(question)
        latest = self.store.gpu_latest()
        if latest and now - latest[0]["ts"] < 600:
            lines.append("GPU now: " + " | ".join(
                f"GPU{g['gpu']} {g['name']}: {_f(g['util'])}% busy, VRAM {_f((g['mem_used_mb'] or 0) / 1024, 1)}"
                f"/{_f((g['mem_total_mb'] or 0) / 1024, 1)} GiB, {_f(g['temp_c'])}°C, {_f(g['power_w'])} W"
                for g in latest))
        # GPU readings and request history are kept for telemetry.keep_minutes (2 h by default): say so
        kept_s = int(self.settings.get("telemetry").get("keep_minutes") or 120) * 60
        kept = f"last {kept_s // 3600} h" if kept_s % 3600 == 0 else f"last {kept_s // 60} min"
        for label, span in (("last 1h", min(3600, kept_s)), (kept, kept_s)):
            rows = self.store.gpu_summary(now - span)
            if rows:
                lines.append(f"GPU {label}: " + " | ".join(
                    f"GPU{g['gpu']} avg {_f(g['util_avg'])}% (max {_f(g['util_max'])}%), VRAM peak "
                    f"{_f((g['mem_max_mb'] or 0) / 1024, 1)}/{_f((g['mem_total_mb'] or 0) / 1024, 1)} GiB, "
                    f"temp max {_f(g['temp_max'])}°C, avg {_f(g['power_avg'])} W" for g in rows))
        if not latest:
            lines.append("GPU: no samples recorded yet (Settings -> Telemetry).")
        week = [h for h in self.store.gpu_hourly(now - 7 * 86400)]
        if week:
            by_gpu: dict[int, list] = {}
            for h in week:
                by_gpu.setdefault(h["gpu"], []).append(h)
            lines.append("GPU last 7d (hourly): " + " | ".join(
                f"GPU{g} busiest hour {_f(max(x['util_avg'] or 0 for x in hs))}% avg, hottest "
                f"{_f(max(x['temp_max'] or 0 for x in hs))}°C" for g, hs in sorted(by_gpu.items())))
        reqs = self.store.request_stats(now - kept_s)
        if reqs:
            lines.append(f"Requests {kept} (Argos): " + " | ".join(
                f"{r['model']}: {r['requests']} req, gen {_f(r['tg_avg'], 1)} t/s avg (max {_f(r['tg_max'], 1)}), "
                f"prompt {_f(r['pp_avg'])} t/s, {r['errors']} errors" for r in reqs[:6]))
        month = self.store.request_stats(now - kept_s)
        if len(month) > 1:
            lines.append(f"Model speeds {kept} (compare models): " + " | ".join(
                f"{r['model']}: gen {_f(r['tg_avg'], 1)} t/s, prompt {_f(r['pp_avg'])} t/s, {r['requests']} req"
                for r in sorted(month, key=lambda r: -(r["tg_avg"] or 0))[:8]))
        best = self.analytics.best_by_base_model()[:5]
        if best:
            lines.append("Best benchmarks: " + " | ".join(
                f"{b['base_model']} {_f(b['tokens_per_second'], 1)} t/s gen, {_f(b['prompt_per_second'])} t/s prompt "
                f"(ngl {b.get('gpu_layers') or '?'}, ctx {b.get('n_ctx') or '?'}, fa {b.get('flash_attention') or '-'}, "
                f"kv {b.get('cache_type_k') or 'f16'})" for b in best))
        running = [r for r in self.runner.list() if r.running]
        if running:
            lines.append("Running here: " + ", ".join(
                f"{r.profile_name or r.base_model or r.launch_id} on :{r.port}" for r in running))
        lines.append("ACTIONS you may propose (the user confirms each in the UI): "
                     "load <model id>, unload <model id>, keep <model id> on|off")
        profiles = self.store.list_profiles()
        if profiles:
            # Speeds are keyed by the model the engine actually served, which for
            # a saved profile is its variant id; look up whichever of the two
            # matches rather than assuming.
            speeds = {r["model"]: r for r in self.store.request_stats(now - 90 * 86400)}
            rows = []
            for p in sorted(profiles, key=lambda p: (p.get("base_model") or "", p.get("name") or "")):
                mid = p.get("model_id") or ""
                stats = speeds.get(mid) or speeds.get(p.get("base_model") or "")
                speed = ""
                if stats and stats.get("tg_avg"):
                    speed = f", {_f(stats['tg_avg'], 1)} t/s gen"
                rows.append(f"{p.get('name') or '?'} [{(p.get('base_model') or mid or '?')}{speed}]")
            more = f" (+{len(profiles) - len(rows)} more)" if len(profiles) > len(rows) else ""
            lines.append(f"Profiles: {len(profiles)} saved -- " + "; ".join(rows) + more)
        problems = [e for e in self.store.list_events(since=now - 86400, limit=50) if e["level"] in ("warn", "error")]
        if problems:
            lines.append("Recent problems: " + " | ".join(
                f"{datetime.fromtimestamp(e['ts']).strftime('%H:%M')} {e['message'][:140]}" for e in problems[:5]))
        if self.inventory is not None:
            lines += self.inventory.digest_lines(now)
        # the bigger model searches the memory by meaning too (the embedding model); the small one gets the few
        # records the words and the link graph find, which needs no model: a note, a past crash, a decision
        lines += self._images_lines(question)
        lines += self.related(question) if memory else self.related(question, vectors=False, k=4)
        lines += self._model_focus(question, now)
        if len(lines) > 1 and lines[1].startswith("TOOL RESULTS"):
            # a 0.6B model reads less when it has been handed the answer: leave out the broad summaries
            lines = [l for l in lines if not l.startswith(("GPU last", "Model speeds last", "Requests last", "MODELS ON DISK", "Most loaded"))]
        return "\n".join(lines)

    def _builder_fit_lines(self, command: str) -> list[str]:
        """Whether the command on screen fits: the Builder's own VRAM estimate (or the last measured load) next to
        the cards' memory, so "will this fit" is read off, not guessed (a 4B model guessed 20.5 GiB)."""
        if not command.strip():
            return []
        try:
            from .schedule_rows import estimate_command
            e = estimate_command(command)
        except Exception:  # noqa: BLE001 - no estimate: the model says it does not know
            return []
        if not e.get("ok"):
            return [f"BUILDER VRAM: no estimate ({e.get('error') or 'unknown'})."]
        line = (f"BUILDER VRAM estimate for this command: {e['gib']:.1f} GiB in all (weights {e.get('weights_gib', 0):.1f}, "
                f"KV cache {e.get('kv_gib', 0):.1f} at ctx {e.get('ctx')} with {e.get('cache_k')}/{e.get('cache_v')}, "
                f"buffers {e.get('overhead_gib', 0):.1f})")
        cards = self.store.gpu_latest()
        if cards:
            total = sum((g["mem_total_mb"] or 0) for g in cards) / 1024
            free = sum(max(0.0, (g["mem_total_mb"] or 0) - (g["mem_used_mb"] or 0)) for g in cards) / 1024
            line += (f"; the GPUs have {total:.1f} GiB in all ({len(cards)} cards of {(cards[0]['mem_total_mb'] or 0) / 1024:.1f} GiB), "
                     f"{free:.1f} GiB free now")
            if e["gib"] > total * 0.95:
                line += (": it does NOT fit on these GPUs; lower the context, use a smaller KV cache type, "
                         "or move layers or experts to the CPU")
            elif e["gib"] > free:
                line += f": it fits on empty GPUs, but needs {e['gib'] - free:.1f} GiB more than is free now (other models are loaded)"
            else:
                line += ": it fits"
        return [line]

    def _flags_page_lines(self, question: str, limit: int = 16) -> list[str]:
        """The Flags page rows for what is in the Builder's command and what the question names, so the assistant
        answers from the user's own notes, and a name with no row is said to have none."""
        from .command import canonical, parse_command
        names: list[tuple[str, str]] = []
        builder = getattr(self, "_builder", None) or {}
        try:
            cmd = parse_command(str(builder.get("command") or "")) if builder.get("command") else None
        except ValueError:
            cmd = None
        if cmd:
            names += [("env", k) for k in cmd.env] + [("flag", a.name) for a in cmd.args if a.flag and a.name]
        names += [("env", w) for w in re.findall(r"\b[A-Z][A-Z0-9]*_[A-Z0-9_]+\b", question or "")]
        names += [("flag", canonical(w)) for w in re.findall(r"(?<![\w-])--?[A-Za-z][A-Za-z0-9-]*", question or "")]
        if not names or self.analytics is None:
            return []
        try:
            rows = {("env", r["flag"]): r for r in self.analytics.env_table()}
            rows.update({("flag", r["flag"]): r for r in self.analytics.flag_table()})
        except Exception:  # noqa: BLE001 - the answer goes on without the notes
            return []
        out, seen = [], set()
        for key in names:
            if key in seen or key[1] in ("model", "port", "host"):
                continue
            seen.add(key)
            r = rows.get(key)
            label = key[1] if key[0] == "env" else "--" + key[1]
            if not r or r.get("removed"):
                out.append(f"- {label}: not on the Flags page")
            elif r.get("description") or r.get("recommended") or r.get("notes"):
                extra = r.get("recommended") or r.get("notes") or ""
                out.append(f"- {label}: {r.get('description') or ''}{f' ({extra})' if extra else ''}"[:400])
            if len(out) >= limit:
                break
        return ["FLAGS PAGE (the user's notes):"] + out if out else []

    def _tool_ctx(self) -> dict:
        measured = {}
        try:
            measured = (self.plans.get() or {}).get("measured") or {} if self.plans is not None else {}
        except Exception:  # noqa: BLE001 - sizes are a bonus
            pass
        runner_models = {}
        if self.runners is not None:
            try:
                runner_models = {mid: (e.get("metadata") or {}).get("argos") or {} for mid, e in self.runners.entries().items()}
            except Exception:  # noqa: BLE001 - the runners are a bonus here
                pass
        return {"inventory": self.inventory, "store": self.store, "analytics": self.analytics, "measured": measured,
                "engine_url": self.settings.get("integrations").get("engine_url") or "",
                "runners": self.runners, "runner_models": runner_models,
                # the assistant's own chat and memory models: never the answer to "what is running"
                "own_models": {x for role in ("chat", "escalate", "embed") for x in self.role_models(role) if x}}

    def _direct(self, question: str) -> Optional[str]:
        if self.inventory is None:
            return None
        from . import assistant_tools
        return assistant_tools.direct_answer(self._tool_ctx(), question)

    def _tool_lines(self, question: str) -> list[str]:
        """Answers worked out in code for this question (see assistant_tools), placed first so they win."""
        if self.inventory is None:
            return []
        from . import assistant_tools
        ctx = self._tool_ctx()
        return assistant_tools.answer_lines(ctx, question)

    def _actionable_ids(self) -> set[str]:
        """Every model id an action may name.

        A proposal is only turned into a button when the id is one Argos already
        knows, so a small model inventing a plausible name cannot produce a
        button that launches nothing.
        """
        ids: set[str] = set()
        try:
            ids |= {m["model_id"] for m in self.store.list_models_seen() if m.get("model_id")}
        except Exception:  # noqa: BLE001 - validation is best-effort
            pass
        if self.inventory is not None:
            try:
                ids |= {m["model_id"] for m in self.inventory.models_summary() if m.get("model_id")}
            except Exception:  # noqa: BLE001
                pass
        return ids - self._image_workflow_ids()

    def _image_workflow_ids(self) -> set[str]:
        """The Images page's workflows (img-pixel, mesh-dnd...): served like models, but nothing to load, unload or
        tune, so no button may name them. Read from the gallery's memory records."""
        try:
            rows = self.store._q("SELECT text FROM memory_records WHERE source = ?", ("image",))
        except Exception:  # noqa: BLE001
            return set()
        return {m.group(1) for r in rows for m in [re.search(r" made with (\S+?),", r["text"])] if m}

    IMAGES_RE = re.compile(r"\b(image|images|picture|pictures|pic|pics|gallery|draw|drawing|art|pixel|mini|minis|miniature|"
                           r"3d|mesh|prompt|prompts|rated|stars?|comfy\w*)\b", re.I)

    def _images_lines(self, question: str) -> list[str]:
        """For a question about the Images page: the gallery as the memory holds it, best and worst rated with
        their notes, so "what do I like" is answered from Wizard's own stars, not guessed."""
        if not question or not self.IMAGES_RE.search(question):
            return []
        try:
            rows = self.store._q("SELECT text FROM memory_records WHERE source = ? ORDER BY ts DESC", ("image",))
        except Exception:  # noqa: BLE001 - no memory table yet
            return []
        if not rows:
            return ["IMAGES: nothing in the gallery yet (Images page)."]
        def stars(t: str) -> int:
            m = re.search(r", (\d) stars?", t)
            return int(m.group(1)) if m else 0
        texts = [r["text"] for r in rows]
        rated = [t for t in texts if stars(t)]
        best = sorted(rated, key=lambda t: -stars(t))[:4]
        worst = [t for t in sorted(rated, key=stars) if stars(t) <= 2][:3]
        out = [f"IMAGES (the Images page gallery): {len(texts)} results, {len(rated)} rated. Stars and notes are the user's own taste."]
        out += [f"Rated best: {t[:300]}" for t in best]
        out += [f"Rated worst: {t[:300]}" for t in worst]
        out.append("Images page add-ons (toggles added to the prompt): Style (Oil painting, Watercolor, Ink drawing, Anime, Comic book, "
                   "Low poly, Clay / mini, Photo, Pixel art), Art reference (Fantasy book art, Old woodcut, Concept art, Storybook, "
                   "Retro game, Dark fantasy), Point of view (Front, Three-quarter, Side, Back, Top-down, Isometric, Close-up, Low angle), "
                   "Lighting (Soft, Dramatic, Torchlight, Moonlight, Studio), Mood (Heroic, Grim, Cute, Mysterious).")
        out.append("To change a picture the user opens it on the Images page and uses Fix my prompt or Use my note; "
                   "you cannot make or show pictures yourself. Answer image questions with no ACTION lines: the "
                   "image workflows (img-*, mesh-*) are not models to load, unload or tune.")
        return out

    def _actions(self, answer: str) -> tuple[str, list[dict]]:
        """Split ACTION lines out of an answer: (text without them, the actions).

        The assistant proposes; it never performs. The caller shows each action
        for confirmation, so a wrong id costs a click rather than a launch.
        """
        known = self._actionable_ids()
        actions: list[dict] = []
        kept: list[str] = []
        # a small model writes "… ACTION set -c 2048 ACTION set -np 2" on one line: one action per line again
        answer = re.sub(r"[ \t]+(?=ACTION\s+(?:set|unset|describe|load|unload|keep|tune)\s)", "\n", answer or "")
        for line in answer.splitlines():
            tune = ACTION_TUNE_RE.match(line.strip())
            if tune:
                mid = self._library_id(tune.group(1))
                if mid and mid not in self._image_workflow_ids():
                    actions.append({"verb": "tune", "model": mid, "value": re.sub(r"\s+", " ", tune.group(2) or "").strip()[:300]})
                else:
                    logger.warning("assistant proposed a tune of an unknown model: %r", tune.group(1))
                continue
            m = ACTION_RE.match(line.strip())
            if not m:
                edit = ACTION_EDIT_RE.match(line.strip())
                name = edit.group(2) if edit else ""
                if edit and edit.group(1).lower() in ("set", "unset") and BARE_FLAG_RE.match(name):
                    name = "--" + name  # "ACTION unset gpu-layer": the right fix, written without its dashes
                verb = edit.group(1).lower() if edit else ""
                value = (edit.group(3) or "").strip() if edit else ""
                is_env = bool(ENV_NAME_RE.match(name))
                if edit and (FLAG_NAME_RE.match(name) or is_env) and (
                        verb == "describe" and value or verb == "unset"
                        or verb == "set" and (not is_env or ENV_VALUE_RE.match(value))):
                    if not is_env:
                        name = _known_spelling(name)
                        if verb == "set" and self._unchanged(name, value):
                            continue  # a flag restated with the value it has: not a change, not a button
                    actions.append({"verb": verb, "flag": name, "value": value, "kind": "env" if is_env else "flag", "model": ""})
                    continue
                if re.match(r"\s*ACTION\s", line):
                    logger.warning("assistant proposed an action it has no button for: %r", line.strip()[:120])
                    continue  # an invented action ("ACTION show image ...") is not shown as text either
                kept.append(line)
                continue
            verb, model, on = m.group(1).lower(), m.group(2), m.group(3)
            if model not in known:
                logger.warning("assistant proposed %s on an unknown model: %r", verb, model)
                continue
            action: dict = {"verb": verb, "model": model}
            if verb == "keep":
                action["on"] = (on or "on").lower() != "off"
            actions.append(action)
        return "\n".join(kept).strip(), actions

    def _library_id(self, name: str) -> str:
        """The models-folder id an auto-tune proposal names (by id or file name), or ""."""
        from .library import scan_models
        try:
            models = scan_models(self.settings.get("paths")["models_dir"])
        except Exception:  # noqa: BLE001
            return ""
        low = name.strip().lower()
        hit = next((m for m in models if low in (m["id"].lower(), m["name"].lower(), os.path.basename(m["path"]).lower())), None)
        return hit["id"] if hit else ""

    def _unchanged(self, flag: str, value: str) -> bool:
        """The Builder's command already has this flag with this value."""
        command = str((getattr(self, "_builder", None) or {}).get("command") or "")
        if not command:
            return False
        try:
            from .command import parse_command
            have = parse_command(command).get(flag)
        except ValueError:
            return False
        return have is not None and (have or "") == (value or "")

    def related(self, question: str, vectors: bool = True, k: Optional[int] = None) -> list[str]:
        """The records from memory closest to the question, by meaning and by words. ``vectors`` False: by words
        and links only, so no embedding model is loaded for it."""
        if self.memory is None or len((question or "").strip()) < 3 or not self.settings.get("memory")["enabled"]:
            return []
        try:
            k = k or int(self.settings.get("memory")["results"] or 8)
            hits = self.memory.search(question, k, vectors=vectors)
        except Exception:  # noqa: BLE001 - memory is a bonus, never a reason to fail an answer
            return []
        if not hits:
            return []
        return ["RELATED RECORDS (closest to the question, from the database):"] + [f"- [{h['source']}] {h['text'][:400]}" for h in hits]

    def _model_focus(self, question: str, now: float) -> list[str]:
        q = question.lower()
        if len(q) < 3:
            return []
        names = {r["base_model"] for r in self.store.list_runs(limit=2000)}
        names |= {r["model"] for r in self.store.list_requests(since=now - 30 * 86400, limit=2000) if r["model"]}
        # Every model Argos can see, not only the ones with history. A model that
        # exists but has never been launched or benchmarked is still a real model
        # the user can ask about, and the way the digest is built it otherwise
        # appears only as "+1" in a count -- so the assistant answered "no model
        # found" about a model sitting in its own catalog. Real case: asking for
        # a dual-GPU 256K profile on a coder model that had never been run.
        catalog: dict[str, dict] = {}
        if self.inventory is not None:
            try:
                for m in self.inventory.models_summary(now):
                    mid = m.get("model_id")
                    if not mid:
                        continue
                    catalog[mid] = m
                    names.add(mid)
                    if m.get("name"):
                        names.add(m["name"])
            except Exception:  # noqa: BLE001 - extra context only, never fatal
                logger.debug("assistant: model catalog unavailable", exc_info=True)
        hits = sorted((n for n in names if n and (n.lower() in q or q.strip("?. ") in n.lower())), key=len)[:FOCUS_MODELS]
        if not hits:  # "gemma 4", "qwen coder": the words of a name, not the name as written
            from .memory_links import query_entities
            lower = {n.lower(): n for n in names if n}
            named = [lower[e[6:]] for e in query_entities(question, list(lower)) if e.startswith("model:") and e[6:] in lower]
            hits = sorted(named, key=len)[:FOCUS_MODELS]
        out = []
        for name in hits:
            runs = self.store.list_runs(base_model=name, limit=500) or [
                r for r in self.store.list_runs(limit=2000) if r.get("model_id") == name]
            if runs:
                best = max(runs, key=lambda r: r.get("tokens_per_second") or 0)
                out.append(f"{name}: {len(runs)} speed benchmarks, best {_f(best['tokens_per_second'], 1)} t/s gen on "
                           f"{datetime.fromtimestamp(best['created_at']).strftime('%Y-%m-%d')}")
                runs = runs[:5]
                out.append(f"{name} latest benchmarks: " + "; ".join(
                    f"{_f(r['tokens_per_second'], 1)} t/s gen, {_f(r['prompt_per_second'])} prompt, "
                    f"ngl {r.get('gpu_layers') or '?'}, ctx {r.get('n_ctx') or '?'}" for r in runs))
            else:
                out.append(self._model_exists_line(name, catalog))
            try:
                from .compare import change_lines
                out += change_lines(self.store, name, limit=4)
            except Exception:  # noqa: BLE001 - extra context only
                pass
            reqs = self.store.list_requests(model=name, since=now - 7 * 86400, limit=500)
            if reqs:
                tg = [r["tokens_per_second"] for r in reqs if r["tokens_per_second"]]
                out.append(f"{name} last 7d: {len(reqs)} requests" +
                           (f", gen {sum(tg) / len(tg):.1f} t/s avg, min {min(tg):.1f}, max {max(tg):.1f}" if tg else ""))
        return out

    @staticmethod
    def _model_exists_line(name: str, catalog: dict[str, dict]) -> str:
        """One line saying a model exists even though nothing has run it yet.

        Facts come from the catalog row when we have one, so the model has
        something concrete to reason about (where it lives, what kind it is)
        instead of only being told the name is real.
        """
        row = catalog.get(name) or next(
            (v for v in catalog.values()
             if name.lower() in ((v.get("model_id") or "").lower(), (v.get("name") or "").lower())),
            {},
        )
        facts = [x for x in (
            f"origin {row['origin']}" if row.get("origin") else "",
            f"kind {row['kind']}" if row.get("kind") else "",
            f"quant {row['quant']}" if row.get("quant") else "",
            f"path {row['path']}" if row.get("path") else "",
            "present" if row.get("present") else ("gone" if row else ""),
        ) if x]
        line = f"{name}: in Argos's model list, no launches or benchmarks recorded yet"
        return line + (f" ({', '.join(facts)})" if facts else "")

    # ----- where the model runs ---------------------------------------------
    def endpoint(self, status: Callable[[str], None] = lambda s: None, wait_s: float = 300) -> tuple[str, str]:
        cfg = self.settings.get("assistant")
        if cfg["mode"] == "engine":
            url = self.settings.get("integrations")["engine_url"]
            if not cfg["model"]:
                raise AssistantError("Pick a model for the assistant under Assistant → Settings, or click “Set up Qwen3-0.6B”.")
            if not url:
                raise AssistantError("The engine is not running, so the assistant's model cannot be loaded.")
            # A turn the small model handed over, or one the user sent straight up: the bigger model chosen for it
            if self._escalated and (self._big or self.escalate_model()):
                return url.rstrip("/") + "/v1", self._big or self.escalate_model()
            return url.rstrip("/") + "/v1", self.pick("chat")
        if cfg["mode"] == "endpoint":
            if not cfg["endpoint"]:
                raise AssistantError("Set the assistant endpoint under Assistant → Settings, or switch it to a model the engine has.")
            return cfg["endpoint"].rstrip("/"), cfg["model"] or "assistant"
        profile = self.store.get_profile(cfg["profile_id"]) if cfg["profile_id"] else None
        if not profile:
            raise AssistantError("No assistant profile yet. Click “Set up Qwen3-0.6B” or pick a profile under Assistant → Settings.")
        stamp = (profile["profile_id"], profile["launch_command"])
        run = self.runner.get(self.launch_id) if self.launch_id else None
        if run and run.running and stamp != self._launched_stamp:
            self.runner.stop(run.launch_id)  # the profile changed since we started it
            run = None
        if not run or not run.running:
            status("Starting the assistant model…")
            try:
                run = self.runner.launch(profile["launch_command"], base_model=profile.get("base_model") or "",
                                         profile_name=profile["name"])
            except LaunchError as exc:
                raise AssistantError(f"Could not start the assistant: {exc}") from exc
            self.launch_id, self._launched_stamp = run.launch_id, stamp
            self.on_event("assistant", f"started assistant model ({profile['name']}) on :{run.port}",
                          data={"launch_id": run.launch_id})
        deadline = time.time() + wait_s
        while not self.runner.health(run, timeout=1.0):
            if not run.running:
                tail = (self.runner.read_log(run.launch_id, tail_bytes=600) or "").strip().splitlines()
                raise AssistantError("The assistant model exited while loading: " + (tail[-1] if tail else "no output"))
            if time.time() > deadline:
                raise AssistantError("The assistant model did not become ready in time.")
            status("Loading the assistant model…")
            time.sleep(0.5)
        return f"http://{run.host}:{run.port}/v1", "assistant"

    def server_state(self) -> dict:
        cfg = self.settings.get("assistant")
        if cfg["mode"] == "engine":
            return {"mode": "engine", "model": cfg["model"]}
        if cfg["mode"] == "endpoint":
            return {"mode": "endpoint", "endpoint": cfg["endpoint"], "model": cfg["model"]}
        run = self.runner.get(self.launch_id) if self.launch_id else None
        profile = self.store.get_profile(cfg["profile_id"]) if cfg["profile_id"] else None
        return {"mode": "managed", "profile": profile and {"profile_id": profile["profile_id"], "name": profile["name"]},
                "running": bool(run and run.running), "ready": bool(run and self.runner.health(run, timeout=0.3)),
                "launch_id": run.launch_id if run else None}

    def stop(self) -> None:
        if self.launch_id:
            self.runner.stop(self.launch_id)

    # ----- conversation ------------------------------------------------------
    def summary(self) -> str:
        return self.store.get_settings().get(SUMMARY_KEY) or ""

    def _prompt(self, digest: str) -> list[dict]:
        system = (SYSTEM_PROMPT_BIG if self._escalated else SYSTEM_PROMPT) + "\n\n" + digest
        if self.summary():
            system += "\n\nEARLIER IN THIS CHAT (summary):\n" + self.summary()
        msgs = [{"role": "system", "content": system}]
        msgs += [{"role": m["role"], "content": m["content"]} for m in self.store.list_messages() if not m["compacted"]]
        return msgs

    def budget(self) -> int:
        return max(1024, int(self.settings.get("assistant")["context_tokens"]) - ANSWER_TOKENS)

    def compact(self, base: str, model: str, digest: str) -> bool:
        """Summarise old turns into the running summary when the prompt gets too big."""
        cfg = self.settings.get("assistant")
        live = [m for m in self.store.list_messages() if not m["compacted"]]
        size = sum(estimate_tokens(m["content"]) for m in self._prompt(digest))
        keep = max(2, int(cfg["keep_recent"]))
        if size <= self.budget() * 0.7 or len(live) <= keep:
            return False
        old = live[:-keep]
        transcript = "\n".join(f"{m['role'].title()}: {m['content']}" for m in old)
        prompt = [
            {"role": "system", "content": "You write compact memory notes for a chat assistant."},
            {"role": "user", "content": (
                "Update the running summary of this conversation. Keep facts, numbers, model names, "
                "decisions and open questions; drop chit-chat. At most 180 words.\n\n"
                f"Current summary:\n{self.summary() or '(none)'}\n\nNew turns:\n{transcript[-12000:]}")},
        ]
        try:
            text = self._complete(base, model, prompt, max_tokens=400)
        except AssistantError:
            text = (self.summary() + "\n(earlier messages were dropped to fit the context window)").strip()
        self.store.set_setting(SUMMARY_KEY, text.strip())
        self.store.mark_compacted(old[-1]["id"])
        self.on_event("assistant", f"compacted {len(old)} chat messages into the summary")
        return True

    def compact_now(self) -> dict:
        """The Compact button: summarise every turn but the last two, whatever the size. Loads the model if needed."""
        live = [m for m in self.store.list_messages() if not m["compacted"]]
        if len(live) <= 2:
            return {"compacted": 0, "summary": self.summary()}
        if not self._turn.acquire(blocking=False):
            raise AssistantError("The assistant is answering a message; compact when it is done.")
        try:
            base, model = self.endpoint()
            old = live[:-2]
            transcript = "\n".join(f"{m['role'].title()}: {m['content']}" for m in old)
            prompt = [
                {"role": "system", "content": "You write compact memory notes for a chat assistant."},
                {"role": "user", "content": (
                    "Update the running summary of this conversation. Keep facts, numbers, model names, "
                    "decisions and open questions; drop chit-chat. At most 180 words.\n\n"
                    f"Current summary:\n{self.summary() or '(none)'}\n\nNew turns:\n{transcript[-12000:]}")},
            ]
            text = self._complete(base, model, prompt, max_tokens=400).strip()
            self.last_used = time.time()
            self.store.set_setting(SUMMARY_KEY, text or self.summary())
            self.store.mark_compacted(old[-1]["id"])
            self.on_event("assistant", f"compacted {len(old)} chat messages into the summary (by hand)")
            return {"compacted": len(old), "summary": self.summary()}
        finally:
            self._turn.release()

    # ----- loading, unloading and idling ------------------------------------
    def _engine(self) -> str:
        return (self.settings.get("integrations")["engine_url"] or "").rstrip("/")

    def models(self) -> dict:
        """What the chat and the memory run on, whether each is loaded, and whether Argos can load or unload it."""
        cfg, mem = self.settings.get("assistant"), self.settings.get("memory")
        url = self._engine()

        def in_engine(model_id: str, last: float) -> dict:
            out = {"model": model_id, "where": "engine", "controllable": bool(url and model_id), "state": "unknown",
                   "last_used": last or None}
            if url and model_id:
                try:
                    out["state"] = engine_api.model_state(url, model_id)
                except Exception:  # noqa: BLE001 - the engine is down: unknown, not "stopped"
                    out["state"] = "unknown"
            return out

        if cfg["mode"] == "engine":
            chat = in_engine(self.pick("chat"), self.last_used)
        elif cfg["mode"] == "endpoint":
            chat = {"model": cfg["model"], "where": cfg["endpoint"], "controllable": False, "state": "unknown",
                    "last_used": self.last_used or None}
        else:
            sv = self.server_state()
            chat = {"model": (sv.get("profile") or {}).get("name", ""), "where": "here", "controllable": bool(sv.get("profile")),
                    "state": "ready" if sv.get("ready") else "starting" if sv.get("running") else "stopped",
                    "last_used": self.last_used or None}
        last_embed = getattr(self.memory, "last_used", 0.0) if self.memory is not None else 0.0
        if not mem.get("model"):
            embed = {"model": "", "where": "", "controllable": False, "state": "none", "last_used": None}
        elif mem.get("endpoint"):
            embed = {"model": mem["model"], "where": mem["endpoint"], "controllable": False, "state": "unknown", "last_used": last_embed or None}
        else:
            embed = in_engine(self.pick("embed"), last_embed)
        return {"chat": chat, "embed": embed, "idle_unload_min": int(cfg.get("idle_unload_min") or 0)}

    def load(self, which: str) -> dict:
        """Load the chat ("chat") or embedding ("embed") model now, instead of on the first message."""
        info = self.models()[which]
        if not info["controllable"]:
            raise AssistantError("This model runs on another server, so Argos cannot load or unload it." if info["model"]
                                 else "Pick a model first under Assistant settings.")
        if info["where"] == "here":
            self.endpoint()
        else:
            try:
                engine_api.load_model(self._engine(), info["model"])
            except Exception as exc:  # noqa: BLE001
                raise AssistantError(f"The engine could not load {info['model']}: {exc}") from exc
        if which == "chat":
            self.last_used = time.time()
        elif self.memory is not None:
            self.memory.last_used = time.time()
        self.on_event("assistant", f"loaded the assistant's {'chat' if which == 'chat' else 'embedding'} model {info['model']}")
        return self.models()[which]

    def warm_embed(self) -> bool:
        """Start the embedding model the moment a model's stats are finalised.

        Newly logged numbers are meant to be searchable, and searching memory needs
        embeddings. Loading it here also stamps its clock, so the usual idle timer
        covers it from the moment it was needed - the same setting as the chat model,
        counted separately, not a special case for embedding models.
        """
        if self.memory is None:
            return False
        info = self.models()["embed"]
        if not info["model"] or not info["controllable"]:
            return False
        self.memory.last_used = time.time()  # the clock starts now, loaded or not
        if info["state"] in ("ready", "starting"):
            return False
        url, model_id = self._engine(), info["model"]

        def load():
            try:
                engine_api.load_model(url, model_id)
                self.memory.sync(budget=512)  # embed the new numbers now; the idle timer unloads it later
            except Exception as exc:  # noqa: BLE001 - reported as an event, never fatal
                self.on_event("assistant", f"could not start the embedding model {model_id}: {exc}",
                              level="warn")

        threading.Thread(target=load, daemon=True).start()
        self.on_event("assistant", f"started the embedding model {model_id}: the new numbers are searchable")
        return True

    def embed_on_cpu(self) -> bool:
        """Whether the memory's embedding model runs on the CPU: kept off the GPUs by its command (CPU only),
        or fallen back to the CPU now. Then embedding takes nothing from the models on the GPUs, so the memory
        embeds as records come in instead of waiting for a search. Rechecked once a minute."""
        now = time.time()
        model = self.pick("embed")
        cached = getattr(self, "_embed_cpu", None)
        if cached and cached[0] == model and now - cached[1] < 60:
            return cached[2]
        url, on = self._engine(), False
        if url and model:
            try:
                launch = engine_api.model_launch(url, model)
                text = " ".join([launch.get("cmd") or ""] + [str(e) for e in launch.get("env") or []])
                on = bool(re.search(r"(HIP|CUDA|ROCR)_VISIBLE_DEVICES=-1\b|(^|\s)(-ngl|--n-gpu-layers|--gpu-layers)[ =]0\b", text))
                if not on:  # fallen back to the CPU while the GPUs were full
                    on = any(m.get("id") == model and m.get("on_cpu") for m in engine_api.pool_state(url, timeout=1.5).get("models") or [])
            except Exception:  # noqa: BLE001 - unknown: keep embedding on search only
                on = False
        self._embed_cpu = (model, now, on)
        return on

    def escalate_model(self) -> str:
        """The bigger model a hard question goes to (GPU or CPU, see pick), or "" when there is none."""
        return self.pick("escalate")

    ROLES = {"chat": ("assistant", "model", "model_cpu"), "escalate": ("assistant", "escalate_model", "escalate_model_cpu"),
             "embed": ("memory", "model", "model_cpu")}

    FALLBACK_KEY = {"chat": ("assistant", "fallback"), "escalate": ("assistant", "escalate_fallback"),
                    "embed": ("memory", "fallback")}

    def fallback(self, role: str) -> str:
        """What a role does when the GPUs are full: "off" (wait for them), "same" (its model on the CPU, Schedule's
        pool router) or "model" (its CPU model). Unset, it is what the older settings meant: a CPU model set is
        "model"; otherwise the chat and embedding models followed the one CPU-fallback switch."""
        group, key = self.FALLBACK_KEY[role]
        set_to = str(self.settings.get(group).get(key) or "").strip()
        if set_to in ("off", "same", "model"):
            return set_to
        group, _, cpu = self.ROLES[role]
        if str(self.settings.get(group).get(cpu) or "").strip():
            return "model"
        if role != "escalate" and self.settings.get("assistant").get("cpu_fallback", True):
            return "same"
        return "off"

    def role_models(self, role: str) -> tuple[str, str]:
        """(GPU model, CPU model) for a role: chat, escalate or embed. The CPU model only when the role's fallback
        is to switch to it."""
        group, gpu, cpu = self.ROLES[role]
        s = self.settings.get(group)
        return str(s.get(gpu) or "").strip(), (str(s.get(cpu) or "").strip() if self.fallback(role) == "model" else "")

    def _pool(self) -> dict:
        """The engine's /api/pool, at most five seconds old: picks are made often, and it changes slowly."""
        cached = getattr(self, "_pool_cache", None)
        if cached and time.time() - cached[0] < 5:
            return cached[1]
        pool: dict = {}
        if self._engine():
            try:
                pool = engine_api.pool_state(self._engine(), timeout=2.0) or {}
            except Exception:  # noqa: BLE001 - no sizes: the GPU model, as before
                pool = {}
        self._pool_cache = (time.time(), pool)
        return pool

    def pick(self, role: str, why: bool = False):
        """The model a role uses now: its GPU model, or its CPU alternative when the GPU one would have to wait
        for VRAM or unload something (model_choice). ``why`` returns (model, reason)."""
        from .model_choice import choose
        gpu, cpu = self.role_models(role)
        group = self.ROLES[role][0]
        engine_served = (self.settings.get("assistant").get("mode") == "engine" if group == "assistant"
                         else not (self.settings.get("memory").get("endpoint") or "").strip())
        model, reason = choose(gpu, cpu, self._pool()) if cpu and engine_served else (gpu, "the model set")
        return (model, reason) if why else model

    def bigger_model(self) -> tuple[str, str]:
        """(the model a hard question goes to, why that one), or ("", why none can answer now).

        In order: the escalation model (GPU or CPU) when one is loaded; the biggest chat model already loaded and
        idle (no load, nothing unloaded); the escalation model loaded fresh: the GPU one when it fits in the free
        VRAM, else its CPU alternative. A load that would have to wait for a busy model, or unload one, is not
        started for a question.
        """
        from .model_choice import choose
        cfg, url = self.settings.get("assistant"), self._engine()
        esc_gpu, esc_cpu = self.role_models("escalate")
        if cfg["mode"] != "engine" or not url:
            esc = esc_gpu or esc_cpu
            return (esc, "the escalation model") if esc else ("", "no bigger model is set (Settings → Assistant → Hard questions)")
        pool = self._pool()
        models = {m["id"]: m for m in pool.get("models") or [] if m.get("id")}
        ready = {mid for mid, m in models.items() if m.get("state") == "ready"}
        if not models:  # not the pool router: what the engine runs
            try:
                ready = {m["model"] for m in engine_api.running(url, 2.0) if m.get("state") == "ready"}
            except Exception:  # noqa: BLE001
                ready = set()
        for esc, where in ((esc_gpu, "GPU"), (esc_cpu, "CPU")):
            if esc and esc in ready:
                return esc, f"the escalation model ({where}), already loaded"
        if cfg.get("escalate_to_loaded", True):
            own = {x for role in ("chat", "embed") for x in self.role_models(role) if x}
            embedding = re.compile(r"(?i)embed|rerank|(?<![a-z])(bge|e5|gte)-|whisper|kokoro|tts|sd-|flux|diffusion")
            small = max([(models.get(x) or {}).get("size_gib") or 0 for x in self.role_models("chat")] or [0])
            idle = [m for mid, m in models.items() if mid in ready and mid not in own and not embedding.search(mid)
                    and not m.get("in_flight") and not m.get("slots") and (m.get("size_gib") or 0) > max(small * 2, 1.5)]
            if idle:
                best = max(idle, key=lambda m: m.get("size_gib") or 0)
                return best["id"], f"{best['id']}, already loaded and idle"
        if not esc_gpu and not esc_cpu:
            return "", "no bigger model is loaded and idle, and none is set (Settings → Assistant → Hard questions)"
        if esc_gpu and esc_cpu:  # the GPU one when it fits, else the CPU one
            model, reason = choose(esc_gpu, esc_cpu, pool)
            return model, f"the escalation model: {reason}"
        esc = esc_gpu or esc_cpu
        e = models.get(esc) or {}
        if esc == esc_cpu or e.get("on_cpu") or self._cpu_only(esc):
            return esc, "the escalation model, on the CPU"
        need = e.get("size_gib") or 0
        free = sum(c.get("free_gib") or 0 for c in pool.get("cards") or [])
        if not pool.get("cards") or not need or need <= free:
            return esc, "the escalation model"
        if self.fallback("escalate") == "same":  # the pool router starts it on the CPU instead of making room
            return esc, f"the escalation model on the CPU: it needs {need:.1f} GiB and the GPUs have {free:.1f} GiB free"
        busy = [mid for mid, m in models.items() if mid in ready and (m.get("in_flight") or m.get("slots"))]
        return "", (f"{esc} needs {need:.1f} GiB and the GPUs have {free:.1f} GiB free: loading it would "
                    + (f"wait for {', '.join(busy)}" if busy else "unload a loaded model")
                    + ". Let it fall back to the CPU (Settings → Assistant → Hard questions), or load it by hand")

    def _on_cpu(self, model: str) -> bool:
        """The model runs on the CPU now (fallen back), or is kept off the GPUs by its command."""
        m = next((x for x in self._pool().get("models") or [] if x.get("id") == model), None)
        return bool(m and m.get("on_cpu")) or self._cpu_only(model)

    def _cpu_only(self, model: str) -> bool:
        try:
            launch = engine_api.model_launch(self._engine(), model, timeout=2.0)
        except Exception:  # noqa: BLE001
            return False
        text = " ".join([launch.get("cmd") or ""] + [str(e) for e in launch.get("env") or []])
        return bool(re.search(r"(HIP|CUDA|ROCR)_VISIBLE_DEVICES=-1\b|(^|\s)(-ngl|--n-gpu-layers|--gpu-layers)[ =]0\b", text))

    def unload(self, which: str, reason: str = "") -> dict:
        info = self.models()[which]
        if not info["controllable"]:
            raise AssistantError("This model runs on another server, so Argos cannot load or unload it." if info["model"]
                                 else "No model is set.")
        if info["where"] == "here":
            self.stop()
        else:
            try:
                engine_api.unload_model(self._engine(), info["model"])
            except Exception as exc:  # noqa: BLE001
                raise AssistantError(f"The engine could not unload {info['model']}: {exc}") from exc
        if which == "chat":
            self.last_used = 0.0
        elif self.memory is not None:
            self.memory.last_used = 0.0
        self.on_event("assistant", f"unloaded the assistant's {'chat' if which == 'chat' else 'embedding'} model {info['model']}"
                      + (f" ({reason})" if reason else ""))
        return self.models()[which]

    def _others_use(self, model: str, since: float) -> bool:
        """Is this engine model answering, kept loaded, or used by any app after ``since``? The assistant shares
        its models with every other app, and its own clock knows nothing of them."""
        from .scheduler import _iso_ts
        try:
            pool = engine_api.pool_state(self._engine())
        except Exception:  # noqa: BLE001 - an engine without a pool: the assistant's own clock decides
            return False
        m = next((m for m in pool.get("models") or [] if m.get("id") == model), None)
        return bool(m) and bool(m.get("in_flight") or m.get("slots") or m.get("persistent")
                                or _iso_ts(m.get("last_used")) > since)

    def unload_idle(self, now: Optional[float] = None) -> list[str]:
        """Called every telemetry tick. Unloads a model only after the assistant itself used it and then left it
        alone for ``idle_unload_min`` minutes, so a model some other app loaded is never touched."""
        cfg = self.settings.get("assistant")
        gpu_min, cpu_min = int(cfg.get("idle_unload_min") or 0), int(cfg.get("idle_unload_min_cpu") or 0)
        if (gpu_min <= 0 and cpu_min <= 0) or self._turn.locked():
            return []
        now = now or time.time()
        done = []
        last = {"chat": self.last_used, "embed": getattr(self.memory, "last_used", 0.0) if self.memory is not None else 0.0}
        # One clock per model. A model of the assistant's own that is loaded but has no
        # clock was started by something else - the schedule, another app - and used to
        # be skipped forever. Give it a clock now, so this timer covers it too.
        for which in ("chat", "embed"):
            if last[which]:
                continue
            info = self.models()[which]
            if not info["controllable"] or info["state"] not in ("ready", "starting"):
                continue
            if which == "chat":
                self.last_used = last["chat"] = now
            elif self.memory is not None:
                self.memory.last_used = last["embed"] = now
        for which, ts in last.items():
            if not ts:
                continue
            info = self.models()[which]
            # a model on the CPU holds RAM, not VRAM: its own wait (0 = it stays)
            minutes = cpu_min if info.get("model") and self._on_cpu(info["model"]) else gpu_min
            if minutes <= 0 or now - ts < minutes * 60:
                continue
            if not info["controllable"] or info["state"] not in ("ready", "starting"):
                if which == "chat":
                    self.last_used = 0.0
                elif self.memory is not None:
                    self.memory.last_used = 0.0
                continue
            if info["where"] == "engine" and self._others_use(info["model"], now - minutes * 60):
                continue
            try:
                self.unload(which, reason=f"unused for {minutes} min")
                done.append(which)
            except AssistantError:
                pass
        return done

    def chat(self, text: str, builder: Optional[dict] = None, escalate: bool = False) -> Iterator[dict]:
        """Run one turn; yields {"type": status|delta|compacted|done|error, ...}."""
        if not self._turn.acquire(blocking=False):
            yield {"type": "error", "error": "The assistant is still answering the previous message."}
            return
        try:
            text = text.strip()
            if not text:
                yield {"type": "error", "error": "Empty message."}
                return
            direct = self._direct(text)
            if direct:
                # "list all my models" needs a complete, correct list, not a model's attempt at copying one
                self.store.add_message("user", text)
                yield {"type": "delta", "text": direct}
                self.store.add_message("assistant", direct)
                yield {"type": "done", "tokens": 0}
                return
            # What is on screen for this turn only: digest() reads it while answering.
            self._builder = builder or None
            # The user can send a question straight to the bigger model; one about the past or wanting judgment
            # goes there too. The small model only reads off the live data.
            self._escalated, self._big = False, ""
            if escalate or NEEDS_BIG.search(text):
                big, why = self.bigger_model()
                if big:
                    self._escalated, self._big = True, big
                    yield {"type": "status", "text": f"Asking {big} ({why})…"}
                else:
                    yield {"type": "status", "text": f"No bigger model can answer now: {why}. The small model answers from the live data."}
            # Starting the model can take a while: run it aside and stream its progress.
            updates: queue.Queue = queue.Queue()
            result: dict = {}

            def start() -> None:
                try:
                    result["endpoint"] = self.endpoint(status=updates.put)
                except AssistantError as exc:
                    result["error"] = str(exc)
                finally:
                    updates.put(None)

            threading.Thread(target=start, daemon=True).start()
            last = None
            while (update := updates.get()) is not None:
                if update != last:
                    yield {"type": "status", "text": update}
                    last = update
            if "error" in result:
                yield {"type": "error", "error": result["error"]}
                return
            base, model = result["endpoint"]
            self.store.add_message("user", text)
            # the memory search (the embedding model) is the bigger model's; with none set up the small one has it
            has_bigger = any(self.role_models("escalate"))
            digest = self.digest(text, memory=self._escalated or not has_bigger)
            if self.compact(base, model, digest):
                yield {"type": "compacted", "summary": self.summary()}
            answer = ""
            try:
                for piece in self._stream(base, model, self._prompt(digest)):
                    answer += piece
                    yield {"type": "delta", "text": piece}
            except AssistantError as exc:
                if answer:
                    self.store.add_message("assistant", answer.strip())
                yield {"type": "error", "error": str(exc)}
                return
            clean, actions = self._actions(answer)
            clean = ESCALATE_RE.sub("", clean).strip()
            # The small model handed the question over, or gave numbers Argos never gave it: ask a bigger one, once.
            made_up = [] if self._escalated else unsupported_numbers(clean, digest)
            if not self._escalated and (ESCALATE_RE.search(answer or "") or made_up):
                big, why = self.bigger_model()
                if big:
                    self._escalated, self._big = True, big
                    reason = (f"has numbers that are not in Argos's data ({', '.join(made_up[:3])})" if made_up
                              else "is beyond it")
                    yield {"type": "reset"}
                    yield {"type": "status", "text": f"The small model's answer {reason}: asking {big} ({why})…"}
                    try:
                        big_base, big_model = self.endpoint()
                        big_answer = ""
                        for piece in self._stream(big_base, big_model, self._prompt(self.digest(text, memory=True))):
                            big_answer += piece
                            yield {"type": "delta", "text": piece}
                    except AssistantError as exc:  # noqa: BLE001 - the small answer stands, said so
                        yield {"type": "status", "text": f"The bigger model could not answer: {exc}"}
                        # the screen was cleared for the bigger answer: put the small one back, with its warning
                        note = (f"\n\n(Check this: {', '.join(made_up[:3])} are not in Argos's data, and {big} could not "
                                f"answer: {str(exc)[:160]}.)" if made_up else
                                f"\n\n({big} could not answer this: {str(exc)[:160]}.)")
                        clean = (clean + note).strip()
                        yield {"type": "reset"}
                        yield {"type": "delta", "text": clean}
                    else:
                        clean, actions = self._actions(big_answer)
                        clean = ESCALATE_RE.sub("", clean).strip()
                elif made_up:
                    note = (f"\n\n(Check this: {', '.join(made_up[:3])} are not in Argos's data, and no bigger model can "
                            f"answer now: {why}.)")
                    clean += note
                    yield {"type": "delta", "text": note}
                else:
                    clean = f"The small model cannot answer this, and no bigger model can right now: {why}."
                    yield {"type": "reset"}
                    yield {"type": "delta", "text": clean}
            self.store.add_message("assistant", clean or "(no answer)")
            for action in actions:
                yield {"type": "action", "action": action}
            self.last_used = time.time()
            yield {"type": "done", "tokens": self.context_tokens(digest)}
        finally:
            self._turn.release()

    def context_tokens(self, digest: Optional[str] = None) -> int:
        if digest is None:
            # The page asks on every load and every few seconds in the Assistant
            # view, and building the digest is a dozen database queries plus
            # whatever the tools answer. A count that is half a minute old is as
            # good for a meter - so past the memo's age the last one is served
            # and rebuilt off the request, rather than making the page wait for
            # it. Rebuilding inline is what made this endpoint take 28 seconds.
            stamp, text = getattr(self, "_digest_memo", (0.0, ""))
            if not text:
                text = self.digest()
                self._digest_memo = (time.time(), text)
            elif time.time() - stamp > 30 and not getattr(self, "_digest_busy", False):
                self._digest_busy = True
                threading.Thread(target=self._refresh_digest, daemon=True,
                                 name="assistant-digest").start()
            digest = text
        return sum(estimate_tokens(m["content"]) for m in self._prompt(digest))

    def _refresh_digest(self) -> None:
        try:
            text = self.digest()
        except Exception:  # noqa: BLE001 - keep the last good digest
            logger.exception("could not rebuild the assistant digest")
        else:
            self._digest_memo = (time.time(), text)
        finally:
            self._digest_busy = False

    def reset(self) -> None:
        self.store.clear_chat()
        self.store.set_setting(SUMMARY_KEY, None)
        self.on_event("assistant", "chat reset")

    # ----- OpenAI-compatible calls ------------------------------------------
    def _body(self, model: str, messages: list[dict], stream: bool, max_tokens: int) -> bytes:
        temp = self.settings.get("assistant")["temperature"]
        return json.dumps({"model": model, "messages": messages, "stream": stream, "max_tokens": max_tokens,
                           **SAMPLING, "temperature": temp,
                           "chat_template_kwargs": {"enable_thinking": False}}).encode()

    def _open(self, base: str, body: bytes, timeout: float):
        req = urllib.request.Request(base + "/chat/completions", data=body,
                                     headers={"Content-Type": "application/json"})
        try:
            return urllib.request.urlopen(req, timeout=timeout)  # noqa: S310
        except urllib.error.HTTPError as exc:
            detail = exc.read().decode("utf-8", errors="replace")[:300]
            raise AssistantError(f"model server returned HTTP {exc.code}: {detail}") from exc
        except (urllib.error.URLError, OSError) as exc:
            raise AssistantError(f"model server not reachable: {getattr(exc, 'reason', exc)}") from exc

    def _complete(self, base: str, model: str, messages: list[dict], max_tokens: int) -> str:
        with self._open(base, self._body(model, messages, False, max_tokens), 300) as r:
            data = json.loads(r.read().decode("utf-8"))
        return THINK.sub("", (data.get("choices") or [{}])[0].get("message", {}).get("content") or "")

    def ask(self, question: str, extra: str = "", title: str = "") -> str:
        """One question answered from LIVE DATA plus an extra block (e.g. log lines); not added to the chat."""
        base, model, big = self._ask_endpoint()
        digest = self.digest(question)
        user = (f"{title}:\n{extra}\n\n" if extra else "") + f"QUESTION: {question}"
        system = SYSTEM_PROMPT_BIG if big else SYSTEM_PROMPT
        answer = self._complete(base, model, [{"role": "system", "content": system + "\n\n" + digest},
                                              {"role": "user", "content": user}], ANSWER_TOKENS)
        self.last_used = time.time()
        self.on_event("assistant", f"answered a question about {title.lower() or 'the data'} with {model}: {question[:80]}")
        return ESCALATE_RE.sub("", answer).strip() or "(no answer)"

    def _ask_endpoint(self) -> tuple[str, str, bool]:
        """Where a one-off question goes: reading a failed checklist run or a page of log lines is the judgment
        the small model hands over anyway, so the bigger model answers it when one can now (bigger_model), and
        the chat model otherwise."""
        cfg = self.settings.get("assistant")
        if cfg["mode"] == "engine" and self._engine():
            try:
                big, _why = self.bigger_model()
            except Exception:  # noqa: BLE001 - the chat model answers
                big = ""
            if big:
                return self._engine() + "/v1", big, True
        return (*self.endpoint(), False)

    def ask_json(self, system: str, user: str, max_tokens: int = 700):
        """One question, answered with JSON: the first JSON value in the reply, or None when there is none."""
        base, model = self.endpoint()
        text = self._complete(base, model, [{"role": "system", "content": system}, {"role": "user", "content": user}], max_tokens)
        return first_json(text)

    def _stream(self, base: str, model: str, messages: list[dict]) -> Iterator[str]:
        full, sent = "", ""
        with self._open(base, self._body(model, messages, True, ANSWER_TOKENS), 300) as r:
            for raw in r:
                line = raw.decode("utf-8", errors="replace").strip()
                if not line.startswith("data:"):
                    continue
                payload = line[5:].strip()
                if payload == "[DONE]":
                    break
                try:
                    delta = json.loads(payload)["choices"][0].get("delta", {}).get("content") or ""
                except (ValueError, KeyError, IndexError):
                    continue
                full += delta
                visible = THINK.sub("", full)
                if visible.startswith(sent) and len(visible) > len(sent):
                    yield visible[len(sent):]
                    sent = visible


__all__ = ["Assistant", "AssistantError", "first_json", "DEFAULT_REPOS", "DEFAULT_QUANT", "PROFILE_NAME", "estimate_tokens",
           "pick_quant"]
