"""Group the model list apps see by server (a PC, or llamacpp-rocm, llamacpp-cuda...), then family (Qwen, Gemma...).

OpenAI's /v1/models is a flat list with no place for categories: each row is an ``id``, ``object``, ``created``
and ``owned_by``, nothing more. So the grouping rides on what apps already read:

- the list is sorted by server, family, then name, local models first and each cloud provider after them;
- ``owned_by`` holds the family (or the provider), which some apps show;
- every row carries ``meta.argos.server``, ``family`` and ``group`` (``server/family``), for apps that read them;
- the names (Models -> What apps see) can carry the grouping, because pickers group by the parts before a ``/``:
  ``plain`` leaves them alone; ``family`` puts the family in front (``qwen/<name>``: Open WebUI, Cline and
  LiteLLM-style pickers group by it); ``tree`` gives ``<server>/<family>/<model>/<profile>`` for a profile and
  ``<server>/<family>/<model>`` for a model, so a picker that nests on ``/`` (Odysseus) shows server, family and
  model as folders and the profile's own name as the row. The name without the prefix always keeps working, so
  an app's saved setting never breaks.

With models set to run on other PCs (GPU nodes, **Runs on**), the server is the PC: its name, ``any-pc`` for a
profile Argos places itself, and this PC's own name (``this-pc`` without one). A name saved by an app before that,
or before a profile moved to another PC, still reaches it (``resolve``).

Otherwise the server is read from the model's command: ``docker-llama rocm`` and ``remote-llama rocm`` are llamacpp-rocm,
a remote server (``rocm_srv3``) is llamacpp-rocm-<its name>, any other program is its own name (a ``bonsai``
build is bonsai-rocm when its path says rocm). Settings -> ``_list_server_names`` renames any of them.
"""
from __future__ import annotations

import os
import re
import shlex
from typing import Optional

PREFIX_KEY = "_list_family_prefix"  # the older on/off switch: on is the "family" mode
MODE_KEY = "_list_names"  # "folders" (default), "tree", "family" or "plain"
SERVER_NAMES_KEY = "_list_server_names"  # {found server name: the name apps see}
MODES = ("folders", "tree", "family", "plain")
DEFAULT_MODE = "folders"
# the last list's grouped names -> the model the engine knows, so a name like llamacpp-rocm/gemma/chat
# still reaches the right profile when another server has a "chat" too
_LISTED: dict[str, str] = {}
# the last list's other ways in: names from before the folders were PCs, and (family, profile) -> its models
_OLDER: dict[str, str] = {}
_LABELS: dict[tuple[str, str], set[str]] = {}
ANY_PC = "*"  # the engine's word in meta.argos.runs_on for "Argos picks the PC"

# (pattern on the model's name or file, family): the first that matches wins
FAMILIES = [
    (r"gpt-?oss", "gpt-oss"), (r"qwen|qwq", "qwen"), (r"gemma|medgemma", "gemma"), (r"llama|llava", "llama"),
    (r"mi[sx]tral|ministral|devstral|magistral|codestral|pixtral", "mistral"), (r"glm|chatglm", "glm"),
    (r"deepseek", "deepseek"), (r"\bphi-?\d|phi\d", "phi"), (r"granite", "granite"), (r"olmo", "olmo"),
    (r"hunyuan|\bhy-?\d", "hunyuan"), (r"kimi|moonshot", "kimi"), (r"minimax", "minimax"), (r"nemotron", "nemotron"),
    (r"seed-?oss|seed\b", "seed"), (r"command-?[ra]|c4ai|aya", "cohere"), (r"internlm|intern-?s1", "internlm"),
    (r"smollm", "smollm"), (r"falcon", "falcon"), (r"exaone", "exaone"), (r"ernie", "ernie"), (r"jamba", "jamba"),
    (r"whisper", "whisper"), (r"kokoro", "kokoro"), (r"flux|stable-?diffusion|sdxl|sd3|\bsd-", "image"),
    (r"embed|bge|e5-|nomic|gte-", "embedding"), (r"rerank", "rerank"),
    (r"julia|laya|openjev|\bkev\b|\blev\b|clef", "classifier"),
]
_COMPILED = [(re.compile(p, re.I), f) for p, f in FAMILIES]
KNOWN = {f for _, f in FAMILIES} | {"other"}


