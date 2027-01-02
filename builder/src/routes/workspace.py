"""Workspace: sticky notes, panel layout, the models-folder file browser, extra-file downloads,
and changing a profile safely (see the changes, confirm, reload just that model in Argos)."""
from __future__ import annotations

import json
import os
import threading
import time
import urllib.error

from flask import Blueprint, request

from ..command import parse_command
from ..cookbook import variant_id
from ..downloader import DownloadError
from ..integrations import engine_api
from ..library import scan_models
from ..web import body, ctx, err, ok
from . import core

bp = Blueprint("workspace", __name__)
FILE_TYPES = (".gguf", ".bin", ".safetensors")
LAYOUT_KEY = "_layout"


# ----- notes ----------------------------------------------------------------------------------
@bp.get("/api/notes")
def notes_list():
    """One set of notes for the whole app. ``is_open`` ones float over every page; the rest are in the Notes menu."""
    return ok(notes=ctx().store.list_notes())


@bp.post("/api/notes")
def notes_add():
    d = body()
    return ok(note=ctx().store.add_note(str(d.get("title") or ""), str(d.get("body") or ""), str(d.get("color") or "yellow"),
                                        bool(d.get("is_open", True))))


@bp.put("/api/notes/<int:note_id>")
def notes_update(note_id):
    try:
        note = ctx().store.update_note(note_id, **{k: v for k, v in body().items() if k in ("title", "body", "color", "x", "y", "w", "h", "is_open")})
    except (TypeError, ValueError):
        return err("x, y, w and h must be numbers")
    return ok(note=note) if note else err("not found", 404)


@bp.delete("/api/notes/<int:note_id>")
def notes_delete(note_id):
    """Deletes the note for good. Minimizing keeps it in the Notes menu."""
    return ok() if ctx().store.delete_note(note_id) else err("not found", 404)


# ----- panel layout ----------------------------------------------------------------------------
@bp.get("/api/layout")
def layout_get():
    return ok(layout=ctx().store.get_settings().get(LAYOUT_KEY) or {})


@bp.put("/api/layout")
def layout_put():
    """{key: [panel ids in order]} for one or more containers; other containers keep their order."""
    d = body()
    if not all(isinstance(k, str) and isinstance(v, list) and all(isinstance(x, str) for x in v) for k, v in d.items()):
        return err("layout must map a container key to a list of panel ids")
    layout = ctx().store.get_settings().get(LAYOUT_KEY) or {}
    layout.update({k[:120]: [x[:120] for x in v][:100] for k, v in d.items()})
    ctx().store.set_setting(LAYOUT_KEY, layout)
    return ok(layout=layout)


# ----- the models folder ------------------------------------------------------------------------
def _root() -> str:
    return os.path.realpath(ctx().settings.get("paths")["models_dir"])


def _inside(root: str, rel: str) -> str:
    path = os.path.realpath(os.path.join(root, rel or ""))
    if path != root and not path.startswith(root + os.sep):
        raise ValueError("outside the models folder")
    return path


@bp.get("/api/files")
def files_tree():
    """One folder of the models folder: subfolders and model files, with sizes."""
    root = _root()
    try:
        path = _inside(root, request.args.get("dir") or "")
        names = sorted(os.listdir(path), key=str.lower)
    except ValueError as exc:
        return err(str(exc))
    except OSError:
        return err("that folder does not exist", 404)
    entries = []
    for n in names:
        if n.startswith("."):
            continue
        full = os.path.join(path, n)
        if os.path.isdir(full):
            entries.append({"name": n, "path": os.path.relpath(full, root), "abs": full, "dir": True})
        elif n.lower().endswith(FILE_TYPES):
            entries.append({"name": n, "path": os.path.relpath(full, root), "abs": full, "dir": False,
                            "size": os.path.getsize(full)})
    rel = os.path.relpath(path, root)
    return ok(root=root, dir="" if rel == "." else rel, parent=None if path == root else os.path.relpath(os.path.dirname(path), root),
              entries=sorted(entries, key=lambda e: (not e["dir"], e["name"].lower())))


