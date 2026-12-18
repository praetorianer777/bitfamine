from bitfamine import auth
from bitfamine.web.app import SESSION_COOKIE

PASSWORD = "correct horse battery"


def _register(client, token, login="alice", password=PASSWORD):
    return client.post(
        f"/invite/{token}",
        data={"login": login, "password": password, "password_repeat": password},
        follow_redirects=False,
    )


def test_healthz(client):
    assert client.get("/healthz").json() == {"status": "ok"}


def test_home_redirects_anonymous_to_login(client):
    response = client.get("/", follow_redirects=False)
    assert response.status_code == 303
    assert response.headers["location"] == "/login"


def test_register_via_invite_logs_in(client, conn):
    token = auth.create_invite(conn)
    assert client.get(f"/invite/{token}").status_code == 200
    response = _register(client, token)
    assert response.status_code == 303
    assert SESSION_COOKIE in response.cookies
    assert '<span class="who">alice</span>' in client.get("/").text
    assert client.get(f"/invite/{token}").status_code == 404


def test_register_with_mismatched_passwords(client, conn):
    token = auth.create_invite(conn)
    response = client.post(
        f"/invite/{token}",
        data={"login": "alice", "password": PASSWORD, "password_repeat": PASSWORD + "x"},
    )
    assert response.status_code == 400
    assert "do not match" in response.text


def test_login_and_logout(client, conn):
    auth.redeem_invite(conn, auth.create_invite(conn), "alice", PASSWORD)
    bad = client.post("/login", data={"login": "alice", "password": "nope nope nope"})
    assert bad.status_code == 401

    good = client.post(
        "/login", data={"login": "alice", "password": PASSWORD}, follow_redirects=False
    )
    assert good.status_code == 303
    assert client.get("/").status_code == 200

    client.post("/logout")
    assert client.get("/", follow_redirects=False).status_code == 303


def test_player_input_is_escaped(client, conn):
    auth.redeem_invite(conn, auth.create_invite(conn, grants_admin=True), "root", PASSWORD)
    client.post("/login", data={"login": "root", "password": PASSWORD})
    response = client.post("/admin/invites", data={"note": "<script>alert(1)</script>"})
    assert "<script>alert(1)</script>" not in response.text
    assert "&lt;script&gt;" in response.text


def test_admin_pages_need_admin(client, conn):
    auth.redeem_invite(conn, auth.create_invite(conn), "alice", PASSWORD)
    client.post("/login", data={"login": "alice", "password": PASSWORD})
    assert client.get("/admin/invites").status_code == 403


def test_admin_can_create_invites(client, conn):
    _register(client, auth.create_invite(conn, grants_admin=True), login="root")
    response = client.post("/admin/invites", data={"note": "for bob"})
    assert response.status_code == 200
    assert "http://testserver/invite/" in response.text
    link = response.text.split('value="http://testserver/invite/')[1].split('"')[0]
    client.post("/logout")
    assert _register(client, link, login="bob").status_code == 303
