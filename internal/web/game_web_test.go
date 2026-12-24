package web_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/bitfamine/internal/config"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/llm"
	"github.com/praetorianer777/bitfamine/internal/rival"
	"github.com/praetorianer777/bitfamine/internal/web"
)

func (c *client) login(name string, admin bool) {
	c.t.Helper()
	c.do("POST", "/api/logout", map[string]string{})
	if status, body := c.register(c.invite(admin), name); status != 201 {
		c.t.Fatalf("register %s: %d %v", name, status, body)
	}
}

func (c *client) newRound() int64 {
	c.t.Helper()
	id, err := game.CreateRound(context.Background(), c.conn, "Spring Famine", 15, 2, "s", time.Now())
	if err != nil {
		c.t.Fatal(err)
	}
	return id
}

func (c *client) join(round int64, name, archetype string) (int, map[string]any) {
	return c.do("POST", fmt.Sprintf("/api/rounds/%d/join", round),
		map[string]string{"company_name": name, "archetype": archetype})
}

func (c *client) act(round int64, kind string, params map[string]any) (int, map[string]any) {
	return c.do("POST", fmt.Sprintf("/api/rounds/%d/actions", round),
		map[string]any{"kind": kind, "params": params})
}

func (c *client) view(round int64) map[string]any {
	c.t.Helper()
	status, body := c.do("GET", fmt.Sprintf("/api/rounds/%d", round), nil)
	if status != 200 {
		c.t.Fatalf("view: %d %v", status, body)
	}
	return body
}

func TestRoundListShowsMembership(t *testing.T) {
	c := newClient(t)
	c.login("alice", false)
	round := c.newRound()
	_, body := c.do("GET", "/api/rounds", nil)
	rounds := body["rounds"].([]any)
	if len(rounds) != 1 || rounds[0].(map[string]any)["company_id"] != 0.0 {
		t.Fatalf("rounds %v", rounds)
	}
	if status, body := c.join(round, "Acme Memory", "fab_startup"); status != 201 {
		t.Fatalf("join: %d %v", status, body)
	}
	_, body = c.do("GET", "/api/rounds", nil)
	first := body["rounds"].([]any)[0].(map[string]any)
	if first["company_id"] != 1.0 || first["players"] != 1.0 {
		t.Fatalf("round %v", first)
	}
}

func TestJoinErrorsAreCodes(t *testing.T) {
	c := newClient(t)
	c.login("alice", false)
	round := c.newRound()
	if status, body := c.join(round, "x", "fab_startup"); status != 400 || body["error"] != "invalid_company_name" {
		t.Fatalf("%d %v", status, body)
	}
}

func TestDashboard(t *testing.T) {
	c := newClient(t)
	c.login("alice", false)
	round := c.newRound()
	c.join(round, "<b>Acme</b>", "fab_startup")
	view := c.view(round)
	company := view["company"].(map[string]any)
	if company["name"] != "<b>Acme</b>" || company["capital"] != float64(engine.StartCapitalFor("fab_startup")) {
		t.Fatalf("company %v", company)
	}
	if len(view["buildings"].([]any)) != len(engine.StartKits["fab_startup"]) || len(view["market"].([]any)) != len(engine.Items) {
		t.Fatalf("view %v", view)
	}
	options := view["build_options"].([]any)
	for _, o := range options {
		option := o.(map[string]any)
		if option["kind"] == "fab" && option["cost"] != float64(engine.LevelCost("fab", 1, "fab_startup")) {
			t.Fatalf("fab option %v", option)
		}
	}
}

func TestRoundNeedsMembership(t *testing.T) {
	c := newClient(t)
	c.login("alice", false)
	round := c.newRound()
	if status, body := c.do("GET", fmt.Sprintf("/api/rounds/%d", round), nil); status != 404 || body["error"] != "not_in_round" {
		t.Fatalf("%d %v", status, body)
	}
	if status, _ := c.act(round, "hire", map[string]any{"count": 1}); status != 404 {
		t.Fatalf("action without company: %d", status)
	}
}

