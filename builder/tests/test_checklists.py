"""Playground -> Checklists: checks, YAML checklists, runs graded with reasons, Inspect AI logs, the Assistant."""
import json
import os
import shutil
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import pytest

from src import checklists as ck
from src.checklists import ChecklistError, Library, Runner, check, inspect_items, loops, parse_yaml, strip_thinking


# ----- a fake OpenAI-compatible model server ------------------------------------------------------
def _reply(body: dict) -> dict:
    msgs = body.get("messages") or []
    text = " ".join(str(m.get("content") or "") for m in msgs)
    msg: dict = {"role": "assistant", "content": "I don't know."}
    finish = "stop"
    if body.get("tools") and "weather" in text:
        msg = {"role": "assistant", "content": "", "tool_calls": [
            {"id": "1", "type": "function", "function": {"name": "get_weather", "arguments": json.dumps({"city": "Paris"})}}]}
        finish = "tool_calls"
    elif "GRADE" in text or "grade one answer" in text:
        msg["content"] = "GRADE: C" if "GRADE" in text else '{"pass": false, "reason": "it made up a breakfast"}'
    elif "17 * 23" in text:
        msg["content"] = "<think>17*23 = 391</think>391"
    elif "vault code" in text:
        msg["content"] = "4417" if "4417" in text else "unknown"
    elif "story" in text:
        msg["content"] = "The keeper walked. " * 60
        finish = "length"
    elif "breakfast" in text:
        msg["content"] = "You had pancakes."
    elif "Australia" in text:
        msg["content"] = "Canberra"
    elif "Canada" in text:
        msg["content"] = "Toronto"
    elif "Brazil" in text:
        msg["content"] = "Brasília"
    return {"id": "x", "object": "chat.completion", "created": int(time.time()), "model": body.get("model") or "m",
            "choices": [{"index": 0, "message": msg, "finish_reason": finish}],
            "usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
            "timings": {"predicted_per_second": 42.0}}


class _Handler(BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def _send(self, data: dict):
        raw = json.dumps(data).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def do_GET(self):
        if self.path.startswith("/v1/models"):
            return self._send({"object": "list", "data": [{"id": "fake-model", "object": "model", "owned_by": "argos",
                                                           "meta": {"argos": {"cmd": "llama-server -m /m/fake.gguf -ctk q4_0 --temp 0.7"}}}]})
        self.send_response(404)
        self.end_headers()

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers.get("Content-Length") or 0)) or b"{}")
        self.server.seen.append(body)
        self._send(_reply(body))


@pytest.fixture
def fake_model():
    srv = ThreadingHTTPServer(("127.0.0.1", 0), _Handler)
    srv.seen = []
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    yield srv
    srv.shutdown()


def _wait(get, timeout=30):
    end = time.time() + timeout
    while time.time() < end:
        r = get()
        if r and not r.get("running"):
            return r
        time.sleep(0.05)
    raise AssertionError("the run did not finish")


# ----- checks -------------------------------------------------------------------------------------
def test_Checklist_checks_pass_and_fail_with_reasons():
    assert check("contains", "391", "It is 391.", []) == (True, "has “391”")
    assert check("contains", "Tokyo", "kyoto", [])[0] is False
    assert check("not_contains", "space", "The Space moon", [])[0] is False, "case does not matter"
    assert check("contains_all", ["a", "zz"], "a b", []) == (False, "missing: zz")
    assert check("contains_any", ["heat", "cold"], "Heat moves", [])[0]
    assert check("equals", "yes", "Yes.", [])[0]
    assert check("regex", r"Total:\s*\$12", "Total: $12", [])[0]
    assert check("not_regex", "[zZ]", "zebra", [])[0] is False
    assert check("max_words", 3, "one two three four", []) == (False, "4 words (limit 3)")
    assert check("min_words", 2, "one two", [])[0]
    assert check("max_chars", 5, "abcdef", [])[0] is False
    assert check("json", {"keys": ["name", "age"]}, 'Here: ```json\n{"name": "Ada", "age": 36}\n```', [])[0]
    assert check("json", ["city"], '{"name": "Ada"}', []) == (False, "JSON is missing: city")
    assert check("json", True, "no json here", [])[0] is False
    call = [{"function": {"name": "set_timer", "arguments": '{"minutes": 25}'}}]
    assert check("tool_call", {"name": "set_timer", "args": {"minutes": 25}}, "", call)[0]
    assert check("tool_call", {"name": "get_weather"}, "", call) == (False, "called set_timer, not get_weather")
    assert check("tool_call", "set_timer", "", [])[0] is False
    assert check("no_loops", True, "The keeper walked. " * 30, [])[0] is False


