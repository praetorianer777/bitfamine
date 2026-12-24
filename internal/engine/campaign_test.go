package engine

import "testing"

func TestACampaignSellsMoreForItsCompanyAlone(t *testing.T) {
	w := newTestWorld(t)
	item := Chip("server")
	stock := Demand(w, item) * 5
	for id := int64(1); id <= 2; id++ {
		w.Company(id).Capital = 1_000_000 * Credit
		w.Company(id).Add(item, stock)
	}
	cost, perDay, fair := CampaignCost(w, item), CampaignPerDay(w, item), FairPrice(w, item)
	event, err := campaign(w, w.Company(1), Params{"item": item})
	if err != nil {
		t.Fatal(err)
	}
	if public, ok := event[publicKey].(Event); !ok || !public.Public || public.Kind != "campaign_started" {
		t.Errorf("no public event: %v", event)
	}
	if paid := 1_000_000*Credit - w.Company(1).Capital; paid != cost {
		t.Errorf("paid %d, want %d", paid, cost)
	}
	if FairPrice(w, item) <= fair {
		t.Error("the new customers do not lift the price")
	}
	if _, err := campaign(w, w.Company(1), Params{"item": item}); err == nil {
		t.Error("two campaigns of one company for one item")
	}
	orders := map[int64][]Action{w.Tick + 1: {order(1, "sell", MinPrice, stock, item), order(2, "sell", MinPrice, stock, item)}}
	w, _ = run(w, tpd+1, orders)
	more := w.Company(1).Stats.Sold[item] - w.Company(2).Stats.Sold[item]
	if more < perDay*9/10 || more > perDay*11/10 {
		t.Errorf("sold %d more than the rival in a day, want about %d", more, perDay)
	}
	w, _ = run(w, CampaignDays*tpd, nil)
	if RunningCampaign(w, item, 1) != nil {
		t.Error("the campaign never ends")
	}
	if _, err := campaign(w, w.Company(2), Params{"item": item}); err != nil || len(w.Market.Campaigns) != 1 {
		t.Errorf("a campaign after the first: %v, %d kept", err, len(w.Market.Campaigns))
	}
}

func TestACampaignForComputeSellsTheSurplus(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Capital = 1_000_000 * Credit
	if _, err := campaign(w, w.Company(1), Params{"item": Compute}); err != nil {
		t.Fatal(err)
	}
	demand := Demand(w, Compute) / ComputeSalesPerDay
	w.Company(1).Compute, w.Company(2).Compute = demand, demand
	var events []Event
	settleCompute(w, &events)
	first, second := w.Company(1).Stats.Sold[Compute], w.Company(2).Stats.Sold[Compute]
	if first+second != demand+CampaignPerDay(w, Compute)/ComputeSalesPerDay || first <= second {
		t.Errorf("sold %d with and %d without a campaign, demand %d", first, second, demand)
	}
}

func TestAShortCampaignPaysForAWholeDay(t *testing.T) {
	w := newTestWorld(t)
	slow := CampaignCost(w, Wafer) * 100 / PriceOutlook(w, Wafer).Bid
	w.Speed = 5
	// A day is the shortest campaign: at speed 5 it brings five days of
	// demand where three would do.
	if fast := CampaignCost(w, Wafer) * 100 / PriceOutlook(w, Wafer).Bid; fast < slow*160/100 || fast > slow*170/100 || CampaignLength(w) != 1 {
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
