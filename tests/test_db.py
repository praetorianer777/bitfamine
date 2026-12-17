import sqlite3

import pytest

from bitfamine import db


def test_migrate_is_idempotent(tmp_path):
    conn = db.connect(tmp_path / "x.sqlite3")
    first = db.migrate(conn)
    assert first == [version for version, _, _ in db.available_migrations()]
    assert db.migrate(conn) == []


def test_wal_and_foreign_keys_enabled(conn):
    assert conn.execute("PRAGMA journal_mode").fetchone()[0] == "wal"
    assert conn.execute("PRAGMA foreign_keys").fetchone()[0] == 1


def test_transaction_rolls_back_on_error(conn):
    with pytest.raises(RuntimeError), db.transaction(conn):
        conn.execute("INSERT INTO account (login, password_hash, created_at) VALUES ('x1', 'h', 0)")
        raise RuntimeError("boom")
    assert conn.execute("SELECT COUNT(*) FROM account").fetchone()[0] == 0
    assert not conn.in_transaction


def test_failed_migration_leaves_no_trace(tmp_path, monkeypatch):
    conn = db.connect(tmp_path / "x.sqlite3")
    db.migrate(conn)
    broken = [(9999, "broken", "CREATE TABLE half_done (id INTEGER); SELECT * FROM nope;")]
    monkeypatch.setattr(db, "available_migrations", lambda: broken)
    with pytest.raises(sqlite3.OperationalError):
        db.migrate(conn)
    assert not conn.in_transaction
    tables = {row[0] for row in conn.execute("SELECT name FROM sqlite_master")}
    assert "half_done" not in tables
    assert conn.execute("SELECT 1 FROM schema_migration WHERE version = 9999").fetchone() is None
