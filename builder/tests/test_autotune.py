"""Benchmarks -> Auto-tune: the request, the scoring, the watcher, and whole tunes on the fake llama-server."""
import os
import stat
import sys
import time

import pytest

from src import autotune
from src.autotune import frames_from_text, normalize, repeats_itself, score, stream_chat, weights_for

from .conftest import FAKE_SERVER, fake_command
from .ggufs import kv_u32, llama_kvs, write_gguf


def test_Autotune_request_is_clamped_and_reads_the_words():
    r = normalize({"models": ["a"], "text": "fast coding help on long documents", "search_runs": 500, "final_runs": 0,
                   "gpus": "7", "cache_gib": "-3", "tests": {"search": {"speed": False}}})
    assert r["search_runs"] == 100 and r["final_runs"] == 1 and r["gpus"] == "any" and r["cache_gib"] is None
    assert r["frames"] == {"coding": 1, "long": 1}  # no bubbles picked: the sentence picks them
    assert r["tests"]["search"]["speed"] is True  # a run needs a test
    assert r["tests"]["final"] == r["tests"]["search"] and r["tests"]["final_same"]
    w = weights_for(r["frames"], r["text"])
    assert w["decode"] == 1.5 and w["ctx"] > 1  # "fast" and "long"
    assert weights_for({"coding": 2})["prefill"] == 1.3  # "more" counts double
    with pytest.raises(autotune.TuneError):
        normalize({"text": "x"})
    own = normalize({"models": ["a"], "tests": {"search": {"speed": True}, "final": {"same": False, "speed": False, "checklists": ["basics"]}}})
    assert own["tests"]["final"] == {"speed": False, "checklists": ["basics"]}
    assert frames_from_text("roleplay story") == {"creative": 1}


def test_Autotune_loops_are_spotted():
    assert repeats_itself("I will check the file again. " * 20)
    assert repeats_itself("the " * 80)
    assert repeats_itself("!" * 100)
    assert not repeats_itself("def is_prime(n):\n    if n < 2:\n        return False\n    return all(n % i for i in range(2, n))")


def test_Autotune_score_against_the_default_and_targets():
    ref = {"decode": 50, "prefill": 1000, "ttft_ms": 200, "ctx": 8192}
    same, _ = score(ref, ref, weights_for({}), {})
    assert same == pytest.approx(1.0)
    better, _ = score({**ref, "decode": 75}, ref, weights_for({}), {})
    assert better > same
    s, misses = score({**ref, "decode": 40, "ttft_ms": 900}, ref, weights_for({}),
                      {"target_decode": 60, "max_ttft_ms": 500})
    assert len(misses) == 2 and s < same
    # past the target, more speed counts only a little: a longer context can win instead
    req = {"target_decode": 50}
    fast, _ = score({**ref, "decode": 100}, ref, weights_for({"long": 2}), req)
    long, _ = score({**ref, "decode": 52, "ctx": 65536}, ref, weights_for({"long": 2}), req)
    assert long > fast


def _wait(client, tid, limit=120):
    t0 = time.time()
    while time.time() - t0 < limit:
        t = client.get(f"/api/autotune/{tid}").get_json()["tune"]
        if not t["running"]:
            return t
        time.sleep(0.3)
    raise AssertionError("the tune did not finish")


