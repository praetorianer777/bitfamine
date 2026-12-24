// Package rival lets the LLM play a company like a person: it builds, hires,
// produces and trades under the same rules, and is ranked with everyone.
//
// Each turn the LLM gets its company's situation, the rules and the scoring,
// and picks up to MaxActions actions from what the company can do now. The
// engine still checks every action; rejections show up in the next turn's
// facts. Without the LLM, or when its answer is unusable, the bot strategy
// written for the company's archetype plays the turn.
package rival

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/praetorianer777/bitfamine/internal/bot"
	"github.com/praetorianer777/bitfamine/internal/deal"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/llm"
	"github.com/praetorianer777/bitfamine/internal/score"
)

// MaxActions caps the actions of one turn.
const MaxActions = 4

type Style struct {
	Key  string
	Hint string
}

var styles = []Style{
	{"builder", "You grow fast: reinvest most of your money into fabs, test labs and the grid and staff they need."},
	{"hbm", "You go for HBM, which counts double in the market share: get a test lab to level 2 early and make and sell HBM."},
	{"careful", "You keep a reserve of several days of salaries, avoid idle buildings and grow step by step."},
}

// Styles lists the play styles in a stable order.
func Styles() []string {
	keys := make([]string, len(styles))
	for i, s := range styles {
		keys[i] = s.Key
	}
	return keys
}

func styleHint(key string) string {
	for _, s := range styles {
		if s.Key == key {
			return s.Hint
		}
	}
	return styles[0].Hint
}

// Handler runs LLM players' turns from the job queue.
func Handler() jobs.Handler {
	return jobs.Handler{Run: run, Fallback: fallback}
}

func run(ctx context.Context, env *jobs.Env, job jobs.Job) error {
	t, err := prepare(ctx, env.DB(), job)
	if err != nil || t == nil {
		return err
	}
	call, err := env.Chat(ctx, t.Request())
	if err != nil {
		return err
	}
	actions, err := t.Parse(call.Response.Content)
	if err != nil {
		if rerr := env.Reject(ctx, call, err.Error()); rerr != nil {
			return rerr
		}
		return err
	}
	actions = append(bot.Defend(t.World, t.Company), actions...)
	return game.QueueNPCActions(ctx, env.DB(), job.RoundID, t.Company.ID, job.ID, actions, time.Now())
}

func fallback(ctx context.Context, conn *sql.DB, job jobs.Job) error {
	t, err := prepare(ctx, conn, job)
	if err != nil || t == nil {
		return err
	}
	return game.QueueNPCActions(ctx, conn, job.RoundID, t.Company.ID, job.ID, t.Fallback(), time.Now())
}

func prepare(ctx context.Context, conn *sql.DB, job jobs.Job) (*Turn, error) {
	r, err := game.GetRound(ctx, conn, job.RoundID)
	if err != nil || r == nil || r.Status != "running" {
		return nil, err
	}
	w, err := game.State(ctx, conn, r)
	if err != nil {
		return nil, err
	}
	c := w.Company(job.SubjectID)
	if c == nil || c.Strategy != game.LLMStrategy {
		return nil, nil
	}
	events, err := game.EventsFor(ctx, conn, r.ID, c.ID, false, 80)
	if err != nil {
		return nil, err
	}
	return Plan(w, c, r.TotalTicks, Remember(w, events)), nil
}

// Turn is what an LLM player decides from in one turn.
type Turn struct {
	World      *engine.World
	Company    *engine.Company
	TotalTicks int64
	Memory     []string
	// Proposals are the contract offers the company may open this turn.
	Proposals []deal.Proposal
	shapes    []any
}

// Plan works out the company's options now.
func Plan(w *engine.World, c *engine.Company, totalTicks int64, memory []string) *Turn {
	t := &Turn{World: w, Company: c, TotalTicks: totalTicks, Memory: memory}
	t.Proposals = deal.Proposals(w, c, func(partner *engine.Company) deal.Envelope {
		return deal.ForCompany(w, c, partner)
	}, true)
	t.shapes = t.options()
	for _, p := range t.Proposals {
		t.shapes = append(t.shapes, p.Shape(nil))
	}
	return t
}

// Fallback is the bot strategy for the company's archetype.
func (t *Turn) Fallback() []engine.Action {
	s, ok := bot.ForArchetype(t.Company.Archetype)
	if !ok {
		return nil
	}
	return bot.Play(t.World, t.Company, s.Name)
}

func shape(action string, props map[string]any, required ...string) map[string]any {
	props["action"] = map[string]any{"const": action}
	return map[string]any{"type": "object", "additionalProperties": false, "properties": props,
		"required": append([]string{"action"}, required...)}
}

func enum[T any](values []T) map[string]any { return map[string]any{"enum": values} }

func intRange(lo, hi int64) map[string]any {
	return map[string]any{"type": "integer", "minimum": lo, "maximum": hi}
}

func priceRange(lo, hi int64) map[string]any {
	return map[string]any{"type": "number", "minimum": float64(lo) / 100, "maximum": float64(hi) / 100}
}

func (t *Turn) freeOffice() int64 {
	return max(0, t.Company.Capacity("office")-t.Company.Engineers)
}

func (t *Turn) constructing() int {
	n := 0
	for _, b := range t.Company.Buildings {
		if !b.Operational() {
			n++
		}
	}
	return n
}

// priceBounds are the prices an order may name: wide enough to trade with
// anyone, narrow enough that a typo cannot give goods away.
func priceBounds(w *engine.World, item, side string) (int64, int64) {
	bid, ask := engine.WorldBid(w, item), engine.WorldAsk(w, item)
	if side == "sell" {
		return max(engine.MinPrice, bid*7/10), ask * 3 / 2
	}
	return max(engine.MinPrice, bid/2), ask * 6 / 5
}

// spendable is the capital above three days of running costs. A small model
// spends down to zero and then cannot pay its salaries, so options are
// bounded by this instead of the whole capital.
func (t *Turn) spendable() int64 {
	return t.Company.Capital - 3*engine.DailyCosts(t.World, t.Company).Total
}

// planned sums a figure over the company's producers, finished or not.
func (t *Turn) planned(f func(spec engine.BuildingSpec, level int64) int64) int64 {
	var sum int64
	for _, b := range t.Company.Buildings {
		if engine.IsProducer(b.Kind) {
			sum += f(engine.Buildings[b.Kind], b.Level)
		}
	}
	return sum
}

