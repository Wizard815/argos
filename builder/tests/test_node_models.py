"""Two PCs: models whose file is only on a GPU node (argos-node) show in the library, and a profile picks its PC."""
import io
import json
import time
import urllib.error

from src.library import with_node_files
from src.routes import models as models_routes
from src.routes import workspace

NODE = {"name": "pc2", "online": True, "disabled": False, "files": [
    {"path": "Qwen3-8B-Q4_K_M.gguf", "bytes": 5 << 30},          # also here
    {"path": "coder/Tiel-Coder-Q8_0.gguf", "bytes": 9 << 30},    # only on pc2
    {"path": "coder/mmproj-Tiel-F16.gguf", "bytes": 1 << 30},    # a projector, not a model
    {"path": "big/Huge-Q4-00001-of-00002.gguf", "bytes": 30 << 30},
    {"path": "big/Huge-Q4-00002-of-00002.gguf", "bytes": 20 << 30},
]}


def _gguf(path):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(b"GGUF" + b"\0" * 64)


def test_NodeModels_library_marks_where_each_file_is():
    here = [{"id": "qwen3-8b-q4_k_m", "name": "Qwen3-8B-Q4_K_M", "path": "/m/Qwen3-8B-Q4_K_M.gguf", "size": 1}]
    out = {m["id"]: m for m in with_node_files(here, [NODE], "/m")}
    assert out["qwen3-8b-q4_k_m"]["on"] == ["local", "pc2"]
    assert not out["qwen3-8b-q4_k_m"].get("remote")
    tiel = out["tiel-coder-q8_0"]
    assert tiel["remote"] and tiel["on"] == ["pc2"] and tiel["path"] == "/m/coder/Tiel-Coder-Q8_0.gguf"
    assert tiel["size"] == 9 << 30 and tiel["quant"] == "Q8_0"
    huge = out["huge-q4-00001-of-00002"]
    assert huge["shards"] == 2 and huge["size"] == 50 << 30
    assert not any("mmproj" in k or "00002-of" in k for k in out), "projectors and later shards are not models"


def test_NodeModels_offline_and_switched_off_nodes_add_nothing():
    for n in ({**NODE, "online": False}, {**NODE, "disabled": True}):
        out = with_node_files([], [n], "/m")
        assert out == []


def test_NodeModels_same_file_on_two_nodes_is_one_entry():
    pc3 = {**NODE, "name": "pc3"}
    out = [m for m in with_node_files([], [NODE, pc3], "/m") if m["id"] == "tiel-coder-q8_0"]
    assert len(out) == 1 and out[0]["on"] == ["pc2", "pc3"]


def test_NodeModels_library_route_lists_node_models(app, client, tmp_path, monkeypatch):
    _gguf(tmp_path / "models" / "Qwen3-8B-Q4_K_M.gguf")
    client.put("/api/settings/integrations", json={"engine_url": "http://engine.test"})
    monkeypatch.setattr(models_routes.engine_api, "node_files", lambda url, timeout=1.5: [NODE])
    lib = client.get("/api/library").get_json()
    assert lib["machines"] == ["pc2"]
    by_id = {m["id"]: m for m in lib["models"]}
    assert by_id["qwen3-8b-q4_k_m"]["on"] == ["local", "pc2"]
    assert by_id["tiel-coder-q8_0"]["remote"] is True

    def down(url, timeout=1.5):
        raise OSError("connection refused")
    monkeypatch.setattr(models_routes.engine_api, "node_files", down)
    lib = client.get("/api/library").get_json()
    assert [m["id"] for m in lib["models"]] == ["qwen3-8b-q4_k_m"], "Argos not answering: this machine's models still list"
    assert lib["machines"] == []


CMD = 'llama-server --model "/app/models/coder/Tiel-Coder-Q8_0.gguf" --port ${PORT} -ngl 99'


