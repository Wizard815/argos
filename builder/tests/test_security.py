"""Settings -> Security: the web page password and API keys, checked for requests from outside the container."""
import pytest

OUT = {"REMOTE_ADDR": "192.168.20.7"}


def _from(app, environ):
    c = app.test_client()
    c.environ_base.update(environ)
    return c


@pytest.fixture
def outside(app):
    return _from(app, OUT)


def test_Security_off_by_default_everything_opens(outside):
    assert outside.get("/").status_code == 200
    assert outside.get("/api/settings").status_code == 200


def test_Security_a_password_guards_the_page_and_api_until_login(app, client, outside):
    assert client.put("/api/security/password", json={"new": "short"}).status_code == 400, "8 characters at least"
    assert client.put("/api/security/password", json={"new": "hunter22!"}).get_json()["password_set"]
    page = outside.get("/")
    assert page.status_code == 302 and page.headers["Location"].startswith("/login?next=")
    assert outside.get("/running").status_code == 401, "the engine's own paths need the login too"
    assert outside.post("/v1/chat/completions", json={"model": "m"}).status_code != 401, "no keys required: the model API stays open"
    api = outside.get("/api/settings")
    assert api.status_code == 401 and api.get_json()["login"] is True
    assert outside.get("/health").status_code != 401 and outside.get("/login").status_code == 200
    assert outside.post("/login", data={"password": "wrong"}).status_code == 401
    r = outside.post("/login", data={"password": "hunter22!", "next": "https://evil.example/"})
    assert r.status_code == 302 and r.headers["Location"] == "/", "never sent on to another site"
    assert outside.get("/api/settings").status_code == 200, "logged in"
    # a new password signs every browser out
    assert client.put("/api/security/password", json={"current": "hunter22!", "new": "correct horse"}).status_code == 200
    assert outside.get("/api/settings").status_code == 401
    assert client.put("/api/security/password", json={"current": "nope", "new": "x" * 9}).status_code == 403


def test_Security_api_keys_for_the_model_api(app, client, outside):
    assert client.put("/api/security/require-key", json={"on": True}).status_code == 400, "no key yet: would lock every app out"
    made = client.post("/api/security/keys", json={"name": "Hermes"}).get_json()["key"]
    assert made["key"].startswith("argos-") and made["name"] == "Hermes"
    listed = client.get("/api/security").get_json()["keys"]
    assert listed[0]["prefix"] == made["key"][:12] and "key" not in listed[0], "the key itself is shown once, never again"
    assert client.put("/api/security/require-key", json={"on": True}).get_json()["require_key"]

    none = outside.post("/v1/chat/completions", json={"model": "m"})
    assert none.status_code == 401 and none.get_json()["error"]["code"] == "invalid_api_key"
    bad = outside.post("/v1/chat/completions", json={"model": "m"}, headers={"Authorization": "Bearer argos-nope"})
    assert bad.status_code == 401 and "not valid" in bad.get_json()["error"]["message"]
    good = outside.post("/v1/chat/completions", json={"model": "m"}, headers={"Authorization": f"Bearer {made['key']}"})
    assert good.status_code != 401, "past the gate (the engine is not running here, so it fails further on)"
    assert outside.get("/v1/models", headers={"x-api-key": made["key"]}).status_code != 401, "x-api-key works too"
    assert outside.get("/api/settings").status_code == 200, "no password: the page stays open"

    assert client.delete(f"/api/security/keys/{made['id']}").status_code == 200
    assert outside.post("/v1/chat/completions", json={"model": "m"}, headers={"Authorization": f"Bearer {made['key']}"}).status_code == 401


def test_Security_a_key_opens_the_api_but_not_security_itself(app, client, outside):
    key = client.post("/api/security/keys", json={"name": "dashboard"}).get_json()["key"]["key"]
    client.put("/api/security/password", json={"new": "hunter22!"})
    h = {"Authorization": f"Bearer {key}"}
    assert outside.get("/api/settings", headers=h).status_code == 200
    assert outside.get("/api/security", headers=h).status_code == 401
    assert outside.post("/api/security/keys", json={"name": "x"}, headers=h).status_code in (401, 403), "a read key is refused before it gets there"