func TestBuildTakesEffectAtOnceAndOrdersAtTheTick(t *testing.T) {
	c := newClient(t)
	c.login("alice", false)
	round := c.newRound()
	c.join(round, "Acme Memory", "fab_startup")
	if status, body := c.act(round, "build", map[string]any{"kind": "fab"}); status != 400 || body["error"] != "round_not_running" {
		t.Fatalf("build before the start: %d %v", status, body)
	}
	ctx := context.Background()
	game.StartRound(ctx, c.conn, round, time.Now())

	status, body := c.act(round, "build", map[string]any{"kind": "fab", "ignored": "x"})
	if status != 201 || body["instant"] != true {
		t.Fatalf("%d %v", status, body)
	}
	view := c.view(round)
	capital := view["company"].(map[string]any)["capital"]
	if capital != float64(engine.StartCapitalFor("fab_startup")-engine.LevelCost("fab", 1, "fab_startup")) {
		t.Fatalf("capital %v", capital)
	}
	buildings := view["buildings"].([]any)
	fab := buildings[len(buildings)-1].(map[string]any)
	if fab["kind"] != "fab" || fab["ready"] != false || fab["seconds_left"].(float64) < 3590 || fab["refund"] == nil {
		t.Fatalf("fab %v", fab)
	}
	if events := view["events"].([]any); len(events) == 0 || events[0].(map[string]any)["kind"] != "build_done" {
		t.Fatalf("events %v", events)
	}
	if status, body := c.act(round, "build", map[string]any{"kind": "office"}); status != 201 {
		t.Fatalf("%d %v", status, body)
	}
	if status, body := c.act(round, "build", map[string]any{"kind": "grid"}); status != 201 {
		t.Fatalf("%d %v", status, body)
	}
	queue := c.view(round)["build_queue"].([]any)
	if len(queue) != 1 || queue[0].(map[string]any)["kind"] != "grid" || queue[0].(map[string]any)["cost"] == nil {
		t.Fatalf("build queue %v", queue)
	}

	order := map[string]any{"item": engine.Wafer, "side": "buy", "price": 2_000, "amount": 5, "ignored": "x"}
	if status, body := c.act(round, "place_order", order); status != 201 || body["instant"] != false {
		t.Fatalf("%d %v", status, body)
	}
	queued := c.view(round)["queued"].([]any)
	if len(queued) != 1 {
		t.Fatalf("queued %v", queued)
	}
	if params := queued[0].(map[string]any)["params"].(map[string]any); len(params) != 4 || params["ignored"] != nil {
		t.Fatalf("params %v", params)
	}
	if _, _, err := game.RunTick(ctx, c.conn, round, time.Now(), -1); err != nil {
		t.Fatal(err)
	}
	if queued := c.view(round)["queued"].([]any); len(queued) != 0 {
		t.Fatalf("still queued %v", queued)
	}
}

func TestEveryActionCanBeSubmitted(t *testing.T) {
	for _, kind := range engine.ActionKinds() {
		// Only corporations announce, and they do not go through the API.
		if kind != "announce" && !web.AcceptsAction(kind) {
			t.Errorf("the API refuses %s", kind)
		}
	}
}

func TestBadActionsAreRefused(t *testing.T) {
	c := newClient(t)
	c.login("alice", false)
	round := c.newRound()
	c.join(round, "Acme Memory", "fab_startup")
	cases := []struct {
		kind   string
		params map[string]any
		code   string
	}{
		{"nuke", nil, "unknown_action"},
		{"hire", map[string]any{"count": []int{1}}, "invalid_params"},
		{"build", map[string]any{"kind": string(make([]byte, 41))}, "invalid_params"},
	}
	for _, tc := range cases {
		if status, body := c.act(round, tc.kind, tc.params); status != 400 || body["error"] != tc.code {
			t.Errorf("%s %v: %d %v", tc.kind, tc.params, status, body)
		}
	}
}

func TestLongTextsReachTheEngine(t *testing.T) {
	c := newClient(t)
	c.login("alice", false)
	round := c.newRound()
	c.join(round, "Acme Memory", "fab_startup")
	if err := game.StartRound(context.Background(), c.conn, round, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		kind, field string
		limit       int
	}{
		{"press_release", "text", engine.MaxRelease},
		{"suit_statement", "text", engine.MaxSuitStatement},
		{"answer_interview", "text", engine.MaxInterviewAnswer},
		{"found_consortium", "name", engine.MaxConsortiumName},
	} {
		params := map[string]any{tc.field: strings.Repeat("ü", tc.limit)}
		if status, body := c.act(round, tc.kind, params); body["error"] == "invalid_params" {
			t.Errorf("%s: %d %v", tc.kind, status, body)
		}
	}
}

