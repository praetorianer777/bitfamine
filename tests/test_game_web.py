import pytest

from bitfamine import auth, game
from bitfamine.engine import balance
from bitfamine.web.formatting import duration
from bitfamine.web.game_routes import FormError, parse_action_form

PASSWORD = "correct horse battery"


def login(client, conn, name, admin=False):
    auth.redeem_invite(conn, auth.create_invite(conn, grants_admin=admin), name, PASSWORD)
    client.post("/login", data={"login": name, "password": PASSWORD})


@pytest.fixture
def round_id(conn):
    return game.create_round(conn, "Spring Famine", tick_minutes=15, days=2, seed="s")


def join(client, round_id, name="Acme Memory", archetype="fab_startup"):
    return client.post(
        f"/round/{round_id}/join",
        data={"company_name": name, "archetype": archetype},
        follow_redirects=False,
    )


def test_home_lists_rounds_with_join_form(client, conn, round_id):
    login(client, conn, "alice")
    page = client.get("/").text
    assert "Spring Famine" in page
    assert f'action="/round/{round_id}/join"' in page


def test_join_and_see_dashboard(client, conn, round_id):
    login(client, conn, "alice")
    response = join(client, round_id)
    assert response.headers["location"] == f"/round/{round_id}"
    page = client.get(f"/round/{round_id}").text
    assert "Acme Memory" in page
    assert "10,000.00 cr" in page
    assert "Grid connection" in page


def test_join_error_is_shown(client, conn, round_id):
    login(client, conn, "alice")
    response = join(client, round_id, name="x")
    assert "error=" in response.headers["location"]
    assert "3–40 characters" in client.get(response.headers["location"]).text


def test_round_page_requires_membership(client, conn, round_id):
    login(client, conn, "alice")
    response = client.get(f"/round/{round_id}", follow_redirects=False)
    assert response.headers["location"] == "/"
    assert (
        client.post(f"/round/{round_id}/action", data={"action": "hire", "count": "1"}).status_code
        == 404
    )


def test_action_is_queued_then_applied(client, conn, round_id):
    login(client, conn, "alice")
    join(client, round_id)
    response = client.post(
        f"/round/{round_id}/action", data={"action": "build", "kind": "fab"}, follow_redirects=False
    )
    assert "notice=" in response.headers["location"]
    page = client.get(f"/round/{round_id}").text
    assert "Build a Fab" in page

    game.start_round(conn, round_id)
    game.run_tick(conn, round_id)
    page = client.get(f"/round/{round_id}").text
    assert "under construction" in page
    assert "Construction of a Fab has started." in page
    capital = balance.START_CAPITAL - balance.level_cost("fab", 1, "fab_startup")
    assert f"{capital // balance.CREDIT:,}.00 cr" in page


def test_queued_action_can_be_withdrawn(client, conn, round_id):
    login(client, conn, "alice")
    join(client, round_id)
    client.post(f"/round/{round_id}/action", data={"action": "hire", "count": "2"})
    action_id = conn.execute("SELECT id FROM game_action").fetchone()[0]
    client.post(f"/round/{round_id}/queued/{action_id}/delete")
    assert conn.execute("SELECT COUNT(*) FROM game_action").fetchone()[0] == 0


def test_cannot_withdraw_someone_elses_action(client, conn, round_id):
    other = auth.redeem_invite(conn, auth.create_invite(conn), "bob", PASSWORD)
    company = game.join_round(conn, round_id, other.id, "Bob Co", "broker")
    game.submit_action(conn, round_id, company, "hire", {"count": 1})
    login(client, conn, "alice")
    join(client, round_id)
    action_id = conn.execute("SELECT id FROM game_action").fetchone()[0]
    client.post(f"/round/{round_id}/queued/{action_id}/delete")
    assert conn.execute("SELECT COUNT(*) FROM game_action").fetchone()[0] == 1


def test_order_form_converts_credits_to_cents():
    kind, params = parse_action_form(
        {"action": "place_order", "side": "sell", "item": "wafer", "amount": "10", "price": "4,75"}
    )
    assert kind == "place_order"
    assert params == {"side": "sell", "item": "wafer", "amount": 10, "price": 475}


@pytest.mark.parametrize(
    "form",
    [
        {"action": "nuke"},
        {"action": "hire", "count": "lots"},
        {"action": "place_order", "price": "1.234"},
        {"action": "place_order", "price": "abc"},
    ],
)
def test_bad_forms_are_refused(form):
    with pytest.raises(FormError):
        parse_action_form(form)


def test_form_errors_are_shown_not_raised(client, conn, round_id):
    login(client, conn, "alice")
    join(client, round_id)
    response = client.post(f"/round/{round_id}/action", data={"action": "hire", "count": "lots"})
    assert response.status_code == 200
    assert "must be a number" in response.text


def test_company_names_are_escaped(client, conn, round_id):
    login(client, conn, "alice")
    join(client, round_id, name="<b>Evil</b> Inc")
    page = client.get(f"/round/{round_id}").text
    assert "<b>Evil</b>" not in page
    assert "&lt;b&gt;Evil&lt;/b&gt; Inc" in page


def test_admin_round_lifecycle(client, conn):
    login(client, conn, "root", admin=True)
    client.post("/admin/rounds", data={"name": "Admin Round", "tick_minutes": "15", "days": "3"})
    created = game.list_rounds(conn)[0]
    assert created.name == "Admin Round"
    client.post(f"/admin/rounds/{created.id}/start")
    assert game.get_round(conn, created.id).status == "running"
    client.post(f"/admin/rounds/{created.id}/pause")
    assert game.get_round(conn, created.id).status == "paused"
    page = client.post("/admin/rounds", data={"name": "Bad", "tick_minutes": "7"}).text
    assert "divide a day evenly" in page


def test_round_admin_needs_admin(client, conn, round_id):
    login(client, conn, "alice")
    assert client.get("/admin/rounds").status_code == 403
    assert client.post(f"/admin/rounds/{round_id}/start").status_code == 403


def test_duration_format():
    assert duration(30) == "under a minute"
    assert duration(14 * 60 + 59) == "14 min"
    assert duration(25 * 3600 + 5 * 60) == "25 h 05 min"
