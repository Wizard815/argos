"""The Overview page's one read: GET /api/overview (routes/overview.py)."""
import time

POOL = {
    "enabled": True,
    "cards": [{"id": "0"}, {"id": "1"}, {"id": "pc2:0", "node": "pc2"}],
    "models": [
        {"id": "qwen", "state": "ready", "size_gib": 12, "cards": ["0"], "in_flight": 2, "persistent": True},
        {"id": "gemma", "state": "ready", "size_gib": 6, "cards": ["pc2:0"]},
        {"id": "small", "state": "ready", "on_cpu": True},
        {"id": "old", "state": "stopped"},
    ],
    "queue": [{"model": "big", "position": 1, "waited_seconds": 4}],
    "swaps": [{"model": "big", "elapsed_seconds": 3}],
}
NODES = {"nodes": [{"name": "pc2", "online": True, "system": {"cpu_percent": 35, "cores": 12, "ram_used_gib": 10, "ram_total_gib": 30}},
                   {"name": "pc3", "online": False, "disabled": True, "system": {"cpu_percent": 5, "cores": 4}},
                   {"name": "pc4", "online": True, "system": {"cpu_percent": 2, "cores": 8, "ram_used_gib": 1, "ram_total_gib": 16}}]}


def _engine(monkeypatch, pool=POOL, fail=False):
    from src.integrations import engine_api

    def pool_state(url, timeout=3.0):
        if fail:
            raise OSError("connection refused")
        return pool

    def running(url, timeout=3.0):
        if fail:
            raise OSError("connection refused")
        return [{"model": "solo", "state": "ready"}]

    monkeypatch.setattr(engine_api, "pool_state", pool_state)
    monkeypatch.setattr(engine_api, "running", running)
    monkeypatch.setattr(engine_api, "nodes", lambda url, timeout=3.0: NODES)
    from src import telemetry

    def recent(url, limit=25):
        if fail:
            raise OSError("connection refused")
        return [{"ts": time.time() - 2, "model": "qwen", "client": "faith / chat", "path": "/v1/chat/completions",
                 "status": 200, "duration_ms": 1200, "output_tokens": 40, "tokens_per_second": 30.0, "source_id": 9}]

    monkeypatch.setattr(telemetry, "recent_requests", recent)


