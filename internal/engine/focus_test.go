package engine

import (
	"slices"
	"testing"
)

func focusWorld(t *testing.T) *World {
	t.Helper()
	w := newMarketWorld(t)
	w.EndTick = 2 * tpd
	w.Tick = tpd
	w.Time = w.Tick * w.TickSeconds()
	return w
}

func choose(company int64, focus string) Action {
	return act(company, "choose_focus", Params{"focus": focus})
}

func TestTheFocusIsChosenOnceFromTheMiddleOn(t *testing.T) {
	w := newTestWorld(t)
	w.EndTick = 4 * tpd
	w, events := Step(w, []Action{choose(1, FocusMass)})
	if got := reasons(events); !slices.Equal(got, []string{"focus_not_open"}) {
		t.Errorf("reasons %v", got)
	}
	w, _ = run(w, 2*tpd, nil)
	w, events = Step(w, []Action{choose(1, "all"), choose(1, FocusMass), choose(1, FocusTech)})
	if got := reasons(events); !slices.Equal(got, []string{"invalid_focus", "focus_taken"}) || w.Company(1).Focus != FocusMass {
		t.Errorf("reasons %v, focus %q", got, w.Company(1).Focus)
	}
	if got := kindsOf(events, "focus_chosen"); len(got) != 1 || !got[0].Public {
		t.Errorf("news %+v", got)
	}
}

func TestTheFocusChangesOutputCostsAndSlots(t *testing.T) {
	base := newTestWorld(t).Company(1)
	fab := &Building{Kind: "fab", Level: 1}
	for focus, want := range map[string]struct{ output, cost, slots int64 }{
		FocusMass: {110, 100, 0}, FocusTech: {100, 125, 0}, FocusTrade: {90, 100, TradeSlots},
	} {
		c := *base
		c.Focus = focus
		if got := c.OutputPerDay(fab); got != base.OutputPerDay(fab)*want.output/100 {
			t.Errorf("%s: output %d", focus, got)
		}
		if got := c.LevelCost("fab", 2); got != base.LevelCost("fab", 2)*want.cost/100 {
			t.Errorf("%s: cost %d", focus, got)
		}
		if got := c.ContractSlots(); got != base.ContractSlots()+want.slots {
			t.Errorf("%s: %d slots", focus, got)
		}
	}
}

func TestOnlyOwnGoodsBringTheTechnologyPremium(t *testing.T) {
	w := focusWorld(t)
	c := w.Company(1)
	c.Stats.Produced = map[string]int64{hbm: 500}
	c.Inventory[hbm] = 30
	w, events := Step(w, []Action{choose(1, FocusTech)})
	if got := reasons(events); len(got) != 0 {
		t.Fatal(got)
	}
	c = w.Company(1)
	if got := c.focusBonus(hbm, 40, 40*1_000); got != 30*1_000*TechPricePercent/100 {
		t.Errorf("40 units bring %d, only 30 are its own", got)
	}
	if got := c.focusBonus(hbm, 10, 10*1_000); got != 0 {
		t.Errorf("bought units bring %d", got)
	}
}

func TestAMassProducerFindsMoreCustomersButHBMSellsForLess(t *testing.T) {
	w := focusWorld(t)
	c := w.Company(1)
	c.Focus = FocusMass
	share := Demand(w, Chip("server")) / playerCompanies(w)
	if got := PartnersPerDay(w, c, Chip("server"), 0); got != share*MassCustomersPercent/100 {
		t.Errorf("%d more server chips of a share of %d", got, share)
	}
	if got := PartnersPerDay(w, c, hbm, 0); got != 0 {
		t.Errorf("%d more HBM", got)
	}
	if got := c.focusBonus(hbm, 10, 10_000); got != -1_000 {
		t.Errorf("HBM bonus %d", got)
	}
}

func TestATradingHouseMayOweTwoTenders(t *testing.T) {
	w, o := tenderWorld(t)
	w.Company(1).Focus = FocusTrade
	for range 2 {
		next := *o
		next.ID, next.Bids = w.NewID(), nil
		w.Tenders = append(w.Tenders, next)
	}
	var bids []Action
	for i := range w.Tenders {
		bids = append(bids, bid(1, &w.Tenders[i], 100), bid(2, &w.Tenders[i], 200))
	}
	w, _ = Step(w, bids)
	w, _ = run(w, 9, nil)
	if a := w.Tenders; a[0].Winner != 1 || a[1].Winner != 1 || a[2].Winner != 2 {
		t.Errorf("winners %d, %d and %d", a[0].Winner, a[1].Winner, a[2].Winner)
	}
}

func TestCorporationsPayATradingHouseMore(t *testing.T) {
	paid := func(focus string) int64 {
		w := newTestWorld(t)
		w.Company(1).Focus = focus
		w.Company(2).IsNPC = true
		w.Company(1).Inventory[Wafer] = 1_000
		w.Contracts = []Contract{{ID: w.NewID(), Status: ContractActive, Terms: Terms{Seller: 1, Buyer: 2,
			Item: Wafer, UnitsPerDay: 100, Price: 2_000, Days: 3, BreachAfter: 1}}}
		w.Company(2).Capital = 1_000_000 * Credit
		before := w.Company(1).Capital
		w, _ = run(w, tpd, nil)
		if w.Contracts[0].Delivered != 100 {
			t.Fatalf("delivered %d", w.Contracts[0].Delivered)
		}
		return w.Company(1).Capital - before
	}
	if got := paid(FocusTrade) - paid(""); got != 100*2_000*TradeBonusPercent/100 {
		t.Errorf("trading house gets %d more", got)
	}
}
