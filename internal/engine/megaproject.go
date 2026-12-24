package engine

import (
	"errors"
	"slices"
)

// The megaproject (docs/ECONOMY.md §9.3) is what late money is for: a company
// pays for one stage after the other, and every finished stage brings points in
// the final score and partners, who buy part of the company's goods from then
// on. Part of what it cost counts as company value. The points alone would only
// trade value for points; the partners make an early start pay.

const (
	// MegaprojectStages cost 1.4 million credits together, more than the richest
	// company earned in the played rounds, so there is always one left to pay for.
	MegaprojectStages = 7
	// MegaprojectValuePercent of the cost counts as company value. At half, like
	// buildings, the last stages cost more points of value than they brought; at
	// two thirds the players of round 13 found them hardly worth it.
	MegaprojectValuePercent = 75
	// MegaprojectBaseCost times the stage is what a stage costs.
	MegaprojectBaseCost = 50_000 * Credit
	// MegaprojectSecondsPerStage is how long a stage takes at speed 1.
	MegaprojectSecondsPerStage = 3 * DaySeconds / 2
	// PartnerPercent of an average company's share of the world's demand is
	// what the partners of each finished stage buy, of every item.
	PartnerPercent = 10
)

// Megaproject is how far a company's megaproject is.
type Megaproject struct {
	// Stage counts the finished stages.
	Stage int64 `json:"stage"`
	// StartedAt and ReadyAt are the round time of the stage under way, 0
	// when none is.
	StartedAt int64 `json:"started_at,omitempty"`
	ReadyAt   int64 `json:"ready_at,omitempty"`
	// Wanted is set while the next stage waits for the money.
	Wanted bool `json:"wanted,omitempty"`
	// Paid is what went into the next stages on the round's last day without
	// finishing them. It brings its part of their points.
	Paid int64 `json:"paid,omitempty"`
	// Pledged is what is still to go into the next stage on the last day, as soon
	// as sales bring it in.
	Pledged int64 `json:"pledged,omitempty"`
	// Room is what the partners may still buy now per item, in units scaled by
	// ticks_per_day like the world's buckets.
	Room map[string]int64 `json:"room,omitempty"`
}

// MegaprojectCost is what the stage costs.
func MegaprojectCost(stage int64) int64 { return stage * MegaprojectBaseCost }

// MegaprojectSeconds is how long a stage takes in the round.
func MegaprojectSeconds(w *World) int64 { return MegaprojectSecondsPerStage / w.SpeedFactor() }

// Next is the first stage neither finished nor under way.
func (m Megaproject) Next() int64 {
	if m.ReadyAt > 0 {
		return m.Stage + 2
	}
	return m.Stage + 1
}

// Part is the first stage not fully paid and what went into it. The last day's
// payments fill one stage after the other.
func (m Megaproject) Part() (stage, paid int64) {
	stage, paid = m.Next(), m.Paid
	for stage <= MegaprojectStages && paid >= MegaprojectCost(stage) {
		paid -= MegaprojectCost(stage)
		stage++
	}
	return stage, paid
}

// Spent is what the finished stages, the one under way and the last day's
// payments cost.
func (m Megaproject) Spent() int64 {
	stages := m.Next() - 1
	return stages*(stages+1)/2*MegaprojectBaseCost + m.Paid
}

// payTowardsStage puts any amount into the next stage. Only the last day allows
// it, when most stages would not be finished in time and money had no use left.
func payTowardsStage(w *World, c *Company, p Params) (map[string]any, error) {
	m := &c.Megaproject
	if !SharesClosed(w) {
		return nil, reject("not_last_day")
	}
	stage, paid := m.Part()
	if stage > MegaprojectStages {
		return nil, reject("megaproject_complete")
	}
	amount, err := intParam(p, "amount", Credit, 1<<50)
	if err != nil {
		return nil, err
	}
	left := MegaprojectCost(stage) - paid
	for later := stage + 1; later <= MegaprojectStages; later++ {
		left += MegaprojectCost(later)
	}
	amount = min(amount, left)
	m.Wanted, m.Pledged = false, amount
	return map[string]any{"stage": stage, "paid": m.payPledge(c), "cost": MegaprojectCost(stage), "pledged": m.Pledged}, nil
}

// payPledge pays what the company has of its pledge and returns how much.
func (m *Megaproject) payPledge(c *Company) int64 {
	amount := max(0, min(m.Pledged, c.Capital))
	c.Capital -= amount
	c.Stats.Invested += amount
	m.Paid += amount
	m.Pledged -= amount
	return amount
}

