"""The model list apps see, grouped by server and family (model_groups.py)."""
from src import model_groups as mg


def _row(mid, cmd="", **argos):
    return {"id": mid, "object": "model", "meta": {"argos": {"cmd": cmd, **argos}}}


def test_ModelGroups_server_is_read_from_the_command():
    s = mg.server_of
    assert s(_row("a", "/app/bin/docker-llama rocm --port 1 -m /app/models/a.gguf")) == "llamacpp-rocm"
    assert s(_row("a", "/app/bin/remote-llama cuda --port 1 -m a.gguf")) == "llamacpp-cuda"
    assert s(_row("a", "ROCM_SRV3_SSH_HOST=h /app/bin/remote-llama rocm_srv3 -m a.gguf"), {"rocm_srv3": "Hermes Box"}) == "llamacpp-rocm-hermes-box"
    assert s(_row("a", "/app/bin/remote-llama rocm_srv3 -m a.gguf")) == "llamacpp-rocm-srv3"
    assert s(_row("a", "llama-server --port 1 -m a.gguf")) == "llamacpp-local"
    assert s(_row("a", "/opt/bonsai-rocm/bin/llama-server -m a.gguf")) == "bonsai-rocm"
    assert s(_row("a", "vllm serve x")) == "vllm"
    assert s(_row("a", "sleep infinity")) == "remote"
    assert s(_row("w", "", runner="whisper")) == "whisper"
    assert s({"id": "bare"}) == "argos"


def test_ModelGroups_tree_names_put_profiles_under_server_family_and_model():
    rows = [
        _row("pro", "/app/bin/docker-llama rocm -m /m/gemma-4-e4b.gguf", base_model="gemma-4-e4b", profile="pro"),
        _row("gemma-4-e4b--fast", "/app/bin/docker-llama cuda -m /m/gemma-4-e4b.gguf", base_model="gemma-4-e4b", profile="fast"),
        _row("qwen3-8b", "/app/bin/docker-llama custom -m /m/qwen3-8b.gguf"),
        {"id": "openrouter/x/y", "meta": {"argos": {"cloud": True}}},
    ]
    out = mg.arrange(rows, {"openrouter"}, "tree", {"llamacpp-custom": "bonsai-rocm"},
                     profile_names={("gemma-4-e4b", "pro"): "Pro chat"})
    assert [r["id"] for r in out] == ["bonsai-rocm/qwen/qwen3-8b", "llamacpp-cuda/gemma/gemma-4-e4b/fast",
                                      "llamacpp-rocm/gemma/gemma-4-e4b/pro", "openrouter/x/y"]
    pro = out[2]
    assert pro["name"] == "Pro chat" and pro["meta"]["argos"]["model_id"] == "pro"
    assert pro["meta"]["argos"]["group"] == "llamacpp-rocm/gemma" and pro["owned_by"] == "gemma"
    for r in out[:3]:
        assert mg.strip_prefix(r["id"], {"openrouter"}) in ("qwen3-8b", "gemma-4-e4b--fast", "gemma-4-e4b--pro")
    assert mg.strip_prefix("openrouter/x/y", {"openrouter"}) is None


def test_ModelGroups_plain_and_family_modes_keep_working():
    rows = [_row("gemma-4-e4b--fast", "llama-server -m g.gguf")]
    assert mg.arrange(rows, set(), "plain")[0]["id"] == "gemma-4-e4b--fast"
    assert mg.arrange(rows, set(), True)[0]["id"] == "gemma/gemma-4-e4b--fast"
    assert mg.strip_prefix("gemma/gemma-4-e4b--fast", set()) == "gemma-4-e4b--fast"
    assert mg.mode_of({mg.PREFIX_KEY: True}) == "family" and mg.mode_of({mg.MODE_KEY: "tree"}) == "tree"
    assert mg.mode_of({}) == "folders", "folders unless changed"