@bp.get("/api/files/search")
def files_search():
    q = (request.args.get("q") or "").strip().lower()
    if len(q) < 2:
        return err("type at least two characters")
    root, hits = _root(), []
    for d, dirs, files in os.walk(root, followlinks=True):
        dirs[:] = [x for x in dirs if not x.startswith(".")]
        for f in files:
            if f.lower().endswith(FILE_TYPES) and q in f.lower():
                full = os.path.join(d, f)
                hits.append({"name": f, "path": os.path.relpath(full, root), "abs": full, "dir": False, "size": os.path.getsize(full)})
                if len(hits) >= 200:
                    return ok(results=hits, truncated=True)
    return ok(results=hits, truncated=False)


@bp.post("/api/catalog/download")
def catalog_download():
    """Download a file from Hugging Face into the model's own folder and register it as an extra file."""
    c, d = ctx(), body()
    kind, base, repo, name = d.get("kind"), (d.get("base_model") or "").strip(), (d.get("repo") or "").strip(), (d.get("file") or "").strip()
    if kind not in core.CATALOG_KINDS or not base or not repo or not name:
        return err("kind, base_model, repo and file are required")
    model = next((m for m in scan_models(c.settings.get("paths")["models_dir"]) if base in (m["id"], m["name"])), None)
    subdir = model["dir"] if model and model["dir"] != "." else repo.split("/")[-1]
    try:
        info = c.downloads.client().repo(repo)
        f = next((x for x in info["files"] if x["name"] == name), None)
        if not f:
            return err(f"{name} is not in {repo}")
        job = c.downloads.start(info["id"], [f], subdir=subdir)
    except DownloadError as exc:
        return err(str(exc), 502)
    path = os.path.join(job["dest"], name)
    fid = c.store.add_file(kind, base, name=os.path.basename(name), hf_repo=repo, file_path=path, notes=f"downloading ({job['id']})")
    return ok(id=fid, download=job, file_path=path)


# ----- changing a profile ----------------------------------------------------------------------
def diff_commands(before: str, after: str) -> list[dict]:
    """What changed between two commands, flag by flag. Spelling (-c vs --ctx-size) does not count."""
    def canon(cmd: str) -> dict[str, tuple[str, str]]:
        try:
            p = parse_command(cmd or "")
        except ValueError:
            return {"(command)": ("command", cmd)}
        out = {f"env:{k}": (k, v) for k, v in p.env.items()}
        for a in p.args:
            if a.name:
                out[a.name] = (a.flag or a.name, "" if a.value is None else str(a.value))
        out["(program)"] = ("program", p.program)
        return out
    b, a = canon(before), canon(after)
    changes = []
    for key in list(dict.fromkeys(list(b) + list(a))):
        if key in b and key not in a:
            changes.append({"name": b[key][0], "before": b[key][1], "after": None, "change": "removed", "env": key.startswith("env:")})
        elif key in a and key not in b:
            changes.append({"name": a[key][0], "before": None, "after": a[key][1], "change": "added", "env": key.startswith("env:")})
        elif b[key][1] != a[key][1]:
            changes.append({"name": a[key][0], "before": b[key][1], "after": a[key][1], "change": "changed", "env": key.startswith("env:")})
    return changes


def _variant_for_profile(profile_id: str) -> str:
    for p in core.cookbook_state()["presets"]:
        if (p.get("fields") or {}).get("profile_id") == profile_id:
            return variant_id(p)
    return ""


@bp.post("/api/profiles/diff")
def profiles_diff():
    """Before saving: what would change, which Argos model it is, and whether that model is loaded right now."""
    c, d = ctx(), body()
    new = d.get("launch_command") or ""
    old = c.store.get_profile(d["profile_id"]) if d.get("profile_id") else None
    changes = diff_commands(old["launch_command"] if old else "", new)
    if old and (d.get("name") or old["name"]) != old["name"]:
        changes.insert(0, {"name": "profile name", "before": old["name"], "after": d.get("name"), "change": "changed", "env": False})
    variant = _variant_for_profile(old["profile_id"]) if old else ""
    running = None
    url = c.settings.get("integrations")["engine_url"]
    if url and variant:
        try:
            running = any(m.get("model") == variant for m in engine_api.running(url))
        except Exception:  # noqa: BLE001 - unknown, not "not running"
            running = None
    return ok(changes=changes, existing=bool(old), variant_id=variant, running=running, engine=bool(url))


