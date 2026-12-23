package engine

import "testing"

func worldEvent(kind, item string, percent, days int64) Action {
	return Action{Kind: "world_event", Params: Params{"kind": kind, "item": item, "percent": percent, "days": days}}
}

func TestWorldEventsMoveDemandWithinTheirBounds(t *testing.T) {
	w := newTestWorld(t)
	w, events := Step(w, []Action{
		worldEvent("demand_boom", Chip("server"), 60, 2),
		worldEvent("demand_boom", Chip("server"), 20, 2),
		worldEvent("demand_slump", Chip("server"), 20, 2),
	})
	if got := reasons(events); len(got) != 2 || got[0] != "invalid_percent" || got[1] != "event_today" {
		t.Fatalf("rejections %v", got)
	}
	if len(ActiveEvents(w)) != 0 || len(ComingEvents(w)) != 1 {
		t.Fatal("the event was not announced ahead")
	}
	w, _ = run(w, EventNoticeHours*tpd/24, nil)
	quiet := w.Clone()
	quiet.Market.Events = nil
	before := Demand(quiet, Chip("server"))
	if got := Demand(w, Chip("server")); got*100 < before*118 || got*100 > before*122 {
		t.Errorf("demand %d → %d, want +20 %%", before, got)
	}
	w, _ = run(w, 2*tpd, nil)
	if len(ActiveEvents(w)) != 0 {
		t.Fatalf("event still running: %+v", ActiveEvents(w))
	}
	id := w.Market.Events[0].ID
	w, events = Step(w, []Action{{Kind: "world_event", Params: Params{"kind": "supply_glut", "item": Wafer,
		"percent": int64(20), "days": int64(1), "follows": id}}})
	if got := reasons(events); len(got) != 0 {
		t.Fatalf("follow-up rejected: %v", got)
	}
	if w.Market.Events[1].Follows != id {
		t.Errorf("follows %d", w.Market.Events[1].Follows)
	}
}

func TestAPowerSubsidyLowersThePowerBill(t *testing.T) {
	w := readyCompany(newTestWorld(t), 1, "fab")
	full := DailyCosts(w, w.Company(1)).Power
	w, _ = Step(w, []Action{worldEvent("power_subsidy", "", 20, 2)})
	w, _ = run(w, EventNoticeHours*tpd/24, nil)
	if got := DailyCosts(w, w.Company(1)).Power; got >= full {
		t.Errorf("power %d, before %d", got, full)
	}
}
