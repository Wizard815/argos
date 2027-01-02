"""What a card or a CPU is called on screen: the machine, then the card ("RaidLab · MI50 2", "codebox · CPU").

Display only. Card ids ("0", "codebox-t400:0") stay what every config, API call and other app uses; this only says
what to show for them. A name you gave a card (``_gpu_names``) wins over the hardware's own. Two cards of one model on
one machine are numbered in id order. A CPU says which socket only when the model's command pins it to one.
"""
from __future__ import annotations

import glob
import os
import re
import time

from .command import parse_command

_cache: dict = {}
CACHE_S = 6.0


def hardware_name(raw: str, mem_total_mb: float = 0) -> str:
    """The card's own name, short: "Tesla P4" -> "P4", "NVIDIA T400 4GB" -> "T400". "" when the reading names nothing.

    An MI50 reads as only "AMD Radeon Graphics card0 (gfx906)": its chip (gfx906) with 32 GB says which it is. An
    MI60 reads the same; rename it."""
    raw = str(raw or "")
    s = re.sub(r"\s*\([^)]*\)", "", raw)
    s = re.sub(r"\s+card\d+\b", "", s)
    s = re.sub(r"^(AMD|NVIDIA)\s+", "", s.strip(), flags=re.I)
    s = re.sub(r"^(Radeon\s+)?Instinct\s+|^Tesla\s+", "", s, flags=re.I)
    s = re.sub(r"\s+\d+\s*GB$", "", s, flags=re.I).strip()
    if s.lower() in ("radeon graphics", "graphics", ""):
        gfx = re.search(r"gfx[0-9a-f]+", raw)
        if gfx and gfx.group(0) == "gfx906" and (mem_total_mb or 0) > 30000:
            return "MI50"
        return "Radeon" if s else ""
    return s


def _with_pc(pc: str, name: str) -> str:
    if name.lower().startswith(pc.lower() + " "):  # a name you gave that already says the PC
        name = name[len(pc) + 1:].lstrip("· ")
    return f"{pc} · {name}"


_NVIDIA = re.compile(r"(?i)nvidia|tesla|quadro|geforce|\brtx\b|\bgtx\b")


def process_where(gpu: str, names: dict, local: list[dict]) -> str:
    """The card names for a GPU process's ``gpu``: Argos ids ("0,1"), nvidia-smi's own count ("nvidia 0"), or the
    kernel's long id, which a container cannot always turn into a card."""
    cards = names.get("cards") or {}
    this = names.get("this") or "This PC"
    nv = re.fullmatch(r"nvidia (\d+)", str(gpu or ""))
    if nv:
        ids = sorted((str(r.get("gpu")) for r in local if _NVIDIA.search(str(r.get("name") or ""))), key=int)
        i = int(nv.group(1))
        return cards.get(ids[i], "") if i < len(ids) else ""
    parts = str(gpu or "").split(",")
    if any(p.isdigit() and len(p) > 2 for p in parts):
        return f"{this} · AMD card, which one unknown"
    return " + ".join(cards[p] for p in parts) if all(p in cards for p in parts) else ""


def cards(local: list[dict], remote: list[dict], names: dict, pc_of: dict, this_name: str) -> dict:
    """``{"cards": {id: "RaidLab MI50 #1"}, "short": {id: "MI50 #1"}, "pc": {id: "RaidLab"}}``.

    ``local``: this machine's newest readings (``gpu`` is the id). ``remote``: each GPU node's (``machine``, ``gpu``),
    keyed "node:gpu". A node on this machine reads a card this machine already has: both ids get one name."""
    rows = []  # one per physical card: {ids, pc, hw, custom}
    for r in local:
        gid = str(r.get("gpu"))
        rows.append({"ids": [gid], "pc": this_name, "hw": hardware_name(r.get("name"), r.get("mem_total_mb")),
                     "custom": names.get(gid), "paired": False})
    for r in remote:
        node, gpu = str(r.get("machine")), str(r.get("gpu"))
        key, pc = f"{node}:{gpu}", str(pc_of.get(node) or node)
        hw = hardware_name(r.get("name"), r.get("mem_total_mb"))
        if pc.lower() == this_name.lower():
            twin = next((x for x in rows if x["pc"] == this_name and x["hw"] == hw and not x["paired"]), None)
            if twin is not None:
                twin["paired"] = True
                twin["ids"].append(key)
                twin["custom"] = twin["custom"] or names.get(key)
                continue
        rows.append({"ids": [key], "pc": pc, "hw": hw, "custom": names.get(key), "paired": False})
    alike: dict = {}
    for x in rows:
        x["hw"] = x["hw"] or f"GPU {x['ids'][0].rsplit(':', 1)[-1]}"
        alike.setdefault((x["pc"].lower(), x["hw"]), []).append(x)
    out: dict = {"cards": {}, "short": {}, "pc": {}}
    for x in rows:
        group = alike[(x["pc"].lower(), x["hw"])]
        short = x["custom"] or (f"{x['hw']} {group.index(x) + 1}" if len(group) > 1 else x["hw"])
        for key in x["ids"]:
            out["short"][key], out["pc"][key], out["cards"][key] = short, x["pc"], _with_pc(x["pc"], short)
    return out


def _cpu_list(text: str) -> set[int]:
    got: set[int] = set()
    for part in text.split(","):
        a, _, b = part.strip().partition("-")
        if a.isdigit() and (not b or b.isdigit()):
            got.update(range(int(a), int(b or a) + 1))
    return got


