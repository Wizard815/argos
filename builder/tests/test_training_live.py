from src import training as T
from src import training_live


def trainers(jobs):
    def http(method, url, body=None, token="", timeout=0):
        host = url.split("//")[1].split(":")[0]
        if host not in jobs:
            raise OSError("no such host")
        job = jobs[host]
        return {"ok": True, "busy": bool(job), "job": job}
    return http


def settings(**extra):
    return T.clean_settings(extra, {})


def test_a_running_job_is_named_by_card_however_it_was_started():
    got = training_live.read(settings(), http=trainers({"argos-train": {"name": "house-1", "card": "1",
                                                                       "last": {"step": 5, "steps": 9}}}))
    assert got == {"1": {"name": "house-1", "node": "argos", "step": 5, "steps": 9}}


def test_idle_missing_and_remote_trainers_name_nothing():
    s = settings(nodes="unsloth http://argos-train-unsloth:8196 K\nfar http://far:8196 K remote")
    http = trainers({"argos-train": None, "far": {"name": "x", "card": "0"}})
    assert training_live.read(s, http=http) == {}


def test_the_one_unowned_process_on_the_card_is_the_training():
    listing = {"processes": [
        {"gpu": "0,1", "vram_gib": 26.5, "owner": None},
        {"gpu": "1", "vram_gib": 0.1, "owner": None},
        {"gpu": "1", "vram_gib": 9.0, "owner": "model x"}]}
    training_live.claim(listing, {"1": {"name": "house-1", "node": "argos"}})
    assert [p["owner"] for p in listing["processes"]] == ["training house-1 (argos)", None, "model x"]


def test_two_unowned_processes_are_left_alone():
    listing = {"processes": [{"gpu": "1", "vram_gib": 5, "owner": None}, {"gpu": "1", "vram_gib": 6, "owner": None}]}
    training_live.claim(listing, {"1": {"name": "n", "node": "argos"}})
    assert not any(p["owner"] for p in listing["processes"])


def test_a_card_only_known_by_its_kernel_id():
    listing = {"processes": [{"gpu": "14886", "vram_gib": 26.6, "owner": None}, {"gpu": "14886", "vram_gib": 0.7, "owner": None}]}
    training_live.claim(listing, {"1": {"name": "n", "node": "argos"}})
    assert [p["owner"] for p in listing["processes"]] == ["training n (argos)", None]
