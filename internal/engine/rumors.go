package engine

import (
	"fmt"
	"hash/fnv"
	"slices"
)

// The rumor mill (docs/CONCEPT.md §5.10): every midnight the engine whispers
// a rumor drawn from the round seed about a player company, true or false.
// A rumor's truth is hidden; a company can pay to check one and learns
// whether it held, and sometimes who planted it. Players can plant rumors of
// their own; whether those hold is what the target's state says. A planted
// rumor that holds costs its subject reputation, so finding out first pays;
// one that does not is evidence for a suit once it is traced.

const (
	RumorCheckCost = 300 * Credit
	RumorPlantCost = 800 * Credit
	RumorDays      = 3
	// RumorTracePercent is the chance that checking a planted rumor reveals
	// who planted it.
	RumorTracePercent = 25
	// RumorSubjectTracePercent is that chance for the subject itself.
	RumorSubjectTracePercent = 50
	// RumorDamage is the reputation a planted rumor that holds costs, at most
	// once while planted rumors about the company go round.
	RumorDamage = 3
	// HoardUnits is how much of an item counts as hoarding.
	HoardUnits = 2_000
)

// RumorKinds lists what rumors can claim.
var RumorKinds = []string{"low_cash", "hoarding", "expanding", "contract_trouble"}

// Rumor is a whisper about a company. True and PlantedBy are hidden: the
// view shows them only to companies that checked the rumor.
type Rumor struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Subject   int64  `json:"subject"`
	Item      string `json:"item,omitempty"`
	True      bool   `json:"true"`
	PlantedBy int64  `json:"planted_by,omitempty"`
	Tick      int64  `json:"tick"`
	// Checks maps the companies that checked the rumor to whether they
	// traced its planter.
	Checks map[int64]bool `json:"checks,omitempty"`
}

// Active tells whether the rumor still goes round.
func (r Rumor) Active(w *World) bool { return w.Tick < r.Tick+RumorDays*w.TicksPerDay }

// traced tells whether anyone found out who planted the rumor.
func (r Rumor) traced() bool {
	for _, found := range r.Checks {
		if found {
			return true
		}
	}
	return false
}

// rumorHolds says whether the claim is true of the company now.
func rumorHolds(w *World, c *Company, kind, item string) bool {
	switch kind {
	case "low_cash":
		return c.Capital < 2*DailyCosts(w, c).Total
	case "hoarding":
		return c.Amount(item) >= HoardUnits
	case "expanding":
		return slices.ContainsFunc(c.Buildings, func(b Building) bool { return b.Constructing }) || len(c.Queue) > 0
	case "contract_trouble":
		return slices.ContainsFunc(w.Contracts, func(k Contract) bool {
			return k.Status == ContractActive && k.Terms.Seller == c.ID && k.Shortfalls > 0
		})
	}
	return false
}

func rumorHash(w *World, salt string) uint64 {
	h := fnv.New64a()
	fmt.Fprintf(h, "%s/rumor/%d/%s", w.RoundSeed, w.Tick, salt)
	return h.Sum64()
}

// whisper starts the night's rumor: about a random player company, true
// on half the nights if any claim holds.
func whisper(w *World, events *[]Event) {
	var players []*Company
	for i := range w.Companies {
		if !w.Companies[i].IsNPC {
			players = append(players, &w.Companies[i])
		}
	}
	if len(players) == 0 {
		return
	}
	n := rumorHash(w, "night")
	c := players[n%uint64(len(players))]
	n /= uint64(len(players))
	type claim struct{ kind, item string }
	var claims []claim
	for _, kind := range RumorKinds {
		if kind == "hoarding" {
			for _, item := range Items {
				claims = append(claims, claim{kind, item})
			}
			continue
		}
		claims = append(claims, claim{kind, ""})
	}
	var holding, not []claim
	for _, cl := range claims {
		if rumorHolds(w, c, cl.kind, cl.item) {
			holding = append(holding, cl)
		} else {
			not = append(not, cl)
		}
	}
	pool := not
	if len(holding) > 0 && (n%2 == 0 || len(not) == 0) {
		pool = holding
	}
	n /= 2
	cl := pool[n%uint64(len(pool))]
	addRumor(w, c, cl.kind, cl.item, 0, events)
}

