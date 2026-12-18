"""Rounds in the database: creating and joining them, queueing actions, running ticks.

The world state is stored as one JSON snapshot per tick. Together with the applied
actions this makes every tick replayable from the tick-0 snapshot, which is why
companies can only be founded while a round is still open (at tick 0).
"""

import json
import secrets
import sqlite3
import time
from dataclasses import dataclass

from bitfamine.db import transaction
from bitfamine.engine import (
    ACTION_KINDS,
    Action,
    WorldState,
    balance,
    found_company,
    new_world,
    step,
)

MAX_PENDING_ACTIONS = 20
MAX_PARAMS_BYTES = 2_000
MAX_CATCH_UP_TICKS = 96


class GameError(Exception):
    """A user-facing reason why a game operation was refused."""


@dataclass(frozen=True)
class Round:
    id: int
    name: str
    seed: str
    tick_minutes: int
    total_ticks: int
    status: str
    current_tick: int
    started_at: int | None

    @property
    def ticks_per_day(self) -> int:
        return 24 * 60 // self.tick_minutes

    def due_tick(self, now: int) -> int:
        """The tick the round should have reached at `now`, by wall-clock time."""
        if self.started_at is None:
            return 0
        elapsed = max(0, now - self.started_at) // (self.tick_minutes * 60)
        return min(self.total_ticks, elapsed)


def _now(now: int | None) -> int:
    return int(time.time()) if now is None else now


def _round_from_row(row: sqlite3.Row) -> Round:
    return Round(**{key: row[key] for key in Round.__dataclass_fields__})


def get_round(conn: sqlite3.Connection, round_id: int) -> Round | None:
    row = conn.execute("SELECT * FROM round WHERE id = ?", (round_id,)).fetchone()
    return _round_from_row(row) if row else None


def list_rounds(conn: sqlite3.Connection) -> list[Round]:
    return [_round_from_row(r) for r in conn.execute("SELECT * FROM round ORDER BY id DESC")]


def load_state(conn: sqlite3.Connection, round_id: int, tick: int | None = None) -> WorldState:
    if tick is None:
        row = conn.execute(
            "SELECT state_json FROM world_state WHERE round_id = ? ORDER BY tick DESC LIMIT 1",
            (round_id,),
        ).fetchone()
    else:
        row = conn.execute(
            "SELECT state_json FROM world_state WHERE round_id = ? AND tick = ?",
            (round_id, tick),
        ).fetchone()
    if row is None:
        raise GameError("No such round or tick.")
    return WorldState.from_dict(json.loads(row[0]))


def _save_state(
    conn: sqlite3.Connection, round_id: int, state: WorldState, now: int, *, replace: bool = False
) -> None:
    # Only the tick-0 snapshot is ever rewritten (by players joining); a second write
    # of any later tick means a tick ran twice, and the primary key makes that fail.
    verb = "INSERT OR REPLACE" if replace else "INSERT"
    conn.execute(
        f"{verb} INTO world_state (round_id, tick, state_json, created_at) VALUES (?, ?, ?, ?)",
        (round_id, state.tick, json.dumps(state.to_dict(), separators=(",", ":")), now),
    )


def create_round(
    conn: sqlite3.Connection,
    name: str,
    *,
    tick_minutes: int = 15,
    days: int = 35,
    seed: str | None = None,
    now: int | None = None,
) -> int:
    if tick_minutes < 1 or (24 * 60) % tick_minutes:
        raise GameError("Tick length must divide a day evenly.")
    if days < 1:
        raise GameError("A round lasts at least one day.")
    now = _now(now)
    seed = seed or secrets.token_hex(8)
    ticks_per_day = 24 * 60 // tick_minutes
    with transaction(conn):
        round_id = conn.execute(
            "INSERT INTO round (name, seed, tick_minutes, total_ticks, created_at)"
            " VALUES (?, ?, ?, ?, ?)",
            (name, seed, tick_minutes, days * ticks_per_day, now),
        ).lastrowid
        _save_state(conn, round_id, new_world(seed, ticks_per_day), now)
    return round_id


