package engine

import "testing"

func TestATakeoverAndTheWayBack(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Capital = 10_000_000 * Credit
	buy := func(n int64) Action { return act(1, "buy_shares", Params{"target_id": int64(2), "shares": n}) }
	cost := ShareCost(w, w.Company(2), 10)
	targetCash := w.Company(2).Capital
	w, events := Step(w, []Action{buy(10)})
	if got := reasons(events); len(got) != 0 || w.Company(2).Shares[1] != 10 || w.Company(2).Capital != targetCash+cost {
		t.Fatalf("buy %v, shares %v", got, w.Company(2).Shares)
	}
	if ShareCost(w, w.Company(2), 10) <= cost {
		t.Error("the price did not rise with the outside holding")
	}
	if _, events = Step(w, []Action{buy(1)}); len(reasons(events)) != 1 || reasons(events)[0] != "share_limit" {
		t.Errorf("a second buy the same day: %v", reasons(events))
	}
	for w.Company(2).Shares[1] < ControlShares {
		w, _ = run(w, tpd, nil)
		if NoticeEnds(w, w.Company(2), 1) > 0 {
			continue
		}
		w, events = Step(w, []Action{buy(min(MaxSharesPerDay, ControlShares-w.Company(2).Shares[1]))})
		if got := reasons(events); len(got) != 0 {
			t.Fatalf("buy %v", got)
		}
	}
	if w.Company(2).ParentID != 1 || len(kindsOf(events, "takeover")) != 1 {
		t.Fatalf("parent %d, events %+v", w.Company(2).ParentID, events)
	}
	if _, events = Step(w, []Action{act(2, "sue", Params{"defendant_id": int64(1), "kind": "patent"})}); len(reasons(events)) != 1 ||
		reasons(events)[0] != "parent_company" {
		t.Errorf("the subsidiary sued its parent: %v", reasons(events))
	}
	w.Company(2).Capital = 100_000 * Credit
	parentCash := w.Company(1).Capital
	w, events = run(w, tpd, nil)
	if len(kindsOf(events, "dividend_received")) != 1 || w.Company(1).Capital <= parentCash {
		t.Errorf("no dividend: %d -> %d", parentCash, w.Company(1).Capital)
	}
	if len(w.Company(2).Shares) != 1 || FreeShares(w, w.Company(2), 1) != ControlShares {
		t.Fatalf("shares %v, free %d", w.Company(2).Shares, FreeShares(w, w.Company(2), 1))
	}
	w.Company(2).Capital = 100_000_000 * Credit
	w, events = Step(w, []Action{act(2, "buy_back", Params{"shares": int64(2)})})
	if got := reasons(events); len(got) != 0 || w.Company(2).ParentID != 0 || len(kindsOf(events, "independence")) != 1 {
		t.Errorf("buy back %v, parent %d", got, w.Company(2).ParentID)
	}
}

// outside is what the company is worth less the share others hold, as the
// score counts it.
func outside(w *World, id int64) int64 {
	c := w.Company(id)
	return Value(w, c) * c.OwnShares() / TotalShares
}

func TestTheTargetNeverLosesByASale(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Capital = 10_000_000 * Credit
	for w.Company(2).Shares[1] < 40 {
		before := outside(w, 2)
		if _, err := buyShares(w, w.Company(1), Params{"target_id": int64(2), "shares": int64(10)}); err != nil {
			t.Fatal(err)
		}
		if after := outside(w, 2); after < before {
			t.Errorf("at %d shares the target went from %d to %d", w.Company(2).Shares[1], before, after)
		}
		w.Tick += NoticeDays * tpd
	}
	attack := ShareCost(w, w.Company(2), 1)
	if defense := BuyBackCost(w, w.Company(2), 1); defense >= attack {
		t.Errorf("buying back costs %d, attacking %d", defense, attack)
	}
}

