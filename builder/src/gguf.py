"""Read the few GGUF header fields needed to estimate KV-cache size.

Only the metadata block is parsed, and parsing stops as soon as every field we
want has been seen, so a multi-gigabyte model on a network share costs a few
kilobytes of reads. Anything unreadable returns ``None`` and the caller falls
back to a rougher estimate.
"""
from __future__ import annotations

import contextlib
import mmap
import struct
from typing import Optional

MAGIC = b"GGUF"

# A reader for a model file that is not on this host: it is given the file's path and
# returns its GGUF header, or None. remote_gguf sets it so the estimate works for a
# model that only a GPU node has; left None, every read here is local as before.
REMOTE_READER = None

# What a node says a file weighs, for the caches that key on a file's size. Set with
# REMOTE_READER; None keeps every size local.
REMOTE_SIZE = None


def _file_size(p: str) -> int:
    """The real size of the file: from disk here, else what the node says; 0 when nobody has it."""
    try:
        return _os.path.getsize(p)
    except OSError:
        return int(REMOTE_SIZE(p) or 0) if REMOTE_SIZE else 0


def _stamp(p: str) -> tuple:
    """What identifies a file for a cache: its time and size here, else its size on the node."""
    try:
        return (p, _os.path.getmtime(p), _os.path.getsize(p))
    except OSError:
        n = REMOTE_SIZE(p) if REMOTE_SIZE else 0
        if not n:
            raise
        return (p, 0.0, n)


@contextlib.contextmanager
def _buffer(path: str):
    """The bytes to parse: the whole file when it is here, else the header a node sends back."""
    try:
        f = open(path, "rb")
    except OSError:
        data = REMOTE_READER(path) if REMOTE_READER else None
        if data is None:
            raise
        yield data
        return
    try:
        with mmap.mmap(f.fileno(), 0, access=mmap.ACCESS_READ) as buf:
            yield buf
    finally:
        f.close()


# value type -> (struct format, size); strings and arrays are handled separately
_SCALARS = {0: ("<B", 1), 1: ("<b", 1), 2: ("<H", 2), 3: ("<h", 2), 4: ("<I", 4), 5: ("<i", 4),
            6: ("<f", 4), 7: ("<?", 1), 10: ("<Q", 8), 11: ("<q", 8), 12: ("<d", 8)}
_STRING, _ARRAY = 8, 9

# arch-specific keys we care about, as suffixes after "<arch>."
_WANT = ("block_count", "attention.head_count", "attention.head_count_kv", "attention.key_length",
         "attention.value_length", "embedding_length", "full_attention_interval", "context_length",
         "attention.sliding_window", "attention.sliding_window_pattern", "expert_count")


_NEEDED = ("block_count", "attention.head_count", "embedding_length")


class _Reader:
    def __init__(self, buf):
        self.buf, self.pos = buf, 0

    def take(self, fmt: str, size: int):
        (v,) = struct.unpack_from(fmt, self.buf, self.pos)
        self.pos += size
        return v

    def string(self) -> str:
        n = self.take("<Q", 8)
        if n > 1 << 24:
            raise ValueError("string too long")
        s = bytes(self.buf[self.pos:self.pos + n]).decode("utf-8", "replace")
        self.pos += n
        return s

    def skip_value(self, vtype: int) -> None:
        if vtype in _SCALARS:
            self.pos += _SCALARS[vtype][1]
        elif vtype == _STRING:
            n = self.take("<Q", 8)
            self.pos += n
        elif vtype == _ARRAY:
            etype, count = self.take("<I", 4), self.take("<Q", 8)
            if etype in _SCALARS:
                self.pos += _SCALARS[etype][1] * count
            else:
                for _ in range(count):
                    self.skip_value(etype)
        else:
            raise ValueError(f"unknown value type {vtype}")

    def value(self, vtype: int):
        if vtype in _SCALARS:
            fmt, size = _SCALARS[vtype]
            return self.take(fmt, size)
        if vtype == _STRING:
            return self.string()
        if vtype == _ARRAY:
            etype, count = self.take("<I", 4), self.take("<Q", 8)
            if etype in _SCALARS and count <= 4096:  # per-layer head counts and the like
                fmt, size = _SCALARS[etype]
                return [self.take(fmt, size) for _ in range(count)]
            if etype in _SCALARS:
                self.pos += _SCALARS[etype][1] * count
            else:
                for _ in range(count):
                    self.skip_value(etype)
            return None
        self.skip_value(vtype)
        return None


