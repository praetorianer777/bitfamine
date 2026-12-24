package engine

import (
	"maps"
	"slices"
)

// Hostile takeovers (docs/CONCEPT.md §4.5): every player company has
// TotalShares shares. Others buy them from the company at a premium over
// what they are worth, so the company never loses by a sale. A holding of
// NoticeShares is announced publicly, and its holder has to wait NoticeDays
// before it may buy more. The company defends by buying shares back from the
// largest holder at what they are worth, a day after they were bought, or by
// allies buying shares themselves. Whoever holds more than half takes
// the company over: it plays on as a subsidiary that pays its parent a
// dividend every midnight and may not act against it, until it buys enough
// shares back.

const (
	TotalShares = 100
	// ControlShares is the holding that takes a company over.
	ControlShares   = TotalShares/2 + 1
	MaxSharesPerDay = 10
	MinSharePrice   = 10 * Credit
	// TakeoverPremium percent over their worth is what buyers pay.
	TakeoverPremium = 25
	// BuyBackPremium percent over their worth is what buying shares back costs.
	BuyBackPremium = 10
	// BuyBackMaxPercent of what a holder paid is what it gets back at least
	// before it shares further gains with the company.
	BuyBackMaxPercent = 150
	// NoticeShares is the holding that is announced and starts the wait.
	NoticeShares     = 25
	NoticeDays       = 3
	DividendBPS      = 200
	MinDividendFloor = 5_000 * Credit
)

// SharesPerDay is how many shares of one company a buyer may buy a day. Like
// the notice it follows the round's speed, or a fast round would be over
// before a takeover.
func SharesPerDay(w *World) int64 { return min(NoticeShares, MaxSharesPerDay*w.SpeedFactor()) }

// NoticeLength is how many days a buyer waits after the notice, at least one
// so that the target has a day to react.
func NoticeLength(w *World) int64 {
	speed := w.SpeedFactor()
	return max(1, (NoticeDays+speed-1)/speed)
}

// ShareValue is what the company's shares are priced and counted by: its
// value and its stakes in others at theirs. Without the stakes, money parked in
// them would make the company cheap to buy. The others' own stakes do not
// count, or two companies holding each other would have no end.
func ShareValue(w *World, c *Company) int64 {
	value := max(0, Value(w, c))
	for i := range w.Companies {
		if other := &w.Companies[i]; other.Shares[c.ID] > 0 {
			value += max(0, Value(w, other)) * other.Shares[c.ID] / TotalShares
		}
	}
	return value
}

// ShareCost is what a buyer pays the company for n of its shares now. The
// money goes to the company and raises its value, so every share costs more
// than the one before: at one price for all, a large block would be worth more
// to the buyer than it cost. A share alone is worth the company's value over
// the shares it still holds afterwards; at that price the company neither
// gains nor loses by the sale.
func ShareCost(w *World, c *Company, n int64) int64 {
	value, own, cost := ShareValue(w, c), c.OwnShares(), int64(0)
	for range n {
		price := max(MinSharePrice, value/max(1, own-1)) * (100 + TakeoverPremium) / 100
		cost, value, own = cost+price, value+price, own-1
	}
	return cost
}

// BuyBackCost is what the company pays for n of its shares, the reverse of
// ShareCost with a smaller premium. The holder cannot refuse, so it gets more
// than the shares are worth; the lock on young shares (FreeShares) keeps
// rivals from living off it. Priced share by share, a block costs
// the same as its slices. Once they are worth more than BuyBackMaxPercent of what
// the holder paid, company and holder share the gain: in round 13, at full
// price, whoever bought into the small companies first lived off their
// buy-backs, and in round 15, at a fixed limit, waiting until the last day took
// the whole gain from the holders.
func BuyBackCost(w *World, c *Company, n int64) int64 {
	value, own, cost := ShareValue(w, c), c.OwnShares(), int64(0)
	var paid int64
	if holder := w.Company(BuyBackHolder(w, c)); holder != nil && holder.ID != c.ParentID {
		paid = holder.StakeCost[c.ID] / c.Shares[holder.ID]
	}
	for range n {
		worth := max(MinSharePrice, value/(own+1))
		price := worth * (100 + BuyBackPremium) / 100
		if paid > 0 {
			price = min(price, max(MinSharePrice, paid*BuyBackMaxPercent/100, (paid+worth)/2))
		}
		cost, value, own = cost+price, max(0, value-price), own+1
	}
	return cost
}

// BuyBackCounts is what n shares bought back for cost add to the company's
// value in the score. The other holders bear their part of the cost, so it is
// more than n percent of the value.
func BuyBackCounts(w *World, c *Company, n, cost int64) int64 {
	value, own := ShareValue(w, c), c.OwnShares()
	return max(0, value-cost)*(own+n)/TotalShares - value*own/TotalShares + cost
}

// NoticeEnds is the tick from which the holder may buy more shares of the
// company, 0 when no notice runs.
func NoticeEnds(w *World, c *Company, holder int64) int64 {
	since, ok := c.Noticed[holder]
	if end := since + NoticeLength(w)*w.TicksPerDay; ok && w.Tick < end {
		return end
	}
	return 0
}

