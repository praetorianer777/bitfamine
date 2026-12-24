package engine

import (
	"errors"
	"fmt"
	"slices"
)

// Constructions run on round time to the second, not on ticks. A completion
// takes effect at its ReadyAt, before anything later happens to the world: an
// instant action or a tick first advances the state to its own time, and
// that applies every completion due by then in time order and starts the
// queued constructions whose slots freed. The state therefore only depends
// on the stored actions and their times, never on when someone looked.

// QueuedConstruction waits in a company's build queue. It is paid for when it
// starts, not when it is queued.
type QueuedConstruction struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"`
	// BuildingID is the building to upgrade; zero means a new building.
	BuildingID int64  `json:"building_id,omitempty"`
	Grade      string `json:"grade,omitempty"`
	// Next is the grade or product the building switches to once a higher
	// level allows it.
	Next string `json:"next,omitempty"`
	// After is the queue id of the new building to upgrade, until that building
	// starts and has an id of its own.
	After int64 `json:"after,omitempty"`
	// Waiting is why the entry did not start when it last could have.
	Waiting string `json:"waiting,omitempty"`
}

var instantActions = []string{"build", "upgrade", "hire", "fire", "configure",
	"cancel_hiring", "cancel_install", "cancel_construction", "cancel_queued", "raise_security", "research", "cancel_research", "campaign",
	"megaproject", "cancel_megaproject", "pause", "resume", "limit_output", "buy_back", "bid_tender", "withdraw_bid", "spy", "choose_focus",
	"take_loan", "repay_loan", "cancel_order", "test_gray", "buy_gray"}

// IsInstant reports whether a player's action of this kind takes effect when
// it is given (see Apply) instead of at the next tick.
func IsInstant(kind string) bool { return slices.Contains(instantActions, kind) }

// AdvanceTo returns the state at round time `at`: constructions due by then
// are completed and queued ones started. It never changes `state`.
func AdvanceTo(state *World, at int64) (*World, []Event) {
	w := state.Clone()
	var events []Event
	advance(w, at, &events)
	return w, events
}

// Apply carries out one action at round time `at`, which must lie between the
// state's time and the end of the running tick. A refused action returns its
// *Rejection and no state. Like Step it never changes `state`.
func Apply(state *World, action Action, at int64) (*World, []Event, error) {
	if at < state.Time || at > (state.Tick+1)*state.TickSeconds() {
		return nil, nil, fmt.Errorf("time %d outside tick %d", at, state.Tick+1)
	}
	w := state.Clone()
	var events []Event
	advance(w, at, &events)
	if err := perform(w, action, &events); err != nil {
		return nil, nil, err
	}
	return w, events, nil
}

func advance(w *World, at int64, events *[]Event) {
	for {
		c, b := nextCompletion(w, at)
		// Research that ends at the same second goes first: it may add a site.
		if r := nextResearch(w, at); r != nil && (b == nil || r.Project.ReadyAt <= b.ReadyAt) {
			w.Time = max(w.Time, r.Project.ReadyAt)
			finishResearch(w, r, events)
			startWaiting(w, r, events)
			continue
		}
		if b == nil {
			break
		}
		w.Time = max(w.Time, b.ReadyAt)
		b.Constructing = false
		b.applyNextSetting()
		emit(events, w, "building_completed", c.ID, map[string]any{
			"building_id": b.ID, "kind": b.Kind, "level": b.Level, "at": b.ReadyAt,
		})
		startWaiting(w, c, events)
	}
	w.Time = max(w.Time, at)
}

// nextCompletion finds the earliest construction due by `at`; ties go to the
// company first in the world, then to the lower building id.
func nextCompletion(w *World, at int64) (*Company, *Building) {
	var company *Company
	var next *Building
	for i := range w.Companies {
		c := &w.Companies[i]
		for j := range c.Buildings {
			b := &c.Buildings[j]
			if b.Constructing && b.ReadyAt <= at && (next == nil || b.ReadyAt < next.ReadyAt) {
				company, next = c, b
			}
		}
	}
	return company, next
}

func (c *Company) Constructions() int {
	n := 0
	for i := range c.Buildings {
		if c.Buildings[i].Constructing {
			n++
		}
	}
	return n
}

// QueuedUpgrades counts the upgrades of the building waiting in the queue.
func (c *Company) QueuedUpgrades(buildingID int64) int64 {
	var n int64
	for _, q := range c.Queue {
		if q.BuildingID == buildingID {
			n++
		}
	}
	return n
}