def test_NodeModels_profile_picks_its_machine(app, client, monkeypatch):
    client.put("/api/settings/integrations", json={"engine_url": "http://engine.test"})
    pid = client.post("/api/profiles", json={"name": "fast", "base_model": "Tiel", "launch_command": CMD}).get_json()["profile"]["profile_id"]
    engine = {"listed": False, "pick": [], "refreshed": 0}
    monkeypatch.setattr(workspace.engine_api, "nodes", lambda url, timeout=3.0: {
        "enabled": True, "placement": True, "picks_save": True,
        "nodes": [{"name": "pc2", "online": True, "disabled": False, "rpc": True}, {"name": "pc3", "online": False}],
        "models": [{"id": "tiel-coder-q8_0--fast", "configured": ["local"], "pick": engine["pick"], "file_on": ["pc2"]}]})

    def put(url, model, machines, timeout=10.0, spread=False, split=False):
        engine["spread"], engine["split"] = spread, split
        assert model == "tiel-coder-q8_0--fast"
        if not engine["listed"]:
            raise urllib.error.HTTPError(url, 404, "not found", {}, io.BytesIO(json.dumps({"error": "no model"}).encode()))
        engine["pick"] = machines
        return {"ok": True, "pick": machines, "note": "applies the next time the model loads"}

    def refresh(url, timeout=30.0):
        engine["refreshed"] += 1
        engine["listed"] = True
    monkeypatch.setattr(workspace.engine_api, "set_model_machines", put)
    monkeypatch.setattr(workspace.engine_api, "odysseus_refresh", refresh)

    got = client.get(f"/api/profiles/{pid}/machines").get_json()
    assert got["variant_id"] == "tiel-coder-q8_0--fast" and got["machines"] == ["pc2"]
    assert got["model"]["file_on"] == ["pc2"]

    r = client.put(f"/api/profiles/{pid}/machines", json={"machines": ["pc2"]}).get_json()
    assert r["pick"] == ["pc2"] and engine["refreshed"] == 1, "just saved: Argos is told about it, then picks"
    assert client.get(f"/api/profiles/{pid}/machines").get_json()["model"]["pick"] == ["pc2"]

    r = client.put(f"/api/profiles/{pid}/machines", json={"machines": ["local", "pc2"], "spread": True}).get_json()
    assert r["spread"] is True and engine["spread"] is True, "all at once is passed on to Argos"

    assert client.get(f"/api/profiles/{pid}/machines").get_json()["rpc_machines"] == ["pc2"], "pc2 lends its GPUs over RPC"
    r = client.put(f"/api/profiles/{pid}/machines", json={"machines": ["local", "pc2"], "split": True}).get_json()
    assert r["split"] is True and engine["split"] is True and engine["spread"] is False, "split across PCs is passed on"


def test_NodeModels_profile_lists_cards_and_picks_one(app, client, monkeypatch):
    """Placement can name a GPU: the editor gets each PC's cards, and a card pick goes to Argos as it is."""
    client.put("/api/settings/integrations", json={"engine_url": "http://engine.test"})
    pid = client.post("/api/profiles", json={"name": "fast", "base_model": "Tiel", "launch_command": CMD}).get_json()["profile"]["profile_id"]
    sent = {}
    monkeypatch.setattr(workspace.engine_api, "nodes", lambda url, timeout=3.0: {
        "enabled": True, "placement": True, "local": [{"id": "0", "cap_gib": 23.5}],
        "nodes": [{"name": "pc2", "online": True, "gpus": [{"id": "0", "name": "T400", "total_gib": 4}, {"id": "1", "name": "MI50", "total_gib": 32}]},
                  {"name": "pc3", "online": False, "gpus": [{"id": "0"}]}],
        "models": [{"id": "tiel-coder-q8_0--fast", "pick": [], "file_on": ["pc2"]}]})

    def put(url, model, machines, timeout=10.0, spread=False, split=False):
        sent["machines"] = machines
        return {"ok": True, "pick": machines, "note": "applies the next time the model loads"}
    monkeypatch.setattr(workspace.engine_api, "set_model_machines", put)

    got = client.get(f"/api/profiles/{pid}/machines").get_json()
    assert got["copy_machines"] == [], "copying is off"
    assert got["cards"] == {"local": [{"id": "0", "gib": 23.5}],
                            "pc2": [{"id": "0", "name": "T400", "gib": 4}, {"id": "1", "name": "MI50", "gib": 32}]}, "offline pc3 is left out"
    r = client.put(f"/api/profiles/{pid}/machines", json={"machines": ["pc2:1", "local:0", "pc2"]}).get_json()
    assert r["pick"] == ["pc2:1", "local:0", "pc2"] and sent["machines"] == ["pc2:1", "local:0", "pc2"]