def join_round(
    conn: sqlite3.Connection,
    round_id: int,
    account_id: int,
    company_name: str,
    archetype: str,
    *,
    max_players: int = 10,
    now: int | None = None,
) -> int:
    """Found the account's company in an open round and return its company id."""
    now = _now(now)
    company_name = company_name.strip()
    if not 3 <= len(company_name) <= 40:
        raise GameError("Company names are 3–40 characters long.")
    if archetype not in balance.ARCHETYPES:
        raise GameError("Unknown archetype.")
    with transaction(conn):
        game_round = get_round(conn, round_id)
        if game_round is None or game_round.status != "open":
            raise GameError("This round is not open for new players.")
        if conn.execute(
            "SELECT 1 FROM player WHERE round_id = ? AND account_id = ?", (round_id, account_id)
        ).fetchone():
            raise GameError("You already play in this round.")
        state = load_state(conn, round_id, 0)
        if len(state.companies) >= max_players:
            raise GameError("This round is full.")
        if any(c.name.casefold() == company_name.casefold() for c in state.companies):
            raise GameError("That company name is taken.")
        company = found_company(state, company_name, archetype)
        _save_state(conn, round_id, state, now, replace=True)
        conn.execute(
            "INSERT INTO player (round_id, account_id, company_id, joined_at) VALUES (?, ?, ?, ?)",
            (round_id, account_id, company.id, now),
        )
    return company.id


def start_round(conn: sqlite3.Connection, round_id: int, *, now: int | None = None) -> None:
    with transaction(conn):
        cursor = conn.execute(
            "UPDATE round SET status = 'running', started_at = ? WHERE id = ? AND status = 'open'",
            (_now(now), round_id),
        )
        if cursor.rowcount != 1:
            raise GameError("Only open rounds can be started.")


def set_paused(
    conn: sqlite3.Connection, round_id: int, paused: bool, *, now: int | None = None
) -> None:
    """Pause or resume a running round.

    Resuming moves `started_at` forward by the paused time, so the scheduler does
    not try to catch up on the ticks that were skipped on purpose.
    """
    now = _now(now)
    with transaction(conn):
        game_round = get_round(conn, round_id)
        expected = "running" if paused else "paused"
        if game_round is None or game_round.status != expected:
            raise GameError(f"Only {expected} rounds can be {'paused' if paused else 'resumed'}.")
        if paused:
            conn.execute("UPDATE round SET status = 'paused' WHERE id = ?", (round_id,))
        else:
            started_at = now - game_round.current_tick * game_round.tick_minutes * 60
            conn.execute(
                "UPDATE round SET status = 'running', started_at = ? WHERE id = ?",
                (started_at, round_id),
            )


def company_for_account(conn: sqlite3.Connection, round_id: int, account_id: int) -> int | None:
    row = conn.execute(
        "SELECT company_id FROM player WHERE round_id = ? AND account_id = ?",
        (round_id, account_id),
    ).fetchone()
    return row[0] if row else None


def submit_action(
    conn: sqlite3.Connection,
    round_id: int,
    company_id: int,
    kind: str,
    params: dict,
    *,
    now: int | None = None,
) -> int:
    """Queue an action for the next tick. The engine validates it when the tick runs."""
    if kind not in ACTION_KINDS:
        raise GameError("Unknown action.")
    params_json = json.dumps(params, separators=(",", ":"))
    if len(params_json) > MAX_PARAMS_BYTES:
        raise GameError("Action parameters are too large.")
    with transaction(conn):
        game_round = get_round(conn, round_id)
        if game_round is None or game_round.status not in ("open", "running", "paused"):
            raise GameError("This round does not accept actions.")
        pending = conn.execute(
            "SELECT COUNT(*) FROM game_action"
            " WHERE round_id = ? AND company_id = ? AND applied_tick IS NULL",
            (round_id, company_id),
        ).fetchone()[0]
        if pending >= MAX_PENDING_ACTIONS:
            raise GameError("Too many actions are waiting for the next tick.")
        return conn.execute(
            "INSERT INTO game_action (round_id, company_id, kind, params_json, submitted_at)"
            " VALUES (?, ?, ?, ?, ?)",
            (round_id, company_id, kind, params_json, _now(now)),
        ).lastrowid


