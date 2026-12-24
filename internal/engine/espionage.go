package engine

import (
	"fmt"
	"hash/fnv"
	"slices"
)

// Industrial espionage (docs/CONCEPT.md §4.5): a company sends a spy after a
// rival's stock, plans or contracts. The rival's security lowers the chance
// of success and raises the chance the spy is caught; a caught spy becomes
// evidence, as do broken contracts and poached engineers, for lawsuits.

const (
	MaxSecurity = 3
	// SecurityUpkeepPerDay is paid per security level with the maintenance.
	SecurityUpkeepPerDay = 60 * Credit
	SpyCost              = 1_000 * Credit
	SpyBasePercent       = 70
	SpyPerSecurity       = 15
	CaughtBasePercent    = 10
	CaughtPerSecurity    = 20
)

// SecurityCost is what raising security to the level costs.
func SecurityCost(level int64) int64 { return 1_500 * Credit << (level - 1) }

// SpyMissions lists what a spy can go after.
var SpyMissions = []string{"stock", "plans", "contracts", "research"}

// Evidence is something a company did to another that a court can weigh.
type Evidence struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	Offender int64  `json:"offender"`
	Victim   int64  `json:"victim"`
	Tick     int64  `json:"tick"`
	// Ref is the contract, mission or event the evidence is about.
	Ref int64 `json:"ref,omitempty"`
	// Value is money the evidence is about: the undercut of a dumping day, a
	// fine, or half of what stolen research costs.
	Value int64 `json:"value,omitempty"`
}

func addEvidence(w *World, kind string, offender, victim, ref int64) {
	w.Evidence = append(w.Evidence, Evidence{ID: w.NewID(), Kind: kind, Offender: offender, Victim: victim, Tick: w.Tick, Ref: ref})
}

func raiseSecurity(w *World, c *Company, p Params) (map[string]any, error) {
	if c.Security >= MaxSecurity {
		return nil, reject("max_level")
	}
	cost := SecurityCost(c.Security + 1)
	if err := pay(c, cost); err != nil {
		return nil, err
	}
	c.Security++
	c.Stats.Invested += cost
	return map[string]any{"level": c.Security, "cost": cost}, nil
}

func spy(w *World, c *Company, p Params) (map[string]any, error) {
	if c.IsNPC {
		return nil, reject("not_a_player")
	}
	id, err := intParam(p, "target_id", 1, 1<<40)
	if err != nil {
		return nil, err
	}
	target := w.Company(id)
	if target == nil || target.ID == c.ID || target.IsNPC {
		return nil, reject("invalid_target")
	}
	mission, err := choiceParam(p, "mission", SpyMissions)
	if err != nil {
		return nil, err
	}
	track := ""
	if mission == "research" {
		if !c.canSteal(w) {
			return nil, reject("one_theft_a_day")
		}
		if track = StealableTrack(c, target); track == "" {
			return nil, reject("nothing_to_steal")
		}
	}
	cost := HostileCost(w, c, SpyCost)
	if err := pay(c, cost); err != nil {
		return nil, err
	}
	if track != "" {
		c.TheftDay = w.Tick/w.TicksPerDay + 1
	}
	h := fnv.New64a()
	fmt.Fprintf(h, "%s/spy/%d/%d/%d", w.RoundSeed, w.Tick, c.ID, target.ID)
	n := h.Sum64()
	success := int64(n%100) < SpyBasePercent-SpyPerSecurity*target.Security
	caught := int64(n/100%100) < CaughtBasePercent+CaughtPerSecurity*target.Security
	out := map[string]any{"target_id": target.ID, "target": target.Name, "mission": mission, "cost": cost,
		"success": success, "caught": caught}
	switch {
	case success && track != "":
		count(&c.Research, track, 1)
		out["report"] = map[string]any{"track": track, "level": c.Research[track]}
	case success:
		out["report"] = report(w, target, mission)
	}
	if caught {
		ref := w.NewID()
		addEvidence(w, "espionage", c.ID, target.ID, ref)
		if success && track != "" {
			w.Evidence[len(w.Evidence)-1].Value = ResearchCost(c.Research[track]) / 2
			out["stolen"] = track
		}
		out[notifyKey], out[notifyKindKey] = target.ID, "spy_caught"
		out["spy"] = c.Name
	}
	return out, nil
}

// report is what a spy brings back.
func report(w *World, target *Company, mission string) map[string]any {
	switch mission {
	case "stock":
		stock := map[string]any{}
		for item, n := range target.Inventory {
			if n > 0 {
				stock[item] = n
			}
		}
		return map[string]any{"stock": stock}
	case "plans":
		var building []string
		for _, b := range target.Buildings {
			if b.Constructing {
				building = append(building, b.Kind)
			}
		}
		for _, q := range target.Queue {
			building = append(building, q.Kind)
		}
		var bids []map[string]any
		for _, t := range w.Tenders {
			if bid, ok := t.Bids[target.ID]; ok && t.Open(w) {
				bids = append(bids, map[string]any{"item": t.Item, "price": bid.Price})
			}
		}
		return map[string]any{"capital": target.Capital, "building": building, "bids": bids}
	}
	var contracts []map[string]any
	for _, k := range w.Contracts {
		if k.Status != ContractActive || !k.Terms.Party(target.ID) {
			continue
		}
		partner := k.Terms.Buyer
		side := "sell"
		if k.Terms.Buyer == target.ID {
			partner, side = k.Terms.Seller, "buy"
		}
		name := ""
		if pc := w.Company(partner); pc != nil {
			name = pc.Name
		}
		contracts = append(contracts, map[string]any{"side": side, "item": k.Terms.Item, "units": k.Terms.UnitsPerDay,
			"days": k.Terms.Days - k.Deliveries, "price": k.Terms.Price, "partner": name})
	}
	slices.SortFunc(contracts, func(a, b map[string]any) int { return int(a["units"].(int64) - b["units"].(int64)) })
	return map[string]any{"contracts": contracts}
}
