package web

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"

	"github.com/praetorianer777/bitfamine/internal/advisor"
	"github.com/praetorianer777/bitfamine/internal/auth"
	"github.com/praetorianer777/bitfamine/internal/bot"
	"github.com/praetorianer777/bitfamine/internal/chronicle"
	"github.com/praetorianer777/bitfamine/internal/courier"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/notify"
	"github.com/praetorianer777/bitfamine/internal/npc"
	"github.com/praetorianer777/bitfamine/internal/rival"
	"github.com/praetorianer777/bitfamine/internal/score"
)

// actionFields lists the parameters each action takes. Anything else a client
// sends is dropped; the engine validates the values.
var actionFields = map[string][]string{
	"build":               {"kind", "grade", "product"},
	"upgrade":             {"building_id", "queue_id"},
	"cancel_construction": {"building_id"},
	"cancel_queued":       {"queue_id"},
	"hire":                {"count"},
	"fire":                {"count"},
	"cancel_hiring":       {},
	"cancel_install":      {"building_id"},
	"configure":           {"building_id", "grade", "product"},
	"install":             {"building_id", "item", "amount"},
	"press_release":       {"text", "item"},
	"check_rumor":         {"rumor_id"},
	"poach":               {"target_id", "count"},
	"spy":                 {"target_id", "mission"},
	"raise_security":      {},
	"campaign":            {"item"},
	"megaproject":         {"amount"},
	"cancel_megaproject":  {},
	"pause":               {"building_id"},
	"limit_output":        {"building_id", "percent"},
	"resume":              {"building_id"},
	"research":            {"track"},
	"cancel_research":     {},
	"sue":                 {"defendant_id", "kind"},
	"suit_statement":      {"lawsuit_id", "text"},
	"answer_interview":    {"interview_id", "text"},
	"test_gray":           {"listing_id"},
	"buy_gray":            {"listing_id", "units"},
	"bid_tender":          {"tender_id", "price"},
	"withdraw_bid":        {"tender_id"},
	"choose_focus":        {"focus"},
	"buy_shares":          {"target_id", "shares", "max_cost"},
	"buy_back":            {"shares", "max_cost"},
	"found_consortium":    {"name"},
	"invite_consortium":   {"company_id"},
	"join_consortium":     {"consortium_id"},
	"deposit_consortium":  {"amount"},
	"withdraw_consortium": {"amount"},
	"leave_consortium":    {},
	"betray_consortium":   {},
	"plant_rumor":         {"kind", "target_id", "item"},
	"upgrade_node":        {"building_id"},
	"take_loan":           {"amount", "days"},
	"repay_loan":          {"loan_id", "amount"},
	"place_order":         {"item", "side", "price", "amount", "standing"},
	"cancel_order":        {"order_id"},
	"offer_contract": {"reply_to", "side", "to", "item", "units_per_day", "days", "start_in_days", "price",
		"prepay_bps", "penalty_per_unit", "breach_after", "exit_fee", "message"},
	"accept_offer":    {"offer_id"},
	"reject_offer":    {"offer_id"},
	"withdraw_offer":  {"offer_id"},
	"cancel_contract": {"contract_id"},
}

// textFields may be longer than the 40 bytes of other string parameters; the
// engine checks their length in characters.
var textFields = map[string]int{
	"message": 4 * engine.MaxStatement,
	"text":    4 * max(engine.MaxRelease, engine.MaxSuitStatement, engine.MaxInterviewAnswer),
	"name":    4 * engine.MaxConsortiumName,
}

// announcedKinds are the public announcements of actions that also leave an
// event of their own in the company's log.
var announcedKinds = []string{"campaign_started", "megaproject_stage", "takeover", "takeover_notice", "independence", "consortium_founded",
	"consortium_joined", "consortium_left", "consortium_betrayed", "manipulation_noticed", "tender_awarded", "focus_chosen"}

const maxAdvanceTicks = 2_000

func pathID(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	return id, err == nil && id > 0
}

type roundSummary struct {
	game.Round
	TicksPerDay int64 `json:"ticks_per_day"`
	Players     int   `json:"players"`
	MaxPlayers  int   `json:"max_players"`
	CompanyID   int64 `json:"company_id"`
}

