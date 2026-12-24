package engine

import (
	"slices"
	"testing"
)

var hbm = Chip("hbm")

func newMarketWorld(t *testing.T) *World {
	t.Helper()
	w := NewWorld("seed", tpd)
	for _, c := range []struct{ name, archetype string }{
		{"Seller", "fab_startup"}, {"Buyer", "data_center"}, {"Broker", "broker"},
	} {
		company, err := FoundCompany(w, c.name, c.archetype, false)
		if err != nil {
			t.Fatal(err)
		}
		bare(company)
	}
	w.Company(1).Add(hbm, 1_000)
	w.Company(3).Add(hbm, 1_000)
	return w
}

func order(companyID int64, side string, price, amount int64, item string) Action {
	return act(companyID, "place_order", Params{"item": item, "side": side, "price": price, "amount": amount})
}

func totalMoney(w *World) int64 {
	var sum int64
	for _, c := range w.Companies {
		sum += c.Capital
	}
	for _, o := range w.Market.Orders {
		if o.Side == "buy" {
			sum += o.Price * o.Amount
		}
	}
	return sum
}

func totalGoods(w *World, item string) int64 {
	var sum int64
	for _, c := range w.Companies {
		sum += c.Amount(item)
	}
	for _, o := range w.Market.Orders {
		if o.Side == "sell" && o.Item == item {
			sum += o.Amount
		}
	}
	return sum
}

func TestWorldQuotesBracketTestPrices(t *testing.T) {
	w := newMarketWorld(t)
	if !(WorldBid(w, hbm) < 2_450 && WorldAsk(w, hbm) > 2_600) {
		t.Fatalf("bid %d ask %d", WorldBid(w, hbm), WorldAsk(w, hbm))
	}
}

func TestPlayersTradeAtRestingPrice(t *testing.T) {
	w, _ := Step(newMarketWorld(t), []Action{order(1, "sell", 2_450, 100, hbm)})
	w, events := Step(w, []Action{order(2, "buy", 2_550, 60, hbm)})
	seller, buyer := w.Company(1), w.Company(2)
	if buyer.Amount(hbm) != 60 || buyer.Capital != bareCapital-60*2_450 {
		t.Fatalf("buyer %d hbm, %d capital", buyer.Amount(hbm), buyer.Capital)
	}
	fee := TradeFee(60*2_450, "fab_startup")
	if seller.Capital != bareCapital+60*2_450-fee {
		t.Fatalf("seller capital %d", seller.Capital)
	}
	if len(w.Market.Orders) != 1 || w.Market.Orders[0].Amount != 40 {
		t.Fatalf("orders %+v", w.Market.Orders)
	}
	if !slices.Contains(kinds(events, anyCompany), "trade") {
		t.Fatal("no public trade event")
	}
}

func TestPlayerTradesDoNotMoveReferencePrice(t *testing.T) {
	w := newMarketWorld(t)
	quiet, _ := Step(w, nil)
	w, _ = Step(w, []Action{order(1, "sell", 2_500, 10, hbm), order(2, "buy", 2_500, 10, hbm)})
	if w.Company(2).Amount(hbm) != 10 {
		t.Fatal("no trade")
	}
	if w.Market.Prices[hbm] != quiet.Market.Prices[hbm] || w.Market.Segments[hbm] != quiet.Market.Segments[hbm] || w.Market.LastTrade[hbm] != 2_500 {
		t.Fatalf("price %d last %d", w.Market.Prices[hbm], w.Market.LastTrade[hbm])
	}
}

func TestBuyEscrowAndCancelRefund(t *testing.T) {
	w, _ := Step(newMarketWorld(t), []Action{order(2, "buy", 100, 50, Wafer)})
	if w.Company(2).Capital != bareCapital-100*50 {
		t.Fatalf("capital %d", w.Company(2).Capital)
	}
	id := w.Market.Orders[0].ID
	w, events := Step(w, []Action{act(2, "cancel_order", Params{"order_id": id})})
	if w.Company(2).Capital != bareCapital || len(w.Market.Orders) != 0 {
		t.Fatalf("capital %d orders %d", w.Company(2).Capital, len(w.Market.Orders))
	}
	if !slices.Contains(kinds(events, anyCompany), "cancel_order_done") {
		t.Fatal("no cancel event")
	}
}

