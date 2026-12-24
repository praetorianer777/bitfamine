package engine

import (
	"fmt"
	"hash/fnv"
	"slices"
)

// The gray market (docs/CONCEPT.md §4.4): every night anonymous sellers
// list goods well below the world ask. Each listing has a hidden quality:
// genuine, defective (a share of the units fails on first use) or
// relabeled (a lower grade sold as a higher one, which a scandal can bring
// to light). Testing a listing before buying reveals its quality.

const (
	GrayListingsPerDay = 2
	GrayListingDays    = 2
	// Testing costs GrayTestBPS of the lot's price, at least GrayTestCost.
	GrayTestCost = 150 * Credit
	GrayTestBPS  = 500
	// GrayMaxPercent of a lot is the most one company gets: the lots went whole
	// to whoever looked first.
	GrayMaxPercent = 50
	// GrayHoldPart of a day is how long a tester's part of the lot is kept for
	// it: others bought tested lots before the tester could.
	GrayHoldPart = 3
	// GrayScandalPercent is the daily chance that relabeled goods a company
	// bought come to light, for GrayScandalDays after the purchase.
	GrayScandalPercent    = 25
	GrayScandalDays       = 5
	GrayScandalReputation = 5
)

// Relabeled maps an item to the lower grade it may really be.
var Relabeled = map[string]string{
	Chip("server"): Chip("commodity"), Chip("hbm"): Chip("server"),
	Module("rdimm"): Module("dimm"), Module("hbm_stack"): Module("rdimm"),
}

type GrayListing struct {
	ID    int64  `json:"id"`
	Item  string `json:"item"`
	Units int64  `json:"units"`
	Price int64  `json:"price"`
	// Quality is genuine, defective or relabeled; BadBPS is the share of
	// defective units.
	Quality   string  `json:"quality"`
	BadBPS    int64   `json:"bad_bps,omitempty"`
	Tick      int64   `json:"tick"`
	ExpiresAt int64   `json:"expires_at"`
	Tested    []int64 `json:"tested,omitempty"`
	// TestedAt is when each company tested the lot.
	TestedAt map[int64]int64 `json:"tested_at,omitempty"`
	// Bought is how many units each company bought of the lot.
	Bought map[int64]int64 `json:"bought,omitempty"`
}

// Available is how many units the company may still buy of the lot now. Parts
// kept for companies that tested it earlier do not count.
func (l GrayListing) Available(w *World, companyID int64) int64 {
	size := l.Units
	for _, n := range l.Bought {
		size += n
	}
	part := ceilDiv(size*GrayMaxPercent, 100)
	left := l.Units
	for _, id := range l.Tested {
		if id == companyID {
			break
		}
		if at, ok := l.TestedAt[id]; ok && w.Tick < at+w.TicksPerDay/GrayHoldPart {
			left -= max(0, part-l.Bought[id])
		}
	}
	return max(0, min(left, part-l.Bought[companyID]))
}

// TestCost is what testing the lot costs the company.
func (l GrayListing) TestCost(c *Company) int64 {
	cost := max(GrayTestCost, l.Units*l.Price*GrayTestBPS/10_000)
	if c.Archetype == "broker" {
		cost /= 2
	}
	return cost
}

// GrayLot is what a company bought on the gray market and has not yet
// found out about.
type GrayLot struct {
	ListingID int64  `json:"listing_id"`
	Item      string `json:"item"`
	Units     int64  `json:"units"`
	Bad       int64  `json:"bad,omitempty"`
	Relabeled bool   `json:"relabeled,omitempty"`
	Tick      int64  `json:"tick"`
}

func (w *World) GrayListing(id int64) *GrayListing {
	for i := range w.Gray {
		if w.Gray[i].ID == id {
			return &w.Gray[i]
		}
	}
	return nil
}

// TestedBy tells whether the company knows the listing's quality.
func (l GrayListing) TestedBy(companyID int64) bool { return slices.Contains(l.Tested, companyID) }

func grayRoll(w *World, what string, a, b int64) uint64 {
	h := fnv.New64a()
	fmt.Fprintf(h, "%s/gray/%s/%d/%d/%d", w.RoundSeed, what, w.Tick, a, b)
	return h.Sum64()
}

