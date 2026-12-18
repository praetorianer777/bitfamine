package npc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/bitfamine/internal/bot"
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
	for _, p := range personas {
		c := engine.FoundNPC(w, p.Name, p.Capital, p.Inventory, p.Economy)
		c.Persona = p.Key
	}
	return w
}

func plan(t *testing.T, w *engine.World, key string, canSpeak bool) *Turn {
	t.Helper()
	p, _ := Lookup(key)
	for i := range w.Companies {
		if w.Companies[i].Persona == key {
			return Plan(p, w, &w.Companies[i], canSpeak, nil, nil)
		}
	}
	t.Fatalf("no %s", key)
	return nil
}

func TestPlanOffersBoundedOptions(t *testing.T) {
	w := world(t)
	omnivore := plan(t, w, "omnivore", false)
	if len(omnivore.Options) != 2 {
		t.Fatalf("options %+v", omnivore.Options)
	}
	o := omnivore.Options[0]
	if o.Side != "buy" || o.Item != hbm || o.MaxAmount != 1_200 ||
		o.MinPrice != engine.WorldBid(w, hbm) || o.MaxPrice != engine.WorldAsk(w, hbm)*3/2 {
		t.Errorf("hbm option %+v", o)
	}
	lithic := plan(t, w, "lithic", false)
	if len(lithic.Options) != 1 || lithic.Options[0].Side != "sell" || lithic.Options[0].MaxAmount != 1_500 {
		t.Errorf("lithic options %+v", lithic.Options)
	}

	broke := plan(t, w, "synthmind", false)
	broke.Company.Capital = 100
	if again := Plan(broke.Persona, w, broke.Company, false, nil, nil); len(again.Options) != 0 {
		t.Errorf("a broke NPC may still buy: %+v", again.Options)
	}
}

func TestDefaultPolicy(t *testing.T) {
	w := world(t)
	omnivore := plan(t, w, "omnivore", true)
	omnivore.Company.Add(hbm, 1_500)
	choice := omnivore.Default()
	if choice.Side != "buy" || choice.Item != server || choice.Amount != 3_000 ||
		choice.Price != engine.WorldAsk(w, server) || !choice.Wire || choice.Statement == "" {
		t.Errorf("omnivore with plenty of HBM: %+v", choice)
	}
	lithic := plan(t, w, "lithic", false)
	choice = lithic.Default()
	if choice.Side != "sell" || choice.Amount != 1_500 || choice.Price != engine.WorldAsk(w, wafer)*97/100 || choice.Statement != "" {
		t.Errorf("lithic: %+v", choice)
	}
	schema := lithic.Schema()
	reply := fmt.Sprintf(`{"action":"sell","item":"wafer","amount":%d,"price":%s}`, choice.Amount, cr(choice.Price))
	if err := llm.Validate(schema, decode(t, reply)); err != nil {
		t.Errorf("the default choice does not fit the schema: %v", err)
	}
}