func TestCannotCancelForeignOrder(t *testing.T) {
	w, _ := Step(newMarketWorld(t), []Action{order(1, "sell", 99_999, 5, hbm)})
	_, events := Step(w, []Action{act(2, "cancel_order", Params{"order_id": w.Market.Orders[0].ID})})
	if got := reasons(events); !slices.Equal(got, []string{"invalid_order_id"}) {
		t.Fatalf("reasons %v", got)
	}
}

func TestSellEscrowAndExpiry(t *testing.T) {
	w, _ := Step(newMarketWorld(t), []Action{order(1, "sell", 99_999, 5, hbm)})
	if w.Company(1).Amount(hbm) != 995 {
		t.Fatalf("hbm %d", w.Company(1).Amount(hbm))
	}
	var events []Event
	for range OrderLifetimeDays * tpd {
		w, events = Step(w, nil)
	}
	if !slices.Contains(kinds(events, anyCompany), "order_expired") {
		t.Fatal("order did not expire on time")
	}
	if w.Company(1).Amount(hbm) != 1_000 || len(w.Market.Orders) != 0 {
		t.Fatalf("hbm %d orders %d", w.Company(1).Amount(hbm), len(w.Market.Orders))
	}
}

func TestOrderValidation(t *testing.T) {
	cases := []struct {
		action Action
		reason string
	}{
		{order(2, "buy", 0, 1, hbm), "invalid_price"},
		{order(2, "buy", 100, 1, "gold"), "invalid_item"},
		{order(2, "hold", 100, 1, hbm), "invalid_side"},
	}
	for _, c := range cases {
		w, events := Step(newMarketWorld(t), []Action{c.action})
		if got := reasons(events); !slices.Equal(got, []string{c.reason}) {
			t.Errorf("%v: reasons %v, want %s", c.action.Params, got, c.reason)
		}
		if w.Company(2).Capital != bareCapital {
			t.Errorf("%v: capital changed", c.action.Params)
		}
	}
}

func TestSelfTradeIsRefused(t *testing.T) {
	_, events := Step(newMarketWorld(t), []Action{
		order(1, "sell", 99_999, 5, hbm), order(1, "buy", 99_999, 1, hbm),
	})
	if got := reasons(events); !slices.Equal(got, []string{"self_trade"}) {
		t.Fatalf("reasons %v", got)
	}
}

func TestWorldBuysAtItsBidAndPriceFalls(t *testing.T) {
	w := newMarketWorld(t)
	reference := w.Market.Prices[hbm]
	quiet, _ := Step(w, nil)
	w, events := Step(w, []Action{order(1, "sell", 1, 1_000, hbm)})
	sold := 1_000 - w.Market.Orders[0].Amount
	if sold != Demand(w, hbm)/tpd {
		t.Fatalf("world bought %d, demand %d a day", sold, Demand(w, hbm))
	}
	for _, e := range events {
		if e.Kind == "order_filled" {
			if e.Payload["price"] != reference*(10_000-WorldSpreadBPS)/10_000 || e.Payload["counterparty"] != nil {
				t.Fatalf("fill %v", e.Payload)
			}
			break
		}
	}
	quiet, _ = run(quiet, tpd/4, nil)
	w, _ = run(w, tpd/4, nil)
	if w.Market.Segments[hbm].Players <= 0 || w.Market.Prices[hbm] >= quiet.Market.Prices[hbm] {
		t.Fatalf("selling did not lower the price: %d vs %d", w.Market.Prices[hbm], quiet.Market.Prices[hbm])
	}
}

func TestWorldSellsAtItsAskAndPriceRises(t *testing.T) {
	w := newMarketWorld(t)
	reference := w.Market.Prices[hbm]
	ask := WorldAsk(w, hbm)
	quiet, _ := Step(w, nil)
	w, _ = Step(w, []Action{order(2, "buy", 10*reference, 5, hbm)})
	if w.Company(2).Amount(hbm) != 5 || w.Company(2).Capital != bareCapital-5*ask {
		t.Fatalf("hbm %d capital %d", w.Company(2).Amount(hbm), w.Company(2).Capital)
	}
	if FairPrice(w, hbm) <= FairPrice(quiet, hbm) {
		t.Fatal("buying did not raise the fair price")
	}
}

