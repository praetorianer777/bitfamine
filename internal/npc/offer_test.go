package npc

import (
	"fmt"
	"strings"
	"testing"

	"github.com/praetorianer777/bitfamine/internal/engine"
)

func TestNPCOffersContractsWithinItsLimits(t *testing.T) {
	w := world(t)
	turn := plan(t, w, "lithic", false)
	turn.Propose()
	if len(turn.Proposals) == 0 {
		t.Fatal("Lithic proposes nothing to the player")
	}
	p := turn.Proposals[0]
	if p.Partner.IsNPC || p.Limits.Side != "sell" || p.Limits.Item != engine.Wafer {
		t.Fatalf("proposal %+v", p)
	}
	if !strings.Contains(turn.Request().Messages[1].Content, p.Key()) {
		t.Error("the request does not list the proposal")
	}

	choice := turn.Default()
	if choice.Offer == nil {
		t.Fatal("the default policy makes no offer")
	}
	if why := p.Limits.Fits(*choice.Offer); why != "" {
		t.Fatalf("default offer outside the limits: %s", why)
	}
	next, events := engine.Step(w, turn.Actions(choice))
	for _, e := range events {
		if e.Kind == "action_rejected" {
			t.Fatalf("rejected %v", e.Payload)
		}
	}
	if len(next.Offers) != 1 || next.Offers[0].To != p.Partner.ID {
		t.Fatalf("offers %+v", next.Offers)
	}

	l := p.Limits
	reply := fmt.Sprintf(`{"action":"offer","offer":%q,"message":"Fresh wafers, every midnight.",
		"units_per_day":%d,"days":3,"start_in_days":0,"price":%.2f,"prepay_percent":%d,
		"penalty_per_unit":1,"breach_after":2,"exit_fee":10}`, p.Key(), 5, float64(l.Price)/100+1, l.MinPrepayBPS/100)
	got, err := turn.Parse(reply)
	if err != nil {
		t.Fatal(err)
	}
	if got.Offer == nil || got.Offer.Days != 3 || got.Offer.Buyer != p.Partner.ID || got.OfferMessage == "" {
		t.Fatalf("parsed %+v", got)
	}
	cheap := strings.Replace(reply, fmt.Sprintf(`"price":%.2f`, float64(l.Price)/100+1), `"price":0.5`, 1)
	if got, err := turn.Parse(cheap); err != nil || got.Offer.Price < l.Price {
		t.Errorf("an offer below the floor was not raised to it: %+v %v", got.Offer, err)
	}
	if _, err := turn.Parse(strings.Replace(reply, p.Key(), "Nobody|sell|wafer", 1)); err == nil {
		t.Error("accepted an offer to an unknown partner")
	}
}

func TestNPCOffersOncePerPartnerAndItem(t *testing.T) {
	w := world(t)
	for day := 0; day < 2; day++ {
		for i := int64(0); i < w.TicksPerDay; i++ {
			w, _ = engine.Step(w, Decide(w))
		}
	}
	seen := map[string]bool{}
	for _, o := range w.Offers {
		key := fmt.Sprintf("%d-%d-%s", o.From, o.To, o.Terms.Item)
		if seen[key] {
			t.Errorf("two open offers %s", key)
		}
		seen[key] = true
	}
	if len(w.Offers)+len(w.Contracts) == 0 {
		t.Error("no NPC made an offer in two days")
	}
}

func TestNPCOffersFitWhatThePlayerCanAfford(t *testing.T) {
	w := world(t)
	turn := plan(t, w, "bitlocker", false)
	turn.Propose()
	if len(turn.Proposals) == 0 {
		t.Fatal("no proposals")
	}
	p := turn.Proposals[0]
	if p.Limits.MaxValue == 0 || p.Limits.MaxValue > p.Partner.Capital/4 || !strings.Contains(p.Describe(), "all deliveries together") {
		t.Fatalf("limits %+v", p.Limits)
	}
	reply := fmt.Sprintf(`{"action":"offer","offer":%q,"message":"Chips galore!","units_per_day":%d,"days":14,`+
		`"start_in_days":0,"price":%.2f,"prepay_percent":%d,"penalty_per_unit":0,"breach_after":2,"exit_fee":0}`,
		p.Key(), p.Limits.MaxUnitsPerDay, float64(p.Limits.Price)/100, p.Limits.MinPrepayBPS/100)
	got, err := turn.Parse(reply)
	if err != nil {
		t.Fatal(err)
	}
	if got.Offer.Value() > p.Limits.MaxValue {
		t.Errorf("offer worth %d over the partner's budget %d", got.Offer.Value(), p.Limits.MaxValue)
	}
}
