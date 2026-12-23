package engine

import "testing"

func TestAComputeCampaignCoversTheNextSale(t *testing.T) {
	for _, late := range []int64{0, 40} {
		w := newTestWorld(t)
		w.Speed = 5
		w, _ = run(w, int(tpd+late), nil)
		w.Company(1).Capital = 1_000_000 * Credit
		w.Company(1).Compute = Demand(w, Compute) * 3
		if _, err := campaign(w, w.Company(1), Params{"item": Compute}); err != nil {
			t.Fatal(err)
		}
		for day := range 2 {
			w, _ = run(w, int(tpd-w.Tick%tpd)-1, nil)
			w.Company(1).Compute = Demand(w, Compute) * 3
			next, _ := Step(w, nil)
			sold := next.Company(1).Stats.Sold[Compute] - w.Company(1).Stats.Sold[Compute]
			if covered := sold > Demand(w, Compute)*110/100; covered != (day == 0) {
				t.Errorf("bought %d ticks after midnight: sale %d of %d, demand %d", late, day+1, sold, Demand(w, Compute))
			}
			w = next
		}
	}
}

func TestTheOutlookFollowsTheLatestSales(t *testing.T) {
	w := newTestWorld(t)
	w.Speed = 5
	hbm := Module("hbm_stack")
	s := w.Market.Segments[hbm]
	s.Players, s.Recent = demandMilli(w, hbm), 0
	w.Market.Segments[hbm] = s
	o := PriceOutlook(w, hbm)
	if o.Low > o.Bid || o.Bid > o.High {
		t.Fatalf("range %+v", o)
	}
	later, _ := run(w, int(OutlookHours(w)*tpd/24), nil)
	if got := WorldBid(later, hbm); got < o.Bid*95/100 || got > o.Bid*105/100 {
		t.Errorf("bid %d, outlook %+v", got, o)
	}
	s.Recent = s.Players
	w.Market.Segments[hbm] = s
	if held := PriceOutlook(w, hbm); held.Bid >= o.Bid {
		t.Errorf("goods still being sold: %d, sold out: %d", held.Bid, o.Bid)
	}
}

func TestGrowingDoesNotDevalueARunningContract(t *testing.T) {
	w := newTestWorld(t)
	k := Contract{Terms: Terms{Seller: 1, Buyer: 2, Item: Wafer, UnitsPerDay: 100, Days: 1, Price: 25 * Credit},
		SellerThreshold: ReputationThreshold(w, w.Company(1)), BuyerThreshold: ReputationThreshold(w, w.Company(2))}
	w.Company(1).Capital = 10_000_000 * Credit
	if !earnsReputation(w, &k, w.Company(1)) {
		t.Error("the contract stopped counting because the seller grew")
	}
	k.SellerThreshold = 0
	if earnsReputation(w, &k, w.Company(1)) {
		t.Error("a contract from before is measured by today's threshold")
	}
}

func TestAContractTakesGoodsBackFromSellOrders(t *testing.T) {
	w := newTestWorld(t)
	seller := w.Company(1)
	seller.Inventory = map[string]int64{Wafer: 10}
	w.Company(2).Capital = 100_000 * Credit
	w.Market.Orders = []Order{
		{ID: 901, CompanyID: 1, Side: "sell", Item: Wafer, Price: 30_00, Amount: 50},
		{ID: 902, CompanyID: 1, Side: "sell", Item: Wafer, Price: 90_00, Amount: 20},
		{ID: 903, CompanyID: 2, Side: "sell", Item: Wafer, Price: 90_00, Amount: 20},
	}
	w.Contracts = []Contract{{ID: 900, Status: ContractActive, FirstTick: w.Tick,
		Terms: Terms{Seller: 1, Buyer: 2, Item: Wafer, UnitsPerDay: 60, Days: 1, Price: 20_00, PenaltyPerUnit: 5_00, BreachAfter: 1}}}
	var events []Event
	deliverContracts(w, &events)
	if k := w.Contracts[0]; k.Delivered != 60 || k.Penalties != 0 {
		t.Errorf("delivered %d, penalties %d", k.Delivered, k.Penalties)
	}
	if o := w.Market.Orders; len(o) != 2 || o[0].Amount != 20 || o[1].CompanyID != 2 {
		t.Errorf("orders left %+v", o)
	}
}

func TestASettingWaitsForItsLevel(t *testing.T) {
	w := readyCompany(newTestWorld(t), 2, "test_lab")
	c := w.Company(2)
	c.Capital = 1_000_000 * Credit
	lab := c.Buildings[len(c.Buildings)-1].ID
	set := func(w *World) (*World, error) {
		next, _, err := Apply(w, act(2, "configure", Params{"building_id": lab, "grade": "hbm"}), w.Time)
		return next, err
	}
	if _, err := set(w); err == nil {
		t.Fatal("hbm on level 1 with nothing under way")
	}
	w, _ = Step(w, []Action{act(2, "upgrade", Params{"building_id": lab})})
	w, err := set(w)
	if err != nil {
		t.Fatal(err)
	}
	if b := w.Company(2).Building(lab); b.Setting == "hbm" || b.NextSetting != "hbm" {
		t.Fatalf("setting %q, next %q", b.Setting, b.NextSetting)
	}
	cancelled, _ := Step(w, []Action{act(2, "cancel_construction", Params{"building_id": lab})})
	if b := cancelled.Company(2).Building(lab); b.Level != 1 || b.Setting == "hbm" || b.NextSetting != "" {
		t.Errorf("after cancelling: level %d, %q, next %q", b.Level, b.Setting, b.NextSetting)
	}
	w, _ = AdvanceTo(w, w.Company(2).Building(lab).ReadyAt)
	if b := w.Company(2).Building(lab); b.Setting != "hbm" || b.NextSetting != "" || w.Time < b.DownUntil {
		t.Errorf("after the upgrade: %q, next %q, down until %d", b.Setting, b.NextSetting, b.DownUntil)
	}
}