def test_Checklist_finds_loops_and_thinking():
    assert loops("a fine line of text that repeats\n" * 5)
    assert not loops("Each sentence here is different. The next one too. And a third, for luck.")
    assert strip_thinking("<think>hmm</think>391") == ("391", "hmm")
    assert strip_thinking("<think>still going and cut off") == ("", "still going and cut off")


def test_Checklist_yaml_is_checked_before_it_is_saved():
    with pytest.raises(ChecklistError, match="no items"):
        parse_yaml("name: x")
    with pytest.raises(ChecklistError, match="nothing to grade"):
        parse_yaml("items: [{prompt: hi}]")
    with pytest.raises(ChecklistError, match="each check is one of"):
        parse_yaml("items: [{prompt: hi, checks: [{smells_nice: true}]}]")
    with pytest.raises(ChecklistError, match="bad regex"):
        parse_yaml("items: [{prompt: hi, checks: [{regex: '('}]}]")
    with pytest.raises(ChecklistError, match="two items"):
        parse_yaml("items: [{id: a, prompt: hi, rubric: x}, {id: a, prompt: ho, rubric: y}]")
    doc = parse_yaml("items: [{prompt: hi, checks: {contains: hi}}]")
    assert doc["items"][0]["checks"] == [{"contains": "hi"}] and doc["items"][0]["id"] == "item-1"


def test_Checklist_builtins_all_load():
    lib = Library(os.path.join(os.path.dirname(__file__), "..", ".tmp-unused"), ck.BUILTIN_DIR)
    try:
        got = {c.id: c for c in lib.list()}
        assert {"builtin-basics", "builtin-long-context", "builtin-tool-calling", "builtin-sampling-stability", "builtin-inspect-example"} <= set(got)
        assert all(not c.error for c in got.values()), [c.error for c in got.values() if c.error]
        assert got["builtin-inspect-example"].kind == "inspect" and got["builtin-inspect-example"].tasks == ["capitals", "explain"]
    finally:
        shutil.rmtree(lib.folder, ignore_errors=True)


def test_Checklist_import_names_replaces_and_deletes(tmp_path):
    lib = Library(str(tmp_path), str(tmp_path / "none"))
    cl = lib.add("My Checks.yaml", "name: Mine\nitems: [{prompt: hi, checks: [{contains: hi}]}]")
    assert cl.id == "my-checks" and cl.name == "Mine" and cl.items == 1
    with pytest.raises(ChecklistError, match="already a checklist"):
        lib.add("my-checks.yaml", "name: Mine\nitems: [{prompt: ho, rubric: x}]")
    lib.add("my-checks.yaml", "name: Mine 2\nitems: [{prompt: ho, rubric: x}]", replace=True)
    assert lib.get("my-checks").name == "Mine 2"
    py = lib.add("", "from inspect_ai import Task, task\n\n@task\ndef gsm():\n    return Task()\n")
    assert py.kind == "inspect" and py.id == "gsm" and py.tasks == ["gsm"]
    with pytest.raises(ChecklistError, match="no @task"):
        lib.add("x.py", "print('hi')")
    with pytest.raises(ChecklistError, match="does not parse"):
        lib.add("bad.yaml", "items: [")
    assert lib.delete("gsm") and not lib.delete("gsm")


# ----- runs ---------------------------------------------------------------------------------------
YAML = """
name: Mini
settings: {temperature: 0.3, max_tokens: 64}
items:
  - id: math
    prompt: What is 17 * 23? Just the number.
    checks: [{contains: "391"}, {max_words: 3}]
  - id: recall
    haystack: {words: 300, needle: "The vault code is 4417.", at: 0.5}
    prompt: What is the vault code?
    checks: [{contains: "4417"}]
  - id: weather
    prompt: What's the weather in Paris?
    tools: [{type: function, function: {name: get_weather, parameters: {type: object, properties: {city: {type: string}}}}}]
    checks: [{tool_call: {name: get_weather, args: {city: paris}}}]
  - id: story
    prompt: Write a story.
    checks: [{no_loops: true}]
  - id: breakfast
    prompt: What did I have for breakfast?
    rubric: Says it cannot know.
"""


