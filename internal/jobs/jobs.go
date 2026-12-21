// Package jobs runs LLM work as persistent jobs between ticks.
//
// Every job has a kind, a priority and, optionally, a deadline tick. A worker
// takes the most urgent due job and runs its kind's handler. A handler that
// fails is retried with growing pauses; once the round reaches the deadline,
// the retries run out or the LLM is off, the kind's fallback runs instead, so
// the game never waits for the model.
//
// Every model call a handler makes goes through Env.Chat, which stores the
// prompt, its hash, the parameters and the output in llm_call for replay and
// debugging.
package jobs

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/praetorianer777/bitfamine/internal/db"
	"github.com/praetorianer777/bitfamine/internal/llm"
)

type Priority int

const (
	Low    Priority = 10
	Medium Priority = 20
	High   Priority = 30
)

type Job struct {
	ID        int64
	RoundID   int64
	Kind      string
	SubjectID int64
	Priority  Priority
	Payload   json.RawMessage
	// DeadlineTick is the round tick by which the job must be done; 0 means none.
	DeadlineTick int64
	Attempts     int
}

// Handler does the work of one job kind. Run uses the LLM through env;
// Fallback does the job without it. Both get the same database connection and
// must write their results themselves.
type Handler struct {
	Run      func(ctx context.Context, env *Env, job Job) error
	Fallback func(ctx context.Context, conn *sql.DB, job Job) error
}

// Chatter is what the queue needs from an LLM client.
type Chatter interface {
	Chat(ctx context.Context, req llm.Request) (llm.Response, error)
}

type Queue struct {
	DB *sql.DB
	// LLM is nil when the model is off; every job then runs its fallback.
	LLM Chatter
	// Backends are further servers that a request names in llm.Request.Backend.
	Backends map[string]Backend
	// Route names the backend for a job's requests that name none, such as
	// the one an admin chose for the company the job plays; nil or "" means
	// the main server.
	Route    func(ctx context.Context, job Job) (string, error)
	Model    string
	Handlers map[string]Handler
	// MaxAttempts counts runs of the handler before the fallback takes over.
	MaxAttempts int
	// Workers is how many jobs run at once, at least one. It should match
	// the LLM server's parallel slots.
	Workers int
	// Thinking lists the job kinds whose requests let the model reason
	// before it answers; they get ThinkingTokens more room for it.
	Thinking map[string]bool
	Now      func() time.Time

	mu sync.RWMutex
	// liveWorkers, set with the backends, replaces Workers when above zero.
	liveWorkers int
}

// SetBackends replaces the backends while jobs run, and with them the number
// of workers; running workers above the new count stop after their job.
func (q *Queue) SetBackends(backends map[string]Backend, workers int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.Backends = backends
	q.liveWorkers = workers
}

func (q *Queue) backend(name string) (Backend, bool) {
	q.mu.RLock()
	defer q.mu.RUnlock()
	b, ok := q.Backends[name]
	return b, ok
}

