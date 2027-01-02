"""Flask backend for Argos.

Run with ``python -m src.app`` (or ``python src/app.py``) and open
http://localhost:7861 (Docker: http://localhost:8080, one port for the UI and the
OpenAI API; the builder passes every path it does not own to the engine). Environment variables set the defaults; most of them
can then be changed in the Settings view (stored in the database):

  ARGOS_DB                 SQLite file                      (default ./data.db)
  ARGOS_RUNS_DIR           launch logs                      (default ./runs)
  MODELS_DIR               GGUF library + download target   (default ./models)
  ARGOS_ENGINE_URL         the engine in this container      (default none; Docker sets http://127.0.0.1:8081)
  HF_ENDPOINT / HF_TOKEN   Hugging Face mirror and token for downloads
  ARGOS_SSH_DIR            SSH keys for servers          (default <db folder>/ssh)
  ARGOS_GPU_TOOLS_DIR      rocm-smi / nvidia-smi stand-ins that run on a server (default <db folder>/gpu-tools/bin)
  ARGOS_SERVERS_FILE       servers.yaml / .json that seeds the Servers view at start
  ARGOS_SERVERS            the same as JSON in the environment
  HOST / PORT              bind address                     (default 0.0.0.0:7861; Docker 8080)

The API launches arbitrary commands by design: only expose it on networks
where everyone who can reach it may run programs on this machine.
"""
from __future__ import annotations

import atexit
import logging
import json
import os
import urllib.parse
import signal
import sys
import threading
import time

from flask import Flask, redirect, request, send_from_directory

if __package__ in (None, ""):  # `python src/app.py`
    sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
    __package__ = "src"

from .assistant import Assistant  # noqa: E402
from .db import Store  # noqa: E402
from .downloader import Downloads  # noqa: E402
from . import engine_proxy, readcache  # noqa: E402
from .log_analyzer import parse_log_text  # noqa: E402
from .routes import assistant as assistant_routes  # noqa: E402
from .routes import runners as runners_routes  # noqa: E402
from .routes import mcp as mcp_routes  # noqa: E402
from .routes import power as power_routes  # noqa: E402
from .routes import security as security_routes  # noqa: E402
from .routes import bench as bench_routes, core, inventory as inventory_routes, logs, models, odysseus_hub, schedule, servers as servers_routes, workspace  # noqa: E402
from .measure import Measurer  # noqa: E402
from .runner import Runner  # noqa: E402
from .scheduler import Plans, idle_unload  # noqa: E402
from .runners import Runners  # noqa: E402
from .library import scan_media  # noqa: E402
from .servers import Servers, gguf_index, load_seed  # noqa: E402
from .integrations import engine_api  # noqa: E402
from .gpu_pick import note_cards  # noqa: E402
from .inventory import Inventory  # noqa: E402
from .library import scan_media, scan_models  # noqa: E402
from .memory import EmbedBursts, Memory  # noqa: E402
from .services import Analytics, Recorder  # noqa: E402
from .settings import Settings, env_defaults  # noqa: E402
from .telemetry import Collector  # noqa: E402
from .web import Ctx, err  # noqa: E402

log = logging.getLogger("argos.app")

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SLOW_REQUEST_S = 2.0  # a request slower than this is logged, so a stall shows up in the container log
UI_DIR = os.path.join(os.path.dirname(os.path.abspath(__file__)), "ui")


def _prewarm_library(settings) -> None:
    """Walk the models folder once, off the request path.

    The walk is cached, but the first request after a restart pays for it in
    full, and on a share that is seconds. Doing it here means the first page
    load is served from a warm cache instead of waiting for a walk.
    """
    try:
        models_dir = settings.get("paths")["models_dir"]
        scan_models(models_dir)
        scan_media(models_dir)
    except Exception:  # noqa: BLE001 - a warm-up must never stop the app
        log.exception("library prewarm failed")


def _prewarm_digest(assistant) -> None:
    """Build the assistant's digest once, off the request path.

    It is a dozen database queries plus whatever the tools answer, it is
    memoised after the first build, and until this ran the first viewer paid for
    it on a page load.
    """
    try:
        assistant.context_tokens()
    except Exception:  # noqa: BLE001 - a warm-up must never stop the app
        log.exception("assistant prewarm failed")


