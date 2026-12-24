package engine

import "errors"

// Research (docs/ECONOMY.md §9.1): programs that cost more with every level
// and give a lasting edge. They are what a rich company spends money on once
// more of the same buildings no longer pays, and what spies are after.

const (
	MaxResearchLevel = 5
	// ResearchBaseCost is what the first level costs; each further one costs
	// twice as much as the one before.
	ResearchBaseCost = 3_000 * Credit
	// ResearchSecondsPerLevel times the level is how long it takes.
	ResearchSecondsPerLevel = DaySeconds / 2

	ProcessPercentPerLevel    = 8
	EfficiencyPercentPerLevel = 10
	// BrandBPSPerLevel must stay so low that buying at the world's ask and
	// selling at its bid loses money at the top level, see
	// TestBrandNeverPaysForRoundTrips.
	BrandBPSPerLevel        = 200
	PlanningPercentPerLevel = 10
)

// PlanningSiteLevels are the planning levels that add a construction site.
var PlanningSiteLevels = []int64{3, 5}

// ResearchTracks lists the programs in the order players see them.
var ResearchTracks = []string{"process", "efficiency", "brand", "planning"}

// ResearchProject is the program level a company works on.
type ResearchProject struct {
	Track     string `json:"track"`
	Level     int64  `json:"level"`
	StartedAt int64  `json:"started_at"`
	ReadyAt   int64  `json:"ready_at"`
}

// ResearchCost is what bringing a program to the level costs.
func ResearchCost(level int64) int64 { return ResearchBaseCost << (level - 1) }

// ResearchSeconds is how long it takes in a round of the given speed.
func ResearchSeconds(level, speed int64) int64 {
	return level * ResearchSecondsPerLevel / max(1, speed)
}

// OutputPerDay is what the building makes or processes a day for the company
// at full output.
func (c *Company) OutputPerDay(b *Building) int64 {
	return b.OutputPerDay() * (100 + ProcessPercentPerLevel*c.Research["process"]) / 100
}

// ComputePerDay is what the modules installed in the hall yield a day for the
// company.
func (c *Company) ComputePerDay(b *Building) int64 {
	return b.ComputePerDay() * (100 + ProcessPercentPerLevel*c.Research["process"]) / 100
}

// MaxSites is how many constructions the company can run at once.
func (c *Company) MaxSites() int {
	sites := MaxConcurrentConstructions
	for _, level := range PlanningSiteLevels {
		if c.Research["planning"] >= level {
			sites++
		}
	}
	return sites
}

// BuildSeconds is how long the company takes to bring a building of kind up
// to level.
func (c *Company) BuildSeconds(kind string, level, speed int64) int64 {
	return max(1, LevelBuildSeconds(kind, level, speed)*(100-PlanningPercentPerLevel*c.Research["planning"])/100)
}

// brandBonus is what the world pays the company on top of sales of the value.
func (c *Company) brandBonus(value int64) int64 {
	return value * BrandBPSPerLevel * c.Research["brand"] / 10_000
}

func research(w *World, c *Company, p Params) (map[string]any, error) {
	if c.IsNPC {
		return nil, reject("not_a_player")
	}
	track, err := choiceParam(p, "track", ResearchTracks)
	if err != nil {
		return nil, err
	}
	if c.Project != nil {
		return nil, reject("research_running")
	}
	if c.Research[track] >= MaxResearchLevel {
		return nil, reject("research_complete")
	}
	payload, err := beginResearch(w, c, track)
	var rejection *Rejection
	if errors.As(err, &rejection) && rejection.Reason == "not_enough_capital" {
		c.WantedResearch = track
		level := c.Research[track] + 1
		return map[string]any{"track": track, "level": level, "cost": ResearchCost(level), "waiting": true}, nil
	}
	return payload, err
}

// beginResearch pays for the next level of the program and starts it now.
func beginResearch(w *World, c *Company, track string) (map[string]any, error) {
	level := c.Research[track] + 1
	cost := ResearchCost(level)
	if err := pay(c, cost); err != nil {
		return nil, err
	}
	c.Stats.Invested += cost
	c.Stats.Researched += cost
	c.WantedResearch = ""
	c.Project = &ResearchProject{Track: track, Level: level, StartedAt: w.Time,
		ReadyAt: w.Time + ResearchSeconds(level, w.SpeedFactor())}
	return map[string]any{"track": track, "level": level, "cost": cost, "ready_at": c.Project.ReadyAt}, nil
}

// startResearch starts the program that waits for money once there is enough.
func startResearch(w *World, c *Company, events *[]Event) {
	if c.WantedResearch == "" || c.Project != nil {
		return
	}
	if c.Research[c.WantedResearch] >= MaxResearchLevel {
		c.WantedResearch = ""
		return
	}
	if payload, err := beginResearch(w, c, c.WantedResearch); err == nil {
		emit(events, w, "research_started", c.ID, payload)
	}
}

func cancelResearch(_ *World, c *Company, _ Params) (map[string]any, error) {
	if c.WantedResearch == "" {
		return nil, reject("no_research_waiting")
	}
	track := c.WantedResearch
	c.WantedResearch = ""
	return map[string]any{"track": track}, nil
}

// nextResearch finds the earliest project due by `at`; ties go to the company
// first in the world.
func nextResearch(w *World, at int64) *Company {
	var next *Company
	for i := range w.Companies {
		c := &w.Companies[i]
		if c.Project != nil && c.Project.ReadyAt <= at && (next == nil || c.Project.ReadyAt < next.Project.ReadyAt) {
			next = c
		}
	}
	return next
}

func finishResearch(w *World, c *Company, events *[]Event) {
	p := *c.Project
	c.Project = nil
	count(&c.Research, p.Track, 1)
	emit(events, w, "research_completed", c.ID, map[string]any{"track": p.Track, "level": c.Research[p.Track], "at": p.ReadyAt})
}

// StealableTrack is the program in which the target is furthest ahead of the
// company, "" if there is none. The program the company works on itself does
// not count: its people are already on it.
func StealableTrack(c, target *Company) string {
	best, lead := "", int64(0)
	for _, track := range ResearchTracks {
		if c.Project != nil && c.Project.Track == track {
			continue
		}
		if ahead := target.Research[track] - c.Research[track]; ahead > lead {
			best, lead = track, ahead
		}
	}
	return best
}

// canSteal tells whether the company may send a spy after research today.
func (c *Company) canSteal(w *World) bool {
	return c.TheftDay != w.Tick/w.TicksPerDay+1
}
