"""Engine run logs on persistent disk: the last few model runs, benchmarks and checklist runs.

The engine (Go, internal/enginelog) writes every engine process's output to ``<root>/model/``. This module
writes the other two sets, ``bench/`` and ``checklist/``: one file per benchmark or checklist run, with the
run's own progress and the output of the engine it ran against. While a run asks an engine model, a marker
in ``<root>/.active/`` tells the engine to append that model's output lines to the run's file too.

Every write goes straight to the file (no buffer in this process) and a background thread fsyncs what was
written once a second, so a host reset loses about a second. The root is ``ARGOS_ENGINE_LOG_DIR`` (unset =
off); each set keeps the newest ``ARGOS_ENGINE_LOG_KEEP`` files (default 5), never one still being written.

File format (shared with the engine)::

    #argos engine-log v1
    #argos category: checklist
    #argos model: qwen3-8b
    #argos started: 2026-12-08T15:00:00.000Z
    ...
    #argos ---
    <output>
    #argos ---
    #argos ended: 2026-12-08T15:05:00.000Z
    #argos exit: exit status 0

A file with no ``#argos ended:`` line was never closed: still running, or Argos or the host went down.
"""
from __future__ import annotations

import json
import os
import re
import shlex
import threading
import time
from datetime import datetime, timezone
from typing import Iterable, Optional

CATEGORIES = ("model", "bench", "checklist")
LABELS = {"model": "Model runs", "bench": "Benchmarks", "checklist": "Checklist runs"}
SYNC_INTERVAL = 1.0
MAX_FILE_BYTES = 1 << 30
NAME_RE = re.compile(r"^[A-Za-z0-9._-]{1,200}\.log$")
_UNSAFE = re.compile(r"[^A-Za-z0-9._-]+")
SECRET_NAME = re.compile(r"(key|token|passw|secret|auth|cred|private|cookie|session)", re.I)
SECRET_VALUE = re.compile(r"^(sk-|hf_|ghp_|gho_|xox[bap]-|eyJ)|-----BEGIN", re.I)
URL_PASSWORD = re.compile(r"(://[^/\s:@]+):[^/\s@]+@")
GPU_FLAGS = {"--device", "-dev", "--tensor-split", "-ts", "--main-gpu", "-mg", "--split-mode", "-sm", "-ngl",
             "--n-gpu-layers", "--gpu-layers"}


def root() -> str:
    return os.environ.get("ARGOS_ENGINE_LOG_DIR", "")


def keep() -> int:
    try:
        n = int(os.environ.get("ARGOS_ENGINE_LOG_KEEP", "5"))
    except ValueError:
        return 5
    return n if n > 0 else 5


# ----- redaction and header values ---------------------------------------------------------------
def _redact_value(name: str, v: str) -> str:
    if SECRET_NAME.search(name or "") or SECRET_VALUE.search(v or ""):
        return "[redacted]"
    return URL_PASSWORD.sub(r"\1:[redacted]@", v)


def redact_env(env: Optional[dict]) -> str:
    return " ".join(f"{k}={shlex.quote(_redact_value(k, str(v)))}" for k, v in (env or {}).items())


def _argv(command) -> list[str]:
    if isinstance(command, (list, tuple)):
        return [str(a) for a in command]
    try:
        return shlex.split(str(command or ""))
    except ValueError:
        return str(command or "").split()


def redact_command(command) -> str:
    out, hide = [], False
    for a in _argv(command):
        if hide:
            a, hide = "[redacted]", False
        elif a.startswith("-"):
            name, eq, v = a.partition("=")
            if SECRET_NAME.search(name):
                if eq:
                    a = name + "=[redacted]"
                else:
                    hide = True
            elif eq:
                a = name + "=" + _redact_value("", v)
        else:
            k, eq, v = a.partition("=")
            a = k + "=" + _redact_value(k, v) if eq and " " not in k and "/" not in k else _redact_value("", a)
        out.append(shlex.quote(a))
    return " ".join(out)


