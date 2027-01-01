"""Checklist benchmarks: does the model get things right, not just how fast.

A checklist is a list of prompts, each with checks. The model answers each one, every check passes or fails
with a reason, and the run is graded. Two formats:

- **YAML** (Argos's own, below): prompts, rule checks (contains, regex, JSON, tool call, no loops...) and an
  optional ``rubric`` that a judge model grades.
- **Inspect AI tasks** (``.py``, https://inspect.aisi.org.uk): run with the ``inspect`` command against the
  same model, and its log read back as items. A .py file is code: it runs inside Argos.

Every run keeps the launch command the model ran with and the sampling used, so a result can be tied to a
profile, and the Assistant can read the failures and suggest what to change (temperature, MoE offload,
cache type, context).

    name: Basics
    description: instruction following, arithmetic, JSON
    system: You are a helpful assistant.          # optional
    settings: {temperature: 0.2, max_tokens: 512}  # optional request defaults
    items:
      - id: math
        prompt: What is 17*23? Answer with just the number.
        checks:
          - contains: "391"
          - max_words: 3
      - id: recall
        haystack: {words: 6000, needle: "The vault code is 4417.", at: 0.4}
        prompt: What is the vault code?
        checks: [{contains: "4417"}]
      - id: tone
        prompt: Tell a kid why the sky is blue.
        rubric: Simple words, no jargon, correct (light scattering), under 80 words.
"""
from __future__ import annotations

import json
import os
import re
import shutil
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.request
from datetime import datetime
from dataclasses import dataclass, field
from typing import Any, Callable, Optional

import yaml

HERE = os.path.dirname(os.path.abspath(__file__))
BUILTIN_DIR = os.path.join(HERE, "checklists_builtin")
ID_RE = re.compile(r"^[a-z0-9][a-z0-9_-]{0,63}$")
THINK = re.compile(r"<think>.*?</think>\s*", re.S)
MAX_FILE = 512 << 10
MAX_ITEMS = 500
THINK_KEEP = 12000  # characters of each answer's thinking kept with the run
KEEP_RUNS = 200

CHECK_KINDS = ("contains", "not_contains", "contains_any", "contains_all", "equals", "regex", "not_regex",
               "max_words", "min_words", "max_chars", "json", "tool_call", "no_loops")


class ChecklistError(ValueError):
    pass


# ----- reading checklists -------------------------------------------------------------------------
def slug(name: str) -> str:
    s = re.sub(r"[^a-z0-9]+", "-", name.lower()).strip("-")[:60]
    return s or "checklist"


def parse_yaml(text: str) -> dict:
    """A YAML checklist, checked: every item has a prompt and something to grade it by."""
    try:
        doc = yaml.safe_load(text)
    except yaml.YAMLError as exc:
        raise ChecklistError(f"that YAML does not parse: {exc}") from None
    if not isinstance(doc, dict):
        raise ChecklistError("a checklist is a mapping with name and items")
    items = doc.get("items")
    if not isinstance(items, list) or not items:
        raise ChecklistError("the checklist has no items")
    if len(items) > MAX_ITEMS:
        raise ChecklistError(f"at most {MAX_ITEMS} items")
    seen = set()
    for i, it in enumerate(items):
        where = f"item {i + 1}"
        if not isinstance(it, dict):
            raise ChecklistError(f"{where} is not a mapping")
        it.setdefault("id", f"item-{i + 1}")
        it["id"] = str(it["id"])
        where = f"item {it['id']}"
        if it["id"] in seen:
            raise ChecklistError(f"two items are called {it['id']}")
        seen.add(it["id"])
        if not (isinstance(it.get("prompt"), str) and it["prompt"].strip()) and not isinstance(it.get("messages"), list):
            raise ChecklistError(f"{where} has no prompt")
        checks = it.get("checks") or []
        if isinstance(checks, dict):
            checks = [{k: v} for k, v in checks.items()]
        if not isinstance(checks, list):
            raise ChecklistError(f"{where}: checks is a list")
        for c in checks:
            if not isinstance(c, dict) or len(c) != 1 or next(iter(c)) not in CHECK_KINDS:
                raise ChecklistError(f"{where}: each check is one of {', '.join(CHECK_KINDS)}, got {c!r}")
            kind, arg = next(iter(c.items()))
            if kind in ("regex", "not_regex"):
                try:
                    re.compile(str(arg))
                except re.error as exc:
                    raise ChecklistError(f"{where}: bad regex {arg!r}: {exc}") from None
        it["checks"] = checks
        f = it.get("file")
        if f is not None:
            if not isinstance(f, dict):
                raise ChecklistError(f"{where}: file is a mapping (name, expected, run, expected_output)")
            if f.get("run") is not None and not (isinstance(f["run"], (str, list)) and f["run"]):
                raise ChecklistError(f"{where}: file.run is the command that runs it, e.g. python3 main.py")
        if not checks and not it.get("rubric") and not (f and (f.get("expected") is not None or f.get("run"))):
            raise ChecklistError(f"{where} has no checks and no rubric: nothing to grade it by")
        hay = it.get("haystack")
        if hay is not None and not (isinstance(hay, dict) and str(hay.get("needle") or "").strip()):
            raise ChecklistError(f"{where}: haystack needs a needle")
    doc["name"] = str(doc.get("name") or "Checklist")
    return doc


def inspect_tasks(text: str) -> list[str]:
    """The @task functions in an Inspect file (by reading it, not running it)."""
    names = re.findall(r"@task(?:\([^)]*\))?\s*\n\s*def\s+([A-Za-z_]\w*)", text)
    if not names:
        raise ChecklistError("no @task function in that .py: it is not an Inspect task file")
    return names


def inspect_available() -> str:
    """The ``inspect`` command, or "" when Inspect AI is not installed here."""
    return shutil.which("inspect") or ""


@dataclass
class Checklist:
    id: str
    kind: str  # "yaml" | "inspect"
    path: str
    builtin: bool
    name: str = ""
    description: str = ""
    items: int = 0
    tasks: list = field(default_factory=list)
    error: str = ""
    settings: dict = field(default_factory=dict)
    rubrics: int = 0

    def to_dict(self) -> dict:
        return {"id": self.id, "kind": self.kind, "builtin": self.builtin, "name": self.name, "description": self.description,
                "items": self.items, "tasks": self.tasks, "error": self.error, "settings": self.settings, "rubrics": self.rubrics, "file": os.path.basename(self.path)}


