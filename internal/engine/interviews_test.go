package engine

import "testing"

func TestAnInterviewAfterBeingInTheNews(t *testing.T) {
	w := newTestWorld(t)
	w.Interviewing = true
	var iv *Interview
	for day := int64(0); day < 20 && iv == nil; day++ {
		w.Evidence = append(w.Evidence, Evidence{ID: w.NewID(), Kind: "breach", Offender: 1, Victim: 2, Tick: w.Tick})
		w, _ = run(w, tpd, nil)
		iv = w.OpenInterview(1)
	}
	if iv == nil || iv.Topic != "breach" || iv.DeadlineTick != iv.AskedTick+tpd {
		t.Fatalf("interview %+v", iv)
	}
	id := iv.ID
	w, events := Step(w, []Action{{CompanyID: 0, Kind: "interview_questions",
		Params: Params{"interview_id": id, "questions": []any{"Why did you break it?", "Will you again?"}}}})
	if got := reasons(events); len(got) != 0 || len(w.Interview(id).Questions) != 2 {
		t.Fatalf("questions %v %+v", got, w.Interview(id))
	}
	w, events = Step(w, []Action{act(1, "answer_interview", Params{"interview_id": id, "text": "We had a fire. Sorry."})})
	if got := reasons(events); len(got) != 0 || w.Interview(id).Status != "answered" {
		t.Fatalf("answer %v", got)
	}
	before := w.Company(1).Reputation
	w, events = Step(w, []Action{{CompanyID: 0, Kind: "rate_interview", Params: Params{"interview_id": id,
		"evasive": int64(1), "honest": int64(9), "arrogant": int64(0), "funny": int64(4), "headline": "Fire!"}}})
	pub := kindsOf(events, "interview_published")
	if len(pub) != 1 || w.Company(1).Reputation != before+MaxInterviewSwing {
		t.Fatalf("published %+v, reputation %d -> %d", pub, before, w.Company(1).Reputation)
	}
	if _, events = Step(w, []Action{{CompanyID: 0, Kind: "rate_interview", Params: Params{"interview_id": id,
		"evasive": int64(1), "honest": int64(9), "arrogant": int64(0), "funny": int64(4)}}}); len(reasons(events)) != 1 {
		t.Error("an interview was rated twice")
	}
}

func TestSilenceIsPrintedAsNoComment(t *testing.T) {
	w := newTestWorld(t)
	w.Interviewing = true
	w.Interviews = []Interview{{ID: w.NewID(), CompanyID: 1, Topic: "rumor", AskedTick: 0, DeadlineTick: tpd, Status: "requested"}}
	before := w.Company(1).Reputation
	w, events := run(w, tpd, nil)
	if len(kindsOf(events, "interview_declined")) != 1 || w.Company(1).Reputation != before-DeclinePenalty {
		t.Errorf("reputation %d -> %d", before, w.Company(1).Reputation)
	}
}

func TestInterviewSwingIsBounded(t *testing.T) {
	if got := InterviewSwing(map[string]int64{"evasive": 10, "arrogant": 10}); got != -MaxInterviewSwing {
		t.Errorf("worst %d", got)
	}
	if got := InterviewSwing(map[string]int64{"honest": 5, "funny": 2, "evasive": 3, "arrogant": 2}); got != 0 {
		t.Errorf("neutral %d", got)
	}
}
