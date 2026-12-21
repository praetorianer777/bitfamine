package web

import (
	"context"
	"net/http"

	"github.com/praetorianer777/bitfamine/internal/auth"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/llmbackend"
)

type llmBackend struct {
	// Name is "" for the main server.
	Name  string `json:"name"`
	Model string `json:"model"`
}

// backends lists the LLM servers an admin can put a company on, the main one
// first; models are shown, URLs and keys never.
func (s *Server) backends(ctx context.Context) ([]llmBackend, error) {
	all, err := llmbackend.All(ctx, s.DB, s.Settings.LLM.Backends)
	if err != nil {
		return nil, err
	}
	out := []llmBackend{{Name: "", Model: s.Settings.LLM.Model}}
	for _, b := range all {
		out = append(out, llmBackend{Name: b.Name, Model: b.Model})
	}
	return out, nil
}

func (s *Server) hasBackend(ctx context.Context, name string) (bool, error) {
	return llmbackend.Exists(ctx, s.DB, s.Settings.LLM.Backends, name)
}

func (s *Server) adminLLMModels(w http.ResponseWriter, r *http.Request, _ *auth.Account) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	round, err := game.GetRound(r.Context(), s.DB, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if round == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	world, err := game.LoadState(r.Context(), s.DB, id, 0)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	models, err := game.LLMModels(r.Context(), s.DB, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	type company struct {
		ID      int64  `json:"id"`
		Name    string `json:"name"`
		NPC     bool   `json:"npc"`
		Backend string `json:"backend"`
	}
	companies := []company{}
	for _, c := range world.Companies {
		if c.IsNPC || c.Strategy == game.LLMStrategy {
			companies = append(companies, company{c.ID, c.Name, c.IsNPC, models[c.ID]})
		}
	}
	backends, err := s.backends(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"companies": companies, "backends": backends})
}

func (s *Server) adminSetLLMModel(w http.ResponseWriter, r *http.Request, _ *auth.Account) {
	id, ok := pathID(r, "id")
	companyID, ok2 := pathID(r, "company")
	if !ok || !ok2 {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	var body struct {
		Backend string `json:"backend"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	if ok, err := s.hasBackend(r.Context(), body.Backend); err != nil || !ok {
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	if err := game.SetLLMModel(r.Context(), s.DB, id, companyID, body.Backend); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
