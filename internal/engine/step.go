package engine

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

type handler func(w *World, c *Company, p Params) (map[string]any, error)

var actions = map[string]handler{
	"build":        build,
	"upgrade":      upgrade,
	"hire":         hire,
	"fire":         fire,
	"configure":    configure,
	"place_order":  placeOrder,
	"cancel_order": cancelOrder,
	"announce":     announce,

	"offer_contract":  offerContract,
	"accept_offer":    acceptOffer,
	"reject_offer":    rejectOffer,
	"withdraw_offer":  withdrawOffer,
	"cancel_contract": cancelContract,
}

// Handlers that concern another company put its id under notifyKey and the
// event it gets under notifyKindKey; applyAction sends it the same payload.
const (
	notifyKey     = "_notify"
	notifyKindKey = "_notify_kind"
)

// ActionKinds lists every action a company can queue.
func ActionKinds() []string {
	kinds := make([]string, 0, len(actions))
	for kind := range actions {
		kinds = append(kinds, kind)
	}
	slices.Sort(kinds)
	return kinds
}

func IsActionKind(kind string) bool {
	_, ok := actions[kind]
	return ok
}

// Step advances the world by one tick. It never changes `state` and uses no
// clock or randomness, so replaying the stored actions from a stored state
// reproduces the game exactly.
func Step(state *World, queued []Action) (*World, []Event) {
	w := state.Clone()
	w.Tick++
	var events []Event

	completeConstructions(w, &events)
	for _, action := range queued {
		applyAction(w, action, &events)
	}
	for i := range w.Companies {
		produce(w, &w.Companies[i], &events)
	}
	clearMarket(w, &events)
	expireOffers(w, &events)
	if w.Tick%w.TicksPerDay == 0 {
		npcDay(w)
		deliverContracts(w, &events)
		payroll(w, &events)
		dailyMarket(w)
	}
	return w, events
}

func emit(events *[]Event, w *World, kind string, companyID int64, payload map[string]any) {
	*events = append(*events, Event{Tick: w.Tick, Kind: kind, CompanyID: companyID, Payload: payload})
}

func completeConstructions(w *World, events *[]Event) {
	for i := range w.Companies {
		c := &w.Companies[i]
		for j := range c.Buildings {
			b := &c.Buildings[j]
			if b.ReadyAt == w.Tick {
				emit(events, w, "building_completed", c.ID, map[string]any{
					"building_id": b.ID, "kind": b.Kind, "level": b.Level,
				})
			}
		}
	}
}

func applyAction(w *World, action Action, events *[]Event) {
	c := w.Company(action.CompanyID)
	if c == nil {
		return
	}
	run, ok := actions[action.Kind]
	var payload map[string]any
	var err error
	if ok {
		payload, err = run(w, c, action.Params)
	} else {
		err = reject("unknown_action")
	}
	var rejection *Rejection
	if errors.As(err, &rejection) {
		emit(events, w, "action_rejected", c.ID, map[string]any{
			"action": action.Kind, "reason": rejection.Reason,
		})
		return
	}
	if err != nil {
		panic(err)
	}
	if action.Kind == "announce" {
		*events = append(*events, Event{Tick: w.Tick, Kind: "statement", CompanyID: c.ID, Payload: payload, Public: true})
		return
	}
	other, notify := payload[notifyKey].(int64)
	kind, _ := payload[notifyKindKey].(string)
	delete(payload, notifyKey)
	delete(payload, notifyKindKey)
	emit(events, w, action.Kind+"_done", c.ID, payload)
	if notify {
		emit(events, w, kind, other, maps.Clone(payload))
	}
}

// announce publishes a statement by an NPC corporation. wire marks a
// statement written from a template because the LLM was not available.
func announce(_ *World, c *Company, p Params) (map[string]any, error) {
	if !c.IsNPC {
		return nil, reject("npc_only")
	}
	text, _ := p["text"].(string)
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > MaxStatement {
		return nil, reject("invalid_text")
	}
	wire, _ := p["wire"].(bool)
	return map[string]any{"name": c.Name, "text": text, "wire": wire}, nil
}

