package engine

import (
	"slices"
	"unicode/utf8"
)

// World events (docs/CONCEPT.md §5.2) move demand, outside supply or the
// power price for a few days. The catalog bounds every effect; the LLM, or a
// draw from the round seed when it is off, only picks within it.

const (
	EventDemand = "demand"
	EventSupply = "supply"
	EventPower  = "power"

	// MaxActiveEvents is how many world events may run at once.
	MaxActiveEvents = 3
	// EventNoticeHours is how long before its start an event is announced.
	EventNoticeHours = 8
	// FollowUpDays is how long after its end an event may still be followed up.
	FollowUpDays = 2
	MaxHeadline  = 90
	MaxEventText = 320
)

// EventSpec bounds one kind of world event. Percent is how much the effect
// changes, in the spec's direction; After lists the kinds it may follow.
type EventSpec struct {
	Effect     string
	Sign       int64
	MinPercent int64
	MaxPercent int64
	MinDays    int64
	MaxDays    int64
	Items      []string
	After      []string
}

// EventKinds lists the catalog in a fixed order.
var EventKinds = []string{"demand_boom", "demand_slump", "supply_disruption", "supply_glut", "power_subsidy"}

var EventCatalog = map[string]EventSpec{
	"demand_boom":       {Effect: EventDemand, Sign: 1, MinPercent: 10, MaxPercent: 40, MinDays: 1, MaxDays: 3, Items: SegmentItems, After: []string{"supply_disruption", "power_subsidy"}},
	"demand_slump":      {Effect: EventDemand, Sign: -1, MinPercent: 10, MaxPercent: 30, MinDays: 1, MaxDays: 3, Items: SegmentItems, After: []string{"demand_boom"}},
	"supply_disruption": {Effect: EventSupply, Sign: -1, MinPercent: 10, MaxPercent: 50, MinDays: 1, MaxDays: 3, Items: Items},
	"supply_glut":       {Effect: EventSupply, Sign: 1, MinPercent: 10, MaxPercent: 40, MinDays: 1, MaxDays: 3, Items: Items, After: []string{"supply_disruption", "demand_boom"}},
	"power_subsidy":     {Effect: EventPower, Sign: -1, MinPercent: 10, MaxPercent: 30, MinDays: 2, MaxDays: 5, After: []string{"supply_disruption"}},
}

// WorldEvent is an event of the catalog that started in the round.
type WorldEvent struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"`
	Item string `json:"item,omitempty"`
	// Percent is the signed change of the effect.
	Percent   int64 `json:"percent"`
	StartTick int64 `json:"start_tick"`
	EndTick   int64 `json:"end_tick"`
	// AnnouncedTick is when the news reported it.
	AnnouncedTick int64 `json:"announced_tick,omitempty"`
	// Follows is the earlier event this one is a consequence of.
	Follows int64 `json:"follows,omitempty"`
}

func (e WorldEvent) Active(tick int64) bool { return e.StartTick <= tick && tick < e.EndTick }

// announced falls back to the start for events stored before events were
// announced ahead.
func (e WorldEvent) announced() int64 {
	if e.AnnouncedTick > 0 {
		return e.AnnouncedTick
	}
	return e.StartTick
}

// ComingEvents are the world events announced but not started yet.
func ComingEvents(w *World) []WorldEvent {
	var out []WorldEvent
	for _, e := range w.Market.Events {
		if w.Tick < e.StartTick {
			out = append(out, e)
		}
	}
	return out
}

// ActiveEvents are the world events running now.
func ActiveEvents(w *World) []WorldEvent {
	var out []WorldEvent
	for _, e := range w.Market.Events {
		if e.Active(w.Tick) {
			out = append(out, e)
		}
	}
	return out
}

// EventPercent sums the active events' change of an effect on an item; ""
// for the power price.
func EventPercent(w *World, effect, item string) int64 {
	var sum int64
	for _, e := range w.Market.Events {
		if e.Active(w.Tick) && EventCatalog[e.Kind].Effect == effect && e.Item == item {
			sum += e.Percent
		}
	}
	return max(-90, sum)
}