def _env_config() -> dict:
    env = os.environ.get
    return {
        "ROOT": ROOT,
        "DB": env("ARGOS_DB") or env("PROFILEBUILDER_DB", os.path.join(ROOT, "data.db")),
        "RUNS_DIR": env("ARGOS_RUNS_DIR") or env("PROFILEBUILDER_RUNS_DIR", os.path.join(ROOT, "runs")),
        "CHECKLISTS_DIR": env("ARGOS_CHECKLISTS_DIR", ""),  # default: "checklists" beside the runs folder
        "AUTOTUNE_DIR": env("ARGOS_AUTOTUNE_DIR", ""),  # default: "autotune" beside the runs folder
        "MODELS_DIR": env("MODELS_DIR", ""),
        "ENGINE_URL": env("ARGOS_ENGINE_URL", ""),
        "HF_ENDPOINT": env("HF_ENDPOINT", ""),
        "HF_TOKEN": env("HF_TOKEN", ""),
        "SSH_DIR": env("ARGOS_SSH_DIR", ""),
        "GPU_TOOLS_DIR": env("ARGOS_GPU_TOOLS_DIR", ""),
        "RUNNERS_DIR": env("ARGOS_RUNNERS_DIR", ""),
        "SERVERS_FILE": env("ARGOS_SERVERS_FILE", ""),
        "SERVERS_JSON": env("ARGOS_SERVERS", ""),
        "TELEMETRY": (env("ARGOS_TELEMETRY") or env("PROFILEBUILDER_TELEMETRY", "1")) not in ("0", "false", "off"),
        "BACKGROUND": True,  # tests turn the background thread off and drive it by hand
        # the web page password of a new install (first start only): unset = "admin", empty = no login
        "UI_PASSWORD": env("ARGOS_UI_PASSWORD"),
    }


