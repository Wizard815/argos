"""The assistant's memory: the database as short texts, searchable by meaning.

Every useful row (events, notes, presets, benchmarks, loads, per-model speed summaries,
new settings, and Odysseus' Brain when connected) becomes one short text in
``memory_records``. When an embedding model is set, each text gets a vector from any
OpenAI-compatible ``/v1/embeddings`` endpoint (normally the engine serving nomic-embed),
stored as float32 in SQLite.

A question is answered from the records closest to it: vector similarity and keyword
match are combined with reciprocal-rank fusion, so exact names (a model id, "turbov3")
are found even when the embedding model blurs them, and everything still works by
keyword alone when no embedding model is configured.
"""
from __future__ import annotations

import array
import hashlib
import json
import math
import re
import threading
import time
import urllib.error
import urllib.request
from datetime import datetime
from typing import Any, Callable, Iterable, Optional

from .db import Store
from .compare import change_lines_from
from .model_perf import model_perf

try:  # optional: makes search over many records fast
    import numpy as _np
except ImportError:  # pragma: no cover - the pure-Python path is tested instead
    _np = None

MAX_TEXT = 1200
RRF_K = 60
TOKEN = re.compile(r"[a-z0-9][a-z0-9_.\-]+")



class EmbedBursts:
    """When the background embedding runs: in bursts, never while a model is working.

    Once when Argos starts, and once each time things go quiet: when no model has had a request for
    ``quiet_s`` (a minute). A model reading a long prompt or writing an answer is not slowed by it, and an embedder
    that is not needed is not kept busy; the records that came in during the busy spell wait for the next quiet.
    """

    def __init__(self, quiet_s: float = 60.0):
        self.quiet_s = quiet_s
        self.started = False      # the burst at start has run
        self.quiet_since: Optional[float] = None
        self.done_this_quiet = False

    def due(self, now: float, busy: bool) -> bool:
        if busy:
            self.quiet_since, self.done_this_quiet = None, False
            return False
        if not self.started:
            self.started = self.done_this_quiet = True
            self.quiet_since = now
            return True
        if self.quiet_since is None:
            self.quiet_since = now
        if not self.done_this_quiet and now - self.quiet_since >= self.quiet_s:
            self.done_this_quiet = True
            return True
        return False

class MemoryError_(Exception):
    pass


def _day(ts: float) -> str:
    return datetime.fromtimestamp(ts).strftime("%Y-%m-%d %H:%M")


def _vec_bytes(v: list[float]) -> bytes:
    n = math.sqrt(sum(x * x for x in v)) or 1.0
    return array.array("f", (x / n for x in v)).tobytes()


def _vec(blob: bytes) -> array.array:
    a = array.array("f")
    a.frombytes(blob)
    return a


def tokens(text: str) -> list[str]:
    return TOKEN.findall(text.lower())


# records embedded on the way into a search: the ones changed since the last search, bounded
SEARCH_EMBED_BUDGET = 32
# a record whose numbers move (a model's speeds, a load still open) keeps its vector when it changes; a burst
# embeds it again once that vector is this old, so its meaning stays close without re-embedding on every request
STALE_S = 30 * 60
# a burst starts an embedder that is not loaded only for this many new records: a few events now and then are
# not worth a load, and loading it for them kept its idle timer from ever running out
BURST_MIN_NEW = 25
# the speed and per-model config records come from reading every model's request history (model_perf); the
# background tick, every 15 seconds, reuses them for this long instead of reading it all again each time
DERIVED_TTL_S = 10 * 60
EMBED_WHEN = ("auto", "quiet", "search")


