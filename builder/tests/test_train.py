"""Models -> Train: settings, the Training allowed switch, the trainer service (docker/train/trainer/server.py, run
here with a fake training step), Overseer's data, freeing the card, and the note on the new LoRA."""
import importlib.util
import json
import os
import threading
import time
from http.server import ThreadingHTTPServer

import pytest

from src import training as T
from src.routes import train as train_routes

from .ggufs import kv_str, write_gguf

SERVER = os.path.join(os.path.dirname(__file__), "..", "..", "docker", "train", "trainer", "server.py")
ROWS = "\n".join(json.dumps({"messages": [{"role": "user", "content": f"q{i}"},
                                          {"role": "assistant", "content": "a", "weight": 1}]}) for i in range(5))


def _server_module(models, work, key):
    spec = importlib.util.spec_from_file_location(f"argos_train_server_{id(models)}", SERVER)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    mod.MODELS, mod.WORK, mod.KEY = str(models), str(work), key
    return mod


@pytest.fixture
def trainer(tmp_path):
    """The real argos-train service with its download and training swapped for fakes."""
    models = tmp_path / "models"
    mod = _server_module(models, tmp_path / "work", "k1")
    gate = threading.Event()
    seen = {}

    def download(repo, folder, job):
        os.makedirs(folder, exist_ok=True)
        open(os.path.join(folder, "config.json"), "w").write("{}")
        open(os.path.join(folder, "model.safetensors"), "w").write("x")

    def run_train(job, folder):
        seen["card"], seen["settings"] = job.spec["card"], job.spec["settings"]
        seen["data"] = open(os.path.join(job.work, "sft.jsonl")).read()
        mod.read_line(job, json.dumps({"event": "data", "conversations": 5, "learned_tokens": 10}))
        mod.read_line(job, json.dumps({"event": "stage", "stage": "train", "message": "2 steps", "steps": 2}))
        for i in (1, 2):
            mod.read_line(job, json.dumps({"event": "step", "step": i, "steps": 2, "loss": 1.0 / i, "temp": 60}))
            if not gate.wait(5) or os.path.exists(job.stop_file):
                mod.read_line(job, json.dumps({"event": "stopped", "message": "stopped; nothing was saved"}))
                return 3
        out = mod.out_path(job.spec["name"])
        os.makedirs(os.path.dirname(out), exist_ok=True)
        write_gguf(out, [kv_str("general.architecture", "gemma4"), kv_str("general.type", "adapter"),
                         kv_str("adapter.type", "lora")])
        mod.read_line(job, json.dumps({"event": "done", "out": out, "bytes": 1, "val_loss": 0.4, "seconds": 1}))
        return 0

    srv = ThreadingHTTPServer(("127.0.0.1", 0), mod.make_handler(mod.Trainer(run_train=run_train, download=download)))
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    yield {"url": f"http://127.0.0.1:{srv.server_port}", "gate": gate, "seen": seen, "mod": mod}
    gate.set()
    srv.shutdown()
    srv.server_close()


@pytest.fixture
def env(monkeypatch):
    e = {"ARGOS_TRAIN_KEY": "k1"}
    monkeypatch.setattr(train_routes, "ENV", e)
    return e


def _wait(client, jid, states=("done", "failed", "stopped")):
    for _ in range(100):
        j = client.get(f"/api/train/jobs/{jid}").get_json()["job"]
        if j["state"] in states:
            return j
        time.sleep(0.05)
    raise AssertionError(f"job never got to {states}: {j}")


def test_Train_settings_start_off_on_gemma4_and_take_only_env_names():
    s = T.clean_settings({})
    assert s["enabled"] is False, "Training allowed starts off: hours at full load need the cooling first"
    assert s["base_repo"] == "google/gemma-4-12B-it" and s["card"] == "0" and s["dtype"] == "fp16"
    with pytest.raises(T.TrainError, match="NAME of an environment variable"):
        T.clean_settings({"key_env": "sk-secret-value"})
    for bad in ("../etc/passwd", "google/../x", "nope", "a/b c"):
        with pytest.raises(T.TrainError):
            T.clean_settings({"base_repo": bad})
    with pytest.raises(T.TrainError, match="card"):
        T.clean_settings({"card": "0;rm"})
    with pytest.raises(T.TrainError, match="between"):
        T.clean_settings({"max_temp": 300})
    s = T.clean_settings({"base_repo": "google/gemma-4-E4B-it", "card": 1, "enabled": "yes"})
    assert s["base_repo"] == "google/gemma-4-E4B-it" and s["card"] == "1" and s["enabled"] is True


