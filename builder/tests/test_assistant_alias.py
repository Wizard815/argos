"""The Assistant's models as /v1 names (assistant_alias.py): assistant, assistant-big, assistant-embed."""
import json
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import pytest

CALLER = {"REMOTE_ADDR": "192.168.20.40"}


def _server(seen: list):
    class S(BaseHTTPRequestHandler):
        def log_message(self, *a):
            pass

        def _send(self, obj):
            data = json.dumps(obj).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def do_GET(self):
            self._send({"data": [{"id": "small-chat"}]})

        def do_POST(self):
            body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
            if "/api/" in self.path:  # Argos's own background calls, not model requests
                return self._send({})
            seen.append({"path": self.path, "model": body.get("model"),
                         "headers": {k.lower(): v for k, v in self.headers.items()}})
            if "embeddings" in self.path:
                return self._send({"data": [{"embedding": [0.1, 0.2]}], "usage": {"prompt_tokens": 2}})
            self._send({"choices": [{"message": {"content": "hi"}}], "usage": {"prompt_tokens": 3, "completion_tokens": 1}})

    srv = ThreadingHTTPServer(("127.0.0.1", 0), S)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    return srv


@pytest.fixture
def argos(tmp_path):
    engine_seen, outside_seen = [], []
    engine, outside = _server(engine_seen), _server(outside_seen)
    from src.app import create_app

    app = create_app({
        "DB": str(tmp_path / "test.db"),
        "RUNS_DIR": str(tmp_path / "runs"),
        "MODELS_DIR": str(tmp_path / "models"),
        "ENGINE_URL": f"http://127.0.0.1:{engine.server_address[1]}",
        "HF_ENDPOINT": "http://127.0.0.1:9",
        "TELEMETRY": False,
        "BACKGROUND": False,
        "UI_PASSWORD": "",
    })
    c = app.test_client()
    yield c, engine_seen, outside_seen, f"http://127.0.0.1:{outside.server_address[1]}/v1"
    app.extensions["runner"].stop_all()
    engine.shutdown()
    outside.shutdown()


def chat(c, model, **kw):
    return c.post("/v1/chat/completions", json={"model": model, "messages": [{"role": "user", "content": "hi"}]},
                  environ_base=CALLER, **kw)


def test_AssistantAlias_engine_mode_sends_the_picked_models(argos):
    c, engine, outside, _ = argos
    assert c.put("/api/settings/assistant", json={"mode": "engine", "model": "small-chat",
                                                  "escalate_model": "big-chat"}).status_code == 200
    assert c.put("/api/settings/memory", json={"endpoint": "", "model": "embedder"}).status_code == 200

    r = chat(c, "assistant", headers={"X-Argos-Priority": "low"})
    assert r.status_code == 200, r.get_data(as_text=True)
    assert engine[-1]["model"] == "small-chat"
    assert engine[-1]["headers"].get("x-argos-priority") == "low", "an app borrowing it may still go last"
    assert engine[-1]["headers"].get("x-argos-alias") == "assistant"

    assert chat(c, "assistant-big").status_code == 200
    assert engine[-1]["model"] == "big-chat"

    r = c.post("/v1/embeddings", json={"model": "assistant-embed", "input": "hi"}, environ_base=CALLER)
    assert r.status_code == 200 and engine[-1]["model"] == "embedder" and engine[-1]["path"] == "/v1/embeddings"
    assert not outside

    reqs = c.get("/api/callers").get_json()["requests"]
    assert {x["model"] for x in reqs} >= {"small-chat", "big-chat", "embedder"}, "shown in Callers like any request"


def test_AssistantAlias_big_is_the_chat_model_when_none_is_set(argos):
    c, engine, _, _ = argos
    c.put("/api/settings/assistant", json={"mode": "engine", "model": "small-chat", "escalate_model": ""})
    assert chat(c, "assistant-big").status_code == 200
    assert engine[-1]["model"] == "small-chat"


def test_AssistantAlias_endpoint_mode_goes_to_that_server(argos):
    c, engine, outside, url = argos
    c.put("/api/settings/assistant", json={"mode": "endpoint", "endpoint": url, "model": "google/gemma-4-26b"})
    c.put("/api/settings/memory", json={"endpoint": url, "model": "qwen/qwen3-embedding-4b"})
    assert chat(c, "assistant").status_code == 200
    assert outside[-1]["model"] == "google/gemma-4-26b", "the name is sent as is, no family prefix taken off"
    assert chat(c, "assistant-big").status_code == 200 and outside[-1]["model"] == "google/gemma-4-26b"
    r = c.post("/v1/embeddings", json={"model": "assistant-embed", "input": "hi"}, environ_base=CALLER)
    assert r.status_code == 200 and outside[-1]["model"] == "qwen/qwen3-embedding-4b"
    assert not engine


def test_AssistantAlias_not_set_up_says_where_to_set_it(argos):
    c, engine, _, _ = argos
    c.put("/api/settings/assistant", json={"mode": "engine", "model": ""})
    r = chat(c, "assistant")
    assert r.status_code == 503 and "Settings -> Assistant" in r.get_data(as_text=True)
    assert not engine


def test_AssistantAlias_a_key_limited_to_models_is_checked_against_the_real_one(argos):
    c, engine, _, _ = argos
    c.put("/api/settings/assistant", json={"mode": "engine", "model": "small-chat"})
    k = c.post("/api/security/keys", json={"name": "drawtoasset"}).get_json()["key"]
    assert c.put(f"/api/security/keys/{k['id']}", json={"rules": {"models": ["other"]}}).status_code == 200
    secret = k["key"]
    r = chat(c, "assistant", headers={"Authorization": f"Bearer {secret}"})
    assert r.status_code == 403 and "small-chat" in r.get_data(as_text=True)
