"""The models the Schedule view lists, each with a size estimate.

A row is anything Argos can load: a GGUF in the library (its modelscan id)
or a saved profile (``<model-id>--<label>``, how the Odysseus integration names
variants). Every profile is its own row because its context size and cache type
change how much VRAM it takes.
"""
from __future__ import annotations

import os
import re
from typing import Optional

from .command import parse_command
from .cookbook import variant_id
from .gguf import read_arch
from .library import SHARD, prefab_command
from .scheduler import CACHE_BYTES, CUSTOM_CACHE, GIB, KV_COMPARE, cache_bytes, effective_size, estimate_gib, kv_gib

_cache: dict[tuple, object] = {}


def _mtime(path: str) -> float:
    try:
        return os.path.getmtime(path)
    except OSError:
        return 0.0


from .remote_gguf import install as _install_node_reader

_install_node_reader()


def file_bytes(path: str) -> int:
    """Size of a model file; every shard of a split GGUF is counted.

    A file that is only on a GPU node is counted from the node inventory; 0 when nobody has it.
    """
    m = SHARD.search(path)
    paths = [path]
    if m:
        total = int(m.group(2))
        paths = [SHARD.sub(f"-{i:05d}-of-{m.group(2)}.gguf", path) for i in range(1, total + 1)]
    try:
        return sum(os.path.getsize(p) for p in paths)
    except OSError:
        pass
    # not here: what the GPU nodes say each shard weighs, so a node-only model still estimates
    from .remote_gguf import size as node_size
    return sum(node_size(p) for p in paths)


def arch_of(path: str) -> Optional[dict]:
    """GGUF header facts, cached until the file changes (a header read over a network share is not free)."""
    key = ("arch", path, _mtime(path))
    if key not in _cache:
        _cache[key] = read_arch(path)
    return _cache[key]  # type: ignore[return-value]


CTX_COMPARE = (8192, 32768, 65536, 131072, 262144)
ROPE_CTX = 1048576  # the context the Builder's RoPE (YaRN) switch stretches a model to
# the columns past the trained context, up to ROPE_CTX: what stretching it part of the way costs
ROPE_STEPS = (262144, 393216, 524288, 786432, ROPE_CTX)


def moe_cpu_bytes(cmd, path: str) -> int:
    """Expert weights this command keeps in system RAM (--cpu-moe: all; --n-cpu-moe N: the first N layers)."""
    if not path.lower().endswith(".gguf"):
        return 0
    n = cmd.get("n-cpu-moe")
    if not cmd.has("cpu-moe") and not (n and str(n).strip().isdigit() and int(n) > 0):
        return 0
    from .gguf import cpu_expert_bytes, read_moe
    moe = read_moe(path)
    if not moe:
        return 0
    return moe["expert_total"] if cmd.has("cpu-moe") else cpu_expert_bytes(moe, int(n))


def override_cpu_bytes(cmd, path: str) -> int:
    """Weights that ``-ot <pattern>=CPU`` keeps in system RAM, so they are not VRAM.

    The pattern is a regular expression over tensor names, as llama.cpp reads it.
    """
    pats = []  # (pattern, on the CPU), from every -ot of the command; the first one that matches a tensor decides
    for a in cmd.args:
        for piece in str(a.value or "").split(",") if a.name == "override-tensor" else ():
            name, _, buf = piece.rpartition("=")
            if name.strip():
                pats.append((name.strip(), buf.strip().upper().startswith("CPU")))
    if not any(cpu for _, cpu in pats):
        return 0
    import struct
    from .gguf import _parts, _tensor_sizes
    total = 0
    try:
        for p in _parts(path):
            for name, size in _tensor_sizes(p) or []:
                if next((cpu for pat, cpu in pats if re.search(pat, name)), False):
                    total += size
    except (OSError, ValueError, struct.error, re.error):
        return 0
    return total


def command_arch(arch: Optional[dict], cmd) -> Optional[dict]:
    """The model's layout as this command runs it: --swa-full gives the sliding-window layers the whole context."""
    return {**arch, "swa_layers": 0} if arch and cmd is not None and cmd.has("swa-full") else arch


def vram_extras(s: dict) -> tuple:
    """The extra files a command puts in VRAM: the vision projector, and the draft model
    unless it runs on the CPU (--spec-draft-device none or -ngld 0)."""
    return (s.get("mmproj"), None if s.get("draft_on_cpu") else s.get("model_draft"))


