"""The Images page's helper: the Assistant's chat model writes or fixes an image prompt.

Everything else on the page (/api/images/*) belongs to the engine and passes through engine_proxy."""
from __future__ import annotations

import json
import time
import urllib.request
from datetime import datetime
from typing import Callable

from flask import Blueprint

from ..assistant import AssistantError, first_json
from ..web import body, ctx, err, ok

bp = Blueprint("images", __name__)

SYSTEM = (
    "You write prompts for an image generator (Stable Diffusion XL, also used to make pictures that become 3D models). "
    "You get the current prompt, the current leave-out (negative) prompt, the kind of result, the add-ons the person "
    "switched on (style, point of view and so on: they are added after your prompt, so don't repeat them) and a note: "
    "a rough idea or what to change. Keep what the note doesn't mention and apply every change it asks for. "
    "Write the prompt as short comma-separated phrases, most important first, no sentences, at most 60 words. "
    "Put things the note says to remove in the negative prompt. "
    'Answer with JSON only: {"prompt": "...", "negative_prompt": "..."}'
)
MAX_FIELD = 2000
GALLERY_TTL_S = 60  # the gallery is read from the engine at most once a minute for memory
MEMORY_SOURCE = "image"


def _stars(n: int) -> str:
    return f"{n} star{'s' if n != 1 else ''}" if n else "not rated"


def record_text(e: dict) -> str:
    """One gallery result as a memory record: what it is, how it was rated and why, and the prompt."""
    when = datetime.fromtimestamp(_ts(e.get("created"))).strftime("%Y-%m-%d")
    what = "3D model" if e.get("kind") == "mesh" else "picture"
    if e.get("model") == "upload":
        how = f"sent by {e['from']}" if e.get("from") else "uploaded"
        return f"Image {when}: your own picture “{e.get('title') or e.get('id')}” ({how}), {_stars(e.get('stars') or 0)}."
    text = (f"Image {when}: {what} “{e.get('title') or 'untitled'}” made with {e.get('model')}, {_stars(e.get('stars') or 0)}"
            + (f", note: {e['note']}" if e.get("note") else "") + f". Prompt: {e.get('prompt') or ''}")
    if e.get("negative"):
        text += f". Left out: {e['negative']}"
    if e.get("from"):
        text += f". Made from a picture {e['from']} sent" + (f" ({e['ref']})" if e.get("ref") else "")
    return text


def _ts(value) -> float:
    if isinstance(value, (int, float)):
        return float(value)
    try:
        return datetime.fromisoformat(str(value).replace("Z", "+00:00")).timestamp()
    except (ValueError, TypeError):
        return 0.0


def memory_source(settings_fn: Callable[[], dict], limit: int = 500):
    """The Images gallery as records in the Assistant's memory, so its search (words and embeddings) finds past
    pictures by what they show, and its answers can say which ones were liked. Read from the engine's
    /api/images, at most once a minute; nothing when there is no engine or no gallery."""
    cache: dict = {"at": 0.0, "records": []}

    def images() -> list[tuple[str, str, float, str]]:
        now = time.time()
        if now - cache["at"] < GALLERY_TTL_S:
            return list(cache["records"])
        cache["at"] = now
        url = (settings_fn().get("integrations") or {}).get("engine_url") or ""
        if not url:
            cache["records"] = []
            return []
        with urllib.request.urlopen(f"{url.rstrip('/')}/api/images?limit={limit}", timeout=5) as r:  # noqa: S310
            data = json.loads(r.read().decode("utf-8"))
        cache["records"] = [(MEMORY_SOURCE, e["id"], _ts(e.get("created")), record_text(e))
                            for e in data.get("entries") or [] if isinstance(e, dict) and e.get("id")]
        return list(cache["records"])
    return images


def _examples(memory, query: str, k: int = 12) -> tuple[list[str], list[str]]:
    """Past results close to this prompt (by meaning and words): the liked ones (4-5 stars) and the disliked
    ones (1-2 stars), so the rewrite leans toward what was rated well."""
    if memory is None or not query.strip():
        return [], []
    try:
        hits = memory.search(query, k=k, sources={MEMORY_SOURCE})
    except Exception:  # noqa: BLE001 - no memory is no examples
        return [], []
    liked, disliked = [], []
    for h in hits:
        t = h.get("text") or ""
        if ", 4 stars" in t or ", 5 stars" in t:
            liked.append(t)
        elif ", 1 star" in t or ", 2 stars" in t:
            disliked.append(t)
    return liked[:3], disliked[:3]


@bp.post("/api/images/assist")
def assist():
    b = body()
    fields = {k: str(b.get(k) or "").strip() for k in ("prompt", "negative_prompt", "note", "kind", "addons")}
    if any(len(v) > MAX_FIELD for v in fields.values()):
        return err(f"keep each field under {MAX_FIELD} characters")
    if not fields["note"] and not fields["prompt"]:
        return err("write a rough idea or what should change first")
    user = (f"Kind: {fields['kind'] or 'picture'}\nPrompt: {fields['prompt']}\nNegative prompt: {fields['negative_prompt']}\n"
            f"Add-ons (added after the prompt): {fields['addons'] or 'none'}\n"
            f"Note: {fields['note'] or 'make this prompt clearer and more detailed'}")
    c = ctx()
    a = c.assistant
    liked, disliked = _examples(c.memory, f"{fields['prompt']} {fields['note']}")
    if liked:
        user += "\n\nSimilar results the person rated well (lean toward these):\n" + "\n".join(f"- {t}" for t in liked)
    if disliked:
        user += "\n\nSimilar results the person rated badly (avoid what made these bad):\n" + "\n".join(f"- {t}" for t in disliked)
    try:
        base, model = a.endpoint()  # may start the chat model, like any Assistant question
        reply = first_json(a._complete(base, model, [{"role": "system", "content": SYSTEM}, {"role": "user", "content": user}], 600))
    except AssistantError as exc:
        return err(f"The Assistant isn't ready: {exc}", 409)
    except Exception as exc:  # noqa: BLE001 - the chat model may be down or loading
        return err(f"The Assistant's chat model didn't answer: {exc}. Check Settings → Assistant.", 502)
    if not isinstance(reply, dict) or not isinstance(reply.get("prompt"), str) or not reply["prompt"].strip():
        return err("The Assistant didn't give back a prompt. Try again, or pick a bigger chat model in Settings → Assistant.", 502)
    neg = reply.get("negative_prompt")
    neg = neg.strip() if isinstance(neg, str) and neg.strip() else fields["negative_prompt"]
    a.on_event("assistant", f"rewrote an image prompt with {model}: {fields['note'][:80]}")
    return ok(prompt=reply["prompt"].strip()[:MAX_FIELD], negative_prompt=neg[:MAX_FIELD], model=model,
              examples={"liked": len(liked), "disliked": len(disliked)})