// startWaiting starts what the company wants to do as soon as it can: hiring,
// as buildings run badly without staff, then constructions, then research, then the megaproject.
// The costs the day has run up so far stay in the till.
func startWaiting(w *World, c *Company, events *[]Event) {
	startHiring(w, c, events)
	aside := min(max(0, c.Capital), accruedCosts(w, c))
	c.Capital -= aside
	defer func() { c.Capital += aside }()
	startQueued(w, c, events)
	startResearch(w, c, events)
	startMegaproject(w, c, events)
}

// startQueued starts queued constructions while slots are free. An entry short
// of capital holds up the queue behind it; one whose building is still being
// built is passed over; one that can no longer be built is dropped.
func startQueued(w *World, c *Company, events *[]Event) {
	for i := 0; i < len(c.Queue) && c.Constructions() < c.MaxSites(); {
		q := c.Queue[i]
		payload, err := begin(w, c, q)
		var rejection *Rejection
		if err != nil && !errors.As(err, &rejection) {
			panic(err)
		}
		switch {
		case err == nil:
			c.Queue = slices.Delete(c.Queue, i, i+1)
			for j := range c.Queue {
				if c.Queue[j].After == q.ID {
					c.Queue[j].After, c.Queue[j].BuildingID = 0, payload["building_id"].(int64)
				}
			}
			payload["queue_id"] = q.ID
			emit(events, w, "construction_started", c.ID, payload)
		case rejection.Reason == "building_busy":
			c.Queue[i].Waiting = rejection.Reason
			i++
		case rejection.Reason == "not_enough_capital":
			if q.Waiting != rejection.Reason {
				c.Queue[i].Waiting = rejection.Reason
				emit(events, w, "construction_waiting", c.ID, map[string]any{
					"queue_id": q.ID, "kind": q.Kind, "building_id": q.BuildingID, "reason": rejection.Reason,
				})
			}
			return
		default:
			c.dropQueued(i)
			emit(events, w, "construction_dropped", c.ID, map[string]any{
				"queue_id": q.ID, "kind": q.Kind, "building_id": q.BuildingID, "reason": rejection.Reason,
			})
		}
	}
}

// begin pays for a construction and starts it now.
func begin(w *World, c *Company, q QueuedConstruction) (map[string]any, error) {
	var b *Building
	level := int64(1)
	if q.BuildingID != 0 {
		if b = c.Building(q.BuildingID); b == nil {
			return nil, reject("invalid_building_id")
		}
		if b.Constructing {
			return nil, reject("building_busy")
		}
		if b.Level >= MaxBuildingLevel {
			return nil, reject("max_level")
		}
		level = b.Level + 1
	}
	cost := c.LevelCost(q.Kind, level)
	if err := pay(c, cost); err != nil {
		return nil, err
	}
	c.Stats.Invested += cost
	if b == nil {
		c.Buildings = append(c.Buildings, Building{ID: w.NewID(), Kind: q.Kind, Setting: q.Grade, NextSetting: q.Next})
		b = &c.Buildings[len(c.Buildings)-1]
	}
	b.Level = level
	b.Progress = 0
	b.Constructing = true
	b.StartedAt = w.Time
	b.ReadyAt = w.Time + c.BuildSeconds(b.Kind, level, w.SpeedFactor())
	return map[string]any{"building_id": b.ID, "kind": b.Kind, "level": level, "ready_at": b.ReadyAt}, nil
}

// orderConstruction starts a construction now if a slot is free, nothing is queued
// before it and the company can pay, and queues it otherwise. Sales pay at the
// next tick, so an order has to be able to wait for the money.
func orderConstruction(w *World, c *Company, q QueuedConstruction) (map[string]any, error) {
	busy := q.BuildingID != 0 && c.Building(q.BuildingID).Constructing
	if len(c.Queue) == 0 && !busy && c.Constructions() < c.MaxSites() {
		payload, err := begin(w, c, q)
		var rejection *Rejection
		if !errors.As(err, &rejection) || rejection.Reason != "not_enough_capital" {
			return payload, err
		}
		q.Waiting = rejection.Reason
	}
	if len(c.Queue) >= MaxQueuedConstructions {
		return nil, reject("queue_full")
	}
	q.ID = w.NewID()
	c.Queue = append(c.Queue, q)
	payload := map[string]any{"queued": true, "queue_id": q.ID, "kind": q.Kind, "building_id": q.BuildingID}
	if q.Waiting != "" {
		payload["waiting"] = q.Waiting
	}
	return payload, nil
}

