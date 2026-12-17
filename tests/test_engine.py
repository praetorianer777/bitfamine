import json

import pytest

from bitfamine.engine import Action, WorldState, balance, found_company, new_world, step

TPD = 96


@pytest.fixture
def world() -> WorldState:
    state = new_world("seed", ticks_per_day=TPD)
    found_company(state, "Acme Memory", "fab_startup")
    found_company(state, "Bytes R Us", "module_assembler")
    return state


def run(state, ticks, actions_at=None):
    actions_at = actions_at or {}
    events = []
    for _ in range(ticks):
        state, new_events = step(state, actions_at.get(state.tick + 1, []))
        events.extend(new_events)
    return state, events


def kinds(events, company_id=None):
    return [e.kind for e in events if company_id is None or e.company_id == company_id]


def test_step_does_not_mutate_input(world):
    before = json.dumps(world.to_dict(), sort_keys=True)
    step(world, [Action(1, "build", {"kind": "fab"})])
    assert json.dumps(world.to_dict(), sort_keys=True) == before


def test_state_survives_json_roundtrip(world):
    world, _ = step(world, [Action(1, "build", {"kind": "test_lab", "grade": "server"})])
    data = json.loads(json.dumps(world.to_dict()))
    assert WorldState.from_dict(data) == world


def test_replay_is_deterministic(world):
    actions = {1: [Action(1, "build", {"kind": "fab"})], 5: [Action(2, "hire", {"count": 2})]}
    first, first_events = run(world, 2 * TPD, actions)
    second, second_events = run(world, 2 * TPD, actions)
    assert first == second
    assert first_events == second_events


def test_fab_startup_builds_cheaper_fab(world):
    world, events = step(
        world, [Action(1, "build", {"kind": "fab"}), Action(2, "build", {"kind": "fab"})]
    )
    fab_cost = balance.BUILDINGS["fab"].cost
    assert world.company(1).capital == balance.START_CAPITAL - fab_cost * 3 // 4
    assert world.company(2).capital == balance.START_CAPITAL - fab_cost
    assert kinds(events) == ["build_done", "build_done"]


def test_construction_takes_time_and_then_produces(world):
    world, events = run(world, 1, {1: [Action(1, "build", {"kind": "fab"})]})
    fab = world.company(1).buildings[-1]
    assert fab.ready_at == 1 + TPD
    world, events = run(world, TPD - 1)
    assert "building_completed" not in kinds(events, 1)
    assert world.company(1).amount(balance.WAFER) == 0
    world, events = run(world, 1 + TPD)
    assert "building_completed" in kinds(events, 1)
    per_day = balance.BUILDINGS["fab"].output_per_day
    assert world.company(1).amount(balance.WAFER) == (TPD + 1) * per_day // TPD


def test_rejections_are_reported_not_raised(world):
    bad = [
        Action(1, "build", {"kind": "casino"}),
        Action(1, "build", {"kind": "test_lab", "grade": "hbm"}),
        Action(1, "hire", {"count": 999}),
        Action(1, "hire", {"count": "5"}),
        Action(1, "upgrade", {"building_id": 12345}),
        Action(1, "teleport", {}),
    ]
    world, events = step(world, bad)
    reasons = [e.payload["reason"] for e in events if e.kind == "action_rejected"]
    assert reasons == [
        "invalid_kind",
        "level_too_low",
        "invalid_count",
        "invalid_count",
        "invalid_building_id",
        "unknown_action",
    ]
    assert world.company(1).capital == balance.START_CAPITAL


def test_construction_slots_are_limited(world):
    actions = [Action(1, "build", {"kind": "warehouse"}) for _ in range(3)]
    _, events = step(world, actions)
    assert kinds(events) == ["build_done", "build_done", "action_rejected"]


def test_hiring_needs_office_space_and_money(world):
    world, events = step(world, [Action(1, "hire", {"count": 5}), Action(1, "hire", {"count": 1})])
    assert world.company(1).engineers == 10
    assert world.company(1).capital == balance.START_CAPITAL - 5 * balance.HIRE_COST
    assert events[-1].payload["reason"] == "no_office_space"