def test_Overview_sums_up_everything(app, client, monkeypatch):
    _engine(monkeypatch)
    client.put("/api/settings/integrations", json={"engine_url": "http://engine.test"})
    st = app.extensions["pb"].store
    now = time.time()
    st.add_gpu_samples([{"ts": now, "gpu": 0, "name": "MI50", "util": 90, "mem_used_mb": 20000, "mem_total_mb": 32768,
                         "temp_c": 70, "power_w": 200, "source": "local"},
                        {"ts": now, "gpu": 1, "name": "MI50", "util": 0, "mem_used_mb": 100, "mem_total_mb": 32768,
                         "temp_c": 40, "power_w": 20, "source": "local"}])
    st.add_node_gpu_samples([{"ts": now, "machine": "pc2", "gpu": "0", "name": "Radeon", "util": 50,
                              "mem_used_mb": 6000, "mem_total_mb": 16384, "power_w": 100, "source": "node"}])
    st.add_requests([{"source_id": "a", "ts": now - 60, "model": "qwen", "status": 200, "output_tokens": 100},
                     {"source_id": "b", "ts": now - 120, "model": "qwen", "status": 500, "error": "boom"},
                     {"source_id": "c", "ts": now - 5 * 3600, "model": "gemma", "status": 200, "output_tokens": 50}])
    st.add_event("schedule", "gemma crashed while loading", level="error", ts=now - 30)
    st.add_event("schedule", "loaded qwen", level="info", ts=now - 20)
    st.add_event("old", "a warning from last week", level="warn", ts=now - 8 * 86400)
    from src import callers
    callers.log_call(st, "192.168.20.40", "POST", "/v1/chat/completions", "qwen", 200, app="faith")

    st.add_run({"run_id": "b1", "created_at": now - 50, "base_model": "qwen", "profile_name": "fast", "launch_command": "llama-server",
                "tokens_per_second": 41.5, "prompt_per_second": 900})
    cl = app.extensions["pb"].checklists
    monkeypatch.setattr(cl.library, "runs", lambda: [{"run_id": "c1", "checklist": {"id": "tools", "name": "Tool calling"},
                                                      "target": {"label": "qwen"}, "state": "done", "ended_at": now - 10,
                                                      "score": {"passed": 8, "total": 10, "percent": 80.0}}])

    d = client.get("/api/overview").get_json()
    t = d["tests"]
    assert t["benchmarks"][0]["model"] == "qwen" and t["benchmarks"][0]["tg"] == 41.5
    assert t["checklists"][0]["checklist"] == "Tool calling" and t["checklists"][0]["score"]["percent"] == 80.0
    assert d["serving"]["serving"]["on"] is True
    e = d["engine"]
    assert e["connected"] and e["pool"] and e["error"] == ""
    assert [m["id"] for m in e["models"]] == ["qwen", "gemma", "small"], "busy first, stopped ones left out"
    assert e["models"][0]["busy"] == 2 and e["models"][0]["kept"]
    assert e["models"][1]["nodes"] == ["pc2"], "a model on a node's card names the node"
    assert e["models"][2]["on_cpu"]
    assert [m["id"] for m in e["stopped"]] == ["old"], "not loaded: listed apart, so the page can load it"
    assert e["models"][0]["persistent"] and not e["models"][0]["one_at_a_time"]
    assert e["queue"] == [{"model": "big", "waited_seconds": 4}] and e["loading"][0]["model"] == "big"
    assert [(n["name"], n["online"], n["disabled"]) for n in e["nodes"]][:2] == [("pc2", True, False), ("pc3", False, True)]

    pcs = d["pcs"]
    assert [p["name"] for p in pcs] == ["This PC", "pc2", "pc4"], "an offline node is left out; one without cards still shows its CPU"
    assert pcs[1]["cpu"] == {"util": 35, "cores": 12, "power_w": None, "mem_used_mb": 10240, "mem_total_mb": 30720}
    assert pcs[2]["gpus"] == [] and pcs[2]["cpu"]["cores"] == 8
    assert pcs[0]["this"] and len(pcs[0]["gpus"]) == 2 and pcs[0]["power_w"] == 220
    assert pcs[0]["vram_total_mb"] == 65536 and pcs[1]["gpus"][0]["name"] == "Radeon"

    assert d["last_hour"]["total"] == 2 and d["last_hour"]["errors"] == 1
    assert d["period"]["total"] == 3 and d["period"]["models"][0]["model"] == "qwen"
    assert [p["message"] for p in d["problems"]] == ["gemma crashed while loading"], "only warnings and errors, in the period"
    assert d["callers"][0]["addr"] == "192.168.20.40" and d["callers"][0]["apps"] == ["faith"]


def test_Overview_without_the_engine_still_answers(app, client, monkeypatch):
    _engine(monkeypatch, fail=True)
    client.put("/api/settings/integrations", json={"engine_url": "http://engine.test"})
    d = client.get("/api/overview").get_json()
    assert d["engine"]["connected"] is False
    assert "connection refused" in d["engine"]["error"]
    assert d["pcs"][0]["name"] == "This PC" and d["last_hour"]["total"] == 0


def test_Overview_other_router_lists_running(app, client, monkeypatch):
    _engine(monkeypatch, pool={"enabled": False})
    client.put("/api/settings/integrations", json={"engine_url": "http://engine.test"})
    e = client.get("/api/overview").get_json()["engine"]
    assert e["connected"] and not e["pool"] and [m["id"] for m in e["models"]] == ["solo"]


