package engine

import (
	"slices"
	"testing"
)

func terms(to int64, side string, over Params) Params {
	p := Params{"to": to, "side": side, "item": hbm, "units_per_day": 10, "days": 3, "start_in_days": 0,
		"price": 3_000, "prepay_bps": 1_000, "penalty_per_unit": 500, "breach_after": 2, "exit_fee": 20_000}
	for k, v := range over {
		p[k] = v
	}
	return p
}

func offerAction(from int64, p Params) Action {
	return Action{CompanyID: from, Kind: "offer_contract", Params: p}
}

// signed returns a world in which company 1 sells company 2 HBM under terms
// with the given changes, signed in the first tick.
func signed(t *testing.T, over Params) (*World, *Contract) {
	t.Helper()
	w, events := Step(newMarketWorld(t), []Action{offerAction(1, terms(2, "sell", over))})
	if r := reasons(events); len(r) > 0 {
		t.Fatalf("offer rejected: %v", r)
	}
	offer := w.Offers[0]
	w, events = Step(w, []Action{act(2, "accept_offer", Params{"offer_id": offer.ID})})
	if r := reasons(events); len(r) > 0 || len(w.Contracts) != 1 {
		t.Fatalf("accept: %v, contracts %v", r, w.Contracts)
	}
	return w, &w.Contracts[0]
}

// upkeep is everything the company paid at midnights: salaries and running costs.
func upkeep(c *Company) int64 {
	return c.Stats.Salaries + c.Stats.Power + c.Stats.Maintenance + c.Stats.Storage
}

func toMidnight(t *testing.T, w *World) (*World, []Event) {
	t.Helper()
	return run(w, int(tpd-w.Tick%tpd), nil)
}

func TestOfferReachesTheOtherCompanyOnly(t *testing.T) {
	w, events := Step(newMarketWorld(t), []Action{offerAction(1, terms(2, "sell", Params{"message": "  Good chips.  "}))})
	if len(w.Offers) != 1 {
		t.Fatalf("offers %v", w.Offers)
	}
	o := w.Offers[0]
	if o.From != 1 || o.To != 2 || o.Terms.Seller != 1 || o.Terms.Buyer != 2 || o.Message != "Good chips." || o.Thread != o.ID {
		t.Fatalf("offer %+v", o)
	}
	if !slices.Contains(kinds(events, 2), "offer_received") || slices.Contains(kinds(events, 3), "offer_received") {
		t.Fatalf("events %v", events)
	}
	for _, e := range events {
		if _, leaked := e.Payload[notifyKey]; leaked {
			t.Fatalf("internal key in %v", e)
		}
	}
}

func TestOfferTermsAreChecked(t *testing.T) {
	cases := []struct {
		over   Params
		reason string
	}{
		{Params{"to": 1}, "invalid_to"},
		{Params{"to": 99}, "invalid_to"},
		{Params{"side": "lend"}, "invalid_side"},
		{Params{"item": "gold"}, "invalid_item"},
		{Params{"units_per_day": 0}, "invalid_units_per_day"},
		{Params{"days": MaxContractDays + 1}, "invalid_days"},
		{Params{"start_in_days": 8}, "invalid_start_in_days"},
		{Params{"price": 0}, "invalid_price"},
		{Params{"prepay_bps": 5_001}, "invalid_prepay_bps"},
		{Params{"penalty_per_unit": 30_001}, "invalid_penalty_per_unit"},
		{Params{"breach_after": 0}, "invalid_breach_after"},
		{Params{"exit_fee": 90_001}, "invalid_exit_fee"},
		{Params{"price": "3000"}, "invalid_price"},
		{Params{"reply_to": 12345}, "invalid_reply_to"},
	}
	for _, c := range cases {
		w, events := Step(newMarketWorld(t), []Action{offerAction(1, terms(2, "sell", c.over))})
		if got := reasons(events); !slices.Equal(got, []string{c.reason}) || len(w.Offers) != 0 {
			t.Errorf("%v: reasons %v, offers %d", c.over, got, len(w.Offers))
		}
	}
}

