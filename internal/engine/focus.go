package engine

import "slices"

// The focus (docs/ECONOMY.md §9.6): from the middle of the round on, every
// company may choose once, for good, what it specialises in. In the played
// rounds all companies ended up making everything, as every building paid back
// within a day and no choice ruled out another.

const (
	FocusMass  = "mass"
	FocusTech  = "tech"
	FocusTrade = "trade"

	// MassOutputPercent more is what a mass producer's buildings make, and
	// MassCustomersPercent of an average company's share of the world demand for
	// mass goods is bought from it on top. Its HBM sells for MassHBMPercent less.
	MassOutputPercent    = 10
	MassCustomersPercent = 30
	MassHBMPercent       = 10
	// TechPricePercent more is what the world pays a technology leader for the
	// HBM and modules it made itself, and TechCostPercent more what its
	// buildings cost.
	TechPricePercent = 20
	TechCostPercent  = 25
	// TradeCustomersPercent of an average company's share of the demand for
	// everything is bought from a trading house on top. It may owe TradeTenders
	// orders at once, has TradeSlots more contracts and gets TradeBonusPercent
	// more from corporations. Its buildings make TradeOutputPercent less.
	TradeCustomersPercent = 25
	TradeTenders          = 2
	TradeSlots            = 3
	TradeBonusPercent     = 10
	TradeOutputPercent    = 10
)

// Focuses lists the choices in the order players see them.
var Focuses = []string{FocusMass, FocusTech, FocusTrade}

// MassGoods are what a mass producer finds more customers for.
var MassGoods = []string{Wafer, Chip("commodity"), Chip("server"), Module("dimm")}

var hbmGoods = []string{Chip("hbm"), Module("hbm_stack")}

// TechGoods are what a technology leader gets better prices for.
var TechGoods = []string{Chip("hbm"), Module("dimm"), Module("rdimm"), Module("hbm_stack")}

// FocusTick is the tick from which companies may choose, or 0 in a round
// without an end.
func FocusTick(w *World) int64 {
	first, _ := tenderDays(w)
	if w.EndTick == 0 {
		return 0
	}
	return first * w.TicksPerDay
}

// FocusOpen tells whether companies may choose their focus now.
func FocusOpen(w *World) bool { return w.EndTick > 0 && w.Tick >= FocusTick(w) }

func chooseFocus(w *World, c *Company, p Params) (map[string]any, error) {
	if c.IsNPC {
		return nil, reject("not_a_player")
	}
	focus, err := choiceParam(p, "focus", Focuses)
	if err != nil {
		return nil, err
	}
	if c.Focus != "" {
		return nil, reject("focus_taken")
	}
	if !FocusOpen(w) {
		return nil, reject("focus_not_open")
	}
	c.Focus = focus
	if focus == FocusTech {
		// Of what was made before, only the units still there bring the premium.
		c.PremiumSold = map[string]int64{}
		for _, item := range TechGoods {
			units := c.Amount(item)
			for _, o := range w.Market.Orders {
				if o.CompanyID == c.ID && o.Side == "sell" && o.Item == item {
					units += o.Amount
				}
			}
			c.PremiumSold[item] = max(0, c.Stats.Produced[item]-units)
		}
	}
	return map[string]any{"focus": focus,
		publicKey: Event{Tick: w.eventTick(), Kind: "focus_chosen", CompanyID: c.ID, Public: true,
			Payload: map[string]any{"name": c.Name, "focus": focus}}}, nil
}

// output is what the company's buildings make of the units a building of its
// level makes.
func (c *Company) output(units int64) int64 {
	percent := int64(100)
	switch c.Focus {
	case FocusMass:
		percent += MassOutputPercent
	case FocusTrade:
		percent -= TradeOutputPercent
	}
	return units * (100 + ProcessPercentPerLevel*c.Research["process"]) * percent / 10_000
}

// LevelCost is what the company pays to bring a building of the kind up to the
// level. In its value and for refunds buildings count without the surcharge.
func (c *Company) LevelCost(kind string, level int64) int64 {
	cost := LevelCost(kind, level, c.Archetype)
	if c.Focus == FocusTech {
		cost = cost * (100 + TechCostPercent) / 100
	}
	return cost
}

// focusBonus is what the world pays the company more, or less, for the units
// because of its focus. The premium is for goods it made: together with the
// brand it is more than the world's spread, so buying and selling back would
// otherwise be a money machine.
func (c *Company) focusBonus(item string, units, value int64) int64 {
	switch {
	case c.Focus == FocusMass && slices.Contains(hbmGoods, item):
		return -value * MassHBMPercent / 100
	case c.Focus == FocusTech && slices.Contains(TechGoods, item):
		own := min(units, max(0, c.Stats.Produced[item]-c.PremiumSold[item]))
		c.PremiumSold[item] += own
		return value / units * own * TechPricePercent / 100
	}
	return 0
}

// customersPercent of an average company's share of the world demand for the
// item is what the company's own customers buy from it: the partners of its
// megaproject and those its focus brings.
func (c *Company) customersPercent(item string, stages int64) int64 {
	percent := PartnerPercent * stages
	switch {
	case c.Focus == FocusMass && slices.Contains(MassGoods, item):
		percent += MassCustomersPercent
	case c.Focus == FocusTrade:
		percent += TradeCustomersPercent
	}
	return percent
}

func (c *Company) tenderLimit() int {
	if c.Focus == FocusTrade {
		return TradeTenders
	}
	return 1
}
