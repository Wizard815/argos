"""Playground -> Checklists: graded prompt checklists (YAML or Inspect AI tasks) against a model, and the
Assistant reading the failures."""
from __future__ import annotations

import json

from flask import Blueprint, Response, request

from ..checklists import ASK_DEFAULT, ITEM_ASK_DEFAULT, ChecklistError, assistant_brief, inspect_available, run_csv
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
        t = {"model": m["base_model"] or "model", "base_url": m["url"].rstrip("/") + "/v1", "label": m["label"],
             "profile_name": m["profile_name"], "command": m["command"], "judge_url": url.rstrip("/") + "/v1" if url else ""}
        launch = c.runner.get(m["id"]) if m["where"] != "engine" else None
        if launch:  # a Playground launch: Logs -> Checklist runs copies its log file
            t["launch_log"] = launch.log_path
        elif "/upstream/" in m["url"]:  # the engine's own name for it, which its log is under
            from urllib.parse import unquote
            t["engine_model"] = unquote(m["url"].rstrip("/").rsplit("/upstream/", 1)[1])
        return t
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


MOE_FLAGS = ("n-cpu-moe", "cpu-moe", "override-tensor")


def _base_name(model: str) -> str:
    return model.split("/")[-1].split("--")[0]


def model_info(c, model: str, command: str = "") -> list[dict]:
    """What Argos knows about a model, as label/value facts: its Inventory record (size, VRAM it took, quant,
    cache, GPUs, speeds) and what its launch command sets (context, cache, offload, MoE experts on CPU)."""
    from ..inventory import extract
    facts: list[dict] = []
    add = lambda label, value: value not in (None, "", [], "?") and facts.append({"label": label, "value": str(value)})  # noqa: E731
    base = _base_name(model)
    row = None
    try:
        rows = c.inventory.models_summary()
        row = next((r for r in rows if r["model_id"] == base or r["name"] == base), None) \
            or next((r for r in rows if base and (base in r["model_id"] or r["model_id"] in base)), None)
    except Exception:  # noqa: BLE001 - no inventory yet: the command still says a lot
        row = None
    f = extract(command) if command else {}
    if row:
        add("VRAM", f"{row['vram_gib_avg']:.1f} GiB" if row.get("vram_gib_avg") else None)
        add("File", f"{row['size_gib']} GiB" if row.get("size_gib") else None)
        add("Arch", row.get("arch"))
    add("Quant", f.get("quant") or (", ".join(row["quants"]) if row and row.get("quants") else None))
    add("Context", f"{int(f['ctx']):,}" if str(f.get("ctx") or "").isdigit() else f.get("ctx"))
    kv = "/".join(x for x in (f.get("cache_k"), f.get("cache_v")) if x)
    add("KV cache", kv or (", ".join(row["cache"]) if row and row.get("cache") else None))
    add("GPU layers", f.get("ngl"))
    flags = f.get("flags") or {}
    moe = [f"{k}={v}" if v is not True else k for k, v in flags.items() if k in MOE_FLAGS]
    add("MoE / offload", ", ".join(moe))
    add("Split", f.get("split_mode") or (", ".join(x for x in row["split_modes"] if x) if row else None))
    add("Flash attn", flags.get("flash-attn"))
    if row:
        add("GPUs", ", ".join(row.get("gpus") or []))
        d, p = row.get("decode"), row.get("prefill")
        add("Decode", f"{d['min']}-{d['max']} t/s" if d else None)
        add("Prefill", f"{p['min']}-{p['max']} t/s" if p else None)
        add("Loads", f"{row['sessions']} ({row['loaded_seconds'] / 3600:.1f} h)" if row.get("sessions") else None)
    return facts


def _info_lines(c, run: dict) -> list[str]:
    t = run.get("target") or {}
    facts = model_info(c, t.get("model") or "", t.get("command") or "")
    return ["Inventory and launch facts: " + "; ".join(f"{x['label']} {x['value']}" for x in facts)] if facts else []


@bp.get("/api/checklists/model-info")
def checklists_model_info():
    """The info block beside the model picker: ``?model=`` (an engine model) or ``?running=`` (a launch)."""
    c = ctx()
    try:
        t = _target(c, {"model": request.args.get("model"), "running": request.args.get("running")})
    except LookupError as exc:
        return err(str(exc), 404)
    return ok(facts=model_info(c, t["model"], t["command"]), command=t["command"], profile_name=t["profile_name"])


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


@bp.get("/api/checklists/<cid>/download")
def checklists_download(cid):
    cl = ctx().checklists.library.get(cid)
    if not cl:
        return err("no such checklist", 404)
    with open(cl.path, encoding="utf-8") as f:
        text = f.read()
    return Response(text, mimetype="text/x-python" if cl.kind == "inspect" else "application/yaml",
                    headers={"Content-Disposition": f'attachment; filename="{cl.path.rsplit("/", 1)[-1]}"'})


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
                                 inspect_args={"task": d.get("task") or "", "limit": d.get("limit") or ""},
                                 run_code=bool(d.get("run_code")))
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


@bp.get("/api/checklists/runs/<run_id>/export")
def checklists_run_export(run_id):
    """A run to keep or share: ``?format=json`` (everything, log included) or ``csv`` (a row per answer)."""
    run = ctx().checklists.get(run_id)
    if not run:
        return err("no such run", 404)
    name = f"{run['checklist']['id']}-{run_id}"
    if request.args.get("format") == "csv":
        return Response(run_csv(run), mimetype="text/csv", headers={"Content-Disposition": f'attachment; filename="{name}.csv"'})
    return Response(json.dumps(run, indent=1), mimetype="application/json",
                    headers={"Content-Disposition": f'attachment; filename="{name}.json"'})


@bp.post("/api/checklists/runs/<run_id>/grade")
def checklists_grade(run_id):
    """Grade a finished test's rubric items now: ``{judge}`` = self, assistant or an engine model."""
    c = ctx()
    judge = str(body().get("judge") or "").strip()
    if not judge:
        return err("pick a judge")
    url = _engine(c)
    try:
        run = c.checklists.grade(run_id, judge, url.rstrip("/") + "/v1" if url else "")
    except LookupError as exc:
        return err(str(exc), 404)
    except ChecklistError as exc:
        return err(str(exc))
    except RuntimeError as exc:
        return err(str(exc), 409)
    c.event("bench", f"checklist {run['checklist']['name']} graded with {judge}: {run['score']['passed']}/{run['score']['total']}",
            data={"checklist_run": run_id})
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
    d = body()
    item_id = str(d.get("item_id") or "")
    question = str(d.get("question") or "").strip() or (ITEM_ASK_DEFAULT if item_id else ASK_DEFAULT)
    try:
        brief = assistant_brief(run, item_id=item_id, extra=_info_lines(c, run))
    except LookupError as exc:
        return err(str(exc), 404)
    try:
        answer = c.assistant.ask(question, brief, f"A checklist benchmark run{', one item' if item_id else ''}")
    except Exception as exc:  # noqa: BLE001 - the assistant may not be set up
        return err(f"the assistant could not answer: {exc}", 502)
    return ok(answer=answer, question=question)
