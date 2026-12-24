package engine

import "testing"

func hallWorld(t *testing.T) (*World, int64) {
	t.Helper()
	w := readyCompany(newTestWorld(t), 1, "grid", "data_hall")
	var hall int64
	for _, b := range w.Company(1).Buildings {
		if b.Kind == "data_hall" && b.Operational() {
			hall = b.ID
		}
	}
	if hall == 0 {
		t.Fatalf("no hall in %+v", w.Company(1).Buildings)
	}
	for w.Tick%tpd != 0 {
		w, _ = Step(w, nil)
	}
	return w, hall
}

func TestHallsTurnInstalledModulesIntoCompute(t *testing.T) {
	w, hall := hallWorld(t)
	c := w.Company(1)
	c.Add(Module("hbm_stack"), 10)
	c.Add(Module("rdimm"), 100)
	w, events := Step(w, []Action{
		act(1, "install", Params{"building_id": hall, "item": Module("hbm_stack"), "amount": 10}),
		act(1, "install", Params{"building_id": hall, "item": Module("rdimm"), "amount": 41}),
		act(1, "install", Params{"building_id": hall, "item": Module("rdimm"), "amount": 60}),
		act(1, "install", Params{"building_id": hall, "item": Module("rdimm"), "amount": 1}),
		act(1, "install", Params{"building_id": hall, "item": Module("dimm"), "amount": 1}),
		act(1, "cancel_install", Params{"building_id": hall}),
	})
	if got := reasons(events); len(got) != 2 || got[0] != "no_slots" || got[1] != "invalid_item" {
		t.Fatalf("rejections %v", got)
	}
	c = w.Company(1)
	if c.Amount(Module("rdimm")) != 60 || c.Amount(Module("hbm_stack")) != 0 {
		t.Fatalf("stock %v", c.Inventory)
	}
	capital := c.Capital
	w, _ = run(w, tpd-1, nil)
	c = w.Company(1)
	perDay := int64(10*12 + 40*2)
	// The install came with the first tick, so that tick yielded nothing.
	if sold := c.Stats.Sold[Compute]; sold < perDay*(tpd-1)/tpd || sold > perDay || c.Compute != 0 {
		t.Fatalf("sold %d compute, %d left", sold, c.Compute)
	}
	if c.Stats.SoldValue[Compute] <= 0 || c.Capital-capital+DailyCosts(w, c).Total <= 0 {
		t.Errorf("value %d, capital %d → %d", c.Stats.SoldValue[Compute], capital, c.Capital)
	}

	w, _ = run(w, 4*tpd, nil)
	for _, b := range w.Company(1).Buildings {
		if b.ID == hall && (b.Installed[Module("hbm_stack")] != 10 || b.Installed[Module("rdimm")] != 38) {
			t.Errorf("after five days %v (wear %v), want 1.5 %% a day worn", b.Installed, b.Wear)
		}
	}
}

func TestComputeGoesToContractsFirst(t *testing.T) {
	w, hall := hallWorld(t)
	w.Company(1).Add(Module("hbm_stack"), 10)
	w, _ = Step(w, []Action{act(1, "install", Params{"building_id": hall, "item": Module("hbm_stack"), "amount": 10})})
	w, events := Step(w, []Action{offerAction(1, terms(2, "sell", Params{"item": Compute, "units_per_day": 50,
		"price": 10 * Credit, "prepay_bps": 0}))})
	if r := reasons(events); len(r) > 0 {
		t.Fatalf("offer rejected: %v", r)
	}
	w, events = Step(w, []Action{act(2, "accept_offer", Params{"offer_id": w.Offers[0].ID})})
	if r := reasons(events); len(r) > 0 {
		t.Fatalf("accept rejected: %v", r)
	}
	for w.Tick%tpd != 0 {
		w, _ = Step(w, nil)
	}
	if k := w.Contracts[0]; k.Delivered != 50 || k.Shortfalls != 0 {
		t.Errorf("contract %+v", k)
	}
	if w.Company(2).Amount(Compute) != 0 || w.Company(1).Stats.Sold[Compute] == 0 {
		t.Errorf("compute was stored or not sold: %v", w.Company(1).Stats.Sold)
	}
}

func TestShortComputeDemandIsSharedInProportion(t *testing.T) {
	w := newTestWorld(t)
	demand := Demand(w, Compute) / ComputeSalesPerDay
	w.Company(1).Archetype, w.Company(2).Archetype = "broker", "broker"
	w.Company(1).Compute, w.Company(2).Compute = demand, 3*demand
	var events []Event
	settleCompute(w, &events)
	first, second := w.Company(1).Stats.Sold[Compute], w.Company(2).Stats.Sold[Compute]
	if first != demand/4 || first+second != demand {
		t.Errorf("sold %d and %d of a demand of %d", first, second, demand)
	}
	if w.Company(1).Compute != 0 || w.Company(2).Compute != 0 {
		t.Error("unsold compute was kept")
	}
}

