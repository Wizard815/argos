"""Models -> Convert: safetensors models and LoRAs to GGUF through argos-convert (src/convert.py)."""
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
        m = _managers[id(c.store)] = Conversions(c.store, c.settings, c.downloads, c.event)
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
    return ok(converter=m.health(), jobs=m.list(), folders=folders(ctx().settings.get("paths")["models_dir"]),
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
