package bot

import (
	"github.com/praetorianer777/bitfamine/internal/deal"
	"slices"

	"github.com/praetorianer777/bitfamine/internal/engine"
)

// turn collects one company's actions for one tick. It keeps its own view of
// money, buildings and staff, so that later decisions in the same turn see the
// effect of earlier ones before the engine has applied them.
type turn struct {
	w         *engine.World
	c         *engine.Company
	capital   int64
	planned   []engine.Building
	hired     int64
	cancelled []int64
	actions   []engine.Action
}

func newTurn(w *engine.World, c *engine.Company) *turn {
	return &turn{w: w, c: c, capital: c.Capital, planned: slices.Clone(c.Buildings)}
}

func (t *turn) do(kind string, p engine.Params) {
	t.actions = append(t.actions, engine.Action{CompanyID: t.c.ID, Kind: kind, Params: p})
}

// salary is what an engineer earns a day at the round's speed.
func (t *turn) salary() int64 { return engine.SalaryPerDay * t.w.SpeedFactor() }

func (t *turn) engineers() int64 { return t.c.Engineers + t.hired }

// reserve is the money a bot never spends: three days of running costs and a
// buffer.
// inputReserve is what the company keeps back when it buys inputs: those
// come back as sales within a day, so one day of costs is enough. With the
// full reserve a company short of money would stop producing and bleed out.
func (t *turn) inputReserve() int64 {
	return engine.DailyCosts(t.w, t.c).Total + t.hired*t.salary() + t.owed()
}

func (t *turn) reserve() int64 {
	daily := engine.DailyCosts(t.w, t.c).Total + t.hired*t.salary()
	return daily*3 + 1_000*engine.Credit + t.owed()
}

// owed is what the company still has to pay for deliveries of the contracts
// it buys under, counted in full so the money is there at every midnight.
func (t *turn) owed() int64 {
	var sum int64
	for _, k := range t.w.Contracts {
		if k.Status == engine.ContractActive && k.Terms.Buyer == t.c.ID {
			sum += max(0, k.Terms.UnitsPerDay*k.Terms.Days-k.Delivered) * k.Terms.Price
		}
	}
	return sum
}

func (t *turn) levels(kind string) int64 {
	var sum int64
	for _, b := range t.planned {
		if b.Kind == kind {
			sum += b.Level
		}
	}
	return sum
}

func (t *turn) underway(kind string) bool {
	for _, b := range t.planned {
		if b.Kind == kind && !b.Operational() {
			return true
		}
	}
	return false
}

func (t *turn) constructing() int {
	n := 0
	for _, b := range t.planned {
		if !b.Operational() {
			n++
		}
	}
	return n
}

// demand sums what the producers, built or planned, need of power or staff.
func (t *turn) demand(need func(engine.BuildingSpec) int64) int64 {
	var sum int64
	for _, b := range t.planned {
		sum += need(engine.Buildings[b.Kind]) * b.Level
	}
	return sum
}

func power(s engine.BuildingSpec) int64     { return s.PowerKW }
func engineers(s engine.BuildingSpec) int64 { return s.Engineers }

func (t *turn) build(kind, grade string) bool {
	if t.constructing() >= t.c.MaxSites() {
		return false
	}
	cost := t.c.LevelCost(kind, 1)
	if t.capital-cost < t.reserve() {
		return false
	}
	p := engine.Params{"kind": kind}
	switch {
	case grade == "":
	case kind == "assembly_line":
		p["product"] = grade
	default:
		p["grade"] = grade
	}
	t.do("build", p)
	t.capital -= cost
	t.planned = append(t.planned,
		engine.Building{Kind: kind, Level: 1, Constructing: true, Setting: grade})
	return true
}

func (t *turn) hire(count int64) bool {
	room := t.c.Capacity("office") - t.engineers()
	if room < count {
		if !t.underway("office") {
			t.build("office", "")
		}
		return false
	}
	cost := count * engine.HireCost
	if t.capital-cost < t.reserve()+count*t.salary()*3 {
		return false
	}
	t.do("hire", engine.Params{"count": count})
	t.capital -= cost
	t.hired += count
	return true
}

