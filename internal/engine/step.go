package engine

import (
	"cmp"
	"errors"
	"log/slog"
	"maps"
	"runtime/debug"
	"slices"
	"strings"
	"unicode/utf8"
)

type handler func(w *World, c *Company, p Params) (map[string]any, error)

var actions = map[string]handler{
	"build":               build,
	"upgrade":             upgrade,
	"hire":                hire,
	"fire":                fire,
	"cancel_hiring":       cancelHiring,
	"cancel_install":      cancelInstall,
	"limit_output":        limitOutput,
	"bid_tender":          bidTender,
	"withdraw_bid":        withdrawBid,
	"choose_focus":        chooseFocus,
	"configure":           configure,
	"place_order":         placeOrder,
	"cancel_order":        cancelOrder,
	"announce":            announce,
	"press_release":       pressRelease,
	"answer_interview":    answerInterview,
	"test_gray":           testGray,
	"buy_gray":            buyGray,
	"buy_shares":          buyShares,
	"buy_back":            buyBack,
	"found_consortium":    foundConsortium,
	"invite_consortium":   inviteConsortium,
	"join_consortium":     joinConsortium,
	"deposit_consortium":  depositConsortium,
	"withdraw_consortium": withdrawConsortium,
	"leave_consortium":    leaveConsortium,
	"betray_consortium":   betrayConsortium,
	"check_rumor":         checkRumor,
	"poach":               poach,
	"spy":                 spy,
	"research":            research,
	"cancel_research":     cancelResearch,
	"sue":                 sue,
	"suit_statement":      suitStatement,
	"raise_security":      raiseSecurity,
	"campaign":            campaign,
	"megaproject":         megaproject,
	"cancel_megaproject":  cancelMegaproject,
	"pause":               pause,
	"resume":              resume,
	"plant_rumor":         plantRumor,

	"offer_contract":  offerContract,
	"accept_offer":    acceptOffer,
	"reject_offer":    rejectOffer,
	"withdraw_offer":  withdrawOffer,
	"cancel_contract": cancelContract,

	"install":             install,
	"upgrade_node":        upgradeNode,
	"take_loan":           takeLoan,
	"repay_loan":          repayLoan,
	"cancel_construction": cancelConstruction,
	"cancel_queued":       cancelQueued,
}

