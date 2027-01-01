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


def test_wall_opens_without_login_and_only_reads(client, monkeypatch):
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
