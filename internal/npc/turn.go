package npc

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/praetorianer777/bitfamine/internal/deal"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/llm"
)

// MaxStatement is the longest statement the LLM may write, shorter than the
// engine's limit so a prefix never has to be cut.
const MaxStatement = 200

// SmallNumbers are whole numbers a statement may use without a source.
const SmallNumbers = 10

// Option is one order the NPC may place this turn, with its bounds.
type Option struct {
	Side      string
	Item      string
	MaxAmount int64
	// MinPrice and MaxPrice are in cents.
	MinPrice int64
	MaxPrice int64
}

// Turn is everything an NPC decides from in one turn.
type Turn struct {
	Persona  Persona
	World    *engine.World
	Company  *engine.Company
	Options  []Option
	CanSpeak bool
	// Memory are short lines about what recently happened to the NPC.
	Memory []string
	// Names are the companies the statement may mention: the NPC itself and
	// those in its memory.
	Names    []string
	AllNames []string
	// LastStatement is what the NPC said last; a new statement must differ.
	LastStatement string
	// Proposals are the contract offers the NPC may make this turn; empty
	// when it made one less than a day ago.
	Proposals []deal.Proposal
}

// Choice is what the NPC does: Side "" means wait.
type Choice struct {
	Side      string
	Item      string
	Amount    int64
	Price     int64
	Statement string
	Wire      bool
	// Offer is a contract offer, made instead of an order by the LLM and
	// besides one by the default policy.
	Offer        *engine.Terms
	OfferMessage string
}

// Propose fills in the contract offers the NPC may make.
func (t *Turn) Propose() {
	t.Proposals = deal.Proposals(t.World, t.Company, func(partner *engine.Company) deal.Envelope {
		return deal.ForNPC(t.World, t.Persona.Deal(), t.Company, partner)
	}, false)
}

// Plan works out what the NPC may do now. memory and names come from its
// recent events; they may be empty.
func Plan(p Persona, w *engine.World, c *engine.Company, canSpeak bool, memory, names []string) *Turn {
	t := &Turn{Persona: p, World: w, Company: c, CanSpeak: canSpeak, Memory: memory}
	t.Names = append([]string{c.Name}, names...)
	for _, other := range w.Companies {
		t.AllNames = append(t.AllNames, other.Name)
	}
	broke := c.Capital < p.Capital/20
	for _, item := range p.Buys {
		if broke {
			break
		}
		// Below the world's bid nobody would sell to the NPC: the LLM likes the
		// cheapest price it is offered, so the range starts where buying works.
		lo := max(engine.MinPrice, engine.WorldBid(w, item))
		hi := max(lo, engine.WorldAsk(w, item)*p.MaxPayBPS/10_000)
		budget := c.Capital
		for _, o := range t.orders(item, "buy") {
			budget += o.Price * o.Amount
		}
		amount := min(perAction(p, item), budget/lo)
		if amount > 0 {
			t.Options = append(t.Options, Option{Side: "buy", Item: item, MaxAmount: amount, MinPrice: lo, MaxPrice: hi})
		}
	}
	for _, item := range p.Sells {
		amount := c.Amount(item) + t.open(item, "sell") - deal.Due(w, c.ID, item)
		if amount <= 0 {
			continue
		}
		lo := max(engine.MinPrice, engine.WorldBid(w, item)*p.MinSellBPS/10_000)
		hi := max(lo, engine.WorldAsk(w, item)*15_000/10_000)
		t.Options = append(t.Options, Option{Side: "sell", Item: item, MaxAmount: amount, MinPrice: lo, MaxPrice: hi})
	}
	return t
}

// perAction caps one buy order at a day and a half of the NPC's use.
func perAction(p Persona, item string) int64 {
	if use := -p.Economy.Daily[item]; use > 0 {
		return use * 3 / 2
	}
	return 1_000
}

func (t *Turn) orders(item, side string) []engine.Order {
	var out []engine.Order
	for _, o := range t.World.Market.Orders {
		if o.CompanyID == t.Company.ID && o.Item == item && o.Side == side {
			out = append(out, o)
		}
	}
	return out
}

func (t *Turn) open(item, side string) int64 {
	var sum int64
	for _, o := range t.orders(item, side) {
		sum += o.Amount
	}
	return sum
}

func (t *Turn) option(side, item string) (Option, bool) {
	i := slices.IndexFunc(t.Options, func(o Option) bool { return o.Side == side && o.Item == item })
	if i < 0 {
		return Option{}, false
	}
	return t.Options[i], true
}