def test_Train_start_refused_while_training_is_switched_off(client, env):
    r = client.post("/api/train/start", json={"name": "x", "source": "upload", "data": ROWS})
    assert r.status_code == 409 and "Training allowed" in r.get_json()["error"]


def test_Train_runs_a_job_and_the_new_lora_gets_a_note(client, env, trainer, app):
    s = client.put("/api/train/settings", json={"enabled": True, "trainer_url": trainer["url"], "card": "1",
                                                "free_card": False, "rank": 8}).get_json()["settings"]
    assert s["rank"] == 8
    st = client.get("/api/train").get_json()
    assert st["trainer"]["up"] and not st["trainer"]["busy"] and st["key_set"]
    pv = client.post("/api/train/preview", json={"source": "upload", "data": ROWS + "\nnot json"}).get_json()
    assert pv["conversations"] == 5 and pv["bad_lines"] == 1
    r = client.post("/api/train/start", json={"name": "house-faith", "source": "upload", "data": ROWS,
                                              "filename": "faith.jsonl"}).get_json()
    assert r["ok"], r
    jid = r["job"]["id"]
    # one at a time: a second start is refused while the first runs
    again = client.post("/api/train/start", json={"name": "other", "source": "upload", "data": ROWS})
    assert again.status_code == 409
    trainer["gate"].set()
    job = _wait(client, jid)
    assert job["state"] == "done", job
    assert trainer["seen"]["card"] == "1" and trainer["seen"]["settings"]["rank"] == 8
    assert trainer["seen"]["data"].strip() == ROWS.strip()
    assert [p["step"] for p in job["steps"]] == [1, 2]
    loras = client.get("/api/loras").get_json()["loras"]
    mine = next(l for l in loras if l["rel"].endswith("house-faith.gguf"))
    assert mine["rel"] == "loras/house/house-faith.gguf"
    assert "google/gemma-4-12B-it" in mine["note"] and "uploaded file faith.jsonl" in mine["note"]
    rec = client.get("/api/train").get_json()["jobs"][0]
    assert rec["id"] == jid and rec["state"] == "done" and rec["noted"]
    # the name is taken now
    again = client.post("/api/train/start", json={"name": "house-faith", "source": "upload", "data": ROWS})
    assert again.status_code == 409 and "already there" in again.get_json()["error"]


def test_Train_stop_saves_nothing(client, env, trainer):
    client.put("/api/train/settings", json={"enabled": True, "trainer_url": trainer["url"], "free_card": False})
    jid = client.post("/api/train/start", json={"name": "halt", "source": "upload", "data": ROWS}).get_json()["job"]["id"]
    for _ in range(100):
        if client.get(f"/api/train/jobs/{jid}").get_json()["job"]["steps"]:
            break
        time.sleep(0.05)
    assert client.post(f"/api/train/jobs/{jid}/stop").get_json()["stopping"]
    trainer["gate"].set()
    job = _wait(client, jid)
    assert job["state"] == "stopped"
    assert not os.path.exists(trainer["mod"].out_path("halt"))


def test_Train_needs_the_trainer_key(client, env, trainer):
    env.pop("ARGOS_TRAIN_KEY")
    client.put("/api/train/settings", json={"enabled": True, "trainer_url": trainer["url"]})
    r = client.post("/api/train/start", json={"name": "x", "source": "upload", "data": ROWS})
    assert r.status_code == 400 and "ARGOS_TRAIN_KEY" in r.get_json()["error"]
    # and the trainer refuses a caller without it
    with pytest.raises(T.TrainError, match="401"):
        T.Trainer({"trainer_url": trainer["url"], "key_env": "NONE"}, env={}).jobs()


