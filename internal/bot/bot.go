// Package bot plays companies with simple fixed strategies, so a round can be
// tested without people.
//
// A strategy only looks at the world and returns actions. Those take the same
// path as a player's: they are queued, validated by the engine and stored, so a
// replay needs no bot code.
package bot

import (
	"github.com/praetorianer777/bitfamine/internal/deal"
	"github.com/praetorianer777/bitfamine/internal/engine"
)

type Strategy struct {
	Name string
	// Archetype is the company type the strategy is written for.
	Archetype string
	play      func(t *turn)
}

var strategies = []Strategy{
	{Name: "integrated", Archetype: "fab_startup", play: integrated},
	{Name: "foundry", Archetype: "fab_startup", play: foundry},
	{Name: "assembler", Archetype: "module_assembler", play: assembler},
	{Name: "trader", Archetype: "broker", play: trader},
	{Name: "datacenter", Archetype: "data_center", play: datacenter},
}

// Names lists the strategies in a stable order.
func Names() []string {
	names := make([]string, len(strategies))
	for i, s := range strategies {
		names[i] = s.Name
	}
	return names
}

func Lookup(name string) (Strategy, bool) {
	for _, s := range strategies {
		if s.Name == name {
			return s, true
		}
	}
	return Strategy{}, false
}

// Decide returns the actions of every bot company for the next tick. Companies
// without a known strategy are skipped.
func Decide(w *engine.World) []engine.Action {
	var actions []engine.Action
	for i := range w.Companies {
		c := &w.Companies[i]
		strategy, ok := Lookup(c.Strategy)
		if !ok {
			continue
		}
		t := newTurn(w, c)
		t.defend()
		t.invest()
		t.advertise()
		t.tender()
		t.focus()
		t.megaproject()
		strategy.play(t)
		actions = append(actions, t.actions...)
		actions = append(actions, AnswerOffers(w, c)...)
	}
	return actions
}

// BotRounds is the last round of a thread in which a bot still counters.
const BotRounds = 3

// AnswerOffers answers every offer to c by the rule of package deal.
func AnswerOffers(w *engine.World, c *engine.Company) []engine.Action {
	var actions []engine.Action
	for _, o := range w.Offers {
		if o.To != c.ID {
			continue
		}
		env := deal.ForCompany(w, c, w.Company(o.From))
		actions = append(actions, deal.Actions(o, c.ID, deal.Answer(w, o, c.ID, env, BotRounds))...)
	}
	return actions
}

// Simulate plays the given number of ticks with only the bots acting and calls
// observe after each tick, if it is not nil.
func Simulate(w *engine.World, ticks int64, observe func(*engine.World, []engine.Event)) *engine.World {
	for range ticks {
		var events []engine.Event
		w, events = engine.Step(w, Decide(w))
		if observe != nil {
			observe(w, events)
		}
	}
	return w
}

// Value is the company's capital plus its goods, including goods and money held
// in open orders, at what the world would pay for them now. Buildings count for
// nothing.
func Value(w *engine.World, c *engine.Company) int64 {
	value := c.Capital
	for item, amount := range c.Inventory {
		value += amount * engine.WorldBid(w, item)
	}
	for _, o := range w.Market.Orders {
		if o.CompanyID != c.ID {
			continue
		}
		if o.Side == "buy" {
			value += o.Price * o.Amount
		} else {
			value += o.Amount * engine.WorldBid(w, o.Item)
		}
	}
	return value
}

// LLMStrategy marks companies the LLM plays like a person (package rival).
// It is no bot strategy: Decide skips such companies.
const LLMStrategy = "llm"

// Play returns what the named strategy would do for one company now. It lets
// other players, such as LLM-played companies, fall back on a bot.
func Play(w *engine.World, c *engine.Company, name string) []engine.Action {
	s, ok := Lookup(name)
	if !ok {
		return nil
	}
	t := newTurn(w, c)
	t.defend()
	t.invest()
	t.advertise()
	t.tender()
	t.focus()
	t.megaproject()
	s.play(t)
	return t.actions
}

// Defend buys shares back from a holder that could take c over. LLM-played
// companies use it too: their turns know no share trades.
func Defend(w *engine.World, c *engine.Company) []engine.Action {
	t := newTurn(w, c)
	t.defend()
	return t.actions
}

// ForArchetype returns the first strategy written for the archetype.
func ForArchetype(archetype string) (Strategy, bool) {
	for _, s := range strategies {
		if s.Archetype == archetype {
			return s, true
		}
	}
	return Strategy{}, false
}