func (s *Server) summarize(r *http.Request, rounds []game.Round, accountID int64) ([]roundSummary, error) {
	out := make([]roundSummary, 0, len(rounds))
	for _, round := range rounds {
		players, err := game.CountCompanies(r.Context(), s.DB, round.ID)
		if err != nil {
			return nil, err
		}
		var company int64
		if accountID != 0 {
			if company, err = game.CompanyForAccount(r.Context(), s.DB, round.ID, accountID); err != nil {
				return nil, err
			}
		}
		out = append(out, roundSummary{Round: round, TicksPerDay: round.TicksPerDay(),
			Players: players, MaxPlayers: game.MaxPlayers, CompanyID: company})
	}
	return out, nil
}

func (s *Server) listRounds(w http.ResponseWriter, r *http.Request, account *auth.Account) {
	rounds, err := game.ListRounds(r.Context(), s.DB)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	summaries, err := s.summarize(r, rounds, account.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rounds": summaries, "archetypes": engine.Archetypes})
}

func (s *Server) joinRound(w http.ResponseWriter, r *http.Request, account *auth.Account) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	var body struct {
		CompanyName string `json:"company_name"`
		Archetype   string `json:"archetype"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	company, err := game.JoinRound(r.Context(), s.DB, id, account.ID, body.CompanyName, body.Archetype, s.now())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"company_id": company})
}

// playerRound resolves the round in the path and the account's company in it,
// answering 404 itself when either is missing.
func (s *Server) playerRound(w http.ResponseWriter, r *http.Request, account *auth.Account) (*game.Round, int64, bool) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
		return nil, 0, false
	}
	round, err := game.GetRound(r.Context(), s.DB, id)
	if err != nil {
		s.fail(w, r, err)
		return nil, 0, false
	}
	if round == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return nil, 0, false
	}
	company, err := game.CompanyForAccount(r.Context(), s.DB, id, account.ID)
	if err != nil {
		s.fail(w, r, err)
		return nil, 0, false
	}
	if company == 0 {
		writeError(w, http.StatusNotFound, "not_in_round")
		return nil, 0, false
	}
	return round, company, true
}

func (s *Server) roundView(w http.ResponseWriter, r *http.Request, account *auth.Account) {
	round, companyID, ok := s.playerRound(w, r, account)
	if !ok {
		return
	}
	ctx := r.Context()
	state, err := game.LiveState(ctx, s.DB, round, s.now())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	queued, err := game.PendingActions(ctx, s.DB, round.ID, companyID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	events, err := game.EventsFor(ctx, s.DB, round.ID, companyID, false, 60)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	news, err := game.PublicEvents(ctx, s.DB, round.ID, "statement", 12)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, kind := range []string{"world_event", "press_release", "release_rated", "antitrust_fine", "verdict", "manipulation_noticed", "interview_published", "interview_declined", "gray_scandal", "campaign_started", "megaproject_stage", "price_outlook", "focus_chosen", "tender_open", "tender_awarded", "tender_empty", "tender_delivered", "tender_failed", "takeover", "takeover_notice", "independence", "consortium_founded", "consortium_joined",
		"consortium_left", "consortium_betrayed"} {
		more, err := game.PublicEvents(ctx, s.DB, round.ID, kind, 6)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		news = append(news, more...)
	}
	slices.SortStableFunc(news, func(a, b game.StoredEvent) int { return cmp.Compare(b.ID, a.ID) })
	view := buildView(state, companyID)
	seen, err := game.LastSeen(ctx, s.DB, round.ID, account.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if seen < state.Tick {
		then, err := game.LoadState(ctx, s.DB, round.ID, seen)
		if err != nil && !game.IsRefusal(err) {
			s.fail(w, r, err)
			return
		}
		counts, err := game.CountEventsSince(ctx, s.DB, round.ID, companyID, seen)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if then != nil {
			view.Since = buildSince(then, state, companyID, counts)
		}
	}
	players := 0
	for _, c := range state.Companies {
		if !c.IsNPC {
			players++
		}
	}
	view.Round = roundSummary{Round: *round, TicksPerDay: round.TicksPerDay(),
		MaxPlayers: game.MaxPlayers, Players: players, CompanyID: companyID}
	view.Now = s.now().Unix()
	view.RoundTime = state.Time
	view.NextTickAt = round.NextTickAt()
	view.Queued = queued
	view.Events = slices.DeleteFunc(events, func(e game.StoredEvent) bool {
		return e.Public && slices.Contains(announcedKinds, e.Kind)
	})
	note, err := advisor.Latest(ctx, s.DB, round.ID, companyID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := notify.Viewed(ctx, s.DB, round.ID, account.ID, s.now()); err != nil {
		s.fail(w, r, err)
		return
	}
	view.Advisor = note
	view.News = news
	writeJSON(w, http.StatusOK, view)
}

// roundResults shows the final ranking once a round is finished. Admins may look
// earlier, the others would learn their rivals' finances.
func (s *Server) roundResults(w http.ResponseWriter, r *http.Request, account *auth.Account) {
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
	if round.Status != "finished" && !account.IsAdmin {
		writeError(w, http.StatusForbidden, "round_not_finished")
		return
	}
	state, err := game.State(r.Context(), s.DB, round)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	company, err := game.CompanyForAccount(r.Context(), s.DB, round.ID, account.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	negotiations, err := game.Negotiations(r.Context(), s.DB, round.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names := map[int64]string{}
	for _, c := range state.Companies {
		names[c.ID] = c.Name
	}
	story, err := chronicle.Load(r.Context(), s.DB, round.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"chronicle":    story,
		"negotiations": negotiations,
		"names":        names,
		"round": roundSummary{Round: *round, TicksPerDay: round.TicksPerDay(),
			MaxPlayers: game.MaxPlayers, Players: len(state.Companies), CompanyID: company},
		"final":   round.Status == "finished",
		"results": score.Compute(state),
		"points": map[string]int64{"value": score.ValuePoints, "market": score.MarketPoints,
			"reputation": score.ReputationPoints, "project": score.ProjectPoints, "tender": score.TenderPoints},
	})
}

// markSeen records how far the player has looked at the round, for the "since
// your last visit" summary.
func (s *Server) markSeen(w http.ResponseWriter, r *http.Request, account *auth.Account) {
	round, _, ok := s.playerRound(w, r, account)
	if !ok {
		return
	}
	var body struct {
		Tick int64 `json:"tick"`
	}
	if err := readJSON(r, &body); err != nil || body.Tick < 0 {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	if err := game.MarkSeen(r.Context(), s.DB, round.ID, account.ID, body.Tick); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) submitAction(w http.ResponseWriter, r *http.Request, account *auth.Account) {
	round, companyID, ok := s.playerRound(w, r, account)
	if !ok {
		return
	}
	var body struct {
		Kind   string          `json:"kind"`
		Params json.RawMessage `json:"params"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	fields, known := actionFields[body.Kind]
	if !known {
		writeError(w, http.StatusBadRequest, "unknown_action")
		return
	}
	params, ok := cleanParams(body.Params, fields)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_params")
		return
	}
	id, err := game.SubmitAction(r.Context(), s.DB, round.ID, companyID, body.Kind, params, s.now())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "instant": engine.IsInstant(body.Kind)})
}

