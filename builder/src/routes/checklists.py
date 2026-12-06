"""Benchmarks -> Checklists: graded prompt checklists (YAML or Inspect AI tasks) against a model, and the
Assistant reading the failures."""
from __future__ import annotations

from flask import Blueprint, request

from ..checklists import ASK_DEFAULT, ChecklistError, assistant_brief, inspect_available
from ..integrations import engine_api
from ..web import body, ctx, err, ok

bp = Blueprint("checklists", __name__)


def _engine(c) -> str:
    return (c.settings.get("integrations") or {}).get("engine_url") or ""


def _models(c) -> list[str]:
    url = _engine(c)
    if not url:
        return []
    try:
        return sorted(engine_api.model_ids(url, timeout=3.0))
    except Exception:  # noqa: BLE001 - an engine that is down lists nothing
        return []


def _target(c, d: dict) -> dict:
    """The model a run asks: a model the engine serves (by name; it loads it if needed), or a Playground
    launch that is running. With the launch command and profile it runs with, to tie results to settings."""
    url = _engine(c)
    if d.get("running"):
        from .bench import _running
        m = next((x for x in _running(c) if x["id"] == d["running"]), None)
        if not m:
            raise LookupError("that model is not running (or not ready yet)")
        return {"model": m["base_model"] or "model", "base_url": m["url"].rstrip("/") + "/v1", "label": m["label"],
                "profile_name": m["profile_name"], "command": m["command"], "judge_url": url.rstrip("/") + "/v1" if url else ""}
    model = str(d.get("model") or "").strip()
    if not model:
        raise LookupError("pick a model to test")
    if not url:
        raise LookupError("the engine is not running, so there is no model to ask")
    command, profile = "", ""
    try:
        command = (engine_api.model_launch(url, model, timeout=3.0) or {}).get("cmd") or ""
    except Exception:  # noqa: BLE001 - recorded without it
        pass
    try:
        from .core import _engine_profile
        profile = _engine_profile(c, model, command)[1]
    except Exception:  # noqa: BLE001
        pass
    return {"model": model, "base_url": url.rstrip("/") + "/v1", "label": model, "profile_name": profile,
            "command": command, "judge_url": url.rstrip("/") + "/v1"}


@bp.get("/api/checklists")
def checklists_list():
    c = ctx()
    cur = c.checklists.current()
    return ok(checklists=[x.to_dict() for x in c.checklists.library.list()], inspect=bool(inspect_available()),
              running=cur.to_dict(full=False) if cur else None)


@bp.get("/api/checklists/targets")
def checklists_targets():
    """What a run can ask (the engine's models, launches up now) and grade with (any engine model)."""
    c = ctx()
    from .bench import _running
    running = [{"id": m["id"], "label": m["label"], "where": m["where"]} for m in _running(c)]
    return ok(models=_models(c), running=running)


@bp.post("/api/checklists")
def checklists_add():
    """Import one: ``{filename, text, replace}`` (a .yaml checklist or an Inspect .py task file)."""
    d = body()
    text = str(d.get("text") or "")
    if not text.strip():
        return err("the file is empty")
    try:
        cl = ctx().checklists.library.add(str(d.get("filename") or ""), text, bool(d.get("replace")))
    except ChecklistError as exc:
        return err(str(exc))
    ctx().event("bench", f"checklist imported: {cl.name} ({cl.kind})")
    return ok(checklist=cl.to_dict())


@bp.get("/api/checklists/<cid>/source")
def checklists_source(cid):
    try:
        return ok(source=ctx().checklists.library.source(cid))
    except LookupError:
        return err("no such checklist", 404)


@bp.delete("/api/checklists/<cid>")
def checklists_delete(cid):
    if not ctx().checklists.library.delete(cid):
        return err("no such imported checklist (built-in ones stay)", 404)
    return ok()


@bp.post("/api/checklists/run")
def checklists_run():
    """``{checklist_id, model | running, judge, temperature, top_p, max_tokens, repeats, task, limit}``"""
    c, d = ctx(), body()
    cl = c.checklists.library.get(str(d.get("checklist_id") or ""))
    if not cl:
        return err("no such checklist", 404)
    try:
        target = _target(c, d)
    except LookupError as exc:
        return err(str(exc), 404)
    overrides = {}
    for key, cast in (("temperature", float), ("top_p", float), ("max_tokens", int), ("seed", int)):
        v = d.get(key)
        if v not in (None, ""):
            try:
                overrides[key] = cast(v)
            except (TypeError, ValueError):
                return err(f"{key} must be a number")
    try:
        run = c.checklists.start(cl, target, overrides, judge=str(d.get("judge") or ""), repeats=int(d.get("repeats") or 1),
                                 inspect_args={"task": d.get("task") or "", "limit": d.get("limit") or ""})
    except ChecklistError as exc:
        return err(str(exc))
    except RuntimeError as exc:
        return err(str(exc), 409)
    c.event("bench", f"checklist {cl.name} started on {target['label']}", data={"checklist_run": run.run_id})
    return ok(run=run.to_dict())


@bp.get("/api/checklists/runs")
def checklists_runs():
    c = ctx()
    cur = c.checklists.current()
    runs = c.checklists.library.runs()
    if cur:
        runs = [cur.to_dict(full=False)] + [r for r in runs if r["run_id"] != cur.run_id]
    cid = request.args.get("checklist")
    if cid:
        runs = [r for r in runs if r["checklist"]["id"] == cid]
    return ok(runs=runs)


@bp.get("/api/checklists/runs/<run_id>")
def checklists_run_get(run_id):
    run = ctx().checklists.get(run_id)
    if not run:
        return err("no such run", 404)
    return ok(run=run)


@bp.post("/api/checklists/runs/<run_id>/stop")
def checklists_run_stop(run_id):
    if not ctx().checklists.stop(run_id):
        return err("that run is not running", 404)
    return ok()


@bp.delete("/api/checklists/runs/<run_id>")
def checklists_run_delete(run_id):
    c = ctx()
    cur = c.checklists.current()
    if cur and cur.run_id == run_id:
        return err("stop it first", 409)
    if not c.checklists.library.delete_run(run_id):
        return err("no such run", 404)
    return ok()


@bp.post("/api/checklists/runs/<run_id>/ask")
def checklists_ask(run_id):
    """The Assistant reads the run (setup, score, every failure with its answer and reasons) and says why it
    failed and what to change in the launch command or sampling."""
    c = ctx()
    run = c.checklists.get(run_id)
    if not run:
        return err("no such run", 404)
    if run.get("running"):
        return err("wait for the run to finish", 409)
    question = str(body().get("question") or "").strip() or ASK_DEFAULT
    try:
        answer = c.assistant.ask(question, assistant_brief(run), "A checklist benchmark run")
    except Exception as exc:  # noqa: BLE001 - the assistant may not be set up
        return err(f"the assistant could not answer: {exc}", 502)
    return ok(answer=answer, question=question)
