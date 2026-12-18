import json
import sqlite3
import time
from decimal import Decimal, InvalidOperation
from typing import Annotated, Any
from urllib.parse import urlencode

from fastapi import APIRouter, Form, HTTPException, Request
from fastapi.responses import HTMLResponse, RedirectResponse, Response

from bitfamine import game
from bitfamine.engine import balance, market
from bitfamine.engine.model import Company, WorldState
from bitfamine.web import formatting
from bitfamine.web.deps import AdminAccount, Conn, RequiredAccount, templates

router = APIRouter()

# Which form fields each action takes and how to parse them. Everything else in the
# form is ignored; the engine does the real validation when the tick runs.
ACTION_FIELDS: dict[str, dict[str, str]] = {
    "build": {"kind": "str", "grade": "str"},
    "upgrade": {"building_id": "int"},
    "hire": {"count": "int"},
    "fire": {"count": "int"},
    "configure": {"building_id": "int", "grade": "str"},
    "place_order": {"item": "str", "side": "str", "price": "credits", "amount": "int"},
    "cancel_order": {"order_id": "int"},
}


class FormError(Exception):
    pass


def _redirect(path: str, **query: str) -> RedirectResponse:
    suffix = f"?{urlencode(query)}" if query else ""
    return RedirectResponse(f"{path}{suffix}", status_code=303)


def parse_action_form(form: dict[str, str]) -> tuple[str, dict[str, Any]]:
    kind = form.get("action", "")
    fields = ACTION_FIELDS.get(kind)
    if fields is None:
        raise FormError("Unknown action.")
    params: dict[str, Any] = {}
    for name, kind_of_value in fields.items():
        raw = str(form.get(name, "")).strip()
        if not raw:
            continue
        if kind_of_value == "str":
            params[name] = raw[:40]
        elif kind_of_value == "int":
            try:
                params[name] = int(raw)
            except ValueError:
                raise FormError(
                    f"{name.replace('_', ' ').capitalize()} must be a number."
                ) from None
        else:
            try:
                cents = Decimal(raw.replace(",", ".")) * balance.CREDIT
            except InvalidOperation:
                raise FormError("Prices are numbers like 12.50.") from None
            if cents != cents.to_integral_value():
                raise FormError("Prices have at most two decimals.")
            params[name] = int(cents)
    return kind, params


def _player_company(conn: sqlite3.Connection, round_id: int, account_id: int) -> int:
    company_id = game.company_for_account(conn, round_id, account_id)
    if company_id is None:
        raise HTTPException(status_code=404)
    return company_id


@router.get("/", response_class=HTMLResponse)
def home(request: Request, account: RequiredAccount, conn: Conn) -> Response:
    rows = []
    for game_round in game.list_rounds(conn):
        players = conn.execute(
            "SELECT COUNT(*) FROM player WHERE round_id = ?", (game_round.id,)
        ).fetchone()[0]
        rows.append(
            {
                "round": game_round,
                "players": players,
                "joined": game.company_for_account(conn, game_round.id, account.id) is not None,
            }
        )
    return templates.TemplateResponse(
        request,
        "home.html",
        {
            "account": account,
            "rounds": rows,
            "archetypes": balance.ARCHETYPES,
            "error": request.query_params.get("error"),
        },
    )


@router.post("/round/{round_id}/join")
def join(
    round_id: int,
    account: RequiredAccount,
    conn: Conn,
    company_name: Annotated[str, Form(max_length=80)],
    archetype: Annotated[str, Form(max_length=40)],
) -> Response:
    try:
        game.join_round(conn, round_id, account.id, company_name, archetype)
    except game.GameError as exc:
        return _redirect("/", error=str(exc))
    return _redirect(f"/round/{round_id}")


def _round_view(conn: sqlite3.Connection, game_round: game.Round, company_id: int) -> dict:
    state = game.load_state(conn, game_round.id, game_round.current_tick)
    company = state.company(company_id)
    tick_seconds = game_round.tick_minutes * 60
    next_tick_at = None
    if game_round.status == "running" and game_round.started_at is not None:
        next_tick_at = game_round.started_at + (game_round.current_tick + 1) * tick_seconds
    names = {c.id: c.name for c in state.companies}
    queued = conn.execute(
        "SELECT id, kind, params_json FROM game_action"
        " WHERE round_id = ? AND company_id = ? AND applied_tick IS NULL ORDER BY id",
        (game_round.id, company_id),
    ).fetchall()
    events = game.events_for(conn, game_round.id, company_id, include_public=False)
    return {
        "round": game_round,
        "state": state,
        "company": company,
        "day": state.tick // state.ticks_per_day + 1,
        "next_tick_at": next_tick_at,
        "seconds_to_tick": max(0, next_tick_at - int(time.time())) if next_tick_at else None,
        "buildings": _building_rows(state, company),
        "build_options": _build_options(state, company),
        "load": _load(state, company),
        "market": _market_rows(state, company),
        "my_orders": sorted(
            (o for o in state.market.orders if o.company_id == company_id),
            key=lambda o: o.id,
        ),
        "queued": [
            {
                "id": r["id"],
                "text": formatting.describe_action(r["kind"], json.loads(r["params_json"])),
            }
            for r in queued
        ],
        "feed": [{"tick": e["tick"], "text": formatting.describe_event(e, names)} for e in events],
        "rivals": [c for c in state.companies if c.id != company_id],
        "grades": balance.GRADES,
        "items": balance.ITEMS,
    }


