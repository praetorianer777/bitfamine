// Package negotiate answers contract offers to NPC corporations and LLM
// players as jobs: with the LLM when it is on and answers in time, by the
// rule of package deal otherwise.
package negotiate

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/praetorianer777/bitfamine/internal/deal"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/npc"
)

// RuleRounds is the last round of a thread in which the rule still counters.
const RuleRounds = npc.RuleRounds

// Resolver tells whom the company is for the LLM and the envelope it
// negotiates within against partner; ok is false for companies this package
// does not answer for.
type Resolver func(w *engine.World, me, partner *engine.Company) (who string, env deal.Envelope, ok bool)

func Handler(resolve Resolver) jobs.Handler {
	return jobs.Handler{
		Run: func(ctx context.Context, env *jobs.Env, job jobs.Job) error {
			t, err := prepare(ctx, env.DB(), job, resolve)
			if err != nil || t == nil {
				return err
			}
			if t.Limits.Item == "" || !deal.Signable(t.World, t.Offer.Terms) {
				return queue(ctx, env.DB(), job, t, deal.Decision{Kind: "reject"})
			}
			call, err := env.Chat(ctx, t.Request())
			if err != nil {
				return err
			}
			d, err := t.Parse(call.Response.Content)
			if err != nil {
				if rerr := env.Reject(ctx, call, err.Error()); rerr != nil {
					return rerr
				}
				return err
			}
			return queue(ctx, env.DB(), job, t, d)
		},
		Fallback: func(ctx context.Context, conn *sql.DB, job jobs.Job) error {
			t, err := prepare(ctx, conn, job, resolve)
			if err != nil || t == nil {
				return err
			}
			env := deal.Envelope{}
			if t.Limits.Item != "" {
				env = append(env, t.Limits)
			}
			return queue(ctx, conn, job, t, deal.Answer(t.World, t.Offer, t.Me.ID, env, RuleRounds))
		},
	}
}

func queue(ctx context.Context, conn *sql.DB, job jobs.Job, t *deal.Talk, d deal.Decision) error {
	return game.QueueNPCActions(ctx, conn, job.RoundID, t.Me.ID, job.ID, deal.Actions(t.Offer, t.Me.ID, d), time.Now())
}

// prepare loads the offer. It returns nil when there is nothing to answer:
// the round stopped, or the offer was withdrawn, answered or expired.
func prepare(ctx context.Context, conn *sql.DB, job jobs.Job, resolve Resolver) (*deal.Talk, error) {
	var payload struct {
		OfferID int64 `json:"offer_id"`
	}
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return nil, err
	}
	r, err := game.GetRound(ctx, conn, job.RoundID)
	if err != nil || r == nil || r.Status != "running" {
		return nil, err
	}
	w, err := game.LoadState(ctx, conn, r.ID, r.CurrentTick)
	if err != nil {
		return nil, err
	}
	o := w.Offer(payload.OfferID)
	if o == nil || o.To != job.SubjectID {
		return nil, nil
	}
	me, partner := w.Company(o.To), w.Company(o.From)
	who, env, ok := resolve(w, me, partner)
	if !ok {
		return nil, nil
	}
	limits, _ := env.Find(o.Terms.Item, deal.Side(o.Terms, me.ID))
	history, last, err := history(ctx, conn, r.ID, w, me.ID, *o)
	if err != nil {
		return nil, err
	}
	return &deal.Talk{World: w, Me: me, Offer: *o, Limits: limits, Who: who, History: history, Last: last}, nil
}

// history describes the earlier offers of the thread, oldest first, and
// returns the latest terms company me offered in it.
func history(ctx context.Context, conn *sql.DB, roundID int64, w *engine.World, me int64, current engine.Offer) ([]string, *engine.Terms, error) {
	events, err := game.EventsFor(ctx, conn, roundID, me, false, 60)
	if err != nil {
		return nil, nil, err
	}
	var lines []string
	var last *engine.Terms
	for _, e := range events {
		if e.Kind != "offer_received" && e.Kind != "offer_contract_done" {
			continue
		}
		var p struct {
			OfferID int64        `json:"offer_id"`
			Thread  int64        `json:"thread"`
			From    int64        `json:"from"`
			Terms   engine.Terms `json:"terms"`
			Message string       `json:"message"`
		}
		if json.Unmarshal(e.Payload, &p) != nil || p.Thread != current.Thread || p.OfferID == current.ID {
			continue
		}
		who := "You"
		if p.From == me && last == nil {
			last = &p.Terms
		}
		if p.From != me {
			if c := w.Company(p.From); c != nil {
				who = c.Name
			}
		}
		line := fmt.Sprintf("%s offered: %s", who, deal.Describe(w, p.Terms))
		if p.Message != "" {
			line += fmt.Sprintf(` and said <<<%s>>>`, p.Message)
		}
		lines = append([]string{line}, lines...)
	}
	return lines, last, nil
}

// Parties says who answers offers through the LLM: NPC corporations in
// character, within their persona's envelope, and LLM players for their own
// company.
func Parties(w *engine.World, me, partner *engine.Company) (string, deal.Envelope, bool) {
	if me.IsNPC {
		p, ok := npc.Lookup(me.Persona)
		if !ok {
			return "", nil, false
		}
		who := fmt.Sprintf("You speak for %s, an NPC corporation. Personality: %s Goal: %s", p.Name, p.Personality, p.Goal)
		return who, deal.ForNPC(w, p.Deal(), me, partner), true
	}
	if me.Strategy == game.LLMStrategy {
		who := fmt.Sprintf("You run %s, a company that competes with people and bots to score the most points "+
			"by company value, market share and reputation.", me.Name)
		return who, deal.ForCompany(w, me, partner), true
	}
	return "", nil, false
}
