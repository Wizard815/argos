"""Faults that lost data quietly: a write that left the database locked, settings read back stale, tokens not
counted, models unloaded while they answered, MCP servers left running."""
import json
import sys
import textwrap
import threading
import time
from datetime import datetime, timezone

import pytest

import tests.test_gateway as TG
from src.db import Store
from src.integrations import engine_api
from tests.test_gateway import _key, _out, _serve, gw  # noqa: F401 - gw is a fixture


# ----- the store --------------------------------------------------------------------------------------------------
def test_Store_a_failed_write_leaves_the_database_free(tmp_path):
    s = Store(str(tmp_path / "a.db"))
    s.save_server({"name": "x"})
    failed, end, seen = threading.Event(), threading.Event(), []

    def worker():
        try:
            s.save_server({"name": "x"})
        except Exception as exc:  # noqa: BLE001 - the name is taken
            seen.append(exc)
        failed.set()
        end.wait(10)

    t = threading.Thread(target=worker)
    t.start()
    failed.wait(10)
    s.set_setting("a", 1)  # waited 5 s and failed with "database is locked" before
    end.set()
    t.join()
    assert seen and s.get_settings()["a"] == 1


def test_Store_settings_read_during_a_write_are_not_kept(tmp_path):
    s = Store(str(tmp_path / "a.db"))
    s.set_setting("k", "old")
    write = s._x

    def slow(*a, **kw):
        s.get_settings()  # another request reads just before the commit
        return write(*a, **kw)

    s._x = slow
    s.set_setting("k", "new")
    assert s.get_settings()["k"] == "new"


def test_Store_event_search_ignores_case_and_sums_are_numbers(app):
    s = app.extensions["pb"].store
    s.add_event("schedule", "Unloaded Qwen model")
    assert len(s.list_events(q="qwen")) == 1
    s._x("INSERT INTO requests (source_id, ts, model, input_tokens, output_tokens, status) VALUES (1, ?, 'm', 1000, 20, 200)", (time.time(),))
    row = s.request_stats(time.time() - 60)[0]
    assert type(row["input_tokens"]) is int and json.dumps(row)


# ----- the schedule -----------------------------------------------------------------------------------------------
def test_Plans_idle_unload_min_is_saved_and_changes_do_not_overwrite_each_other(app):
    plans = app.extensions["pb"].plans
    plans.update({"idle_unload_min": 0})
    assert plans.get()["idle_unload_min"] == 0
    for i in range(30):
        plans.update({"persistent": []})
        both = threading.Barrier(2)
        a = threading.Thread(target=lambda: (both.wait(), plans.update({"persistent": ["keep"]})))
        b = threading.Thread(target=lambda: (both.wait(), plans.set_measured("m", 1.0 + i, [1.0])))
        a.start(), b.start(), a.join(), b.join()
        got = plans.get()
        assert got["persistent"] == ["keep"] and got["measured"]["m"]["gib"] == 1.0 + i


def test_Schedule_idle_unload_leaves_an_answering_model(app, monkeypatch):
    from src import scheduler
    pb, now, done = app.extensions["pb"], time.time(), []
    pb.store._x("INSERT INTO requests (source_id, ts, model, status) VALUES (1, ?, 'm', 200)", (now - 7200,))
    monkeypatch.setattr(engine_api, "unload_model", lambda u, m, **k: done.append(m))
    for busy, want in (({"in_flight": 1}, []), ({"slots": [{"phase": "decode"}]}, []), ({}, ["m"])):
        monkeypatch.setattr(engine_api, "pool_state", lambda u, **k: {"models": [{"id": "m", "state": "ready", **busy}]})
        scheduler.idle_unload(pb.plans, pb.store, "http://e", lambda *a, **k: None, now=now)
        assert done == want


def test_Assistant_idle_unload_leaves_a_model_others_use(client, app, monkeypatch):
    from tests.test_assistant_embed import EMBED, engine_pair
    a, _, unloaded = engine_pair(client, app, monkeypatch)
    now = time.time()
    state = {"id": EMBED, "state": "ready", "last_used": datetime.fromtimestamp(now + 900, timezone.utc).isoformat()}
    monkeypatch.setattr(engine_api, "pool_state", lambda url, **k: {"enabled": True, "models": [state]})
    a.last_used = now + 960
    a.unload_idle(now)
    a.unload_idle(now + 16 * 60)
    assert unloaded == []
    state["last_used"] = None
    a.unload_idle(now + 16 * 60)
    assert len(unloaded) == 1


