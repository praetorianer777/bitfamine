// Package worldevent picks the day's world event from the engine's catalog:
// with the LLM, which also writes the news, or with a draw from the round
// seed whose text the client fills in from a template.
package worldevent

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/praetorianer777/bitfamine/internal/deal"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/llm"
)

// Handler runs the world event job.
func Handler() jobs.Handler {
	return jobs.Handler{Run: run, Fallback: fallback}
}

// Pick is a chosen event; Kind "" means none today.
type Pick struct {
	Kind     string
	Item     string
	Percent  int64
	Days     int64
	Follows  int64
	Headline string
	Text     string
}

// Action is the engine action that starts the event.
func (p Pick) Action() engine.Action {
	params := engine.Params{"kind": p.Kind, "item": p.Item, "percent": p.Percent, "days": p.Days,
		"headline": p.Headline, "text": p.Text, "wire": p.Text == ""}
	if p.Follows != 0 {
		params["follows"] = p.Follows
	}
	return engine.Action{Kind: "world_event", Params: params}
}

func run(ctx context.Context, env *jobs.Env, job jobs.Job) error {
	w, err := load(ctx, env.DB(), job)
	if err != nil || w == nil {
		return err
	}
	call, err := env.Chat(ctx, Request(w))
	if err != nil {
		return err
	}
	pick, err := Parse(w, call.Response.Content)
	if err != nil {
		if rerr := env.Reject(ctx, call, err.Error()); rerr != nil {
			return rerr
		}
		return err
	}
	return queue(ctx, env.DB(), job, pick)
}

func fallback(ctx context.Context, conn *sql.DB, job jobs.Job) error {
	w, err := load(ctx, conn, job)
	if err != nil || w == nil {
		return err
	}
	return queue(ctx, conn, job, Draw(w))
}

func load(ctx context.Context, conn *sql.DB, job jobs.Job) (*engine.World, error) {
	r, err := game.GetRound(ctx, conn, job.RoundID)
	if err != nil || r == nil || r.Status != "running" {
		return nil, err
	}
	return game.LoadState(ctx, conn, r.ID, r.CurrentTick)
}

func queue(ctx context.Context, conn *sql.DB, job jobs.Job, pick Pick) error {
	if pick.Kind == "" {
		return nil
	}
	return game.QueueNPCActions(ctx, conn, job.RoundID, 0, job.ID, []engine.Action{pick.Action()}, time.Now())
}

// Candidates are the events that may start now, each with its bounds.
func Candidates(w *engine.World) []Pick {
	var out []Pick
	follows := engine.FollowUps(w)
	for _, kind := range engine.EventKinds {
		spec := engine.EventCatalog[kind]
		items := spec.Items
		if spec.Effect == engine.EventPower {
			items = []string{""}
		}
		for _, item := range items {
			if engine.CheckWorldEvent(w, kind, item, spec.MinPercent, spec.MinDays, 0) != "" {
				continue
			}
			out = append(out, Pick{Kind: kind, Item: item})
			for id, kinds := range follows {
				if slices.Contains(kinds, kind) {
					out = append(out, Pick{Kind: kind, Item: item, Follows: id})
				}
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Pick) int { return int(a.Follows - b.Follows) })
	return out
}

// Draw picks the day's event from the round seed: on two days in three one
// event, a follow-up when one is possible and the draw says so.
func Draw(w *engine.World) Pick {
	h := fnv.New64a()
	fmt.Fprintf(h, "%s/world_event/%d", w.RoundSeed, w.Tick/w.TicksPerDay)
	n := h.Sum64()
	candidates := Candidates(w)
	if n%3 == 0 || len(candidates) == 0 {
		return Pick{}
	}
	n /= 3
	var followUps []Pick
	for _, c := range candidates {
		if c.Follows != 0 {
			followUps = append(followUps, c)
		}
	}
	pool := candidates
	if len(followUps) > 0 && n%2 == 0 {
		pool = followUps
	}
	n /= 2
	pick := pool[n%uint64(len(pool))]
	n /= uint64(len(pool))
	spec := engine.EventCatalog[pick.Kind]
	pick.Percent = spec.MinPercent + int64(n%uint64(spec.MaxPercent-spec.MinPercent+1))/5*5
	n /= 64
	pick.Days = spec.MinDays + int64(n%uint64(spec.MaxDays-spec.MinDays+1))
	return pick
}

// Request asks the LLM to choose one event of the catalog, or none, and to
// write it up.
func Request(w *engine.World) llm.Request {
	system := "You are the world of Bit Famine, a satirical browser game about a memory chip shortage. " +
		"Once a day you may set off one world event from the catalog: a new AI model family, a fab fire, " +
		"a strike at a port, a government programme. Choose something that fits the market and the recent " +
		"news, or nothing. A follow-up continues an earlier event's story. Write a news headline and two or " +
		fmt.Sprintf("three sentences in English, dry and a little absurd, at most %d characters. ", engine.MaxEventText) +
		"Name no company. Use no numbers except the event's percent and days."
	return llm.Request{
		Messages: []llm.Message{
			{Role: "system", Content: system},
			{Role: "user", Content: Facts(w)},
		},
		Schema:      Schema(w),
		Temperature: 0.9,
		MaxTokens:   400,
	}
}

// Facts is the bundle the LLM decides from.
func Facts(w *engine.World) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Day %d of the round.\nMarket (price against its base price):\n", w.Tick/w.TicksPerDay+1)
	for _, item := range engine.SegmentItems {
		base := engine.BasePrices[item]
		if base == 0 {
			continue
		}
		fmt.Fprintf(&b, "- %s: %+d %%\n", deal.ItemName(item), (engine.FairPrice(w, item)-base)*100/base)
	}
	b.WriteString("Recent world events:\n")
	recent := 0
	for _, e := range slices.Backward(w.Market.Events) {
		if recent == 5 {
			break
		}
		recent++
		state := "over"
		if e.Active(w.Tick) {
			state = "running"
		}
		fmt.Fprintf(&b, "- #%d %s %s %+d %% (%s)\n", e.ID, e.Kind, deal.ItemName(e.Item), e.Percent, state)
	}
	if recent == 0 {
		b.WriteString("- none yet\n")
	}
	b.WriteString("Catalog of events that may start today:\n")
	seen := map[string]bool{}
	for _, c := range Candidates(w) {
		if seen[c.Kind] {
			continue
		}
		seen[c.Kind] = true
		spec := engine.EventCatalog[c.Kind]
		fmt.Fprintf(&b, "- %s: %s %s by %d to %d %% for %d to %d days\n", c.Kind, spec.Effect,
			map[int64]string{1: "rises", -1: "falls"}[spec.Sign], spec.MinPercent, spec.MaxPercent, spec.MinDays, spec.MaxDays)
	}
	if follows := engine.FollowUps(w); len(follows) > 0 {
		b.WriteString("Possible follow-ups (set follows to the event's number):\n")
		for _, id := range slices.Sorted(maps.Keys(follows)) {
			fmt.Fprintf(&b, "- #%d may be followed by %s\n", id, strings.Join(follows[id], ", "))
		}
	}
	return b.String()
}

