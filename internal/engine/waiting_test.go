package engine

import (
	"slices"
	"testing"
)

func TestABuyOrderWaitsForMoney(t *testing.T) {
	w := newMarketWorld(t)
	c := w.Company(2)
	c.Capital = 10_000
	w, events := Step(w, []Action{order(2, "buy", 1_000, 25, hbm)})
	if got := reasons(events); len(got) != 0 {
		t.Fatalf("refused: %v", got)
	}
	o := w.Market.Orders[0]
	if o.Amount != 10 || o.Waiting != 15 || o.WaitingFor != "not_enough_capital" || w.Company(2).Capital != 0 {
		t.Fatalf("order %+v, capital %d", o, w.Company(2).Capital)
	}
	next := w.Clone()
	next.Tick++
	costs := accruedCosts(next, next.Company(2))
	w.Company(2).Capital = costs + 5_500
	w, _ = Step(w, nil)
	if o = w.Market.Orders[0]; o.Amount != 15 || o.Waiting != 10 || w.Company(2).Capital != costs+500 {
		t.Fatalf("order %+v, capital %d, costs %d", o, w.Company(2).Capital, costs)
	}
	w.Company(2).Capital = costs + 1_000_000
	w, _ = Step(w, nil)
	if o = w.Market.Orders[0]; o.Amount != 25 || o.Waiting != 0 || o.WaitingFor != "" {
		t.Fatalf("order %+v", o)
	}
	before := w.Company(2).Capital
	w, _ = Step(w, []Action{act(2, "cancel_order", Params{"order_id": o.ID})})
	if len(w.Market.Orders) != 0 || w.Company(2).Capital != before+25_000 {
		t.Errorf("orders %v, capital %d, want %d", w.Market.Orders, w.Company(2).Capital, before+25_000)
	}
}

func TestABuyOrderWithNothingToTakeUpStaysOpen(t *testing.T) {
	w := newMarketWorld(t)
	w.Company(2).Capital = 0
	w, _ = Step(w, []Action{order(2, "buy", 1_000, 25, hbm)})
	if len(w.Market.Orders) != 1 || w.Market.Orders[0].Amount != 0 || w.Market.Orders[0].Waiting != 25 {
		t.Fatalf("orders %+v", w.Market.Orders)
	}
	var expired bool
	for range OrderLifetimeDays*w.TicksPerDay + 1 {
		w.Company(2).Capital = 0
		var events []Event
		w, events = Step(w, nil)
		expired = expired || slices.Contains(kinds(events, 2), "order_expired")
	}
	if !expired || len(w.Market.Orders) != 0 {
		t.Errorf("expired %v, orders %+v", expired, w.Market.Orders)
	}
}

func TestABuyOrderWaitsForRoom(t *testing.T) {
	w := newTestWorld(t)
	c := w.Company(1)
	c.Capital = 100_000_000 * Credit
	room := c.FreeStorage()
	w, _ = Step(w, []Action{order(1, "buy", 1, room+500, hbm)})
	o := w.Market.Orders[0]
	if o.Amount != room || o.Waiting != 500 || o.WaitingFor != "no_storage" {
		t.Fatalf("order %+v, room %d", o, room)
	}
	w, _ = Step(w, []Action{order(1, "buy", 1, 100, Wafer)})
	if o = w.Market.Orders[1]; o.Amount != 0 || o.Waiting != 100 {
		t.Errorf("second order %+v", o)
	}
}