func (t *Turn) levels(kind string) int64 {
	var sum int64
	for _, b := range t.Company.Buildings {
		if b.Kind == kind {
			sum += b.Level
		}
	}
	return sum
}

// needed says whether more of a support building would serve a purpose: a
// warehouse once storage is half full, a grid or office once the producers,
// built or under construction, leave less room than one more fab needs.
// Small models otherwise build them by the dozen.
func (t *Turn) needed(kind string) bool {
	c := t.Company
	fab := engine.Buildings["fab"]
	if c.Archetype == "data_center" {
		fab = engine.Buildings["data_hall"]
	}
	switch kind {
	case "warehouse":
		return c.StoredUnits()*2 > engine.Buildings["warehouse"].Capacity*t.levels("warehouse")
	case "grid":
		power := t.planned(func(s engine.BuildingSpec, l int64) int64 { return s.PowerKW * l })
		return engine.Buildings["grid"].Capacity*t.levels("grid")-power < fab.PowerKW
	case "office":
		staff := t.planned(func(s engine.BuildingSpec, l int64) int64 { return s.Engineers * l })
		return engine.Buildings["office"].Capacity*t.levels("office")-staff < fab.Engineers
	}
	return true
}

func (t *Turn) options() []any {
	w, c := t.World, t.Company
	spendable := t.spendable()
	var shapes []any
	if t.constructing() < c.MaxSites() {
		var kinds []string
		for _, kind := range engine.BuildingKinds {
			if kind != "test_lab" && kind != "assembly_line" && kind != "data_hall" && (kind != "fab" || c.Archetype != "data_center") && t.needed(kind) && c.LevelCost(kind, 1) <= spendable {
				kinds = append(kinds, kind)
			}
		}
		if len(kinds) > 0 {
			shapes = append(shapes, shape("build", map[string]any{"kind": enum(kinds)}, "kind"))
		}
		// A lab without a fab has to buy every wafer, the dead end small
		// models walked into most.
		if t.levels("fab") > 0 && c.LevelCost("test_lab", 1) <= spendable {
			var grades []string
			for _, g := range engine.Grades {
				if engine.MinTestLabLevel[g] <= 1 {
					grades = append(grades, g)
				}
			}
			shapes = append(shapes, shape("build", map[string]any{
				"kind": map[string]any{"const": "test_lab"}, "grade": enum(grades)}, "kind", "grade"))
		}
		if t.assembles() && c.LevelCost("assembly_line", 1) <= spendable {
			var products []string
			for _, p := range engine.Products {
				if engine.Recipes[p].MinLevel <= 1 {
					products = append(products, p)
				}
			}
			shapes = append(shapes, shape("build", map[string]any{
				"kind": map[string]any{"const": "assembly_line"}, "product": enum(products)}, "kind", "product"))
		}
		// A hall only pays for a data center, and only once the halls it has
		// are full.
		if c.Archetype == "data_center" && t.freeSlots() == 0 && c.LevelCost("data_hall", 1) <= spendable {
			shapes = append(shapes, shape("build", map[string]any{"kind": map[string]any{"const": "data_hall"}}, "kind"))
		}
		var upgradable []int64
		for _, b := range c.Buildings {
			if b.Operational() && b.Level < engine.MaxBuildingLevel && t.needed(b.Kind) &&
				c.LevelCost(b.Kind, b.Level+1) <= spendable {
				upgradable = append(upgradable, b.ID)
			}
		}
		if len(upgradable) > 0 {
			shapes = append(shapes, shape("upgrade", map[string]any{"building_id": enum(upgradable)}, "building_id"))
		}
	}
	if c.Project == nil {
		var tracks []string
		for _, track := range engine.ResearchTracks {
			if level := c.Research[track] + 1; level <= engine.MaxResearchLevel && engine.ResearchCost(level) <= spendable {
				tracks = append(tracks, track)
			}
		}
		if len(tracks) > 0 {
			shapes = append(shapes, shape("research", map[string]any{"track": enum(tracks)}, "track"))
		}
	}
	if m := c.Megaproject; m.ReadyAt == 0 && m.Stage < engine.MegaprojectStages && engine.MegaprojectCost(m.Stage+1) <= spendable &&
		w.Time+engine.MegaprojectSeconds(w) <= t.TotalTicks*w.TickSeconds() {
		shapes = append(shapes, shape("megaproject", map[string]any{}))
	}
	if c.Focus == "" && engine.FocusOpen(w) {
		shapes = append(shapes, shape("choose_focus", map[string]any{"kind": enum(engine.Focuses)}, "kind"))
	}
	for _, d := range w.Tenders {
		if _, bid := d.Bids[c.ID]; d.Open(w) && (bid || d.Deposit <= spendable) {
			shapes = append(shapes, shape("bid_tender", map[string]any{
				"tender_id": map[string]any{"const": d.ID}, "price": priceRange(engine.MinPrice, d.MaxPrice)}, "tender_id", "price"))
		}
	}
	var campaigns []string
	for _, item := range engine.SegmentItems {
		if c.Stats.SoldValue[item] > 0 && engine.RunningCampaign(w, item, c.ID) == nil && engine.CampaignCost(w, item) <= spendable {
			campaigns = append(campaigns, deal.ItemKey(item))
		}
	}
	if len(campaigns) > 0 {
		shapes = append(shapes, shape("campaign", map[string]any{"item": enum(campaigns)}, "item"))
	}
	for _, r := range t.stakes() {
		shapes = append(shapes, shape("buy_shares", map[string]any{
			"company_id": map[string]any{"const": r.target.ID}, "count": intRange(1, r.shares)}, "company_id", "count"))
	}
	if n := min(t.freeOffice(), spendable/engine.HireCost); n > 0 {
		shapes = append(shapes, shape("hire", map[string]any{"count": intRange(1, n)}, "count"))
	}
	if spare := c.Engineers - t.planned(func(s engine.BuildingSpec, l int64) int64 { return s.Engineers * l }); spare > 0 {
		shapes = append(shapes, shape("fire", map[string]any{"count": intRange(1, spare)}, "count"))
	}
	for _, b := range c.Buildings {
		switch b.Kind {
		case "test_lab":
			if grades := t.betterGrades(b); len(grades) > 0 {
				shapes = append(shapes, shape("configure", map[string]any{
					"building_id": map[string]any{"const": b.ID}, "grade": enum(grades)}, "building_id", "grade"))
			}
		case "assembly_line":
			if products := t.betterProducts(b); len(products) > 0 {
				shapes = append(shapes, shape("configure", map[string]any{
					"building_id": map[string]any{"const": b.ID}, "product": enum(products)}, "building_id", "product"))
			}
		case "data_hall":
			room := b.Slots() - b.InstalledModules()
			var items []string
			var held int64
			for _, item := range engine.HallModules {
				if n := c.Amount(item); n > 0 {
					items = append(items, deal.ItemKey(item))
					held = max(held, n)
				}
			}
			if b.Operational() && room > 0 && len(items) > 0 {
				shapes = append(shapes, shape("install", map[string]any{
					"building_id": map[string]any{"const": b.ID}, "item": enum(items), "amount": intRange(1, min(room, held)),
				}, "building_id", "item", "amount"))
			}
		}
	}
	for _, item := range engine.Items {
		if held := c.Amount(item); held > 0 {
			lo, hi := priceBounds(w, item, "sell")
			shapes = append(shapes, shape("sell", map[string]any{
				"item": map[string]any{"const": deal.ItemKey(item)}, "amount": intRange(1, held), "price": priceRange(lo, hi),
			}, "item", "amount", "price"))
		}
		if !t.buys(item) {
			continue
		}
		lo, hi := priceBounds(w, item, "buy")
		if n := min(c.FreeStorage(), spendable/max(lo, 1)); n > 0 {
			shapes = append(shapes, shape("buy", map[string]any{
				"item": map[string]any{"const": deal.ItemKey(item)}, "amount": intRange(1, n), "price": priceRange(lo, hi),
			}, "item", "amount", "price"))
		}
	}
	var orders []int64
	for _, o := range w.Market.Orders {
		if o.CompanyID == c.ID {
			orders = append(orders, o.ID)
		}
	}
	if len(orders) > 0 {
		shapes = append(shapes, shape("cancel", map[string]any{"order_id": enum(orders)}, "order_id"))
	}
	return shapes
}

