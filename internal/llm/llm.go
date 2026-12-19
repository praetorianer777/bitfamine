// Package llm talks to the OpenAI-compatible chat API of a llama.cpp server.
//
// The server is shared with other services, so the client keeps to a small
// number of parallel requests and waits while the server has too few idle
// slots left. It knows nothing about the game: callers pass messages and a
// JSON schema, and validate what comes back.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Config struct {
	// URL is the server's base URL, without /v1.
	URL string
	Key string
	// Model is sent as is; llama.cpp serves one model and ignores it.
	Model string
	// Slots is how many requests the game runs at once.
	Slots int
	// FreeSlots is how many idle server slots must remain for other services
	// before the game sends a request.
	FreeSlots int
	Timeout   time.Duration
	Retries   int
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Request struct {
	Messages []Message
	// Schema constrains the reply to JSON matching it; nil allows free text.
	Schema      json.RawMessage
	Thinking    bool
	Temperature float64
	MaxTokens   int
	// Backend names the server the request goes to; empty for the main one.
	// The client does not read it, the job queue routes by it.
	Backend string
}

type Response struct {
	Content      string
	Model        string
	PromptTokens int
	// CachedTokens are the prompt tokens the server reused from its cache.
	CachedTokens     int
	CompletionTokens int
	Duration         time.Duration
	// PromptTime and GenerationTime are the server's own timings for reading
	// the uncached prompt and writing the reply; zero when it does not
	// report them, as OpenRouter does not.
	PromptTime     time.Duration
	GenerationTime time.Duration
}

var (
	// ErrTruncated means the reply hit MaxTokens; its JSON is incomplete.
	ErrTruncated = errors.New("llm: reply cut off at max tokens")
	ErrEmpty     = errors.New("llm: empty reply")
)

// StatusError is a refusal by the server. Status 429 and 5xx are retried.
type StatusError struct {
	Status int
	Body   string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("llm: server answered %d: %s", e.Status, e.Body)
}

func (e *StatusError) retryable() bool {
	return e.Status == http.StatusTooManyRequests || e.Status >= 500
}

type Client struct {
	cfg   Config
	http  *http.Client
	slots chan struct{}
	// wait sleeps between retries and busy checks; tests replace it.
	wait func(context.Context, time.Duration) error
}

func New(cfg Config) *Client {
	cfg.URL = strings.TrimRight(cfg.URL, "/")
	cfg.Slots = max(cfg.Slots, 1)
	cfg.FreeSlots = max(cfg.FreeSlots, 0)
	cfg.Retries = max(cfg.Retries, 0)
	if cfg.Timeout <= 0 {
		cfg.Timeout = 2 * time.Minute
	}
	return &Client{
		cfg:   cfg,
		http:  &http.Client{Timeout: cfg.Timeout},
		slots: make(chan struct{}, cfg.Slots),
		wait:  sleep,
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func backoff(attempt int) time.Duration {
	return min(time.Second<<attempt, 30*time.Second)
}

// Chat sends one chat completion, waiting for a free slot of its own and
// for enough idle slots on the server, and retrying failures that may pass.
func (c *Client) Chat(ctx context.Context, req Request) (Response, error) {
	select {
	case c.slots <- struct{}{}:
	case <-ctx.Done():
		return Response{}, ctx.Err()
	}
	defer func() { <-c.slots }()

	var err error
	for attempt := 0; ; attempt++ {
		if err = c.waitForRoom(ctx); err != nil {
			return Response{}, err
		}
		var resp Response
		resp, err = c.complete(ctx, req)
		if err == nil {
			return resp, nil
		}
		var status *StatusError
		if errors.As(err, &status) && !status.retryable() || errors.Is(err, ErrTruncated) || ctx.Err() != nil {
			return Response{}, err
		}
		if attempt >= c.cfg.Retries {
			return Response{}, err
		}
		if werr := c.wait(ctx, backoff(attempt)); werr != nil {
			return Response{}, werr
		}
	}
}

// waitForRoom blocks while the server has no more than FreeSlots idle slots.
// A server without the /slots endpoint counts as having room.
func (c *Client) waitForRoom(ctx context.Context) error {
	if c.cfg.FreeSlots == 0 {
		return nil
	}
	for attempt := 0; ; attempt++ {
		idle, ok := c.idleSlots(ctx)
		if !ok || idle > c.cfg.FreeSlots {
			return nil
		}
		if err := c.wait(ctx, backoff(min(attempt, 3))); err != nil {
			return err
		}
	}
}

func (c *Client) idleSlots(ctx context.Context) (int, bool) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.URL+"/slots", nil)
	if err != nil {
		return 0, false
	}
	c.authorize(httpReq)
	res, err := c.http.Do(httpReq)
	if err != nil {
		return 0, false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 0, false
	}
	var slots []struct {
		Processing bool `json:"is_processing"`
	}
	if err := json.NewDecoder(res.Body).Decode(&slots); err != nil {
		return 0, false
	}
	idle := 0
	for _, s := range slots {
		if !s.Processing {
			idle++
		}
	}
	return idle, true
}

