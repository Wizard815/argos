"""Logs -> Saved runs: run logs on persistent disk, their header and end, rotation, and the routes."""
import json
import os
import sys
import time

import pytest

from src import runlogs


@pytest.fixture
def logdir(tmp_path, monkeypatch):
    d = tmp_path / "engine-logs"
    monkeypatch.setenv("ARGOS_ENGINE_LOG_DIR", str(d))
    monkeypatch.delenv("ARGOS_ENGINE_LOG_KEEP", raising=False)
    return d


def _text(path):
    with open(path, encoding="utf-8") as f:
        return f.read()


def test_RunLogs_header_output_and_end(logdir):
    rl = runlogs.open_run("bench", "bench-1", "qwen3-8b",
                          ["/app/bin/remote-llama", "rocm", "--bench", "-m", "/m/x.gguf", "--api-key", "s3cret", "-sm", "row"],
                          {"HIP_VISIBLE_DEVICES": "1", "REMOTE_SSH_KEY": "/run/secrets/k", "HF_TOKEN": "hf_abc"})
    assert rl and os.path.dirname(rl.path) == str(logdir / "bench")
    head = _text(rl.path)  # the header is on disk at once
    assert "#argos model: qwen3-8b" in head and "#argos run: bench-1" in head and head.endswith("#argos ---\n")
    assert "#argos gpus: HIP_VISIBLE_DEVICES=1 -sm=row" in head
    assert "s3cret" not in head and "hf_abc" not in head and "/run/secrets/k" not in head
    assert "--api-key '[redacted]'" in head and "HF_TOKEN='[redacted]'" in head
    rl.write("pp512: 900 t/s\n")
    assert "pp512: 900 t/s" in _text(rl.path), "written straight through, no buffer"
    rl.close(runlogs.exit_text(-15), "stopped")
    info = runlogs.parse(rl.path)
    assert info["end"]["exit"] == "signal: SIGTERM" and info["end"]["state"] == "stopped"
    assert runlogs.status(rl.path, info)[0] == "ok", "stopped by the person: a clean end"
    rl.write("after\n")  # a closed log takes nothing more
    assert "after" not in _text(rl.path)


def test_RunLogs_off_without_a_folder(monkeypatch):
    monkeypatch.delenv("ARGOS_ENGINE_LOG_DIR", raising=False)
    rl = runlogs.open_run("checklist", "cl-1", "m")
    assert not rl
    rl.line("nothing")
    rl.close()
    assert runlogs.list_logs() == {"model": [], "bench": [], "checklist": []}


def test_RunLogs_keeps_the_last_five_and_never_one_still_written(logdir):
    first = runlogs.open_run("checklist", "cl-0", "m")  # still running through everything below
    for i in range(7):
        runlogs.open_run("checklist", f"cl-{i + 1}", "m").close()
        time.sleep(0.002)
    names = os.listdir(logdir / "checklist")
    assert len(names) == 6 and os.path.basename(first.path) in names
    first.close()  # once closed, it is the oldest of six: rotated out
    assert len(os.listdir(logdir / "checklist")) == 5
    assert not os.path.exists(first.path)


def test_RunLogs_never_closed_says_why(logdir, monkeypatch):
    folder = logdir / "model"
    folder.mkdir(parents=True)
    path = folder / "20261207-040900.000_big-model_abcd.log"
    path.write_text("#argos engine-log v1\n#argos model: big-model\n#argos started_unix: 1765080540\n"
                    "#argos boot_id: not-this-boot\n#argos writer: argos-engine pid 999999\n#argos ---\nload_tensors: ...\n")
    monkeypatch.setattr(runlogs, "boot_id", lambda: "this-boot")
    row = runlogs.list_logs()["model"][0]
    assert row["status"] == "not-closed" and "host rebooted or was reset" in row["status_text"]
    assert row["model"] == "big-model" and row["ended"] is None
    monkeypatch.setattr(runlogs, "boot_id", lambda: "not-this-boot")
    assert "Argos stopped or crashed" in runlogs.list_logs()["model"][0]["status_text"]


def test_RunLogs_marker_names_the_engine_models_and_goes_at_the_end(logdir):
    rl = runlogs.open_run("checklist", "cl-9", "qwen", engine_models=["qwen", "judge-model", ""])
    marker = logdir / ".active" / "cl-9.json"
    m = json.loads(marker.read_text())
    assert m == {"kind": "checklist", "run_id": "cl-9", "models": ["judge-model", "qwen"], "path": rl.path}
    # the engine appends whole lines while the marker is there
    with open(rl.path, "a", encoding="utf-8") as f:
        f.write("[qwen] slot launch_slot_: id 0 | task 0\n")
    rl.close("exit status 0", "done")
    assert not marker.exists()
    with open(rl.path, "a", encoding="utf-8") as f:  # an engine line a second late does not hide the end
        f.write("[qwen] late line\n")
    assert runlogs.parse(rl.path)["end"]["state"] == "done"
    runlogs.clear_markers()


