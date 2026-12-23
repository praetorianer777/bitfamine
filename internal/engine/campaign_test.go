package engine

import "testing"

func TestACampaignRaisesDemandForAWhile(t *testing.T) {
	w := newTestWorld(t)
	item := Chip("server")
	c := w.Company(1)
	c.Capital = 1_000_000 * Credit
	cost, before, other := CampaignCost(w, item), Demand(w, item), Demand(w, Wafer)
	if want := before * CampaignPercent / 100 * CampaignDays * WorldBid(w, item) * CampaignCostPercent / 100; cost < want*99/100 || cost > want*101/100 {
		t.Errorf("a campaign costs %d, want about %d", cost, want)
	}
	event, err := campaign(w, c, Params{"item": item})
	if err != nil {
		t.Fatal(err)
	}
	if public, ok := event[publicKey].(Event); !ok || !public.Public || public.Kind != "campaign_started" {
		t.Errorf("no public event: %v", event)
	}
	if c.Capital != 1_000_000*Credit-cost {
		t.Errorf("paid %d, want %d", 1_000_000*Credit-c.Capital, cost)
	}
	if got := Demand(w, item); got < before*119/100 || got > before*121/100 || Demand(w, Wafer) != other {
		t.Errorf("demand %d → %d, wafers %d → %d", before, got, other, Demand(w, Wafer))
	}
	w.Company(2).Capital = 1_000_000 * Credit
	if _, err := campaign(w, w.Company(2), Params{"item": item}); err == nil {
		t.Error("two campaigns for one item")
	}
	w.Tick += CampaignDays * tpd
	if RunningCampaign(w, item) != nil {
		t.Error("the campaign never ends")
	}
	if _, err := campaign(w, w.Company(2), Params{"item": item}); err != nil || len(w.Market.Campaigns) != 1 {
		t.Errorf("a campaign after the first: %v, %d kept", err, len(w.Market.Campaigns))
	}
}

func TestAShortCampaignPaysForAWholeDay(t *testing.T) {
	w := newTestWorld(t)
	slow := CampaignCost(w, Wafer)
	w.Speed = 5
	// A day is the shortest campaign: at speed 5 it brings five days of
	// demand where three would do.
	if fast := CampaignCost(w, Wafer); fast < slow*160/100 || fast > slow*170/100 || CampaignLength(w) != 1 {
		t.Errorf("%d at speed 1, %d at speed 5 for %d days", slow, fast, CampaignLength(w))
	}
}

func TestACampaignNeedsMoneyAndAnItem(t *testing.T) {
	w := newTestWorld(t)
	c := w.Company(1)
	c.Capital = 1
	if _, err := campaign(w, c, Params{"item": Wafer}); err == nil || c.Capital != 1 || len(w.Market.Campaigns) != 0 {
		t.Errorf("a campaign without money: %v", err)
	}
	c.Capital = 1_000_000 * Credit
	if _, err := campaign(w, c, Params{"item": "gold"}); err == nil {
		t.Error("a campaign for gold")
	}
}