func TestCountersContinueTheThreadUpToTheLimit(t *testing.T) {
	w, _ := Step(newMarketWorld(t), []Action{offerAction(2, terms(1, "buy", Params{"price": 2_000}))})
	thread := w.Offers[0].Thread
	from, to := int64(1), int64(2)
	for round := int64(2); round <= MaxOfferRounds; round++ {
		side := "sell"
		if from == 2 {
			side = "buy"
		}
		var events []Event
		w, events = Step(w, []Action{offerAction(from, terms(to, side, Params{"price": 2_000 + 100*round, "reply_to": w.Offers[0].ID}))})
		if r := reasons(events); len(r) > 0 || len(w.Offers) != 1 {
			t.Fatalf("round %d: %v, offers %v", round, r, w.Offers)
		}
		if o := w.Offers[0]; o.Thread != thread || o.Round != round || o.From != from {
			t.Fatalf("round %d: %+v", round, o)
		}
		from, to = to, from
	}
	side := "sell"
	if from == 2 {
		side = "buy"
	}
	_, events := Step(w, []Action{offerAction(from, terms(to, side, Params{"reply_to": w.Offers[0].ID}))})
	if got := reasons(events); !slices.Equal(got, []string{"negotiation_over"}) {
		t.Fatalf("after %d rounds: %v", MaxOfferRounds, got)
	}
}

func TestOnlyTheAddresseeAnswersAndOnlyTheSenderWithdraws(t *testing.T) {
	w, _ := Step(newMarketWorld(t), []Action{offerAction(1, terms(2, "sell", nil))})
	id := w.Offers[0].ID
	_, events := Step(w, []Action{
		act(1, "accept_offer", Params{"offer_id": id}), act(3, "reject_offer", Params{"offer_id": id}),
		act(2, "withdraw_offer", Params{"offer_id": id}),
	})
	if got := reasons(events); !slices.Equal(got, []string{"invalid_offer_id", "invalid_offer_id", "invalid_offer_id"}) {
		t.Fatalf("reasons %v", got)
	}
	after, events := Step(w, []Action{act(1, "withdraw_offer", Params{"offer_id": id})})
	if len(after.Offers) != 0 || !slices.Contains(kinds(events, 2), "offer_withdrawn") {
		t.Fatalf("withdraw: offers %v", after.Offers)
	}
	after, events = Step(w, []Action{act(2, "reject_offer", Params{"offer_id": id})})
	if len(after.Offers) != 0 || !slices.Contains(kinds(events, 1), "offer_rejected") {
		t.Fatalf("reject: offers %v", after.Offers)
	}
}

func TestOffersExpireAfterADay(t *testing.T) {
	w, _ := Step(newMarketWorld(t), []Action{offerAction(1, terms(2, "sell", nil))})
	w, events := run(w, tpd, nil)
	if len(w.Offers) != 0 || !slices.Contains(kinds(events, 1), "offer_expired") || !slices.Contains(kinds(events, 2), "offer_expired") {
		t.Fatalf("offers %v", w.Offers)
	}
}

func TestAcceptingSignsAndMovesThePrepayment(t *testing.T) {
	w, k := signed(t, nil)
	prepay := int64(10 * 3 * 3_000 * 1_000 / 10_000)
	if k.Status != ContractActive || k.Prepaid != prepay || k.FirstTick != tpd || len(w.Offers) != 0 {
		t.Fatalf("contract %+v", k)
	}
	if w.Company(2).Capital != bareCapital-prepay || w.Company(1).Capital != bareCapital+prepay {
		t.Fatalf("capital %d %d", w.Company(1).Capital, w.Company(2).Capital)
	}
}

