package engine

import "slices"

// Price dumping (docs/CONCEPT.md §4.5): contracts signed far below what the
// world pays, the exchange allows no such sale, with a large share of the day's sales, hurts rivals. The engine notes such
// a day as evidence; a second one within AntitrustDays draws a fine from the
// regulator, and the evidence serves rivals' antitrust suits.

const (
	// DumpingPercent of the world's bid is the price below which a sale
	// counts as dumping: the world would have paid far more.
	DumpingPercent = 60
	// DumpShare is the share of the players' sales of an item a company must
	// dump for it to count.
	DumpShare     = 30
	MinDumpUnits  = 100
	AntitrustDays = 7
	// AntitrustFineMultiple of the undercut, what the dumped units sold for
	// below the dumping line, is the regulator's fine.
	AntitrustFineMultiple = 2
	MinAntitrustFine      = 500 * Credit
	ReputationAntitrust   = 5
)

// DumpingLine is the price below which a sale of the item counts as dumping.
func DumpingLine(w *World, item string) int64 { return WorldBid(w, item) * DumpingPercent / 100 }

// countSale notes a delivery under the contract for the dumping check.
func countSale(w *World, c *Company, k *Contract, amount int64) {
	if c.IsNPC {
		return
	}
	item := k.Terms.Item
	count(&c.Day.Sold, item, amount)
	if line := DumpingLine(w, item); k.Dumped && k.Terms.Price < line {
		count(&c.Day.Dumped, item, amount)
		c.Day.Undercut += (line - k.Terms.Price) * amount
	}
}

// DayTrade is what a company sold today, for the dumping check.
type DayTrade struct {
	Sold     map[string]int64 `json:"sold,omitempty"`
	Dumped   map[string]int64 `json:"dumped,omitempty"`
	Undercut int64            `json:"undercut,omitempty"`
}

// checkDumping runs at midnight: it notes dumping days as evidence, fines
// repeat offenders and starts a new day.
func checkDumping(w *World, events *[]Event) {
	total := map[string]int64{}
	for _, c := range w.Companies {
		for item, n := range c.Day.Sold {
			total[item] += n
		}
	}
	for i := range w.Companies {
		c := &w.Companies[i]
		var items []string
		for _, item := range Items {
			dumped := c.Day.Dumped[item]
			if dumped >= MinDumpUnits && dumped*100 >= total[item]*DumpShare {
				items = append(items, item)
			}
		}
		if len(items) > 0 {
			w.Evidence = append(w.Evidence, Evidence{ID: w.NewID(), Kind: "dumping", Offender: c.ID, Tick: w.Tick,
				Value: c.Day.Undercut})
			emit(events, w, "dumping_noted", c.ID, map[string]any{"items": items, "undercut": c.Day.Undercut})
			fineRepeat(w, c, events)
		}
		c.Day = DayTrade{}
	}
}

func fineRepeat(w *World, c *Company, events *[]Event) {
	since := w.Tick - AntitrustDays*w.TicksPerDay
	var undercut int64
	strikes := 0
	for _, e := range w.Evidence {
		if e.Kind == "dumping" && e.Offender == c.ID && e.Tick > since {
			strikes++
			undercut += e.Value
		}
	}
	if strikes < 2 || slices.ContainsFunc(w.Evidence, func(e Evidence) bool {
		return e.Kind == "antitrust_fine" && e.Offender == c.ID && e.Tick > since
	}) {
		return
	}
	fine := max(MinAntitrustFine, undercut*AntitrustFineMultiple)
	c.Capital -= fine
	c.Reputation = clampReputation(c.Reputation - ReputationAntitrust)
	w.Evidence = append(w.Evidence, Evidence{ID: w.NewID(), Kind: "antitrust_fine", Offender: c.ID, Tick: w.Tick, Value: fine})
	*events = append(*events, Event{Tick: w.eventTick(), Kind: "antitrust_fine", CompanyID: c.ID, Public: true,
		Payload: map[string]any{"name": c.Name, "fine": fine, "strikes": strikes}})
}
