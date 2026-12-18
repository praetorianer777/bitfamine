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
	return engine.ChipsPerWaferFor(grade, t.c.Archetype) * engine.WorldBid(t.w, engine.Chip(grade))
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
		t.sell(engine.Chip(grade), 0, labUse*engine.ChipsPerWaferFor(grade, t.c.Archetype)/8)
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

// glut tells whether the chips on hand or in open sell orders exceed half a
// day of the labs' output: the market takes no more, so more labs would only
// cost salaries.
func (t *turn) glut(labUse int64) bool {
	var unsold, daily int64
	for _, grade := range engine.Grades {
		unsold += t.c.Amount(engine.Chip(grade))
		for _, o := range t.orders(engine.Chip(grade), "sell") {
			unsold += o.Amount
		}
		daily = max(daily, labUse*engine.ChipsPerWaferFor(grade, t.c.Archetype))
	}
	return unsold*2 > daily
}

// assembler buys wafers for a day of work, tests them into chips and adds labs
// while the chips from a wafer, less the lab's upkeep, fetch 10% more than the
// wafer costs. While its chips do not sell, it buys no wafers and adds no labs.
func assembler(t *turn) {
	t.keepStorage()
	t.tune()
	labUse := perDay(t, "test_lab")
	glut := t.glut(labUse)
	if !glut {
		t.buy(engine.Wafer, labUse)
	}
	t.sellChips(labUse)
	grade := t.bestGrade(1)
	if !glut && (t.chipValue(grade)-t.upkeep("test_lab"))*10 > engine.WorldAsk(t.w, engine.Wafer)*11 {
		t.grow("test_lab", grade)
	}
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
