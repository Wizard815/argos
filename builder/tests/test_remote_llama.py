"""setup/remote-llama.sh: which variables reach the server it starts over SSH."""
import os
import subprocess
from pathlib import Path

import pytest

SCRIPT = Path(__file__).resolve().parents[2] / "setup" / "remote-llama.sh"


@pytest.mark.skipif(os.name != "posix", reason="a bash script")
def test_a_profiles_variables_are_passed_on_but_not_secrets(tmp_path):
    ssh = tmp_path / "ssh"
    ssh.write_text('#!/bin/sh\nfor a in "$@"; do last="$a"; done\nprintf "%s" "$last"\n')
    ssh.chmod(0o755)
    (tmp_path / "key").write_text("k")
    env = {
        "PATH": f"{tmp_path}{os.pathsep}{os.environ['PATH']}", "ROCM_SSH_HOST": "h", "REMOTE_SSH_KEY": str(tmp_path / "key"),
        "REMOTE_VRAM_WAIT": "0", "HSA_ENABLE_SDMA": "0", "GGML_FA_TILE_SPARSE": "1", "HIP_VISIBLE_DEVICES": "1",
        "HF_TOKEN": "t0p", "LLAMA_API_KEY": "s3cret", "MY_PASSWORD": "pw", "UNRELATED": "no",
        "ARGOS_MODEL_ENV": "HSA_ENABLE_SDMA GGML_FA_TILE_SPARSE HIP_VISIBLE_DEVICES HF_TOKEN LLAMA_API_KEY "
                           "MY_PASSWORD ROCM_SSH_HOST PATH bad-name",
    }
    out = subprocess.run(["bash", str(SCRIPT), "rocm", "--port", "5801"], env=env, capture_output=True, text=True, check=True).stdout
    assert "HSA_ENABLE_SDMA=0" in out and "GGML_FA_TILE_SPARSE=1" in out and out.count("HIP_VISIBLE_DEVICES=1") == 1
    for kept_here in ("t0p", "s3cret", "=pw", "UNRELATED", "ROCM_SSH_HOST", "PATH="):
        assert kept_here not in out
