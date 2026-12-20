package courier

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/praetorianer777/bitfamine/internal/db"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/llm"
)

const (
	MaxHeadline   = 90
	MaxTitle      = 80
	MaxBody       = 420
	MaxCommentary = 320
	MaxLetter     = 320
	MaxArticles   = 5
)

// Article is one piece of an edition.
type Article struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// Edition is one day's paper. Without the LLM only Day and Facts are set
// and Wire is true; the client writes the articles from the facts.
type Edition struct {
	Day        int64     `json:"day"`
	Facts      []Fact    `json:"facts"`
	Headline   string    `json:"headline,omitempty"`
	Articles   []Article `json:"articles,omitempty"`
	Commentary string    `json:"commentary,omitempty"`
	Letter     string    `json:"letter,omitempty"`
	Wire       bool      `json:"wire"`
}

// Handler runs the courier job.
func Handler() jobs.Handler {
	return jobs.Handler{Run: run, Fallback: fallback}
}

type desk struct {
	day   int64
	facts []Fact
	// all are the names of every company of the round.
	all []string
}

// prepare gathers the facts of the day that ended at the job's tick. It
// returns nil when the round is gone.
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
	facts, err := Gather(ctx, conn, r.ID, w)
	if err != nil {
		return nil, err
	}
	all := make([]string, 0, len(w.Companies))
	for _, c := range w.Companies {
		all = append(all, c.Name)
	}
	return &desk{day: p.Tick / w.TicksPerDay, facts: facts, all: all}, nil
}

func run(ctx context.Context, env *jobs.Env, job jobs.Job) error {
	d, err := prepare(ctx, env.DB(), job)
	if err != nil || d == nil {
		return err
	}
	call, err := env.Chat(ctx, Request(d.day, d.facts))
	if err != nil {
		return err
	}
	e, err := Parse(d.day, d.facts, call.Response.Content, d.all)
	if err != nil {
		if rerr := env.Reject(ctx, call, err.Error()); rerr != nil {
			return rerr
		}
		return err
	}
	return Save(ctx, env.DB(), job.RoundID, e, time.Now())
}

func fallback(ctx context.Context, conn *sql.DB, job jobs.Job) error {
	d, err := prepare(ctx, conn, job)
	if err != nil || d == nil {
		return err
	}
	return Save(ctx, conn, job.RoundID, Edition{Day: d.day, Facts: d.facts, Wire: true}, time.Now())
}

// Request asks the LLM for the edition.
func Request(day int64, facts []Fact) llm.Request {
	system := "You write the Memory Courier, the trade paper of Bit Famine, a satirical game about a memory chip " +
		"shortage. Tone: dry, knowing, a little absurd, like a trade paper that has seen too many hype cycles. " +
		"Write in English. Report only the facts given: every number you write must appear in them, and name no " +
		"company the facts do not name. Write a headline, one short article per important fact (most important " +
		"first, at most " + fmt.Sprint(MaxArticles) + "), a two-sentence market commentary and an invented " +
		"reader letter signed with an invented name."
	return llm.Request{
		Messages: []llm.Message{
			{Role: "system", Content: system},
			{Role: "user", Content: Bundle(day, facts)},
		},
		Schema:      Schema(),
		Temperature: 0.8,
		MaxTokens:   1400,
	}
}

// Schema is the shape of an edition.
func Schema() json.RawMessage {
	text := func(n int) map[string]any { return map[string]any{"type": "string", "minLength": 1, "maxLength": n} }
	data, _ := json.Marshal(map[string]any{
		"type": "object", "additionalProperties": false,
		"properties": map[string]any{
			"headline": text(MaxHeadline),
			"articles": map[string]any{"type": "array", "minItems": 1, "maxItems": MaxArticles,
				"items": map[string]any{"type": "object", "additionalProperties": false,
					"properties": map[string]any{"title": text(MaxTitle), "body": text(MaxBody)},
					"required":   []string{"title", "body"}}},
			"commentary": text(MaxCommentary),
			"letter":     text(MaxLetter),
		},
		"required": []string{"headline", "articles", "commentary", "letter"},
	})
	return data
}

// Parse reads the LLM's edition and checks it against the facts: numbers
// that are not in them, or companies they do not name, are an error. all
// lists every company of the round; nil checks only the facts' names.
func Parse(day int64, facts []Fact, content string, all []string) (Edition, error) {
	var e Edition
	if err := llm.Decode(content, llm.Lenient(Schema()), &e); err != nil {
		return Edition{}, err
	}
	e.Day, e.Facts, e.Wire = day, facts, false
	text := []string{e.Headline, e.Commentary, e.Letter}
	for _, a := range e.Articles {
		text = append(text, a.Title, a.Body)
	}
	joined := strings.Join(text, "\n")
	bundle := Bundle(day, facts)
	if bad := llm.Ungrounded(joined, bundle, 10); len(bad) > 0 {
		return Edition{}, fmt.Errorf("numbers not in the facts: %s", strings.Join(bad, ", "))
	}
	if all != nil {
		if bad := llm.Misnamed(joined, all, Names(facts)); len(bad) > 0 {
			return Edition{}, fmt.Errorf("mentions %s", strings.Join(bad, ", "))
		}
	}
	return e, nil
}

// Save stores the edition; a second edition for the same day is ignored.
func Save(ctx context.Context, conn *sql.DB, roundID int64, e Edition, now time.Time) error {
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, `INSERT INTO courier (round_id, day, edition_json, wire, created_at)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, roundID, e.Day, data, e.Wire, now.Unix())
	return err
}

// Load returns the edition of the day, or the latest when day is 0, and the
// days that have one. It returns nil when there is none.
func Load(ctx context.Context, q db.Querier, roundID, day int64) (*Edition, []int64, error) {
	rows, err := q.QueryContext(ctx, "SELECT day FROM courier WHERE round_id = ? ORDER BY day", roundID)
	if err != nil {
		return nil, nil, err
	}
	days := []int64{}
	for rows.Next() {
		var d int64
		if err := rows.Scan(&d); err != nil {
			rows.Close()
			return nil, nil, err
		}
		days = append(days, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(days) == 0 {
		return nil, days, err
	}
	if day == 0 {
		day = days[len(days)-1]
	}
	var data []byte
	err = q.QueryRowContext(ctx, "SELECT edition_json FROM courier WHERE round_id = ? AND day = ?", roundID, day).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, days, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var e Edition
	if err := json.Unmarshal(data, &e); err != nil {
		return nil, nil, err
	}
	return &e, days, nil
}