def family(*names: str) -> str:
    for n in names:
        if not n:
            continue
        for rx, f in _COMPILED:
            if rx.search(n):
                return f
    return "other"


def _record_family(rec: dict) -> str:
    meta = (rec.get("meta") or {}).get("argos") or {}
    cmd = str(meta.get("cmd") or "")
    m = re.search(r"(?:^|\s)(?:-m|--model)\s+(\S+)", cmd)
    path = os.path.basename(m.group(1)) if m else ""
    return family(str(meta.get("model_id") or ""), rec.get("id") or "", path)


def mode_of(settings: dict) -> str:
    """The naming mode from saved settings: folders unless changed; the older family switch on is "family"."""
    m = settings.get(MODE_KEY)
    if m in MODES:
        return m
    return "family" if settings.get(PREFIX_KEY) else DEFAULT_MODE


_ENV_WORD = re.compile(r"^[A-Za-z_][A-Za-z0-9_]*=")
_SLUG = re.compile(r"[^a-z0-9._-]+")


def _slug(text: str) -> str:
    return _SLUG.sub("-", str(text or "").lower()).strip("-.") or "other"


def _gpu_of(text: str) -> str:
    t = text.lower()
    for g in ("rocm", "cuda", "vulkan", "metal", "sycl", "cpu"):
        if g in t:
            return g
    if "hip" in t or "gfx" in t:
        return "rocm"
    return ""


def server_of(rec: dict, remote_names: Optional[dict] = None) -> str:
    """Which server a row runs on, read from its command: llamacpp-rocm, llamacpp-cuda, bonsai-rocm, vllm...

    ``remote_names`` maps a remote server's word (``rocm_srv3``) to its name on the Servers page."""
    meta = (rec.get("meta") or {}).get("argos") or {}
    if meta.get("runner"):
        return _slug(meta["runner"])
    cmd = str(meta.get("cmd") or "").replace("\\\n", " ")
    try:
        words = shlex.split(cmd)
    except ValueError:
        words = cmd.split()
    while words and (words[0] == "env" or _ENV_WORD.match(words[0])):
        words.pop(0)
    if not words:
        return "argos"
    program = words[0]
    prog = os.path.basename(program).lower()
    if prog in ("docker-llama", "remote-llama") and len(words) > 1 and not words[1].startswith("-"):
        word = words[1].lower()
        m = re.match(r"^(?:(rocm|cuda|vulkan)_)?srv(\d+)$", word)
        if m:
            name = (remote_names or {}).get(word) or f"srv{m.group(2)}"
            return "llamacpp-" + (f"{m.group(1)}-" if m.group(1) else "") + _slug(name)
        return "llamacpp-" + _slug(word)
    if prog == "sleep":
        return "remote"  # a model Argos only fronts (proxy to a server that is always on)
    if prog.startswith("llama-server") or prog in ("llama-swap", "server"):
        gpu = _gpu_of(program)
        if "bonsai" in program.lower():
            return "bonsai" + (f"-{gpu}" if gpu else "")
        return "llamacpp-" + (gpu or "local")
    for engine in ("vllm", "sglang", "ollama", "whisper", "kokoro", "sd-server", "koboldcpp", "tabby", "mlc"):
        if engine in prog:
            return engine
    name = re.sub(r"(-server|-cli|\.py|\.sh)$", "", prog) or "other"
    gpu = _gpu_of(program)
    return _slug(name + (f"-{gpu}" if gpu and gpu not in name else ""))


def by_pc(rows: list[dict]) -> bool:
    """Are the folders PCs? Yes once a model is set to run on another PC."""
    return any(((r.get("meta") or {}).get("argos") or {}).get("runs_on") for r in rows)


