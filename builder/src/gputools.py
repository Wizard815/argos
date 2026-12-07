"""Where the GPU tools and toolkits are: Settings -> GPU tools.

Everything here falls back to what is on PATH, which is all most setups need. A machine with a custom
ROCm (a TheRock build for gfx906, say) or a second CUDA sets its folder once and every runner build and
every runner that starts uses it: its bin on PATH, its libraries on the loader path, ROCM_PATH / HIP_PATH
or CUDA_PATH set. The folder has to be visible inside the container, so a ROCm on the host is mounted
into Argos (a volume in docker-compose) and the mounted path goes here.
"""
from __future__ import annotations

import glob
import os
import re
import shlex
import shutil
import sys
import tempfile
from typing import Optional

_cfg: dict[str, str] = {"rocm_path": "", "cuda_path": "", "rocm_smi": "", "nvidia_smi": "", "smi_on": "auto"}
SMI_TOOLS = ("rocm-smi", "nvidia-smi")


def configure(values: dict) -> None:
    for k in _cfg:
        _cfg[k] = str((values or {}).get(k) or "").strip()
    _cfg["smi_on"] = _cfg["smi_on"] or "auto"


def local_tool(name: str) -> str:
    """The configured path for nvidia-smi / rocm-smi, else the one on PATH (with the toolkit's bin first), else "".
    Never the stand-in that runs it on a server."""
    key = {"nvidia-smi": "nvidia_smi", "rocm-smi": "rocm_smi"}.get(name)
    if key and _cfg[key] and os.path.exists(_cfg[key]):
        return _cfg[key]
    path = env().get("PATH") or ""
    if _remote["dir"]:
        sep = ";" if sys.platform == "win32" else ":"
        path = sep.join(p for p in path.split(sep) if os.path.abspath(p or ".") != os.path.abspath(_remote["dir"]))
    return shutil.which(name, path=path) or ""


def tool(name: str) -> str:
    """The nvidia-smi / rocm-smi to run: this container's own (local_tool), else the stand-in that runs the one on
    a server (sync_remote), else ""."""
    found = local_tool(name)
    if found:
        return found
    stand_in = os.path.join(_remote["dir"], name) if _remote["dir"] else ""
    if name in _remote["on"] and os.path.isfile(stand_in):
        return stand_in
    return ""


# ----- running rocm-smi / nvidia-smi on a server ---------------------------------------------------------------------
# Argos need not have the GPU tools itself: the llama.cpp container it already reaches over SSH usually has them. For
# each tool this writes a small shell script, the stand-in, into one folder (ARGOS_GPU_TOOLS_DIR, /data/gpu-tools/bin
# in the image). It runs the tool on the server and prints what it prints. The image puts that folder LAST on PATH for
# the engine and the builder alike, so a tool installed in Argos itself always wins, and the engine's readings (the
# Performance page, the VRAM pool) use the stand-in with no change of their own.
_remote: dict = {"dir": "", "on": {}}  # on: tool -> server name it runs on


def control_dir() -> str:
    """Where the stand-ins keep their shared SSH connection (ControlMaster socket). Not the stand-ins' own folder:
    that sits under /data, which is often a network or FUSE share (Unraid's /mnt/user is), and a Unix socket cannot
    live there - ssh then fails every call with "Failed to connect to new control master". The container's own temp
    folder always can. ARGOS_SSH_CONTROL_DIR overrides it."""
    return os.environ.get("ARGOS_SSH_CONTROL_DIR") or os.path.join(tempfile.gettempdir(), "argos-ssh-cm")


def stand_in_script(ssh_argv: list[str], program: str, socket_dir: str = "") -> str:
    """POSIX sh that runs program on the server with this script's own arguments, each quoted for the remote shell.
    With socket_dir, the script makes that folder first: a temp folder is empty again after a restart."""
    quoted = " ".join(shlex.quote(a) for a in ssh_argv)
    mkdir = f"mkdir -p -m 700 {shlex.quote(socket_dir)} 2>/dev/null\n" if socket_dir else ""
    return f"""#!/bin/sh
# Written by Argos (Settings -> GPU tools -> Run them on). Runs {program} on a server; edits are overwritten.
{mkdir}q=""
for a in "$@"; do
  q="$q '$(printf '%s' "$a" | sed "s/'/'\\\\\\\\''/g")'"
done
exec {quoted} {shlex.quote(shlex.quote(program))}"$q"
"""


