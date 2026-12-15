"""LoRA adapters: list the ones in the models folder, say what each is for, find and download more.

A LoRA is a small GGUF that changes how one kind of model answers (a style, a skill, a character). It is never run
on its own: a profile adds it with --lora-scaled FILE:STRENGTH (Builder -> LoRAs). What each one does comes from three
places, best first: your own note, its Hugging Face card (read when Argos downloads it, or with "Read its card"), and
the description in its header.
"""
from __future__ import annotations

import os
import shlex
import time

from flask import Blueprint, request

from ..downloader import REPO_ID, DownloadError, _safe_relpath
from ..gguf import read_base_repos
from ..library import LORA_INFO_KEY, forget_scans, lora_fit, scan_loras, scan_models
from ..web import body, ctx, err, ok

bp = Blueprint("loras", __name__)
NOTE_MAX = 2000
LORA_FLAGS = ("--lora", "--lora-scaled")


def _root() -> str:
    return ctx().settings.get("paths")["models_dir"]


def _info() -> dict:
    v = ctx().store.get_settings().get(LORA_INFO_KEY)
    return v if isinstance(v, dict) else {}


def _save_info(data: dict) -> None:
    ctx().store.set_setting(LORA_INFO_KEY, {k: v for k, v in sorted(data.items()) if v})


def lora_paths(command: str) -> list[str]:
    """The adapter files a launch command loads: every --lora and --lora-scaled value, comma lists split, the
    :strength cut off."""
    try:
        words = shlex.split(command or "")
    except ValueError:
        words = (command or "").split()
    out: list[str] = []
    for i, w in enumerate(words):
        flag, _, joined = w.partition("=")
        if flag not in LORA_FLAGS:
            continue
        value = joined if joined else (words[i + 1] if i + 1 < len(words) else "")
        for item in value.split(","):
            item = item.strip()
            if flag == "--lora-scaled" and ":" in item:
                item = item.rsplit(":", 1)[0]
            if item:
                out.append(item)
    return out


def _model_for(path: str, model_id: str) -> tuple[str, str]:
    """(file, name) of the model a profile runs: its --model path when that file is here, else the library entry
    with the same Argos id or file name."""
    models = scan_models(_root())
    hit = next((m for m in models if path and m["path"] == path), None) \
        or next((m for m in models if model_id and m["id"] == model_id), None) \
        or next((m for m in models if path and os.path.basename(m["path"]) == os.path.basename(path)), None)
    if hit:
        return hit["path"], hit["name"]
    return (path if path and os.path.isfile(path) else ""), ""


@bp.get("/api/loras")
def loras_list():
    """Every LoRA in the models folder with what it is for. With ?model=<path or file> (and &model_id=), each one says
    how it goes with that model (fit) and the model's Hugging Face base repos come back too, for Find."""
    c = ctx()
    root = _root()
    info = _info()
    rows = scan_loras(root)
    profiles = c.store.list_profiles()
    model_file, model_name = _model_for(request.args.get("model") or "", request.args.get("model_id") or "")
    asked = bool(request.args.get("model") or request.args.get("model_id"))
    for r in rows:
        extra = info.get(r["rel"]) or {}
        r["note"] = extra.get("note") or ""
        r["about"] = extra.get("about") or ""
        r["repo"] = r["repo"] or extra.get("repo") or ""
        r["about_source"] = "card" if r["about"] else ("header" if r["description"] else "")
        r["about"] = r["about"] or r["description"]
        r["used_by"] = [p["name"] for p in profiles
                        if any(lp == r["path"] or lp.endswith("/" + r["rel"]) or lp == r["rel"]
                               for lp in lora_paths(p.get("launch_command") or ""))]
        if asked:
            r["fit"] = lora_fit(r, model_file, model_name)
    out = {"loras": rows, "models_dir": root, "exists": os.path.isdir(root)}
    if asked:
        out["model"] = {"path": model_file, "name": model_name, "base_repos": read_base_repos(model_file) if model_file else []}
    return ok(**out)


def _known(rel: str):
    rel = str(rel or "")
    return next((r for r in scan_loras(_root()) if r["rel"] == rel), None)


@bp.put("/api/loras/note")
def loras_note():
    """{rel, note}: your own words on what this LoRA does and when to use it. "" clears it."""
    d = body()
    row = _known(d.get("rel"))
    if not row:
        return err("no such LoRA in the models folder", 404)
    note = str(d.get("note") or "").strip()
    if len(note) > NOTE_MAX:
        return err(f"keep the note under {NOTE_MAX} characters")
    data = _info()
    entry = dict(data.get(row["rel"]) or {})
    entry["note"] = note
    data[row["rel"]] = {k: v for k, v in entry.items() if v}
    _save_info(data)
    return ok(rel=row["rel"], note=note)