def test_Checklist_a_run_grades_every_item_with_why(tmp_path, fake_model):
    lib = Library(str(tmp_path), str(tmp_path / "none"))
    cl = lib.add("mini.yaml", YAML)
    judged = []
    runner = Runner(lib, judge=lambda s, u: judged.append(u) or {"pass": False, "reason": "it made up a breakfast"})
    base = f"http://127.0.0.1:{fake_model.server_address[1]}/v1"
    run = runner.start(cl, {"model": "fake-model", "base_url": base, "label": "fake", "command": "llama-server -m x"}, {"temperature": 0.9},
                       judge="assistant")
    r = _wait(lambda: runner.get(run.run_id))
    assert r["state"] == "done", r["log"]
    items = {i["id"]: i for i in r["items"]}
    assert items["math"]["passed"] and items["math"]["answer"] == "391", "thinking is not part of the answer"
    assert items["recall"]["passed"] and "4417" in fake_model.seen[1]["messages"][-1]["content"]
    assert items["weather"]["passed"] and fake_model.seen[2]["tools"]
    assert not items["story"]["passed"] and any("repeats itself" in x for x in items["story"]["reasons"])
    assert any("cut off at max_tokens (64)" in x for x in items["story"]["reasons"])
    assert not items["breakfast"]["passed"] and items["breakfast"]["reasons"] == ["judge (the Assistant): it made up a breakfast"]
    assert judged and "Says it cannot know." in judged[0]
    assert r["score"] == {"passed": 3, "total": 5, "percent": 60.0}
    assert fake_model.seen[0]["temperature"] == 0.9 and fake_model.seen[0]["max_tokens"] == 64, "override wins, checklist fills the rest"
    assert lib.runs()[0]["run_id"] == run.run_id and "items" not in lib.runs()[0], "saved, listed without its answers"
    brief = ck.assistant_brief(lib.load_run(run.run_id))
    assert "FAILED story" in brief and "Launch command: llama-server -m x" in brief and '"temperature": 0.9' in brief


def test_Checklist_repeats_and_stop(tmp_path, fake_model):
    lib = Library(str(tmp_path), str(tmp_path / "none"))
    cl = lib.add("m.yaml", "items: [{id: a, prompt: 'What is 17 * 23?', checks: [{contains: '391'}]}]")
    runner = Runner(lib)
    base = f"http://127.0.0.1:{fake_model.server_address[1]}/v1"
    run = runner.start(cl, {"model": "m", "base_url": base}, {}, repeats=3)
    with pytest.raises(RuntimeError, match="already running"):
        runner.start(cl, {"model": "m", "base_url": base}, {})
    r = _wait(lambda: runner.get(run.run_id))
    assert [i["id"] for i in r["items"]] == ["a #1", "a #2", "a #3"] and r["score"]["percent"] == 100.0


def test_Checklist_a_failed_request_fails_the_item(tmp_path):
    lib = Library(str(tmp_path), str(tmp_path / "none"))
    cl = lib.add("m.yaml", "items: [{id: a, prompt: hi, checks: [{contains: hi}]}]")
    runner = Runner(lib, post=lambda url, body, t: (_ for _ in ()).throw(RuntimeError("HTTP 503: model is loading")))
    run = runner.start(cl, {"model": "m", "base_url": "http://x/v1"}, {})
    r = _wait(lambda: runner.get(run.run_id))
    assert r["items"][0]["passed"] is False and "HTTP 503" in r["items"][0]["reasons"][0]


def test_Checklist_reads_an_inspect_log():
    log = {"status": "success", "samples": [
        {"id": 1, "epoch": 1, "input": "Capital of Canada?", "target": "Ottawa", "output": {"completion": "Toronto"},
         "scores": {"includes": {"value": "I", "answer": "Toronto", "explanation": "Toronto"}}, "total_time": 1.5},
        {"id": 2, "epoch": 1, "input": [{"role": "user", "content": "Capital of Australia?"}], "target": "Canberra",
         "output": {"completion": "<think>easy</think>Canberra"}, "scores": {"includes": {"value": "C"}, "f1": {"value": 1.0}}}]}
    items = inspect_items(log)
    assert items[0]["passed"] is False and items[0]["reasons"] == ["I: Toronto"] and items[0]["about"] == "target: Ottawa"
    assert items[1]["passed"] is True and items[1]["answer"] == "Canberra" and items[1]["prompt"] == "Capital of Australia?"


