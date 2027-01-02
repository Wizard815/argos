"""The serving switch, endpoint switches, blocked machines and the caller log (callers.py)."""
import json
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import pytest

from src import callers, engine_proxy

CALLER = {"REMOTE_ADDR": "192.168.20.40"}


class FakeEngine(BaseHTTPRequestHandler):
    hits: list = []

    def log_message(self, *a):
        pass

    def _send(self, status, body):
        data = body.encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        FakeEngine.hits.append(("GET", self.path))
        self._send(200, json.dumps({"data": [{"id": "qwen"}]}))

    def do_POST(self):
        n = int(self.headers.get("Content-Length", 0))
        self.rfile.read(n)
        FakeEngine.hits.append(("POST", self.path))
        self._send(200, json.dumps({"choices": [{"message": {"content": "hi"}}]}))


@pytest.fixture
def client(tmp_path):
    FakeEngine.hits = []
    srv = ThreadingHTTPServer(("127.0.0.1", 0), FakeEngine)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    from src.app import create_app

    app = create_app({
        "DB": str(tmp_path / "test.db"),
        "RUNS_DIR": str(tmp_path / "runs"),
        "MODELS_DIR": str(tmp_path / "models"),
        "ENGINE_URL": f"http://127.0.0.1:{srv.server_address[1]}",
        "HF_ENDPOINT": "http://127.0.0.1:9",
        "TELEMETRY": False,
        "BACKGROUND": False,
    })
    c = app.test_client()
    c.app = app
    yield c
    app.extensions["runner"].stop_all()
    srv.shutdown()


def chat(c, model="qwen", path="/v1/chat/completions", env=CALLER, **kw):
    return c.post(path, json={"model": model, "messages": [{"role": "user", "content": "hi"}]}, environ_base=env, **kw)


def test_Callers_switch_off_refuses_model_requests_and_on_serves_again(client):
    assert chat(client).status_code == 200
    r = client.put("/api/serving", json={"on": False})
    assert r.status_code == 200 and r.get_json()["serving"]["on"] is False
    hits = len(FakeEngine.hits)
    r = chat(client)
    assert r.status_code == 503
    e = r.get_json()["error"]
    assert e["code"] == "argos_paused" and "switched off" in e["message"]
    assert len(FakeEngine.hits) == hits, "a refused request must not reach the engine"
    # the model list and the page still answer
    assert client.get("/v1/models", environ_base=CALLER).status_code == 200
    assert client.get("/api/serving").status_code == 200
    client.put("/api/serving", json={"on": True})
    assert chat(client).status_code == 200


def test_Callers_switch_off_covers_upstream_and_audio(client):
    client.put("/api/serving", json={"on": False})
    assert client.get("/upstream/qwen/props", environ_base=CALLER).status_code == 503
    r = client.post("/v1/audio/transcriptions", data={"model": "whisper"}, environ_base=CALLER)
    assert r.status_code == 503


def test_Callers_switch_lasts_across_restart(tmp_path, client):
    client.put("/api/serving", json={"on": False})
    from src.db import Store
    store = client.app.extensions["pb"].store
    assert callers.serving(store)["on"] is False
    assert callers.serving(Store(str(tmp_path / "test.db")))["on"] is False


def test_Callers_endpoint_off_refuses_only_that_endpoint(client):
    r = client.put("/api/serving/endpoints/embeddings", json={"on": False})
    assert r.status_code == 200
    assert {e["id"]: e["on"] for e in r.get_json()["endpoints"]}["embeddings"] is False
    r = client.post("/v1/embeddings", json={"model": "e", "input": "x"}, environ_base=CALLER)
    assert r.status_code == 503 and r.get_json()["error"]["code"] == "endpoint_off"
    assert chat(client).status_code == 200
    client.put("/api/serving/endpoints/embeddings", json={"on": True})
    assert client.post("/v1/embeddings", json={"model": "e", "input": "x"}, environ_base=CALLER).status_code == 200
    assert client.put("/api/serving/endpoints/nope", json={"on": False}).status_code == 404


def test_Callers_blocked_machine_is_refused_others_served(client):
    r = client.put("/api/callers/192.168.20.40", json={"blocked": True, "name": "Den PC"})
    assert r.status_code == 200 and r.get_json()["blocked"] is True
    r = chat(client)
    assert r.status_code == 403 and r.get_json()["error"]["code"] == "caller_blocked"
    assert chat(client, env={"REMOTE_ADDR": "192.168.20.41"}).status_code == 200
    client.put("/api/callers/192.168.20.40", json={"blocked": False})
    assert chat(client).status_code == 200
    assert client.put("/api/callers/not-an-ip", json={"blocked": True}).status_code == 400


def test_Callers_log_records_who_model_and_refusals(client):
    chat(client, headers={"User-Agent": "codex_cli_rs/0.40 (Linux)"})
    chat(client, model="gemma", env={"REMOTE_ADDR": "10.0.0.9"})
    client.put("/api/serving", json={"on": False})
    chat(client, model="gemma", env={"REMOTE_ADDR": "10.0.0.9"})
    client.get("/v1/models", environ_base=CALLER)  # a model list is not a model call
    client.put("/api/callers/10.0.0.9", json={"name": "Laptop"})

    d = client.get("/api/callers").get_json()
    reqs = d["requests"]
    assert len(reqs) == 3
    newest = reqs[0]
    assert newest["addr"] == "10.0.0.9" and newest["model"] == "gemma" and newest["status"] == 503
    assert newest["outcome"] == "argos_paused" and newest["name"] == "Laptop"
    first = reqs[-1]
    assert first["addr"] == "192.168.20.40" and first["model"] == "qwen" and first["status"] == 200
    assert first["outcome"] == "" and first["path"] == "/v1/chat/completions"
    assert first["agent"].startswith("codex_cli_rs") and first["app"] == "codex_cli_rs"
    m = {x["addr"]: x for x in d["machines"]}
    assert m["10.0.0.9"]["requests"] == 2 and m["10.0.0.9"]["refused"] == 1 and m["10.0.0.9"]["name"] == "Laptop"
    assert [x["model"] for x in m["10.0.0.9"]["models"]] == ["gemma"]
    assert m["192.168.20.40"]["requests"] == 1
    only = client.get("/api/callers?addr=10.0.0.9").get_json()["requests"]
    assert {r["addr"] for r in only} == {"10.0.0.9"}


