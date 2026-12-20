package engine

import "testing"

func TestPressReleasesMoveDemandWithinBounds(t *testing.T) {
	w := newTestWorld(t)
	item := Chip("server")
	w, events := Step(w, []Action{
		act(1, "press_release", Params{"text": "Our DRAM is the best DRAM.", "item": item}),
		act(1, "press_release", Params{"text": "Again.", "item": item}),
	})
	if got := reasons(events); len(got) != 1 || got[0] != "release_today" {
		t.Fatalf("rejections %v", got)
	}
	var release int64
	for _, e := range events {
		if e.Kind == "press_release" && e.Public {
			release = e.Payload["release_id"].(int64)
		}
	}
	if release == 0 || w.Company(1).Capital != bareCapital-PressReleaseCost {
		t.Fatalf("release %d, capital %d", release, w.Company(1).Capital)
	}
	before := Demand(w, item)
	rate := func(credibility, hype int64) Action {
		return Action{Kind: "rate_release", Params: Params{"release_id": release, "company_id": int64(1), "item": item,
			"credibility": credibility, "hype": hype}}
	}
	w, events = Step(w, []Action{rate(10, 10), rate(10, 10)})
	if got := reasons(events); len(got) != 1 || got[0] != "already_rated" {
		t.Fatalf("rejections %v", got)
	}
	if got := Demand(w, item); got*100 < before*104 || got*100 > before*106 {
		t.Errorf("demand %d → %d, want +5 %%", before, got)
	}
	if w.Company(1).Reputation != StartReputation+1 {
		t.Errorf("reputation %d", w.Company(1).Reputation)
	}
	w, _ = run(w, tpd, nil)
	if SentimentBPS(w, item) != 0 {
		t.Error("the sentiment outlasted its day")
	}
	if bps, rep := ReleaseEffect(2, 9); bps != 90 || rep != -2 {
		t.Errorf("hype nobody believes: %d bps, reputation %d", bps, rep)
	}
}
