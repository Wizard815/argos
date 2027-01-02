"""Talk to the Argos engine running in this container: its loaded models, GPUs, pool and model list."""
from __future__ import annotations

import json
import urllib.error
import urllib.parse
import urllib.request
from typing import Any, Optional


def _get(url: str, timeout: float) -> Any:
    with urllib.request.urlopen(url, timeout=timeout) as resp:  # noqa: S310
        body = resp.read().decode("utf-8", errors="replace")
    try:
        return json.loads(body)
    except json.JSONDecodeError:
        return body


def running(base_url: str, timeout: float = 3.0) -> list[dict]:
    """The engine's ``/running``: every model that is not stopped, with its state and command. Raises when unreachable."""
    data = _get(base_url.rstrip("/") + "/running", timeout)
    if not isinstance(data, dict) or not isinstance(data.get("running"), list):
        raise ValueError("the engine did not return a running list")
    return [m for m in data["running"] if isinstance(m, dict) and m.get("model")]


def hardware(base_url: str, timeout: float = 5.0) -> dict:
    """The engine's ``/api/hardware`` snapshot (GPUs, CPU, memory, environment)."""
    data = _get(base_url.rstrip("/") + "/api/hardware", timeout)
    if not isinstance(data, dict):
        raise ValueError("the engine did not return JSON from /api/hardware")
    return data


def version(base_url: str, timeout: float = 3.0) -> dict:
    data = _get(base_url.rstrip("/") + "/api/version", timeout)
    return data if isinstance(data, dict) else {}


def _post(url: str, timeout: float) -> Any:
    req = urllib.request.Request(url, data=b"", method="POST")
    with urllib.request.urlopen(req, timeout=timeout) as resp:  # noqa: S310
        text = resp.read().decode("utf-8", errors="replace")
    try:
        return json.loads(text)
    except json.JSONDecodeError:
        return text


def odysseus_refresh(base_url: str, timeout: float = 30.0) -> Any:
    """Ask the engine to re-read the profiles now instead of at its next refresh."""
    return _post(base_url.rstrip("/") + "/api/odysseus/refresh", timeout)


def model_profile(base_url: str, model_id: str, timeout: float = 3.0) -> dict:
    """Which saved profile the engine runs for a model's own name: ``{"labels": [...], "chosen": "..."}``."""
    return _get(base_url.rstrip("/") + f"/api/odysseus/model/{urllib.parse.quote(model_id, safe='')}/profile", timeout)