func TestALargeHoldingIsAnnouncedAndHasToWait(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Capital = 10_000_000 * Credit
	w.Company(2).Capital = 100_000 * Credit
	buy := func(n int64) Action { return act(1, "buy_shares", Params{"target_id": int64(2), "shares": n}) }
	w.Company(2).Shares = map[int64]int64{1: NoticeShares - 1}
	w, events := Step(w, []Action{buy(1)})
	if len(kindsOf(events, "takeover_notice")) != 1 {
		t.Fatalf("no notice: %+v", events)
	}
	w, _ = run(w, tpd, nil)
	if _, events = Step(w, []Action{buy(1)}); len(reasons(events)) != 1 || reasons(events)[0] != "takeover_notice" {
		t.Errorf("bought during the notice: %v", reasons(events))
	}
	w, _ = Step(w, []Action{act(2, "buy_back", Params{"shares": int64(1)})})
	w, events = Step(w, []Action{buy(1)})
	if len(reasons(events)) != 0 || len(kindsOf(events, "takeover_notice")) != 1 {
		t.Errorf("crossing the line again: %v, notices %d", reasons(events), len(kindsOf(events, "takeover_notice")))
	}
	w, _ = run(w, NoticeDays*tpd, nil)
	if w, events = Step(w, []Action{buy(1)}); len(reasons(events)) != 0 || len(kindsOf(events, "takeover_notice")) != 0 {
		t.Errorf("after the notice: %v", reasons(events))
	}
}

func TestTakeoverLimitsFollowTheSpeed(t *testing.T) {
	w := newTestWorld(t)
	for _, tc := range []struct{ speed, shares, days int64 }{{1, 10, 3}, {2, 20, 2}, {5, 25, 1}, {10, 25, 1}} {
		w.Speed = tc.speed
		if SharesPerDay(w) != tc.shares || NoticeLength(w) != tc.days {
			t.Errorf("speed %d: %d shares, %d days", tc.speed, SharesPerDay(w), NoticeLength(w))
		}
	}
}

func TestTheCostOfAStakeFollowsItsSize(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Capital = 10_000_000 * Credit
	w.Company(2).Capital = 100_000 * Credit
	event, err := buyShares(w, w.Company(1), Params{"target_id": int64(2), "shares": int64(10)})
	if err != nil {
		t.Fatal(err)
	}
	paid := event["cost"].(int64)
	if got := w.Company(1).StakeCost[2]; got != paid {
		t.Fatalf("cost %d, want %d", got, paid)
	}
	w.Tick += w.TicksPerDay
	if _, err := buyBack(w, w.Company(2), Params{"shares": int64(4)}); err != nil {
		t.Fatal(err)
	}
	if got := w.Company(1).StakeCost[2]; got != paid-paid*4/10 {
		t.Errorf("cost %d after 4 of 10 went back, want %d", got, paid-paid*4/10)
	}
}

func TestABlockOfSharesCostsTheSameAsItsSlices(t *testing.T) {
	world := func() *World {
		w := newTestWorld(t)
		w.Speed = 5
		w.Company(1).Capital = 10_000_000 * Credit
		w.Company(2).Capital = 1_000_000 * Credit
		return w
	}
	buy := func(w *World, n int64) {
		if _, err := buyShares(w, w.Company(1), Params{"target_id": int64(2), "shares": n}); err != nil {
			t.Fatal(err)
		}
	}
	back := func(w *World, n int64) {
		if _, err := buyBack(w, w.Company(2), Params{"shares": n}); err != nil {
			t.Fatal(err)
		}
	}
	block, slices := world(), world()
	buy(block, 24)
	for range 24 {
		buy(slices, 1)
	}
	if a, b := block.Company(1).Capital, slices.Company(1).Capital; a-b > Credit || b-a > Credit {
		t.Errorf("a block leaves the buyer %d, slices %d", a, b)
	}
	block.Tick += tpd
	slices.Tick += tpd
	back(block, 24)
	for range 24 {
		back(slices, 1)
	}
	if a, b := block.Company(2).Capital, slices.Company(2).Capital; a-b > Credit || b-a > Credit {
		t.Errorf("buying back a block leaves %d, slices %d", a, b)
	}
}

