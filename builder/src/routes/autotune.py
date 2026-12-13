"""Playground -> Auto-tune: the form's choices, starting and watching a tune, and saving a run as a profile."""
from __future__ import annotations

import re
import time

from flask import Blueprint, request

from ..autotune import FRAMES, LABELS, LIMITS, SUGGESTED_EXTRAS, Rig, Session, Tune, TuneError, describe, normalize, weights_for
from ..command import parse_command
from ..integrations import engine_api
from ..web import body, ctx, err, ok

bp = Blueprint("autotune", __name__)


def _family(name: str, quant: str) -> str:
    """A model's name without its quant: the quants of one model share it."""
    base = name
    if quant:
        base = re.sub(r"[-_. ]*" + re.escape(quant) + r"\b", "", base, flags=re.IGNORECASE)
    return base.strip(" -_.") or name


def library(c) -> list[dict]:
    from ..library import scan_models, with_names
    names = c.store.get_settings().get("_model_names") or {}
    return [m for m in with_names(scan_models(c.settings.get("paths")["models_dir"]), names)
            if m.get("kind") not in ("embedding", "reranker", "classifier")]


def cards(c) -> list[dict]:
    from .models import hardware_info
    out = []
    for g in hardware_info().get("gpus") or []:
        gib = float(g.get("mem_total_mb") or 0) / 1024
        if gib and g.get("gpu") is not None:
            try:
                out.append({"gpu": int(g["gpu"]), "gib": round(gib, 1), "name": g.get("name") or ""})
            except (TypeError, ValueError):
                continue
    return out


def make_rig(c) -> Rig:
    """The tuner's hands: the Playground's runner and benchmark, Checklists, the Builder's estimate, Profiles."""
    from ..always import apply_always
    from ..library import model_id_for_command, prefab_command, prefab_with_launcher
    from ..runner import Runner
    from ..schedule_rows import estimate_command
    from ..servers import on_server
    from .core import _custom_cache, refresh_schedule

    rig = Rig()
    # the whole tune is one entry in Logs -> Benchmarks: every launch's output, in order
    # (opened at the first launch: a preview or a profile save builds a rig too, and launches nothing)
    from .. import runlogs
    logs: list = []

    def tune_log():
        if not logs:
            logs.append(runlogs.open_run("bench", f"autotune-{int(time.time() * 1000)}", "auto-tune", "", None,
                                         notes={"kind": "auto-tune: every launch it tried, in order"}))
        return logs[0]

    def launch(command: str, label: str):
        always = c.settings.get("always")
        command = apply_always(command, always if always["on_launch"] else {})[0]
        try:
            command = on_server(parse_command(command), c.servers.default_parts()).to_string()
        except ValueError:
            pass
        run = c.runner.launch(command, base_model="", profile_name=f"auto-tune: {label}"[:120])
        tune_log().line(f"launch {run.launch_id} ({label}): {runlogs.redact_command(command)}")
        tune_log().line(f"gpus: {runlogs.gpus(command, run.env)}")
        tune_log().follow(run.log_path, "[launch] ")
        return run

    def stop(run) -> None:
        c.runner.stop(run.launch_id)
        tune_log().unfollow(run.log_path)
        tune_log().line(f"launch {run.launch_id} stopped ({runlogs.exit_text(run.exit_code)})")

    def checklist(cid: str, target: dict, stop, timeout: float) -> dict:
        cl = c.checklists.library.get(cid)
        if not cl:
            raise LookupError(f"no checklist {cid}")
        run = c.checklists.start(cl, target, {}, judge="self", repeats=1, keep_log=False)
        t0 = time.time()
        while run.state == "running":
            if stop.is_set() or time.time() - t0 > timeout:
                c.checklists.stop(run.run_id)
                deadline = time.time() + 30
                while run.state == "running" and time.time() < deadline:
                    time.sleep(0.2)
                if stop.is_set():
                    raise InterruptedError
                return {"run_id": run.run_id, "name": cl.name, "state": "failed", "score": run.score(),
                        "error": f"still going after {timeout:.0f} s"}
            time.sleep(0.3)
        return {"run_id": run.run_id, "name": cl.name, "state": run.state, "score": run.score(), "error": run.error}

    def estimate(command: str) -> dict:
        _custom_cache()
        e = estimate_command(command)
        if not e.get("ok"):
            raise ValueError(e.get("error") or "no estimate")
        return e

    def base_command(model: dict, opts: dict) -> str:
        m = dict(model)
        if not opts.get("vision"):
            m["mmproj"] = []
        if not opts.get("mtp"):
            m["mtp_head"] = []
        prefab = prefab_with_launcher(c.settings.get("prefab"), c.servers.default_launcher())
        return prefab_command(m, prefab, port="${PORT}").to_string()

    def unload_engine() -> None:
        url = c.settings.get("integrations")["engine_url"]
        if url:
            engine_api._post(url.rstrip("/") + "/api/models/unload", 120.0)

    def save_profile(name: str, command: str, model: dict, notes: str) -> dict:
        d = {"name": name, "launch_command": command, "base_model": model.get("name") or "", "notes": notes,
             "model_id": model_id_for_command(command)}
        p = c.store.save_profile(d)
        try:
            c.inventory.observe_command(command, p["name"])
        except Exception:  # noqa: BLE001
            pass
        c.event("profile", f"auto-tune saved profile “{p['name']}”", data={"profile_id": p["profile_id"]})
        try:
            refresh_schedule()
        except Exception:  # noqa: BLE001 - picked up on the next poll
            pass
        return p

    def ask(system: str, user: str):
        return c.assistant.ask_json(system, user, 700)

    rig.launch = launch
    rig.health = lambda run: c.runner.health(run, timeout=1.0)
    rig.stop = stop
    rig.close = lambda state="": logs and logs[0].close("exit status 0" if state != "failed" else "exit status 1", state)
    rig.read_log = lambda run, tail: c.runner.read_log(run.launch_id, tail_bytes=tail) or ""
    rig.base_url = lambda run: c.runner._url(run, "")
    rig.bench = lambda url, words, n, timeout: Runner.bench_url(url, prompt_words=words, n_predict=n, timeout=timeout)
    rig.record = lambda run, timings, note: c.recorder.record(run.launch_id, timings=timings, note=note).get("run_id")
    rig.checklist = checklist
    rig.estimate = estimate
    rig.cards = lambda: cards(c)
    rig.model = lambda mid: next((m for m in library(c) if m["id"] == mid), None)
    rig.base_command = base_command
    rig.unload_engine = unload_engine
    rig.ask = ask
    rig.save_profile = save_profile
    rig.profile_names = lambda: {p["name"] for p in c.store.list_profiles()}
    rig.event = c.event
    return rig


