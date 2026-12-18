package game_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/praetorianer777/bitfamine/internal/auth"
	"github.com/praetorianer777/bitfamine/internal/db"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
)

var (
	ctx = context.Background()
	t0  = time.Unix(1_700_000_000, 0)
)

const tick = 15 * time.Minute

func at(ticks int64) time.Time { return t0.Add(time.Duration(ticks) * tick) }

func open(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "game.sqlite3")
	conn, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if _, err := db.Migrate(ctx, conn); err != nil {
		t.Fatal(err)
	}
	return conn, path
}

func account(t *testing.T, conn *sql.DB, login string) int64 {
	t.Helper()
	token, err := auth.CreateInvite(ctx, conn, auth.InviteOptions{}, t0)
	if err != nil {
		t.Fatal(err)
	}
	a, err := auth.RedeemInvite(ctx, conn, token, login, "correct horse battery", t0)
	if err != nil {
		t.Fatal(err)
	}
	return a.ID
}

func newRound(t *testing.T, conn *sql.DB) int64 {
	t.Helper()
	id, err := game.CreateRound(ctx, conn, "Test", 15, 2, "fixed", t0)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// started is a running round with Alice (company 1) and Bob (company 2).
func started(t *testing.T, conn *sql.DB) int64 {
	t.Helper()
	id := newRound(t, conn)
	for _, p := range []struct{ login, company, archetype string }{
		{"alice", "Alice Fabs", "fab_startup"}, {"bob", "Bob Brokerage", "broker"},
	} {
		if _, err := game.JoinRound(ctx, conn, id, account(t, conn, p.login), p.company, p.archetype, t0); err != nil {
			t.Fatal(err)
		}
	}
	if err := game.StartRound(ctx, conn, id, t0); err != nil {
		t.Fatal(err)
	}
	return id
}

func code(err error) string {
	var e *game.Error
	if errors.As(err, &e) {
		return e.Code
	}
	if err != nil {
		return "unexpected: " + err.Error()
	}
	return ""
}

func mustRound(t *testing.T, conn *sql.DB, id int64) *game.Round {
	t.Helper()
	r, err := game.GetRound(ctx, conn, id)
	if err != nil || r == nil {
		t.Fatalf("round %d: %v", id, err)
	}
	return r
}

func dueTicks(t *testing.T, conn *sql.DB, now time.Time, limit int) int {
	t.Helper()
	ran, err := game.RunDueTicks(ctx, conn, now, limit)
	if err != nil {
		t.Fatal(err)
	}
	return ran
}

func TestCreateRoundValidates(t *testing.T) {
	conn, _ := open(t)
	cases := []struct {
		name        string
		tickMinutes int64
		days        int64
		code        string
	}{
		{"x", 7, 1, "invalid_tick_minutes"},
		{"x", 0, 1, "invalid_tick_minutes"},
		{"x", 15, 0, "invalid_days"},
		{"  ", 15, 1, "invalid_round_name"},
	}
	for _, c := range cases {
		_, err := game.CreateRound(ctx, conn, c.name, c.tickMinutes, c.days, "", t0)
		if code(err) != c.code {
			t.Errorf("%+v: got %v", c, err)
		}
	}
}

func TestJoinRules(t *testing.T) {
	conn, _ := open(t)
	id := newRound(t, conn)
	alice := account(t, conn, "alice")
	company, err := game.JoinRound(ctx, conn, id, alice, "Alice Fabs", "fab_startup", t0)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := game.CompanyForAccount(ctx, conn, id, alice); got != company {
		t.Fatalf("company %d, want %d", got, company)
	}
	bob := account(t, conn, "bob")
	cases := []struct {
		account         int64
		name, archetype string
		code            string
	}{
		{alice, "Second", "broker", "already_joined"},
		{bob, "alice fabs", "broker", "company_name_taken"},
		{bob, "Bob Inc", "wizard", "invalid_archetype"},
		{bob, "B", "broker", "invalid_company_name"},
	}
	for _, c := range cases {
		_, err := game.JoinRound(ctx, conn, id, c.account, c.name, c.archetype, t0)
		if code(err) != c.code {
			t.Errorf("%s: got %v, want %s", c.name, err, c.code)
		}
	}
	game.StartRound(ctx, conn, id, t0)
	_, err = game.JoinRound(ctx, conn, id, bob, "Bob Inc", "broker", t0)
	if code(err) != "round_not_open" {
		t.Fatalf("join after start: %v", err)
	}
}

func TestRoundIsLimitedToMaxPlayers(t *testing.T) {
	conn, _ := open(t)
	id := newRound(t, conn)
	for i := range game.MaxPlayers {
		login := "player" + string(rune('a'+i))
		if _, err := game.JoinRound(ctx, conn, id, account(t, conn, login), "Co "+login, "broker", t0); err != nil {
			t.Fatal(err)
		}
	}
	_, err := game.JoinRound(ctx, conn, id, account(t, conn, "late"), "Late Co", "broker", t0)
	if code(err) != "round_full" {
		t.Fatalf("got %v", err)
	}
}

func TestTickAppliesActionsAndStoresEvents(t *testing.T) {
	conn, _ := open(t)
	id := started(t, conn)
	game.SubmitAction(ctx, conn, id, 1, "build", engine.Params{"kind": "fab"}, t0)
	game.SubmitAction(ctx, conn, id, 2, "hire", engine.Params{"count": 999}, t0)
	tickNo, ran, err := game.RunTick(ctx, conn, id, at(1), -1)
	if err != nil || !ran || tickNo != 1 {
		t.Fatalf("tick %d ran %v err %v", tickNo, ran, err)
	}
	state, err := game.LoadState(ctx, conn, id, -1)
	if err != nil {
		t.Fatal(err)
	}
	if state.Tick != 1 || !slices.ContainsFunc(state.Company(1).Buildings, func(b engine.Building) bool { return b.Kind == "fab" }) {
		t.Fatalf("state %+v", state.Company(1).Buildings)
	}
	if pending, _ := game.PendingActions(ctx, conn, id, 1); len(pending) != 0 {
		t.Fatalf("pending %v", pending)
	}
	feed := func(company int64) []string {
		events, err := game.EventsFor(ctx, conn, id, company, true, 50)
		if err != nil {
			t.Fatal(err)
		}
		var kinds []string
		for _, e := range events {
			kinds = append(kinds, e.Kind)
		}
		return kinds
	}
	alice, bob := feed(1), feed(2)
	if !slices.Contains(alice, "build_done") || slices.Contains(bob, "build_done") {
		t.Errorf("alice %v bob %v", alice, bob)
	}
	if !slices.Contains(bob, "action_rejected") || slices.Contains(alice, "action_rejected") {
		t.Errorf("alice %v bob %v", alice, bob)
	}
}

func TestSubmitActionValidation(t *testing.T) {
	conn, _ := open(t)
	id := started(t, conn)
	if _, err := game.SubmitAction(ctx, conn, id, 1, "rm -rf", nil, t0); code(err) != "unknown_action" {
		t.Errorf("unknown kind: %v", err)
	}
	big := engine.Params{"kind": string(make([]byte, 5_000))}
	if _, err := game.SubmitAction(ctx, conn, id, 1, "build", big, t0); code(err) != "params_too_large" {
		t.Errorf("large params: %v", err)
	}
	for range game.MaxPendingActions {
		if _, err := game.SubmitAction(ctx, conn, id, 1, "hire", engine.Params{"count": 1}, t0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := game.SubmitAction(ctx, conn, id, 1, "hire", engine.Params{"count": 1}, t0); code(err) != "too_many_pending" {
		t.Errorf("queue limit: %v", err)
	}
}

func TestWithdrawAction(t *testing.T) {
	conn, _ := open(t)
	id := started(t, conn)
	action, _ := game.SubmitAction(ctx, conn, id, 1, "hire", engine.Params{"count": 1}, t0)
	if err := game.WithdrawAction(ctx, conn, id, 2, action); code(err) != "not_found" {
		t.Fatalf("foreign withdraw: %v", err)
	}
	if err := game.WithdrawAction(ctx, conn, id, 1, action); err != nil {
		t.Fatal(err)
	}
	if pending, _ := game.PendingActions(ctx, conn, id, 1); len(pending) != 0 {
		t.Fatalf("pending %v", pending)
	}
}

func TestSchedulerCatchesUpByWallClock(t *testing.T) {
	conn, _ := open(t)
	id := started(t, conn)
	if ran := dueTicks(t, conn, at(10).Add(30*time.Second), game.MaxCatchUpTicks); ran != 10 {
		t.Fatalf("ran %d", ran)
	}
	if ran := dueTicks(t, conn, at(10).Add(time.Minute), game.MaxCatchUpTicks); ran != 0 {
		t.Fatalf("ran %d again", ran)
	}
	if ran := dueTicks(t, conn, at(500), 5); ran != 5 {
		t.Fatalf("limited catch-up ran %d", ran)
	}
	if r := mustRound(t, conn, id); r.CurrentTick != 15 {
		t.Fatalf("tick %d", r.CurrentTick)
	}
}

func TestRoundFinishes(t *testing.T) {
	conn, _ := open(t)
	id := started(t, conn)
	total := mustRound(t, conn, id).TotalTicks
	for dueTicks(t, conn, at(10*total), game.MaxCatchUpTicks) > 0 {
	}
	r := mustRound(t, conn, id)
	if r.Status != "finished" || r.CurrentTick != total {
		t.Fatalf("status %s tick %d", r.Status, r.CurrentTick)
	}
	if _, _, err := game.RunTick(ctx, conn, id, at(20*total), -1); code(err) != "round_not_running" {
		t.Fatalf("tick after finish: %v", err)
	}
}

func TestPauseDoesNotCauseCatchUp(t *testing.T) {
	conn, _ := open(t)
	id := started(t, conn)
	dueTicks(t, conn, at(4), game.MaxCatchUpTicks)
	if err := game.SetPaused(ctx, conn, id, true, at(4)); err != nil {
		t.Fatal(err)
	}
	if ran := dueTicks(t, conn, at(100), game.MaxCatchUpTicks); ran != 0 {
		t.Fatalf("paused round ran %d", ran)
	}
	if err := game.SetPaused(ctx, conn, id, false, at(100)); err != nil {
		t.Fatal(err)
	}
	if ran := dueTicks(t, conn, at(101), game.MaxCatchUpTicks); ran != 1 {
		t.Fatalf("resumed round ran %d", ran)
	}
}

func TestReplayReproducesStoredState(t *testing.T) {
	conn, _ := open(t)
	id := started(t, conn)
	game.SubmitAction(ctx, conn, id, 1, "build", engine.Params{"kind": "fab"}, t0)
	game.SubmitAction(ctx, conn, id, 2, "place_order", engine.Params{
		"item": engine.Wafer, "side": "buy", "price": 2_500, "amount": 10}, t0)
	dueTicks(t, conn, at(5), game.MaxCatchUpTicks)
	game.SubmitAction(ctx, conn, id, 1, "hire", engine.Params{"count": 2}, t0)
	dueTicks(t, conn, at(120), 1_000)

	replayed, err := game.Replay(ctx, conn, id)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := game.LoadState(ctx, conn, id, -1)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(replayed)
	b, _ := json.Marshal(stored)
	if string(a) != string(b) {
		t.Fatalf("replay differs:\n%s\n%s", a, b)
	}
	if stored.Tick != 120 || stored.Company(2).Amount(engine.Wafer) != 10 {
		t.Fatalf("tick %d wafers %d", stored.Tick, stored.Company(2).Amount(engine.Wafer))
	}
}

func TestConcurrentTicksNeverDoubleApply(t *testing.T) {
	conn, path := open(t)
	id := started(t, conn)
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			own, err := db.Open(path)
			if err != nil {
				errs <- err
				return
			}
			defer own.Close()
			if _, err := game.RunDueTicks(ctx, own, at(20), game.MaxCatchUpTicks); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if r := mustRound(t, conn, id); r.CurrentTick != 20 {
		t.Fatalf("tick %d", r.CurrentTick)
	}
	rows, err := conn.Query("SELECT tick FROM world_state WHERE round_id = ? ORDER BY tick", id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ticks []int64
	for rows.Next() {
		var n int64
		rows.Scan(&n)
		ticks = append(ticks, n)
	}
	for i, n := range ticks {
		if n != int64(i) {
			t.Fatalf("snapshots %v", ticks)
		}
	}
	if len(ticks) != 21 {
		t.Fatalf("%d snapshots", len(ticks))
	}
}

func TestAdvanceRoundRebasesTheClock(t *testing.T) {
	conn, _ := open(t)
	id := started(t, conn)
	tickNo, err := game.AdvanceRound(ctx, conn, id, 30, at(2))
	if err != nil || tickNo != 30 {
		t.Fatalf("tick %d, %v", tickNo, err)
	}
	if ran := dueTicks(t, conn, at(2).Add(tick/2), game.MaxCatchUpTicks); ran != 0 {
		t.Fatalf("clock ran %d right after advancing", ran)
	}
	if ran := dueTicks(t, conn, at(3), game.MaxCatchUpTicks); ran != 1 {
		t.Fatalf("clock ran %d one tick later", ran)
	}
}

func TestBotsPlayThroughTheActionQueue(t *testing.T) {
	conn, _ := open(t)
	id := newRound(t, conn)
	if _, err := game.AddBot(ctx, conn, id, "", "chess", t0); code(err) != "invalid_strategy" {
		t.Fatalf("unknown strategy: %v", err)
	}
	human, err := game.JoinRound(ctx, conn, id, account(t, conn, "alice"), "Alice Chips", "broker", t0)
	if err != nil {
		t.Fatal(err)
	}
	foundry, err := game.AddBot(ctx, conn, id, "", "foundry", t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := game.AddBot(ctx, conn, id, "Alice chips", "trader", t0); code(err) != "company_name_taken" {
		t.Fatalf("duplicate name: %v", err)
	}
	if n, err := game.CountCompanies(ctx, conn, id); err != nil || n != 2 {
		t.Fatalf("companies %d, %v", n, err)
	}
	if err := game.StartRound(ctx, conn, id, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := game.AddBot(ctx, conn, id, "", "trader", t0); code(err) != "round_not_open" {
		t.Fatalf("bot after start: %v", err)
	}
	dueTicks(t, conn, at(200), 1_000)

	state, err := game.LoadState(ctx, conn, id, -1)
	if err != nil {
		t.Fatal(err)
	}
	bot := state.Company(foundry)
	if bot.Name != "foundry bot 2" || bot.Strategy != "foundry" {
		t.Fatalf("bot company %q plays %q", bot.Name, bot.Strategy)
	}
	if len(bot.Buildings) <= len(engine.StartBuildings) || len(state.Company(human).Buildings) != len(engine.StartBuildings) {
		t.Fatalf("buildings: bot %d, human %d", len(bot.Buildings), len(state.Company(human).Buildings))
	}
	var stored int
	if err := conn.QueryRow("SELECT COUNT(*) FROM game_action WHERE company_id = ? AND applied_tick IS NOT NULL",
		foundry).Scan(&stored); err != nil || stored == 0 {
		t.Fatalf("stored bot actions %d, %v", stored, err)
	}
	replayed, err := game.Replay(ctx, conn, id)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(replayed)
	b, _ := json.Marshal(state)
	if string(a) != string(b) {
		t.Fatal("the replay differs from the stored state")
	}
}