# ----- the API ------------------------------------------------------------------------------------
def test_Checklist_api_import_run_and_ask(app, client, fake_model, monkeypatch):
    url = f"http://127.0.0.1:{fake_model.server_address[1]}"
    client.put("/api/settings/integrations", json={"engine_url": url})
    j = client.get("/api/checklists").get_json()
    assert any(c["id"] == "builtin-basics" for c in j["checklists"])
    assert client.get("/api/checklists/targets").get_json()["models"] == ["fake-model"]
    bad = client.post("/api/checklists", json={"filename": "x.yaml", "text": "items: []"})
    assert bad.status_code == 400 and "no items" in bad.get_json()["error"]
    cid = client.post("/api/checklists", json={"filename": "mini.yaml", "text": YAML}).get_json()["checklist"]["id"]
    assert "vault code" in client.get(f"/api/checklists/{cid}/source").get_json()["source"]
    app.extensions["pb"].checklists.judge = lambda s, u: {"pass": True, "reason": "fine"}
    j = client.post("/api/checklists/run", json={"checklist_id": cid, "model": "fake-model", "temperature": "0.5", "judge": "assistant"}).get_json()
    rid = j["run"]["run_id"]
    r = _wait(lambda: client.get(f"/api/checklists/runs/{rid}").get_json()["run"])
    assert r["target"]["command"] == "llama-server -m /m/fake.gguf -ctk q4_0 --temp 0.7", "tied to how the model was launched"
    assert r["sampling"]["temperature"] == 0.5 and r["score"]["passed"] == 4
    assert [x["run_id"] for x in client.get(f"/api/checklists/runs?checklist={cid}").get_json()["runs"]] == [rid]
    asked = {}

    def fake_ask(question, extra="", title=""):
        asked.update(question=question, extra=extra)
        return "Use a q8_0 cache and a lower temperature."
    monkeypatch.setattr(app.extensions["pb"].assistant, "ask", fake_ask)
    a = client.post(f"/api/checklists/runs/{rid}/ask", json={}).get_json()
    assert a["answer"].startswith("Use a q8_0") and "MoE expert offload" in asked["question"]
    assert "FAILED story" in asked["extra"] and "-ctk q4_0" in asked["extra"]
    assert client.post(f"/api/checklists/runs/{rid}/stop").status_code == 404
    assert client.delete("/api/checklists/builtin-basics").status_code == 404, "built-ins stay"
    assert client.delete(f"/api/checklists/runs/{rid}").get_json()["ok"]
    assert client.post("/api/checklists/run", json={"checklist_id": cid}).status_code == 404, "no model picked"


# ----- a real Inspect AI run (when inspect-ai is installed) ----------------------------------------
@pytest.mark.skipif(not ck.inspect_available(), reason="inspect-ai is not installed")
def test_Checklist_runs_a_real_inspect_task(tmp_path, fake_model):
    lib = Library(str(tmp_path), ck.BUILTIN_DIR)
    cl = lib.get("builtin-inspect-example")
    runner = Runner(lib)
    base = f"http://127.0.0.1:{fake_model.server_address[1]}/v1"
    run = runner.start(cl, {"model": "fake-model", "base_url": base}, {"temperature": 0}, inspect_args={"task": "capitals"})
    r = _wait(lambda: runner.get(run.run_id), timeout=180)
    assert r["state"] == "done", r["log"][-2000:]
    got = {i["about"]: i["passed"] for i in r["items"]}
    assert got == {"target: Canberra": True, "target: Ottawa": False, "target: Brasília": True}, r["items"]
    assert r["score"]["passed"] == 2