// cleanParams keeps the allowed fields, each a short string, a text field or
// a JSON number.
func cleanParams(raw json.RawMessage, fields []string) (engine.Params, bool) {
	params := engine.Params{}
	if len(raw) == 0 || string(raw) == "null" {
		return params, true
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var given map[string]any
	if err := dec.Decode(&given); err != nil {
		return nil, false
	}
	for _, field := range fields {
		switch v := given[field].(type) {
		case nil:
		case string:
			limit, ok := textFields[field]
			if !ok {
				limit = 40
			}
			if len(v) > limit {
				return nil, false
			}
			params[field] = v
		case json.Number:
			params[field] = v
		default:
			return nil, false
		}
	}
	return params, true
}

func (s *Server) withdrawAction(w http.ResponseWriter, r *http.Request, account *auth.Account) {
	round, companyID, ok := s.playerRound(w, r, account)
	if !ok {
		return
	}
	actionID, ok := pathID(r, "action")
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err := game.WithdrawAction(r.Context(), s.DB, round.ID, companyID, actionID); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminListRounds(w http.ResponseWriter, r *http.Request, _ *auth.Account) {
	rounds, err := game.ListRounds(r.Context(), s.DB)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	summaries, err := s.summarize(r, rounds, 0)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	type persona struct {
		Key  string `json:"key"`
		Name string `json:"name"`
	}
	personas := []persona{}
	for _, p := range npc.Personas() {
		personas = append(personas, persona{p.Key, p.Name})
	}
	backends, err := s.backends(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"rounds": summaries, "now": s.now().Unix(), "strategies": bot.Names(), "personas": personas,
		"llm_styles": rival.Styles(), "llm_on": s.Jobs != nil && s.Jobs.LLM != nil, "speeds": engine.Speeds,
		"llm_backends": backends,
	})
}

func (s *Server) adminCreateRound(w http.ResponseWriter, r *http.Request, _ *auth.Account) {
	var body struct {
		Name        string `json:"name"`
		TickMinutes int64  `json:"tick_minutes"`
		Days        int64  `json:"days"`
		Speed       int64  `json:"speed"`
		Start       bool   `json:"start"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	speed := cmp.Or(body.Speed, 1)
	id, err := game.CreateRoundWithSpeed(r.Context(), s.DB, body.Name, body.TickMinutes, body.Days, speed, "", s.now())
	if err == nil && body.Start {
		err = game.StartRound(r.Context(), s.DB, id, s.now())
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (s *Server) adminAddBot(w http.ResponseWriter, r *http.Request, _ *auth.Account) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	var body struct {
		Name     string `json:"name"`
		Strategy string `json:"strategy"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	companyID, err := game.AddBot(r.Context(), s.DB, id, body.Name, body.Strategy, s.now())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"company_id": companyID})
}

