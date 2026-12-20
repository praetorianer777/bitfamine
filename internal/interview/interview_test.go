package interview

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/bitfamine/internal/auth"
	"github.com/praetorianer777/bitfamine/internal/db/dbtest"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/llm"
	"github.com/praetorianer777/bitfamine/internal/press"
)

func TestTheJournalistSticksToTheFacts(t *testing.T) {
	d := Desk{Interview: engine.Interview{ID: 1, Topic: "breach", Answer: "We had a fire in hall 3."},
		Company: "Alice Fabs", Facts: "Alice Fabs, reputation 48 of 100. It broke a contract with Bob Brokerage.",
		Names: []string{"Alice Fabs", "Bob Brokerage"}, All: []string{"Alice Fabs", "Bob Brokerage", "Carol Chips"}}
	if q, err := d.ParseQuestions(`{"questions":["Why did you fail Bob Brokerage?","Who pays?"]}`); err != nil || len(q) != 2 {
		t.Errorf("questions %v: %v", q, err)
	}
	for _, bad := range []string{`{"questions":["Is Carol Chips next?","Why?"]}`, `{"questions":["Why lose 7000 cr?","Why?"]}`,
		`{"questions":["Why?"]}`} {
		if _, err := d.ParseQuestions(bad); err == nil {
			t.Errorf("%s passed", bad)
		}
	}
	r, h, err := d.ParseRating(`{"evasive":2,"honest":8,"arrogant":1,"funny":3,"headline":"Hall 3 burned, says Alice Fabs"}`)
	if err != nil || r["honest"] != 8 || h == "" {
		t.Errorf("rating %v %q: %v", r, h, err)
	}
	if _, _, err := d.ParseRating(`{"evasive":2,"honest":11,"arrogant":1,"funny":3,"headline":"x"}`); err == nil {
		t.Error("a rating out of range passed")
	}
}

type fakeLLM struct{}

func (fakeLLM) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	s := string(req.Schema)
	switch {
	case strings.Contains(s, "questions"):
		return llm.Response{Content: `{"questions":["What did you promise?","Should anyone believe it?"]}`}, nil
	case strings.Contains(s, "evasive"):
		return llm.Response{Content: `{"evasive":0,"honest":10,"arrogant":0,"funny":10,"headline":"Refreshingly frank"}`}, nil
	}
	return llm.Response{Content: `{"credibility":5,"hype":2,"reaction":"Fine."}`}, nil
}

func TestAPlayerInTheNewsIsInterviewed(t *testing.T) {
	for _, llmOn := range []bool{true, false} {
		t.Run(fmt.Sprintf("llm %v", llmOn), func(t *testing.T) {
			for seed := range 12 {
				if interviewed(t, fmt.Sprintf("seed-%d", seed), llmOn) {
					return
				}
			}
			t.Fatal("no seed asked for an interview")
		})
	}
}

func interviewed(t *testing.T, seed string, llmOn bool) bool {
	ctx := t.Context()
	conn := dbtest.Open(t)
	now := time.Unix(1_800_000_000, 0)
	token, _ := auth.CreateInvite(ctx, conn, auth.InviteOptions{}, now)
	a, err := auth.RedeemInvite(ctx, conn, token, "steve", "correct horse battery", now)
	if err != nil {
		t.Fatal(err)
	}
	round, _ := game.CreateRound(ctx, conn, "Interviews", 15, 3, seed, now)
	player, err := game.JoinRound(ctx, conn, round, a.ID, "Steves Silizium", "fab_startup", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := game.StartRound(ctx, conn, round, now); err != nil {
		t.Fatal(err)
	}
	if _, err := game.SubmitAction(ctx, conn, round, player, "press_release",
		engine.Params{"item": engine.Wafer, "text": "Our wafers are the finest."}, now); err != nil {
		t.Fatal(err)
	}
	queue := &jobs.Queue{DB: conn, MaxAttempts: 2, Now: func() time.Time { return now },
		Handlers: map[string]jobs.Handler{game.PressJob: press.Handler(), game.InterviewQuestionsJob: QuestionsHandler(),
			game.InterviewRatingJob: RatingHandler()}}
	if llmOn {
		queue.LLM = fakeLLM{}
	}
	if _, err := game.AdvanceRoundWith(ctx, conn, round, 96+2, now, queue.Drain); err != nil {
		t.Fatal(err)
	}
	w, err := game.LoadState(ctx, conn, round, 96+2)
	if err != nil {
		t.Fatal(err)
	}
	iv := w.OpenInterview(player)
	if iv == nil {
		return false
	}
	if iv.Topic != "press_release" || (len(iv.Questions) == 2) != llmOn {
		t.Fatalf("interview %+v", iv)
	}
	if _, err := game.SubmitAction(ctx, conn, round, player, "answer_interview",
		engine.Params{"interview_id": iv.ID, "text": "Finest, as in: they exist."}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := game.AdvanceRoundWith(ctx, conn, round, 96+6, now, queue.Drain); err != nil {
		t.Fatal(err)
	}
	pub, err := game.PublicEvents(ctx, conn, round, "interview_published", 5)
	if err != nil || len(pub) != 1 {
		t.Fatalf("published %d: %v", len(pub), err)
	}
	p := string(pub[0].Payload)
	if llmOn != strings.Contains(p, "Refreshingly frank") || llmOn == strings.Contains(p, `"wire":true`) ||
		llmOn != strings.Contains(p, `"reputation":3`) {
		t.Errorf("published %s", p)
	}
	return true
}
