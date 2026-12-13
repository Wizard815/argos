"""LoRA adapters: found by their header, kept out of the model list, matched to models, described, found and
downloaded from Hugging Face, and counted in the profiles that load them."""
import json
import os
import struct
import time
import urllib.parse

from src import library
from src.downloader import card_summary
from src.gguf import read_adapter, read_base_repos
from src.library import lora_fit, scan_loras, scan_models
from src.routes.loras import lora_paths

from .fakes import _Base, serve
from .ggufs import kv_str, kv_str_array, llama_kvs, write_gguf


def kv_f32(key, value):
    k = key.encode()
    return struct.pack("<Q", len(k)) + k + struct.pack("<I", 6) + struct.pack("<f", value)


def lora_kvs(arch="llama", name="Pirate Talk", base="Llama 3.1 8B Instruct", repo_url="https://huggingface.co/meta-llama/Llama-3.1-8B-Instruct", extra=()):
    return [kv_str("general.architecture", arch), kv_str("general.type", "adapter"), kv_str("general.name", name),
            kv_str("general.base_model.0.name", base), kv_str("general.base_model.0.repo_url", repo_url),
            kv_str_array("general.tags", ["roleplay", "pirate"]),
            kv_str("adapter.type", "lora"), kv_f32("adapter.lora.alpha", 16.0), *extra]


def model_kvs(arch="llama", base_url="https://huggingface.co/meta-llama/Llama-3.1-8B-Instruct"):
    kvs = llama_kvs()
    kvs[0] = kv_str("general.architecture", arch)
    return [kvs[0], kv_str("general.type", "model"), kv_str("general.base_model.0.repo_url", base_url)] + kvs[1:]


def _put(path, kvs, size=None):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    write_gguf(str(path), kvs, size=size)
    return str(path)


def test_Loras_header_is_read_and_models_are_not_adapters(tmp_path):
    lora = _put(tmp_path / "pirate.gguf", lora_kvs(extra=[kv_str("general.description", "Talks like a pirate.")]))
    info = read_adapter(lora)
    assert info["type"] == "lora" and info["arch"] == "llama" and info["alpha"] == 16.0
    assert info["name"] == "Pirate Talk" and info["description"] == "Talks like a pirate."
    assert info["tags"] == ["roleplay", "pirate"]
    assert info["base_models"] == [{"name": "Llama 3.1 8B Instruct", "repo_url": "https://huggingface.co/meta-llama/Llama-3.1-8B-Instruct"}]
    model = _put(tmp_path / "Llama-3.1-8B-Instruct-Q4_K_M.gguf", model_kvs())
    assert read_adapter(model) is None
    assert read_adapter(_put(tmp_path / "old.gguf", llama_kvs())) is None, "no general.type: a model"
    assert read_base_repos(model) == ["meta-llama/Llama-3.1-8B-Instruct"]


def test_Loras_are_listed_apart_from_models(tmp_path):
    _put(tmp_path / "llama" / "Llama-3.1-8B-Instruct-Q4_K_M.gguf", model_kvs(), size=10_000_000)
    _put(tmp_path / "loras" / "x" / "pirate-f16.gguf", lora_kvs())
    library.forget_scans()
    assert [m["name"] for m in scan_models(str(tmp_path))] == ["Llama-3.1-8B-Instruct-Q4_K_M"], "a LoRA never runs alone"
    loras = scan_loras(str(tmp_path))
    assert [(r["rel"], r["name"], r["arch"]) for r in loras] == [(os.path.join("loras", "x", "pirate-f16.gguf"), "Pirate Talk", "llama")]
    assert loras[0]["repo"] == "" and loras[0]["base"] == "Llama 3.1 8B Instruct"


def test_Loras_fit_says_made_for_same_kind_or_wont_load(tmp_path):
    llama = _put(tmp_path / "Llama-3.1-8B-Instruct-Q4_K_M.gguf", model_kvs())
    other_llama = _put(tmp_path / "Mistral-7B-Q4_K_M.gguf", model_kvs())
    qwen = _put(tmp_path / "Qwen3-8B-Q4_K_M.gguf", model_kvs(arch="qwen3"))
    lora = scan_loras_one(tmp_path, lora_kvs())
    assert lora_fit(lora, llama, "Llama-3.1-8B-Instruct-Q4_K_M") == "made"
    assert lora_fit(lora, other_llama, "Mistral-7B-Q4_K_M") == "family"
    assert lora_fit(lora, qwen, "Qwen3-8B-Q4_K_M") == "other"
    assert lora_fit(lora, str(tmp_path / "missing.gguf")) == "unknown"


def scan_loras_one(tmp_path, kvs):
    _put(tmp_path / "loras" / "one.gguf", kvs)
    library.forget_scans()
    return scan_loras(str(tmp_path))[0]


def test_Loras_paths_in_commands():
    cmd = ("llama-server -m /m/a.gguf --lora /m/loras/a.gguf,/m/loras/b.gguf "
           "--lora-scaled '/m/loras/c d.gguf:0.5,/m/loras/e.gguf:1.2' --lora-scaled=/m/f.gguf:1")
    assert lora_paths(cmd) == ["/m/loras/a.gguf", "/m/loras/b.gguf", "/m/loras/c d.gguf", "/m/loras/e.gguf", "/m/f.gguf"]
    assert lora_paths("llama-server -m x.gguf") == []


