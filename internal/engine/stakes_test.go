package engine

import "testing"

func rich(w *World, id, value int64) {
	c := w.Company(id)
	c.Capital += value - Value(w, c)
}

func TestStakesGrowWithTheCompany(t *testing.T) {
	w := newTestWorld(t)
	if got := Stakes(w, w.Company(1), SpyCost); got != SpyCost {
		t.Errorf("a small company pays %d, want the listed %d", got, SpyCost)
	}
	rich(w, 1, 10*StakesValue)
	if got := Stakes(w, w.Company(1), SpyCost); got != 10*SpyCost {
		t.Errorf("at ten times the value %d, want %d", got, 10*SpyCost)
	}
	before, before10 := w.Company(1).Capital, w
	w, _ = Step(w, []Action{act(1, "spy", Params{"target_id": int64(2), "mission": "stock"})})
	if paid := before - w.Company(1).Capital; paid != HostileCost(before10, before10.Company(1), SpyCost) {
		t.Errorf("the spy cost %d, want half of the growth", paid)
	}
}

func TestDamagesFollowTheDefendantsValue(t *testing.T) {
	w := newTestWorld(t)
	rich(w, 2, 4*StakesValue)
	l := Lawsuit{Plaintiff: 1, Defendant: 2, Fee: 7 * Credit}
	evidence := []Evidence{{Value: 50}}
	for level, want := range []int64{-DismissalCosts, 7 * Credit, 4*MinorDamages + 50, 4*MajorDamages + 100, 4*MajorDamages + 100} {
		if got := Damages(w, &l, int64(level), evidence); got != want {
			t.Errorf("%s: %d, want %d", Verdicts[level], got, want)
		}
	}
	rich(w, 1, 2*StakesValue)
	if got := Damages(w, &l, 0, nil); got != -2*DismissalCosts {
		t.Errorf("dismissal of a rich plaintiff: %d, want %d", got, -2*DismissalCosts)
	}
}