// ShareLot are shares bought at one time.
type ShareLot struct {
	Holder int64 `json:"holder"`
	Shares int64 `json:"shares"`
	Tick   int64 `json:"tick"`
}

// lockTicks is how long bought shares are locked. A purchase happens in the tick
// after the order, so a full day from there would end one tick after the buyer's
// day is over: three players of round 16 were refused at the time they had noted.
func lockTicks(w *World) int64 { return w.TicksPerDay - 1 }

// FreeShares is how many of the holder's shares the company can buy back now.
// Those bought within the last day are locked. Each purchase locks only its
// own shares, or an attacker could shield a holding by adding to it daily. On
// the round's last day nothing is locked, or a purchase just before it could
// not be answered.
func FreeShares(w *World, c *Company, holder int64) int64 {
	free := c.Shares[holder]
	if SharesClosed(w) {
		return free
	}
	for _, l := range c.Lots {
		if l.Holder == holder && w.Tick-l.Tick < lockTicks(w) {
			free -= l.Shares
		}
	}
	return max(0, free)
}

// UnlockTick is when the next of the holder's locked shares can be bought back,
// 0 if none is locked.
func UnlockTick(w *World, c *Company, holder int64) int64 {
	if FreeShares(w, c, holder) == c.Shares[holder] {
		return 0
	}
	for _, l := range c.Lots {
		if l.Holder == holder && w.Tick-l.Tick < lockTicks(w) {
			return l.Tick + lockTicks(w)
		}
	}
	return 0
}

// BuyBackHolder is the company from which c would buy shares back now: the one
// with most free shares, the oldest among equals, or 0.
func BuyBackHolder(w *World, c *Company) int64 {
	var holder, most int64
	for _, id := range slices.Sorted(maps.Keys(c.Shares)) {
		if free := FreeShares(w, c, id); free > most {
			holder, most = id, free
		}
	}
	return holder
}

// HeldOutside is how many of the company's shares other companies hold.
func (c *Company) HeldOutside() int64 {
	var sum int64
	for _, n := range c.Shares {
		sum += n
	}
	return sum
}

// OwnShares is how many of its shares the company holds itself.
func (c *Company) OwnShares() int64 { return TotalShares - c.HeldOutside() }

// withinLimit refuses a trade in shares that costs more than the optional
// max_cost. Others who buy in the same tick can multiply the price the buyer
// was shown.
func withinLimit(p Params, cost int64) error {
	if _, given := p["max_cost"]; !given {
		return nil
	}
	limit, err := intParam(p, "max_cost", 1, 1<<50)
	if err != nil {
		return err
	}
	if cost > limit {
		return reject("share_price_moved")
	}
	return nil
}

// SharesClosed tells whether the round's last day has begun, on which nobody
// buys shares of others: the target would have no time to buy them back.
func SharesClosed(w *World) bool { return w.EndTick > 0 && w.Tick >= w.EndTick-w.TicksPerDay }

// SharesOpenPart of the round passes before anyone buys shares of others: on the
// first days companies grow tenfold, and a stake bought then cost next to
// nothing.
const SharesOpenPart = 5

// SharesOpenTick is the tick from which companies buy shares of others.
func SharesOpenTick(w *World) int64 { return w.EndTick / SharesOpenPart }

func buyShares(w *World, c *Company, p Params) (map[string]any, error) {
	if c.IsNPC || c.ParentID != 0 {
		return nil, reject("not_allowed")
	}
	if SharesClosed(w) {
		return nil, reject("shares_closed")
	}
	if w.Tick < SharesOpenTick(w) {
		return nil, reject("shares_not_open")
	}
	id, err := intParam(p, "target_id", 1, 1<<40)
	if err != nil {
		return nil, err
	}
	target := w.Company(id)
	if target == nil || target.ID == c.ID || target.IsNPC {
		return nil, reject("invalid_target")
	}
	day := w.Tick / w.TicksPerDay
	bought := int64(0)
	if c.SharesDay.Day == day {
		bought = c.SharesDay.Bought[target.ID]
	}
	n, err := intParam(p, "shares", 1, SharesPerDay(w))
	if err != nil {
		return nil, err
	}
	if bought+n > SharesPerDay(w) {
		return nil, reject("share_limit")
	}
	if n > target.OwnShares() {
		return nil, reject("not_enough_shares")
	}
	if NoticeEnds(w, target, c.ID) > 0 {
		return nil, reject("takeover_notice")
	}
	cost := ShareCost(w, target, n)
	if err := withinLimit(p, cost); err != nil {
		return nil, err
	}
	if err := pay(c, cost); err != nil {
		return nil, err
	}
	target.Capital += cost
	if target.Shares == nil {
		target.Shares = map[int64]int64{}
	}
	target.Shares[c.ID] += n
	target.Lots = append(slices.DeleteFunc(target.Lots, func(l ShareLot) bool { return w.Tick-l.Tick >= w.TicksPerDay }),
		ShareLot{Holder: c.ID, Shares: n, Tick: w.Tick})
	if c.StakeCost == nil {
		c.StakeCost = map[int64]int64{}
	}
	c.StakeCost[target.ID] += cost
	c.countShares(w, target.ID, n)
	out := map[string]any{"target_id": target.ID, "target": target.Name, "buyer": c.Name, "shares": n, "price": cost / n,
		"cost": cost, "held": target.Shares[c.ID], notifyKey: target.ID, notifyKindKey: "shares_bought_by"}
	if target.ParentID == 0 && target.Shares[c.ID] >= ControlShares {
		target.ParentID = c.ID
		out["takeover"] = true
		out[publicKey] = Event{Tick: w.eventTick(), Kind: "takeover", CompanyID: c.ID, Public: true,
			Payload: map[string]any{"parent": c.Name, "subsidiary": target.Name, "held": target.Shares[c.ID]}}
	} else if _, noticed := target.Noticed[c.ID]; !noticed && target.Shares[c.ID] >= NoticeShares {
		if target.Noticed == nil {
			target.Noticed = map[int64]int64{}
		}
		target.Noticed[c.ID] = w.Tick
		out["notice"], out["days"] = true, NoticeLength(w)
		out[publicKey] = Event{Tick: w.eventTick(), Kind: "takeover_notice", CompanyID: c.ID, Public: true,
			Payload: map[string]any{"buyer": c.Name, "target": target.Name, "held": target.Shares[c.ID], "days": NoticeLength(w)}}
	}
	return out, nil
}

