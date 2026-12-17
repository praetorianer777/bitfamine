"""The exchange: player order books plus "the world" as a market maker of last resort.

Player orders match against each other first (price-time priority, trade at the
resting order's price). Whatever still crosses the world's quotes is then filled by
the world, from a per-item liquidity bucket that refills every tick.

Only world fills move the reference price. Trades between players do not: otherwise
two colluding players could trade at an absurd price to pull the reference up and
then sell to the world at the inflated quote.
"""

from typing import Any

from bitfamine.engine import balance
from bitfamine.engine.model import Company, Event, Order, WorldState
from bitfamine.engine.params import ActionRejected, choice_param, int_param, pay

SIDES = ("buy", "sell")


def world_ask(world: WorldState, item: str) -> int:
    price = world.market.prices[item]
    return -(-price * (10_000 + balance.WORLD_SPREAD_BPS) // 10_000)


def world_bid(world: WorldState, item: str) -> int:
    price = world.market.prices[item]
    return max(balance.MIN_PRICE, price * (10_000 - balance.WORLD_SPREAD_BPS) // 10_000)


def world_available(world: WorldState, item: str, side: str) -> int:
    """Units the world is willing to sell (side="sell") or buy (side="buy") right now."""
    return world.market.world_buckets.get(f"{side}:{item}", 0) // world.ticks_per_day


def place_order(world: WorldState, company: Company, params: dict[str, Any]) -> dict[str, Any]:
    item = choice_param(params, "item", balance.ITEMS)
    side = choice_param(params, "side", SIDES)
    price = int_param(params, "price", balance.MIN_PRICE, balance.MAX_ORDER_PRICE)
    amount = int_param(params, "amount", 1, balance.MAX_ORDER_AMOUNT)

    own = [o for o in world.market.orders if o.company_id == company.id]
    if len(own) >= balance.MAX_OPEN_ORDERS:
        raise ActionRejected("too_many_orders")
    for other in own:
        if other.item != item or other.side == side:
            continue
        crosses = price >= other.price if side == "buy" else price <= other.price
        if crosses:
            raise ActionRejected("self_trade")

    if side == "buy":
        incoming = sum(o.amount for o in own if o.side == "buy")
        if amount + incoming > company.free_storage(world.tick):
            raise ActionRejected("no_storage")
        pay(company, price * amount)
    else:
        if company.amount(item) < amount:
            raise ActionRejected("not_enough_goods")
        company.add(item, -amount)

    order = Order(
        id=world.new_id(),
        company_id=company.id,
        item=item,
        side=side,
        price=price,
        amount=amount,
        placed_tick=world.tick,
        expires_at=world.tick + balance.ORDER_LIFETIME_DAYS * world.ticks_per_day,
    )
    world.market.orders.append(order)
    return {"order_id": order.id, "item": item, "side": side, "price": price, "amount": amount}


def cancel_order(world: WorldState, company: Company, params: dict[str, Any]) -> dict[str, Any]:
    order = world.market.order(int_param(params, "order_id", 1, 2**31))
    if order is None or order.company_id != company.id:
        raise ActionRejected("invalid_order_id")
    _release(world, order)
    return {"order_id": order.id, "amount": order.amount}


def clear(world: WorldState, events: list[Event]) -> None:
    _expire(world, events)
    _refill_buckets(world)
    for item in balance.ITEMS:
        _match_players(world, item, events)
        _fill_from_world(world, item, events)
    world.market.orders = [o for o in world.market.orders if o.amount > 0]


def daily(world: WorldState) -> None:
    for item, price in world.market.prices.items():
        grown = price * (10_000 + balance.DEMAND_GROWTH_BPS_PER_DAY) // 10_000
        world.market.prices[item] = max(price + 1, grown)


def _release(world: WorldState, order: Order) -> None:
    company = world.company(order.company_id)
    if order.side == "buy":
        company.capital += order.price * order.amount
    else:
        company.add(order.item, order.amount)
    world.market.orders.remove(order)


def _expire(world: WorldState, events: list[Event]) -> None:
    for order in [o for o in world.market.orders if o.expires_at <= world.tick]:
        events.append(
            Event(
                world.tick,
                "order_expired",
                order.company_id,
                {"order_id": order.id, "amount": order.amount},
            )
        )
        _release(world, order)


def _refill_buckets(world: WorldState) -> None:
    # Buckets hold units scaled by ticks_per_day, so adding the daily volume each tick
    # refills exactly one day's volume per day without rounding loss.
    buckets = world.market.world_buckets
    for item, daily_volume in balance.WORLD_DAILY_VOLUME.items():
        cap = daily_volume * world.ticks_per_day // balance.WORLD_BUCKET_CAP_DAYS_DIVISOR
        for side in SIDES:
            key = f"{side}:{item}"
            buckets[key] = min(cap, buckets.get(key, 0) + daily_volume)


def _book(world: WorldState, item: str, side: str) -> list[Order]:
    orders = [o for o in world.market.orders if o.item == item and o.side == side and o.amount]
    if side == "buy":
        return sorted(orders, key=lambda o: (-o.price, o.placed_tick, o.id))
    return sorted(orders, key=lambda o: (o.price, o.placed_tick, o.id))


def _match_players(world: WorldState, item: str, events: list[Event]) -> None:
    bids = _book(world, item, "buy")
    asks = _book(world, item, "sell")
    while bids and asks and bids[0].price >= asks[0].price:
        bid, ask = bids[0], asks[0]
        resting = bid if (bid.placed_tick, bid.id) < (ask.placed_tick, ask.id) else ask
        amount = min(bid.amount, ask.amount)
        _settle(world, item, amount, resting.price, bid, ask, events)
        if bid.amount == 0:
            bids.pop(0)
        if ask.amount == 0:
            asks.pop(0)


def _fill_from_world(world: WorldState, item: str, events: list[Event]) -> None:
    for bid in _book(world, item, "buy"):
        price = world_ask(world, item)
        amount = min(bid.amount, world_available(world, item, "sell"))
        if bid.price < price or amount == 0:
            break
        _settle(world, item, amount, price, bid, None, events)
        _world_traded(world, item, "sell", amount)
    for ask in _book(world, item, "sell"):
        price = world_bid(world, item)
        amount = min(ask.amount, world_available(world, item, "buy"))
        if ask.price > price or amount == 0:
            break
        _settle(world, item, amount, price, None, ask, events)
        _world_traded(world, item, "buy", amount)


def _world_traded(world: WorldState, item: str, side: str, amount: int) -> None:
    market = world.market
    market.world_buckets[f"{side}:{item}"] -= amount * world.ticks_per_day
    price = market.prices[item]
    shift = price * balance.WORLD_PRICE_IMPACT_BPS * amount
    shift //= 10_000 * balance.WORLD_DAILY_VOLUME[item]
    # The world selling means players are buying, which pushes the price up.
    price = price + shift if side == "sell" else price - shift
    market.prices[item] = max(balance.MIN_PRICE, price)


def _settle(
    world: WorldState,
    item: str,
    amount: int,
    price: int,
    bid: Order | None,
    ask: Order | None,
    events: list[Event],
) -> None:
    value = price * amount
    buyer = world.company(bid.company_id) if bid else None
    seller = world.company(ask.company_id) if ask else None
    if bid and buyer:
        bid.amount -= amount
        buyer.capital += (bid.price - price) * amount
        buyer.add(item, amount)
        events.append(
            Event(
                world.tick,
                "order_filled",
                buyer.id,
                {
                    "order_id": bid.id,
                    "item": item,
                    "side": "buy",
                    "amount": amount,
                    "price": price,
                    "counterparty": seller.id if seller else None,
                },
            )
        )
    if ask and seller:
        ask.amount -= amount
        fee = balance.trade_fee(value, seller.archetype)
        seller.capital += value - fee
        events.append(
            Event(
                world.tick,
                "order_filled",
                seller.id,
                {
                    "order_id": ask.id,
                    "item": item,
                    "side": "sell",
                    "amount": amount,
                    "price": price,
                    "fee": fee,
                    "counterparty": buyer.id if buyer else None,
                },
            )
        )
    world.market.last_trade[item] = price
    events.append(
        Event(
            world.tick, "trade", None, {"item": item, "amount": amount, "price": price}, public=True
        )
    )
