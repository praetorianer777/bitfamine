// Package llmbackend keeps the named LLM servers that LLM-played companies can
// run on: those from the environment, which are fixed, and those an admin
// adds, edits and removes at runtime, stored in the database.
package llmbackend

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/praetorianer777/bitfamine/internal/config"
	"github.com/praetorianer777/bitfamine/internal/db"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/llm"
)

const (
	MaxSlots          = 8
	MinTimeoutSeconds = 10
	MaxTimeoutSeconds = 600
	// DefaultTimeoutSeconds matches the environment's default.
	DefaultTimeoutSeconds = 120
)

// ErrInvalid is a backend that cannot be saved; Reason is a stable error code.
type ErrInvalid struct{ Reason string }

func (e *ErrInvalid) Error() string { return "llmbackend: " + e.Reason }

func (e *ErrInvalid) RefusalCode() string { return e.Reason }

// Backend is one named LLM server.
type Backend struct {
	Name           string
	URL            string
	Key            string
	Model          string
	Slots          int
	TimeoutSeconds int
	Thinking       []string
	// Configured marks a backend from the environment, which the admin UI
	// shows but cannot change.
	Configured bool
}

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// Normalize trims the fields, drops a trailing "/v1" from the URL, which the
// client adds itself, and fills defaults; it refuses what cannot work.
func Normalize(b Backend) (Backend, error) {
	b.Name = strings.ToLower(strings.TrimSpace(b.Name))
	if !namePattern.MatchString(b.Name) {
		return b, &ErrInvalid{"invalid_backend_name"}
	}
	b.URL = strings.TrimRight(strings.TrimSpace(b.URL), "/")
	b.URL = strings.TrimRight(strings.TrimSuffix(b.URL, "/v1"), "/")
	u, err := url.Parse(b.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return b, &ErrInvalid{"invalid_backend_url"}
	}
	b.Key = strings.TrimSpace(b.Key)
	b.Model = strings.TrimSpace(b.Model)
	if b.Slots == 0 {
		b.Slots = 1
	}
	if b.Slots < 1 || b.Slots > MaxSlots {
		return b, &ErrInvalid{"invalid_backend_slots"}
	}
	if b.TimeoutSeconds == 0 {
		b.TimeoutSeconds = DefaultTimeoutSeconds
	}
	if b.TimeoutSeconds < MinTimeoutSeconds || b.TimeoutSeconds > MaxTimeoutSeconds {
		return b, &ErrInvalid{"invalid_backend_timeout"}
	}
	var thinking []string
	for _, k := range b.Thinking {
		if k = strings.TrimSpace(k); k != "" && !slices.Contains(thinking, k) {
			thinking = append(thinking, k)
		}
	}
	slices.Sort(thinking)
	b.Thinking = thinking
	return b, nil
}

