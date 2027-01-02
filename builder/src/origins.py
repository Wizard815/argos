"""Where a model's file came from (who published it, and its page), and what sort of version it is.

Nothing here changes a file. What is known for certain (the Hugging Face cache folder, a download Argos made, a file
matched against the repo, what you typed) is kept apart from what is only a guess (the file's own header saying who
quantized it).
"""
from __future__ import annotations

import functools
import os
import re
from typing import Optional

from .downloader import REPO_ID, DownloadError
from .gguf import read_origin_hints

#: settings key: {model_id: {"repo", "owner", "how", "detail", "size"}}
ORIGINS_KEY = "_model_origins"

_SHARD = re.compile(r"-\d{5}-of-\d{5}(?=\.gguf$)", re.IGNORECASE)
_CACHE = re.compile(r"(?:^|/)models--([^/]+?)--([^/]+)(?:/|$)")
_MIRRORED = ("unsloth", "bartowski", "ggml-org", "mradermacher")
_QUANT_TAIL = re.compile(r"[-._](?:UD[-_])?(?:I?Q\d[\w]*|PQ\d[\w]*|BF16|F16|F32)(?:[-_]noBF16)?(?:-[\d.]+GiB)?$", re.IGNORECASE)


def page_url(repo: str, endpoint: str = "") -> str:
    return f"{(endpoint or 'https://huggingface.co').rstrip('/')}/{repo}" if repo else ""


def _origin(repo: str, how: str, detail: str, owner: str = "") -> dict:
    return {"repo": repo, "owner": owner or (repo.split("/")[0] if repo else ""), "how": how, "detail": detail}


def parse_entry(text: str) -> Optional[dict]:
    """What someone typed: a Hugging Face link, ``owner/name``, or only an owner. None for something else."""
    t = re.sub(r"^https?://[^/]+/", "", (text or "").strip()).strip("/")
    t = "/".join(t.split("/")[:2])
    if not t:
        return None
    if REPO_ID.match(t):
        return _origin(t, "hand", "you set this")
    if re.fullmatch(r"[\w][\w .-]{0,80}", t):
        return _origin("", "hand", "you set this", owner=t)
    return None


def cache_repo(path: str) -> str:
    """``org/name`` from a Hugging Face cache path (``models--org--name/snapshots/...``), else ""."""
    m = _CACHE.search(path.replace(os.sep, "/"))
    return f"{m.group(1)}/{m.group(2)}" if m else ""


def download_repo(path: str, downloads: list[dict]) -> str:
    """The repo of a download Argos made that saved this file, else ""."""
    want = os.path.normpath(path)
    for job in downloads:  # newest first
        dest = job.get("dest") or ""
        for f in job.get("files") or []:
            name = f.get("save_as") or f.get("name") or ""
            if job.get("status") == "done" and os.path.normpath(os.path.join(dest, name)) == want:
                return job.get("repo") or ""
    return ""


def download_note(path: str, models_dir: str) -> tuple[str, str]:
    """(commit, sha256) ``hf download`` noted beside a file it fetched (``.cache/huggingface/download/...metadata``),
    or two empty strings."""
    top = os.path.normpath(models_dir)
    folder = os.path.dirname(os.path.normpath(path))
    while folder.startswith(top):
        meta = os.path.join(folder, ".cache", "huggingface", "download", os.path.relpath(path, folder) + ".metadata")
        try:
            with open(meta, encoding="utf-8") as fh:
                lines = fh.read(4096).split("\n")
            if len(lines) > 1 and re.fullmatch(r"[0-9a-f]{64}", lines[1].strip()):
                return lines[0].strip(), lines[1].strip()
        except OSError:
            pass
        if folder == top:
            break
        folder = os.path.dirname(folder)
    return "", ""


