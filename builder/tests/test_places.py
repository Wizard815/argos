"""What cards and CPUs are called on screen (places.py)."""
from src import places

LOCAL = [{"gpu": 0, "name": "AMD Radeon Graphics card0 (gfx906)", "mem_total_mb": 32752},
         {"gpu": 1, "name": "AMD Radeon Graphics card1 (gfx906)", "mem_total_mb": 32752},
         {"gpu": 2, "name": "Tesla P4", "mem_total_mb": 8192}]
REMOTE = [{"machine": "codebox", "gpu": "0", "name": "Radeon Pro VII", "mem_total_mb": 16368},
          {"machine": "codebox-t400", "gpu": "0", "name": "NVIDIA T400 4GB", "mem_total_mb": 4096},
          {"machine": "raidlab-p4", "gpu": "0", "name": "Tesla P4", "mem_total_mb": 8192}]
PCS = {"codebox": "codebox", "codebox-t400": "codebox", "raidlab-p4": "RaidLab"}


def test_cards_by_machine_and_hardware():
    out = places.cards(LOCAL, REMOTE, {}, PCS, "RaidLab")["cards"]
    assert out == {"0": "RaidLab · MI50 1", "1": "RaidLab · MI50 2", "2": "RaidLab · P4", "raidlab-p4:0": "RaidLab · P4",
                   "codebox:0": "codebox · Radeon Pro VII", "codebox-t400:0": "codebox · T400"}


def test_your_own_name_wins_and_the_other_keeps_its_number():
    out = places.cards(LOCAL, REMOTE, {"0": "Cool MI50", "raidlab-p4:0": "Little one"}, PCS, "RaidLab")["cards"]
    assert out["0"] == "RaidLab · Cool MI50" and out["1"] == "RaidLab · MI50 2"
    assert out["2"] == out["raidlab-p4:0"] == "RaidLab · Little one"


def test_cpu_socket_only_when_pinned():
    two = [set(range(0, 22)) | set(range(44, 66)), set(range(22, 44)) | set(range(66, 88))]
    name = lambda cmd, pc="RaidLab": places.cpu_name(pc, "RaidLab", cmd, two)  # noqa: E731
    assert name("llama-server -m x.gguf --threads 16 --cpu-range 22-37") == "RaidLab · CPU 2"
    assert name("numactl --cpunodebind=0 llama-server -m x.gguf") == "RaidLab · CPU 1"
    assert name("llama-server -m x.gguf --threads 16") == "RaidLab · CPU"
    assert name("llama-server -m x.gguf --cpu-range 10-30") == "RaidLab · CPU"
    assert name("llama-server -m x.gguf --cpu-range 22-37", "codebox") == "codebox · CPU"


def test_engine_messages():
    names = {"0": "RaidLab · MI50 1", "codebox-t400:0": "codebox · T400"}
    assert places.rewrite("a loaded on GPU codebox-t400:0", names) == "a loaded on codebox · T400"
    assert places.rewrite("b loaded on GPU 0,1", names) == "b loaded on RaidLab · MI50 1 + GPU 1"


def test_blocked_models_from_an_engine(monkeypatch):
    from src.integrations import engine_api
    monkeypatch.setattr(engine_api, "_get", lambda url, timeout: {"ok": True, "blocked": ["big"]})
    assert engine_api.blocked_models("http://e") == ["big"]
    monkeypatch.setattr(engine_api, "_get", lambda url, timeout: (_ for _ in ()).throw(OSError("404")))
    assert engine_api.blocked_models("http://e") == []


def test_process_cards_are_named_whatever_numbering_the_tool_uses():
    names = {"this": "RaidLab", "cards": {"0": "RaidLab · MI50 1", "1": "RaidLab · MI50 2", "2": "RaidLab · P4"}}
    local = [{"gpu": 0, "name": "AMD Radeon Graphics card0 (gfx906)"}, {"gpu": 2, "name": "Tesla P4"}]
    assert places.process_where("nvidia 0", names, local) == "RaidLab · P4"
    assert places.process_where("0,1", names, local) == "RaidLab · MI50 1 + RaidLab · MI50 2"
    assert places.process_where("30964", names, local) == "RaidLab · AMD card, which one unknown"
    assert places.process_where("?", names, local) == ""