@bp.post("/api/profiles/<profile_id>/apply")
def profiles_apply(profile_id):
    """After saving: hand the new command to Argos and, if asked, load that one model.

    Argos restarts only the model whose command changed; every other model stays loaded.
    """
    c, d = ctx(), body()
    if not c.store.get_profile(profile_id):
        return err("not found", 404)
    variant = _variant_for_profile(profile_id)
    url = c.settings.get("integrations")["engine_url"]
    steps = {"variant_id": variant, "exported": True, "refresh": "skipped", "load": "skipped"}
    if not url:
        steps["refresh"] = "no Argos URL set"
        return ok(**steps)
    try:
        engine_api.odysseus_refresh(url)
        steps["refresh"] = "ok"
    except Exception as exc:  # noqa: BLE001 - Argos may read the export file instead (stateFile)
        steps["refresh"] = f"Argos did not refresh: {exc}"
    if d.get("load") and variant:
        def load():
            time.sleep(float(d.get("delay_s", 3)))  # let Argos pick up the new config first
            try:
                engine_api.load_model(url, variant)
                c.event("profile", f"loaded {variant} in Argos with the new settings", data={"model": variant})
            except Exception as exc:  # noqa: BLE001
                c.event("profile", f"could not load {variant} in Argos: {exc}", level="warn", data={"model": variant})
        threading.Thread(target=load, daemon=True).start()
        steps["load"] = "started"
    c.event("profile", f"applied profile changes to Argos ({variant or 'no variant yet'})", data=steps)
    return ok(**steps)


# ----- where a profile runs (GPU nodes) -------------------------------------------------------
@bp.get("/api/profiles/<profile_id>/machines")
def profiles_machines(profile_id):
    """Where this profile's Argos model may run: the machines connected now, its pick, and which have its file."""
    c = ctx()
    if not c.store.get_profile(profile_id):
        return err("not found", 404)
    variant = _variant_for_profile(profile_id)
    url = c.settings.get("integrations")["engine_url"]
    out = {"variant_id": variant, "engine": bool(url), "enabled": False, "placement": False, "machines": [],
           "model": None, "picks_save": False}
    if not url:
        return ok(**out)
    try:
        data = engine_api.nodes(url)
    except Exception as exc:  # noqa: BLE001 - the editor just hides the choice
        return ok(**out, error=f"Argos did not answer: {exc}")
    out["enabled"], out["placement"], out["picks_save"] = bool(data.get("enabled")), bool(data.get("placement")), bool(data.get("picks_save"))
    out["machines"] = [n["name"] for n in data.get("nodes") or [] if n.get("online") and not n.get("disabled")]
    out["model"] = next((m for m in data.get("models") or [] if m.get("id") == variant), None)
    out["default_pick"] = data.get("default_pick") or []
    # copy missing models (Nodes page): these PCs can be sent a profile's files, so they are choices too
    out["copy_machines"] = [n["name"] for n in data.get("nodes") or []
                            if data.get("copy") and n.get("online") and not n.get("disabled") and n.get("copy")]
    out["rpc_machines"] = [n["name"] for n in data.get("nodes") or [] if n.get("online") and not n.get("disabled") and n.get("rpc")]
    # each machine's cards, for a placement that names one card (or several, split): {"local": [...], "pc2": [...]}
    cards = {"local": [{"id": str(c.get("id")), "gib": c.get("cap_gib")} for c in data.get("local") or []]}
    for n in data.get("nodes") or []:
        if n.get("online") and not n.get("disabled"):
            cards[n["name"]] = [{"id": str(g.get("id")), "name": g.get("name") or "", "gib": g.get("total_gib")} for g in n.get("gpus") or []]
    out["cards"] = cards
    return ok(**out)


