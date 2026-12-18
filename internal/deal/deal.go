// Package deal answers contract offers (docs/ECONOMY.md §7) for companies that
// no person plays: bots by rule, NPC corporations and LLM players through the
// LLM.
//
// Every answer stays within the company's envelope, the terms it can live with
// for one item and side. The rule accepts what lies within, counters halfway
// toward its ideal and gives up after a few rounds; the LLM can only express
// terms within the envelope, because the schema bounds them. Either way the
// answer becomes ordinary actions, which the engine checks like a person's.
package deal

import (
	"fmt"

	"github.com/praetorianer777/bitfamine/internal/engine"
)

// Limits are the terms a company accepts for one item and side. Money is in
// cents.
type Limits struct {
	Item string
	// Side is the company's own side: "sell" or "buy".
	Side string
	// Price is the least it sells for or the most it pays; Ideal is where it
	// would like to end up.
	Price, Ideal   int64
	MaxUnitsPerDay int64
	MaxDays        int64
	// MinPenaltyPerUnit is what a buyer demands for missing units; a seller
	// accepts at most MaxPenaltyPerUnit.
	MinPenaltyPerUnit, MaxPenaltyPerUnit int64
	// A buyer prepays at most MaxPrepayBPS; a seller wants at least MinPrepayBPS.
	MinPrepayBPS, MaxPrepayBPS int64
	// MaxExitBPS caps the exit fee as a share of the total value.
	MaxExitBPS int64
	// MaxValue caps the total value, all deliveries at the price: a buyer's
	// budget, or for an offer to a player company what that company can
	// likely afford. 0 means no cap.
	MaxValue int64
}

type Envelope []Limits

func (e Envelope) Find(item, side string) (Limits, bool) {
	for _, l := range e {
		if l.Item == item && l.Side == side {
			return l, true
		}
	}
	return Limits{}, false
}

// Side is the company's side in the terms.
func Side(t engine.Terms, companyID int64) string {
	if t.Seller == companyID {
		return "sell"
	}
	return "buy"
}

// Fits says why the terms lie outside the limits, or "" if they fit.
func (l Limits) Fits(t engine.Terms) string {
	switch {
	case l.Side == "sell" && t.Price < l.Price:
		return "price too low"
	case l.Side == "buy" && t.Price > l.Price:
		return "price too high"
	case t.UnitsPerDay > l.MaxUnitsPerDay:
		return "too many units per day"
	case t.Days > l.MaxDays:
		return "runs too long"
	case l.Side == "buy" && t.PenaltyPerUnit < l.MinPenaltyPerUnit:
		return "penalty too low"
	case l.Side == "sell" && t.PenaltyPerUnit > l.MaxPenaltyPerUnit:
		return "penalty too high"
	case l.Side == "buy" && t.PrepayBPS > l.MaxPrepayBPS:
		return "prepayment too high"
	case l.Side == "sell" && t.PrepayBPS < l.MinPrepayBPS:
		return "prepayment too low"
	case l.MaxValue > 0 && t.Value() > l.MaxValue:
		return "total value too high"
	case t.ExitFee > t.Value()*l.MaxExitBPS/10_000:
		return "exit fee too high"
	}
	return ""
}

// Clamp moves the terms into the limits, the price halfway from the offered
// one toward the ideal, so that both sides can meet.
func (l Limits) Clamp(t engine.Terms) engine.Terms {
	if l.Side == "sell" && t.Price < l.Price {
		t.Price = max(l.Price, (t.Price+l.Ideal)/2)
	}
	if l.Side == "buy" && t.Price > l.Price {
		t.Price = min(l.Price, (t.Price+l.Ideal)/2)
	}
	t.UnitsPerDay = min(t.UnitsPerDay, l.MaxUnitsPerDay)
	t.Days = min(t.Days, l.MaxDays)
	t = l.fitBudget(t)
	if l.Side == "buy" {
		t.PenaltyPerUnit = max(t.PenaltyPerUnit, l.MinPenaltyPerUnit)
		t.PrepayBPS = min(t.PrepayBPS, l.MaxPrepayBPS)
	} else {
		t.PenaltyPerUnit = min(t.PenaltyPerUnit, l.MaxPenaltyPerUnit)
		t.PrepayBPS = max(t.PrepayBPS, l.MinPrepayBPS)
	}
	t.PenaltyPerUnit = min(t.PenaltyPerUnit, engine.MaxPenaltyPriceMultiple*t.Price)
	t.BreachAfter = min(max(t.BreachAfter, 1), t.Days)
	t.ExitFee = min(t.ExitFee, t.Value()*l.MaxExitBPS/10_000)
	return t
}

