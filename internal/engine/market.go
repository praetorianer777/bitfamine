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
	_, standing := p["standing"]
	var amount int64
	if standing {
		if side != "sell" {
			return nil, reject("invalid_side")
		}
		if _, err := intParam(p, "standing", 1, 1); err != nil {
			return nil, err
		}
	} else if amount, err = intParam(p, "amount", 1, MaxOrderAmount); err != nil {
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
		if other.Item != item || other.Side == side || other.Amount == 0 || other.Standing {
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

	if standing {
		for _, o := range own {
			if o.Standing && o.Item == item {
				o.Floor = price
				o.Price = max(price, WorldBid(w, item))
				return map[string]any{"order_id": o.ID, "item": item, "side": side, "price": price, "standing": true}, nil
			}
		}
	}
	order := Order{
		ID:         w.NewID(),
		CompanyID:  c.ID,
		Item:       item,
		Side:       side,
		Price:      price,
		Waiting:    amount,
		PlacedTick: w.Tick,
		ExpiresAt:  w.Tick + OrderLifetimeDays*w.TicksPerDay,
	}
	switch {
	case side == "buy":
		order.takeUp(c, incomingUnits(w, c), c.Capital)
	case standing:
		order.Standing, order.Floor = true, price
		order.Price = max(price, WorldBid(w, item))
		order.offerSpare(w, c)
	default:
		order.takeStock(c, c.Amount(item)-w.Reserved(c, item))
	}
	w.Market.Orders = append(w.Market.Orders, order)
	payload := map[string]any{
		"order_id": order.ID, "item": item, "side": side, "price": price, "amount": amount,
	}
	if standing {
		payload["standing"] = true
	}
	if order.Waiting > 0 {
		payload["waiting"], payload["waiting_for"] = order.Waiting, order.WaitingFor
	}
	return payload, nil
}

// incomingUnits are the units the company's buy orders have room reserved for.
func incomingUnits(w *World, c *Company) int64 {
	var sum int64
	for _, o := range w.Market.Orders {
		if o.CompanyID == c.ID && o.Side == "buy" {
			sum += o.Amount
		}
	}
	return sum
}

// takeUp turns as many waiting units into ordered ones as budget pays for and
// the storage holds besides the incoming units.
func (o *Order) takeUp(c *Company, incoming, budget int64) {
	affordable, room := max(0, budget)/o.Price, max(0, c.FreeStorage()-incoming)
	n := min(o.Waiting, affordable, room)
	c.Capital -= n * o.Price
	o.Amount += n
	o.Waiting -= n
	switch {
	case o.Waiting == 0:
		o.WaitingFor = ""
	case room <= affordable:
		o.WaitingFor = "no_storage"
	default:
		o.WaitingFor = "not_enough_capital"
	}
}

// takeStock turns as many waiting units into offered ones as the available
// stock has.
func (o *Order) takeStock(c *Company, available int64) {
	n := min(o.Waiting, max(0, available))
	c.Add(o.Item, -n)
	o.Amount += n
	o.Waiting -= n
	o.WaitingFor = ""
	if o.Waiting > 0 {
		o.WaitingFor = "not_enough_goods"
	}
}

// offerSpare adds what the company has beyond its contracts and the input of
// its own labs and lines to its standing order.
func (o *Order) offerSpare(w *World, c *Company) {
	n := max(0, c.Amount(o.Item)-w.Reserved(c, o.Item)-c.inputStock(w, o.Item))
	c.Add(o.Item, -n)
	o.Amount += n
}

// followBid keeps standing orders at the world's bid. In four played rounds
// goods piled up unnoticed because the bid had fallen below a limit or an order
// had run out. While the company buys the same goods, the order rests:
// otherwise its own purchase was refused as a trade with itself.
func followBid(w *World) {
	for i := range w.Market.Orders {
		if o := &w.Market.Orders[i]; o.Standing {
			o.Price = max(o.Floor, WorldBid(w, o.Item))
			o.ExpiresAt = w.Tick + OrderLifetimeDays*w.TicksPerDay
			if o.crossesOwn(w) {
				w.Company(o.CompanyID).Add(o.Item, o.Amount)
				o.Amount = 0
			}
		}
	}
}

// inputStock is how much of the item the company's labs and lines need in stock
// to go on working. Buildings run one after the other, so what a lab makes
// after the line had its turn has to last until the line's next one. Modules
// that wait to be installed count as well.
func (c *Company) inputStock(w *World, item string) int64 {
	var perDay, once int64
	for i := range c.Buildings {
		b := &c.Buildings[i]
		once += b.ToInstall[item]
		if !b.Operational() || b.Paused {
			continue
		}
		if used := -c.flow(b, item); used > 0 {
			perDay += used * w.SpeedFactor()
			if b.Kind == "assembly_line" {
				once += 2 * Recipes[cmp.Or(b.Setting, "dimm")].Chips
			}
		}
	}
	return ceilDiv(perDay*InputStockTicks, w.TicksPerDay) + once
}

// crossesOwn tells whether the order would trade with another one of its own
// company. One that waits altogether does not stop the other from being placed,
// so it has to go on waiting for as long as the other is open.
func (o *Order) crossesOwn(w *World) bool {
	return slices.ContainsFunc(w.Market.Orders, func(other Order) bool {
		if other.CompanyID != o.CompanyID || other.Item != o.Item || other.Side == o.Side || other.Amount == 0 || other.Standing {
			return false
		}
		return o.Side == "buy" && o.Price >= other.Price || o.Side == "sell" && o.Price <= other.Price
	})
}

func (o *Order) done() bool { return o.Amount <= 0 && o.Waiting == 0 && !o.Standing }

// resumeOrders lets waiting orders take up what sales, freed storage and new
// goods allow, oldest first. The running costs the day has run up so far and the
// goods its contracts and its own labs and lines need stay untouched: an order
// placed hours ago must not push the company into the red, break a contract or
// starve a line.
func resumeOrders(w *World) {
	for i := range w.Market.Orders {
		o := &w.Market.Orders[i]
		if o.Waiting == 0 && !o.Standing || o.crossesOwn(w) {
			continue
		}
		c := w.Company(o.CompanyID)
		if o.Standing {
			o.offerSpare(w, c)
			continue
		}
		if o.Side == "sell" {
			o.takeStock(c, c.Amount(o.Item)-w.Reserved(c, o.Item)-c.inputStock(w, o.Item))
			continue
		}
		o.takeUp(c, incomingUnits(w, c), c.Capital-accruedCosts(w, c))
	}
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
	followBid(w)
	expire(w, events)
	refillBuckets(w)
	for _, item := range Items {
		matchPlayers(w, item, events)
		fillFromWorld(w, item, events)
	}
	w.Market.Orders = slices.DeleteFunc(w.Market.Orders, func(o Order) bool { return o.done() })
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
	refillCampaigns(w)
	refillPartners(w)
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
		// Below the world's bid nothing changes hands even once the world has
		// had enough: whoever lists low to be sure to sell means the world's
		// price. Cheaper deals between companies are what contracts are for.
		if bid.Price < WorldBid(w, item) {
			break
		}
		resting := ask
		if earlier(bid, ask) {
			resting = bid
		}
		// With the world sold out, a loose limit on a buy order once paid 390 for
		// what the world had just asked 343 for.
		price := max(min(resting.Price, max(ask.Price, WorldAsk(w, item))), WorldBid(w, item))
		settle(w, item, min(bid.Amount, ask.Amount), price, bid, ask, events)
		if bid.Amount == 0 {
			bids = bids[1:]
		}
		if ask.Amount == 0 {
			asks = asks[1:]
		}
	}
}