func (c *Client) authorize(r *http.Request) {
	if c.cfg.Key != "" {
		r.Header.Set("Authorization", "Bearer "+c.cfg.Key)
	}
}

type completionRequest struct {
	Model          string          `json:"model,omitempty"`
	Messages       []Message       `json:"messages"`
	Temperature    float64         `json:"temperature"`
	MaxTokens      int             `json:"max_tokens,omitempty"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
	TemplateArgs   map[string]bool `json:"chat_template_kwargs"`
	// Reasoning is OpenRouter's switch for thinking models, which otherwise
	// spend the whole token budget on thoughts; llama.cpp ignores it.
	Reasoning   reasoning `json:"reasoning"`
	CachePrompt bool      `json:"cache_prompt"`
}

type reasoning struct {
	Enabled bool `json:"enabled"`
}

type responseFormat struct {
	Type       string     `json:"type"`
	JSONSchema jsonSchema `json:"json_schema"`
}

type jsonSchema struct {
	Name   string          `json:"name"`
	Schema json.RawMessage `json:"schema"`
}

type completionResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message      Message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		PromptTokensDetails struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
	// Timings is llama.cpp's own report; cache_n counts reused prompt tokens.
	Timings struct {
		CacheN      int     `json:"cache_n"`
		PromptMS    float64 `json:"prompt_ms"`
		PredictedMS float64 `json:"predicted_ms"`
	} `json:"timings"`
}

func (c *Client) complete(ctx context.Context, req Request) (Response, error) {
	body := completionRequest{
		Model:        c.cfg.Model,
		Messages:     req.Messages,
		Temperature:  req.Temperature,
		MaxTokens:    req.MaxTokens,
		TemplateArgs: map[string]bool{"enable_thinking": req.Thinking},
		Reasoning:    reasoning{Enabled: req.Thinking},
		CachePrompt:  true,
	}
	if req.Schema != nil {
		body.ResponseFormat = &responseFormat{Type: "json_schema", JSONSchema: jsonSchema{Name: "reply", Schema: req.Schema}}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return Response{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.URL+"/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return Response{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	c.authorize(httpReq)

	started := time.Now()
	res, err := c.http.Do(httpReq)
	if err != nil {
		return Response{}, fmt.Errorf("llm: %w", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return Response{}, fmt.Errorf("llm: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		return Response{}, &StatusError{Status: res.StatusCode, Body: strings.TrimSpace(string(raw[:min(len(raw), 300)]))}
	}
	var out completionResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return Response{}, fmt.Errorf("llm: unreadable reply: %w", err)
	}
	if len(out.Choices) == 0 {
		return Response{}, ErrEmpty
	}
	choice := out.Choices[0]
	if choice.FinishReason == "length" {
		return Response{}, ErrTruncated
	}
	content := strings.TrimSpace(choice.Message.Content)
	if content == "" {
		return Response{}, ErrEmpty
	}
	return Response{
		Content:          content,
		Model:            out.Model,
		PromptTokens:     out.Usage.PromptTokens,
		CachedTokens:     max(out.Usage.PromptTokensDetails.CachedTokens, out.Timings.CacheN),
		CompletionTokens: out.Usage.CompletionTokens,
		Duration:         time.Since(started),
		PromptTime:       time.Duration(out.Timings.PromptMS * float64(time.Millisecond)),
		GenerationTime:   time.Duration(out.Timings.PredictedMS * float64(time.Millisecond)),
	}, nil
}
