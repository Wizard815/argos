"""Safetensors to GGUF: the converter's own checks and job runner (with stand-in scripts), the converter add-on,
and Argos downloading a repo, converting it in-process, explaining and fixing a failure."""
import json
import os
import sys
import textwrap
import time
import urllib.parse

import pytest

from src import convert_service as svc
from src.convert import explain, fix_bad_token_ids
from src.runners import convert_parts, install_steps

from .fakes import _Base, serve

FAKE_CONVERT = textwrap.dedent("""
    import sys, os
    a = sys.argv
    out = a[a.index("--outfile") + 1]
    import json
    cfg = os.path.join(a[1], "config.json")
    if os.path.exists(cfg) and json.load(open(cfg)).get("pad_token_id") == -1:
        print("ValueError: invalid value for special token type pad: -1"); sys.exit(1)
    open(out, "wb").write(b"GGUF-" + a[a.index("--outtype") + 1].encode() + (b"-base" if "--base" in a else b""))
    print("converted", a[1])
""")
FAKE_QUANTIZE = textwrap.dedent("""
    import sys
    src, dst, q = sys.argv[1], sys.argv[2], sys.argv[3]
    open(dst, "wb").write(open(src, "rb").read() + b"-" + q.encode())
""")


def tools(tmp_path):
    llama = tmp_path / "llama"
    llama.mkdir()
    for name in ("convert_hf_to_gguf.py", "convert_lora_to_gguf.py"):
        (llama / name).write_text(FAKE_CONVERT)
    q = tmp_path / "llama-quantize"
    q.write_text(f"#!{sys.executable}\n" + FAKE_QUANTIZE)
    q.chmod(0o755)
    return str(llama), str(q)


def worker(models, llama, quantize):
    return svc.Worker(str(models), llama, quantize, sys.executable)


def model_folder(models, rel, broken=False):
    d = models / rel
    d.mkdir(parents=True)
    (d / "config.json").write_text(json.dumps({"pad_token_id": -1} if broken else {}))
    (d / "model.safetensors").write_bytes(b"w" * 100)
    return d


def wait(fn, timeout=15):
    deadline = time.time() + timeout
    while time.time() < deadline:
        v = fn()
        if v:
            return v
        time.sleep(0.05)
    raise AssertionError("timed out")


def test_Convert_service_refuses_paths_outside_and_bad_jobs(tmp_path, monkeypatch):
    models = tmp_path / "models"
    model_folder(models, "mine/m")
    model_folder(models, ".convert/dl")
    w = worker(models, *tools(tmp_path))
    ok = {"kind": "model", "source": "mine/m", "name": "m", "out_dir": "m-GGUF", "quants": ["Q4_K_M"]}
    assert w.check_job(ok)["quants"] == ["Q4_K_M"]
    for bad, why in [({"source": "../etc"}, "outside"), ({"source": "/etc"}, "relative"), ({"out_dir": "../../x"}, "outside"),
                     ({"name": "../x"}, "name"), ({"quants": ["Q9_Z"]}, "quants"), ({"kind": "shell"}, "kind"),
                     ({"delete_source": True}, ".convert"), ({"kind": "lora"}, "adapter_config")]:
        with pytest.raises(svc.Refused, match=why):
            w.check_job({**ok, **bad})
    assert w.check_job({**ok, "source": ".convert/dl", "delete_source": True})["delete_source"] is True
    os.symlink("/etc", models / "sneaky")
    with pytest.raises(svc.Refused, match="outside"):
        w.check_job({**ok, "source": "sneaky"})


