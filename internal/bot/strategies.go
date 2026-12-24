package bot

import (
	"cmp"

	"github.com/praetorianer777/bitfamine/internal/engine"
)

func perDay(t *turn, kind string) int64 {
	return engine.Buildings[kind].OutputPerDay * t.levels(kind)
}

// chipValue is what the chips of grade from one wafer fetch at the world's bid.
func (t *turn) chipValue(grade string) int64 {
	return engine.ChipsPerWafer[grade] * engine.WorldBid(t.w, engine.Chip(grade))
}

// upkeep is what a producer of kind costs a day per unit of its output:
// power, maintenance and its engineers.
func (t *turn) upkeep(kind string) int64 {
	s := engine.Buildings[kind]
	daily := s.PowerKW*engine.PowerCostPerKWDay +
		engine.LevelCost(kind, 1, t.c.Archetype)*engine.MaintenanceBPSPerDay/10_000 +
		s.Engineers*engine.SalaryPerDay
	return daily / s.OutputPerDay
}

// bestGrade is the grade a test lab of the level makes most money with.
func (t *turn) bestGrade(level int64) string {
	best := ""
	for _, grade := range engine.Grades {
		if level >= engine.MinTestLabLevel[grade] && (best == "" || t.chipValue(grade) > t.chipValue(best)) {
			best = grade
		}
	}
	return best
}

// tune switches running test labs to the best grade once it pays 10% more than
// the current one, so labs do not flap between two grades of similar value.
func (t *turn) tune() {
	for _, b := range t.c.Buildings {
		if b.Kind != "test_lab" || !b.Operational() {
			continue
		}
		current := cmp.Or(b.Setting, "commodity")
		best := t.bestGrade(b.Level)
		if best != current && t.chipValue(best)*10 > t.chipValue(current)*11 {
			t.do("configure", engine.Params{"building_id": b.ID, "grade": best})
		}
	}
}

// sellChips sells the chips of every grade in batches of about three hours of
// the labs' output.
func (t *turn) sellChips(labUse int64) {
	for _, grade := range engine.Grades {
		t.sell(engine.Chip(grade), 0, labUse*engine.ChipsPerWafer[grade]/8)
	}
}

// integrated runs fabs and test labs side by side. It keeps a day of wafers for
// its labs, sells the chips and any wafers beyond that day, and adds labs only
// while testing a wafer, less the lab's upkeep, pays 10% more than selling it.
func integrated(t *turn) {
	t.keepStorage()
	t.tune()
	labUse := perDay(t, "test_lab")
	t.sellChips(labUse)
	t.sell(engine.Wafer, labUse, 25)
	grade := t.bestGrade(1)
	testing := (t.chipValue(grade)-t.upkeep("test_lab"))*10 > engine.WorldBid(t.w, engine.Wafer)*11
	switch {
	case testing && perDay(t, "fab") > labUse:
		t.grow("test_lab", grade)
	case t.worthMaking(engine.Wafer):
		t.grow("fab", "")
	}
}

// foundry only makes wafers and sells all of them.
func foundry(t *turn) {
	t.keepStorage()
	t.sell(engine.Wafer, 0, 25)
	if t.worthMaking(engine.Wafer) {
		t.grow("fab", "")
	}
}

// moduleMargin is what one module of product earns over its chips at the
// world's ask and its part.
func (t *turn) moduleMargin(product string) int64 {
	r := engine.Recipes[product]
	chips := engine.ChipMilliPerModule(product, t.c.Archetype) * engine.WorldAsk(t.w, r.Chip) / 1000
	return engine.WorldBid(t.w, engine.Module(product)) - chips - r.PartCost
}

// bestProduct is the product an assembly line of the level earns most with.
func (t *turn) bestProduct(level int64) string {
	best := ""
	for _, p := range engine.Products {
		if level >= engine.Recipes[p].MinLevel && (best == "" || t.moduleMargin(p) > t.moduleMargin(best)) {
			best = p
		}
	}
	return best
}

// tuneLines switches assembly lines to the best product once it earns 10%
// more than the current one, or the current one earns nothing. A line whose
// product still earns uses up its chips first: selling them at the bid to
// switch lost more than the switch won. It returns the product of every
// running line and the lines that are using up their chips.
func (t *turn) tuneLines() (products map[int64]string, draining map[int64]bool) {
	products, draining = map[int64]string{}, map[int64]bool{}
	for _, b := range t.c.Buildings {
		if b.Kind != "assembly_line" || !b.Operational() {
			continue
		}
		current := cmp.Or(b.Setting, "dimm")
		best := t.bestProduct(b.Level)
		now, then := t.moduleMargin(current), t.moduleMargin(best)
		products[b.ID] = current
		if best == current || then <= 0 || (now > 0 && then*10 <= now*11) {
			continue
		}
		if now > 0 && t.c.Amount(engine.Recipes[current].Chip) >= engine.Recipes[current].Chips {
			draining[b.ID] = true
			continue
		}
		t.do("configure", engine.Params{"building_id": b.ID, "product": best})
		products[b.ID] = best
	}
	return products, draining
}