def test_NodeModels_profile_pick_refusals(app, client, monkeypatch):
    pid = client.post("/api/profiles", json={"name": "fast", "base_model": "Tiel", "launch_command": CMD}).get_json()["profile"]["profile_id"]
    assert client.put(f"/api/profiles/{pid}/machines", json={"machines": ["pc2"]}).status_code == 409, "no Argos URL"
    client.put("/api/settings/integrations", json={"engine_url": "http://engine.test"})

    def bad(url, model, machines, timeout=10.0, spread=False, split=False):
        raise urllib.error.HTTPError(url, 400, "bad", {}, io.BytesIO(b'{"error": "no valid machine in [BAD!]"}'))
    monkeypatch.setattr(workspace.engine_api, "set_model_machines", bad)
    r = client.put(f"/api/profiles/{pid}/machines", json={"machines": ["BAD!"]})
    assert r.status_code == 400 and "no valid machine" in r.get_json()["error"]
    assert client.put(f"/api/profiles/{pid}/machines", json={"machines": "pc2"}).status_code == 400
    assert client.put("/api/profiles/nope/machines", json={"machines": []}).status_code == 404


def test_NodeModels_apps_never_see_launch_details():
    from src.engine_proxy import hide_launch
    rows = [{"id": "unraid/qwen/fast", "meta": {"argos": {"server": "unraid", "profile": "fast",
                                                          "cmd": "llama-server -m /app/models/x.gguf", "env": ["HIP_VISIBLE_DEVICES=1"]}}},
            {"id": "openrouter/x", "object": "model"}]
    out = hide_launch(rows)
    assert out[0]["meta"]["argos"] == {"server": "unraid", "profile": "fast"}
    assert out[1] == rows[1]
    assert "cmd" in rows[0]["meta"]["argos"], "the engine's own rows are left as they were"


def test_NodeModels_peers_only_served_in_peers_mode(app, client, monkeypatch):
    from src import providers
    store = app.extensions["pb"].store
    client.post("/api/providers", json={"name": "codebox", "url": "http://codebox:8080/v1", "peer": True})
    client.post("/api/providers", json={"name": "openrouter", "url": "https://openrouter.ai/api/v1", "models": ["x/y"]})
    peer = next(p for p in providers.listed(store) if p["name"] == "codebox")
    assert peer["peer"] and peer["all_models"], "a peer offers every model it lists"
    assert [p["name"] for p in providers.served(store)] == ["openrouter"], "pool mode: peers are not served"

    providers._catalog_cache[peer["url"]] = (time.time(), [{"id": "fast"}, {"id": "chat"}])
    assert client.put("/api/cluster/mode", json={"mode": "peers"}).get_json()["mode"] == "peers"
    served = providers.served(store)
    ids = [r["id"] for r in providers.model_entries(served)]
    assert "codebox/fast" in ids and "codebox/chat" in ids and "openrouter/x/y" in ids
    assert providers.resolve("codebox/chat", served)[1] == "chat"
    assert providers.resolve("codebox/nope", served) is None
    assert client.put("/api/cluster/mode", json={"mode": "bogus"}).status_code == 400


def test_NodeModels_mode_switch_turns_nodes_off_and_back(app, client, monkeypatch):
    client.put("/api/settings/integrations", json={"engine_url": "http://engine.test"})
    calls = []
    monkeypatch.setattr(workspace.engine_api, "nodes", lambda url, timeout=3.0: {"nodes": [
        {"name": "pc2", "disabled": False}, {"name": "pc3", "disabled": True}]})
    monkeypatch.setattr(workspace.engine_api, "set_node_enabled", lambda url, name, on, timeout=30.0: calls.append((name, on)))
    r = client.put("/api/cluster/mode", json={"mode": "peers"}).get_json()
    assert r["nodes"] == ["pc2"] and calls == [("pc2", False)], "pc3 was already off by hand: left alone"
    r = client.put("/api/cluster/mode", json={"mode": "pool"}).get_json()
    assert calls[-1] == ("pc2", True) and r["nodes"] == ["pc2"], "only the nodes peers switched off come back"


def test_NodeModels_copy_makes_a_pc_without_the_file_a_choice(app, client, monkeypatch):
    client.put("/api/settings/integrations", json={"engine_url": "http://engine.test"})
    pid = client.post("/api/profiles", json={"name": "fast", "base_model": "Tiel", "launch_command": CMD}).get_json()["profile"]["profile_id"]
    monkeypatch.setattr(workspace.engine_api, "nodes", lambda url, timeout=3.0: {
        "enabled": True, "placement": True, "copy": True, "models": [],
        "nodes": [{"name": "pc2", "online": True, "copy": True}, {"name": "pc3", "online": True}]})
    assert client.get(f"/api/profiles/{pid}/machines").get_json()["copy_machines"] == ["pc2"]
