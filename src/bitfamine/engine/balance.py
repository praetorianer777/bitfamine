"""Tunable numbers of the simulation.

Money is counted in cents (1 credit = 100), power in kW. Rates given "per day" are
spread over the ticks of a game day by the engine.
"""

from dataclasses import dataclass

CREDIT = 100

GRADES = ("commodity", "server", "hbm")
WAFER = "wafer"


def chip(grade: str) -> str:
    return f"chip:{grade}"


ITEMS = (WAFER, *(chip(grade) for grade in GRADES))

ARCHETYPES = ("fab_startup", "module_assembler", "broker", "data_center")

START_CAPITAL = 10_000 * CREDIT
START_ENGINEERS = 5
START_REPUTATION = 50
START_BUILDINGS = ("office", "warehouse", "grid")

HIRE_COST = 300 * CREDIT
SALARY_PER_DAY = 50 * CREDIT
MAX_CONCURRENT_CONSTRUCTIONS = 2
MAX_BUILDING_LEVEL = 5


@dataclass(frozen=True)
class BuildingSpec:
    cost: int
    build_hours: int
    power_kw: int = 0
    engineers: int = 0
    output_per_day: int = 0
    capacity: int = 0


BUILDINGS: dict[str, BuildingSpec] = {
    "office": BuildingSpec(cost=2_000 * CREDIT, build_hours=12, capacity=10),
    "warehouse": BuildingSpec(cost=1_500 * CREDIT, build_hours=8, capacity=10_000),
    "grid": BuildingSpec(cost=2_000 * CREDIT, build_hours=12, capacity=2_000),
    "fab": BuildingSpec(
        cost=6_000 * CREDIT, build_hours=24, power_kw=1_000, engineers=2, output_per_day=100
    ),
    "test_lab": BuildingSpec(
        cost=3_000 * CREDIT, build_hours=12, power_kw=500, engineers=1, output_per_day=60
    ),
}

CHIPS_PER_WAFER = {"commodity": 12, "server": 7, "hbm": 2}
MIN_TEST_LAB_LEVEL = {"commodity": 1, "server": 1, "hbm": 2}

FAB_STARTUP_FAB_DISCOUNT_PERCENT = 25
MODULE_ASSEMBLER_YIELD_BONUS_PERCENT = 15


def level_cost(kind: str, level: int, archetype: str) -> int:
    """Cost of building `kind` up to `level` (level 1 = new building)."""
    cost = BUILDINGS[kind].cost * 2 ** (level - 1)
    if kind == "fab" and archetype == "fab_startup":
        cost = cost * (100 - FAB_STARTUP_FAB_DISCOUNT_PERCENT) // 100
    return cost


def level_build_ticks(kind: str, level: int, ticks_per_day: int) -> int:
    hours = BUILDINGS[kind].build_hours * level
    return max(1, hours * ticks_per_day // 24)


def chips_per_wafer(grade: str, archetype: str) -> int:
    chips = CHIPS_PER_WAFER[grade]
    if archetype == "module_assembler":
        chips = chips * (100 + MODULE_ASSEMBLER_YIELD_BONUS_PERCENT) // 100
    return chips


BASE_PRICES = {
    WAFER: 20 * CREDIT,
    chip("commodity"): 2 * CREDIT,
    chip("server"): 5 * CREDIT,
    chip("hbm"): 25 * CREDIT,
}

MAX_OPEN_ORDERS = 20
ORDER_LIFETIME_DAYS = 3
MAX_ORDER_PRICE = 1_000_000 * CREDIT
MAX_ORDER_AMOUNT = 1_000_000

TRADE_FEE_BPS = 200
BROKER_TRADE_FEE_BPS = 50

WORLD_DAILY_VOLUME = {
    WAFER: 2_000,
    chip("commodity"): 20_000,
    chip("server"): 10_000,
    chip("hbm"): 2_000,
}
WORLD_BUCKET_CAP_DAYS_DIVISOR = 4
WORLD_SPREAD_BPS = 500
WORLD_PRICE_IMPACT_BPS = 2_000
DEMAND_GROWTH_BPS_PER_DAY = 100
MIN_PRICE = 1


def trade_fee(value: int, archetype: str) -> int:
    bps = BROKER_TRADE_FEE_BPS if archetype == "broker" else TRADE_FEE_BPS
    return value * bps // 10_000