type stake struct {
	target *engine.Company
	shares int64
}

// stakes are the companies t may buy shares of now, with how many. It stays
// below the notice: a takeover is a fight the model has no plan for.
func (t *Turn) stakes() []stake {
	w, c := t.World, t.Company
	if c.ParentID != 0 || engine.SharesClosed(w) || w.Tick < engine.SharesOpenTick(w) {
		return nil
	}
	var out []stake
	for i := range w.Companies {
		target := &w.Companies[i]
		if target.ID == c.ID || target.IsNPC {
			continue
		}
		var today int64
		if c.SharesDay.Day == w.Tick/w.TicksPerDay {
			today = c.SharesDay.Bought[target.ID]
		}
		n := min(engine.NoticeShares-1-target.Shares[c.ID], engine.SharesPerDay(w)-today, target.OwnShares())
		for n > 0 && engine.ShareCost(w, target, n) > t.spendable() {
			n--
		}
		if n > 0 {
			out = append(out, stake{target, n})
		}
	}
	return out
}

// Schema allows a short plan and up to MaxActions of this turn's options.
func (t *Turn) Schema() json.RawMessage {
	actions := map[string]any{"type": "array", "maxItems": MaxActions}
	if len(t.shapes) > 0 {
		actions["items"] = map[string]any{"oneOf": t.shapes}
	} else {
		actions["maxItems"] = 0
	}
	data, _ := json.Marshal(map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"plan", "actions"},
		"properties": map[string]any{
			"plan":    map[string]any{"type": "string", "maxLength": 300},
			"actions": actions,
		},
	})
	return data
}

func cr(cents int64) string { return engine.FormatCredits(cents) }

func percent(bps int64) string { return fmt.Sprintf("%g", float64(bps)/100) }

// Parse turns the LLM's reply into engine actions. Values are clamped to
// what the company has; the engine checks the rest.
func (t *Turn) Parse(content string) ([]engine.Action, error) {
	var reply struct {
		Plan    string `json:"plan"`
		Actions []struct {
			Action     string  `json:"action"`
			Kind       string  `json:"kind"`
			Grade      string  `json:"grade"`
			Product    string  `json:"product"`
			Track      string  `json:"track"`
			BuildingID int64   `json:"building_id"`
			Count      int64   `json:"count"`
			Item       string  `json:"item"`
			Amount     int64   `json:"amount"`
			Price      float64 `json:"price"`
			OrderID    int64   `json:"order_id"`
			CompanyID  int64   `json:"company_id"`
			TenderID   int64   `json:"tender_id"`
		} `json:"actions"`
	}
	if err := llm.Decode(content, llm.Lenient(t.Schema()), &reply); err != nil {
		return nil, err
	}
	var raw struct {
		Actions []json.RawMessage `json:"actions"`
	}
	if err := json.Unmarshal([]byte(content), &raw); err != nil {
		return nil, err
	}
	offered := false
	id := t.Company.ID
	var out []engine.Action
	add := func(kind string, p engine.Params) {
		out = append(out, engine.Action{CompanyID: id, Kind: kind, Params: p})
	}
	for i, a := range reply.Actions {
		switch a.Action {
		case "offer":
			var r deal.OfferReply
			if err := json.Unmarshal(raw.Actions[i], &r); err != nil {
				return nil, err
			}
			p, ok := deal.Find(t.Proposals, r.Offer)
			if !ok || offered {
				continue
			}
			terms, err := p.Terms(r, id)
			if err != nil {
				return nil, err
			}
			out = append(out, deal.OfferAction(terms, id, r.Message))
			offered = true
		case "build":
			p := engine.Params{"kind": a.Kind}
			switch a.Kind {
			case "test_lab":
				p["grade"] = a.Grade
			case "assembly_line":
				p["product"] = a.Product
			}
			add("build", p)
		case "upgrade":
			add("upgrade", engine.Params{"building_id": a.BuildingID})
		case "research":
			add("research", engine.Params{"track": a.Track})
		case "megaproject":
			add("megaproject", engine.Params{})
		case "campaign":
			add("campaign", engine.Params{"item": deal.ItemByKey(a.Item)})
		case "choose_focus":
			add("choose_focus", engine.Params{"focus": a.Kind})
		case "bid_tender":
			d := t.World.Tender(a.TenderID)
			if d == nil {
				continue
			}
			add("bid_tender", engine.Params{"tender_id": d.ID, "price": min(max(int64(a.Price*100+0.5), engine.MinPrice), d.MaxPrice)})
		case "buy_shares":
			add("buy_shares", engine.Params{"target_id": a.CompanyID, "shares": a.Count})
		case "hire":
			add("hire", engine.Params{"count": a.Count})
		case "fire":
			add("fire", engine.Params{"count": a.Count})
		case "configure":
			if a.Product != "" {
				add("configure", engine.Params{"building_id": a.BuildingID, "product": a.Product})
			} else {
				add("configure", engine.Params{"building_id": a.BuildingID, "grade": a.Grade})
			}
		case "sell", "buy":
			item := deal.ItemByKey(a.Item)
			// Lenient dropped the schema's price range; it holds here.
			low, high := priceBounds(t.World, item, a.Action)
			price := min(max(int64(a.Price*100+0.5), low), max(high, low))
			add("place_order", engine.Params{"item": item, "side": a.Action, "price": price, "amount": a.Amount})
		case "cancel":
			add("cancel_order", engine.Params{"order_id": a.OrderID})
		case "install":
			add("install", engine.Params{"building_id": a.BuildingID, "item": deal.ItemByKey(a.Item), "amount": a.Amount})
		}
	}
	return out, nil
}

