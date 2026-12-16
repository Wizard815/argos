"""Read a model file that lives only on a GPU node (argos-node).

The VRAM estimate needs two things the local disk cannot give for a node-only model:
how big the file is, and its GGUF header. Sizes come from the inventory the nodes
already push to the engine (``GET /api/nodes/files``). The header is fetched with
``dd`` over the node's SSH route -- the same key the remote-llama wrapper uses --
because argos-node serves no byte range of its own: its mux is /health, /node/info,
/node/run, /node/rpc and /node/proxy only.

When argos-node grows a byte-range endpoint, replace ``_fetch`` with a call to it
through the engine (nodes.Registry already holds each node's URL and the shared
token). Nothing else in this module changes, and no caller changes at all.
"""
from __future__ import annotations

import os
import shlex
import subprocess
import time
from typing import Optional

# Enough for the metadata block and the tensor index that follows it; the tensor data
# itself is never read. read_arch stops at the tokenizer's arrays, so it needs far less.
PREFIX_MIB = max(1, int(os.environ.get("ARGOS_NODE_HEADER_MIB") or 24))
KEY = os.environ.get("REMOTE_SSH_KEY") or "/run/secrets/argos_ssh_key"
USER = os.environ.get("ARGOS_NODE_SSH_USER") or "root"
PORT = os.environ.get("ARGOS_NODE_SSH_PORT") or "2222"
KNOWN = os.environ.get("ARGOS_NODE_SSH_KNOWN_HOSTS") or "/tmp/argos-node-known-hosts"

_INV_TTL = 30.0    # how long the node inventory is reused
_FAIL_TTL = 120.0  # how long a failed read is remembered, so one render does not retry it
_inv: dict = {"at": 0.0, "by_name": {}, "hosts": []}
_headers: dict = {}
_fails: dict = {}


def _engine_url() -> str:
    """Where to ask for the node inventory: the builder setting, else the engine beside us.

    The entrypoint runs the engine and this builder in one container, so the loopback
    address is right whenever there is no request to read the setting from.
    """
    try:
        from .web import ctx
        url = (ctx().settings.get("integrations") or {}).get("engine_url") or ""
    except Exception:  # noqa: BLE001 - called outside a request
        url = ""
    return url or os.environ.get("ARGOS_ENGINE_URL") or "http://127.0.0.1:8081"


def _ssh_targets(url: str) -> list[str]:
    """The hosts to try, in order: the override, else the host each online node reports."""
    over = os.environ.get("ARGOS_NODE_SSH") or ""
    if over.strip():
        return [h.strip() for h in over.split(",") if h.strip()]
    hosts: list[str] = []
    try:
        from .integrations import engine_api
        for n in (engine_api.nodes(url, timeout=3.0).get("nodes") or []):
            if not n.get("online") or n.get("disabled"):
                continue
            u = str(n.get("url") or "")
            host = u.split("//", 1)[-1].split("/", 1)[0].split(":", 1)[0]
            if host and host not in hosts:
                hosts.append(host)
    except Exception:  # noqa: BLE001 - no nodes, no remote read
        return []
    return hosts


def _inventory() -> dict:
    """``basename -> bytes`` for every GGUF the online nodes have, with the hosts to read from."""
    now = time.time()
    if now - _inv["at"] < _INV_TTL:
        return _inv["by_name"]
    url, by_name = _engine_url(), {}
    if url:
        try:
            from .integrations import engine_api
            for n in engine_api.node_files(url, timeout=3.0):
                if not n.get("online") or n.get("disabled"):
                    continue
                for f in n.get("files") or []:
                    p = str(f.get("path") or "")
                    if p.lower().endswith(".gguf"):
                        by_name.setdefault(os.path.basename(p).lower(), int(f.get("bytes") or 0))
        except Exception:  # noqa: BLE001 - the estimate just stays local
            by_name = {}
        if by_name and not _inv["hosts"]:
            _inv["hosts"] = _ssh_targets(url)
    _inv["at"], _inv["by_name"] = now, by_name
    return by_name


def size(path: str) -> int:
    """What a node says this file weighs, 0 when no node has it. Matched by name, as the engine does."""
    return int(_inventory().get(os.path.basename(path or "").lower(), 0))


def _fetch(path: str, host: str) -> Optional[bytes]:
    """The first PREFIX_MIB of the file, read on the node itself."""
    cmd = ["ssh", "-i", KEY, "-p", str(PORT), "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=accept-new",
           "-o", f"UserKnownHostsFile={KNOWN}", "-o", "ConnectTimeout=5", f"{USER}@{host}",
           f"dd if={shlex.quote(path)} bs=1M count={PREFIX_MIB} status=none"]
    try:
        p = subprocess.run(cmd, capture_output=True, timeout=60, check=False)
    except (OSError, subprocess.SubprocessError):
        return None
    out = p.stdout or b""
    return out if len(out) >= 4 and out[:4] == b"GGUF" else None


def header(path: str) -> Optional[bytes]:
    """The GGUF header of a file that is only on a node, or None. Cached per path and size."""
    if not path or not path.lower().endswith(".gguf"):
        return None
    n = size(path)
    if not n:
        return None
    key = (path, n)
    if key in _headers:
        return _headers[key]
    if time.time() - _fails.get(key, 0.0) < _FAIL_TTL:
        return None
    if not os.path.isfile(KEY):
        _fails[key] = time.time()
        return None
    for host in (_inv["hosts"] or _ssh_targets(_engine_url())):
        data = _fetch(path, host)
        if data:
            _headers[key] = data
            return data
    _fails[key] = time.time()
    return None


def install() -> None:
    """Let the GGUF reader fall back to a node for a file that is not on this host."""
    from . import gguf
    gguf.REMOTE_READER = header
    gguf.REMOTE_SIZE = size
