"""The Images page's helper: the Assistant's chat model writes or fixes an image prompt.

Everything else on the page (/api/images/*) belongs to the engine and passes through engine_proxy."""
from __future__ import annotations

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
    a = ctx().assistant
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
    return ok(prompt=reply["prompt"].strip()[:MAX_FIELD], negative_prompt=neg[:MAX_FIELD], model=model)