// Actions turns a choice into engine actions: the new order replaces the
// NPC's open orders for the same item and side.
func (t *Turn) Actions(choice Choice) []engine.Action {
	var actions []engine.Action
	add := func(kind string, params engine.Params) {
		actions = append(actions, engine.Action{CompanyID: t.Company.ID, Kind: kind, Params: params})
	}
	if o, ok := t.option(choice.Side, choice.Item); ok && choice.Amount > 0 {
		amount := min(max(choice.Amount, 1), o.MaxAmount)
		price := min(max(choice.Price, o.MinPrice), o.MaxPrice)
		if o.Side == "buy" {
			budget := t.Company.Capital
			for _, old := range t.orders(o.Item, o.Side) {
				budget += old.Price * old.Amount
			}
			amount = min(amount, budget/price)
		}
		if amount > 0 {
			for _, old := range t.orders(o.Item, o.Side) {
				add("cancel_order", engine.Params{"order_id": old.ID})
			}
			add("place_order", engine.Params{"item": o.Item, "side": o.Side, "price": price, "amount": amount})
		}
	}
	if choice.Offer != nil {
		actions = append(actions, deal.OfferAction(*choice.Offer, t.Company.ID, choice.OfferMessage))
	}
	if t.CanSpeak && choice.Statement != "" {
		add("announce", engine.Params{"text": choice.Statement, "wire": choice.Wire})
	}
	return actions
}

// Default is the fixed policy for turns without the LLM. Buyers top up the
// item they are shortest of to two days of use; sellers offer all they have
// of the item they hold most of.
func (t *Turn) Default() Choice {
	p := t.Persona
	var best Choice
	var bestNeed float64
	for _, o := range t.Options {
		switch o.Side {
		case "buy":
			use := -p.Economy.Daily[o.Item]
			if use <= 0 {
				continue
			}
			short := 2*use - t.Company.Amount(o.Item) - t.open(o.Item, "buy")
			need := float64(short) / float64(use)
			if short <= 0 || need <= bestNeed {
				continue
			}
			price := engine.WorldAsk(t.World, o.Item) * p.FallbackBuyBPS / 10_000
			best, bestNeed = Choice{Side: "buy", Item: o.Item, Amount: min(short, o.MaxAmount), Price: price}, need
		case "sell":
			need := float64(o.MaxAmount)
			if need <= bestNeed {
				continue
			}
			price := engine.WorldAsk(t.World, o.Item) * p.FallbackSellBPS / 10_000
			best, bestNeed = Choice{Side: "sell", Item: o.Item, Amount: o.MaxAmount, Price: price}, need
		}
	}
	if t.CanSpeak && len(p.Wire) > 0 {
		best.Statement = p.Wire[int(t.World.Tick/max(1, t.World.TicksPerDay/2))%len(p.Wire)]
		best.Wire = true
	}
	if n := len(t.Proposals); n > 0 {
		pick := t.Proposals[int(t.World.Tick/t.World.TicksPerDay)%n]
		terms := pick.Draft(t.Company.ID)
		best.Offer = &terms
	}
	return best
}

var itemKeys = map[string]string{wafer: "wafer", commodity: "commodity", server: "server", hbm: "hbm"}

var itemNames = map[string]string{
	wafer: "wafers", commodity: "commodity DRAM", server: "server DRAM", hbm: "HBM",
}

func itemByKey(key string) string {
	for item, k := range itemKeys {
		if k == key {
			return item
		}
	}
	return ""
}

func cr(cents int64) string { return fmt.Sprintf("%d.%02d", cents/100, cents%100) }

