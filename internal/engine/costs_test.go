package engine

import "testing"

func TestRunningCostsFollowTheRoundSpeed(t *testing.T) {
	w := newTestWorld(t)
	w.Company(1).Loans = []Loan{{ID: 1, Principal: 10_000 * Credit, Days: 5, DueTick: 5 * tpd}}
	slow := DailyCosts(w, w.Company(1))
	w.Speed = 5
	if fast := DailyCosts(w, w.Company(1)); slow.Interest == 0 || fast.Total != 5*slow.Total || fast.Interest != 5*slow.Interest {
		t.Errorf("slow %+v fast %+v", slow, fast)
	}
}