@bp.get("/api/autotune")
def tunes():
    c = ctx()
    cur = c.autotune.current()
    return ok(tunes=c.autotune.list(), current=cur.tune_id if cur else None)


@bp.get("/api/autotune/options")
def options():
    """What the form offers: models grouped with their quants, the GPUs, the checklists, the bubbles."""
    c = ctx()
    groups: dict[str, dict] = {}
    for m in library(c):
        fam = _family(m["name"], m.get("quant") or "")
        g = groups.setdefault(fam, {"family": fam, "quants": []})
        from ..gguf import read_moe
        g["quants"].append({"id": m["id"], "name": m["name"], "quant": m.get("quant") or "", "size": m.get("total_size") or m.get("size") or 0,
                            "moe": bool(read_moe(m["path"])),
                            "vision": bool(m.get("mmproj")), "mtp": bool(m.get("mtp_head") or m.get("kind") == "mtp"),
                            "kind": m.get("kind")})
    for g in groups.values():
        g["quants"].sort(key=lambda q: q["size"])
        g["vision"] = any(q["vision"] for q in g["quants"])
        g["mtp"] = any(q["mtp"] for q in g["quants"])
        g["moe"] = any(q["moe"] for q in g["quants"])
    try:
        gpus = cards(c)
    except Exception:  # noqa: BLE001
        gpus = []
    checklists = [{"id": x.id, "name": x.name, "kind": x.kind, "builtin": x.builtin, "items": x.to_dict().get("items")}
                  for x in c.checklists.library.list() if not x.error]
    a = c.settings.get("assistant")
    return ok(models=sorted(groups.values(), key=lambda g: g["family"].lower()), gpus=gpus, checklists=checklists,
              frames=[{"id": k, "label": f["label"]} for k, f in FRAMES.items()], limits=LIMITS, extras=SUGGESTED_EXTRAS,
              profiles=[{"profile_id": p["profile_id"], "name": p["name"]} for p in c.store.list_profiles()],
              assistant=bool(a.get("model") or a.get("endpoint") or a.get("profile_id")))


