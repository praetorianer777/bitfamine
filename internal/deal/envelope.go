package deal

import "github.com/praetorianer777/bitfamine/internal/engine"

const (
	// EnvelopeDays is the longest contract companies without a person agree to.
	EnvelopeDays = 14
	// ReputationSwingBPS is how far a partner's reputation moves the price
	// limits: at 0 or 100 by this much against or in favor of the partner.
	ReputationSwingBPS = 1_000
)

func bps(v, b int64) int64 { return v * b / 10_000 }

// reputationBPS is 10,000 plus up to ReputationSwingBPS for a partner with a
// good reputation and minus up to that for a bad one.
func reputationBPS(partner *engine.Company) int64 {
	if partner == nil {
		return 10_000
	}
	return 10_000 + (partner.Reputation-engine.StartReputation)*ReputationSwingBPS/engine.StartReputation
}

func sellLimits(w *engine.World, item string, floorBPS, units int64) Limits {
	floor := max(engine.MinPrice, bps(engine.WorldBid(w, item), floorBPS))
	return Limits{Item: item, Side: "sell", Price: floor, Ideal: max(floor, bps(engine.WorldAsk(w, item), 11_000)),
		MaxUnitsPerDay: max(1, units), MaxDays: EnvelopeDays, MaxPenaltyPerUnit: floor, MaxPrepayBPS: engine.MaxPrepayBPS,
		MaxExitBPS: 2_000}
}

func buyLimits(w *engine.World, item string, ceilingBPS, units, budget int64) Limits {
	ceiling := max(engine.MinPrice, bps(engine.WorldAsk(w, item), ceilingBPS))
	return Limits{Item: item, Side: "buy", Price: ceiling, Ideal: min(ceiling, engine.WorldBid(w, item)),
		MaxUnitsPerDay: max(1, units), MaxDays: EnvelopeDays, MinPenaltyPerUnit: ceiling / 4, MaxPrepayBPS: 2_000,
		MaxExitBPS: 2_000, MaxValue: budget}
}

// ForCompany is the envelope of a company that plays by its own books, a bot
// or an LLM player: it sells what it holds a little above the world's bid and
// buys a little below the world's ask, with at most a third of its capital
// tied up in one contract and no more a day than it can store.
func ForCompany(w *engine.World, c *engine.Company, partner *engine.Company) Envelope {
	rep := reputationBPS(partner)
	var env Envelope
	// Compute is sold from what the halls make a day, not from stock.
	if free := Capacity(c, engine.Compute) - Due(w, c.ID, engine.Compute); free > 0 {
		env = append(env, sellLimits(w, engine.Compute, bps(10_500, 20_000-rep), free))
	}
	for _, item := range engine.Items {
		if free := c.Amount(item) - 2*Due(w, c.ID, item); free > 0 {
			env = append(env, sellLimits(w, item, bps(10_500, 20_000-rep), free/4))
		}
		if !Uses(c, item) {
			continue
		}
		ceiling := bps(engine.WorldAsk(w, item), bps(9_500, rep))
		budget := c.Capital / 3
		if units := min(c.FreeStorage(), budget/max(1, ceiling)); units > 0 {
			env = append(env, buyLimits(w, item, bps(9_500, rep), units, budget))
		}
	}
	return env
}

// Uses tells whether the company has a use for item beyond reselling it:
// wafers for its test labs, chips of the grades its assembly lines take.
// Brokers live from reselling, so they use everything.
func Uses(c *engine.Company, item string) bool {
	if c.Archetype == "broker" {
		return true
	}
	for _, b := range c.Buildings {
		switch b.Kind {
		case "test_lab":
			if item == engine.Wafer {
				return true
			}
		case "data_hall":
			if engine.ComputePerModule[item] > 0 {
				return true
			}
		case "assembly_line":
			product := b.Setting
			if product == "" {
				product = "dimm"
			}
			if engine.Recipes[product].Chip == item {
				return true
			}
		}
	}
	return false
}

// NPC describes what an NPC corporation trades, from its persona.
type NPC struct {
	Buys, Sells []string
	// MaxPayBPS caps buy prices as a share of the world ask, MinSellBPS
	// floors sell prices as a share of the world bid.
	MaxPayBPS, MinSellBPS int64
	// Daily is its use (negative) or output (positive) per day and item.
	Daily map[string]int64
}

// ForNPC is an NPC corporation's envelope: it buys up to its daily use and
// sells up to the part of its daily output that no contract claims yet,
// within its persona's price limits. self is the corporation.
func ForNPC(w *engine.World, n NPC, self, partner *engine.Company) Envelope {
	rep := reputationBPS(partner)
	var env Envelope
	for _, item := range n.Buys {
		env = append(env, buyLimits(w, item, bps(n.MaxPayBPS, rep), -n.Daily[item], 0))
	}
	for _, item := range n.Sells {
		if free := n.Daily[item] - Due(w, self.ID, item); free > 0 {
			env = append(env, sellLimits(w, item, bps(n.MinSellBPS, 20_000-rep), free))
		}
	}
	return env
}

// Due is how many units of item the company has to deliver at the coming
// midnight under the contracts it sells under.
func Due(w *engine.World, companyID int64, item string) int64 {
	var sum int64
	for _, k := range w.Contracts {
		if k.Status == engine.ContractActive && k.Terms.Seller == companyID && k.Terms.Item == item {
			sum += k.Terms.UnitsPerDay
		}
	}
	return sum
}
