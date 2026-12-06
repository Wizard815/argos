"""Fixes from testing the assistant against real models (2026-12-06): what each answer got wrong, kept fixed."""
import json
import time

from src import assistant_tools as t
from src.assistant import NEEDS_BIG, SYSTEM_PROMPT, SYSTEM_PROMPT_BIG, _known_spelling


def test_how_are_my_gpus_doing_shows_the_gpus(client, app, monkeypatch):
    st = app.extensions["pb"].store
    st.add_gpu_samples([{"ts": time.time(), "gpu": 0, "name": "MI50", "util": 40, "mem_used_mb": 20480, "mem_total_mb": 32768,
                         "temp_c": 71, "power_w": 150, "source": "rocm"}])
    monkeypatch.setattr(t, "loaded_now", lambda ctx, q: ["LOADED NOW (1 model(s)):", "- coder (ready, on GPU 0): 17.00 GiB"])
    ctx = app.extensions["pb"].assistant._tool_ctx()
    answer = t.direct_answer(ctx, "how are my GPUs doing right now?")
    assert "GPU0 MI50" in answer and "71 °C" in answer and "coder" in answer, "the cards first, then what is on them"
    assert "GPU0" not in t.direct_answer(ctx, "what is running right now"), "a question about models stays about models"


def test_the_bigger_model_is_never_told_to_hand_over(client, app):
    a = app.extensions["pb"].assistant
    assert "ESCALATE on its own line" in SYSTEM_PROMPT and "Never reply ESCALATE" in SYSTEM_PROMPT_BIG
    a._escalated = False
    assert a._prompt("LIVE DATA")[0]["content"].startswith(SYSTEM_PROMPT)
    a._escalated = True
    assert a._prompt("LIVE DATA")[0]["content"].startswith(SYSTEM_PROMPT_BIG)
    a._escalated = False


def test_a_one_off_question_goes_to_the_bigger_model(client, app, monkeypatch):
    a = app.extensions["pb"].assistant
    client.put("/api/settings/assistant", json={"mode": "engine", "model": "small", "escalate_model": "big"})
    client.put("/api/settings/integrations", json={"engine_url": "http://engine"})
    monkeypatch.setattr(a, "bigger_model", lambda: ("big", "the escalation model"))
    sent = {}
    monkeypatch.setattr(a, "_complete", lambda base, model, msgs, n: sent.update(model=model, system=msgs[0]["content"]) or "Lower the temperature.\nESCALATE")
    monkeypatch.setattr(a, "digest", lambda q, **_: "LIVE DATA")
    assert a.ask("why did this checklist fail?", "item: math FAILED", "A checklist run") == "Lower the temperature."
    assert sent["model"] == "big" and sent["system"].startswith(SYSTEM_PROMPT_BIG)
    monkeypatch.setattr(a, "bigger_model", lambda: ("", "none set"))
    a.ask("why?", "", "")
    assert sent["model"] == "small", "no bigger model: the chat model answers"


def test_flags_a_model_misspells_are_fixed_before_they_become_buttons(client, app):
    assert _known_spelling("--ngl") == "-ngl" and _known_spelling("-ctx-size") == "--ctx-size"
    assert _known_spelling("--flash-attn") == "--flash-attn" and _known_spelling("--made-up") == "--made-up"
    _, actions = app.extensions["pb"].assistant._actions("Try this.\nACTION set --ngl 64")
    assert actions == [{"verb": "set", "flag": "-ngl", "value": "64", "kind": "flag", "model": ""}]


def test_builder_questions_get_the_vram_estimate_and_go_to_the_bigger_model(client, app, monkeypatch):
    from src import schedule_rows
    a = app.extensions["pb"].assistant
    a.store.add_gpu_samples([{"ts": time.time(), "gpu": g, "name": "MI50", "util": 0, "mem_used_mb": 17000, "mem_total_mb": 32768,
                              "temp_c": 50, "power_w": 50, "source": "rocm"} for g in (0, 1)])
    monkeypatch.setattr(schedule_rows, "estimate_command", lambda cmd, **_: {
        "ok": True, "gib": 30.3, "weights_gib": 16.5, "kv_gib": 11.2, "overhead_gib": 2.6, "ctx": 196608, "cache_k": "q4_0", "cache_v": "q4_0"})
    line = a._builder_fit_lines("llama-server -m x.gguf -c 196608")[0]
    assert "30.3 GiB in all" in line and "GiB free now" in line and "more than is free now" in line, line
    monkeypatch.setattr(schedule_rows, "estimate_command", lambda cmd, **_: {"ok": True, "gib": 70.0, "ctx": 1})
    assert "does NOT fit" in a._builder_fit_lines("llama-server -m x.gguf")[0]
    for q in ("Will this fit on my GPUs?", "make it fit", "use less VRAM but keep 128k"):
        assert NEEDS_BIG.search(q), q


