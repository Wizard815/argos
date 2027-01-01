import os

from src import origins


def test_entry_forms():
    assert origins.parse_entry("https://huggingface.co/unsloth/Qwen-GGUF/tree/main")["repo"] == "unsloth/Qwen-GGUF"
    assert origins.parse_entry("bartowski/x-GGUF")["owner"] == "bartowski"
    assert origins.parse_entry("Some Person") == {"repo": "", "owner": "Some Person", "how": "hand", "detail": "you set this"}
    assert origins.parse_entry("<script>") is None


def test_cache_folder_is_certain():
    assert origins.cache_repo("/m/HFCache/hub/models--unsloth--gemma-GGUF/snapshots/abc/x.gguf") == "unsloth/gemma-GGUF"
    assert origins.cache_repo("/m/gemma-GGUF/x.gguf") == ""


def test_download_note_beside_a_download(tmp_path):
    sha = "a" * 64
    note = tmp_path / "Q" / ".cache" / "huggingface" / "download" / "UD" / "x.gguf.metadata"
    note.parent.mkdir(parents=True)
    note.write_text(f"commit\n{sha}\n1.0\n")
    assert origins.download_note(str(tmp_path / "Q" / "UD" / "x.gguf"), str(tmp_path)) == ("commit", sha)
    assert origins.download_note(str(tmp_path / "Q" / "y.gguf"), str(tmp_path)) == ("", "")


def test_match_ranks():
    m = {"path": "/m/x.gguf", "size": 100}
    assert origins.match(m, "s", [{"name": "other.gguf", "size": 1, "sha256": "s"}])[0] == 3
    assert origins.match(m, "s", [{"name": "x.gguf", "size": 100, "sha256": "t"}]) is None  # the checksum says no
    assert origins.match(m, "", [{"name": "UD/x.gguf", "size": 100}])[0] == 2
    assert origins.match(m, "", [{"name": "y.gguf", "size": 100}])[0] == 1
    assert origins.match(m, "", [{"name": "x.gguf", "size": 101}]) is None


class Hub:
    def __init__(self, repos):
        self.repos = repos

    def search(self, query, limit=20):
        return [{"id": r} for r in self.repos]

    def repo(self, repo_id):
        return {"all": self.repos.get(repo_id, [])}


def test_look_up_keeps_only_a_repo_with_the_file(tmp_path):
    (tmp_path / "Thing-GGUF").mkdir()
    f = tmp_path / "Thing-GGUF" / "Thing-Q8_0.gguf"
    f.write_bytes(b"x" * 50)
    m = {"path": str(f), "dir": "Thing-GGUF", "size": 50}
    hub = Hub({"a/Other-GGUF": [{"name": "Thing-Q8_0.gguf", "size": 49}], "b/Thing-GGUF": [{"name": "Thing-Q8_0.gguf", "size": 50}]})
    got = origins.look_up(hub, m, str(tmp_path))
    assert got["repo"] == "b/Thing-GGUF" and got["how"] == "likely"
    assert origins.look_up(Hub({"a/Other-GGUF": []}), m, str(tmp_path)) is None


def test_versions():
    def tags(path, base="", **m):
        return origins.version_tags({"path": path, **m}, "", base)
    assert tags("/m/Qwen4-35B-A3B-UD-Q4.gguf", "Qwen/Qwen4-35B-A3B") == ["standard"]
    assert tags("/m/Qwen4-35B-A3B-abliterated-GSQ-RCO-GGUF/x.gguf") == ["abliterated", "GSQ-RCO quant"]
    assert tags("/m/Lumine2-EN.Q8_0.gguf", "Qwen/Qwen3.5-9B") == ["fine-tune"]


def test_owner_set_by_hand_shows_in_the_library(client):
    models = client.get("/api/library").get_json()["models"]
    assert all("origin" in m and "tags" in m for m in models)
    if models:
        mid = models[0]["id"]
        assert client.put(f"/api/library/origin/{mid}", json={"value": "me/mine"}).status_code == 200
        got = next(m for m in client.get("/api/library").get_json()["models"] if m["id"] == mid)
        assert got["origin"]["owner"] == "me" and got["origin"]["url"].endswith("/me/mine")
        assert client.put(f"/api/library/origin/{mid}", json={"value": ""}).status_code == 200
    assert client.put("/api/library/origin/x", json={"value": "<bad>"}).status_code == 400


def test_a_copy_of_anothers_files_is_not_the_source():
    m = {"path": "/m/x.gguf", "size": 100}
    assert origins.match(m, "", [{"name": "unsloth/UD/x.gguf", "size": 100}]) is None


def test_the_download_record_beats_name_and_size(tmp_path):
    folder = tmp_path / "Thing-GGUF"
    note = folder / ".cache" / "huggingface" / "download" / "Thing-Q8_0.gguf.metadata"
    note.parent.mkdir(parents=True)
    note.write_text("c" * 40 + "\n" + "d" * 64 + "\n1.0\n")
    (folder / "Thing-Q8_0.gguf").write_bytes(b"x" * 50)
    (folder / "Thing-Q4_0.gguf").write_bytes(b"x" * 20)

    class WithCommit(Hub):
        def has_commit(self, repo_id, commit):
            return repo_id == "b/Thing-GGUF"

    hub = WithCommit({"a/Thing-GGUF": [{"name": "Thing-Q4_0.gguf", "size": 20}], "b/Thing-GGUF": []})
    for name, how in (("Thing-Q8_0.gguf", "matched"), ("Thing-Q4_0.gguf", "likely")):
        got = origins.look_up(hub, {"path": str(folder / name), "dir": "Thing-GGUF", "size": 1}, str(tmp_path))
        assert (got["repo"], got["how"]) == ("b/Thing-GGUF", how)
