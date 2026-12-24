package engine

import (
	"maps"
	"slices"
	"testing"
)

func tenderWorld(t *testing.T) (*World, *Tender) {
	t.Helper()
	w := newTestWorld(t)
	w.EndTick = 10 * tpd
	w.Tenders = []Tender{{ID: w.NewID(), Item: Chip("server"), Units: 100, MaxPrice: 5_000, Reference: 4_000, Deposit: 1_000 * Credit,
		BidsUntil: w.Tick + 10, DueTick: w.Tick + 20}}
	for i := range w.Companies {
		w.Companies[i].Capital = 100_000 * Credit
	}
	return w, &w.Tenders[0]
}

func bid(company int64, o *Tender, price int64) Action {
	return act(company, "bid_tender", Params{"tender_id": o.ID, "price": price})
}

func TestTendersComeInTheSecondHalfOnly(t *testing.T) {
	for _, speed := range []int64{1, 5} {
		w := newTestWorld(t)
		w.Speed, w.EndTick = speed, 7*tpd
		w, events := run(w, 7*tpd, nil)
		if got := int64(len(w.Tenders)); got != PlannedTenders(w) || got != 3*min(speed, MaxTendersPerDay) {
			t.Errorf("speed %d: %d tenders, planned %d", speed, got, PlannedTenders(w))
		}
		if got := len(kindsOf(events, "tender_empty")); got != len(w.Tenders) {
			t.Errorf("speed %d: %d tenders without bids", speed, got)
		}
		for i, o := range w.Tenders {
			if o.Tick < w.EndTick/2-tpd || o.DueTick > w.EndTick || o.Units <= 0 || o.Deposit <= 0 || o.Item == Compute || o.Item == Wafer {
				t.Errorf("tender %+v", o)
			}
			if i > 0 && o.Tick < w.Tenders[i-1].Tick+2*tpd && o.Item == w.Tenders[i-1].Item {
				t.Errorf("%s twice in a row", o.Item)
			}
		}
	}
}

func TestTheCheapestBidWinsAndDeliversFromStock(t *testing.T) {
	w, o := tenderWorld(t)
	w.Company(1).Add(o.Item, 60)
	w, events := run(w, 1, map[int64][]Action{w.Tick + 1: {bid(1, o, 3_000), bid(2, o, 3_100)}})
	if got := reasons(events); len(got) != 0 {
		t.Fatal(got)
	}
	w, _ = Step(w, []Action{bid(2, o, 2_900), bid(2, o, 3_200)})
	if got := w.Company(2).Capital; got > 99_000*Credit || got < 98_000*Credit {
		t.Errorf("a changed bid left %d", got)
	}
	reputation := w.Company(1).Reputation
	w, events = run(w, 9, nil)
	won := kindsOf(events, "tender_awarded")
	if len(won) != 1 || won[0].CompanyID != 1 || won[0].Payload["price"] != int64(3_000) || len(kindsOf(events, "tender_lost")) != 1 {
		t.Fatalf("awards %+v", won)
	}
	if got := w.Tender(o.ID).Delivered; got != 60 || w.Company(1).Amount(o.Item) != 0 {
		t.Fatalf("%d delivered", got)
	}
	if deposits(w, w.Company(1)) != o.Deposit || deposits(w, w.Company(2)) != 0 {
		t.Error("only the winner's deposit should be held")
	}
	before := w.Company(1).Capital
	w.Company(1).Add(o.Item, 45)
	w, events = Step(w, nil)
	c := w.Company(1)
	if len(kindsOf(events, "tender_delivered")) != 1 || c.TenderBPS != 7_500 || c.Reputation != reputation+TenderReputation ||
		c.Amount(o.Item) != 5 || c.Capital < before+40*3_000+o.Deposit-Credit {
		t.Errorf("company %+v", c)
	}
}

func TestAFailedTenderCostsTheDepositAndReputation(t *testing.T) {
	w, o := tenderWorld(t)
	value := Value(w, w.Company(1))
	w, _ = Step(w, []Action{bid(1, o, 3_000)})
	if got := Value(w, w.Company(1)); got < value-Credit {
		t.Errorf("a held deposit lowers the value from %d to %d", value, got)
	}
	reputation := w.Company(1).Reputation
	w, events := run(w, 20, nil)
	c := w.Company(1)
	if len(kindsOf(events, "tender_failed")) != 1 || c.TenderBPS != 0 || c.Reputation != reputation-TenderFailedReputation ||
		deposits(w, c) != 0 || Value(w, c) > value-o.Deposit+Credit {
		t.Errorf("company %+v", c)
	}
}