def read_arch(path: str) -> Optional[dict]:
    """``{"arch", "layers", "heads", "kv_heads", "key_len", "value_len", "attn_layers", "train_ctx", "experts", "ftype"}`` or None.

    ``ftype`` is llama.cpp's ``general.file_type`` (the quant written into the file), or None.

    ``experts`` is how many experts each MoE layer has, 0 for a dense model.

    ``attn_layers`` is the number of layers that keep a KV cache: all of them, or
    one in ``full_attention_interval`` for hybrid models that mix in linear layers.
    """
    try:
        with _buffer(path) as buf:
            if bytes(buf[:4]) != MAGIC:
                return None
            rd = _Reader(buf)
            rd.pos = 4
            version = rd.take("<I", 4)
            if version < 2:
                return None
            rd.take("<Q", 8)  # tensor count
            n_kv = rd.take("<Q", 8)
            arch, found, ftype = "", {}, None
            for _ in range(n_kv):
                key = rd.string()
                vtype = rd.take("<I", 4)
                if key == "general.architecture":
                    arch = rd.value(vtype) or ""
                    continue
                if key == "general.file_type":
                    ftype = rd.value(vtype)
                    continue
                # The architecture keys come before the tokenizer's huge arrays.
                # Once we are at the tokenizer with what we need, stop reading.
                if key.startswith("tokenizer.") and all(k in found for k in _NEEDED):
                    break
                suffix = key[len(arch) + 1:] if arch and key.startswith(arch + ".") else None
                if suffix in _WANT:
                    found[suffix] = rd.value(vtype)
                else:
                    rd.skip_value(vtype)
    except (OSError, ValueError, struct.error):
        return None
    out = _summarize(arch, found)
    if out is not None:
        out["ftype"] = int(ftype) if isinstance(ftype, int) else None
    return out


def read_decision_type(path: str) -> str:
    """A llama.cpp decision model's ``<arch>.decision.type`` ("openjev", "lev", "kev", "laya", ...), "" for any
    other model. Decision models answer POST /v1/systemone (classify, score, choose)."""
    try:
        with _buffer(path) as buf:
            if bytes(buf[:4]) != MAGIC:
                return ""
            rd = _Reader(buf)
            rd.pos = 4
            if rd.take("<I", 4) < 2:
                return ""
            rd.take("<Q", 8)
            for _ in range(rd.take("<Q", 8)):
                key, vtype = rd.string(), rd.take("<I", 4)
                if key.endswith(".decision.type"):
                    v = rd.value(vtype)
                    return str(v or "decision") if not isinstance(v, int) else f"type-{v}"
                if key.startswith("tokenizer."):
                    return ""
                rd.skip_value(vtype)
    except (OSError, ValueError, struct.error):
        pass
    return ""


def read_architecture(path: str) -> str:
    """Only ``general.architecture`` ("llama", "clip" for a projector), "" for a missing or unreadable file."""
    try:
        with _buffer(path) as buf:
            if bytes(buf[:4]) != MAGIC:
                return ""
            rd = _Reader(buf)
            rd.pos = 4
            if rd.take("<I", 4) < 2:
                return ""
            rd.take("<Q", 8)
            for _ in range(rd.take("<Q", 8)):
                key, vtype = rd.string(), rd.take("<I", 4)
                if key == "general.architecture":
                    return str(rd.value(vtype) or "")
                if key.startswith("tokenizer."):
                    return ""
                rd.skip_value(vtype)
    except (OSError, ValueError, struct.error):
        pass
    return ""


# general.* text a LoRA adapter's header may carry: what it is, what it was made from, where it came from
_ADAPTER_TEXT = ("general.name", "general.basename", "general.finetune", "general.description", "general.size_label",
                 "general.license", "general.author", "general.organization", "general.url",
                 "general.source.url", "general.source.huggingface.repository", "general.repo_url")