func decode(t *testing.T, s string) any {
	t.Helper()
	var v any
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestParse(t *testing.T) {
	w := world(t)
	turn := plan(t, w, "omnivore", true)
	turn.Memory = []string{"day 1: bought 300 HBM from Steves Silizium at 25.00 cr on average"}
	turn.Names = append(turn.Names, "Steves Silizium")
	ask := cr(engine.WorldAsk(w, hbm))

	choice, err := turn.Parse(`{"action":"buy","item":"hbm","amount":900,"price":` + ask +
		`,"statement":"We buy 900 HBM at ` + ask + ` cr. Thanks, Steves Silizium, for the 300."}`)
	if err != nil || choice.Side != "buy" || choice.Item != hbm || choice.Amount != 900 ||
		choice.Price != engine.WorldAsk(w, hbm) || choice.Statement == "" {
		t.Errorf("valid reply: %+v, %v", choice, err)
	}

	choice, err = turn.Parse(`{"action":"buy","item":"hbm","amount":900,"price":` + ask + `,"statement":"With 150000 cr we buy it all."}`)
	if !errors.Is(err, ErrStatement) || choice.Amount != 900 || choice.Statement != "" {
		t.Errorf("leaked capital: %+v, %v", choice, err)
	}
	choice, err = turn.Parse(`{"action":"wait","statement":"Lithic Fabrication Co. is too slow."}`)
	if !errors.Is(err, ErrStatement) || choice.Side != "" {
		t.Errorf("named another NPC: %+v, %v", choice, err)
	}
	if _, err := turn.Parse(`{"action":"buy","item":"hbm","amount":99999,"price":` + ask + `,"statement":"x"}`); err == nil || errors.Is(err, ErrStatement) {
		t.Errorf("amount out of bounds: %v", err)
	}
	if _, err := turn.Parse(`{"action":"sell","item":"hbm","amount":1,"price":1,"statement":"x"}`); err == nil {
		t.Error("an option the NPC does not have was accepted")
	}
	turn.LastStatement = "Patience is our moat."
	if choice, err := turn.Parse(`{"action":"wait","statement":"patience is our MOAT!"}`); !errors.Is(err, ErrStatement) || choice.Statement != "" {
		t.Errorf("a repeated statement was accepted: %+v, %v", choice, err)
	}
	if _, err := turn.Parse(`{"action":"wait"}`); err == nil {
		t.Error("a missing statement was accepted although the NPC may speak")
	}
}

func TestActionsReplaceOrdersAndRespectBudget(t *testing.T) {
	w := world(t)
	turn := plan(t, w, "omnivore", true)
	id := turn.Company.ID
	w, _ = engine.Step(w, []engine.Action{{CompanyID: id, Kind: "place_order", Params: engine.Params{
		"item": hbm, "side": "buy", "price": 100, "amount": 50}}})
	turn = plan(t, w, "omnivore", true)
	turn.Company.Capital = 10_000 * engine.Credit
	actions := turn.Actions(Choice{Side: "buy", Item: hbm, Amount: 1_200, Price: 3_000, Statement: "More."})
	if len(actions) != 3 || actions[0].Kind != "cancel_order" || actions[1].Kind != "place_order" || actions[2].Kind != "announce" {
		t.Fatalf("actions %+v", actions)
	}
	if amount := actions[1].Params["amount"].(int64); amount != (10_000*engine.Credit+50*100)/3_000 {
		t.Errorf("amount %d is not capped by the budget", amount)
	}
	next, events := engine.Step(w, actions)
	for _, e := range events {
		if e.Kind == "action_rejected" {
			t.Errorf("rejected: %v", e.Payload)
		}
	}
	if len(next.Market.Orders) != 1 {
		t.Errorf("orders %+v", next.Market.Orders)
	}
}

func TestDefaultPolicyKeepsTheMarketGoing(t *testing.T) {
	w := world(t)
	w.Companies[0].Strategy = "integrated"
	rejected := 0
	for range 10 * w.TicksPerDay {
		actions := append(bot.Decide(w), Decide(w)...)
		var events []engine.Event
		w, events = engine.Step(w, actions)
		for _, e := range events {
			if e.Kind == "action_rejected" && w.Company(e.CompanyID).IsNPC {
				rejected++
				t.Logf("rejected %v", e.Payload)
			}
		}
	}
	if rejected > 0 {
		t.Errorf("%d NPC actions rejected", rejected)
	}
	omnivore := plan(t, w, "omnivore", false).Company
	// Nobody here needs wafers, so Lithic may sit on its output; the server
	// DRAM that Bitlocker dumps is what Omnivore buys.
	if omnivore.Stats.Trades == 0 || plan(t, w, "bitlocker", false).Company.Stats.Trades == 0 {
		t.Error("NPCs did not trade")
	}
	if omnivore.Capital < 0 {
		t.Errorf("omnivore overdrawn: %d", omnivore.Capital)
	}
}

type fakeLLM struct {
	reply func(req llm.Request) string
	calls int
}

func (f *fakeLLM) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	f.calls++
	return llm.Response{Content: f.reply(req), Model: "fake"}, nil
}

