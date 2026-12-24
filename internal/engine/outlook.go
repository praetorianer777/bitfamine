package engine

import (
	"maps"
	"slices"
)

// Outlooks tell players what the market is about to do. Quotes move toward
// their fair price over hours, so the pull is known before the price has
// moved; without it a player only sees a price double after the fact.

const (
	// OutlookWarnPercent is the expected move that makes the news.
	OutlookWarnPercent = 25
	// OutlookMinHours is the shortest time an outlook looks ahead.
	OutlookMinHours = 8
	// OutlookSpreadPercent of the world's demand is how far sales may leave
	// both their latest course and what companies could sell within an
	// outlook's range.
	OutlookSpreadPercent = 50
)

// OutlookHours is how far outlooks look ahead: a day at speed 1, less in
// faster rounds, whose prices move faster.
func OutlookHours(w *World) int64 { return max(OutlookMinHours, 24/w.SpeedFactor()) }

// Outlook is where the world's bid for an item will be in OutlookHours.
type Outlook struct {
	// Bid is what comes if companies go on selling what they sold lately, Low
	// if they sell more, High if they sell less and renew their campaigns.
	Bid, Low, High int64
}

// PriceOutlook estimates the bid in OutlookHours. Nobody knows what companies
// will sell by then, so it comes as a range. The market's averaged supply
// lags behind the latest sales, and a price held down by goods that nobody
// sells anymore recovers. But goods held back come to the market sooner or
// later: an estimate that ignores them promises a rise, everybody waits for
// it, and it ends in a crash. The estimate lies halfway between the latest
// sales and what companies could sell.
func PriceOutlook(w *World, item string) Outlook {
	s := w.Market.Segments[item]
	lately := s.Recent
	if item == Compute {
		// It is sold a few times a day, which says little about the last hours.
		lately = s.Players
	}
	margin := demandMilli(w, item) * OutlookSpreadPercent / 100
	could := max(0, min(sellable(w, item), demandMilli(w, item)))
	return Outlook{
		Bid:  bidAfter(w, item, (lately+could)/2, false),
		Low:  bidAfter(w, item, max(lately, could)+margin, false),
		High: bidAfter(w, item, min(lately, could)-margin, true),
	}
}

// sellable is what the companies could sell of the item over the OutlookHours,
// in milli-units per day: what they make beyond what they use themselves, and
// their stock.
func sellable(w *World, item string) int64 {
	var sum int64
	for i := range w.Companies {
		c := &w.Companies[i]
		if c.IsNPC {
			continue
		}
		var made, stock int64
		for j := range c.Buildings {
			if b := &c.Buildings[j]; b.Operational() && !b.Paused {
				made += c.flow(b, item) * w.SpeedFactor()
			}
		}
		if item != Compute {
			stock = c.Amount(item) - w.Reserved(c, item)
			for _, o := range w.Market.Orders {
				if o.CompanyID == c.ID && o.Item == item && o.Side == "sell" {
					stock += o.Amount
				}
			}
			stock = stock * 24 / OutlookHours(w)
		}
		sum += max(0, made+stock) * 1000
	}
	return sum
}

// flow is what the building makes of the item a day at full output, negative
// if it uses it.
func (c *Company) flow(b *Building, item string) int64 {
	units := b.Running(c.OutputPerDay(b))
	switch {
	case b.Kind == "fab" && item == Wafer:
		return units
	case b.Kind == "test_lab" && item == Wafer:
		return -units
	case b.Kind == "test_lab" && item == Chip(b.Setting):
		return units * ChipsPerWafer[b.Setting]
	case b.Kind == "assembly_line" && item == Module(b.Setting):
		return units
	case b.Kind == "assembly_line" && item == Recipes[b.Setting].Chip:
		return -units * Recipes[b.Setting].Chips
	case b.Kind == "data_hall" && item == Compute:
		return b.Running(c.ComputePerDay(b))
	}
	return 0
}