func TestTheLogShowsAnAnnouncedActionOnce(t *testing.T) {
	c := newClient(t)
	c.login("alice", false)
	round := c.newRound()
	c.join(round, "Acme Memory", "fab_startup")
	if err := game.StartRound(context.Background(), c.conn, round, time.Now()); err != nil {
		t.Fatal(err)
	}
	c.act(round, "found_consortium", map[string]any{"name": "Pact"})
	if _, _, err := game.RunTick(context.Background(), c.conn, round, time.Now(), -1); err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, e := range c.view(round)["events"].([]any) {
		if kind := e.(map[string]any)["kind"].(string); strings.Contains(kind, "consortium") {
			kinds = append(kinds, kind)
		}
	}
	if len(kinds) != 1 || kinds[0] != "found_consortium_done" {
		t.Errorf("log %v", kinds)
	}
}

func TestQueuedActionCanBeWithdrawnOnlyByItsOwner(t *testing.T) {
	c := newClient(t)
	round := c.newRound()
	c.login("bob", false)
	c.join(round, "Bob Co", "broker")
	_, body := c.act(round, "withdraw_offer", map[string]any{"offer_id": 1})
	bobs := int64(body["id"].(float64))

	c.login("alice", false)
	c.join(round, "Acme Memory", "fab_startup")
	path := fmt.Sprintf("/api/rounds/%d/actions/%d", round, bobs)
	if status, _ := c.do("DELETE", path, map[string]any{}); status != 404 {
		t.Fatalf("withdrawing bob's action answered %d", status)
	}
	_, body = c.act(round, "withdraw_offer", map[string]any{"offer_id": 2})
	own := fmt.Sprintf("/api/rounds/%d/actions/%d", round, int64(body["id"].(float64)))
	if status, _ := c.do("DELETE", own, map[string]any{}); status != 200 {
		t.Fatalf("withdrawing own action answered %d", status)
	}
	var left int
	c.conn.QueryRow("SELECT COUNT(*) FROM game_action").Scan(&left)
	if left != 1 {
		t.Fatalf("%d actions left", left)
	}
}

func TestAdminRoundLifecycle(t *testing.T) {
	c := newClient(t)
	c.login("root", true)
	status, body := c.do("POST", "/api/admin/rounds",
		map[string]any{"name": "Admin Round", "tick_minutes": 15, "days": 3})
	if status != 201 {
		t.Fatalf("%d %v", status, body)
	}
	id := int64(body["id"].(float64))
	op := func(name string, payload map[string]any) int {
		status, _ := c.do("POST", fmt.Sprintf("/api/admin/rounds/%d/%s", id, name), payload)
		return status
	}
	if op("start", map[string]any{}) != 200 || op("advance", map[string]any{"count": 5}) != 200 {
		t.Fatal("start or advance failed")
	}
	r, _ := game.GetRound(context.Background(), c.conn, id)
	if r.Status != "running" || r.CurrentTick != 5 {
		t.Fatalf("round %+v", r)
	}
	if op("pause", map[string]any{}) != 200 || op("pause", map[string]any{}) != 400 {
		t.Fatal("pause twice")
	}
	if op("advance", map[string]any{"count": 0}) != 400 || op("explode", map[string]any{}) != 404 {
		t.Fatal("bad operations accepted")
	}
	status, body = c.do("POST", "/api/admin/rounds", map[string]any{"name": "Bad", "tick_minutes": 7, "days": 3})
	if status != 400 || body["error"] != "invalid_tick_minutes" {
		t.Fatalf("%d %v", status, body)
	}
}

func TestRoundAdminNeedsAdmin(t *testing.T) {
	c := newClient(t)
	c.login("alice", false)
	round := c.newRound()
	if status, _ := c.do("GET", "/api/admin/rounds", nil); status != 403 {
		t.Fatalf("list answered %d", status)
	}
	if status, _ := c.do("POST", fmt.Sprintf("/api/admin/rounds/%d/start", round), map[string]any{}); status != 403 {
		t.Fatalf("start answered %d", status)
	}
}

