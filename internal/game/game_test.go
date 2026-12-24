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
	game.SubmitAction(ctx, conn, id, 2, "buy_shares", engine.Params{"target_id": 1, "shares": 1}, t0)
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
	if _, err := game.SubmitAction(ctx, conn, id, 1, "hire", engine.Params{"count": 999}, t0); code(err) != "invalid_count" {
		t.Errorf("instant refusal: %v", err)
	}
	for range game.MaxPendingActions {
		if _, err := game.SubmitAction(ctx, conn, id, 1, "withdraw_offer", engine.Params{"offer_id": 1}, t0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := game.SubmitAction(ctx, conn, id, 1, "withdraw_offer", engine.Params{"offer_id": 1}, t0); code(err) != "too_many_pending" {
		t.Errorf("queue limit: %v", err)
	}
	if _, err := game.SubmitAction(ctx, conn, id, 1, "hire", engine.Params{"count": 1}, t0); err != nil {
		t.Errorf("instant actions do not wait in the queue: %v", err)
	}
}

func TestWithdrawAction(t *testing.T) {
	conn, _ := open(t)
	id := started(t, conn)
	action, _ := game.SubmitAction(ctx, conn, id, 1, "withdraw_offer", engine.Params{"offer_id": 1}, t0)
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
	if len(bot.Buildings) <= len(engine.StartKits["fab_startup"]) || len(state.Company(human).Buildings) != len(engine.StartKits[state.Company(human).Archetype]) {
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

func building(t *testing.T, w *engine.World, company int64, kind string) *engine.Building {
	t.Helper()
	c := w.Company(company)
	for i := len(c.Buildings) - 1; i >= 0; i-- {
		if c.Buildings[i].Kind == kind {
			return &c.Buildings[i]
		}
	}
	t.Fatalf("company %d has no %s", company, kind)
	return nil
}

func current(t *testing.T, conn *sql.DB, id int64) *engine.World {
	t.Helper()
	w, err := game.State(ctx, conn, mustRound(t, conn, id))
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func submit(t *testing.T, conn *sql.DB, id, company int64, kind string, params engine.Params, now time.Time) {
	t.Helper()
	if _, err := game.SubmitAction(ctx, conn, id, company, kind, params, now); err != nil {
		t.Fatalf("%s: %v", kind, err)
	}
}

func TestInstantActionsApplyAtTheirSecondAndReplay(t *testing.T) {
	conn, _ := open(t)
	id := started(t, conn)
	submit(t, conn, id, 1, "build", engine.Params{"kind": "fab"}, t0.Add(100*time.Second))
	w := current(t, conn, id)
	fab := building(t, w, 1, "fab")
	if !fab.Constructing || fab.StartedAt != 100 || fab.ReadyAt != 3700 || w.Tick != 0 {
		t.Fatalf("fab %+v at tick %d", fab, w.Tick)
	}
	if pending, _ := game.PendingActions(ctx, conn, id, 1); len(pending) != 0 {
		t.Fatalf("an instant action waits: %v", pending)
	}
	submit(t, conn, id, 1, "build", engine.Params{"kind": "warehouse"}, t0.Add(200*time.Second))
	submit(t, conn, id, 1, "build", engine.Params{"kind": "office"}, t0.Add(300*time.Second))
	if q := current(t, conn, id).Company(1).Queue; len(q) != 1 || q[0].Kind != "office" {
		t.Fatalf("queue %+v", q)
	}

	dueTicks(t, conn, at(1), game.MaxCatchUpTicks)
	if office := building(t, current(t, conn, id), 1, "office"); office.StartedAt != 800 {
		t.Fatalf("office %+v, want it started when the warehouse finished", office)
	}
	before := current(t, conn, id).Company(1).Capital
	submit(t, conn, id, 1, "cancel_construction", engine.Params{"building_id": fab.ID}, at(1).Add(5*time.Minute))
	refund := engine.LevelCost("fab", 1, "fab_startup") * engine.CancelRefundPercent / 100
	if got := current(t, conn, id).Company(1).Capital; got != before+refund {
		t.Fatalf("capital %d, want %d", got, before+refund)
	}
	submit(t, conn, id, 2, "hire", engine.Params{"count": 1}, at(2).Add(30*time.Second))
	if r := mustRound(t, conn, id); r.CurrentTick != 2 {
		t.Fatalf("the overdue tick did not run first: tick %d", r.CurrentTick)
	}
	var tick, second int64
	if err := conn.QueryRow(`SELECT applied_tick, at FROM game_action WHERE company_id = 2 AND kind = 'hire'`).
		Scan(&tick, &second); err != nil || tick != 2 || second != 2*900+30 {
		t.Fatalf("stored hire at tick %d second %d: %v", tick, second, err)
	}

	submit(t, conn, id, 2, "build", engine.Params{"kind": "warehouse"}, at(2).Add(time.Minute))
	live, err := game.LiveState(ctx, conn, mustRound(t, conn, id), at(2).Add(12*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if building(t, live, 2, "warehouse").Constructing || !building(t, current(t, conn, id), 2, "warehouse").Constructing {
		t.Fatal("the live state does not show the finished warehouse, or the stored one already does")
	}

	dueTicks(t, conn, at(40), game.MaxCatchUpTicks)
	replayed, err := game.Replay(ctx, conn, id)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(replayed)
	b, _ := json.Marshal(current(t, conn, id))
	if string(a) != string(b) {
		t.Fatalf("replay differs:\n%s\n%s", a, b)
	}
}

func TestInstantActionsNeedARunningRound(t *testing.T) {
	conn, _ := open(t)
	id := started(t, conn)
	game.SetPaused(ctx, conn, id, true, t0)
	if _, err := game.SubmitAction(ctx, conn, id, 1, "hire", engine.Params{"count": 1}, t0); code(err) != "round_not_running" {
		t.Fatalf("hire in a paused round: %v", err)
	}
}

func TestRoundSpeed(t *testing.T) {
	conn, _ := open(t)
	if _, err := game.CreateRoundWithSpeed(ctx, conn, "Fast", 15, 2, 3, "", t0); code(err) != "invalid_speed" {
		t.Fatalf("speed 3: %v", err)
	}
	id, err := game.CreateRoundWithSpeed(ctx, conn, "Fast", 15, 2, 10, "", t0)
	if err != nil {
		t.Fatal(err)
	}
	game.JoinRound(ctx, conn, id, account(t, conn, "alice"), "Alice Fabs", "fab_startup", t0)
	game.StartRound(ctx, conn, id, t0)
	submit(t, conn, id, 1, "build", engine.Params{"kind": "fab"}, t0)
	if r, fab := mustRound(t, conn, id), building(t, current(t, conn, id), 1, "fab"); r.Speed != 10 || fab.ReadyAt != 360 {
		t.Fatalf("speed %d, fab ready at %d", r.Speed, fab.ReadyAt)
	}
}

func TestRollBackUndoesTheLastTick(t *testing.T) {
	conn, _ := open(t)
	id := newRound(t, conn)
	if _, err := game.JoinRound(ctx, conn, id, account(t, conn, "alice"), "Alice Fabs", "fab_startup", t0); err != nil {
		t.Fatal(err)
	}
	if _, err := game.AddBot(ctx, conn, id, "", "integrated", t0); err != nil {
		t.Fatal(err)
	}
	if err := game.StartRound(ctx, conn, id, t0); err != nil {
		t.Fatal(err)
	}
	dueTicks(t, conn, at(3), game.MaxCatchUpTicks)
	if _, err := game.RollBack(ctx, conn, id); !game.IsRefusal(err) {
		t.Fatalf("rolled back a running round: %v", err)
	}
	if _, err := game.SubmitAction(ctx, conn, id, 1, "place_order", engine.Params{
		"item": engine.Wafer, "side": "buy", "price": 2_500, "amount": 10}, at(3)); err != nil {
		t.Fatal(err)
	}
	dueTicks(t, conn, at(4), game.MaxCatchUpTicks)
	before, _ := game.LoadState(ctx, conn, id, 4)
	events, _ := game.EventsFor(ctx, conn, id, 1, true, 1_000)
	if err := game.SetPaused(ctx, conn, id, true, at(4)); err != nil {
		t.Fatal(err)
	}
	tick, err := game.RollBack(ctx, conn, id)
	if err != nil || tick != 3 {
		t.Fatalf("roll back: tick %d, %v", tick, err)
	}
	if pending, _ := game.PendingActions(ctx, conn, id, 1); len(pending) != 1 {
		t.Fatalf("pending after the roll back: %v", pending)
	}
	if after, _ := game.EventsFor(ctx, conn, id, 1, true, 1_000); len(after) >= len(events) {
		t.Errorf("events %d before, %d after", len(events), len(after))
	}
	if err := game.SetPaused(ctx, conn, id, false, at(4)); err != nil {
		t.Fatal(err)
	}
	// Resuming restarts the clock at the current tick, so tick 4 is due one
	// tick later.
	dueTicks(t, conn, at(5), game.MaxCatchUpTicks)
	again, _ := game.LoadState(ctx, conn, id, 4)
	a, _ := json.Marshal(before)
	b, _ := json.Marshal(again)
	if string(a) != string(b) {
		t.Errorf("tick 4 differs after the roll back:\n%s\n%s", a, b)
	}
	replayed, err := game.Replay(ctx, conn, id)
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := json.Marshal(replayed); string(c) != string(b) {
		t.Error("the replay differs from the stored state")
	}
}

func TestNegotiationsCollectThreadsWithMessages(t *testing.T) {
	conn, _ := open(t)
	id := started(t, conn)
	step := int64(1)
	dueTicks(t, conn, at(step), game.MaxCatchUpTicks)
	offer := func(from, to int64, price int64, message string, replyTo int64) {
		t.Helper()
		p := engine.Params{"to": to, "side": "sell", "item": engine.Wafer, "units_per_day": 10, "days": 3,
			"start_in_days": 0, "price": price, "prepay_bps": 0, "penalty_per_unit": 0, "breach_after": 2,
			"exit_fee": 0, "message": message}
		if from == 2 {
			p["side"] = "buy"
		}
		if replyTo > 0 {
			p["reply_to"] = replyTo
		}
		if _, err := game.SubmitAction(ctx, conn, id, from, "offer_contract", p, at(step)); err != nil {
			t.Fatal(err)
		}
		step++
		dueTicks(t, conn, at(step), game.MaxCatchUpTicks)
	}
	offer(1, 2, 2_200, "Fresh wafers, first come first served.", 0)
	offer(2, 1, 2_000, "", 0)
	w, _ := game.LoadState(ctx, conn, id, -1)
	first := w.Offers[0].ID
	offer(2, 1, 2_100, "Meet me halfway.", first)
	w, _ = game.LoadState(ctx, conn, id, -1)
	counter := w.Offers[len(w.Offers)-1].ID
	if _, err := game.SubmitAction(ctx, conn, id, 1, "accept_offer", engine.Params{"offer_id": counter}, at(step)); err != nil {
		t.Fatal(err)
	}
	dueTicks(t, conn, at(step+1), game.MaxCatchUpTicks)
	threads, err := game.Negotiations(ctx, conn, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(threads) != 1 || len(threads[0].Offers) != 2 || threads[0].Outcome != "accepted" ||
		threads[0].Offers[1].Message != "Meet me halfway." || threads[0].Offers[1].From != 2 {
		t.Fatalf("threads %+v", threads)
	}
}

func TestFillsDoNotDrownTheFeed(t *testing.T) {
	conn, _ := open(t)
	id := started(t, conn)
	insert := func(kind string) {
		if _, err := conn.ExecContext(ctx, `INSERT INTO game_event (round_id, tick, kind, company_id, payload_json, public)
			VALUES (?, 1, ?, 1, '{}', 0)`, id, kind); err != nil {
			t.Fatal(err)
		}
	}
	insert("action_rejected")
	for range 100 {
		insert("order_filled")
	}
	events, err := game.EventsFor(ctx, conn, id, 1, false, 20)
	if err != nil {
		t.Fatal(err)
	}
	fills := 0
	for _, e := range events {
		if e.Kind == "order_filled" {
			fills++
		}
	}
	if fills != 10 || !slices.ContainsFunc(events, func(e game.StoredEvent) bool { return e.Kind == "action_rejected" }) {
		t.Errorf("%d fills among %d events", fills, len(events))
	}
}