// Facts is the fact bundle the LLM decides from. Every number a statement
// may use appears here.
func (t *Turn) Facts() string {
	w, c, p := t.World, t.Company, t.Persona
	var b strings.Builder
	minute := (w.Tick % w.TicksPerDay) * 24 * 60 / w.TicksPerDay
	fmt.Fprintf(&b, "Day %d, %02d:%02d.\n", w.Tick/w.TicksPerDay+1, minute/60, minute%60)
	var stock, daily []string
	for _, item := range engine.Items {
		if !slices.Contains(p.Buys, item) && !slices.Contains(p.Sells, item) {
			continue
		}
		stock = append(stock, fmt.Sprintf("%d %s", c.Amount(item), itemNames[item]))
		switch change := p.Economy.Daily[item]; {
		case change < 0:
			daily = append(daily, fmt.Sprintf("you use %d %s", -change, itemNames[item]))
		case change > 0:
			daily = append(daily, fmt.Sprintf("you make %d %s", change, itemNames[item]))
		}
	}
	fmt.Fprintf(&b, "Your stock: %s.\n", strings.Join(stock, ", "))
	if len(daily) > 0 {
		fmt.Fprintf(&b, "Every day %s.\n", strings.Join(daily, " and "))
	}
	var orders []string
	for _, o := range w.Market.Orders {
		if o.CompanyID == c.ID {
			orders = append(orders, fmt.Sprintf("%s %d %s at %s cr", o.Side, o.Amount, itemNames[o.Item], cr(o.Price)))
		}
	}
	if len(orders) > 0 {
		fmt.Fprintf(&b, "Your open orders: %s.\n", strings.Join(orders, "; "))
	}
	b.WriteString("Market in cr per unit (the world market buys at its bid and sells at its ask):\n")
	for _, item := range engine.Items {
		last := "none yet"
		if price, ok := w.Market.LastTrade[item]; ok {
			last = cr(price)
		}
		fmt.Fprintf(&b, "- %s: bid %s, ask %s, last trade %s\n",
			itemNames[item], cr(engine.WorldBid(w, item)), cr(engine.WorldAsk(w, item)), last)
	}
	if len(t.Memory) > 0 {
		b.WriteString("Recently:\n")
		for _, m := range t.Memory {
			fmt.Fprintf(&b, "- %s\n", m)
		}
	}
	return b.String()
}

// Request builds the LLM request for this turn.
func (t *Turn) Request() llm.Request {
	p := t.Persona
	system := fmt.Sprintf("You decide for %s, an NPC corporation in Bit Famine, a satirical game about "+
		"a memory chip shortage. Personality: %s Goal: %s Choose exactly one of the allowed actions.",
		p.Name, p.Personality, p.Goal)
	if t.CanSpeak {
		system += fmt.Sprintf(" Also write a public statement: one or two sentences in character, in English, "+
			"at most %d characters. Use only numbers that appear in the facts or in your chosen action. "+
			"Never reveal how much money you have. Mention no company except your own and those named in the facts. "+
			"Write prices as plain numbers followed by cr. Say something new: do not repeat or rephrase your last statement.",
			MaxStatement)
	}
	var b strings.Builder
	b.WriteString(t.Facts())
	b.WriteString("Allowed actions:\n")
	for _, o := range t.Options {
		fmt.Fprintf(&b, "- %s %s: amount 1 to %d, price %s to %s cr\n",
			o.Side, itemNames[o.Item], o.MaxAmount, cr(o.MinPrice), cr(o.MaxPrice))
	}
	b.WriteString("- wait: place no order this turn\n")
	b.WriteString("A new order replaces your open order for the same item and side.")
	if len(t.Proposals) > 0 {
		b.WriteString("\nInstead of an order you may offer one company a delivery contract (units every midnight for a " +
			"number of days, a price per unit, a prepayment the buyer pays at signing, a penalty the seller pays per " +
			"missing unit, how many short deliveries in a row break it, and an exit fee). Offer within these limits " +
			"and add a message in character, " + deal.MessageHint + ":\n")
		for _, p := range t.Proposals {
			fmt.Fprintf(&b, "- %s\n", p.Describe())
		}
	}
	return llm.Request{
		Messages: []llm.Message{
			{Role: "system", Content: system},
			{Role: "user", Content: b.String()},
		},
		Schema:      t.Schema(),
		Temperature: 0.7,
		MaxTokens:   300,
	}
}

// Schema allows exactly the options of this turn.
func (t *Turn) Schema() json.RawMessage {
	shape := func(props map[string]any, required ...string) map[string]any {
		if t.CanSpeak {
			props["statement"] = map[string]any{"type": "string", "minLength": 1, "maxLength": MaxStatement}
			required = append(required, "statement")
		}
		return map[string]any{"type": "object", "additionalProperties": false, "properties": props, "required": required}
	}
	shapes := []any{shape(map[string]any{"action": map[string]any{"const": "wait"}}, "action")}
	for _, p := range t.Proposals {
		var extra map[string]any
		var required []string
		if t.CanSpeak {
			extra = map[string]any{"statement": map[string]any{"type": "string", "minLength": 1, "maxLength": MaxStatement}}
			required = []string{"statement"}
		}
		shapes = append(shapes, p.Shape(extra, required...))
	}
	for _, o := range t.Options {
		shapes = append(shapes, shape(map[string]any{
			"action": map[string]any{"const": o.Side},
			"item":   map[string]any{"const": itemKeys[o.Item]},
			"amount": map[string]any{"type": "integer", "minimum": 1, "maximum": o.MaxAmount},
			"price":  map[string]any{"type": "number", "minimum": float64(o.MinPrice) / 100, "maximum": float64(o.MaxPrice) / 100},
		}, "action", "item", "amount", "price"))
	}
	data, _ := json.Marshal(map[string]any{"oneOf": shapes})
	return data
}

