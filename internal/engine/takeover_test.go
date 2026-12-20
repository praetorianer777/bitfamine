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