def test_Loras_card_summary_skips_badges_and_headings():
    card = ("---\nlicense: mit\nbase_model: meta-llama/Llama-3.1-8B\n---\n# Pirate LoRA\n\n![b](x.png) [![x](y)](z)\n\n"
            "| a | b |\n|---|---|\n\nThis LoRA makes **Llama 3.1** answer like a [pirate](https://x) on the high seas.\n\n"
            "## Usage\n\nmore")
    assert card_summary(card) == "This LoRA makes Llama 3.1 answer like a pirate on the high seas."
    assert card_summary("# only a title") == ""
    assert card_summary("1. [Model Summary](#a)\n2. [Limitations](#b)\n\nSmolLM2 is a family of compact language models in three sizes.") \
        == "SmolLM2 is a family of compact language models in three sizes.", "a table of contents is not a description"
    assert card_summary("word " * 300, limit=50).endswith("…")


LORA_REPO = "someone/Pirate-LoRA-GGUF"
LORA_FILE = "pirate-lora-f16.gguf"


def make_lora_hub(blob: bytes, seen: list):
    class Hub(_Base):
        def do_GET(self):
            url = urllib.parse.urlparse(self.path)
            qs = urllib.parse.parse_qs(url.query)
            if url.path == "/api/models":
                seen.append(qs)
                hits = [{"id": LORA_REPO, "downloads": 7}]
                if "base_model:adapter:meta-llama/Llama-3.1-8B-Instruct" in qs.get("filter", []) or "pirate" in qs.get("search", [""])[0]:
                    self.send_json(hits)
                else:
                    self.send_json([])
            elif url.path == f"/api/models/{LORA_REPO}":
                self.send_json({"id": LORA_REPO, "siblings": [{"rfilename": LORA_FILE, "size": len(blob)},
                                                             {"rfilename": "adapter_model.safetensors", "size": 5}]})
            elif url.path == f"/{LORA_REPO}/raw/main/README.md":
                body = b"---\ntags: [lora]\n---\n# Pirate\n\nTurns any answer into pirate speak, arr. Good for parties.\n"
                self.send_response(200)
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
            elif url.path == f"/{LORA_REPO}/resolve/main/{LORA_FILE}":
                self.send_response(200)
                self.send_header("Content-Length", str(len(blob)))
                self.end_headers()
                self.wfile.write(blob)
            else:
                self.send_json({"error": "not found"}, 404)
    return Hub


def test_Loras_api_find_download_describe_and_count_profiles(app, client, tmp_path):
    root = app.extensions["pb"].settings.get("paths")["models_dir"]
    model = _put(os.path.join(root, "llama", "Llama-3.1-8B-Instruct-Q4_K_M.gguf"), model_kvs(), size=10_000_000)
    _put(tmp_path / "blob.gguf", lora_kvs())
    blob = open(tmp_path / "blob.gguf", "rb").read()
    seen: list = []
    with serve(make_lora_hub(blob, seen)) as url:
        client.put("/api/settings/downloads", json={"hf_endpoint": url})
        library.forget_scans()
        listed = client.get(f"/api/loras?model={urllib.parse.quote(model)}").get_json()
        assert listed["loras"] == [] and listed["model"]["base_repos"] == ["meta-llama/Llama-3.1-8B-Instruct"]

        found = client.get("/api/loras/find?base=meta-llama/Llama-3.1-8B-Instruct").get_json()["results"]
        assert [r["id"] for r in found] == [LORA_REPO]
        assert client.get("/api/loras/find?q=pirate").get_json()["results"][0]["id"] == LORA_REPO
        assert client.get("/api/loras/find?base=../x").status_code == 400
        repo = client.get(f"/api/loras/repo?id={LORA_REPO}").get_json()
        assert [f["name"] for f in repo["files"]] == [LORA_FILE], "only GGUF: llama-server loads no safetensors"
        assert repo["about"].startswith("Turns any answer into pirate speak")

        assert client.post("/api/loras/download", json={"repo": LORA_REPO, "file": "adapter_model.safetensors"}).status_code == 400
        r = client.post("/api/loras/download", json={"repo": LORA_REPO, "file": LORA_FILE, "about": repo["about"]}).get_json()
        rel = os.path.join("loras", "Pirate-LoRA-GGUF", LORA_FILE)
        assert r["rel"] == rel
        deadline = time.time() + 10
        while not os.path.exists(os.path.join(root, rel)) and time.time() < deadline:
            time.sleep(0.05)
        library.forget_scans()
        lora = client.get(f"/api/loras?model={urllib.parse.quote(model)}").get_json()["loras"][0]
        assert lora["rel"] == rel and lora["repo"] == LORA_REPO and lora["fit"] == "made"
        assert lora["about"].startswith("Turns any answer") and lora["about_source"] == "card"

        assert client.put("/api/loras/note", json={"rel": rel, "note": "Only for the kids' story bot."}).status_code == 200
        assert client.put("/api/loras/note", json={"rel": "../../etc/passwd", "note": "x"}).status_code == 404
        again = client.post("/api/loras/about", json={"rel": rel}).get_json()
        assert again["repo"] == LORA_REPO and again["about"].startswith("Turns any answer")

    cmd = f"llama-server -m {model} --port 9999 --lora-scaled {os.path.join(root, rel)}:0.8"
    pid = client.post("/api/profiles", json={"name": "pirate", "base_model": "llama", "launch_command": cmd}).get_json()
    assert pid.get("profile") or pid.get("profile_id") or pid.get("id"), pid
    lora = client.get("/api/loras").get_json()["loras"][0]
    assert lora["note"] == "Only for the kids' story bot." and lora["used_by"] == ["pirate"]
    assert "fit" not in lora, "fit only when a model is asked about"

    gone = client.post("/api/loras/delete", json={"rel": rel}).get_json()
    assert gone["profiles"] == ["pirate"] and not os.path.exists(os.path.join(root, rel))
    assert client.get("/api/loras").get_json()["loras"] == []
    assert json.dumps(app.extensions["pb"].store.get_settings().get("lora_info") or {}).find("Pirate") == -1
