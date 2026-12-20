package courier

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/bitfamine/internal/db/dbtest"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/llm"
	"github.com/praetorianer777/bitfamine/internal/npc"
)

func TestParseKeepsToTheFacts(t *testing.T) {
	facts := []Fact{
		{Kind: "price_move", Item: "chip:hbm", Percent: 25, Price: 2_450},
		{Kind: "leader", Company: "Steves Silizium", Value: 1_234_500},
	}
	all := []string{"Steves Silizium", "Omnivore Compute"}
	edition := func(body string) string {
		return fmt.Sprintf(`{"headline":"HBM up","articles":[{"title":"t","body":%q}],"commentary":"c","letter":"l"}`, body)
	}
	for body, want := range map[string]string{
		"HBM rose 25 % to 24.50 cr. Steves Silizium leads at 12,345 cr.": "",
		"HBM rose 40 %.": "numbers",
		"Omnivore Compute is said to be pleased.": "mentions",
	} {
		_, err := Parse(1, facts, edition(body), all)
		if (want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}

type fakeLLM struct{ reply string }

func (f *fakeLLM) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	return llm.Response{Content: f.reply, Model: "fake"}, nil
}

func TestAnEditionEveryMorning(t *testing.T) {
	for _, llmOn := range []bool{true, false} {
		t.Run(fmt.Sprintf("llm %v", llmOn), func(t *testing.T) {
			ctx := t.Context()
			conn := dbtest.Open(t)
			now := time.Unix(1_800_000_000, 0)
			round, err := game.CreateRound(ctx, conn, "Courier", 15, 3, "seed", now)
			if err != nil {
				t.Fatal(err)
			}
			for _, key := range npc.Keys() {
				if _, err := npc.Add(ctx, conn, round, key, now); err != nil {
					t.Fatal(err)
				}
			}
			for _, s := range []string{"integrated", "foundry"} {
				if _, err := game.AddBot(ctx, conn, round, "", s, now); err != nil {
					t.Fatal(err)
				}
			}
			if err := game.StartRound(ctx, conn, round, now); err != nil {
				t.Fatal(err)
			}
			queue := &jobs.Queue{DB: conn, Handlers: map[string]jobs.Handler{game.CourierJob: Handler(),
				game.NPCTurnJob: npc.Handler()}, MaxAttempts: 2, Now: func() time.Time { return now }}
			if llmOn {
				queue.LLM = &fakeLLM{reply: `{"headline":"Chips, again","articles":[{"title":"Busy","body":"The usual."}],` +
					`"commentary":"Prices did things.","letter":"Dear Courier, why? — A. Reader"}`}
			}
			if _, err := game.AdvanceRoundWith(ctx, conn, round, 2*96+1, now, queue.Drain); err != nil {
				t.Fatal(err)
			}
			e, days, err := Load(ctx, conn, round, 0)
			if err != nil {
				t.Fatal(err)
			}
			if len(days) != 2 || e == nil || e.Day != 2 {
				t.Fatalf("days %v, edition %+v", days, e)
			}
			if len(e.Facts) == 0 {
				t.Error("an edition without facts")
			}
			if e.Wire == llmOn || llmOn && e.Headline != "Chips, again" {
				t.Errorf("edition %+v", e)
			}
			first, _, err := Load(ctx, conn, round, 1)
			if err != nil || first == nil || first.Day != 1 {
				t.Fatalf("first edition %+v: %v", first, err)
			}
		})
	}
}