def test_RunLogs_follow_copies_a_launch_log(logdir, tmp_path):
    src = tmp_path / "run-1.log"
    src.write_text("$ llama-server\n")
    rl = runlogs.open_run("bench", "quick-1", "m")
    rl.follow(str(src), "[launch] ")
    with open(src, "a") as f:
        f.write("main: server is listening\npartial")
    time.sleep(0.8)
    rl.close()
    t = _text(rl.path)
    assert "[launch] main: server is listening\n" in t and "[launch] partial\n" in t
    assert "$ llama-server" not in t, "only what the launch writes during the run"


def test_RunLogs_watch_fsync_lets_go_when_the_process_ends(tmp_path):
    p = tmp_path / "launch.log"
    p.write_text("x")

    class Proc:
        code = None

        def poll(self):
            return self.code
    proc = Proc()
    runlogs.watch_fsync(str(p), proc)
    assert runlogs.is_open(str(p))
    proc.code = 0
    runlogs.sync_now()
    assert not runlogs.is_open(str(p))


def test_RunLogs_checklist_runner(logdir, tmp_path):
    from src import checklists
    lib = checklists.Library(str(tmp_path / "cl"), str(tmp_path / "none"))
    cl = lib.add("basics.yaml", "name: Basics\nitems:\n  - id: math\n    prompt: What is 2+2?\n    checks: [{contains: '4'}]\n")

    def post(url, body, timeout):
        return {"choices": [{"message": {"content": "4"}, "finish_reason": "stop"}], "usage": {}}
    runner = checklists.Runner(lib, post=post)
    run = runner.start(cl, {"model": "qwen", "base_url": "http://x/v1", "label": "qwen", "command": "HIP_VISIBLE_DEVICES=2 llama-server -m q.gguf"}, {})
    for _ in range(100):
        if run.state != "running":
            break
        time.sleep(0.02)
    row = runlogs.list_logs()["checklist"][0]
    assert row["model"] == "qwen" and row["status"] == "ok" and row["gpus"] == "HIP_VISIBLE_DEVICES=2"
    t = _text(run.runlog.path)
    assert "[checklist] math: pass" in t and "#argos checklist: Basics" in t and "#argos state: done" in t
    # an auto-tune's checks keep no log of their own
    run2 = runner.start(cl, {"model": "qwen", "base_url": "http://x/v1"}, {}, keep_log=False)
    for _ in range(100):
        if run2.state != "running":
            break
        time.sleep(0.02)
    assert run2.runlog is None and len(runlogs.list_logs()["checklist"]) == 1


def test_RunLogs_llama_bench_run_writes_its_log(logdir):
    from src.bench import Benches
    b = Benches()
    argv = [sys.executable, "-c", "import json;print('loading');print(json.dumps({'avg_ts': 12.5, 'n_prompt': 512, 'n_gen': 0}))", "-m", "/m/t.gguf"]
    run = b.start(argv, {"HIP_VISIBLE_DEVICES": "0"}, {"profile_name": "t-fast"})
    for _ in range(200):
        if not run.running:
            break
        time.sleep(0.02)
    t = _text(run.runlog.path)
    assert "#argos model: t-fast" in t and "loading\n" in t and '"avg_ts": 12.5' in t
    assert runlogs.parse(run.runlog.path)["end"]["exit"] == "exit status 0"


def test_RunLogs_routes_list_read_tail_download(logdir, tmp_path):
    from src.app import create_app
    app = create_app({"DB": str(tmp_path / "t.db"), "RUNS_DIR": str(tmp_path / "runs"), "BACKGROUND": False})
    rl = runlogs.open_run("bench", "bench-r", "m")
    rl.write("x" * 5000 + "\nlast line\n")
    rl.close()
    c = app.test_client()
    d = c.get("/api/runlogs").get_json()
    assert d["ok"] and d["keep"] == 5 and d["logs"]["bench"][0]["name"] == os.path.basename(rl.path)
    name = os.path.basename(rl.path)
    whole = c.get(f"/api/runlogs/bench/{name}")
    assert whole.status_code == 200 and "last line" in whole.get_data(as_text=True)
    tail = c.get(f"/api/runlogs/bench/{name}?tail=200").get_data(as_text=True)
    assert tail.startswith("#argos engine-log v1") and "earlier bytes not shown" in tail and "last line" in tail
    dl = c.get(f"/api/runlogs/bench/{name}?download=1")
    assert "attachment" in dl.headers["Content-Disposition"] and dl.get_data() == open(rl.path, "rb").read()
    bad = c.get("/api/runlogs/bench/..%2f..%2fetc%2fpasswd")
    assert bad.status_code != 200 and b"root:" not in bad.get_data()
    assert runlogs.file_path("bench", "../../etc/passwd") is None and runlogs.file_path("bench", "../x.log") is None
    assert c.get("/api/runlogs/nope/" + name).status_code == 404