def test_Overview_traffic_shows_the_last_hour_and_the_newest_requests(app, client, monkeypatch):
    _engine(monkeypatch)
    client.put("/api/settings/integrations", json={"engine_url": "http://engine.test"})
    st = app.extensions["pb"].store
    now = time.time()
    st.add_requests([{"source_id": "a", "ts": now - 30, "model": "qwen", "client": "faith / chat", "status": 200},
                     {"source_id": "b", "ts": now - 40, "model": "qwen", "client": "faith / chat", "status": 499, "error": "left"},
                     {"source_id": "c", "ts": now - 600, "model": "kokoro", "client": "ha / voice", "status": 200},
                     {"source_id": "d", "ts": now - 2 * 3600, "model": "old", "client": "gone", "status": 200}])
    t = client.get("/api/overview").get_json()["traffic"]
    assert len(t["minutes"]) in (60, 61) and sum(m["requests"] for m in t["minutes"]) == 3, "a bar a minute, the last hour only"
    assert sum(m["errors"] for m in t["minutes"]) == 1
    assert [(a["client"], a["requests"], a["errors"]) for a in t["apps"]] == [("faith / chat", 2, 1), ("ha / voice", 1, 0)]
    assert t["recent"][0]["model"] == "qwen" and t["recent"][0]["client"] == "faith / chat" and "source_id" not in t["recent"][0]
    assert t["error"] == ""


def test_Overview_traffic_without_the_engine_keeps_the_history(app, client, monkeypatch):
    _engine(monkeypatch, fail=True)
    client.put("/api/settings/integrations", json={"engine_url": "http://engine.test"})
    app.extensions["pb"].store.add_requests([{"source_id": "a", "ts": time.time() - 30, "model": "qwen", "status": 200}])
    t = client.get("/api/overview").get_json()["traffic"]
    assert t["recent"] == [] and "did not answer" in t["error"]
    assert sum(m["requests"] for m in t["minutes"]) == 1


def test_Overview_names_what_else_runs_on_a_card(app, client, monkeypatch):
    from src.integrations import engine_api
    _engine(monkeypatch)
    unmanic = [{"name": "ffmpeg", "container": "unmanic", "count": 4, "used_gib": 1.3}]
    nodes = {"nodes": [
        {"name": "p4", "host": "This PC", "online": True, "gpus": [{"id": "0", "name": "Tesla P4", "procs": unmanic}]},
        {"name": "pc2", "host": "pc2", "online": True, "gpus": [{"id": "0", "name": "T400", "procs": [{"name": "Plex Transcoder", "count": 1, "used_gib": 0.4}]}]}]}
    monkeypatch.setattr(engine_api, "nodes", lambda url, timeout=3.0: nodes)
    client.put("/api/settings/integrations", json={"engine_url": "http://engine.test"})
    st = app.extensions["pb"].store
    now = time.time()
    st.add_gpu_samples([{"ts": now, "gpu": 0, "name": "MI50", "util": 0, "mem_used_mb": 100, "mem_total_mb": 32768, "source": "local"},
                        {"ts": now, "gpu": 1, "name": "Tesla P4", "util": 12, "mem_used_mb": 1300, "mem_total_mb": 8192, "source": "local"}])
    st.add_node_gpu_samples([{"ts": now, "machine": "p4", "gpu": "0", "name": "Tesla P4", "util": 12, "mem_used_mb": 1300,
                              "mem_total_mb": 8192, "source": "node"},
                             {"ts": now, "machine": "pc2", "gpu": "0", "name": "T400", "util": 3, "mem_used_mb": 400,
                              "mem_total_mb": 4096, "source": "node"}])
    pcs = client.get("/api/overview").get_json()["pcs"]
    here = {g["raw_name"]: g for g in pcs[0]["gpus"]}
    assert here["Tesla P4"]["name"] == "P4", "the card's short hardware name"
    assert here["Tesla P4"]["procs"] == unmanic, "a node on this PC gives this PC's own card what runs on it"
    assert "procs" not in here["MI50"]
    pc2 = next(p for p in pcs if p["name"] == "pc2")
    assert pc2["gpus"][0]["procs"][0]["name"] == "Plex Transcoder"
