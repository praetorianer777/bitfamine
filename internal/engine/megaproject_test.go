package engine

import "testing"

func TestTheMegaprojectGoesStageByStage(t *testing.T) {
	w := newTestWorld(t)
	c := w.Company(1)
	c.Capital = 10_000_000 * Credit
	value := Value(w, c)
	_, events := Step(w, []Action{act(1, "megaproject", nil), act(1, "megaproject", nil)})
	if got := reasons(events); len(got) != 1 || got[0] != "megaproject_running" {
		t.Fatalf("two stages at once: %v", got)
	}
	for stage := int64(1); stage <= MegaprojectStages; stage++ {
		if _, err := megaproject(w, w.Company(1), nil); err != nil {
			t.Fatal(err)
		}
		var events []Event
		w, events = run(w, 2*tpd, nil)
		if w.Company(1).Megaproject.Stage != stage || len(kindsOf(events, "megaproject_stage")) != 1 {
			t.Fatalf("after stage %d: %+v", stage, w.Company(1).Megaproject)
		}
	}
	if spent := w.Company(1).Megaproject.Spent(); spent != MegaprojectStages*(MegaprojectStages+1)/2*MegaprojectBaseCost {
		t.Errorf("spent %d", spent)
	}
	if got := Value(w, w.Company(1)); got > value-7*MegaprojectBaseCost {
		t.Errorf("value %d after %d: more than three quarters of the cost count", got, value)
	}
	if _, err := megaproject(w, w.Company(1), nil); err == nil {
		t.Error("a sixth stage")
	}
}

func TestAPausedBuildingUsesNothing(t *testing.T) {
	w := readyCompany(newTestWorld(t), 1, "fab")
	c := w.Company(1)
	fab, before := c.Buildings[len(c.Buildings)-1].ID, c.Stats.Produced[Wafer]
	w, events := run(w, tpd, map[int64][]Action{w.Tick + 1: {act(1, "pause", Params{"building_id": fab})}})
	if made := w.Company(1).Stats.Produced[Wafer] - before; made != 0 || len(reasons(events)) != 0 {
		t.Errorf("made %d wafers while paused, %v", made, reasons(events))
	}
	w, _ = run(w, tpd, map[int64][]Action{w.Tick + 1: {act(1, "resume", Params{"building_id": fab})}})
	if w.Company(1).Stats.Produced[Wafer] == before {
		t.Error("made nothing after resuming")
	}
}

func TestAPriceUnderPressureMakesTheNewsBeforeItMoves(t *testing.T) {
	w := newMarketWorld(t)
	w.Market.Prices[hbm] = BasePrices[hbm] / 3
	before := w.Market.Prices[hbm]
	want := PriceOutlook(w, hbm).Bid
	w, events := run(w, tpd/24, nil)
	news := kindsOf(events, "price_outlook")
	if len(news) != 1 || news[0].Payload["item"] != hbm {
		t.Fatalf("news %+v", news)
	}
	w, events = run(w, tpd-tpd/24, nil)
	if len(kindsOf(events, "price_outlook")) != 0 {
		t.Error("announced twice within a day")
	}
	if got := WorldBid(w, hbm); got <= before || got < want*9/10 || got > want*11/10 {
		t.Errorf("bid %d after a day, expected %d", got, want)
	}
}

func TestTheComputeOutlookMatchesTheSale(t *testing.T) {
	w := newTestWorld(t)
	c := w.Company(1)
	c.Capital = 1_000_000 * Credit
	c.Engineers = 10
	c.Buildings = append(c.Buildings, Building{ID: 800, Kind: "grid", Level: 5},
		Building{ID: 801, Kind: "data_hall", Level: 3, Installed: map[string]int64{"module:hbm_stack": 150}})
	w, _ = run(w, 2, nil)
	offered, sold := ComputeOutlook(w, 1)
	w, events := run(w, int(tpd-w.Tick), nil)
	e := kindsOf(events, "compute_sold")
	if len(e) != ComputeSalesPerDay {
		t.Fatalf("%d sales", len(e))
	}
	var units, lost int64
	for _, sale := range e {
		units += sale.Payload["units"].(int64)
		lost += sale.Payload["lost"].(int64)
	}
	if near := func(a, b int64) bool { return max(a-b, b-a)*50 <= max(b, 1) }; !near(offered, units+lost) || !near(sold, units) {
		t.Errorf("outlook %d of %d, sold %d of %d", sold, offered, units, units+lost)
	}
}

func TestASmallContractDoesNotBlockReputationForABigOne(t *testing.T) {
	w := newTestWorld(t)
	small := Contract{ID: 1, Status: ContractFulfilled, Delivered: 1, Terms: Terms{Seller: 1, Buyer: 2, Item: Wafer, UnitsPerDay: 1, Days: 1, Price: 1}}
	big := Contract{ID: 2, Status: ContractActive, Delivered: 5_000, Terms: Terms{Seller: 1, Buyer: 2, Item: Wafer, UnitsPerDay: 1_000, Days: 5, Price: 2_000}}
	w.Contracts = []Contract{small, big}
	if !earnsReputation(w, &w.Contracts[1], w.Company(1)) {
		t.Error("a contract that earned nothing blocked the next one")
	}
	w.Contracts[0].SellerEarned = true
	if earnsReputation(w, &w.Contracts[1], w.Company(1)) || !earnsReputation(w, &w.Contracts[1], w.Company(2)) {
		t.Error("the wait must hold for the party that earned, and only for it")
	}
}

func TestTheLastDayTakesAnyAmount(t *testing.T) {
	w := newTestWorld(t)
	w.EndTick = 3 * tpd
	w.Company(1).Capital = 1_000_000 * Credit
	pay := act(1, "megaproject", Params{"amount": 10_000 * Credit})
	if _, _, err := Apply(w, pay, 0); err == nil || err.Error() != "not_last_day" {
		t.Fatalf("before the last day: %v", err)
	}
	w, _ = run(w, 2*tpd, nil)
	before := w.Company(1).Capital
	w, _, err := Apply(w, pay, w.Time)
	if err != nil {
		t.Fatal(err)
	}
	c := w.Company(1)
	if c.Megaproject.Paid != 10_000*Credit || c.Capital != before-10_000*Credit || c.Megaproject.Spent() != 10_000*Credit {
		t.Fatalf("%+v, capital %d", c.Megaproject, c.Capital)
	}
	w, _, err = Apply(w, act(1, "megaproject", Params{"amount": 900_000 * Credit}), w.Time)
	if stage, paid := w.Company(1).Megaproject.Part(); err != nil || stage != 6 || paid != 160_000*Credit {
		t.Errorf("%v, 910,000 cr reach stage %d and pay %d of it", err, stage, paid)
	}
	_, err = beginStage(w, w.Company(1))
	if m := w.Company(1).Megaproject; err != nil || m.ReadyAt == 0 || m.Paid != 860_000*Credit || m.Spent() != 910_000*Credit {
		t.Errorf("starting the paid stage: %v, %+v", err, m)
	}
}