// Handlers that concern another company put its id under notifyKey and the
// event it gets under notifyKindKey; applyAction sends it the same payload.
const (
	notifyKey     = "_notify"
	notifyKindKey = "_notify_kind"
	// publicKey carries a public event the action adds besides its own.
	publicKey = "_public"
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
// reproduces the game exactly. The queued actions apply at the end of the tick,
// after the constructions due by then.
//
// An action that panics is refused with internal_error and the tick runs again
// without it: it stays queued until a tick succeeds, so it would otherwise stop
// the round for everyone.
func Step(state *World, queued []Action) (*World, []Event) {
	broken := map[int]bool{}
	for {
		w, events, failed := tryStep(state, queued, broken)
		if failed < 0 {
			return w, events
		}
		broken[failed] = true
	}
}

// tryStep returns the index of the action that panicked, or -1. Panics outside
// of actions are not caught.
func tryStep(state *World, queued []Action, broken map[int]bool) (w *World, events []Event, failed int) {
	applying := -1
	defer func() {
		if applying < 0 {
			return
		}
		if p := recover(); p != nil {
			slog.Error("action panicked", "action", queued[applying].Kind, "company", queued[applying].CompanyID,
				"err", p, "stack", string(debug.Stack()))
			failed = applying
		}
	}()
	w = state.Clone()
	w.Tick++

	advance(w, w.Tick*w.TickSeconds(), &events)
	finishMegaprojects(w, &events)
	for i, action := range queued {
		if broken[i] {
			emit(&events, w, "action_rejected", action.CompanyID, map[string]any{
				"action": action.Kind, "reason": "internal_error",
			})
			continue
		}
		applying = i
		applyAction(w, action, &events)
	}
	applying = -1
	for i := range w.Companies {
		produce(w, &w.Companies[i], &events)
	}
	clearMarket(w, &events)
	warnOfPrices(w, &events)
	expireOffers(w, &events)
	if w.Tick%w.TicksPerDay == 0 {
		npcDay(w)
		driftMorale(w)
		fadeDistrust(w)
		deliverContracts(w, &events)
		settleCompute(w, &events)
		wearModules(w, &events)
		payBrokers(w, &events)
		payDay(w, &events)
		payDividends(w, &events)
		bailOut(w, &events)
		settleLoans(w, &events)
		checkDumping(w, &events)
		dailyMarket(w)
		whisper(w, &events)
		settleGray(w, &events)
		listGray(w)
		announceTenders(w, &events)
		if w.Interviewing {
			requestInterviews(w, &events)
		}
	} else if computeSaleDue(w) {
		settleCompute(w, &events)
	}
	for i := range w.Companies {
		installWaiting(w, &w.Companies[i], &events)
	}
	runTenders(w, &events)
	resumeOrders(w)
	for i := range w.Companies {
		startWaiting(w, &w.Companies[i], &events)
	}
	return w, events, -1
}

// eventTick is the tick an event belongs to: one that happens between two
// ticks counts toward the next.
func (w *World) eventTick() int64 {
	if w.Time > w.Tick*w.TickSeconds() {
		return w.Tick + 1
	}
	return w.Tick
}

func emit(events *[]Event, w *World, kind string, companyID int64, payload map[string]any) {
	*events = append(*events, Event{Tick: w.eventTick(), Kind: kind, CompanyID: companyID, Payload: payload})
}

func applyAction(w *World, action Action, events *[]Event) {
	if action.CompanyID != 0 && w.Company(action.CompanyID) == nil {
		return
	}
	var rejection *Rejection
	if err := perform(w, action, events); errors.As(err, &rejection) {
		emit(events, w, "action_rejected", action.CompanyID, map[string]any{
			"action": action.Kind, "reason": rejection.Reason,
		})
	} else if err != nil {
		panic(err)
	}
}

// perform runs the action and emits its event, or returns why it was refused.
// A construction slot it frees, or money it brings in, starts queued
// constructions right away.
func perform(w *World, action Action, events *[]Event) error {
	if action.CompanyID == 0 {
		switch action.Kind {
		case "world_event":
			return startWorldEvent(w, action.Params, events)
		case "rate_release":
			return rateRelease(w, action.Params, events)
		case "verdict":
			return giveVerdict(w, action.Params, events)
		case "interview_questions":
			return askInterview(w, action.Params)
		case "rate_interview":
			return rateInterview(w, action.Params, events)
		}
		return reject("unknown_action")
	}
	c := w.Company(action.CompanyID)
	if c == nil {
		return reject("unknown_company")
	}
	run, ok := actions[action.Kind]
	if !ok {
		return reject("unknown_action")
	}
	if againstParent(c, action) {
		return reject("parent_company")
	}
	payload, err := run(w, c, action.Params)
	if err != nil {
		return err
	}
	if action.Kind == "press_release" {
		*events = append(*events, Event{Tick: w.eventTick(), Kind: "press_release", CompanyID: c.ID, Payload: payload, Public: true})
		return nil
	}
	if action.Kind == "announce" {
		*events = append(*events, Event{Tick: w.eventTick(), Kind: "statement", CompanyID: c.ID, Payload: payload, Public: true})
		return nil
	}
	if public, ok := payload[publicKey].(Event); ok {
		delete(payload, publicKey)
		*events = append(*events, public)
	}
	other, notify := payload[notifyKey].(int64)
	kind, _ := payload[notifyKindKey].(string)
	delete(payload, notifyKey)
	delete(payload, notifyKindKey)
	emit(events, w, action.Kind+"_done", c.ID, payload)
	if notify {
		emit(events, w, kind, other, maps.Clone(payload))
	}
	startWaiting(w, c, events)
	return nil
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

func hire(w *World, c *Company, p Params) (map[string]any, error) {
	count, err := intParam(p, "count", 1, 100)
	if err != nil {
		return nil, err
	}
	if c.Engineers+c.WantedEngineers+count > c.plannedOffice() {
		return nil, reject("no_office_space")
	}
	c.WantedEngineers += count
	hired := c.hireWanted()
	payload := map[string]any{"count": hired, "engineers": c.Engineers}
	if c.WantedEngineers > 0 {
		payload["waiting"] = c.WantedEngineers
	}
	return payload, nil
}

// plannedOffice is the room for engineers once every office under way and in
// the queue is built.
func (c *Company) plannedOffice() int64 {
	var levels int64
	for _, b := range c.Buildings {
		if b.Kind == "office" {
			levels += b.Level
		}
	}
	for _, q := range c.Queue {
		if q.Kind == "office" {
			levels++
		}
	}
	return levels * Buildings["office"].Capacity
}

// hireWanted hires as many of the wanted engineers as there is room and money
// for, and returns how many.
func (c *Company) hireWanted() int64 {
	n := max(0, min(c.WantedEngineers, c.Capacity("office")-c.Engineers, c.Capital/HireCost))
	c.Capital -= n * HireCost
	c.Engineers += n
	c.WantedEngineers -= n
	return n
}

// startHiring hires those who wait for a finished office or for money.
func startHiring(w *World, c *Company, events *[]Event) {
	if c.WantedEngineers == 0 {
		return
	}
	if n := c.hireWanted(); n > 0 {
		emit(events, w, "engineers_hired", c.ID, map[string]any{"count": n, "engineers": c.Engineers})
	}
}

func cancelHiring(_ *World, c *Company, _ Params) (map[string]any, error) {
	if c.WantedEngineers == 0 {
		return nil, reject("no_hiring_waiting")
	}
	count := c.WantedEngineers
	c.WantedEngineers = 0
	return map[string]any{"count": count}, nil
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
	c.WantedEngineers = 0
	return map[string]any{"count": count, "engineers": c.Engineers}, nil
}

// configure sets what a lab or line makes. What only a level under way or in
// the queue allows is set once that level is built; until then the building
// must not run on it, or cancelling the construction would leave a low level
// making it.
func configure(w *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "building_id", 1, 1<<31)
	if err != nil {
		return nil, err
	}
	b := c.Building(id)
	field, choices := "grade", Grades
	switch {
	case b != nil && b.Kind == "assembly_line":
		field, choices = "product", Products
	case b == nil || b.Kind != "test_lab":
		return nil, reject("invalid_building_id")
	}
	setting, err := choiceParam(p, field, choices)
	if err != nil {
		return nil, err
	}
	if SettingLevel(b.Kind, setting) > c.PlannedLevel(b) {
		return nil, reject("level_too_low")
	}
	payload := map[string]any{"building_id": b.ID, field: setting}
	current := cmp.Or(b.Setting, map[string]string{"grade": "commodity", "product": "dimm"}[field])
	if b.Constructing && setting == current {
		b.NextSetting = ""
		return payload, nil
	}
	if b.Constructing || SettingLevel(b.Kind, setting) > b.Level {
		b.NextSetting = setting
		payload["later"] = true
		return payload, nil
	}
	if b.Kind == "test_lab" && setting != current {
		b.DownUntil = max(b.DownUntil, w.Time+SwitchDowntimeSeconds/w.SpeedFactor())
	}
	b.Setting, b.NextSetting = setting, ""
	return payload, nil
}

// SettingLevel is the least level at which a building of kind can run on the
// setting.
func SettingLevel(kind, setting string) int64 {
	if kind == "assembly_line" {
		return max(1, Recipes[setting].MinLevel)
	}
	return max(1, MinTestLabLevel[setting])
}

// PlannedLevel is the building's level once all its constructions are done.
func (c *Company) PlannedLevel(b *Building) int64 { return b.Level + c.QueuedUpgrades(b.ID) }

func (b *Building) applyNextSetting() {
	if b.NextSetting != "" && SettingLevel(b.Kind, b.NextSetting) <= b.Level {
		b.Setting, b.NextSetting = b.NextSetting, ""
	}
}

// dropNextSetting forgets a setting that no construction leads to anymore.
func (c *Company) dropNextSetting(b *Building) {
	if b.NextSetting != "" && SettingLevel(b.Kind, b.NextSetting) > c.PlannedLevel(b) {
		b.NextSetting = ""
	}
}

// pause stops a producer until resume: it uses no goods, power or engineers,
// but its maintenance goes on.
func pause(_ *World, c *Company, p Params) (map[string]any, error) { return setPaused(c, p, true) }

func resume(_ *World, c *Company, p Params) (map[string]any, error) { return setPaused(c, p, false) }

// limitOutput lets a producer make only part of its output, so that goods can
// be split between a line and the exchange.
func limitOutput(_ *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "building_id", 1, 1<<31)
	if err != nil {
		return nil, err
	}
	b := c.Building(id)
	if b == nil || !IsProducer(b.Kind) {
		return nil, reject("invalid_building_id")
	}
	percent, err := intParam(p, "percent", 1, 100)
	if err != nil {
		return nil, err
	}
	b.Limit = percent % 100
	return map[string]any{"building_id": b.ID, "percent": percent}, nil
}