def test_Convert_service_converts_quantizes_and_cleans_up(tmp_path, monkeypatch):
    models = tmp_path / "models"
    model_folder(models, ".convert/dl")
    model_folder(models, "bad", broken=True)
    lora = models / "my-loras" / "pirate"
    lora.mkdir(parents=True)
    (lora / "adapter_config.json").write_text("{}")
    (lora / "adapter_model.safetensors").write_bytes(b"l")
    base = model_folder(models, ".convert/_base/b")
    jobs = worker(models, *tools(tmp_path))
    done = lambda j: (lambda: (lambda r: r if r["status"] not in ("queued", "running") else None)(jobs.get(j["id"])))  # noqa: E731

    j = jobs.add(jobs.check_job({"kind": "model", "source": ".convert/dl", "name": "m", "out_dir": "m-GGUF",
                                "quants": ["Q8_0", "Q4_K_M"], "delete_source": True}))
    r = wait(done(j))
    assert r["status"] == "done", r
    assert r["outputs"] == ["m-GGUF/m-Q8_0.gguf", "m-GGUF/m-Q4_K_M.gguf"]
    assert (models / "m-GGUF" / "m-Q4_K_M.gguf").read_bytes() == b"GGUF-f16-Q4_K_M"
    assert sorted(os.listdir(models / "m-GGUF")) == ["m-Q4_K_M.gguf", "m-Q8_0.gguf"], "the F16 step is removed, no .part left"
    assert not (models / ".convert" / "dl").exists(), "the download is removed once converted"

    j = jobs.add(jobs.check_job({"kind": "lora", "source": "my-loras/pirate", "name": "pirate", "out_dir": "loras/pirate",
                                "quants": ["Q8_0"], "base": ".convert/_base/b"}))
    r = wait(done(j))
    assert r["outputs"] == ["loras/pirate/pirate-Q8_0.gguf"], r
    assert (models / "loras" / "pirate" / "pirate-Q8_0.gguf").read_bytes() == b"GGUF-q8_0-base"
    assert lora.exists() and base.exists(), "your own folder is kept; the base config stays when nothing asked to delete"

    j = jobs.add(jobs.check_job({"kind": "model", "source": "bad", "name": "bad", "out_dir": "bad-GGUF", "quants": ["Q4_K_M"]}))
    r = wait(done(j))
    assert r["status"] == "failed" and "special token type pad" in r["error"] and r["log"]
    assert os.listdir(models / "bad-GGUF") == [], "nothing half-made is left"


REPO = "acme/Tiny-Chat-safetensors"
BROKEN = "acme/Tiny-Broken"
LORA = "acme/Tiny-Pirate-LoRA"
BASE = "acme/Tiny-Chat"


def make_hub():
    repos = {REPO: {"config.json": b"{}", "model.safetensors": b"w" * 50, "tokenizer.json": b"{}", "README.md": b"x",
                    "original/consolidated.pth": b"no", "pytorch_model.bin": b"no"},
             LORA: {"adapter_config.json": json.dumps({"base_model_name_or_path": BASE, "r": 8}).encode(),
                    "adapter_model.safetensors": b"l", "README.md": b"---\nx: 1\n---\nMakes the tiny model talk like a pirate, arr matey."},
             BASE: {"config.json": b"{}", "tokenizer.json": b"{}", "model.safetensors": b"w" * 50},
             BROKEN: {"config.json": b'{"pad_token_id": -1, "bos_token_id": 1}', "model.safetensors": b"w" * 50,
                      "generation_config.json": b'{"pad_token_id": -1}'}}

    class Hub(_Base):
        def do_GET(self):
            url = urllib.parse.urlparse(self.path)
            for repo, files in repos.items():
                if url.path == f"/api/models/{repo}":
                    return self.send_json({"id": repo, "siblings": [{"rfilename": n, "size": len(b)} for n, b in files.items()]})
                for prefix in (f"/{repo}/resolve/main/", f"/{repo}/raw/main/"):
                    if url.path.startswith(prefix):
                        data = files.get(urllib.parse.unquote(url.path[len(prefix):]))
                        if data is None:
                            return self.send_json({"error": "nope"}, 404)
                        self.send_response(200)
                        self.send_header("Content-Length", str(len(data)))
                        self.end_headers()
                        self.wfile.write(data)
                        return
            self.send_json({"error": "not found"}, 404)
    return Hub


def install_fake_converter(app, tmp_path):
    """What Install leaves in runners/convert, with stand-in scripts."""
    llama, quantize = tools(tmp_path)
    folder = os.path.join(app.extensions["pb"].runners.root(), "convert")
    os.makedirs(os.path.join(folder, ".venv", "bin"))
    os.symlink(sys.executable, os.path.join(folder, ".venv", "bin", "python"))
    os.makedirs(os.path.join(folder, "llama.cpp", "build", "bin"))
    for name in ("convert_hf_to_gguf.py", "convert_lora_to_gguf.py"):
        with open(os.path.join(llama, name)) as src, open(os.path.join(folder, "llama.cpp", name), "w") as dst:
            dst.write(src.read())
    os.symlink(quantize, os.path.join(folder, "llama.cpp", "build", "bin", "llama-quantize"))
    return folder