def test_Security_a_reverse_proxy_on_the_same_host_is_not_inside(app, client):
    client.put("/api/security/password", json={"new": "hunter22!"})
    proxy = _from(app, {"REMOTE_ADDR": "127.0.0.1"})
    assert proxy.get("/api/settings", headers={"X-Forwarded-For": "203.0.113.9"}).status_code == 401
    assert proxy.get("/api/settings").status_code == 200, "the container itself"


def test_Security_argos_password_clear(app, client, monkeypatch, tmp_path):
    from src import security
    client.put("/api/security/password", json={"new": "hunter22!"})
    sec = app.extensions["security"]
    assert sec.password_set()
    monkeypatch.setattr(security, "Security", lambda store: sec)
    assert security.main(["clear"]) == 0
    sec._cache = (0.0, {})
    assert not sec.password_set()


def _fresh(tmp_path, **cfg):
    from src.app import create_app
    a = create_app({"DB": str(tmp_path / "s.db"), "RUNS_DIR": str(tmp_path / "r"), "TELEMETRY": False, "BACKGROUND": False, **cfg})
    return a, _from(a, OUT)


def test_Security_a_new_install_starts_with_admin_unless_told_otherwise(tmp_path):
    a, c = _fresh(tmp_path, UI_PASSWORD=None)  # no ARGOS_UI_PASSWORD at all
    sec = a.extensions["security"]
    assert sec.password_set() and sec.default_password()
    assert c.get("/api/settings").status_code == 401
    # "admin" does not log a browser in: it only opens the page that replaces it
    step = c.post("/login", data={"password": "admin", "next": "/#schedule"})
    assert step.status_code == 200 and b'action="/login/change"' in step.data
    assert c.get("/api/settings").status_code == 401, "still not logged in"
    assert c.put("/api/security/password", json={"current": "admin", "new": "my own one"}).status_code == 401
    assert c.get("/api/auth/status").get_json()["default_password"] is True
    assert c.post("/login/change", data={"password": "short"}).status_code == 400
    assert c.post("/login/change", data={"password": "admin"}).status_code == 400
    done = c.post("/login/change", data={"password": "my own one", "next": "/#schedule"})
    assert done.status_code == 302 and done.headers["Location"] == "/#schedule"
    assert not sec.default_password() and c.get("/api/settings").status_code == 200, "logged in with the new one"
    other = _from(a, OUT)
    assert other.post("/login", data={"password": "admin"}).status_code == 401, "admin is gone"
    assert other.post("/login", data={"password": "my own one"}).status_code == 302
    # a restart does not bring "admin" back: only the first start reads ARGOS_UI_PASSWORD
    a2, _ = _fresh(tmp_path, UI_PASSWORD=None)
    assert a2.extensions["security"].password_set() and not a2.extensions["security"].default_password()


def test_Security_an_empty_ARGOS_UI_PASSWORD_is_no_login(tmp_path):
    a, c = _fresh(tmp_path, UI_PASSWORD="")
    assert not a.extensions["security"].password_set() and c.get("/api/settings").status_code == 200


def test_Security_ARGOS_UI_PASSWORD_sets_your_own(tmp_path):
    a, c = _fresh(tmp_path, UI_PASSWORD="kettle-orbit-73")
    assert not a.extensions["security"].default_password()
    assert c.post("/login", data={"password": "kettle-orbit-73"}).status_code == 302


def test_Security_setup_none_means_no_login(tmp_path):
    a, _ = _fresh(tmp_path, UI_PASSWORD="none")
    assert not a.extensions["security"].password_set()


def test_Security_the_change_page_needs_the_default_password_first(tmp_path):
    a, c = _fresh(tmp_path, UI_PASSWORD=None)
    r = c.post("/login/change", data={"password": "my own one"})
    assert r.status_code == 302 and r.headers["Location"].startswith("/login"), "no admin login before it: nothing changes"
    assert a.extensions["security"].default_password()
    # and once a real password is set, the page does nothing at all
    a2, c2 = _fresh(tmp_path / "b", UI_PASSWORD="kettle-orbit-73")
    assert c2.post("/login/change", data={"password": "another one"}).status_code == 302
    assert c2.post("/login", data={"password": "kettle-orbit-73"}).status_code == 302