def _load(path: str, builtin: bool) -> Optional[Checklist]:
    base = os.path.basename(path)
    stem, ext = os.path.splitext(base)
    if ext not in (".yaml", ".yml", ".py") or not ID_RE.match(stem):
        return None
    cid = ("builtin-" if builtin else "") + stem
    try:
        with open(path, encoding="utf-8") as f:
            text = f.read(MAX_FILE + 1)
    except OSError as exc:
        return Checklist(cid, "yaml", path, builtin, name=stem, error=str(exc))
    if ext == ".py":
        cl = Checklist(cid, "inspect", path, builtin, name=stem)
        m = re.search(r'^"""(.*?)"""', text, re.S)
        cl.description = (m.group(1).strip().splitlines() or [""])[0] if m else "Inspect AI task"
        try:
            cl.tasks = inspect_tasks(text)
        except ChecklistError as exc:
            cl.error = str(exc)
        return cl
    cl = Checklist(cid, "yaml", path, builtin, name=stem)
    try:
        doc = parse_yaml(text)
        cl.name, cl.description, cl.items = doc["name"], str(doc.get("description") or ""), len(doc["items"])
        cl.settings = {**{"temperature": 0.2, "max_tokens": 1024}, **{k: v for k, v in (doc.get("settings") or {}).items() if k in ("temperature", "top_p", "max_tokens")}}
        cl.rubrics = sum(1 for it in doc["items"] if it.get("rubric"))
    except ChecklistError as exc:
        cl.error = str(exc)
    return cl


class Library:
    """Built-in checklists (shipped with Argos) and imported ones (in the data folder)."""

    def __init__(self, folder: str, builtin_dir: str = BUILTIN_DIR):
        self.folder = folder
        self.builtin_dir = builtin_dir
        os.makedirs(os.path.join(folder, "files"), exist_ok=True)
        os.makedirs(os.path.join(folder, "runs"), exist_ok=True)

    @property
    def files(self) -> str:
        return os.path.join(self.folder, "files")

    def list(self) -> list[Checklist]:
        out = []
        for d, builtin in ((self.builtin_dir, True), (self.files, False)):
            if not os.path.isdir(d):
                continue
            for name in sorted(os.listdir(d)):
                cl = _load(os.path.join(d, name), builtin)
                if cl:
                    out.append(cl)
        return out

    def get(self, cid: str) -> Optional[Checklist]:
        return next((c for c in self.list() if c.id == cid), None)

    def source(self, cid: str) -> str:
        cl = self.get(cid)
        if not cl:
            raise LookupError("no such checklist")
        with open(cl.path, encoding="utf-8") as f:
            return f.read(MAX_FILE)

    def add(self, filename: str, text: str, replace: bool = False) -> Checklist:
        """Import a checklist: a .yaml/.yml (checked now) or an Inspect .py (its @task functions found)."""
        if len(text.encode("utf-8")) > MAX_FILE:
            raise ChecklistError(f"that file is over {MAX_FILE >> 10} KB")
        stem, ext = os.path.splitext(os.path.basename(filename or ""))
        ext = ext.lower()
        if ext not in (".yaml", ".yml", ".py"):
            # pasted text: Python if it looks like an Inspect task, else YAML
            ext = ".py" if re.search(r"^\s*from inspect_ai|^\s*import inspect_ai|@task", text, re.M) else ".yaml"
        if ext == ".py":
            inspect_tasks(text)
            if not stem:
                stem = slug(inspect_tasks(text)[0])
        else:
            doc = parse_yaml(text)
            stem = stem or doc["name"]
            ext = ".yaml"
        stem = slug(stem)
        for old in (".yaml", ".yml", ".py"):
            p = os.path.join(self.files, stem + old)
            if os.path.exists(p):
                if not replace:
                    raise ChecklistError(f"there is already a checklist called {stem}: delete it first, or replace it")
                os.remove(p)
        path = os.path.join(self.files, stem + ext)
        with open(path, "w", encoding="utf-8") as f:
            f.write(text)
        return _load(path, False)

    def delete(self, cid: str) -> bool:
        cl = self.get(cid)
        if not cl or cl.builtin:
            return False
        os.remove(cl.path)
        return True

    # ----- runs, one JSON file each ---------------------------------------------------------------
    def _run_path(self, run_id: str) -> str:
        if not re.match(r"^cl-[0-9]+-[0-9a-f]{4}$", run_id):
            raise LookupError("no such run")
        return os.path.join(self.folder, "runs", run_id + ".json")

    def save_run(self, run: dict) -> None:
        path = self._run_path(run["run_id"])
        tmp = path + ".tmp"
        with open(tmp, "w", encoding="utf-8") as f:
            json.dump(run, f)
        os.replace(tmp, path)
        runs = sorted(n for n in os.listdir(os.path.join(self.folder, "runs")) if n.endswith(".json"))
        for old in runs[:-KEEP_RUNS]:
            try:
                os.remove(os.path.join(self.folder, "runs", old))
            except OSError:
                pass

    def load_run(self, run_id: str) -> Optional[dict]:
        try:
            with open(self._run_path(run_id), encoding="utf-8") as f:
                return json.load(f)
        except (OSError, ValueError, LookupError):
            return None

    def runs(self) -> list[dict]:
        d = os.path.join(self.folder, "runs")
        out = []
        for n in sorted(os.listdir(d), reverse=True):
            if n.endswith(".json"):
                r = self.load_run(n[:-5])
                if r:
                    out.append({k: v for k, v in r.items() if k not in ("items", "log")})
        return out

    def delete_run(self, run_id: str) -> bool:
        try:
            os.remove(self._run_path(run_id))
            return True
        except (OSError, LookupError):
            return False


def memory_source(library: "Library") -> Callable[[], list]:
    """The finished checklist runs as memory records, one each: checklist, model, sampling, score and what failed
    and why, so "how did gemma do on tool calling" finds the run. A finished run file never changes, so each is
    read once and remembered here; only new files are opened on the 15-second tick."""
    seen: dict[str, tuple] = {}

    def checklist_runs() -> list:
        d = os.path.join(library.folder, "runs")
        try:
            names = {n[:-5] for n in os.listdir(d) if n.endswith(".json")}
        except OSError:
            return []
        for gone in set(seen) - names:
            seen.pop(gone, None)
        for rid in names - set(seen):
            r = library.load_run(rid)
            if not r or r.get("state") == "running":
                continue
            t, sc, smp = r.get("target") or {}, r.get("score") or {}, r.get("sampling") or {}
            failed = [i for i in r.get("items") or [] if i.get("passed") is False]
            why = "; ".join(f"{i.get('id')}: " + (", ".join(c.get("why") or c.get("check") or "" for c in i.get("checks") or []
                                                           if c.get("passed") is False)
                                                 or "; ".join(str(x) for x in i.get("reasons") or []) or "failed")[:160]
                            for i in failed[:6])
            when = datetime.fromtimestamp(r.get("started_at") or 0).strftime("%Y-%m-%d %H:%M")
            text = (f"Checklist run {when}: {(r.get('checklist') or {}).get('name')} on {t.get('model') or t.get('label')}"
                    + (f" (profile {t['profile_name']})" if t.get("profile_name") else "")
                    + f", {r.get('state')}, {sc.get('passed')}/{sc.get('total')} passed"
                    + (f", temperature {smp['temperature']}" if smp.get("temperature") is not None else "")
                    + (f". Failed: {why}" if why else "") + (f". Error: {r['error']}" if r.get("error") else "")
                    + (f". Command: {t['command'][:300]}" if t.get("command") else ""))
            seen[rid] = ("checklist", rid, r.get("ended_at") or r.get("started_at") or 0.0, text)
        return list(seen.values())

    return checklist_runs