// bidAfter is the bid in OutlookHours if companies sell `sales` milli-units a
// day until then. Campaigns end when they are due, or go on if they are renewed.
func bidAfter(w *World, item string, sales int64, renewed bool) int64 {
	later := *w
	if renewed {
		later.Market.Campaigns = slices.Clone(w.Market.Campaigns)
		for i := range later.Market.Campaigns {
			if k := &later.Market.Campaigns[i]; k.Active(w.Tick) {
				k.EndTick += OutlookHours(w) * w.TicksPerDay / 24
			}
		}
	}
	later.Market.Segments = maps.Clone(w.Market.Segments)
	price, window := w.Market.Prices[item], supplyWindow(w, item)
	for range OutlookHours(w) * w.TicksPerDay / 24 {
		later.Tick++
		s := later.Market.Segments[item]
		s.Players += (sales - s.Players) / window
		later.Market.Segments[item] = s
		price = approachPrice(w, price, FairPrice(&later, item))
	}
	return max(MinPrice, price*(10_000-WorldSpreadBPS)/10_000)
}

// warnOfPrices announces expected moves of OutlookWarnPercent or more, once a
// day per item and direction.
func warnOfPrices(w *World, events *[]Event) {
	if w.Tick%max(1, w.TicksPerDay/24) != 0 {
		return
	}
	for _, item := range SegmentItems {
		bid, outlook := WorldBid(w, item), PriceOutlook(w, item).Bid
		change := (outlook - bid) * 100 / bid
		if max(change, -change) < OutlookWarnPercent {
			continue
		}
		direction := int64(1)
		if change < 0 {
			direction = -1
		}
		if last, ok := w.Market.Warned[item]; ok && last*direction > 0 && w.Tick-last*direction < w.TicksPerDay {
			continue
		}
		if w.Market.Warned == nil {
			w.Market.Warned = map[string]int64{}
		}
		w.Market.Warned[item] = w.Tick * direction
		*events = append(*events, Event{Tick: w.eventTick(), Kind: "price_outlook", Public: true,
			Payload: map[string]any{"item": item, "bid": bid, "outlook": outlook, "percent": change, "hours": OutlookHours(w)}})
	}
}

// ComputeOutlook is how much compute the company will have to sell until the
// coming midnight, after its contracts, and how much of it the world will
// take, if all halls keep running as they do now.
func ComputeOutlook(w *World, companyID int64) (offered, sold int64) {
	midnight := (w.Tick/w.TicksPerDay + 1) * w.TicksPerDay
	sales := ComputeSalesPerDay - w.Tick%w.TicksPerDay*ComputeSalesPerDay/w.TicksPerDay
	own, offers, me := make([]int64, len(w.Companies)), make([]int64, len(w.Companies)), -1
	for i := range w.Companies {
		c := &w.Companies[i]
		units := c.Compute
		for j := range c.Buildings {
			if b := &c.Buildings[j]; b.Kind == "data_hall" && b.Operational() && b.IdleReason == "" && !b.Paused {
				units += b.Running(c.ComputePerDay(b)) * w.SpeedFactor() * (midnight - w.Tick) / w.TicksPerDay
			}
		}
		units = max(0, units-w.Reserved(c, Compute))
		more := PartnersPerDay(w, c, Compute, c.Megaproject.Stage)
		for _, k := range w.Market.Campaigns {
			if k.CompanyID == c.ID && k.Item == Compute && k.Active(midnight) {
				more += CampaignPerDay(w, Compute)
			}
		}
		own[i] = min(units, more*sales/ComputeSalesPerDay)
		offers[i] = units - own[i]
		if c.ID == companyID {
			me = i
		}
	}
	if me < 0 {
		return 0, 0
	}
	taken := shareCompute(w, offers, Demand(w, Compute)*sales/ComputeSalesPerDay)
	return own[me] + offers[me], own[me] + taken[me]
}
