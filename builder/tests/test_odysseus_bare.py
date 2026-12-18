from src.routes.odysseus_hub import bare_preset


def test_bare_presets_are_the_ones_named_after_their_model():
    assert bare_preset({"label": "Qwen3.5-2B-GGUF", "model": "unsloth/Qwen3.5-2B-GGUF"})
    assert bare_preset({"label": "gemma4-hermes-tools", "model": "brokencircuitranch/gemma4-hermes-tools"})
    assert bare_preset({"label": "", "name": "", "model": "x"})
    assert bare_preset({"name": "Tiel-Coder-35B-A3B-GGUF-MTP", "model": "peculiar-ragdoll/Tiel-Coder-35B-A3B-GGUF-MTP"})
    assert not bare_preset({"label": "QwenCoder-512-2chat", "name": "Qwen3-Coder-Next-Q5_K_S-00001-of-00003",
                            "model": "Qwen3-Coder-Next-Q5_K_S-00001-of-00003"})
    assert not bare_preset({"label": "Ornith13GB.256K", "model": "Ornith-1.5-9B-Q6_K"})
