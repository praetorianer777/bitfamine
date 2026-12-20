package engine

import "testing"

func TestPoachingMovesEngineersAndMorale(t *testing.T) {
	successes := 0
	for seed := range 20 {
		w := newTestWorld(t)
		w.RoundSeed = string(rune('a' + seed))
		w, events := Step(w, []Action{
			act(1, "poach", Params{"target_id": int64(1), "count": int64(1)}),
			act(1, "poach", Params{"target_id": int64(2), "count": int64(MaxPoach + 1)}),
			act(1, "poach", Params{"target_id": int64(2), "count": int64(1)}),
		})
		if got := reasons(events); len(got) != 2 || got[0] != "invalid_target" || got[1] != "invalid_count" {
			t.Fatalf("rejections %v", got)
		}
		poacher, target := w.Company(1), w.Company(2)
		if poacher.Capital != bareCapital-HireCost*PoachBonusMultiple {
			t.Fatalf("bonus not paid: %d", poacher.Capital)
		}
		done := kindsOf(events, "poach_done")
		if len(done) != 1 {
			t.Fatalf("events %v", events)
		}
		if done[0].Payload["success"] == true {
			successes++
			if poacher.Engineers != StartEngineers+1 || target.Engineers != StartEngineers-1 ||
				target.Morale() != StartMorale+MoralePoached || len(kindsOf(events, "poached")) != 1 {
				t.Errorf("after success: %d / %d engineers, morale %d", poacher.Engineers, target.Engineers, target.Morale())
			}
		} else if target.Engineers != StartEngineers || target.Morale() != StartMorale+MoralePoachedOff ||
			poacher.Reputation != StartReputation-1 {
			t.Errorf("after failure: %d engineers, morale %d, reputation %d", target.Engineers, target.Morale(), poacher.Reputation)
		}
	}
	if successes < 4 || successes > 16 {
		t.Errorf("%d of 20 poaching attempts succeeded at %d %%", successes, PoachPercent(newTestWorld(t).Company(2)))
	}
}

func TestMoraleDriftsBack(t *testing.T) {
	w := newTestWorld(t)
	w.Company(2).shiftMorale(-20)
	w, _ = run(w, 3*tpd, nil)
	if got := w.Company(2).Morale(); got != StartMorale-20+3*MoraleDriftPerDay {
		t.Errorf("morale %d", got)
	}
}