// freeSlots counts the empty module slots in the company's finished halls.
func (t *Turn) freeSlots() int64 {
	var free int64
	for _, b := range t.Company.Buildings {
		if b.Kind == "data_hall" && b.Operational() {
			free += b.Slots() - b.InstalledModules()
		}
	}
	return free
}

// Facts describes the company's situation, the rules and the scoring.
func (t *Turn) Facts() string {
	w, c := t.World, t.Company
	var b strings.Builder
	tpd := w.TicksPerDay
	minute := (w.Tick % tpd) * 24 * 60 / tpd
	fmt.Fprintf(&b, "Day %d of %d, %02d:%02d. A turn comes every %d hours.\n",
		w.Tick/tpd+1, t.TotalTicks/tpd, minute/60, minute%60, 24/game.NPCTurnsPerDay)
	for _, e := range engine.ActiveEvents(w) {
		what := map[string]string{engine.EventDemand: "world demand for " + deal.ItemName(e.Item),
			engine.EventSupply: "outside supply of " + deal.ItemName(e.Item), engine.EventPower: "the power price"}
		fmt.Fprintf(&b, "World event: %s %+d %% until day %d.\n", what[engine.EventCatalog[e.Kind].Effect],
			e.Percent, e.EndTick/tpd+1)
	}

	for _, e := range engine.ComingEvents(w) {
		fmt.Fprintf(&b, "Announced: %s of %s, %+d %% from day %d.\n", e.Kind, deal.ItemName(e.Item), e.Percent, e.StartTick/tpd+1)
	}

	fmt.Fprintf(&b, "\nYour company %s (%s). Capital %s cr. Engineers %d (office room for %d).\n",
		c.Name, c.Archetype, cr(c.Capital), c.Engineers, c.Capacity("office"))
	var power, staff int64
	for _, bl := range c.Buildings {
		if (bl.Kind == "fab" || bl.Kind == "test_lab") && bl.Operational() {
			spec := engine.Buildings[bl.Kind]
			power += spec.PowerKW * bl.Level
			staff += spec.Engineers * bl.Level
		}
	}
	fmt.Fprintf(&b, "Running fabs and labs need %d kW of %d kW grid capacity and %d engineers. Storage %d of %d units used.\n",
		power, c.Capacity("grid"), staff, c.StoredUnits(), c.Capacity("warehouse"))
	k := engine.DailyCosts(w, c)
	fmt.Fprintf(&b, "Due at the coming midnight: %s cr (salaries %s, power %s, maintenance %s, storage %s).\n",
		cr(k.Total), cr(k.Salaries), cr(k.Power), cr(k.Maintenance), cr(k.Storage))
	b.WriteString(t.situation())
	b.WriteString("Buildings:\n")
	for _, bl := range c.Buildings {
		state := "ready"
		switch {
		case !bl.Operational():
			state = fmt.Sprintf("under construction, ready in %s", duration(bl.ReadyAt-w.Time))
		case bl.IdleReason != "":
			state = "idle: " + bl.IdleReason
		case bl.Kind == "fab" || bl.Kind == "test_lab":
			state = "running"
		}
		grade := ""
		if bl.Kind == "test_lab" {
			g := bl.Setting
			if g == "" {
				g = "commodity"
			}
			grade = " making " + g
		}
		upgrade := ""
		if bl.Level < engine.MaxBuildingLevel {
			upgrade = fmt.Sprintf(", upgrade to level %d costs %s cr", bl.Level+1, cr(c.LevelCost(bl.Kind, bl.Level+1)))
		}
		fmt.Fprintf(&b, "- #%d %s level %d%s, %s%s\n", bl.ID, bl.Kind, bl.Level, grade, state, upgrade)
	}
	var stock []string
	for _, item := range engine.Items {
		if n := c.Amount(item); n > 0 {
			stock = append(stock, fmt.Sprintf("%d %s", n, deal.ItemName(item)))
		}
	}
	if len(stock) == 0 {
		stock = []string{"nothing"}
	}
	fmt.Fprintf(&b, "Stock: %s.\n", strings.Join(stock, ", "))
	for _, o := range w.Market.Orders {
		if o.CompanyID == c.ID {
			fmt.Fprintf(&b, "Open order #%d: %s %d %s at %s cr.\n", o.ID, o.Side, o.Amount, deal.ItemName(o.Item), cr(o.Price))
		}
	}

	b.WriteString("\nMarket in cr per unit (the world market buys at its bid and sells at its ask; other companies may pay more or sell for less):\n")
	for _, item := range engine.Items {
		last := "none yet"
		if p, ok := w.Market.LastTrade[item]; ok {
			last = cr(p)
		}
		fmt.Fprintf(&b, "- %s: bid %s, ask %s, last trade %s\n", deal.ItemName(item),
			cr(engine.WorldBid(w, item)), cr(engine.WorldAsk(w, item)), last)
	}
	for _, k := range w.Contracts {
		if k.Status == engine.ContractActive && k.Terms.Party(c.ID) {
			fmt.Fprintf(&b, "Contract #%d: %s; %d of %d deliveries made, %d short in a row.\n",
				k.ID, deal.Describe(w, k.Terms), k.Deliveries, k.Terms.Days, k.Shortfalls)
		}
	}
	for _, o := range w.Offers {
		if o.From == c.ID {
			fmt.Fprintf(&b, "Your open contract offer to %s: %s.\n", w.Company(o.To).Name, deal.Describe(w, o.Terms))
		}
	}
	if len(t.Proposals) > 0 {
		b.WriteString("\nYou may also offer at most one delivery contract this turn (action \"offer\"); goods you promise must be in stock or made in time, within these limits, " +
			"with a message of " + deal.MessageHint + ". " +
			"Contract partners answer, may counter, and deliveries happen every midnight; a seller pays the penalty per " +
			"missing unit and after enough short deliveries in a row the contract breaks:\n")
		for _, p := range t.Proposals {
			fmt.Fprintf(&b, "- %s\n", p.Describe())
		}
	}
	if len(t.Memory) > 0 {
		b.WriteString("\nWhat happened since your last turns, newest first:\n")
		for _, m := range t.Memory {
			fmt.Fprintf(&b, "- %s\n", m)
		}
	}
	return b.String()
}

