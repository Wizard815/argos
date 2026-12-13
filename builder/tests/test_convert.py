"""Safetensors to GGUF: argos-convert's own checks and job runner (with stand-in scripts), and Argos downloading a
repo, handing it over and tracking the job."""
import importlib.util
import json
import os
import socket
import subprocess
import sys
import textwrap
import time
import urllib.parse

import pytest

from .fakes import _Base, serve

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
SERVICE = os.path.join(ROOT, "docker", "convert", "argos_convert.py")

FAKE_CONVERT = textwrap.dedent("""
    import sys, os
    a = sys.argv
    out = a[a.index("--outfile") + 1]
    if os.path.exists(os.path.join(a[1], "BROKEN")):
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


def load_service(monkeypatch, models, llama, quantize):
    monkeypatch.setenv("CONVERT_MODELS_DIR", str(models))
    monkeypatch.setenv("LLAMA_CPP_DIR", llama)
    monkeypatch.setenv("QUANTIZE_BIN", quantize)
    spec = importlib.util.spec_from_file_location("argos_convert_under_test", SERVICE)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def model_folder(models, rel, broken=False):
    d = models / rel
    d.mkdir(parents=True)
    (d / "config.json").write_text("{}")
    (d / "model.safetensors").write_bytes(b"w" * 100)
    if broken:
        (d / "BROKEN").write_text("x")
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
    svc = load_service(monkeypatch, models, *tools(tmp_path))
    ok = {"kind": "model", "source": "mine/m", "name": "m", "out_dir": "m-GGUF", "quants": ["Q4_K_M"]}
    assert svc.check_job(ok)["quants"] == ["Q4_K_M"]
    for bad, why in [({"source": "../etc"}, "outside"), ({"source": "/etc"}, "relative"), ({"out_dir": "../../x"}, "outside"),
                     ({"name": "../x"}, "name"), ({"quants": ["Q9_Z"]}, "quants"), ({"kind": "shell"}, "kind"),
                     ({"delete_source": True}, ".convert"), ({"kind": "lora"}, "adapter_config")]:
        with pytest.raises(svc.Refused, match=why):
            svc.check_job({**ok, **bad})
    assert svc.check_job({**ok, "source": ".convert/dl", "delete_source": True})["delete_source"] is True
    os.symlink("/etc", models / "sneaky")
    with pytest.raises(svc.Refused, match="outside"):
        svc.check_job({**ok, "source": "sneaky"})


def test_Convert_service_converts_quantizes_and_cleans_up(tmp_path, monkeypatch):
    models = tmp_path / "models"
    model_folder(models, ".convert/dl")
    model_folder(models, "bad", broken=True)
    lora = models / "my-loras" / "pirate"
    lora.mkdir(parents=True)
    (lora / "adapter_config.json").write_text("{}")
    (lora / "adapter_model.safetensors").write_bytes(b"l")
    base = model_folder(models, ".convert/_base/b")
    svc = load_service(monkeypatch, models, *tools(tmp_path))
    jobs = svc.Jobs()
    done = lambda j: (lambda: (lambda r: r if r["status"] not in ("queued", "running") else None)(jobs.get(j["id"])))  # noqa: E731

    j = jobs.add(svc.check_job({"kind": "model", "source": ".convert/dl", "name": "m", "out_dir": "m-GGUF",
                                "quants": ["Q8_0", "Q4_K_M"], "delete_source": True}))
    r = wait(done(j))
    assert r["status"] == "done", r
    assert r["outputs"] == ["m-GGUF/m-Q8_0.gguf", "m-GGUF/m-Q4_K_M.gguf"]
    assert (models / "m-GGUF" / "m-Q4_K_M.gguf").read_bytes() == b"GGUF-f16-Q4_K_M"
    assert sorted(os.listdir(models / "m-GGUF")) == ["m-Q4_K_M.gguf", "m-Q8_0.gguf"], "the F16 step is removed, no .part left"
    assert not (models / ".convert" / "dl").exists(), "the download is removed once converted"

    j = jobs.add(svc.check_job({"kind": "lora", "source": "my-loras/pirate", "name": "pirate", "out_dir": "loras/pirate",
                                "quants": ["Q8_0"], "base": ".convert/_base/b"}))
    r = wait(done(j))
    assert r["outputs"] == ["loras/pirate/pirate-Q8_0.gguf"]
    assert (models / "loras" / "pirate" / "pirate-Q8_0.gguf").read_bytes() == b"GGUF-q8_0-base"
    assert lora.exists() and base.exists(), "your own folder is kept; the base config stays when nothing asked to delete"

    j = jobs.add(svc.check_job({"kind": "model", "source": "bad", "name": "bad", "out_dir": "bad-GGUF", "quants": ["Q4_K_M"]}))
    r = wait(done(j))
    assert r["status"] == "failed" and "special token type pad" in r["error"] and r["log"]
    assert os.listdir(models / "bad-GGUF") == [], "nothing half-made is left"


def free_port():
    s = socket.socket()
    s.bind(("127.0.0.1", 0))
    port = s.getsockname()[1]
    s.close()
    return port


REPO = "acme/Tiny-Chat-safetensors"
LORA = "acme/Tiny-Pirate-LoRA"
BASE = "acme/Tiny-Chat"


def make_hub():
    repos = {REPO: {"config.json": b"{}", "model.safetensors": b"w" * 50, "tokenizer.json": b"{}", "README.md": b"x",
                    "original/consolidated.pth": b"no", "pytorch_model.bin": b"no"},
             LORA: {"adapter_config.json": json.dumps({"base_model_name_or_path": BASE, "r": 8}).encode(),
                    "adapter_model.safetensors": b"l", "README.md": b"---\nx: 1\n---\nMakes the tiny model talk like a pirate, arr matey."},
             BASE: {"config.json": b"{}", "tokenizer.json": b"{}", "model.safetensors": b"w" * 50}}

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


def test_Convert_argos_downloads_hands_over_and_tracks(app, client, tmp_path):
    models = app.extensions["pb"].settings.get("paths")["models_dir"]
    os.makedirs(models, exist_ok=True)
    llama, quantize = tools(tmp_path)
    assert client.get("/api/convert").get_json()["converter"] == {"configured": False, "ok": False}
    assert "no converter set" in client.post("/api/convert", json={"repo": REPO}).get_json()["error"]
    port = free_port()
    env = {**os.environ, "CONVERT_MODELS_DIR": models, "LLAMA_CPP_DIR": llama, "QUANTIZE_BIN": quantize,
           "CONVERT_TOKEN": "tok", "PORT": str(port), "HOST": "127.0.0.1"}
    svc = subprocess.Popen([sys.executable, "-I", SERVICE], env=env, stderr=subprocess.DEVNULL)
    try:
        with serve(make_hub()) as hub:
            client.put("/api/settings/downloads", json={"hf_endpoint": hub})
            client.put("/api/settings/convert", json={"url": f"http://127.0.0.1:{port}", "token": "wrong"})
            wait(lambda: "token" in (client.get("/api/convert").get_json()["converter"].get("error") or ""))
            client.put("/api/settings/convert", json={"token": "tok"})
            state = client.get("/api/convert").get_json()
            assert state["converter"]["ok"] and state["settings"]["token"] == "•" * 8, "the token is never sent back"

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
            jobs = lambda: {j["id"]: j for j in client.get("/api/convert").get_json()["jobs"]}  # noqa: E731
            wait(lambda: all(jobs()[i]["status"] in ("done", "failed") for i in (job["id"], ljob["id"])), timeout=30)
            j, lj = jobs()[job["id"]], jobs()[ljob["id"]]
            assert j["status"] == "done", j
            assert j["outputs"] == ["Tiny-Chat-GGUF/Tiny-Chat-Q4_K_M.gguf", "Tiny-Chat-GGUF/Tiny-Chat-Q8_0.gguf"]
            assert not os.path.exists(os.path.join(models, ".convert", "Tiny-Chat")), "downloaded safetensors removed"
            assert lj["status"] == "done" and lj["outputs"] == ["loras/Tiny-Pirate-LoRA/Tiny-Pirate-LoRA-Q8_0.gguf"], lj
            with open(os.path.join(models, lj["outputs"][0]), "rb") as f:
                assert f.read().endswith(b"-base"), "converted with the base model's config Argos downloaded"
            info = app.extensions["pb"].store.get_settings()["lora_info"][lj["outputs"][0]]
            assert info["repo"] == LORA and info["about"].startswith("Makes the tiny model talk like a pirate")
    finally:
        svc.terminate()
        svc.wait(5)