def set_model_profile(base_url: str, model_id: str, label: Optional[str], timeout: float = 10.0) -> Any:
    """Make requests for ``model_id`` run the variant ``label`` (None: the model's own command again)."""
    req = urllib.request.Request(base_url.rstrip("/") + f"/api/odysseus/model/{urllib.parse.quote(model_id, safe='')}/profile",
                                 data=json.dumps({"label": label}).encode(), method="PUT",
                                 headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as resp:  # noqa: S310
        return json.loads(resp.read().decode("utf-8", errors="replace") or "{}")


def listed_models(base_url: str, timeout: float = 3.0) -> list[str]:
    """The base models shown to apps in the model list anyway (by default only profiles are)."""
    return list((_get(base_url.rstrip("/") + "/api/models/listed", timeout) or {}).get("listed") or [])


def set_model_listed(base_url: str, model_id: str, listed: bool, timeout: float = 10.0) -> Any:
    """Show a base model to apps in the model list (and let them call it), or hide it again."""
    req = urllib.request.Request(base_url.rstrip("/") + f"/api/models/{urllib.parse.quote(model_id, safe='')}/listed",
                                 data=json.dumps({"listed": bool(listed)}).encode(), method="PUT",
                                 headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as resp:  # noqa: S310
        return json.loads(resp.read().decode("utf-8", errors="replace") or "{}")


def public_list(base_url: str, timeout: float = 3.0) -> dict:
    """How apps see the model list: {"names": "label"|"full", "bases": "profiles"|"unprofiled"|"all"}."""
    return _get(base_url.rstrip("/") + "/api/models/public-list", timeout) or {}


def set_public_list(base_url: str, settings: dict, timeout: float = 10.0) -> Any:
    req = urllib.request.Request(base_url.rstrip("/") + "/api/models/public-list",
                                 data=json.dumps({k: settings[k] for k in ("names", "bases") if k in settings}).encode(),
                                 method="PUT", headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as resp:  # noqa: S310
        return json.loads(resp.read().decode("utf-8", errors="replace") or "{}")


def load_model(base_url: str, model_id: str, timeout: float = 900.0) -> None:
    """Make the engine load one model (its /upstream route starts it); other models are not touched."""
    _get(base_url.rstrip("/") + f"/upstream/{urllib.parse.quote(model_id, safe='')}/health", timeout)


def request_next(base_url: str, inflight_id: str, timeout: float = 5.0) -> None:
    """Send a waiting request on first: to the front of its model's queue, or out of an answer-first hold."""
    _post(base_url.rstrip("/") + f"/api/inflight/{urllib.parse.quote(inflight_id, safe='')}/next", timeout)


def request_cancel(base_url: str, inflight_id: str, timeout: float = 5.0) -> None:
    """Cancel a running or waiting request: the client gets an error, the model stops working on it."""
    _post(base_url.rstrip("/") + f"/api/inflight/{urllib.parse.quote(inflight_id, safe='')}/cancel", timeout)


def request_hold(base_url: str, inflight_id: str, hold: bool, timeout: float = 5.0) -> None:
    """Hold a waiting request so it makes no model unload, or let it go on (hold False)."""
    req = urllib.request.Request(base_url.rstrip("/") + f"/api/inflight/{urllib.parse.quote(inflight_id, safe='')}/hold",
                                 data=b"", method="POST" if hold else "DELETE")
    with urllib.request.urlopen(req, timeout=timeout) as resp:  # noqa: S310
        resp.read()


def clear_crashes(base_url: str, model_id: str, timeout: float = 5.0) -> None:
    """Forget a model's crashes, so the engine starts it again on a request. An older engine has none to forget."""
    try:
        _post(base_url.rstrip("/") + f"/api/crashes/clear/{urllib.parse.quote(model_id, safe='')}", timeout)
    except urllib.error.HTTPError as exc:
        if exc.code not in (404, 405):
            raise


def unload_model(base_url: str, model_id: str, timeout: float = 60.0) -> None:
    """Make the engine stop one model; other models are not touched."""
    _post(base_url.rstrip("/") + f"/api/models/unload/{urllib.parse.quote(model_id, safe='')}", timeout)


def blocked_models(base_url: str, timeout: float = 2.0) -> list[str]:
    """The models nothing may load. An engine without blocking has none."""
    try:
        data = _get(base_url.rstrip("/") + "/api/blocked", timeout)
    except (OSError, ValueError):
        return []
    return [str(x) for x in data.get("blocked") or []] if isinstance(data, dict) else []


def set_blocked(base_url: str, model_id: str, on: bool, timeout: float = 60.0) -> None:
    """Block a model (the engine unloads it and refuses every load) or unblock it."""
    req = urllib.request.Request(base_url.rstrip("/") + f"/api/blocked/{urllib.parse.quote(model_id, safe='')}",
                                 data=json.dumps({"blocked": on}).encode(), method="PUT",
                                 headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as resp:  # noqa: S310
        resp.read()


def rescan(base_url: str, timeout: float = 60.0) -> dict:
    """Make the engine scan its models folder now. ``{"ok", "models", "changed"}``; raises when unreachable."""
    req = urllib.request.Request(base_url.rstrip("/") + "/api/models/rescan", data=b"", method="POST")
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:  # noqa: S310
            return json.loads(resp.read().decode("utf-8", errors="replace") or "{}")
    except urllib.error.HTTPError as exc:  # 503 when modelScan is off, 500 on a scan error: both say why
        try:
            return json.loads(exc.read().decode("utf-8", errors="replace"))
        except ValueError:
            return {"ok": False, "error": f"HTTP {exc.code}"}


def model_log(base_url: str, model_id: str, wait: float = 1.5, max_bytes: int = 200_000) -> str:
    """The recent output of one model's process (``model_id`` may also be "proxy" or "upstream").

    Uses the engine's one-shot ``/logs/<id>``; an older engine only streams (history first, then live), so then
    this reads the stream for ``wait`` seconds and stops."""
    try:
        with urllib.request.urlopen(base_url.rstrip("/") + f"/logs/{urllib.parse.quote(model_id, safe='')}",  # noqa: S310
                                    timeout=max(wait, 3.0)) as resp:
            return resp.read().decode("utf-8", errors="replace")[-max_bytes:]
    except urllib.error.HTTPError as exc:
        if exc.code != 404:
            raise
    import socket
    import time as _time
    url = base_url.rstrip("/") + f"/logs/stream/{urllib.parse.quote(model_id, safe='')}"
    chunks, size, deadline = [], 0, _time.time() + wait
    try:
        with urllib.request.urlopen(url, timeout=wait) as resp:  # noqa: S310
            while _time.time() < deadline and size < max_bytes:
                try:
                    part = resp.read1(8192) if hasattr(resp, "read1") else resp.read(8192)
                except (socket.timeout, TimeoutError):
                    break
                if not part:
                    break
                chunks.append(part)
                size += len(part)
    except (socket.timeout, TimeoutError):
        pass
    return b"".join(chunks).decode("utf-8", errors="replace")[-max_bytes:]


def completion(base_url: str, model_id: str, body: dict, timeout: float = 900.0) -> dict:
    """POST llama-server's native ``/completion`` to one model through the engine (it loads the model if needed)."""
    req = urllib.request.Request(base_url.rstrip("/") + f"/upstream/{urllib.parse.quote(model_id, safe='')}/completion",
                                 data=json.dumps(body).encode(), headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as resp:  # noqa: S310
        return json.loads(resp.read().decode("utf-8", errors="replace"))


def model_state(base_url: str, model_id: str, timeout: float = 1.5) -> str:
    """"ready", "starting", "stopping" or "stopped" for one model in the engine. Raises when unreachable."""
    for m in running(base_url, timeout):
        if m.get("model") == model_id:
            return str(m.get("state") or "ready")
    return "stopped"


def pool_state(base_url: str, timeout: float = 3.0) -> dict:
    """The engine's ``GET /api/pool``: cards, placement, queue and loading models.

    ``{"enabled": false}`` means the engine is running another router. Raises on a connection or JSON error.
    """
    state = _get(base_url.rstrip("/") + "/api/pool", timeout)
    if not isinstance(state, dict):
        raise ValueError("the engine did not return JSON from /api/pool")
    return state


def node_files(base_url: str, timeout: float = 1.5) -> list[dict]:
    """The engine's ``GET /api/nodes/files``: each GPU node (argos-node) and the model files it has."""
    data = _get(base_url.rstrip("/") + "/api/nodes/files", timeout)
    if not isinstance(data, dict) or not isinstance(data.get("nodes"), list):
        raise ValueError("the engine did not return a node list")
    return [n for n in data["nodes"] if isinstance(n, dict) and n.get("name")]


def nodes(base_url: str, timeout: float = 3.0) -> dict:
    """The engine's ``GET /api/nodes``: machines, and where each model may run."""
    data = _get(base_url.rstrip("/") + "/api/nodes", timeout)
    if not isinstance(data, dict):
        raise ValueError("the engine did not return JSON from /api/nodes")
    return data


def set_model_machines(base_url: str, model_id: str, machines: list, timeout: float = 10.0, spread: bool = False,
                       split: bool = False) -> dict:
    """Where a model may run, in order (``[]``: back to the config); ``spread``: a copy on each of them at once, requests
    shared; ``split``: one copy over all of their GPUs (llama.cpp RPC). Raises ``urllib.error.HTTPError`` on a refusal."""
    req = urllib.request.Request(base_url.rstrip("/") + f"/api/nodes/models/{urllib.parse.quote(model_id, safe='')}",
                                 data=json.dumps({"machines": machines, "spread": spread, "split": split}).encode(), method="PUT",
                                 headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as resp:  # noqa: S310
        return json.loads(resp.read().decode("utf-8", errors="replace") or "{}")


def set_node_enabled(base_url: str, name: str, enabled: bool, timeout: float = 30.0) -> dict:
    """Switch a GPU node on or off (off: its models unload and the pool places nothing there)."""
    req = urllib.request.Request(base_url.rstrip("/") + f"/api/nodes/{urllib.parse.quote(name, safe='')}",
                                 data=json.dumps({"enabled": enabled}).encode(), method="PUT",
                                 headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as resp:  # noqa: S310
        return json.loads(resp.read().decode("utf-8", errors="replace") or "{}")


def inflight(base_url: str, timeout: float = 3.0) -> list[dict]:
    """The engine's ``GET /api/inflight``: requests still running, oldest first, each with ``elapsed_ms``.
    An engine without the endpoint has none to show."""
    try:
        data = _get(base_url.rstrip("/") + "/api/inflight", timeout)
    except urllib.error.HTTPError as exc:
        if exc.code == 404:
            return []
        raise
    rows = data.get("requests") if isinstance(data, dict) else None
    return [{"id": r.get("id"), "model": r.get("model") or "", "path": r.get("req_path") or "", "src": r.get("remote_ip") or "",
             "elapsed_ms": r.get("elapsed_ms") or 0, "resp_bytes": r.get("resp_bytes") or 0,
             "held": (r.get("metadata") or {}).get("held") or ""}
            for r in rows or [] if isinstance(r, dict)]


def inflight_by_app(base_url: str, timeout: float = 3.0) -> list[dict]:
    """``inflight`` with who sent each request (the app the builder made out, else the key's name) and whether it
    waits by request (held: a low priority or a hold). Headers other than those two are left behind."""
    try:
        data = _get(base_url.rstrip("/") + "/api/inflight", timeout)
    except urllib.error.HTTPError as exc:
        if exc.code == 404:
            return []
        raise
    out = []
    for r in (data.get("requests") if isinstance(data, dict) else None) or []:
        if not isinstance(r, dict):
            continue
        hdr = {str(k).lower(): str(v) for k, v in (r.get("req_headers") or {}).items()}
        app = hdr.get("x-argos-app", "")
        try:  # the builder sends the app's UTF-8 bytes as Latin-1 (engine_proxy)
            app = app.encode("latin-1").decode("utf-8")
        except (UnicodeEncodeError, UnicodeDecodeError):
            pass
        out.append({"id": r.get("id"), "model": r.get("model") or "", "app": app, "key": hdr.get("x-argos-key", ""),
                    "priority": hdr.get("x-argos-priority", "").strip().lower(),
                    "seconds": round((r.get("elapsed_ms") or 0) / 1000, 1), "answered_bytes": r.get("resp_bytes") or 0,
                    "held": (r.get("metadata") or {}).get("held") or ""})
    return out


def inflight_and_gone(base_url: str, timeout: float = 3.0) -> tuple[list[dict], list[dict]]:
    """``inflight`` plus the requests whose client hung up before the answer (the engine's ``gone``: model, src,
    at), so a slot still working on one can say so. An engine from before ``gone`` lists none."""
    try:
        data = _get(base_url.rstrip("/") + "/api/inflight", timeout)
    except urllib.error.HTTPError as exc:
        if exc.code == 404:
            return [], []
        raise
    rows = data.get("requests") if isinstance(data, dict) else None
    running = [{"id": r.get("id"), "model": r.get("model") or "", "path": r.get("req_path") or "", "src": r.get("remote_ip") or "",
                "elapsed_ms": r.get("elapsed_ms") or 0, "resp_bytes": r.get("resp_bytes") or 0,
                "held": (r.get("metadata") or {}).get("held") or ""}
               for r in rows or [] if isinstance(r, dict)]
    gone = [g for g in (data.get("gone") if isinstance(data, dict) else None) or [] if isinstance(g, dict)]
    return running, gone


def model_launch(base_url: str, model_id: str, timeout: float = 3.0) -> dict:
    """{"cmd", "env"} the engine starts ``model_id`` with, from its /v1/models listing; {} when it is not listed."""
    data = _get(base_url.rstrip("/") + "/v1/models", timeout)
    for m in (data.get("data") if isinstance(data, dict) else None) or []:
        if m.get("id") == model_id:
            argos = ((m.get("meta") or {}).get("argos") or {})
            return {"cmd": argos.get("cmd") or "", "env": argos.get("env") or []}
    return {}


def model_ids(base_url: str, timeout: float = 3.0) -> set[str]:
    """Ids the engine lists at ``/v1/models`` (variants included, unlisted models not)."""
    data = _get(base_url.rstrip("/") + "/v1/models", timeout)
    return {str(m["id"]) for m in (data.get("data") if isinstance(data, dict) else None) or [] if "id" in m}


__all__ = ["model_profile", "set_model_profile", "pool_state", "model_ids", "running", "hardware", "version", "odysseus_refresh", "load_model", "unload_model",
           "model_state", "model_log"]


# ----- the loop guard: the engine refuses a stopped client's requests to a model ----------------
def guard_blocks(base_url: str, timeout: float = 3.0) -> list[dict]:
    """``GET /api/guard``: the clients stopped per model, each {src, model, reason, since, refused}."""
    try:
        data = _get(base_url.rstrip("/") + "/api/guard", timeout)
    except urllib.error.HTTPError as exc:
        if exc.code == 404:  # an engine from before the loop guard
            return []
        raise
    return [b for b in (data.get("blocks") if isinstance(data, dict) else None) or [] if isinstance(b, dict)]


def guard_block(base_url: str, src: str, model: str, reason: str, timeout: float = 5.0, client: str = "") -> dict:
    """Stop this app's requests to this model (its running ones are cancelled too). ``client`` is the app on
    that address (its User-Agent); "" stops every app there."""
    body = json.dumps({"src": src, "client": client, "model": model, "reason": reason}).encode()
    req = urllib.request.Request(base_url.rstrip("/") + "/api/guard", data=body, method="POST",
                                 headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as resp:  # noqa: S310
        return json.loads(resp.read().decode("utf-8", "replace") or "{}")


def guard_lift(base_url: str, src: str, model: str, timeout: float = 5.0, client: str = "") -> None:
    q = urllib.parse.urlencode({"src": src, "client": client, "model": model})
    req = urllib.request.Request(base_url.rstrip("/") + f"/api/guard?{q}", method="DELETE")
    with urllib.request.urlopen(req, timeout=timeout):  # noqa: S310
        pass


def simulate(base_url: str, steps: list[dict], overrides: dict, timeout: float = 15.0) -> list[dict]:
    """Dry-run steps through the engine's own pool router (POST /api/pool/simulate); nothing loads."""
    req = urllib.request.Request(base_url.rstrip("/") + "/api/pool/simulate",
                                 data=json.dumps({"steps": steps, "overrides": overrides}).encode(),
                                 headers={"Content-Type": "application/json"}, method="POST")
    with urllib.request.urlopen(req, timeout=timeout) as resp:  # noqa: S310
        return json.loads(resp.read().decode() or "{}").get("results") or []
