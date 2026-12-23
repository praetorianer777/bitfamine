package engine

import "testing"

func TestATakeoverAndTheWayBack(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Capital = 10_000_000 * Credit
	buy := func(n int64) Action { return act(1, "buy_shares", Params{"target_id": int64(2), "shares": n}) }
	price := SharePrice(w, w.Company(2))
	targetCash := w.Company(2).Capital
	w, events := Step(w, []Action{buy(10)})
	if got := reasons(events); len(got) != 0 || w.Company(2).Shares[1] != 10 || w.Company(2).Capital != targetCash+10*price {
		t.Fatalf("buy %v, shares %v", got, w.Company(2).Shares)
	}
	if SharePrice(w, w.Company(2)) <= price {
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
	attack := SharePrice(w, w.Company(2))
	if defense := BuyBackPrice(w, w.Company(2), 1); defense >= attack {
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
	if _, err := buyBack(w, w.Company(2), Params{"shares": int64(4)}); err != nil {
		t.Fatal(err)
	}
	if got := w.Company(1).StakeCost[2]; got != paid-paid*4/10 {
		t.Errorf("cost %d after 4 of 10 went back, want %d", got, paid-paid*4/10)
	}
}
