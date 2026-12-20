package advisor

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
)

func TestHintsComeFromTheCompanyItself(t *testing.T) {
	w := engine.NewWorld("seed", 96)
	c, err := engine.FoundCompany(w, "Steves Silizium", "module_assembler", false)
	if err != nil {
		t.Fatal(err)
	}
	before := w.Clone()
	c.Capital = 10 * engine.Credit
	for i := range c.Buildings {
		if c.Buildings[i].Kind == "assembly_line" {
			c.Buildings[i].IdleReason = "no_chips"
		}
	}
	n := Compute(w, before, c.ID)
	if len(n.Hints) != 2 || n.Hints[0].Kind != "cash_short" || n.Hints[1].Kind != "idle" || n.Hints[1].Reason != "no_chips" {
		t.Errorf("hints %+v", n.Hints)
	}
	if n.Summary.Capital != 10*engine.Credit || n.Summary.CapitalBefore == n.Summary.Capital {
		t.Errorf("summary %+v", n.Summary)
	}
	if _, err := Parse(n, `{"text":"Sir, we hold 99999 cr."}`, []string{c.Name}, c.Name); err == nil {
		t.Error("an invented number passed")
	}
	if _, err := Parse(n, `{"text":"Sir, the lines want chips and the bills want money."}`, []string{c.Name}, c.Name); err != nil {
		t.Error(err)
	}
}

type fakeLLM struct{}

func (fakeLLM) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	return llm.Response{Content: `{"text":"Another day, sir."}`, Model: "fake"}, nil
}

func TestEveryPlayerGetsANote(t *testing.T) {
	for _, llmOn := range []bool{true, false} {
		t.Run(fmt.Sprintf("llm %v", llmOn), func(t *testing.T) {
			ctx := t.Context()
			conn := dbtest.Open(t)
			now := time.Unix(1_800_000_000, 0)
			token, err := auth.CreateInvite(ctx, conn, auth.InviteOptions{}, now)
			if err != nil {
				t.Fatal(err)
			}
			a, err := auth.RedeemInvite(ctx, conn, token, "steve", "correct horse battery", now)
			if err != nil {
				t.Fatal(err)
			}
			round, err := game.CreateRound(ctx, conn, "Advice", 15, 3, "seed", now)
			if err != nil {
				t.Fatal(err)
			}
			player, err := game.JoinRound(ctx, conn, round, a.ID, "Steves Silizium", "fab_startup", now)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := game.AddBot(ctx, conn, round, "", "foundry", now); err != nil {
				t.Fatal(err)
			}
			if err := game.StartRound(ctx, conn, round, now); err != nil {
				t.Fatal(err)
			}
			queue := &jobs.Queue{DB: conn, MaxAttempts: 2, Now: func() time.Time { return now },
				Handlers: map[string]jobs.Handler{game.AdvisorJob: Handler()}}
			if llmOn {
				queue.LLM = fakeLLM{}
			}
			if _, err := game.AdvanceRoundWith(ctx, conn, round, 96+60, now, queue.Drain); err != nil {
				t.Fatal(err)
			}
			n, err := Latest(ctx, conn, round, player)
			if err != nil || n == nil {
				t.Fatalf("note %v: %v", n, err)
			}
			if n.Day != 1 || n.Wire == llmOn || llmOn && !strings.Contains(n.Text, "sir") {
				t.Errorf("note %+v", n)
			}
			var bots int
			conn.QueryRow("SELECT count(*) FROM llm_job WHERE kind = ?", game.AdvisorJob).Scan(&bots)
			if bots != 1 {
				t.Errorf("%d advisor jobs, want one for the human player", bots)
			}
		})
	}
}