# ----- grading ------------------------------------------------------------------------------------
def strip_thinking(text: str) -> tuple[str, str]:
    """(the answer, the thinking) of a reply that thinks in <think> tags."""
    thinking = " ".join(m.strip() for m in re.findall(r"<think>(.*?)</think>", text or "", re.S))
    answer = THINK.sub("", text or "")
    if "<think>" in answer:  # it never closed: cut off while thinking
        thinking, answer = (thinking + " " + answer.split("<think>", 1)[1]).strip(), answer.split("<think>", 1)[0]
    return answer.strip(), thinking


def _words(s: str) -> int:
    return len(re.findall(r"\S+", s))


def loops(text: str, min_len: int = 20, times: int = 4) -> str:
    """A piece of text that repeats over and over (a model stuck in a loop), or ""."""
    lines = [ln.strip() for ln in text.splitlines() if len(ln.strip()) >= min_len]
    for ln in set(lines):
        if lines.count(ln) >= times:
            return ln
    words = text.split()
    for n in (8, 5):  # the same run of words again and again, on one line
        grams: dict[tuple, int] = {}
        for i in range(len(words) - n):
            g = tuple(words[i:i + n])
            grams[g] = grams.get(g, 0) + 1
            if grams[g] >= times + 2:
                return " ".join(g)
    return ""


def _first_json(text: str):
    m = re.search(r"```(?:json)?\s*(.*?)```", text, re.S)
    cand = m.group(1) if m else text
    for start in [i for i, ch in enumerate(cand) if ch in "{["][:5]:
        try:
            return json.JSONDecoder().raw_decode(cand[start:])[0], True
        except ValueError:
            continue
    return None, False


def check(kind: str, arg: Any, answer: str, tool_calls: list) -> tuple[bool, str]:
    """One check on one answer: (passed, why)."""
    low = answer.lower()
    if kind == "contains":
        ok = str(arg).lower() in low
        return ok, f"{'has' if ok else 'missing'} “{arg}”"
    if kind == "not_contains":
        ok = str(arg).lower() not in low
        return ok, f"{'does not say' if ok else 'says'} “{arg}”"
    if kind in ("contains_any", "contains_all"):
        want = [str(x) for x in (arg if isinstance(arg, list) else [arg])]
        have = [w for w in want if w.lower() in low]
        if kind == "contains_any":
            return bool(have), f"has “{have[0]}”" if have else f"none of: {', '.join(want)}"
        miss = [w for w in want if w not in have]
        return not miss, "has all of them" if not miss else f"missing: {', '.join(miss)}"
    if kind == "equals":
        ok = answer.strip().strip(".").lower() == str(arg).strip().lower()
        return ok, "exact match" if ok else f"expected exactly “{arg}”"
    if kind in ("regex", "not_regex"):
        m = re.search(str(arg), answer, re.I | re.M)
        if kind == "regex":
            return bool(m), f"matches /{arg}/" if m else f"does not match /{arg}/"
        return not m, f"does not match /{arg}/" if not m else f"matches /{arg}/: “{m.group(0)[:60]}”"
    if kind == "max_words":
        n = _words(answer)
        return n <= int(arg), f"{n} words (limit {arg})"
    if kind == "min_words":
        n = _words(answer)
        return n >= int(arg), f"{n} words (at least {arg})"
    if kind == "max_chars":
        return len(answer) <= int(arg), f"{len(answer)} characters (limit {arg})"
    if kind == "json":
        val, ok = _first_json(answer)
        if not ok:
            return False, "no valid JSON in the answer"
        keys = arg.get("keys") if isinstance(arg, dict) else arg if isinstance(arg, list) else None
        if keys:
            if not isinstance(val, dict):
                return False, "the JSON is not an object"
            miss = [k for k in keys if k not in val]
            return not miss, "valid JSON with every key" if not miss else f"JSON is missing: {', '.join(miss)}"
        return True, "valid JSON"
    if kind == "tool_call":
        want = arg if isinstance(arg, dict) else {"name": str(arg)}
        if not tool_calls:
            return False, f"no tool call (wanted {want.get('name')})"
        names = [((t.get("function") or {}).get("name") or "") for t in tool_calls]
        hit = next((t for t in tool_calls if (t.get("function") or {}).get("name") == want.get("name")), None)
        if not hit:
            return False, f"called {', '.join(names)}, not {want.get('name')}"
        raw = (hit.get("function") or {}).get("arguments") or "{}"
        try:
            args = json.loads(raw) if isinstance(raw, str) else raw
        except ValueError:
            return False, f"called {want.get('name')} with arguments that are not JSON: {str(raw)[:80]}"
        for k, v in (want.get("args") or {}).items():
            got = (args or {}).get(k)
            if got is None or str(v).lower() not in str(got).lower():
                return False, f"called {want.get('name')} but {k} = {got!r}, wanted {v!r}"
        return True, f"called {want.get('name')}" + (" with the right arguments" if want.get("args") else "")
    if kind == "no_loops":
        rep = loops(answer)
        return not rep, "no repeating text" if not rep else f"repeats itself: “{rep[:80]}”"
    return False, f"unknown check {kind}"


def haystack_prompt(hay: dict, prompt: str) -> str:
    """Filler text of ``words`` words with the needle placed ``at`` (0 = start, 1 = end), then the question."""
    from .runner import bench_prompt
    words = max(50, min(int(hay.get("words") or 2000), 200_000))
    filler = bench_prompt(words).rsplit("\n\n", 1)[0].split()
    at = min(max(float(hay.get("at", 0.5)), 0.0), 1.0)
    i = int(len(filler) * at)
    text = " ".join(filler[:i]) + "\n" + str(hay["needle"]).strip() + "\n" + " ".join(filler[i:])
    return text + "\n\n" + prompt


# ----- files the model writes ----------------------------------------------------------------------
FENCE = re.compile(r"```[ \t]*([\w+#.-]*)[^\n]*\n(.*?)(?:```|\Z)", re.S)
LANG_ALIASES = {"py": "python", "python3": "python", "sh": "bash", "shell": "bash", "js": "javascript", "node": "javascript",
                "yml": "yaml", "ts": "typescript"}
EXT_LANG = {".py": "python", ".sh": "bash", ".js": "javascript", ".json": "json", ".yaml": "yaml", ".yml": "yaml",
            ".go": "go", ".ts": "typescript", ".html": "html", ".css": "css", ".md": "markdown", ".toml": "toml"}
RUN_TIMEOUT = 20
OUTPUT_KEEP = 20000


def extract_code(answer: str, language: str = "") -> tuple[str, str]:
    """(the code, where it came from): the fenced block in that language, else the first (or only) fenced
    block, else the whole answer."""
    blocks = [(LANG_ALIASES.get(m.group(1).lower(), m.group(1).lower()), m.group(2)) for m in FENCE.finditer(answer or "")]
    want = LANG_ALIASES.get(language.lower(), language.lower())
    for lang, code in blocks:
        if want and lang == want:
            return code, f"the {lang} block"
    if blocks:
        return blocks[0][1], ("the only code block" if len(blocks) == 1 else f"the first of {len(blocks)} code blocks")
    return (answer or "").strip() + "\n", "the whole answer (no code block)"