@bp.post("/api/autotune/preview")
def preview():
    """What a tune would do with this form: the weights, where the search starts and what it changes."""
    c, d = ctx(), body()
    try:
        req = normalize(_with_profile(c, d))
    except TuneError as exc:
        return err(str(exc))
    tune = Tune(tune_id="tune-preview", request=req, weights=weights_for(req["frames"], req["text"]))
    s = Session(tune, make_rig(c), lambda: None)
    try:
        s.load_models()
        start = s.start_config(req["models"][0])
        fit, why, gib = s.fits(start)
        dims = [{"setting": k, "label": s.extras[int(k[1:])]["text"] if k.startswith("x") else LABELS[k], "values": v}
                for k, v in s.dims(start)]
    except Exception as exc:  # noqa: BLE001 - shown on the form
        return err(str(exc))
    return ok(request=req, weights=tune.weights, start={"config": start, "desc": describe(start, s.models, s.extras), "fits": fit, "why": why,
                                                         "gib": gib, "command": s.command(start).to_string()},
              dims=dims, cards=s.cards())


def _with_profile(c, d: dict) -> dict:
    pid = str(d.get("base_profile") or "")
    if pid:
        p = c.store.get_profile(pid)
        if not p:
            raise TuneError("no such profile")
        d = {**d, "base_command": p["launch_command"]}
        if not d.get("models") and p.get("model_id"):
            d["models"] = [p["model_id"]]
    return d


@bp.post("/api/autotune")
def start():
    c, d = ctx(), body()
    if c.benches.current() or c.checklists.current():
        return err("a benchmark or checklist is running: let it finish first, the tune would measure it too", 409)
    try:
        tune = c.autotune.start(_with_profile(c, d))
    except TuneError as exc:
        return err(str(exc))
    except RuntimeError as exc:
        return err(str(exc), 409)
    c.event("bench", f"auto-tune started: {tune.title()}", data={"tune_id": tune.tune_id})
    return ok(tune=tune.to_dict())


@bp.get("/api/autotune/<tune_id>")
def get(tune_id):
    try:
        t = ctx().autotune.get(tune_id)
    except TuneError as exc:
        return err(str(exc))
    if not t:
        return err("no such tune", 404)
    return ok(tune=t)


@bp.post("/api/autotune/<tune_id>/stop")
def stop(tune_id):
    if not ctx().autotune.stop(tune_id):
        return err("that tune is not running", 404)
    return ok()


@bp.delete("/api/autotune/<tune_id>")
def delete(tune_id):
    try:
        done = ctx().autotune.delete(tune_id)
    except TuneError as exc:
        return err(str(exc))
    return ok() if done else err("not found, or still running", 404)


@bp.post("/api/autotune/<tune_id>/save")
def save_run(tune_id):
    """Save one run's config as a profile, by hand (any run that worked, not only the ones the tune saved)."""
    c, d = ctx(), body()
    t = c.autotune.get(tune_id)
    if not t:
        return err("no such tune", 404)
    r = next((x for x in t["runs"] if x["n"] == int(d.get("run") or 0)), None)
    if not r or r["status"] != "ok":
        return err("pick a run that worked")
    name = re.sub(r"\s+", " ", str(d.get("name") or "")).strip()[:80]
    if not name:
        return err("give the profile a name")
    from ..gpu_pick import resolve
    cmd = parse_command(r["command"])
    try:
        resolve(cmd)
    except Exception:  # noqa: BLE001
        pass
    rig = make_rig(c)
    model = rig.model(r["config"]["model"]) or {"name": ""}
    p = rig.save_profile(name, cmd.to_string(), model, f"Auto-tune run #{r['n']}: {r['desc']}")
    return ok(profile=p)


@bp.get("/api/autotune/<tune_id>/log/<int:n>")
def run_log(tune_id, n):
    """A run's server log (while the launch's file is still there)."""
    c = ctx()
    t = c.autotune.get(tune_id)
    r = next((x for x in (t or {}).get("runs") or [] if x["n"] == n), None)
    if not r:
        return err("no such run", 404)
    text = c.runner.read_log(r["launch_id"], tail_bytes=request.args.get("tail", 200000, type=int)) if r.get("launch_id") else None
    return ok(log=text if text is not None else r.get("log_tail") or "")