def test_Convert_addon_steps_and_detect(tmp_path):
    steps = install_steps("convert", str(tmp_path), "cpu", {})
    text = "\n".join(s.get("run", "") for s in steps)
    assert steps[0] == {"needs": ["cmake", "c++"]}
    assert "Wizard815/mx-llama.cpp-Rocm10/tar.gz/871cd6b" in text, "the pinned fork, not a moving branch"
    assert "requirements-convert_hf_to_gguf.txt" in text and "--target llama-quantize" in text
    assert 'UV_PYTHON_INSTALL_DIR="$PWD/.python"' in text, "its Python lives in the runners folder"
    assert convert_parts(str(tmp_path))["detail"] == "not installed"
    (tmp_path / "llama.cpp").mkdir()
    (tmp_path / "llama.cpp" / "convert_hf_to_gguf.py").write_text("")
    p = convert_parts(str(tmp_path))
    assert not p["installed"] and p["detail"].startswith("half installed") and "quantize" in p["detail"]


def test_Convert_explains_failures_and_fixes_bad_token_ids(tmp_path):
    h = explain("converting to F16 failed (exit 1): ValueError: invalid value for special token type pad: -1", [])
    assert h["fix"] == "bad_token_ids" and "pad token the id -1" in h["why"]
    assert explain("not enough free disk: needs about 9 GB", [])["fix"] == ""
    assert "memory" in explain("converting to F16 failed (exit -9)", [])["why"]
    assert explain("something odd", [])["why"].startswith("The converter stopped")
    (tmp_path / "config.json").write_text(json.dumps({"pad_token_id": -1, "eos_token_id": 2, "hidden_size": 8}))
    (tmp_path / "generation_config.json").write_text(json.dumps({"pad_token_id": -1}))
    assert fix_bad_token_ids(str(tmp_path)) == ["config.json: pad_token_id", "generation_config.json: pad_token_id"]
    assert json.loads((tmp_path / "config.json").read_text()) == {"eos_token_id": 2, "hidden_size": 8}
    assert json.loads((tmp_path / "config.json.orig").read_text())["pad_token_id"] == -1, "the original is kept"
    assert fix_bad_token_ids(str(tmp_path)) == []


