import threading

import pytest

from bitfamine import auth, db, game
from bitfamine.cli import main as cli_main
from bitfamine.engine import balance

T0 = 1_700_000_000
TICK = 15 * 60


def make_account(conn, login):
    return auth.redeem_invite(conn, auth.create_invite(conn), login, "correct horse battery").id


@pytest.fixture
def round_id(conn):
    return game.create_round(conn, "Test", tick_minutes=15, days=2, seed="fixed", now=T0)


@pytest.fixture
def started(conn, round_id):
    alice = make_account(conn, "alice")
    bob = make_account(conn, "bob")
    game.join_round(conn, round_id, alice, "Alice Fabs", "fab_startup", now=T0)
    game.join_round(conn, round_id, bob, "Bob Brokerage", "broker", now=T0)
    game.start_round(conn, round_id, now=T0)
    return round_id


def test_create_round_rejects_odd_tick_length(conn):
    with pytest.raises(game.GameError):
        game.create_round(conn, "x", tick_minutes=7)


def test_join_rules(conn, round_id):
    alice = make_account(conn, "alice")
    company = game.join_round(conn, round_id, alice, "Alice Fabs", "fab_startup")
    assert game.company_for_account(conn, round_id, alice) == company
    with pytest.raises(game.GameError, match="already"):
        game.join_round(conn, round_id, alice, "Second", "broker")
    bob = make_account(conn, "bob")
    with pytest.raises(game.GameError, match="taken"):
        game.join_round(conn, round_id, bob, "alice fabs", "broker")
    with pytest.raises(game.GameError, match="archetype"):
        game.join_round(conn, round_id, bob, "Bob Inc", "wizard")
    game.start_round(conn, round_id)
    with pytest.raises(game.GameError, match="not open"):
        game.join_round(conn, round_id, bob, "Bob Inc", "broker")


def test_round_is_limited_to_max_players(conn, round_id):
    for i in range(3):
        game.join_round(
            conn, round_id, make_account(conn, f"player{i}"), f"Co {i}", "broker", max_players=3
        )
    with pytest.raises(game.GameError, match="full"):
        game.join_round(
            conn, round_id, make_account(conn, "late"), "Late Co", "broker", max_players=3
        )


def test_tick_applies_actions_and_stores_events(conn, started):
    game.submit_action(conn, started, 1, "build", {"kind": "fab"})
    game.submit_action(conn, started, 2, "hire", {"count": 999})
    assert game.run_tick(conn, started, now=T0 + TICK) == 1

    state = game.load_state(conn, started)
    assert state.tick == 1
    assert any(b.kind == "fab" for b in state.company(1).buildings)
    pending = conn.execute("SELECT COUNT(*) FROM game_action WHERE applied_tick IS NULL")
    assert pending.fetchone()[0] == 0

    alice_feed = [e["kind"] for e in game.events_for(conn, started, 1)]
    bob_feed = [e["kind"] for e in game.events_for(conn, started, 2)]
    assert "build_done" in alice_feed and "build_done" not in bob_feed
    assert "action_rejected" in bob_feed and "action_rejected" not in alice_feed


def test_submit_action_validation(conn, started):
    with pytest.raises(game.GameError, match="Unknown"):
        game.submit_action(conn, started, 1, "rm -rf", {})
    with pytest.raises(game.GameError, match="large"):
        game.submit_action(conn, started, 1, "build", {"kind": "x" * 5_000})
    for _ in range(game.MAX_PENDING_ACTIONS):
        game.submit_action(conn, started, 1, "hire", {"count": 1})
    with pytest.raises(game.GameError, match="Too many"):
        game.submit_action(conn, started, 1, "hire", {"count": 1})


def test_scheduler_catches_up_by_wall_clock(conn, started):
    assert game.run_due_ticks(conn, now=T0 + 10 * TICK + 30) == 10
    assert game.run_due_ticks(conn, now=T0 + 10 * TICK + 60) == 0
    assert game.run_due_ticks(conn, now=T0 + 500 * TICK, limit=5) == 5
    assert game.get_round(conn, started).current_tick == 15


def test_round_finishes(conn, started):
    total = game.get_round(conn, started).total_ticks
    while game.run_due_ticks(conn, now=T0 + 10 * total * TICK):
        pass
    finished = game.get_round(conn, started)
    assert finished.status == "finished"
    assert finished.current_tick == total
    with pytest.raises(game.GameError):
        game.run_tick(conn, started)


def test_pause_does_not_cause_catch_up(conn, started):
    game.run_due_ticks(conn, now=T0 + 4 * TICK)
    game.set_paused(conn, started, True, now=T0 + 4 * TICK)
    assert game.run_due_ticks(conn, now=T0 + 100 * TICK) == 0
    game.set_paused(conn, started, False, now=T0 + 100 * TICK)
    assert game.run_due_ticks(conn, now=T0 + 101 * TICK) == 1


def test_replay_reproduces_stored_state(conn, started):
    game.submit_action(conn, started, 1, "build", {"kind": "fab"})
    game.submit_action(
        conn,
        started,
        2,
        "place_order",
        {"item": balance.WAFER, "side": "buy", "price": 2_500, "amount": 10},
    )
    game.run_due_ticks(conn, now=T0 + 5 * TICK)
    game.submit_action(conn, started, 1, "hire", {"count": 2})
    game.run_due_ticks(conn, now=T0 + 120 * TICK, limit=1_000)
    assert game.replay(conn, started) == game.load_state(conn, started)


def test_concurrent_ticks_never_double_apply(settings, conn, started):
    def worker():
        own = db.connect(settings.db_path)
        try:
            game.run_due_ticks(own, now=T0 + 20 * TICK)
        finally:
            own.close()

    threads = [threading.Thread(target=worker) for _ in range(4)]
    for thread in threads:
        thread.start()
    for thread in threads:
        thread.join()
    assert game.get_round(conn, started).current_tick == 20
    ticks = [
        r[0]
        for r in conn.execute(
            "SELECT tick FROM world_state WHERE round_id = ? ORDER BY tick", (started,)
        )
    ]
    assert ticks == list(range(21))


def test_cli_round_commands(settings, monkeypatch, capsys):
    monkeypatch.setenv("BITFAMINE_DB_PATH", str(settings.db_path))
    assert cli_main(["round", "create", "CLI round", "--days", "1"]) == 0
    assert cli_main(["round", "start", "1"]) == 0
    assert cli_main(["round", "tick", "1", "--count", "3"]) == 0
    assert "tick 3" in capsys.readouterr().out
    assert cli_main(["round", "start", "1"]) == 1
