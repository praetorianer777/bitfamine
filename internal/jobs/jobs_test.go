package jobs

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/praetorianer777/bitfamine/internal/db/dbtest"
	"github.com/praetorianer777/bitfamine/internal/llm"
)

type fakeLLM struct {
	replies []string
	errs    []error
	calls   int
}

func (f *fakeLLM) Chat(_ context.Context, _ llm.Request) (llm.Response, error) {
	i := f.calls
	f.calls++
	if i < len(f.errs) && f.errs[i] != nil {
		return llm.Response{}, f.errs[i]
	}
	reply := "ok"
	if i < len(f.replies) {
		reply = f.replies[i]
	}
	return llm.Response{Content: reply, Model: "qwen", PromptTokens: 10, CachedTokens: 4, CompletionTokens: 2,
		Duration: 30 * time.Millisecond, PromptTime: 20 * time.Millisecond, GenerationTime: 100 * time.Millisecond}, nil
}

type harness struct {
	t     *testing.T
	conn  *sql.DB
	queue *Queue
	clock time.Time
	ran   []string
}

func newHarness(t *testing.T, model Chatter) *harness {
	h := &harness{t: t, conn: dbtest.Open(t), clock: time.Unix(1_800_000_000, 0)}
	h.queue = &Queue{
		DB: h.conn, LLM: model, Model: "configured", MaxAttempts: 2,
		Now: func() time.Time { return h.clock },
		Handlers: map[string]Handler{
			"note": {
				Run: func(ctx context.Context, env *Env, job Job) error {
					call, err := env.Chat(ctx, llm.Request{Messages: []llm.Message{{Role: "user", Content: string(job.Payload)}}})
					if err != nil {
						return err
					}
					if call.Response.Content == "bad" {
						env.Reject(ctx, call, "not allowed")
						return errors.New("rejected")
					}
					h.ran = append(h.ran, "run:"+string(job.Payload))
					return nil
				},
				Fallback: func(_ context.Context, _ *sql.DB, job Job) error {
					h.ran = append(h.ran, "fallback:"+string(job.Payload))
					return nil
				},
			},
		},
	}
	return h
}

func (h *harness) enqueue(payload string, priority Priority, round, deadline int64) int64 {
	h.t.Helper()
	id, err := Enqueue(h.t.Context(), h.conn, Job{Kind: "note", RoundID: round, Priority: priority,
		Payload: []byte(payload), DeadlineTick: deadline}, h.clock)
	if err != nil {
		h.t.Fatal(err)
	}
	return id
}

func (h *harness) status(id int64) (status string, attempts int, lastError string) {
	h.t.Helper()
	if err := h.conn.QueryRow("SELECT status, attempts, last_error FROM llm_job WHERE id = ?", id).
		Scan(&status, &attempts, &lastError); err != nil {
		h.t.Fatal(err)
	}
	return
}

func (h *harness) drain() {
	h.t.Helper()
	if err := h.queue.Drain(h.t.Context()); err != nil {
		h.t.Fatal(err)
	}
}

func TestJobsRunByPriority(t *testing.T) {
	h := newHarness(t, &fakeLLM{})
	h.enqueue(`"low"`, Low, 0, 0)
	h.enqueue(`"high"`, High, 0, 0)
	h.enqueue(`"medium"`, Medium, 0, 0)
	h.enqueue(`"high2"`, High, 0, 0)
	h.drain()
	want := []string{`run:"high"`, `run:"high2"`, `run:"medium"`, `run:"low"`}
	if len(h.ran) != len(want) {
		t.Fatalf("ran %v", h.ran)
	}
	for i := range want {
		if h.ran[i] != want[i] {
			t.Fatalf("ran %v, want %v", h.ran, want)
		}
	}
}

func TestJobsFallBackWithoutLLM(t *testing.T) {
	h := newHarness(t, nil)
	id := h.enqueue(`"x"`, Medium, 0, 0)
	h.drain()
	if status, _, reason := h.status(id); status != "fallback" || reason != "llm off" || h.ran[0] != `fallback:"x"` {
		t.Errorf("status %s (%s), ran %v", status, reason, h.ran)
	}
}

