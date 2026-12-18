from src.usage import summarize


def test_usage_totals_models_apps_and_timeline():
    t0 = 1000.0
    rows = [{"ts": t0 + i, "model": "embed", "client": "overseer / curl", "input_tokens": 10, "output_tokens": 0,
             "duration_ms": 200, "status": 200, "error": ""} for i in range(10)]
    rows += [{"ts": t0 + 50, "model": "chat", "client": "Omi", "input_tokens": 100, "output_tokens": 50,
              "tokens_per_second": 40, "duration_ms": 3000, "status": 200, "error": ""},
             {"ts": t0 + 60, "model": "chat", "client": "", "src": "ip:192.168.20.9", "status": 500, "error": "boom",
              "duration_ms": 100}]
    rows += [{"ts": t0 - 5, "model": "old"}]  # before the range
    s = summarize(rows, t0, t0 + 100, buckets=10)
    assert s["total"] == {"requests": 12, "errors": 1, "input_tokens": 200, "output_tokens": 50, "models": 2, "apps": 3, "busiest": "embed"}
    chat = next(m for m in s["models"] if m["model"] == "chat")
    assert chat["requests"] == 2 and chat["errors"] == 1 and chat["tps_avg"] == 40.0 and chat["seconds_p95"] == 3.0
    assert [a["app"] for a in s["apps"]] == ["overseer", "Omi", "192.168.20.9"]
    tl = {x["model"]: x["counts"] for x in s["timeline"]["series"]}
    assert sum(tl["embed"]) == 10 and tl["embed"][0] == 10 and tl["chat"][5] == 1 and tl["chat"][6] == 1