// grow adds one producer, but first the grid and the staff it will need. It
// reports whether the producer itself was ordered.
func (t *turn) grow(kind, grade string) bool {
	spec := engine.Buildings[kind]
	gridCapacity := t.levels("grid") * engine.Buildings["grid"].Capacity
	if t.demand(power)+spec.PowerKW > gridCapacity {
		if !t.underway("grid") {
			t.build("grid", "")
		}
		return false
	}
	if missing := t.demand(engineers) + spec.Engineers - t.engineers(); missing > 0 {
		t.hire(missing)
		return false
	}
	return t.build(kind, grade)
}

// defend buys shares back from the largest holder once its holding was
// announced, until it is below the notice again. It comes before the
// strategy, so the money goes there before it goes into growth.
func (t *turn) defend() {
	holder := engine.BuyBackHolder(t.w, t.c)
	over := min(t.c.Shares[holder]-engine.NoticeShares+1, engine.FreeShares(t.w, t.c, holder))
	if holder == 0 || over <= 0 {
		return
	}
	for n := over; n > 0; n-- {
		cost := engine.BuyBackCost(t.w, t.c, n)
		if t.capital-cost >= t.inputReserve() {
			t.do("buy_back", engine.Params{"shares": n})
			t.capital -= cost
			return
		}
	}
}

// keepStorage adds a warehouse once the stock fills 70% of the space.
func (t *turn) keepStorage() {
	capacity := t.levels("warehouse") * engine.Buildings["warehouse"].Capacity
	if t.c.StoredUnits()*10 > capacity*7 && !t.underway("warehouse") {
		t.build("warehouse", "")
	}
}

func (t *turn) orders(item, side string) []engine.Order {
	var own []engine.Order
	for _, o := range t.w.Market.Orders {
		if o.CompanyID == t.c.ID && o.Item == item && o.Side == side {
			own = append(own, o)
		}
	}
	return own
}

func (t *turn) cancel(o engine.Order) {
	t.do("cancel_order", engine.Params{"order_id": o.ID})
	t.cancelled = append(t.cancelled, o.ID)
	if o.Side == "buy" {
		t.capital += o.Price * o.Amount
	}
}

// incoming counts the units the company's buy orders will still bring in, as the
// engine does when it checks storage for a new buy order.
func (t *turn) incoming() int64 {
	var sum int64
	for _, o := range t.w.Market.Orders {
		if o.CompanyID == t.c.ID && o.Side == "buy" && !slices.Contains(t.cancelled, o.ID) {
			sum += o.Amount
		}
	}
	return sum
}

func (t *turn) place(item, side string, price, amount int64) {
	t.do("place_order", engine.Params{"item": item, "side": side, "price": price, "amount": amount})
	if side == "buy" {
		t.capital -= price * amount
	}
}

// sell offers the stock above keep at the world's bid, once at least batch units
// are on hand and no earlier offer is still open.
func (t *turn) sell(item string, keep, batch int64) {
	price := engine.WorldBid(t.w, item)
	stock := t.c.Amount(item)
	keep += deal.Due(t.w, t.c.ID, item)
	open := false
	for _, o := range t.orders(item, "sell") {
		// An order below the bid is still filled at the bid; only one above it is
		// stuck.
		if o.Price > price {
			t.cancel(o)
			stock += o.Amount
		} else {
			open = true
		}
	}
	if amount := stock - keep; !open && amount >= max(1, batch) {
		t.place(item, "sell", price, amount)
	}
}

// buy keeps about want units of item on hand, paying the world's ask. It tops up
// once stock and open buy orders fall below half of want.
func (t *turn) buy(item string, want int64) {
	price := engine.WorldAsk(t.w, item)
	have := t.c.Amount(item)
	// A sale left from before, say of chips a line stopped using, would trade
	// with the purchase.
	for _, o := range t.orders(item, "sell") {
		t.cancel(o)
		have += o.Amount
	}
	for _, o := range t.orders(item, "buy") {
		if o.Price < price {
			t.cancel(o)
		} else {
			have += o.Amount
		}
	}
	if have*2 > want {
		return
	}
	amount := min(want-have,
		t.c.FreeStorage()-t.incoming(),
		(t.capital-t.inputReserve())/price)
	if amount > 0 {
		t.place(item, "buy", price, amount)
	}
}

