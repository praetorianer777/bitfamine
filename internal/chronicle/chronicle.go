// Package chronicle writes the story of a finished round (docs/CONCEPT.md
// §5.12) from the Courier archive, the final standings and the titles: with
// the LLM, or as the facts alone for the client's templates.
package chronicle

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/praetorianer777/bitfamine/internal/courier"
	"github.com/praetorianer777/bitfamine/internal/db"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/llm"
	"github.com/praetorianer777/bitfamine/internal/score"
)

const (
	MaxTitle      = 90
	MaxParagraph  = 600
	MaxParagraphs = 6
	// MaxDays is how many days of the archive the chronicle tells of.
	MaxDays = 12
)

// Day is the main fact of one Courier edition.
type Day struct {
	Day      int64        `json:"day"`
	Headline string       `json:"headline,omitempty"`
	Fact     courier.Fact `json:"fact"`
}

// Place is a company's final standing.
type Place struct {
	Rank   int      `json:"rank"`
	Name   string   `json:"name"`
	Value  int64    `json:"value"`
	Score  int64    `json:"score"`
	Titles []string `json:"titles"`
}

// Chronicle is the story of a round. Without the LLM Title and Paragraphs
// are empty and Wire is true.
type Chronicle struct {
	Round      string   `json:"round"`
	Days       int64    `json:"days"`
	Standings  []Place  `json:"standings"`
	Story      []Day    `json:"story"`
	Title      string   `json:"title,omitempty"`
	Paragraphs []string `json:"paragraphs,omitempty"`
	Wire       bool     `json:"wire"`
}

// Handler runs the chronicle job.
func Handler() jobs.Handler {
	return jobs.Handler{Run: run, Fallback: fallback}
}

// Gather collects the chronicle's facts: the final standings and the most
// important fact of each of up to MaxDays editions, spread over the round.
func Gather(ctx context.Context, q db.Querier, r *game.Round, w *engine.World) (Chronicle, error) {
	c := Chronicle{Round: r.Name, Days: w.Tick / w.TicksPerDay, Standings: []Place{}, Story: []Day{}}
	for i, s := range score.Compute(w).Standings {
		if i == 5 {
			break
		}
		c.Standings = append(c.Standings, Place{Rank: i + 1, Name: s.Name, Value: s.Value, Score: s.Score, Titles: s.Titles})
	}
	rows, err := q.QueryContext(ctx, "SELECT edition_json FROM courier WHERE round_id = ? ORDER BY day", r.ID)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	var editions []courier.Edition
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return c, err
		}
		var e courier.Edition
		if err := json.Unmarshal(data, &e); err != nil {
			return c, err
		}
		if len(e.Facts) > 0 {
			editions = append(editions, e)
		}
	}
	if err := rows.Err(); err != nil {
		return c, err
	}
	step := max(1, (len(editions)+MaxDays-1)/MaxDays)
	for i := 0; i < len(editions); i += step {
		e := editions[i]
		c.Story = append(c.Story, Day{Day: e.Day, Headline: e.Headline, Fact: e.Facts[0]})
	}
	return c, nil
}