func TestAcceptNeedsSlotsAndThePrepayment(t *testing.T) {
	w, _ := Step(newMarketWorld(t), []Action{offerAction(1, terms(2, "sell", Params{"prepay_bps": 5_000, "price": 1_000_000}))})
	w.Company(2).Capital = 0
	_, events := Step(w, []Action{act(2, "accept_offer", Params{"offer_id": w.Offers[0].ID})})
	if got := reasons(events); !slices.Equal(got, []string{"not_enough_capital"}) {
		t.Fatalf("reasons %v", got)
	}

	w = newMarketWorld(t)
	w, _ = Step(w, []Action{offerAction(1, terms(2, "sell", nil))})
	early := w.Offers[0].ID
	for range ContractSlots {
		w, _ = Step(w, []Action{offerAction(1, terms(3, "sell", nil))})
		w, _ = Step(w, []Action{act(3, "accept_offer", Params{"offer_id": w.Offers[1].ID})})
	}
	if got := w.OfferBlocked(w.Offer(early)); got != "partner_has_no_contract_slot" {
		t.Errorf("blocked %q", got)
	}
	_, events = Step(w, []Action{act(2, "accept_offer", Params{"offer_id": early})})
	if got := reasons(events); !slices.Equal(got, []string{"partner_has_no_contract_slot"}) {
		t.Fatalf("reasons %v", got)
	}
	_, events = Step(w, []Action{offerAction(1, terms(2, "sell", nil))})
	if got := reasons(events); !slices.Equal(got, []string{"no_contract_slot"}) {
		t.Fatalf("offering without a slot: %v", got)
	}
}

func TestDeliveriesPayAndFulfillTheContract(t *testing.T) {
	w, k := signed(t, nil)
	sellerStart, buyerStart := w.Company(1).Capital, w.Company(2).Capital
	rep := w.Company(1).Reputation
	for day := int64(1); day <= 3; day++ {
		var events []Event
		w, events = toMidnight(t, w)
		if !slices.Contains(kinds(events, 1), "contract_delivery") {
			t.Fatalf("day %d: no delivery", day)
		}
	}
	k = w.Contract(k.ID)
	if k.Status != ContractFulfilled || k.Delivered != 30 || k.Penalties != 0 || k.Prepaid != 0 {
		t.Fatalf("contract %+v", k)
	}
	if w.Company(2).Amount(hbm) != 30 || w.Company(1).Amount(hbm) != 1_000-30 {
		t.Fatalf("stock %d %d", w.Company(1).Amount(hbm), w.Company(2).Amount(hbm))
	}
	paid := int64(30*3_000) - 9_000
	if w.Company(1).Capital != sellerStart+paid-upkeep(w.Company(1)) || w.Company(2).Capital != buyerStart-paid-upkeep(w.Company(2)) {
		t.Fatalf("capital %d %d", w.Company(1).Capital, w.Company(2).Capital)
	}
	if w.Company(1).Reputation != rep || w.Company(1).Stats.ContractsFulfilled != 1 {
		t.Fatalf("reputation %d", w.Company(1).Reputation)
	}
}

func TestShortfallsCostPenaltiesAndBreakTheContract(t *testing.T) {
	w, k := signed(t, Params{"days": 5})
	w.Company(1).Inventory[hbm] = 4
	sellerCapital, rep := w.Company(1).Capital, w.Company(1).Reputation
	w, _ = toMidnight(t, w)
	k = w.Contract(k.ID)
	if k.Status != ContractActive || k.Delivered != 4 || k.Shortfalls != 1 || k.Penalties != 6*500 {
		t.Fatalf("after one short day %+v", k)
	}
	w, events := toMidnight(t, w)
	k = w.Contract(k.ID)
	if k.Status != ContractBroken || k.Prepaid != 0 || !slices.Contains(kinds(events, 2), "contract_broken") {
		t.Fatalf("after two short days %+v", k)
	}
	prepay := int64(10 * 5 * 3_000 / 10)
	earned := int64(4*3_000 - 4*3_000/10)
	fines := int64(6*500 + 10*500)
	want := sellerCapital + earned - fines - 20_000 - (prepay - 4*3_000/10) - upkeep(w.Company(1))
	if got := w.Company(1).Capital; got != want {
		t.Fatalf("seller capital %d, want %d", got, want)
	}
	if w.Company(1).Reputation != rep-ReputationBreach || w.Company(1).Stats.ContractsBroken != 1 {
		t.Fatalf("reputation %d", w.Company(1).Reputation)
	}
	w, events = toMidnight(t, w)
	if slices.Contains(kinds(events, 1), "contract_delivery") {
		t.Fatal("a broken contract still delivers")
	}
}