func build(w *World, c *Company, p Params) (map[string]any, error) {
	kind, err := choiceParam(p, "kind", BuildingKinds)
	if err != nil {
		return nil, err
	}
	setting, next := "", ""
	switch kind {
	case "test_lab":
		setting = "commodity"
		if _, given := p["grade"]; given {
			if setting, err = choiceParam(p, "grade", Grades); err != nil {
				return nil, err
			}
		}
		if MinTestLabLevel[setting] > 1 {
			setting, next = "commodity", setting
		}
	case "assembly_line":
		setting = "dimm"
		if _, given := p["product"]; given {
			if setting, err = choiceParam(p, "product", Products); err != nil {
				return nil, err
			}
		}
		if Recipes[setting].MinLevel > 1 {
			setting, next = "dimm", setting
		}
	}
	return orderConstruction(w, c, QueuedConstruction{Kind: kind, Grade: setting, Next: next})
}

// upgradeQueued queues the next level of a new building that is itself still
// in the queue.
func upgradeQueued(w *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "queue_id", 1, 1<<31)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(c.Queue, func(q QueuedConstruction) bool { return q.ID == id && q.BuildingID == 0 && q.After == 0 })
	if i < 0 {
		return nil, reject("invalid_queue_id")
	}
	if len(c.Queue) >= MaxQueuedConstructions {
		return nil, reject("queue_full")
	}
	level := int64(2)
	for _, q := range c.Queue {
		if q.After == id {
			level++
		}
	}
	if level > MaxBuildingLevel {
		return nil, reject("max_level")
	}
	q := QueuedConstruction{ID: w.NewID(), Kind: c.Queue[i].Kind, After: id}
	c.Queue = append(c.Queue, q)
	return map[string]any{"queued": true, "queue_id": q.ID, "kind": q.Kind, "after": id}, nil
}

// dropQueued takes the entry out of the queue, a new building together with
// its upgrades.
func (c *Company) dropQueued(i int) {
	id := c.Queue[i].ID
	c.Queue = slices.Delete(c.Queue, i, i+1)
	c.Queue = slices.DeleteFunc(c.Queue, func(q QueuedConstruction) bool { return q.After == id })
}

func upgrade(w *World, c *Company, p Params) (map[string]any, error) {
	if _, given := p["queue_id"]; given {
		return upgradeQueued(w, c, p)
	}
	id, err := intParam(p, "building_id", 1, 1<<31)
	if err != nil {
		return nil, err
	}
	b := c.Building(id)
	if b == nil {
		return nil, reject("invalid_building_id")
	}
	if b.Level+c.QueuedUpgrades(id) >= MaxBuildingLevel {
		return nil, reject("max_level")
	}
	return orderConstruction(w, c, QueuedConstruction{Kind: b.Kind, BuildingID: id})
}

// cancelConstruction stops a running construction and refunds part of its
// cost. A new building disappears together with its queued upgrades; an
// upgraded one goes back to its old level and works again from now.
func cancelConstruction(w *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "building_id", 1, 1<<31)
	if err != nil {
		return nil, err
	}
	b := c.Building(id)
	if b == nil || !b.Constructing {
		return nil, reject("not_constructing")
	}
	refund := LevelCost(b.Kind, b.Level, c.Archetype) * CancelRefundPercent / 100
	c.Capital += refund
	c.Stats.Invested -= refund
	payload := map[string]any{"building_id": id, "kind": b.Kind, "level": b.Level, "refund": refund}
	if b.Level == 1 {
		c.Buildings = slices.DeleteFunc(c.Buildings, func(x Building) bool { return x.ID == id })
		c.Queue = slices.DeleteFunc(c.Queue, func(q QueuedConstruction) bool { return q.BuildingID == id })
		return payload, nil
	}
	b.Level--
	b.Constructing = false
	b.ReadyAt = w.Time
	c.dropNextSetting(b)
	return payload, nil
}

func cancelQueued(_ *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "queue_id", 1, 1<<31)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(c.Queue, func(q QueuedConstruction) bool { return q.ID == id })
	if i < 0 {
		return nil, reject("invalid_queue_id")
	}
	q := c.Queue[i]
	c.dropQueued(i)
	if b := c.Building(q.BuildingID); b != nil {
		c.dropNextSetting(b)
	}
	return map[string]any{"queue_id": id, "kind": q.Kind, "building_id": q.BuildingID}, nil
}
