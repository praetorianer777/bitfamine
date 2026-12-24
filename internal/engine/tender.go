package engine

import (
	"fmt"
	"hash/fnv"
	"maps"
	"slices"
)

// Tenders (docs/ECONOMY.md §9.5): from the middle of the round on, the AI
// corporations invite bids for big orders. Bids are sealed and the cheapest
// wins. The winner sells far more than the world takes from one company, and
// earns points; if it does not deliver in time, it loses its deposit and
// reputation. In five played rounds everyone built the same things and had
// nothing left to decide from the middle on but the next megaproject stage.

const (
	// TenderDemandPercent of the world's daily demand is what a tender asks for.
	TenderDemandPercent = 40
	// TenderMaxPercent of the bid at the announcement is the highest price a
	// company may ask.
	TenderMaxPercent = 130
	// TenderDepositPercent of the order at the highest price is the deposit.
	TenderDepositPercent = 20
	// Bids are taken for a day divided by TenderBidPart. The goods are due
	// TenderDays after the announcement.
	TenderBidPart = 2
	TenderDays    = 2
	// MaxTendersPerDay are announced in fast rounds, which have fewer days.
	MaxTendersPerDay = 2

	TenderReputation       = 2
	TenderFailedReputation = 5
)

// TenderBid is a company's sealed offer. Others see only that there is one.
type TenderBid struct {
	Price int64 `json:"price"`
	Tick  int64 `json:"tick"`
}

type Tender struct {
	ID    int64  `json:"id"`
	Item  string `json:"item"`
	Units int64  `json:"units"`
	// MaxPrice is the highest price per unit a bid may ask.
	MaxPrice int64 `json:"max_price"`
	// Reference is the world's bid at the announcement. An order won at that
	// price or above brings all its points, a cheaper one its part of them.
	Reference int64 `json:"reference"`
	Deposit   int64 `json:"deposit"`
	Tick      int64 `json:"tick"`
	BidsUntil int64 `json:"bids_until"`
	DueTick   int64 `json:"due_tick"`
	// Bids maps the bidders to their offers; their deposits are held until the
	// award, the winner's until the order is done.
	Bids map[int64]TenderBid `json:"bids,omitempty"`
	// Winner delivers at Price per unit; 0 before the award and if nobody bid.
	Winner    int64 `json:"winner,omitempty"`
	Price     int64 `json:"price,omitempty"`
	Delivered int64 `json:"delivered,omitempty"`
	Closed    bool  `json:"closed,omitempty"`
}

// Open tells whether the tender still takes bids.
func (t Tender) Open(w *World) bool { return !t.Closed && t.Winner == 0 && w.Tick < t.BidsUntil }

// PointsBPS is the part of the points an order brings at the price. With all of
// them at any price, tenders were auctions of points: in rounds 15 and 16 they
// went for as little as a third of the world's price.
func (t Tender) PointsBPS(price int64) int64 {
	if t.Reference <= 0 {
		return 10_000
	}
	return min(10_000, 10_000*price/t.Reference)
}

// Missing is how many units the winner still has to deliver.
func (t Tender) Missing() int64 { return t.Units - t.Delivered }

func (w *World) Tender(id int64) *Tender {
	for i := range w.Tenders {
		if w.Tenders[i].ID == id {
			return &w.Tenders[i]
		}
	}
	return nil
}

func tendersPerDay(w *World) int64 { return min(MaxTendersPerDay, w.SpeedFactor()) }

// tenderDays are the first and last day, counted from 0, whose beginning brings
// tenders: from the middle of the round on, as long as the goods can be
// delivered before its end.
func tenderDays(w *World) (first, last int64) {
	days := w.EndTick / w.TicksPerDay
	return max(1, days/2), days - TenderDays
}

// PlannedTenders is how many tenders the round brings altogether.
func PlannedTenders(w *World) int64 {
	first, last := tenderDays(w)
	return max(0, last-first+1) * tendersPerDay(w)
}