@bp.post("/api/loras/about")
def loras_about():
    """{rel, repo?}: read the LoRA's Hugging Face card and keep its first paragraph as what it does. The repo comes
    from its header or its download; one given here is remembered for next time."""
    d = body()
    row = _known(d.get("rel"))
    if not row:
        return err("no such LoRA in the models folder", 404)
    data = _info()
    entry = dict(data.get(row["rel"]) or {})
    repo = str(d.get("repo") or row["repo"] or entry.get("repo") or "").strip()
    if not REPO_ID.match(repo):
        return err("which Hugging Face repo is it from? Give it as org/name")
    try:
        about = ctx().downloads.client().card_summary(repo)
    except DownloadError as exc:
        return err(str(exc), 502)
    entry.update(repo=repo, about=about, about_at=time.time())
    data[row["rel"]] = {k: v for k, v in entry.items() if v}
    _save_info(data)
    return ok(rel=row["rel"], repo=repo, about=about)


@bp.get("/api/loras/find")
def loras_find():
    """Hugging Face repos with GGUF LoRAs: ?base=org/name (made for that model) and/or ?q=words."""
    base, q = (request.args.get("base") or "").strip(), (request.args.get("q") or "").strip()
    if not base and len(q) < 2:
        return err("give a base model (org/name) or at least two characters to search for")
    if base and not REPO_ID.match(base):
        return err("base must look like org/name")
    try:
        return ok(results=ctx().downloads.client().loras(base, q))
    except DownloadError as exc:
        return err(str(exc), 502)


@bp.get("/api/loras/repo")
def loras_repo():
    """A LoRA repo's GGUF files and the first paragraph of its card, before you download."""
    repo = (request.args.get("id") or "").strip()
    client = ctx().downloads.client()
    try:
        info = client.repo(repo)
    except DownloadError as exc:
        return err(str(exc), 502)
    try:
        about = client.card_summary(info["id"])
    except DownloadError:
        about = ""
    dest = os.path.join(_root(), "loras", info["id"].split("/")[-1])
    files = [{**f, "downloaded": os.path.exists(os.path.join(dest, f["name"]))} for f in info["files"]]
    has_st = any(f["name"].endswith(".safetensors") for f in info.get("all") or [])
    return ok(id=info["id"], files=files, about=about, dest=dest, has_safetensors=has_st)


@bp.post("/api/loras/download")
def loras_download():
    """{repo, file, about?}: download one GGUF LoRA into <models>/loras/<repo name>/ and remember where it came
    from and what its card says it does."""
    c, d = ctx(), body()
    repo, name = str(d.get("repo") or ""), str(d.get("file") or "")
    if not REPO_ID.match(repo):
        return err("repo must look like org/name")
    if not name.lower().endswith(".gguf"):
        return err("pick a .gguf file: llama-server loads LoRAs only as GGUF")
    try:
        _safe_relpath(name)
        info = c.downloads.client().repo(repo)
        sizes = {f["name"]: f["size"] for f in info["files"]}
        if name not in sizes:
            return err(f"not in that repo: {name}")
        subdir = os.path.join("loras", info["id"].split("/")[-1])
        job = c.downloads.start(info["id"], [{"name": name, "size": sizes[name]}], subdir=subdir)
    except DownloadError as exc:
        return err(str(exc), 502)
    rel = os.path.join(subdir, name)
    data = _info()
    entry = dict(data.get(rel) or {})
    entry["repo"] = info["id"]
    about = str(d.get("about") or "").strip()[:NOTE_MAX]
    if about:
        entry.update(about=about, about_at=time.time())
    data[rel] = entry
    _save_info(data)
    c.event("library", f"downloading LoRA {name} from {info['id']}")
    return ok(download=job, rel=rel)


@bp.post("/api/loras/delete")
def loras_delete():
    """{rel}: delete a LoRA file. Profiles that load it are named in the answer; they fail to start until you take
    it out of them."""
    c = ctx()
    row = _known(body().get("rel"))
    if not row:
        return err("no such LoRA in the models folder", 404)
    root = os.path.realpath(_root())
    real = os.path.realpath(row["path"])
    if not real.startswith(root + os.sep):
        return err("outside the models folder", 400)
    try:
        os.remove(real)
    except OSError as exc:
        return err(f"could not delete {row['file']}: {exc.strerror or exc}", 500)
    forget_scans()
    data = _info()
    data.pop(row["rel"], None)
    _save_info(data)
    used = [p["name"] for p in c.store.list_profiles() if any(lp.endswith(row["file"]) for lp in lora_paths(p.get("launch_command") or ""))]
    c.event("library", f"deleted LoRA {row['file']}", level="warn" if used else "info", data={"profiles": used})
    return ok(removed=row["path"], profiles=used)