func megaproject(w *World, c *Company, p Params) (map[string]any, error) {
	if c.IsNPC {
		return nil, reject("not_a_player")
	}
	if _, given := p["amount"]; given {
		return payTowardsStage(w, c, p)
	}
	m := &c.Megaproject
	if m.ReadyAt > 0 {
		return nil, reject("megaproject_running")
	}
	if m.Stage >= MegaprojectStages {
		return nil, reject("megaproject_complete")
	}
	if megaprojectTooLate(w) {
		return nil, reject("megaproject_too_late")
	}
	payload, err := beginStage(w, c)
	var rejection *Rejection
	if errors.As(err, &rejection) && rejection.Reason == "not_enough_capital" {
		m.Wanted = true
		return map[string]any{"stage": m.Stage + 1, "cost": MegaprojectCost(m.Stage + 1), "waiting": true}, nil
	}
	return payload, err
}

// megaprojectTooLate tells whether a stage started now would still be under
// way when the round ends, and so bring nothing.
func megaprojectTooLate(w *World) bool {
	return w.EndTick > 0 && w.Time+MegaprojectSeconds(w) > w.EndTick*w.TickSeconds()
}

// beginStage pays for the next stage and starts it now.
func beginStage(w *World, c *Company) (map[string]any, error) {
	m := &c.Megaproject
	stage := m.Stage + 1
	paid := min(m.Paid, MegaprojectCost(stage))
	cost := MegaprojectCost(stage) - paid
	if err := pay(c, cost); err != nil {
		return nil, err
	}
	c.Stats.Invested += cost
	m.Wanted, m.Paid, m.Pledged = false, m.Paid-paid, max(0, m.Pledged-cost)
	m.StartedAt, m.ReadyAt = w.Time, w.Time+MegaprojectSeconds(w)
	return map[string]any{"stage": stage, "cost": cost, "ready_at": m.ReadyAt}, nil
}

// startMegaproject starts the stage that waits for money once there is enough,
// and drops it when it would no longer be done in time.
func startMegaproject(w *World, c *Company, events *[]Event) {
	c.Megaproject.payPledge(c)
	if !c.Megaproject.Wanted {
		return
	}
	if megaprojectTooLate(w) {
		c.Megaproject.Wanted = false
		emit(events, w, "megaproject_dropped", c.ID, map[string]any{"stage": c.Megaproject.Stage + 1})
		return
	}
	if payload, err := beginStage(w, c); err == nil {
		emit(events, w, "megaproject_started", c.ID, payload)
	}
}

func cancelMegaproject(_ *World, c *Company, _ Params) (map[string]any, error) {
	if !c.Megaproject.Wanted && c.Megaproject.Pledged == 0 {
		return nil, reject("no_stage_waiting")
	}
	c.Megaproject.Wanted, c.Megaproject.Pledged = false, 0
	return map[string]any{"stage": c.Megaproject.Stage + 1}, nil
}

// finishMegaprojects completes the stages due by now.
func finishMegaprojects(w *World, events *[]Event) {
	for i := range w.Companies {
		c := &w.Companies[i]
		if c.Megaproject.ReadyAt == 0 || c.Megaproject.ReadyAt > w.Time {
			continue
		}
		c.Megaproject = Megaproject{Stage: c.Megaproject.Stage + 1, Room: c.Megaproject.Room, Paid: c.Megaproject.Paid, Pledged: c.Megaproject.Pledged}
		emit(events, w, "megaproject_completed", c.ID, map[string]any{"stage": c.Megaproject.Stage})
		*events = append(*events, Event{Tick: w.eventTick(), Kind: "megaproject_stage", CompanyID: c.ID, Public: true,
			Payload: map[string]any{"name": c.Name, "stage": c.Megaproject.Stage, "of": int64(MegaprojectStages)}})
	}
}

// PartnersPerDay is how many units of the item the company's own customers buy a
// day once its megaproject has that many finished stages.
func PartnersPerDay(w *World, c *Company, item string, stages int64) int64 {
	percent := c.customersPercent(item, stages)
	if percent == 0 {
		return 0
	}
	return Demand(w, item) * percent / 100 / playerCompanies(w)
}

// refillPartners lets the partners want another tick's worth. Like the world
// they save up only so much.
func refillPartners(w *World) {
	for i := range w.Companies {
		c := &w.Companies[i]
		if c.Megaproject.Stage == 0 && c.Focus == "" {
			continue
		}
		if c.Megaproject.Room == nil {
			c.Megaproject.Room = map[string]int64{}
		}
		for _, item := range Items {
			daily := PartnersPerDay(w, c, item, c.Megaproject.Stage)
			c.Megaproject.Room[item] = min(daily*w.TicksPerDay/WorldBucketCapDaysDivisor, c.Megaproject.Room[item]+daily)
		}
	}
}

// sellToPartners fills sell orders from the partners of their company's
// megaproject or focus and returns the orders with units left. The sales do not press
// on the price: partners are demand the market never saw.
func sellToPartners(w *World, item string, price int64, orders []*Order, events *[]Event) []*Order {
	return slices.DeleteFunc(orders, func(o *Order) bool {
		room := w.Company(o.CompanyID).Megaproject.Room
		if n := min(o.Amount, room[item]/w.TicksPerDay); n > 0 {
			settle(w, item, n, price, nil, o, events)
			room[item] -= n * w.TicksPerDay
		}
		return o.Amount == 0
	})
}