func TestAdminAddsBots(t *testing.T) {
	c := newClient(t)
	c.login("root", true)
	round := c.newRound()
	path := fmt.Sprintf("/api/admin/rounds/%d/bots", round)
	if status, body := c.do("POST", path, map[string]any{"strategy": "trader"}); status != 201 {
		t.Fatalf("add bot: %d %v", status, body)
	}
	if status, body := c.do("POST", path, map[string]any{"strategy": "chess"}); status != 400 || body["error"] != "invalid_strategy" {
		t.Fatalf("unknown strategy: %d %v", status, body)
	}
	_, list := c.do("GET", "/api/admin/rounds", nil)
	if rounds := list["rounds"].([]any); rounds[0].(map[string]any)["players"] != 1.0 {
		t.Fatalf("players %v", rounds[0])
	}
	if strategies := list["strategies"].([]any); len(strategies) == 0 {
		t.Fatal("no strategies listed")
	}

	c.join(round, "Root Silicon", "fab_startup")
	companies := c.view(round)["companies"].([]any)
	if len(companies) != 2 || companies[0].(map[string]any)["bot"] != true || companies[1].(map[string]any)["bot"] != false {
		t.Fatalf("companies %v", companies)
	}

	c.login("alice", false)
	if status, _ := c.do("POST", path, map[string]any{"strategy": "trader"}); status != 403 {
		t.Fatalf("non-admin added a bot: %d", status)
	}
}

