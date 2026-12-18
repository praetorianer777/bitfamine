package negotiate

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/bitfamine/internal/db/dbtest"
	"github.com/praetorianer777/bitfamine/internal/deal"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/llm"
	"github.com/praetorianer777/bitfamine/internal/npc"
)

type fakeLLM struct {
	reply    func(req llm.Request) string
	requests []llm.Request
}

func (f *fakeLLM) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	f.requests = append(f.requests, req)
	return llm.Response{Content: f.reply(req), Model: "fake"}, nil
}

func TestNegotiationWithAnNPC(t *testing.T) {
	for _, mode := range []string{"llm", "rule"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			conn := dbtest.Open(t)
			now := time.Unix(1_800_000_000, 0)
			round, err := game.CreateRound(ctx, conn, "Deals", 15, 3, "seed", now)
			if err != nil {
				t.Fatal(err)
			}
			lithic, err := npc.Add(ctx, conn, round, "lithic", now)
			if err != nil {
				t.Fatal(err)
			}
			res, err := conn.Exec("INSERT INTO account (login, password_hash, created_at) VALUES ('steve', 'x', 0)")
			if err != nil {
				t.Fatal(err)
			}
			account, _ := res.LastInsertId()
			buyer, err := game.JoinRound(ctx, conn, round, account, "Buyer", "fab_startup", now)
			if err != nil {
				t.Fatal(err)
			}
			if err := game.StartRound(ctx, conn, round, now); err != nil {
				t.Fatal(err)
			}
			model := &fakeLLM{reply: func(req llm.Request) string {
				if strings.Contains(req.Messages[1].Content, "round 1 ") {
					return `{"decision":"counter","message":"Lithic values stability.","terms":{"units_per_day":200,"days":4,` +
						`"start_in_days":0,"price":40,"prepay_percent":10,"penalty_per_unit":2,"breach_after":2,"exit_fee":100}}`
				}
				return `{"decision":"accept","message":"Agreed."}`
			}}
			queue := &jobs.Queue{DB: conn, Handlers: map[string]jobs.Handler{game.OfferAnswerJob: Handler(Parties)},
				MaxAttempts: 2, Now: func() time.Time { return now }}
			if mode == "llm" {
				queue.LLM = model
			}
			lowball := engine.Params{"to": lithic, "side": "buy", "item": engine.Wafer, "units_per_day": 300, "days": 4,
				"start_in_days": 0, "price": 500, "prepay_bps": 1_000, "penalty_per_unit": 100, "breach_after": 2, "exit_fee": 0}
			if _, err := game.SubmitAction(ctx, conn, round, buyer, "offer_contract", lowball, now); err != nil {
				t.Fatal(err)
			}
			if _, err := game.AdvanceRoundWith(ctx, conn, round, 3, now, queue.Drain); err != nil {
				t.Fatal(err)
			}
			r, _ := game.GetRound(ctx, conn, round)
			w, _ := game.LoadState(ctx, conn, round, r.CurrentTick)
			if len(w.Offers) != 1 || w.Offers[0].From != lithic || w.Offers[0].Round != 2 {
				t.Fatalf("offers after Lithic's answer: %+v", w.Offers)
			}
			counter := w.Offers[0].Terms
			limits, _ := deal.ForNPC(w, mustPersona(t).Deal(), w.Company(lithic), w.Company(buyer)).Find(engine.Wafer, "sell")
			if counter.Price < limits.Price*97/100 || counter.UnitsPerDay > limits.MaxUnitsPerDay || counter.Seller != lithic {
				t.Fatalf("counter %+v outside %+v", counter, limits)
			}
			if mode == "llm" {
				if w.Offers[0].Message != "Lithic values stability." || counter.Price != 4_000 {
					t.Errorf("counter %+v %q", counter, w.Offers[0].Message)
				}
				if !strings.Contains(model.requests[0].Messages[0].Content, "Lithic Fabrication Co.") {
					t.Error("the prompt does not speak for Lithic")
				}
			}

			accept := engine.Params{"offer_id": w.Offers[0].ID}
			if _, err := game.SubmitAction(ctx, conn, round, buyer, "accept_offer", accept, now); err != nil {
				t.Fatal(err)
			}
			if _, err := game.AdvanceRoundWith(ctx, conn, round, 2, now, queue.Drain); err != nil {
				t.Fatal(err)
			}
			r, _ = game.GetRound(ctx, conn, round)
			w, _ = game.LoadState(ctx, conn, round, r.CurrentTick)
			if len(w.Contracts) != 1 || w.Contracts[0].Status != engine.ContractActive || w.Contracts[0].Terms.Buyer != buyer {
				t.Fatalf("contracts %+v", w.Contracts)
			}

			if _, err := game.AdvanceRoundWith(ctx, conn, round, 96, now, queue.Drain); err != nil {
				t.Fatal(err)
			}
			r, _ = game.GetRound(ctx, conn, round)
			w, _ = game.LoadState(ctx, conn, round, r.CurrentTick)
			if k := w.Contracts[0]; k.Deliveries != 1 || k.Delivered != k.Terms.UnitsPerDay {
				t.Fatalf("after the first midnight %+v", k)
			}

			replayed, err := game.Replay(ctx, conn, round)
			if err != nil {
				t.Fatal(err)
			}
			a, _ := json.Marshal(replayed)
			b, _ := json.Marshal(w)
			if string(a) != string(b) {
				t.Error("the replay differs from the stored state")
			}
		})
	}
}

func mustPersona(t *testing.T) npc.Persona {
	p, ok := npc.Lookup("lithic")
	if !ok {
		t.Fatal("no lithic")
	}
	return p
}
