package deal

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/praetorianer777/bitfamine/internal/engine"
)

// MaxProposals caps how many offers a company may choose from in one turn, so
// the prompt and the schema stay small.
const MaxProposals = 6

// Proposal is an offer a company may open: to whom, and within which limits.
type Proposal struct {
	Partner *engine.Company
	Limits  Limits
}

// Proposals lists the offers company me may make now. envelope gives its
// limits against a partner; npcs says whether NPC corporations are partners.
// Partners it already negotiates with about the item are left out, and so is
// everything when its contract slots or open offers are used up.
func Proposals(w *engine.World, me *engine.Company, envelope func(partner *engine.Company) Envelope, npcs bool) []Proposal {
	open := 0
	for _, o := range w.Offers {
		if o.From == me.ID {
			open++
		}
	}
	if w.FreeContractSlots(me) == 0 || open >= engine.MaxOpenOffers {
		return nil
	}
	busy := func(partner int64, item string) bool {
		for _, o := range w.Offers {
			if o.Terms.Item == item && o.Terms.Party(me.ID) && o.Terms.Party(partner) {
				return true
			}
		}
		for _, k := range w.Contracts {
			if k.Status == engine.ContractActive && k.Terms.Item == item && k.Terms.Party(me.ID) && k.Terms.Party(partner) {
				return true
			}
		}
		return false
	}
	var out []Proposal
	for i := range w.Companies {
		partner := &w.Companies[i]
		if partner.ID == me.ID || (partner.IsNPC && !npcs) || w.FreeContractSlots(partner) == 0 {
			continue
		}
		for _, l := range envelope(partner) {
			if busy(partner.ID, l.Item) || (l.Side == "buy" && partner.Amount(l.Item) == 0 && !makes(partner, l.Item)) {
				continue
			}
			if l.Side == "sell" && !partner.IsNPC {
				l.MaxValue = max(1, partner.Capital/4)
			}
			out = append(out, Proposal{Partner: partner, Limits: l})
		}
	}
	return out[:min(len(out), MaxProposals)]
}

// makes says whether the company has buildings that produce the item.
func makes(c *engine.Company, item string) bool {
	return Capacity(c, item) > 0
}

// Capacity is how much of item the company's buildings make a day at full
// output, 0 for what they do not make.
func Capacity(c *engine.Company, item string) int64 {
	var sum int64
	for _, b := range c.Buildings {
		if !b.Operational() {
			continue
		}
		spec := engine.Buildings[b.Kind]
		switch {
		case item == engine.Wafer && b.Kind == "fab":
			sum += spec.OutputPerDay * b.Level
		case b.Kind == "test_lab" && engine.Chip(b.Setting) == item:
			sum += spec.OutputPerDay * b.Level * engine.ChipsPerWafer[b.Setting]
		case b.Kind == "assembly_line" && engine.Module(cmp.Or(b.Setting, "dimm")) == item:
			sum += spec.OutputPerDay * b.Level
		case b.Kind == "data_hall" && item == engine.Compute:
			sum += b.ComputePerDay()
		}
	}
	return sum
}

// Draft is the rule's opening offer: its ideal price, five days, the most
// units it may trade a day (a buyer no more than the partner holds for five
// days), a modest prepayment and a penalty that bites.
func (p Proposal) Draft(me int64) engine.Terms {
	l := p.Limits
	t := engine.Terms{Item: l.Item, Days: min(5, l.MaxDays), Price: l.Ideal, UnitsPerDay: l.MaxUnitsPerDay, BreachAfter: 2}
	if l.Side == "sell" {
		t.Seller, t.Buyer = me, p.Partner.ID
		t.PrepayBPS = max(l.MinPrepayBPS, 1_000)
		t.PenaltyPerUnit = l.MaxPenaltyPerUnit / 2
		if l.MaxValue > 0 {
			t.UnitsPerDay = max(1, min(t.UnitsPerDay, l.MaxValue/max(1, t.Price*t.Days)))
		}
	} else {
		t.Seller, t.Buyer = p.Partner.ID, me
		if stock := p.Partner.Amount(l.Item); stock > 0 {
			t.UnitsPerDay = max(1, min(t.UnitsPerDay, stock/t.Days))
		}
		if l.Item == engine.Compute {
			t.UnitsPerDay = max(1, min(t.UnitsPerDay, Capacity(p.Partner, l.Item)))
		}
		t.PrepayBPS = min(l.MaxPrepayBPS, 1_000)
		t.PenaltyPerUnit = max(l.MinPenaltyPerUnit, t.Price/2)
	}
	t.ExitFee = t.Value() / 10
	return l.Clamp(t)
}

// Key names the proposal in a schema: partner, side and item.
func (p Proposal) Key() string {
	return fmt.Sprintf("%s|%s|%s", p.Partner.Name, p.Limits.Side, itemKeys[p.Limits.Item])
}

// Describe writes the proposal's limits the way the LLM reads them.
func (p Proposal) Describe() string {
	l := p.Limits
	if l.Side == "sell" {
		return fmt.Sprintf("offer %q (sell %s to %s, reputation %d): at least %s cr per unit, at most %d a day, at most %d days, "+
			"penalty at most %s cr, prepayment at least %d %%%s", p.Key(), itemNames[l.Item], p.Partner.Name,
			p.Partner.Reputation, cr(l.Price), l.MaxUnitsPerDay, l.MaxDays, cr(l.MaxPenaltyPerUnit), l.MinPrepayBPS/100,
			budget(l))
	}
	return fmt.Sprintf("offer %q (buy %s from %s, reputation %d, holds %d): at most %s cr per unit, at most %d a day, at most %d days, "+
		"penalty at least %s cr, prepayment at most %d %%%s", p.Key(), itemNames[l.Item], p.Partner.Name,
		p.Partner.Reputation, p.Partner.Amount(l.Item), cr(l.Price), l.MaxUnitsPerDay, l.MaxDays,
		cr(l.MinPenaltyPerUnit), l.MaxPrepayBPS/100, budget(l))
}

