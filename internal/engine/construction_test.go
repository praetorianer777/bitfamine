package engine

import (
	"errors"
	"slices"
	"testing"
)

func apply(t *testing.T, w *World, at int64, a Action) (*World, []Event) {
	t.Helper()
	next, events, err := Apply(w, a, at)
	if err != nil {
		t.Fatalf("%s at %d: %v", a.Kind, at, err)
	}
	return next, events
}

func refusal(t *testing.T, w *World, at int64, a Action) string {
	t.Helper()
	_, _, err := Apply(w, a, at)
	var rejection *Rejection
	if !errors.As(err, &rejection) {
		t.Fatalf("%s at %d: %v", a.Kind, at, err)
	}
	return rejection.Reason
}

func TestBuildTimesGrowPerLevelAndShrinkWithSpeed(t *testing.T) {
	cases := []struct {
		kind         string
		level, speed int64
		want         int64
	}{
		{"office", 1, 1, 600},
		{"warehouse", 1, 1, 600},
		{"grid", 1, 1, 900},
		{"test_lab", 1, 1, 1800},
		{"fab", 1, 1, 3600},
		{"fab", 2, 1, 6480},
		{"fab", 5, 1, 37791},
		{"fab", 1, 10, 360},
		{"fab", 5, 2, 18895},
	}
	for _, c := range cases {
		if got := LevelBuildSeconds(c.kind, c.level, c.speed); got != c.want {
			t.Errorf("%s level %d speed %d: %d s, want %d", c.kind, c.level, c.speed, got, c.want)
		}
	}
}

func TestApplyTakesEffectAtOnceAndKeepsTheInput(t *testing.T) {
	w := newTestWorld(t)
	before := mustJSON(t, w)
	next, events := apply(t, w, 300, act(2, "hire", Params{"count": 2}))
	if mustJSON(t, w) != before {
		t.Fatal("Apply changed its input")
	}
	if next.Company(2).Engineers != StartEngineers+2 || next.Time != 300 || next.Tick != 0 {
		t.Fatalf("engineers %d time %d tick %d", next.Company(2).Engineers, next.Time, next.Tick)
	}
	if len(events) != 1 || events[0].Kind != "hire_done" || events[0].Tick != 1 {
		t.Fatalf("events %+v", events)
	}
	if got := refusal(t, next, 400, act(2, "hire", Params{"count": 999})); got != "invalid_count" {
		t.Fatalf("refusal %q", got)
	}
	for _, at := range []int64{299, 901} {
		if _, _, err := Apply(next, act(2, "hire", Params{"count": 1}), at); err == nil {
			t.Errorf("applied at %d, outside the running tick", at)
		}
	}
}

func TestQueueStartsWhenASlotFreesAndPaysThen(t *testing.T) {
	w := newTestWorld(t)
	w, _ = apply(t, w, 0, act(1, "build", Params{"kind": "warehouse"}))
	w, _ = apply(t, w, 60, act(1, "build", Params{"kind": "office"}))
	w, events := apply(t, w, 120, act(1, "build", Params{"kind": "fab"}))
	if events[0].Payload["queued"] != true {
		t.Fatalf("fab not queued: %v", events)
	}
	paid := bareCapital - LevelCost("warehouse", 1, "fab_startup") - LevelCost("office", 1, "fab_startup")
	if c := w.Company(1); c.Capital != paid || len(c.Queue) != 1 {
		t.Fatalf("capital %d queue %v", c.Capital, c.Queue)
	}

	w, events = AdvanceTo(w, 600)
	if got := kinds(events, 1); !slices.Equal(got, []string{"building_completed", "construction_started"}) {
		t.Fatalf("events %v", got)
	}
	c := w.Company(1)
	fab := firstOfKind(t, c, "fab")
	if fab.StartedAt != 600 || fab.ReadyAt != 600+3600 || len(c.Queue) != 0 {
		t.Fatalf("fab %+v queue %v", fab, c.Queue)
	}
	if c.Capital != paid-LevelCost("fab", 1, "fab_startup") {
		t.Fatalf("capital %d", c.Capital)
	}
}