// duration writes seconds as whole minutes or hours and minutes, rounded up.
func duration(seconds int64) string {
	minutes := (max(0, seconds) + 59) / 60
	if minutes < 60 {
		return fmt.Sprintf("%d minutes", minutes)
	}
	return fmt.Sprintf("%d h %02d min", minutes/60, minutes%60)
}

func rules(archetype string, speed int64) string {
	var b strings.Builder
	b.WriteString("Rules:\n")
	for _, kind := range engine.BuildingKinds {
		s := engine.Buildings[kind]
		fmt.Fprintf(&b, "- %s: costs %s cr, builds in %s", kind, cr(engine.LevelCost(kind, 1, archetype)),
			duration(engine.LevelBuildSeconds(kind, 1, speed)))
		switch kind {
		case "office":
			fmt.Fprintf(&b, ", room for %d engineers per level", s.Capacity)
		case "warehouse":
			fmt.Fprintf(&b, ", stores %d units per level", s.Capacity)
		case "grid":
			fmt.Fprintf(&b, ", supplies %d kW per level", s.Capacity)
		case "fab":
			fmt.Fprintf(&b, ", makes %d wafers a day per level, needs %d kW and %d engineers per level", s.OutputPerDay, s.PowerKW, s.Engineers)
		case "test_lab":
			fmt.Fprintf(&b, ", turns %d wafers a day per level into chips, needs %d kW and %d engineer per level", s.OutputPerDay, s.PowerKW, s.Engineers)
		case "assembly_line":
			fmt.Fprintf(&b, ", assembles %d modules a day per level from chips, needs %d kW and %d engineers per level", s.OutputPerDay, s.PowerKW, s.Engineers)
		case "data_hall":
			fmt.Fprintf(&b, ", holds %d modules per level that yield compute, needs %d kW and %d engineer per level while it runs", s.Capacity, s.PowerKW, s.Engineers)
		}
		b.WriteString("\n")
	}
	var chips []string
	for _, g := range engine.Grades {
		chips = append(chips, fmt.Sprintf("%d %s", engine.ChipsPerWafer[g], g))
	}
	fmt.Fprintf(&b, "- One wafer becomes %s chips, depending on the grade a test lab is set to. HBM needs a test lab of level %d. Switching a lab to another grade stops it for half a day.\n",
		strings.Join(chips, " or "), engine.MinTestLabLevel["hbm"])
	var modules []string
	for _, p := range engine.Products {
		r := engine.Recipes[p]
		m := fmt.Sprintf("%s from %d %s chips and a %s cr part", deal.ItemName(engine.Module(p)), r.Chips,
			strings.TrimPrefix(r.Chip, "chip:"), cr(r.PartCost))
		if r.MinLevel > 1 {
			m += fmt.Sprintf(" (line level %d)", r.MinLevel)
		}
		modules = append(modules, m)
	}
	fmt.Fprintf(&b, "- An assembly line makes %s; the part is paid from capital as it assembles.", strings.Join(modules, ", "))
	if archetype == "module_assembler" {
		b.WriteString(" Your lines scrap no chips.\n")
	} else {
		fmt.Fprintf(&b, " %d %% of the chips a line uses fail and are lost.\n", engine.AssemblyScrapPercent)
	}
	if core, ok := engine.CoreBuildings[archetype]; ok {
		fmt.Fprintf(&b, "- Producers outside your business (%s) cost %d %% more; the costs above include it.\n",
			strings.Join(core, ", "), engine.OffCoreSurchargePercent)
	} else if _, player := engine.StartKits[archetype]; player {
		fmt.Fprintf(&b, "- Every producer costs you %d %% more; the costs above include it.\n", engine.OffCoreSurchargePercent)
	}
	fmt.Fprintf(&b, "- A data center hall holds %d modules per level. An installed server RDIMM yields %d compute a day, an HBM stack %d; %s %% of the installed modules wear out every midnight. Compute cannot be stored: what tonight's compute contracts do not need goes to the AI market %d times a day at its bid, half of its demand from data centers first, as far as the market wants it, and what is left is lost.\n",
		engine.Buildings["data_hall"].Capacity, engine.ComputePerModule[engine.Module("rdimm")],
		engine.ComputePerModule[engine.Module("hbm_stack")], percent(engine.WearBPSPerDay*speed), engine.ComputeSalesPerDay)
	fmt.Fprintf(&b, "- Each level up adds the output of a new building for %d %% of its price, but takes %d.%d times as long as the level before. At most %d constructions run at once; more wait in a build queue of %d and start, paid then, when a slot frees.\n",
		engine.UpgradeCostPercent, engine.BuildTimeGrowthPercent/100, engine.BuildTimeGrowthPercent%100/10, engine.MaxConcurrentConstructions, engine.MaxQueuedConstructions)
	fmt.Fprintf(&b, "- Research runs one program at a time, up to level %d. The first level costs %s cr and each further one twice as much; half of what you pay counts as company value. Per level, process raises output by %d %%, efficiency lowers salaries, power and maintenance by %d %%, brand makes the world pay %s %% more for what you sell to it, and planning shortens constructions by %d %% and adds a construction site at levels 3 and 5.\n",
		engine.MaxResearchLevel, cr(engine.ResearchCost(1)), engine.ProcessPercentPerLevel, engine.EfficiencyPercentPerLevel,
		percent(engine.BrandBPSPerLevel), engine.PlanningPercentPerLevel)
	fmt.Fprintf(&b, "- A campaign wins you customers who buy one item from you only, a day %d %% of the world's demand for it, for %d days. It pays when you have more of the item than the world takes from you, and is wasted otherwise. It costs %d %% of what they can buy at the expected price.\n",
		engine.CampaignPercent, max(1, (engine.CampaignDays+speed-1)/speed), engine.CampaignCostPercent)
	fmt.Fprintf(&b, "- Each share of another company counts as 1 %% of that company's value at the end. You pay at least %d %% more than that, and more the more of its shares others already hold, so buy only from companies that will grow a lot, with money you cannot use otherwise.\n",
		engine.TakeoverPremium)
	fmt.Fprintf(&b, "- Hiring costs %s cr per engineer; each engineer earns %s cr a day, paid at midnight. A building without enough power or engineers makes only the part it has them for.\n",
		cr(engine.HireCost), cr(engine.SalaryPerDay*speed))
	fmt.Fprintf(&b, "- Also at midnight: power at %s cr per kW that running fabs and labs draw over the day (idle ones and spare grid capacity are free), maintenance of %s %% of each finished building's level cost a day, idle or not, and %s cr per unit a day stored above the warehouse capacity.\n",
		cr(engine.PowerCostPerKWDay*speed), percent(engine.MaintenanceBPSPerDay*speed), cr(engine.StorageCostPerUnitDay*speed))
	fmt.Fprintf(&b, "- Orders trade with other companies first, then with the world market at its quotes. The world buys up to its demand and sells up to its outside supply each day, always at its own quote and in equal shares for all companies, so a lower limit does not sell more. Nothing is sold below the world's bid; its prices drift toward a fair price from demand against supply, so selling more than the world wants lowers them for days, and they recover when supply falls. Sellers pay a %d %% fee. Orders expire after %d days.\n",
		engine.TradeFeeBPS/100, engine.OrderLifetimeDays)
	fmt.Fprintf(&b, "- At the end of the round you get up to %d points for company value (capital, goods and installed modules at the world bid and half of what your buildings cost) compared with the best company, up to %d for your share of all sales of chips, modules and compute by value, where HBM chips and stacks count %d times, up to %d for reputation, up to %d for the stages of your megaproject and up to %d for delivered tenders.\n",
		score.ValuePoints, score.MarketPoints, score.HBMWeight, score.ReputationPoints, score.ProjectPoints, score.TenderPoints)
	fmt.Fprintf(&b, "- The megaproject has %d stages, one after the other. Stage 1 costs %s cr, stage 2 twice as much, stage 3 three times as much and so on; three quarters of it count as company value. A stage takes %d hours, and only finished stages bring points: %d for the first, %d for the second and so on. The partners of each finished stage also buy from you, for the rest of the round and at the world bid, %d %% of an average company's share of the world demand for every item.\n",
		engine.MegaprojectStages, cr(engine.MegaprojectBaseCost), engine.MegaprojectSecondsPerStage/3600/speed, score.StagePoints(1), score.StagePoints(2), engine.PartnerPercent)
	fmt.Fprintf(&b, "- From the middle of the round on, corporations put out big orders (tenders). Bids are secret and the cheapest wins half a day later, but nobody who still owes an order. What the winner has to spare goes to the order at its price until it is complete. A delivered order brings points: all of them at the world's price at the announcement or above, fewer in proportion below. Whoever has not delivered everything %d days after the announcement loses the deposit and %d reputation. Bid only for what you can make or buy in time.\n",
		engine.TenderDays, engine.TenderFailedReputation)
	fmt.Fprintf(&b, "- From the middle of the round on you may choose a focus once, for good. mass: your buildings make %d %% more and customers of your own buy wafers, commodity and server chips and consumer DIMMs beyond the world's demand, but HBM sells for %d %% less. tech: the world pays %d %% more for HBM and modules you made, but buildings cost %d %% more. trade: customers of your own buy some of every item, two tenders at once, %d more contracts, but your buildings make %d %% less.\n",
		engine.MassOutputPercent, engine.MassHBMPercent, engine.TechPricePercent, engine.TechCostPercent, engine.TradeSlots, engine.TradeOutputPercent)
	return b.String()
}