// fillFromWorld trades the orders the world's quote satisfies. When the world
// cannot take them all, every company gets the same share and what one cannot
// use goes to the others. The limit does not count for the share: served by
// price, sellers would undercut each other down to a cent although the world
// pays its bid to all of them.
func fillFromWorld(w *World, item string, events *[]Event) {
	for _, side := range Sides {
		price, worldSide := WorldAsk(w, item), "sell"
		if side == "sell" {
			price, worldSide = WorldBid(w, item), "buy"
		}
		orders := slices.DeleteFunc(book(w, item, side), func(o *Order) bool {
			if side == "sell" {
				return o.Price > price
			}
			return o.Price < price
		})
		if side == "sell" {
			orders = sellToCampaigns(w, item, price, orders, events)
			orders = sellToPartners(w, item, price, orders, events)
		}
		shares := worldShares(w, orders, WorldAvailable(w, item, worldSide))
		for _, o := range orders {
			amount := min(o.Amount, shares[o.CompanyID])
			if amount == 0 {
				continue
			}
			shares[o.CompanyID] -= amount
			if side == "sell" {
				settle(w, item, amount, price, nil, o, events)
			} else {
				settle(w, item, amount, price, o, nil, events)
			}
			worldTraded(w, item, worldSide, amount)
		}
	}
}