// CheckWorldEvent says why the event may not start now, or "" if it may.
// Percent is the event's magnitude, without its sign.
func CheckWorldEvent(w *World, kind, item string, percent, days, follows int64) string {
	spec, ok := EventCatalog[kind]
	switch {
	case !ok:
		return "invalid_kind"
	case spec.Effect == EventPower && item != "",
		spec.Effect != EventPower && !slices.Contains(spec.Items, item):
		return "invalid_item"
	case percent < spec.MinPercent || percent > spec.MaxPercent:
		return "invalid_percent"
	case days < spec.MinDays || days > spec.MaxDays:
		return "invalid_days"
	}
	active := 0
	for _, e := range w.Market.Events {
		if e.announced()/w.TicksPerDay == w.Tick/w.TicksPerDay {
			return "event_today"
		}
		if w.Tick < e.EndTick {
			active++
			if e.Kind == kind && e.Item == item {
				return "event_running"
			}
		}
	}
	if active >= MaxActiveEvents {
		return "too_many_events"
	}
	if follows != 0 {
		i := slices.IndexFunc(w.Market.Events, func(e WorldEvent) bool { return e.ID == follows })
		if i < 0 || !slices.Contains(spec.After, w.Market.Events[i].Kind) ||
			w.Tick > w.Market.Events[i].EndTick+FollowUpDays*w.TicksPerDay {
			return "invalid_follows"
		}
	}
	return ""
}

// FollowUps are the earlier events that may still be followed up, with the
// kinds that may follow each.
func FollowUps(w *World) map[int64][]string {
	out := map[int64][]string{}
	for _, e := range w.Market.Events {
		if w.Tick > e.EndTick+FollowUpDays*w.TicksPerDay {
			continue
		}
		for _, kind := range EventKinds {
			if slices.Contains(EventCatalog[kind].After, e.Kind) {
				out[e.ID] = append(out[e.ID], kind)
			}
		}
	}
	return out
}

// startWorldEvent applies a world event the game queued for nobody's
// company: its kind, item, percent and days, the event it follows, and the
// headline and text the news shows. wire marks text the LLM did not write.
func startWorldEvent(w *World, p Params, events *[]Event) error {
	kind, _ := p["kind"].(string)
	item, _ := p["item"].(string)
	percent, err := intParam(p, "percent", 0, 100)
	if err != nil {
		return err
	}
	days, err := intParam(p, "days", 0, 100)
	if err != nil {
		return err
	}
	var follows int64
	if _, given := p["follows"]; given {
		if follows, err = intParam(p, "follows", 0, 1<<40); err != nil {
			return err
		}
	}
	if reason := CheckWorldEvent(w, kind, item, percent, days, follows); reason != "" {
		return reject(reason)
	}
	spec := EventCatalog[kind]
	start := w.Tick + w.TicksPerDay*EventNoticeHours/24
	e := WorldEvent{ID: w.NewID(), Kind: kind, Item: item, Percent: spec.Sign * percent, AnnouncedTick: w.Tick,
		StartTick: start, EndTick: start + days*w.TicksPerDay, Follows: follows}
	w.Market.Events = append(w.Market.Events, e)
	headline, _ := p["headline"].(string)
	text, _ := p["text"].(string)
	wire, _ := p["wire"].(bool)
	payload := map[string]any{"event_id": e.ID, "kind": kind, "item": item, "percent": e.Percent, "days": days,
		"start_tick": e.StartTick, "end_tick": e.EndTick, "follows": follows, "headline": clip(headline, MaxHeadline), "text": clip(text, MaxEventText),
		"wire": wire || text == ""}
	*events = append(*events, Event{Tick: w.eventTick(), Kind: "world_event", Payload: payload, Public: true})
	return nil
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