func TestResultsOnlyAfterTheRoundUnlessAdmin(t *testing.T) {
	c := newClient(t)
	c.login("root", true)
	round := c.newRound()
	c.join(round, "Root Silicon", "fab_startup")
	path := fmt.Sprintf("/api/rounds/%d/results", round)
	if status, body := c.do("GET", path, nil); status != 200 || body["final"] != false {
		t.Fatalf("admin preview: %d %v", status, body)
	}

	c.login("alice", false)
	if status, body := c.do("GET", path, nil); status != 403 || body["error"] != "round_not_finished" {
		t.Fatalf("early results: %d %v", status, body)
	}
	ctx := context.Background()
	if err := game.StartRound(ctx, c.conn, round, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := game.AdvanceRound(ctx, c.conn, round, 2*96, time.Now()); err != nil {
		t.Fatal(err)
	}
	status, body := c.do("GET", path, nil)
	if status != 200 || body["final"] != true {
		t.Fatalf("final results: %d %v", status, body)
	}
	standings := body["results"].(map[string]any)["standings"].([]any)
	if len(standings) != 1 || standings[0].(map[string]any)["rank"] != 1.0 {
		t.Fatalf("standings %v", standings)
	}
	if status, _ := c.do("GET", "/api/rounds/999/results", nil); status != 404 {
		t.Fatalf("missing round: %d", status)
	}
}

func TestSinceLastVisit(t *testing.T) {
	c := newClient(t)
	c.login("root", true)
	round := c.newRound()
	c.join(round, "Root Silicon", "fab_startup")
	ctx := context.Background()
	if err := game.StartRound(ctx, c.conn, round, time.Now()); err != nil {
		t.Fatal(err)
	}
	c.act(round, "build", map[string]any{"kind": "fab"})
	if _, err := game.AdvanceRound(ctx, c.conn, round, 150, time.Now()); err != nil {
		t.Fatal(err)
	}
	view := c.view(round)
	since, ok := view["since"].(map[string]any)
	if !ok || since["from_tick"] != 0.0 || since["capital"].(float64) >= 0 {
		t.Fatalf("since %v", view["since"])
	}
	if events := since["events"].(map[string]any); events["building_completed"] != 1.0 {
		t.Fatalf("events %v", events)
	}
	if wafers := since["inventory"].(map[string]any)["wafer"].(float64); wafers <= 0 {
		t.Fatalf("inventory %v", since["inventory"])
	}
	production := view["production"].(map[string]any)
	if production["wafers"] != 170.0 || production["wafer_capacity"] != 170.0 {
		t.Fatalf("production %v", production)
	}
	costs := view["costs"].(map[string]any)
	if costs["power"].(float64) <= 0 || costs["maintenance"].(float64) <= 0 ||
		costs["total"] != costs["salaries"].(float64)+costs["power"].(float64)+costs["maintenance"].(float64)+costs["storage"].(float64) {
		t.Fatalf("costs %v", costs)
	}

	path := fmt.Sprintf("/api/rounds/%d/seen", round)
	if status, _ := c.do("POST", path, map[string]any{"tick": 1_000_000}); status != 200 {
		t.Fatalf("seen: %d", status)
	}
	if view := c.view(round); view["since"] != nil {
		t.Fatalf("since after seen: %v", view["since"])
	}
	if seen, _ := game.LastSeen(ctx, c.conn, round, 1); seen != 150 {
		t.Fatalf("seen tick %d, want it capped at 150", seen)
	}
}

func TestAdminAddsNPCsAndPlayersHearThem(t *testing.T) {
	c := newClient(t)
	c.login("root", true)
	round := c.newRound()
	path := fmt.Sprintf("/api/admin/rounds/%d/npcs", round)
	if status, body := c.do("POST", path, map[string]any{"persona": "omnivore"}); status != 201 {
		t.Fatalf("add npc: %d %v", status, body)
	}
	if status, body := c.do("POST", path, map[string]any{"persona": "omnivore"}); status != 400 || body["error"] != "npc_already_added" {
		t.Fatalf("added twice: %d %v", status, body)
	}
	if status, body := c.do("POST", path, map[string]any{"persona": "santa"}); status != 400 || body["error"] != "invalid_persona" {
		t.Fatalf("unknown persona: %d %v", status, body)
	}
	_, list := c.do("GET", "/api/admin/rounds", nil)
	if rounds := list["rounds"].([]any); rounds[0].(map[string]any)["players"] != 0.0 {
		t.Fatalf("an NPC takes a player's place: %v", rounds[0])
	}
	if personas := list["personas"].([]any); len(personas) != 4 {
		t.Fatalf("personas %v", personas)
	}

	c.join(round, "Root Silicon", "fab_startup")
	if status, body := c.do("POST", fmt.Sprintf("/api/admin/rounds/%d/start", round), map[string]any{}); status != 200 {
		t.Fatalf("start: %d %v", status, body)
	}
	if status, body := c.do("POST", fmt.Sprintf("/api/admin/rounds/%d/advance", round),
		map[string]any{"count": 30, "wait_npcs": true}); status != 200 {
		t.Fatalf("advance: %d %v", status, body)
	}
	view := c.view(round)
	companies := view["companies"].([]any)
	if companies[0].(map[string]any)["npc"] != true || companies[1].(map[string]any)["npc"] != false {
		t.Fatalf("companies %v", companies)
	}
	news := view["news"].([]any)
	if len(news) != 1 || news[0].(map[string]any)["payload"].(map[string]any)["name"] != "Omnivore Compute" {
		t.Fatalf("news %v", news)
	}
	if status, body := c.do("POST", fmt.Sprintf("/api/rounds/%d/actions", round),
		map[string]any{"kind": "announce", "params": map[string]any{"text": "I am an NPC"}}); status != 400 {
		t.Fatalf("a player queued a statement: %d %v", status, body)
	}
}

func TestAdminAddsLLMPlayers(t *testing.T) {
	c := newClient(t)
	c.login("root", true)
	round := c.newRound()
	path := fmt.Sprintf("/api/admin/rounds/%d/llm-players", round)
	if status, body := c.do("POST", path, map[string]any{"archetype": "fab_startup", "style": "hbm"}); status != 201 {
		t.Fatalf("add: %d %v", status, body)
	}
	if status, _ := c.do("POST", path, map[string]any{"archetype": "fab_startup", "style": "reckless"}); status != 400 {
		t.Fatalf("unknown style accepted: %d", status)
	}
	if status, body := c.do("POST", path, map[string]any{"archetype": engine.NPCArchetype, "style": "hbm"}); status != 400 || body["error"] != "invalid_archetype" {
		t.Fatalf("archetype without fallback: %d %v", status, body)
	}
	_, list := c.do("GET", "/api/admin/rounds", nil)
	if list["rounds"].([]any)[0].(map[string]any)["players"] != 1.0 || list["llm_on"] != false || len(list["llm_styles"].([]any)) != 3 {
		t.Fatalf("list %v", list)
	}
	c.join(round, "Root Silicon", "fab_startup")
	companies := c.view(round)["companies"].([]any)
	if first := companies[0].(map[string]any); first["llm"] != true || first["bot"] != false || first["name"] != "Qwen 1" {
		t.Fatalf("companies %v", companies)
	}
}

type scriptedLLM struct{}

func (scriptedLLM) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	return llm.Response{Content: `{"plan":"Wait.","actions":[]}`, Model: "qwen", PromptTokens: 900, CompletionTokens: 10}, nil
}