def test_Train_service_checks_every_job_field(trainer):
    mod = trainer["mod"]
    good = {"name": "ok-1", "base_repo": "google/gemma-4-E4B-it", "card": "0", "data": ROWS}
    assert mod.clean_job(good)["settings"] == {"dtype": "fp16"}
    for bad in ({"name": "../../etc/x"}, {"name": ""}, {"base_repo": "../x/y"}, {"base_repo": "x"},
                {"card": "0 1"}, {"data": ""}, {"settings": {"rank": 100000}}, {"settings": {"dtype": "int4"}},
                {"settings": {"lr": "fast"}}):
        with pytest.raises(mod.BadJob):
            mod.clean_job({**good, **bad})
    assert mod.out_path("ok-1").endswith(os.path.join("loras", "house", "ok-1.gguf"))


def test_Train_service_reports_running_out_of_memory_plainly(trainer):
    mod = trainer["mod"]
    job = mod.Job({"name": "n", "base_repo": "a/b", "card": "0", "settings": {}})
    mod.read_line(job, "torch.OutOfMemoryError: HIP out of memory. Tried to allocate 2.00 GiB")
    assert "ran out of memory" in job.message and "smaller base model" in job.message
    mod.read_line(job, json.dumps({"event": "paused", "temp": 91, "message": "card at 91 °C"}))
    assert job.info["paused"] and "91" in job.message


def test_Train_frees_only_the_models_on_that_card():
    gone = []
    pool = lambda url: {"enabled": True, "cards": [  # noqa: E731
        {"id": "0", "models": ["chat", "embed"]}, {"id": "1", "models": ["coder"]},
        {"id": "0", "node": "codebox", "models": ["far"]}]}
    assert T.free_card("http://engine", "0", pool, lambda u, m: gone.append(m)) == ["chat", "embed"]
    assert gone == ["chat", "embed"], "card 1 and the node's card 0 are left alone"
    assert T.free_card("http://engine", "0", lambda u: {"enabled": False}, lambda u, m: gone.append(m)) == []
    assert T.free_card("", "0", pool, lambda u, m: gone.append(m)) == []


def test_Train_gets_overseers_set_with_a_read_token():
    calls = []

    def http(method, url, payload=None, token="", timeout=0, raw=False):
        calls.append((method, url, token, raw))
        return ROWS.encode()

    s = T.clean_settings({"overseer_url": "http://overseer:8099/", "overseer_source": "faith"})
    with pytest.raises(T.TrainError, match="OVERSEER_TOKEN"):
        T.overseer_data(s, env={}, http=http)
    assert T.overseer_data(s, env={"OVERSEER_TOKEN": "ovs_r"}, http=http) == ROWS
    method, url, token, raw = calls[-1]
    assert method == "GET" and token == "ovs_r" and raw
    assert url == "http://overseer:8099/api/dataset?split=sft&format=jsonl&source=faith"
    with pytest.raises(T.TrainError, match="address isn't set"):
        T.overseer_data(T.clean_settings({}), env={"OVERSEER_TOKEN": "x"}, http=http)