def test_payroll_once_per_day(world):
    world, events = run(world, TPD)
    assert kinds(events, 1) == ["payroll"]
    expected = balance.START_CAPITAL - balance.START_ENGINEERS * balance.SALARY_PER_DAY
    assert world.company(1).capital == expected


def _ready_company(world, archetype_index=1, *extra_kinds):
    """Give company `archetype_index` finished buildings of the given kinds."""
    company = world.company(archetype_index)
    company.capital += 100_000 * balance.CREDIT
    for kind in extra_kinds:
        world, _ = step(world, [Action(company.id, "build", {"kind": kind})])
        world, _ = run(world, TPD)
    return world


def test_test_lab_turns_wafers_into_chips(world):
    world = _ready_company(world, 2, "test_lab")
    world.company(2).add(balance.WAFER, 1_000)
    world, _ = run(world, TPD)
    company = world.company(2)
    wafers_used = 1_000 - company.amount(balance.WAFER)
    assert wafers_used == balance.BUILDINGS["test_lab"].output_per_day
    per_wafer = balance.chips_per_wafer("commodity", "module_assembler")
    assert per_wafer > balance.CHIPS_PER_WAFER["commodity"]
    assert company.amount(balance.chip("commodity")) == wafers_used * per_wafer


def test_hbm_needs_test_lab_level_two(world):
    world = _ready_company(world, 2, "test_lab")
    lab = next(b for b in world.company(2).buildings if b.kind == "test_lab")
    world, events = step(world, [Action(2, "configure", {"building_id": lab.id, "grade": "hbm"})])
    assert events[0].payload["reason"] == "level_too_low"
    world, _ = step(world, [Action(2, "upgrade", {"building_id": lab.id})])
    world, _ = run(world, 2 * TPD)
    world, events = step(world, [Action(2, "configure", {"building_id": lab.id, "grade": "hbm"})])
    assert kinds(events, 2)[0] == "configure_done"


def test_idle_reasons_are_reported_once(world):
    world, events = run(world, 2 * TPD, {1: [Action(2, "build", {"kind": "test_lab"})]})
    idle = [e for e in events if e.kind == "building_idle"]
    assert len(idle) == 1
    assert idle[0].payload["reason"] == "no_wafers"

    world.company(2).add(balance.WAFER, 10)
    world, events = run(world, 2)
    assert "building_running" in kinds(events, 2)


def test_power_limits_production(world):
    world = _ready_company(world, 1, "fab", "fab", "test_lab")
    world, _ = run(world, 1)
    idle = {
        b.kind: b.idle_reason for b in world.company(1).buildings if b.kind in ("fab", "test_lab")
    }
    assert idle == {"fab": None, "test_lab": "no_power"}


def test_engineers_limit_production(world):
    world = _ready_company(world, 1, "fab", "fab")
    world, _ = step(world, [Action(1, "fire", {"count": 2})])
    world, _ = run(world, 1)
    idle = {b.idle_reason for b in world.company(1).buildings if b.kind == "fab"}
    assert idle == {None, "no_engineers"}


def test_full_warehouse_stops_fab(world):
    world = _ready_company(world, 1, "fab")
    company = world.company(1)
    company.add(balance.chip("server"), company.capacity("warehouse", world.tick))
    wafers = company.amount(balance.WAFER)
    world, _ = run(world, TPD)
    fab = next(b for b in world.company(1).buildings if b.kind == "fab")
    assert fab.idle_reason == "storage_full"
    assert world.company(1).amount(balance.WAFER) == wafers


def test_power_restored_clears_idle_reason(world):
    world = _ready_company(world, 1, "fab", "fab", "test_lab")
    world, _ = run(world, 1)
    lab = next(b for b in world.company(1).buildings if b.kind == "test_lab")
    world.company(1).add(balance.WAFER, 1_000)
    world, _ = step(world, [Action(1, "fire", {"count": 4})])
    lab = world.company(1).building(lab.id)
    assert lab.idle_reason is None
