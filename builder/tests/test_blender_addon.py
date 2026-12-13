"""Engines -> Others -> Blender: the drawing panel's Blender, installed here or in its own container."""
import json
import os

from src import runners


def test_Blender_install_checks_the_download():
    steps = runners.install_steps("blender", "/data/runners/blender", "cpu", {})
    get = steps[-1]["run"]
    assert runners.BLENDER_URL in get and runners.BLENDER_SHA256 in get and "sha256sum -c" in get
    assert "'" not in steps[0]["run"].split("echo", 1)[1].strip("' "), "the fallback message must not break the shell quoting"


def test_Blender_where_it_runs_is_written_for_the_engine(client, app, tmp_path):
    pb = app.extensions["pb"]
    root = str(tmp_path / "runners")
    pb.settings.update("paths", {"runners_dir": root})
    view = client.get("/api/runners").get_json()
    card = next(r for r in view["runners"] if r["id"] == "blender")
    assert card["addon"] and not card["installed"]
    r = client.put("/api/runners/blender", json={"opts": {"where": "url", "url": "http://argos-blender:8161"}})
    assert r.status_code == 200, r.get_json()
    with open(os.path.join(root, "blender.json"), encoding="utf-8") as f:
        assert json.load(f) == {"where": "url", "url": "http://argos-blender:8161"}
    card = next(x for x in r.get_json()["runners"] if x["id"] == "blender")
    assert card["installed"] and card["remote"] == "url"
    client.put("/api/runners/blender", json={"opts": {"where": "here"}})
    with open(os.path.join(root, "blender.json"), encoding="utf-8") as f:
        assert json.load(f)["where"] == "here"


def test_Blender_found_once_installed(tmp_path):
    folder = tmp_path / "blender"
    folder.mkdir()
    assert not runners.detect("blender", str(folder))["installed"]
    (folder / "blender").write_text("#!/bin/sh\n")
    assert runners.detect("blender", str(folder))["installed"]