func TestQueueWaitsForCapitalAndSaysWhy(t *testing.T) {
	w := newTestWorld(t)
	w, _ = apply(t, w, 0, act(1, "build", Params{"kind": "warehouse"}))
	w, _ = apply(t, w, 0, act(1, "build", Params{"kind": "warehouse"}))
	w, _ = apply(t, w, 0, act(1, "build", Params{"kind": "fab"}))
	w, _ = apply(t, w, 0, act(1, "build", Params{"kind": "office"}))
	w.Company(1).Capital = 1_000 * Credit

	w, events := AdvanceTo(w, 600)
	c := w.Company(1)
	if len(c.Queue) != 2 || c.Queue[0].Waiting != "not_enough_capital" || c.Constructions() != 0 {
		t.Fatalf("queue %+v", c.Queue)
	}
	if got := kinds(events, 1); slices.Contains(got, "construction_started") ||
		!slices.Contains(got, "construction_waiting") {
		t.Fatalf("the office jumped the queue or nobody was told: %v", got)
	}

	w.Company(1).Capital = 100_000 * Credit
	w, events = Step(w, nil)
	if got := kinds(events, 1); !slices.Equal(got, []string{"construction_started", "construction_started"}) {
		t.Fatalf("events %v", got)
	}
	if fab := firstOfKind(t, w.Company(1), "fab"); fab.StartedAt != 900 {
		t.Fatalf("fab started at %d, want the tick", fab.StartedAt)
	}
}

func TestQueueIsLimited(t *testing.T) {
	w := newTestWorld(t)
	for range MaxConcurrentConstructions + MaxQueuedConstructions {
		w, _ = apply(t, w, 0, act(1, "build", Params{"kind": "warehouse"}))
	}
	if got := refusal(t, w, 0, act(1, "build", Params{"kind": "warehouse"})); got != "queue_full" {
		t.Fatalf("refusal %q", got)
	}
}

func TestUpgradesQueueBehindTheirBuilding(t *testing.T) {
	w := newTestWorld(t)
	office := firstOfKind(t, w.Company(1), "office").ID
	w, _ = apply(t, w, 0, act(1, "upgrade", Params{"building_id": office}))
	w, events := apply(t, w, 0, act(1, "upgrade", Params{"building_id": office}))
	if events[0].Payload["queued"] != true {
		t.Fatalf("second upgrade %v", events[0].Payload)
	}
	w, _ = apply(t, w, 0, act(1, "build", Params{"kind": "grid"}))
	if c := w.Company(1); c.Constructions() != 2 || len(c.Queue) != 1 {
		t.Fatalf("the grid should pass the waiting upgrade: %d running, queue %+v", c.Constructions(), c.Queue)
	}
	w.Company(1).Capital = 100_000 * Credit
	w, _ = apply(t, w, 0, act(1, "upgrade", Params{"building_id": office}))
	w, _ = apply(t, w, 0, act(1, "upgrade", Params{"building_id": office}))
	if got := refusal(t, w, 0, act(1, "upgrade", Params{"building_id": office})); got != "max_level" {
		t.Fatalf("refusal %q", got)
	}

	level2 := LevelBuildSeconds("office", 2, 1)
	w, _ = AdvanceTo(w, level2)
	b := w.Company(1).Building(office)
	if b.Level != 3 || !b.Constructing || b.StartedAt != level2 {
		t.Fatalf("office %+v", b)
	}
}

func TestCancellingRefundsARunningConstruction(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Capital = 2 * bareCapital
	w, _ = apply(t, w, 0, act(1, "build", Params{"kind": "fab"}))
	w, _ = apply(t, w, 0, act(1, "build", Params{"kind": "fab"}))
	w, _ = apply(t, w, 0, act(1, "build", Params{"kind": "grid"}))
	fab := firstOfKind(t, w.Company(1), "fab").ID
	paid := w.Company(1).Capital

	w, events := apply(t, w, 100, act(1, "cancel_construction", Params{"building_id": fab}))
	c := w.Company(1)
	cost := LevelCost("fab", 1, "fab_startup")
	if c.Capital != paid+cost*CancelRefundPercent/100-LevelCost("grid", 1, "fab_startup") || c.Building(fab) != nil {
		t.Fatalf("capital %d, fab %+v", c.Capital, c.Building(fab))
	}
	if got := kinds(events, 1); !slices.Equal(got, []string{"cancel_construction_done", "construction_started"}) {
		t.Fatalf("events %v: the freed slot should start the grid", got)
	}
	if grid := c.Buildings[len(c.Buildings)-1]; grid.Kind != "grid" || grid.StartedAt != 100 {
		t.Fatalf("grid %+v", grid)
	}

	office := firstOfKind(t, c, "office").ID
	w.Company(1).Capital += 10_000 * Credit
	w, _ = Step(w, nil)
	w, _ = apply(t, w, 1000, act(1, "upgrade", Params{"building_id": office}))
	if got := refusal(t, w, 1000, act(1, "cancel_construction", Params{"building_id": office + 1_000})); got != "not_constructing" {
		t.Fatalf("refusal %q", got)
	}
	w, _ = apply(t, w, 1200, act(1, "cancel_construction", Params{"building_id": office}))
	b := w.Company(1).Building(office)
	if b.Level != 1 || b.Constructing || b.ReadyAt != 1200 || w.Company(1).Capacity("office") != Buildings["office"].Capacity {
		t.Fatalf("office %+v", b)
	}
}