def create_app(config: dict | None = None) -> Flask:
    cfg = {**_env_config(), **(config or {})}
    app = Flask(__name__, static_folder=None)
    app.config.update(cfg)

    store = Store(cfg["DB"])
    settings = Settings(store, env_defaults(cfg))
    from .always import load_presets
    load_presets(store)
    runner = Runner(cfg["RUNS_DIR"])
    analytics = Analytics(store)

    def event(kind, message, level="info", data=None):
        store.add_event(kind, message, level=level, data=data)

    def download_settings():
        s = settings.all()
        return {"models_dir": s["paths"]["models_dir"], **s["downloads"]}

    seen_exits: set[str] = set()

    def watch_exits():
        """Log launches that ended on their own (crash, OOM, bad flag)."""
        for run in runner.list():
            if run.running or run.launch_id in seen_exits:
                continue
            seen_exits.add(run.launch_id)
            if run.stopped:
                continue
            problem = parse_log_text(runner.read_log(run.launch_id, tail_bytes=20000) or "").error
            name = run.profile_name or run.base_model or run.launch_id
            event("launch", f"{name} exited with code {run.exit_code}" + (f": {problem}" if problem else ""),
                  level="error" if run.exit_code else "info", data={"launch_id": run.launch_id})

    def refresh_plan():
        with app.app_context():
            schedule.apply_plan(force=False)
            try:
                app.extensions["pb"].runners.apply()  # a new whisper model in the folder becomes an engine model
            except Exception as exc:  # noqa: BLE001 - one bad runner must not stop the tick
                log.warning("runners apply failed: %s", exc)

    inventory = Inventory(store, event)
    try:  # the last cards the telemetry saw: AMD or NVIDIA, before the first new reading
        note_cards(store.gpu_latest())
    except Exception:  # noqa: BLE001 - a hint, never a reason not to start
        pass
    memory = Memory(store, settings.all, event)
    memory.extra_sources.append(odysseus_hub.brain_source(settings.all))
    from .routes.images import memory_source as images_memory_source
    memory.extra_sources.append(images_memory_source(settings.all))  # the Images gallery: prompts, stars, notes

    bursts = EmbedBursts()

    def models_busy(pb) -> bool:
        """A model is working (a request in flight, a slot busy), the memory's own embedder aside."""
        try:
            embedder = pb.assistant.pick("embed")
            return any((m.get("in_flight") or m.get("slots")) and m.get("id") != embedder
                       for m in (pb.assistant._pool().get("models") or []))
        except Exception:  # noqa: BLE001 - unknown: treat as busy, the burst waits
            return True

    def watch_memory():
        """Keep the assistant's memory current: new records and their links every tick (no model). Embedding
        runs in bursts in downtime (at start, and once whenever no model has had a request for a minute, never
        while one is working): for any embedder with "quiet", for one on the CPU with "auto", never with
        "search" (Settings -> Assistant -> Memory -> When to embed)."""
        mem_cfg = settings.get("memory")
        if not mem_cfg["enabled"]:
            return
        memory.sync(budget=0, embed=False, fresh=False)
        pb = app.extensions.get("pb")
        when = memory.embed_when()
        if when == "search" or not (memory.vectors_on() and pb and pb.assistant):
            return
        if when == "auto" and not pb.assistant.embed_on_cpu():
            return
        if bursts.due(time.time(), models_busy(pb)):
            def run():
                try:
                    loaded = pb.assistant.models()["embed"]["state"] in ("ready", "starting")
                except Exception:  # noqa: BLE001 - unknown: as if it were not loaded
                    loaded = False
                if memory.burst(loaded=loaded):
                    memory.last_used = time.time()  # it worked: the idle timer starts from here
            threading.Thread(target=run, daemon=True, name="memory-burst").start()

    def watch_inventory():
        """Keep the load history current, and look for new models and settings every ten minutes."""
        with app.app_context():
            inventory_routes.sync_running()
            inventory_routes.refresh_if_due()

    pool_seen: dict = {"models": None, "queue_reported": {}, "gpu": {}, "measuring": {}}

    def gpu_used() -> dict[str, float]:
        return {str(g["gpu"]): float(g.get("mem_used_mb") or 0) for g in store.gpu_latest()}

    def measure_loads(now: dict, before: dict, gpu_before: dict, gpu_now: dict, pool: dict) -> None:
        """Measure what a model really takes: the VRAM the cards gained while it loaded and nothing else changed.

        The baseline is the look before the model started; the reading is the first look after it has been
        ready for a whole tick, so its buffers are allocated. Saved as the plan's measured size, which replaces
        the estimate on the Schedule page and in the engine's sizes."""
        measuring = pool_seen["measuring"]
        for mid, (state, _) in now.items():
            was = before.get(mid, ("stopped", ()))[0]
            if state in ("ready", "starting") and was not in ("ready", "starting") and gpu_before:
                measuring[mid] = {"gpu": gpu_before, "others": {k: v[0] for k, v in before.items() if k != mid}}
        for mid in list(measuring):
            state, cards = now.get(mid, ("stopped", ()))
            if state not in ("ready", "starting"):
                measuring.pop(mid)
                continue
            if state != "ready" or before.get(mid, ("",))[0] != "ready":
                continue
            m = measuring.pop(mid)
            others_now = {k: v[0] for k, v in now.items() if k != mid}
            if any(others_now.get(k, "stopped") != v for k, v in m["others"].items()):
                continue  # something else loaded or unloaded meanwhile: the difference is not this model's
            ids = [str(c) for c in cards] or sorted(gpu_now)
            per_card = [max(0.0, gpu_now.get(i, 0.0) - m["gpu"].get(i, 0.0)) / 1024 for i in ids]
            gib = sum(per_card)
            if gib < 0.2:
                continue
            info = next((x for x in pool.get("models") or [] if x.get("id") == mid), {})
            app.extensions["pb"].plans.set_measured(mid, gib, per_card, info.get("load_seconds") or None)
            with app.app_context():
                schedule.apply_plan(force=True)  # the engine sizes by this from now on, not in five minutes
            event("schedule", f"{mid} measured at {gib:.1f} GiB while loaded" + (f" on GPU {','.join(ids)}" if cards else ""),
                  data={"model": mid, "gib": round(gib, 2), "per_card": [round(x, 2) for x in per_card]})

    def watch_pool():
        """Log what the pool router did between two looks: models loaded, moved or unloaded, and long waits."""
        url = settings.get("integrations")["engine_url"]
        if not url:
            return
        try:
            pool = engine_api.pool_state(url)
        except Exception:  # noqa: BLE001 - the Live view shows connection problems
            return
        pb = app.extensions.get("pb")
        if pb is not None:  # the header's CPU watts show while a model runs on the CPU
            pb.schedule_state["cpu_models"] = [m["id"] for m in pool.get("models") or []
                                               if m.get("on_cpu") and m.get("state") in ("ready", "starting")]
        if not pool.get("enabled"):
            pool_seen["models"] = None
            return
        now = {m["id"]: (m["state"], tuple(m.get("cards") or [])) for m in pool.get("models") or []}
        before = pool_seen["models"]
        pool_seen["models"] = now
        gpu_before, gpu_now = pool_seen["gpu"], gpu_used()
        pool_seen["gpu"] = gpu_now
        if before is None:
            return
        try:
            measure_loads(now, before, gpu_before, gpu_now, pool)
        except Exception as exc:  # noqa: BLE001 - a failed measurement must not stop the pool log
            event("schedule", f"could not measure a load: {exc}", level="warn")
        size_of = {m["id"]: m.get("size_gib") for m in pool.get("models") or []}
        up = {m for m, (s, _) in now.items() if s in ("ready", "starting") and before.get(m, ("stopped",))[0] not in ("ready", "starting")}
        down = {m for m, (s, _) in now.items() if s == "stopped" and before.get(m, ("stopped",))[0] in ("ready", "starting")}
        for mid, (state, cards) in now.items():
            was = before.get(mid, ("stopped", ()))
            on = f" on GPU {','.join(cards)}" if cards else ""
            if mid in up:
                need = f"{size_of[mid]:.1f} GiB" if size_of.get(mid) else "its size"
                if down:
                    freed = ", ".join(f"{d} ({size_of[d]:.1f} GiB)" if size_of.get(d) else d for d in sorted(down))
                    why = f"; unloaded {freed} to make room, it needs {need}"
                else:
                    why = f"; it needs {need} and fit beside the others"
                event("schedule", f"{mid} loaded{on}{why}", data={"model": mid, "cards": list(cards), "evicted": sorted(down)})
            elif mid in down:
                if not up:
                    event("schedule", f"{mid} unloaded (no longer running: idle timeout, someone unloaded it, or it stopped)", data={"model": mid})
            elif state == "ready" and was[0] == "ready" and cards != was[1]:
                event("schedule", f"{mid} moved{on}", data={"model": mid, "cards": list(cards)})
        for q in pool.get("queue") or []:
            if q.get("waited_seconds", 0) > 30 and time.time() - pool_seen["queue_reported"].get(q["model"], 0) > 300:
                pool_seen["queue_reported"][q["model"]] = time.time()
                event("schedule", f"a request for {q['model']} has waited {q['waited_seconds']:.0f}s", level="warn",
                      data={"model": q["model"], "position": q.get("position")})

    def watch_assistant():
        """Unload the assistant's chat and embedding models once they sit unused for the set number of minutes."""
        app.extensions["pb"].assistant.unload_idle()

    def watch_loops():
        """The loop guard: a client sending the same request over and over is flagged, and stopped if set to."""
        pb = app.extensions.get("pb")
        if pb is None:
            return
        from .loop_guard import check
        check(pb.store, pb.settings, pb.settings.get("integrations").get("engine_url") or "",
              pb.schedule_state.setdefault("loops", {}), event, time.time())

    def watch_schedule():
        """Unload the models the schedule loaded once they sit unused for its own idle timer."""
        pb = app.extensions["pb"]
        idle_unload(pb.plans, pb.store, pb.settings.get("integrations").get("engine_url") or "", pb.event)

    collector = Collector(store, settings.all, event,
                          hooks=[watch_exits, refresh_plan, watch_pool, watch_inventory, watch_memory, watch_assistant, watch_loops,
                                 watch_schedule])
    plans = Plans(store)
    servers = Servers(store, cfg["SSH_DIR"] or os.path.join(os.path.dirname(os.path.abspath(cfg["DB"])), "ssh"), run=cfg.get("SSH_RUN"),
                      local_models=lambda: gguf_index([settings.get("paths")["models_dir"]]))
    servers.ensure_local()
    try:
        seeded = servers.seed(load_seed(cfg["SERVERS_FILE"], cfg["SERVERS_JSON"]), source="file")
        for problem in seeded["errors"]:
            event("server", f"servers seed: {problem}", level="warn")
    except Exception as exc:  # noqa: BLE001 - a bad seed file must not stop the app
        event("server", f"servers seed ignored: {exc}", level="warn")
    try:
        synced = servers.sync_setup(cfg.get("SETUP_ENV"))
        for name in synced["created"]:
            event("server", f"added {name} from setup")
        for problem in synced["errors"]:
            event("server", f"setup server: {problem}", level="warn")
        if synced["waiting"]:
            event("server", f"setup servers not added yet: {synced['waiting']}", level="warn")
    except Exception as exc:  # noqa: BLE001 - setup's servers must not stop the app
        event("server", f"setup servers ignored: {exc}", level="warn")
    app.extensions["pb"] = Ctx(
        store=store, settings=settings, runner=runner, recorder=Recorder(store, runner), analytics=analytics,
        downloads=Downloads(store, download_settings, event), collector=collector,
        assistant=Assistant(store, settings, runner, analytics, event, inventory, memory, plans=plans),
        plans=plans, measurer=Measurer(runner, plans, lambda: collector.sample(), event), inventory=inventory,
        memory=memory, servers=servers,
        runners=Runners(store, settings, event, lambda: settings.get("paths")["models_dir"], scan_media))
    app.extensions["pb"].assistant.runners = app.extensions["pb"].runners
    app.extensions["pb"].runners.servers = servers  # a runner in another container reaches it like a llama.cpp server
    from . import others_vram

    def _read_others():
        """What each runner outside Argos holds on the GPUs (Engines -> Others)."""
        pb = app.extensions["pb"]
        rec = pb.runners.records()
        if not any(r.get("enabled", True) and pb.runners.where(r) != "here" for r in rec.values()):
            return {}
        from .routes.logs import gpu_listing_for
        try:
            listing = gpu_listing_for(pb)
        except Exception:  # noqa: BLE001 - measured over SSH all the same
            listing = None
        return others_vram.measure(pb.runners, pb.servers, listing)

    app.extensions["pb"].others_monitor = others_vram.Monitor(_read_others)
    from .mcp_gateway import Gateway as MCPGateway
    app.extensions["pb"].mcp = MCPGateway(store)
    atexit.register(app.extensions["pb"].mcp.close)
    memory.pick = lambda: app.extensions["pb"].assistant.pick("embed")  # GPU or CPU embedding model, per moment
    from .bench import Benches, run_rows

    def save_bench(run):
        """A finished llama-bench run goes to Benchmarks: one row per test."""
        rows = run_rows(run)
        from . import gpu_power
        try:  # the watts each test drew, from the GPU readings taken while it ran, and its tokens per watt
            gpu_power.add_power(rows, run.results, run.started_at, run.ended_at or time.time(), store.gpu_samples_between,
                                (run.meta.get("power") or {}).get("label", ""))
        except Exception:  # noqa: BLE001 - the speeds are saved all the same
            pass
        if run.meta.get("power_hold"):
            gpu_power.GOV.hold = None  # the profiles' settings apply again on the next check
        for row in rows:
            store.add_run(row)
        run.saved = len(rows)
        event("bench", f"llama-bench finished: {len(rows)} result(s) saved to Benchmarks"
              + (" (stopped)" if run.stopped else f", exit code {run.exit_code}" if run.exit_code else ""),
              level="info" if rows else "warn", data={"bench_id": run.bench_id})
    app.extensions["pb"].benches = Benches(on_done=save_bench)
    from . import checklists as checklists_mod

    def checklist_done(run):
        s = run.score()
        event("bench", f"checklist {run.checklist['name']} on {run.target.get('label')}: {run.state}"
              + (f", {s['passed']}/{s['total']} passed" if s["total"] else "") + (f" ({run.error})" if run.error else ""),
              level="warn" if run.state == "failed" else "info", data={"checklist_run": run.run_id})
    cl_dir = cfg.get("CHECKLISTS_DIR") or os.path.join(os.path.dirname(os.path.abspath(cfg["RUNS_DIR"])), "checklists")
    cl_library = checklists_mod.Library(cl_dir)
    app.extensions["pb"].checklists = checklists_mod.Runner(
        cl_library, judge=lambda system, user: app.extensions["pb"].assistant.ask_json(system, user, 400),
        on_done=checklist_done)
    memory.extra_sources.append(checklists_mod.memory_source(cl_library))  # graded runs, searchable by the assistant
    from .autotune import Tuner
    from .routes.autotune import make_rig

    def tune_done(tune):
        event("bench", f"auto-tune {tune.title()}: {tune.state}"
              + (f", saved {', '.join(p['name'] for p in tune.profiles)}" if tune.profiles else "")
              + (f" ({tune.error})" if tune.error else ""),
              level="warn" if tune.state == "failed" else "info", data={"tune_id": tune.tune_id})
    tune_dir = cfg.get("AUTOTUNE_DIR") or os.path.join(os.path.dirname(os.path.abspath(cfg["RUNS_DIR"])), "autotune")
    app.extensions["pb"].autotune = Tuner(tune_dir, lambda: make_rig(app.extensions["pb"]), on_done=tune_done,
                                          context=app.app_context)
    from .autotune import memory_source as tune_memory
    memory.extra_sources.append(tune_memory(app.extensions["pb"].autotune))  # what each tune found, for the assistant
    from . import gputools
    gputools.configure(settings.get("gpu"))
    app.config["GPU_TOOLS_DIR"] = gpu_tools_dir = cfg.get("GPU_TOOLS_DIR") or os.path.join(
        os.path.dirname(os.path.abspath(cfg["DB"])), "gpu-tools", "bin")
    try:
        gputools.sync_remote(servers, gpu_tools_dir)
    except OSError as exc:  # a read-only data folder: Argos runs its own tools or none
        event("settings", f"GPU tools: could not write the server stand-ins in {gpu_tools_dir}: {exc}", level="warn")
    app.extensions["runner"] = runner
    from . import runlogs
    runlogs.clear_markers()  # no benchmark or checklist runs yet: the engine appends to none
    atexit.register(runner.stop_all)
    atexit.register(inventory.close_all)
    if cfg["BACKGROUND"]:
        collector.start()
        from . import providers as _providers
        _providers.warm_prices(_providers.listed(store))  # cloud prices for keys' dollar budgets
        # Start the slow reads now, so the first visit to a page finds them ready
        # rather than paying for them. Every one of these is cached afterwards, so
        # this is about the first page load after a restart and nothing else.
        # Each runs in its own thread and none of them may stop the app.
        prewarm = (
            ("inventory-prewarm", lambda: inventory.models_summary()),
            ("library-prewarm", lambda: _prewarm_library(settings)),
            ("assistant-prewarm", lambda: _prewarm_digest(app.extensions["pb"].assistant)),
        )
        for name, work in prewarm:
            threading.Thread(target=work, name=name, daemon=True).start()
        app.extensions["pb"].others_monitor.start()

        def _reload(url, vid):
            """Load a model again once the engine has its new command (it stops the old one when it takes it)."""
            from .integrations import engine_api
            deadline = time.time() + 60
            while time.time() < deadline:
                try:
                    if vid not in {m["model"] for m in engine_api.running(url)}:
                        break
                except Exception:  # noqa: BLE001
                    pass
                time.sleep(1)
            try:
                engine_api.load_model(url, vid)
            except Exception as exc:  # noqa: BLE001 - the next request loads it anyway
                event("profile", f"MoE offload: reloading {vid} failed, the next request loads it: {exc}", level="warn")

        def _moe_holds():
            """Every 5 s while a MoE setting waits for its model to be quiet: hand it to the engine once it is."""
            from . import callers, moe
            from .routes import core as core_routes
            while True:
                time.sleep(5)
                if not moe.HOLD.pending and not moe.HOLD.released:
                    continue
                try:
                    with app.app_context():
                        core_routes.cookbook_state()
                        released = moe.HOLD.take_released()
                        if released:
                            url = settings.get("integrations").get("engine_url")
                            core_routes.refresh_schedule()
                            variants = core_routes._profile_variants()
                            # running when its new setting was let go: load it again, whoever took it to the engine
                            again = [variants[p] for p, was in released.items() if was and variants.get(p)]
                            event("profile", "MoE offload: a model that was busy is quiet now and reloads with its new setting"
                                  + (f": {', '.join(again)}" if again else ""))
                            if not callers.serving(app.extensions["pb"].store)["on"]:
                                again = []  # serving is off: nothing is loaded until a request after it is on
                            for vid in again:  # it was in use a moment ago: load it again now, with the new setting
                                threading.Thread(target=lambda v=vid: _reload(url, v), name="moe-reload", daemon=True).start()
                except Exception:  # noqa: BLE001 - tried again in 5 s
                    pass
        threading.Thread(target=_moe_holds, name="moe-holds", daemon=True).start()

        def _power():
            """Profiles -> Power: keep the GPUs at the running profiles' power setting. Does nothing (and asks the
            engine nothing) until a profile or the idle setting has one."""
            from .routes import power as power_routes
            while True:
                time.sleep(max(2, int(settings.get("power").get("interval_s") or 10)))
                try:
                    with app.app_context():
                        if power_routes.needed(app.extensions["pb"]):
                            power_routes.tick(app.extensions["pb"])
                except Exception:  # noqa: BLE001 - tried again on the next check
                    pass
        threading.Thread(target=_power, name="gpu-power", daemon=True).start()

    # who may use Argos: the web page password and API keys (Settings -> Security), checked before anything else
    from .security import MODEL_API_PREFIXES, OPEN_PATHS, SESSION_DAYS, Security, cross_site_refusal, key_from, login_only_write
    from datetime import timedelta
    security = Security(store)
    app.extensions["security"] = security
    # request traces (Settings -> Gateway): each model request as an OpenTelemetry span, sent in the background
    from . import traces as traces_mod
    from .routes.security import trace_settings_getter
    app.extensions["traces"] = traces_mod.Exporter(trace_settings_getter(store))
    said = security.first_start(cfg.get("UI_PASSWORD"))
    if said:
        logging.getLogger("argos.security").warning(said)
    app.secret_key = security.session_secret()
    app.config.update(SESSION_COOKIE_HTTPONLY=True, SESSION_COOKIE_SAMESITE="Lax",
                      PERMANENT_SESSION_LIFETIME=timedelta(days=SESSION_DAYS), SESSION_COOKIE_NAME="argos_session")
    app.register_blueprint(security_routes.bp)

    def _is_model_api(path: str) -> bool:
        proxied = (request.endpoint or "").startswith("engine_proxy.")
        return (proxied and path.startswith(MODEL_API_PREFIXES)) or path == "/mcp" or path.startswith("/mcp/")

    @app.before_request
    def _who_may():
        path = request.path
        from flask import g
        # the key an app sent, with its rules (gateway.py): applied whether or not keys are required
        g.api_key = None
        sent = key_from(request.headers) if _is_model_api(path) else ""
        if sent:
            g.api_key = security.check_key(sent)
            if g.api_key is None and security.key_problem(sent):
                return app.response_class(json.dumps({"error": {"message": security.key_problem(sent),
                                                                "type": "invalid_request_error", "code": "invalid_api_key"}}),
                                          status=401, mimetype="application/json")
        # inside the container (the engine calling back, docker exec ... curl) passes; a reverse proxy on the same
        # host also connects from 127.0.0.1, but says who it is forwarding for, so that does not count
        inside = (request.remote_addr or "") in ("127.0.0.1", "::1") and not (
            request.headers.get("X-Forwarded-For") or request.headers.get("X-Real-IP") or request.headers.get("Forwarded"))
        # /wall/<token>: look-only, checks its own token (routes/wall.py)
        if path in OPEN_PATHS or path.startswith(("/static/", "/wall/")) or inside:
            return None
        # a page on another web site must not drive this browser's Argos (cross-site request forgery)
        why = cross_site_refusal(request.method, path, request.headers, request.host, _is_model_api(path))
        if why:
            return app.response_class(json.dumps({"ok": False, "error": why}), status=403, mimetype="application/json")
        need_login, need_key = security.password_set(), security.require_key()
        if not need_login and not need_key:
            return None
        proxied = (request.endpoint or "").startswith("engine_proxy.")
        model_api = _is_model_api(path)
        # what this request needs: the page and the engine's admin paths need a login when a password is set;
        # the model API needs a key when keys are required. A logged-in browser or a valid key is enough for either.
        # /mcp hands out the tools of every saved MCP server, with the tokens stored for them: unlike the model
        # API it is never left open once either guard is on. A key, or a logged-in browser, opens it.
        mcp = path == "/mcp" or path.startswith("/mcp/")
        if model_api and not need_key and not mcp:
            return None
        if not model_api and not need_login:
            return None
        if security_routes.logged_in():
            return None
        key = key_from(request.headers)
        row = (g.api_key if sent else security.check_key(key)) if key else None
        if row:
            if login_only_write(path, request.method):
                return app.response_class(json.dumps({"ok": False, "error": "an API key may not change launches, runners, "
                                                      "servers, MCP servers, providers or security; log in to Argos"}),
                                          status=403, mimetype="application/json")
            if not model_api:
                # outside the model API a key reads (or, with control, changes) Argos's live state: gateway.py
                from .gateway import scheduler_refusal
                why = scheduler_refusal(row.get("rules"), request.method, path)
                if why:
                    return app.response_class(json.dumps({"ok": False, "error": why}), status=403, mimetype="application/json")
                g.api_key = row
            return None
        if model_api:
            msg = ("Argos needs an API key for " + ("/mcp" if mcp else "the model API")
                   + ": send Authorization: Bearer <key> (Settings -> Security makes one)"
                   if not key else "that API key is not valid (revoked, or mistyped)")
            return app.response_class(json.dumps({"error": {"message": msg, "type": "invalid_request_error", "code": "invalid_api_key"}}),
                                      status=401, mimetype="application/json")
        if path.startswith("/api/") or proxied:
            return app.response_class(json.dumps({"ok": False, "error": "log in to Argos first", "login": True}),
                                      status=401, mimetype="application/json")
        return redirect("/login?next=" + urllib.parse.quote(request.full_path.rstrip("?")))

    from .routes import sysmon as sysmon_routes, temps as temps_routes, callers as callers_routes, checklists as checklists_routes, autotune as autotune_routes, images as images_routes, addons as addons_routes, loras as loras_routes, convert as convert_routes, train as train_routes, overview as overview_routes, wall as wall_routes
    for bp in (bench_routes.bp, core.bp, models.bp, logs.bp, assistant_routes.bp, schedule.bp, inventory_routes.bp, workspace.bp, odysseus_hub.bp, servers_routes.bp,
               runners_routes.bp, mcp_routes.bp, power_routes.bp, temps_routes.bp, sysmon_routes.bp, callers_routes.bp, checklists_routes.bp, autotune_routes.bp, images_routes.bp, addons_routes.bp, loras_routes.bp, convert_routes.bp, train_routes.bp, overview_routes.bp, wall_routes.bp):
        app.register_blueprint(bp)
    # last: anything the builder does not own goes to the engine (one port for both)
    app.register_blueprint(engine_proxy.bp)

    # Let every GGUF header read fall back to the GPU node that has the file, so a
    # model which is only on a node still estimates (remote_gguf).
    from .remote_gguf import install as install_node_reader
    install_node_reader()
    # every model request, answered or refused (a wrong key too), goes in the caller log (callers.py)
    app.after_request(engine_proxy.log_caller)
    # In front of everything, including the proxy: a repeated read is answered from
    # memory so the polling cannot queue up behind the database's single lock.
    readcache.install(app)

    def ui_version() -> str:
        """Changes whenever a UI file changes, so a browser never runs an old app.js against a new server."""
        stamp = 0.0
        for name in os.listdir(UI_DIR):
            try:
                stamp = max(stamp, os.path.getmtime(os.path.join(UI_DIR, name)))
            except OSError:
                pass
        return str(int(stamp))

    @app.get("/")
    def index():
        with open(os.path.join(UI_DIR, "index.html"), encoding="utf-8") as f:
            html = f.read()
        v = ui_version()
        for asset in ("app.js", "images.js", "loras.js", "convert.js", "train.js", "draw.js", "addons.js", "overview.js", "style.css", "theme.js"):
            html = html.replace(f'/static/{asset}"', f'/static/{asset}?v={v}"')
        resp = app.response_class(html, mimetype="text/html")
        resp.headers["Cache-Control"] = "no-cache"
        return resp

    @app.get("/static/<path:filename>")
    def static_files(filename):
        resp = send_from_directory(UI_DIR, filename)
        # the page asks for ?v=<version>, so a versioned file can be kept; an unversioned one is always re-checked
        resp.headers["Cache-Control"] = "public, max-age=31536000, immutable" if request.args.get("v") else "no-cache"
        return resp

    @app.before_request
    def _start_clock():
        request.environ["argos.t0"] = time.monotonic()

    @app.after_request
    def _log_slow(resp):
        took = time.monotonic() - request.environ.get("argos.t0", time.monotonic())
        if took > SLOW_REQUEST_S:
            app.logger.warning("slow request: %s %s answered %s after %.1fs", request.method, request.full_path.rstrip("?"),
                               resp.status_code, took)
        # the page measures the server's clock from this, so "ago" stays right when the two clocks disagree
        if "Date" not in resp.headers:
            from email.utils import formatdate
            resp.headers["Date"] = formatdate(usegmt=True)
        return resp

    @app.errorhandler(404)
    def not_found(_e):
        if request.path.startswith("/api/"):
            return err("not found", 404)
        return "Not found", 404

    @app.errorhandler(405)
    def not_allowed(_e):
        return err("method not allowed", 405) if request.path.startswith("/api/") else ("Method not allowed", 405)

    @app.errorhandler(OverflowError)
    def too_big(e):
        # a number a request gave that cannot be one (1e400 as an integer): the caller's mistake, not a crash
        return err(f"a number is out of range: {e}", 400)

    @app.errorhandler(500)
    def server_error(e):
        if request.path.startswith("/api/"):
            return err(f"internal error: {getattr(e, 'original_exception', e)}", 500)
        return "Internal error", 500

    return app