func setPaused(c *Company, p Params, paused bool) (map[string]any, error) {
	id, err := intParam(p, "building_id", 1, 1<<31)
	if err != nil {
		return nil, err
	}
	b := c.Building(id)
	if b == nil || !IsProducer(b.Kind) {
		return nil, reject("invalid_building_id")
	}
	b.Paused = paused
	return map[string]any{"building_id": b.ID}, nil
}

// IsProducer tells whether buildings of kind make goods and so draw power and
// need engineers while they run.
func IsProducer(kind string) bool {
	return kind == "fab" || kind == "test_lab" || kind == "assembly_line" || kind == "data_hall"
}

func produce(w *World, c *Company, events *[]Event) {
	power := c.Capacity("grid")
	engineers := c.Engineers
	// Buildings are appended in id order, so this already is the stable order in
	// which producers claim power and engineers.
	for i := range c.Buildings {
		b := &c.Buildings[i]
		if !IsProducer(b.Kind) || !b.Operational() {
			continue
		}
		spec := Buildings[b.Kind]
		needPower := b.PowerNeed()
		needEngineers := spec.Engineers * b.Level
		var reason, short string
		running := false
		share := int64(1000)
		if needPower > power {
			share, short = max(0, power)*1000/needPower, "no_power"
		}
		if staffed := max(0, engineers) * 1000 / needEngineers; staffed < share {
			share, short = staffed, "no_engineers"
		}
		switch {
		case b.Paused:
			reason = "paused"
		case b.Kind == "data_hall" && b.InstalledModules() == 0:
			// An empty hall must not take the power from the producers after it.
			reason = "no_modules"
		case w.Time < b.DownUntil:
			reason = "retooling"
		case share == 0:
			reason = short
		default:
			running = true
			b.setShare(w, c, short, share, events)
			power -= needPower * share / 1000
			engineers -= min(needEngineers, engineers)
			switch b.Kind {
			case "fab":
				reason = runFab(w, c, b)
			case "test_lab":
				reason = runTestLab(w, c, b)
			case "data_hall":
				reason = runHall(w, c, b)
			default:
				reason = runAssembly(w, c, b)
			}
			if reason == "" {
				c.PowerUsed += needPower * share / 1000
			}
		}
		if !running {
			b.ShortOf, b.Share = "", 0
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

// setShare notes that the building runs only in part, and reports when that
// begins or its cause changes.
func (b *Building) setShare(w *World, c *Company, short string, share int64, events *[]Event) {
	if short == "" {
		share = 0
	}
	if short != "" && short != b.ShortOf {
		emit(events, w, "building_slowed", c.ID, map[string]any{
			"building_id": b.ID, "kind": b.Kind, "reason": short, "percent": share / 10,
		})
	}
	b.ShortOf, b.Share = short, share
}

// takeDailyQuota advances the building's accumulator and returns the whole units
// due this tick. Most ticks owe zero units; callers keep the previous idle reason
// then, or it would flap between running and idle every few ticks. A building
// that finished during the tick counts only the seconds since.
func takeDailyQuota(w *World, c *Company, b *Building) int64 {
	seconds := max(0, min(w.TickSeconds(), w.Time-max(b.ReadyAt, b.DownUntil)))
	b.Progress += b.Running(c.OutputPerDay(b)) * w.SpeedFactor() * seconds
	due := b.Progress / DaySeconds
	b.Progress %= DaySeconds
	return due
}

func carriedReason(b *Building) string {
	switch b.IdleReason {
	case "no_wafers", "no_chips", "no_cash", "storage_full":
		return b.IdleReason
	}
	return ""
}

func runFab(w *World, c *Company, b *Building) string {
	due := takeDailyQuota(w, c, b)
	if due == 0 {
		return carriedReason(b)
	}
	made := min(due, c.FreeStorage())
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
	perWafer := ChipsPerWafer[grade]
	due := takeDailyQuota(w, c, b)
	if due == 0 {
		return carriedReason(b)
	}
	wafers := min(due, max(0, c.Amount(Wafer)-w.Reserved(c, Wafer)))
	reason := ""
	if wafers < due {
		reason = "no_wafers"
	}
	if room := c.FreeStorage() / (perWafer - 1); wafers > room {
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

// runAssembly turns chips into modules, paying the part of each module from
// capital and losing the archetype's scrap. Modules take less room than their chips, so storage never stops it.
func runAssembly(w *World, c *Company, b *Building) string {
	product := b.Setting
	if product == "" {
		product = "dimm"
	}
	r := Recipes[product]
	due := takeDailyQuota(w, c, b)
	if due == 0 {
		return carriedReason(b)
	}
	perModule := ChipMilliPerModule(product, c.Archetype)
	chips := max(0, c.Amount(r.Chip)-w.Reserved(c, r.Chip))
	made := min(due, (chips*1000+b.ChipCredit)/perModule)
	reason := ""
	if made < due {
		reason = "no_chips"
	}
	if affordable := max(0, c.Capital) / r.PartCost; made > affordable {
		made = affordable
		reason = "no_cash"
	}
	if made > 0 {
		need := made*perModule - b.ChipCredit
		used := max(0, (need+999)/1000)
		b.ChipCredit = used*1000 - need
		c.Add(r.Chip, -used)
		c.Add(Module(product), made)
		c.Capital -= made * r.PartCost
		c.Stats.Parts += made * r.PartCost
		count(&c.Stats.Produced, Module(product), made)
	}
	return reason
}

// upgradeNode moves a fab to the advanced process node: it pays for it now
// and stands still for the downtime.
func upgradeNode(w *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "building_id", 1, 1<<31)
	if err != nil {
		return nil, err
	}
	b := c.Building(id)
	if b == nil || b.Kind != "fab" {
		return nil, reject("invalid_building_id")
	}
	if !b.Operational() || w.Time < b.DownUntil {
		return nil, reject("building_busy")
	}
	if b.Node > 0 {
		return nil, reject("max_node")
	}
	cost := NodeCost(b, c.Archetype)
	if c.Capital < cost {
		return nil, reject("not_enough_capital")
	}
	c.Capital -= cost
	c.Stats.Invested += cost
	b.Node = 1
	b.DownUntil = w.Time + NodeDowntimeDays*DaySeconds/w.SpeedFactor()
	return map[string]any{"building_id": b.ID, "cost": cost, "down_until": b.DownUntil}, nil
}
