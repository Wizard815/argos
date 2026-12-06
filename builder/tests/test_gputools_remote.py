"""Settings -> GPU tools -> Run them on: rocm-smi / nvidia-smi run on a server Argos reaches over SSH."""
import os
import subprocess

import pytest

from src import gputools
from src import servers as servers_mod
from src import sysmon
from src.app import create_app

from .test_servers import FakeSSH, add

FACTS = """argos=ok
hostname=mx-llama
llama_server=/app/llama-server
rocm_smi=1
kfd=1
path_rocm-smi=/opt/rocm/bin/rocm-smi
"""


@pytest.fixture
def fake():
    return FakeSSH()


@pytest.fixture
def app(tmp_path, fake, monkeypatch):
    monkeypatch.setattr(servers_mod.shutil, "which", lambda name, path=None: None if name in gputools.SMI_TOOLS else "/usr/bin/" + name)
    return create_app({
        "DB": str(tmp_path / "t.db"), "RUNS_DIR": str(tmp_path / "runs"), "SSH_DIR": str(tmp_path / "ssh"),
        "MODELS_DIR": str(tmp_path / "models"), "TELEMETRY": False, "BACKGROUND": False, "SSH_RUN": fake,
        "GPU_TOOLS_DIR": str(tmp_path / "gpu-tools" / "bin"),
    })


def checked(client, fake, facts=FACTS):
    s = add(client)
    client.post(f"/api/servers/{s['id']}/key", json={})
    fake.replies = [(0, facts, "")]
    return client.post(f"/api/servers/{s['id']}/check").get_json()["server"]


def test_check_records_where_the_gpu_tools_are(app, fake):
    s = checked(app.test_client(), fake)
    assert s["engines"]["smi"] == {"rocm-smi": "/opt/rocm/bin/rocm-smi", "nvidia-smi": ""}


def test_a_server_runs_rocm_smi_when_argos_has_none(app, fake, tmp_path):
    c = app.test_client()
    checked(c, fake)
    stand_in = tmp_path / "gpu-tools" / "bin" / "rocm-smi"
    assert stand_in.is_file() and os.access(stand_in, os.X_OK)
    assert not (tmp_path / "gpu-tools" / "bin" / "nvidia-smi").exists(), "no server has nvidia-smi"
    text = stand_in.read_text()
    assert "BatchMode=yes" in text and "ControlMaster=auto" in text and "-- root@mx-llama /opt/rocm/bin/rocm-smi" in text
    assert gputools.tool("rocm-smi") == str(stand_in) and gputools.runs_on("rocm-smi") == "llamacpp"
    status = gputools.status()
    assert status["runs_on"] == {"rocm-smi": "llamacpp", "nvidia-smi": ""} and status["smi_on"] == "auto"



def test_the_shared_connection_socket_is_not_in_the_stand_in_folder(app, fake, tmp_path, monkeypatch):
    # /data is often a FUSE or network share (Unraid's /mnt/user), where a Unix socket cannot be made: ssh then fails
    # every call with "Failed to connect to new control master". The socket goes in a local temp folder instead.
    sockets = tmp_path / "sockets" / "cm"
    monkeypatch.setenv("ARGOS_SSH_CONTROL_DIR", str(sockets))
    checked(app.test_client(), fake)
    text = (tmp_path / "gpu-tools" / "bin" / "rocm-smi").read_text()
    assert f"ControlPath={sockets}/cm-%C" in text and str(tmp_path / "gpu-tools") + "/cm-" not in text
    assert f"mkdir -p -m 700 {sockets}" in text, "a temp folder is empty after a restart, so the script makes it"


def test_stand_in_makes_its_socket_folder(tmp_path):
    folder = tmp_path / "made" / "here"
    script = tmp_path / "rocm-smi"
    script.write_text(gputools.stand_in_script(["true"], "smi", str(folder)))
    script.chmod(0o755)
    subprocess.run([str(script)], check=True)
    assert folder.is_dir() and (folder.stat().st_mode & 0o777) == 0o700

def test_argos_own_tool_wins_and_here_turns_servers_off(app, fake, tmp_path, monkeypatch):
    c = app.test_client()
    checked(c, fake)
    stand_in = tmp_path / "gpu-tools" / "bin" / "rocm-smi"
    assert stand_in.exists()
    monkeypatch.setattr(gputools, "local_tool", lambda name: "/opt/rocm/bin/rocm-smi")
    assert c.put("/api/settings/gpu", json={"smi_on": "auto"}).status_code == 200
    assert not stand_in.exists(), "auto: Argos' own rocm-smi, no stand-in"
    monkeypatch.setattr(gputools, "local_tool", lambda name: "")
    c.put("/api/settings/gpu", json={"smi_on": "here"})
    assert not stand_in.exists() and gputools.tool("rocm-smi") == ""
    c.put("/api/settings/gpu", json={"smi_on": "other"})
    assert not stand_in.exists(), "a server name that has no rocm-smi"
    c.put("/api/settings/gpu", json={"smi_on": "llamacpp"})
    assert stand_in.exists()


def test_removing_the_server_removes_its_stand_in(app, fake, tmp_path):
    c = app.test_client()
    s = checked(c, fake)
    assert c.delete(f"/api/servers/{s['id']}").status_code == 200
    assert not (tmp_path / "gpu-tools" / "bin" / "rocm-smi").exists()


def test_a_failed_check_stops_using_the_server(app, fake, tmp_path):
    c = app.test_client()
    s = checked(c, fake)
    fake.replies = [(255, "", "ssh: connect to host mx-llama port 22: Connection refused")]
    c.post(f"/api/servers/{s['id']}/check")
    assert not (tmp_path / "gpu-tools" / "bin" / "rocm-smi").exists()


def test_stand_in_passes_each_argument_through_quoted(tmp_path):
    # "ssh" here is sh -c, so the remote shell is a real shell parsing what the stand-in sends
    prog = tmp_path / "fake smi"
    prog.write_text('#!/bin/sh\nfor a in "$@"; do printf "[%s]" "$a"; done\n')
    prog.chmod(0o755)
    script = tmp_path / "rocm-smi"
    script.write_text(gputools.stand_in_script(["sh", "-c"], str(prog)))
    script.chmod(0o755)
    out = subprocess.run([str(script), "--showmeminfo", "vram", "it's $(x) a b", "--csv"],
                         capture_output=True, text=True, check=True).stdout
    assert out == "[--showmeminfo][vram][it's $(x) a b][--csv]"


def test_sysmon_names_the_server(app, fake, monkeypatch):
    checked(app.test_client(), fake)
    monkeypatch.setattr(sysmon, "_run", lambda argv, timeout=8.0: "GPU[0] ok")
    r = sysmon.smi("rocm-smi")
    assert r["found"] and r["server"] == "llamacpp" and r["text"].startswith("llamacpp$ rocm-smi")


def test_power_auto_never_writes_through_a_server(app, fake, tmp_path):
    from src import gpu_power
    checked(app.test_client(), fake)
    stand_in = str(tmp_path / "gpu-tools" / "bin" / "rocm-smi")
    which = lambda name: stand_in if name == "rocm-smi" else None  # noqa: E731
    assert gpu_power.pick_backend({"backend": "auto"}, which=which) is None or \
        not isinstance(gpu_power.pick_backend({"backend": "auto"}, which=which), gpu_power.SmiBackend)
    named = gpu_power.pick_backend({"backend": "rocm-smi"}, which=which)
    assert isinstance(named, gpu_power.SmiBackend), "naming rocm-smi allows it"
