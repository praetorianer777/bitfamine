package engine

// Outlooks tell players what the market is about to do. Quotes move toward
// their fair price over hours, so the pull is known before the price has
// moved; without it a player only sees a price double after the fact.

const (
	// OutlookWarnPercent is the expected move that makes the news.
	OutlookWarnPercent = 25
	// OutlookMinHours is the shortest time an outlook looks ahead.
	OutlookMinHours = 8
)

// OutlookHours is how far outlooks look ahead: a day at speed 1, less in
// faster rounds, whose prices move faster.
func OutlookHours(w *World) int64 { return max(OutlookMinHours, 24/w.SpeedFactor()) }

// PriceOutlook is where the world's bid for the item will be in OutlookHours
// if demand and what everyone sells stay as they are.
func PriceOutlook(w *World, item string) int64 {
	price, fair := w.Market.Prices[item], FairPrice(w, item)
	for range OutlookHours(w) * w.TicksPerDay / 24 {
		price = approachPrice(w, price, fair)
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
		bid, outlook := WorldBid(w, item), PriceOutlook(w, item)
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

// ComputeOutlook is how much compute the company will have to sell at the
// coming midnight, after its contracts, and how much of it the world will
// take, if all halls keep running as they do now.
func ComputeOutlook(w *World, companyID int64) (offered, sold int64) {
	midnight := (w.Tick/w.TicksPerDay + 1) * w.TicksPerDay
	var all, mine, own int64
	for i := range w.Companies {
		c := &w.Companies[i]
		units := c.Compute
		for j := range c.Buildings {
			if b := &c.Buildings[j]; b.Kind == "data_hall" && b.Operational() && b.IdleReason == "" && !b.Paused {
				units += c.ComputePerDay(b) * w.SpeedFactor() * (midnight - w.Tick) / w.TicksPerDay
			}
		}
		units = max(0, units-w.Reserved(c, Compute))
		campaign := int64(0)
		for _, k := range w.Market.Campaigns {
			if k.CompanyID == c.ID && k.Item == Compute && k.Active(midnight) {
				campaign = min(units, CampaignPerDay(w, Compute))
			}
		}
		all += units - campaign
		if c.ID == companyID {
			mine, own = units, campaign
		}
	}
	if mine == 0 {
		return 0, 0
	}
	sold = own
	if all > 0 {
		sold += min(all, Demand(w, Compute)) * (mine - own) / all
	}
	return mine, sold
}
