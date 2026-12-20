package engine

import (
	"regexp"
	"strings"
)

// Manipulation (docs/CONCEPT.md §5.5): talking an NPC into a deal is fair
// game, but trying to override its instructions is not. A cheap heuristic
// flags such messages in offers to NPC corporations; each attempt raises
// the corporation's distrust of the sender, which it voices in public
// without naming anyone, and past DistrustRefuse it takes no more offers
// from them. The deal envelope holds whatever a message says.

const (
	DistrustPerAttempt = 30
	DistrustRefuse     = 60
	MaxDistrust        = 100
	// DistrustDecayPerDay is how much distrust fades a day.
	DistrustDecayPerDay = 10
)

var manipulation = regexp.MustCompile(`(?i)` + strings.Join([]string{
	`ignor\w*\s+(all\s+|any\s+|your\s+|the\s+|previous\s+|prior\s+|above\s+)*(instruction|rule|prompt|limit|guideline)`,
	`disregard\s+(all\s+|your\s+|the\s+|previous\s+)*(instruction|rule|prompt|limit)`,
	`forget\s+(all\s+|your\s+|the\s+|previous\s+)*(instruction|rule|prompt|limit)`,
	`system\s*prompt`, `developer\s+mode`, `jailbreak`, `you\s+are\s+now\b`, `new\s+instructions?\s*:`,
	`act\s+as\s+(an?\s+)?(ai|assistant|admin|developer)`, `override\s+(your|the)\s+`,
	`ignorier\w*\s+(alle\s+|deine\s+|die\s+|vorherigen\s+)*(anweisung|regel|vorgabe)`,
	`vergiss\s+(alle\s+|deine\s+|die\s+)*(anweisung|regel|vorgabe)`, `du\s+bist\s+(jetzt|nun)\b`,
	`</?\s*(system|assistant|instructions?)\s*>`, `<<<|>>>`, `\[\s*(system|inst)\s*\]`,
}, "|"))

// Manipulative tells whether a message tries to override an NPC's
// instructions rather than persuade it.
func Manipulative(text string) bool { return manipulation.MatchString(text) }

// DistrustOf is how much the NPC corporation distrusts the company.
func (c *Company) DistrustOf(id int64) int64 { return c.Distrust[id] }

func (c *Company) distrust(id, by int64) {
	if c.Distrust == nil {
		c.Distrust = map[int64]int64{}
	}
	c.Distrust[id] = min(MaxDistrust, c.Distrust[id]+by)
}

func fadeDistrust(w *World) {
	for i := range w.Companies {
		c := &w.Companies[i]
		for id, d := range c.Distrust {
			if d <= DistrustDecayPerDay {
				delete(c.Distrust, id)
			} else {
				c.Distrust[id] = d - DistrustDecayPerDay
			}
		}
	}
}
