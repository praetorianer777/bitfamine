"""The tick function: `step(state, actions) -> (state', events)`.

`step` never mutates its input and uses no clock or global randomness, so replaying
the stored actions from a stored state reproduces the game exactly.
"""

from collections.abc import Callable, Iterable
from typing import Any

from bitfamine.engine import balance
from bitfamine.engine.model import Action, Building, Company, Event, WorldState

PRODUCERS = ("fab", "test_lab")


class ActionRejected(Exception):
    pass


def step(state: WorldState, actions: Iterable[Action]) -> tuple[WorldState, list[Event]]:
    world = state.clone()
    world.tick += 1
    events: list[Event] = []

    _complete_constructions(world, events)
    for action in actions:
        _apply_action(world, action, events)
    for company in world.companies:
        _produce(world, company, events)
    if world.tick % world.ticks_per_day == 0:
        _payroll(world, events)
    return world, events


def _complete_constructions(world: WorldState, events: list[Event]) -> None:
    for company in world.companies:
        for building in company.buildings:
            if building.ready_at == world.tick:
                events.append(
                    Event(
                        world.tick,
                        "building_completed",
                        company.id,
                        {
                            "building_id": building.id,
                            "kind": building.kind,
                            "level": building.level,
                        },
                    )
                )


def _apply_action(world: WorldState, action: Action, events: list[Event]) -> None:
    company = world.company(action.company_id)
    if company is None:
        return
    handler = _ACTIONS.get(action.kind)
    try:
        if handler is None:
            raise ActionRejected("unknown_action")
        payload = handler(world, company, action.params)
    except ActionRejected as exc:
        events.append(
            Event(
                world.tick,
                "action_rejected",
                company.id,
                {"action": action.kind, "reason": str(exc)},
            )
        )
        return
    events.append(Event(world.tick, f"{action.kind}_done", company.id, payload))


def _int_param(params: dict[str, Any], key: str, low: int, high: int) -> int:
    value = params.get(key)
    if not isinstance(value, int) or isinstance(value, bool) or not low <= value <= high:
        raise ActionRejected(f"invalid_{key}")
    return value


def _choice_param(params: dict[str, Any], key: str, choices: Iterable[str]) -> str:
    value = params.get(key)
    if value not in tuple(choices):
        raise ActionRejected(f"invalid_{key}")
    return value


def _pay(company: Company, amount: int) -> None:
    if company.capital < amount:
        raise ActionRejected("not_enough_capital")
    company.capital -= amount


def _check_construction_slot(world: WorldState, company: Company) -> None:
    busy = sum(1 for b in company.buildings if not b.operational(world.tick))
    if busy >= balance.MAX_CONCURRENT_CONSTRUCTIONS:
        raise ActionRejected("too_many_constructions")


def _build(world: WorldState, company: Company, params: dict[str, Any]) -> dict[str, Any]:
    kind = _choice_param(params, "kind", balance.BUILDINGS)
    setting = None
    if kind == "test_lab":
        setting = _choice_param({"grade": "commodity", **params}, "grade", balance.GRADES)
        if balance.MIN_TEST_LAB_LEVEL[setting] > 1:
            raise ActionRejected("level_too_low")
    _check_construction_slot(world, company)
    _pay(company, balance.level_cost(kind, 1, company.archetype))
    building = Building(
        id=world.new_id(),
        kind=kind,
        level=1,
        ready_at=world.tick + balance.level_build_ticks(kind, 1, world.ticks_per_day),
        setting=setting,
    )
    company.buildings.append(building)
    return {"building_id": building.id, "kind": kind, "ready_at": building.ready_at}


def _upgrade(world: WorldState, company: Company, params: dict[str, Any]) -> dict[str, Any]:
    building = company.building(_int_param(params, "building_id", 1, 2**31))
    if building is None:
        raise ActionRejected("invalid_building_id")
    if not building.operational(world.tick):
        raise ActionRejected("building_busy")
    if building.level >= balance.MAX_BUILDING_LEVEL:
        raise ActionRejected("max_level")
    _check_construction_slot(world, company)
    level = building.level + 1
    _pay(company, balance.level_cost(building.kind, level, company.archetype))
    building.level = level
    building.progress = 0
    building.ready_at = world.tick + balance.level_build_ticks(
        building.kind, level, world.ticks_per_day
    )
    return {"building_id": building.id, "level": level, "ready_at": building.ready_at}