// listGray runs at midnight: it drops expired listings and adds new ones.
func listGray(w *World) {
	w.Gray = slices.DeleteFunc(w.Gray, func(l GrayListing) bool { return w.Tick >= l.ExpiresAt || l.Units == 0 })
	for n := range int64(GrayListingsPerDay) {
		r := grayRoll(w, "list", n, 0)
		item := Items[1+r%uint64(len(Items)-1)]
		ask := WorldAsk(w, item)
		if ask <= 0 {
			continue
		}
		l := GrayListing{ID: w.NewID(), Item: item, Units: 50 + int64(r>>8%26)*10,
			Price: max(MinPrice, ask*(55+int64(r>>16%26))/100), Quality: "genuine", Tick: w.Tick,
			ExpiresAt: w.Tick + GrayListingDays*w.TicksPerDay}
		switch q := r >> 24 % 10; {
		case q >= 8 && Relabeled[item] != "":
			l.Quality = "relabeled"
		case q >= 5:
			l.Quality, l.BadBPS = "defective", 2_000+int64(r>>32%5)*1_000
		}
		w.Gray = append(w.Gray, l)
	}
}

func testGray(w *World, c *Company, p Params) (map[string]any, error) {
	l, err := grayParam(w, p)
	if err != nil {
		return nil, err
	}
	if l.TestedBy(c.ID) {
		return nil, reject("already_tested")
	}
	if l.Available(w, c.ID) == 0 {
		return nil, reject("gray_share_taken")
	}
	cost := l.TestCost(c)
	if err := pay(c, cost); err != nil {
		return nil, err
	}
	l.Tested = append(l.Tested, c.ID)
	if l.TestedAt == nil {
		l.TestedAt = map[int64]int64{}
	}
	l.TestedAt[c.ID] = w.Tick
	return map[string]any{"listing_id": l.ID, "item": l.Item, "quality": l.Quality, "bad_bps": l.BadBPS, "cost": cost}, nil
}

func buyGray(w *World, c *Company, p Params) (map[string]any, error) {
	if c.IsNPC {
		return nil, reject("not_a_player")
	}
	l, err := grayParam(w, p)
	if err != nil {
		return nil, err
	}
	units, err := intParam(p, "units", 1, MaxOrderAmount)
	if err != nil {
		return nil, err
	}
	units = min(units, l.Available(w, c.ID))
	if units <= 0 {
		return nil, reject("gray_share_taken")
	}
	if units > c.FreeStorage() {
		return nil, reject("storage_full")
	}
	if err := pay(c, units*l.Price); err != nil {
		return nil, err
	}
	l.Units -= units
	if l.Bought == nil {
		l.Bought = map[int64]int64{}
	}
	l.Bought[c.ID] += units
	c.Add(l.Item, units)
	if l.Quality != "genuine" {
		c.GrayLots = append(c.GrayLots, GrayLot{ListingID: l.ID, Item: l.Item, Units: units,
			Bad: units * l.BadBPS / 10_000, Relabeled: l.Quality == "relabeled", Tick: w.Tick})
	}
	return map[string]any{"listing_id": l.ID, "item": l.Item, "units": units, "price": l.Price,
		"cost": units * l.Price}, nil
}

func grayParam(w *World, p Params) (*GrayListing, error) {
	id, err := intParam(p, "listing_id", 1, 1<<40)
	if err != nil {
		return nil, err
	}
	l := w.GrayListing(id)
	if l == nil || l.Units == 0 || w.Tick >= l.ExpiresAt {
		return nil, reject("invalid_listing_id")
	}
	return l, nil
}

// settleGray runs at midnight: defective units fail on first use, and
// relabeled goods may cause a scandal.
func settleGray(w *World, events *[]Event) {
	for i := range w.Companies {
		c := &w.Companies[i]
		kept := c.GrayLots[:0]
		for _, lot := range c.GrayLots {
			if lot.Tick >= w.Tick {
				kept = append(kept, lot)
				continue
			}
			if lot.Bad > 0 {
				n := min(lot.Bad, c.Amount(lot.Item))
				c.Add(lot.Item, -n)
				emit(events, w, "gray_defects", c.ID, map[string]any{"listing_id": lot.ListingID, "item": lot.Item,
					"units": n, "of": lot.Units})
				continue
			}
			if !lot.Relabeled {
				continue
			}
			if grayRoll(w, "scandal", c.ID, lot.ListingID)%100 < GrayScandalPercent {
				real := Relabeled[lot.Item]
				n := min(lot.Units, c.Amount(lot.Item))
				c.Add(lot.Item, -n)
				c.Add(real, n)
				c.Reputation = clampReputation(c.Reputation - GrayScandalReputation)
				*events = append(*events, Event{Tick: w.eventTick(), Kind: "gray_scandal", CompanyID: c.ID, Public: true,
					Payload: map[string]any{"name": c.Name, "item": lot.Item, "real": real, "units": lot.Units,
						"reputation": -GrayScandalReputation}})
				continue
			}
			if w.Tick-lot.Tick < GrayScandalDays*w.TicksPerDay {
				kept = append(kept, lot)
			}
		}
		c.GrayLots = kept
	}
}
