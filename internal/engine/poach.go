package engine

import (
	"fmt"
	"hash/fnv"
)

// Poaching (docs/CONCEPT.md §4.5): a company offers a rival's engineers a
// signing bonus. Whether they come depends on the rival's HR, its office
// level, and its staff's morale. Morale also moves with what happens to a
// company and drifts back to StartMorale.

const (
	StartMorale = 70
	MaxMorale   = 100
	// MoraleDriftPerDay is how far morale moves back toward the start a day.
	MoraleDriftPerDay = 2
	MaxPoach          = 3
	// PoachBonusMultiple of the hiring cost is the signing bonus per
	// engineer, paid whether they come or not.
	PoachBonusMultiple = 2
	PoachBasePercent   = 60
	PoachPerHRLevel    = 10
	MinPoachPercent    = 5
	MaxPoachPercent    = 80

	MoralePoached    = -5
	MoralePoachedOff = 2
	MoralePoacher    = -2
	MoraleOverdrawn  = -5
	MoraleLiquidated = -15
)

// Morale is how content the company's staff are, 0 to MaxMorale.
func (c *Company) Morale() int64 { return min(max(StartMorale+c.MoraleShift, 0), MaxMorale) }

func (c *Company) shiftMorale(by int64) {
	c.MoraleShift = c.Morale() + by - StartMorale
}

// PoachPercent is the chance that poaching from the company succeeds.
func PoachPercent(target *Company) int64 {
	hr := int64(0)
	for _, b := range target.Buildings {
		if b.Kind == "office" && b.Operational() {
			hr = max(hr, b.Level)
		}
	}
	chance := PoachBasePercent - PoachPerHRLevel*hr - (target.Morale()-50)/2
	return min(max(chance, MinPoachPercent), MaxPoachPercent)
}

// PoachBonus is the signing bonus the company has to offer per engineer.
func PoachBonus(w *World, c *Company) int64 { return HostileCost(w, c, HireCost*PoachBonusMultiple) }

func poach(w *World, c *Company, p Params) (map[string]any, error) {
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
	count, err := intParam(p, "count", 1, MaxPoach)
	if err != nil {
		return nil, err
	}
	if target.Engineers < count {
		return nil, reject("not_enough_engineers")
	}
	if c.Engineers+count > c.Capacity("office") {
		return nil, reject("no_office_space")
	}
	bonus := count * PoachBonus(w, c)
	if err := pay(c, bonus); err != nil {
		return nil, err
	}
	h := fnv.New64a()
	fmt.Fprintf(h, "%s/poach/%d/%d/%d", w.RoundSeed, w.Tick, c.ID, target.ID)
	chance := PoachPercent(target)
	out := map[string]any{"target_id": target.ID, "target": target.Name, "count": count, "bonus": bonus,
		"poacher": c.Name, "chance": chance}
	if int64(h.Sum64()%100) < chance {
		target.Engineers -= count
		c.Engineers += count
		target.shiftMorale(MoralePoached)
		c.shiftMorale(MoralePoacher)
		addEvidence(w, "poaching", c.ID, target.ID, 0)
		out["success"] = true
		out[notifyKey], out[notifyKindKey] = target.ID, "poached"
	} else {
		target.shiftMorale(MoralePoachedOff)
		c.Reputation = clampReputation(c.Reputation - 1)
		out["success"] = false
		out[notifyKey], out[notifyKindKey] = target.ID, "poach_failed"
	}
	return out, nil
}

// driftMorale moves every company's morale a step back toward the start.
func driftMorale(w *World) {
	for i := range w.Companies {
		c := &w.Companies[i]
		switch {
		case c.MoraleShift > 0:
			c.MoraleShift = max(0, c.MoraleShift-MoraleDriftPerDay)
		case c.MoraleShift < 0:
			c.MoraleShift = min(0, c.MoraleShift+MoraleDriftPerDay)
		}
	}
}