def test_ModelGroups_folders_show_the_profile_alone_and_the_model_only_when_two_profiles_share_a_name():
    rows = [
        _row("chat", "/app/bin/docker-llama rocm -m /m/gemma-4-e4b.gguf", base_model="gemma-4-e4b", profile="chat"),
        _row("gemma-4-31b--chat", "/app/bin/docker-llama rocm -m /m/gemma-4-31b.gguf", base_model="gemma-4-31b", profile="chat"),
        _row("coder", "/app/bin/docker-llama rocm -m /m/gemma-4-31b.gguf", base_model="gemma-4-31b", profile="coder"),
        _row("agent", "/app/bin/docker-llama cuda -m /m/qwen3-8b.gguf", base_model="qwen3-8b", profile="agent"),
    ]
    ids = [r["id"] for r in mg.arrange(rows, set(), "folders")]
    assert ids == ["llamacpp-cuda/qwen/agent", "llamacpp-rocm/gemma/coder",
                   "llamacpp-rocm/gemma/gemma-4-31b/chat", "llamacpp-rocm/gemma/gemma-4-e4b/chat"]
    assert mg.resolve("llamacpp-rocm/gemma/coder", set()) == "gemma-4-31b--coder"
    assert mg.resolve("llamacpp-rocm/gemma/gemma-4-e4b/chat", set()) == "gemma-4-e4b--chat"
    assert mg.resolve("llamacpp-cuda/qwen/agent", set()) == "qwen3-8b--agent"


def _pc_rows(agent_on="Codebox"):
    return [
        _row("chat", "/app/bin/docker-llama rocm -m /m/gemma-4-e4b.gguf", base_model="gemma-4-e4b", profile="chat", runs_on=""),
        _row("gemma-4-31b--chat", "/app/bin/docker-llama cuda -m /m/gemma-4-31b.gguf", base_model="gemma-4-31b", profile="chat", runs_on="Codebox"),
        _row("agent", "/app/bin/docker-llama rocm -m /m/qwen3-8b.gguf", base_model="qwen3-8b", profile="agent", runs_on=agent_on),
        _row("fast", "/app/bin/docker-llama rocm -m /m/qwen3-8b.gguf", base_model="qwen3-8b", profile="fast", runs_on="*"),
        _row("ssh", "/app/bin/remote-llama rocm_srv3 -m /m/glm-5.gguf", base_model="glm-5", profile="ssh", runs_on=""),
        _row("auto-pick", runs_on=""),
    ]


def test_ModelGroups_folders_are_the_pcs_once_a_profile_runs_on_another_one():
    out = mg.arrange(_pc_rows(), set(), "folders", {}, {"rocm_srv3": "Hermes Box"}, this_pc="Raid Lab")
    assert [r["id"] for r in out] == [
        "any-pc/qwen/fast", "argos/other/auto-pick", "codebox/gemma/chat", "codebox/qwen/agent",
        "hermes-box/glm/ssh", "raid-lab/gemma/chat"]
    chat = out[2]["meta"]["argos"]
    assert chat["server"] == "codebox" and chat["engine"] == "llamacpp-cuda"
    assert mg.resolve("codebox/gemma/chat", set()) == "gemma-4-31b--chat"
    assert mg.resolve("raid-lab/gemma/chat", set()) == "gemma-4-e4b--chat"
    # no name for this PC, and a folder renamed by hand
    ids = [r["id"] for r in mg.arrange(_pc_rows(), set(), "folders", {"codebox": "second"})]
    assert "this-pc/gemma/chat" in ids and "second/qwen/agent" in ids


def test_ModelGroups_names_apps_saved_before_still_reach_their_profile():
    mg._LISTED.clear()  # Argos was restarted since
    mg.arrange(_pc_rows(), set(), "folders")
    # from when the folders were kinds of server: two chats, told apart by their server
    assert mg.resolve("llamacpp-rocm/gemma/chat", set()) == "gemma-4-e4b--chat"
    assert mg.resolve("llamacpp-cuda/gemma/chat", set()) == "gemma-4-31b--chat"
    # from when the profile ran on another PC
    mg._LISTED.clear()
    mg.arrange(_pc_rows(agent_on=""), set(), "folders")
    assert mg.resolve("codebox/qwen/agent", set()) == "qwen3-8b--agent" and mg.known("codebox/qwen/agent", set())
    assert mg.resolve("old-pc/gemma/chat", set()) == "chat", "two have that name: the engine decides, as before"
    assert not mg.known("openrouter/qwen/agent", {"openrouter"})


def test_ModelGroups_without_other_pcs_the_folders_stay():
    rows = [_row("chat", "/app/bin/docker-llama rocm -m /m/gemma-4-e4b.gguf", base_model="gemma-4-e4b", profile="chat", runs_on="")]
    assert mg.arrange(rows, set(), "folders", this_pc="Raid Lab")[0]["id"] == "llamacpp-rocm/gemma/chat"
