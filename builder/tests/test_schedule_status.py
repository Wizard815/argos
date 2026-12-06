"""Apps that plan their own calls: the one-call status, a key's scheduler access, and X-Argos-Priority."""
import json
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import pytest

OUT = {"REMOTE_ADDR": "192.168.20.7"}


def _engine(seen: list):
    class Engine(BaseHTTPRequestHandler):
        def log_message(self, *a):
            pass

        def _json(self, obj, code=200):
            data = json.dumps(obj).encode()
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def do_GET(self):
            if self.path == "/running":
                return self._json({"running": [{"model": "chat", "state": "ready"}, {"model": "coder", "state": "starting"}]})
            if self.path == "/api/inflight":
                return self._json({"requests": [
                    {"id": "7", "model": "chat", "elapsed_ms": 2500, "resp_bytes": 10,
                     "req_headers": {"X-Argos-App": "FAITH", "X-Argos-Key": "family", "Authorization": "[REDACTED]"}},
                    {"id": "8", "model": "coder", "elapsed_ms": 900, "metadata": {"held": "low priority"},
                     "req_headers": {"X-Argos-Key": "titan", "X-Argos-Priority": "low"}}], "gone": []})
            if self.path == "/api/pool":
                return self._json({"enabled": True, "models": [
                    {"id": "chat", "state": "ready", "persistent": True, "protected": True, "cards": ["0"]},
                    {"id": "coder", "state": "starting", "cards": ["1"]},
                    {"id": "big", "state": "stopped"}],
                    "queue": [{"model": "coder", "position": 1, "waited_seconds": 0.9}],
                    "swaps": [{"model": "coder", "evict": [], "waiters": 1, "elapsed_seconds": 3}]})
            self._json({"error": "engine 404"}, 404)

        def do_POST(self):
            n = int(self.headers.get("Content-Length", 0))
            self.rfile.read(n)
            seen.append({k.lower(): v for k, v in self.headers.items()})
            self._json({"ok": True})

        do_PUT = do_POST

    return Engine


@pytest.fixture
def argos(tmp_path):
    from src.app import create_app

    seen: list = []
    srv = ThreadingHTTPServer(("127.0.0.1", 0), _engine(seen))
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    url = f"http://127.0.0.1:{srv.server_address[1]}"
    app = create_app({"DB": str(tmp_path / "test.db"), "RUNS_DIR": str(tmp_path / "runs"), "MODELS_DIR": str(tmp_path / "models"),
                      "ENGINE_URL": url, "HF_ENDPOINT": "http://127.0.0.1:9", "TELEMETRY": False, "BACKGROUND": False,
                      "UI_PASSWORD": ""})
    inside = app.test_client()
    inside.put("/api/settings/integrations", json={"engine_url": url})
    outside = app.test_client()
    outside.environ_base.update(OUT)
    yield app, inside, outside, seen
    app.extensions["runner"].stop_all()
    srv.shutdown()


def _key(inside, name, scheduler=None):
    made = inside.post("/api/security/keys", json={"name": name}).get_json()["key"]
    if scheduler:
        inside.put(f"/api/security/keys/{made['id']}", json={"rules": {"scheduler": scheduler}})
    return {"Authorization": f"Bearer {made['key']}"}


def test_Schedule_status_says_who_uses_each_model(argos):
    _, inside, _, _ = argos
    inside.post("/api/schedule/live/chat/keep", json={"on": True})
    s = inside.get("/api/schedule/status").get_json()
    assert s["connected"] and s["pool"] and s["serving"]
    models = {m["id"]: m for m in s["models"]}
    assert set(models) == {"chat", "coder"}, "a stopped model nobody is asking for is left out"
    assert models["chat"]["apps"] == ["FAITH"] and models["chat"]["busy"] == 1 and models["chat"]["kept"]
    assert models["coder"]["apps"] == ["titan"], "no app name: the key's name"
    assert s["queue"][0]["model"] == "coder" and s["loading"][0]["model"] == "coder"
    held = next(r for r in s["requests"] if r["id"] == "8")
    assert held["priority"] == "low" and held["held"]
    assert "Authorization" not in json.dumps(s["requests"]), "no other headers are passed on"


def test_Schedule_a_keys_scheduler_access(argos):
    _, inside, outside, _ = argos
    reader, boss, model_only = _key(inside, "faith"), _key(inside, "titan", "control"), _key(inside, "phone", "none")
    inside.put("/api/security/password", json={"new": "hunter22!"})
    for path in ("/api/schedule/status", "/api/callers", "/running"):
        assert outside.get(path, headers=reader).status_code == 200, f"read is the default: {path}"
        assert outside.get(path, headers=model_only).status_code == 403, f"none: {path}"
    assert outside.get("/api/schedule/status").status_code == 401, "no key, no login"
    r = outside.put("/api/serving", json={"on": False}, headers=reader)
    assert r.status_code == 403 and "control" in r.get_json()["error"]
    assert outside.post("/api/schedule/live/chat/keep", json={"on": True}, headers=reader).status_code == 403
    assert outside.post("/api/schedule/live/chat/keep", json={"on": True}, headers=boss).status_code == 200
    assert outside.get("/api/security", headers=boss).status_code == 401, "control never reaches the key settings"
    assert outside.post("/v1/chat/completions", json={"model": "chat"}, headers=model_only).status_code == 200, \
        "none still uses the model API"


def test_Schedule_only_a_control_key_may_push_in(argos):
    _, inside, outside, seen = argos
    reader, boss = _key(inside, "faith"), _key(inside, "titan", "control")

    def send(headers):
        seen.clear()
        assert outside.post("/v1/chat/completions", json={"model": "chat"}, headers=headers).status_code == 200
        return seen[-1]

    assert send({**reader, "X-Argos-Priority": "low"}).get("x-argos-priority") == "low", "anyone may go last"
    assert "x-argos-priority" not in send({**reader, "X-Argos-Priority": "high"}), "a read key may not push in"
    assert send({**boss, "X-Argos-Priority": "high"}).get("x-argos-priority") == "high"
    assert "x-argos-priority" not in send({"X-Argos-Priority": "high"}), "no key: no pushing in"
    got = send({**reader, "X-Argos-Key": "titan"})
    assert got.get("x-argos-key") == "faith", "a caller cannot borrow another key's name"
    assert "x-argos-key" not in send({"X-Argos-Key": "titan"})


def test_Schedule_scheduler_rule_is_checked(argos):
    from src.gateway import clean_rules, scheduler_refusal
    assert clean_rules({})["scheduler"] == "read"
    assert clean_rules({"scheduler": "root"})["scheduler"] == "read"
    assert scheduler_refusal({"scheduler": "control"}, "DELETE") == ""
    assert scheduler_refusal({}, "HEAD") == "" and scheduler_refusal({}, "POST")
