package web

import (
	"net/http"
	"strconv"

	"github.com/praetorianer777/bitfamine/internal/auth"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
)

type llmCallView struct {
	jobs.CallSummary
	Company string `json:"company"`
}

// companyNames maps the subject ids of calls to company names, from each
// round's latest state.
func (s *Server) companyNames(r *http.Request, calls []jobs.CallSummary) (map[[2]int64]string, error) {
	names := map[[2]int64]string{}
	loaded := map[int64]bool{}
	for _, c := range calls {
		if c.RoundID == 0 || loaded[c.RoundID] {
			continue
		}
		loaded[c.RoundID] = true
		round, err := game.GetRound(r.Context(), s.DB, c.RoundID)
		if err != nil {
			return nil, err
		}
		if round == nil {
			continue
		}
		w, err := game.LoadState(r.Context(), s.DB, round.ID, round.CurrentTick)
		if err != nil {
			return nil, err
		}
		for _, company := range w.Companies {
			names[[2]int64{round.ID, company.ID}] = company.Name
		}
	}
	return names, nil
}

func (s *Server) adminLLMLog(w http.ResponseWriter, r *http.Request, _ *auth.Account) {
	query := r.URL.Query()
	roundID, _ := strconv.ParseInt(query.Get("round"), 10, 64)
	before, _ := strconv.ParseInt(query.Get("before"), 10, 64)
	filter := jobs.CallFilter{RoundID: roundID, Kind: query.Get("kind"), Problems: query.Get("problems") == "1",
		Before: before, Limit: 50}
	stats, err := jobs.LoadStats(r.Context(), s.DB, roundID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	calls, err := jobs.ListCalls(r.Context(), s.DB, filter)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names, err := s.companyNames(r, calls)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	views := make([]llmCallView, len(calls))
	for i, c := range calls {
		views[i] = llmCallView{CallSummary: c, Company: names[[2]int64{c.RoundID, c.SubjectID}]}
	}
	rounds, err := game.ListRounds(r.Context(), s.DB)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	type roundRef struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	refs := []roundRef{}
	for _, round := range rounds {
		refs = append(refs, roundRef{round.ID, round.Name})
	}
	on := s.Jobs != nil && s.Jobs.LLM != nil
	writeJSON(w, http.StatusOK, map[string]any{
		"llm_on": on, "model": s.Settings.LLM.Model, "stats": stats, "calls": views, "rounds": refs,
	})
}

func (s *Server) adminLLMCall(w http.ResponseWriter, r *http.Request, _ *auth.Account) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	call, err := jobs.LoadCall(r.Context(), s.DB, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if call == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	names, err := s.companyNames(r, []jobs.CallSummary{call.CallSummary})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"call": call, "company": names[[2]int64{call.RoundID, call.SubjectID}]})
}