func TestWorldLiquidityRefillsButIsCapped(t *testing.T) {
	w, _ := run(newMarketWorld(t), tpd, nil)
	near := func(got, want int64) bool { return got <= want && got*100 >= want*97 }
	if got := WorldAvailable(w, hbm, "buy"); !near(got, Demand(w, hbm)/WorldBucketCapDaysDivisor) {
		t.Fatalf("available %d, demand %d", got, Demand(w, hbm))
	}
	if got := WorldAvailable(w, hbm, "sell"); !near(got, OutsideSupply(w, hbm)/WorldBucketCapDaysDivisor) {
		t.Fatalf("available %d, outside supply %d", got, OutsideSupply(w, hbm))
	}
	w, _ = run(w, tpd, nil)
	if got := WorldAvailable(w, hbm, "buy"); got > Demand(w, hbm)/WorldBucketCapDaysDivisor {
		t.Fatalf("bucket grew past its cap: %d", got)
	}
}

func TestDemandScalesWithCompaniesAndFollowsItsCycle(t *testing.T) {
	w := newMarketWorld(t)
	base := WorldDailyVolume[hbm] * 3 / ReferenceCompanies
	low, high := base*(100-CycleAmplitudePercent)/100, base*(100+CycleAmplitudePercent)/100
	seen := map[bool]bool{}
	for range CycleMaxDays * tpd {
		w.Tick++
		d := Demand(w, hbm)
		if d < low-1 || d > high+1 {
			t.Fatalf("tick %d: demand %d outside [%d, %d]", w.Tick, d, low, high)
		}
		seen[d > base] = true
	}
	if !seen[true] || !seen[false] {
		t.Fatal("demand never went through its cycle")
	}
	other := NewWorld("other seed", tpd)
	if CyclePermille(other, hbm) == CyclePermille(NewWorld("seed", tpd), hbm) {
		t.Error("the cycle does not depend on the seed")
	}
}

func TestDemandGrowsByTrend(t *testing.T) {
	w := newMarketWorld(t)
	start := w.Market.Segments[hbm].Demand
	w, _ = run(w, tpd, nil)
	if got := w.Market.Segments[hbm].Demand; got != start*(10_000+DemandTrendBPSPerDay[hbm])/10_000 {
		t.Fatalf("demand %d from %d", got, start)
	}
}

func TestRatioPow(t *testing.T) {
	cases := []struct{ num, den, p, q, want int64 }{
		{1, 1, 2, 3, 10_000}, {2, 1, 1, 1, 20_000}, {1, 2, 2, 1, 2_500}, {2, 1, 2, 3, 15_874}, {1, 1000, 1, 1, 625},
	}
	for _, c := range cases {
		if got := ratioPow(c.num, c.den, c.p, c.q); got != c.want {
			t.Errorf("(%d/%d)^(%d/%d) = %d, want %d", c.num, c.den, c.p, c.q, got, c.want)
		}
	}
}

func TestPricesFallUnderADumpAndRecoverAfterIt(t *testing.T) {
	w := newMarketWorld(t)
	base := BasePrices[hbm]
	w.Company(1).Add(hbm, 100_000)
	for range 7 {
		w, _ = run(w, tpd, map[int64][]Action{w.Tick + 1: {order(1, "sell", MinPrice, Demand(w, hbm)*2, hbm)}})
	}
	dumped := w.Market.Prices[hbm]
	if dumped >= base*75/100 {
		t.Fatalf("price %d after seven days of dumping, base %d", dumped, base)
	}
	if w.Market.Segments[hbm].Outside >= WorldDailyVolume[hbm]*1000*OutsideSupplyStartPercent/100 {
		t.Error("outside suppliers did not cut back")
	}
	w.Market.Orders = nil
	w, _ = run(w, 7*tpd, nil)
	if w.Market.Prices[hbm] < base {
		t.Fatalf("price %d seven days after the dump, base %d", w.Market.Prices[hbm], base)
	}
}

func TestFairPriceStaysWithinBounds(t *testing.T) {
	w := newMarketWorld(t)
	s := w.Market.Segments[hbm]
	s.Players = 1 << 40
	w.Market.Segments[hbm] = s
	if got := FairPrice(w, hbm); got != BasePrices[hbm]*FairPriceMinPercent/100 {
		t.Errorf("flooded fair price %d", got)
	}
	s.Players, s.Outside = 0, 0
	w.Market.Segments[hbm] = s
	if got := FairPrice(w, hbm); got != BasePrices[hbm]*FairPriceMaxPercent/100 {
		t.Errorf("starved fair price %d", got)
	}
}

