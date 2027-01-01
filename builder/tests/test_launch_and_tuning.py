"""Launch sizes, card numbers, power caps, conversions and the auto-tune's own bookkeeping."""
import json
import threading

import pytest

import src.library as lib
from src import autotune, gpu_pick, gpu_power
from src import convert_service as svc
from src.command import parse_command
from src.convert import source_dir
from src.gguf import read_arch
from src.schedule_rows import command_arch

from .ggufs import kv_u32, kv_str, write_gguf
from .test_convert import model_folder, tools, wait, worker
from .test_gpu_power import FakeStore, _cap, fake_card

MI50, P4 = "AMD Instinct MI50", "Tesla P4"


@pytest.fixture()
def mixed_cards():
    gpu_pick.note_cards([{"gpu": 0, "name": MI50}, {"gpu": 1, "name": MI50}, {"gpu": 2, "name": P4}])
    yield
    gpu_pick._cards, gpu_pick._local = {}, None


def test_GpuPick_an_nvidia_card_beside_amd_ones_is_cudas_own_number(mixed_cards):
    cmd = gpu_pick.apply_pick(parse_command("llama-server -m a.gguf"), ["2"])
    assert cmd.env == {"CUDA_VISIBLE_DEVICES": "0"}
    assert gpu_pick.picked(cmd) == ["2"], "read back as the chip the Builder shows"
    cmd = gpu_pick.apply_pick(cmd, ["0", "1"])
    assert cmd.env == {"HIP_VISIBLE_DEVICES": "0,1"} and gpu_pick.picked(cmd) == ["0", "1"]


def _swa(tmp_path, arch):
    path = str(tmp_path / f"{arch}.gguf")
    write_gguf(path, [kv_str("general.architecture", arch), kv_u32(f"{arch}.block_count", 24),
                      kv_u32(f"{arch}.attention.head_count", 8), kv_u32(f"{arch}.embedding_length", 1024),
                      kv_u32(f"{arch}.attention.sliding_window", 128)])
    return read_arch(path)


def test_Gguf_sliding_window_layers_follow_llama_cpp(tmp_path):
    assert _swa(tmp_path, "gpt-oss")["swa_layers"] == 12
    assert _swa(tmp_path, "gemma3")["swa_layers"] == 20
    assert _swa(tmp_path, "phi3")["swa_layers"] == 0, "llama.cpp gives these the whole context"


def test_Schedule_swa_full_counts_every_layer_in_full(tmp_path):
    arch = _swa(tmp_path, "gpt-oss")
    assert command_arch(arch, parse_command("llama-server -m a.gguf"))["swa_layers"] == 12
    assert command_arch(arch, parse_command("llama-server -m a.gguf --swa-full"))["swa_layers"] == 0
    assert arch["swa_layers"] == 12, "the cached layout is left alone"


def test_Schedule_every_override_tensor_counts_and_the_first_match_decides(monkeypatch):
    import src.gguf as gguf
    from src.schedule_rows import override_cpu_bytes
    monkeypatch.setattr(gguf, "_parts", lambda p: [p])
    monkeypatch.setattr(gguf, "_tensor_sizes", lambda p: [("blk.0.exps", 10), ("blk.1.exps", 100), ("out", 1000)])

    def size(args):
        return override_cpu_bytes(parse_command(f"llama-server -m a.gguf {args}"), "a.gguf")
    assert size(r"-ot 'blk\.0=CPU' -ot 'blk\.1=CPU'") == 110
    assert size(r"-ot 'blk\.0=ROCm0' -ot 'exps=CPU'") == 100


def test_Library_a_walk_from_before_a_delete_is_dropped(tmp_path):
    lib.forget_scans()
    started, go = threading.Event(), threading.Event()

    def walk(_):
        started.set()
        go.wait(5)
        return [{"id": "deleted"}]
    t = threading.Thread(target=lib._rebuild, args=(("models", str(tmp_path)), walk, str(tmp_path)))
    t.start()
    assert started.wait(5)
    lib.forget_scans()
    go.set()
    t.join(5)
    assert ("models", str(tmp_path)) not in lib._scans


def test_Power_a_restart_still_puts_the_card_back(tmp_path):
    _, hw = fake_card(tmp_path, 1, "a")
    store, cfg = FakeStore(), {"guard_c": 95}

    def governor():
        g = gpu_power.Governor()
        g._backend = gpu_power.SysfsBackend(str(tmp_path))
        g.backend = lambda _cfg: g._backend
        return g
    store.s[gpu_power.KEY] = {"p1": {"on": True, "cap_w": 150, "sclk_mhz": None}}
    governor().tick(store, cfg, ["p1"])
    assert _cap(hw) == 150
    after = governor()  # Argos restarted, and the model is no longer running
    after.tick(store, cfg, [])
    assert _cap(hw) == 225 and not store.s[gpu_power.TOUCHED_KEY]


def test_Convert_two_repos_of_one_name_have_their_own_folders():
    assert source_dir("ann/my-lora") != source_dir("bob/my-lora")
    assert "/" not in source_dir("ann/my-lora")


def test_Convert_removing_a_lora_source_leaves_its_base(tmp_path, monkeypatch):
    models = tmp_path / "models"
    lora = model_folder(models, ".convert/lora")
    (lora / "adapter_config.json").write_text("{}")
    (lora / "adapter_model.safetensors").write_bytes(b"w")
    base = model_folder(models, ".convert/base")
    w = worker(models, *tools(tmp_path))
    job = w.submit({"kind": "lora", "source": ".convert/lora", "base": ".convert/base", "name": "l", "out_dir": "l",
                    "quants": ["F16"], "delete_source": True})
    done = wait(lambda: (lambda j: j if j["status"] in ("done", "failed") else None)(svc.Worker.public(w.get(job["id"]))))
    assert done["status"] == "done", done
    assert base.is_dir() and not lora.exists()


def _apply(command, cfg, extras=()):
    return autotune.apply(parse_command(command), cfg, {}, list(extras))


def test_Autotune_keeps_the_commands_own_value_cache_type():
    cmd = _apply("llama-server -m a.gguf -ctk q8_0 -ctv turbo3", {"ctk": "q8_0"})
    assert cmd.get("cache-type-v") == "turbo3"
    cmd = _apply("llama-server -m a.gguf -ctk q8_0 -ctv turbo3", {"ctk": "q4_0"})
    assert cmd.get("cache-type-k") == cmd.get("cache-type-v") == "q4_0"


def test_Autotune_an_extra_the_command_came_with_can_be_switched_off():
    extra = {"kind": "env", "name": "GGML_X", "value": "1"}
    base = "GGML_X=1 llama-server -m a.gguf"
    assert autotune.has_extra(parse_command(base), extra)
    assert "GGML_X" not in _apply(base, {"x0": False}, [extra]).env
    assert _apply(base, {"x0": True}, [extra]).env["GGML_X"] == "1"
    assert _apply(base, {}, [extra]).env["GGML_X"] == "1", "not asked: left as it is"


def test_Autotune_a_tune_cut_off_by_a_restart_reads_as_stopped(app):
    tuner = app.extensions["pb"].autotune
    tid = "tune-20270101"
    with open(tuner._path(tid), "w", encoding="utf-8") as f:
        json.dump({"tune_id": tid, "state": "running", "running": True}, f)
    t = tuner.get(tid)
    assert t["state"] == "stopped" and not t["running"] and "restarted" in t["error"]