// Request builds the LLM request for this turn.
func (t *Turn) Request() llm.Request {
	// The rules come first and the company last, so that llama.cpp can reuse
	// the cached prompt of other companies with the same archetype.
	system := fmt.Sprintf("You run a company in Bit Famine, a game about a memory chip shortage. "+
		"Other companies, run by people and bots, compete with you. Win by scoring the most points at the end. "+
		"Each turn, choose up to %d actions from the allowed ones, or none if waiting is best, and explain your plan in one or two sentences.\n\n%s\n"+
		"Your company is %s. %s",
		MaxActions, rules(t.Company.Archetype, t.World.SpeedFactor()), t.Company.Name, styleHint(t.Company.Persona))
	return llm.Request{
		Messages: []llm.Message{
			{Role: "system", Content: system},
			{Role: "user", Content: t.Facts() + "\nChoose your actions now."},
		},
		Schema:      t.Schema(),
		Temperature: 0.4,
		MaxTokens:   1000,
	}
}

// Remember sums up the company's recent events for the next turn, newest
// first: rejections with their reasons, finished buildings, idle buildings,
// trades and expired orders.
func Remember(w *engine.World, events []game.StoredEvent) []string {
	var memory []string
	since := w.Tick - w.TicksPerDay/2
	type key struct{ side, item string }
	trades := map[key][2]int64{}
	var order []key
	seenIdle := map[int64]bool{}
	for _, e := range events {
		if e.Tick < since {
			break
		}
		var p map[string]any
		if json.Unmarshal(e.Payload, &p) != nil {
			continue
		}
		num := func(k string) int64 {
			f, _ := p[k].(float64)
			return int64(f)
		}
		switch e.Kind {
		case "action_rejected":
			memory = append(memory, fmt.Sprintf("your %v was rejected: %v", p["action"], p["reason"]))
		case "building_completed":
			memory = append(memory, fmt.Sprintf("building #%d (%v) reached level %d", num("building_id"), p["kind"], num("level")))
		case "building_idle":
			if id := num("building_id"); !seenIdle[id] {
				seenIdle[id] = true
				memory = append(memory, fmt.Sprintf("building #%d (%v) stood idle: %v", id, p["kind"], p["reason"]))
			}
		case "order_expired":
			memory = append(memory, fmt.Sprintf("order #%d expired with %d units left", num("order_id"), num("amount")))
		case "overdrawn":
			memory = append(memory, "your capital went negative at payday")
		case "order_filled":
			k := key{fmt.Sprint(p["side"]), fmt.Sprint(p["item"])}
			if _, ok := trades[k]; !ok {
				order = append(order, k)
			}
			s := trades[k]
			trades[k] = [2]int64{s[0] + num("amount"), s[1] + num("amount")*num("price")}
		}
	}
	for _, k := range order {
		s := trades[k]
		verb := "bought"
		if k.side == "sell" {
			verb = "sold"
		}
		memory = append(memory, fmt.Sprintf("%s %d %s at %s cr on average", verb, s[0], deal.ItemName(k.item), cr(s[1]/s[0])))
	}
	return memory[:min(len(memory), 15)]
}