// Stored lists the backends in the database by name.
func Stored(ctx context.Context, q db.Querier) ([]Backend, error) {
	rows, err := q.QueryContext(ctx, `SELECT name, url, api_key, model, slots, timeout_seconds, thinking
		FROM llm_backend ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Backend
	for rows.Next() {
		var b Backend
		var thinking string
		if err := rows.Scan(&b.Name, &b.URL, &b.Key, &b.Model, &b.Slots, &b.TimeoutSeconds, &thinking); err != nil {
			return nil, err
		}
		b.Thinking = split(thinking)
		out = append(out, b)
	}
	return out, rows.Err()
}

// All lists the environment's backends and then the stored ones, each by
// name. A stored backend that an environment one shadows is left out.
func All(ctx context.Context, q db.Querier, env map[string]config.LLM) ([]Backend, error) {
	var out []Backend
	for _, name := range sortedNames(env) {
		e := env[name]
		out = append(out, Backend{
			Name: name, URL: e.URL, Key: e.Key, Model: e.Model, Slots: e.Slots,
			TimeoutSeconds: int(e.Timeout / time.Second), Thinking: e.Thinking, Configured: true,
		})
	}
	stored, err := Stored(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, b := range stored {
		if _, shadowed := env[b.Name]; !shadowed {
			out = append(out, b)
		}
	}
	return out, nil
}

// Exists tells whether a company can be put on the named backend; "" is the
// main server.
func Exists(ctx context.Context, q db.Querier, env map[string]config.LLM, name string) (bool, error) {
	if _, ok := env[name]; name == "" || ok {
		return true, nil
	}
	var n int
	err := q.QueryRowContext(ctx, "SELECT COUNT(*) FROM llm_backend WHERE name = ?", name).Scan(&n)
	return n > 0, err
}

// Save adds or replaces a stored backend. An empty key keeps the one stored,
// so the admin UI need not know it, but only at the same URL: a stored key is
// never sent to a server the admin did not enter it for. Names from the
// environment are refused.
func Save(ctx context.Context, q db.Querier, env map[string]config.LLM, b Backend, now time.Time) (Backend, error) {
	b, err := Normalize(b)
	if err != nil {
		return b, err
	}
	if _, ok := env[b.Name]; ok {
		return b, &ErrInvalid{"backend_configured"}
	}
	if b.Key == "" {
		var url, key string
		err := q.QueryRowContext(ctx, "SELECT url, api_key FROM llm_backend WHERE name = ?", b.Name).Scan(&url, &key)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return b, err
		}
		if key != "" && url != b.URL {
			return b, &ErrInvalid{"backend_key_required"}
		}
	}
	_, err = q.ExecContext(ctx, `INSERT INTO llm_backend
		(name, url, api_key, model, slots, timeout_seconds, thinking, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (name) DO UPDATE SET url = excluded.url,
			api_key = CASE WHEN excluded.api_key = '' AND excluded.url = llm_backend.url
				THEN llm_backend.api_key ELSE excluded.api_key END,
			model = excluded.model, slots = excluded.slots, timeout_seconds = excluded.timeout_seconds,
			thinking = excluded.thinking, updated_at = excluded.updated_at`,
		b.Name, b.URL, b.Key, b.Model, b.Slots, b.TimeoutSeconds, strings.Join(b.Thinking, ","), now.Unix())
	return b, err
}

// Delete removes a stored backend and moves the companies on it back to the
// main server; it reports whether there was one.
func Delete(ctx context.Context, conn *sql.DB, name string) (bool, error) {
	var found bool
	err := db.Tx(ctx, conn, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM llm_backend WHERE name = ?", name)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		found = true
		_, err = tx.ExecContext(ctx, "DELETE FROM llm_model WHERE backend = ?", name)
		return err
	})
	return found, err
}

// Client makes the LLM client for a backend.
func Client(b Backend) *llm.Client {
	// One idle slot on a llama.cpp server, as the environment's default; a
	// server without /slots, such as OpenRouter, counts as having room.
	return llm.New(llm.Config{
		URL: b.URL, Key: b.Key, Model: b.Model, Slots: b.Slots, FreeSlots: 1,
		Timeout: time.Duration(b.TimeoutSeconds) * time.Second, Retries: 3,
	})
}

// Registry hands the job queue the current backends. Clients of backends
// whose settings did not change are kept across reloads, so their limit on
// requests at once holds while jobs run.
type Registry struct {
	DB    *sql.DB
	Env   map[string]config.LLM
	Queue *jobs.Queue
	// BaseWorkers are the queue's workers for the main server.
	BaseWorkers int

	mu      sync.Mutex
	clients map[string]cached
}

type cached struct {
	backend Backend
	client  *llm.Client
}

// Reload reads the backends again and gives them to the queue.
func (r *Registry) Reload(ctx context.Context) error {
	// Read under the lock too, so a reload that read earlier cannot hand the
	// queue its older list after a later one.
	r.mu.Lock()
	defer r.mu.Unlock()
	all, err := All(ctx, r.DB, r.Env)
	if err != nil {
		return err
	}
	clients := map[string]cached{}
	backends := map[string]jobs.Backend{}
	workers := r.BaseWorkers
	for _, b := range all {
		c, ok := r.clients[b.Name]
		if !ok || !same(c.backend, b) {
			c = cached{b, r.client(b)}
		}
		clients[b.Name] = c
		backends[b.Name] = jobs.Backend{LLM: c.client, Thinking: kinds(b.Thinking)}
		workers += b.Slots
	}
	r.clients = clients
	r.Queue.SetBackends(backends, workers)
	return nil
}

func (r *Registry) client(b Backend) *llm.Client {
	if b.Configured {
		e := r.Env[b.Name]
		return llm.New(llm.Config{
			URL: e.URL, Key: e.Key, Model: e.Model, Slots: e.Slots, FreeSlots: e.FreeSlots,
			Timeout: e.Timeout, Retries: e.Retries,
		})
	}
	return Client(b)
}

func same(a, b Backend) bool {
	return a.URL == b.URL && a.Key == b.Key && a.Model == b.Model && a.Slots == b.Slots &&
		a.TimeoutSeconds == b.TimeoutSeconds && a.Configured == b.Configured
}

func kinds(list []string) map[string]bool {
	set := map[string]bool{}
	for _, k := range list {
		set[k] = true
	}
	return set
}

func split(list string) []string {
	var out []string
	for _, k := range strings.Split(list, ",") {
		if k = strings.TrimSpace(k); k != "" {
			out = append(out, k)
		}
	}
	return out
}

func sortedNames(env map[string]config.LLM) []string {
	names := make([]string, 0, len(env))
	for name := range env {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

var pingSchema = json.RawMessage(`{
  "type": "object",
  "properties": {"headline": {"type": "string", "maxLength": 120}},
  "required": ["headline"],
  "additionalProperties": false
}`)

// Ping asks for one headline, to check that a server answers with JSON that
// matches a schema; it returns the headline.
func Ping(ctx context.Context, client jobs.Chatter) (string, llm.Response, error) {
	resp, err := client.Chat(ctx, llm.Request{
		Messages: []llm.Message{
			{Role: "system", Content: "You write headlines for The Memory Courier, a satirical trade paper about a memory chip shortage."},
			{Role: "user", Content: "Write one headline: HBM prices rose 12 % overnight."},
		},
		Schema:      pingSchema,
		Temperature: 0.7,
		MaxTokens:   100,
	})
	if err != nil {
		return "", resp, err
	}
	var reply struct {
		Headline string `json:"headline"`
	}
	if err := json.Unmarshal([]byte(resp.Content), &reply); err != nil || reply.Headline == "" {
		return "", resp, fmt.Errorf("the reply does not match the schema: %s", resp.Content)
	}
	return reply.Headline, resp, nil
}
