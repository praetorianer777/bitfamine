package engine

import "slices"

// Campaigns (docs/ECONOMY.md §9.2): a company pays to win customers of its own
// for one item. For a while they buy from it what comes on top of its share of
// the world's demand. That turns idle cash and unsold goods into sales; with
// nothing left to sell it is wasted.

const (
	// CampaignPercent of the world's demand is what the customers buy a day.
	CampaignPercent = 20
	// CampaignDays is how long a campaign runs at speed 1.
	CampaignDays = 3
	// CampaignCostPercent of what the customers can buy at the expected bid is
	// what a campaign costs.
	CampaignCostPercent = 60
)

// Campaign is a company's campaign for an item.
type Campaign struct {
	CompanyID int64  `json:"company_id"`
	Item      string `json:"item"`
	StartTick int64  `json:"start_tick"`
	EndTick   int64  `json:"end_tick"`
	// Room is what the customers may still buy now, in units scaled by
	// ticks_per_day like the world's buckets. Compute, sold once a day, does
	// without: see CampaignPerDay.
	Room int64 `json:"room,omitempty"`
}

func (k Campaign) Active(tick int64) bool { return k.StartTick <= tick && tick < k.EndTick }

// Spent tells whether a compute campaign has had its last sale. Until the next
// tick it still counts as active for that midnight.
func (k Campaign) Spent(tick int64) bool { return k.Item == Compute && k.EndTick <= tick+1 }

// CampaignLength is how many days a campaign runs, at least one because
// compute is sold only at midnight.
func CampaignLength(w *World) int64 {
	speed := w.SpeedFactor()
	return max(1, (CampaignDays+speed-1)/speed)
}

// CampaignPerDay is how many units the customers of a campaign buy a day.
func CampaignPerDay(w *World, item string) int64 { return Demand(w, item) * CampaignPercent / 100 }

// CampaignCost is what a campaign for the item costs now. It goes by the
// outlook: at today's bid, a campaign before an announced rise is a bargain.
func CampaignCost(w *World, item string) int64 {
	return max(Credit, CampaignPerDay(w, item)*CampaignLength(w)*PriceOutlook(w, item).Bid*CampaignCostPercent/100)
}

// RunningCampaign is the company's campaign running for the item, or nil.
func RunningCampaign(w *World, item string, companyID int64) *Campaign {
	for i := range w.Market.Campaigns {
		if k := &w.Market.Campaigns[i]; k.Item == item && k.CompanyID == companyID && k.Active(w.Tick) {
			return k
		}
	}
	return nil
}

func runningCampaigns(w *World, item string) int64 {
	var n int64
	for _, k := range w.Market.Campaigns {
		if k.Item == item && k.Active(w.Tick) {
			n++
		}
	}
	return n
}

// refillCampaigns lets the campaigns' customers want another tick's worth.
// What they do not get now they still want later, until the campaign ends.
func refillCampaigns(w *World) {
	for i := range w.Market.Campaigns {
		if k := &w.Market.Campaigns[i]; k.Item != Compute && k.Active(w.Tick) {
			k.Room += CampaignPerDay(w, k.Item)
		}
	}
}

func campaign(w *World, c *Company, p Params) (map[string]any, error) {
	if c.IsNPC {
		return nil, reject("not_a_player")
	}
	item, err := choiceParam(p, "item", SegmentItems)
	if err != nil {
		return nil, err
	}
	if k := RunningCampaign(w, item, c.ID); k != nil && !k.Spent(w.Tick) {
		return nil, reject("campaign_running")
	}
	cost := CampaignCost(w, item)
	if err := pay(c, cost); err != nil {
		return nil, err
	}
	days := CampaignLength(w)
	end := w.Tick + days*w.TicksPerDay
	if item == Compute {
		// It covers the next sales, one a day. A campaign bought right after
		// midnight would otherwise end just before the first of them.
		end = (w.Tick/w.TicksPerDay+days)*w.TicksPerDay + 1
	}
	k := Campaign{CompanyID: c.ID, Item: item, StartTick: w.Tick, EndTick: end}
	w.Market.Campaigns = append(slices.DeleteFunc(w.Market.Campaigns,
		func(old Campaign) bool { return !old.Active(w.Tick) }), k)
	return map[string]any{"item": item, "units": CampaignPerDay(w, item), "days": days, "cost": cost,
		publicKey: Event{Tick: w.eventTick(), Kind: "campaign_started", CompanyID: c.ID, Public: true,
			Payload: map[string]any{"name": c.Name, "item": item, "units": CampaignPerDay(w, item), "days": days}}}, nil
}