def test_Autotune_whole_tune_kills_bad_runs_and_saves_profiles(client, app, monkeypatch):
    monkeypatch.setenv("FAKE_LOOP_WHEN", "ubatch-size=2048")   # loops right off the start
    monkeypatch.setenv("FAKE_DIE_WHEN", "cache-type-k=q4_0")   # out of memory while loading
    r = client.post("/api/autotune", json={
        "base_command": fake_command("-c", "8192"), "text": "coding helper, fast", "frames": {"coding": 2},
        "search_runs": 8, "final_runs": 2, "use_assistant": False, "unload_engine": False,
        "load_s": 20, "ttft_limit_s": 10, "target_decode": 80}).get_json()
    assert r["ok"], r
    t = _wait(client, r["tune"]["tune_id"])
    assert t["state"] == "done", (t["error"], t["log"])
    runs = t["runs"]
    assert runs[0]["stage"] == "default" and runs[0]["status"] == "ok"
    failed = {x["label"]: x["reason"] for x in runs if x["status"] == "failed"}
    assert any("repeats" in why for why in failed.values()), failed
    assert any("out of memory" in why for why in failed.values()), failed
    looped = next(x for x in runs if "ubatch 2048" in x["label"])
    assert looped["status"] == "failed" and looped["log_tail"]
    search_ok = [x for x in runs if x["stage"] == "search" and x["status"] == "ok"]
    assert 1 <= len(search_ok) <= 8
    best = max(search_ok, key=lambda x: x["score"])
    assert best["config"]["ub"] == 1024  # the fake reads fastest at 1024 (2048 loops)
    finals = [x for x in runs if x["stage"] == "final"]
    assert len(finals) == 2 and all(x.get("perfect") for x in finals)
    assert len([x for x in finals[0]["tests"] if x["test"] == "first answer"]) == 3
    assert t["profiles"] and t["profiles"][0]["role"] == "best"
    names = {p["name"] for p in client.get("/api/profiles").get_json()["profiles"]}
    assert all(p["name"] in names for p in t["profiles"])
    assert "coding" in t["profiles"][0]["name"] and t["summary"]
    # every speed test went to Benchmarks like any other
    bench = client.get("/api/runs").get_json()["runs"]
    assert any("auto-tune" in (b.get("note") or "") for b in bench)
    listed = client.get("/api/autotune").get_json()
    assert listed["tunes"][0]["tune_id"] == t["tune_id"] and listed["current"] is None
    saved = client.post(f"/api/autotune/{t['tune_id']}/save", json={"run": best["n"], "name": "by hand"}).get_json()
    assert saved["ok"] and saved["profile"]["name"] == "by hand"
    # the live board in the tab: the last run as it ended
    live = t["live"]
    assert live["n"] == runs[-1]["n"] and live["status"] == "ok" and live["text"] and live["speeds"]
    # what it found goes to the assistant's memory: the tune, and each run that counted or was killed
    app.extensions["pb"].memory.sync(embed=False)
    hits = client.post("/api/assistant/memory/search", json={"q": "auto-tune killed out of memory", "k": 20}).get_json()["results"]
    by = {h["source"] for h in hits}
    assert "autotune" in by and "autotune-run" in by, hits
    tune_rec = next(h for h in hits if h["source"] == "autotune")
    assert "Best" in tune_rec["text"] and "Killed" in tune_rec["text"] and "Saved profiles" in tune_rec["text"]


def test_Autotune_hung_answer_is_killed(client, monkeypatch):
    monkeypatch.setenv("FAKE_HANG_WHEN", "flash-attn=on")
    r = client.post("/api/autotune", json={
        "base_command": fake_command(), "search_runs": 5, "final_runs": 1, "use_assistant": False,
        "unload_engine": False, "ttft_limit_s": 2, "load_s": 20}).get_json()
    t = _wait(client, r["tune"]["tune_id"])
    hung = [x for x in t["runs"] if x["status"] == "failed"]
    assert hung and all("no first token after 2 s" in x["reason"] for x in hung)
    assert all(x["config"].get("fa") == "on" for x in hung)
    # the default launch worked (no --flash-attn), so the tune did not stop on six failures: it ran out of configs
    # that work only because each one sets flash-attn on
    assert t["runs"][0]["status"] == "ok"


def test_Autotune_slow_default_is_measured_again(client, tmp_path, monkeypatch):
    # the first launch is 100 times slower (busy machine): every honest run after it looked "haywire"
    monkeypatch.setenv("FAKE_SLOW_FIRST", str(tmp_path / "launched-once"))
    r = client.post("/api/autotune", json={
        "base_command": fake_command(), "search_runs": 3, "final_runs": 1, "use_assistant": False,
        "unload_engine": False, "load_s": 20}).get_json()
    t = _wait(client, r["tune"]["tune_id"])
    assert t["state"] == "done", (t["error"], [(x["n"], x["stage"], x["label"], x["status"], x.get("reason"), x["metrics"].get("decode")) for x in t["runs"]])
    defaults = [x for x in t["runs"] if x["stage"] == "default"]
    assert len(defaults) == 2 and defaults[1]["metrics"]["decode"] > defaults[0]["metrics"]["decode"] * 25
    assert any("measuring the default again" in (n.get("text") if isinstance(n, dict) else str(n)) for n in t["log"])
    search_ok = [x for x in t["runs"] if x["stage"] == "search" and x["status"] == "ok"]
    assert search_ok and t["profiles"]