func addRumor(w *World, subject *Company, kind, item string, plantedBy int64, events *[]Event) Rumor {
	w.Market.Rumors = slices.DeleteFunc(w.Market.Rumors, func(r Rumor) bool { return !r.Active(w) })
	r := Rumor{ID: w.NewID(), Kind: kind, Subject: subject.ID, Item: item, True: rumorHolds(w, subject, kind, item),
		PlantedBy: plantedBy, Tick: w.Tick}
	w.Market.Rumors = append(w.Market.Rumors, r)
	*events = append(*events, Event{Tick: w.eventTick(), Kind: "rumor", Public: true,
		Payload: map[string]any{"rumor_id": r.ID, "kind": kind, "subject": subject.ID, "name": subject.Name, "item": item}})
	return r
}

func checkRumor(w *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "rumor_id", 1, 1<<40)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(w.Market.Rumors, func(r Rumor) bool { return r.ID == id && r.Active(w) })
	if i < 0 {
		return nil, reject("invalid_rumor_id")
	}
	r := &w.Market.Rumors[i]
	if _, done := r.Checks[c.ID]; done {
		return nil, reject("already_checked")
	}
	if c.Capital < RumorCheckCost {
		return nil, reject("not_enough_capital")
	}
	c.Capital -= RumorCheckCost
	chance := uint64(RumorTracePercent)
	if r.Subject == c.ID {
		chance = RumorSubjectTracePercent
	}
	traced := r.PlantedBy != 0 && r.PlantedBy != c.ID &&
		rumorHash(w, fmt.Sprintf("trace/%d/%d", r.ID, c.ID))%100 < chance
	if subject := w.Company(r.Subject); traced && !r.True && subject != nil && !subject.IsNPC && !r.traced() {
		addEvidence(w, "defamation", r.PlantedBy, r.Subject, r.ID)
	}
	if r.Checks == nil {
		r.Checks = map[int64]bool{}
	}
	r.Checks[c.ID] = traced
	out := map[string]any{"rumor_id": r.ID, "true": r.True, "cost": RumorCheckCost}
	if traced {
		out["planted_by"] = r.PlantedBy
		if planter := w.Company(r.PlantedBy); planter != nil {
			out["planter"] = planter.Name
			out[notifyKey], out[notifyKindKey] = planter.ID, "rumor_traced"
		}
	}
	return out, nil
}

func plantRumor(w *World, c *Company, p Params) (map[string]any, error) {
	if c.IsNPC {
		return nil, reject("not_a_player")
	}
	kind, _ := p["kind"].(string)
	if !slices.Contains(RumorKinds, kind) {
		return nil, reject("invalid_kind")
	}
	target, err := intParam(p, "target_id", 1, 1<<40)
	if err != nil {
		return nil, err
	}
	subject := w.Company(target)
	if subject == nil || subject.ID == c.ID {
		return nil, reject("invalid_target")
	}
	item, _ := p["item"].(string)
	if (kind == "hoarding") != (item != "") || item != "" && !slices.Contains(Items, item) {
		return nil, reject("invalid_item")
	}
	cost := HostileCost(w, c, RumorPlantCost)
	if c.Capital < cost {
		return nil, reject("not_enough_capital")
	}
	c.Capital -= cost
	spared := slices.ContainsFunc(w.Market.Rumors, func(r Rumor) bool {
		return r.Subject == subject.ID && r.PlantedBy != 0 && r.True && r.Active(w)
	})
	var events []Event
	r := addRumor(w, subject, kind, item, c.ID, &events)
	out := map[string]any{"rumor_id": r.ID, "kind": kind, "target_id": subject.ID, "cost": cost,
		publicKey: events[0]}
	// Everybody expands all the time and nobody minds.
	if r.True && kind != "expanding" && !subject.IsNPC && !spared {
		subject.Reputation = clampReputation(subject.Reputation - RumorDamage)
		out["damage"] = int64(RumorDamage)
		out[notifyKey], out[notifyKindKey] = subject.ID, "rumor_hurts"
	}
	return out, nil
}