def test_Security_a_session_from_the_default_password_no_longer_counts(tmp_path):
    a, c = _fresh(tmp_path, UI_PASSWORD=None)
    sec = a.extensions["security"]
    with c.session_transaction() as s:   # a cookie from before this rule
        s["auth"], s["stamp"] = True, sec.password_stamp()
    assert c.get("/api/settings").status_code == 401


def test_Security_mcp_is_never_open_once_a_guard_is_on(app, client, outside):
    assert outside.post("/mcp", json={"jsonrpc": "2.0", "id": 1, "method": "ping"}).status_code != 401, "nothing set: open"
    key = client.post("/api/security/keys", json={"name": "Hermes"}).get_json()["key"]["key"]
    client.put("/api/security/password", json={"new": "hunter22!"})
    ping = {"jsonrpc": "2.0", "id": 1, "method": "ping"}
    none = outside.post("/mcp", json=ping)
    assert none.status_code == 401 and "/mcp" in none.get_json()["error"]["message"], "a password alone closes it"
    assert outside.post("/mcp/github", json=ping).status_code == 401
    assert outside.post("/v1/chat/completions", json={"model": "m"}).status_code != 401, "the model API stays as it was"
    assert outside.post("/mcp", json=ping, headers={"Authorization": f"Bearer {key}"}).status_code != 401
    assert outside.post("/login", data={"password": "hunter22!"}).status_code == 302
    assert outside.post("/mcp", json=ping).status_code != 401, "a logged-in browser"


def test_Security_a_gpu_node_reaches_the_engine_past_the_login(app, client, outside):
    """argos-node posts its heartbeat with the node token, not a login: the engine checks that token itself."""
    assert client.put("/api/security/password", json={"new": "hunter22!"}).status_code == 200
    assert outside.get("/api/nodes").status_code == 401, "the Nodes page's data still needs the login"
    beat = outside.post("/api/nodes/heartbeat", json={"name": "pc2"}, headers={"Authorization": "Bearer node-token"})
    assert beat.status_code != 401 or "login" not in (beat.get_json() or {}), "past the gate (the engine is not running here)"


def _control_key(client, name="titan"):
    k = client.post("/api/security/keys", json={"name": name}).get_json()["key"]
    assert client.put(f"/api/security/keys/{k['id']}", json={"rules": {"scheduler": "control"}}).status_code == 200
    return {"Authorization": f"Bearer {k['key']}"}


def test_Security_a_control_key_never_runs_commands(app, client, outside):
    h = _control_key(client)
    client.put("/api/security/password", json={"new": "hunter22!"})
    for path in ("/api/launches", "/api/command/build", "/api/runners/custom", "/api/servers", "/api/mcp/servers"):
        r = outside.post(path, json={}, headers=h)
        assert r.status_code == 403 and "log in" in r.get_json()["error"], path
    assert outside.get("/api/settings", headers=h).status_code == 200, "reading still works"


def test_Security_a_control_key_changes_serving_and_nothing_else(app, client, outside):
    """Scheduler access "control" is load, unload, keep, holds and the serving switch. The rest of /api can run a
    command in Argos (a checklist, a profile's command line, rocm_smi, LD_PRELOAD) or send a stored token to another
    host (hf_endpoint), so a key never changes it."""
    h = _control_key(client)
    client.put("/api/security/password", json={"new": "hunter22!"})
    for method, path in (("POST", "/api/checklists"), ("POST", "/api/checklists/run"), ("POST", "/api/profiles"),
                         ("PUT", "/api/settings/gpu"), ("PUT", "/api/settings/always"),
                         ("PUT", "/api/settings/downloads"), ("POST", "/api/env-presets"), ("POST", "/api/train"),
                         ("POST", "/api/convert"), ("POST", "/api/downloads"), ("POST", "/api/autotune"),
                         ("PUT", "/api/power/profile"), ("DELETE", "/api/profiles/x")):
        r = outside.open(path, method=method, json={}, headers=h)
        assert r.status_code == 403 and "log in" in r.get_json()["error"], (method, path)
    for method, path in (("POST", "/api/schedule/live/m/unload"), ("PUT", "/api/serving"),
                         ("POST", "/api/requests/abc/next"), ("POST", "/api/guard/forget"),
                         ("PUT", "/api/profiles/active"), ("POST", "/api/mcp"), ("POST", "/api/images/generate")):
        assert outside.open(path, method=method, json={}, headers=h).status_code != 403, (method, path)


