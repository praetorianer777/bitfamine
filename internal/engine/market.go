package engine

// The exchange: player order books plus "the world" as a market maker of last
// resort.
//
// Player orders match against each other first (price-time priority, trade at the
// resting order's price). Whatever still crosses the world's quotes is then filled
// by the world, from a per-item liquidity bucket that refills every tick.
//
// Only world fills count as supply in the world's demand model (demand.go).
// Trades between players do not: otherwise two colluding players could trade
// in circles to fake a shortage and sell to the world at the inflated quote.

import (
	"cmp"
	"slices"
)

var Sides = []string{"buy", "sell"}

func WorldAsk(w *World, item string) int64 {
	price := w.Market.Prices[item]
	return ceilDiv(price*(10_000+WorldSpreadBPS), 10_000)
}

func WorldBid(w *World, item string) int64 {
	price := w.Market.Prices[item]
	return max(MinPrice, price*(10_000-WorldSpreadBPS)/10_000)
}

func ceilDiv(a, b int64) int64 { return (a + b - 1) / b }

func bucketKey(side, item string) string { return side + ":" + item }

// WorldAvailable is how many units the world sells (side "sell") or buys (side
// "buy") right now.
func WorldAvailable(w *World, item, side string) int64 {
	return w.Market.WorldBuckets[bucketKey(side, item)] / w.TicksPerDay
}

func placeOrder(w *World, c *Company, p Params) (map[string]any, error) {
	item, err := choiceParam(p, "item", Items)
	if err != nil {
		return nil, err
	}
	side, err := choiceParam(p, "side", Sides)
	if err != nil {
		return nil, err
	}
	price, err := intParam(p, "price", MinPrice, MaxOrderPrice)
	if err != nil {
		return nil, err
	}
	amount, err := intParam(p, "amount", 1, MaxOrderAmount)
	if err != nil {
		return nil, err
	}

	var own []*Order
	for i := range w.Market.Orders {
		if w.Market.Orders[i].CompanyID == c.ID {
			own = append(own, &w.Market.Orders[i])
		}
	}
	if len(own) >= MaxOpenOrders {
		return nil, reject("too_many_orders")
	}
	for _, other := range own {
		if other.Item != item || other.Side == side {
			continue
		}
		crosses := price <= other.Price
		if side == "buy" {
			crosses = price >= other.Price
		}
		if crosses {
			return nil, reject("self_trade")
		}
	}

	if side == "buy" {
		var incoming int64
		for _, o := range own {
			if o.Side == "buy" {
				incoming += o.Amount
			}
		}
		if amount+incoming > c.FreeStorage() {
			return nil, reject("no_storage")
		}
		if err := pay(c, price*amount); err != nil {
			return nil, err
		}
	} else {
		if c.Amount(item) < amount {
			return nil, reject("not_enough_goods")
		}
		c.Add(item, -amount)
	}

	order := Order{
		ID:         w.NewID(),
		CompanyID:  c.ID,
		Item:       item,
		Side:       side,
		Price:      price,
		Amount:     amount,
		PlacedTick: w.Tick,
		ExpiresAt:  w.Tick + OrderLifetimeDays*w.TicksPerDay,
	}
	w.Market.Orders = append(w.Market.Orders, order)
	return map[string]any{
		"order_id": order.ID, "item": item, "side": side, "price": price, "amount": amount,
	}, nil
}

func cancelOrder(w *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "order_id", 1, 1<<31)
	if err != nil {
		return nil, err
	}
	order := w.Market.Order(id)
	if order == nil || order.CompanyID != c.ID {
		return nil, reject("invalid_order_id")
	}
	amount := order.Amount
	release(w, id)
	return map[string]any{"order_id": id, "amount": amount}, nil
}

func clearMarket(w *World, events *[]Event) {
	ensureSegments(w)
	expire(w, events)
	refillBuckets(w)
	for _, item := range Items {
		matchPlayers(w, item, events)
		fillFromWorld(w, item, events)
	}
	w.Market.Orders = slices.DeleteFunc(w.Market.Orders, func(o Order) bool { return o.Amount == 0 })
	settleSegments(w)
}