// moduleGlut tells whether the modules on hand or in open sell orders exceed
// half a day of the lines' output.
func (t *turn) moduleGlut(lineUse int64) bool {
	var unsold int64
	for _, p := range engine.Products {
		unsold += t.c.Amount(engine.Module(p))
		for _, o := range t.orders(engine.Module(p), "sell") {
			unsold += o.Amount
		}
	}
	return unsold*2 > lineUse
}

// assembler buys chips for half a day of assembly, sells the modules and adds a
// line while a module, less the line's upkeep, earns 10% more than its chips
// and part cost. While its modules do not sell, it buys no chips and adds no
// lines.
func assembler(t *turn) {
	t.keepStorage()
	products, draining := t.tuneLines()
	lineUse := perDay(t, "assembly_line")
	glut := t.moduleGlut(lineUse)
	want, used := map[string]int64{}, map[string]bool{}
	for _, b := range t.c.Buildings {
		product, running := products[b.ID]
		if !running || t.moduleMargin(product) <= 0 {
			continue
		}
		r := engine.Recipes[product]
		used[r.Chip] = true
		if !draining[b.ID] {
			want[r.Chip] += engine.Buildings["assembly_line"].OutputPerDay * b.Level * engine.ChipMilliPerModule(product, t.c.Archetype) / 2000
		}
	}
	for _, grade := range engine.Grades {
		chip := engine.Chip(grade)
		switch {
		case !used[chip]:
			// Chips of a product the lines no longer make; an open buy for
			// them would trade with the sale.
			for _, o := range t.orders(chip, "buy") {
				t.cancel(o)
			}
			t.sell(chip, 0, 1)
		case !glut:
			t.buy(chip, want[chip])
		}
	}
	for _, p := range engine.Products {
		t.sell(engine.Module(p), 0, 1)
	}
	product := t.bestProduct(1)
	r := engine.Recipes[product]
	chips := engine.Buildings["assembly_line"].OutputPerDay * r.Chips * engine.WorldAsk(t.w, r.Chip) / 4
	if !glut && t.linesBusy() && t.capital-engine.LevelCost("assembly_line", 1, t.c.Archetype)-t.reserve() > chips &&
		t.moduleMargin(product)*10 > t.upkeep("assembly_line")*11 {
		t.grow("assembly_line", product)
	}
}

// linesBusy tells whether every assembly line is built and running, so a new
// one would not just wait for chips or money too.
func (t *turn) linesBusy() bool {
	for _, b := range t.planned {
		if b.Kind == "assembly_line" && (!b.Operational() || b.IdleReason != "") {
			return false
		}
	}
	return true
}

// trader makes a market in every item: it bids a cent above the world and asks
// a cent below it, so players trade with it before the world. Each item gets an
// equal share of its wealth and of its storage. Short of money, it sells
// everything to the world.
func trader(t *turn) {
	if t.c.Engineers > 0 {
		t.do("fire", engine.Params{"count": t.c.Engineers})
	}
	t.keepStorage()
	n := int64(len(engine.Items))
	held := map[string]int64{}
	wealth := t.capital - t.reserve()
	for _, o := range t.w.Market.Orders {
		if o.CompanyID != t.c.ID {
			continue
		}
		if o.Side == "buy" {
			wealth += o.Price * o.Amount
		} else {
			held[o.Item] += o.Amount
		}
	}
	for _, item := range engine.Items {
		held[item] += t.c.Amount(item)
		wealth += held[item] * engine.WorldBid(t.w, item)
	}
	space := t.c.Capacity("warehouse") / n
	t.grayDeals()

	for _, item := range engine.Items {
		bid := engine.WorldBid(t.w, item) + 1
		ask := engine.WorldAsk(t.w, item) - 1
		if t.capital < t.reserve() {
			for _, o := range t.orders(item, "buy") {
				t.cancel(o)
			}
			ask, bid = bid-1, 0
		}
		if ask <= bid {
			continue
		}
		t.quote(item, "sell", ask, t.c.Amount(item))
		if bid > 0 {
			t.quote(item, "buy", bid, min(max(0, wealth)/n/bid, space)-held[item])
		}
	}
}