func TestFullStorageOfTheBuyerCostsTheSellerNothing(t *testing.T) {
	w, k := signed(t, nil)
	w.Company(2).Inventory[Wafer] = w.Company(2).Capacity("warehouse") - 5
	w, _ = toMidnight(t, w)
	k = w.Contract(k.ID)
	if k.Delivered != 5 || k.Penalties != 0 || k.Shortfalls != 0 {
		t.Fatalf("contract %+v", k)
	}
}

func TestStartInDaysDelaysTheFirstDelivery(t *testing.T) {
	w, k := signed(t, Params{"start_in_days": 2})
	for range 2 {
		var events []Event
		w, events = toMidnight(t, w)
		if slices.Contains(kinds(events, 1), "contract_delivery") {
			t.Fatal("delivered too early")
		}
	}
	w, events := toMidnight(t, w)
	if !slices.Contains(kinds(events, 1), "contract_delivery") || w.Contract(k.ID).Delivered != 10 {
		t.Fatal("no delivery on the third midnight")
	}
}

func TestCancellingCostsTheExitFee(t *testing.T) {
	w, k := signed(t, nil)
	buyer, seller := w.Company(2).Capital, w.Company(1).Capital
	rep := w.Company(2).Reputation
	w, events := Step(w, []Action{
		act(3, "cancel_contract", Params{"contract_id": k.ID}),
		act(2, "cancel_contract", Params{"contract_id": k.ID}),
	})
	if got := reasons(events); !slices.Equal(got, []string{"invalid_contract_id"}) {
		t.Fatalf("reasons %v", got)
	}
	k = w.Contract(k.ID)
	prepay := int64(9_000)
	if k.Status != ContractCancelled || w.Company(2).Capital != buyer-20_000+prepay || w.Company(1).Capital != seller+20_000-prepay {
		t.Fatalf("contract %+v, capital %d %d", k, w.Company(1).Capital, w.Company(2).Capital)
	}
	if w.Company(2).Reputation != rep-ReputationCancel || !slices.Contains(kinds(events, 1), "contract_cancelled") {
		t.Fatal("cancel not reported or not penalized")
	}
}

func TestContractsSurviveCloning(t *testing.T) {
	w, k := signed(t, nil)
	clone := w.Clone()
	clone.Contracts[0].Delivered = 99
	if w.Contract(k.ID).Delivered != 0 {
		t.Fatal("clone shares contracts")
	}
}

func TestReputationNeedsARealContractAndNotTheSamePartnerDaily(t *testing.T) {
	fulfil := func(w *World, units int64) *World {
		p := terms(2, "sell", Params{"units_per_day": units, "days": 1, "breach_after": 1, "exit_fee": 0})
		w, _ = Step(w, []Action{offerAction(1, p)})
		w, _ = Step(w, []Action{act(2, "accept_offer", Params{"offer_id": w.Offers[0].ID})})
		w, _ = toMidnight(t, w)
		return w
	}
	w := newMarketWorld(t)
	start := w.Company(1).Reputation
	w = fulfil(w, 1)
	if got := w.Company(1).Reputation; got != start {
		t.Errorf("a one-unit contract moved reputation to %d", got)
	}
	w = newMarketWorld(t)
	for range 3 {
		w = fulfil(w, 100)
	}
	if got := w.Company(1).Reputation; got != start+ReputationFulfilled {
		t.Errorf("reputation %d after three contracts with one partner, want %d", got, start+ReputationFulfilled)
	}
}