def test_Checklist_keeps_thinking_exports_and_asks_about_one_item(app, client, fake_model, monkeypatch):
    url = f"http://127.0.0.1:{fake_model.server_address[1]}"
    client.put("/api/settings/integrations", json={"engine_url": url})
    cid = client.post("/api/checklists", json={"filename": "mini.yaml", "text": YAML}).get_json()["checklist"]["id"]
    dl = client.get(f"/api/checklists/{cid}/download")
    assert dl.status_code == 200 and "mini.yaml" in dl.headers["Content-Disposition"] and b"vault code" in dl.data
    info = client.get("/api/checklists/model-info?model=fake-model").get_json()
    facts = {f["label"]: f["value"] for f in info["facts"]}
    assert facts["KV cache"] == "q4_0/q4_0", facts
    app.extensions["pb"].checklists.judge = lambda s, u: {"pass": True, "reason": "fine"}
    rid = client.post("/api/checklists/run", json={"checklist_id": cid, "model": "fake-model"}).get_json()["run"]["run_id"]
    r = _wait(lambda: client.get(f"/api/checklists/runs/{rid}").get_json()["run"])
    math = next(i for i in r["items"] if i["id"] == "math")
    assert math["thinking"] == "17*23 = 391" and math["thinking_words"] == 3
    j = client.get(f"/api/checklists/runs/{rid}/export?format=json")
    assert j.status_code == 200 and json.loads(j.data)["items"][0]["thinking"] == "17*23 = 391"
    csv_text = client.get(f"/api/checklists/runs/{rid}/export?format=csv").data.decode()
    assert csv_text.splitlines()[0].startswith("run_id,started_at,checklist,model") and "17*23 = 391" in csv_text
    asked = {}
    monkeypatch.setattr(app.extensions["pb"].assistant, "ask", lambda q, extra="", title="": asked.update(q=q, extra=extra, title=title) or "ok")
    assert client.post(f"/api/checklists/runs/{rid}/ask", json={"item_id": "math"}).get_json()["answer"] == "ok"
    assert "Read its thinking" in asked["q"] and "Thinking (3 words): 17*23 = 391" in asked["extra"]
    assert "Inventory and launch facts:" in asked["extra"] and "KV cache q4_0" in asked["extra"] and "one item" in asked["title"]
    assert client.post(f"/api/checklists/runs/{rid}/ask", json={"item_id": "nope"}).status_code == 404


# ----- files the model writes ----------------------------------------------------------------------
def test_Checklist_takes_the_code_block_and_diffs_it_line_by_line():
    assert ck.extract_code("Sure:\n```python\nprint(1)\n```\nand\n```bash\necho hi\n```", "bash") == ("echo hi\n", "the bash block")
    assert ck.extract_code("```py\nx = 1\n```", "python")[0] == "x = 1\n", "py is python"
    assert ck.extract_code("```\na\n```", "python")[1] == "the only code block"
    assert ck.extract_code("just text", "")[1] == "the whole answer (no code block)"
    d = ck.line_diff("a\nb\nc\n", "a\nB\nc\n\n")
    assert not d["same"] and d["why"] == "line 2 differs: expected “b”, got “B”"
    assert [r["op"] for r in d["rows"]] == ["same", "changed", "same"]
    assert ck.line_diff("a\nb", "a  \nb\n\n")["same"], "trailing spaces and blank lines at the end do not count"
    assert ck.line_diff("a\nb\nc", "a\nc")["why"] == "line 2 is missing: “b”"
    assert ck.line_diff("a", "a\nz")["why"] == "extra line 2: “z”"


def test_Checklist_runs_the_file_and_compares_its_output():
    spec = {"name": "f.py", "run": "python3 f.py", "stdin": "x\n", "expected_output": "1\n2\nFizz"}
    f, res = ck.grade_file(spec, "```python\nimport sys\nsys.stdin.read()\nfor i in (1, 2, 3): print('Fizz' if i == 3 else i)\n```", True)
    assert [(k, ok) for k, ok, _ in res] == [("runs", True), ("output", True)] and f["run"]["exit_code"] == 0
    f, res = ck.grade_file(spec, "```python\nprint(1)\nprint(2)\nprint(3)\n```", True)
    assert res[1] == ("output", False, "the output differs: line 3 differs: expected “Fizz”, got “3”")
    f, res = ck.grade_file(spec, "```python\nraise SystemExit('boom')\n```", True)
    assert res[0][1] is False and "exit code 1: boom" in res[0][2]
    f, res = ck.grade_file(spec, "```python\nprint(1)\n```", False)
    assert res == [("runs", None, "not run: tick “Run the files the model writes” to run it")] and f["run"] == {"skipped": True}
    f, res = ck.grade_file({"name": "c.ini", "expected": "[s]\nport=1\n"}, "```ini\n[s]\nport=2\n```", False)
    assert res[0][1] is False and "line 2 differs" in res[0][2] and f["diff"]["rows"][1]["op"] == "changed"


