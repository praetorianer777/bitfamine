// Package quest turns a player's situation into a tailored contract offer
// from a fitting NPC corporation (docs/CONCEPT.md §5.6): the engine's
// formulas set amount, price, penalty and deadline; the LLM picks the
// difficulty within a range and tells the story. Without the LLM the
// middle difficulty and a plain message apply.
package quest

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/praetorianer777/bitfamine/internal/deal"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/llm"
	"github.com/praetorianer777/bitfamine/internal/npc"
)

const (
	MinDifficulty = 1
	MaxDifficulty = 3
	// OverstockUnits of an item in stock make an overstock quest.
	OverstockUnits = 200
	// PremiumPercent over the world ask, plus PremiumPerLevel per level of
	// difficulty, is the quest's price.
	PremiumPercent  = 10
	PremiumPerLevel = 5
	// ReputationPremium is added for a partner of strong reputation.
	ReputationPremium = 5
	StrongReputation  = 60
	PenaltyPercent    = 30
	ExitFeePercent    = 10
	WeakCashPrepayBPS = 3_000
	MaxQuestMessage   = 260
	QuestEveryDays    = 2
)

// Opportunity is what the engine found in a player's situation.
type Opportunity struct {
	Kind   string
	NPC    *engine.Company
	Player *engine.Company
	Item   string
	// Base is the daily amount at the hardest difficulty.
	Base int64
}

// Needs is what the company's lines use up a day, per item.
func Needs(c *engine.Company) map[string]int64 {
	needs := map[string]int64{}
	for _, b := range c.Buildings {
		if !b.Operational() {
			continue
		}
		spec := engine.Buildings[b.Kind]
		switch b.Kind {
		case "test_lab":
			needs[engine.Wafer] += spec.OutputPerDay * b.Level
		case "assembly_line":
			product := cmp.Or(b.Setting, "dimm")
			needs[engine.Recipes[product].Chip] += spec.OutputPerDay * b.Level *
				engine.ChipMilliPerModule(product, c.Archetype) / 1000
		}
	}
	return needs
}

// Find looks for the player's best opportunity: stock that an NPC wants
// first, then capacity for something an NPC wants, then an input running
// short that an NPC sells. ok is false if there is none.
func Find(w *engine.World, player *engine.Company) (Opportunity, bool) {
	wants := func(item string) *engine.Company {
		for i := range w.Companies {
			c := &w.Companies[i]
			if c.IsNPC && c.NPC != nil && c.NPC.Daily[item] < 0 && c.DistrustOf(player.ID) == 0 {
				return c
			}
		}
		return nil
	}
	for _, item := range engine.ContractItems {
		if stock := player.Amount(item); stock >= OverstockUnits {
			if n := wants(item); n != nil {
				return Opportunity{Kind: "overstock", NPC: n, Player: player, Item: item, Base: min(stock/2, -n.NPC.Daily[item])}, true
			}
		}
	}
	best := Opportunity{}
	for _, item := range engine.ContractItems {
		capacity := deal.Capacity(player, item) - deal.Due(w, player.ID, item)
		if capacity <= 0 {
			continue
		}
		if n := wants(item); n != nil {
			base := min(capacity/2, -n.NPC.Daily[item])
			if base > 0 && base*engine.WorldAsk(w, item) > best.Base*engine.WorldAsk(w, best.Item) {
				best = Opportunity{Kind: "capacity", NPC: n, Player: player, Item: item, Base: base}
			}
		}
	}
	if best.NPC != nil {
		return best, true
	}
	for _, item := range slices.Sorted(maps.Keys(Needs(player))) {
		need := Needs(player)[item]
		if need <= 0 || player.Amount(item) >= 2*need {
			continue
		}
		for i := range w.Companies {
			n := &w.Companies[i]
			if !n.IsNPC || n.NPC == nil || n.DistrustOf(player.ID) > 0 {
				continue
			}
			if free := n.NPC.Daily[item] - deal.Due(w, n.ID, item); free > 0 {
				return Opportunity{Kind: "supply", NPC: n, Player: player, Item: item, Base: min(need, free)}, true
			}
		}
	}
	return Opportunity{}, false
}