func TestProducersLeaveWhatAContractNeeds(t *testing.T) {
	w := newMarketWorld(t)
	c := w.Company(1)
	c.Inventory = map[string]int64{Wafer: 100}
	c.Engineers = 5
	c.Buildings = append(c.Buildings, Building{ID: w.NewID(), Kind: "grid", Level: 1},
		Building{ID: w.NewID(), Kind: "warehouse", Level: 1},
		Building{ID: w.NewID(), Kind: "test_lab", Level: 3, Setting: "server"})
	w, _ = Step(w, []Action{offerAction(1, terms(2, "sell", Params{"item": Wafer, "units_per_day": 60}))})
	w, _ = Step(w, []Action{act(2, "accept_offer", Params{"offer_id": w.Offers[0].ID})})
	if got := w.Reserved(w.Company(1), Wafer); got != 60 {
		t.Fatalf("reserved %d", got)
	}
	w, events := run(w, tpd-3, nil)
	if got := w.Company(1).Amount(Wafer); got != 60 {
		t.Errorf("%d wafers left before midnight, want 60 (%v)", got, reasons(events))
	}
}

func TestAnOfferTheBuyerCannotPrepayIsBlocked(t *testing.T) {
	w := newTestWorld(t)
	o := Offer{From: 1, To: 2, Terms: Terms{Buyer: 1, Seller: 2, Item: Wafer, UnitsPerDay: 10, Days: 1, Price: 100, PrepayBPS: 5_000}}
	w.Company(1).Capital = 500
	if got := w.OfferBlocked(&o); got != "" {
		t.Errorf("blocked although the buyer can pay: %s", got)
	}
	w.Company(1).Capital = 499
	if got := w.OfferBlocked(&o); got != "partner_cannot_prepay" {
		t.Errorf("blocked %q", got)
	}
}

func TestAnOfferWithoutPrepaymentIsNeverBlockedForMoney(t *testing.T) {
	w := newTestWorld(t)
	o := Offer{From: 1, To: 2, Terms: Terms{Buyer: 1, Seller: 2, Item: Wafer, UnitsPerDay: 10, Days: 1, Price: 100}}
	w.Company(1).Capital = -1
	if got := w.OfferBlocked(&o); got != "" {
		t.Errorf("blocked %q", got)
	}
}

func TestTheReputationThresholdIsCapped(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Capital = 5_000_000 * Credit
	if got := ReputationThreshold(w, w.Company(1)); got != MaxReputationValue {
		t.Errorf("threshold %d, want %d", got, MaxReputationValue)
	}
}

func TestModulesGoIntoAHallThatIsBeingUpgraded(t *testing.T) {
	w := newTestWorld(t)
	c := w.Company(1)
	c.Buildings = append(c.Buildings, Building{ID: 900, Kind: "data_hall", Level: 2, Constructing: true})
	c.Add("module:hbm_stack", 5)
	p := Params{"building_id": int64(900), "item": "module:hbm_stack", "amount": int64(5)}
	if _, err := install(w, c, p); err != nil {
		t.Errorf("refused during an upgrade: %v", err)
	}
	if room := c.Building(900).Slots(); room != Buildings["data_hall"].Capacity {
		t.Errorf("%d slots while level 2 is being built", room)
	}
	c.Building(900).Level = 1
	c.Add("module:hbm_stack", 5)
	c.Building(900).Installed = nil
	if _, err := install(w, c, p); err != nil || c.Building(900).InstalledModules() != 0 || c.Building(900).ToInstall["module:hbm_stack"] != 5 {
		t.Errorf("%v, a hall not built yet: %+v", err, c.Building(900))
	}
}