def _building_rows(state: WorldState, company: Company) -> list[dict]:
    rows = []
    for b in sorted(company.buildings, key=lambda b: b.id):
        can_upgrade = b.level < balance.MAX_BUILDING_LEVEL
        rows.append(
            {
                "building": b,
                "ready": b.operational(state.tick),
                "ticks_left": max(0, b.ready_at - state.tick),
                "upgrade_cost": (
                    balance.level_cost(b.kind, b.level + 1, company.archetype)
                    if can_upgrade
                    else None
                ),
                "grades": [g for g in balance.GRADES if balance.MIN_TEST_LAB_LEVEL[g] <= b.level],
            }
        )
    return rows


def _build_options(state: WorldState, company: Company) -> list[dict]:
    return [
        {
            "kind": kind,
            "cost": balance.level_cost(kind, 1, company.archetype),
            "hours": spec.build_hours,
        }
        for kind, spec in balance.BUILDINGS.items()
    ]


def _load(state: WorldState, company: Company) -> dict:
    power_needed = 0
    engineers_needed = 0
    for b in company.buildings:
        if b.kind in ("fab", "test_lab") and b.operational(state.tick):
            spec = balance.BUILDINGS[b.kind]
            power_needed += spec.power_kw * b.level
            engineers_needed += spec.engineers * b.level
    return {
        "power_needed": power_needed,
        "power": company.capacity("grid", state.tick),
        "engineers_needed": engineers_needed,
        "office": company.capacity("office", state.tick),
        "stored": company.stored_units(),
        "storage": company.capacity("warehouse", state.tick),
    }


def _market_rows(state: WorldState, company: Company) -> list[dict]:
    return [
        {
            "item": item,
            "reference": state.market.prices[item],
            "bid": market.world_bid(state, item),
            "ask": market.world_ask(state, item),
            "last": state.market.last_trade.get(item),
            "stock": company.amount(item),
        }
        for item in balance.ITEMS
    ]


@router.get("/round/{round_id}", response_class=HTMLResponse)
def round_page(request: Request, round_id: int, account: RequiredAccount, conn: Conn) -> Response:
    game_round = game.get_round(conn, round_id)
    if game_round is None:
        raise HTTPException(status_code=404)
    company_id = game.company_for_account(conn, round_id, account.id)
    if company_id is None:
        return _redirect("/")
    context = _round_view(conn, game_round, company_id)
    context.update(
        account=account,
        notice=request.query_params.get("notice"),
        error=request.query_params.get("error"),
    )
    return templates.TemplateResponse(request, "round.html", context)


@router.post("/round/{round_id}/action")
async def submit(request: Request, round_id: int, account: RequiredAccount, conn: Conn) -> Response:
    company_id = _player_company(conn, round_id, account.id)
    form = {k: v for k, v in (await request.form()).items() if isinstance(v, str)}
    try:
        kind, params = parse_action_form(form)
        game.submit_action(conn, round_id, company_id, kind, params)
    except (FormError, game.GameError) as exc:
        return _redirect(f"/round/{round_id}", error=str(exc))
    text = formatting.describe_action(kind, params)
    return _redirect(f"/round/{round_id}", notice=f"Queued for the next tick: {text}.")


@router.post("/round/{round_id}/queued/{action_id}/delete")
def unqueue(round_id: int, action_id: int, account: RequiredAccount, conn: Conn) -> Response:
    company_id = _player_company(conn, round_id, account.id)
    conn.execute(
        "DELETE FROM game_action"
        " WHERE id = ? AND round_id = ? AND company_id = ? AND applied_tick IS NULL",
        (action_id, round_id, company_id),
    )
    return _redirect(f"/round/{round_id}")


@router.get("/admin/rounds", response_class=HTMLResponse)
def admin_rounds(request: Request, account: AdminAccount, conn: Conn) -> Response:
    return templates.TemplateResponse(
        request,
        "admin_rounds.html",
        {
            "account": account,
            "rounds": game.list_rounds(conn),
            "error": request.query_params.get("error"),
        },
    )


@router.post("/admin/rounds")
def admin_create_round(
    account: AdminAccount,
    conn: Conn,
    name: Annotated[str, Form(min_length=1, max_length=60)],
    tick_minutes: Annotated[int, Form()] = 15,
    days: Annotated[int, Form()] = 35,
) -> Response:
    try:
        game.create_round(conn, name.strip(), tick_minutes=tick_minutes, days=days)
    except game.GameError as exc:
        return _redirect("/admin/rounds", error=str(exc))
    return _redirect("/admin/rounds")


@router.post("/admin/rounds/{round_id}/{operation}")
def admin_round_operation(
    round_id: int, operation: str, account: AdminAccount, conn: Conn
) -> Response:
    operations = {
        "start": lambda: game.start_round(conn, round_id),
        "pause": lambda: game.set_paused(conn, round_id, True),
        "resume": lambda: game.set_paused(conn, round_id, False),
    }
    if operation not in operations:
        raise HTTPException(status_code=404)
    try:
        operations[operation]()
    except game.GameError as exc:
        return _redirect("/admin/rounds", error=str(exc))
    return _redirect("/admin/rounds")