// Bundle is the facts as the LLM reads them.
func Bundle(c Chronicle) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Round %q, %d days.\nFinal standings:\n", c.Round, c.Days)
	for _, p := range c.Standings {
		fmt.Fprintf(&b, "%d. %s, worth %s cr, score %d", p.Rank, p.Name, engine.FormatCredits(p.Value), p.Score)
		if len(p.Titles) > 0 {
			fmt.Fprintf(&b, ", titles: %s", strings.Join(p.Titles, ", "))
		}
		b.WriteString("\n")
	}
	b.WriteString("From the Courier archive:\n")
	for _, d := range c.Story {
		fmt.Fprintf(&b, "- Day %d: %s", d.Day, d.Fact.Describe())
		if d.Headline != "" {
			fmt.Fprintf(&b, " Headline: %q", d.Headline)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func names(c Chronicle) []string {
	var out []string
	for _, p := range c.Standings {
		out = append(out, p.Name)
	}
	for _, d := range c.Story {
		out = append(out, courier.Names([]courier.Fact{d.Fact})...)
	}
	return out
}

// Request asks the LLM for the chronicle.
func Request(c Chronicle) llm.Request {
	system := "You write the chronicle of a finished round of Bit Famine, a satirical game about a memory chip " +
		"shortage: a short, readable story to keep and share, in the voice of a trade paper's year-end review. " +
		fmt.Sprintf("Write in English: a title and 3 to %d paragraphs, beginning to end, ", MaxParagraphs) +
		"crowning the winner. Use only numbers and companies from the facts."
	return llm.Request{
		Messages:    []llm.Message{{Role: "system", Content: system}, {Role: "user", Content: Bundle(c)}},
		Schema:      Schema(),
		Temperature: 0.8,
		MaxTokens:   1800,
	}
}

func Schema() json.RawMessage {
	data, _ := json.Marshal(map[string]any{
		"type": "object", "additionalProperties": false,
		"properties": map[string]any{
			"title": map[string]any{"type": "string", "minLength": 1, "maxLength": MaxTitle},
			"paragraphs": map[string]any{"type": "array", "minItems": 3, "maxItems": MaxParagraphs,
				"items": map[string]any{"type": "string", "minLength": 1, "maxLength": MaxParagraph}},
		},
		"required": []string{"title", "paragraphs"},
	})
	return data
}

// Parse reads the LLM's chronicle and checks it against the facts. all
// lists every company of the round.
func Parse(c Chronicle, content string, all []string) (Chronicle, error) {
	var reply struct {
		Title      string   `json:"title"`
		Paragraphs []string `json:"paragraphs"`
	}
	if err := llm.Decode(content, llm.Lenient(Schema()), &reply); err != nil {
		return Chronicle{}, err
	}
	text := reply.Title + "\n" + strings.Join(reply.Paragraphs, "\n")
	if bad := llm.Ungrounded(text, Bundle(c), 10); len(bad) > 0 {
		return Chronicle{}, fmt.Errorf("numbers not in the facts: %s", strings.Join(bad, ", "))
	}
	if bad := llm.Misnamed(text, all, names(c)); len(bad) > 0 {
		return Chronicle{}, fmt.Errorf("mentions %s", strings.Join(bad, ", "))
	}
	c.Title, c.Paragraphs, c.Wire = reply.Title, reply.Paragraphs, false
	return c, nil
}

type desk struct {
	chronicle Chronicle
	all       []string
}

func prepare(ctx context.Context, conn *sql.DB, job jobs.Job) (*desk, error) {
	r, err := game.GetRound(ctx, conn, job.RoundID)
	if err != nil || r == nil {
		return nil, err
	}
	w, err := game.LoadState(ctx, conn, r.ID, r.CurrentTick)
	if err != nil {
		return nil, err
	}
	c, err := Gather(ctx, conn, r, w)
	if err != nil {
		return nil, err
	}
	d := &desk{chronicle: c}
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
	call, err := env.Chat(ctx, Request(d.chronicle))
	if err != nil {
		return err
	}
	c, err := Parse(d.chronicle, call.Response.Content, d.all)
	if err != nil {
		if rerr := env.Reject(ctx, call, err.Error()); rerr != nil {
			return rerr
		}
		return err
	}
	return Save(ctx, env.DB(), job.RoundID, c, time.Now())
}

func fallback(ctx context.Context, conn *sql.DB, job jobs.Job) error {
	d, err := prepare(ctx, conn, job)
	if err != nil || d == nil {
		return err
	}
	d.chronicle.Wire = true
	return Save(ctx, conn, job.RoundID, d.chronicle, time.Now())
}

// Save stores the chronicle, replacing an earlier one.
func Save(ctx context.Context, conn *sql.DB, roundID int64, c Chronicle, now time.Time) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, `INSERT INTO chronicle (round_id, chronicle_json, wire, created_at)
		VALUES (?, ?, ?, ?) ON CONFLICT (round_id) DO UPDATE SET chronicle_json = excluded.chronicle_json,
		wire = excluded.wire, created_at = excluded.created_at`, roundID, data, c.Wire, now.Unix())
	return err
}

// Load returns the round's chronicle, or nil while there is none.
func Load(ctx context.Context, q db.Querier, roundID int64) (*Chronicle, error) {
	var data []byte
	err := q.QueryRowContext(ctx, "SELECT chronicle_json FROM chronicle WHERE round_id = ?", roundID).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var c Chronicle
	return &c, json.Unmarshal(data, &c)
}