def main() -> None:
    # Launched servers live in their own process groups; turn SIGTERM (docker
    # stop, systemd) into a normal exit so the atexit hook stops them too.
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
    app = create_app()
    host, port = os.environ.get("HOST", "0.0.0.0"), int(os.environ.get("PORT", "7861"))
    try:
        from waitress import serve
    except ImportError:  # not installed: Flask's development server still works, only slower
        app.run(host=host, port=port, debug=False, threaded=True)
        return
    # A fixed pool and kept-alive connections, instead of a new thread and a new HTTP/1.0 connection per request.
    # The long channel timeout is for the chat and log streams, which can sit quiet while a model thinks.
    # 16 threads is not much once a couple of long-lived log and chat streams are
    # open: each holds a thread for as long as it is connected. A few slow
    # requests on top of that and the pool is full and the queue grows until the
    # page times out. The slow endpoints are fixed, and this is the headroom.
    # clear_untrusted_proxy_headers=False: waitress would otherwise drop X-Forwarded-For and Forwarded, and a
    # reverse proxy on this host (connecting from 127.0.0.1) would then pass for a request from inside the container,
    # which needs no login and no key. The app reads those headers only to tell the two apart.
    # channel_request_lookahead: waitress then notices an app hanging up while its request waits on the engine
    # (waitress.client_disconnected), and engine_proxy drops the request instead of having the model read it.
    from .apps import patch_waitress
    patch_waitress()  # LiteLLM's x-litellm-*_* headers name the app behind it (apps.py)
    serve(app, host=host, port=port, threads=int(os.environ.get("ARGOS_THREADS", "32")),
          channel_timeout=900, ident="argos-builder", expose_tracebacks=False, clear_untrusted_proxy_headers=False,
          channel_request_lookahead=1)


if __name__ == "__main__":
    main()