// Terms are the quest's terms at the difficulty: more units, more days and
// a higher price the harder it is.
func (o Opportunity) Terms(w *engine.World, difficulty int64) engine.Terms {
	units := max(1, o.Base*(difficulty+1)/(MaxDifficulty+1))
	days := difficulty + 1
	if o.Kind == "overstock" {
		days = 1
	}
	premium := PremiumPercent + PremiumPerLevel*difficulty
	if o.Player.Reputation >= StrongReputation {
		premium += ReputationPremium
	}
	if o.Kind == "supply" {
		price := max(engine.MinPrice, engine.WorldAsk(w, o.Item)*(100-premium)/100)
		t := engine.Terms{Seller: o.NPC.ID, Buyer: o.Player.ID, Item: o.Item, UnitsPerDay: units, Days: days,
			Price: price, BreachAfter: days}
		t.ExitFee = t.Value() * ExitFeePercent / 100
		return t
	}
	price := engine.WorldAsk(w, o.Item) * (100 + premium) / 100
	t := engine.Terms{Seller: o.Player.ID, Buyer: o.NPC.ID, Item: o.Item, UnitsPerDay: units, Days: days,
		StartInDays: 0, Price: price, PenaltyPerUnit: price * PenaltyPercent / 100, BreachAfter: days}
	t.ExitFee = t.Value() * ExitFeePercent / 100
	if o.Player.Capital < 2*engine.DailyCosts(w, o.Player).Total {
		t.PrepayBPS = WeakCashPrepayBPS
		if t.Prepayment() > o.NPC.Capital {
			t.PrepayBPS = 0
		}
	}
	return t
}

// Action is the NPC's offer of the quest.
func (o Opportunity) Action(t engine.Terms, message string) engine.Action {
	side := "buy"
	if t.Seller == o.NPC.ID {
		side = "sell"
	}
	return engine.Action{CompanyID: o.NPC.ID, Kind: "offer_contract", Params: engine.Params{
		"to": o.Player.ID, "side": side, "item": t.Item, "units_per_day": t.UnitsPerDay, "days": t.Days,
		"start_in_days": t.StartInDays, "price": t.Price, "prepay_bps": t.PrepayBPS,
		"penalty_per_unit": t.PenaltyPerUnit, "breach_after": t.BreachAfter, "exit_fee": t.ExitFee,
		"message": message, "quest": true,
	}}
}

// Due tells whether the player gets a quest at this midnight: every
// QuestEveryDays days, and only without an open quest offer or a running
// quest contract.
func Due(w *engine.World, player *engine.Company) bool {
	if (w.Tick/w.TicksPerDay+player.ID)%QuestEveryDays != 0 {
		return false
	}
	if w.FreeContractSlots(player) == 0 ||
		slices.ContainsFunc(w.Offers, func(o engine.Offer) bool { return o.Quest && o.To == player.ID }) {
		return false
	}
	return !slices.ContainsFunc(w.Contracts, func(k engine.Contract) bool {
		return k.Quest && k.Status == engine.ContractActive && k.Terms.Seller == player.ID
	})
}

// Fallback is the plain message without the LLM.
func (o Opportunity) Fallback(t engine.Terms) string {
	if o.Kind == "supply" {
		return fmt.Sprintf("We have %d %s a day to spare for %d days, from tomorrow, at %s cr each. Interested?",
			t.UnitsPerDay, deal.ItemName(t.Item), t.Days, engine.FormatCredits(t.Price))
	}
	return fmt.Sprintf("We need %d %s a day for %d days, from tomorrow, at %s cr each. Can you deliver?",
		t.UnitsPerDay, deal.ItemName(t.Item), t.Days, engine.FormatCredits(t.Price))
}

// Request asks the LLM for the difficulty and the story.
func Request(w *engine.World, o Opportunity, p npc.Persona) llm.Request {
	var b strings.Builder
	fmt.Fprintf(&b, "Your partner %s ", o.Player.Name)
	switch o.Kind {
	case "overstock":
		fmt.Fprintf(&b, "has %d %s in stock.\n", o.Player.Amount(o.Item), deal.ItemName(o.Item))
	case "supply":
		fmt.Fprintf(&b, "is running short of %s, which you make.\n", deal.ItemName(o.Item))
	default:
		fmt.Fprintf(&b, "could make more %s than it sells.\n", deal.ItemName(o.Item))
	}
	b.WriteString("Offers by difficulty:\n")
	for d := int64(MinDifficulty); d <= MaxDifficulty; d++ {
		fmt.Fprintf(&b, "- %d: %s\n", d, deal.Describe(w, o.Terms(w, d)))
	}
	system := fmt.Sprintf("You speak for %s, an NPC corporation in Bit Famine, a satirical game about a memory chip "+
		"shortage. Personality: %s Goal: %s Make the partner a tailored offer: choose a difficulty and write a "+
		"short, vivid reason for exactly this deal (a demo, a launch, a promise to a customer, a full warehouse), in "+
		"English, in character, at most %d characters. Use only numbers from the chosen offer and name no other "+
		"company.", p.Name, p.Personality, p.Goal, MaxQuestMessage)
	return llm.Request{
		Messages: []llm.Message{{Role: "system", Content: system}, {Role: "user", Content: b.String()}},
		Schema: json.RawMessage(fmt.Sprintf(`{"type":"object","additionalProperties":false,"properties":{`+
			`"difficulty":{"type":"integer","minimum":%d,"maximum":%d},`+
			`"message":{"type":"string","minLength":1,"maxLength":%d}},"required":["difficulty","message"]}`,
			MinDifficulty, MaxDifficulty, MaxQuestMessage)),
		Temperature: 0.8,
		MaxTokens:   300,
	}
}