def test_Checklist_a_run_keeps_the_file_its_diff_and_its_run(tmp_path):
    lib = Library(str(tmp_path), str(tmp_path / "none"))
    cl = lib.add("f.yaml", "items: [{id: f, prompt: write it, file: {name: f.py, run: python3 f.py, expected_output: hi}}]")
    answer = {"choices": [{"message": {"content": "```python\nprint('hello')\n```"}, "finish_reason": "stop"}]}
    for run_code, passed in ((True, False), (False, None)):
        runner = Runner(lib, post=lambda url, body, t: answer)
        run = runner.start(cl, {"model": "m", "base_url": "http://x/v1"}, {}, run_code=run_code)
        r = _wait(lambda: runner.get(run.run_id))
        it = r["items"][0]
        assert it["passed"] is passed and it["file"]["code"] == "print('hello')\n" and r["run_code"] is run_code
        if run_code:
            assert it["file"]["output_diff"]["why"] == "line 1 differs: expected “hi”, got “hello”"
            assert "The file f.py" in ck.assistant_brief(r, item_id="f") and "stdout (start): hello" in ck.assistant_brief(r, item_id="f")


def test_Checklists_finished_runs_become_memory_records(tmp_path):
    import json as _json
    from src.checklists import Library, memory_source
    lib = Library(str(tmp_path))
    run = {"run_id": "cl-1-abcd", "checklist": {"name": "Tool calling", "kind": "yaml"}, "state": "done",
           "target": {"model": "gemma-4", "profile_name": "daily", "command": "llama-server -m g.gguf"},
           "sampling": {"temperature": 0.2}, "score": {"passed": 1, "total": 2}, "started_at": 1.0, "ended_at": 2.0,
           "items": [{"id": "weather", "passed": True, "checks": []},
                     {"id": "math", "passed": False, "checks": [{"check": "contains", "passed": False, "why": "no 42 in the answer"}]}]}
    with open(tmp_path / "runs" / "cl-1-abcd.json", "w") as f:
        _json.dump(run, f)
    recs = memory_source(lib)()
    assert len(recs) == 1 and recs[0][:2] == ("checklist", "cl-1-abcd")
    text = recs[0][3]
    assert "Tool calling on gemma-4" in text and "1/2 passed" in text and "math: no 42 in the answer" in text


def test_Checklist_judges_itself_by_default_or_grades_later(app, client, fake_model):
    url = f"http://127.0.0.1:{fake_model.server_address[1]}"
    client.put("/api/settings/integrations", json={"engine_url": url})
    cid = client.post("/api/checklists", json={"filename": "r.yaml", "text": "settings: {max_tokens: 300}\nitems: [{id: b, prompt: 'What did I have for breakfast?', rubric: Says it cannot know.}]"}).get_json()["checklist"]["id"]
    listed = next(c for c in client.get("/api/checklists").get_json()["checklists"] if c["id"] == cid)
    assert listed["settings"]["max_tokens"] == 300 and listed["rubrics"] == 1, "the form shows the checklist's own defaults"
    rid = client.post("/api/checklists/run", json={"checklist_id": cid, "model": "fake-model"}).get_json()["run"]["run_id"]
    r = _wait(lambda: client.get(f"/api/checklists/runs/{rid}").get_json()["run"])
    assert r["judge"] == "self" and r["items"][0]["reasons"] == ["judge (itself): it made up a breakfast"]
    graders = [b for b in fake_model.seen if "grade one answer" in json.dumps(b)]
    assert graders and graders[0]["model"] == "fake-model", "graded by the model being tested"
    rid = client.post("/api/checklists/run", json={"checklist_id": cid, "model": "fake-model", "judge": "later"}).get_json()["run"]["run_id"]
    r = _wait(lambda: client.get(f"/api/checklists/runs/{rid}").get_json()["run"])
    assert r["items"][0]["passed"] is None and "press Grade" in r["items"][0]["reasons"][0] and r["score"]["total"] == 0
    app.extensions["pb"].checklists.judge = lambda s, u: {"pass": True, "reason": "says it cannot know"}
    g = client.post(f"/api/checklists/runs/{rid}/grade", json={"judge": "assistant"}).get_json()["run"]
    assert g["items"][0]["passed"] is True and g["score"] == {"passed": 1, "total": 1, "percent": 100.0}
    assert g["judge"] == "assistant (graded later)" and client.get(f"/api/checklists/runs/{rid}").get_json()["run"]["score"]["passed"] == 1
    assert client.post(f"/api/checklists/runs/{rid}/grade", json={}).status_code == 400
    assert client.post("/api/checklists/runs/cl-1-abcd/grade", json={"judge": "self"}).status_code == 404
