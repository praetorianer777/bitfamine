package engine

import (
	"encoding/json"
	"testing"
)

func consortiumWorld(t *testing.T) (*World, int64) {
	t.Helper()
	w := newTestWorld(t)
	w, events := Step(w, []Action{act(1, "found_consortium", Params{"name": "Silicon Pact"})})
	if got := reasons(events); len(got) != 0 {
		t.Fatalf("found %v", got)
	}
	id := w.ConsortiumOf(1).ID
	w, _ = Step(w, []Action{act(1, "invite_consortium", Params{"company_id": int64(2)})})
	w, events = Step(w, []Action{act(2, "join_consortium", Params{"consortium_id": id})})
	if got := reasons(events); len(got) != 0 || len(w.ConsortiumOf(2).Members) != 2 {
		t.Fatalf("join %v", got)
	}
	return w, id
}

func TestTheTreasuryBailsOutAMember(t *testing.T) {
	w, _ := consortiumWorld(t)
	w, events := Step(w, []Action{act(1, "deposit_consortium", Params{"amount": int64(2_000 * Credit)})})
	if got := reasons(events); len(got) != 0 || w.ConsortiumOf(1).Treasury != 2_000*Credit {
		t.Fatalf("deposit %v", got)
	}
	if _, events = Step(w, []Action{act(2, "withdraw_consortium", Params{"amount": int64(Credit)})}); len(reasons(events)) != 1 {
		t.Error("a member withdrew what it never paid in")
	}
	w.Company(2).Capital = -500 * Credit
	w, events = run(w, tpd, nil)
	if len(kindsOf(events, "consortium_bailout")) != 1 || w.ConsortiumOf(1).Treasury >= 2_000*Credit {
		t.Errorf("treasury %d after the bailout", w.ConsortiumOf(1).Treasury)
	}
}

func TestMembersCoverEachOthersContracts(t *testing.T) {
	w, _ := consortiumWorld(t)
	item := Chip("commodity")
	w.Company(2).Add(item, 100)
	k := Contract{ID: w.NewID(), Terms: Terms{Seller: 1, Buyer: 2, Item: item, UnitsPerDay: 30, Days: 2, Price: 1_000,
		PenaltyPerUnit: 500, BreachAfter: 2}, Status: ContractActive, FirstTick: w.Tick}
	w.Contracts = append(w.Contracts, k)
	w, events := run(w, tpd, nil)
	if len(kindsOf(events, "consortium_cover")) != 1 || w.Contracts[0].Penalties != 0 || w.Contracts[0].Delivered != 30 {
		t.Errorf("contract %+v", w.Contracts[0])
	}
}

func TestBetrayalTakesTheTreasury(t *testing.T) {
	w, _ := consortiumWorld(t)
	w, _ = Step(w, []Action{act(2, "deposit_consortium", Params{"amount": int64(3_000 * Credit)})})
	cash, rep := w.Company(1).Capital, w.Company(1).Reputation
	w, events := Step(w, []Action{act(1, "betray_consortium", nil)})
	if len(kindsOf(events, "consortium_betrayed")) != 1 || w.Company(1).Capital != cash+3_000*Credit ||
		w.Company(1).Reputation != rep-BetrayalReputation || w.ConsortiumOf(1) != nil {
		t.Fatalf("betrayal: %+v", events)
	}
	if got := UsableEvidence(w, 2, 1, "breach"); len(got) != 1 {
		t.Errorf("evidence %v", got)
	}
	if _, events = Step(w, []Action{act(2, "invite_consortium", Params{"company_id": int64(1)})}); len(reasons(events)) != 1 {
		t.Error("the betrayer was invited again")
	}
}

func TestDepositsWorkAfterTheWorldWasStored(t *testing.T) {
	w, _ := consortiumWorld(t)
	data, err := json.Marshal(w)
	if err != nil {
		t.Fatal(err)
	}
	stored := &World{}
	if err := json.Unmarshal(data, stored); err != nil {
		t.Fatal(err)
	}
	w, events := Step(stored, []Action{act(1, "deposit_consortium", Params{"amount": int64(100 * Credit)})})
	if got := reasons(events); len(got) != 0 || w.ConsortiumOf(1).Deposits[1] != 100*Credit {
		t.Errorf("deposit %v, treasury %d", got, w.ConsortiumOf(1).Treasury)
	}
}

func TestAPanickingActionDoesNotStopTheTick(t *testing.T) {
	actions["explode"] = func(_ *World, c *Company, _ Params) (map[string]any, error) {
		c.Capital = 0
		panic("boom")
	}
	defer delete(actions, "explode")
	w := newTestWorld(t)
	want, _ := Step(w, []Action{act(1, "hire", Params{"count": int64(1)})})
	got, events := Step(w, []Action{act(1, "explode", nil), act(1, "hire", Params{"count": int64(1)})})
	if r := reasons(events); len(r) != 1 || r[0] != "internal_error" {
		t.Fatalf("reasons %v", r)
	}
	if got.Tick != want.Tick || got.Company(1).Capital != want.Company(1).Capital {
		t.Errorf("capital %d, want %d", got.Company(1).Capital, want.Company(1).Capital)
	}
}