def pick_server(name: str, servers: list[dict]) -> Optional[dict]:
    """The server that runs this tool for Argos, or None: "here" never; a server's name that one when Check found the
    tool there; "auto" only when Argos has none of its own, the first connected server that has it."""
    want = _cfg.get("smi_on") or "auto"
    if want == "here":
        return None
    found = next((s for s in servers if s.get("kind") != "local" and s.get("status") == "connected"
                  and want in ("auto", s.get("name")) and ((s.get("engines") or {}).get("smi") or {}).get(name)), None)
    if found and want == "auto" and local_tool(name):
        return None
    return found


def sync_remote(servers, folder: str) -> dict:
    """Write or remove the stand-ins in folder for the servers' current Check results. Returns {tool: server name}."""
    _remote["dir"] = folder
    on: dict = {}
    if not folder:
        _remote["on"] = on
        return on
    rows = servers.store.list_servers()
    for name in SMI_TOOLS:
        path = os.path.join(folder, name)
        s = pick_server(name, rows)
        if s is None or not servers.has_key(s["id"]):
            if os.path.isfile(path):
                os.remove(path)
            continue
        os.makedirs(folder, exist_ok=True)
        sockets = control_dir()
        script = stand_in_script(servers.command_argv(s, control_dir=sockets), s["engines"]["smi"][name], sockets)
        tmp = path + ".tmp"
        with open(tmp, "w", encoding="utf-8", newline="\n") as f:
            f.write(script)
        os.chmod(tmp, 0o755)
        os.replace(tmp, path)
        on[name] = s["name"]
    _remote["on"] = on
    return on


def resync(servers) -> None:
    """sync_remote again into the same folder, after a Check or a settings change; quiet when it cannot write."""
    if _remote["dir"]:
        try:
            sync_remote(servers, _remote["dir"])
        except OSError:
            pass


def is_stand_in(path: str) -> bool:
    """Whether path is one of the stand-ins that run a tool on a server."""
    return bool(_remote["dir"] and path) and os.path.dirname(os.path.abspath(path)) == os.path.abspath(_remote["dir"])


def runs_on(name: str) -> str:
    """The server a tool runs on through its stand-in, "" when it runs here or not at all."""
    return "" if local_tool(name) else _remote["on"].get(name, "")


def env(base: dict | None = None, device: str = "") -> dict:
    """os.environ (or base) with the configured ROCm / CUDA in front. device limits it to that one toolkit."""
    out = dict(os.environ if base is None else base)
    sep = ";" if sys.platform == "win32" else ":"

    def prepend(var: str, *paths: str) -> None:
        have = [p for p in paths if p and os.path.isdir(p)]
        if have:
            out[var] = sep.join(have + ([out[var]] if out.get(var) else []))

    rocm, cuda = _cfg["rocm_path"], _cfg["cuda_path"]
    if rocm and device in ("", "rocm"):
        out["ROCM_PATH"] = out["HIP_PATH"] = rocm
        prepend("PATH", os.path.join(rocm, "bin"), os.path.join(rocm, "llvm", "bin"), os.path.join(rocm, "lib", "llvm", "bin"))
        prepend("LD_LIBRARY_PATH", os.path.join(rocm, "lib"), os.path.join(rocm, "lib64"))
    if cuda and device in ("", "cuda"):
        out["CUDA_PATH"] = out["CUDA_HOME"] = cuda
        prepend("PATH", os.path.join(cuda, "bin"))
        prepend("LD_LIBRARY_PATH", os.path.join(cuda, "lib64"), os.path.join(cuda, "lib"))
    return out


def run_env(device: str) -> list[str]:
    """The KEY=VALUE lines a runner's engine entry needs so it finds the configured toolkit's libraries."""
    if device not in ("rocm", "cuda") or not _cfg["rocm_path" if device == "rocm" else "cuda_path"]:
        return []
    # not PATH: the engine adds these to the container's own environment, and a PATH here would replace that
    e = env(None, device)
    return [f"{k}={e[k]}" for k in ("ROCM_PATH", "HIP_PATH", "CUDA_PATH", "CUDA_HOME", "LD_LIBRARY_PATH") if e.get(k)]