def _norm(text: str) -> list[str]:
    lines = [ln.rstrip() for ln in (text or "").replace("\r\n", "\n").split("\n")]
    while lines and not lines[-1]:
        lines.pop()
    return lines


def line_diff(expected: str, got: str) -> dict:
    """Expected against what came back, line by line (trailing spaces and blank lines at the end ignored):
    rows of {op: same|changed|missing|extra, exp_n, exp, got_n, got}, and the first line that differs."""
    import difflib
    a, b = _norm(expected), _norm(got)
    rows, first = [], None
    for op, i1, i2, j1, j2 in difflib.SequenceMatcher(None, a, b, autojunk=False).get_opcodes():
        if op == "equal":
            rows += [{"op": "same", "exp_n": i1 + k + 1, "exp": a[i1 + k], "got_n": j1 + k + 1, "got": b[j1 + k]} for k in range(i2 - i1)]
            continue
        n = max(i2 - i1, j2 - j1)
        for k in range(n):
            ea, gb = i1 + k < i2, j1 + k < j2
            row = {"op": "changed" if ea and gb else "missing" if ea else "extra",
                   "exp_n": i1 + k + 1 if ea else None, "exp": a[i1 + k] if ea else None,
                   "got_n": j1 + k + 1 if gb else None, "got": b[j1 + k] if gb else None}
            rows.append(row)
            if first is None:
                first = row
    same = first is None
    if same:
        why = f"all {len(a)} lines match"
    elif first["op"] == "changed":
        why = f"line {first['exp_n']} differs: expected “{first['exp'][:60]}”, got “{first['got'][:60]}”"
    elif first["op"] == "missing":
        why = f"line {first['exp_n']} is missing: “{first['exp'][:60]}”"
    else:
        why = f"extra line {first['got_n']}: “{first['got'][:60]}”"
    return {"same": same, "why": why, "rows": rows[:2000], "expected_lines": len(a), "got_lines": len(b)}


def _sandbox_cmd(argv: list[str]) -> tuple[list[str], str]:
    """The command inside a new user and network namespace (no network), when this machine allows it."""
    if shutil.which("unshare"):
        try:
            if subprocess.run(["unshare", "-rn", "true"], capture_output=True, timeout=5).returncode == 0:
                return ["unshare", "-rn", *argv], "no network"
        except (OSError, subprocess.SubprocessError):
            pass
    return argv, "network not cut off (unshare is not allowed here)"


def _limits() -> None:  # pragma: no cover - runs in the child
    import resource
    resource.setrlimit(resource.RLIMIT_CPU, (RUN_TIMEOUT, RUN_TIMEOUT))
    resource.setrlimit(resource.RLIMIT_AS, (1 << 30, 1 << 30))
    resource.setrlimit(resource.RLIMIT_FSIZE, (16 << 20, 16 << 20))
    os.setsid()


def run_file(name: str, code: str, command, stdin: str = "", extra_files: Optional[dict] = None) -> dict:
    """Save the file in a new empty folder and run the checklist's command there: a stripped environment (no
    Argos secrets), CPU, memory and file-size limits, a timeout, and no network where namespaces allow it."""
    import shlex
    folder = tempfile.mkdtemp(prefix="argos-checkfile-")
    try:
        path = os.path.join(folder, os.path.basename(name) or "main.txt")
        with open(path, "w", encoding="utf-8") as f:
            f.write(code)
        for fname, text in (extra_files or {}).items():
            with open(os.path.join(folder, os.path.basename(str(fname))), "w", encoding="utf-8") as f:
                f.write(str(text))
        argv = shlex.split(command) if isinstance(command, str) else [str(x) for x in command]
        argv, net = _sandbox_cmd(argv)
        env = {"PATH": os.environ.get("PATH", "/usr/local/bin:/usr/bin:/bin"), "HOME": folder, "LANG": "C.UTF-8",
               "PYTHONDONTWRITEBYTECODE": "1"}
        t0 = time.time()
        try:
            p = subprocess.run(argv, cwd=folder, env=env, input=stdin, capture_output=True, text=True,
                               errors="replace", timeout=RUN_TIMEOUT, preexec_fn=_limits)  # noqa: PLW1509 - limits, before exec
            out = {"exit_code": p.returncode, "stdout": p.stdout[:OUTPUT_KEEP], "stderr": p.stderr[-OUTPUT_KEEP:], "timed_out": False}
        except subprocess.TimeoutExpired as exc:
            out = {"exit_code": None, "stdout": (exc.stdout or b"")[:OUTPUT_KEEP].decode("utf-8", "replace") if isinstance(exc.stdout, bytes) else (exc.stdout or "")[:OUTPUT_KEEP],
                   "stderr": "", "timed_out": True}
        except OSError as exc:
            out = {"exit_code": None, "stdout": "", "stderr": f"could not start {argv[0]}: {exc}", "timed_out": False}
        out.update(command=" ".join(shlex.quote(a) for a in (shlex.split(command) if isinstance(command, str) else command)),
                   seconds=round(time.time() - t0, 2), sandbox=net)
        return out
    finally:
        shutil.rmtree(folder, ignore_errors=True)


def grade_file(spec: dict, answer: str, run_code: bool) -> tuple[dict, list]:
    """The file an item asks for: the code from the answer, compared line by line with ``expected``, then run
    with ``run`` (when running code is on) and its output compared with ``expected_output``."""
    name = str(spec.get("name") or "main.txt")
    lang = str(spec.get("language") or EXT_LANG.get(os.path.splitext(name)[1].lower(), ""))
    code, source = extract_code(answer, lang)
    out: dict = {"name": name, "language": lang, "code": code[:OUTPUT_KEEP], "source": source,
                 "lines": len(_norm(code))}
    results = []
    if spec.get("expected") is not None:
        d = line_diff(str(spec["expected"]), code)
        out["diff"] = d
        results.append(("file", d["same"], ("the file matches what was expected: " if d["same"] else "the file differs: ") + d["why"]))
    if spec.get("run"):
        if not run_code:
            out["run"] = {"skipped": True}
            results.append(("runs", None, "not run: tick “Run the files the model writes” to run it"))
            return out, results
        r = run_file(name, code, spec["run"], str(spec.get("stdin") or ""), spec.get("files"))
        out["run"] = r
        if r["timed_out"]:
            results.append(("runs", False, f"still running after {RUN_TIMEOUT} s: stopped"))
        elif r["exit_code"] != int(spec.get("exit_code", 0)):
            last = (r["stderr"].strip().splitlines() or ["no error output"])[-1]
            results.append(("runs", False, f"exit code {r['exit_code']}: {last[:200]}"))
        else:
            results.append(("runs", True, f"ran in {r['seconds']} s, exit code {r['exit_code']}"))
        if spec.get("expected_output") is not None and not r["timed_out"]:
            d = line_diff(str(spec["expected_output"]), r["stdout"])
            out["output_diff"] = d
            results.append(("output", d["same"], ("the output matches: " if d["same"] else "the output differs: ") + d["why"]))
    return out, results