func TestAdminReadsTheLLMLog(t *testing.T) {
	c := newClient(t)
	c.server.Jobs.LLM = scriptedLLM{}
	c.server.Jobs.Handlers[game.PlayerTurnJob] = rival.Handler()
	c.login("root", true)
	round := c.newRound()
	c.do("POST", fmt.Sprintf("/api/admin/rounds/%d/llm-players", round), map[string]any{"archetype": "fab_startup", "style": "hbm"})
	c.do("POST", fmt.Sprintf("/api/admin/rounds/%d/start", round), map[string]any{})
	if status, body := c.do("POST", fmt.Sprintf("/api/admin/rounds/%d/advance", round),
		map[string]any{"count": 20, "wait_npcs": true}); status != 200 {
		t.Fatalf("advance: %d %v", status, body)
	}
	status, log := c.do("GET", fmt.Sprintf("/api/admin/llm?round=%d", round), nil)
	if status != 200 || log["llm_on"] != true {
		t.Fatalf("log: %d %v", status, log)
	}
	calls := log["calls"].([]any)
	stats := log["stats"].(map[string]any)
	if len(calls) == 0 || stats["calls"].(float64) != float64(len(calls)) || stats["prompt_tokens"].(float64) != 900*float64(len(calls)) {
		t.Fatalf("calls %v, stats %v", calls, stats)
	}
	first := calls[0].(map[string]any)
	if first["company"] != "Qwen 1" || first["kind"] != game.PlayerTurnJob || first["job_status"] != "done" {
		t.Fatalf("call %v", first)
	}
	status, detail := c.do("GET", fmt.Sprintf("/api/admin/llm/calls/%v", first["id"]), nil)
	if status != 200 || !strings.Contains(fmt.Sprint(detail["call"].(map[string]any)["messages"]), "Rules:") {
		t.Fatalf("detail: %d %v", status, detail)
	}
	if status, _ := c.do("GET", "/api/admin/llm/calls/99999", nil); status != 404 {
		t.Errorf("missing call: %d", status)
	}
	c.login("alice", false)
	if status, _ := c.do("GET", "/api/admin/llm", nil); status != 403 {
		t.Errorf("a player read the LLM log: %d", status)
	}
}

func TestAdminStartsFinishesAndDeletesRounds(t *testing.T) {
	c := newClient(t)
	c.login("root", true)
	status, created := c.do("POST", "/api/admin/rounds", map[string]any{"name": "Now", "tick_minutes": 15, "days": 2, "start": true})
	if status != 201 {
		t.Fatalf("create: %d %v", status, created)
	}
	id := int64(created["id"].(float64))
	base := fmt.Sprintf("/api/admin/rounds/%d", id)
	round := func() map[string]any {
		_, list := c.do("GET", "/api/admin/rounds", nil)
		for _, r := range list["rounds"].([]any) {
			if r := r.(map[string]any); int64(r["id"].(float64)) == id {
				return r
			}
		}
		return nil
	}
	if r := round(); r["status"] != "running" {
		t.Fatalf("not started: %v", r)
	}
	c.do("POST", base+"/advance", map[string]any{"count": 5})
	if status, body := c.do("POST", base+"/finish", map[string]any{}); status != 200 {
		t.Fatalf("finish: %d %v", status, body)
	}
	if r := round(); r["status"] != "finished" || r["total_ticks"] != 5.0 {
		t.Fatalf("after finish: %v", r)
	}
	if status, body := c.do("POST", base+"/finish", map[string]any{}); status != 400 || body["error"] != "round_not_running" {
		t.Fatalf("finish twice: %d %v", status, body)
	}
	if status, _ := c.do("GET", fmt.Sprintf("/api/rounds/%d/results", id), nil); status != 200 {
		t.Fatalf("results: %d", status)
	}
	if status, _ := c.do("DELETE", base, map[string]any{}); status != 200 || round() != nil {
		t.Fatalf("delete: %d", status)
	}
	if status, _ := c.do("DELETE", base, map[string]any{}); status != 404 {
		t.Fatalf("delete twice: %d", status)
	}
	c.login("alice", false)
	if status, _ := c.do("DELETE", "/api/admin/rounds/1", map[string]any{}); status != 403 {
		t.Errorf("a player deleted a round: %d", status)
	}
}

