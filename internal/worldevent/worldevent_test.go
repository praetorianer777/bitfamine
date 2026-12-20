package worldevent

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/bitfamine/internal/db/dbtest"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/llm"
)

func world(t *testing.T) *engine.World {
	t.Helper()
	w := engine.NewWorld("seed", 96)
	if _, err := engine.FoundCompany(w, "Steves Silizium", "fab_startup", false); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestDrawStaysInTheCatalog(t *testing.T) {
	w := world(t)
	events := 0
	for day := int64(0); day < 30; day++ {
		w.Tick = day * w.TicksPerDay
		p := Draw(w)
		if p != Draw(w) {
			t.Fatal("the draw is not deterministic")
		}
		if p.Kind == "" {
			continue
		}
		if reason := engine.CheckWorldEvent(w, p.Kind, p.Item, p.Percent, p.Days, p.Follows); reason != "" {
			t.Fatalf("day %d: %+v refused: %s", day, p, reason)
		}
		next, evs := engine.Step(w, []engine.Action{p.Action()})
		for _, e := range evs {
			if e.Kind == "action_rejected" {
				t.Fatalf("rejected %v", e.Payload)
			}
		}
		w = next
		events++
	}
	if events < 10 || events > 25 {
		t.Errorf("%d events in 30 days", events)
	}
}

func TestParseRefusesWhatTheCatalogDoesNot(t *testing.T) {
	w := world(t)
	for reply, want := range map[string]string{
		`{"kind":"none"}`: "",
		`{"kind":"demand_boom","item":"hbm","percent":25,"days":2,"follows":0,"headline":"Model mania","text":"A lab ships a model that eats HBM: demand up 25 % for 2 days."}`: "",
		`{"kind":"demand_boom","item":"hbm","percent":25,"days":2,"follows":0,"headline":"Model mania","text":"Demand up 99 %."}`:                                               "numbers",
		`{"kind":"demand_boom","item":"hbm","percent":25,"days":2,"follows":0,"headline":"Steves Silizium wins","text":"Hooray."}`:                                              "mentions",
		`{"kind":"demand_boom","item":"hbm","percent":25,"days":2,"follows":7,"headline":"x","text":"y"}`:                                                                       "follows",
	} {
		_, err := Parse(w, reply)
		if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", reply, err, want)
		}
	}
}

type fakeLLM struct{ reply string }

func (f *fakeLLM) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	return llm.Response{Content: f.reply, Model: "fake"}, nil
}

func TestTheJobStartsAnEventAfterMidnight(t *testing.T) {
	for _, llmOn := range []bool{true, false} {
		t.Run(fmt.Sprintf("llm %v", llmOn), func(t *testing.T) {
			ctx := t.Context()
			conn := dbtest.Open(t)
			now := time.Unix(1_800_000_000, 0)
			round, err := game.CreateRound(ctx, conn, "Events", 15, 3, "seed-1", now)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := game.AddBot(ctx, conn, round, "", "integrated", now); err != nil {
				t.Fatal(err)
			}
			if err := game.StartRound(ctx, conn, round, now); err != nil {
				t.Fatal(err)
			}
			queue := &jobs.Queue{DB: conn, Handlers: map[string]jobs.Handler{game.WorldEventJob: Handler()},
				MaxAttempts: 2, Now: func() time.Time { return now }}
			if llmOn {
				queue.LLM = &fakeLLM{reply: `{"kind":"supply_disruption","item":"wafer","percent":30,"days":1,"follows":0,` +
					`"headline":"Fab fire","text":"A fire takes 30 % of outside wafers for 1 day."}`}
			}
			if _, err := game.AdvanceRoundWith(ctx, conn, round, 2*96+2, now, queue.Drain); err != nil {
				t.Fatal(err)
			}
			news, err := game.PublicEvents(ctx, conn, round, "world_event", 10)
			if err != nil {
				t.Fatal(err)
			}
			if llmOn {
				// The second midnight the fire still burns, so the LLM's repeat is
				// refused and the draw decides.
				if len(news) == 0 {
					t.Fatal("no world event")
				}
				first := string(news[len(news)-1].Payload)
				if !strings.Contains(first, "Fab fire") || !strings.Contains(first, `"wire":false`) {
					t.Fatalf("news %d: %+v", len(news), news)
				}
			} else {
				for _, n := range news {
					if !strings.Contains(string(n.Payload), `"wire":true`) {
						t.Errorf("fallback event not marked as wire: %s", n.Payload)
					}
				}
			}
			replayed, err := game.Replay(ctx, conn, round)
			if err != nil {
				t.Fatal(err)
			}
			r, _ := game.GetRound(ctx, conn, round)
			stored, _ := game.LoadState(ctx, conn, round, r.CurrentTick)
			if len(replayed.Market.Events) != len(stored.Market.Events) {
				t.Errorf("replay has %d events, stored %d", len(replayed.Market.Events), len(stored.Market.Events))
			}
		})
	}
}
