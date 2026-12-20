package game

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/praetorianer777/bitfamine/internal/db"
	"github.com/praetorianer777/bitfamine/internal/engine"
)

// NegotiationOffer is one offer in a negotiation thread.
type NegotiationOffer struct {
	ID      int64        `json:"id"`
	Tick    int64        `json:"tick"`
	From    int64        `json:"from"`
	To      int64        `json:"to"`
	Terms   engine.Terms `json:"terms"`
	Message string       `json:"message,omitempty"`
}

// Negotiation is a thread of offers and counter-offers between two
// companies, and how it ended: accepted, rejected, withdrawn, expired, or
// open while the last offer still stands.
type Negotiation struct {
	Thread  int64              `json:"thread"`
	Offers  []NegotiationOffer `json:"offers"`
	Outcome string             `json:"outcome"`
}

var outcomes = map[string]string{
	"accept_offer_done":   "accepted",
	"reject_offer_done":   "rejected",
	"withdraw_offer_done": "withdrawn",
	"offer_expired":       "expired",
}

// Negotiations returns the round's negotiation threads in which at least one
// message was written, in the order they began. They are published once the
// round is over (docs/CONCEPT.md §10).
func Negotiations(ctx context.Context, q db.Querier, roundID int64) ([]Negotiation, error) {
	rows, err := q.QueryContext(ctx, `SELECT tick, kind, payload_json FROM game_event
		WHERE round_id = ? AND kind IN ('offer_contract_done', 'accept_offer_done', 'reject_offer_done',
			'withdraw_offer_done', 'offer_expired') ORDER BY id`, roundID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	threads := map[int64]*Negotiation{}
	threadOf := map[int64]int64{}
	var order []int64
	for rows.Next() {
		var tick int64
		var kind string
		var data []byte
		if err := rows.Scan(&tick, &kind, &data); err != nil {
			return nil, err
		}
		var p struct {
			OfferID int64        `json:"offer_id"`
			Thread  int64        `json:"thread"`
			From    int64        `json:"from"`
			Terms   engine.Terms `json:"terms"`
			Message string       `json:"message"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return nil, err
		}
		if kind != "offer_contract_done" {
			if n := threads[threadOf[p.OfferID]]; n != nil && n.Offers[len(n.Offers)-1].ID == p.OfferID {
				n.Outcome = outcomes[kind]
			}
			continue
		}
		n := threads[p.Thread]
		if n == nil {
			n = &Negotiation{Thread: p.Thread, Offers: []NegotiationOffer{}}
			threads[p.Thread] = n
			order = append(order, p.Thread)
		}
		threadOf[p.OfferID] = p.Thread
		n.Offers = append(n.Offers, NegotiationOffer{ID: p.OfferID, Tick: tick, From: p.From,
			To: p.Terms.Other(p.From), Terms: p.Terms, Message: p.Message})
		n.Outcome = "open"
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []Negotiation{}
	for _, id := range order {
		n := threads[id]
		if slices.ContainsFunc(n.Offers, func(o NegotiationOffer) bool { return o.Message != "" }) {
			out = append(out, *n)
		}
	}
	return out, nil
}