def test_Autotune_every_start_failing_says_so(client, monkeypatch):
    monkeypatch.setenv("FAKE_LOOP_WHEN", "port")  # every launch starts, every answer loops
    r = client.post("/api/autotune", json={
        "base_command": fake_command("-c", "8192"), "search_runs": 3, "final_runs": 1, "use_assistant": False,
        "unload_engine": False, "load_s": 20}).get_json()
    t = _wait(client, r["tune"]["tune_id"])
    assert t["state"] == "failed" and "every starting config failed its tests" in t["error"], t["error"]


def test_Autotune_stop_ends_the_launch(client, app):
    r = client.post("/api/autotune", json={"base_command": fake_command("--load-delay", "3"), "search_runs": 5,
                                           "use_assistant": False, "unload_engine": False, "load_s": 30}).get_json()
    tid = r["tune"]["tune_id"]
    time.sleep(0.8)
    assert client.post(f"/api/autotune/{tid}/stop").get_json()["ok"]
    t = _wait(client, tid, 30)
    assert t["state"] == "stopped"
    assert not any(x.running for x in app.extensions["runner"].list())


def test_Autotune_library_model_two_quants_with_assistant(client, app, tmp_path, monkeypatch):
    models = tmp_path / "models" / "Tiny"
    models.mkdir(parents=True)
    for q, size in (("Q4_K_M", 2 << 30), ("Q8_0", 4 << 30)):
        write_gguf(str(models / f"Tiny-7B-{q}.gguf"), llama_kvs(train_ctx=65536), size=size)
    wrapper = tmp_path / "llama-server"
    wrapper.write_text(f"#!/bin/sh\nexec {sys.executable} {FAKE_SERVER} --load-delay 0.05 \"$@\"\n")
    wrapper.chmod(wrapper.stat().st_mode | stat.S_IEXEC)
    assert client.put("/api/settings/prefab", json={"program": str(wrapper), "ctx": "8192", "ngl": "99"}).get_json()["ok"]
    opts = client.get("/api/autotune/options").get_json()
    fam = next(g for g in opts["models"] if g["family"].startswith("Tiny-7B"))
    assert [q["quant"] for q in fam["quants"]] == ["Q4_K_M", "Q8_0"]
    ids = [q["id"] for q in fam["quants"]]

    asked = []

    def fake_ask(system, user):
        asked.append(system[:20])
        if "plan" in system:
            return {"weights": {"decode": 3, "ctx": 0}, "order": ["ub", "model"], "notes": "speed first"}
        if "review" in system:
            return {"ideas": [{"change": {"ub": 1024, "ctk": "f16"}, "why": "try both"}, {"change": {"rm -rf": 1}}]}
        return {"names": {"Q4_K_M": "Tiny for code", "Q8_0": "Tiny for code", "best": "x" * 200}, "summary": "Use Tiny for code."}
    monkeypatch.setattr(app.extensions["pb"].assistant, "ask_json", lambda s, u, n=700: fake_ask(s, u))
    pv = client.post("/api/autotune/preview", json={"models": ids, "cache_gib": 2}).get_json()
    assert pv["ok"], pv
    assert pv["start"]["config"]["ctx"] <= 32768  # 2 GiB of KV cache at 128 KiB/token f16... q8_0 by default
    assert pv["dims"][0]["setting"] == "model"
    r = client.post("/api/autotune", json={"models": ids, "frames": {"coding": 1}, "search_runs": 6, "final_runs": 2,
                                           "unload_engine": False, "ttft_limit_s": 10, "load_s": 20, "cache_gib": 2}).get_json()
    t = _wait(client, r["tune"]["tune_id"])
    assert t["state"] == "done", (t["error"], t["log"])
    assert t["plan"]["from"] == "assistant" and t["weights"]["decode"] > 1.5
    assert any(x.get("by") == "assistant" for x in t["runs"])
    assert {x["config"]["model"] for x in t["runs"] if x["stage"] == "search"} == set(ids)
    # two quants are two models: one profile each, the quant in its name (added when the assistant left it out)
    assert sorted(p["quant"] for p in t["profiles"]) == ["Q4_K_M", "Q8_0"]
    assert {p["name"] for p in t["profiles"]} == {"Tiny for code Q4_K_M", "Tiny for code Q8_0"}
    assert all(len(p["name"]) <= 60 for p in t["profiles"])
    assert t["summary"] == "Use Tiny for code."
    kv = [x for x in t["runs"] if x["status"] == "skipped"]
    assert all("KV cache" in x["reason"] or "failed twice" in x["reason"] or "flash" in x["reason"] for x in kv)
    assert os.path.exists(os.path.join(str(tmp_path), "autotune", t["tune_id"] + ".json"))


