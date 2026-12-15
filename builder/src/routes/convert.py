"""Models -> Convert: safetensors models and LoRAs to GGUF inside Argos (src/convert.py)."""
from __future__ import annotations

from flask import Blueprint, request

from ..convert import Conversions, ConvertError, folders
from ..downloader import DownloadError
from ..web import body, ctx, err, ok

bp = Blueprint("convert", __name__)
_managers: dict[int, Conversions] = {}


def manager() -> Conversions:
    c = ctx()
    m = _managers.get(id(c.store))
    if m is None or m.store is not c.store:
        def parts() -> dict:
            from ..runners import convert_parts
            rec = c.runners.records().get("convert")
            return convert_parts(c.runners.folder(rec)) if rec and rec.get("enabled", True) else {"installed": False, "detail": "switched off"}

        m = _managers[id(c.store)] = Conversions(c.store, c.settings, c.downloads, c.event, parts)
    return m


def _quants(d: dict):
    q = d.get("quants")
    if q is None:
        return None
    if isinstance(q, str):
        q = [x for x in q.replace(" ", "").split(",") if x]
    if not isinstance(q, list):
        raise ConvertError("quants: a list such as [\"Q4_K_M\", \"Q8_0\"]")
    return q


@bp.get("/api/convert")
def convert_state():
    """The converter's health, the jobs, and the folders here that could be converted."""
    m = manager()
    jobs = m.list()
    return ok(converter=m.health(), jobs=jobs, folders=folders(ctx().settings.get("paths")["models_dir"], jobs=jobs),
              settings={k: v for k, v in ctx().settings.public()["convert"].items()})


@bp.get("/api/convert/plan")
def convert_plan():
    try:
        return ok(plan=manager().plan((request.args.get("repo") or "").strip()))
    except DownloadError as exc:
        return err(str(exc), 502)
    except ConvertError as exc:
        return err(str(exc))


@bp.post("/api/convert")
def convert_start():
    """{repo} or {folder} (relative to the models folder), with quants, name, delete_sources (repo only), base
    (a LoRA's base model repo, when its adapter_config.json does not say)."""
    d = body()
    try:
        if d.get("repo"):
            job = manager().start_repo(str(d["repo"]).strip(), _quants(d), str(d.get("name") or ""),
                                       d.get("delete_sources") if isinstance(d.get("delete_sources"), bool) else None)
        elif d.get("folder"):
            job = manager().start_folder(str(d["folder"]), _quants(d), str(d.get("name") or ""), str(d.get("base") or ""))
        else:
            return err("give a repo (org/name) or a folder in the models folder")
    except DownloadError as exc:
        return err(str(exc), 502)
    except ConvertError as exc:
        return err(str(exc))
    return ok(job=job)


@bp.post("/api/convert/<job_id>/cancel")
def convert_cancel(job_id):
    return ok() if manager().cancel(job_id) else err("not running", 404)


@bp.post("/api/convert/<job_id>/retry")
def convert_retry(job_id):
    """Start a failed job again, reusing its downloads; {"fix": true} first makes the fix the job's help offers."""
    try:
        return ok(job=manager().retry(job_id, bool(body().get("fix"))))
    except DownloadError as exc:
        return err(str(exc), 502)
    except ConvertError as exc:
        return err(str(exc))


@bp.delete("/api/convert/<job_id>")
def convert_clear(job_id):
    """Forget a job; a failed one's downloaded leftovers in .convert/ go with it."""
    try:
        return ok(**manager().clear(job_id))
    except ConvertError as exc:
        return err(str(exc))


@bp.post("/api/convert/folder/delete")
def convert_delete_folder():
    """Delete a safetensors folder that has been converted: {"folder": rel}."""
    try:
        return ok(**manager().delete_folder(str(body().get("folder") or "")))
    except ConvertError as exc:
        return err(str(exc))