// Decide plays every LLM player that is due with its fallback strategy, for
// simulations without a database or LLM.
func Decide(w *engine.World, totalTicks int64) []engine.Action {
	var actions []engine.Action
	for i := range w.Companies {
		c := &w.Companies[i]
		if c.Strategy == game.LLMStrategy && game.NPCTurnDue(w.TicksPerDay, w.Tick, c.ID) {
			actions = append(actions, Plan(w, c, totalTicks, nil).Fallback()...)
		}
	}
	return slices.Clip(actions)
}

// buys says whether buying the item makes sense for the company: a broker
// trades everything, a producer buys only wafers, and only for test labs.
func (t *Turn) buys(item string) bool {
	return deal.Uses(t.Company, item)
}

// assembles says whether an assembly line would have chips to work with:
// the company tests chips itself or is a module assembler, which buys them.
func (t *Turn) assembles() bool {
	return t.levels("test_lab") > 0 || t.Company.Archetype == "module_assembler"
}

// moduleMargin is what one module earns over its chips at the world's ask
// and its part.
func (t *Turn) moduleMargin(product string) int64 {
	r := engine.Recipes[product]
	chips := engine.ChipMilliPerModule(product, t.Company.Archetype) * engine.WorldAsk(t.World, r.Chip) / 1000
	return engine.WorldBid(t.World, engine.Module(product)) - chips - r.PartCost
}

// betterProducts are the products the line can make that earn at least 10%
// more per module than its current one, or anything that earns when the
// current one does not.
func (t *Turn) betterProducts(line engine.Building) []string {
	current := line.Setting
	if current == "" {
		current = "dimm"
	}
	now := t.moduleMargin(current)
	var out []string
	for _, p := range engine.Products {
		then := t.moduleMargin(p)
		if p != current && engine.Recipes[p].MinLevel <= line.Level && then > 0 && (now <= 0 || then*10 >= now*11) {
			out = append(out, p)
		}
	}
	return out
}