func TestRoundWithNPCs(t *testing.T) {
	for _, llmOn := range []bool{true, false} {
		t.Run(fmt.Sprintf("llm %v", llmOn), func(t *testing.T) {
			ctx := t.Context()
			conn := dbtest.Open(t)
			now := time.Unix(1_800_000_000, 0)
			round, err := game.CreateRound(ctx, conn, "NPC round", 15, 3, "seed", now)
			if err != nil {
				t.Fatal(err)
			}
			for _, key := range Keys() {
				if _, err := Add(ctx, conn, round, key, now); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := Add(ctx, conn, round, "omnivore", now); !game.IsRefusal(err) {
				t.Errorf("added omnivore twice: %v", err)
			}
			if _, err := game.AddBot(ctx, conn, round, "", "integrated", now); err != nil {
				t.Fatal(err)
			}
			if err := game.StartRound(ctx, conn, round, now); err != nil {
				t.Fatal(err)
			}
			model := &fakeLLM{reply: func(req llm.Request) string {
				if !strings.Contains(req.Messages[0].Content, "public statement") {
					return `{"action":"wait"}`
				}
				if strings.Contains(req.Messages[1].Content, "buy HBM") {
					return `{"action":"wait","statement":"Patience is our moat."}`
				}
				return `{"action":"wait","statement":"We say 12345 things."}`
			}}
			queue := &jobs.Queue{DB: conn, Handlers: map[string]jobs.Handler{game.NPCTurnJob: Handler()}, MaxAttempts: 2,
				Now: func() time.Time { return now }}
			if llmOn {
				queue.LLM = model
			}
			if _, err := game.AdvanceRoundWith(ctx, conn, round, 96, now, queue.Drain); err != nil {
				t.Fatal(err)
			}

			var jobsByStatus = map[string]int{}
			rows, _ := conn.Query("SELECT status, count(*) FROM llm_job GROUP BY status")
			for rows.Next() {
				var s string
				var n int
				rows.Scan(&s, &n)
				jobsByStatus[s] = n
			}
			rows.Close()
			statements, err := game.PublicEvents(ctx, conn, round, "statement", 50)
			if err != nil {
				t.Fatal(err)
			}
			var linked int
			conn.QueryRow("SELECT count(*) FROM game_action WHERE job_id IS NOT NULL AND applied_tick IS NOT NULL").Scan(&linked)

			if llmOn {
				if jobsByStatus["done"] != 4*game.NPCTurnsPerDay || jobsByStatus["fallback"] != 0 {
					t.Errorf("jobs %v", jobsByStatus)
				}
				var rejected int
				conn.QueryRow("SELECT count(*) FROM llm_call WHERE rejected LIKE 'statement: numbers%'").Scan(&rejected)
				if rejected == 0 {
					t.Error("the ungrounded statement was not rejected")
				}
				for _, s := range statements {
					if strings.Contains(string(s.Payload), "12345") {
						t.Errorf("ungrounded statement published: %s", s.Payload)
					}
				}
				if !strings.Contains(string(statements[len(statements)-1].Payload), "Patience is our moat.") {
					t.Errorf("first statement %s", statements[len(statements)-1].Payload)
				}
			} else {
				if jobsByStatus["fallback"] != 4*game.NPCTurnsPerDay {
					t.Errorf("jobs %v", jobsByStatus)
				}
				for _, s := range statements {
					if !strings.Contains(string(s.Payload), `"wire":true`) {
						t.Errorf("a fallback statement is not marked as wire: %s", s.Payload)
					}
				}
				if linked == 0 {
					t.Error("no NPC orders were placed by the default policy")
				}
			}
			// The fake repeats itself, which the LLM run filters out.
			if len(statements) == 0 || len(statements) > 4*3 {
				t.Errorf("%d statements in a day, want some but at most two per NPC", len(statements))
			}

			replayed, err := game.Replay(ctx, conn, round)
			if err != nil {
				t.Fatal(err)
			}
			r, _ := game.GetRound(ctx, conn, round)
			stored, _ := game.LoadState(ctx, conn, round, r.CurrentTick)
			a, _ := json.Marshal(replayed)
			b, _ := json.Marshal(stored)
			if string(a) != string(b) {
				t.Error("the replay differs from the stored state")
			}
		})
	}
}