func TestAStageWaitsForMoneyAndIsDroppedWhenTooLate(t *testing.T) {
	w := newTestWorld(t)
	w.EndTick = 10 * tpd
	w.Company(1).Capital = 0
	w, _ = apply(t, w, 0, act(1, "megaproject", nil))
	if m := w.Company(1).Megaproject; !m.Wanted || m.ReadyAt != 0 {
		t.Fatalf("megaproject %+v", m)
	}
	rich := w.Clone()
	costs := DailyCosts(rich, rich.Company(1)).Total
	rich.Company(1).Capital = MegaprojectCost(1) + costs
	rich, _ = Step(rich, nil)
	if m := rich.Company(1).Megaproject; m.Wanted || m.ReadyAt == 0 || rich.Company(1).Capital != costs {
		t.Errorf("with money: %+v, capital %d", m, rich.Company(1).Capital)
	}
	dropped, _, err := Apply(w, act(1, "cancel_megaproject", nil), 0)
	if err != nil || dropped.Company(1).Megaproject.Wanted {
		t.Errorf("cancel: %v", err)
	}
	w.EndTick = 1
	w.Company(1).Capital = MegaprojectCost(1)
	w, events := Step(w, nil)
	if m := w.Company(1).Megaproject; m.Wanted || m.ReadyAt != 0 || !slices.Contains(kinds(events, 1), "megaproject_dropped") {
		t.Errorf("too late: %+v", m)
	}
	if _, events = Step(w, []Action{act(1, "megaproject", nil)}); !slices.Equal(reasons(events), []string{"megaproject_too_late"}) {
		t.Errorf("reasons %v", reasons(events))
	}
}

func TestNobodyBuysSharesOnTheLastDay(t *testing.T) {
	w := newTestWorld(t)
	w.EndTick = 3 * tpd
	w.Tick, w.Time = 2*tpd-2, (2*tpd-2)*w.TickSeconds()
	w.Company(1).Capital, w.Company(2).Capital = 1_000_000*Credit, 1_000_000*Credit
	buy := act(1, "buy_shares", Params{"target_id": int64(2), "shares": int64(5)})
	w, events := Step(w, []Action{buy})
	if got := reasons(events); len(got) != 0 || FreeShares(w, w.Company(2), 1) != 0 {
		t.Fatalf("reasons %v, free %d", got, FreeShares(w, w.Company(2), 1))
	}
	w, events = Step(w, []Action{buy, act(2, "buy_back", Params{"shares": int64(5)})})
	if got := reasons(events); !slices.Equal(got, []string{"shares_closed"}) {
		t.Fatalf("reasons %v", got)
	}
	if held := w.Company(2).Shares[1]; held != 0 {
		t.Errorf("%d shares still held", held)
	}
}

func TestASellOrderWaitsForGoods(t *testing.T) {
	w := newMarketWorld(t)
	w.Company(2).Add(hbm, 10)
	w, _ = Step(w, []Action{order(2, "sell", 99_999, 30, hbm)})
	if o := w.Market.Orders[0]; o.Amount != 10 || o.Waiting != 20 || o.WaitingFor != "not_enough_goods" || w.Company(2).Amount(hbm) != 0 {
		t.Fatalf("order %+v", o)
	}
	w.Company(2).Add(hbm, 5)
	w, _ = Step(w, nil)
	if o := w.Market.Orders[0]; o.Amount != 15 || o.Waiting != 15 {
		t.Fatalf("order %+v", o)
	}
	w, _ = Step(w, []Action{act(2, "cancel_order", Params{"order_id": w.Market.Orders[0].ID})})
	if len(w.Market.Orders) != 0 || w.Company(2).Amount(hbm) != 15 {
		t.Errorf("orders %v, stock %d", w.Market.Orders, w.Company(2).Amount(hbm))
	}
}

func TestHiringWaitsForTheOffice(t *testing.T) {
	w := newTestWorld(t)
	c := w.Company(1)
	c.Capital = 100_000 * Credit
	room := c.Capacity("office") - c.Engineers
	if _, _, err := Apply(w, act(1, "hire", Params{"count": room + 1}), 0); err == nil || err.Error() != "no_office_space" {
		t.Fatalf("without an office planned: %v", err)
	}
	w, _ = apply(t, w, 0, act(1, "build", Params{"kind": "office"}))
	w, _ = apply(t, w, 0, act(1, "hire", Params{"count": room + 3}))
	if c = w.Company(1); c.Engineers != StartEngineers+room || c.WantedEngineers != 3 {
		t.Fatalf("%d engineers, %d wanted", c.Engineers, c.WantedEngineers)
	}
	dropped, _ := apply(t, w, 0, act(1, "cancel_hiring", nil))
	if dropped.Company(1).WantedEngineers != 0 {
		t.Error("the hiring still waits")
	}
	fired, _ := apply(t, w, 0, act(1, "fire", Params{"count": int64(1)}))
	if fired.Company(1).WantedEngineers != 0 {
		t.Error("the fired are hired again at once")
	}
	w, events := AdvanceTo(w, DaySeconds)
	if c = w.Company(1); c.Engineers != StartEngineers+room+3 || c.WantedEngineers != 0 || !slices.Contains(kinds(events, 1), "engineers_hired") {
		t.Errorf("%d engineers, %d wanted", c.Engineers, c.WantedEngineers)
	}
}