func TestBrokerPaysLowerFee(t *testing.T) {
	w, _ := Step(newMarketWorld(t), []Action{order(1, "sell", 2_450, 10, hbm), order(3, "sell", 2_450, 10, hbm)})
	_, events := Step(w, []Action{order(2, "buy", 2_450, 20, hbm)})
	fees := map[int64]int64{}
	for _, e := range events {
		if fee, ok := e.Payload["fee"].(int64); ok && e.Kind == "order_filled" {
			fees[e.CompanyID] = fee
		}
	}
	if !(fees[3] < fees[1]) {
		t.Fatalf("fees %v", fees)
	}
}

func TestMoneyAndGoodsAreConservedBetweenPlayers(t *testing.T) {
	w := newMarketWorld(t)
	money, goods := totalMoney(w), totalGoods(w, hbm)
	actionsAt := map[int64][]Action{
		1: {order(1, "sell", 2_500, 200, hbm), order(3, "sell", 2_450, 100, hbm)},
		2: {order(2, "buy", 2_600, 150, hbm)},
		3: {order(2, "buy", 2_550, 50, hbm)},
	}
	for tick := int64(1); tick <= 5; tick++ {
		var events []Event
		w, events = Step(w, actionsAt[tick])
		for _, e := range events {
			if e.Kind != "order_filled" {
				continue
			}
			if e.Payload["counterparty"] == nil {
				t.Fatalf("tick %d: unexpected world fill %v", tick, e.Payload)
			}
			if fee, ok := e.Payload["fee"].(int64); ok {
				money -= fee
			}
		}
		if totalMoney(w) != money || totalGoods(w, hbm) != goods {
			t.Fatalf("tick %d: money %d/%d goods %d/%d", tick, totalMoney(w), money, totalGoods(w, hbm), goods)
		}
	}
	if w.Company(2).Amount(hbm) != 200 {
		t.Fatalf("buyer got %d", w.Company(2).Amount(hbm))
	}
}

func TestStatsCountSalesAndFees(t *testing.T) {
	w := newMarketWorld(t)
	w, _ = Step(w, []Action{order(1, "sell", 1, 10, hbm)})
	before := mustJSON(t, w)
	next, _ := Step(w, []Action{order(1, "sell", 1, 5, hbm), order(2, "buy", MaxOrderPrice/1_000, 3, hbm)})
	if mustJSON(t, w) != before {
		t.Fatal("Step changed the stats of its input")
	}
	seller, buyer := next.Company(1).Stats, next.Company(2).Stats
	if seller.Sold[hbm] != 15 || seller.Trades < 2 || buyer.Trades != 1 || buyer.Sold != nil {
		t.Fatalf("seller %+v buyer %+v", seller, buyer)
	}
	if seller.Fees == 0 || seller.Revenue != next.Company(1).Capital-bareCapital {
		t.Fatalf("revenue %d fees %d capital %d", seller.Revenue, seller.Fees, next.Company(1).Capital)
	}
}

func TestPricesKeepADailyHistory(t *testing.T) {
	w := newMarketWorld(t)
	w, _ = run(w, tpd*(PriceHistoryDays+2), nil)
	history := w.Market.History[Wafer]
	if len(history) != PriceHistoryDays || history[len(history)-1] != w.Market.Prices[Wafer] {
		t.Fatalf("history %v, price %d", history, w.Market.Prices[Wafer])
	}
	if len(w.Market.History[Compute]) != PriceHistoryDays {
		t.Error("compute has no history")
	}
}

func TestNobodyPaysARivalMoreThanTheWorldAsks(t *testing.T) {
	w := newMarketWorld(t)
	w, _ = Step(w, []Action{act(1, "place_order", Params{"item": hbm, "side": "sell", "price": WorldAsk(w, hbm) + 500, "amount": 10})})
	ask := WorldAsk(w, hbm)
	before := w.Company(2).Capital
	w, _ = Step(w, []Action{act(2, "place_order", Params{"item": hbm, "side": "buy", "price": ask + 900, "amount": 5})})
	if got := before - w.Company(2).Capital; got > 5*(ask+20) || w.Company(2).Amount(hbm) != 5 {
		t.Errorf("paid %d for 5, world ask %d", got, ask)
	}
}