def test_Callers_log_records_wrong_key(client):
    client.app.extensions["security"].set_require_key(True)
    r = chat(client, headers={"Authorization": "Bearer wrong"})
    assert r.status_code == 401
    row = client.get("/api/callers").get_json()["requests"][0]
    assert row["outcome"] == "bad_key" and row["model"] == "qwen" and row["addr"] == "192.168.20.40"


def test_Callers_endpoint_groups():
    assert callers.endpoint_of("/v1/chat/completions") == "chat"
    assert callers.endpoint_of("/v1/completions") == "completions"
    assert callers.endpoint_of("/completion") == "completions"
    assert callers.endpoint_of("/v1/audio/speech") == "audio_out"
    assert callers.endpoint_of("/upstream/qwen/v1/chat/completions") == "upstream"
    assert callers.endpoint_of("/v1/models") == ""
    assert callers.is_model_call("POST", "/v1/chat/completions")
    assert not callers.is_model_call("GET", "/v1/models")
    assert not callers.is_model_call("GET", "/running")
    assert callers.is_model_call("GET", "/upstream/qwen/props")


# ----- hold mode -------------------------------------------------------------------------------------------------
def _background_chat(c, **kw):
    out = {}
    th = threading.Thread(target=lambda: out.setdefault("r", chat(c.app.test_client(), **kw)), daemon=True)
    th.start()
    return th, out


def _wait_held(c, n):
    for _ in range(200):
        if c.get("/api/serving").get_json()["held"] == n:
            return
        time.sleep(0.02)
    raise AssertionError(f"never held {n}")


@pytest.fixture
def quick(monkeypatch):
    monkeypatch.setattr(engine_proxy, "HOLD_POLL_S", 0.02)


def test_Callers_hold_waits_then_answers_when_switched_on(client, quick):
    r = client.put("/api/serving", json={"on": False, "mode": "hold"})
    assert r.get_json()["serving"]["mode"] == "hold"
    th, out = _background_chat(client)
    _wait_held(client, 1)
    assert not out and not FakeEngine.hits, "a held request must not reach the engine"
    client.put("/api/serving", json={"on": True})
    th.join(5)
    assert out["r"].status_code == 200 and len(FakeEngine.hits) == 1
    assert client.get("/api/serving").get_json()["held"] == 0
    # the pick is remembered for the next time the switch goes off
    assert client.put("/api/serving", json={"on": False}).get_json()["serving"]["mode"] == "hold"


def test_Callers_hold_changed_to_refuse_turns_waiting_requests_away(client, quick):
    client.put("/api/serving", json={"on": False, "mode": "hold"})
    th, out = _background_chat(client)
    _wait_held(client, 1)
    client.put("/api/serving", json={"on": False, "mode": "refuse"})
    th.join(5)
    assert out["r"].status_code == 503 and out["r"].get_json()["error"]["code"] == "argos_paused"
    assert not FakeEngine.hits


def test_Callers_hold_gives_up_after_the_time_limit_and_when_full(client, quick, monkeypatch):
    client.put("/api/serving", json={"on": False, "mode": "hold", "hold_minutes": 1})
    monkeypatch.setattr(engine_proxy, "HOLD_MINUTE_S", 0.1)
    r = chat(client)
    assert r.status_code == 503 and "held for 1 minutes" in r.get_json()["error"]["message"]
    client.app.extensions["serving_holds"] = engine_proxy.Holds(0)
    r = chat(client)
    assert r.status_code == 503 and "already being held" in r.get_json()["error"]["message"]
    assert not FakeEngine.hits


def test_Callers_hold_never_holds_a_blocked_machine_or_an_endpoint_that_is_off(client, quick):
    client.put("/api/serving", json={"on": False, "mode": "hold"})
    client.put("/api/callers/192.168.20.40", json={"blocked": True})
    assert chat(client).get_json()["error"]["code"] == "caller_blocked"
    client.put("/api/serving/endpoints/embeddings", json={"on": False})
    r = client.post("/v1/embeddings", json={"model": "e"}, environ_base={"REMOTE_ADDR": "10.0.0.2"})
    assert r.get_json()["error"]["code"] == "endpoint_off"


def test_Callers_hold_drops_a_request_whose_app_hung_up(client, quick):
    client.put("/api/serving", json={"on": False, "mode": "hold"})
    r = chat(client, env={**CALLER, "waitress.client_disconnected": lambda: True})
    assert r.status_code == 499 and not FakeEngine.hits
    assert client.get("/api/callers").get_json()["requests"][0]["outcome"] == "gave_up"


def test_Callers_serving_bad_settings_are_refused(client):
    assert client.put("/api/serving", json={"on": False, "mode": "drop"}).status_code == 400
    for bad in (0, 721, "soon"):
        assert client.put("/api/serving", json={"on": False, "hold_minutes": bad}).status_code == 400
    assert chat(client).status_code == 200, "a refused change leaves serving on"