func TestContractsCanBeNegotiatedOverTheAPI(t *testing.T) {
	c := newClient(t)
	c.login("alice", false)
	round := c.newRound()
	c.join(round, "Acme Memory", "fab_startup")
	c.login("bob", false)
	c.join(round, "Bobs Bits", "fab_startup")
	ctx := context.Background()
	game.StartRound(ctx, c.conn, round, time.Now())

	var alice int64
	for _, co := range c.view(round)["companies"].([]any) {
		if co.(map[string]any)["name"] == "Acme Memory" {
			alice = int64(co.(map[string]any)["id"].(float64))
		}
	}
	offer := map[string]any{"side": "buy", "to": alice, "item": engine.Wafer, "units_per_day": 5, "days": 3,
		"start_in_days": 0, "price": 2_000, "prepay_bps": 0, "penalty_per_unit": 500, "breach_after": 2, "exit_fee": 0,
		"message": strings.Repeat("Wafers, please. ", 10)}
	if status, body := c.act(round, "offer_contract", offer); status != 201 {
		t.Fatalf("offer: %d %v", status, body)
	}
	if _, _, err := game.RunTick(ctx, c.conn, round, time.Now(), -1); err != nil {
		t.Fatal(err)
	}
	offers := c.view(round)["offers"].([]any)
	if len(offers) != 1 {
		t.Fatalf("offers %v", offers)
	}
	id := offers[0].(map[string]any)["id"]
	if status, body := c.act(round, "withdraw_offer", map[string]any{"offer_id": id}); status != 201 {
		t.Fatalf("withdraw: %d %v", status, body)
	}
	for _, kind := range []string{"accept_offer", "reject_offer"} {
		if status, body := c.act(round, kind, map[string]any{"offer_id": id}); status != 201 {
			t.Errorf("%s: %d %v", kind, status, body)
		}
	}
	if status, body := c.act(round, "cancel_contract", map[string]any{"contract_id": 1}); status != 201 {
		t.Errorf("cancel: %d %v", status, body)
	}
}

func TestAdminPutsLLMCompaniesOnBackends(t *testing.T) {
	c := newClient(t)
	c.server.Settings.LLM = config.LLM{Model: "small", Backends: map[string]config.LLM{"big": {Model: "large"}}}
	c.login("root", true)
	round := c.newRound()
	players := fmt.Sprintf("/api/admin/rounds/%d/llm-players", round)
	if status, body := c.do("POST", players, map[string]any{"archetype": "fab_startup", "style": "hbm", "model": "big"}); status != 201 {
		t.Fatalf("add on big: %d %v", status, body)
	}
	if status, _ := c.do("POST", players, map[string]any{"archetype": "fab_startup", "style": "hbm", "model": "huge"}); status != 400 {
		t.Fatalf("unknown backend accepted: %d", status)
	}
	c.do("POST", fmt.Sprintf("/api/admin/rounds/%d/npcs", round), map[string]any{"persona": "lithic"})
	c.do("POST", fmt.Sprintf("/api/admin/rounds/%d/bots", round), map[string]any{"strategy": "trader"})

	status, list := c.do("GET", fmt.Sprintf("/api/admin/rounds/%d/llm-models", round), nil)
	companies, _ := list["companies"].([]any)
	if status != 200 || len(companies) != 2 || len(list["backends"].([]any)) != 2 {
		t.Fatalf("models: %d %v", status, list)
	}
	player, npcCompany := companies[0].(map[string]any), companies[1].(map[string]any)
	if player["backend"] != "big" || npcCompany["backend"] != "" || npcCompany["npc"] != true {
		t.Fatalf("companies %v", companies)
	}

	set := func(company any, backend string) int {
		status, _ := c.do("PUT", fmt.Sprintf("/api/admin/rounds/%d/llm-models/%v", round, company), map[string]any{"backend": backend})
		return status
	}
	if set(npcCompany["id"], "big") != 200 || set(player["id"], "") != 200 {
		t.Fatal("switching backends failed")
	}
	_, list = c.do("GET", fmt.Sprintf("/api/admin/rounds/%d/llm-models", round), nil)
	companies = list["companies"].([]any)
	if companies[0].(map[string]any)["backend"] != "" || companies[1].(map[string]any)["backend"] != "big" {
		t.Fatalf("after switching %v", companies)
	}
	if set(npcCompany["id"], "huge") != 400 {
		t.Error("an unknown backend was set")
	}
}