func TestBrokersShareWhatRivalsSellToTheWorld(t *testing.T) {
	w := newMarketWorld(t)
	w, _ = Step(w, []Action{order(1, "sell", 100, 10, hbm)})
	pot := w.Market.BrokerPot
	if want := 10 * WorldBid(newMarketWorld(t), hbm) * BrokerShareBPS / 10_000; pot < want*9/10 || pot > want*11/10 {
		t.Fatalf("pot %d, want about %d", pot, want)
	}
	w, _ = Step(w, []Action{order(1, "sell", 2_500, 10, hbm), order(2, "buy", 2_500, 10, hbm)})
	if w.Market.BrokerPot != pot {
		t.Errorf("a trade between players moved the pot to %d", w.Market.BrokerPot)
	}
	w, events := run(w, tpd-2, nil)
	paid := kindsOf(events, "broker_share")
	if len(paid) != 1 || w.Company(paid[0].CompanyID).Archetype != "broker" || paid[0].Payload["amount"] != pot || w.Market.BrokerPot != 0 {
		t.Errorf("paid %+v, pot left %d", paid, w.Market.BrokerPot)
	}
}

func TestARivalCannotFishForLooseLimits(t *testing.T) {
	w := newMarketWorld(t)
	bid := WorldBid(w, hbm)
	w, _ = Step(w, []Action{order(2, "buy", bid*8/10, 10, hbm)})
	before := w.Company(1).Capital
	w, _ = Step(w, []Action{order(1, "sell", bid/2, 10, hbm)})
	if got := w.Company(1).Capital - before; got < 10*bid*9/10 || w.Company(2).Amount(hbm) != 0 {
		t.Errorf("the seller got %d for 10 at a world bid of %d", got, bid)
	}
}

func TestMarketRunsAtTheRoundSpeed(t *testing.T) {
	slow, fast := NewWorld("seed", tpd), NewWorld("seed", tpd)
	fast.Speed = 5
	slow, _ = run(slow, 10*tpd, nil)
	fast, _ = run(fast, 2*tpd, nil)
	for _, item := range SegmentItems {
		if s, f := slow.Market.Segments[item].Demand, fast.Market.Segments[item].Demand; s != f {
			t.Errorf("%s: demand %d after ten days, %d after two at speed 5", item, s, f)
		}
		if s, f := CyclePermille(slow, item), CyclePermille(fast, item); max(s-f, f-s) > 10 {
			t.Errorf("%s: cycle at %d after ten days, %d after two at speed 5", item, s, f)
		}
	}
}

func TestDailyComputeSalesLowerThePriceAtEverySpeed(t *testing.T) {
	for _, speed := range Speeds {
		w := NewWorld("seed", tpd)
		w.Speed = speed
		quiet := NewWorld("seed", tpd)
		quiet.Speed = speed
		for range 6 {
			for tick := range tpd {
				if tick == 0 {
					s := w.Market.Segments[Compute]
					s.Flow = Demand(w, Compute) / 2
					w.Market.Segments[Compute] = s
				}
				settleSegments(w)
				settleSegments(quiet)
			}
		}
		sold, unsold := w.Market.Prices[Compute], quiet.Market.Prices[Compute]
		if sold*100 > unsold*80 {
			t.Errorf("speed %d: price %d with half the demand sold every midnight, %d without", speed, sold, unsold)
		}
	}
}

func TestDemandStopsGrowing(t *testing.T) {
	w := NewWorld("seed", tpd)
	w.Speed = 10
	ensureSegments(w)
	for range 100 {
		dailyMarket(w)
	}
	for _, item := range SegmentItems {
		if d := w.Market.Segments[item].Demand; d > WorldDailyVolume[item]*1000*MaxDemandMultiple {
			t.Errorf("%s: demand grew to %d", item, d)
		}
	}
}

