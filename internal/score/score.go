// Package score ranks the companies of a round and awards side titles, from the
// world state alone.
//
// The score has four parts, in points: company value against the most valuable
// company, market share in sales of chips, modules and compute, the stages of
// the megaproject, and reputation.
package score

import (
	"cmp"
	"slices"

	"github.com/praetorianer777/bitfamine/internal/bot"
	"github.com/praetorianer777/bitfamine/internal/engine"
)

const (
	ValuePoints  = 500
	MarketPoints = 75
	// HBMWeight multiplies sales of HBM chips and stacks in the market share:
	// HBM is what the AI boom wants, but a lone HBM maker must not win the
	// whole share.
	HBMWeight        = 2
	ProjectPoints    = 250
	ReputationPoints = 75
	// TenderPoints go to whoever delivers all tenders of the round at the
	// world's price or above, in equal parts per tender.
	TenderPoints  = 100
	MaxReputation = 100
)

var hbm = engine.Chip("hbm")

type Standing struct {
	Rank      int    `json:"rank"`
	CompanyID int64  `json:"company_id"`
	Name      string `json:"name"`
	Archetype string `json:"archetype"`
	Bot       bool   `json:"bot"`
	LLM       bool   `json:"llm"`
	Score     int64  `json:"score"`
	// Value is Capital + Goods + Buildings, in cents. Capital includes money held
	// in buy orders, Goods includes goods held in sell orders.
	Value   int64 `json:"value"`
	Capital int64 `json:"capital"`
	Goods   int64 `json:"goods"`
	Debt    int64 `json:"debt"`
	// Contracts is what the deliveries still open under active contracts
	// are worth to the company against the world's bid: positive when it
	// sells above or buys below it.
	Contracts int64 `json:"contracts"`
	// Shares is the company's stake in other companies less the stake others
	// hold in it, valued at the companies' values (docs/CONCEPT.md §4.5).
	Shares           int64    `json:"shares"`
	Buildings        int64    `json:"buildings"`
	MarketShareBPS   int64    `json:"market_share_bps"`
	Reputation       int64    `json:"reputation"`
	ValuePoints      int64    `json:"value_points"`
	MarketPoints     int64    `json:"market_points"`
	ReputationPoints int64    `json:"reputation_points"`
	ProjectPoints    int64    `json:"project_points"`
	TenderPoints     int64    `json:"tender_points"`
	Titles           []string `json:"titles"`
}

// Award is a side title. Only a sole leader gets it: a title shared by half the
// round, say for keeping the starting staff, says nothing.
type Award struct {
	Title      string  `json:"title"`
	CompanyIDs []int64 `json:"company_ids"`
	Figure     int64   `json:"figure"`
}

type Result struct {
	Standings []Standing `json:"standings"`
	Awards    []Award    `json:"awards"`
}

type title struct {
	name   string
	figure func(s engine.Stats) int64
}

var titles = []title{
	{"wafer_furnace", func(s engine.Stats) int64 { return s.Produced[engine.Wafer] }},
	{"chip_baron", func(s engine.Stats) int64 {
		var sum int64
		for _, grade := range engine.Grades {
			sum += s.Sold[engine.Chip(grade)]
		}
		return sum
	}},
	{"market_regular", func(s engine.Stats) int64 { return s.Trades }},
	{"exchange_patron", func(s engine.Stats) int64 { return s.Fees }},
	{"big_spender", func(s engine.Stats) int64 { return s.Invested }},
	{"biggest_employer", func(s engine.Stats) int64 { return s.Salaries }},
}

// StagePoints is what finishing the stage of the megaproject brings. The points
// grow with the stage like its cost: with equal points the last stages cost
// everyone but the leader more points of value than they brought.
func StagePoints(stage int64) int64 {
	upTo := func(n int64) int64 {
		return ProjectPoints * n * (n + 1) / (engine.MegaprojectStages * (engine.MegaprojectStages + 1))
	}
	return upTo(stage) - upTo(stage-1)
}

// minTenderParts keeps a single tender of a short round from deciding it.
const minTenderParts = 4

func tenderParts(w *engine.World) int64 { return max(minTenderParts, engine.PlannedTenders(w)) }

// PointsPerTender is what delivering one tender brings, rounded down.
func PointsPerTender(w *engine.World) int64 { return TenderPoints / tenderParts(w) }

// Titles lists the side titles in the order they are awarded.
func Titles() []string {
	names := make([]string, len(titles))
	for i, t := range titles {
		names[i] = t.name
	}
	return names
}

// contractValue is what the open deliveries of the company's active
// contracts gain or lose against the world's bid: the seller gets the price
// less the share prepaid, which is already in its capital, for goods worth
// the bid, and the buyer the other way round.
func contractValue(w *engine.World, companyID int64) int64 {
	var sum int64
	for _, k := range w.Contracts {
		t := k.Terms
		if k.Status != engine.ContractActive || !t.Party(companyID) {
			continue
		}
		left := t.UnitsPerDay * max(0, t.Days-k.Deliveries)
		margin := (t.Price*(10_000-t.PrepayBPS)/10_000 - engine.WorldBid(w, t.Item)) * left
		if t.Buyer == companyID {
			margin = -margin
		}
		sum += margin
	}
	return sum
}

