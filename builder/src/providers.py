"""Cloud model providers served next to the local models (Settings -> Providers).

A provider is an OpenAI-compatible server (OpenRouter, OpenAI, Groq, another Argos...) with its API key. You pick
which of its models Argos offers; they appear in /v1/models as ``<provider>/<model>`` (``openrouter/tencent/hy4-flash``)
and a request for one goes to that provider under the model's own name, with the provider's key. Everything a key
rule, a limit, usage per key, the cache and MCP tools in chat do for local models, they do for these. They take no
VRAM, so the scheduler never sees them.
"""
from __future__ import annotations

import json
import re
import time
import urllib.error
import urllib.request
from typing import Optional

KEY = "_providers"
# How the other PCs are used (Cluster page): "pool" = they run argos-node and this Argos picks the PC for each model
# (GPUStack-style); "peers" = each runs its own Argos and its models are listed here as <pc>/<model>, the PC picked
# by name (llama-swap peers-style). Peers are providers with "peer" set; they are only served in "peers" mode.
MODE_KEY = "_cluster_mode"
MODES = ("pool", "peers")
NAME = re.compile(r"^[a-z0-9][a-z0-9_.-]{0,39}$")
_catalog_cache: dict = {}


def clean(d: dict, old: Optional[dict] = None) -> dict:
    name = str(d.get("name") or "").strip().lower()
    if not NAME.match(name):
        raise ValueError("the name is 1-40 lowercase letters, digits, . - or _, e.g. openrouter: it starts each model's name")
    url = str(d.get("url") or "").strip().rstrip("/")
    if not url.startswith(("http://", "https://")):
        raise ValueError("the URL must start with http:// or https://, e.g. https://openrouter.ai/api/v1")
    models = d.get("models") or []
    if isinstance(models, str):
        models = models.replace("\n", ",").split(",")
    key = str(d.get("api_key") or "") or (old or {}).get("api_key", "")
    peer = bool(d.get("peer", (old or {}).get("peer", False)))
    return {"name": name, "url": url, "api_key": key, "enabled": d.get("enabled", True) is not False,
            "models": sorted({str(m).strip() for m in models if str(m).strip()}),
            # a peer (another PC's Argos) offers every model it lists unless models are picked by hand
            "peer": peer, "all_models": bool(d.get("all_models", (old or {}).get("all_models", peer))),
            "label": str(d.get("label") or "").strip()[:60], "prices": clean_prices(d.get("prices"))}


def clean_prices(v) -> dict:
    """{model: [input, output]} dollars per million tokens, set by hand: for a provider whose model list says no
    price, so a key's dollar budget can count it. Also "model: 0.15, 0.60" lines."""
    if isinstance(v, str):
        rows = {}
        for line in v.splitlines():
            m, sep, rest = line.rpartition(":")
            if sep and m.strip():
                rows[m.strip()] = [x.strip() for x in rest.split(",")]
        v = rows
    out = {}
    for m, pr in (v or {}).items() if isinstance(v, dict) else []:
        try:
            a, b = (list(pr) + [0, 0])[:2] if isinstance(pr, (list, tuple)) else (pr, 0)
            a, b = float(a or 0), float(b or 0)
        except (TypeError, ValueError, OverflowError):
            raise ValueError(f"the price of {m} is two numbers: dollars per million tokens in, out") from None
        if not (0 <= a <= 10000 and 0 <= b <= 10000):
            raise ValueError(f"the price of {m} is from 0 to 10,000 dollars per million tokens")
        out[str(m).strip()[:200]] = [a, b]
    return dict(list(out.items())[:500])


_warming: dict = {}


def price(p: dict, model: str) -> Optional[tuple[float, float]]:
    """(input, output) dollars per million tokens for one of a provider's models: set by hand, else from its model
    list (OpenRouter's says). Never waits on the network: an unknown list is fetched in the background for next time."""
    hand = (p.get("prices") or {}).get(model)
    if hand:
        return float(hand[0]), float(hand[1])
    hit = _catalog_cache.get(p["url"])
    if hit:
        for r in hit[1]:
            if r["id"] == model and r.get("prompt_price") is not None:
                return float(r["prompt_price"] or 0), float(r.get("completion_price") or 0)
    if not hit or time.time() - hit[0] > 600:
        if time.time() - _warming.get(p["url"], 0) > 600:
            _warming[p["url"]] = time.time()
            import threading

            def warm():
                try:
                    catalog(p, fresh=True)
                except ValueError:
                    pass
            threading.Thread(target=warm, daemon=True, name="price-list").start()
    return None


def cost(pr: Optional[tuple[float, float]], tokens_in: int, tokens_out: int) -> float:
    if not pr:
        return 0.0
    return round(((tokens_in or 0) * pr[0] + (tokens_out or 0) * pr[1]) / 1e6, 8)