// release hands an order's escrow back to its owner and removes the order.
func release(w *World, id int64) {
	i := slices.IndexFunc(w.Market.Orders, func(o Order) bool { return o.ID == id })
	order := w.Market.Orders[i]
	c := w.Company(order.CompanyID)
	if order.Side == "buy" {
		c.Capital += order.Price * order.Amount
	} else {
		c.Add(order.Item, order.Amount)
	}
	w.Market.Orders = slices.Delete(w.Market.Orders, i, i+1)
}

func expire(w *World, events *[]Event) {
	var due []Order
	for _, o := range w.Market.Orders {
		if o.ExpiresAt <= w.Tick {
			due = append(due, o)
		}
	}
	for _, o := range due {
		emit(events, w, "order_expired", o.CompanyID, map[string]any{
			"order_id": o.ID, "amount": o.Amount,
		})
		release(w, o.ID)
	}
}

// refillBuckets tops up the world's liquidity: it buys up to its demand and sells
// up to its outside supply. Buckets hold units scaled by ticks_per_day, so adding
// the daily rate each tick refills exactly one day's volume per day without
// rounding loss.
func refillBuckets(w *World) {
	for _, item := range Items {
		rates := map[string]int64{"buy": Demand(w, item), "sell": OutsideSupply(w, item)}
		for _, side := range Sides {
			daily := rates[side]
			key := bucketKey(side, item)
			limit := daily * w.TicksPerDay / WorldBucketCapDaysDivisor
			w.Market.WorldBuckets[key] = min(limit, w.Market.WorldBuckets[key]+daily)
		}
	}
}

// book returns pointers into Market.Orders, best price first, then oldest. They
// stay valid while orders are only filled, not added or removed.
func book(w *World, item, side string) []*Order {
	var orders []*Order
	for i := range w.Market.Orders {
		o := &w.Market.Orders[i]
		if o.Item == item && o.Side == side && o.Amount > 0 {
			orders = append(orders, o)
		}
	}
	slices.SortFunc(orders, func(a, b *Order) int {
		byPrice := cmp.Compare(a.Price, b.Price)
		if side == "buy" {
			byPrice = -byPrice
		}
		return cmp.Or(byPrice, cmp.Compare(a.PlacedTick, b.PlacedTick), cmp.Compare(a.ID, b.ID))
	})
	return orders
}

func earlier(a, b *Order) bool {
	return a.PlacedTick < b.PlacedTick || (a.PlacedTick == b.PlacedTick && a.ID < b.ID)
}

func matchPlayers(w *World, item string, events *[]Event) {
	bids := book(w, item, "buy")
	asks := book(w, item, "sell")
	for len(bids) > 0 && len(asks) > 0 && bids[0].Price >= asks[0].Price {
		bid, ask := bids[0], asks[0]
		// Nobody trades with a rival at a worse price than the world gives while
		// it still trades: rivals would fish for orders with loose limits.
		if n := min(bid.Amount, WorldAvailable(w, item, "sell")); n > 0 && ask.Price > WorldAsk(w, item) {
			settle(w, item, n, WorldAsk(w, item), bid, nil, events)
			worldTraded(w, item, "sell", n)
			if bid.Amount == 0 {
				bids = bids[1:]
			}
			continue
		}
		if n := min(ask.Amount, WorldAvailable(w, item, "buy")); n > 0 && bid.Price < WorldBid(w, item) {
			settle(w, item, n, WorldBid(w, item), nil, ask, events)
			worldTraded(w, item, "buy", n)
			if ask.Amount == 0 {
				asks = asks[1:]
			}
			continue
		}
		resting := ask
		if earlier(bid, ask) {
			resting = bid
		}
		settle(w, item, min(bid.Amount, ask.Amount), resting.Price, bid, ask, events)
		if bid.Amount == 0 {
			bids = bids[1:]
		}
		if ask.Amount == 0 {
			asks = asks[1:]
		}
	}
}