def sockets(root: str = "/sys/devices/system/cpu") -> list[set[int]]:
    """This machine's CPU packages, each the set of its logical CPUs, in package order."""
    found: dict[int, set[int]] = {}
    for path in glob.glob(os.path.join(root, "cpu[0-9]*", "topology", "physical_package_id")):
        try:
            with open(path) as fh:
                pkg = int(fh.read())
        except (OSError, ValueError):
            continue
        found.setdefault(pkg, set()).add(int(re.search(r"cpu(\d+)[/\\]topology", path).group(1)))
    return [found[k] for k in sorted(found)]


def pinned_socket(cmd: str, packages: list[set[int]]) -> int | None:
    """1 for the first processor, 2 for the second, when the command keeps the model on one of them; else None."""
    if len(packages) < 2:
        return None
    wanted: set[int] = set()
    node = re.search(r"\bnumactl\b.*?(?:--cpunodebind[= ]|\s-N\s*)(\d+)(?![\d,-])", cmd or "")
    if node:
        return int(node.group(1)) + 1 if int(node.group(1)) < len(packages) else None
    try:
        parsed = parse_command(cmd or "")
    except ValueError:
        return None
    rng = parsed.get("cpu-range") or parsed.get("Cr")
    mask = parsed.get("cpu-mask") or parsed.get("C")
    if rng:
        wanted = _cpu_list(str(rng))
    elif mask:
        try:
            bits = int(str(mask), 16)
        except ValueError:
            return None
        wanted = {i for i in range(bits.bit_length()) if bits >> i & 1}
    for i, cpus in enumerate(packages):
        if wanted and wanted <= cpus:
            return i + 1
    return None


def cpu_name(pc: str, this_name: str, cmd: str, packages: list[set[int]]) -> str:
    """"codebox · CPU"; on this machine with two processors "RaidLab · CPU 2" when the model is pinned to one."""
    if pc.lower() != this_name.lower() or len(packages) < 2:
        return f"{pc} · CPU"
    n = pinned_socket(cmd, packages)
    return f"{pc} · CPU {n}" if n else f"{pc} · CPU"


def rewrite(message: str, labels: dict) -> str:
    """The engine's "GPU 0" / "GPU codebox-t400:0,1" in a message, with the cards' names."""
    one = r"(?:[A-Za-z0-9_-]+:)?\d+"

    def sub(m: re.Match) -> str:
        return " + ".join(labels.get(i, f"GPU {i}") for i in m.group(1).split(","))

    return re.sub(rf"\bGPU ({one}(?:,{one})*)\b", sub, message or "")


def forget() -> None:
    """Drop the cached answer: a card was renamed."""
    _cache.clear()


def now(store, url: str) -> dict:
    """The names for what is here now: ``{"this", "cards", "short", "pc", "cpu": {model: "RaidLab CPU (both)"}}``.

    Never raises: a part that cannot be read is left out, and the page shows the id for it."""
    key = (id(store), url)
    hit = _cache.get(key)
    if hit and time.time() - hit[0] < CACHE_S:
        return hit[1]
    from .integrations import engine_api
    from .routes.logs import GPU_NAMES_KEY, THIS_PC
    from .routes.schedule import _with_launch_env, cpu_model_pcs
    try:
        names = {str(k): str(v).strip() for k, v in (store.get_settings().get(GPU_NAMES_KEY) or {}).items() if str(v).strip()}
    except Exception:  # noqa: BLE001
        names = {}
    this = names.get(THIS_PC) or "This PC"
    pc_of, pool = {}, {}
    if url:
        try:
            for n in engine_api.nodes(url, timeout=1.5).get("nodes") or []:
                host = str(n.get("host") or "")
                if host and not re.fullmatch(r"[0-9a-f]{12}", host):
                    pc_of[str(n.get("name"))] = host
        except Exception:  # noqa: BLE001 - no nodes
            pass
        try:
            pool = engine_api.pool_state(url)
        except Exception:  # noqa: BLE001 - another router
            pass
    try:
        # a week, so a card on a machine that is off keeps its name in the history
        out = cards(store.gpu_latest(), store.node_gpu_latest(max_age=7 * 86400), names, pc_of, this)
    except Exception:  # noqa: BLE001
        out = {"cards": {}, "short": {}, "pc": {}}
    for c in pool.get("cards") or []:  # a card nothing has read yet
        cid = str(c.get("id"))
        if cid != "pool" and cid not in out["cards"]:
            pc = pc_of.get(c.get("node") or "") or c.get("node") or this
            short = names.get(cid) or f"GPU {cid.rsplit(':', 1)[-1]}"
            out["short"][cid], out["pc"][cid], out["cards"][cid] = short, pc, _with_pc(pc, short)
    out["this"], out["cpu"] = this, {}
    on_cpu = {m.get("id") for m in pool.get("models") or [] if m.get("on_cpu") and m.get("state") not in (None, "", "stopped")}
    if on_cpu:
        try:
            running = _with_launch_env(url, engine_api.running(url))
        except Exception:  # noqa: BLE001
            running = []
        elsewhere = cpu_model_pcs(running, [{"name": k, "pc": v} for k, v in pc_of.items()], on_cpu)
        cmds = {r.get("model"): r.get("cmd") or "" for r in running}
        packages = sockets()
        for model in on_cpu:
            out["cpu"][model] = cpu_name(elsewhere.get(model) or this, this, cmds.get(model, ""), packages)
    _cache[key] = (time.time(), out)
    return out


def where(model: dict, names: dict) -> str:
    """Where one of the pool's loaded models runs, from its pool row (``on_cpu``, ``cards``)."""
    if model.get("on_cpu"):
        return names.get("cpu", {}).get(model.get("id")) or "CPU"
    return " + ".join(names.get("cards", {}).get(str(i)) or f"GPU {i}" for i in model.get("cards") or [])