def read_adapter(path: str) -> Optional[dict]:
    """A LoRA adapter's header: ``{"type", "arch", "alpha", "base_models", "tags", "invocation", **general text}``, or
    None for a file that is not an adapter (``general.type`` is "adapter", as llama.cpp's convert_lora_to_gguf.py
    writes it). ``base_models`` is [{"name", "organization", "repo_url"}] from ``general.base_model.N.*``.
    ``invocation`` is True for an activated LoRA (aLoRA), which turns on only after its trigger tokens."""
    try:
        with _buffer(path) as buf:
            if bytes(buf[:4]) != MAGIC:
                return None
            rd = _Reader(buf)
            rd.pos = 4
            if rd.take("<I", 4) < 2:
                return None
            rd.take("<Q", 8)
            out: dict = {"type": "", "arch": "", "alpha": None, "base_models": [], "tags": [], "invocation": False}
            general_type, bases = "", {}
            for _ in range(min(rd.take("<Q", 8), 10000)):
                key, vtype = rd.string(), rd.take("<I", 4)
                if key.startswith("tokenizer."):
                    if general_type != "adapter":
                        return None  # a model: adapters carry no tokenizer
                    rd.skip_value(vtype)
                elif key == "general.type":
                    general_type = str(rd.value(vtype) or "")
                    if general_type != "adapter":
                        return None  # "model", "mmproj", ...: written near the top, so a model costs a few reads
                elif key == "general.architecture":
                    out["arch"] = str(rd.value(vtype) or "")
                elif key == "adapter.type":
                    out["type"] = str(rd.value(vtype) or "")
                elif key == "adapter.lora.alpha":
                    v = rd.value(vtype)
                    out["alpha"] = round(float(v), 4) if isinstance(v, (int, float)) else None
                elif key.startswith("adapter.alora."):
                    out["invocation"] = True
                    rd.skip_value(vtype)
                elif key == "general.tags" and vtype == _ARRAY:
                    etype, count = rd.take("<I", 4), rd.take("<Q", 8)
                    if etype == _STRING and count <= 256:
                        out["tags"] = [rd.string() for _ in range(count)]
                    else:
                        for _ in range(count):
                            rd.skip_value(etype)
                elif key.startswith("general.base_model.") and key.count(".") == 3:
                    _, _, n, field = key.split(".")
                    v = rd.value(vtype)
                    if n.isdigit() and field in ("name", "organization", "repo_url") and isinstance(v, str):
                        bases.setdefault(int(n), {})[field] = v
                elif key in _ADAPTER_TEXT and vtype == _STRING:
                    out[key.split(".", 1)[1].replace(".", "_")] = rd.string()
                else:
                    rd.skip_value(vtype)
    except (OSError, ValueError, struct.error):
        return None
    if general_type != "adapter":
        return None
    out["type"] = out["type"] or "lora"
    out["base_models"] = [bases[i] for i in sorted(bases)]
    return out


def read_base_repos(path: str) -> list[str]:
    """The Hugging Face repos a model says it was made from (``general.base_model.N.repo_url``, then
    ``general.source.huggingface.repository``), as "org/name". Quantized GGUFs from unsloth, bartowski and ggml-org
    carry these; they are what a LoRA is trained on, so they are what to search for."""
    import re
    found: list[str] = []
    try:
        with _buffer(path) as buf:
            if bytes(buf[:4]) != MAGIC:
                return []
            rd = _Reader(buf)
            rd.pos = 4
            if rd.take("<I", 4) < 2:
                return []
            rd.take("<Q", 8)
            for _ in range(min(rd.take("<Q", 8), 10000)):
                key, vtype = rd.string(), rd.take("<I", 4)
                if key.startswith("tokenizer."):
                    break
                if vtype == _STRING and (key.startswith("general.base_model.") and key.endswith(".repo_url")
                                         or key in ("general.source.huggingface.repository", "general.source.url")):
                    v = rd.string()
                    m = re.search(r"(?:huggingface\.co/)?([A-Za-z0-9][\w.-]*/[\w.-]+)/?$", v.strip())
                    if m and m.group(1) not in found:
                        found.append(m.group(1))
                else:
                    rd.skip_value(vtype)
    except (OSError, ValueError, struct.error):
        pass
    return found