def folder_commits(model: dict, models_dir: str) -> list[str]:
    """The commits of everything ``hf download`` fetched into the model's top folder: where its neighbours came from."""
    top = (model.get("dir") or ".").replace(os.sep, "/").split("/")[0]
    if top == ".":
        return []  # loose files at the top of the models folder have nothing to do with each other
    found: dict[str, None] = {}
    for root, _dirs, files in os.walk(os.path.join(models_dir, top, ".cache", "huggingface", "download")):
        for f in sorted(files):
            if f.endswith(".gguf.metadata"):
                try:
                    with open(os.path.join(root, f), encoding="utf-8") as fh:
                        commit = fh.readline().strip()
                except OSError:
                    continue
                if re.fullmatch(r"[0-9a-f]{40}", commit):
                    found[commit] = None
    return list(found)[:3]


def _plain(text: str) -> str:
    return re.sub(r"[^a-z0-9]", "", (text or "").lower())


def version_tags(model: dict, repo: str, base: str) -> list[str]:
    """What sets this file apart from others with nearly the same name."""
    text = f"{model.get('path', '')} {repo}".lower()
    tags = []
    if re.search(r"abliterat|heretic", text):
        tags.append("abliterated")
    if re.search(r"uncensor|[-_]uncen[-_]", text):
        tags.append("uncensored")
    if re.search(r"gsq|[-_]rco[-_.]", text):
        tags.append("GSQ-RCO quant")
    if re.search(r"dflash|[-_/]draft[-_]", text):
        tags.append("draft model")
    elif model.get("kind") == "mtp" or model.get("mtp_head") or re.search(r"[-_]mtp([-_./]|$)", text):
        tags.append("has MTP")
    if base:
        name = re.sub(r"[-_](it|base|instruct)$", "", base.split("/")[-1], flags=re.IGNORECASE)
        if _plain(name) and _plain(name) not in _plain(os.path.basename(model.get("path", ""))):
            tags.insert(0, "fine-tune")
    if not [t for t in tags if t != "has MTP"]:
        tags.insert(0, "standard")
    return tags


@functools.lru_cache(maxsize=512)
def _hints(path: str, mtime: float) -> dict:
    """The header read once per file: the model list is asked for often."""
    return read_origin_hints(path)


def describe(model: dict, models_dir: str, downloads: list[dict], saved: dict, endpoint: str = "") -> dict:
    """The model's ``origin`` and ``tags``, from what is on this machine. No network."""
    path = model.get("path") or ""
    hints = {} if model.get("remote") or model.get("listed_only") else _hints(path, model.get("mtime") or 0)
    base = hints.get("base_repo") or ""
    mine = saved.get(model.get("id")) or {}
    got = None
    if mine.get("how") == "hand":
        got = _origin(mine.get("repo", ""), "hand", "you set this", owner=mine.get("owner", ""))
    elif cache_repo(path):
        got = _origin(cache_repo(path), "cache", "from the folder it is in (Hugging Face cache)")
    elif download_repo(path, downloads):
        got = _origin(download_repo(path, downloads), "downloaded", "Argos downloaded it")
    elif mine.get("how") in ("matched", "likely") and mine.get("size") == model.get("size"):
        got = _origin(mine.get("repo", ""), mine["how"], mine.get("detail", ""))
    elif hints.get("source_repo"):
        got = _origin(hints["source_repo"], "file", "the file's header names this page as its source")
    elif hints.get("quantized_by"):
        got = _origin("", "guess", "the file's header says who quantized it; no page", owner=hints["quantized_by"])
    got = got or _origin("", "unknown", "nothing on this machine says")
    got["url"] = page_url(got["repo"], endpoint)
    got["base"] = base if base.lower() != got["repo"].lower() else ""
    got["base_url"] = page_url(got["base"], endpoint)
    return {**model, "origin": got, "tags": version_tags(model, got["repo"], base)}


# ----- looking it up on Hugging Face ---------------------------------------

def _queries(model: dict) -> list[str]:
    stem = re.sub(r"\.gguf$", "", _SHARD.sub("", os.path.basename(model.get("path") or "")), flags=re.IGNORECASE)
    stem = _QUANT_TAIL.sub("", stem)
    top = (model.get("dir") or ".").replace(os.sep, "/").split("/")[0]
    names = [re.sub(r"[-_]gguf([-_].*)?$", "", top, flags=re.IGNORECASE) if top != "." else "", stem]
    return list(dict.fromkeys(n for n in names if len(n) >= 4))


