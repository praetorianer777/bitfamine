"""The world state and its JSON form.

The state is plain data: the engine copies it, changes the copy and returns it, so
a stored state plus the stored actions always reproduce the next state.
"""

import copy
from dataclasses import asdict, dataclass, field
from typing import Any

from bitfamine.engine import balance


@dataclass
class Building:
    id: int
    kind: str
    level: int
    ready_at: int
    progress: int = 0
    setting: str | None = None
    idle_reason: str | None = None

    def operational(self, tick: int) -> bool:
        return tick >= self.ready_at


@dataclass
class Company:
    id: int
    name: str
    archetype: str
    capital: int
    engineers: int
    reputation: int
    inventory: dict[str, int] = field(default_factory=dict)
    buildings: list[Building] = field(default_factory=list)
    is_npc: bool = False

    def amount(self, item: str) -> int:
        return self.inventory.get(item, 0)

    def add(self, item: str, amount: int) -> None:
        total = self.inventory.get(item, 0) + amount
        if total < 0:
            raise ValueError(f"inventory of {item} would become negative")
        if total:
            self.inventory[item] = total
        else:
            self.inventory.pop(item, None)

    def stored_units(self) -> int:
        return sum(self.inventory.values())

    def free_storage(self, tick: int) -> int:
        return max(0, self.capacity("warehouse", tick) - self.stored_units())

    def building(self, building_id: int) -> Building | None:
        return next((b for b in self.buildings if b.id == building_id), None)

    def operational(self, kind: str, tick: int) -> list[Building]:
        return [b for b in self.buildings if b.kind == kind and b.operational(tick)]

    def capacity(self, kind: str, tick: int) -> int:
        spec = balance.BUILDINGS[kind]
        return sum(spec.capacity * b.level for b in self.operational(kind, tick))


@dataclass
class Order:
    """An open exchange order. Its goods (sell) or its money (buy) are held in escrow."""

    id: int
    company_id: int
    item: str
    side: str
    price: int
    amount: int
    placed_tick: int
    expires_at: int


@dataclass
class Market:
    prices: dict[str, int] = field(default_factory=dict)
    world_buckets: dict[str, int] = field(default_factory=dict)
    last_trade: dict[str, int] = field(default_factory=dict)
    orders: list[Order] = field(default_factory=list)

    def order(self, order_id: int) -> Order | None:
        return next((o for o in self.orders if o.id == order_id), None)


@dataclass
class Event:
    tick: int
    kind: str
    company_id: int | None = None
    payload: dict[str, Any] = field(default_factory=dict)
    public: bool = False


@dataclass
class Action:
    company_id: int
    kind: str
    params: dict[str, Any] = field(default_factory=dict)


@dataclass
class WorldState:
    round_seed: str
    ticks_per_day: int
    tick: int = 0
    next_id: int = 1
    companies: list[Company] = field(default_factory=list)
    market: Market = field(default_factory=Market)

    def new_id(self) -> int:
        value = self.next_id
        self.next_id += 1
        return value

    def company(self, company_id: int) -> Company | None:
        return next((c for c in self.companies if c.id == company_id), None)

    def clone(self) -> "WorldState":
        return copy.deepcopy(self)

    def to_dict(self) -> dict[str, Any]:
        return asdict(self)

    @classmethod
    def from_dict(cls, data: dict[str, Any]) -> "WorldState":
        companies = [
            Company(
                **{k: v for k, v in c.items() if k != "buildings"},
                buildings=[Building(**b) for b in c["buildings"]],
            )
            for c in data["companies"]
        ]
        market_data = data["market"]
        market = Market(
            **{k: v for k, v in market_data.items() if k != "orders"},
            orders=[Order(**o) for o in market_data["orders"]],
        )
        rest = {k: v for k, v in data.items() if k not in ("companies", "market")}
        return cls(**rest, companies=companies, market=market)


def new_world(round_seed: str, ticks_per_day: int) -> WorldState:
    state = WorldState(round_seed=round_seed, ticks_per_day=ticks_per_day)
    state.market.prices = dict(balance.BASE_PRICES)
    return state


def found_company(state: WorldState, name: str, archetype: str, *, is_npc: bool = False) -> Company:
    """Add a company with the starting package; its buildings are ready immediately."""
    if archetype not in balance.ARCHETYPES:
        raise ValueError(f"unknown archetype {archetype!r}")
    company = Company(
        id=len(state.companies) + 1,
        name=name,
        archetype=archetype,
        capital=balance.START_CAPITAL,
        engineers=balance.START_ENGINEERS,
        reputation=balance.START_REPUTATION,
        is_npc=is_npc,
    )
    for kind in balance.START_BUILDINGS:
        company.buildings.append(Building(id=state.new_id(), kind=kind, level=1, ready_at=0))
    state.companies.append(company)
    return company