def test_Autotune_advanced_tests_use_checklists(client):
    ids = [c["id"] for c in client.get("/api/autotune/options").get_json()["checklists"]]
    assert "builtin-basics" in ids
    r = client.post("/api/autotune", json={
        "base_command": fake_command(), "search_runs": 5, "final_runs": 1, "use_assistant": False, "unload_engine": False,
        "ttft_limit_s": 10, "load_s": 20,
        "tests": {"search": {"speed": False, "checklists": ["builtin-basics"]}, "final": {"same": False, "speed": True, "checklists": []}}}).get_json()
    t = _wait(client, r["tune"]["tune_id"])
    assert t["state"] == "done", (t["error"], t["log"])
    search = [x for x in t["runs"] if x["stage"] == "search" and x["status"] == "ok"]
    assert search and all("quality" in x["metrics"] and "decode" not in x["metrics"] for x in search)
    assert all(x["checklist_runs"] for x in search)
    final = [x for x in t["runs"] if x["stage"] == "final"]
    assert final and "decode" in final[0]["metrics"] and "quality" not in final[0]["metrics"]
    ck = client.get(f"/api/checklists/runs/{search[0]['checklist_runs'][0]}").get_json()
    assert ck["ok"]


def test_Autotune_assistant_can_propose_a_tune(app, tmp_path):
    (tmp_path / "models").mkdir(exist_ok=True)
    write_gguf(str(tmp_path / "models" / "Tiny-7B-Q4_K_M.gguf"), llama_kvs(), size=1 << 30)
    from src.library import forget_scans
    forget_scans()
    text, actions = app.extensions["pb"].assistant._actions(
        "I can tune it for you.\nACTION tune Tiny-7B-Q4_K_M a fast coding helper\nACTION tune made-up-model x")
    assert text == "I can tune it for you."
    assert actions == [{"verb": "tune", "model": "tiny-7b-q4_k_m", "value": "a fast coding helper"}]