func TestJobsRetryThenFallBack(t *testing.T) {
	model := &fakeLLM{errs: []error{errors.New("down"), errors.New("down")}}
	h := newHarness(t, model)
	id := h.enqueue(`"x"`, Medium, 0, 0)
	h.drain()
	if status, attempts, _ := h.status(id); status != "pending" || attempts != 1 {
		t.Fatalf("after one failure: %s, %d attempts", status, attempts)
	}
	h.clock = h.clock.Add(time.Minute)
	h.drain()
	status, attempts, reason := h.status(id)
	if status != "fallback" || attempts != 2 || reason != "down" || model.calls != 2 {
		t.Errorf("status %s, %d attempts, reason %q, %d calls", status, attempts, reason, model.calls)
	}
	var logged int
	h.conn.QueryRow("SELECT count(*) FROM llm_call WHERE job_id = ? AND error = 'down'", id).Scan(&logged)
	if logged != 2 {
		t.Errorf("%d failed calls logged, want 2", logged)
	}
}

func TestJobsWaitForBackoff(t *testing.T) {
	h := newHarness(t, &fakeLLM{errs: []error{errors.New("down")}})
	id := h.enqueue(`"x"`, Medium, 0, 0)
	h.drain()
	h.clock = h.clock.Add(time.Second)
	h.drain()
	if status, _, _ := h.status(id); status != "pending" {
		t.Errorf("ran again before its pause ended: %s", status)
	}
	h.clock = h.clock.Add(10 * time.Second)
	h.drain()
	if status, _, _ := h.status(id); status != "done" {
		t.Errorf("status %s after the pause", status)
	}
}

func TestJobsPastDeadlineFallBack(t *testing.T) {
	h := newHarness(t, &fakeLLM{})
	ctx := t.Context()
	res, err := h.conn.ExecContext(ctx, `INSERT INTO round (name, seed, tick_minutes, total_ticks, status, current_tick, created_at)
		VALUES ('r', 's', 15, 100, 'running', 5, 0)`)
	if err != nil {
		t.Fatal(err)
	}
	round, _ := res.LastInsertId()
	late := h.enqueue(`"late"`, Medium, round, 5)
	onTime := h.enqueue(`"on time"`, Medium, round, 6)
	h.drain()
	if status, _, reason := h.status(late); status != "fallback" || reason != "past deadline" {
		t.Errorf("late job: %s (%s)", status, reason)
	}
	if status, _, _ := h.status(onTime); status != "done" {
		t.Errorf("on-time job: %s", status)
	}
}

