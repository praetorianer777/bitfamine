package engine

import "testing"

func TestALawsuitOverAPoachedTeam(t *testing.T) {
	w := newTestWorld(t)
	addEvidence(w, "poaching", 2, 1, 0)
	addEvidence(w, "poaching", 2, 1, 0)
	addEvidence(w, "espionage", 2, 1, 0)
	w, events := Step(w, []Action{
		act(1, "sue", Params{"defendant_id": int64(2), "kind": "poaching"}),
		act(1, "sue", Params{"defendant_id": int64(2), "kind": "patent"}),
	})
	if got := reasons(events); len(got) != 1 || got[0] != "suit_pending" {
		t.Fatalf("rejections %v", got)
	}
	if len(kindsOf(events, "sued")) != 1 {
		t.Error("the defendant was not told")
	}
	l := w.Lawsuits[0]
	if len(l.Evidence) != 2 || Verdicts[l.Base] != "major_damages" || !l.Open() {
		t.Fatalf("lawsuit %+v", l)
	}
	w, events = Step(w, []Action{
		act(2, "suit_statement", Params{"lawsuit_id": l.ID, "text": "They left of their own free will."}),
		act(2, "suit_statement", Params{"lawsuit_id": l.ID, "text": "Again."}),
	})
	if got := reasons(events); len(got) != 1 || got[0] != "already_stated" {
		t.Fatalf("rejections %v", got)
	}
	verdict := func(level int64) Action {
		return Action{Kind: "verdict", Params: Params{"lawsuit_id": l.ID, "level": level, "text": "So ordered."}}
	}
	before1, before2 := w.Company(1).Capital, w.Company(2).Capital
	w, events = Step(w, []Action{verdict(0), verdict(4)})
	if got := reasons(events); len(got) != 1 || got[0] != "verdict_out_of_bounds" {
		t.Fatalf("rejections %v", got)
	}
	l = w.Lawsuits[0]
	if Verdicts[l.Verdict] != "injunction" || l.Damages != MajorDamages {
		t.Errorf("verdict %+v", l)
	}
	if w.Company(1).Capital != before1+MajorDamages || w.Company(2).Capital != before2-MajorDamages ||
		w.Company(2).Reputation != StartReputation-ReputationInjunction {
		t.Errorf("after the verdict: %d, %d, reputation %d", w.Company(1).Capital, w.Company(2).Capital, w.Company(2).Reputation)
	}
	if got := UsableEvidence(w, 1, 2, "poaching"); len(got) != 0 {
		t.Errorf("evidence used twice: %+v", got)
	}
}

func TestASuitWithoutEvidenceIsDismissed(t *testing.T) {
	w := newTestWorld(t)
	w, _ = Step(w, []Action{act(1, "sue", Params{"defendant_id": int64(2), "kind": "breach"})})
	if l := w.Lawsuits[0]; l.Base != 0 {
		t.Fatalf("base %d", l.Base)
	}
	w, _ = Step(w, []Action{{Kind: "verdict", Params: Params{"lawsuit_id": w.Lawsuits[0].ID, "level": int64(0)}}})
	if w.Company(1).Capital != bareCapital-FilingCost-DismissalCosts || w.Company(1).Reputation != StartReputation-1 {
		t.Errorf("plaintiff after dismissal: %d, reputation %d", w.Company(1).Capital, w.Company(1).Reputation)
	}
}