def status() -> dict:
    """What the GPU tools section shows: each path, whether it exists, and what would be used."""
    def where(p: str) -> dict:
        return {"path": p, "exists": bool(p) and os.path.exists(p)}
    return {**{k: where(v) for k, v in _cfg.items() if k != "smi_on"},
            "smi_on": _cfg["smi_on"], "runs_on": {t: runs_on(t) for t in SMI_TOOLS},
            "using": {"rocm-smi": tool("rocm-smi"), "nvidia-smi": tool("nvidia-smi"),
                      "hipconfig": rocm_compiler(),
                      "nvcc": shutil.which("nvcc", path=env().get("PATH")) or "",
                      "cmake": shutil.which("cmake") or "", "git": shutil.which("git") or "",
                      "c++": shutil.which("c++") or shutil.which("g++") or shutil.which("clang++") or ""}}


# ----- finding a ROCm, and what it can do -----------------------------------------------------------------------
# A ROCm is a folder with bin/ and lib/. Where its compiler is depends on how it was made: AMD's packages put clang in
# llvm/bin, TheRock builds (the gfx906 ones) in lib/llvm/bin. A runtime-only ROCm (what an image that only runs
# llama.cpp needs) has no compiler at all: it can run a build, not make one.
ROCM_GLOBS = ("/opt/rocm*", "/opt/*rocm*", "/opt/therock*", "/usr/local/rocm*", "/app/rocm*", "/data/rocm*",
              "/mnt/*/rocm*", "/host/opt/rocm*")


def rocm_clang(root: str) -> str:
    """ROCm's own clang under root, "" when it has none."""
    for rel in ("llvm/bin/clang", "lib/llvm/bin/clang", "bin/amdclang"):
        p = os.path.join(root, rel)
        if os.path.isfile(p) and os.access(p, os.X_OK):
            return p
    return ""


def rocm_compiler() -> str:
    """The ROCm compiler a build would use: hipconfig / hipcc on PATH (with the configured ROCm first), else the
    configured ROCm's clang. "" when there is none."""
    path = env().get("PATH")
    for name in ("hipconfig", "hipcc"):
        found = shutil.which(name, path=path)
        if found:
            return found
    return rocm_clang(_cfg["rocm_path"]) if _cfg["rocm_path"] else ""


def describe_rocm(root: str) -> dict:
    """What one ROCm folder has: its version, a compiler, rocm-smi / amd-smi, and the GPU architectures its math
    libraries were built for (rocBLAS's Tensile files name them)."""
    def has(rel: str) -> str:
        p = os.path.join(root, rel)
        return p if os.path.exists(p) else ""
    version = ""
    for rel in (".info/version", ".info/version-dev", "share/doc/rocm/version"):
        try:
            version = open(os.path.join(root, rel), encoding="utf-8").read().strip().splitlines()[0]
            break
        except (OSError, IndexError):
            continue
    archs = sorted({m for f in glob.glob(os.path.join(root, "lib", "rocblas", "library", "*gfx*"))
                    for m in re.findall(r"gfx\d+[a-z]?", os.path.basename(f))})
    clang = rocm_clang(root)
    hip = has("bin/hipconfig") or has("bin/hipcc")
    return {"path": root, "version": version, "compiler": clang or hip, "hipconfig": has("bin/hipconfig"),
            "hipcc": has("bin/hipcc"), "clang": clang, "rocm_smi": has("bin/rocm-smi"), "amd_smi": has("bin/amd-smi"),
            "archs": archs, "can_build": bool(clang or hip), "configured": os.path.realpath(root) == os.path.realpath(_cfg["rocm_path"] or "/nonexistent")}


def find_rocm(extra: tuple[str, ...] = ()) -> list[dict]:
    """Every ROCm folder Argos can see: the usual places, ROCM_PATH / HIP_PATH, what hipconfig reports, and the
    configured one. Each described by describe_rocm, the ones that can build first."""
    seen, out = set(), []
    candidates = [p for g in ROCM_GLOBS + tuple(extra) for p in sorted(glob.glob(g))]
    candidates += [os.environ.get("ROCM_PATH", ""), os.environ.get("HIP_PATH", ""), _cfg["rocm_path"]]
    for root in candidates:
        if not root or not os.path.isdir(root):
            continue
        real = os.path.realpath(root)
        if real in seen or not (os.path.isdir(os.path.join(root, "bin")) and os.path.isdir(os.path.join(root, "lib"))):
            continue
        seen.add(real)
        out.append(describe_rocm(root))
    return sorted(out, key=lambda r: (not r["can_build"], not r["configured"], r["path"]))
