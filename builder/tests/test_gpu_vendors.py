"""A machine with AMD and NVIDIA cards shows all of them, NVIDIA numbered after AMD; cards can be renamed."""
from src import telemetry
from src.telemetry import combine_vendors


def test_combine_vendors_numbers_nvidia_after_amd():
    amd = [{"gpu": 0, "name": "MI50"}, {"gpu": 1, "name": "MI50"}]
    nv = [{"gpu": 0, "name": "Tesla P4"}]
    got = combine_vendors(amd, nv)
    assert [(r["gpu"], r["name"]) for r in got] == [(0, "MI50"), (1, "MI50"), (2, "Tesla P4")]
    assert nv[0]["gpu"] == 0, "the input is not changed"


def test_combine_vendors_one_vendor_is_left_alone():
    nv = [{"gpu": 0, "name": "Tesla P4"}]
    assert combine_vendors([], nv) == nv
    assert combine_vendors(nv, []) == nv


def test_read_local_gpus_keeps_the_other_vendor_when_one_fails(monkeypatch):
    monkeypatch.setattr(telemetry, "read_amd_sysfs", lambda: [{"gpu": 0, "name": "MI50"}])
    def broken():
        raise RuntimeError("nvidia-smi gone")
    monkeypatch.setattr(telemetry, "read_nvidia_smi", broken)
    assert telemetry.read_local_gpus() == [{"gpu": 0, "name": "MI50"}]


def test_gpu_names_are_saved_and_sent_with_the_header(app, client):
    r = client.put("/api/gpu/names", json={"names": {"2": "P4", "0": "MI50 A"}})
    assert r.status_code == 200 and r.get_json()["names"] == {"2": "P4", "0": "MI50 A"}
    assert client.get("/api/gpu/latest").get_json()["names"] == {"2": "P4", "0": "MI50 A"}
    client.put("/api/gpu/names", json={"names": {"0": ""}})
    assert client.get("/api/gpu/latest").get_json()["names"] == {"2": "P4"}, "an empty name goes back to GPU0"
    assert client.put("/api/gpu/names", json={"names": {"x": "bad"}}).status_code == 400
    assert client.put("/api/gpu/names", json={"names": "P4"}).status_code == 400