// worthMaking tells whether the world still pays at least 70% of the base price.
func (t *turn) worthMaking(item string) bool {
	return engine.WorldBid(t.w, item)*10 >= engine.BasePrices[item]*7
}

// invest puts money the company can spare twice over into the research
// program it has got least far with, and into a first level of security once
// it has research worth stealing. A small company grows faster by building.
func (t *turn) invest() {
	if engine.Value(t.w, t.c) < engine.StakesValue {
		return
	}
	spare := t.capital - t.reserve()
	if t.c.Security == 0 && len(t.c.Research) > 0 {
		if cost := engine.SecurityCost(1); spare > 2*cost {
			t.do("raise_security", engine.Params{})
			t.capital -= cost
			spare -= cost
		}
	}
	if t.c.Project != nil {
		return
	}
	best := engine.ResearchTracks[0]
	for _, track := range engine.ResearchTracks {
		if t.c.Research[track] < t.c.Research[best] {
			best = track
		}
	}
	level := t.c.Research[best] + 1
	if level > engine.MaxResearchLevel || spare < 2*engine.ResearchCost(level) {
		return
	}
	t.do("research", engine.Params{"track": best})
	t.capital -= engine.ResearchCost(level)
}

// megaproject starts the next stage once the company can pay for it twice.
func (t *turn) megaproject() {
	m := t.c.Megaproject
	if spare := t.capital - t.reserve(); engine.SharesClosed(t.w) && m.Next() <= engine.MegaprojectStages && spare > engine.Credit {
		t.do("megaproject", engine.Params{"amount": spare})
		t.capital -= spare
		return
	}
	cost := engine.MegaprojectCost(m.Stage + 1)
	if m.ReadyAt > 0 || m.Stage >= engine.MegaprojectStages || t.capital-t.reserve() < 2*cost {
		return
	}
	t.do("megaproject", engine.Params{})
	t.capital -= cost
}

// advertise runs a campaign for the item of which the company has most left
// unsold, once it has as much as the campaign's customers buy and can spare the
// cost three times over.
func (t *turn) advertise() {
	best, bestValue := "", int64(0)
	for _, item := range engine.Items {
		unsold := t.c.Amount(item)
		for _, o := range t.orders(item, "sell") {
			unsold += o.Amount
		}
		if value := unsold * engine.WorldBid(t.w, item); value > bestValue &&
			unsold >= engine.CampaignPerDay(t.w, item)*engine.CampaignLength(t.w) &&
			engine.RunningCampaign(t.w, item, t.c.ID) == nil {
			best, bestValue = item, value
		}
	}
	if best == "" {
		return
	}
	cost := engine.CampaignCost(t.w, best)
	if t.capital-t.reserve() < 3*cost {
		return
	}
	t.do("campaign", engine.Params{"item": best})
	t.capital -= cost
}

// tender bids for the big orders the company can fill from its stock and
// production: a tenth below the world's bid, as all that surplus would otherwise
// press on the price.
func (t *turn) tender() {
	for _, d := range t.w.Tenders {
		if _, bid := d.Bids[t.c.ID]; bid || !d.Open(t.w) || d.CanDeliver(t.w, t.c) < d.Units ||
			t.capital-t.reserve() < d.Deposit {
			continue
		}
		price := min(d.MaxPrice, max(engine.MinPrice, engine.WorldBid(t.w, d.Item)*9/10))
		t.do("bid_tender", engine.Params{"tender_id": d.ID, "price": price})
		t.capital -= d.Deposit
	}
}

// focus specialises the company as soon as it may, in what fits its archetype.
func (t *turn) focus() {
	if t.c.Focus == "" && engine.FocusOpen(t.w) {
		t.do("choose_focus", engine.Params{"focus": archetypeFocus[t.c.Archetype]})
	}
}

var archetypeFocus = map[string]string{"fab_startup": engine.FocusMass, "module_assembler": engine.FocusTech,
	"broker": engine.FocusTrade, "data_center": engine.FocusTrade}
