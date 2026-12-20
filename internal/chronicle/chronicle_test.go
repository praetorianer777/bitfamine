package chronicle

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/bitfamine/internal/courier"
	"github.com/praetorianer777/bitfamine/internal/db/dbtest"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/llm"
)

type fakeLLM struct{ reply func(req llm.Request) string }

func (f *fakeLLM) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	return llm.Response{Content: f.reply(req), Model: "fake"}, nil
}

func TestAChronicleWhenTheRoundEnds(t *testing.T) {
	for _, llmOn := range []bool{true, false} {
		t.Run(fmt.Sprintf("llm %v", llmOn), func(t *testing.T) {
			ctx := t.Context()
			conn := dbtest.Open(t)
			now := time.Unix(1_800_000_000, 0)
			round, err := game.CreateRound(ctx, conn, "Short round", 60, 2, "seed", now)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range []string{"integrated", "foundry"} {
				if _, err := game.AddBot(ctx, conn, round, "", s, now); err != nil {
					t.Fatal(err)
				}
			}
			if err := game.StartRound(ctx, conn, round, now); err != nil {
				t.Fatal(err)
			}
			queue := &jobs.Queue{DB: conn, MaxAttempts: 2, Now: func() time.Time { return now },
				Handlers: map[string]jobs.Handler{game.CourierJob: courier.Handler(), game.ChronicleJob: Handler()}}
			if llmOn {
				queue.LLM = &fakeLLM{reply: func(req llm.Request) string {
					if strings.Contains(req.Messages[0].Content, "chronicle") {
						return `{"title":"Two days of chips","paragraphs":["It began.","It went on.","integrated bot 1 won."]}`
					}
					return `{"headline":"Chips","articles":[{"title":"t","body":"b"}],"commentary":"c","letter":"l"}`
				}}
			}
			if _, err := game.AdvanceRoundWith(ctx, conn, round, 48, now, queue.Drain); err != nil {
				t.Fatal(err)
			}
			if err := queue.Drain(ctx); err != nil {
				t.Fatal(err)
			}
			c, err := Load(ctx, conn, round)
			if err != nil || c == nil {
				t.Fatalf("chronicle %v: %v", c, err)
			}
			if len(c.Standings) != 2 || c.Days != 2 || len(c.Story) != 2 {
				t.Errorf("chronicle %+v", c)
			}
			if c.Wire == llmOn || llmOn && c.Title != "Two days of chips" {
				t.Errorf("chronicle %+v", c)
			}
		})
	}
}