def folder_of(rec: dict, remote_names: Optional[dict] = None, pcs: bool = False, this_pc: str = "") -> str:
    """The folder a row is listed in: the PC it runs on (``pcs``), else what ``server_of`` reads in its command."""
    kind = server_of(rec, remote_names)
    if not pcs:
        return kind
    meta = (rec.get("meta") or {}).get("argos") or {}
    where = str(meta.get("runs_on") or "")
    if where:
        return "any-pc" if where == ANY_PC else _slug(where)
    env = dict(str(e).partition("=")[::2] for e in meta.get("env") or [])
    if env.get("ARGOS_PC"):
        return _slug(env["ARGOS_PC"])
    cmd = str(meta.get("cmd") or "")
    m = re.search(r"(?:^|[\s/])remote-llama\s+([A-Za-z0-9_-]+)", cmd)
    if m:  # started over SSH: a server on the Servers page has a name, for another only its kind is known
        name = (remote_names or {}).get(m.group(1).lower())
        return _slug(name) if name else kind
    if kind in ("argos", "remote"):  # no command of its own: a selector, or a model Argos only fronts
        return kind
    return _slug(this_pc) if this_pc else "this-pc"


def _grouped(mode: str, server: str, argos: dict, mid: str, shared: bool) -> str:
    """A local model's name with the grouping in front; ``shared``: another profile in its folder has its label."""
    fam, base, label = argos["family"], str(argos.get("base_model") or ""), str(argos.get("profile") or "")
    if mode == "family":
        return f"{fam}/{mid}"
    if base and label:
        return f"{server}/{fam}/{base}/{label}" if mode == "tree" or shared else f"{server}/{fam}/{label}"
    return f"{server}/{fam}/{argos['model_id']}"


def arrange(data: list[dict], provider_names: set[str], prefix, server_names: Optional[dict] = None,
            remote_names: Optional[dict] = None, profile_names: Optional[dict] = None, this_pc: str = "") -> list[dict]:
    """The list sorted by server and family, with ``owned_by``, ``meta.argos.server/family/group`` set, and the
    grouping in front of local names when asked.

    ``prefix`` is a mode: "folders" (``server/family/profile``, the model's folder only when two profiles there
    share a name), "tree" (``server/family/model/profile``), "family" (``family/name``) or "plain"; True/False
    are the older switch ("family"/"plain"). ``server_names`` renames servers ({"llamacpp-custom": "bonsai-rocm"});
    ``this_pc`` is this PC's name, its folder once the folders are PCs (``by_pc``);
    ``profile_names`` maps (model, profile label) to the profile's own name, shown as the row's ``name``."""
    mode = prefix if prefix in MODES else ("family" if prefix is True else "plain")
    server_names = server_names or {}
    out, seen, seen_kind = [], {}, {}
    pcs = by_pc(data)

    def renamed(server: str) -> str:
        return _slug(server_names.get(server, server))

    for rec in data:
        rec = dict(rec)
        mid = str(rec.get("id") or "")
        cloud = mid.split("/", 1)[0] if "/" in mid and mid.split("/", 1)[0] in provider_names else ""
        fam = cloud or _record_family(rec)
        meta = dict(rec.get("meta") or {})
        argos = dict(meta.get("argos") or {})
        server = cloud or renamed(folder_of(rec, remote_names, pcs, this_pc))
        kind = cloud or renamed(server_of(rec, remote_names))  # the folder before the folders were PCs
        argos.update(server=server, family=fam, group=f"{server}/{fam}")
        if not cloud:
            argos["engine"] = kind
        base, label = str(argos.get("base_model") or ""), str(argos.get("profile") or "")
        if base and label and profile_names and profile_names.get((base, label)):
            rec["name"] = profile_names[(base, label)]
        rec["owned_by"] = fam
        meta["argos"] = argos
        rec["meta"] = meta
        rec["_sort"] = (1 if cloud else 0, server, fam, mid.lower())
        if base and label and not cloud:
            seen[(server, fam, label)] = seen.get((server, fam, label), 0) + 1
            seen_kind[(kind, fam, label)] = seen_kind.get((kind, fam, label), 0) + 1
        out.append(rec)
    older, labels = {}, {}
    for rec in out:
        if mode == "plain" or rec["_sort"][0]:
            continue
        argos = rec["meta"]["argos"]
        mid = str(rec.get("id") or "")
        argos.setdefault("model_id", mid)
        server, fam = argos["server"], argos["family"]
        base, label = str(argos.get("base_model") or ""), str(argos.get("profile") or "")
        rec["id"] = _grouped(mode, server, argos, mid, seen.get((server, fam, label), 0) > 1)
        target = f"{base}--{label}" if base and label else argos["model_id"]
        _LISTED[rec["id"]] = target
        if pcs:
            older[_grouped(mode, argos["engine"], argos, mid, seen_kind.get((argos["engine"], fam, label), 0) > 1)] = target
        labels.setdefault((fam, label or argos["model_id"]), set()).add(target)
    if labels:
        global _OLDER, _LABELS
        _OLDER, _LABELS = older, labels
    out.sort(key=lambda r: (*r["_sort"][:3], str(r.get("id") or "").lower()))
    for r in out:
        r.pop("_sort", None)
    return out


