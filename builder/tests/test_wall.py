"""The wall page: GET /wall/<token> and its data (routes/wall.py)."""
import pytest

from tests.test_overview import _engine

TOKEN = "w" * 32


@pytest.fixture
def client(tmp_path, monkeypatch):
    from src.app import create_app
    app = create_app({"DB": str(tmp_path / "t.db"), "RUNS_DIR": str(tmp_path / "runs"), "MODELS_DIR": str(tmp_path),
                      "ENGINE_URL": "http://engine", "BACKGROUND": False, "TELEMETRY": False, "UI_PASSWORD": "a-long-password"})
    _engine(monkeypatch)
    from src.integrations import engine_api
    monkeypatch.setattr(engine_api, "inflight_by_app", lambda url, timeout=3.0: [
        {"id": 1, "model": "qwen", "app": "faith", "key": "", "priority": "", "seconds": 2.0, "answered_bytes": 0, "held": ""}])
    return app.test_client()


OUTSIDE = {"environ_base": {"REMOTE_ADDR": "192.168.1.50"}}


def test_wall_opens_without_login_and_reads(client, monkeypatch):
    monkeypatch.setenv("ARGOS_WALL_TOKEN", TOKEN)
    assert client.get(f"/wall/{TOKEN}", **OUTSIDE).status_code == 200
    d = client.get(f"/wall/{TOKEN}/data", **OUTSIDE).get_json()
    assert d["connected"] and d["running"][0]["app"] == "faith"
    assert {m["id"] for m in d["models"]} == {"qwen", "gemma", "small"}
    # the token is no key to anything else
    assert client.get("/api/overview", headers={"x-api-key": TOKEN}, **OUTSIDE).status_code == 401
    assert client.post(f"/wall/{TOKEN}/data", **OUTSIDE).status_code >= 400


@pytest.mark.parametrize("env,sent", [(None, TOKEN), (TOKEN, "x" * 32), ("short", "short")])
def test_wall_is_off_or_refused(client, monkeypatch, env, sent):
    monkeypatch.delenv("ARGOS_WALL_TOKEN", raising=False)
    if env:
        monkeypatch.setenv("ARGOS_WALL_TOKEN", env)
    assert client.get(f"/wall/{sent}", **OUTSIDE).status_code == 404
    assert client.get(f"/wall/{sent}/data", **OUTSIDE).status_code == 404


def test_wall_model_menu(client, monkeypatch):
    monkeypatch.setenv("ARGOS_WALL_TOKEN", TOKEN)
    base = f"/wall/{TOKEN}/do/qwen"
    assert client.post(f"{base}/keep", json={"on": False}, **OUTSIDE).get_json()["persistent"] is False
    assert client.post(f"{base}/one_at_a_time", json={"on": True}, **OUTSIDE).get_json()["one_at_a_time"] is True
    assert client.post(f"{base}/dismiss", **OUTSIDE).status_code == 404  # only the menu's actions
    assert client.post(f"/wall/{'x' * 32}/do/qwen/unload", **OUTSIDE).status_code == 404
    assert "old" in [m["id"] for m in client.get(f"/wall/{TOKEN}/data", **OUTSIDE).get_json()["stopped"]]


def test_block_from_the_schedule_page_and_load_is_refused(client, monkeypatch):
    from src.integrations import engine_api
    blocked = []
    monkeypatch.setattr(engine_api, "set_blocked", lambda url, m, on, timeout=60.0: blocked.append(m) if on else blocked.remove(m))
    monkeypatch.setattr(engine_api, "blocked_models", lambda url, timeout=2.0: list(blocked))
    monkeypatch.setattr(engine_api, "model_ids", lambda url, timeout=3.0: ["old"])
    monkeypatch.setenv("ARGOS_WALL_TOKEN", TOKEN)
    assert client.post("/api/schedule/live/old/block", json={"on": True}).get_json()["blocked"] is True
    r = client.post(f"/wall/{TOKEN}/do/old/load", **OUTSIDE)
    assert r.status_code == 409 and "blocked" in r.get_json()["error"]
    assert client.post(f"/wall/{TOKEN}/do/old/block", **OUTSIDE).status_code == 404  # not on the wall
    assert client.post("/api/schedule/live/old/block", json={"on": False}).get_json()["blocked"] is False
