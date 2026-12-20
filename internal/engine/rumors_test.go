package engine

import "testing"

func TestRumorsGoRoundAndCanBeChecked(t *testing.T) {
	w := newTestWorld(t)
	w, events := run(w, tpd, nil)
	if len(w.Market.Rumors) != 1 || len(kindsOf(events, "rumor")) != 1 {
		t.Fatalf("rumors after a night: %+v", w.Market.Rumors)
	}
	r := w.Market.Rumors[0]
	if r.True != rumorHolds(w, w.Company(r.Subject), r.Kind, r.Item) {
		t.Errorf("rumor %+v does not match the state", r)
	}
	checker := int64(2)
	if r.Subject == checker {
		checker = 1
	}
	w, events = Step(w, []Action{act(checker, "check_rumor", Params{"rumor_id": r.ID}),
		act(checker, "check_rumor", Params{"rumor_id": r.ID})})
	if got := reasons(events); len(got) != 1 || got[0] != "already_checked" {
		t.Fatalf("rejections %v", got)
	}
	done := kindsOf(events, "check_rumor_done")
	if len(done) != 1 || done[0].Payload["true"] != r.True {
		t.Errorf("check %+v", done)
	}
	w, _ = run(w, RumorDays*tpd, nil)
	for _, old := range w.Market.Rumors {
		if old.ID == r.ID {
			t.Error("the rumor outlived its days")
		}
	}
}

func TestAPlantedRumorLooksLikeAnyOther(t *testing.T) {
	w := newTestWorld(t)
	w, events := Step(w, []Action{
		act(1, "plant_rumor", Params{"kind": "hoarding", "target_id": int64(2)}),
		act(1, "plant_rumor", Params{"kind": "low_cash", "target_id": int64(1)}),
		act(1, "plant_rumor", Params{"kind": "low_cash", "target_id": int64(2)}),
	})
	if got := reasons(events); len(got) != 2 || got[0] != "invalid_item" || got[1] != "invalid_target" {
		t.Fatalf("rejections %v", got)
	}
	public := kindsOf(events, "rumor")
	if len(public) != 1 || public[0].CompanyID != 0 || public[0].Payload["planted_by"] != nil {
		t.Fatalf("public rumor %+v", public)
	}
	r := w.Market.Rumors[len(w.Market.Rumors)-1]
	if r.PlantedBy != 1 || r.True {
		t.Errorf("planted rumor %+v", r)
	}
	if w.Company(1).Capital != bareCapital-RumorPlantCost {
		t.Errorf("capital %d", w.Company(1).Capital)
	}
}
