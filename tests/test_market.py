import pytest

from bitfamine.engine import Action, WorldState, balance, found_company, market, new_world, step

TPD = 96
HBM = balance.chip("hbm")
WAFER = balance.WAFER


@pytest.fixture
def world() -> WorldState:
    state = new_world("seed", ticks_per_day=TPD)
    found_company(state, "Seller", "fab_startup")
    found_company(state, "Buyer", "data_center")
    found_company(state, "Broker", "broker")
    state.company(1).add(HBM, 1_000)
    state.company(3).add(HBM, 1_000)
    return state


def order(company_id, side, price, amount, item=HBM):
    return Action(
        company_id, "place_order", {"item": item, "side": side, "price": price, "amount": amount}
    )


def total_money(world):
    escrow = sum(o.price * o.amount for o in world.market.orders if o.side == "buy")
    return sum(c.capital for c in world.companies) + escrow


def total_goods(world, item=HBM):
    held = sum(c.amount(item) for c in world.companies)
    return held + sum(o.amount for o in world.market.orders if o.side == "sell" and o.item == item)


def kinds(events):
    return [e.kind for e in events]


def test_world_quotes_bracket_test_prices(world):
    assert market.world_bid(world, HBM) < 2_450 < 2_600 < market.world_ask(world, HBM)


def test_players_trade_at_resting_price(world):
    world, _ = step(world, [order(1, "sell", 2_450, 100)])
    world, events = step(world, [order(2, "buy", 2_550, 60)])
    seller, buyer = world.company(1), world.company(2)
    assert buyer.amount(HBM) == 60
    assert buyer.capital == balance.START_CAPITAL - 60 * 2_450
    fee = balance.trade_fee(60 * 2_450, "fab_startup")
    assert seller.capital == balance.START_CAPITAL + 60 * 2_450 - fee
    assert world.market.order(world.market.orders[0].id).amount == 40
    assert "trade" in kinds(events)


def test_player_trades_do_not_move_reference_price(world):
    reference = world.market.prices[HBM]
    world, _ = step(world, [order(1, "sell", 90_000, 10), order(2, "buy", 90_000, 10)])
    assert world.company(2).amount(HBM) == 10
    assert world.market.prices[HBM] == reference
    assert world.market.last_trade[HBM] == 90_000


def test_buy_escrow_and_cancel_refund(world):
    world, _ = step(world, [order(2, "buy", 100, 50, item=WAFER)])
    assert world.company(2).capital == balance.START_CAPITAL - 100 * 50
    order_id = world.market.orders[0].id
    world, events = step(world, [Action(2, "cancel_order", {"order_id": order_id})])
    assert world.company(2).capital == balance.START_CAPITAL
    assert world.market.orders == []
    assert "cancel_order_done" in kinds(events)


def test_cannot_cancel_foreign_order(world):
    world, _ = step(world, [order(1, "sell", 99_999, 5)])
    order_id = world.market.orders[0].id
    world, events = step(world, [Action(2, "cancel_order", {"order_id": order_id})])
    assert events[0].payload["reason"] == "invalid_order_id"


def test_sell_escrow_and_expiry(world):
    world, _ = step(world, [order(1, "sell", 99_999, 5)])
    assert world.company(1).amount(HBM) == 995
    for _ in range(balance.ORDER_LIFETIME_DAYS * TPD):
        world, events = step(world, [])
    assert "order_expired" in kinds(events)
    assert world.company(1).amount(HBM) == 1_000
    assert world.market.orders == []


@pytest.mark.parametrize(
    ("action", "reason"),
    [
        (order(2, "sell", 100, 1), "not_enough_goods"),
        (order(2, "buy", 10**8, 10**6), "no_storage"),
        (order(2, "buy", 10**6, 9_000), "not_enough_capital"),
        (order(2, "buy", 0, 1), "invalid_price"),
        (order(2, "buy", 100, 1, item="gold"), "invalid_item"),
        (order(2, "hold", 100, 1), "invalid_side"),
    ],
)
def test_order_validation(world, action, reason):
    world, events = step(world, [action])
    assert events[0].payload["reason"] == reason
    assert world.company(2).capital == balance.START_CAPITAL


def test_self_trade_is_refused(world):
    world, events = step(world, [order(1, "sell", 99_999, 5), order(1, "buy", 99_999, 1)])
    assert events[-1].payload["reason"] == "self_trade"


def test_world_buys_at_its_bid_and_price_falls(world):
    reference = world.market.prices[HBM]
    world, events = step(world, [order(1, "sell", 1, 1_000)])
    bid = reference * (10_000 - balance.WORLD_SPREAD_BPS) // 10_000
    sold = 1_000 - world.market.orders[0].amount
    assert sold == balance.WORLD_DAILY_VOLUME[HBM] // TPD
    fill = next(e for e in events if e.kind == "order_filled")
    assert fill.payload["price"] == bid
    assert fill.payload["counterparty"] is None
    assert world.market.prices[HBM] < reference


def test_world_sells_at_its_ask_and_price_rises(world):
    reference = world.market.prices[HBM]
    world, _ = step(world, [order(2, "buy", 10 * reference, 10)])
    ask = market.world_ask(new_world("x", TPD), HBM)
    assert world.company(2).amount(HBM) == 10
    assert world.company(2).capital == balance.START_CAPITAL - 10 * ask
    assert world.market.prices[HBM] > reference


def test_world_liquidity_refills_but_is_capped(world):
    for _ in range(TPD):
        world, _ = step(world, [])
    cap = balance.WORLD_DAILY_VOLUME[HBM] // balance.WORLD_BUCKET_CAP_DAYS_DIVISOR
    assert market.world_available(world, HBM, "buy") == cap


def test_broker_pays_lower_fee(world):
    world, _ = step(world, [order(1, "sell", 2_450, 10), order(3, "sell", 2_450, 10)])
    world, events = step(world, [order(2, "buy", 2_450, 20)])
    fees = {
        e.company_id: e.payload["fee"]
        for e in events
        if e.kind == "order_filled" and "fee" in e.payload
    }
    assert fees[3] < fees[1]


def test_daily_demand_growth(world):
    reference = world.market.prices[WAFER]
    for _ in range(TPD):
        world, _ = step(world, [])
    assert (
        world.market.prices[WAFER]
        == reference * (10_000 + balance.DEMAND_GROWTH_BPS_PER_DAY) // 10_000
    )


def test_money_and_goods_are_conserved_between_players(world):
    money, goods = total_money(world), total_goods(world)
    actions = {
        1: [order(1, "sell", 2_500, 200), order(3, "sell", 2_450, 100)],
        2: [order(2, "buy", 2_600, 150)],
        3: [order(2, "buy", 2_550, 50)],
    }
    for tick in range(1, 6):
        world, events = step(world, actions.get(tick, []))
        fees = sum(e.payload.get("fee", 0) for e in events if e.kind == "order_filled")
        world_fills = [
            e for e in events if e.kind == "order_filled" and e.payload["counterparty"] is None
        ]
        assert not world_fills
        money -= fees
        assert total_money(world) == money
        assert total_goods(world) == goods
    assert world.company(2).amount(HBM) == 200