// grayDeals tests every gray market listing it can afford to and buys
// genuine goods well below the world's bid, to sell on.
func (t *turn) grayDeals() {
	for _, l := range t.w.Gray {
		if l.Units == 0 || t.w.Tick >= l.ExpiresAt {
			continue
		}
		if !l.TestedBy(t.c.ID) && l.Available(t.w, t.c.ID) > 0 {
			if cost := l.TestCost(t.c); t.capital-cost > t.reserve() {
				t.do("test_gray", engine.Params{"listing_id": l.ID})
				t.capital -= cost
			}
			continue
		}
		if !l.TestedBy(t.c.ID) || l.Quality != "genuine" || l.Price*100 > engine.WorldBid(t.w, l.Item)*GrayMarginPercent {
			continue
		}
		units := min(l.Available(t.w, t.c.ID), t.c.FreeStorage(), max(0, t.capital-t.reserve())/l.Price)
		if units > 0 {
			t.do("buy_gray", engine.Params{"listing_id": l.ID, "units": units})
			t.capital -= units * l.Price
		}
	}
}

// GrayMarginPercent of the world's bid is the most the trader pays on the
// gray market.
const GrayMarginPercent = 90

// quote keeps a single order for item and side at price and replaces the open
// one when the price moved. For a sell, amount is the stock to add to the open
// order; for a buy, it is the whole amount wanted.
func (t *turn) quote(item, side string, price, amount int64) {
	open := t.orders(item, side)
	if len(open) == 1 && open[0].Price == price && (side == "buy" || amount == 0) {
		return
	}
	for _, o := range open {
		t.cancel(o)
		if side == "sell" {
			amount += o.Amount
		}
	}
	if side == "buy" {
		amount = min(amount, t.c.FreeStorage()-t.incoming(), t.capital/price)
	}
	if amount > 0 {
		t.place(item, side, price, amount)
	}
}

// slotEarning is what one module of item earns a day in a hall: its compute
// at the world's bid, less its wear at the ask and its share of the hall's
// running costs.
func (t *turn) slotEarning(item string) int64 {
	s := engine.Buildings["data_hall"]
	hall := s.PowerKW*engine.PowerCostPerKWDay +
		engine.LevelCost("data_hall", 1, t.c.Archetype)*engine.MaintenanceBPSPerDay/10_000 +
		s.Engineers*engine.SalaryPerDay
	return engine.ComputePerModule[item]*engine.WorldBid(t.w, engine.Compute) -
		engine.WorldAsk(t.w, item)*engine.WearBPSPerDay/10_000 - hall/s.Capacity
}

// bestHallModule is the module that earns most per slot and pays for itself
// within ten days, "" for none.
func (t *turn) bestHallModule() string {
	best := ""
	for _, item := range engine.HallModules {
		earning := t.slotEarning(item)
		if earning <= 0 || engine.WorldAsk(t.w, item) > earning*10 {
			continue
		}
		if best == "" || earning*engine.WorldAsk(t.w, best) > t.slotEarning(best)*engine.WorldAsk(t.w, item) {
			best = item
		}
	}
	return best
}

// datacenter fills its halls with the module that earns most per credit,
// installs what it holds and adds a hall once all are full and it can afford
// to fill a fifth of the next one.
func datacenter(t *turn) {
	t.keepStorage()
	var free int64
	stock := map[string]int64{}
	for _, item := range engine.HallModules {
		stock[item] = t.c.Amount(item)
	}
	for _, b := range t.c.Buildings {
		if b.Kind != "data_hall" || !b.Operational() {
			continue
		}
		room := b.Slots() - b.InstalledModules()
		for _, item := range engine.HallModules {
			if n := min(room, stock[item]); n > 0 {
				t.do("install", engine.Params{"building_id": b.ID, "item": item, "amount": n})
				room -= n
				stock[item] -= n
			}
		}
		free += room
	}
	best := t.bestHallModule()
	if best == "" {
		return
	}
	var held int64
	for _, n := range stock {
		held += n
	}
	if free > held {
		t.buy(best, free-held)
	}
	fill := engine.Buildings["data_hall"].Capacity / 5 * engine.WorldAsk(t.w, best)
	if free == 0 && !t.underway("data_hall") &&
		t.capital-engine.LevelCost("data_hall", 1, t.c.Archetype)-t.reserve() > fill {
		t.grow("data_hall", "")
	}
}