@bp.put("/api/profiles/<profile_id>/machines")
def profiles_set_machines(profile_id):
    """Pick where this profile runs: ``{"machines": ["pc2", "local"]}`` in order, ``[]`` to follow the config.

    The pick is the engine's (Nodes shows the same one). A profile the engine does not list yet (just
    saved) is handed to it first."""
    c, d = ctx(), body()
    if not c.store.get_profile(profile_id):
        return err("not found", 404)
    machines = d.get("machines")
    if not isinstance(machines, list) or not all(isinstance(m, str) for m in machines):
        return err('send {"machines": ["pc2", "local"]}, or [] to follow the config')
    spread = bool(d.get("spread"))
    split = bool(d.get("split")) and not spread
    variant = _variant_for_profile(profile_id)
    if not variant:
        return err("this profile has no .gguf model, so Argos has no model to place")
    url = c.settings.get("integrations")["engine_url"]
    if not url:
        return err("no Argos URL set, so there is nowhere to save the pick", 409)
    def refused(exc: urllib.error.HTTPError) -> str:
        try:
            return json.loads(exc.read().decode() or "{}").get("error") or str(exc)
        except Exception:  # noqa: BLE001
            return str(exc)

    try:
        try:
            res = engine_api.set_model_machines(url, variant, machines, spread=spread, split=split)
        except urllib.error.HTTPError as exc:
            if exc.code != 404:
                return err(refused(exc))
            engine_api.odysseus_refresh(url)  # just saved: Argos does not list it yet
            res = engine_api.set_model_machines(url, variant, machines, spread=spread, split=split)
    except urllib.error.HTTPError as exc:
        return err(refused(exc), 502 if exc.code >= 500 else 400)
    except Exception as exc:  # noqa: BLE001
        return err(f"Argos did not answer: {exc}", 502)
    joiner = " and " if spread else " + " if split else " then "
    how = " at once" if spread else " (split across PCs)" if split else ""
    c.event("profile", f"{variant} runs on {joiner.join(res.get('pick') or []) or 'what the config says'}{how}",
            data={"model": variant, "pick": res.get("pick") or [], "spread": spread, "split": split})
    return ok(variant_id=variant, pick=res.get("pick") or [], spread=spread, split=split, note=res.get("note") or "")


# ----- cluster mode: how the other PCs are used ----------------------------------------------------------------------
# "pool": they run argos-node and lend their GPUs; this Argos picks the PC for each profile (GPUStack-style).
# "peers": each runs its own Argos; its models are listed here as <pc>/<model> and the PC is picked by name
# (llama-swap peers-style). The two compete for the same GPUs, so one is on at a time: "peers" switches the GPU nodes
# off (and remembers which), "pool" switches those back on and stops serving the peers.
NODES_OFF_KEY = "_cluster_nodes_off"


@bp.get("/api/cluster/mode")
def cluster_mode_get():
    from .. import providers
    from .security import _may_change
    if not _may_change():
        return err("log in to see this", 401)
    c = ctx()
    peers = [providers.public(p) for p in providers.listed(c.store) if p.get("peer")]
    for p in peers:
        hit = providers._catalog_cache.get(p["url"])
        p["model_count"] = len(hit[1]) if hit else None
    return ok(mode=providers.cluster_mode(c.store), modes=list(providers.MODES), peers=peers)


@bp.put("/api/cluster/mode")
def cluster_mode_set():
    from .. import providers
    from .security import _may_change
    if not _may_change():
        return err("log in to change this", 401)
    c, d = ctx(), body()
    mode = d.get("mode")
    if mode not in providers.MODES:
        return err(f"mode is one of {', '.join(providers.MODES)}")
    before = providers.cluster_mode(c.store)
    url = c.settings.get("integrations")["engine_url"]
    switched, problems = [], []
    if url and mode != before:
        try:
            nodes = engine_api.nodes(url).get("nodes") or []
        except Exception as exc:  # noqa: BLE001 - the mode still changes; say what was not done
            nodes, problems = [], [f"Argos did not answer, so the GPU nodes were not switched: {exc}"]
        if mode == "peers":
            for n in nodes:
                if not n.get("disabled"):
                    try:
                        engine_api.set_node_enabled(url, n["name"], False)
                        switched.append(n["name"])
                    except Exception as exc:  # noqa: BLE001
                        problems.append(f"{n['name']}: {exc}")
            c.store.set_setting(NODES_OFF_KEY, switched)
        else:
            for name in c.store.get_settings().get(NODES_OFF_KEY) or []:
                try:
                    engine_api.set_node_enabled(url, name, True)
                    switched.append(name)
                except Exception as exc:  # noqa: BLE001
                    problems.append(f"{name}: {exc}")
            c.store.set_setting(NODES_OFF_KEY, [])
    c.store.set_setting(providers.MODE_KEY, mode)
    if mode == "peers":
        providers.warm_prices([p for p in providers.listed(c.store) if p.get("peer")])  # their model lists, now
    c.event("cluster", f"cluster mode {before} -> {mode}" + (f"; GPU nodes switched {'off' if mode == 'peers' else 'on'}: {', '.join(switched)}" if switched else ""),
            data={"mode": mode, "nodes": switched, "problems": problems})
    return ok(mode=mode, nodes=switched, problems=problems)


__all__ = ["bp", "diff_commands"]