func TestAssemblyLinesCanBeBuiltOverTheAPI(t *testing.T) {
	c := newClient(t)
	c.login("root", true)
	round := c.newRound()
	c.join(round, "Root Modules", "module_assembler")
	if status, body := c.do("POST", fmt.Sprintf("/api/admin/rounds/%d/start", round), map[string]any{}); status != 200 {
		t.Fatalf("start: %d %v", status, body)
	}
	if status, body := c.act(round, "build", map[string]any{"kind": "assembly_line", "product": "rdimm"}); status != 200 && status != 201 {
		t.Fatalf("build: %d %v", status, body)
	}
	view := c.view(round)
	for _, b := range view["buildings"].([]any) {
		if b := b.(map[string]any); b["kind"] == "assembly_line" && b["id"] != view["buildings"].([]any)[3].(map[string]any)["id"] {
			if b["setting"] != "rdimm" {
				t.Fatalf("line %v", b)
			}
			return
		}
	}
	t.Fatalf("no assembly line in %v", view["buildings"])
}

func TestDataCentersStartWithAHall(t *testing.T) {
	c := newClient(t)
	c.login("root", true)
	round := c.newRound()
	c.join(round, "Root Compute", "data_center")
	if status, body := c.do("POST", fmt.Sprintf("/api/admin/rounds/%d/start", round), map[string]any{}); status != 200 {
		t.Fatalf("start: %d %v", status, body)
	}
	view := c.view(round)
	var hall map[string]any
	for _, b := range view["buildings"].([]any) {
		if b := b.(map[string]any); b["kind"] == "data_hall" {
			hall = b
		}
	}
	if hall == nil || hall["slots"] != 50.0 || hall["compute_per_day"] != 180.0 {
		t.Fatalf("hall %v", hall)
	}
	items := view["rules"].(map[string]any)["contract_items"].([]any)
	if items[len(items)-1] != engine.Compute {
		t.Errorf("contract items %v", items)
	}
	status, body := c.act(round, "install", map[string]any{"building_id": hall["id"], "item": "module:rdimm", "amount": 1})
	if status != 201 {
		t.Errorf("install was not queued: %d %v", status, body)
	}
}

func TestACampaignMakesTheNews(t *testing.T) {
	c := newClient(t)
	c.login("root", true)
	round := c.newRound()
	c.join(round, "Root Silicon", "fab_startup")
	if status, body := c.do("POST", fmt.Sprintf("/api/admin/rounds/%d/start", round), map[string]any{}); status != 200 {
		t.Fatalf("start: %d %v", status, body)
	}
	if status, body := c.act(round, "campaign", map[string]any{"item": "module:hbm_stack"}); status != 201 {
		t.Fatalf("campaign: %d %v", status, body)
	}
	view := c.view(round)
	news := view["news"].([]any)
	if len(news) != 1 || news[0].(map[string]any)["kind"] != "campaign_started" {
		t.Fatalf("news %v", news)
	}
	for _, e := range view["events"].([]any) {
		if e.(map[string]any)["kind"] == "campaign_started" {
			t.Error("the company's log repeats the news")
		}
	}
	running := 0
	for _, k := range view["campaigns"].([]any) {
		if k.(map[string]any)["end_tick"] != nil {
			running++
		}
	}
	if running != 1 {
		t.Errorf("campaigns %v", view["campaigns"])
	}
}