func TestJobsLogCalls(t *testing.T) {
	h := newHarness(t, &fakeLLM{replies: []string{"bad", "fine"}})
	id := h.enqueue(`"x"`, Medium, 0, 0)
	h.drain()
	h.clock = h.clock.Add(time.Minute)
	h.drain()
	if status, attempts, _ := h.status(id); status != "done" || attempts != 2 {
		t.Fatalf("status %s after %d attempts", status, attempts)
	}
	rows, err := h.conn.Query("SELECT prompt_hash, model, output, rejected, prompt_tokens, duration_ms FROM llm_call WHERE job_id = ? ORDER BY id", id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var hashes, outputs, rejections []string
	for rows.Next() {
		var hash, model, output, rejected string
		var tokens, ms int
		if err := rows.Scan(&hash, &model, &output, &rejected, &tokens, &ms); err != nil {
			t.Fatal(err)
		}
		if model != "qwen" || tokens != 10 || ms != 30 {
			t.Errorf("logged %s, %d tokens, %d ms", model, tokens, ms)
		}
		hashes, outputs, rejections = append(hashes, hash), append(outputs, output), append(rejections, rejected)
	}
	if len(hashes) != 2 || hashes[0] != hashes[1] || len(hashes[0]) != 64 {
		t.Errorf("hashes %v: the same prompt must hash the same", hashes)
	}
	if outputs[0] != "bad" || rejections[0] != "not allowed" || outputs[1] != "fine" || rejections[1] != "" {
		t.Errorf("outputs %v, rejections %v", outputs, rejections)
	}
}

func TestJobsRecoverAfterCrash(t *testing.T) {
	h := newHarness(t, &fakeLLM{})
	id := h.enqueue(`"x"`, Medium, 0, 0)
	h.conn.Exec("UPDATE llm_job SET status = 'running' WHERE id = ?", id)
	h.drain()
	if status, _, _ := h.status(id); status != "running" {
		t.Fatalf("a running job must not be claimed twice: %s", status)
	}
	if err := h.queue.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.drain()
	if status, _, _ := h.status(id); status != "done" {
		t.Errorf("status %s after recovery", status)
	}
}

func TestJobsUnknownKindFails(t *testing.T) {
	h := newHarness(t, &fakeLLM{})
	id, err := Enqueue(t.Context(), h.conn, Job{Kind: "mystery", Priority: Low}, h.clock)
	if err != nil {
		t.Fatal(err)
	}
	h.drain()
	if status, _, reason := h.status(id); status != "failed" || reason != "unknown job kind" {
		t.Errorf("status %s (%s)", status, reason)
	}
}

func TestPromptHashChangesWithPrompt(t *testing.T) {
	a := PromptHash(llm.Request{Messages: []llm.Message{{Role: "user", Content: "a"}}})
	b := PromptHash(llm.Request{Messages: []llm.Message{{Role: "user", Content: "b"}}})
	c := PromptHash(llm.Request{Messages: []llm.Message{{Role: "user", Content: "a"}}, Thinking: true})
	if a == b || a == c {
		t.Error("different requests share a hash")
	}
}

func TestLogQueries(t *testing.T) {
	h := newHarness(t, &fakeLLM{replies: []string{"bad", "fine"}, errs: []error{nil, nil}})
	id := h.enqueue(`"x"`, Medium, 0, 0)
	h.drain()
	h.clock = h.clock.Add(time.Minute)
	h.drain()
	h.queue.LLM = nil
	h.enqueue(`"y"`, Low, 0, 0)
	h.drain()

	ctx := t.Context()
	s, err := LoadStats(ctx, h.conn, 0)
	if err != nil {
		t.Fatal(err)
	}
	if s.Calls != 2 || s.Rejected != 1 || s.Failed != 0 || s.AvgMillis != 30 || s.PromptTokens != 20 ||
		s.Jobs["note"]["done"] != 1 || s.Jobs["note"]["fallback"] != 1 {
		t.Errorf("stats %+v", s)
	}
	calls, err := ListCalls(ctx, h.conn, CallFilter{})
	if err != nil || len(calls) != 2 || calls[0].Output != "fine" || calls[0].JobID != id || calls[0].JobStatus != "done" {
		t.Fatalf("calls %+v, %v", calls, err)
	}
	problems, _ := ListCalls(ctx, h.conn, CallFilter{Problems: true})
	if len(problems) != 1 || problems[0].Rejected != "not allowed" {
		t.Errorf("problems %+v", problems)
	}
	older, _ := ListCalls(ctx, h.conn, CallFilter{Before: calls[0].ID})
	if len(older) != 1 || older[0].ID != calls[1].ID {
		t.Errorf("paging %+v", older)
	}
	detail, err := LoadCall(ctx, h.conn, calls[0].ID)
	if err != nil || detail == nil || len(detail.PromptHash) != 64 || !strings.Contains(string(detail.Messages), `\"x\"`) {
		t.Errorf("detail %+v, %v", detail, err)
	}
	if missing, err := LoadCall(ctx, h.conn, 9999); missing != nil || err != nil {
		t.Errorf("missing call: %+v, %v", missing, err)
	}
}

func TestDrainRunsCompaniesInParallelButEachAlone(t *testing.T) {
	conn := dbtest.Open(t)
	var mu sync.Mutex
	running := map[int64]int{}
	var most, done int
	q := &Queue{DB: conn, LLM: &fakeLLM{}, Workers: 4, Handlers: map[string]Handler{
		"turn": {Run: func(ctx context.Context, env *Env, job Job) error {
			mu.Lock()
			running[job.SubjectID]++
			if running[job.SubjectID] > 1 {
				t.Errorf("two jobs of company %d at once", job.SubjectID)
			}
			now := 0
			for _, n := range running {
				now += n
			}
			most = max(most, now)
			mu.Unlock()
			time.Sleep(30 * time.Millisecond)
			mu.Lock()
			running[job.SubjectID]--
			done++
			mu.Unlock()
			return nil
		}},
	}}
	for company := int64(1); company <= 4; company++ {
		for range 3 {
			if _, err := Enqueue(t.Context(), conn, Job{Kind: "turn", SubjectID: company}, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := q.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if done != 12 || most < 2 {
		t.Errorf("done %d, at most %d at once", done, most)
	}
}

func TestAwaitDeadlinesRunsOnlyWhatTheNextTickNeeds(t *testing.T) {
	h := newHarness(t, &fakeLLM{})
	if _, err := h.conn.Exec(`INSERT INTO round (id, name, seed, tick_minutes, total_ticks, status, current_tick, created_at)
		VALUES (7, 'r', 's', 15, 100, 'running', 10, 0)`); err != nil {
		t.Fatal(err)
	}
	h.enqueue("later", Medium, 7, 15)
	h.enqueue("now", Low, 7, 11)
	if err := h.queue.AwaitDeadlines(t.Context(), 7); err != nil {
		t.Fatal(err)
	}
	if len(h.ran) != 1 || h.ran[0] != "run:now" {
		t.Fatalf("ran %v", h.ran)
	}
}

func TestStatsReportServerSpeed(t *testing.T) {
	h := newHarness(t, &fakeLLM{})
	h.enqueue("a", Medium, 0, 0)
	h.enqueue("b", Medium, 0, 0)
	if err := h.queue.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	s, err := LoadStats(t.Context(), h.conn, 0)
	if err != nil {
		t.Fatal(err)
	}
	if s.CachedTokens != 8 || s.PromptPerSecond != 300 || s.OutputPerSecond != 20 {
		t.Errorf("stats %+v", s)
	}
}

type recordingLLM struct{ last llm.Request }

func (r *recordingLLM) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	r.last = req
	return llm.Response{Content: "ok"}, nil
}

func TestThinkingIsOnlyForListedKinds(t *testing.T) {
	for kind, want := range map[string]bool{"note": true, "other": false} {
		rec := &recordingLLM{}
		h := newHarness(t, rec)
		h.queue.Thinking = map[string]bool{"note": true}
		h.queue.Handlers["other"] = h.queue.Handlers["note"]
		if _, err := Enqueue(t.Context(), h.conn, Job{Kind: kind, Payload: []byte("x")}, h.clock); err != nil {
			t.Fatal(err)
		}
		if err := h.queue.Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		if rec.last.Thinking != want || (want && rec.last.MaxTokens < ThinkingTokens) {
			t.Errorf("%s: thinking %v, max tokens %d", kind, rec.last.Thinking, rec.last.MaxTokens)
		}
	}
}

func TestRequestsGoToTheirBackend(t *testing.T) {
	main, other := &recordingLLM{}, &recordingLLM{}
	h := newHarness(t, main)
	h.queue.Backends = map[string]Backend{"other": {LLM: other, Thinking: map[string]bool{"note": true}}}
	id, err := Enqueue(t.Context(), h.conn, Job{Kind: "note"}, h.clock)
	if err != nil {
		t.Fatal(err)
	}
	env := &Env{queue: h.queue, job: Job{ID: id, Kind: "note"}}
	if _, err := env.Chat(t.Context(), llm.Request{Backend: "other", MaxTokens: 7}); err != nil {
		t.Fatal(err)
	}
	if !other.last.Thinking || other.last.MaxTokens != 7+ThinkingTokens || main.last.MaxTokens != 0 {
		t.Errorf("main got %+v, other %+v", main.last, other.last)
	}
	if _, err := env.Chat(t.Context(), llm.Request{Backend: "missing"}); err == nil {
		t.Error("an unknown backend was accepted")
	}
}

func TestJobsFollowTheirRoute(t *testing.T) {
	main, other := &recordingLLM{}, &recordingLLM{}
	h := newHarness(t, main)
	h.queue.Backends = map[string]Backend{"other": {LLM: other}}
	route := "other"
	h.queue.Route = func(context.Context, Job) (string, error) { return route, nil }
	for _, want := range []*recordingLLM{other, main} {
		main.last, other.last = llm.Request{}, llm.Request{}
		if _, err := Enqueue(t.Context(), h.conn, Job{Kind: "note", Payload: []byte("x")}, h.clock); err != nil {
			t.Fatal(err)
		}
		if err := h.queue.Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(want.last.Messages) == 0 {
			t.Errorf("route %q did not reach its server", route)
		}
		route = "gone"
	}
}

func TestWorkFollowsTheWorkerCount(t *testing.T) {
	conn := dbtest.Open(t)
	var mu sync.Mutex
	var running, most int
	release := make(chan struct{})
	q := &Queue{DB: conn, LLM: &fakeLLM{}, Workers: 1, Handlers: map[string]Handler{
		"turn": {Run: func(ctx context.Context, env *Env, job Job) error {
			mu.Lock()
			running++
			most = max(most, running)
			mu.Unlock()
			<-release
			mu.Lock()
			running--
			mu.Unlock()
			return nil
		}},
	}}
	for company := int64(1); company <= 4; company++ {
		if _, err := Enqueue(t.Context(), conn, Job{Kind: "turn", SubjectID: company}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	q.SetBackends(map[string]Backend{"other": {LLM: &fakeLLM{}}}, 3)
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		q.Work(ctx, 5*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))
		close(stopped)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		n := running
		mu.Unlock()
		if n == 3 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(release)
	cancel()
	<-stopped
	if most != 3 {
		t.Errorf("%d jobs ran at once, want the 3 workers set with the backends", most)
	}
	if _, ok := q.backend("other"); !ok {
		t.Error("the backend set at runtime is unknown")
	}
}