// sellToCampaigns fills sell orders from the customers of their company's
// campaign, before the company gets its share of everyone else's demand. It
// returns the orders with units left.
func sellToCampaigns(w *World, item string, price int64, orders []*Order, events *[]Event) []*Order {
	return slices.DeleteFunc(orders, func(o *Order) bool {
		k := RunningCampaign(w, item, o.CompanyID)
		if k == nil {
			return false
		}
		if n := min(o.Amount, k.Room/w.TicksPerDay); n > 0 {
			settle(w, item, n, price, nil, o, events)
			k.Room -= n * w.TicksPerDay
			soldToWorld(w, item, n)
		}
		return o.Amount == 0
	})
}

func soldToWorld(w *World, item string, units int64) {
	s := w.Market.Segments[item]
	s.Flow += units
	w.Market.Segments[item] = s
}

// worldShares splits the available units evenly between the companies with
// orders, none getting more than it ordered. Units that do not divide go to
// one company each, starting with another one every tick.
func worldShares(w *World, orders []*Order, available int64) map[int64]int64 {
	wanted, shares := map[int64]int64{}, map[int64]int64{}
	var open []int64
	for _, o := range orders {
		if wanted[o.CompanyID] == 0 {
			open = append(open, o.CompanyID)
		}
		wanted[o.CompanyID] += o.Amount
	}
	slices.Sort(open)
	for available > 0 && len(open) > 0 {
		n := int64(len(open))
		each, rest := available/n, available%n
		for i, id := range open {
			part := each
			if (int64(i)+w.Tick)%n < rest {
				part++
			}
			part = min(part, wanted[id]-shares[id])
			shares[id] += part
			available -= part
		}
		open = slices.DeleteFunc(open, func(id int64) bool { return shares[id] == wanted[id] })
	}
	return shares
}

func worldTraded(w *World, item, side string, amount int64) {
	w.Market.WorldBuckets[bucketKey(side, item)] -= amount * w.TicksPerDay
	if side == "sell" {
		amount = -amount
	}
	soldToWorld(w, item, amount)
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
			bonus = seller.brandBonus(value) + seller.focusBonus(item, amount, value)
			seller.Capital += bonus
			seller.Stats.Revenue += bonus
		}
		if buyer == nil && seller.Archetype != "broker" && !seller.IsNPC {
			w.Market.BrokerPot += value * BrokerShareBPS / 10_000
		}
		seller.Stats.Trades++
		count(&seller.Stats.Sold, item, amount)
		count(&seller.Stats.SoldValue, item, value)
		if !seller.IsNPC {
			count(&seller.Day.Sold, item, amount)
		}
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
