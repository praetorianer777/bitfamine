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
		act(1, "install", Params{"building_id": hall, "item": Module("rdimm"), "amount": 40}),
		act(1, "install", Params{"building_id": hall, "item": Module("dimm"), "amount": 1}),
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
	demand := Demand(w, Compute)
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