def gpus(command, env: Optional[dict]) -> str:
    """Which cards: the *_VISIBLE_DEVICES variables (given, or set inside the command) and the placing flags."""
    out = [f"{k}={v}" for k, v in (env or {}).items() if k.endswith("_VISIBLE_DEVICES")]
    args = _argv(command)
    i = 0
    while i < len(args):
        a = args[i]
        name, eq, v = a.partition("=")
        if name.endswith("_VISIBLE_DEVICES") and eq and f"{name}={v}" not in out:
            out.append(a)
        elif name in GPU_FLAGS:
            if not eq and i + 1 < len(args):
                v, i = args[i + 1], i + 1
            out.append(f"{name}={v}")
        i += 1
    return " ".join(out) or "not pinned (every card the engine sees)"


_BOOT: list = []


def boot_id() -> str:
    if not _BOOT:
        try:
            with open("/proc/sys/kernel/random/boot_id", encoding="ascii") as f:
                _BOOT.append(f.read().strip())
        except OSError:
            _BOOT.append("")
    return _BOOT[0]


def _iso(t: float) -> str:
    return datetime.fromtimestamp(t, timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.%f")[:-3] + "Z"


def file_name(t: float, model: str) -> str:
    m = _UNSAFE.sub("-", model or "").strip("-.")[:80] or "run"
    stamp = datetime.fromtimestamp(t, timezone.utc).strftime("%Y%m%d-%H%M%S.") + f"{int(t * 1000) % 1000:03d}"
    return f"{stamp}_{m}_{os.urandom(2).hex()}.log"


# ----- open files and the fsync thread -----------------------------------------------------------
_lock = threading.Lock()
_open: dict[str, dict] = {}  # path -> {"fd", "dirty", "proc"?}: files this process writes (or a launch writes)
_thread: list = []


def _syncer() -> None:
    while True:
        time.sleep(SYNC_INTERVAL)
        sync_now()


def sync_now() -> None:
    with _lock:
        items = list(_open.items())
    for path, f in items:
        proc = f.get("proc")
        if proc is not None:  # a file a child process writes itself: fsync it until the child is gone
            done = proc.poll() is not None
            try:
                os.fsync(f["fd"])
            except OSError:
                pass
            if done:
                _forget(path)
            continue
        if f.get("dirty"):
            f["dirty"] = False
            try:
                os.fsync(f["fd"])
            except OSError:
                pass


def _start_syncer() -> None:
    with _lock:
        if _thread:
            return
        t = threading.Thread(target=_syncer, daemon=True, name="runlogs-fsync")
        _thread.append(t)
    t.start()


def _forget(path: str) -> None:
    with _lock:
        f = _open.pop(path, None)
    if f:
        try:
            os.fsync(f["fd"])
            os.close(f["fd"])
        except OSError:
            pass


def is_open(path: str) -> bool:
    with _lock:
        return path in _open


def watch_fsync(path: str, proc) -> None:
    """Keep fsyncing a file a child process writes (a Playground launch's log) until the child exits."""
    try:
        fd = os.open(path, os.O_RDONLY)
    except OSError:
        return
    with _lock:
        _open[path] = {"fd": fd, "proc": proc}
    _start_syncer()


def prune(folder: str, n: Optional[int] = None) -> None:
    """Keep the newest ``n`` logs in ``folder`` (by name: they start with the time), and any still written."""
    n = keep() if n is None else n
    try:
        names = sorted((x for x in os.listdir(folder) if x.endswith(".log")), reverse=True)
    except OSError:
        return
    kept = 0
    for name in names:
        path = os.path.join(folder, name)
        if is_open(path):
            continue
        if kept < n:
            kept += 1
            continue
        try:
            os.remove(path)
        except OSError:
            pass


# ----- one run ---------------------------------------------------------------------------------------
class RunLog:
    """A benchmark or checklist run's log file. Every method is safe to call on a closed or disabled log."""

    def __init__(self, category: str, run_id: str, model: str, command="", env: Optional[dict] = None,
                 engine_models: Iterable[str] = (), notes: Optional[dict] = None, folder: Optional[str] = None):
        self.category, self.run_id, self.model = category, run_id, model
        self.path = ""
        self.closed = False
        self._fd: Optional[int] = None
        self._size = 0
        self._wlock = threading.Lock()
        self._marker = ""
        self._follow: dict[str, tuple] = {}  # path -> (stop event, thread)
        base = root() if folder is None else folder
        if not base or category not in CATEGORIES:
            self.closed = True
            return
        self.root = base
        folder_c = os.path.join(base, category)
        try:
            os.makedirs(folder_c, exist_ok=True)
            started = time.time()
            self.path = os.path.join(folder_c, file_name(started, model))
            self._fd = os.open(self.path, os.O_WRONLY | os.O_APPEND | os.O_CREAT, 0o644)
        except OSError:
            self.closed, self.path = True, ""
            return
        with _lock:
            _open[self.path] = {"fd": self._fd, "dirty": False}
        _start_syncer()
        head = ["#argos engine-log v1", f"#argos category: {category}", f"#argos model: {model}", f"#argos run: {run_id}",
                f"#argos started: {_iso(started)}", f"#argos started_unix: {started:.3f}",
                f"#argos command: {redact_command(command)}", f"#argos env: {redact_env(env)}",
                f"#argos gpus: {gpus(command, env)}", f"#argos boot_id: {boot_id()}",
                f"#argos writer: argos-builder pid {os.getpid()}"]
        head += [f"#argos {k}: {_one_line(str(v))}" for k, v in (notes or {}).items() if v not in (None, "")]
        self._raw(("\n".join(head) + "\n#argos ---\n").encode())
        try:
            os.fsync(self._fd)
        except OSError:
            pass
        prune(folder_c)
        models = sorted({m for m in engine_models if m})
        if models:  # the engine appends these models' output here while the marker is there
            active = os.path.join(base, ".active")
            try:
                os.makedirs(active, exist_ok=True)
                self._marker = os.path.join(active, f"{_UNSAFE.sub('-', run_id)}.json")
                tmp = self._marker + ".tmp"
                with open(tmp, "w", encoding="utf-8") as f:
                    json.dump({"kind": category, "run_id": run_id, "models": models, "path": self.path}, f)
                os.replace(tmp, self._marker)
            except OSError:
                self._marker = ""

    def __bool__(self) -> bool:
        return bool(self.path) and not self.closed

    def _raw(self, b: bytes) -> None:
        if self._fd is None or not b:
            return
        with self._wlock:
            if self._size + len(b) > MAX_FILE_BYTES:
                return
            try:
                os.write(self._fd, b)
                self._size += len(b)
            except OSError:
                return
        with _lock:
            f = _open.get(self.path)
            if f is not None:
                f["dirty"] = True

    def write(self, text: str) -> None:
        """Output as it comes (whole lines are best: the engine appends to the same file)."""
        if not self.closed and text:
            self._raw(text.encode("utf-8", "replace"))

    def line(self, msg: str) -> None:
        """One line of the run's own progress, marked as the run's."""
        if not self.closed:
            self._raw("".join(f"[{self.category}] {ln}\n" for ln in str(msg).rstrip("\n").split("\n")).encode("utf-8", "replace"))

    def follow(self, path: str, prefix: str) -> None:
        """Copy what another file gains (a Playground launch's log) into this one, line by line, until closed."""
        if self.closed or not path or path in self._follow:
            return
        stop = threading.Event()

        def run() -> None:
            try:
                pos = os.path.getsize(path)
            except OSError:
                pos = 0
            buf = b""
            while True:
                ended = stop.wait(0.5)
                try:
                    with open(path, "rb") as f:
                        f.seek(pos)
                        chunk = f.read(4 << 20)
                        pos += len(chunk)
                except OSError:
                    chunk = b""
                buf += chunk
                cut = buf.rfind(b"\n")
                if cut >= 0 or (ended and buf):
                    done, buf = (buf, b"") if ended else (buf[:cut + 1], buf[cut + 1:])
                    self._raw(b"".join(prefix.encode() + ln + (b"" if ln.endswith(b"\n") else b"\n")
                                       for ln in done.splitlines(keepends=True)))
                if ended:
                    return

        t = threading.Thread(target=run, daemon=True, name=f"runlog-follow-{self.run_id}")
        self._follow[path] = (stop, t)
        t.start()

    def unfollow(self, path: str) -> None:
        """Stop copying ``path``, after its last lines are in."""
        f = self._follow.pop(path, None)
        if f:
            f[0].set()
            f[1].join(timeout=3)

    def close(self, exit: str = "", state: str = "") -> None:
        """The end: how the run ended (``exit``: "exit status 0", "signal: SIGTERM", ...)."""
        if self.closed:
            return
        if self._marker:  # the engine stops appending within a second
            try:
                os.remove(self._marker)
            except OSError:
                pass
        for p in list(self._follow):
            self.unfollow(p)
        end = time.time()
        lines = ["", "#argos ---", f"#argos ended: {_iso(end)}", f"#argos ended_unix: {end:.3f}", f"#argos exit: {exit or 'exit status 0'}"]
        if state:
            lines.append(f"#argos state: {state}")
        self._raw(("\n".join(lines) + "\n").encode())
        self.closed = True
        _forget(self.path)
        self._fd = None
        prune(os.path.dirname(self.path))


def exit_text(code: Optional[int]) -> str:
    """A Popen return code as the engine words it."""
    if code is None:
        return "unknown"
    if code < 0:
        import signal as _s
        try:
            return f"signal: {_s.Signals(-code).name}"
        except ValueError:
            return f"signal: {-code}"
    return f"exit status {code}"


def open_run(category: str, run_id: str, model: str, command="", env: Optional[dict] = None,
             engine_models: Iterable[str] = (), notes: Optional[dict] = None) -> RunLog:
    """A run's log, or a disabled one (falsy) when logs are off or the folder cannot be written."""
    try:
        return RunLog(category, run_id, model, command, env, engine_models, notes)
    except Exception:  # noqa: BLE001 - a log must never stop a run
        return off()


def off() -> RunLog:
    """A log that writes nothing (logs off, or a run that keeps none)."""
    return RunLog("off", "", "", folder="")


def clear_markers() -> None:
    """At start: no run is active, so no marker left by an earlier builder may keep the engine appending."""
    base = root()
    if not base:
        return
    folder = os.path.join(base, ".active")
    try:
        for name in os.listdir(folder):
            os.remove(os.path.join(folder, name))
    except OSError:
        pass


def _one_line(s: str) -> str:
    return s.replace("\r", " ").replace("\n", " ")


# ----- reading, for the Logs page --------------------------------------------------------------------
def parse(path: str) -> dict:
    """A log's header and end: model, times, command, status."""
    info: dict = {"header": {}, "end": {}}
    try:
        size = os.path.getsize(path)
        with open(path, "rb") as f:
            head = f.read(64 << 10)
            f.seek(max(0, size - (64 << 10)))
            tail = f.read()
    except OSError:
        return {**info, "size": 0, "status": "missing"}
    for raw in head.decode("utf-8", "replace").splitlines():
        if not raw.startswith("#argos "):
            break
        if raw == "#argos ---":
            break
        k, sep, v = raw[7:].partition(": ")
        if sep:
            info["header"].setdefault(k, v)
    # the end: the last "#argos ended:" block (an engine line may follow it by a second)
    text = tail.decode("utf-8", "replace")
    i = text.rfind("#argos ended: ")
    if i >= 0:
        for raw in text[i:].splitlines():
            if raw.startswith("#argos "):
                k, sep, v = raw[7:].partition(": ")
                if sep:
                    info["end"].setdefault(k, v)
    info["size"] = size
    return info


def _open_by(pid: int, path: str) -> bool:
    """Does process ``pid`` (in this container) have ``path`` open?"""
    fd_dir = f"/proc/{pid}/fd"
    try:
        real = os.path.realpath(path)
        for fd in os.listdir(fd_dir):
            try:
                if os.readlink(os.path.join(fd_dir, fd)) == real:
                    return True
            except OSError:
                continue
    except OSError:
        pass
    return False


def status(path: str, info: dict) -> tuple[str, str]:
    """("ok" | "failed" | "running" | "not-closed", words for it)."""
    end, h = info.get("end") or {}, info.get("header") or {}
    if end:
        ex = end.get("exit", "")
        state = end.get("state", "")
        by_argos = end.get("stopped_by_argos") == "yes"
        good = ex == "exit status 0" or by_argos or state in ("done", "stopped")
        if state in ("failed",):
            good = False
        words = ex + (" (stopped by Argos)" if by_argos else "") + (f", {state}" if state else "")
        return ("ok" if good else "failed"), words
    m = re.search(r"pid (\d+)", h.get("writer", ""))
    if (m and int(m.group(1)) == os.getpid() and is_open(path)) or (m and int(m.group(1)) != os.getpid() and _open_by(int(m.group(1)), path)):
        return "running", "still running"
    if h.get("boot_id") and boot_id() and h["boot_id"] != boot_id():
        return "not-closed", "never closed: the host rebooted or was reset while it ran"
    return "not-closed", "never closed: Argos stopped or crashed while it ran"


def list_logs(base: Optional[str] = None) -> dict:
    base = root() if base is None else base
    out: dict = {c: [] for c in CATEGORIES}
    if not base:
        return out
    for cat in CATEGORIES:
        folder = os.path.join(base, cat)
        try:
            names = sorted((x for x in os.listdir(folder) if NAME_RE.match(x)), reverse=True)
        except OSError:
            continue
        for name in names:
            path = os.path.join(folder, name)
            info = parse(path)
            h, e = info["header"], info["end"]
            st, words = status(path, info)
            try:
                started = float(h.get("started_unix") or 0) or os.path.getmtime(path)
            except (OSError, ValueError):
                started = 0
            try:
                ended = float(e.get("ended_unix")) if e.get("ended_unix") else None
            except ValueError:
                ended = None
            try:
                mtime = os.path.getmtime(path)
            except OSError:
                mtime = None
            out[cat].append({"category": cat, "name": name, "model": h.get("model", ""), "run": h.get("run", ""),
                             "started": started, "ended": ended, "last_write": mtime, "size": info.get("size", 0),
                             "status": st, "status_text": words, "exit": e.get("exit", ""), "gpus": h.get("gpus", ""),
                             "command": h.get("command", ""), "note": h.get("note", "")})
    return out


def file_path(category: str, name: str, base: Optional[str] = None) -> Optional[str]:
    """The file for a listed log, or None (a name from the URL never leaves its category folder)."""
    base = root() if base is None else base
    if not base or category not in CATEGORIES or not NAME_RE.match(name or ""):
        return None
    path = os.path.join(base, category, name)
    return path if os.path.isfile(path) else None


def read(path: str, tail_bytes: int = 0) -> str:
    with open(path, "rb") as f:
        if tail_bytes:
            f.seek(0, os.SEEK_END)
            size = f.tell()
            if size > tail_bytes:
                f.seek(size - tail_bytes)
                f.readline()  # start on a whole line
                head = b""
                # keep the header with a tail, so the viewer always says what the log is
                with open(path, "rb") as h:
                    for raw in h:
                        if not raw.startswith(b"#argos ") or len(head) > 16384:
                            break
                        head += raw
                        if raw.strip() == b"#argos ---":
                            break
                return (head + f"[... {size - tail_bytes:,} earlier bytes not shown: download for the whole log ...]\n".encode()
                        + f.read()).decode("utf-8", "replace")
            f.seek(0)
        return f.read().decode("utf-8", "replace")


__all__ = ["CATEGORIES", "LABELS", "RunLog", "open_run", "list_logs", "file_path", "read", "prune", "redact_command",
           "redact_env", "gpus", "exit_text", "off", "clear_markers", "watch_fsync", "sync_now", "root", "keep"]