// Schema allows exactly today's candidates and "none".
func Schema(w *engine.World) json.RawMessage {
	shapes := []any{map[string]any{"type": "object", "additionalProperties": false,
		"properties": map[string]any{"kind": map[string]any{"const": "none"}}, "required": []string{"kind"}}}
	byKind := map[string][]string{}
	followsByKind := map[string][]int64{}
	for _, c := range Candidates(w) {
		key := deal.ItemKey(c.Item)
		if c.Item == "" {
			key = "all"
		}
		if !slices.Contains(byKind[c.Kind], key) {
			byKind[c.Kind] = append(byKind[c.Kind], key)
		}
		if c.Follows != 0 && !slices.Contains(followsByKind[c.Kind], c.Follows) {
			followsByKind[c.Kind] = append(followsByKind[c.Kind], c.Follows)
		}
	}
	for _, kind := range engine.EventKinds {
		if len(byKind[kind]) == 0 {
			continue
		}
		spec := engine.EventCatalog[kind]
		follows := append([]int64{0}, followsByKind[kind]...)
		shapes = append(shapes, map[string]any{"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"kind":     map[string]any{"const": kind},
				"item":     map[string]any{"enum": byKind[kind]},
				"percent":  map[string]any{"type": "integer", "minimum": spec.MinPercent, "maximum": spec.MaxPercent},
				"days":     map[string]any{"type": "integer", "minimum": spec.MinDays, "maximum": spec.MaxDays},
				"follows":  map[string]any{"enum": follows},
				"headline": map[string]any{"type": "string", "minLength": 1, "maxLength": engine.MaxHeadline},
				"text":     map[string]any{"type": "string", "minLength": 1, "maxLength": engine.MaxEventText},
			},
			"required": []string{"kind", "item", "percent", "days", "follows", "headline", "text"}})
	}
	data, _ := json.Marshal(map[string]any{"oneOf": shapes})
	return data
}

// Parse reads the LLM's choice and checks it against the catalog and the
// facts: an event the engine would refuse, a text with numbers of its own or
// a company's name is an error.
func Parse(w *engine.World, content string) (Pick, error) {
	var reply struct {
		Kind     string `json:"kind"`
		Item     string `json:"item"`
		Percent  int64  `json:"percent"`
		Days     int64  `json:"days"`
		Follows  int64  `json:"follows"`
		Headline string `json:"headline"`
		Text     string `json:"text"`
	}
	if err := llm.Decode(content, llm.Lenient(Schema(w)), &reply); err != nil {
		return Pick{}, err
	}
	if reply.Kind == "none" {
		return Pick{}, nil
	}
	item := ""
	if reply.Item != "all" {
		item = deal.ItemByKey(reply.Item)
	}
	pick := Pick{Kind: reply.Kind, Item: item, Percent: reply.Percent, Days: reply.Days, Follows: reply.Follows,
		Headline: strings.TrimSpace(reply.Headline), Text: strings.TrimSpace(reply.Text)}
	if reason := engine.CheckWorldEvent(w, pick.Kind, pick.Item, pick.Percent, pick.Days, pick.Follows); reason != "" {
		return Pick{}, fmt.Errorf("event refused: %s", reason)
	}
	facts := fmt.Sprintf("%d %d", pick.Percent, pick.Days)
	if bad := llm.Ungrounded(pick.Headline+" "+pick.Text, facts, 3); len(bad) > 0 {
		return Pick{}, fmt.Errorf("numbers not in the event: %s", strings.Join(bad, ", "))
	}
	var names []string
	for _, c := range w.Companies {
		names = append(names, c.Name)
	}
	if bad := llm.Misnamed(pick.Headline+" "+pick.Text, names, nil); len(bad) > 0 {
		return Pick{}, fmt.Errorf("mentions %s", strings.Join(bad, ", "))
	}
	return pick, nil
}