// ErrStatement marks a usable action with an unusable statement.
var ErrStatement = errors.New("statement")

// Parse checks the LLM's reply. A reply whose action is fine but whose
// statement is not comes back with the statement removed and an error
// wrapping ErrStatement, so the action can still be used.
func (t *Turn) Parse(content string) (Choice, error) {
	var reply struct {
		Action    string  `json:"action"`
		Item      string  `json:"item"`
		Amount    int64   `json:"amount"`
		Price     float64 `json:"price"`
		Statement string  `json:"statement"`
	}
	if err := llm.Decode(content, llm.Lenient(t.Schema()), &reply); err != nil {
		return Choice{}, err
	}
	choice := Choice{Statement: strings.TrimSpace(reply.Statement)}
	if reply.Action == "offer" {
		var offer deal.OfferReply
		if err := json.Unmarshal([]byte(content), &offer); err != nil {
			return Choice{}, err
		}
		p, ok := deal.Find(t.Proposals, offer.Offer)
		if !ok {
			return Choice{}, fmt.Errorf("offer %q is not allowed", offer.Offer)
		}
		terms, err := p.Terms(offer, t.Company.ID)
		if err != nil {
			return Choice{}, err
		}
		choice.Offer, choice.OfferMessage = &terms, offer.Message
	} else if reply.Action != "wait" {
		item := itemByKey(reply.Item)
		o, ok := t.option(reply.Action, item)
		if !ok {
			return Choice{}, fmt.Errorf("%s %s is not allowed", reply.Action, reply.Item)
		}
		choice.Side, choice.Item, choice.Amount = o.Side, o.Item, reply.Amount
		choice.Price = int64(reply.Price*100 + 0.5)
	}
	if choice.Statement == "" {
		return choice, nil
	}
	facts := t.Facts()
	if choice.Side != "" {
		facts += fmt.Sprintf(" %d %s", choice.Amount, cr(choice.Price))
	}
	if choice.Offer != nil {
		facts += fmt.Sprintf(" %d %d %s", choice.Offer.UnitsPerDay, choice.Offer.Days, cr(choice.Offer.Price))
	}
	if bad := llm.Ungrounded(choice.Statement, facts, SmallNumbers); len(bad) > 0 {
		choice.Statement = ""
		return choice, fmt.Errorf("%w: numbers not in the facts: %s", ErrStatement, strings.Join(bad, ", "))
	}
	if t.LastStatement != "" && normalize(choice.Statement) == normalize(t.LastStatement) {
		choice.Statement = ""
		return choice, fmt.Errorf("%w: repeats the last statement", ErrStatement)
	}
	if bad := llm.Misnamed(choice.Statement, t.AllNames, t.Names); len(bad) > 0 {
		choice.Statement = ""
		return choice, fmt.Errorf("%w: mentions %s", ErrStatement, strings.Join(bad, ", "))
	}
	return choice, nil
}

// normalize ignores case, punctuation and spacing, so a statement that only
// changes an exclamation mark still counts as a repeat.
func normalize(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ")
}

// RuleRounds is the last round of a thread in which an NPC answering by rule
// still counters.
const RuleRounds = 3

// Decide returns the default policy's actions of every NPC whose turn is due
// after this tick, without statements, and answers the offers to NPCs by
// rule. It is for simulations without a database; a server decides through
// the job queue.
func Decide(w *engine.World) []engine.Action {
	var actions []engine.Action
	for i := range w.Companies {
		c := &w.Companies[i]
		p, ok := Lookup(c.Persona)
		if !c.IsNPC || !ok {
			continue
		}
		for _, o := range w.Offers {
			if o.To == c.ID {
				env := deal.ForNPC(w, p.Deal(), c, w.Company(o.From))
				actions = append(actions, deal.Actions(o, c.ID, deal.Answer(w, o, c.ID, env, RuleRounds))...)
			}
		}
		if !game.NPCTurnDue(w.TicksPerDay, w.Tick, c.ID) {
			continue
		}
		t := Plan(p, w, c, false, nil, nil)
		if offeredToday(w, c.ID) {
			t.Proposals = nil
		} else {
			t.Propose()
		}
		actions = append(actions, t.Actions(t.Default())...)
	}
	return actions
}

// offeredToday says whether the company made a contract offer within the last
// day; without a database the open offers are the only record.
func offeredToday(w *engine.World, companyID int64) bool {
	for _, o := range w.Offers {
		if o.From == companyID && o.Round == 1 && w.Tick-o.MadeTick < w.TicksPerDay {
			return true
		}
	}
	return false
}