func npcDay(w *World) {
	for i := range w.Companies {
		c := &w.Companies[i]
		if c.NPC == nil {
			continue
		}
		c.Capital += c.NPC.Income
		for _, item := range Items {
			change := c.NPC.Daily[item]
			if change < 0 {
				change = -min(-change, c.Amount(item))
			}
			if change != 0 {
				c.Add(item, change)
			}
		}
	}
}

func checkConstructionSlot(w *World, c *Company) error {
	busy := 0
	for i := range c.Buildings {
		if !c.Buildings[i].Operational(w.Tick) {
			busy++
		}
	}
	if busy >= MaxConcurrentConstructions {
		return reject("too_many_constructions")
	}
	return nil
}

func build(w *World, c *Company, p Params) (map[string]any, error) {
	kind, err := choiceParam(p, "kind", BuildingKinds)
	if err != nil {
		return nil, err
	}
	setting := ""
	if kind == "test_lab" {
		setting = "commodity"
		if _, given := p["grade"]; given {
			if setting, err = choiceParam(p, "grade", Grades); err != nil {
				return nil, err
			}
		}
		if MinTestLabLevel[setting] > 1 {
			return nil, reject("level_too_low")
		}
	}
	if err := checkConstructionSlot(w, c); err != nil {
		return nil, err
	}
	cost := LevelCost(kind, 1, c.Archetype)
	if err := pay(c, cost); err != nil {
		return nil, err
	}
	c.Stats.Invested += cost
	b := Building{
		ID:      w.NewID(),
		Kind:    kind,
		Level:   1,
		ReadyAt: w.Tick + LevelBuildTicks(kind, 1, w.TicksPerDay),
		Setting: setting,
	}
	c.Buildings = append(c.Buildings, b)
	return map[string]any{"building_id": b.ID, "kind": kind, "ready_at": b.ReadyAt}, nil
}

func upgrade(w *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "building_id", 1, 1<<31)
	if err != nil {
		return nil, err
	}
	b := c.Building(id)
	if b == nil {
		return nil, reject("invalid_building_id")
	}
	if !b.Operational(w.Tick) {
		return nil, reject("building_busy")
	}
	if b.Level >= MaxBuildingLevel {
		return nil, reject("max_level")
	}
	if err := checkConstructionSlot(w, c); err != nil {
		return nil, err
	}
	level := b.Level + 1
	cost := LevelCost(b.Kind, level, c.Archetype)
	if err := pay(c, cost); err != nil {
		return nil, err
	}
	c.Stats.Invested += cost
	b.Level = level
	b.Progress = 0
	b.ReadyAt = w.Tick + LevelBuildTicks(b.Kind, level, w.TicksPerDay)
	return map[string]any{"building_id": b.ID, "level": level, "ready_at": b.ReadyAt}, nil
}

func hire(w *World, c *Company, p Params) (map[string]any, error) {
	count, err := intParam(p, "count", 1, 100)
	if err != nil {
		return nil, err
	}
	if c.Engineers+count > c.Capacity("office", w.Tick) {
		return nil, reject("no_office_space")
	}
	if err := pay(c, count*HireCost); err != nil {
		return nil, err
	}
	c.Engineers += count
	return map[string]any{"count": count, "engineers": c.Engineers}, nil
}

func fire(w *World, c *Company, p Params) (map[string]any, error) {
	count, err := intParam(p, "count", 1, max(1, c.Engineers))
	if err != nil {
		return nil, err
	}
	if count > c.Engineers {
		return nil, reject("invalid_count")
	}
	c.Engineers -= count
	return map[string]any{"count": count, "engineers": c.Engineers}, nil
}