// announceTenders runs at midnight.
func announceTenders(w *World, events *[]Event) {
	first, last := tenderDays(w)
	if day := w.Tick / w.TicksPerDay; w.EndTick == 0 || day < first || day > last {
		return
	}
	items := slices.DeleteFunc(slices.Clone(SegmentItems), func(item string) bool {
		return item == Compute || item == Wafer || slices.ContainsFunc(w.Tenders, func(t Tender) bool {
			return t.Item == item && t.Tick > w.Tick-TenderDays*w.TicksPerDay
		})
	})
	for n := range tendersPerDay(w) {
		if len(items) == 0 {
			return
		}
		h := fnv.New64a()
		fmt.Fprintf(h, "%s/tender/%d/%d", w.RoundSeed, w.Tick, n)
		i := int(h.Sum64() >> 8 % uint64(len(items)))
		item := items[i]
		items = slices.Delete(items, i, i+1)
		units := max(1, roundUnits(Demand(w, item)*TenderDemandPercent/100))
		most := max(MinPrice, WorldBid(w, item)*TenderMaxPercent/100)
		t := Tender{ID: w.NewID(), Item: item, Units: units, MaxPrice: most, Reference: WorldBid(w, item), Tick: w.Tick,
			Deposit:   units * most * TenderDepositPercent / 100,
			BidsUntil: w.Tick + w.TicksPerDay/TenderBidPart, DueTick: w.Tick + TenderDays*w.TicksPerDay}
		w.Tenders = append(w.Tenders, t)
		*events = append(*events, Event{Tick: w.eventTick(), Kind: "tender_open", Public: true,
			Payload: map[string]any{"tender_id": t.ID, "item": item, "units": units, "max_price": most}})
	}
}

// roundUnits keeps two leading digits.
func roundUnits(n int64) int64 {
	unit := int64(1)
	for n/unit >= 100 {
		unit *= 10
	}
	return n / unit * unit
}

func bidTender(w *World, c *Company, p Params) (map[string]any, error) {
	if c.IsNPC {
		return nil, reject("not_a_player")
	}
	t, err := tenderParam(w, p)
	if err != nil {
		return nil, err
	}
	price, err := intParam(p, "price", MinPrice, t.MaxPrice)
	if err != nil {
		return nil, err
	}
	if _, changed := t.Bids[c.ID]; !changed {
		if err := pay(c, t.Deposit); err != nil {
			return nil, err
		}
	}
	if t.Bids == nil {
		t.Bids = map[int64]TenderBid{}
	}
	t.Bids[c.ID] = TenderBid{Price: price, Tick: w.eventTick()}
	return map[string]any{"tender_id": t.ID, "item": t.Item, "units": t.Units, "price": price, "deposit": t.Deposit}, nil
}

func withdrawBid(w *World, c *Company, p Params) (map[string]any, error) {
	t, err := tenderParam(w, p)
	if err != nil {
		return nil, err
	}
	if _, ok := t.Bids[c.ID]; !ok {
		return nil, reject("no_bid")
	}
	delete(t.Bids, c.ID)
	c.Capital += t.Deposit
	return map[string]any{"tender_id": t.ID, "item": t.Item, "deposit": t.Deposit}, nil
}

func tenderParam(w *World, p Params) (*Tender, error) {
	id, err := intParam(p, "tender_id", 1, 1<<40)
	if err != nil {
		return nil, err
	}
	t := w.Tender(id)
	if t == nil {
		return nil, reject("invalid_tender_id")
	}
	if !t.Open(w) {
		return nil, reject("tender_closed")
	}
	return t, nil
}

// runTenders awards the tenders whose bidding is over, delivers what the
// winners have to spare and settles those that are complete or due.
func runTenders(w *World, events *[]Event) {
	for i := range w.Tenders {
		t := &w.Tenders[i]
		if t.Closed || w.Tick < t.BidsUntil {
			continue
		}
		if t.Winner == 0 && !award(w, t, events) {
			continue
		}
		c := w.Company(t.Winner)
		due := w.Tick >= t.DueTick
		spare := c.Amount(t.Item)
		if due {
			takeFromOrders(w, c, t.Item, t.Missing()-spare)
			spare = c.Amount(t.Item)
		} else {
			spare -= w.Reserved(c, t.Item) + c.inputStock(w, t.Item)
		}
		if n := min(t.Missing(), spare); n > 0 {
			value := n * t.Price
			c.Add(t.Item, -n)
			c.Capital += value
			c.Stats.Revenue += value
			count(&c.Stats.Sold, t.Item, n)
			count(&c.Stats.SoldValue, t.Item, value)
			t.Delivered += n
		}
		if t.Missing() == 0 || due {
			settleTender(w, t, c, events)
		}
	}
}

// owesTender tells whether the company has all the open orders it may have.
func (w *World) owesTender(companyID int64) bool {
	open := 0
	for _, t := range w.Tenders {
		if t.Winner == companyID && !t.Closed {
			open++
		}
	}
	return open >= w.Company(companyID).tenderLimit()
}