func TestComputeBelowTheDemandSellsInFull(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Compute, w.Company(2).Compute = 7, 11
	var events []Event
	settleCompute(w, &events)
	if a, b := w.Company(1).Stats.Sold[Compute], w.Company(2).Stats.Sold[Compute]; a != 7 || b != 11 {
		t.Errorf("sold %d and %d, want 7 and 11", a, b)
	}
}

func TestWearFollowsTheRoundSpeed(t *testing.T) {
	w, hall := hallWorld(t)
	w.Speed = 5
	for i := range w.Company(1).Buildings {
		if b := &w.Company(1).Buildings[i]; b.ID == hall {
			b.Installed = map[string]int64{Module("rdimm"): 50}
		}
	}
	w, _ = run(w, tpd, nil)
	for _, b := range w.Company(1).Buildings {
		if b.ID == hall && b.Installed[Module("rdimm")] != 47 {
			t.Errorf("%d of 50 modules left after a day at speed 5, want 47", b.Installed[Module("rdimm")])
		}
	}
}

func TestHalfOfTheComputeDemandGoesToDataCentersFirst(t *testing.T) {
	w := newTestWorld(t)
	demand := Demand(w, Compute) / ComputeSalesPerDay
	w.Company(1).Archetype, w.Company(2).Archetype = "data_center", "broker"
	w.Company(1).Compute, w.Company(2).Compute = demand/2, 9*demand
	var events []Event
	settleCompute(w, &events)
	first, second := w.Company(1).Stats.Sold[Compute], w.Company(2).Stats.Sold[Compute]
	if first != demand/2 || first+second != demand {
		t.Errorf("sold %d and %d of a demand of %d", first, second, demand)
	}
}

func TestComputeForContractsIsHeldBackUntilMidnight(t *testing.T) {
	w := newTestWorld(t)
	w, _ = run(w, 5, nil)
	w.Contracts = []Contract{{ID: 1, Status: ContractActive, FirstTick: 1,
		Terms: Terms{Seller: 1, Buyer: 2, Item: Compute, UnitsPerDay: 30, Days: 3, Price: Credit}}}
	w.Company(1).Compute = 50
	var events []Event
	settleCompute(w, &events)
	if c := w.Company(1); c.Compute != 30 || c.Stats.Sold[Compute] != 20 {
		t.Errorf("%d left, %d sold", c.Compute, c.Stats.Sold[Compute])
	}
}

func TestAHallDrawsPowerByItsSlotsInUse(t *testing.T) {
	b := Building{Kind: "data_hall", Level: 2, Installed: map[string]int64{Module("hbm_stack"): 10}}
	if got := b.PowerNeed(); got != 600 {
		t.Errorf("10 of 100 slots draw %d kW", got)
	}
}

func TestALimitedProducerMakesPartOfItsOutput(t *testing.T) {
	w := readyCompany(newTestWorld(t), 2, "test_lab")
	lab := firstOfKind(t, w.Company(2), "test_lab").ID
	w.Company(2).Add(Wafer, 1_000)
	made := func(percent int64) int64 {
		w, events := Step(w.Clone(), []Action{act(2, "limit_output", Params{"building_id": lab, "percent": percent})})
		if got := reasons(events); len(got) > 0 {
			t.Fatalf("refused: %v", got)
		}
		before := w.Company(2).Amount(Chip("commodity"))
		w, _ = run(w, int(tpd), nil)
		return w.Company(2).Amount(Chip("commodity")) - before
	}
	if full, half := made(100), made(50); full == 0 || max(half*2-full, full-half*2)*50 > full {
		t.Errorf("made %d without and %d with a limit of 50 %%", full, half)
	}
}

func TestSparesReplaceWornModules(t *testing.T) {
	w, hall := hallWorld(t)
	stack := Module("hbm_stack")
	w.Company(1).Add(stack, 80)
	w, _ = Step(w, []Action{act(1, "install", Params{"building_id": hall, "item": stack, "amount": 50}),
		act(1, "install", Params{"building_id": hall, "item": stack, "amount": 20})})
	w, _ = run(w, 5*tpd, nil)
	b := w.Company(1).Building(hall)
	if worn := w.Company(1).Stats.Worn[stack]; worn == 0 || b.Installed[stack] != 50 || b.ToInstall[stack] != 20-worn ||
		w.Company(1).Amount(stack) != 30-worn {
		t.Errorf("%d worn, hall %+v, %d in stock", worn, b, w.Company(1).Amount(stack))
	}
}
