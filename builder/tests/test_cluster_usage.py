"""Every PC's GPUs on Usage, in the header and on Logs: GPU nodes (pool mode) and peers' own Argos (peers mode)."""
import time

from src.routes import core
from src.telemetry import Collector, node_cpu_rows, node_rows, peer_base

NODES = [
    {"name": "pc2", "online": True, "gpus": [
        {"id": "0", "name": "MI50", "total_gib": 16, "used_gib": 4, "temp_c": 61, "power_w": 120, "busy_pct": 80},
        {"id": "1", "name": "MI50", "total_gib": 16, "used_gib": 0.5, "temp_c": 40, "power_w": 20},  # idle: busy left out
    ]},
    {"name": "pc3", "online": False, "gpus": [{"id": "0", "total_gib": 8, "used_gib": 1}]},
]
SYSTEM = {"cpu_percent": 12.5, "cores": 12, "load1": 0.6, "ram_total_gib": 30.6, "ram_used_gib": 6.1}


def test_ClusterUsage_node_rows_read_online_nodes_only():
    rows = node_rows(NODES)
    assert [(r["machine"], r["gpu"]) for r in rows] == [("pc2", "0"), ("pc2", "1")]
    assert rows[0]["mem_used_mb"] == 4096 and rows[0]["mem_total_mb"] == 16384
    assert rows[0]["util"] == 80 and rows[0]["power_w"] == 120
    assert rows[1]["util"] == 0.0, "a node that reads its cards leaves out a 0: it is idle, not unknown"
    assert node_rows([{"name": "pc4", "online": True, "gpus": [{"id": "0", "total_gib": 8, "used_gib": 1}]}])[0]["util"] is None


def test_ClusterUsage_peer_base_drops_v1():
    assert peer_base("http://pc2:8080/v1/") == "http://pc2:8080"
    assert peer_base("http://pc2:8080") == "http://pc2:8080"


def test_ClusterUsage_collector_stores_other_pcs(app, monkeypatch):
    from src.integrations import engine_api
    pb = app.extensions["pb"]
    st = pb.store
    settings = lambda: {"telemetry": {"enabled": True, "source": "local", "keep_minutes": 120},  # noqa: E731
                        "integrations": {"engine_url": "http://engine.test"}}
    col = Collector(st, settings, lambda *a, **k: None)
    monkeypatch.setattr(engine_api, "nodes", lambda url, timeout=3.0: {"nodes": NODES})
    monkeypatch.setattr(col, "sample", lambda: [{"gpu": 0, "name": "MI50", "mem_used_mb": 1, "mem_total_mb": 32768, "power_w": 200}])
    monkeypatch.setattr(col, "sync_activity", lambda: 0)
    now = time.time()
    col.tick(now)
    got = st.node_gpu_latest(now=now)
    assert [(r["machine"], r["gpu"], r["power_w"]) for r in got] == [("pc2", "0", 120), ("pc2", "1", 20)]
    assert st.node_gpu_latest(now=now + 120) == [], "a PC that stopped reporting drops out"
    st.rollup_gpu(now + 7200, keep_raw_s=10 ** 9)
    hourly = st.node_gpu_rollup_series(now - 7200, 3600)
    assert {(r["machine"], r["gpu"]) for r in hourly} == {("pc2", "0"), ("pc2", "1")}


def _seed(app):
    st = app.extensions["pb"].store
    now = time.time()
    st.add_gpu_samples([{"ts": now, "gpu": 0, "name": "MI50", "mem_used_mb": 1024, "mem_total_mb": 32768, "power_w": 210.0}])
    st.add_node_gpu_samples([{"ts": now, "machine": "pc2", "gpu": "0", "name": "MI50", "util": 50, "mem_used_mb": 2048,
                              "mem_total_mb": 16384, "temp_c": 60, "power_w": 110.0, "source": "argos-node"}])


def test_ClusterUsage_header_lists_each_pc(app, client):
    _seed(app)
    d = client.get("/api/gpu/latest").get_json()
    assert [g["gpu"] for g in d["latest"]] == [0], "this PC's cards stay where they were"
    assert [m["name"] for m in d["machines"]] == ["pc2"]
    assert d["machines"][0]["gpus"][0]["power_w"] == 110.0


def test_ClusterUsage_series_carries_the_pc(app, client):
    _seed(app)
    d = client.get("/api/gpu/series?range=1h").get_json()
    assert d["machines"] == ["", "pc2"]
    assert {(r["machine"], str(r["gpu"])) for r in d["rows"]} == {("", "0"), ("pc2", "0")}
    assert {(r["machine"], str(r["gpu"])) for r in d["latest"]} == {("", "0"), ("pc2", "0")}
    d = client.get("/api/gpu/series?range=30d").get_json()
    assert {r["machine"] for r in d["rows"]} == {"", "pc2"}, "long ranges too"


