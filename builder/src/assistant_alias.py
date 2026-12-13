"""The Assistant's models as /v1 model names, so an app can borrow them without knowing the Assistant's mode.

``assistant`` is the Assistant's chat model, ``assistant-big`` the bigger model hard questions go to (the chat
model when none is set, and always in endpoint and managed mode, which never escalate), ``assistant-embed`` the
memory's embedding model. Settings -> Assistant and Settings -> memory say which real models these are; the
request then goes through the proxy like any other (keys, Callers, X-Argos-Priority, budgets).
"""
from __future__ import annotations

from typing import Optional

ALIASES = ("assistant", "assistant-big", "assistant-embed")


class AliasError(Exception):
    pass


def resolve(pb, alias: str) -> Optional[tuple[str, str]]:
    """("", engine model) when the engine serves it, (base URL ending in /v1, model) when a server outside or the
    Assistant's own launched model does, None when ``alias`` is not one of ours. Raises AliasError when it is
    ours but not set up."""
    if alias not in ALIASES:
        return None
    a = getattr(pb, "assistant", None)
    if a is None:
        raise AliasError("the Assistant is not running in this Argos")
    if alias == "assistant-embed":
        m = a.settings.get("memory")
        model = a.pick("embed") or m.get("model") or ""
        if not model:
            raise AliasError("no embedding model is set: pick one under Settings -> memory")
        outside = (m.get("endpoint") or "").strip()
        return (outside.rstrip("/"), model) if outside else ("", model)
    cfg = a.settings.get("assistant")
    if cfg["mode"] == "engine":
        model = (a.escalate_model() if alias == "assistant-big" else "") or a.pick("chat")
        if not model:
            raise AliasError("no Assistant model is set: pick one under Settings -> Assistant")
        return "", model
    from .assistant import AssistantError
    try:
        base, model = a.endpoint(wait_s=120)
    except AssistantError as exc:
        raise AliasError(str(exc)) from exc
    return base.rstrip("/"), model