def test_Security_a_read_key_does_not_unload(app, client, outside):
    k = client.post("/api/security/keys", json={"name": "dash"}).get_json()["key"]
    client.put("/api/security/password", json={"new": "hunter22!"})
    h = {"Authorization": f"Bearer {k['key']}"}
    assert outside.get("/unload", headers=h).status_code == 403, "llama-swap's GET /unload changes things"
    assert outside.get("/running", headers=h).status_code != 403


def test_Security_cross_site_requests_to_passed_through_apps_are_refused(app, client, outside):
    """ComfyUI and a model server's own pages sit under the model API's prefixes, and the engine strips Origin."""
    evil = {"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors", "Origin": "https://evil.example"}
    for path in ("/comfyui/prompt", "/upstream/m/slots/0?action=erase"):
        assert outside.post(path, json={}, headers=evil).status_code == 403, path
        assert outside.post(path, json={}, headers={"Sec-Fetch-Site": "same-origin"}).status_code != 403, path
        assert outside.post(path, json={}).status_code != 403, "not a browser: " + path
        assert outside.post(path, json={}, headers={**evil, "Authorization": "Bearer k"}).status_code != 403, path
    assert outside.post("/v1/chat/completions", json={"model": "m"}, headers=evil).status_code != 403, \
        "the model API itself is left to its key rules"


def test_Security_cross_site_requests_are_refused(app, client, outside):
    # no password: every request is open, so a page on another site is the only thing in the way
    evil = {"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors", "Origin": "https://evil.example"}
    r = outside.post("/api/launches/abc/stop", headers=evil)
    assert r.status_code == 403 and "another web site" in r.get_json()["error"]
    assert outside.post("/api/launches/abc/stop", headers={**evil, "Sec-Fetch-Site": "same-site"}).status_code == 403, \
        "another app on another port of the same server"
    assert outside.get("/unload", headers={"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors"}).status_code == 403, \
        "an <img> to the engine's GET /unload"
    assert outside.get("/", headers={"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate"}).status_code == 200, \
        "a link from another site opens the page"
    assert outside.get("/api/settings", headers={"Sec-Fetch-Site": "same-origin"}).status_code == 200, "the page itself"
    # old browsers without Fetch Metadata: Origin against Host
    assert outside.post("/api/launches/abc/stop", headers={"Origin": "https://evil.example"}).status_code == 403
    assert outside.post("/api/launches/abc/stop", headers={"Origin": "http://localhost"}).status_code != 403, "same host"
    assert outside.post("/api/launches/abc/stop", headers={"Origin": "https://argos.lan",
                                                            "X-Forwarded-Host": "argos.lan"}).status_code != 403, \
        "behind a reverse proxy that names the host"
    # apps are not browsers and send neither header; a Bearer key cannot be added by another site
    assert outside.post("/api/launches/abc/stop").status_code != 403
    assert outside.post("/v1/chat/completions", json={"model": "m"}, headers=evil).status_code != 403, \
        "the model API stays as its key rules say"
    basic = {**evil, "Authorization": "Basic " + __import__("base64").b64encode(b"u:argos-x").decode()}
    assert outside.post("/v1/chat/completions", json={"model": "m"}, headers=basic).status_code == 403, \
        "browser-kept Basic credentials (GHSA-g4gp-qf3f-4x4w)"
