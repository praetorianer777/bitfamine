package npc

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/praetorianer777/bitfamine/internal/deal"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
)

// Handler runs NPC turns from the job queue: with the LLM when it is on and
// answers in time, with the default policy otherwise.
func Handler() jobs.Handler {
	return jobs.Handler{Run: run, Fallback: fallback}
}

// Add adds the persona's corporation to an open round.
func Add(ctx context.Context, conn *sql.DB, roundID int64, key string, now time.Time) (int64, error) {
	p, ok := Lookup(key)
	if !ok {
		return 0, &game.Error{Code: "invalid_persona"}
	}
	return game.AddNPC(ctx, conn, roundID, game.NPC{
		Name: p.Name, Persona: p.Key, Capital: p.Capital, Inventory: p.Inventory, Economy: p.Economy,
	}, now)
}

func run(ctx context.Context, env *jobs.Env, job jobs.Job) error {
	t, err := prepare(ctx, env.DB(), job)
	if err != nil || t == nil {
		return err
	}
	call, err := env.Chat(ctx, t.Request())
	if err != nil {
		return err
	}
	choice, err := t.Parse(call.Response.Content)
	if err != nil {
		if rerr := env.Reject(ctx, call, err.Error()); rerr != nil {
			return rerr
		}
		if !errors.Is(err, ErrStatement) {
			return err
		}
	}
	return game.QueueNPCActions(ctx, env.DB(), job.RoundID, t.Company.ID, job.ID, t.Actions(choice), time.Now())
}

func fallback(ctx context.Context, conn *sql.DB, job jobs.Job) error {
	t, err := prepare(ctx, conn, job)
	if err != nil || t == nil {
		return err
	}
	return game.QueueNPCActions(ctx, conn, job.RoundID, t.Company.ID, job.ID, t.Actions(t.Default()), time.Now())
}

// prepare plans the turn from the round's current state. It returns nil
// when there is nothing to decide: the round stopped or the NPC is gone.
func prepare(ctx context.Context, conn *sql.DB, job jobs.Job) (*Turn, error) {
	r, err := game.GetRound(ctx, conn, job.RoundID)
	if err != nil || r == nil || r.Status != "running" {
		return nil, err
	}
	w, err := game.LoadState(ctx, conn, r.ID, r.CurrentTick)
	if err != nil {
		return nil, err
	}
	c := w.Company(job.SubjectID)
	if c == nil || !c.IsNPC {
		return nil, nil
	}
	p, ok := Lookup(c.Persona)
	if !ok {
		return nil, nil
	}
	last, err := game.LastEventTick(ctx, conn, r.ID, c.ID, "statement")
	if err != nil {
		return nil, err
	}
	canSpeak := last < 0 || w.Tick-last >= w.TicksPerDay/2
	events, err := game.EventsFor(ctx, conn, r.ID, c.ID, false, 40)
	if err != nil {
		return nil, err
	}
	memory, names, said := remember(w, events)
	t := Plan(p, w, c, canSpeak, memory, names)
	t.LastStatement = said
	offered, err := game.LastEventTick(ctx, conn, r.ID, c.ID, "offer_contract_done")
	if err != nil {
		return nil, err
	}
	if offered < 0 || w.Tick-offered >= w.TicksPerDay {
		t.Propose()
	}
	return t, nil
}

// remember sums up the NPC's recent trades and its last statement, newest
// first, and returns the names of the companies it traded with and the last
// statement itself.
func remember(w *engine.World, events []game.StoredEvent) (memory, names []string, said string) {
	type key struct {
		side, item, other string
		day               int64
	}
	type sum struct{ amount, value int64 }
	var order []key
	sums := map[key]*sum{}
	for _, e := range events {
		day := e.Tick/w.TicksPerDay + 1
		switch e.Kind {
		case "order_filled":
			var p struct {
				Side, Item    string
				Amount, Price int64
				Counterparty  *int64
			}
			if json.Unmarshal(e.Payload, &p) != nil {
				continue
			}
			other := "the world market"
			if p.Counterparty != nil {
				if c := w.Company(*p.Counterparty); c != nil {
					other = c.Name
					if !slices.Contains(names, other) {
						names = append(names, other)
					}
				}
			}
			k := key{p.Side, p.Item, other, day}
			if sums[k] == nil {
				sums[k] = &sum{}
				order = append(order, k)
			}
			sums[k].amount += p.Amount
			sums[k].value += p.Amount * p.Price
		case "statement":
			var p struct{ Text string }
			if said != "" || json.Unmarshal(e.Payload, &p) != nil {
				continue
			}
			said = p.Text
			memory = append(memory, fmt.Sprintf("day %d: you said %q", day, p.Text))
		}
	}
	for _, k := range order[:min(len(order), 6)] {
		s := sums[k]
		verb, prep := "bought", "from"
		if k.side == "sell" {
			verb, prep = "sold", "to"
		}
		memory = append(memory, fmt.Sprintf("day %d: %s %d %s %s %s at %s cr on average",
			k.day, verb, s.amount, deal.ItemName(k.item), prep, k.other, cr(s.value/s.amount)))
	}
	return memory, names, said
}