// sales is the company's revenue from chips, modules and compute before fees,
// HBM chips and stacks weighted. What it bought of an item counts against what
// it sold of it, or buying goods and selling them right back would raise the
// market share.
func sales(c *engine.Company) int64 {
	var sum int64
	net := func(item string) int64 { return max(0, c.Stats.SoldValue[item]-c.Stats.BoughtValue[item]) }
	for _, grade := range engine.Grades {
		value := net(engine.Chip(grade))
		if grade == "hbm" {
			value *= HBMWeight
		}
		sum += value
	}
	for _, p := range engine.Products {
		value := net(engine.Module(p))
		if p == "hbm_stack" {
			value *= HBMWeight
		}
		sum += value
	}
	return sum + net(engine.Compute)
}

// Compute ranks the companies of people and bots. NPC corporations are part
// of the world, not competitors: they get no rank and no titles (see #42).
func Compute(w *engine.World) Result {
	var companies []*engine.Company
	for i := range w.Companies {
		if !w.Companies[i].IsNPC {
			companies = append(companies, &w.Companies[i])
		}
	}
	standings := make([]Standing, len(companies))
	var bestValue, marketTotal int64
	for i, c := range companies {
		capital, goods, buildings := engine.Worth(w, c)
		s := Standing{
			CompanyID: c.ID, Name: c.Name, Archetype: c.Archetype, Bot: c.Strategy != "" && c.Strategy != bot.LLMStrategy,
			LLM:     c.Strategy == bot.LLMStrategy,
			Capital: capital, Goods: goods, Buildings: buildings, Debt: c.Debt(), Reputation: c.Reputation,
			Titles: []string{},
		}
		s.Contracts = contractValue(w, c.ID)
		s.Value = s.Capital + s.Goods + s.Buildings - s.Debt + s.Contracts
		marketTotal += sales(c)
		standings[i] = s
	}
	// A share is counted like engine.ShareValue prices it, with the open
	// contracts on top.
	own := map[int64]int64{}
	for i, c := range companies {
		own[c.ID] = max(0, standings[i].Value)
		for j, other := range companies {
			own[c.ID] += max(0, standings[j].Value) * other.Shares[c.ID] / engine.TotalShares
		}
	}
	for i, c := range companies {
		s := &standings[i]
		s.Shares = -own[c.ID] * c.HeldOutside() / engine.TotalShares
		for _, other := range companies {
			s.Shares += own[other.ID] * other.Shares[c.ID] / engine.TotalShares
		}
		s.Value += s.Shares
		bestValue = max(bestValue, s.Value)
	}
	for i := range standings {
		s := &standings[i]
		c := companies[i]
		if s.Value > 0 {
			s.ValuePoints = ValuePoints * s.Value / bestValue
		}
		if marketTotal > 0 {
			s.MarketShareBPS = 10_000 * sales(c) / marketTotal
			s.MarketPoints = MarketPoints * sales(c) / marketTotal
		}
		s.ReputationPoints = ReputationPoints * min(max(0, s.Reputation), MaxReputation) / MaxReputation
		for stage := range c.Megaproject.Stage {
			s.ProjectPoints += StagePoints(stage + 1)
		}
		if m := c.Megaproject; m.Paid > 0 {
			part, paid := m.Part()
			for stage := m.Next(); stage < part; stage++ {
				s.ProjectPoints += StagePoints(stage)
			}
			if paid > 0 {
				s.ProjectPoints += StagePoints(part) * paid / engine.MegaprojectCost(part)
			}
		}
		s.TenderPoints = min(TenderPoints, TenderPoints*c.TenderBPS/(10_000*tenderParts(w)))
		s.Score = s.ValuePoints + s.MarketPoints + s.ReputationPoints + s.ProjectPoints + s.TenderPoints
	}

	var awards []Award
	for _, t := range titles {
		award := Award{Title: t.name}
		for _, c := range companies {
			figure := t.figure(c.Stats)
			if figure <= 0 || figure < award.Figure {
				continue
			}
			if figure > award.Figure {
				award.Figure, award.CompanyIDs = figure, nil
			}
			award.CompanyIDs = append(award.CompanyIDs, c.ID)
		}
		if len(award.CompanyIDs) != 1 {
			continue
		}
		awards = append(awards, award)
		for i := range standings {
			if slices.Contains(award.CompanyIDs, standings[i].CompanyID) {
				standings[i].Titles = append(standings[i].Titles, t.name)
			}
		}
	}

	slices.SortStableFunc(standings, func(a, b Standing) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(b.Value, a.Value),
			cmp.Compare(a.CompanyID, b.CompanyID))
	})
	for i := range standings {
		standings[i].Rank = i + 1
		if i > 0 && standings[i].Score == standings[i-1].Score {
			standings[i].Rank = standings[i-1].Rank
		}
	}
	if awards == nil {
		awards = []Award{}
	}
	return Result{Standings: standings, Awards: awards}
}