func fillFromWorld(w *World, item string, events *[]Event) {
	for _, bid := range book(w, item, "buy") {
		price := WorldAsk(w, item)
		amount := min(bid.Amount, WorldAvailable(w, item, "sell"))
		if bid.Price < price || amount == 0 {
			break
		}
		settle(w, item, amount, price, bid, nil, events)
		worldTraded(w, item, "sell", amount)
	}
	for _, ask := range book(w, item, "sell") {
		price := WorldBid(w, item)
		amount := min(ask.Amount, WorldAvailable(w, item, "buy"))
		if ask.Price > price || amount == 0 {
			break
		}
		settle(w, item, amount, price, nil, ask, events)
		worldTraded(w, item, "buy", amount)
	}
}

func worldTraded(w *World, item, side string, amount int64) {
	w.Market.WorldBuckets[bucketKey(side, item)] -= amount * w.TicksPerDay
	s := w.Market.Segments[item]
	if side == "buy" {
		s.Flow += amount
	} else {
		s.Flow -= amount
	}
	w.Market.Segments[item] = s
}

func settle(w *World, item string, amount, price int64, bid, ask *Order, events *[]Event) {
	value := price * amount
	var buyer, seller *Company
	if bid != nil {
		buyer = w.Company(bid.CompanyID)
	}
	if ask != nil {
		seller = w.Company(ask.CompanyID)
	}
	counterparty := func(c *Company) any {
		if c == nil {
			return nil
		}
		return c.ID
	}
	if buyer != nil {
		bid.Amount -= amount
		buyer.Capital += (bid.Price - price) * amount
		buyer.Add(item, amount)
		buyer.Stats.Trades++
		count(&buyer.Stats.BoughtValue, item, value)
		emit(events, w, "order_filled", buyer.ID, map[string]any{
			"order_id": bid.ID, "item": item, "side": "buy", "amount": amount, "price": price,
			"counterparty": counterparty(seller),
		})
	}
	if seller != nil {
		ask.Amount -= amount
		fee := TradeFee(value, seller.Archetype)
		seller.Capital += value - fee
		seller.Stats.Revenue += value - fee
		seller.Stats.Fees += fee
		var bonus int64
		if buyer == nil {
			bonus = seller.brandBonus(value)
			seller.Capital += bonus
			seller.Stats.Revenue += bonus
		}
		if buyer == nil && seller.Archetype != "broker" && !seller.IsNPC {
			w.Market.BrokerPot += value * BrokerShareBPS / 10_000
		}
		seller.Stats.Trades++
		count(&seller.Stats.Sold, item, amount)
		count(&seller.Stats.SoldValue, item, value)
		countSale(w, seller, item, amount, price)
		emit(events, w, "order_filled", seller.ID, map[string]any{
			"order_id": ask.ID, "item": item, "side": "sell", "amount": amount, "price": price,
			"fee": fee, "bonus": bonus, "counterparty": counterparty(buyer),
		})
	}
	w.Market.LastTrade[item] = price
	*events = append(*events, Event{Tick: w.Tick, Kind: "trade", Public: true,
		Payload: map[string]any{"item": item, "amount": amount, "price": price}})
}

// payBrokers runs at midnight and splits the day's broker share.
func payBrokers(w *World, events *[]Event) {
	var brokers []*Company
	for i := range w.Companies {
		if c := &w.Companies[i]; c.Archetype == "broker" && !c.IsNPC {
			brokers = append(brokers, c)
		}
	}
	pot := w.Market.BrokerPot
	w.Market.BrokerPot = 0
	if len(brokers) == 0 || pot < int64(len(brokers)) {
		return
	}
	share := pot / int64(len(brokers))
	for _, c := range brokers {
		c.Capital += share
		c.Stats.Revenue += share
		emit(events, w, "broker_share", c.ID, map[string]any{"amount": share})
	}
}
