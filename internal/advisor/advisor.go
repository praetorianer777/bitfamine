// Package advisor writes each player's daily private note (docs/CONCEPT.md
// §5.11): the engine computes the day's figures and one or two hints from
// the player's own state, the LLM only lends them the voice of a dry butler.
package advisor

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/praetorianer777/bitfamine/internal/db"
	"github.com/praetorianer777/bitfamine/internal/deal"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/llm"
)

const (
	MaxHints = 2
	MaxText  = 600
)

// Summary is the company's day in figures. Money is in cents.
type Summary struct {
	CapitalBefore int64            `json:"capital_before"`
	Capital       int64            `json:"capital"`
	Revenue       int64            `json:"revenue"`
	Costs         int64            `json:"costs"`
	Produced      map[string]int64 `json:"produced"`
	Sold          map[string]int64 `json:"sold"`
}

// Hint is a suggestion computed from the company's own state.
type Hint struct {
	Kind     string `json:"kind"`
	Building string `json:"building,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Item     string `json:"item,omitempty"`
	Other    string `json:"other,omitempty"`
	Count    int64  `json:"count,omitempty"`
	Value    int64  `json:"value,omitempty"`
	Days     int64  `json:"days,omitempty"`
	weight   int
}

// Note is one day's note. Without the LLM Text is empty and Wire is true.
type Note struct {
	Day     int64   `json:"day"`
	Summary Summary `json:"summary"`
	Hints   []Hint  `json:"hints"`
	Text    string  `json:"text,omitempty"`
	Wire    bool    `json:"wire"`
}

// Compute is the note for the day that ended at w's tick; before is the
// state a day earlier.
func Compute(w, before *engine.World, companyID int64) Note {
	c := w.Company(companyID)
	n := Note{Day: w.Tick / w.TicksPerDay, Hints: []Hint{}}
	s := Summary{Capital: c.Capital, Revenue: c.Stats.Revenue, Produced: map[string]int64{}, Sold: map[string]int64{}}
	spent := func(st engine.Stats) int64 {
		return st.Salaries + st.Power + st.Maintenance + st.Storage + st.Interest + st.Parts
	}
	s.Costs = spent(c.Stats)
	maps.Copy(s.Produced, c.Stats.Produced)
	maps.Copy(s.Sold, c.Stats.Sold)
	if p := before.Company(companyID); p != nil {
		s.CapitalBefore = p.Capital
		s.Revenue -= p.Stats.Revenue
		s.Costs -= spent(p.Stats)
		for item, v := range p.Stats.Produced {
			s.Produced[item] -= v
		}
		for item, v := range p.Stats.Sold {
			s.Sold[item] -= v
		}
	}
	maps.DeleteFunc(s.Produced, func(_ string, v int64) bool { return v <= 0 })
	maps.DeleteFunc(s.Sold, func(_ string, v int64) bool { return v <= 0 })
	n.Summary = s

	var hints []Hint
	if costs := engine.DailyCosts(w, c).Total; costs > c.Capital {
		hints = append(hints, Hint{Kind: "cash_short", Value: costs, weight: 100})
	}
	idle := map[string]int64{}
	for _, b := range c.Buildings {
		if b.Operational() && b.IdleReason != "" && engine.IsProducer(b.Kind) {
			idle[b.Kind+"/"+b.IdleReason]++
		}
	}
	for _, key := range slices.Sorted(maps.Keys(idle)) {
		kind, reason, _ := strings.Cut(key, "/")
		hints = append(hints, Hint{Kind: "idle", Building: kind, Reason: reason, Count: idle[key], weight: 80})
	}
	for _, l := range c.Loans {
		if days := (l.DueTick - w.Tick) / w.TicksPerDay; days <= 2 {
			hints = append(hints, Hint{Kind: "loan_due", Value: l.Principal, Days: max(0, days), weight: 75})
		}
	}
	for _, k := range w.Contracts {
		if k.Status == engine.ContractActive && k.Terms.Seller == c.ID && k.Shortfalls > 0 {
			other := ""
			if b := w.Company(k.Terms.Buyer); b != nil {
				other = b.Name
			}
			hints = append(hints, Hint{Kind: "shortfall", Item: k.Terms.Item, Other: other, weight: 90})
		}
	}
	var unsold int64
	for item, amount := range c.Inventory {
		if item != engine.Wafer || !slices.ContainsFunc(c.Buildings, func(b engine.Building) bool { return b.Kind == "test_lab" }) {
			unsold += amount * engine.WorldBid(w, item)
		}
	}
	if unsold > max(c.Capital, 2_000*engine.Credit) {
		hints = append(hints, Hint{Kind: "unsold", Value: unsold, weight: 60})
	}
	if room := c.Capacity("warehouse"); room > 0 && c.StoredUnits()*100 > room*85 {
		hints = append(hints, Hint{Kind: "storage", weight: 50})
	}
	slices.SortStableFunc(hints, func(a, b Hint) int { return cmp.Compare(b.weight, a.weight) })
	n.Hints = append(n.Hints, hints[:min(len(hints), MaxHints)]...)
	return n
}

// Describe is the note's figures and hints as the LLM reads them.
func (n Note) Describe() string {
	cr := engine.FormatCredits
	var b strings.Builder
	s := n.Summary
	fmt.Fprintf(&b, "Day %d. Capital went from %s cr to %s cr. Sales brought in %s cr; running costs, salaries and parts took %s cr.\n",
		n.Day, cr(s.CapitalBefore), cr(s.Capital), cr(s.Revenue), cr(s.Costs))
	for _, item := range slices.Sorted(maps.Keys(s.Produced)) {
		fmt.Fprintf(&b, "Made %d %s.\n", s.Produced[item], deal.ItemName(item))
	}
	for _, item := range slices.Sorted(maps.Keys(s.Sold)) {
		fmt.Fprintf(&b, "Sold %d %s.\n", s.Sold[item], deal.ItemName(item))
	}
	b.WriteString("Suggestions to make:\n")
	for _, h := range n.Hints {
		switch h.Kind {
		case "cash_short":
			fmt.Fprintf(&b, "- Tonight's bills of %s cr exceed the capital: sell stock or cut costs.\n", cr(h.Value))
		case "idle":
			fmt.Fprintf(&b, "- %d %s stand idle (%s).\n", h.Count, strings.ReplaceAll(h.Building, "_", " "), strings.ReplaceAll(h.Reason, "_", " "))
		case "loan_due":
			fmt.Fprintf(&b, "- A loan of %s cr falls due in %d days.\n", cr(h.Value), h.Days)
		case "shortfall":
			fmt.Fprintf(&b, "- Deliveries of %s to %s fell short; the contract may break.\n", deal.ItemName(h.Item), h.Other)
		case "unsold":
			fmt.Fprintf(&b, "- Stock worth %s cr sits unsold.\n", cr(h.Value))
		case "storage":
			b.WriteString("- The warehouse is nearly full.\n")
		}
	}
	if len(n.Hints) == 0 {
		b.WriteString("- Nothing pressing: things run.\n")
	}
	return b.String()
}

// Request asks the LLM for the note in the advisor's voice.
func Request(n Note, company string) llm.Request {
	system := "You are the personal advisor of " + company + " in Bit Famine, a satirical game about a memory chip " +
		"shortage: a dry, sarcastic butler. Write a short private note to your employer in English, three to five " +
		fmt.Sprintf("sentences, at most %d characters: how the day went and the suggestions given, nothing else. ", MaxText) +
		"Use only the numbers in the facts and name no other company than those in them."
	return llm.Request{
		Messages: []llm.Message{{Role: "system", Content: system}, {Role: "user", Content: n.Describe()}},
		Schema: json.RawMessage(fmt.Sprintf(`{"type":"object","additionalProperties":false,`+
			`"properties":{"text":{"type":"string","minLength":1,"maxLength":%d}},"required":["text"]}`, MaxText)),
		Temperature: 0.8,
		MaxTokens:   400,
	}
}

// Parse reads the LLM's note and checks its numbers and names.
func Parse(n Note, content string, all []string, company string) (Note, error) {
	var reply struct {
		Text string `json:"text"`
	}
	if err := llm.Decode(content, llm.Lenient(Request(n, company).Schema), &reply); err != nil {
		return Note{}, err
	}
	text := strings.TrimSpace(reply.Text)
	if bad := llm.Ungrounded(text, n.Describe(), 10); len(bad) > 0 {
		return Note{}, fmt.Errorf("numbers not in the facts: %s", strings.Join(bad, ", "))
	}
	allowed := []string{company}
	for _, h := range n.Hints {
		if h.Other != "" {
			allowed = append(allowed, h.Other)
		}
	}
	if bad := llm.Misnamed(text, all, allowed); len(bad) > 0 {
		return Note{}, fmt.Errorf("mentions %s", strings.Join(bad, ", "))
	}
	n.Text, n.Wire = text, false
	return n, nil
}

// Handler runs the advisor job.
func Handler() jobs.Handler {
	return jobs.Handler{Run: run, Fallback: fallback}
}

type desk struct {
	note    Note
	company string
	all     []string
}

func prepare(ctx context.Context, conn *sql.DB, job jobs.Job) (*desk, error) {
	var p struct {
		Tick int64 `json:"tick"`
	}
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return nil, err
	}
	r, err := game.GetRound(ctx, conn, job.RoundID)
	if err != nil || r == nil {
		return nil, err
	}
	w, err := game.LoadState(ctx, conn, r.ID, p.Tick)
	if err != nil {
		return nil, err
	}
	c := w.Company(job.SubjectID)
	if c == nil {
		return nil, nil
	}
	before, err := game.LoadState(ctx, conn, r.ID, max(0, p.Tick-w.TicksPerDay))
	if err != nil {
		return nil, err
	}
	d := &desk{note: Compute(w, before, c.ID), company: c.Name}
	for _, co := range w.Companies {
		d.all = append(d.all, co.Name)
	}
	return d, nil
}

func run(ctx context.Context, env *jobs.Env, job jobs.Job) error {
	d, err := prepare(ctx, env.DB(), job)
	if err != nil || d == nil {
		return err
	}
	call, err := env.Chat(ctx, Request(d.note, d.company))
	if err != nil {
		return err
	}
	n, err := Parse(d.note, call.Response.Content, d.all, d.company)
	if err != nil {
		if rerr := env.Reject(ctx, call, err.Error()); rerr != nil {
			return rerr
		}
		return err
	}
	return Save(ctx, env.DB(), job.RoundID, job.SubjectID, n, time.Now())
}

func fallback(ctx context.Context, conn *sql.DB, job jobs.Job) error {
	d, err := prepare(ctx, conn, job)
	if err != nil || d == nil {
		return err
	}
	d.note.Wire = true
	return Save(ctx, conn, job.RoundID, job.SubjectID, d.note, time.Now())
}

// Save stores the note; a second one for the same day is ignored.
func Save(ctx context.Context, conn *sql.DB, roundID, companyID int64, n Note, now time.Time) error {
	data, err := json.Marshal(n)
	if err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, `INSERT INTO advisor_note (round_id, company_id, day, note_json, wire, created_at)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, roundID, companyID, n.Day, data, n.Wire, now.Unix())
	return err
}

// Latest returns the company's newest note, or nil.
func Latest(ctx context.Context, q db.Querier, roundID, companyID int64) (*Note, error) {
	var data []byte
	err := q.QueryRowContext(ctx, `SELECT note_json FROM advisor_note WHERE round_id = ? AND company_id = ?
		ORDER BY day DESC LIMIT 1`, roundID, companyID).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var n Note
	return &n, json.Unmarshal(data, &n)
}