def resolve(model: str, provider_names: set[str]) -> Optional[str]:
    """The model a grouped name stands for: the one the last list gave that name, the one that had it before the
    folders were PCs, the family's only profile of that name (it moved to another PC), else ``strip_prefix``."""
    return _listed(model, provider_names) or strip_prefix(model, provider_names)


def _listed(model: str, provider_names: set[str]) -> Optional[str]:
    got = _LISTED.get(model) or _OLDER.get(model)
    if got:
        return got
    parts = model.split("/")
    if len(parts) == 3 and parts[0] not in provider_names:
        same = _LABELS.get((parts[1], parts[2])) or set()
        if len(same) == 1:
            return next(iter(same))
    return None


def known(model: str, provider_names: set[str]) -> bool:
    """Is this grouped name one the last list explains? If not, asking the engine for the list may help."""
    return _listed(model, provider_names) is not None


def strip_prefix(model: str, provider_names: set[str]) -> Optional[str]:
    """The model a grouped name stands for, or None when it has no grouping in front:

    ``qwen/<name>`` -> ``<name>``; ``<server>/qwen/<name>`` -> ``<name>``;
    ``<server>/qwen/<model>/<profile>`` -> ``<model>--<profile>``. A cloud provider's name is never taken off."""
    parts = model.split("/")
    if len(parts) < 2 or parts[0] in provider_names or not all(parts):
        return None
    if len(parts) == 3 and parts[1] in KNOWN:
        return parts[2]
    if len(parts) == 4 and parts[1] in KNOWN:
        return f"{parts[2]}--{parts[3]}"
    if parts[0] in KNOWN:
        return "/".join(parts[1:])
    return None


def arrange_for(store, rows: list[dict], provider_names: set[str]) -> list[dict]:
    """``arrange`` with the saved naming mode, server names, remote servers' names and profile names."""
    if store is None:
        return arrange(rows, provider_names, "plain")
    settings = store.get_settings()
    remote: dict[str, str] = {}
    try:
        for srv in store.list_servers():
            for word in (f"srv{srv['id']}", f"rocm_srv{srv['id']}", f"cuda_srv{srv['id']}", f"vulkan_srv{srv['id']}"):
                remote[word] = str(srv.get("name") or "")
    except Exception:  # noqa: BLE001 - names only make it nicer
        remote = {}
    profiles: dict[tuple[str, str], str] = {}
    try:
        from .cookbook import _label_key
        for p in store.list_profiles():
            for mid in {p.get("model_id"), p.get("base_model")} - {None, ""}:
                profiles.setdefault((str(mid), _label_key(p["name"])), p["name"])
    except Exception:  # noqa: BLE001
        profiles = {}
    names = settings.get(SERVER_NAMES_KEY)
    return arrange(rows, provider_names, mode_of(settings), names if isinstance(names, dict) else {}, remote, profiles,
                   this_pc_name(settings))


def this_pc_name(settings: dict) -> str:
    """What you called this PC (Schedule -> Live, or Nodes), "" without a name."""
    names = settings.get("_gpu_names")
    return str(names.get("@this") or "").strip() if isinstance(names, dict) else ""
