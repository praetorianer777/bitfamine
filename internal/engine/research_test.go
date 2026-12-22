package engine

import "testing"

func TestResearchTakesTimeAndRaisesOutput(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Capital = 100_000 * Credit
	w, _, err := Apply(w, act(1, "research", Params{"track": "process"}), w.Time)
	if err != nil {
		t.Fatal(err)
	}
	c := w.Company(1)
	if c.Capital != 100_000*Credit-ResearchCost(1) || c.Research["process"] != 0 {
		t.Fatalf("capital %d, research %v", c.Capital, c.Research)
	}
	if _, _, err := Apply(w, act(1, "research", Params{"track": "brand"}), w.Time); err == nil {
		t.Error("two projects at once")
	}
	early, _ := AdvanceTo(w, ResearchSeconds(1, 1)-1)
	if early.Company(1).Research["process"] != 0 {
		t.Error("done a second early")
	}
	w, events := AdvanceTo(w, ResearchSeconds(1, 1))
	if c = w.Company(1); c.Research["process"] != 1 || c.Project != nil || len(kindsOf(events, "research_completed")) != 1 {
		t.Fatalf("after the time: %v, %+v", c.Research, c.Project)
	}
	fab := Building{Kind: "fab", Level: 2}
	if got, want := c.OutputPerDay(&fab), fab.OutputPerDay()*(100+ProcessPercentPerLevel)/100; got != want {
		t.Errorf("output %d, want %d", got, want)
	}
}

func TestPlanningAddsSitesAndStartsWhatWaits(t *testing.T) {
	w := newTestWorld(t)
	c := w.Company(1)
	c.Capital = 1_000_000 * Credit
	c.Research = map[string]int64{"planning": 2}
	c.Project = &ResearchProject{Track: "planning", Level: 3, ReadyAt: 60}
	var err error
	for range 3 {
		if w, _, err = Apply(w, act(1, "build", Params{"kind": "data_hall"}), 0); err != nil {
			t.Fatal(err)
		}
	}
	if n := w.Company(1).Constructions(); n != 2 {
		t.Fatalf("%d sites before", n)
	}
	w, _ = AdvanceTo(w, 60)
	if n := w.Company(1).Constructions(); n != 3 || len(w.Company(1).Queue) != 0 {
		t.Errorf("%d sites after planning level 3", n)
	}
}

func TestEfficiencyLowersCostsAndResearchCountsHalf(t *testing.T) {
	w := newTestWorld(t)
	c := w.Company(1)
	c.Engineers = 100
	before, value := DailyCosts(w, c).Salaries, Value(w, c)
	c.Research = map[string]int64{"efficiency": 5}
	if got := DailyCosts(w, c).Salaries; got != before*(100-5*EfficiencyPercentPerLevel)/100 {
		t.Errorf("salaries %d of %d", got, before)
	}
	c.Stats.Researched = 1_000
	if got := Value(w, c); got != value+500 {
		t.Errorf("value rose by %d", got-value)
	}
}

func TestBrandNeverPaysForRoundTrips(t *testing.T) {
	w := newTestWorld(t)
	c := w.Company(1)
	c.Research = map[string]int64{"brand": MaxResearchLevel}
	for _, item := range Items {
		bid := WorldBid(w, item) * 1_000
		if got := bid - TradeFee(bid, "broker") + c.brandBonus(bid); got >= WorldAsk(w, item)*1_000 {
			t.Errorf("%s: sells for %d what costs %d", item, got, WorldAsk(w, item)*1_000)
		}
	}
}

func TestSpiesStealResearchOnceADay(t *testing.T) {
	steal := act(1, "spy", Params{"target_id": int64(2), "mission": "research"})
	w := newTestWorld(t)
	if _, _, err := Apply(w, steal, 0); err == nil {
		t.Error("stole from a company without research")
	}
	stolen := false
	for seed := range 30 {
		w := newTestWorld(t)
		w.RoundSeed = string(rune('A' + seed))
		w.Company(1).Capital = 100_000 * Credit
		w.Company(2).Research = map[string]int64{"process": 1, "brand": 3}
		w, events := Step(w, []Action{steal, steal})
		if got := reasons(events); len(got) != 1 || got[0] != "one_theft_a_day" {
			t.Fatalf("rejections %v", got)
		}
		success := kindsOf(events, "spy_done")[0].Payload["success"] == true
		if got := w.Company(1).Research["brand"]; (got == 1) != success {
			t.Fatalf("success %v, brand %d", success, got)
		}
		stolen = stolen || success
		if w.Company(2).Research["brand"] != 3 || w.Company(1).Stats.Researched != 0 {
			t.Error("the victim lost research or the thief gained value")
		}
		for _, e := range w.Evidence {
			if success != (e.Value > 0) {
				t.Errorf("evidence %+v, success %v", e, success)
			}
		}
	}
	if !stolen {
		t.Error("no spy succeeded")
	}
}

func TestPlantedRumorsHurtOnlyWhenTheyHold(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Capital = 100_000 * Credit
	w.Company(2).Add(Wafer, HoardUnits)
	hoard := act(1, "plant_rumor", Params{"kind": "hoarding", "item": Wafer, "target_id": int64(2)})
	w, events := Step(w, []Action{hoard, hoard,
		act(1, "plant_rumor", Params{"kind": "low_cash", "target_id": int64(2)})})
	if got := w.Company(2).Reputation; got != StartReputation-RumorDamage {
		t.Errorf("reputation %d", got)
	}
	if n := len(kindsOf(events, "rumor_hurts")); n != 1 {
		t.Errorf("%d notices", n)
	}
	lie := w.Market.Rumors[len(w.Market.Rumors)-1]
	for i := range 20 {
		w.RoundSeed = string(rune('A' + i))
		next, _ := Step(w, []Action{act(2, "check_rumor", Params{"rumor_id": lie.ID})})
		if len(next.Evidence) == 1 && next.Evidence[0].Kind == "defamation" && next.Evidence[0].Victim == 2 {
			return
		}
	}
	t.Error("a traced lie never became evidence")
}