func configure(w *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "building_id", 1, 1<<31)
	if err != nil {
		return nil, err
	}
	b := c.Building(id)
	if b == nil || b.Kind != "test_lab" {
		return nil, reject("invalid_building_id")
	}
	grade, err := choiceParam(p, "grade", Grades)
	if err != nil {
		return nil, err
	}
	if b.Level < MinTestLabLevel[grade] {
		return nil, reject("level_too_low")
	}
	b.Setting = grade
	return map[string]any{"building_id": b.ID, "grade": grade}, nil
}

func isProducer(kind string) bool { return kind == "fab" || kind == "test_lab" }

func produce(w *World, c *Company, events *[]Event) {
	power := c.Capacity("grid", w.Tick)
	engineers := c.Engineers
	// Buildings are appended in id order, so this already is the stable order in
	// which producers claim power and engineers.
	for i := range c.Buildings {
		b := &c.Buildings[i]
		if !isProducer(b.Kind) || !b.Operational(w.Tick) {
			continue
		}
		spec := Buildings[b.Kind]
		needPower := spec.PowerKW * b.Level
		needEngineers := spec.Engineers * b.Level
		var reason string
		switch {
		case needPower > power:
			reason = "no_power"
		case needEngineers > engineers:
			reason = "no_engineers"
		default:
			power -= needPower
			engineers -= needEngineers
			if b.Kind == "fab" {
				reason = runFab(w, c, b)
			} else {
				reason = runTestLab(w, c, b)
			}
		}
		if reason != b.IdleReason {
			b.IdleReason = reason
			kind := "building_running"
			if reason != "" {
				kind = "building_idle"
			}
			var reasonValue any
			if reason != "" {
				reasonValue = reason
			}
			emit(events, w, kind, c.ID, map[string]any{
				"building_id": b.ID, "kind": b.Kind, "reason": reasonValue,
			})
		}
	}
}

// takeDailyQuota advances the building's accumulator and returns the whole units
// due this tick. Most ticks owe zero units; callers keep the previous idle reason
// then, or it would flap between running and idle every few ticks.
func takeDailyQuota(w *World, b *Building) int64 {
	b.Progress += Buildings[b.Kind].OutputPerDay * b.Level
	due := b.Progress / w.TicksPerDay
	b.Progress %= w.TicksPerDay
	return due
}

func carriedReason(b *Building) string {
	if b.IdleReason == "no_wafers" || b.IdleReason == "storage_full" {
		return b.IdleReason
	}
	return ""
}

func runFab(w *World, c *Company, b *Building) string {
	due := takeDailyQuota(w, b)
	if due == 0 {
		return carriedReason(b)
	}
	made := min(due, c.FreeStorage(w.Tick))
	if made > 0 {
		c.Add(Wafer, made)
		count(&c.Stats.Produced, Wafer, made)
	}
	if made < due {
		return "storage_full"
	}
	return ""
}

func runTestLab(w *World, c *Company, b *Building) string {
	grade := b.Setting
	if grade == "" {
		grade = "commodity"
	}
	perWafer := ChipsPerWaferFor(grade, c.Archetype)
	due := takeDailyQuota(w, b)
	if due == 0 {
		return carriedReason(b)
	}
	wafers := min(due, c.Amount(Wafer))
	reason := ""
	if wafers < due {
		reason = "no_wafers"
	}
	if room := c.FreeStorage(w.Tick) / (perWafer - 1); wafers > room {
		wafers = room
		reason = "storage_full"
	}
	if wafers > 0 {
		c.Add(Wafer, -wafers)
		c.Add(Chip(grade), wafers*perWafer)
		count(&c.Stats.Produced, Chip(grade), wafers*perWafer)
	}
	return reason
}

func payroll(w *World, events *[]Event) {
	for i := range w.Companies {
		c := &w.Companies[i]
		amount := c.Engineers * SalaryPerDay
		c.Capital -= amount
		c.Stats.Salaries += amount
		emit(events, w, "payroll", c.ID, map[string]any{"amount": amount})
		if c.Capital < 0 {
			emit(events, w, "overdrawn", c.ID, map[string]any{"capital": c.Capital})
		}
	}
}