def estimate_command(command: str, compare: bool = False, measured: Optional[dict] = None) -> dict:
    """What a launch command needs in VRAM: model file + KV cache + buffers.

    With ``compare``, also the KV cache alone for each cache type at a few context lengths, so the
    builder can show "q8_0 at 128K is X GiB, turbo3 is Y".
    """
    try:
        parsed = parse_command(command)
        s = parsed.summary()
    except ValueError as exc:
        return {"ok": False, "error": str(exc)}
    path = s.get("model") or ""
    weights = file_bytes(path) if path.lower().endswith(".gguf") else 0
    if not weights:
        return {"ok": False, "error": f"model file not found: {path}" if path else "no --model in the command", "path": path}
    extra = sum(file_bytes(p) for p in vram_extras(s) if p)
    arch = command_arch(arch_of(path), parsed)
    ctx = s.get("ctx_size") or (arch or {}).get("train_ctx") or 4096
    ck, cv = s.get("cache_type_k") or "", s.get("cache_type_v") or ""
    out = {"ok": True, "path": path, "ctx": ctx, "cache_k": ck or "f16", "cache_v": cv or ck or "f16",
           "train_ctx": (arch or {}).get("train_ctx"), "extra_gib": round(extra / GIB, 2),
           "layout": layer_layout(arch, ck, cv),
           **estimate_gib(weights, arch, ctx, ck, cv, extra, moe_cpu_bytes(parsed, path) + override_cpu_bytes(parsed, path))}
    # how the context splits between chats: --parallel N gives each slot ctx / N of its own; with
    # --kv-unified (or no --parallel) the slots share it and one chat may use all of it
    out.update(chat_split(ctx, s.get("parallel"), s.get("kv_unified")))
    if compare and arch:
        train = (arch or {}).get("train_ctx") or 0
        ctxs = sorted({*(c for c in CTX_COMPARE if c <= max(ctx, train or ctx)), ctx})
        if train:
            # a model trained past the last compare column gets its own columns, up to its
            # native length: 1M native showed nothing past 256K, because the columns beyond
            # that were only ever added as the cost of stretching a shorter model
            ctxs = sorted({*ctxs, *(c for c in ROPE_STEPS if c <= train)})
        if train and train < ROPE_CTX:
            # columns past what the model was trained on (384K, 512K, 768K, 1M): the cost of stretching it
            ctxs = sorted({*ctxs, *(c for c in ROPE_STEPS if c > train)})
            out["rope_ctx"] = ROPE_CTX
        types = list(dict.fromkeys([*KV_COMPARE, *CUSTOM_CACHE, *(t for t in (ck, cv) if t)]))
        out["compare"] = {"ctx": ctxs, "types": [{"type": t, "kv_gib": [kv_gib(arch, c, t, t) for c in ctxs]} for t in types]}
    # a load that really happened replaces the guess: the plan records what the GPU gained each time this
    # exact profile loaded cleanly (and forgets it when the profile's command changes)
    if measured and measured.get("gib"):
        out["estimate_gib"] = out["gib"]
        out["gib"] = measured["gib"]
        out["measured"] = {"gib": measured["gib"], "at": measured.get("at"), "per_card": measured.get("per_card")}
    return out


def layer_layout(arch: Optional[dict], cache_k: str = "", cache_v: str = "") -> Optional[dict]:
    """How the model's layers use the KV cache, from its header: fixed by the model, not by the command.

    ``full_layers`` keep every token of a chat (the cache grows with -c); ``swa_layers`` keep only the last
    ``swa_window`` tokens; ``no_cache_layers`` (linear / recurrent layers of hybrid models, Qwen3.5/3.6,
    Granite 4) keep a fixed-size state and no KV cache at all. ``kv_per_token_kib`` is what one more token
    of context costs across the full layers at the command's cache type.
    """
    if not arch:
        return None
    layers, attn = int(arch["layers"]), int(arch["attn_layers"])
    swa = min(int(arch.get("swa_layers") or 0), attn)
    full = attn - swa
    bk = cache_bytes(cache_k or "f16") or CACHE_BYTES["q8_0"]
    bv = cache_bytes(cache_v or cache_k or "f16") or CACHE_BYTES["q8_0"]
    per_layer_token = arch["kv_heads"] * (arch["key_len"] * bk + arch["value_len"] * bv)
    return {"arch": arch.get("arch") or "", "layers": layers, "full_layers": full, "swa_layers": swa,
            "swa_window": int(arch.get("swa_window") or 0), "no_cache_layers": max(layers - attn, 0),
            "kv_heads": int(arch["kv_heads"]), "train_ctx": int(arch.get("train_ctx") or 0),
            "kv_per_token_kib": round(full * per_layer_token / 1024, 1)}