def test_Schedule_replay_reads_the_time_as_the_end_of_the_request():
    from src.routes.schedule import replay_steps
    # A answers for 10 minutes; B runs inside it
    rows = [{"model": "A", "ts": 1600, "duration_ms": 600000}, {"model": "B", "ts": 1540, "duration_ms": 60000}]
    steps = [(s["op"], s["model"]) for s in replay_steps(rows, 900)[0] if s["op"] != "wait"]
    assert steps == [("request", "A"), ("request", "B"), ("finish", "B"), ("finish", "A")]


def test_Schedule_row_leaves_out_tensors_kept_on_the_cpu(tmp_path, monkeypatch):
    from src import schedule_rows
    from src.scheduler import DEFAULT_PLAN
    monkeypatch.setattr(schedule_rows, "file_bytes", lambda p: 24 * 2 ** 30)
    monkeypatch.setattr(schedule_rows, "arch_of", lambda p: None)
    monkeypatch.setattr(schedule_rows, "moe_cpu_bytes", lambda c, p: 0)
    monkeypatch.setattr(schedule_rows, "override_cpu_bytes", lambda c, p: 20 * 2 ** 30 if c.get("override-tensor") else 0)
    size = [schedule_rows._row("x", "x", "profile", "llama-server -m /m/a.gguf -c 4096" + more, DEFAULT_PLAN, None, {})[0]["effective_gib"]
            for more in ("", " -ot exps=CPU")]
    assert size[0] - size[1] > 19


# ----- token counts -----------------------------------------------------------------------------------------------
class Engine(TG.Engine):
    def do_POST(self):
        b = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        if "embeddings" in self.path:
            return self._send(200, {"usage": {"prompt_tokens": 4000, "total_tokens": 4000},
                                    "data": [{"index": i, "embedding": [0.123456789] * 1024} for i in range(32)]})
        if "messages" in self.path:
            ev = [{"type": "message_start", "message": {"id": "m", "usage": {"input_tokens": 9000, "output_tokens": 1}}},
                  {"type": "content_block_delta", "index": 0, "delta": {"type": "text_delta", "text": "hi" * 90000}},
                  {"type": "message_delta", "delta": {"stop_reason": "end_turn"}, "usage": {"output_tokens": 20}}]
            return self._send(200, "".join(f"event: {e['type']}\ndata: {json.dumps(e)}\n\n" for e in ev).encode(), "text/event-stream")
        out = b'data: {"choices":[{"delta":{"content":"hi"}}]}\n\n' * 50
        if (b.get("stream_options") or {}).get("include_usage"):
            out += b'data: {"choices":[],"usage":{"prompt_tokens":7000,"completion_tokens":49}}\n\n'
        self._send(200, out + b"data: [DONE]\n\n", "text/event-stream")


@pytest.fixture
def counted(gw):  # noqa: F811
    s = _serve(Engine)
    gw.config["ENGINE_URL"] = f"http://127.0.0.1:{s.server_address[1]}"
    yield gw
    s.shutdown()


def _usage(app):
    return [(r["input_tokens"], r["output_tokens"]) for r in app.test_client().get("/api/security/usage").get_json()["rows"]]


@pytest.mark.parametrize("path,body,want", [
    ("/v1/messages", {"messages": [], "stream": True, "max_tokens": 5}, (9000, 20)),
    ("/v1/embeddings", {"input": "x"}, (4000, 0)),
    ("/v1/chat/completions", {"messages": [], "stream": True, "stream_options": {"include_usage": True}}, (7000, 49)),
    # a stream that never says: counted by its text and its events
    ("/v1/chat/completions", {"messages": [{"role": "user", "content": "x" * 400}], "stream": True}, (100, 50)),
])
def test_Gateway_counts_the_tokens_of(counted, path, body, want):
    o = _out(counted, _key(counted))
    assert o.post(path, json={"model": "fast", **body}).data
    assert _usage(counted) == [want]