def candidates(client, model: dict, hints: dict, limit: int = 12) -> list[str]:
    """Repos that might hold this file, likeliest first."""
    queries = _queries(model)
    out = [hints["source_repo"]] if hints.get("source_repo") else []
    who = re.sub(r"\s+", "", hints.get("quantized_by") or "").lower()
    if re.fullmatch(r"[\w.-]+", who):
        out += [f"{who}/{q}-GGUF" for q in queries]
    found = []
    for q in queries:
        found += [r["id"] for r in client.search(q, limit=20) if r.get("id")]
    wanted = {_plain(q) for q in queries}
    exact = [r for r in found if _plain(re.sub(r"[-_]gguf$", "", r.split("/")[-1], flags=re.IGNORECASE)) in wanted]
    return list(dict.fromkeys(out + exact + found))[:limit]


def match(model: dict, sha: str, files: list[dict]) -> Optional[tuple[int, str]]:
    """How surely a repo's files include this one: (rank, words), or None."""
    name = os.path.basename(model.get("path") or "").lower()
    # the size on disk of the first part (a split model's ``size`` is all of them)
    size = model.get("first_size") or model.get("size") or 0
    best = None
    for f in files:
        inside = (f.get("name") or "").lower().split("/")
        if sha and f.get("sha256") == sha:
            return 3, "the checksum matches"
        if sha and f.get("sha256"):
            continue  # the checksum says it is not this file
        # a folder named after another publisher is their copy of someone else's files, not where this is from
        if not size or f.get("size") != size or (len(inside) > 1 and inside[0] in _MIRRORED):
            continue
        got = (2, "same name and exact size") if inside[-1] == name else (1, "same exact size, another file name")
        best = got if best is None or got[0] > best[0] else best
    return best


def look_up(client, model: dict, models_dir: str, seen: Optional[dict] = None) -> Optional[dict]:
    """The repo on Hugging Face this file came from, as a record to keep, or None. ``how`` is "matched" when it is
    proven (a download record or a checksum) and "likely" when only the name and size say so. ``seen`` caches what was
    asked between models."""
    path = model.get("path") or ""
    local = not model.get("remote")
    hints = read_origin_hints(path) if local else {}
    commit, sha = download_note(path, models_dir) if local else ("", "")
    if local:
        try:
            model = {**model, "first_size": os.path.getsize(path)}
        except OSError:
            pass
    seen = {} if seen is None else seen
    repos = candidates(client, model, hints)

    def kept(repo: str, how: str, detail: str) -> dict:
        return {"repo": repo, "owner": repo.split("/")[0], "how": how, "detail": detail, "size": model.get("size")}

    def has(repo: str, c: str) -> bool:
        if (repo, c) not in seen:
            seen[(repo, c)] = client.has_commit(repo, c)
        return seen[(repo, c)]

    # 1. what hf download wrote down: only the repo it came from has that commit
    for c, words in [(commit, "its download record")] if commit else [
            (c, "the download record of files beside it") for c in (folder_commits(model, models_dir) if local else [])]:
        for repo in repos:
            if has(repo, c):
                return kept(repo, "matched" if commit else "likely", f"{words} points here")
    # 2. the same file in a repo
    best: list[tuple[int, str, str]] = []
    said = _plain(hints.get("quantized_by", ""))
    for repo in repos:
        if repo not in seen:
            try:
                seen[repo] = client.repo(repo).get("all") or []
            except DownloadError:
                seen[repo] = []
        got = match(model, sha, seen[repo])
        # abliterated and plain quants of one model are the same size: never against what the header says
        if got and (got[0] == 3 or not said or said == _plain(repo.split("/")[0])):
            best.append((got[0], got[1], repo))
            if got[0] == 3:
                break
    if not best:
        return None
    rank = max(b[0] for b in best)
    top = [b for b in best if b[0] == rank]
    _, words, repo = top[0]
    if len(top) > 1:
        words += f" ({len(top) - 1} more repo{'s' if len(top) > 2 else ''} match too)"
    return kept(repo, "matched" if rank == 3 else "likely", words)