def _trainer_module():
    path = os.path.join(os.path.dirname(SERVER), "train.py")
    spec = importlib.util.spec_from_file_location("argos_train_py", path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def test_Train_shows_the_tools_in_the_prompt_and_trains_liquid_layers():
    tr = _trainer_module()

    class Tok:
        seen = []

        def apply_chat_template(self, msgs, tokenize=False, enable_thinking=False, tools=None):
            self.seen.append(tools)
            names = ",".join(t["function"]["name"] for t in tools or [])
            return f"[tools:{names}]" + "".join(f"<{m['role']}>{m.get('content', '')}" for m in msgs)

        def __call__(self, text, add_special_tokens=False):
            return {"input_ids": [ord(c) for c in text]}

    tools = [{"type": "function", "function": {"name": "home_control", "parameters": {}}}]
    row = {"messages": [{"role": "user", "content": "lights on"}, {"role": "assistant", "content": "On."}], "tools": tools}
    ids, labels = tr.encode(Tok(), row)
    assert "".join(map(chr, ids)).startswith("[tools:home_control]"), "the tool list is in the prompt the model learns from"
    assert Tok.seen and all(t == tools for t in Tok.seen)
    assert "".join(chr(i) for i, l in zip(ids, labels) if l != -100) == "<assistant>On."

    import re
    rx = re.compile(tr.TEXT_MODULES)
    for name in ("model.layers.3.self_attn.out_proj", "model.layers.0.conv.in_proj", "model.layers.5.feed_forward.w2",
                 "model.language_model.layers.1.self_attn.q_proj"):
        assert rx.match(name), name
    assert not any(k in "model.vision_tower.layers.0.self_attn.out_proj" for k in []) and any(
        k in "model.vision_tower.layers.0.self_attn.out_proj" for k in tr.NOT_TEXT), "vision stays untouched"


def test_Train_sends_a_run_to_the_chosen_node_and_follows_it_there(client, env, trainer):
    env["SECOND_KEY"] = "k1"
    s = client.put("/api/train/settings", json={"enabled": True, "free_card": False,
                                                "trainer_url": "http://127.0.0.1:1",
                                                "nodes": f"second {trainer['url']} SECOND_KEY"}).get_json()["settings"]
    assert s["node"] == "argos"
    nodes = client.get("/api/train").get_json()["nodes"]
    assert [(n["name"], n["up"]) for n in nodes] == [("argos", False), ("second", True)]
    r = client.post("/api/train/start", json={"name": "there", "source": "upload", "data": ROWS,
                                              "node": "second"}).get_json()
    assert r["ok"], r
    trainer["gate"].set()
    assert _wait(client, r["job"]["id"])["state"] == "done"
    assert client.get("/api/train").get_json()["jobs"][0]["node"] == "second"
    bad = client.post("/api/train/start", json={"name": "x", "source": "upload", "data": ROWS, "node": "nope"})
    assert bad.status_code == 400 and "no training node" in bad.get_json()["error"]


def test_Train_node_lines_are_checked():
    for bad in ("argos http://a:1 KEY", "two http://a:1", "two ftp://a KEY", "two http://a:1 sk-secret",
                "two http://a:1 KEY elsewhere", "a http://a:1 K\na http://b:1 K"):
        with pytest.raises(T.TrainError):
            T.clean_settings({"nodes": bad})
    assert T.parse_nodes("pc http://x:1/ KEY remote") == [
        {"name": "pc", "url": "http://x:1", "key_env": "KEY", "remote": True}]


def test_Train_service_passes_its_engine_to_the_training_script(trainer, monkeypatch):
    mod = trainer["mod"]
    mod.ENGINE = "unsloth"
    seen = {}

    class Proc:
        stdout = iter(())

        def wait(self):
            return 0

    monkeypatch.setattr(mod.subprocess, "Popen", lambda argv, **kw: seen.update(argv=argv) or Proc())
    job = mod.Job({"name": "n", "base_repo": "a/b", "card": "0", "settings": {}})
    os.makedirs(job.work, exist_ok=True)
    mod.Trainer()._run_train(job, "folder")
    assert seen["argv"][seen["argv"].index("--engine") + 1] == "unsloth"
    assert T.Trainer({"trainer_url": trainer["url"], "key_env": "X"}, env={}).health()["engine"] == "unsloth"


def test_Train_removing_the_picked_node_goes_back_to_the_built_in_one(client, env, trainer):
    env["SECOND_KEY"] = "k1"
    client.put("/api/train/settings", json={"enabled": True, "free_card": False, "trainer_url": trainer["url"],
                                            "nodes": f"second {trainer['url']} SECOND_KEY", "node": "second"})
    s = client.put("/api/train/settings", json={"nodes": ""}).get_json()["settings"]
    assert s["node"] == "argos"
    r = client.post("/api/train/start", json={"name": "after", "source": "upload", "data": ROWS}).get_json()
    assert r["ok"], r
    trainer["gate"].set()
    assert _wait(client, r["job"]["id"])["state"] == "done"
    # settings saved before this fix can still name a node that is gone
    assert T.clean_settings({}, {"node": "second"})["node"] == "argos"
