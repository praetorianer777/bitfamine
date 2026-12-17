import pytest

from bitfamine import auth

PASSWORD = "correct horse battery"


def test_password_roundtrip():
    stored = auth.hash_password(PASSWORD)
    assert auth.verify_password(PASSWORD, stored)
    assert not auth.verify_password("wrong password", stored)
    assert not auth.verify_password(PASSWORD, "garbage")


def test_invite_is_single_use(conn):
    token = auth.create_invite(conn)
    account = auth.redeem_invite(conn, token, "alice", PASSWORD)
    assert account.login == "alice"
    assert not account.is_admin
    with pytest.raises(auth.AuthError):
        auth.redeem_invite(conn, token, "bob", PASSWORD)


def test_admin_invite_grants_admin(conn):
    token = auth.create_invite(conn, grants_admin=True)
    assert auth.redeem_invite(conn, token, "root", PASSWORD).is_admin


def test_expired_invite_is_refused(conn):
    token = auth.create_invite(conn, days_valid=1, now=1_000)
    assert not auth.invite_is_open(conn, token, now=1_000 + 86400)
    with pytest.raises(auth.AuthError):
        auth.redeem_invite(conn, token, "alice", PASSWORD, now=1_000 + 86400)


def test_invite_tokens_are_not_stored_in_plain(conn):
    token = auth.create_invite(conn)
    stored = [row[0] for row in conn.execute("SELECT token_hash FROM invite")]
    assert token not in stored


def test_duplicate_login_keeps_invite_open(conn):
    auth.redeem_invite(conn, auth.create_invite(conn), "alice", PASSWORD)
    token = auth.create_invite(conn)
    with pytest.raises(auth.AuthError):
        auth.redeem_invite(conn, token, "ALICE", PASSWORD)
    assert auth.invite_is_open(conn, token)


@pytest.mark.parametrize(
    ("login", "password"),
    [("ab", PASSWORD), ("has space", PASSWORD), ("alice", "short"), ("<b>", PASSWORD)],
)
def test_invalid_credentials_are_refused(conn, login, password):
    token = auth.create_invite(conn)
    with pytest.raises(auth.AuthError):
        auth.redeem_invite(conn, token, login, password)
    assert auth.invite_is_open(conn, token)


def test_authenticate(conn):
    auth.redeem_invite(conn, auth.create_invite(conn), "alice", PASSWORD)
    assert auth.authenticate(conn, "alice", PASSWORD).login == "alice"
    assert auth.authenticate(conn, "Alice", PASSWORD).login == "alice"
    assert auth.authenticate(conn, "alice", "wrong password") is None
    assert auth.authenticate(conn, "nobody", PASSWORD) is None


def test_session_lifecycle(conn):
    account = auth.redeem_invite(conn, auth.create_invite(conn), "alice", PASSWORD)
    token = auth.create_session(conn, account.id, days_valid=1, now=1_000)
    assert auth.account_for_session(conn, token, now=1_001) == account
    assert auth.account_for_session(conn, token, now=1_000 + 86400) is None
    auth.delete_session(conn, token)
    assert auth.account_for_session(conn, token, now=1_001) is None
