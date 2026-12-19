package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeServer struct {
	t         *testing.T
	idle      atomic.Int32
	noSlots   bool
	statuses  []int
	finish    string
	calls     atomic.Int32
	inFlight  atomic.Int32
	maxFlight atomic.Int32
	release   chan struct{}
	mu        sync.Mutex
	last      map[string]any
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer secret" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch r.URL.Path {
	case "/slots":
		if f.noSlots {
			w.WriteHeader(http.StatusNotImplemented)
			return
		}
		slots := []map[string]bool{}
		for i := range 4 {
			slots = append(slots, map[string]bool{"is_processing": i >= int(f.idle.Load())})
		}
		json.NewEncoder(w).Encode(slots)
	case "/v1/chat/completions":
		n := f.calls.Add(1)
		flight := f.inFlight.Add(1)
		defer f.inFlight.Add(-1)
		for {
			m := f.maxFlight.Load()
			if flight <= m || f.maxFlight.CompareAndSwap(m, flight) {
				break
			}
		}
		if f.release != nil {
			<-f.release
		}
		f.mu.Lock()
		json.NewDecoder(r.Body).Decode(&f.last)
		f.mu.Unlock()
		if int(n) <= len(f.statuses) {
			w.WriteHeader(f.statuses[n-1])
			w.Write([]byte(`{"error":"busy"}`))
			return
		}
		finish := f.finish
		if finish == "" {
			finish = "stop"
		}
		json.NewEncoder(w).Encode(map[string]any{
			"model":   "qwen",
			"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": ` {"ok":true} `}, "finish_reason": finish}},
			"usage":   map[string]int{"prompt_tokens": 12, "completion_tokens": 3},
			"timings": map[string]any{"cache_n": 8, "prompt_n": 4, "prompt_ms": 20.5, "predicted_ms": 150.0},
		})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func setup(t *testing.T, f *fakeServer, cfg Config) (*Client, *[]time.Duration) {
	t.Helper()
	f.t = t
	if f.idle.Load() == 0 && !f.noSlots {
		f.idle.Store(4)
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	cfg.URL = srv.URL + "/"
	cfg.Key = "secret"
	c := New(cfg)
	var mu sync.Mutex
	waits := []time.Duration{}
	c.wait = func(ctx context.Context, d time.Duration) error {
		mu.Lock()
		waits = append(waits, d)
		mu.Unlock()
		return ctx.Err()
	}
	return c, &waits
}

var ask = Request{
	Messages:  []Message{{Role: "user", Content: "hi"}},
	Schema:    json.RawMessage(`{"type":"object"}`),
	MaxTokens: 50,
}

func TestChatSendsSchemaAndThinking(t *testing.T) {
	f := &fakeServer{}
	c, _ := setup(t, f, Config{Model: "qwen"})
	resp, err := c.Chat(t.Context(), ask)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != `{"ok":true}` || resp.PromptTokens != 12 || resp.CachedTokens != 8 || resp.PromptTime != 20500*time.Microsecond || resp.GenerationTime != 150*time.Millisecond || resp.CompletionTokens != 3 || resp.Model != "qwen" {
		t.Errorf("response %+v", resp)
	}
	format := f.last["response_format"].(map[string]any)
	if format["type"] != "json_schema" || format["json_schema"].(map[string]any)["schema"].(map[string]any)["type"] != "object" {
		t.Errorf("response_format %v", format)
	}
	if f.last["chat_template_kwargs"].(map[string]any)["enable_thinking"] != false {
		t.Errorf("thinking should be off: %v", f.last["chat_template_kwargs"])
	}
	if f.last["max_tokens"] != 50.0 || f.last["model"] != "qwen" || f.last["cache_prompt"] != true {
		t.Errorf("request %v", f.last)
	}
}

func TestChatRetriesBusyServer(t *testing.T) {
	f := &fakeServer{statuses: []int{503, 429}}
	c, waits := setup(t, f, Config{Retries: 3})
	if _, err := c.Chat(t.Context(), ask); err != nil {
		t.Fatal(err)
	}
	if f.calls.Load() != 3 {
		t.Errorf("calls = %d, want 3", f.calls.Load())
	}
	if len(*waits) != 2 || (*waits)[0] != time.Second || (*waits)[1] != 2*time.Second {
		t.Errorf("waits = %v", *waits)
	}
}

func TestChatGivesUpAfterRetries(t *testing.T) {
	f := &fakeServer{statuses: []int{500, 500, 500}}
	c, _ := setup(t, f, Config{Retries: 1})
	_, err := c.Chat(t.Context(), ask)
	var status *StatusError
	if !errors.As(err, &status) || status.Status != 500 || f.calls.Load() != 2 {
		t.Errorf("err = %v after %d calls", err, f.calls.Load())
	}
}

func TestChatDoesNotRetryBadRequest(t *testing.T) {
	f := &fakeServer{statuses: []int{400}}
	c, _ := setup(t, f, Config{Retries: 3})
	_, err := c.Chat(t.Context(), ask)
	var status *StatusError
	if !errors.As(err, &status) || status.Status != 400 || f.calls.Load() != 1 {
		t.Errorf("err = %v after %d calls", err, f.calls.Load())
	}
}

func TestChatReportsTruncation(t *testing.T) {
	f := &fakeServer{finish: "length"}
	c, _ := setup(t, f, Config{Retries: 3})
	if _, err := c.Chat(t.Context(), ask); !errors.Is(err, ErrTruncated) || f.calls.Load() != 1 {
		t.Errorf("err = %v after %d calls", err, f.calls.Load())
	}
}

func TestChatWaitsForIdleSlots(t *testing.T) {
	f := &fakeServer{}
	f.idle.Store(1)
	c, waits := setup(t, f, Config{FreeSlots: 1})
	c.wait = func(ctx context.Context, d time.Duration) error {
		*waits = append(*waits, d)
		if len(*waits) == 3 {
			f.idle.Store(2)
		}
		return nil
	}
	if _, err := c.Chat(t.Context(), ask); err != nil {
		t.Fatal(err)
	}
	if len(*waits) != 3 {
		t.Errorf("waited %d times, want 3", len(*waits))
	}
}

func TestChatIgnoresMissingSlotsEndpoint(t *testing.T) {
	f := &fakeServer{noSlots: true}
	c, waits := setup(t, f, Config{FreeSlots: 2})
	if _, err := c.Chat(t.Context(), ask); err != nil || len(*waits) != 0 {
		t.Errorf("err = %v, waits = %v", err, *waits)
	}
}

func TestChatKeepsToItsSlots(t *testing.T) {
	f := &fakeServer{release: make(chan struct{})}
	c, _ := setup(t, f, Config{Slots: 2})
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if _, err := c.Chat(context.Background(), ask); err != nil {
				t.Error(err)
			}
		})
	}
	deadline := time.Now().Add(5 * time.Second)
	for f.inFlight.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	close(f.release)
	wg.Wait()
	if f.maxFlight.Load() != 2 {
		t.Errorf("at most %d requests ran at once, want 2", f.maxFlight.Load())
	}
}

func TestChatStopsWithContext(t *testing.T) {
	f := &fakeServer{}
	f.idle.Store(1)
	c, _ := setup(t, f, Config{FreeSlots: 1})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Chat(ctx, ask); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
}