def _hire(world: WorldState, company: Company, params: dict[str, Any]) -> dict[str, Any]:
    count = _int_param(params, "count", 1, 100)
    if company.engineers + count > company.capacity("office", world.tick):
        raise ActionRejected("no_office_space")
    _pay(company, count * balance.HIRE_COST)
    company.engineers += count
    return {"count": count, "engineers": company.engineers}


def _fire(world: WorldState, company: Company, params: dict[str, Any]) -> dict[str, Any]:
    count = _int_param(params, "count", 1, max(1, company.engineers))
    if count > company.engineers:
        raise ActionRejected("invalid_count")
    company.engineers -= count
    return {"count": count, "engineers": company.engineers}


def _configure(world: WorldState, company: Company, params: dict[str, Any]) -> dict[str, Any]:
    building = company.building(_int_param(params, "building_id", 1, 2**31))
    if building is None or building.kind != "test_lab":
        raise ActionRejected("invalid_building_id")
    grade = _choice_param(params, "grade", balance.GRADES)
    if building.level < balance.MIN_TEST_LAB_LEVEL[grade]:
        raise ActionRejected("level_too_low")
    building.setting = grade
    return {"building_id": building.id, "grade": grade}


_ACTIONS: dict[str, Callable[[WorldState, Company, dict[str, Any]], dict[str, Any]]] = {
    "build": _build,
    "upgrade": _upgrade,
    "hire": _hire,
    "fire": _fire,
    "configure": _configure,
}


def _produce(world: WorldState, company: Company, events: list[Event]) -> None:
    power = company.capacity("grid", world.tick)
    engineers = company.engineers
    producers = sorted(
        (b for b in company.buildings if b.kind in PRODUCERS and b.operational(world.tick)),
        key=lambda b: b.id,
    )
    for building in producers:
        spec = balance.BUILDINGS[building.kind]
        need_power = spec.power_kw * building.level
        need_engineers = spec.engineers * building.level
        if need_power > power:
            reason = "no_power"
        elif need_engineers > engineers:
            reason = "no_engineers"
        else:
            power -= need_power
            engineers -= need_engineers
            run = _run_fab if building.kind == "fab" else _run_test_lab
            reason = run(world, company, building)
        if reason != building.idle_reason:
            building.idle_reason = reason
            events.append(
                Event(
                    world.tick,
                    "building_idle" if reason else "building_running",
                    company.id,
                    {"building_id": building.id, "kind": building.kind, "reason": reason},
                )
            )


def _take_daily_quota(world: WorldState, building: Building) -> int:
    """Advance the building's accumulator and return the whole units due this tick.

    Most ticks owe zero units; callers keep the previous idle reason then, or it would
    flap between running and idle every few ticks.
    """
    rate = balance.BUILDINGS[building.kind].output_per_day * building.level
    building.progress += rate
    due = building.progress // world.ticks_per_day
    building.progress %= world.ticks_per_day
    return due


def _carried_reason(building: Building) -> str | None:
    if building.idle_reason in ("no_wafers", "storage_full"):
        return building.idle_reason
    return None


def _free_storage(world: WorldState, company: Company) -> int:
    return max(0, company.capacity("warehouse", world.tick) - company.stored_units())


def _run_fab(world: WorldState, company: Company, building: Building) -> str | None:
    due = _take_daily_quota(world, building)
    if due == 0:
        return _carried_reason(building)
    made = min(due, _free_storage(world, company))
    if made:
        company.add(balance.WAFER, made)
    return "storage_full" if made < due else None


def _run_test_lab(world: WorldState, company: Company, building: Building) -> str | None:
    grade = building.setting or "commodity"
    per_wafer = balance.chips_per_wafer(grade, company.archetype)
    due = _take_daily_quota(world, building)
    if due == 0:
        return _carried_reason(building)
    wafers = min(due, company.amount(balance.WAFER))
    reason = "no_wafers" if wafers < due else None
    room = _free_storage(world, company) // (per_wafer - 1)
    if wafers > room:
        wafers = room
        reason = "storage_full"
    if wafers:
        company.add(balance.WAFER, -wafers)
        company.add(balance.chip(grade), wafers * per_wafer)
    return reason


def _payroll(world: WorldState, events: list[Event]) -> None:
    for company in world.companies:
        amount = company.engineers * balance.SALARY_PER_DAY
        company.capital -= amount
        events.append(Event(world.tick, "payroll", company.id, {"amount": amount}))
        if company.capital < 0:
            events.append(Event(world.tick, "overdrawn", company.id, {"capital": company.capital}))