func TestABlockOfSharesIsNoFreeMoney(t *testing.T) {
	for n := int64(1); n <= NoticeShares; n++ {
		w := newTestWorld(t)
		w.Speed = 5
		buyer, target := w.Company(1), w.Company(2)
		buyer.Capital, target.Capital = 10_000_000*Credit, 1_000_000*Credit
		cost := ShareCost(w, target, n)
		if _, err := buyShares(w, buyer, Params{"target_id": target.ID, "shares": n}); err != nil {
			t.Fatal(err)
		}
		if stake := ShareValue(w, target) * n / TotalShares; stake >= cost*9/10 {
			t.Errorf("%d shares cost %d and count %d at once", n, cost, stake)
		}
		if back := BuyBackCost(w, target, n); back >= cost {
			t.Errorf("%d shares bought for %d are bought back for %d", n, cost, back)
		}
	}
}

func TestStakesCountInTheSharePrice(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Capital = 1_000_000 * Credit
	w.Company(2).Capital = 1_000_000 * Credit
	before := ShareValue(w, w.Company(1))
	if _, err := buyShares(w, w.Company(1), Params{"target_id": int64(2), "shares": int64(10)}); err != nil {
		t.Fatal(err)
	}
	if after := ShareValue(w, w.Company(1)); after < before*95/100 {
		t.Errorf("money moved into a stake cut the share value from %d to %d", before, after)
	}
}

func TestASharePriceLimitStopsAPriceThatMoved(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Capital = 1_000_000 * Credit
	cost := ShareCost(w, w.Company(2), 5)
	w.Company(2).Capital += 100_000 * Credit
	buy := Params{"target_id": int64(2), "shares": int64(5), "max_cost": cost}
	if _, err := buyShares(w, w.Company(1), buy); err == nil || w.Company(2).Shares[1] != 0 {
		t.Errorf("bought above the limit: %v", err)
	}
	buy["max_cost"] = ShareCost(w, w.Company(2), 5)
	if _, err := buyShares(w, w.Company(1), buy); err != nil {
		t.Errorf("refused at the limit: %v", err)
	}
	w.Tick += w.TicksPerDay
	if _, err := buyBack(w, w.Company(2), Params{"shares": int64(5), "max_cost": int64(1)}); err == nil {
		t.Error("bought back above the limit")
	}
}

func TestFreshSharesCannotBeBoughtBackForADay(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Capital, w.Company(2).Capital = 10_000_000*Credit, 10_000_000*Credit
	buy := func(n int64) {
		t.Helper()
		if _, err := buyShares(w, w.Company(1), Params{"target_id": int64(2), "shares": n}); err != nil {
			t.Fatal(err)
		}
	}
	back := func() error {
		_, err := buyBack(w, w.Company(2), Params{"shares": int64(TotalShares)})
		return err
	}
	buy(10)
	if err := back(); err == nil {
		t.Fatal("bought back at once")
	}
	w.Tick += w.TicksPerDay
	buy(4)
	if err := back(); err != nil || w.Company(2).Shares[1] != 4 {
		t.Errorf("a later purchase locked the older shares: %v, %v", err, w.Company(2).Shares)
	}
	if err := back(); err == nil {
		t.Error("bought back the fresh shares")
	}
}

func TestSharesBoughtBackUseUpTheDailyLimit(t *testing.T) {
	w := newTestWorld(t)
	c, holder := w.Company(1), w.Company(2)
	c.Capital, holder.Capital = 1_000_000*Credit, 1_000_000*Credit
	c.Shares = map[int64]int64{2: 20}
	buy := func(n int64) Action { return act(2, "buy_shares", Params{"target_id": int64(1), "shares": n}) }
	w, events := Step(w, []Action{act(1, "buy_back", Params{"shares": int64(8)}), buy(3), buy(2)})
	if got := reasons(events); len(got) != 1 || got[0] != "share_limit" || w.Company(1).Shares[2] != 14 {
		t.Errorf("refused %v, holding %d", got, w.Company(1).Shares[2])
	}
}
