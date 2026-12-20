package engine

import "testing"

func TestSpiesBringReportsAndGetCaught(t *testing.T) {
	var reports, caught int
	for seed := range 30 {
		w := newTestWorld(t)
		w.RoundSeed = string(rune('A' + seed))
		w, events := Step(w, []Action{act(1, "spy", Params{"target_id": int64(2), "mission": "stock"})})
		done := kindsOf(events, "spy_done")
		if len(done) != 1 || w.Company(1).Capital != bareCapital-SpyCost {
			t.Fatalf("spy: %v, capital %d", events, w.Company(1).Capital)
		}
		if done[0].Payload["success"] == true {
			reports++
			if done[0].Payload["report"] == nil {
				t.Error("a successful spy brought no report")
			}
		}
		if done[0].Payload["caught"] == true {
			caught++
			if len(w.Evidence) != 1 || w.Evidence[0].Kind != "espionage" || w.Evidence[0].Offender != 1 ||
				len(kindsOf(events, "spy_caught")) != 1 {
				t.Errorf("caught spy left %+v", w.Evidence)
			}
		}
	}
	if reports < 15 || caught > 10 {
		t.Errorf("without security: %d of 30 succeeded, %d caught", reports, caught)
	}
}

func TestSecurityCostsAndProtects(t *testing.T) {
	w := newTestWorld(t)
	w.Company(2).Capital = 100_000 * Credit
	for range MaxSecurity + 1 {
		w, _ = Step(w, []Action{act(2, "raise_security", Params{})})
	}
	c := w.Company(2)
	if c.Security != MaxSecurity || c.Capital != 100_000*Credit-SecurityCost(1)-SecurityCost(2)-SecurityCost(3) {
		t.Fatalf("security %d, capital %d", c.Security, c.Capital)
	}
	if DailyCosts(w, c).Maintenance < MaxSecurity*SecurityUpkeepPerDay {
		t.Error("security costs no upkeep")
	}
	var reports, caught int
	for seed := range 30 {
		w.RoundSeed = string(rune('A' + seed))
		_, events := Step(w, []Action{act(1, "spy", Params{"target_id": int64(2), "mission": "plans"})})
		done := kindsOf(events, "spy_done")[0].Payload
		if done["success"] == true {
			reports++
		}
		if done["caught"] == true {
			caught++
		}
	}
	if reports > 15 || caught < 15 {
		t.Errorf("at top security: %d of 30 succeeded, %d caught", reports, caught)
	}
}
