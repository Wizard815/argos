"""The Images page's prompt helper: the Assistant's own chat model rewrites the prompt."""
from src.assistant import AssistantError


def _fake(app, monkeypatch, reply, seen):
    a = app.extensions["pb"].assistant
    monkeypatch.setattr(a, "endpoint", lambda *x, **k: ("http://fake/v1", "qwen-small"))

    def complete(base, model, messages, max_tokens):
        seen.append(messages)
        return reply
    monkeypatch.setattr(a, "_complete", complete)


def test_Images_assist_uses_the_assistant_model(client, app, monkeypatch):
    seen = []
    _fake(app, monkeypatch, 'Sure!\n```json\n{"prompt": "old dwarf, blue cloak", "negative_prompt": "helmet"}\n```', seen)
    r = client.post("/api/images/assist", json={"prompt": "dwarf", "note": "older, blue cloak, no helmet",
                                                "kind": "Pixel art", "addons": "front view"}).get_json()
    assert r["ok"] and r["prompt"] == "old dwarf, blue cloak" and r["negative_prompt"] == "helmet" and r["model"] == "qwen-small"
    user = seen[0][1]["content"]
    assert "older, blue cloak" in user and "Pixel art" in user and "front view" in user


def test_Images_assist_keeps_the_old_negative_when_none_comes_back(client, app, monkeypatch):
    _fake(app, monkeypatch, '{"prompt": "elf archer"}', [])
    r = client.post("/api/images/assist", json={"prompt": "elf", "negative_prompt": "blurry", "note": "archer"}).get_json()
    assert r["prompt"] == "elf archer" and r["negative_prompt"] == "blurry"


def test_Images_assist_says_what_went_wrong(client, app, monkeypatch):
    assert client.post("/api/images/assist", json={}).status_code == 400
    assert client.post("/api/images/assist", json={"note": "x" * 3000}).status_code == 400
    _fake(app, monkeypatch, "no json at all", [])
    r = client.post("/api/images/assist", json={"note": "a knight"})
    assert r.status_code == 502 and "didn't give back a prompt" in r.get_json()["error"]

    def not_ready(*a, **k):
        raise AssistantError("Pick a model for the assistant")
    monkeypatch.setattr(app.extensions["pb"].assistant, "endpoint", not_ready)
    r = client.post("/api/images/assist", json={"note": "a knight"})
    assert r.status_code == 409 and "Pick a model" in r.get_json()["error"]


def test_Images_page_is_in_the_ui(client):
    html = client.get("/").get_data(as_text=True)
    assert 'data-view="images"' in html and "/static/images.js?v=" in html
    assert client.get("/static/images.js").status_code == 200
    assert client.get("/static/vendor/meshview.js").status_code == 200