def listed(store) -> list[dict]:
    out = []
    for p in store.get_settings().get(KEY) or []:
        try:
            out.append(clean(p))
        except ValueError:
            continue
    return out


def cluster_mode(store) -> str:
    m = (store.get_settings() or {}).get(MODE_KEY)
    return m if m in MODES else "pool"


def served(store) -> list[dict]:
    """The providers requests may use now: every listed one, except peers outside "peers" mode."""
    peers_on = cluster_mode(store) == "peers"
    return [p for p in listed(store) if peers_on or not p.get("peer")]


_refreshing: dict = {}


def offered(p: dict) -> list[str]:
    """The model names a provider offers: the picked ones, and with ``all_models`` every one in its last model list.
    The list is never fetched here (a request must not wait on another PC): a stale or missing one is fetched in the
    background, at most once a minute."""
    names = set(p["models"])
    if p.get("all_models"):
        hit = _catalog_cache.get(p["url"])
        if hit:
            names.update(r["id"] for r in hit[1])
        if (not hit or time.time() - hit[0] > 60) and time.time() - _refreshing.get(p["url"], 0) > 60:
            _refreshing[p["url"]] = time.time()
            import threading

            def run():
                try:
                    catalog(p, fresh=True)
                except ValueError:
                    pass
            threading.Thread(target=run, daemon=True, name=f"models-{p['name']}").start()
    return sorted(names)


def public(p: dict) -> dict:
    return {**{k: v for k, v in p.items() if k != "api_key"}, "has_key": bool(p.get("api_key"))}


def resolve(model: str, providers: list[dict]) -> Optional[tuple[dict, str]]:
    """(provider, its model name) for ``<provider>/<model>``, when that model is one you picked."""
    name, sep, rest = model.partition("/")
    if not sep:
        return None
    for p in providers:
        if p["enabled"] and p["name"] == name and (rest in p["models"] or (p.get("all_models") and rest in offered(p))):
            return p, rest
    return None


def model_entries(providers: list[dict]) -> list[dict]:
    """The /v1/models rows for every picked model."""
    out = []
    for p in providers:
        if not p["enabled"]:
            continue
        for m in offered(p):
            meta = {"provider": p["name"], "peer": True, "machine": p["name"]} if p.get("peer") else {"provider": p["name"], "cloud": True}
            out.append({"id": f"{p['name']}/{m}", "object": "model", "created": 0, "owned_by": p["name"],
                        "meta": {"argos": meta}})
    return out


def catalog(p: dict, fresh: bool = False) -> list[dict]:
    """Every model the provider offers (GET <url>/models), cached for ten minutes: [{id, name, context, prompt_price,
    completion_price, tools}]. Prices are per million tokens when the provider says (OpenRouter does)."""
    hit = _catalog_cache.get(p["url"])
    if hit and not fresh and time.time() - hit[0] < 600:
        return hit[1]
    headers = {"Accept": "application/json"}
    if p.get("api_key"):
        headers["Authorization"] = f"Bearer {p['api_key']}"
    req = urllib.request.Request(p["url"] + "/models", headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=30) as resp:  # noqa: S310 - a URL the user set
            data = json.loads(resp.read())
    except urllib.error.HTTPError as exc:
        raise ValueError(f"{p['name']} answered {exc.code}: {exc.read()[:200].decode('utf-8', 'replace')}") from exc
    except (urllib.error.URLError, OSError, ValueError) as exc:
        raise ValueError(f"could not reach {p['url']}: {getattr(exc, 'reason', exc)}") from exc
    rows = []
    for m in data.get("data") or data.get("models") or []:
        if not isinstance(m, dict) or not m.get("id"):
            continue
        price = m.get("pricing") or {}

        def per_m(v):
            try:
                return round(float(v) * 1e6, 4)
            except (TypeError, ValueError):
                return None
        rows.append({"id": m["id"], "name": m.get("name") or m["id"],
                     "context": m.get("context_length") or (m.get("top_provider") or {}).get("context_length"),
                     "prompt_price": per_m(price.get("prompt")), "completion_price": per_m(price.get("completion")),
                     "tools": "tools" in (m.get("supported_parameters") or [])})
    rows.sort(key=lambda r: r["id"])
    _catalog_cache[p["url"]] = (time.time(), rows)
    return rows


def warm_prices(providers_list: list[dict]) -> None:
    """Fetch the model lists (with their prices) of these providers in the background now, so the first requests
    to a model priced only by its list are counted and checked against budgets."""
    import threading

    def run():
        for p in providers_list:
            if not p.get("enabled", True):
                continue
            _warming[p["url"]] = time.time()
            try:
                catalog(p, fresh=True)
            except ValueError:
                pass
    threading.Thread(target=run, daemon=True, name="price-lists").start()