// situation spells out what limits the company now, the reasoning a small
// model does not do on its own from the raw figures.
func (t *Turn) situation() string {
	w, c := t.World, t.Company
	var fabs, labs int64
	for _, bl := range c.Buildings {
		if bl.Operational() && bl.Kind == "fab" {
			fabs += bl.Level
		}
		if bl.Operational() && bl.Kind == "test_lab" {
			labs += bl.Level
		}
	}
	made := fabs * engine.Buildings["fab"].OutputPerDay
	tested := labs * engine.Buildings["test_lab"].OutputPerDay
	var b strings.Builder
	b.WriteString("Situation:\n")
	for _, track := range engine.ResearchTracks {
		if level := c.Research[track]; level > 0 {
			fmt.Fprintf(&b, "- Your %s research is at level %d.\n", track, level)
		}
	}
	if c.Project != nil {
		fmt.Fprintf(&b, "- You are researching %s level %d.\n", c.Project.Track, c.Project.Level)
	}
	if m := c.Megaproject; m.ReadyAt > 0 {
		fmt.Fprintf(&b, "- Stage %d of your megaproject is under way.\n", m.Stage+1)
	} else if m.Stage < engine.MegaprojectStages {
		fmt.Fprintf(&b, "- Your megaproject has %d finished stages; the next costs %s cr.\n", m.Stage, cr(engine.MegaprojectCost(m.Stage+1)))
	}
	if c.Focus != "" {
		fmt.Fprintf(&b, "- Your focus is %s.\n", c.Focus)
	}
	for _, d := range w.Tenders {
		switch {
		case d.Open(w):
			mine := "You have not bid."
			if bid, ok := d.Bids[c.ID]; ok {
				mine = fmt.Sprintf("You bid %s cr.", cr(bid.Price))
			}
			fmt.Fprintf(&b, "- Tender #%d: %d %s, at most %s cr each, deposit %s cr; the world pays %s cr now. You would have %d in time. %s\n",
				d.ID, d.Units, deal.ItemName(d.Item), cr(d.MaxPrice), cr(d.Deposit), cr(engine.WorldBid(w, d.Item)), d.CanDeliver(w, c), mine)
		case d.Winner == c.ID && !d.Closed:
			fmt.Fprintf(&b, "- You won tender #%d and still owe %d %s until day %d.\n", d.ID, d.Missing(), deal.ItemName(d.Item), d.DueTick/w.TicksPerDay+1)
		}
	}
	for _, item := range engine.SegmentItems {
		if k := engine.RunningCampaign(w, item, c.ID); k != nil {
			fmt.Fprintf(&b, "- Your campaign for %s runs until day %d.\n", deal.ItemName(item), k.EndTick/w.TicksPerDay+1)
		} else if c.Stats.SoldValue[item] > 0 && engine.CampaignCost(w, item) <= t.spendable() {
			fmt.Fprintf(&b, "- A campaign for %s costs %s cr.\n", deal.ItemName(item), cr(engine.CampaignCost(w, item)))
		}
	}
	for _, r := range t.stakes() {
		fmt.Fprintf(&b, "- Shares of %s (company %d) cost %s cr for the first and a little more for each further one; you hold %d.\n", r.target.Name, r.target.ID,
			cr(engine.ShareCost(w, r.target, 1)), r.target.Shares[c.ID])
	}
	fmt.Fprintf(&b, "- You can spend %s cr now and keep three days of running costs.\n", cr(max(0, t.spendable())))
	if after := c.Capital - engine.DailyCosts(w, c).Total; after < 0 {
		fmt.Fprintf(&b, "- At midnight you will be %s cr overdrawn: sell what you hold and start nothing new.\n", cr(-after))
	}
	wafers := c.Amount(engine.Wafer)
	bestValue, bestGrade := int64(0), "commodity"
	for _, g := range engine.Grades {
		if v := engine.ChipsPerWafer[g] * engine.WorldBid(w, engine.Chip(g)); engine.MinTestLabLevel[g] <= 1 && v > bestValue {
			bestValue, bestGrade = v, g
		}
	}
	fabSpec, labSpec := engine.Buildings["fab"], engine.Buildings["test_lab"]
	switch {
	case c.Archetype == "data_center":
		for _, hall := range c.Buildings {
			if hall.Kind != "data_hall" || !hall.Operational() {
				continue
			}
			fmt.Fprintf(&b, "- Data center hall #%d holds %d of %d modules (%d server RDIMMs, %d HBM stacks) and yields %d compute a day.\n",
				hall.ID, hall.InstalledModules(), hall.Slots(), hall.Installed[engine.Module("rdimm")],
				hall.Installed[engine.Module("hbm_stack")], c.ComputePerDay(&hall))
		}
		var each []string
		for _, item := range engine.HallModules {
			each = append(each, fmt.Sprintf("a %s costs about %s cr and yields %s cr of compute a day",
				deal.ItemName(item), cr(engine.WorldAsk(w, item)), cr(engine.ComputePerModule[item]*engine.WorldBid(w, engine.Compute))))
		}
		fmt.Fprintf(&b, "- Compute sells at %s cr a unit. %s. Buy modules and install them into free slots; a fab, labs and lines are not your business.\n",
			cr(engine.WorldBid(w, engine.Compute)), strings.Join(each, "; "))
	case c.Archetype == "module_assembler" && t.levels("assembly_line") == 0:
		b.WriteString("- You make nothing yet. As a module assembler you buy chips and assemble them into modules: " +
			"build an assembly line first, then buy the chips it needs. A fab and test labs come much later, if ever.\n")
	case c.Archetype == "module_assembler":
	case t.levels("fab") == 0 && t.levels("test_lab") == 0:
		fmt.Fprintf(&b, "- You produce nothing yet. A fab makes %d wafers a day, worth %s cr each at the bid. A test lab "+
			"turns %d wafers a day into chips worth %s cr per wafer making %s, but it needs wafers: build a fab "+
			"first, then labs to test its output.\n",
			fabSpec.OutputPerDay, cr(engine.WorldBid(w, engine.Wafer)), labSpec.OutputPerDay, cr(bestValue), bestGrade)
	case t.levels("test_lab") == 0:
		fmt.Fprintf(&b, "- You have no test lab, so wafers can only be sold as wafers, at %s cr each. A test lab making %s "+
			"turns one wafer into chips worth %s cr; buying chips to resell earns nothing.\n",
			cr(engine.WorldBid(w, engine.Wafer)), bestGrade, cr(bestValue))
	case t.levels("fab") == 0:
		fmt.Fprintf(&b, "- You have no fab, so every wafer your labs test must be bought, at about %s cr; a fab would make "+
			"%d a day.\n", cr(engine.WorldAsk(w, engine.Wafer)), fabSpec.OutputPerDay)
	}
	switch {
	case tested > made && t.levels("fab") > 0:
		fmt.Fprintf(&b, "- Your test labs could test %d wafers a day, your fabs make %d: buy the other %d or build a fab.\n",
			tested, made, tested-made)
	case made > tested && t.levels("test_lab") > 0:
		fmt.Fprintf(&b, "- Your fabs make %d wafers a day, your test labs test %d: sell the other %d or add test lab levels.\n",
			made, tested, made-tested)
	}
	fmt.Fprintf(&b, "- You hold %d wafers now; capacities above are per day, not stock.\n", wafers)
	for _, line := range c.Buildings {
		if line.Kind != "assembly_line" || !line.Operational() {
			continue
		}
		product := line.Setting
		if product == "" {
			product = "dimm"
		}
		r := engine.Recipes[product]
		need := engine.Buildings["assembly_line"].OutputPerDay * line.Level * engine.ChipMilliPerModule(product, c.Archetype) / 1000
		fmt.Fprintf(&b, "- Assembly line #%d makes %s and needs %d %s chips a day; you hold %d. Each module earns about %s cr over its chips at the ask.\n",
			line.ID, deal.ItemName(engine.Module(product)), need, strings.TrimPrefix(r.Chip, "chip:"), c.Amount(r.Chip), cr(t.moduleMargin(product)))
	}
	if t.levels("assembly_line") == 0 && t.assembles() {
		best, margin := "", int64(0)
		for _, p := range engine.Products {
			if m := t.moduleMargin(p); engine.Recipes[p].MinLevel <= 1 && m > margin {
				best, margin = p, m
			}
		}
		if best != "" {
			fmt.Fprintf(&b, "- An assembly line making %s would earn about %s cr per module over buying its chips, %d modules a day.\n",
				deal.ItemName(engine.Module(best)), cr(margin), engine.Buildings["assembly_line"].OutputPerDay)
		}
	}
	staff := t.planned(func(s engine.BuildingSpec, l int64) int64 { return s.Engineers * l })
	if c.Engineers < staff && t.spendable() >= engine.HireCost {
		b.WriteString("- You have fewer engineers than your buildings need, so some run only in part: hire.\n")
	}
	return b.String()
}

// betterGrades are the grades the lab can make whose chips from a wafer fetch
// at least 10% more than its current grade's. A small model otherwise keeps
// switching back and forth as something to do.
func (t *Turn) betterGrades(lab engine.Building) []string {
	value := func(g string) int64 {
		return engine.ChipsPerWafer[g] * engine.WorldBid(t.World, engine.Chip(g))
	}
	current := lab.Setting
	if current == "" {
		current = "commodity"
	}
	var out []string
	for _, g := range engine.Grades {
		if g != current && engine.MinTestLabLevel[g] <= lab.Level && value(g)*10 >= value(current)*11 {
			out = append(out, g)
		}
	}
	return out
}