func (s *Server) adminAddLLMPlayer(w http.ResponseWriter, r *http.Request, _ *auth.Account) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	var body struct {
		Name      string `json:"name"`
		Archetype string `json:"archetype"`
		Style     string `json:"style"`
		Model     string `json:"model"`
	}
	if err := readJSON(r, &body); err != nil || !slices.Contains(rival.Styles(), body.Style) {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	if ok, err := s.hasBackend(r.Context(), body.Model); err != nil || !ok {
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	companyID, err := game.AddLLMPlayer(r.Context(), s.DB, id, body.Name, body.Archetype, body.Style, body.Model, s.now())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"company_id": companyID})
}

func (s *Server) adminAddNPC(w http.ResponseWriter, r *http.Request, _ *auth.Account) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	var body struct {
		Persona string `json:"persona"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	companyID, err := npc.Add(r.Context(), s.DB, id, body.Persona, s.now())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"company_id": companyID})
}

func (s *Server) adminDeleteRound(w http.ResponseWriter, r *http.Request, _ *auth.Account) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err := game.DeleteRound(r.Context(), s.DB, id); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminRoundOperation(w http.ResponseWriter, r *http.Request, _ *auth.Account) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	ctx, now := r.Context(), s.now()
	var err error
	switch r.PathValue("op") {
	case "start":
		err = game.StartRound(ctx, s.DB, id, now)
	case "pause":
		err = game.SetPaused(ctx, s.DB, id, true, now)
	case "resume":
		err = game.SetPaused(ctx, s.DB, id, false, now)
	case "finish":
		err = game.FinishRound(ctx, s.DB, id)
	case "advance":
		var body struct {
			Count int `json:"count"`
			// WaitNPCs holds each tick until the LLM jobs it would leave past
			// their deadline are done, so NPCs and Qwen players keep deciding
			// with the LLM while ticks run ahead of the clock.
			WaitNPCs bool `json:"wait_npcs"`
		}
		if readJSON(r, &body) != nil || body.Count < 1 || body.Count > maxAdvanceTicks {
			writeError(w, http.StatusBadRequest, "invalid_count")
			return
		}
		var between func(context.Context) error
		if body.WaitNPCs && s.Jobs != nil {
			between = func(ctx context.Context) error { return s.Jobs.AwaitDeadlines(ctx, id) }
		}
		_, err = game.AdvanceRoundWith(ctx, s.DB, id, body.Count, now, between)
	case "rollback":
		_, err = game.RollBack(ctx, s.DB, id)
	default:
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// roundCourier serves an edition of the round's Memory Courier, the latest
// unless ?day= names one, with the days that have an edition. The paper is
// public, like the news.
func (s *Server) roundCourier(w http.ResponseWriter, r *http.Request, account *auth.Account) {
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
	day, _ := strconv.ParseInt(r.URL.Query().Get("day"), 10, 64)
	edition, days, err := courier.Load(r.Context(), s.DB, round.ID, max(0, day))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"edition": edition, "days": days})
}