def test_ClusterUsage_other_pcs_cards_can_be_named(client):
    assert client.put("/api/gpu/names", json={"names": {"pc2:0": "Lil MI50", "1": "P4"}}).status_code == 200
    names = client.get("/api/gpu/latest").get_json()["names"]
    assert names == {"pc2:0": "Lil MI50", "1": "P4"}
    assert client.put("/api/gpu/names", json={"names": {"pc2 0": "x"}}).status_code == 400
    assert client.put("/api/gpu/names", json={"names": {"pc2:0": "a\nb"}}).status_code == 400


def test_ClusterUsage_logs_know_the_pc_a_model_runs_on():
    assert core.card_machine(["0", "1"]) == ""
    assert core.card_machine(["pc2:0"]) == "pc2"
    assert core.card_machine(["0", "pc2:0", "pc2:1"]) == "local + pc2"
    assert core.card_machine([]) == ""


def test_ClusterUsage_engine_launches_carry_machine(app, client, monkeypatch):
    client.put("/api/settings/integrations", json={"engine_url": "http://engine.test"})
    monkeypatch.setattr(core.engine_api, "running", lambda url, timeout=3.0: [{"model": "a", "state": "ready"}, {"model": "b", "state": "ready"}])
    monkeypatch.setattr(core.engine_api, "pool_state", lambda url, timeout=3.0: {"models": [
        {"id": "a", "state": "ready", "cards": ["0"]}, {"id": "b", "state": "ready", "cards": ["pc2:0"]}]})
    with app.app_context():
        got = {l["base_model"]: l["machine"] for l in core._engine_running(app.extensions["pb"])}
    assert got == {"a": "", "b": "pc2"}


def test_ClusterUsage_node_cpu_rows_one_per_pc():
    nodes = [{"name": "box", "host": "box", "online": True, "system": SYSTEM},
             {"name": "box-t400", "host": "box", "online": True, "system": {**SYSTEM, "cpu_percent": 13}},  # same PC
             {"name": "pc3", "host": "pc3", "online": False, "system": SYSTEM},
             {"name": "pc4", "host": "pc4", "online": True}]  # an older node: no system in its heartbeat
    rows = node_cpu_rows(nodes)
    assert [r["machine"] for r in rows] == ["box"], "one row per PC, online ones only"
    assert rows[0]["util"] == 12.5 and rows[0]["cores"] == 12
    assert rows[0]["mem_used_mb"] == round(6.1 * 1024, 1) and rows[0]["mem_total_mb"] == round(30.6 * 1024, 1)


def test_ClusterUsage_collector_stores_other_pcs_cpu(app, monkeypatch):
    from src.integrations import engine_api
    st = app.extensions["pb"].store
    settings = lambda: {"telemetry": {"enabled": True, "source": "local", "keep_minutes": 120},  # noqa: E731
                        "integrations": {"engine_url": "http://engine.test"}}
    col = Collector(st, settings, lambda *a, **k: None)
    nodes = [{**n, "host": n["name"], "system": SYSTEM} for n in NODES]
    monkeypatch.setattr(engine_api, "nodes", lambda url, timeout=3.0: {"nodes": nodes})
    monkeypatch.setattr(col, "sample", lambda: [])
    monkeypatch.setattr(col, "sync_activity", lambda: 0)
    now = time.time()
    col.tick(now)
    got = st.node_cpu_series(now - 60, 60)
    assert [(r["machine"], r["util"], r["cores"]) for r in got] == [("pc2", 12.5, 12)]


def test_ClusterUsage_series_carries_other_pcs_cpu_and_skips_this_pcs_node(app, client, monkeypatch):
    from src.routes import logs
    _seed(app)
    st = app.extensions["pb"].store
    now = time.time()
    st.add_node_cpu_samples([{"ts": now, "machine": "pc2", "util": 30, "cores": 12, "mem_used_mb": 6000, "mem_total_mb": 31000},
                             {"ts": now, "machine": "Here", "util": 5, "cores": 88, "mem_used_mb": 1, "mem_total_mb": 2}])
    st.add_node_gpu_samples([{"ts": now, "machine": "here-p4", "gpu": "0", "name": "P4", "mem_used_mb": 1, "mem_total_mb": 8192}])
    client.put("/api/gpu/names", json={"names": {"@this": "Here"}})
    monkeypatch.setattr(logs, "node_pcs", lambda c: {"pc2": "pc2", "here-p4": "Here"})
    d = client.get("/api/gpu/series?range=1h").get_json()
    assert [(r["machine"], r["util"]) for r in d["cpu_nodes"]] == [("pc2", 30)], "this PC's own node is not another PC"
    assert {r["machine"] for r in d["rows"]} == {"", "pc2"}, "the P4 read by this PC and by its node counts once"
    assert {r["machine"] for r in d["latest"]} == {"", "pc2"}
    assert client.get("/api/gpu/series?range=30d").get_json()["cpu_nodes"] == []
