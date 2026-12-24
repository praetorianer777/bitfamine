package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/praetorianer777/bitfamine/internal/bot"
	"github.com/praetorianer777/bitfamine/internal/config"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/npc"
	"github.com/praetorianer777/bitfamine/internal/rival"
	"github.com/praetorianer777/bitfamine/internal/score"
	"github.com/praetorianer777/bitfamine/internal/worldevent"
)

func cmdSimulate(_ context.Context, _ config.Settings, args []string) error {
	flags := flag.NewFlagSet("simulate", flag.ExitOnError)
	days := flags.Int64("days", 35, "length of the round in game days")
	tickMinutes := flags.Int64("tick-minutes", 15, "minutes per tick; must divide a day")
	every := flags.Int64("every", 7, "print the standings every this many days")
	speed := flags.Int64("speed", 1, "round speed, one of 1, 2, 5, 10")
	seed := flags.String("seed", "simulation", "round seed; it decides the market cycles and the world events")
	quiet := flags.Bool("no-events", false, "run without world events")
	bots := flags.String("bots", strings.Join(bot.Names(), ","),
		"comma-separated strategies, one company each: "+strings.Join(bot.Names(), ", "))
	npcs := flags.String("npcs", "", "comma-separated NPC corporations, played by their default policy: "+
		strings.Join(npc.Keys(), ", ")+", or all")
	flags.Parse(args)
	if *tickMinutes < 1 || (24*60)%*tickMinutes != 0 || *days < 1 || *every < 1 || !slices.Contains(engine.Speeds, *speed) {
		return fmt.Errorf("invalid -days, -tick-minutes, -every or -speed")
	}

	// There is no wall clock here: everyone acts at the ticks, so round time
	// is the tick times its length and constructions finish in between.
	w := engine.NewWorld(*seed, 24*60 / *tickMinutes)
	w.Speed = *speed
	w.EndTick = *days * w.TicksPerDay
	for i, name := range strings.Split(*bots, ",") {
		s, ok := bot.Lookup(strings.TrimSpace(name))
		if !ok {
			return fmt.Errorf("unknown strategy %q", name)
		}
		c, err := engine.FoundCompany(w, fmt.Sprintf("%s %d", s.Name, i+1), s.Archetype, false)
		if err != nil {
			return err
		}
		c.Strategy = s.Name
	}

	keys := strings.Split(*npcs, ",")
	if *npcs == "all" {
		keys = npc.Keys()
	}
	for _, key := range keys {
		if key = strings.TrimSpace(key); key == "" {
			continue
		}
		p, ok := npc.Lookup(key)
		if !ok {
			return fmt.Errorf("unknown NPC %q", key)
		}
		engine.FoundNPC(w, p.Name, p.Capital, p.Inventory, p.Economy).Persona = p.Key
	}

	rejected := map[string]int{}
	for range *days * w.TicksPerDay {
		var events []engine.Event
		actions := append(bot.Decide(w), npc.Decide(w)...)
		actions = append(actions, rival.Decide(w, *days*w.TicksPerDay)...)
		if !*quiet && w.Tick > 0 && w.Tick%w.TicksPerDay == 1 {
			if pick := worldevent.Draw(w); pick.Kind != "" {
				actions = append(actions, pick.Action())
			}
		}
		w, events = engine.Step(w, actions)
		for _, e := range events {
			if e.Kind == "world_event" {
				fmt.Printf("event day %d: %s %s %+d %% for %d days\n", w.Tick/w.TicksPerDay+1,
					e.Payload["kind"], e.Payload["item"], e.Payload["percent"], e.Payload["days"])
			}
			if e.Kind == "action_rejected" {
				rejected[fmt.Sprint(e.Payload["action"], ": ", e.Payload["reason"])]++
			}
		}
		day := w.Tick / w.TicksPerDay
		if w.Tick%w.TicksPerDay == 0 && (day%*every == 0 || day == *days) {
			printStandings(w, day)
		}
	}
	for reason, n := range rejected {
		fmt.Printf("rejected %s: %d\n", reason, n)
	}
	return nil
}

func printStandings(w *engine.World, day int64) {
	credits := func(cents int64) string { return fmt.Sprintf("%.0f", float64(cents)/engine.Credit) }
	fmt.Printf("day %d\n", day)
	out := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(out, "rank\tcompany\tscore\tvalue\tcapital\tsalaries\tupkeep\tbuildings\tengineers\ttitles\t")
	for _, s := range score.Compute(w).Standings {
		c := w.Company(s.CompanyID)
		upkeep := c.Stats.Power + c.Stats.Maintenance + c.Stats.Storage
		fmt.Fprintf(out, "%d\t%s\t%d\t%s\t%s\t%s\t%s\t%d\t%d\t%s\t\n", s.Rank, c.Name, s.Score,
			credits(s.Value), credits(c.Capital), credits(c.Stats.Salaries), credits(upkeep),
			len(c.Buildings), c.Engineers, strings.Join(s.Titles, " "))
	}
	out.Flush()
	var prices []string
	for _, item := range engine.SegmentItems {
		prices = append(prices, fmt.Sprintf("%s %.2f", item, float64(w.Market.Prices[item])/engine.Credit))
	}
	fmt.Printf("prices: %s\n", strings.Join(prices, ", "))
	status := map[string]int{}
	byItem := map[string]int{}
	var penalties int64
	for _, k := range w.Contracts {
		status[k.Status]++
		byItem[k.Terms.Item]++
		penalties += k.Penalties
	}
	var items []string
	for _, item := range engine.ContractItems {
		if byItem[item] > 0 {
			items = append(items, fmt.Sprintf("%s %d", item, byItem[item]))
		}
	}
	fmt.Printf("contracts: %d open offers, %d active, %d fulfilled, %d broken, %d cancelled, penalties %.2f; %s\n\n",
		len(w.Offers), status[engine.ContractActive], status[engine.ContractFulfilled], status[engine.ContractBroken],
		status[engine.ContractCancelled], float64(penalties)/engine.Credit, strings.Join(items, ", "))
}