class Memory:
    def __init__(self, store: Store, settings: Callable[[], dict], on_event: Callable[..., None]):
        self.store = store
        self.settings = settings  # -> {"memory": {...}, "integrations": {...}}
        self.on_event = on_event
        self._lock = threading.Lock()
        self._matrix: Optional[tuple] = None  # (stamp, ids, numpy matrix) cache for vector search
        self.last_error = ""
        self.last_used = 0.0  # when the embedding model last answered, for unloading it when idle
        self.extra_sources: list[Callable[[], Iterable[tuple]]] = []  # e.g. Odysseus' Brain
        self.pick: Optional[Callable[[], str]] = None  # which embedding model to use now (Assistant.pick)
        # what the embedding model is doing, for the Schedule page: {"why", "texts", "since"} while it works
        self.activity: dict = {"now": None, "last": None}
        self._why = ""
        self._derived: Optional[tuple[float, list]] = None  # (when, records) for the background tick
        # embedding takes its own lock, so a long catch-up never holds up the 15-second tick (which only needs _lock)
        self._embed_lock = threading.Lock()
        self._migrate_vectors()

    # ----- configuration ---------------------------------------------------------------
    def config(self) -> dict:
        s = self.settings()
        m = dict(s.get("memory") or {})
        if not m.get("endpoint") and s["integrations"].get("engine_url"):
            m["endpoint"] = s["integrations"]["engine_url"].rstrip("/") + "/v1"
        if self.pick is not None:  # the GPU model, or its CPU alternative when the GPUs are full
            try:
                m["model"] = self.pick() or m.get("model") or ""
            except Exception:  # noqa: BLE001 - the model set
                pass
        return m

    def vector_key(self) -> str:
        """What a vector is filed under: the model, not the profile (<model>--<label>). Two profiles of one
        embedding model, one on a GPU and one on the CPU, make the same vectors, so switching between them
        re-embeds nothing."""
        return (self.config().get("model") or "").split("--", 1)[0]

    _MISSING = "NOT EXISTS (SELECT 1 FROM memory_vectors v WHERE v.record_id = memory_records.id AND v.model = ?)"

    def _migrate_vectors(self) -> int:
        """Vectors an older version kept on memory_records itself (one per record, lost when the model changed)
        move to memory_vectors under their model's key, and the old copy is cleared."""
        moved = 0
        try:
            while True:
                rows = self.store._q("SELECT id, model, dims, vector, indexed_at, ts FROM memory_records "
                                     "WHERE vector IS NOT NULL LIMIT 500")
                if not rows:
                    break
                for r in rows:
                    key = (r["model"] or "").split("--", 1)[0]
                    if key and r["dims"]:
                        self.store._x("INSERT INTO memory_vectors (record_id, model, dims, vector, indexed_at) VALUES (?,?,?,?,?) "
                                      "ON CONFLICT (record_id, model) DO NOTHING",
                                      (r["id"], key, r["dims"], r["vector"], r["indexed_at"] or r["ts"] or 0.0), commit=False)
                        moved += 1
                    self.store._x("UPDATE memory_records SET vector=NULL, model='', dims=0 WHERE id=?", (r["id"],), commit=False)
                self.store.commit()
        except Exception:  # noqa: BLE001 - an old database with no such columns: nothing to move
            self.store.rollback()
        return moved

    def vectors_on(self) -> bool:
        c = self.config()
        # "links" (the link graph) and "words" need no embedding model, which then never runs
        return bool(c.get("enabled") and (c.get("search_by") or "embed") == "embed" and c.get("endpoint") and c.get("model"))

    def embed_when(self) -> str:
        """When records are embedded: "auto" (a CPU embedder in downtime, and what a search still needs),
        "quiet" (only in downtime, on the GPU or the CPU; a search embeds just its question) or "search"
        (only when a search needs them)."""
        c = self.config()
        when = str(c.get("embed_when") or "").strip()
        if when in EMBED_WHEN:
            return when
        return "auto" if c.get("background", True) else "search"

    def waiting(self) -> int:
        """Records with no vector from the embedding model in use."""
        return self.store._q(f"SELECT COUNT(*) AS n FROM memory_records WHERE {self._MISSING}", (self.vector_key(),))[0]["n"] or 0

    def burst(self, budget: int = 512, step: int = 64, loaded: bool = True) -> int:
        """Embed what waits, in steps, until it is done or ``budget`` is reached: new records first, then the
        ones whose numbers moved since their vector was made more than STALE_S ago.

        ``loaded``: whether the embedding model is loaded now. When it is not, a burst starts it only for
        BURST_MIN_NEW new records or more, and never just to refresh moved numbers, so an unused embedder is
        left to unload on its idle timer instead of being started again every quiet minute."""
        if not loaded and (not self.vectors_on() or self.waiting() < BURST_MIN_NEW):
            return 0
        done = 0
        while done < budget and self.vectors_on():
            with self._embed_lock:
                n = self._embed_pending(min(step, budget - done), why="in downtime")
                if not n and loaded:
                    n = self._embed_stale(min(step, budget - done))
            if not n:
                break
            done += n
            self._matrix = None
        return done

    # ----- what gets remembered ----------------------------------------------------------
    def collect(self, fresh: bool = True) -> list[tuple[str, str, float, str]]:
        """(source, key, ts, text) for everything worth remembering.

        ``fresh=False`` (the background tick) reuses the speed and config records for DERIVED_TTL_S: building
        them reads every model's request history, and doing that every 15 seconds was most of what the
        database spent its CPU on."""
        st, out = self.store, []
        for e in st.list_events(limit=5000):
            out.append(("event", str(e["id"]), e["ts"], f"{_day(e['ts'])} {e['level']} {e['kind']}: {e['message']}"))
        for n in st.list_notes():
            out.append(("note", str(n["id"]), n["updated_at"], f"Note “{n['title'] or 'untitled'}” ({_day(n['updated_at'])}): {n['body']}"))
        for p in st.list_profiles():
            out.append(("preset", p["profile_id"], p.get("updated_at") or 0,
                        f"Preset “{p['name']}” for {p.get('model_id') or p.get('base_model')}: {p['launch_command']}"))
        for r in st.list_runs(limit=5000):
            out.append(("benchmark", r["run_id"], r["created_at"],
                        f"Benchmark {_day(r['created_at'])} {r.get('model_id') or r['base_model']}: {r.get('tokens_per_second') or 0:.1f} t/s gen, "
                        f"{r.get('prompt_per_second') or 0:.0f} t/s prompt, ctx {r.get('n_ctx') or '?'}, kv {r.get('cache_type_k') or 'f16'}; "
                        f"command: {r['launch_command'][:400]}"))
        for s in st.list_sessions(limit=5000):
            gpus = ",".join(s["gpus"]) or "?"
            end = "still loaded" if s["open"] else f"until {_day(s['ended_at'])}"
            out.append(("load", str(s["id"]), s["started_at"],
                        f"Load {_day(s['started_at'])} {end}: {s['model_id']} on GPU {gpus}, quant {s['quant'] or '?'}, ctx {s['ctx'] or '?'}, "
                        f"kv {s['cache_k'] or 'f16'}/{s['cache_v'] or 'f16'}, split {s['split_mode'] or 'default'}, spec {s['spec_type'] or 'none'}, "
                        f"np {s['parallel'] or 'default'}, VRAM {s['measured_gib'] or s['size_gib'] or '?'} GiB"))
        for t in st.list_traits():
            out.append(("setting", str(t["id"]), t["last_seen"],
                        f"Setting {t['kind']} {t['value']}: {t['status']}, used {t['count']} times, first seen {_day(t['first_seen'])}"
                        + (f", same as {t['canonical']}" if t["canonical"] else "") + (f". Note: {t['note']}" if t["note"] else "")))
        out.extend(self._derived_records(fresh))
        for source in self.extra_sources:
            try:
                out.extend(source())
            except Exception as exc:  # noqa: BLE001 - an outside source must not break the rest
                self.last_error = f"{getattr(source, '__name__', 'source')}: {exc}"
        return [(s, k, ts or 0.0, text[:MAX_TEXT]) for s, k, ts, text in out if text.strip()]

    def _derived_records(self, fresh: bool) -> list[tuple[str, str, float, str]]:
        """The records computed from the request history: 30-day speeds per model, and each model's configs."""
        now = time.time()
        cached = self._derived
        if not fresh and cached is not None and now - cached[0] < DERIVED_TTL_S:
            return list(cached[1])
        out: list[tuple[str, str, float, str]] = []
        for r in self.store.request_stats(now - 30 * 86400):
            out.append(("speed", r["model"] or "?", r["last_ts"] or now,
                        f"Speed last 30 days for {r['model']}: {r['requests']} requests, generation {r['tg_avg'] or 0:.1f} t/s avg "
                        f"(max {r['tg_max'] or 0:.1f}), prompt {r['pp_avg'] or 0:.0f} t/s avg, {r['errors']} errors"))
        out.extend(self._model_records())
        self._derived = (now, out)
        return list(out)

    def _model_records(self) -> list[tuple[str, str, float, str]]:
        """One record per model ever seen, and one per launch config that has measured speeds."""
        out: list[tuple[str, str, float, str]] = []
        for m in self.store.list_models_seen():
            extra = m.get("extra") or {}
            bits = [f"Model {m['model_id']}", f"kind {m['kind'] or 'llm'}", f"arch {m['arch'] or '?'}", f"quant {m['quant'] or '?'}"]
            if m.get("size_bytes"):
                bits.append(f"{m['size_bytes'] / 2**30:.1f} GiB")
            for k in ("params", "context_length", "experts", "n_layers"):
                if extra.get(k):
                    bits.append(f"{k} {extra[k]}")
            bits.append("loaded now" if m.get("present") else "not on disk")
            out.append(("model", m["model_id"], m["last_seen"], ", ".join(bits)))
            try:
                perf = model_perf(self.store, m["model_id"], days=180)
            except Exception:  # noqa: BLE001 - one odd model must not stop the rest
                continue
            for c in perf["configs"]:
                dec, pre = c["decode"].get("median"), c["prefill"].get("median")
                if not (dec or pre):
                    continue
                st = c.get("settings") or {}
                flags = " ".join(f"--{k}" + ("" if v is True else f" {v}") for k, v in sorted(st.items()) if not k.isupper() and k != "model")
                env = " ".join(f"{k}={v}" for k, v in sorted(st.items()) if k.isupper())
                out.append(("config", f"{m['model_id']}|{c['id']}", c.get("last_used") or m["last_seen"],
                            f"Config of {m['model_id']} ({m['quant'] or '?'}, {m['arch'] or '?'}): {c['label']}. "
                            f"Flags: {flags or 'defaults'}. Env: {env or 'none'}. "
                            f"Decode {dec or 0:.1f} t/s, prefill {pre or 0:.0f} t/s over {c['requests'] + c['benchmarks']} samples, "
                            f"VRAM {c.get('vram_gib') or '?'} GiB, peak {c.get('concurrency_max') or 1} at once"))
            # what each small change did, next to the config used most (e.g. "ctx-size 32768→65536; decode 62→58 t/s")
            for i, line in enumerate(change_lines_from(m["model_id"], perf["configs"], limit=8)):
                out.append(("change", f"{m['model_id']}|{i}", m["last_seen"], "Change: " + line))
        return out

    # ----- keeping it current ------------------------------------------------------------
    # Records that, once written, stay as they are: worth embedding as they come in. The others (speeds, configs,
    # loads still open, settings' counts, the model list) change with every request, so embedding them in the
    # background re-embeds the same records again and again; they are embedded when a search needs them.
    STABLE_SOURCES = ("event", "note", "preset", "benchmark", "checklist", "autotune", "autotune-run", "odysseus-brain", "image")

    def sync(self, budget: int = 64, embed: bool = True, stable_only: bool = False, fresh: bool = True) -> dict:
        """Add new and changed records, drop ones that are gone, and embed up to ``budget`` texts.

        The background tick passes ``embed=False``: records change all the time (every request moves a speed
        record), so embedding them on every tick kept the embedding model busy forever - its own requests
        changed the records it then had to embed again, and it was never idle long enough to unload. Pending
        records are embedded when memory is searched instead, which needs the model anyway."""
        with self._lock:
            current = self.collect(fresh=fresh)
            seen = {(s, k) for s, k, _, _ in current}
            have = {(r["source"], r["key"]): r for r in self.store._q("SELECT id, source, key, hash FROM memory_records")}
            added = changed = 0
            touched: list[tuple[str, str]] = []
            try:
                for s, k, ts, text in current:
                    h = hashlib.sha1(text.encode()).hexdigest()
                    row = have.get((s, k))
                    if row is None:
                        self.store._x("INSERT INTO memory_records (source, key, ts, text, hash) VALUES (?,?,?,?,?)",
                                      (s, k, ts, text, h), commit=False)
                        added += 1
                        touched.append((s, k))
                    elif row["hash"] != h and s in self.STABLE_SOURCES:
                        self.store._x("UPDATE memory_records SET ts=?, text=?, hash=? WHERE id=?",
                                      (ts, text, h, row["id"]), commit=False)
                        # the text itself changed: no model's vector of it is right any more
                        self.store._x("DELETE FROM memory_vectors WHERE record_id=?", (row["id"],), commit=False)
                        changed += 1
                        touched.append((s, k))
                    elif row["hash"] != h:
                        # its numbers moved: the vector it has still says what it is about, so it is kept (no
                        # re-embedding on every request); a burst refreshes it once it is STALE_S old
                        self.store._x("UPDATE memory_records SET ts=?, text=?, hash=? WHERE id=?",
                                      (ts, text, h, row["id"]), commit=False)
                        changed += 1
                        touched.append((s, k))
                # events are never edited or deleted: one older than the newest ones collect() reads is still a
                # true record, not a gone one (dropping it was how the memory forgot anything past 5000 events)
                oldest_event = min((int(k) for s, k, _, _ in current if s == "event" and k.isdigit()), default=None)
                gone = [r["id"] for key, r in have.items() if key not in seen
                        and not (key[0] == "event" and oldest_event is not None and key[1].isdigit() and int(key[1]) < oldest_event)]
                for rid in gone:
                    self.store._x("DELETE FROM memory_records WHERE id=?", (rid,), commit=False)
                    self.store._x("DELETE FROM memory_links WHERE record_id=?", (rid,), commit=False)
                    self.store._x("DELETE FROM memory_vectors WHERE record_id=?", (rid,), commit=False)
                # one commit for the pass, not one per record: every request moves a speed record, and a
                # commit each was a disk flush each, every 15 seconds
                self.store.commit()
            except BaseException:
                self.store.rollback()  # never leave the pass's writes open: that is a transaction held for good
                raise
            if self.links_on():
                if not self.store._q("SELECT 1 AS x FROM memory_links LIMIT 1"):
                    self.relink()  # a first run, or links just turned on: link every record
                elif touched:
                    ids = [r["id"] for r in self.store._q("SELECT id, source, key FROM memory_records") if (r["source"], r["key"]) in set(touched)]
                    self._relink(ids)
        embedded = 0
        if embed and budget > 0 and self.vectors_on():
            # in steps, outside the records' lock: the tick and the assistant's searches go on meanwhile
            while embedded < budget:
                with self._embed_lock:
                    n = self._embed_pending(min(64, budget - embedded), self.STABLE_SOURCES if stable_only else None,
                                            why="to catch up")
                if not n:
                    break
                embedded += n
        if added or changed or gone or embedded:
            self._matrix = None
        return {"added": added, "changed": changed, "removed": len(gone), "embedded": embedded}

    # ----- the link graph (memory_links): records joined by what they share, no model needed ----------------
    def links_on(self) -> bool:
        c = self.config()
        by = c.get("search_by") or "embed"
        return bool(c.get("enabled") and by != "words" and (c.get("links", True) or by == "links"))

    def _models(self) -> list[str]:
        try:
            return [m["model_id"] for m in self.store.list_models_seen() if m.get("model_id")]
        except Exception:  # noqa: BLE001
            return []

    def _query_models(self) -> list[str]:
        """Models a question may name: the ones Argos has seen, and the ones the records name."""
        linked = [r["entity"][6:] for r in self.store._q("SELECT DISTINCT entity FROM memory_links WHERE entity LIKE 'model:%'")]
        return sorted(set(self._models()) | set(linked))

    def _relink(self, ids: list[int]) -> int:
        """Work out the links of these records again."""
        from .memory_links import entities
        if not ids:
            return 0
        models = self._models()
        n = 0
        for i in range(0, len(ids), 500):
            chunk = ids[i:i + 500]
            marks = ", ".join("?" * len(chunk))
            rows = self.store._q(f"SELECT id, text, ts FROM memory_records WHERE id IN ({marks})", chunk)
            self.store._x(f"DELETE FROM memory_links WHERE record_id IN ({marks})", chunk)
            for r in rows:
                for e in entities(r["text"], r["ts"], models):
                    self.store._x("INSERT INTO memory_links (record_id, entity) VALUES (?, ?)", (r["id"], e), commit=False)
                    n += 1
            self.store._x("SELECT 1")  # commit the chunk
        return n

    def relink(self) -> int:
        """Link every record again (a model list that grew, or links just turned on)."""
        return self._relink([r["id"] for r in self.store._q("SELECT id FROM memory_records")])

    def _link_rank(self, wanted: set[str], exclude: Optional[int] = None, allowed: Optional[set[int]] = None):
        from .memory_links import rank
        if not wanted:
            return []
        marks = ", ".join("?" * len(wanted))
        rows = self.store._q(f"SELECT record_id, entity FROM memory_links WHERE entity IN ({marks})", tuple(wanted))
        df = {r["entity"]: r["n"] for r in self.store._q(
            f"SELECT entity, COUNT(*) AS n FROM memory_links WHERE entity IN ({marks}) GROUP BY entity", tuple(wanted))}
        total = (self.store._q("SELECT COUNT(*) AS n FROM memory_records")[0]["n"]) or 1
        links = [(r["record_id"], r["entity"]) for r in rows if allowed is None or r["record_id"] in allowed]
        return rank(wanted, links, df, total, exclude)

    def linked(self, query: str = "", source: str = "", key: str = "", k: int = 8,
               sources: Optional[set[str]] = None) -> dict:
        """Records like a question, or like one stored record, by the links alone: what they share, the rarer the
        more it counts. The API's "similar" with no model to run."""
        from .memory_links import entities, query_entities
        exclude = None
        if source and key:
            rec = self.store._q("SELECT id, text, ts FROM memory_records WHERE source=? AND key=?", (source, key))
            if not rec:
                return {"entities": [], "results": []}
            exclude = rec[0]["id"]
            wanted = {e for e in entities(rec[0]["text"], None, self._models())}
        else:
            wanted = query_entities(query, self._query_models())
        rows = {r["id"]: r for r in self.store._q("SELECT id, source, key, ts, text FROM memory_records")
                if not sources or r["source"] in sources}
        ranked = self._link_rank(wanted, exclude, set(rows))[:k]
        return {"entities": sorted(wanted), "results": [{**rows[rid], "score": round(s, 3), "shared": shared}
                                                        for rid, s, shared in ranked]}

    def _embed_pending(self, budget: int, sources: Optional[tuple] = None, why: str = "for a search") -> int:
        only = f" AND source IN ({', '.join('?' * len(sources))})" if sources else ""
        rows = self.store._q(f"SELECT id, text FROM memory_records WHERE {self._MISSING}{only} ORDER BY ts DESC LIMIT ?",
                             (self.vector_key(), *(sources or ()), budget))
        return self._embed_rows(rows, why)

    def _embed_stale(self, budget: int) -> int:
        """Records whose numbers moved since their vector was made, at least STALE_S ago."""
        rows = self.store._q("SELECT r.id, r.text FROM memory_records r JOIN memory_vectors v ON v.record_id = r.id AND v.model = ? "
                             "WHERE v.indexed_at < r.ts AND v.indexed_at < ? ORDER BY v.indexed_at LIMIT ?",
                             (self.vector_key(), time.time() - STALE_S, budget))
        return self._embed_rows(rows, "in downtime, refreshing records whose numbers moved")

    def _embed_rows(self, rows: list, why: str) -> int:
        c = self.config()
        model = self.vector_key()
        done, batch = 0, max(1, int(c.get("batch") or 16))
        for i in range(0, len(rows), batch):
            chunk = rows[i:i + batch]
            try:
                self._why = why
                vecs = self.embed([r["text"] for r in chunk])
            except MemoryError_ as exc:
                if self.last_error != str(exc):
                    self.on_event("memory", f"could not embed records: {exc}", level="warn")
                self.last_error = str(exc)
                break
            self.last_error = ""
            now = time.time()
            for r, v in zip(chunk, vecs):
                self.store._x("INSERT INTO memory_vectors (record_id, model, dims, vector, indexed_at) VALUES (?,?,?,?,?) "
                              "ON CONFLICT (record_id, model) DO UPDATE SET dims=excluded.dims, vector=excluded.vector, "
                              "indexed_at=excluded.indexed_at", (r["id"], model, len(v), _vec_bytes(v), now), commit=False)
                done += 1
            self.store.commit()  # one commit per batch, not per record
        return done

    def embed(self, texts: list[str], why: str = "") -> list[list[float]]:
        why, self._why = why or self._why, ""
        started = time.time()
        self.activity["now"] = {"why": why or "a request", "texts": len(texts), "since": started}
        try:
            return self._embed_request(texts)
        finally:
            self.activity["now"] = None
            self.activity["last"] = {"why": why or "a request", "texts": len(texts), "at": started,
                                     "seconds": round(time.time() - started, 2)}

    def _embed_request(self, texts: list[str]) -> list[list[float]]:
        c = self.config()
        body = json.dumps({"model": c["model"], "input": texts}).encode()
        req = urllib.request.Request(c["endpoint"].rstrip("/") + "/embeddings", data=body,
                                     headers={"Content-Type": "application/json"})
        try:
            with urllib.request.urlopen(req, timeout=float(c.get("timeout_s") or 120)) as r:  # noqa: S310
                data = json.loads(r.read().decode("utf-8"))
        except urllib.error.HTTPError as exc:
            raise MemoryError_(f"embedding server returned HTTP {exc.code}: {exc.read().decode('utf-8', 'replace')[:200]}") from exc
        except (urllib.error.URLError, OSError, ValueError) as exc:
            raise MemoryError_(f"embedding server not reachable: {getattr(exc, 'reason', exc)}") from exc
        items = sorted(data.get("data") or [], key=lambda d: d.get("index", 0))
        vecs = [d.get("embedding") for d in items]
        if len(vecs) != len(texts) or not all(isinstance(v, list) and v for v in vecs):
            raise MemoryError_("embedding server returned an unexpected answer (is the model an embedding model?)")
        self.last_used = time.time()
        return vecs

    def rebuild(self, model: Optional[str] = None) -> int:
        """Forget the vectors of one embedding model (the one in use by default); the next bursts embed every record
        again with it. Other models' vectors stay, ready for a switch back. Returns how many were dropped."""
        key = (model if model is not None else self.vector_key()).split("--", 1)[0]
        n = self.store._x("DELETE FROM memory_vectors WHERE model=?", (key,)).rowcount
        self._matrix = None
        return max(0, n or 0)

    # ----- asking it ---------------------------------------------------------------------
    def search(self, query: str, k: int = 8, sources: Optional[set[str]] = None, vectors: bool = True) -> list[dict]:
        """The ``k`` records closest to ``query``: by meaning and by words, fused. ``vectors`` False leaves the
        embedding model out (words and links only)."""
        query = (query or "").strip()
        if not query:
            return []
        rows = self.store._q("SELECT id, source, key, ts, text FROM memory_records")
        if sources:
            rows = [r for r in rows if r["source"] in sources]
        if not rows:
            return []
        by_id = {r["id"]: r for r in rows}
        ranked_kw = self._keyword(query, rows)
        ranked_links: list[tuple[int, float]] = []
        if self.links_on():
            from .memory_links import query_entities
            ranked_links = [(rid, s) for rid, s, _ in self._link_rank(query_entities(query, self._query_models()), None, set(by_id))]
        ranked_vec: list[tuple[int, float]] = []
        if vectors and self.vectors_on():
            try:
                if self.embed_when() != "quiet":  # "quiet": records wait for downtime; only the question is embedded
                    # a burst already embedding: it covers the newest records; the question does not wait for it
                    if self._embed_lock.acquire(blocking=False):
                        try:
                            if self._embed_pending(SEARCH_EMBED_BUDGET):
                                self._matrix = None
                        finally:
                            self._embed_lock.release()
                ranked_vec = self._vector(query, set(by_id))
            except MemoryError_ as exc:
                self.last_error = str(exc)
        scores: dict[int, float] = {}
        how: dict[int, set] = {}
        for label, ranked in (("words", ranked_kw), ("meaning", ranked_vec), ("links", ranked_links)):
            for rank, (rid, _) in enumerate(ranked[:50]):
                scores[rid] = scores.get(rid, 0.0) + 1.0 / (RRF_K + rank + 1)
                how.setdefault(rid, set()).add(label)
        sim = dict(ranked_vec)
        best = sorted(scores, key=lambda rid: -scores[rid])[:k]
        return [{**by_id[rid], "score": round(scores[rid], 4), "similarity": round(sim[rid], 3) if rid in sim else None,
                 "matched_by": sorted(how[rid])} for rid in best]

    def similar(self, source: str, key: str, k: int = 6, sources: Optional[set[str]] = None) -> list[dict]:
        """Records closest to one stored record, by its own vector (or its words when it has none)."""
        rec = self.store._q("SELECT r.id, r.text, v.vector, v.dims FROM memory_records r LEFT JOIN memory_vectors v "
                            "ON v.record_id = r.id AND v.model = ? WHERE r.source=? AND r.key=?", (self.vector_key(), source, key))
        if not rec:
            return []
        rec = rec[0]
        want = sources or {source}
        rows = [r for r in self.store._q("SELECT id, source, key, ts, text FROM memory_records") if r["source"] in want and r["id"] != rec["id"]]
        by_id = {r["id"]: r for r in rows}
        sims: list[tuple[int, float]] = []
        if rec["vector"] is not None:
            other = self.store._q("SELECT record_id AS id, vector FROM memory_vectors WHERE model=? AND dims=?",
                                  (self.vector_key(), rec["dims"]))
            mine = _vec(rec["vector"])
            for r in other:
                if r["id"] in by_id:
                    sims.append((r["id"], sum(a * b for a, b in zip(_vec(r["vector"]), mine))))
            sims.sort(key=lambda x: -x[1])
        how = "meaning"
        if not sims:
            sims, how = self._keyword(rec["text"], list(by_id.values())), "words"
        return [{**by_id[rid], "similarity": round(sc, 3) if how == "meaning" else None, "matched_by": [how]}
                for rid, sc in sims[:k]]

    def _keyword(self, query: str, rows: list[dict]) -> list[tuple[int, float]]:
        q = set(tokens(query))
        if not q:
            return []
        docs = [(r["id"], set(tokens(r["text"]))) for r in rows]
        n = len(docs)
        df = {t: sum(1 for _, d in docs if t in d) for t in q}
        out = []
        for rid, d in docs:
            s = sum(math.log(1 + n / df[t]) for t in q if t in d and df[t])
            if s:
                out.append((rid, s))
        return sorted(out, key=lambda x: -x[1])

    def _vector(self, query: str, allowed: set[int]) -> list[tuple[int, float]]:
        model = self.config()["model"]
        qv = array.array("f")
        self._why = "the question of a search"
        qv.frombytes(_vec_bytes(self.embed([query])[0]))
        rows = self.store._q("SELECT record_id AS id, vector, dims FROM memory_vectors WHERE model=?", (self.vector_key(),))
        rows = [r for r in rows if r["id"] in allowed and r["dims"] == len(qv)]
        if not rows:
            return []
        if _np is not None:
            # by the records themselves: two searches of different sources can have as many rows and the same last one
            order = [r["id"] for r in rows]
            stamp = (model, tuple(order))
            if not self._matrix or self._matrix[0] != stamp:
                self._matrix = (stamp, order, _np.vstack([_np.frombuffer(r["vector"], dtype=_np.float32) for r in rows]))
            _, ids, mat = self._matrix
            sims = mat @ _np.frombuffer(qv.tobytes(), dtype=_np.float32)
            pairs = list(zip(ids, (float(x) for x in sims)))
        else:
            pairs = [(r["id"], sum(a * b for a, b in zip(_vec(r["vector"]), qv))) for r in rows]
        return sorted(pairs, key=lambda x: -x[1])

    def browse(self, source: str = "", text: str = "", before: Optional[float] = None, limit: int = 50) -> dict:
        """Records newest first, for reading by eye: of one source, containing some text, older than ``before``.
        Each says which embedding models have a vector of it. ``next_before`` pages on."""
        where, args = [], []
        if source:
            where.append("source = ?")
            args.append(source)
        if text.strip():
            where.append("LOWER(text) LIKE ?")
            args.append("%" + text.strip().lower().replace("%", "").replace("_", "") + "%")
        match = (" WHERE " + " AND ".join(where)) if where else ""
        total = self.store._q("SELECT COUNT(*) AS n FROM memory_records" + match, tuple(args))[0]["n"]
        if before is not None:
            where.append("ts < ?")
            args.append(before)
        page = (" WHERE " + " AND ".join(where)) if where else ""
        rows = self.store._q("SELECT id, source, key, ts, text FROM memory_records" + page + " ORDER BY ts DESC, id DESC LIMIT ?",
                             (*args, limit + 1))
        more = len(rows) > limit
        rows = rows[:limit]
        models: dict[int, list[str]] = {}
        if rows:
            ids = [r["id"] for r in rows]
            for v in self.store._q(f"SELECT record_id, model FROM memory_vectors WHERE record_id IN ({', '.join('?' * len(ids))})", ids):
                models.setdefault(v["record_id"], []).append(v["model"])
        return {"records": [{**r, "embedded_by": sorted(models.get(r["id"], []))} for r in rows], "total": total or 0,
                "next_before": rows[-1]["ts"] if more and rows else None}

    def status(self) -> dict:
        c = self.config()
        key = self.vector_key()
        total = self.store._q("SELECT COUNT(*) AS n FROM memory_records")[0]["n"] or 0
        mine = self.store._q("SELECT COUNT(*) AS v, MAX(indexed_at) AS last FROM memory_vectors WHERE model=?", (key,))[0]
        # every embedding model that has vectors kept: switching back to one costs nothing
        kept = [{"model": r["model"], "vectors": r["n"], "dims": r["dims"], "last_indexed": r["last"], "in_use": r["model"] == key}
                for r in self.store._q("SELECT model, COUNT(*) AS n, MAX(dims) AS dims, MAX(indexed_at) AS last "
                                       "FROM memory_vectors GROUP BY model ORDER BY model")]
        counts = {"n": total, "v": mine["v"], "last": mine["last"]}
        by_source = {r["source"]: r["n"] for r in self.store._q("SELECT source, COUNT(*) AS n FROM memory_records GROUP BY source")}
        links = self.store._q("SELECT COUNT(*) AS n, COUNT(DISTINCT entity) AS e FROM memory_links")[0]
        return {"records": counts["n"] or 0, "embedded": counts["v"] or 0, "last_indexed": counts["last"],
                "links": links["n"] or 0, "linked_things": links["e"] or 0, "links_on": self.links_on(),
                "vectors_on": self.vectors_on(), "endpoint": c.get("endpoint") or "", "model": c.get("model") or "",
                "enabled": bool(c.get("enabled")), "error": self.last_error, "by_source": by_source,
                "fast_search": _np is not None, "search_by": c.get("search_by") or "embed", "embed_when": self.embed_when(),
                "activity": self.activity, "vector_models": kept,
                "waiting": self.waiting()}


__all__ = ["Memory", "tokens"]