// Parse reads the choice and checks the story against the chosen terms.
func Parse(w *engine.World, o Opportunity, content string, all []string) (engine.Terms, string, error) {
	var reply struct {
		Difficulty int64  `json:"difficulty"`
		Message    string `json:"message"`
	}
	req := Request(w, o, npc.Persona{})
	if err := llm.Decode(content, llm.Lenient(req.Schema), &reply); err != nil {
		return engine.Terms{}, "", err
	}
	if reply.Difficulty < MinDifficulty || reply.Difficulty > MaxDifficulty {
		return engine.Terms{}, "", fmt.Errorf("difficulty %d out of range", reply.Difficulty)
	}
	t := o.Terms(w, reply.Difficulty)
	message := strings.TrimSpace(reply.Message)
	if bad := llm.Ungrounded(message, deal.Describe(w, t)+" "+o.Fallback(t), 10); len(bad) > 0 {
		return engine.Terms{}, "", fmt.Errorf("numbers not in the offer: %s", strings.Join(bad, ", "))
	}
	if bad := llm.Misnamed(message, all, []string{o.NPC.Name, o.Player.Name}); len(bad) > 0 {
		return engine.Terms{}, "", fmt.Errorf("mentions %s", strings.Join(bad, ", "))
	}
	return t, message, nil
}

// Handler runs the quest job.
func Handler() jobs.Handler {
	return jobs.Handler{Run: run, Fallback: fallback}
}

type desk struct {
	w       *engine.World
	o       Opportunity
	persona npc.Persona
	all     []string
}

// prepare finds the opportunity in the state of the midnight the job was
// queued at, so the quest does not depend on when the job runs. It returns
// nil when there is none or the player already has an open quest offer.
func prepare(ctx context.Context, conn *sql.DB, job jobs.Job) (*desk, error) {
	var p struct {
		Tick int64 `json:"tick"`
	}
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return nil, err
	}
	r, err := game.GetRound(ctx, conn, job.RoundID)
	if err != nil || r == nil || r.Status != "running" {
		return nil, err
	}
	w, err := game.LoadState(ctx, conn, r.ID, p.Tick)
	if err != nil {
		return nil, err
	}
	player := w.Company(job.SubjectID)
	if player == nil || !Due(w, player) {
		return nil, nil
	}
	o, ok := Find(w, player)
	if !ok {
		return nil, nil
	}
	persona, ok := npc.Lookup(o.NPC.Persona)
	if !ok {
		return nil, nil
	}
	d := &desk{w: w, o: o, persona: persona}
	for _, c := range w.Companies {
		d.all = append(d.all, c.Name)
	}
	return d, nil
}

func run(ctx context.Context, env *jobs.Env, job jobs.Job) error {
	d, err := prepare(ctx, env.DB(), job)
	if err != nil || d == nil {
		return err
	}
	call, err := env.Chat(ctx, Request(d.w, d.o, d.persona))
	if err != nil {
		return err
	}
	t, message, err := Parse(d.w, d.o, call.Response.Content, d.all)
	if err != nil {
		if rerr := env.Reject(ctx, call, err.Error()); rerr != nil {
			return rerr
		}
		return err
	}
	return queue(ctx, env.DB(), job, d.o, t, message)
}

func fallback(ctx context.Context, conn *sql.DB, job jobs.Job) error {
	d, err := prepare(ctx, conn, job)
	if err != nil || d == nil {
		return err
	}
	t := d.o.Terms(d.w, 2)
	return queue(ctx, conn, job, d.o, t, d.o.Fallback(t))
}

func queue(ctx context.Context, conn *sql.DB, job jobs.Job, o Opportunity, t engine.Terms, message string) error {
	return game.QueueNPCActions(ctx, conn, job.RoundID, o.NPC.ID, job.ID, []engine.Action{o.Action(t, message)}, time.Now())
}