func TestCancellingAQueuedConstructionCostsNothing(t *testing.T) {
	w := newTestWorld(t)
	for range 3 {
		w, _ = apply(t, w, 0, act(1, "build", Params{"kind": "warehouse"}))
	}
	c := w.Company(1)
	capital, id := c.Capital, c.Queue[0].ID
	w, _ = apply(t, w, 10, act(1, "cancel_queued", Params{"queue_id": id}))
	if c := w.Company(1); c.Capital != capital || len(c.Queue) != 0 {
		t.Fatalf("capital %d queue %v", c.Capital, c.Queue)
	}
	if got := refusal(t, w, 10, act(1, "cancel_queued", Params{"queue_id": id})); got != "invalid_queue_id" {
		t.Fatalf("refusal %q", got)
	}
}

// A replay applies the same instant actions at the same times between the
// same ticks, so the outcome cannot depend on when anyone looked.
func TestInstantActionsReplayDeterministically(t *testing.T) {
	play := func(look bool) string {
		w := newTestWorld(t)
		w, _ = apply(t, w, 50, act(1, "build", Params{"kind": "warehouse"}))
		w, _ = apply(t, w, 70, act(1, "build", Params{"kind": "test_lab", "grade": "server"}))
		w, _ = apply(t, w, 80, act(1, "build", Params{"kind": "fab"}))
		for range 3 {
			if look {
				AdvanceTo(w, w.Time+400)
			}
			w, _ = Step(w, []Action{act(2, "hire", Params{"count": 1})})
		}
		w, _ = apply(t, w, w.Time+20, act(2, "build", Params{"kind": "grid"}))
		w, _ = run(w, 2*tpd, nil)
		return mustJSON(t, w)
	}
	if play(false) != play(true) {
		t.Fatal("looking at the state changed the game")
	}
}

func TestSpeedScalesProductionAndDemand(t *testing.T) {
	normal := readyCompany(newTestWorld(t), 1, "fab")
	fast := normal.Clone()
	fast.Speed = 5
	// The cycle runs faster too, so only the start of the round is comparable.
	start, fastStart := normal.Clone(), fast.Clone()
	start.Tick, fastStart.Tick = 0, 0
	if d := Demand(fastStart, Wafer) - 5*Demand(start, Wafer); d < 0 || d > 5 {
		t.Fatalf("demand %d at speed 5, %d at speed 1", Demand(fastStart, Wafer), Demand(start, Wafer))
	}
	if d := FairPrice(fastStart, Wafer) - FairPrice(start, Wafer); d < -1 || d > 1 {
		t.Fatalf("fair price %d at speed 5, %d at speed 1", FairPrice(fastStart, Wafer), FairPrice(start, Wafer))
	}
	before := normal.Company(1).Stats.Produced[Wafer]
	normal, _ = run(normal, tpd, nil)
	fast, _ = run(fast, tpd, nil)
	made := normal.Company(1).Stats.Produced[Wafer] - before
	fastMade := fast.Company(1).Stats.Produced[Wafer] - before
	if made == 0 || fastMade != 5*made {
		t.Fatalf("wafers %d at speed 1, %d at speed 5", made, fastMade)
	}
}

func TestSupportBuildingsKeepTheirLevelWhileTheyGrow(t *testing.T) {
	w := readyCompany(newTestWorld(t), 1, "grid", "office")
	c := w.Company(1)
	for _, kind := range []string{"grid", "office"} {
		before := c.Capacity(kind)
		for _, b := range c.Buildings {
			if b.Kind == kind {
				if _, err := begin(w, c, QueuedConstruction{Kind: kind, BuildingID: b.ID}); err != nil {
					t.Fatal(err)
				}
				break
			}
		}
		if got := c.Capacity(kind); got != before {
			t.Errorf("%s: capacity %d during the upgrade, %d before", kind, got, before)
		}
	}
}
