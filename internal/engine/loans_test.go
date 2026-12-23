package engine

import "testing"

func TestLoansPayInterestAndFallDue(t *testing.T) {
	w := newTestWorld(t)
	limit := MaxLoan(w, w.Company(1))
	if limit <= 0 || limit%LoanStep != 0 {
		t.Fatalf("limit %d", limit)
	}
	w, events := Step(w, []Action{
		act(1, "take_loan", Params{"amount": limit + LoanStep, "days": 5}),
		act(1, "take_loan", Params{"amount": 1_500 * Credit, "days": 5}),
		act(1, "take_loan", Params{"amount": 2_000 * Credit, "days": 7}),
		act(1, "take_loan", Params{"amount": 2_000 * Credit, "days": 5}),
	})
	if got := reasons(events); len(got) != 3 || got[0] != "loan_too_large" || got[1] != "invalid_amount" || got[2] != "invalid_days" {
		t.Fatalf("rejections %v", got)
	}
	c := w.Company(1)
	if c.Debt() != 2_000*Credit || c.Capital != bareCapital+2_000*Credit {
		t.Fatalf("debt %d capital %d", c.Debt(), c.Capital)
	}
	before := c.Capital
	for w.Tick%tpd != 0 {
		w, _ = Step(w, nil)
	}
	c = w.Company(1)
	if c.Stats.Interest != 2_000*Credit*LoanInterestBPSPerDay/10_000 {
		t.Errorf("interest %d", c.Stats.Interest)
	}
	w, _ = run(w, 4*tpd, nil)
	c = w.Company(1)
	if c.Debt() != 0 || len(c.Loans) != 0 {
		t.Fatalf("loan not due after five midnights: %+v", c.Loans)
	}
	if c.Capital >= before-2_000*Credit {
		t.Errorf("principal not taken: %d → %d", before, c.Capital)
	}
}

func TestRepayingEarlyAndValueLessDebt(t *testing.T) {
	w := newTestWorld(t)
	value := Value(w, w.Company(1))
	w, _ = Step(w, []Action{act(1, "take_loan", Params{"amount": 3_000 * Credit, "days": 10})})
	if got := Value(w, w.Company(1)); got != value {
		t.Errorf("a loan changed the value: %d → %d", value, got)
	}
	id := w.Company(1).Loans[0].ID
	w, events := Step(w, []Action{
		act(1, "repay_loan", Params{"loan_id": id, "amount": 1_000 * Credit}),
		act(1, "repay_loan", Params{"loan_id": id}),
		act(1, "repay_loan", Params{"loan_id": id}),
	})
	if got := reasons(events); len(got) != 1 || got[0] != "invalid_loan_id" {
		t.Fatalf("rejections %v", got)
	}
	if c := w.Company(1); c.Debt() != 0 || c.Capital != bareCapital {
		t.Errorf("debt %d capital %d", c.Debt(), c.Capital)
	}
}

func TestTheBankLiquidatesAfterTwoRedMidnights(t *testing.T) {
	w := newTestWorld(t)
	c := w.Company(1)
	c.Add(Wafer, 10)
	c.Capital = -300 * Credit
	for w.Tick%tpd != tpd-1 {
		w, _ = Step(w, nil)
	}
	w, events := Step(w, nil)
	if w.Company(1).RedDays != 1 || len(kindsOf(events, "liquidated")) != 0 {
		t.Fatalf("liquidated after one midnight: red days %d", w.Company(1).RedDays)
	}
	w, events = run(w, tpd, nil)
	c = w.Company(1)
	if len(kindsOf(events, "liquidated")) != 1 || c.Capital < 0 || c.Amount(Wafer) != 0 {
		t.Fatalf("capital %d, wafers %d, buildings %+v", c.Capital, c.Amount(Wafer), c.Buildings)
	}
	if len(c.Buildings) == 3 && c.Buildings[0].Level == 1 && c.Buildings[1].Level == 1 && c.Buildings[2].Level == 1 {
		t.Error("no building was sold")
	}
}

func kindsOf(events []Event, kind string) []Event {
	var out []Event
	for _, e := range events {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

func TestTheBankSellsSupportBuildingsLast(t *testing.T) {
	w := readyCompany(newTestWorld(t), 1, "fab")
	c := w.Company(1)
	for i := range c.Buildings {
		if c.Buildings[i].Kind == "grid" {
			c.Buildings[i].Level = 2
		}
	}
	c.Capital = -10 * Credit
	var events []Event
	liquidate(w, c, &events)
	kinds := map[string]int64{}
	for _, b := range c.Buildings {
		kinds[b.Kind] = b.Level
	}
	if kinds["grid"] != 2 || kinds["office"] != 1 || kinds["warehouse"] != 1 || c.Capital < 0 {
		t.Errorf("after liquidation: %v, capital %d", kinds, c.Capital)
	}
}

func TestHoardedGoodsCountLess(t *testing.T) {
	w := newMarketWorld(t)
	day := Demand(w, hbm) / playerCompanies(w)
	bid := WorldBid(w, hbm)
	if got := GoodsValue(w, hbm, day); got != day*bid {
		t.Errorf("a day's sales count %d, want %d", got, day*bid)
	}
	if got := GoodsValue(w, hbm, 3*day); got != 2*day*bid {
		t.Errorf("three days' goods count %d, want %d", got, 2*day*bid)
	}
	if got := GoodsValue(w, hbm, 13*day); got != 3*day*bid {
		t.Errorf("thirteen days' goods count %d, want %d", got, 3*day*bid)
	}
}