def test_Convert_argos_downloads_converts_inside_and_tracks(app, client, tmp_path):
    models = app.extensions["pb"].settings.get("paths")["models_dir"]
    os.makedirs(models, exist_ok=True)
    state = client.get("/api/convert").get_json()
    assert state["converter"]["installed"] is False
    assert "Install" in client.post("/api/convert", json={"repo": REPO}).get_json()["error"]
    assert any(r["id"] == "convert" and r["addon"] for r in client.get("/api/runners").get_json()["runners"]), \
        "the converter is an add-on with an Install button"
    install_fake_converter(app, tmp_path)
    with serve(make_hub()) as hub:
        client.put("/api/settings/downloads", json={"hf_endpoint": hub})
        state = client.get("/api/convert").get_json()
        assert state["converter"]["installed"] and state["converter"]["ok"], state["converter"]

        plan = client.get(f"/api/convert/plan?repo={REPO}").get_json()["plan"]
        assert plan["kind"] == "model" and plan["name"] == "Tiny-Chat"
        assert sorted(f["name"] for f in plan["files"]) == ["config.json", "model.safetensors", "tokenizer.json"], \
            "weights, configs and tokenizer only: no pickles, no subfolders"
        lplan = client.get(f"/api/convert/plan?repo={LORA}").get_json()["plan"]
        assert lplan["kind"] == "lora" and lplan["base"] == BASE and lplan["lora_rank"] == 8
        assert sorted(f["name"] for f in lplan["base_files"]) == ["config.json", "tokenizer.json"], "config only, not the base weights"
        assert client.post("/api/convert", json={"repo": REPO, "quants": ["Q9_Z"]}).status_code == 400

        job = client.post("/api/convert", json={"repo": REPO, "quants": ["Q4_K_M", "Q8_0"]}).get_json()["job"]
        ljob = client.post("/api/convert", json={"repo": LORA}).get_json()["job"]
        bjob = client.post("/api/convert", json={"repo": BROKEN, "quants": ["Q4_K_M"]}).get_json()["job"]
        jobs = lambda: {j["id"]: j for j in client.get("/api/convert").get_json()["jobs"]}  # noqa: E731
        ended = lambda *ids: all(jobs()[i]["status"] in ("done", "failed") for i in ids)  # noqa: E731
        wait(lambda: ended(job["id"], ljob["id"], bjob["id"]), timeout=30)
        j, lj, bj = jobs()[job["id"]], jobs()[ljob["id"]], jobs()[bjob["id"]]
        assert j["status"] == "done", j
        assert j["outputs"] == ["Tiny-Chat-GGUF/Tiny-Chat-Q4_K_M.gguf", "Tiny-Chat-GGUF/Tiny-Chat-Q8_0.gguf"]
        assert not os.path.exists(os.path.join(models, ".convert", "Tiny-Chat")), "downloaded safetensors removed"
        assert lj["status"] == "done" and lj["outputs"] == ["loras/Tiny-Pirate-LoRA/Tiny-Pirate-LoRA-Q8_0.gguf"], lj
        with open(os.path.join(models, lj["outputs"][0]), "rb") as f:
            assert f.read().endswith(b"-base"), "converted with the base model's config Argos downloaded"
        info = app.extensions["pb"].store.get_settings()["lora_info"][lj["outputs"][0]]
        assert info["repo"] == LORA and info["about"].startswith("Makes the tiny model talk like a pirate")

        # the broken repo: a plain reason, then Fix and retry reuses the download
        assert bj["status"] == "failed" and bj["help"]["fix"] == "bad_token_ids", bj
        assert client.post(f"/api/convert/{job['id']}/retry", json={}).status_code == 400, "a done job is not retried"
        fixed = client.post(f"/api/convert/{bjob['id']}/retry", json={"fix": True}).get_json()["job"]
        assert fixed["downloads"] == [] and fixed["fixed"] == ["config.json: pad_token_id", "generation_config.json: pad_token_id"]
        wait(lambda: ended(fixed["id"]))
        assert jobs()[fixed["id"]]["status"] == "done", jobs()[fixed["id"]]
        assert bjob["id"] not in jobs(), "the failed job is replaced by its retry"

    # a folder of your own: marked converted once done, then its safetensors can go
    mine = os.path.join(models, "mine", "chat")
    os.makedirs(mine)
    with open(os.path.join(mine, "config.json"), "w") as f:
        f.write("{}")
    with open(os.path.join(mine, "model.safetensors"), "wb") as f:
        f.write(b"w" * 10)
    folder = lambda: next(f for f in client.get("/api/convert").get_json()["folders"] if f["rel"] == "mine/chat")  # noqa: E731
    assert folder()["converted"] == []
    assert "only a folder Argos has converted" in client.post("/api/convert/folder/delete", json={"folder": "mine/chat"}).get_json()["error"]
    fj = client.post("/api/convert", json={"folder": "mine/chat", "quants": ["Q4_K_M"]}).get_json()["job"]
    wait(lambda: ended(fj["id"]))
    assert folder()["converted"] == ["chat-GGUF/chat-Q4_K_M.gguf"]
    assert client.post("/api/convert/folder/delete", json={"folder": "../etc"}).status_code == 400
    r = client.post("/api/convert/folder/delete", json={"folder": "mine/chat"}).get_json()
    assert r["freed"] == 12 and not os.path.exists(mine)
    assert os.path.exists(os.path.join(models, "chat-GGUF", "chat-Q4_K_M.gguf")), "the GGUF stays"

    # Remove: a done job leaves the list; a failed download's leftovers in .convert/ go with it
    assert client.delete(f"/api/convert/{fj['id']}").get_json()["removed"] == []
    assert fj["id"] not in jobs()