def read_origin_hints(path: str) -> dict:
    """What a model's header says about where it came from: ``quantized_by``, ``source_repo`` (the page it names as
    its own source) and ``base_repo`` (the model it was made from). Only the keys it has."""
    import re
    got: dict = {}
    try:
        with _buffer(path) as buf:
            if bytes(buf[:4]) != MAGIC:
                return {}
            rd = _Reader(buf)
            rd.pos = 4
            if rd.take("<I", 4) < 2:
                return {}
            rd.take("<Q", 8)
            names = {"general.quantized_by": "quantized_by", "general.source.url": "source_repo",
                     "general.source.huggingface.repository": "source_repo", "general.base_model.0.repo_url": "base_repo"}
            for _ in range(min(rd.take("<Q", 8), 10000)):
                key, vtype = rd.string(), rd.take("<I", 4)
                if key.startswith("tokenizer."):
                    break
                if key in names and vtype == _STRING:
                    v = rd.string().strip()
                    if names[key] != "quantized_by":
                        m = re.search(r"(?:^|huggingface\.co/)([A-Za-z0-9][\w.-]*/[\w.-]+)/?$", v)
                        v = m.group(1) if m else ""
                    if v:
                        got[names[key]] = v[:160]
                else:
                    rd.skip_value(vtype)
    except (OSError, ValueError, struct.error):
        pass
    return got


def _scalar_or_max(v):
    """A per-layer array collapses to its largest entry."""
    if isinstance(v, list):
        return max(v) if v else 0
    return v


def _summarize(arch: str, found: dict) -> Optional[dict]:
    layers, emb = found.get("block_count"), found.get("embedding_length")
    heads = _scalar_or_max(found.get("attention.head_count"))
    if not (arch and layers and heads and emb):
        return None
    kv = found.get("attention.head_count_kv")
    kv_heads = _scalar_or_max(kv) or heads
    key_len = found.get("attention.key_length") or emb // heads
    value_len = found.get("attention.value_length") or key_len
    interval = found.get("full_attention_interval")
    if isinstance(kv, list) and any(n == 0 for n in kv):
        attn_layers = sum(1 for n in kv if n)  # layers with 0 KV heads keep no cache
    elif interval and interval > 1:
        attn_layers = layers // interval
    else:
        attn_layers = layers
    # Sliding-window attention (gemma 2/3/4, cohere2): most layers keep only the last
    # ``window`` tokens, so the KV cache of those layers does not grow with the context.
    window = int(_scalar_or_max(found.get("attention.sliding_window")) or 0)
    pattern = found.get("attention.sliding_window_pattern")
    swa_layers = 0
    if window:
        if isinstance(pattern, list) and pattern:
            swa_layers = sum(1 for x in pattern if x)  # true = a sliding-window layer
        else:
            n = int(pattern) if isinstance(pattern, int) and pattern > 1 else 6  # llama.cpp's default for gemma
            swa_layers = int(layers) - int(layers) // n
        swa_layers = min(swa_layers, int(attn_layers))
    return {"arch": arch, "layers": int(layers), "heads": int(heads), "kv_heads": int(kv_heads),
            "key_len": int(key_len), "value_len": int(value_len), "attn_layers": int(attn_layers),
            "train_ctx": int(found.get("context_length") or 0), "swa_window": window, "swa_layers": swa_layers,
            "experts": int(_scalar_or_max(found.get("expert_count")) or 0)}


__all__ = ["read_arch"]


# ----- mixture-of-experts layout --------------------------------------------------------------------------------
# llama-server's --n-cpu-moe N keeps the expert weights of the first N layers in system RAM; these are those tensors
# (llama.cpp's own pattern: blk.<i>.ffn_(up|down|gate|gate_up)_(ch)exps). Shared experts (_shexp) stay on the GPU.
import os as _os
import re as _re

_EXPS = _re.compile(r"^blk\.(\d+)\.ffn_(?:up|down|gate|gate_up)_(?:ch)?exps\b")
_SPLIT = _re.compile(r"^(.*)-(\d{5})-of-(\d{5})\.gguf$", _re.I)
_moe_cache: dict = {}