def run_tick(
    conn: sqlite3.Connection, round_id: int, *, now: int | None = None, up_to: int | None = None
) -> int | None:
    """Advance the round by one tick and return the new tick number.

    With `up_to`, the tick only runs if the round is still below that tick; the check
    happens inside the write transaction, so concurrent schedulers cannot overshoot.
    Returns None when nothing ran for that reason.
    """
    now = _now(now)
    with transaction(conn):
        game_round = get_round(conn, round_id)
        if game_round is None or game_round.status != "running":
            raise GameError("Only running rounds advance.")
        if up_to is not None and game_round.current_tick >= up_to:
            return None
        state = load_state(conn, round_id, game_round.current_tick)
        rows = conn.execute(
            "SELECT id, company_id, kind, params_json FROM game_action"
            " WHERE round_id = ? AND applied_tick IS NULL ORDER BY id",
            (round_id,),
        ).fetchall()
        actions = [Action(r["company_id"], r["kind"], json.loads(r["params_json"])) for r in rows]
        state, events = step(state, actions)

        _save_state(conn, round_id, state, now)
        conn.executemany(
            "UPDATE game_action SET applied_tick = ? WHERE id = ?",
            [(state.tick, r["id"]) for r in rows],
        )
        conn.executemany(
            "INSERT INTO game_event (round_id, tick, kind, company_id, payload_json, public)"
            " VALUES (?, ?, ?, ?, ?, ?)",
            [
                (round_id, e.tick, e.kind, e.company_id, json.dumps(e.payload), int(e.public))
                for e in events
            ],
        )
        status = "finished" if state.tick >= game_round.total_ticks else "running"
        conn.execute(
            "UPDATE round SET current_tick = ?, status = ? WHERE id = ?",
            (state.tick, status, round_id),
        )
    return state.tick


def run_due_ticks(
    conn: sqlite3.Connection, *, now: int | None = None, limit: int = MAX_CATCH_UP_TICKS
) -> int:
    """Run the ticks every running round is owed by now; return how many ran.

    `limit` caps the catch-up per call, so a server that was down for days does not
    block for minutes; the next call continues where this one stopped.
    """
    now = _now(now)
    ran = 0
    for game_round in list_rounds(conn):
        if game_round.status != "running":
            continue
        due = game_round.due_tick(now)
        while ran < limit:
            try:
                if run_tick(conn, game_round.id, now=now, up_to=due) is None:
                    break
            except GameError:
                break
            ran += 1
    return ran


def replay(conn: sqlite3.Connection, round_id: int) -> WorldState:
    """Recompute the current state from tick 0 and the applied actions."""
    game_round = get_round(conn, round_id)
    if game_round is None:
        raise GameError("No such round.")
    state = load_state(conn, round_id, 0)
    rows = conn.execute(
        "SELECT company_id, kind, params_json, applied_tick FROM game_action"
        " WHERE round_id = ? AND applied_tick IS NOT NULL ORDER BY applied_tick, id",
        (round_id,),
    ).fetchall()
    by_tick: dict[int, list[Action]] = {}
    for r in rows:
        action = Action(r["company_id"], r["kind"], json.loads(r["params_json"]))
        by_tick.setdefault(r["applied_tick"], []).append(action)
    while state.tick < game_round.current_tick:
        state, _ = step(state, by_tick.get(state.tick + 1, []))
    return state


def events_for(
    conn: sqlite3.Connection,
    round_id: int,
    company_id: int | None,
    *,
    include_public: bool = True,
    limit: int = 50,
) -> list[dict]:
    """Recent events a company may see: its own, plus the public ones if asked for."""
    visibility = "(public = 1 OR company_id = ?)" if include_public else "company_id = ?"
    rows = conn.execute(
        "SELECT tick, kind, company_id, payload_json, public FROM game_event"
        f" WHERE round_id = ? AND {visibility}"
        " ORDER BY id DESC LIMIT ?",
        (round_id, company_id, limit),
    ).fetchall()
    return [
        {
            "tick": r["tick"],
            "kind": r["kind"],
            "company_id": r["company_id"],
            "payload": json.loads(r["payload_json"]),
            "public": bool(r["public"]),
        }
        for r in rows
    ]