func buyBack(w *World, c *Company, p Params) (map[string]any, error) {
	n, err := intParam(p, "shares", 1, TotalShares)
	if err != nil {
		return nil, err
	}
	holder := BuyBackHolder(w, c)
	if holder == 0 {
		if c.HeldOutside() > 0 {
			return nil, reject("shares_locked")
		}
		return nil, reject("no_outside_shares")
	}
	n = min(n, FreeShares(w, c, holder))
	cost := BuyBackCost(w, c, n)
	if err := withinLimit(p, cost); err != nil {
		return nil, err
	}
	if err := pay(c, cost); err != nil {
		return nil, err
	}
	seller := w.Company(holder)
	if seller != nil {
		seller.Capital += cost
		// What was bought back uses up the holder's daily limit: buying the same
		// shares again at once, at the price the buy-back had lowered, was a money
		// pump in round 16.
		seller.countShares(w, c.ID, n)
		if paid, ok := seller.StakeCost[c.ID]; ok {
			seller.StakeCost[c.ID] = paid - paid*n/c.Shares[holder]
		}
	}
	c.Shares[holder] -= n
	if c.Shares[holder] == 0 {
		delete(c.Shares, holder)
	}
	if c.Shares[holder] < NoticeShares {
		delete(c.Noticed, holder)
	}
	out := map[string]any{"holder_id": holder, "shares": n, "price": cost / n, "cost": cost,
		notifyKey: holder, notifyKindKey: "shares_bought_back"}
	if c.ParentID == holder && c.Shares[holder] < ControlShares {
		c.ParentID = 0
		out["independent"] = true
		parent := ""
		if seller != nil {
			parent = seller.Name
		}
		out[publicKey] = Event{Tick: w.eventTick(), Kind: "independence", CompanyID: c.ID, Public: true,
			Payload: map[string]any{"name": c.Name, "parent": parent}}
	}
	return out, nil
}

// payDividends runs at midnight: subsidiaries pay their parent a share of
// their capital above a floor.
func payDividends(w *World, events *[]Event) {
	for i := range w.Companies {
		c := &w.Companies[i]
		parent := w.Company(c.ParentID)
		if parent == nil {
			continue
		}
		d := max(0, c.Capital-MinDividendFloor) * DividendBPS / 10_000
		if d == 0 {
			continue
		}
		c.Capital -= d
		parent.Capital += d
		emit(events, w, "dividend_paid", c.ID, map[string]any{"parent": parent.Name, "amount": d})
		emit(events, w, "dividend_received", parent.ID, map[string]any{"subsidiary": c.Name, "amount": d})
	}
}

// hostileKinds are actions a subsidiary may not aim at its parent, by the
// parameter naming the target.
var hostileKinds = map[string]string{"spy": "target_id", "poach": "target_id", "sue": "defendant_id",
	"plant_rumor": "target_id", "buy_shares": "target_id"}

func againstParent(c *Company, a Action) bool {
	key, ok := hostileKinds[a.Kind]
	if !ok || c.ParentID == 0 {
		return false
	}
	id, err := intParam(a.Params, key, 1, 1<<40)
	return err == nil && id == c.ParentID
}

func (c *Company) countShares(w *World, target, n int64) {
	if day := w.Tick / w.TicksPerDay; c.SharesDay.Day != day || c.SharesDay.Bought == nil {
		c.SharesDay = SharesDay{Day: day, Bought: map[int64]int64{}}
	}
	c.SharesDay.Bought[target] += n
}

// SharesDay counts the shares a company bought today, or had bought back from
// it, per target.
type SharesDay struct {
	Day    int64           `json:"day"`
	Bought map[int64]int64 `json:"bought,omitempty"`
}