// fitBudget shortens the term to the budget, and cuts the units only when a
// single day is over it, so a counter keeps the partner's daily amount.
func (l Limits) fitBudget(t engine.Terms) engine.Terms {
	if l.MaxValue <= 0 || t.Price <= 0 || t.Value() <= l.MaxValue {
		return t
	}
	perDay := t.UnitsPerDay * t.Price
	t.Days = max(1, l.MaxValue/perDay)
	if t.Value() > l.MaxValue {
		t.UnitsPerDay = max(1, l.MaxValue/t.Price)
	}
	return t
}

// Decision is an answer to an offer.
type Decision struct {
	// Kind is "accept", "reject" or "counter".
	Kind    string
	Terms   engine.Terms
	Message string
}

// Answer decides by rule. maxRounds is the last round of a thread in which it
// still counters. It rejects when either party has no contract slot left,
// since an acceptance would be refused.
func Answer(w *engine.World, o engine.Offer, me int64, env Envelope, maxRounds int64) Decision {
	l, ok := env.Find(o.Terms.Item, Side(o.Terms, me))
	if !ok || !Signable(w, o.Terms) {
		return Decision{Kind: "reject"}
	}
	if l.Fits(o.Terms) == "" {
		return Decision{Kind: "accept"}
	}
	counter := l.Clamp(o.Terms)
	if o.Round >= min(maxRounds, engine.MaxOfferRounds-1) || l.Fits(counter) != "" || counter == o.Terms {
		return Decision{Kind: "reject"}
	}
	return Decision{Kind: "counter", Terms: counter}
}

// Signable says whether both parties have a contract slot left.
func Signable(w *engine.World, t engine.Terms) bool {
	for _, id := range []int64{t.Seller, t.Buyer} {
		if c := w.Company(id); c == nil || w.FreeContractSlots(c) == 0 {
			return false
		}
	}
	return true
}

// Actions turns the decision on the offer into the actions of company me.
func Actions(o engine.Offer, me int64, d Decision) []engine.Action {
	switch d.Kind {
	case "accept":
		return []engine.Action{{CompanyID: me, Kind: "accept_offer", Params: engine.Params{"offer_id": o.ID}}}
	case "reject":
		return []engine.Action{{CompanyID: me, Kind: "reject_offer", Params: engine.Params{"offer_id": o.ID}}}
	case "counter":
		p := TermsParams(d.Terms, me)
		p["reply_to"] = o.ID
		if d.Message != "" {
			p["message"] = d.Message
		}
		return []engine.Action{{CompanyID: me, Kind: "offer_contract", Params: p}}
	}
	return nil
}

// TermsParams are the offer_contract params for terms that company me offers.
func TermsParams(t engine.Terms, me int64) engine.Params {
	return engine.Params{
		"side": Side(t, me), "to": t.Other(me), "item": t.Item,
		"units_per_day": t.UnitsPerDay, "days": t.Days, "start_in_days": t.StartInDays, "price": t.Price,
		"prepay_bps": t.PrepayBPS, "penalty_per_unit": t.PenaltyPerUnit, "breach_after": t.BreachAfter,
		"exit_fee": t.ExitFee,
	}
}

func cr(cents int64) string { return fmt.Sprintf("%d.%02d", cents/100, cents%100) }

// Describe writes the terms the way the LLM reads them.
func Describe(w *engine.World, t engine.Terms) string {
	name := func(id int64) string {
		if c := w.Company(id); c != nil {
			return c.Name
		}
		return fmt.Sprintf("company %d", id)
	}
	return fmt.Sprintf("%s sells %s to %s: %d units a day for %d days, first delivery at the %s midnight, "+
		"%s cr per unit (total %s cr), prepayment %d %%, penalty %s cr per missing unit, broken after %d short "+
		"deliveries in a row, exit fee %s cr",
		name(t.Seller), itemNames[t.Item], name(t.Buyer), t.UnitsPerDay, t.Days, ordinal(t.StartInDays+1),
		cr(t.Price), cr(t.Value()), t.PrepayBPS/100, cr(t.PenaltyPerUnit), t.BreachAfter, cr(t.ExitFee))
}

func ordinal(n int64) string {
	switch n {
	case 1:
		return "coming"
	case 2:
		return "second"
	case 3:
		return "third"
	}
	return fmt.Sprintf("%dth", n)
}

var itemNames = map[string]string{
	engine.Wafer: "wafers", engine.Chip("commodity"): "commodity DRAM", engine.Chip("server"): "server DRAM",
	engine.Chip("hbm"): "HBM",
}
