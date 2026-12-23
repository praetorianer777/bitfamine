package engine

import "slices"

// Campaigns (docs/ECONOMY.md §9.2): a company pays to raise the world's demand
// for one item for a while. Everyone who sells the item gains, so a campaign
// pays only for a company that sells much of it, and rivals can ride along.

const (
	CampaignPercent = 20
	// CampaignDays is how long a campaign runs at speed 1.
	CampaignDays = 3
	// CampaignCostPercent of the extra sales it can bring is what a campaign
	// costs. More sales come with a better price, so a company with about two
	// fifths of the sales breaks even.
	CampaignCostPercent = 80
)

// Campaign is a company's campaign for an item.
type Campaign struct {
	CompanyID int64  `json:"company_id"`
	Item      string `json:"item"`
	StartTick int64  `json:"start_tick"`
	EndTick   int64  `json:"end_tick"`
}

func (k Campaign) Active(tick int64) bool { return k.StartTick <= tick && tick < k.EndTick }

// CampaignLength is how many days a campaign runs, at least one because
// compute is sold only at midnight.
func CampaignLength(w *World) int64 {
	speed := w.SpeedFactor()
	return max(1, (CampaignDays+speed-1)/speed)
}

// CampaignCost is what a campaign for the item costs now.
func CampaignCost(w *World, item string) int64 {
	extra := Demand(w, item) * CampaignPercent * CampaignLength(w) / 100
	return max(Credit, extra*WorldBid(w, item)*CampaignCostPercent/100)
}

// RunningCampaign is the campaign running for the item, or nil.
func RunningCampaign(w *World, item string) *Campaign {
	for i := range w.Market.Campaigns {
		if k := &w.Market.Campaigns[i]; k.Item == item && k.Active(w.Tick) {
			return k
		}
	}
	return nil
}

func campaignPercent(w *World, item string) int64 {
	if RunningCampaign(w, item) == nil {
		return 0
	}
	return CampaignPercent
}

func campaign(w *World, c *Company, p Params) (map[string]any, error) {
	if c.IsNPC {
		return nil, reject("not_a_player")
	}
	item, err := choiceParam(p, "item", SegmentItems)
	if err != nil {
		return nil, err
	}
	if RunningCampaign(w, item) != nil {
		return nil, reject("campaign_running")
	}
	cost := CampaignCost(w, item)
	if err := pay(c, cost); err != nil {
		return nil, err
	}
	days := CampaignLength(w)
	k := Campaign{CompanyID: c.ID, Item: item, StartTick: w.Tick, EndTick: w.Tick + days*w.TicksPerDay}
	w.Market.Campaigns = append(slices.DeleteFunc(w.Market.Campaigns,
		func(old Campaign) bool { return !old.Active(w.Tick) }), k)
	return map[string]any{"item": item, "percent": int64(CampaignPercent), "days": days, "cost": cost,
		publicKey: Event{Tick: w.eventTick(), Kind: "campaign_started", CompanyID: c.ID, Public: true,
			Payload: map[string]any{"name": c.Name, "item": item, "percent": int64(CampaignPercent), "days": days}}}, nil
}
