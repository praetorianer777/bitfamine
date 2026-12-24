package engine

import "testing"

func TestAComputeCampaignCoversADayOfSales(t *testing.T) {
	for _, late := range []int64{0, 40} {
		w := newTestWorld(t)
		w.Speed = 5
		w, _ = run(w, int(tpd+late), nil)
		w.Company(1).Capital = 1_000_000 * Credit
		if _, err := campaign(w, w.Company(1), Params{"item": Compute}); err != nil {
			t.Fatal(err)
		}
		covered := 0
		for range tpd * 2 {
			demand := Demand(w, Compute)
			w.Company(1).Compute = demand * 3
			next, _ := Step(w, nil)
			if sold := next.Company(1).Stats.Sold[Compute] - w.Company(1).Stats.Sold[Compute]; sold*ComputeSalesPerDay > demand*110/100 {
				covered++
			}
			w = next
		}
		if covered < ComputeSalesPerDay || covered > ComputeSalesPerDay+1 {
			t.Errorf("bought %d ticks after midnight: covers %d sales", late, covered)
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
	k := Contract{Delivered: 100, Terms: Terms{Seller: 1, Buyer: 2, Item: Wafer, UnitsPerDay: 100, Days: 1, Price: 25 * Credit},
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

func TestAnOrderWithoutMoneyWaitsForIt(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Capital = 0
	w, events := apply(t, w, 0, act(1, "build", Params{"kind": "warehouse"}))
	if p := events[0].Payload; p["queued"] != true || p["waiting"] != "not_enough_capital" {
		t.Fatalf("build %v", p)
	}
	w, events = apply(t, w, 0, act(1, "research", Params{"track": "brand"}))
	if events[0].Payload["waiting"] != true || w.Company(1).WantedResearch != "brand" {
		t.Fatalf("research %v", events[0].Payload)
	}
	w.Company(1).Capital = LevelCost("warehouse", 1, "fab_startup") + ResearchCost(1) + DailyCosts(w, w.Company(1)).Total
	w, _ = run(w, 1, nil)
	c := w.Company(1)
	if c.Constructions() != 1 || c.Project == nil || c.Project.Track != "brand" || c.WantedResearch != "" || c.Capital != DailyCosts(w, c).Total {
		t.Errorf("%d constructions, project %+v, waiting %q, capital %d", c.Constructions(), c.Project, c.WantedResearch, c.Capital)
	}
}

func TestWaitingResearchCanBeDropped(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Capital = 0
	w, _ = apply(t, w, 0, act(1, "research", Params{"track": "brand"}))
	w, _ = apply(t, w, 0, act(1, "cancel_research", nil))
	w.Company(1).Capital = 100_000 * Credit
	w, _ = run(w, 1, nil)
	if w.Company(1).Project != nil {
		t.Error("dropped research started")
	}
	if got := refusal(t, w, w.Time, act(1, "cancel_research", nil)); got != "no_research_waiting" {
		t.Errorf("refusal %q", got)
	}
}

func TestABuyerWithoutRoomEarnsNoReputation(t *testing.T) {
	for _, full := range []bool{false, true} {
		w := newTestWorld(t)
		seller, buyer := w.Company(1), w.Company(2)
		seller.Add(Wafer, 1_000)
		buyer.Capital = 1_000_000 * Credit
		if full {
			buyer.Add(Chip("commodity"), buyer.FreeStorage()-10)
		}
		w.Contracts = []Contract{{ID: 900, Status: ContractActive, FirstTick: tpd,
			Terms: Terms{Seller: 1, Buyer: 2, Item: Wafer, UnitsPerDay: 1_000, Days: 1, Price: 25 * Credit, BreachAfter: 1}}}
		w, _ = run(w, tpd, nil)
		k := w.Contracts[0]
		if k.Status != ContractFulfilled || k.SellerEarned == full || k.BuyerEarned == full {
			t.Errorf("full %v: %+v", full, k)
		}
	}
}

func TestCampaignsCostWhatTheOutlookPromises(t *testing.T) {
	w := newTestWorld(t)
	stack := Module("hbm_stack")
	w.Market.Prices[stack] = BasePrices[stack] / 2
	want := CampaignPerDay(w, stack) * CampaignLength(w) * PriceOutlook(w, stack).Bid * CampaignCostPercent / 100
	if PriceOutlook(w, stack).Bid <= WorldBid(w, stack) || CampaignCost(w, stack) != want {
		t.Errorf("cost %d, want %d", CampaignCost(w, stack), want)
	}
}

func TestGoodsHeldBackLowerTheOutlook(t *testing.T) {
	w := newTestWorld(t)
	before := PriceOutlook(w, hbm)
	w.Company(1).Add(hbm, 5*Demand(w, hbm))
	after := PriceOutlook(w, hbm)
	if after.Bid >= before.Bid || after.Low > after.Bid || after.High < after.Bid {
		t.Errorf("before %+v, after %+v", before, after)
	}
}

func TestPartnersBuyOnTopWithoutPressingThePrice(t *testing.T) {
	sold := func(stage int64) (units, price int64) {
		w := newMarketWorld(t)
		c := w.Company(1)
		c.Add(hbm, 100_000)
		c.Megaproject.Stage = stage
		w, _ = run(w, tpd, map[int64][]Action{1: {order(1, "sell", MinPrice, 100_000, hbm)}})
		return w.Company(1).Stats.Sold[hbm], w.Market.Prices[hbm]
	}
	plain, before := sold(0)
	more, after := sold(3)
	w := newMarketWorld(t)
	w.Company(1).Megaproject.Stage = 3
	want := PartnersPerDay(w, w.Company(1), hbm, w.Company(1).Megaproject.Stage)
	if got := more - plain; want == 0 || got < want*95/100 || got > want*105/100 {
		t.Errorf("partners bought %d, want about %d", got, want)
	}
	if before != after {
		t.Errorf("price %d with partners, %d without", after, before)
	}
}

func TestPartnersTakeUnsoldCompute(t *testing.T) {
	sold := func(stage int64) int64 {
		w := newTestWorld(t)
		demand := Demand(w, Compute)
		w.Company(1).Compute, w.Company(2).Compute = demand, demand
		w.Company(1).Megaproject.Stage = stage
		var events []Event
		settleCompute(w, &events)
		return w.Company(1).Stats.Sold[Compute]
	}
	if plain, more := sold(0), sold(5); more <= plain {
		t.Errorf("sold %d without and %d with partners", plain, more)
	}
}

func TestBuyBackCountsWhatTheScoreGains(t *testing.T) {
	w := newTestWorld(t)
	c := w.Company(1)
	c.Capital = 1_000_000 * Credit
	c.Shares = map[int64]int64{2: 40}
	cost := BuyBackCost(w, c, 5)
	mine := func() int64 { return ShareValue(w, c) * c.OwnShares() / TotalShares }
	before, counts := mine(), BuyBackCounts(w, c, 5, cost)
	c.Capital -= cost
	c.Shares[2] = 35
	if got := mine() - before + cost; max(got-counts, counts-got) > Credit {
		t.Errorf("the shares count %d, shown %d", got, counts)
	}
	if counts >= cost || counts < cost*90/100 {
		t.Errorf("cost %d, counts %d", cost, counts)
	}
}

func TestAWaitingSellOrderDoesNotBlockBuying(t *testing.T) {
	w := newTestWorld(t)
	c := w.Company(1)
	c.Capital = 100_000 * Credit
	c.Inventory[Wafer] = 0
	bid := WorldBid(w, Wafer)
	if _, err := placeOrder(w, c, Params{"item": Wafer, "side": "sell", "price": bid, "amount": int64(50)}); err != nil {
		t.Fatal(err)
	}
	if _, err := placeOrder(w, c, Params{"item": Wafer, "side": "buy", "price": bid, "amount": int64(50)}); err != nil {
		t.Fatalf("buying was refused: %v", err)
	}
	c.Inventory[Wafer] = 20
	resumeOrders(w)
	if o := w.Market.Orders[len(w.Market.Orders)-2]; o.Amount != 0 {
		t.Errorf("%d units are offered to the company's own order", o.Amount)
	}
}

func TestTheBuildQueueLeavesTheRunningCosts(t *testing.T) {
	w := newTestWorld(t)
	c := w.Company(1)
	w.Tick = tpd - 1
	cost := LevelCost("warehouse", 1, c.Archetype)
	c.Capital = cost + DailyCosts(w, c).Total - 1
	c.Queue = []QueuedConstruction{{ID: w.NewID(), Kind: "warehouse"}}
	var events []Event
	startWaiting(w, c, &events)
	if len(c.Queue) != 1 {
		t.Fatal("the queue spent the running costs")
	}
	c.Capital++
	startWaiting(w, c, &events)
	if len(c.Queue) != 0 || c.Capital != DailyCosts(w, c).Total {
		t.Errorf("%d queued, %d left", len(c.Queue), c.Capital)
	}
}

func TestABuyBackSharesTheGainWithTheHolder(t *testing.T) {
	w := newTestWorld(t)
	c, holder := w.Company(1), w.Company(2)
	c.Capital = 1_000_000 * Credit
	c.Shares = map[int64]int64{2: 10}
	free := BuyBackCost(w, c, 4)
	holder.StakeCost = map[int64]int64{1: 1_000 * Credit}
	if got := BuyBackCost(w, c, 4); got <= 600*Credit || got > free*6/10 {
		t.Errorf("4 shares bought for 100 cr each cost %d, without a limit %d", got, free)
	}
	c.Capital *= 2
	if got := BuyBackCost(w, c, 4); got <= free*6/10 {
		t.Errorf("the price %d does not follow the value", got)
	}
	w.Company(2).StakeCost[1] = 10 * free / 4 * 8 / 10
	c.Capital /= 2
	if got := BuyBackCost(w, c, 4); got != free {
		t.Errorf("without much gain the price is %d, want %d", got, free)
	}
}

func TestAPledgeGoesIntoTheStageAsSalesBringItIn(t *testing.T) {
	w := newTestWorld(t)
	c := w.Company(1)
	w.EndTick = w.Tick + 10
	c.Capital = 100 * Credit
	if _, err := megaproject(w, c, Params{"amount": 300 * Credit}); err != nil {
		t.Fatal(err)
	}
	if m := c.Megaproject; m.Paid != 100*Credit || m.Pledged != 200*Credit || c.Capital != 0 {
		t.Fatalf("paid %d, pledged %d", m.Paid, m.Pledged)
	}
	c.Capital = 5_000 * Credit
	var events []Event
	startWaiting(w, c, &events)
	if m := c.Megaproject; m.Paid != 300*Credit || m.Pledged != 0 {
		t.Errorf("paid %d, pledged %d", m.Paid, m.Pledged)
	}
}

func TestTheOutlookAllowsForRenewedCampaigns(t *testing.T) {
	w := newTestWorld(t)
	w.Speed = 5
	s := w.Market.Segments[Compute]
	s.Players = demandMilli(w, Compute)
	w.Market.Segments[Compute] = s
	w.Market.Campaigns = []Campaign{{CompanyID: 1, Item: Compute, EndTick: w.Tick + 2}}
	lasting := PriceOutlook(w, Compute)
	w.Market.Campaigns[0].EndTick = w.Tick + 1000
	if ends, goesOn := lasting.High, PriceOutlook(w, Compute); ends != goesOn.High || lasting.Bid >= goesOn.Bid {
		t.Errorf("high %d and %d, likely %d and %d", ends, goesOn.High, lasting.Bid, goesOn.Bid)
	}
}

func TestAStandingOrderSellsWhatIsLeftAtTheBid(t *testing.T) {
	w := newTestWorld(t)
	c := w.Company(1)
	c.Buildings, c.Inventory[Wafer] = nil, 50
	w.Contracts = []Contract{{ID: 1, Status: ContractActive, FirstTick: 1,
		Terms: Terms{Seller: 1, Buyer: 2, Item: Wafer, UnitsPerDay: 20, Days: 30, Price: Credit}}}
	w, events := Step(w, []Action{act(1, "place_order", Params{"item": Wafer, "side": "sell", "price": int64(1), "standing": int64(1)})})
	if got := reasons(events); len(got) != 0 {
		t.Fatalf("refused: %v", got)
	}
	w.Market.Prices[Wafer] /= 2
	w, _ = run(w, 20, nil)
	if c := w.Company(1); c.Amount(Wafer) != 20 || c.Stats.Sold[Wafer] != 30 || len(w.Market.Orders) != 1 {
		t.Errorf("%d in stock, %d sold, orders %+v", c.Amount(Wafer), c.Stats.Sold[Wafer], w.Market.Orders)
	}
	w.Company(1).Add(Wafer, 10)
	w, _ = run(w, 20, nil)
	if sold := w.Company(1).Stats.Sold[Wafer]; sold != 40 {
		t.Errorf("%d sold after new goods came in", sold)
	}
}

func TestATrueRumorOfExpandingDoesNoHarm(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Capital = 100_000 * Credit
	w.Company(2).Buildings[0].Constructing = true
	w, _ = Step(w, []Action{act(1, "plant_rumor", Params{"kind": "expanding", "target_id": int64(2)})})
	if got := w.Company(2).Reputation; got != StartReputation {
		t.Errorf("reputation %d", got)
	}
}
