"""Settings -> Add-ons (addons.py): sidebar links with a health dot."""
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import pytest

from src import addons


def _app_server(code_for: dict):
    class S(BaseHTTPRequestHandler):
        def log_message(self, *a):
            pass

        def do_GET(self):
            code = code_for.get(self.path, 404)
            self.send_response(code)
            self.send_header("Content-Length", "2")
            self.end_headers()
            self.wfile.write(b"{}")

    srv = ThreadingHTTPServer(("127.0.0.1", 0), S)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    return srv


@pytest.fixture
def site():
    srv = _app_server({"/api/me": 401, "/ok": 200, "/broken": 500})
    yield f"http://127.0.0.1:{srv.server_address[1]}"
    srv.shutdown()


def test_Addons_health_counts_a_login_answer_as_up(client, site):
    r = client.post("/api/addons", json={"name": "drawtoasset", "url": site, "health": "/api/me",
                                         "link": "http://192.168.20.5:8160"})
    assert r.status_code == 200, r.get_json()
    client.post("/api/addons", json={"name": "broken", "url": site, "health": "/broken"})
    client.post("/api/addons", json={"name": "missing", "url": site, "health": "/nope"})
    client.post("/api/addons", json={"name": "gone", "url": "http://127.0.0.1:9", "health": "/"})
    client.post("/api/addons", json={"name": "resting", "url": site, "health": "/ok", "enabled": False})
    d = client.get("/api/addons?fresh=1").get_json()
    st = {a["name"]: a["health_state"]["state"] for a in d["addons"]}
    assert st == {"drawtoasset": "up", "broken": "down", "missing": "down", "gone": "down", "resting": "off"}
    dta = next(a for a in d["addons"] if a["name"] == "drawtoasset")
    assert dta["open"] == "http://192.168.20.5:8160", "the browser opens the link when one is set"
    assert "drawtoasset" not in {s["name"] for s in d["suggested"]}


def test_Addons_rename_and_remove(client, site):
    client.post("/api/addons", json={"name": "bench", "url": site, "health": "/ok"})
    client.post("/api/addons", json={"replace": "bench", "name": "benchboard", "url": site, "health": "/ok"})
    names = [a["name"] for a in client.get("/api/addons").get_json()["addons"]]
    assert names == ["benchboard"]
    assert client.delete("/api/addons/benchboard").get_json()["addons"] == []


@pytest.mark.parametrize("bad", [
    {"name": "", "url": "http://x"},
    {"name": "x", "url": "file:///etc/passwd"},
    {"name": "x", "url": "http://user:pw@x"},
    {"name": "x\ny", "url": "http://x"},
    {"name": "x", "url": "http://x", "health": "http://elsewhere/"},
    {"name": "x", "url": "http://x", "health": "api"},
])
def test_Addons_refuses_bad_entries(client, bad):
    r = client.post("/api/addons", json=bad)
    assert r.status_code == 400


def test_Addons_need_a_login_when_a_password_is_set(client):
    client.put("/api/security/password", json={"new": "hunter22!"})
    out = client.application.test_client()
    out.environ_base["REMOTE_ADDR"] = "192.168.20.40"
    assert out.get("/api/addons").status_code == 401
    assert out.post("/api/addons", json={"name": "x", "url": "http://x"}).status_code == 401


def test_Addons_check_is_cached():
    addons._cache.clear()
    a = addons.clean({"name": "gone", "url": "http://127.0.0.1:9"})
    first = addons.health([a], now=1000.0)["gone"]
    again = addons.health([a], now=1005.0)["gone"]
    assert first["checked"] == again["checked"] == 1000.0
    assert addons.health([a], now=1100.0)["gone"]["checked"] == 1100.0


def test_Addons_a_read_key_may_hand_over_a_picture_but_nothing_else(client):
    from src import gateway
    assert gateway.scheduler_refusal({}, "POST", "/api/images/upload") == ""
    assert gateway.scheduler_refusal({}, "POST", "/api/images/generate") != ""
    assert gateway.scheduler_refusal({}, "POST", "/api/images/bulk") != ""
    assert gateway.scheduler_refusal({"scheduler": "none"}, "POST", "/api/images/upload") != ""


def test_Addons_memory_says_where_a_picture_came_from():
    from src.routes.images import record_text
    up = record_text({"model": "upload", "title": "goblin", "from": "drawtoasset", "created": 0, "stars": 0})
    assert "sent by drawtoasset" in up
    mesh = record_text({"model": "mesh-image", "kind": "mesh", "title": "goblin", "from": "drawtoasset",
                        "ref": "goblins/v12", "created": 0, "stars": 4, "prompt": ""})
    assert "made with mesh-image," in mesh and "drawtoasset sent (goblins/v12)" in mesh


def test_Addons_a_read_key_gets_past_the_login_for_an_upload(client):
    k = client.post("/api/security/keys", json={"name": "drawtoasset"}).get_json()["key"]
    client.put("/api/security/password", json={"new": "hunter22!"})
    out = client.application.test_client()
    out.environ_base.update({"REMOTE_ADDR": "192.168.20.40", "HTTP_AUTHORIZATION": f"Bearer {k['key']}"})
    r = out.post("/api/images/upload", json={"image": "x"})
    assert r.status_code not in (401, 403), r.get_data(as_text=True)  # no engine here: the builder's own 404
    assert out.post("/api/images/generate", json={}).status_code == 403


def test_Addons_suggestion_counts_old_name_and_address():
    lab = next(s for s in addons.SUGGESTED if s["name"] == "L.A.B")
    assert lab["url"] == "http://benchboard:9740", "the container kept its old name"
    assert "L.A.B" in {s["name"] for s in addons.suggested([])}
    assert "was" not in addons.suggested([])[0]
    old = [{"name": "benchboard", "url": "http://192.168.1.9:9740"}]
    assert "L.A.B" not in {s["name"] for s in addons.suggested(old)}, "added before the rename"
    other = [{"name": "my board", "url": "http://benchboard:9740/"}]
    assert "L.A.B" not in {s["name"] for s in addons.suggested(other)}, "same address, own name"
