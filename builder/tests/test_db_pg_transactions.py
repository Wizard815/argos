"""On Postgres a read must not leave its connection "idle in transaction".

With autocommit off, every SELECT began a transaction nothing ended. The
telemetry thread's connection then sat inside one for the life of the
container - 22 minutes and counting on the box where this was found - and a
transaction that never ends stops vacuum from cleaning up behind it, so the
busy tables bloated. These tests need a real server (ARGOS_DATABASE_URL).
"""
import os
import threading

import pytest

from src import dialect
from src.db import Store

DSN = (os.environ.get("ARGOS_DATABASE_URL") or "").strip()
pytestmark = pytest.mark.skipif(not dialect.is_postgres(DSN), reason="needs ARGOS_DATABASE_URL (Postgres)")


def _states(store) -> list[str]:
    """The state of every connection this store holds, as the server sees it."""
    import psycopg

    with psycopg.connect(DSN, autocommit=True) as c:
        rows = c.execute("SELECT state FROM pg_stat_activity WHERE application_name LIKE 'argos-builder%%' "
                         "AND pid <> pg_backend_pid()").fetchall()
    return [r[0] for r in rows]


@pytest.fixture
def store(tmp_path):
    s = Store(str(tmp_path / "t.db"))
    yield s
    s.close()


def test_Store_reads_leave_no_transaction_open(store):
    store.add_event("test", "one")

    def reads():
        store.list_events()
        store.get_settings()
        store.list_requests(limit=5)
        store.request_stats(0)

    t = threading.Thread(target=reads)
    t.start()
    t.join()
    reads()
    assert "idle in transaction" not in _states(store)


def test_Store_a_batch_still_commits_once(store):
    store._x("INSERT INTO settings (key, value) VALUES ('a', '1')", commit=False)
    store._q("SELECT key FROM settings")  # a read in the middle of the batch stays inside it
    store._x("INSERT INTO settings (key, value) VALUES ('b', '2')", commit=False)
    assert "idle in transaction" in _states(store), "the batch is one open transaction until commit"
    store.commit()
    assert "idle in transaction" not in _states(store)
    assert {r["key"] for r in store._q("SELECT key FROM settings")} >= {"a", "b"}


def test_Store_rollback_drops_an_unfinished_batch(store):
    store._x("INSERT INTO settings (key, value) VALUES ('gone', '1')", commit=False)
    store.rollback()
    assert not store._q("SELECT key FROM settings WHERE key='gone'")
    assert "idle in transaction" not in _states(store)


def test_Store_a_connection_the_server_closed_is_replaced(store):
    import psycopg

    store.get_settings()
    store._settings_cache = None
    with psycopg.connect(DSN, autocommit=True) as c:
        c.execute("SELECT pg_terminate_backend(pid) FROM pg_stat_activity "
                  "WHERE application_name LIKE 'argos-builder%%' AND pid <> pg_backend_pid()")
    with pytest.raises(Exception):
        store._q("SELECT 1 AS x")  # this call finds out
    assert store._q("SELECT 1 AS x") == [{"x": 1}], "the next call gets a new connection"


def test_Store_maintain_analyzes_the_busy_tables(store):
    store.add_requests([{"source_id": i, "ts": 1000.0 + i, "model": "m"} for i in range(50)])
    assert store.maintain(now=1e9) is True
    assert store.maintain(now=1e9 + 1) is False, "not again until ANALYZE_EVERY_S has passed"
    row = store._q("SELECT reltuples FROM pg_class WHERE oid = 'requests'::regclass")[0]
    assert row["reltuples"] == 50


def test_Store_busy_tables_get_tighter_autovacuum(store):
    row = store._q("SELECT array_to_string(reloptions, ',') AS o FROM pg_class WHERE oid = 'requests'::regclass")[0]
    assert "autovacuum_analyze_scale_factor=0.02" in row["o"]
    Store(store.path).close()  # a second open finds them set and leaves the table alone
