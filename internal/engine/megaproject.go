package engine

// The megaproject (docs/ECONOMY.md §9.3) is what late money is for: a company
// pays for one stage after the other, and every finished stage brings points in
// the final score. Half of what it cost counts as company value, so each stage
// trades value for points, and the later ones cost more. Stages take time, so a
// company has to begin while its money could still earn more elsewhere.

const (
	MegaprojectStages = 5
	// MegaprojectBaseCost times the stage is what a stage costs.
	MegaprojectBaseCost = 50_000 * Credit
	// MegaprojectSecondsPerStage is how long a stage takes at speed 1.
	MegaprojectSecondsPerStage = 2 * DaySeconds
)

// Megaproject is how far a company's megaproject is.
type Megaproject struct {
	// Stage counts the finished stages.
	Stage int64 `json:"stage"`
	// StartedAt and ReadyAt are the round time of the stage under way, 0
	// when none is.
	StartedAt int64 `json:"started_at,omitempty"`
	ReadyAt   int64 `json:"ready_at,omitempty"`
}

// MegaprojectCost is what the stage costs.
func MegaprojectCost(stage int64) int64 { return stage * MegaprojectBaseCost }

// MegaprojectSeconds is how long a stage takes in the round.
func MegaprojectSeconds(w *World) int64 { return MegaprojectSecondsPerStage / w.SpeedFactor() }

// Spent is what the finished stages and the one under way cost.
func (m Megaproject) Spent() int64 {
	stages := m.Stage
	if m.ReadyAt > 0 {
		stages++
	}
	return stages * (stages + 1) / 2 * MegaprojectBaseCost
}

func megaproject(w *World, c *Company, _ Params) (map[string]any, error) {
	if c.IsNPC {
		return nil, reject("not_a_player")
	}
	m := &c.Megaproject
	if m.ReadyAt > 0 {
		return nil, reject("megaproject_running")
	}
	stage := m.Stage + 1
	if stage > MegaprojectStages {
		return nil, reject("megaproject_complete")
	}
	cost := MegaprojectCost(stage)
	if err := pay(c, cost); err != nil {
		return nil, err
	}
	c.Stats.Invested += cost
	m.StartedAt, m.ReadyAt = w.Time, w.Time+MegaprojectSeconds(w)
	return map[string]any{"stage": stage, "cost": cost, "ready_at": m.ReadyAt}, nil
}

// finishMegaprojects completes the stages due by now.
func finishMegaprojects(w *World, events *[]Event) {
	for i := range w.Companies {
		c := &w.Companies[i]
		if c.Megaproject.ReadyAt == 0 || c.Megaproject.ReadyAt > w.Time {
			continue
		}
		c.Megaproject = Megaproject{Stage: c.Megaproject.Stage + 1}
		emit(events, w, "megaproject_completed", c.ID, map[string]any{"stage": c.Megaproject.Stage})
		*events = append(*events, Event{Tick: w.eventTick(), Kind: "megaproject_stage", CompanyID: c.ID, Public: true,
			Payload: map[string]any{"name": c.Name, "stage": c.Megaproject.Stage, "of": int64(MegaprojectStages)}})
	}
}
