package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/praetorianer777/bitfamine/internal/auth"
	"github.com/praetorianer777/bitfamine/internal/llm"
	"github.com/praetorianer777/bitfamine/internal/llmbackend"
)

// pingTimeout stays below the server's write timeout.
const pingTimeout = 25 * time.Second

type backendView struct {
	Name string `json:"name"`
	// URL is empty for a backend from the environment, whose address may be
	// a private one.
	URL            string   `json:"url"`
	Model          string   `json:"model"`
	Slots          int      `json:"slots"`
	TimeoutSeconds int      `json:"timeout_seconds"`
	Thinking       []string `json:"thinking"`
	Configured     bool     `json:"configured"`
	HasKey         bool     `json:"has_key"`
}

func (s *Server) adminListBackends(w http.ResponseWriter, r *http.Request, _ *auth.Account) {
	all, err := llmbackend.All(r.Context(), s.DB, s.Settings.LLM.Backends)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	views := []backendView{}
	for _, b := range all {
		v := backendView{
			Name: b.Name, Model: b.Model, Slots: b.Slots, TimeoutSeconds: b.TimeoutSeconds,
			Thinking: b.Thinking, Configured: b.Configured, HasKey: b.Key != "",
		}
		if v.Thinking == nil {
			v.Thinking = []string{}
		}
		if !b.Configured {
			v.URL = b.URL
		}
		views = append(views, v)
	}
	var kinds []string
	if s.Jobs != nil {
		for kind := range s.Jobs.Handlers {
			kinds = append(kinds, kind)
		}
	}
	slices.Sort(kinds)
	writeJSON(w, http.StatusOK, map[string]any{
		"backends": views, "job_kinds": kinds, "max_slots": llmbackend.MaxSlots,
		"default_timeout": llmbackend.DefaultTimeoutSeconds,
	})
}

func (s *Server) adminSaveBackend(w http.ResponseWriter, r *http.Request, _ *auth.Account) {
	var body struct {
		URL            string   `json:"url"`
		Key            string   `json:"key"`
		Model          string   `json:"model"`
		Slots          int      `json:"slots"`
		TimeoutSeconds int      `json:"timeout_seconds"`
		Thinking       []string `json:"thinking"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	_, err := llmbackend.Save(r.Context(), s.DB, s.Settings.LLM.Backends, llmbackend.Backend{
		Name: r.PathValue("name"), URL: body.URL, Key: body.Key, Model: body.Model,
		Slots: body.Slots, TimeoutSeconds: body.TimeoutSeconds, Thinking: body.Thinking,
	}, s.now())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !s.reloadBackends(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminDeleteBackend(w http.ResponseWriter, r *http.Request, _ *auth.Account) {
	found, err := llmbackend.Delete(r.Context(), s.DB, r.PathValue("name"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if !s.reloadBackends(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// adminTestBackend sends one small request to a backend, so an admin sees at
// once whether the address, key and model work.
func (s *Server) adminTestBackend(w http.ResponseWriter, r *http.Request, _ *auth.Account) {
	name := r.PathValue("name")
	all, err := llmbackend.All(r.Context(), s.DB, s.Settings.LLM.Backends)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	i := slices.IndexFunc(all, func(b llmbackend.Backend) bool { return b.Name == name })
	if i < 0 {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	b := all[i]
	// FreeSlots keeps the test off a shared llama.cpp server's last idle slot.
	client := llm.New(llm.Config{URL: b.URL, Key: b.Key, Model: b.Model, Slots: 1, FreeSlots: 1, Timeout: pingTimeout})
	ctx, cancel := context.WithTimeout(r.Context(), pingTimeout)
	defer cancel()
	headline, resp, err := llmbackend.Ping(ctx, client)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "problem": problem(err, b.Configured)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "headline": headline, "model": resp.Model, "ms": resp.Duration.Milliseconds(),
	})
}

// problem tells an admin why a test failed without echoing a long reply,
// and without the address of a backend from the environment, which the list
// keeps hidden too.
func problem(err error, hideURL bool) string {
	var urlErr *url.Error
	if hideURL && errors.As(err, &urlErr) {
		// The wrapped dial error names the address as well.
		if urlErr.Timeout() {
			return "timeout"
		}
		return "no connection to the server"
	}
	var status *llm.StatusError
	if errors.As(err, &status) {
		body := status.Body
		if len(body) > 300 {
			body = body[:300] + "…"
		}
		return http.StatusText(status.Status) + ": " + body
	}
	text := err.Error()
	if len(text) > 300 {
		text = text[:300] + "…"
	}
	return text
}

// reloadBackends gives the job queue the changed backends; without a running
// queue, as in tests, there is nothing to reload.
func (s *Server) reloadBackends(w http.ResponseWriter, r *http.Request) bool {
	if s.LLMBackends == nil {
		return true
	}
	if err := s.LLMBackends.Reload(r.Context()); err != nil {
		s.fail(w, r, err)
		return false
	}
	return true
}