def _tensor_sizes(path: str) -> Optional[list]:
    """[(name, bytes)] for every tensor in one GGUF file, from the offsets in its tensor table."""
    with _buffer(path) as buf:
        if bytes(buf[:4]) != MAGIC:
            return None
        rd = _Reader(buf)
        rd.pos = 4
        if rd.take("<I", 4) < 2:
            return None
        n_tensors, n_kv = rd.take("<Q", 8), rd.take("<Q", 8)
        align = 32
        for _ in range(n_kv):
            key = rd.string()
            vtype = rd.take("<I", 4)
            if key == "general.alignment":
                align = int(rd.value(vtype) or 32)
            else:
                rd.skip_value(vtype)
        tensors = []
        for _ in range(n_tensors):
            name = rd.string()
            n_dims = rd.take("<I", 4)
            rd.pos += 8 * n_dims
            rd.take("<I", 4)  # type
            tensors.append((name, rd.take("<Q", 8)))
        data_start = (rd.pos + align - 1) // align * align
        # the real file, not the buffer: a header read from a node is only its first MiB,
        # which would otherwise make the last tensor in the file look tiny
        total = _file_size(path)
        end = (total or len(buf)) - data_start
    order = sorted(tensors, key=lambda t: t[1])
    sizes = {}
    for i, (name, off) in enumerate(order):
        nxt = order[i + 1][1] if i + 1 < len(order) else end
        sizes[name] = max(0, nxt - off)
    return [(n, sizes[n]) for n, _ in tensors]


def _parts(path: str) -> list:
    """Every file of a split model (model-00001-of-00003.gguf ...), or just this one."""
    m = _SPLIT.match(_os.path.basename(path))
    if not m:
        return [path]
    d, stem, total = _os.path.dirname(path), m.group(1), m.group(3)
    parts = [_os.path.join(d, f"{stem}-{i:05d}-of-{total}.gguf") for i in range(1, int(total) + 1)]
    here = [p for p in parts if _os.path.exists(p)]
    # a split model that only a node has: keep every shard, _buffer reads each from there
    return here or (parts if REMOTE_READER else [])


PLE_TENSOR = "per_layer_token_embd"
_ple_cache: dict = {}


def read_ple(path: str) -> Optional[dict]:
    """The per-layer embedding table of a model that has one (Gemma 4, Qwen 4), else None:
    ``{"bytes": the size of every per_layer_token_embd tensor}``.

    These models look up an embedding table per layer, indexed by n-grams. The table is
    often larger than the rest of the weights, and it is what
    ``-ot per_layer_token_embd=CPU`` keeps in system RAM.
    """
    try:
        parts = _parts(path)
        stamp = tuple(_stamp(p) for p in parts)
    except OSError:
        return None
    if path in _ple_cache and _ple_cache[path][0] == stamp:
        return _ple_cache[path][1]
    total = 0
    try:
        for p in parts:
            for name, size in _tensor_sizes(p) or []:
                if name.startswith(PLE_TENSOR):
                    total += size
    except (OSError, ValueError, struct.error):
        return None
    out = {"bytes": total} if total else None
    _ple_cache[path] = (stamp, out)
    return out


def read_moe(path: str) -> Optional[dict]:
    """The expert weights per layer of a mixture-of-experts model, or None for a dense model or an unreadable file:
    ``{"layers": block count, "moe_layers": [i, ...], "expert_bytes": {i: bytes}, "expert_total": bytes,
    "other_bytes": the rest of the weights}``. Cached per file and modification time."""
    try:
        parts = _parts(path)
        stamp = tuple(_stamp(p) for p in parts)
    except OSError:
        return None
    if path in _moe_cache and _moe_cache[path][0] == stamp:
        return _moe_cache[path][1]
    per_layer: dict[int, int] = {}
    other, layers = 0, 0
    try:
        for p in parts:
            for name, size in _tensor_sizes(p) or []:
                m = _EXPS.match(name)
                if m:
                    i = int(m.group(1))
                    per_layer[i] = per_layer.get(i, 0) + size
                else:
                    other += size
                b = _re.match(r"^blk\.(\d+)\.", name)
                if b:
                    layers = max(layers, int(b.group(1)) + 1)
    except (OSError, ValueError, struct.error):
        return None
    out = None
    if per_layer:
        out = {"layers": layers, "moe_layers": sorted(per_layer), "expert_bytes": per_layer,
               "expert_total": sum(per_layer.values()), "other_bytes": other}
    _moe_cache[path] = (stamp, out)
    return out


def cpu_expert_bytes(moe: Optional[dict], n_cpu_moe: int) -> int:
    """Bytes --n-cpu-moe N moves to system RAM: the experts of layers 0 .. N-1."""
    if not moe or n_cpu_moe <= 0:
        return 0
    return sum(b for i, b in moe["expert_bytes"].items() if i < n_cpu_moe)