def chat_split(ctx: int, parallel: Optional[int], unified: bool) -> dict:
    """{"parallel", "kv_unified", "per_chat_ctx", "shared"}: how many chats at once and the context each one gets.

    llama-server gives each of its --parallel slots ctx / N tokens of its own unless the cache is unified, in
    which case every chat can grow to the whole ctx (sharing it). RoPE stretching matters only when one chat's
    own context is past what the model was trained on, not the total."""
    n = parallel if parallel and parallel > 0 else 1
    shared = bool(unified) or not parallel
    return {"parallel": n if parallel else None, "kv_unified": bool(unified), "shared": shared and n > 1,
            "per_chat_ctx": ctx if shared or n <= 1 else ctx // n}


def _row(row_id: str, name: str, kind: str, command: str, plan: dict, known: Optional[set[str]],
         extra: dict) -> tuple[dict, str]:
    try:
        parsed = parse_command(command)
        s = parsed.summary()
    except ValueError:
        parsed, s = None, {}
    path = s.get("model") or ""
    weights = file_bytes(path) if path.lower().endswith(".gguf") else 0
    extra_bytes = sum(file_bytes(p) for p in vram_extras(s) if p)
    arch = command_arch(arch_of(path), parsed) if weights else None
    ctx = s.get("ctx_size") or (arch or {}).get("train_ctx") or 4096
    est = estimate_gib(weights, arch, ctx, s.get("cache_type_k") or "", s.get("cache_type_v") or "",
                       extra_bytes, moe_cpu_bytes(parsed, path) + override_cpu_bytes(parsed, path) if parsed else 0) if weights else None
    size, source = effective_size(plan, row_id, est["gib"] if est else 0.0)
    row = {
        "id": row_id, "name": name, "kind": kind, "path": path, "ctx": ctx,
        "cache_k": s.get("cache_type_k") or "", "cache_v": s.get("cache_type_v") or "",
        "file_gib": round(weights / GIB, 2), "estimate": est,
        # a .gguf the command names that is not on disk: the model cannot start, and it has no size
        "missing": bool(path.lower().endswith(".gguf") and not weights), "plan_gib": plan["sizes"].get(row_id),
        "measured": plan["measured"].get(row_id), "effective_gib": round(size, 2), "source": source,
        "persistent": row_id in plan["persistent"], "known": None if known is None else row_id in known,
        **extra,
    }
    return row, command


def build_rows(library: list[dict], presets: list[dict], plan: dict, prefab: dict,
               known: Optional[set[str]] = None) -> tuple[list[dict], dict[str, str]]:
    """Rows and the launch command for each (what Measure launches)."""
    rows: list[dict] = []
    commands: dict[str, str] = {}
    seen: set[str] = set()
    for pr in presets:
        vid = variant_id(pr)
        if not vid or vid in seen:
            continue
        seen.add(vid)
        fields = pr.get("fields") or {}
        base = re.sub(r"--.*$", "", vid)
        row, cmd = _row(vid, pr.get("label") or vid, "profile", pr.get("cmd") or "", plan, known,
                        {"base_id": base, "profile_id": fields.get("profile_id") or "",
                         "origin": "argos" if fields.get("source") in ("argos", "profilebuilder") else "odysseus",
                         "model_kind": "profile"})
        rows.append(row)
        commands[vid] = cmd
    for m in library:
        if m["id"] in seen:
            continue
        seen.add(m["id"])
        cmd = prefab_command(m, prefab).to_string()
        row, cmd = _row(m["id"], m["name"], "model", cmd, plan, known,
                        {"base_id": m["id"], "profile_id": "", "origin": "library", "model_kind": m.get("kind", "chat")})
        rows.append(row)
        commands[m["id"]] = cmd
    return rows, commands


def plan_sizes(rows: list[dict]) -> dict[str, float]:
    """id -> GiB for every row that has a size, which is what the plan exports."""
    return {r["id"]: r["effective_gib"] for r in rows if r["effective_gib"] > 0}


__all__ = ["build_rows", "plan_sizes", "file_bytes", "arch_of"]
