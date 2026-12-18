"""Which PCs Schedule -> Live shows, and what each one has: this PC, every GPU node (argos-node, pool mode) and
every peer (another PC's own Argos, peers mode). The page labels each card, model and request with its PC from
this, and groups them in its "By PC" view."""
from __future__ import annotations

import re

import urllib.parse

from .integrations import engine_api


def _host(url: str) -> str:
    """The address a node is reached at, without its port: two nodes on one PC (an MI50 node and a CUDA node) share
    it, so the page shows them as one PC."""
    try:
        return (urllib.parse.urlsplit(url or "").hostname or "").lower()
    except ValueError:
        return ""


def _system(sysinfo) -> dict | None:
    if not isinstance(sysinfo, dict):
        return None
    keep = ("cpu_percent", "cores", "load1", "ram_total_gib", "ram_used_gib")
    out = {k: sysinfo.get(k) for k in keep if isinstance(sysinfo.get(k), (int, float)) and not isinstance(sysinfo.get(k), bool)}
    return out or None


def machines(c, url: str, names: dict) -> dict:
    """{"this": {name, gpus}, "nodes": [...], "peers": [...], "names": {...}}. Nothing here fails the page: a part
    that cannot be read is left empty."""
    this = {"name": names.get("@this", ""), "gpus": []}
    try:
        this["gpus"] = [{"id": str(g.get("gpu")), "name": g.get("name") or ""} for g in c.store.gpu_latest()]
    except Exception:  # noqa: BLE001
        pass
    nodes = []
    if url:
        try:
            for n in engine_api.nodes(url, timeout=1.5).get("nodes") or []:
                if not isinstance(n, dict) or not n.get("name"):
                    continue
                # the PC the node names (ARGOS_NODE_PC, sent as its host); a container id names none
                pc = str(n.get("host") or "")
                pc = "" if re.fullmatch(r"[0-9a-f]{12}", pc) else pc
                nodes.append({"name": str(n["name"]), "host": _host(n.get("url") or ""), "pc": pc, "online": bool(n.get("online")),
                              "disabled": bool(n.get("disabled")), "backend": n.get("backend") or "",
                              "system": _system(n.get("system")),
                              "gpus": [{"id": str(g.get("id")), "name": g.get("name") or ""}
                                       for g in n.get("gpus") or [] if isinstance(g, dict) and g.get("id") not in (None, "")]})
        except Exception:  # noqa: BLE001 - another router, or no nodes
            pass
    peers = []
    try:
        from . import providers
        listed = [p for p in providers.served(c.store) if p.get("peer") and p.get("enabled")]
        latest: dict = {}
        for r in c.store.node_gpu_latest():
            if r.get("source") in (None, "", "peer"):
                latest.setdefault(r["machine"], []).append(r)
        node_names = {n["name"] for n in nodes}
        for p in listed:
            if p["name"] in node_names:
                continue
            peers.append({"name": p["name"], "host": _host(p.get("url") or ""), "gpus": [
                {"id": str(r["gpu"]), "name": r.get("name") or "", "util": r.get("util"),
                 "used_gib": round((r.get("mem_used_mb") or 0) / 1024, 2), "total_gib": round((r.get("mem_total_mb") or 0) / 1024, 2)}
                for r in latest.get(p["name"], [])]})
    except Exception:  # noqa: BLE001
        pass
    return {"this": this, "nodes": nodes, "peers": peers, "names": names}
