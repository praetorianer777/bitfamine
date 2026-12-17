"""Accounts, single-use invites and cookie sessions.

Invite and session tokens are only ever stored as SHA-256 hashes, so a copy of the
database does not hand out working links or sessions.
"""

import hashlib
import hmac
import re
import secrets
import sqlite3
import time
from dataclasses import dataclass

from bitfamine.db import transaction

LOGIN_PATTERN = re.compile(r"^[A-Za-z0-9_.-]{3,32}$")
PASSWORD_MIN_LENGTH = 10
PASSWORD_MAX_LENGTH = 256

_SCRYPT_N = 2**14
_SCRYPT_R = 8
_SCRYPT_P = 1


class AuthError(Exception):
    """A user-facing reason why an auth operation was refused."""


@dataclass(frozen=True)
class Account:
    id: int
    login: str
    is_admin: bool


def hash_password(password: str) -> str:
    salt = secrets.token_bytes(16)
    digest = hashlib.scrypt(
        password.encode("utf-8"), salt=salt, n=_SCRYPT_N, r=_SCRYPT_R, p=_SCRYPT_P
    )
    return f"scrypt${_SCRYPT_N}${_SCRYPT_R}${_SCRYPT_P}${salt.hex()}${digest.hex()}"


def verify_password(password: str, stored: str) -> bool:
    try:
        scheme, n, r, p, salt_hex, digest_hex = stored.split("$")
    except ValueError:
        return False
    if scheme != "scrypt":
        return False
    digest = hashlib.scrypt(
        password.encode("utf-8"), salt=bytes.fromhex(salt_hex), n=int(n), r=int(r), p=int(p)
    )
    return hmac.compare_digest(digest.hex(), digest_hex)


# Computed once so that logins for unknown accounts cost the same as wrong passwords.
_DUMMY_HASH = hash_password(secrets.token_hex(16))


def _token_hash(token: str) -> str:
    return hashlib.sha256(token.encode("utf-8")).hexdigest()


def create_invite(
    conn: sqlite3.Connection,
    *,
    days_valid: int = 7,
    grants_admin: bool = False,
    note: str = "",
    created_by: int | None = None,
    now: int | None = None,
) -> str:
    """Create an invite and return its plain token; it cannot be recovered later."""
    now = int(time.time()) if now is None else now
    token = secrets.token_urlsafe(24)
    conn.execute(
        "INSERT INTO invite (token_hash, grants_admin, note, created_by, created_at, expires_at)"
        " VALUES (?, ?, ?, ?, ?, ?)",
        (_token_hash(token), int(grants_admin), note, created_by, now, now + days_valid * 86400),
    )
    return token


def invite_is_open(conn: sqlite3.Connection, token: str, *, now: int | None = None) -> bool:
    now = int(time.time()) if now is None else now
    row = conn.execute(
        "SELECT 1 FROM invite WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?",
        (_token_hash(token), now),
    ).fetchone()
    return row is not None


def validate_credentials(login: str, password: str) -> None:
    if not LOGIN_PATTERN.match(login):
        raise AuthError("Login must be 3–32 characters: letters, digits, '.', '_' or '-'.")
    if not PASSWORD_MIN_LENGTH <= len(password) <= PASSWORD_MAX_LENGTH:
        raise AuthError(f"Password must be at least {PASSWORD_MIN_LENGTH} characters long.")


def redeem_invite(
    conn: sqlite3.Connection, token: str, login: str, password: str, *, now: int | None = None
) -> Account:
    """Create an account from an open invite, consuming the invite atomically."""
    now = int(time.time()) if now is None else now
    validate_credentials(login, password)
    password_hash = hash_password(password)
    with transaction(conn):
        invite = conn.execute(
            "SELECT id, grants_admin FROM invite"
            " WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?",
            (_token_hash(token), now),
        ).fetchone()
        if invite is None:
            raise AuthError("This invite link is invalid, expired or already used.")
        if conn.execute("SELECT 1 FROM account WHERE login = ?", (login,)).fetchone():
            raise AuthError("That login is already taken.")
        cursor = conn.execute(
            "INSERT INTO account (login, password_hash, is_admin, created_at) VALUES (?, ?, ?, ?)",
            (login, password_hash, invite["grants_admin"], now),
        )
        account_id = cursor.lastrowid
        conn.execute(
            "UPDATE invite SET used_at = ?, used_by = ? WHERE id = ?",
            (now, account_id, invite["id"]),
        )
    return Account(id=account_id, login=login, is_admin=bool(invite["grants_admin"]))


def authenticate(conn: sqlite3.Connection, login: str, password: str) -> Account | None:
    row = conn.execute(
        "SELECT id, login, password_hash, is_admin FROM account WHERE login = ?", (login,)
    ).fetchone()
    if row is None:
        verify_password(password, _DUMMY_HASH)
        return None
    if not verify_password(password, row["password_hash"]):
        return None
    return Account(id=row["id"], login=row["login"], is_admin=bool(row["is_admin"]))


def create_session(
    conn: sqlite3.Connection, account_id: int, *, days_valid: int, now: int | None = None
) -> str:
    now = int(time.time()) if now is None else now
    token = secrets.token_urlsafe(32)
    conn.execute(
        "INSERT INTO session (token_hash, account_id, created_at, expires_at) VALUES (?, ?, ?, ?)",
        (_token_hash(token), account_id, now, now + days_valid * 86400),
    )
    return token


def account_for_session(
    conn: sqlite3.Connection, token: str, *, now: int | None = None
) -> Account | None:
    now = int(time.time()) if now is None else now
    row = conn.execute(
        "SELECT account.id, account.login, account.is_admin FROM session"
        " JOIN account ON account.id = session.account_id"
        " WHERE session.token_hash = ? AND session.expires_at > ?",
        (_token_hash(token), now),
    ).fetchone()
    if row is None:
        return None
    return Account(id=row["id"], login=row["login"], is_admin=bool(row["is_admin"]))


def delete_session(conn: sqlite3.Connection, token: str) -> None:
    conn.execute("DELETE FROM session WHERE token_hash = ?", (_token_hash(token),))


def purge_expired(conn: sqlite3.Connection, *, now: int | None = None) -> None:
    now = int(time.time()) if now is None else now
    conn.execute("DELETE FROM session WHERE expires_at <= ?", (now,))
