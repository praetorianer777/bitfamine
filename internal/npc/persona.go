// Package npc plays the NPC corporations: big players of the world outside
// the game that buy and sell on the players' exchange.
//
// Each turn the engine's state decides what an NPC may do (Plan); the LLM
// picks one of those options and may write a public statement (Turn.Request,
// Turn.Parse). Without the LLM, or when its answer is unusable, a fixed
// default policy decides (Turn.Default). Either way the choice becomes
// ordinary queued actions, so a replay needs neither the model nor this
// package.
package npc

import (
	"maps"
	"slices"

	"github.com/praetorianer777/bitfamine/internal/deal"
	"github.com/praetorianer777/bitfamine/internal/engine"
)

type Persona struct {
	Key         string
	Name        string
	Personality string
	Goal        string
	Capital     int64
	Inventory   map[string]int64
	Economy     engine.NPCEconomy
	Buys        []string
	Sells       []string
	// Compute is what the corporation rents a day from data centers, by
	// contract only.
	Compute int64
	// MaxPayBPS caps buy prices as a share of the world ask, MinSellBPS
	// floors sell prices as a share of the world bid.
	MaxPayBPS  int64
	MinSellBPS int64
	// The default policy buys at FallbackBuyBPS of the world ask and sells
	// at FallbackSellBPS of the world ask.
	FallbackBuyBPS  int64
	FallbackSellBPS int64
	// Wire are template statements for turns without the LLM. They contain
	// no figures, so they can never be wrong.
	Wire []string
}

var (
	hbm       = engine.Chip("hbm")
	server    = engine.Chip("server")
	commodity = engine.Chip("commodity")
	wafer     = engine.Wafer
)

var personas = []Persona{
	{
		Key:  "omnivore",
		Name: "Omnivore Compute",
		Personality: "A hyperscaler that never has enough memory. Talks like an investor slide deck: " +
			"synergies, roadmaps, unprecedented demand. Patient but relentless.",
		Goal:      "Secure as much HBM and server DRAM as possible without overpaying more than necessary.",
		Capital:   150_000 * engine.Credit,
		Economy:   engine.NPCEconomy{Income: 25_000 * engine.Credit, Daily: map[string]int64{hbm: -800, server: -2_000}},
		Buys:      []string{hbm, server},
		Compute:   400,
		MaxPayBPS: 15_000, FallbackBuyBPS: 10_000,
		Wire: []string{
			"Omnivore Compute reaffirms that its demand for memory is \"structurally unbounded\".",
			"Omnivore Compute is said to be buying memory again, according to people familiar with the matter.",
			"Omnivore Compute declines to comment on its HBM purchases, citing \"roadmap confidentiality\".",
		},
	},
	{
		Key:  "synthmind",
		Name: "SynthMind Labs",
		Personality: "An AI startup that just raised far too much money. Chaotic, breathless, overconfident, " +
			"buys first and thinks later. Loves the words disrupt, scale and moonshot.",
		Goal:      "Buy any memory it can get for a demo that is already announced, even at a bad price.",
		Capital:   120_000 * engine.Credit,
		Economy:   engine.NPCEconomy{Daily: map[string]int64{hbm: -300, server: -500, commodity: -3_000}},
		Buys:      []string{hbm, server, commodity},
		Compute:   200,
		MaxPayBPS: 20_000, FallbackBuyBPS: 11_000,
		Wire: []string{
			"SynthMind Labs says its next demo will \"redefine memory itself\".",
			"SynthMind Labs is reportedly scrambling for chips ahead of its keynote.",
			"SynthMind Labs announces a pivot, then un-announces it.",
		},
	},
	{
		Key:  "lithic",
		Name: "Lithic Fabrication Co.",
		Personality: "A huge, old foundry. Polite, slow, formal, allergic to drama. Speaks like a quarterly " +
			"report and values long-term relationships and stable prices.",
		Goal:       "Sell its wafer output steadily at fair, stable prices.",
		Capital:    50_000 * engine.Credit,
		Inventory:  map[string]int64{wafer: 1_500},
		Economy:    engine.NPCEconomy{Daily: map[string]int64{wafer: 600}},
		Sells:      []string{wafer},
		MinSellBPS: 9_000, FallbackSellBPS: 9_700,
		Wire: []string{
			"Lithic Fabrication Co. reports \"orderly conditions\" in the wafer market.",
			"Lithic Fabrication Co. reminds customers that patience is a virtue and lead times are long.",
			"Lithic Fabrication Co. confirms its fabs are running as scheduled.",
		},
	},
	{
		Key:  "bitlocker",
		Name: "Bitlocker & Sons",
		Personality: "A shady gray-market dealer, overly friendly, always has a special deal for a friend. " +
			"Never says where the chips come from.",
		Goal:       "Move cheap DRAM of questionable origin quickly, before anyone asks questions.",
		Capital:    30_000 * engine.Credit,
		Inventory:  map[string]int64{commodity: 6_000, server: 1_200},
		Economy:    engine.NPCEconomy{Daily: map[string]int64{commodity: 4_000, server: 800}},
		Sells:      []string{commodity, server},
		MinSellBPS: 7_000, FallbackSellBPS: 9_000,
		Wire: []string{
			"Bitlocker & Sons has \"a little something\" for anyone short on DRAM.",
			"Bitlocker & Sons denies any knowledge of a missing container in the harbor.",
			"Bitlocker & Sons offers DRAM at prices it calls \"friendly\".",
		},
	},
}

// Deal is what the persona trades, for its contract envelope.
func (p Persona) Deal() deal.NPC {
	n := deal.NPC{Buys: p.Buys, Sells: p.Sells, MaxPayBPS: p.MaxPayBPS, MinSellBPS: p.MinSellBPS, Daily: p.Economy.Daily}
	if p.Compute > 0 {
		n.Buys = append(slices.Clone(p.Buys), engine.Compute)
		n.Daily = maps.Clone(p.Economy.Daily)
		n.Daily[engine.Compute] = -p.Compute
	}
	return n
}

// Personas lists every NPC persona in a stable order.
func Personas() []Persona { return personas }

func Lookup(key string) (Persona, bool) {
	for _, p := range personas {
		if p.Key == key {
			return p, true
		}
	}
	return Persona{}, false
}

// Keys lists the persona keys.
func Keys() []string {
	keys := make([]string, len(personas))
	for i, p := range personas {
		keys[i] = p.Key
	}
	return keys
}