def test_Gateway_counts_what_an_app_got_before_it_hung_up():
    from src.gateway import UsageReader
    u = UsageReader(True, {"messages": [{"role": "user", "content": [{"type": "text", "text": "x" * 40},
                                                                       {"type": "image_url", "image_url": {"url": "data:image/png;base64," + "A" * 9999}}]}]})
    u.feed(b'data: {"choices":[{"delta":{"content":"a"}}]}\n\ndata: {"choices":[{"del')
    assert u.tokens(False) == (10, 2)


def test_Gateway_library_groups_and_key_groups_are_kept_apart(client, app):
    from src.routes.models import split_group_settings
    client.put("/api/gateway/groups", json={"groups": {"chatty": ["fast"]}})
    client.put("/api/library/groups", json={"groups": [{"name": "Mine", "models": ["fast"]}]})
    assert client.get("/api/gateway").get_json()["groups"] == {"chatty": ["fast"]}
    store = app.extensions["pb"].store
    store.set_setting("_library_groups", None)
    store.set_setting("_model_groups", {"groups": [{"name": "Old", "models": ["a"]}]})  # as the Library saved them
    split_group_settings(store)
    assert client.get("/api/library/groups").get_json()["groups"] == [{"name": "Old", "models": ["a"]}]
    assert client.get("/api/gateway").get_json()["groups"] == {}


# ----- MCP servers ------------------------------------------------------------------------------------------------
MCP = textwrap.dedent('''
    import json, os, sys
    ready = False
    for line in sys.stdin:
        m = json.loads(line)
        if m["method"] == "initialize":
            bad = not os.path.exists(sys.argv[1])
            open(sys.argv[1], "w").close()
            r = {"error": {"code": 1, "message": "not yet"}} if bad else {"result": {}}
        elif m["method"] == "notifications/initialized":
            ready = True
            continue
        else:
            r = {"result": {"tools": [{"name": "t"}]}} if ready else {"error": {"code": 2, "message": "not initialized"}}
        print(json.dumps({"jsonrpc": "2.0", "id": m["id"], **r}), flush=True)
''')


def test_Mcp_a_failed_start_is_tried_again_and_a_removed_server_stops(app, client, tmp_path):
    script = tmp_path / "s.py"
    script.write_text(MCP)
    g = app.extensions["pb"].mcp
    g.save([{"name": "t", "command": sys.executable, "args": [str(script), str(tmp_path / "flag")]}])
    from src.mcp_gateway import MCPError
    with pytest.raises(MCPError, match="not yet"):
        g.tools("t")
    first = g.clients["t"][1].proc
    assert first.poll() is not None, "the half-started server is stopped"
    assert [t["name"] for t in g.tools("t")] == ["t"]
    proc = g.clients["t"][1].proc
    client.delete("/api/mcp/servers/t")
    assert proc.poll() is not None


# ----- pictures in tool results -----------------------------------------------------------------------------------
def test_Translate_keeps_pictures_in_tool_results():
    from src import api_translate as T
    img = {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": "AAAA"}}
    call = {"role": "assistant", "content": [{"type": "tool_use", "id": "t1", "name": "Read", "input": {}}]}
    got = T.messages_to_chat({"model": "m", "messages": [call, {"role": "user", "content": [
        {"type": "tool_result", "tool_use_id": "t1", "content": [img]}, {"type": "text", "text": "what is it?"}]}]})["messages"]
    assert [m["role"] for m in got] == ["assistant", "tool", "user"] and "see the next" in got[1]["content"]
    assert [p["type"] for p in got[2]["content"]] == ["text", "image_url", "text"]
    out = {"type": "function_call_output", "output": [{"type": "input_image", "image_url": "data:image/png;base64,AAAA"}]}
    got = T.responses_to_chat({"model": "m", "input": [
        {"type": "function_call", "call_id": "a", "name": "v", "arguments": "{}"},
        {"type": "function_call", "call_id": "b", "name": "v", "arguments": "{}"},
        {**out, "call_id": "a"}, {**out, "call_id": "b"}]})["messages"]
    assert [m["role"] for m in got] == ["assistant", "tool", "tool", "user"]
    assert sum(p["type"] == "image_url" for p in got[3]["content"]) == 2