def test_Autotune_more_things_to_try():
    from types import SimpleNamespace

    from src.command import parse_command
    r = normalize({"models": ["a"], "mtp": "both", "ngram": True, "moe": True,
                   "extras": ["HSA_ENABLE_SDMA=0", "--no-mmap", "rm -rf /", "BAD=$(x)", "--port 9", "--mlock"]})
    assert r["mtp"] == "both" and normalize({"models": ["a"], "mtp": True})["mtp"] == "on"
    assert [e["text"] for e in r["extras"]] == ["HSA_ENABLE_SDMA=0", "--no-mmap", "--mlock"]  # the rest is dropped
    base = parse_command("LLAMA_ENABLE_MTP_OPT=1 llama-server -m /m/a.gguf --spec-type draft-mtp --spec-draft-n-max 3 --port 1")
    moe = {"moe_layers": list(range(40))}
    model = {"path": "/m/a.gguf", "_moe": moe}
    cfg = {"draft": "ngram-simple", "cpu_moe": 50, "x0": True, "x1": False, "x2": True}
    s = autotune.apply(base, cfg, model, r["extras"]).to_string()
    assert "--spec-type ngram-simple" in s and "LLAMA_ENABLE_MTP_OPT" not in s and "--spec-draft-n-max 64" in s
    assert "HSA_ENABLE_SDMA=0" in s and "--mlock" in s and "--no-mmap" not in s
    from src.moe import layers_for
    n, _ = layers_for(moe, 50)
    assert f"--n-cpu-moe {n}" in s
    off = autotune.apply(base, {"draft": "off", "cpu_moe": 0}, model).to_string()
    assert "spec-type" not in off and "LLAMA_ENABLE_MTP_OPT" not in off and "cpu-moe" not in off
    assert "--cpu-moe" in autotune.apply(base, {"cpu_moe": 100}, model).to_string()
    two = autotune.apply(base, {"gpus": [0, 1], "split": "tensor"}, model).to_string()
    assert "--split-mode tensor" in two

    fake = SimpleNamespace(req=r | {"models": ["a"], "gpus": "2"}, models={"a": model}, extras=r["extras"],
                           keys=autotune.keys_for(r["extras"]), cards=lambda: [],
                           has_mtp=lambda mid: True, ctx_options=lambda mid, cfg: [8192],
                           t=SimpleNamespace(weights={}, plan={}))
    dims = dict(autotune.Session.dims(fake, {"model": "a", "gpus": [0, 1]}))
    assert dims["split"] == ["layer", "row", "tensor"] and dims["cpu_moe"] == [0, 25, 50, 75, 100]
    assert dims["draft"] == [2, 3, 4, "off", "ngram-simple", "ngram-mod"]
    assert dims["x0"] == [False, True] and "x2" in dims


def _moe_model(path, experts):
    kvs = llama_kvs(train_ctx=65536)
    write_gguf(str(path), kvs[:-1] + [kv_u32("llama.expert_count", experts)] + kvs[-1:], size=1 << 30)
    return str(path)


def test_Autotune_wide_moe_tries_larger_ubatches_on_a_long_prompt(client, tmp_path, monkeypatch):
    monkeypatch.setenv("FAKE_DIE_WHEN", "ubatch-size=4096")  # the larger compute buffer does not fit
    path = _moe_model(tmp_path / "Wide-35B-A3B-Q8_0.gguf", 256)
    req = {"base_command": fake_command("-m", path, "-c", "16384"), "search_runs": 5, "final_runs": 1,
           "use_assistant": False, "unload_engine": False, "load_s": 20}
    dims = {d["setting"]: d["values"] for d in client.post("/api/autotune/preview", json=req).get_json()["dims"]}
    assert dims["ub"] == [512, 1024, 2048, 4096] and list(dims).index("ub") < list(dims).index("ctk")
    t = _wait(client, client.post("/api/autotune", json=req).get_json()["tune"]["tune_id"])
    assert t["state"] == "done", (t["error"], t["log"])
    big = next(x for x in t["runs"] if x["config"]["ub"] == 4096)
    assert big["status"] == "failed" and "out of memory" in big["reason"]
    assert big["config"]["b"] == 4096 and "--batch-size 4096" in big["command"]
    best = next(x for x in t["runs"] if x["stage"] == "final")
    assert best["config"]["ub"] == 2048 and "--ubatch-size 2048" in t["profiles"][0]["command"]
    # every run, the default too, reads a prompt longer than the largest micro-batch
    for r in (x for x in t["runs"] if x["status"] == "ok"):
        assert next(x for x in r["tests"] if x["test"].startswith("speed"))["input_tokens"] > 4096, r["label"]


def test_Autotune_few_experts_keep_the_usual_ubatches(client, tmp_path):
    path = _moe_model(tmp_path / "Mix-8x7B-Q8_0.gguf", 8)
    pv = client.post("/api/autotune/preview", json={"base_command": fake_command("-m", path, "-c", "16384")}).get_json()
    assert {d["setting"]: d["values"] for d in pv["dims"]}["ub"] == [256, 512, 1024, 2048]
