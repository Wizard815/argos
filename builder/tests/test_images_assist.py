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


GALLERY = {"entries": [
    {"id": "20261212-100000-aaaaaaaa", "created": "2026-12-12T10:00:00Z", "kind": "image", "model": "img-pixel",
     "title": "Red soldier", "prompt": "a red soldier with a spear", "stars": 5, "note": "great cape"},
    {"id": "20261212-100001-bbbbbbbb", "created": "2026-12-12T10:00:01Z", "kind": "image", "model": "img-pixel",
     "title": "Red soldier", "prompt": "a red soldier with a spear, photo", "stars": 1, "note": "too realistic"},
    {"id": "20261212-100002-cccccccc", "created": "2026-12-12T10:00:02Z", "kind": "mesh", "model": "mesh-dnd",
     "title": "Dwarf", "prompt": "a dwarf cleric", "stars": 0},
    {"id": "20261212-100003-dddddddd", "created": "2026-12-12T10:00:03Z", "kind": "image", "model": "upload",
     "title": "my knight", "prompt": "", "stars": 0},
]}


def test_Images_gallery_is_in_memory_and_feeds_the_rewrite(client, app, monkeypatch):
    import json as _json
    from http.server import BaseHTTPRequestHandler
    from .fakes import serve

    class Engine(BaseHTTPRequestHandler):
        def log_message(self, *a):
            pass

        def do_GET(self):
            body = _json.dumps(GALLERY if self.path.startswith("/api/images") else {}).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(body)

    pb = app.extensions["pb"]
    with serve(Engine) as url:
        from src.routes.images import memory_source
        pb.memory.extra_sources = [f for f in pb.memory.extra_sources if f.__name__ != "images"]
        pb.memory.extra_sources.append(memory_source(lambda: {"integrations": {"engine_url": url}}))
        pb.memory.sync(embed=False)
        texts = [f["text"] for f in pb.memory.search("red soldier spear", k=10, sources={"image"}, vectors=False)]
        assert any("5 stars, note: great cape" in t for t in texts)
        every = [r["text"] for r in pb.memory.browse(source="image")["records"]]
        assert len(every) == 4 and any("your own picture" in t for t in every) and any("3D model" in t for t in every)

        seen = []
        _fake(app, monkeypatch, '{"prompt": "red soldier, spear, red cape"}', seen)
        r = client.post("/api/images/assist", json={"prompt": "a red soldier with a spear", "note": "bigger cape"}).get_json()
        assert r["examples"] == {"liked": 1, "disliked": 1}
        user = seen[0][1]["content"]
        assert "rated well" in user and "great cape" in user and "rated badly" in user and "too realistic" in user


def test_Images_questions_get_the_gallery_in_the_digest(app):
    pb = app.extensions["pb"]
    st = pb.store
    for i, t in enumerate(["Image 2026-12-13: picture “Dwarf” made with img-sdxl, 5 stars, note: love the painted mini look. Prompt: dwarf",
                           "Image 2026-12-13: picture “Dwarf” made with img-sdxl, 1 star, note: too realistic. Prompt: dwarf, photo",
                           "Image 2026-12-13: picture “Castle” made with img-sdxl, not rated. Prompt: castle"]):
        st._x("INSERT INTO memory_records (source, key, ts, text, hash) VALUES (?,?,?,?,?)", ("image", f"k{i}", 1.0 + i, t, f"h{i}"))
    lines = pb.assistant._images_lines("which pictures did I like?")
    joined = "\n".join(lines)
    assert "3 results, 2 rated" in joined and "Rated best:" in joined and "painted mini" in joined and "too realistic" in joined
    assert pb.assistant._images_lines("how fast is gemma on GPU1?") == []


def test_Images_invented_actions_are_dropped(app):
    text, actions = app.extensions["pb"].assistant._actions("You liked the dwarf best.\nACTION show image 2026-12-13")
    assert text == "You liked the dwarf best." and actions == []


def test_Images_workflows_never_become_model_buttons(app, monkeypatch):
    pb = app.extensions["pb"]
    pb.store._x("INSERT INTO memory_records (source, key, ts, text, hash) VALUES (?,?,?,?,?)",
                ("image", "k1", 1.0, "Image 2026-12-13: picture “Dwarf” made with img-sdxl, 5 stars. Prompt: dwarf", "h1"))
    monkeypatch.setattr(pb.store, "list_models_seen", lambda: [{"model_id": "img-sdxl"}, {"model_id": "qwen3-8b"}])
    ids = pb.assistant._actionable_ids()
    assert "img-sdxl" not in ids and "qwen3-8b" in ids
    _text, actions = pb.assistant._actions("ok\nACTION unload img-sdxl\nACTION unload qwen3-8b")
    assert [a["model"] for a in actions] == ["qwen3-8b"]