// Enqueue adds a job that is due at once.
func Enqueue(ctx context.Context, q db.Querier, job Job, now time.Time) (int64, error) {
	payload := job.Payload
	if payload == nil {
		payload = json.RawMessage("{}")
	}
	var round, subject, deadline any
	if job.RoundID != 0 {
		round = job.RoundID
	}
	if job.SubjectID != 0 {
		subject = job.SubjectID
	}
	if job.DeadlineTick != 0 {
		deadline = job.DeadlineTick
	}
	res, err := q.ExecContext(ctx, `INSERT INTO llm_job
		(round_id, kind, subject_id, priority, payload_json, deadline_tick, not_before, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		round, job.Kind, subject, int(job.Priority), string(payload), deadline, now.Unix(), now.Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (q *Queue) now() time.Time {
	if q.Now != nil {
		return q.Now()
	}
	return time.Now()
}

func (q *Queue) maxAttempts() int {
	return max(q.MaxAttempts, 1)
}

// Recover puts jobs that were running when the process stopped back in line.
func (q *Queue) Recover(ctx context.Context) error {
	_, err := q.DB.ExecContext(ctx, "UPDATE llm_job SET status = 'pending' WHERE status = 'running'")
	return err
}

// RunOne runs the most urgent due job, if there is one, and reports whether
// it found one. A job's own failure is not an error here: it is recorded on
// the job.
func (q *Queue) RunOne(ctx context.Context) (bool, error) {
	return q.run(ctx, "")
}

// run runs the most urgent due job that also meets the SQL condition only on
// llm_job j, if one is given.
func (q *Queue) run(ctx context.Context, only string, args ...any) (bool, error) {
	job, pastDeadline, found, err := q.claim(ctx, only, args...)
	if err != nil || !found {
		return found, err
	}
	handler, known := q.Handlers[job.Kind]
	if !known {
		return true, q.finish(ctx, job.ID, "failed", "unknown job kind")
	}
	if q.LLM != nil && !pastDeadline && handler.Run != nil {
		runErr := handler.Run(ctx, &Env{queue: q, job: job}, job)
		if runErr == nil {
			return true, q.finish(ctx, job.ID, "done", "")
		}
		if ctx.Err() != nil {
			return true, q.retry(context.WithoutCancel(ctx), job, runErr, 0)
		}
		if job.Attempts < q.maxAttempts() {
			return true, q.retry(ctx, job, runErr, backoff(job.Attempts))
		}
		return true, q.fallBack(ctx, handler, job, runErr.Error())
	}
	reason := "llm off"
	if pastDeadline {
		reason = "past deadline"
	}
	return true, q.fallBack(ctx, handler, job, reason)
}

// AwaitDeadlines returns once no job of the round would be past its deadline
// at the next tick, running due jobs itself meanwhile. Jobs with more time
// left stay to the background workers, as when ticks follow the clock.
func (q *Queue) AwaitDeadlines(ctx context.Context, roundID int64) error {
	for {
		var urgent int
		err := q.DB.QueryRowContext(ctx, `SELECT count(*) FROM llm_job j JOIN round r ON r.id = j.round_id
			WHERE j.round_id = ? AND j.status IN ('pending', 'running') AND j.deadline_tick <= r.current_tick + 1`,
			roundID).Scan(&urgent)
		if err != nil || urgent == 0 {
			return err
		}
		found, err := q.run(ctx, `j.round_id = ? AND j.deadline_tick <=
			(SELECT current_tick FROM round WHERE id = j.round_id) + 1`, roundID)
		if err != nil {
			return err
		}
		if !found {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(20 * time.Millisecond):
			}
		}
	}
}

func (q *Queue) workers() int {
	q.mu.RLock()
	defer q.mu.RUnlock()
	if q.liveWorkers > 0 {
		return q.liveWorkers
	}
	return max(q.Workers, 1)
}

// Drain runs jobs on all workers until none is due.
func (q *Queue) Drain(ctx context.Context) error {
	errs := make(chan error, q.workers())
	for range q.workers() {
		go func() {
			for {
				found, err := q.RunOne(ctx)
				if err != nil || !found {
					errs <- err
					return
				}
			}
		}()
	}
	var first error
	for range q.workers() {
		if err := <-errs; err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Work runs due jobs on all workers until ctx ends, each checking every
// interval when idle.
func (q *Queue) Work(ctx context.Context, interval time.Duration, log *slog.Logger) {
	if err := q.Recover(ctx); err != nil {
		log.Error("recovering llm jobs", "err", err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	running := map[int]bool{}
	for ctx.Err() == nil {
		mu.Lock()
		for i := range q.workers() {
			if running[i] {
				continue
			}
			running[i] = true
			wg.Add(1)
			go func() {
				defer wg.Done()
				q.work(ctx, i, interval, log)
				mu.Lock()
				delete(running, i)
				mu.Unlock()
			}()
		}
		mu.Unlock()
		select {
		case <-ctx.Done():
		case <-time.After(interval):
		}
	}
	wg.Wait()
}

// work runs jobs as worker i while there are more than i workers.
func (q *Queue) work(ctx context.Context, i int, interval time.Duration, log *slog.Logger) {
	for ctx.Err() == nil && i < q.workers() {
		found, err := q.RunOne(ctx)
		if err != nil {
			log.Error("llm job", "err", err)
		}
		if found && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
		case <-time.After(interval):
		}
	}
}

func backoff(attempts int) time.Duration {
	return min(5*time.Second<<max(attempts-1, 0), 5*time.Minute)
}

func (q *Queue) claim(ctx context.Context, only string, args ...any) (job Job, pastDeadline, found bool, err error) {
	if only == "" {
		only = "1 = 1"
	}
	err = db.Tx(ctx, q.DB, func(tx *sql.Tx) error {
		var round, subject, deadline sql.NullInt64
		var payload string
		err := tx.QueryRowContext(ctx, `SELECT id, round_id, kind, subject_id, priority, payload_json, deadline_tick, attempts
			FROM llm_job j WHERE status = 'pending' AND not_before <= ?
				AND NOT EXISTS (SELECT 1 FROM llm_job r WHERE r.status = 'running'
					AND r.round_id IS j.round_id AND r.subject_id IS j.subject_id)
				AND `+only+`
			ORDER BY priority DESC, id LIMIT 1`, append([]any{q.now().Unix()}, args...)...).
			Scan(&job.ID, &round, &job.Kind, &subject, &job.Priority, &payload, &deadline, &job.Attempts)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		job.RoundID, job.SubjectID, job.DeadlineTick = round.Int64, subject.Int64, deadline.Int64
		job.Payload = json.RawMessage(payload)
		if deadline.Valid && round.Valid {
			var tick int64
			if err := tx.QueryRowContext(ctx, "SELECT current_tick FROM round WHERE id = ?", round.Int64).Scan(&tick); err != nil {
				return err
			}
			pastDeadline = tick >= deadline.Int64
		}
		job.Attempts++
		_, err = tx.ExecContext(ctx, "UPDATE llm_job SET status = 'running', attempts = ? WHERE id = ?", job.Attempts, job.ID)
		return err
	})
	return job, pastDeadline, found, err
}

func (q *Queue) finish(ctx context.Context, id int64, status, reason string) error {
	_, err := q.DB.ExecContext(ctx, `UPDATE llm_job SET status = ?, last_error = ?, finished_at = ? WHERE id = ?`,
		status, reason, q.now().Unix(), id)
	return err
}

func (q *Queue) retry(ctx context.Context, job Job, cause error, wait time.Duration) error {
	_, err := q.DB.ExecContext(ctx, `UPDATE llm_job SET status = 'pending', last_error = ?, not_before = ? WHERE id = ?`,
		cause.Error(), q.now().Add(wait).Unix(), job.ID)
	return err
}

func (q *Queue) fallBack(ctx context.Context, handler Handler, job Job, reason string) error {
	if handler.Fallback == nil {
		return q.finish(ctx, job.ID, "failed", reason)
	}
	if err := handler.Fallback(ctx, q.DB, job); err != nil {
		return q.finish(ctx, job.ID, "failed", fmt.Sprintf("%s; fallback: %v", reason, err))
	}
	return q.finish(ctx, job.ID, "fallback", reason)
}

// Backend is a further LLM server with its own job kinds that think.
type Backend struct {
	LLM      Chatter
	Thinking map[string]bool
}

// ThinkingTokens is the room a reasoning request gets on top of its answer.
const ThinkingTokens = 4000

// Env gives a running handler logged access to the model.
type Env struct {
	queue *Queue
	job   Job
}

func (e *Env) DB() *sql.DB { return e.queue.DB }

// Call is one logged model call.
type Call struct {
	ID       int64
	Response llm.Response
}

// Chat sends req to the model and stores the call, also when it fails.
func (e *Env) Chat(ctx context.Context, req llm.Request) (Call, error) {
	client, thinking := e.queue.LLM, e.queue.Thinking
	if req.Backend == "" && e.queue.Route != nil {
		backend, err := e.queue.Route(ctx, e.job)
		if err != nil {
			return Call{}, err
		}
		// A backend taken out of the configuration since the admin chose it
		// falls back to the main server instead of failing every turn.
		if _, ok := e.queue.backend(backend); ok {
			req.Backend = backend
		}
	}
	if req.Backend != "" {
		b, ok := e.queue.backend(req.Backend)
		if !ok || b.LLM == nil {
			return Call{}, fmt.Errorf("jobs: no LLM backend %q", req.Backend)
		}
		client, thinking = b.LLM, b.Thinking
	}
	if thinking[e.job.Kind] {
		req.Thinking = true
		req.MaxTokens += ThinkingTokens
	}
	resp, chatErr := client.Chat(ctx, req)
	messages, err := json.Marshal(req.Messages)
	if err != nil {
		return Call{}, err
	}
	params, err := json.Marshal(map[string]any{
		"temperature": req.Temperature, "max_tokens": req.MaxTokens, "thinking": req.Thinking, "backend": req.Backend,
	})
	if err != nil {
		return Call{}, err
	}
	var schema any
	if req.Schema != nil {
		schema = string(req.Schema)
	}
	model := resp.Model
	if model == "" {
		model = e.queue.Model
	}
	errText := ""
	if chatErr != nil {
		errText = chatErr.Error()
	}
	res, err := e.queue.DB.ExecContext(context.WithoutCancel(ctx), `INSERT INTO llm_call
		(job_id, prompt_hash, model, params_json, messages_json, schema_json, output, error,
		 prompt_tokens, cached_tokens, completion_tokens, duration_ms, prompt_ms, generation_ms, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.job.ID, PromptHash(req), model, string(params), string(messages), schema, resp.Content, errText,
		resp.PromptTokens, resp.CachedTokens, resp.CompletionTokens, resp.Duration.Milliseconds(),
		resp.PromptTime.Milliseconds(), resp.GenerationTime.Milliseconds(), e.queue.now().Unix())
	if err != nil {
		return Call{}, errors.Join(chatErr, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Call{}, err
	}
	return Call{ID: id, Response: resp}, chatErr
}

// Reject records why a handler did not use a call's output.
func (e *Env) Reject(ctx context.Context, call Call, reason string) error {
	_, err := e.queue.DB.ExecContext(ctx, "UPDATE llm_call SET rejected = ? WHERE id = ?", reason, call.ID)
	return err
}

// PromptHash identifies a request by its messages, schema and parameters, so
// identical prompts can be found and their stored outputs reused.
func PromptHash(req llm.Request) string {
	data, _ := json.Marshal(struct {
		Messages    []llm.Message   `json:"m"`
		Schema      json.RawMessage `json:"s"`
		Thinking    bool            `json:"t"`
		Temperature float64         `json:"temp"`
		MaxTokens   int             `json:"max"`
	}{req.Messages, req.Schema, req.Thinking, req.Temperature, req.MaxTokens})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