func TestTheWorldSharesItsDemandEvenly(t *testing.T) {
	w := newMarketWorld(t)
	w.Company(2).Add(hbm, 5)
	bid := WorldBid(w, hbm)
	w, _ = Step(w, []Action{
		order(1, "sell", 1, 1_000, hbm),
		order(2, "sell", bid*9/10, 5, hbm),
		order(3, "sell", bid*9/10, 1_000, hbm),
	})
	cheap, small, dear := w.Company(1).Stats.Sold[hbm], w.Company(2).Stats.Sold[hbm], w.Company(3).Stats.Sold[hbm]
	if small == 0 || dear == 0 || max(cheap-dear, dear-cheap) > 1 {
		t.Fatalf("sold %d at a limit of one cent, %d and %d near the bid", cheap, small, dear)
	}
	w, _ = run(w, tpd/2, nil)
	if got := w.Company(2).Stats.Sold[hbm]; got != 5 {
		t.Errorf("the small seller sold %d of 5", got)
	}
	cheap, dear = w.Company(1).Stats.Sold[hbm], w.Company(3).Stats.Sold[hbm]
	if max(cheap-dear, dear-cheap)*50 > cheap {
		t.Errorf("after half a day %d against %d", cheap, dear)
	}
}

func TestNobodySellsToARivalBelowTheWorldBid(t *testing.T) {
	w := newMarketWorld(t)
	w.Market.Segments = nil
	ensureSegments(w)
	bid := WorldBid(w, hbm)
	w, _ = Step(w, []Action{
		order(1, "sell", 1, 1_000, hbm),
		order(2, "buy", bid*7/10, 50, hbm),
	})
	if got := w.Company(2).Amount(hbm); got != 0 {
		t.Fatalf("a rival bought %d at 70 %% of the world's bid", got)
	}
	before := w.Company(2).Capital
	bid = WorldBid(w, hbm)
	w, _ = Step(w, []Action{order(2, "buy", bid+50, 100, hbm)})
	if got := w.Company(2).Amount(hbm); got != 100 {
		t.Fatalf("bought %d of 100 above the world's bid", got)
	}
	if paid := before - w.Company(2).Capital; paid < 100*(bid-20) || paid > 100*(bid+50) {
		t.Errorf("paid %d for 100 at a world bid of %d", paid, bid)
	}
}

func TestAStandingOrderRestsWhileTheCompanyBuys(t *testing.T) {
	w := newMarketWorld(t)
	stock := w.Company(1).Amount(hbm)
	w, events := Step(w, []Action{act(1, "place_order", Params{"item": hbm, "side": "sell", "price": int64(1), "standing": int64(1)}),
		order(1, "buy", 99_999, 5, hbm)})
	if got := reasons(events); len(got) != 0 {
		t.Fatalf("refused %v", got)
	}
	if got := w.Market.Orders; len(got) != 1 || !got[0].Standing || got[0].Amount != stock+5 {
		t.Errorf("orders %+v, want all %d units for sale again after the purchase", got, stock+5)
	}
}

func TestAStandingOrderKeepsModulesThatWaitForAHall(t *testing.T) {
	w := newMarketWorld(t)
	c := w.Company(1)
	stack := Module("hbm_stack")
	c.Add(stack, 30)
	c.Buildings = append(c.Buildings, Building{ID: 99, Kind: "data_hall", Level: 1, Constructing: true, ReadyAt: 1 << 40,
		ToInstall: map[string]int64{stack: 24}})
	w, _ = Step(w, []Action{act(1, "place_order", Params{"item": stack, "side": "sell", "price": int64(1), "standing": int64(1)})})
	if got := w.Company(1).Amount(stack); got != 24 {
		t.Errorf("%d stacks kept, want 24", got)
	}
}

func TestALooseLimitPaysNoMoreThanTheWorldAsksOfEveryone(t *testing.T) {
	w := newMarketWorld(t)
	w.Company(2).Capital = 100_000 * Credit
	ask := WorldAsk(w, hbm)
	w.Market.WorldBuckets = map[string]int64{}
	bid := Order{ID: 1, CompanyID: 2, Item: hbm, Side: "buy", Price: 2 * ask, Amount: 5, PlacedTick: 1, ExpiresAt: 1 << 40}
	sell := Order{ID: 2, CompanyID: 1, Item: hbm, Side: "sell", Price: 1, Amount: 5, PlacedTick: 2, ExpiresAt: 1 << 40}
	w.Market.Orders = []Order{bid, sell}
	before := w.Company(2).Capital
	var events []Event
	matchPlayers(w, hbm, &events)
	if got := w.Company(2).Capital - before; got != 5*ask || w.Company(2).Amount(hbm) != 5 {
		t.Errorf("%d refunded of %d, want %d", got, 10*ask, 5*ask)
	}
}