RUBRIC_SYSTEM = ("You grade one answer against a rubric. Be strict and fair. Reply with JSON only: "
                 '{"pass": true or false, "reason": "one short sentence on what decided it"}')


# ----- running ------------------------------------------------------------------------------------
Poster = Callable[[str, dict, float], dict]  # (url, body, timeout) -> JSON


def http_post(url: str, payload: dict, timeout: float = 600) -> dict:
    req = urllib.request.Request(url, data=json.dumps(payload).encode(), headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:  # noqa: S310
            return json.loads(r.read().decode("utf-8", "replace"))
    except urllib.error.HTTPError as exc:
        raise RuntimeError(f"HTTP {exc.code}: {exc.read().decode('utf-8', 'replace')[:300]}") from None
    except (urllib.error.URLError, OSError) as exc:
        raise RuntimeError(f"not reachable: {getattr(exc, 'reason', exc)}") from None


def _sampling(doc: dict, overrides: dict) -> dict:
    s = {"temperature": 0.2, "max_tokens": 1024}
    s.update({k: v for k, v in (doc.get("settings") or {}).items() if k in ("temperature", "top_p", "top_k", "min_p", "max_tokens", "seed", "repeat_penalty")})
    s.update({k: v for k, v in overrides.items() if v not in (None, "")})
    return s


@dataclass
class Run:
    run_id: str
    checklist: dict
    target: dict  # {"model", "base_url", "label", "profile_name", "command"}
    sampling: dict
    judge: str
    repeats: int = 1
    started_at: float = field(default_factory=time.time)
    ended_at: Optional[float] = None
    state: str = "running"  # running | done | failed | stopped
    error: str = ""
    items: list = field(default_factory=list)
    log: str = ""
    stop_event: Any = field(default_factory=threading.Event)
    run_code: bool = False  # run the files the model writes (file.run), sandboxed
    runlog: Any = None  # its file on persistent disk (runlogs.RunLog): Logs -> Checklist runs

    def __setattr__(self, name, value):
        # what is added to the run's log also goes to its file, as it happens
        if name == "log":
            rl, old = self.__dict__.get("runlog"), self.__dict__.get("log", "")
            if rl and isinstance(value, str) and len(value) > len(old) and value.startswith(old):
                rl.line(value[len(old):])
        object.__setattr__(self, name, value)

    def score(self) -> dict:
        graded = [i for i in self.items if i.get("passed") is not None]
        passed = sum(1 for i in graded if i["passed"])
        return {"passed": passed, "total": len(graded), "percent": round(100 * passed / len(graded), 1) if graded else None}

    def to_dict(self, full: bool = True) -> dict:
        d = {"run_id": self.run_id, "checklist": self.checklist, "target": self.target, "sampling": self.sampling,
             "judge": self.judge, "repeats": self.repeats, "run_code": self.run_code, "started_at": self.started_at, "ended_at": self.ended_at,
             "state": self.state, "running": self.state == "running", "error": self.error, "score": self.score()}
        if full:
            d["items"] = self.items
            d["log"] = self.log[-100_000:]
        return d


class Runner:
    """Checklist runs, one at a time (two would fight over the GPUs and slow each other's answers)."""

    def __init__(self, library: Library, post: Poster = http_post, judge: Optional[Callable[[str, str], Any]] = None,
                 on_done: Optional[Callable[[Run], None]] = None):
        self.library = library
        self.post = post
        self.judge = judge  # (system, user) -> parsed JSON, with the assistant's model, when no judge model is given
        self.on_done = on_done
        self._lock = threading.Lock()
        self._current: Optional[Run] = None

    def current(self) -> Optional[Run]:
        with self._lock:
            return self._current if self._current and self._current.state == "running" else None

    def get(self, run_id: str) -> Optional[dict]:
        with self._lock:
            cur = self._current if self._current and self._current.run_id == run_id else None
        if cur and cur.state == "running":
            return cur.to_dict()
        return self.library.load_run(run_id) or (cur.to_dict() if cur else None)  # the saved copy: grading later changes it

    def stop(self, run_id: str) -> bool:
        with self._lock:
            run = self._current
        if not run or run.run_id != run_id or run.state != "running":
            return False
        run.stop_event.set()
        if getattr(run, "proc", None):
            try:
                run.proc.terminate()
            except OSError:
                pass
        return True

    def start(self, cl: Checklist, target: dict, overrides: dict, judge: str = "", repeats: int = 1,
              inspect_args: Optional[dict] = None, run_code: bool = False, keep_log: bool = True) -> Run:
        """``keep_log``: write the run to Logs -> Checklist runs (an auto-tune's checks go in its own log)."""
        if cl.error:
            raise ChecklistError(f"{cl.name}: {cl.error}")
        doc = None
        if cl.kind == "yaml":
            with open(cl.path, encoding="utf-8") as f:
                doc = parse_yaml(f.read())
        elif not inspect_available():
            raise ChecklistError("Inspect AI is not installed in this container (pip install inspect-ai openai), "
                                 "so .py tasks cannot run here")
        with self._lock:
            if self._current and self._current.state == "running":
                raise RuntimeError("a checklist is already running: stop it first, or wait for it")
            run = Run(run_id=f"cl-{int(time.time() * 1000)}-{os.urandom(2).hex()}",
                      checklist={"id": cl.id, "name": cl.name, "kind": cl.kind}, target=target,
                      sampling=_sampling(doc, overrides) if doc is not None else {k: v for k, v in overrides.items() if v not in (None, "")}, judge=judge or "self",
                      repeats=max(1, min(int(repeats or 1), 10)), run_code=bool(run_code))
            self._current = run
        if keep_log:
            run.runlog = _open_runlog(run)
        work = self._yaml if doc is not None else self._inspect
        threading.Thread(target=self._wrap, args=(run, work, doc if doc is not None else (cl, inspect_args or {})),
                         daemon=True, name=f"checklist-{run.run_id}").start()
        return run

    def _wrap(self, run: Run, work, arg) -> None:
        try:
            work(run, arg)
            run.state = "stopped" if run.stop_event.is_set() else "done"
        except InterruptedError:
            run.state = "stopped"
        except Exception as exc:  # noqa: BLE001 - shown on the run
            run.state, run.error = "failed", str(exc)
            run.log += f"error: {exc}\n"
        run.ended_at = time.time()
        if run.runlog:
            s = run.score()
            run.runlog.line(f"{run.state}" + (f": {s['passed']}/{s['total']} passed" if s["total"] else "")
                            + (f" ({run.error})" if run.error else ""))
            run.runlog.close("exit status 0" if run.state != "failed" else "exit status 1", run.state)
        try:
            self.library.save_run(run.to_dict())
        except OSError as exc:
            run.log += f"could not save the run: {exc}\n"
        if self.on_done:
            try:
                self.on_done(run)
            except Exception:  # noqa: BLE001
                pass

    # ----- YAML -----------------------------------------------------------------------------------
    def _ask(self, run: Run, messages: list, tools: Optional[list], sampling: dict) -> dict:
        body = {"model": run.target["model"], "messages": messages, "stream": False, **sampling}
        if tools:
            body["tools"] = tools
        t0 = time.time()
        data = self.post(run.target["base_url"].rstrip("/") + "/chat/completions", body, 900)
        choice = (data.get("choices") or [{}])[0]
        msg = choice.get("message") or {}
        timings = data.get("timings") or {}
        usage = data.get("usage") or {}
        return {"text": msg.get("content") or "", "reasoning": msg.get("reasoning_content") or "",
                "tool_calls": msg.get("tool_calls") or [], "finish_reason": choice.get("finish_reason") or "",
                "seconds": round(time.time() - t0, 2), "prompt_tokens": usage.get("prompt_tokens") or timings.get("prompt_n"),
                "completion_tokens": usage.get("completion_tokens") or timings.get("predicted_n"),
                "tps": timings.get("predicted_per_second")}

    def _grade_rubric(self, run, prompt: str, answer: str, rubric: str, judge: str = "", target: Optional[dict] = None) -> tuple[Optional[bool], str]:
        """A rubric graded by the judge: ``self`` = the model being tested, ``assistant`` = the Assistant's model,
        ``later`` = not now (the test keeps it for Grade), or an engine model by name."""
        judge = judge or (run.judge if run else "self")
        t = target or (run.target if run else {})
        if judge == "later":
            return None, "waiting to be graded: press Grade on this test (pick any judge, once the GPUs are free)"
        user = f"QUESTION:\n{prompt[-4000:]}\n\nANSWER:\n{answer[-6000:]}\n\nRUBRIC:\n{rubric}"
        try:
            if judge == "assistant":
                if not self.judge:
                    return None, "no judge model: set up the Assistant, or pick a judge"
                verdict = self.judge(RUBRIC_SYSTEM, user)
            else:
                own = judge in ("self", "the model itself")
                url = (t.get("base_url") if own else t.get("judge_url")) or t.get("base_url") or ""
                data = self.post(url.rstrip("/") + "/chat/completions",
                                 {"model": t.get("model") if own else judge, "stream": False, "temperature": 0, "max_tokens": 400,
                                  "chat_template_kwargs": {"enable_thinking": False},
                                  "messages": [{"role": "system", "content": RUBRIC_SYSTEM}, {"role": "user", "content": user}]}, 600)
                text = strip_thinking(((data.get("choices") or [{}])[0].get("message") or {}).get("content") or "")[0]
                verdict = _first_json(text)[0]
        except Exception as exc:  # noqa: BLE001 - the item is ungraded, not failed
            return None, f"the judge could not grade it: {exc}"
        if not isinstance(verdict, dict) or "pass" not in verdict:
            return None, "the judge did not answer with a verdict"
        who = "itself" if judge in ("self", "the model itself") else "the Assistant" if judge == "assistant" else judge
        return bool(verdict.get("pass")), f"judge ({who}): " + str(verdict.get("reason") or "").strip()[:300]

    def grade(self, run_id: str, judge: str, judge_url: str = "") -> dict:
        """Grade a finished test's rubric items that are not graded yet (or all of them, again), with any judge:
        run with "grade later" while the tested model held the GPUs, then grade with a bigger model."""
        cur = self.current()
        if cur and cur.run_id == run_id:
            raise RuntimeError("wait for the test to finish")
        run = self.library.load_run(run_id)
        if not run:
            raise LookupError("no such run")
        if judge == "later":
            raise ChecklistError("pick a judge to grade with")
        target = {**run["target"], "judge_url": judge_url or run["target"].get("judge_url") or ""}
        graded = 0
        for it in run.get("items") or []:
            if not it.get("rubric"):
                continue
            ok, why = self._grade_rubric(None, it.get("prompt") or "", it.get("answer") or "", it["rubric"], judge, target)
            it["checks"] = [c for c in it.get("checks") or [] if c["check"] != "rubric"] + [{"check": "rubric", "passed": ok, "why": why}]
            vals = [c["passed"] for c in it["checks"] if c["passed"] is not None]
            it["passed"] = all(vals) if vals else None
            it["reasons"] = [c["why"] for c in it["checks"] if c["passed"] is False] or [c["why"] for c in it["checks"] if c["passed"] is None]
            graded += ok is not None
        items = run.get("items") or []
        done = [i for i in items if i.get("passed") is not None]
        passed = sum(1 for i in done if i["passed"])
        run["score"] = {"passed": passed, "total": len(done), "percent": round(100 * passed / len(done), 1) if done else None}
        run["judge"] = f"{judge} (graded later)"
        run["log"] = (run.get("log") or "") + f"graded {graded} rubric item(s) later with {judge}\n"
        self.library.save_run(run)
        return run

    def _yaml(self, run: Run, doc: dict) -> None:
        items = doc["items"]
        run.log += f"{len(items)} item(s) × {run.repeats} against {run.target.get('label') or run.target['model']}\n"
        for it in items:
            for rep in range(run.repeats):
                if run.stop_event.is_set():
                    raise InterruptedError
                prompt = it.get("prompt") or ""
                if it.get("haystack"):
                    prompt = haystack_prompt(it["haystack"], prompt)
                messages = list(it.get("messages") or [])
                if prompt:
                    messages.append({"role": "user", "content": prompt})
                system = it.get("system", doc.get("system"))
                if system:
                    messages.insert(0, {"role": "system", "content": str(system)})
                sampling = {**run.sampling, **{k: v for k, v in (it.get("settings") or {}).items()}}
                row = {"id": it["id"] + (f" #{rep + 1}" if run.repeats > 1 else ""), "prompt": prompt[-2000:],
                       "about": str(it.get("about") or ""), "checks": [], "passed": None}
                try:
                    r = self._ask(run, messages, it.get("tools"), sampling)
                except Exception as exc:  # noqa: BLE001 - a failed request fails the item, with why
                    row.update(passed=False, answer="", reasons=[f"the request failed: {exc}"])
                    run.items.append(row)
                    run.log += f"{row['id']}: request failed: {exc}\n"
                    continue
                answer, thinking = strip_thinking(r["text"])
                thinking = (r["reasoning"] + " " + thinking).strip()
                results = [(k, *check(k, v, answer, r["tool_calls"])) for c in it["checks"] for k, v in c.items()]
                if it.get("file"):
                    row["file"], file_results = grade_file(it["file"], answer, run.run_code)
                    results += file_results
                if it.get("rubric"):
                    row["rubric"] = str(it["rubric"])
                    ok, why = self._grade_rubric(run, prompt, answer, str(it["rubric"]))
                    results.append(("rubric", ok, why))
                if r["finish_reason"] == "length":
                    results.append(("finished", False, f"cut off at max_tokens ({sampling.get('max_tokens')})"
                                    + (" while still thinking" if thinking and not answer else "")))
                graded = [ok for _, ok, _ in results if ok is not None]
                row.update(answer=answer[-6000:], thinking=thinking[:THINK_KEEP], thinking_words=_words(thinking), tool_calls=r["tool_calls"],
                           finish_reason=r["finish_reason"], seconds=r["seconds"], prompt_tokens=r["prompt_tokens"],
                           completion_tokens=r["completion_tokens"], tps=r["tps"],
                           checks=[{"check": k, "passed": ok, "why": why} for k, ok, why in results],
                           passed=all(graded) if graded else None,
                           reasons=[why for _, ok, why in results if ok is False] or [why for _, ok, why in results if ok is None])
                run.items.append(row)
                run.log += f"{row['id']}: {'pass' if row['passed'] else 'ungraded' if row['passed'] is None else 'FAIL'}" \
                           f" ({r['seconds']} s){': ' + '; '.join(row['reasons']) if not row['passed'] else ''}\n"

    # ----- Inspect AI -----------------------------------------------------------------------------
    def _inspect(self, run: Run, arg) -> None:
        cl, args = arg
        task = str(args.get("task") or "")
        if task and task not in cl.tasks:
            raise ChecklistError(f"{cl.name} has no task {task}")
        logdir = tempfile.mkdtemp(prefix="argos-inspect-")
        target = cl.path + (f"@{task}" if task else "")
        # openai-api/<service>/<model>: plain chat completions, which every llama-server speaks (openai/ would
        # use the Responses API). The service's base URL and key come from ARGOS_BASE_URL and ARGOS_API_KEY.
        argv = [inspect_available(), "eval", target, "--model", "openai-api/argos/" + run.target["model"],
                "--log-format", "json", "--log-dir", logdir,
                "--display", "plain"]
        s = run.sampling
        for key, flag in (("temperature", "--temperature"), ("top_p", "--top-p"), ("max_tokens", "--max-tokens"), ("seed", "--seed")):
            if s.get(key) not in (None, ""):
                argv += [flag, str(s[key])]
        if args.get("limit"):
            argv += ["--limit", str(int(args["limit"]))]
        if run.repeats > 1:
            argv += ["--epochs", str(run.repeats)]
        if run.judge and run.judge not in ("assistant", "the model itself", "self", "later"):
            argv += ["--model-role", f"grader=openai-api/argos/{run.judge}"]
        # the judge is an engine model; the tested model may be a Playground launch on another port
        if run.judge not in ("assistant", "the model itself", "self", "later") and run.target.get("judge_url") and run.target["judge_url"] != run.target["base_url"]:
            argv[argv.index("--model-role") + 1] = "grader=" + json.dumps({"model": f"openai-api/argos/{run.judge}", "base_url": run.target["judge_url"]})
        env = {**os.environ, "ARGOS_API_KEY": os.environ.get("ARGOS_CHECKLIST_KEY") or "argos",
               "ARGOS_BASE_URL": run.target["base_url"], "INSPECT_LOG_DIR": logdir}
        run.log += "$ " + " ".join(argv) + "\n"
        try:
            run.proc = subprocess.Popen(argv, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL,
                                        env=env, cwd=os.path.dirname(cl.path))
            for raw in iter(run.proc.stdout.readline, b""):
                if len(run.log) < 2_000_000:
                    run.log += raw.decode("utf-8", "replace").replace("\r", "")
            code = run.proc.wait()
            if run.stop_event.is_set():
                raise InterruptedError
            logs = sorted(os.path.join(logdir, n) for n in os.listdir(logdir) if n.endswith(".json"))
            if not logs:
                raise RuntimeError(f"inspect exited with code {code} and wrote no log")
            with open(logs[-1], encoding="utf-8") as f:
                data = json.load(f)
            run.items.extend(inspect_items(data))
            if data.get("status") not in (None, "success"):
                run.error = str((data.get("error") or {}).get("message") or data.get("status"))
        finally:
            shutil.rmtree(logdir, ignore_errors=True)


SPECIAL_JUDGES = ("assistant", "the model itself", "self", "later")


def _open_runlog(run: Run):
    """The run's file in Logs -> Checklist runs. The engine adds the output of the model asked (and of an engine
    judge) while the run lasts; a Playground launch's own log file is copied in as it grows."""
    from . import runlogs
    t = run.target or {}
    follow = t.get("launch_log") or ""
    models = [] if follow else [t.get("engine_model") or t.get("model") or ""]
    if run.judge and run.judge not in SPECIAL_JUDGES:
        models.append(run.judge)
    rl = runlogs.open_run("checklist", run.run_id, t.get("model") or "model", t.get("command") or "", None, models,
                          notes={"checklist": (run.checklist or {}).get("name"), "profile": t.get("profile_name"),
                                 "judge": run.judge, "sampling": json.dumps(run.sampling), "repeats": run.repeats})
    if follow:
        rl.follow(follow, "[launch] ")
    return rl


def _score_passed(value) -> Optional[bool]:
    if isinstance(value, bool):
        return value
    if isinstance(value, (int, float)):
        return value >= 0.5
    if isinstance(value, str):
        v = value.strip().upper()
        return True if v in ("C", "CORRECT", "1", "TRUE", "YES") else False if v in ("I", "INCORRECT", "0", "FALSE", "NO", "P") else None
    if isinstance(value, dict) and value:
        parts = [_score_passed(v) for v in value.values()]
        return None if None in parts else all(parts)
    return None


def _text(v) -> str:
    if isinstance(v, str):
        return v
    if isinstance(v, list):  # chat messages
        return "\n".join(_text(m.get("content")) if isinstance(m, dict) else _text(m) for m in v)
    if isinstance(v, dict):
        return _text(v.get("text") or v.get("content") or "")
    return "" if v is None else str(v)


def inspect_items(log: dict) -> list[dict]:
    """An Inspect AI eval log (JSON) as checklist items: one per sample and epoch, every scorer a check."""
    out = []
    for s in log.get("samples") or []:
        scores = s.get("scores") or {}
        checks = []
        for name, sc in scores.items():
            sc = sc or {}
            ok = _score_passed(sc.get("value"))
            why = str(sc.get("explanation") or "").strip() or (f"answer {sc.get('answer')!r}" if sc.get("answer") is not None else "")
            checks.append({"check": name, "passed": ok, "why": f"{sc.get('value')}: {why}"[:400] if why else str(sc.get("value"))})
        graded = [c["passed"] for c in checks if c["passed"] is not None]
        target = s.get("target")
        answer, thinking = strip_thinking(_text((s.get("output") or {}).get("completion") or ""))
        for ch in (s.get("output") or {}).get("choices") or []:
            content = (ch.get("message") or {}).get("content")
            if isinstance(content, list):
                thinking = (thinking + " " + " ".join(str(c.get("reasoning") or "") for c in content
                                                      if isinstance(c, dict) and c.get("type") == "reasoning")).strip()
        usage = next(iter(((s.get("model_usage") or {}).values())), {}) if isinstance(s.get("model_usage"), dict) else {}
        out.append({"id": str(s.get("id")) + (f" #{s.get('epoch')}" if (s.get("epoch") or 1) > 1 else ""),
                    "prompt": _text(s.get("input"))[-2000:], "answer": answer[-6000:],
                    "about": f"target: {_text(target)[:200]}" if target else "",
                    "checks": checks, "passed": all(graded) if graded else None,
                    "thinking": thinking[:THINK_KEEP], "thinking_words": _words(thinking),
                    "reasons": [c["why"] for c in checks if c["passed"] is False] or ([s["error"].get("message", "")] if isinstance(s.get("error"), dict) else []),
                    "seconds": s.get("total_time"), "completion_tokens": (usage or {}).get("output_tokens"),
                    "prompt_tokens": (usage or {}).get("input_tokens")})
    return out


def assistant_brief(run: dict, limit: int = 12, item_id: str = "", extra: Optional[list] = None) -> str:
    """What the Assistant gets to explain a run: the setup, the score, and each failure with its reasons; or,
    with ``item_id``, that one answer in full (prompt, thinking, answer, every check). ``extra`` lines (the
    model's Inventory record) go after the setup."""
    t, s = run.get("target") or {}, run.get("score") or {}
    lines = [f"Checklist: {run['checklist']['name']} ({run['checklist']['kind']}), score {s.get('passed')}/{s.get('total')}",
             f"Model: {t.get('model')}" + (f", profile {t['profile_name']}" if t.get("profile_name") else ""),
             f"Launch command: {t.get('command') or 'unknown'}",
             f"Sampling: {json.dumps(run.get('sampling') or {})}, judge: {run.get('judge')}, repeats: {run.get('repeats')}"]
    lines += list(extra or [])
    items = run.get("items") or []
    if item_id:
        it = next((i for i in items if i.get("id") == item_id), None)
        if not it:
            raise LookupError("no such item in that run")
        verdict = "PASSED" if it.get("passed") else "FAILED" if it.get("passed") is False else "NOT GRADED"
        lines += [f"The item asked about: {it['id']}, {verdict}" + (f" ({it['about']})" if it.get("about") else ""),
                  f"Prompt (end): {(it.get('prompt') or '')[-1500:]}",
                  f"Thinking ({it.get('thinking_words') or 0} words): {(it.get('thinking') or 'none')[:3000]}",
                  f"Answer: {(it.get('answer') or '')[:2500]}"
                  + (f" (finish: {it['finish_reason']})" if it.get("finish_reason") else ""),
                  f"Tool calls: {json.dumps(it.get('tool_calls'))[:600]}" if it.get("tool_calls") else "",
                  f"Time {it.get('seconds')} s, {it.get('completion_tokens')} tokens out, {it.get('tps')} t/s"]
        lines += [f"Check {c['check']}: {'pass' if c['passed'] else 'FAIL' if c['passed'] is False else 'not graded'}, {c['why']}"
                  for c in it.get("checks") or []]
        f = it.get("file")
        if f:
            lines.append(f"The file {f['name']} (from {f['source']}):\n{f['code'][:3000]}")
            r = f.get("run") or {}
            if r and not r.get("skipped"):
                lines.append(f"Ran: {r.get('command')}, exit {r.get('exit_code')}{', timed out' if r.get('timed_out') else ''}")
                lines.append(f"stdout (start): {r.get('stdout', '')[:1500]}")
                lines.append(f"stderr (end): {r.get('stderr', '')[-1500:]}")
        return "\n".join(x for x in lines if x)
    fails = [i for i in items if i.get("passed") is False]
    if items:
        secs = [i["seconds"] for i in items if i.get("seconds")]
        tps = [i["tps"] for i in items if i.get("tps")]
        lines.append(f"{len(items)} answers; average {sum(secs) / len(secs):.1f} s each" if secs else f"{len(items)} answers")
        if tps:
            lines.append(f"decode speed {min(tps):.1f}-{max(tps):.1f} t/s")
    for i in fails[:limit]:
        lines.append(f"FAILED {i['id']}: {'; '.join(i.get('reasons') or [])}")
        lines.append(f"  prompt: {i.get('prompt', '')[-300:]!r}")
        lines.append(f"  answer: {(i.get('answer') or '')[:500]!r}" + (f" (finish: {i['finish_reason']})" if i.get("finish_reason") else "")
                     + (f", thought {i['thinking_words']} words first: {(i.get('thinking') or '')[:300]!r}" if i.get("thinking_words") else ""))
    if len(fails) > limit:
        lines.append(f"... and {len(fails) - limit} more failures")
    if run.get("error"):
        lines.append(f"Run error: {run['error']}")
    return "\n".join(lines)


def run_csv(run: dict) -> str:
    """A run as CSV: one row per answer, with the run's model, profile and sampling on every row."""
    import csv
    import io
    out = io.StringIO()
    w = csv.writer(out)
    t, smp = run.get("target") or {}, run.get("sampling") or {}
    w.writerow(["run_id", "started_at", "checklist", "model", "profile", "launch_command", "temperature", "top_p", "max_tokens",
                "item", "result", "reasons", "seconds", "prompt_tokens", "completion_tokens", "tps", "thinking_words",
                "finish_reason", "prompt", "answer", "thinking"])
    for i in run.get("items") or []:
        w.writerow([run["run_id"], time.strftime("%Y-%m-%d %H:%M:%S", time.localtime(run.get("started_at") or 0)),
                    run["checklist"]["name"], t.get("model"), t.get("profile_name") or "", t.get("command") or "",
                    smp.get("temperature", ""), smp.get("top_p", ""), smp.get("max_tokens", ""), i.get("id"),
                    "pass" if i.get("passed") else "fail" if i.get("passed") is False else "not graded",
                    "; ".join(i.get("reasons") or []), i.get("seconds") or "", i.get("prompt_tokens") or "",
                    i.get("completion_tokens") or "", i.get("tps") or "", i.get("thinking_words") or "",
                    i.get("finish_reason") or "", i.get("prompt") or "", i.get("answer") or "", i.get("thinking") or ""])
    return out.getvalue()


ITEM_ASK_DEFAULT = ("Why did the model answer this item the way it did? Read its thinking: where did it go wrong, "
                    "and is that the model or its launch and sampling settings? What would you change?")

ASK_DEFAULT = ("Why did the model fail these items? Is it the model itself, or the way it was launched or sampled? "
               "Suggest specific changes to the launch command or sampling (temperature, top_p, MoE expert offload, "
               "KV cache type, context size, flash attention) that would most likely fix them, and say which "
               "you are less sure of.")

__all__ = ["Checklist", "ChecklistError", "Library", "Runner", "Run", "check", "parse_yaml", "inspect_items",
           "inspect_tasks", "inspect_available", "assistant_brief", "run_csv", "ITEM_ASK_DEFAULT", "extract_code", "line_diff",
           "run_file", "grade_file", "haystack_prompt", "loops", "strip_thinking", "ASK_DEFAULT"]