// award gives the order to the cheapest bid, the earliest among equals, and
// the other bidders their deposits back. It reports whether anyone won. Who still
// owes an order gets no second one: in round 15 one company won the first four
// tenders, and nobody had to choose which goods to bid on.
func award(w *World, t *Tender, events *[]Event) bool {
	bidders := slices.Sorted(maps.Keys(t.Bids))
	for _, id := range bidders {
		if w.owesTender(id) {
			continue
		}
		bid, best := t.Bids[id], t.Bids[t.Winner]
		if t.Winner == 0 || bid.Price < best.Price || bid.Price == best.Price && bid.Tick < best.Tick {
			t.Winner, t.Price = id, bid.Price
		}
	}
	if t.Winner == 0 {
		t.Closed = true
		for _, id := range bidders {
			w.Company(id).Capital += t.Deposit
		}
		*events = append(*events, Event{Tick: w.eventTick(), Kind: "tender_empty", Public: true,
			Payload: map[string]any{"tender_id": t.ID, "item": t.Item, "units": t.Units}})
		return false
	}
	winner := w.Company(t.Winner)
	for _, id := range bidders {
		if id == t.Winner {
			emit(events, w, "tender_won", id, map[string]any{"tender_id": t.ID, "item": t.Item, "units": t.Units, "price": t.Price})
			continue
		}
		w.Company(id).Capital += t.Deposit
		emit(events, w, "tender_lost", id, map[string]any{"tender_id": t.ID, "item": t.Item, "units": t.Units,
			"name": winner.Name, "price": t.Price, "deposit": t.Deposit, "busy": w.owesTender(id)})
	}
	*events = append(*events, Event{Tick: w.eventTick(), Kind: "tender_awarded", CompanyID: t.Winner, Public: true,
		Payload: map[string]any{"tender_id": t.ID, "name": winner.Name, "item": t.Item, "units": t.Units, "price": t.Price,
			"bids": int64(len(bidders))}})
	// What lies in open sell orders is needed here now.
	takeFromOrders(w, winner, t.Item, t.Units-winner.Amount(t.Item))
	return true
}

func settleTender(w *World, t *Tender, c *Company, events *[]Event) {
	t.Closed = true
	kind := "tender_delivered"
	if t.Missing() == 0 {
		c.Capital += t.Deposit
		c.TenderBPS += t.PointsBPS(t.Price)
		c.Reputation = clampReputation(c.Reputation + TenderReputation)
	} else {
		kind = "tender_failed"
		c.Reputation = clampReputation(c.Reputation - TenderFailedReputation)
	}
	*events = append(*events, Event{Tick: w.eventTick(), Kind: kind, CompanyID: c.ID, Public: true,
		Payload: map[string]any{"tender_id": t.ID, "name": c.Name, "item": t.Item, "units": t.Units,
			"delivered": t.Delivered, "deposit": t.Deposit}})
}

// deposits is what the company's bids and orders hold back.
func deposits(w *World, c *Company) int64 {
	var sum int64
	for _, t := range w.Tenders {
		_, bid := t.Bids[c.ID]
		if !t.Closed && (t.Winner == c.ID || t.Winner == 0 && bid) {
			sum += t.Deposit
		}
	}
	return sum
}

// CanDeliver estimates how many units the company can have for the tender when
// it is due: its stock and what its buildings make until then beyond what the
// others use of it, less what its contracts take.
func (t Tender) CanDeliver(w *World, c *Company) int64 {
	units := c.Amount(t.Item)
	for _, o := range w.Market.Orders {
		if o.CompanyID == c.ID && o.Side == "sell" && o.Item == t.Item {
			units += o.Amount
		}
	}
	for i := range w.Contracts {
		k := &w.Contracts[i]
		if k.Status == ContractActive && k.Terms.Seller == c.ID && k.Terms.Item == t.Item && k.FirstTick <= t.DueTick {
			from := max(w.Tick/w.TicksPerDay*w.TicksPerDay, k.FirstTick-w.TicksPerDay)
			units -= k.Terms.UnitsPerDay * min(k.Terms.Days-k.Deliveries, (t.DueTick-from)/w.TicksPerDay)
		}
	}
	var perDay int64
	for i := range c.Buildings {
		if b := &c.Buildings[i]; b.Operational() && !b.Paused {
			perDay += c.flow(b, t.Item) * w.SpeedFactor()
		}
	}
	return max(0, units+perDay*max(0, t.DueTick-w.Tick)/w.TicksPerDay)
}