// Shape is the schema of an offer under this proposal. extra adds properties
// the caller needs, such as a statement; required lists those that must appear.
func (p Proposal) Shape(extra map[string]any, required ...string) map[string]any {
	props := termsProperties(p.Limits)
	props["action"] = map[string]any{"const": "offer"}
	props["offer"] = map[string]any{"const": p.Key()}
	props["message"] = map[string]any{"type": "string", "minLength": 1, "maxLength": engine.MaxStatement}
	for k, v := range extra {
		props[k] = v
	}
	return map[string]any{
		"type": "object", "additionalProperties": false, "properties": props,
		"required": append([]string{"action", "offer", "message", "units_per_day", "days", "start_in_days", "price",
			"prepay_percent", "penalty_per_unit", "breach_after", "exit_fee"}, required...),
	}
}

// OfferReply is an offer as the LLM writes it, in credits and percent.
type OfferReply struct {
	Offer          string  `json:"offer"`
	Message        string  `json:"message"`
	UnitsPerDay    int64   `json:"units_per_day"`
	Days           int64   `json:"days"`
	StartInDays    int64   `json:"start_in_days"`
	Price          float64 `json:"price"`
	PrepayPercent  int64   `json:"prepay_percent"`
	PenaltyPerUnit float64 `json:"penalty_per_unit"`
	BreachAfter    int64   `json:"breach_after"`
	ExitFee        float64 `json:"exit_fee"`
}

// Terms turns the reply into terms within the limits.
func (p Proposal) Terms(r OfferReply, me int64) (engine.Terms, error) {
	t := engine.Terms{Item: p.Limits.Item, UnitsPerDay: r.UnitsPerDay, Days: r.Days, StartInDays: r.StartInDays,
		Price: cents(r.Price), PrepayBPS: r.PrepayPercent * 100, PenaltyPerUnit: cents(r.PenaltyPerUnit),
		BreachAfter: r.BreachAfter, ExitFee: cents(r.ExitFee)}
	t.Seller, t.Buyer = me, p.Partner.ID
	if p.Limits.Side == "buy" {
		t.Seller, t.Buyer = p.Partner.ID, me
	}
	t = p.Limits.Clamp(t)
	if why := p.Limits.Fits(t); why != "" {
		return engine.Terms{}, fmt.Errorf("offer outside the limits: %s", why)
	}
	return t, nil
}

// OfferAction is the action that makes the offer.
func OfferAction(t engine.Terms, me int64, message string) engine.Action {
	p := TermsParams(t, me)
	if message = Tidy(message); message != "" {
		p["message"] = message
	}
	return engine.Action{CompanyID: me, Kind: "offer_contract", Params: p}
}

// MessageChars is the length the prompts ask a message to keep to, well below
// the schema's limit, which the grammar enforces by cutting the text off.
const MessageChars = 200

// MessageHint tells the LLM how long a message may be.
var MessageHint = fmt.Sprintf("one or two sentences, at most %d characters", MessageChars)

// Tidy trims a message and, when the grammar cut it off at the limit, drops
// the unfinished sentence.
func Tidy(message string) string {
	message = strings.TrimSpace(message)
	runes := []rune(message)
	if len(runes) < engine.MaxStatement {
		return message
	}
	if end := strings.LastIndexAny(message, ".!?"); end >= MessageChars/4 {
		return message[:end+1]
	}
	return strings.TrimSpace(string(runes[:engine.MaxStatement-1])) + "…"
}

// Find returns the proposal named by key.
func Find(ps []Proposal, key string) (Proposal, bool) {
	for _, p := range ps {
		if p.Key() == key {
			return p, true
		}
	}
	return Proposal{}, false
}

var itemKeys = map[string]string{
	engine.Wafer: "wafer", engine.Chip("commodity"): "commodity", engine.Chip("server"): "server",
	engine.Chip("hbm"): "hbm", engine.Module("dimm"): "dimm", engine.Module("rdimm"): "rdimm",
	engine.Module("hbm_stack"): "hbm_stack", engine.Compute: "compute",
}

var itemNames = map[string]string{
	engine.Wafer: "wafers", engine.Chip("commodity"): "commodity DRAM", engine.Chip("server"): "server DRAM",
	engine.Chip("hbm"): "HBM", engine.Module("dimm"): "consumer DIMMs", engine.Module("rdimm"): "server RDIMMs",
	engine.Module("hbm_stack"): "HBM stacks", engine.Compute: "compute (unit-days)",
}

// ItemKey is the short name of an item in LLM schemas, such as "commodity".
func ItemKey(item string) string { return itemKeys[item] }

// ItemName is how prompts name an item, such as "commodity DRAM".
func ItemName(item string) string { return itemNames[item] }

// ItemByKey is the item an LLM named by its key, "" for none.
func ItemByKey(key string) string {
	for item, k := range itemKeys {
		if k == key {
			return item
		}
	}
	return ""
}

func budget(l Limits) string {
	if l.MaxValue <= 0 {
		return ""
	}
	return fmt.Sprintf(", all deliveries together at most %s cr", cr(l.MaxValue))
}