func TestBidsAreCheckedAndCanBeWithdrawn(t *testing.T) {
	w, o := tenderWorld(t)
	withdraw := act(1, "withdraw_bid", Params{"tender_id": o.ID})
	w, events := Step(w, []Action{bid(1, o, o.MaxPrice+1), bid(1, &Tender{ID: 999}, 100), withdraw, bid(1, o, 100), withdraw})
	if got := reasons(events); !slices.Equal(got, []string{"invalid_price", "invalid_tender_id", "no_bid"}) {
		t.Errorf("reasons %v", got)
	}
	if got := w.Company(1).Capital; got < 99_999*Credit {
		t.Errorf("withdrawing left %d", got)
	}
	w, _ = run(w, 9, nil)
	_, events = Step(w, []Action{bid(1, o, 100)})
	if got := reasons(events); !slices.Equal(got, []string{"tender_closed"}) {
		t.Errorf("reasons %v", got)
	}
}

func TestAStepLeavesTheBidsOfTheStateBefore(t *testing.T) {
	w, o := tenderWorld(t)
	w, _ = Step(w, []Action{bid(1, o, 100)})
	before := maps.Clone(w.Tenders[0].Bids)
	Step(w, []Action{bid(2, o, 100)})
	if !maps.Equal(before, w.Tenders[0].Bids) {
		t.Error("the step changed the state it was given")
	}
}

func TestWhoOwesAnOrderWinsNoSecondOne(t *testing.T) {
	w, o := tenderWorld(t)
	second := *o
	second.ID, second.Item = w.NewID(), Chip("hbm")
	w.Tenders = append(w.Tenders, second)
	capital := w.Company(1).Capital
	w, _ = Step(w, []Action{bid(1, o, 100), bid(1, &second, 100), bid(2, &second, 200)})
	w, events := run(w, 9, nil)
	if a, b := w.Tenders[0], w.Tenders[1]; a.Winner != 1 || b.Winner != 2 || b.Price != 200 {
		t.Errorf("winners %d and %d at %d", a.Winner, b.Winner, b.Price)
	}
	if lost := kindsOf(events, "tender_lost"); len(lost) != 1 || lost[0].Payload["busy"] != true {
		t.Errorf("lost %+v", lost)
	}
	if got := w.Company(1).Capital; got > capital-o.Deposit+Credit || got < capital-o.Deposit-10*Credit {
		t.Errorf("only one deposit should be held, %d left of %d", got, capital)
	}
}

func TestAnUnawardedTenderReturnsTheDeposits(t *testing.T) {
	w, o := tenderWorld(t)
	w.Tenders = append([]Tender{{ID: w.NewID(), Item: Chip("hbm"), Units: 10, Winner: 1, BidsUntil: w.Tick, DueTick: w.Tick + 30}}, w.Tenders...)
	capital := w.Company(1).Capital
	w, _ = Step(w, []Action{bid(1, &w.Tenders[1], 100)})
	w, events := run(w, 9, nil)
	if got := w.Company(1).Capital; len(kindsOf(events, "tender_empty")) != 1 || got < capital-10*Credit {
		t.Errorf("tender %+v, %d left of %d", o, got, capital)
	}
}

func TestCheapTendersBringPartOfThePoints(t *testing.T) {
	o := Tender{Reference: 4_000}
	for price, want := range map[int64]int64{1_000: 2_500, 4_000: 10_000, 5_000: 10_000} {
		if got := o.PointsBPS(price); got != want {
			t.Errorf("%d at %d, want %d", got, price, want)
		}
	}
}

func TestCanDeliverLeavesOutWhatContractsTake(t *testing.T) {
	w, o := tenderWorld(t)
	o.DueTick = w.Tick + 2*tpd
	w.Company(1).Add(o.Item, 100)
	w.Contracts = []Contract{{ID: 5, Status: ContractActive, FirstTick: tpd,
		Terms: Terms{Seller: 1, Buyer: 2, Item: o.Item, UnitsPerDay: 10, Days: 5}}}
	if got := o.CanDeliver(w, w.Company(1)); got != 80 {
		t.Errorf("%d units, want 80", got)
	}
}