def test_a_model_named_by_its_words_gets_its_benchmark_count(client, app):
    a = app.extensions["pb"].assistant
    for i, tps in enumerate((50.0, 58.0, 41.0)):
        a.store.add_run({"run_id": f"r{i}", "created_at": time.time() - i * 86400, "base_model": "gemma-4-26b-a4b",
                         "model_id": "gemma-4-26b-a4b-q4", "launch_command": "llama-server -m g.gguf", "tokens_per_second": tps})
    lines = a._model_focus("how many benchmarks have I run on gemma 4 and what was the best?", time.time())
    assert any("gemma-4-26b-a4b: 3 speed benchmarks, best 58.0 t/s" in l for l in lines), lines


def test_the_memory_can_be_read_page_by_page(client, app):
    st = app.extensions["pb"].store
    for i in range(5):
        st._x("INSERT INTO memory_records (source, key, ts, text, hash) VALUES (?,?,?,?,?)",
              ("event" if i % 2 else "note", str(i), 100.0 + i, f"record {i} crash" if i == 3 else f"record {i}", f"h{i}"))
    st._x("INSERT INTO memory_vectors (record_id, model, dims, vector, indexed_at) "
          "SELECT id, 'emb', 2, ?, 1 FROM memory_records WHERE key='4'", (b"\x00" * 8,))
    r = client.get("/api/assistant/memory/records?limit=2").get_json()
    assert [x["key"] for x in r["records"]] == ["4", "3"] and r["total"] == 5 and r["records"][0]["embedded_by"] == ["emb"]
    r2 = client.get(f"/api/assistant/memory/records?limit=2&before={r['next_before']}").get_json()
    assert [x["key"] for x in r2["records"]] == ["2", "1"]
    only = client.get("/api/assistant/memory/records?source=event&q=CRASH").get_json()
    assert [x["key"] for x in only["records"]] == ["3"] and only["total"] == 1 and only["next_before"] is None


def test_builder_checks_find_what_breaks_a_bad_profile():
    """The demo's broken profile: every reason it fails or runs slow is found in code, each with its fix."""
    from src.assistant import builder_checks
    lines = builder_checks("llama-server -m x.gguf --gpu-layer 99 -c 512 -np 4 -t 1 -b 32 -ub 8 --flash-attn off "
                           "--cache-type-k q4_0 --cache-type-v q4_0 --api-key k", cpus=4)
    text = "\n".join(lines)
    assert "ACTION unset --gpu-layer and ACTION set -ngl 99" in text
    assert "needs flash attention" in text and "ACTION set --flash-attn on" in text
    assert "each of the 4 slots gets 128 tokens" in text and "-c 512 is very small" in text
    assert "ACTION unset -t" in text and "ACTION unset -b" in text and "ACTION unset -ub" in text
    assert "--api-key" not in text, "a real flag Argos has no notes on is not called a misspelling"
    assert builder_checks("llama-server -m x.gguf -ngl 99 -c 8192 --flash-attn on --cache-type-v q8_0", cpus=4) == []


def test_flag_fixes_without_dashes_and_restated_flags(client, app):
    a = app.extensions["pb"].assistant
    a._builder = {"command": "llama-server -m x.gguf --gpu-layer 99 -c 512 --host 127.0.0.1"}
    _, actions = a._actions("ACTION unset gpu-layer\nACTION set ctx-size 4096\nACTION set --host 127.0.0.1")
    assert [(x["verb"], x["flag"], x["value"]) for x in actions] == [("unset", "--gpu-layer", ""), ("set", "--ctx-size", "4096")], \
        "dashes added; a flag restated with the value it has is no button"
    a._builder = None


def test_a_profile_that_will_not_start_goes_to_the_bigger_model():
    for q in ("This profile does not start. llama-server says: error: invalid argument: --gpu-layer",
              "It starts now, but the request (1110 tokens) exceeds the available context size", "make it faster"):
        assert NEEDS_BIG.search(q), q


def test_actions_written_on_one_line_are_each_a_button(client, app):
    a = app.extensions["pb"].assistant
    text, actions = a._actions("Raise the context. ACTION set -c 2048 ACTION set -np 1")
    assert text == "Raise the context." and [(x["flag"], x["value"]) for x in actions] == [("-c", "2048"), ("-np", "1")]