func TestSharesOpenAfterTheFirstDays(t *testing.T) {
	w := newTestWorld(t)
	w.EndTick = SharesOpenPart * tpd
	w.Company(1).Capital = 1_000_000 * Credit
	buy := act(1, "buy_shares", Params{"target_id": int64(2), "shares": int64(1)})
	if _, events := Step(w, []Action{buy}); !slices.Equal(reasons(events), []string{"shares_not_open"}) {
		t.Errorf("reasons %v", reasons(events))
	}
	w, _ = run(w, int(tpd), nil)
	if _, events := Step(w, []Action{buy}); len(reasons(events)) != 0 {
		t.Errorf("a day later: %v", reasons(events))
	}
}

// A line built before its lab runs before it every tick, so whatever the lab
// makes must survive the waiting sell orders at the end of the tick.
func TestAWaitingSellOrderLeavesTheLineItsChips(t *testing.T) {
	w := readyCompany(newTestWorld(t), 1, "assembly_line", "test_lab", "grid", "office")
	c := w.Company(1)
	c.Capital, c.Engineers = 100_000*Credit, 10
	c.Add(Wafer, 5_000)
	w, _ = Step(w, []Action{order(1, "sell", 1, 100_000, Chip("commodity"))})
	w, _ = run(w, int(tpd), nil)
	c = w.Company(1)
	line := firstOfKind(t, c, "assembly_line")
	made, want := c.Stats.Produced[Module("dimm")], c.Stats.Produced[Chip("commodity")]/12
	if made < want {
		t.Errorf("the line made %d modules (%s), its chips were enough for more than %d", made, line.IdleReason, want)
	}
}

func TestModulesWaitForStockAndSlots(t *testing.T) {
	w, hall := hallWorld(t)
	rdimm := Module("rdimm")
	w.Company(1).Add(rdimm, 10)
	w, _ = Step(w, []Action{act(1, "install", Params{"building_id": hall, "item": rdimm, "amount": 500})})
	b := w.Company(1).Building(hall)
	if b.Installed[rdimm] != 10 || b.ToInstall[rdimm] != b.Slots()-10 {
		t.Fatalf("installed %v, waiting %v", b.Installed, b.ToInstall)
	}
	w.Company(1).Add(rdimm, 100)
	w, events := Step(w, []Action{order(1, "sell", 99_999, 1, Module("dimm"))})
	b = w.Company(1).Building(hall)
	if b.Installed[rdimm] != b.Slots() || len(b.ToInstall) != 0 || !slices.Contains(kinds(events, 1), "modules_installed") {
		t.Errorf("installed %v, waiting %v", b.Installed, b.ToInstall)
	}
}

func TestAQueuedBuildingCanBeUpgraded(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Capital = 1_000_000 * Credit
	for range 3 {
		w, _ = apply(t, w, 0, act(1, "build", Params{"kind": "warehouse"}))
	}
	queued := w.Company(1).Queue[0].ID
	w, _ = apply(t, w, 0, act(1, "upgrade", Params{"queue_id": queued}))
	w, _ = apply(t, w, 0, act(1, "upgrade", Params{"queue_id": queued}))
	dropped, _ := apply(t, w, 0, act(1, "cancel_queued", Params{"queue_id": queued}))
	if len(dropped.Company(1).Queue) != 0 {
		t.Errorf("upgrades of a dropped building stay: %+v", dropped.Company(1).Queue)
	}
	w, _ = AdvanceTo(w, 5*DaySeconds)
	c := w.Company(1)
	if last := c.Buildings[len(c.Buildings)-1]; len(c.Queue) != 0 || last.Level != 3 || last.Constructing {
		t.Errorf("queue %+v, building %+v", c.Queue, last)
	}
}
