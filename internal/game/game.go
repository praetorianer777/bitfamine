// Package game keeps rounds in the database: creating and joining them, queueing
// actions and running ticks.
//
// The world state is stored as one JSON snapshot per tick. Together with the
// applied actions this makes every tick replayable from the tick-0 snapshot, which
// is why companies can only be founded while a round is still open (at tick 0).
//
// Most of a player's actions are instant (engine.IsInstant): they apply when
// given, at that second of round time, and are stored with that time and the
// tick of the state they applied to. The round's current state is therefore
// the snapshot of its current tick plus the instant actions stored for that
// tick, applied in order; a tick and a replay apply them the same way.
package game

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/praetorianer777/bitfamine/internal/bot"
	"github.com/praetorianer777/bitfamine/internal/db"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/jobs"
)

const (
	MaxPlayers        = 10
	MaxPendingActions = 20
	MaxParamsBytes    = 2_000
	MaxCatchUpTicks   = 96
)

// Error is a refusal the player or admin can act on; Code is machine-readable.
type Error struct{ Code string }

func (e *Error) Error() string       { return e.Code }
func (e *Error) RefusalCode() string { return e.Code }

func refuse(code string) error { return &Error{Code: code} }

func IsRefusal(err error) bool {
	var e *Error
	return errors.As(err, &e)
}

type Round struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Seed        string `json:"-"`
	TickMinutes int64  `json:"tick_minutes"`
	TotalTicks  int64  `json:"total_ticks"`
	Status      string `json:"status"`
	CurrentTick int64  `json:"current_tick"`
	StartedAt   *int64 `json:"started_at"`
	CreatedAt   int64  `json:"created_at"`
	Speed       int64  `json:"speed"`
}

func (r *Round) TicksPerDay() int64 { return 24 * 60 / r.TickMinutes }

// DueTick is the tick the round should have reached at `now`, by wall-clock time.
func (r *Round) DueTick(now time.Time) int64 {
	if r.StartedAt == nil {
		return 0
	}
	elapsed := max(0, now.Unix()-*r.StartedAt) / (r.TickMinutes * 60)
	return min(r.TotalTicks, elapsed)
}

// NextTickAt is when the clock owes the next tick, for running rounds.
func (r *Round) NextTickAt() *int64 {
	if r.Status != "running" || r.StartedAt == nil {
		return nil
	}
	at := *r.StartedAt + (r.CurrentTick+1)*r.TickMinutes*60
	return &at
}

// Clock is the second of round time an instant action given at `now` takes
// effect at in state w. It never goes back before the state's time nor past
// the end of the running tick, which has not run yet.
func (r *Round) Clock(now time.Time, w *engine.World) int64 {
	at := w.Time
	if r.StartedAt != nil {
		at = max(at, now.Unix()-*r.StartedAt)
	}
	return min(at, (w.Tick+1)*w.TickSeconds())
}

const roundColumns = `id, name, seed, tick_minutes, total_ticks, status, current_tick,
	started_at, created_at, speed`

func scanRound(row interface{ Scan(...any) error }) (*Round, error) {
	var r Round
	err := row.Scan(&r.ID, &r.Name, &r.Seed, &r.TickMinutes, &r.TotalTicks, &r.Status,
		&r.CurrentTick, &r.StartedAt, &r.CreatedAt, &r.Speed)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// GetRound returns the round, or nil if there is none with that id.
func GetRound(ctx context.Context, q db.Querier, id int64) (*Round, error) {
	r, err := scanRound(q.QueryRowContext(ctx,
		"SELECT "+roundColumns+" FROM round WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

func ListRounds(ctx context.Context, q db.Querier) ([]Round, error) {
	rows, err := q.QueryContext(ctx, "SELECT "+roundColumns+" FROM round ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rounds := []Round{}
	for rows.Next() {
		r, err := scanRound(rows)
		if err != nil {
			return nil, err
		}
		rounds = append(rounds, *r)
	}
	return rounds, rows.Err()
}

// LoadState loads the snapshot of `tick`, or the latest one if tick is negative.
func LoadState(ctx context.Context, q db.Querier, roundID, tick int64) (*engine.World, error) {
	var data []byte
	var err error
	if tick < 0 {
		err = q.QueryRowContext(ctx, `SELECT state_json FROM world_state WHERE round_id = ?
			ORDER BY tick DESC LIMIT 1`, roundID).Scan(&data)
	} else {
		err = q.QueryRowContext(ctx,
			"SELECT state_json FROM world_state WHERE round_id = ? AND tick = ?",
			roundID, tick).Scan(&data)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, refuse("not_found")
	}
	if err != nil {
		return nil, err
	}
	var w engine.World
	if err := json.Unmarshal(data, &w); err != nil {
		return nil, fmt.Errorf("round %d tick %d: %w", roundID, tick, err)
	}
	return &w, nil
}

// saveState stores a snapshot. Only the tick-0 snapshot is ever rewritten (by
// players joining); a second write of any later tick means a tick ran twice, and
// the primary key makes that fail.
func saveState(ctx context.Context, tx *sql.Tx, roundID int64, w *engine.World, now time.Time, replace bool) error {
	data, err := json.Marshal(w)
	if err != nil {
		return err
	}
	verb := "INSERT"
	if replace {
		verb = "INSERT OR REPLACE"
	}
	_, err = tx.ExecContext(ctx, verb+` INTO world_state (round_id, tick, state_json, created_at)
		VALUES (?, ?, ?, ?)`, roundID, w.Tick, data, now.Unix())
	return err
}

func newSeed() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// CreateRound creates an open round at speed 1.
func CreateRound(ctx context.Context, conn *sql.DB, name string, tickMinutes, days int64, seed string, now time.Time) (int64, error) {
	return CreateRoundWithSpeed(ctx, conn, name, tickMinutes, days, 1, seed, now)
}

// CreateRoundWithSpeed creates an open round at one of engine.Speeds.
func CreateRoundWithSpeed(ctx context.Context, conn *sql.DB, name string, tickMinutes, days, speed int64, seed string, now time.Time) (int64, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 60 {
		return 0, refuse("invalid_round_name")
	}
	if tickMinutes < 1 || tickMinutes > 24*60 || (24*60)%tickMinutes != 0 {
		return 0, refuse("invalid_tick_minutes")
	}
	if days < 1 || days > 365 {
		return 0, refuse("invalid_days")
	}
	if !slices.Contains(engine.Speeds, speed) {
		return 0, refuse("invalid_speed")
	}
	if seed == "" {
		seed = newSeed()
	}
	ticksPerDay := 24 * 60 / tickMinutes
	var id int64
	err := db.Tx(ctx, conn, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO round (name, seed, tick_minutes, total_ticks, created_at, speed)
			VALUES (?, ?, ?, ?, ?, ?)`, name, seed, tickMinutes, days*ticksPerDay, now.Unix(), speed)
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		w := engine.NewWorld(seed, ticksPerDay)
		w.Interviewing = true
		w.Speed = speed
		return saveState(ctx, tx, id, w, now, false)
	})
	return id, err
}

// JoinRound founds the account's company in an open round and returns its id.
func JoinRound(ctx context.Context, conn *sql.DB, roundID, accountID int64, companyName, archetype string, now time.Time) (int64, error) {
	if !slices.Contains(engine.Archetypes, archetype) {
		return 0, refuse("invalid_archetype")
	}
	var companyID int64
	err := db.Tx(ctx, conn, func(tx *sql.Tx) error {
		if id, err := CompanyForAccount(ctx, tx, roundID, accountID); err != nil {
			return err
		} else if id != 0 {
			return refuse("already_joined")
		}
		var err error
		companyID, err = foundCompany(ctx, tx, roundID, companyName, archetype, "", "", now)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO player (round_id, account_id, company_id, joined_at)
			VALUES (?, ?, ?, ?)`, roundID, accountID, companyID, now.Unix())
		return err
	})
	return companyID, err
}

// AddBot founds a company in an open round that the bot strategy plays, and
// returns its id. An empty name becomes "<strategy> bot <company id>".
func AddBot(ctx context.Context, conn *sql.DB, roundID int64, companyName, strategy string, now time.Time) (int64, error) {
	s, ok := bot.Lookup(strategy)
	if !ok {
		return 0, refuse("invalid_strategy")
	}
	var companyID int64
	err := db.Tx(ctx, conn, func(tx *sql.Tx) error {
		name := companyName
		if strings.TrimSpace(name) == "" {
			n, err := CountCompanies(ctx, tx, roundID)
			if err != nil {
				return err
			}
			name = fmt.Sprintf("%s bot %d", strategy, n+1)
		}
		var err error
		companyID, err = foundCompany(ctx, tx, roundID, name, s.Archetype, strategy, "", now)
		return err
	})
	return companyID, err
}

func foundCompany(ctx context.Context, tx *sql.Tx, roundID int64, name, archetype, strategy, persona string, now time.Time) (int64, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 3 || n > 40 {
		return 0, refuse("invalid_company_name")
	}
	r, err := GetRound(ctx, tx, roundID)
	if err != nil {
		return 0, err
	}
	if r == nil || r.Status != "open" {
		return 0, refuse("round_not_open")
	}
	w, err := LoadState(ctx, tx, roundID, 0)
	if err != nil {
		return 0, err
	}
	players := 0
	for _, c := range w.Companies {
		if strings.EqualFold(c.Name, name) {
			return 0, refuse("company_name_taken")
		}
		if !c.IsNPC {
			players++
		}
	}
	if players >= MaxPlayers {
		return 0, refuse("round_full")
	}
	company, err := engine.FoundCompany(w, name, archetype, false)
	if err != nil {
		return 0, err
	}
	company.Strategy = strategy
	company.Persona = persona
	return company.ID, saveState(ctx, tx, roundID, w, now, true)
}

// LLMStrategy marks companies that the LLM plays like a person; package
// rival decides for them.
const LLMStrategy = bot.LLMStrategy

// PlayerTurnJob is the job kind of an LLM-played company's turn.
const PlayerTurnJob = "player_turn"

// AddLLMPlayer founds a company in an open round that the LLM plays with the
// given style, and returns its id. It competes and is ranked like a person.
// An empty name becomes "Qwen <n>".
func AddLLMPlayer(ctx context.Context, conn *sql.DB, roundID int64, companyName, archetype, style, model string, now time.Time) (int64, error) {
	if _, ok := bot.ForArchetype(archetype); !ok {
		return 0, refuse("invalid_archetype")
	}
	var companyID int64
	err := db.Tx(ctx, conn, func(tx *sql.Tx) error {
		name := companyName
		if strings.TrimSpace(name) == "" {
			n, err := CountCompanies(ctx, tx, roundID)
			if err != nil {
				return err
			}
			name = fmt.Sprintf("Qwen %d", n+1)
		}
		var err error
		companyID, err = foundCompany(ctx, tx, roundID, name, archetype, LLMStrategy, style, now)
		if err != nil || model == "" {
			return err
		}
		return SetLLMModel(ctx, tx, roundID, companyID, model)
	})
	return companyID, err
}

// NPC describes an NPC corporation to add to a round.
type NPC struct {
	Name      string
	Persona   string
	Capital   int64
	Inventory map[string]int64
	Economy   engine.NPCEconomy
}

// AddNPC adds an NPC corporation to an open round and returns its id. NPCs do
// not take a player's place.
func AddNPC(ctx context.Context, conn *sql.DB, roundID int64, npc NPC, now time.Time) (int64, error) {
	var companyID int64
	err := db.Tx(ctx, conn, func(tx *sql.Tx) error {
		r, err := GetRound(ctx, tx, roundID)
		if err != nil {
			return err
		}
		if r == nil || r.Status != "open" {
			return refuse("round_not_open")
		}
		w, err := LoadState(ctx, tx, roundID, 0)
		if err != nil {
			return err
		}
		for _, c := range w.Companies {
			if c.Persona == npc.Persona && c.IsNPC {
				return refuse("npc_already_added")
			}
			if strings.EqualFold(c.Name, npc.Name) {
				return refuse("company_name_taken")
			}
		}
		company := engine.FoundNPC(w, npc.Name, npc.Capital, npc.Inventory, npc.Economy)
		company.Persona = npc.Persona
		companyID = company.ID
		return saveState(ctx, tx, roundID, w, now, true)
	})
	return companyID, err
}

// NPCTurnsPerDay is how often each NPC corporation and each LLM-played
// company decides per game day.
const NPCTurnsPerDay = 6

// NPCTurnDue reports whether the NPC decides after the given tick. Turns are
// staggered by company id, so the NPCs do not all ask the LLM at once.
func NPCTurnDue(ticksPerDay, tick, companyID int64) bool {
	every := max(1, ticksPerDay/NPCTurnsPerDay)
	return (tick+companyID*every/4)%every == 0
}

// NPCTurnJob is the job kind of an NPC corporation's turn; package npc
// handles it.
const NPCTurnJob = "npc_turn"

// WorldEventJob picks the day's world event after midnight; package
// worldevent handles it. CourierJob writes the morning's Memory Courier
// about the day that ended, due by CourierHour; package courier handles it.
const (
	WorldEventJob = "world_event"
	CourierJob    = "courier"
	CourierHour   = 7
	// ChronicleJob writes the story of a round once it has finished;
	// package chronicle handles it.
	ChronicleJob = "chronicle"
	// AdvisorJob writes a human player's daily note; package advisor
	// handles it.
	AdvisorJob = "advisor"
	// PressJob rates a press release; package press handles it.
	PressJob = "press_rating"
	// VerdictJob hears a lawsuit; package court handles it.
	VerdictJob = "verdict"
	// QuestJob makes a human player a tailored offer; package quest
	// handles it.
	QuestJob = "quest"
	// InterviewQuestionsJob and InterviewRatingJob run the Courier's
	// interviews; package interview handles them.
	InterviewQuestionsJob = "interview_questions"
	InterviewRatingJob    = "interview_rating"
)

// OfferAnswerJob answers a contract offer to an NPC corporation or an LLM
// player; past OfferAnswerTicks the rule answers instead.
const (
	OfferAnswerJob   = "offer_answer"
	OfferAnswerTicks = 4
)

func enqueueOfferAnswers(ctx context.Context, tx *sql.Tx, roundID int64, w *engine.World, now time.Time) error {
	for _, o := range w.Offers {
		c := w.Company(o.To)
		if o.MadeTick != w.Tick || c == nil || !(c.IsNPC || c.Strategy == LLMStrategy) {
			continue
		}
		payload, err := json.Marshal(map[string]int64{"offer_id": o.ID})
		if err != nil {
			return err
		}
		if _, err := jobs.Enqueue(ctx, tx, jobs.Job{
			RoundID: roundID, Kind: OfferAnswerJob, SubjectID: o.To, Priority: jobs.High,
			Payload: payload, DeadlineTick: w.Tick + OfferAnswerTicks,
		}, now); err != nil {
			return err
		}
	}
	return nil
}

func enqueueLLMTurns(ctx context.Context, tx *sql.Tx, roundID int64, w *engine.World, now time.Time) error {
	if err := enqueueOfferAnswers(ctx, tx, roundID, w, now); err != nil {
		return err
	}
	if w.Tick > 0 && w.Tick%w.TicksPerDay == 0 {
		payload, err := json.Marshal(map[string]int64{"tick": w.Tick})
		if err != nil {
			return err
		}
		if _, err := jobs.Enqueue(ctx, tx, jobs.Job{RoundID: roundID, Kind: WorldEventJob, Priority: jobs.Medium,
			Payload: payload, DeadlineTick: w.Tick + max(1, w.TicksPerDay/8)}, now); err != nil {
			return err
		}
		if _, err := jobs.Enqueue(ctx, tx, jobs.Job{RoundID: roundID, Kind: CourierJob, Priority: jobs.Medium,
			Payload: payload, DeadlineTick: w.Tick + max(1, w.TicksPerDay*CourierHour/24)}, now); err != nil {
			return err
		}
		for _, c := range w.Companies {
			if c.IsNPC || c.Strategy != "" {
				continue
			}
			if _, err := jobs.Enqueue(ctx, tx, jobs.Job{RoundID: roundID, Kind: AdvisorJob, SubjectID: c.ID,
				Priority: jobs.Low, Payload: payload, DeadlineTick: w.Tick + max(1, w.TicksPerDay/2)}, now); err != nil {
				return err
			}
			if _, err := jobs.Enqueue(ctx, tx, jobs.Job{RoundID: roundID, Kind: QuestJob, SubjectID: c.ID,
				Priority: jobs.Low, Payload: payload, DeadlineTick: w.Tick + max(1, w.TicksPerDay/4)}, now); err != nil {
				return err
			}
		}
	}
	every := max(1, w.TicksPerDay/NPCTurnsPerDay)
	for _, c := range w.Companies {
		kind := ""
		switch {
		case c.IsNPC:
			kind = NPCTurnJob
		case c.Strategy == LLMStrategy:
			kind = PlayerTurnJob
		}
		if kind == "" || !NPCTurnDue(w.TicksPerDay, w.Tick, c.ID) {
			continue
		}
		payload, err := json.Marshal(map[string]int64{"tick": w.Tick})
		if err != nil {
			return err
		}
		// Past half a turn the world has moved on; the default policy decides.
		if _, err := jobs.Enqueue(ctx, tx, jobs.Job{
			RoundID: roundID, Kind: kind, SubjectID: c.ID, Priority: jobs.High,
			Payload: payload, DeadlineTick: w.Tick + max(1, every/2),
		}, now); err != nil {
			return err
		}
	}
	return nil
}

// enqueueRoundEnd queues the last Courier edition and the chronicle, which
// waits for it: it has the lower priority.
func enqueueRoundEnd(ctx context.Context, tx *sql.Tx, roundID int64, w *engine.World, now time.Time) error {
	payload, err := json.Marshal(map[string]int64{"tick": w.Tick})
	if err != nil {
		return err
	}
	if w.Tick%w.TicksPerDay == 0 {
		if _, err := jobs.Enqueue(ctx, tx, jobs.Job{RoundID: roundID, Kind: CourierJob, Priority: jobs.Medium,
			Payload: payload}, now); err != nil {
			return err
		}
	}
	_, err = jobs.Enqueue(ctx, tx, jobs.Job{RoundID: roundID, Kind: ChronicleJob, Priority: jobs.Low, Payload: payload}, now)
	return err
}

// QueueNPCActions queues an NPC corporation's actions for the next tick and
// links them to the job that chose them. It does nothing once the round has
// stopped running.
func QueueNPCActions(ctx context.Context, conn *sql.DB, roundID, companyID, jobID int64, actions []engine.Action, now time.Time) error {
	return db.Tx(ctx, conn, func(tx *sql.Tx) error {
		r, err := GetRound(ctx, tx, roundID)
		if err != nil || r == nil || r.Status != "running" {
			return err
		}
		var job any
		if jobID != 0 {
			job = jobID
		}
		for _, a := range actions {
			params, err := json.Marshal(a.Params)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO game_action
				(round_id, company_id, kind, params_json, submitted_at, job_id) VALUES (?, ?, ?, ?, ?, ?)`,
				roundID, companyID, a.Kind, params, now.Unix(), job); err != nil {
				return err
			}
		}
		return nil
	})
}

// LastEventTick returns the tick of the company's latest event of that kind,
// or -1 if there is none.
func LastEventTick(ctx context.Context, q db.Querier, roundID, companyID int64, kind string) (int64, error) {
	var tick sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT max(tick) FROM game_event
		WHERE round_id = ? AND company_id = ? AND kind = ?`, roundID, companyID, kind).Scan(&tick)
	if err != nil || !tick.Valid {
		return -1, err
	}
	return tick.Int64, nil
}

// PublicEvents returns the round's latest public events of the given kind,
// newest first.
func PublicEvents(ctx context.Context, q db.Querier, roundID int64, kind string, limit int) ([]StoredEvent, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, tick, kind, company_id, payload_json, public FROM game_event
		WHERE round_id = ? AND public = 1 AND kind = ? ORDER BY tick DESC, id DESC LIMIT ?`, roundID, kind, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []StoredEvent{}
	for rows.Next() {
		var e StoredEvent
		var payload []byte
		if err := rows.Scan(&e.ID, &e.Tick, &e.Kind, &e.CompanyID, &payload, &e.Public); err != nil {
			return nil, err
		}
		e.Payload = payload
		events = append(events, e)
	}
	return events, rows.Err()
}

func StartRound(ctx context.Context, conn *sql.DB, roundID int64, now time.Time) error {
	return db.Tx(ctx, conn, func(tx *sql.Tx) error {
		r, err := GetRound(ctx, tx, roundID)
		if err != nil {
			return err
		}
		if r == nil || r.Status != "open" {
			return refuse("round_not_open")
		}
		w, err := LoadState(ctx, tx, roundID, 0)
		if err != nil {
			return err
		}
		w.EndTick = r.TotalTicks
		if err := saveState(ctx, tx, roundID, w, now, true); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE round SET status = 'running', started_at = ? WHERE id = ?", now.Unix(), roundID)
		return err
	})
}

// FinishRound ends a running or paused round now: its current tick becomes the
// last, so the results score the state as it stands. Open LLM work for the round
// is dropped.
func FinishRound(ctx context.Context, conn *sql.DB, roundID int64) error {
	return db.Tx(ctx, conn, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE round SET status = 'finished', total_ticks = current_tick
			WHERE id = ? AND status IN ('running', 'paused')`, roundID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return refuse("round_not_running")
		}
		_, err = tx.ExecContext(ctx, `UPDATE llm_job SET status = 'failed', last_error = 'round finished'
			WHERE round_id = ? AND status IN ('pending', 'running')`, roundID)
		return err
	})
}

// DeleteRound removes a round with everything in it: companies, states,
// actions, events and its LLM log.
func DeleteRound(ctx context.Context, conn *sql.DB, roundID int64) error {
	res, err := conn.ExecContext(ctx, "DELETE FROM round WHERE id = ?", roundID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return refuse("not_found")
	}
	return nil
}

// SetPaused pauses or resumes a running round. Resuming moves started_at forward
// by the paused time, so the scheduler does not catch up on ticks that were
// skipped on purpose.
func SetPaused(ctx context.Context, conn *sql.DB, roundID int64, paused bool, now time.Time) error {
	return db.Tx(ctx, conn, func(tx *sql.Tx) error {
		r, err := GetRound(ctx, tx, roundID)
		if err != nil {
			return err
		}
		if paused {
			if r == nil || r.Status != "running" {
				return refuse("round_not_running")
			}
			_, err = tx.ExecContext(ctx, "UPDATE round SET status = 'paused' WHERE id = ?", roundID)
			return err
		}
		if r == nil || r.Status != "paused" {
			return refuse("round_not_paused")
		}
		startedAt := now.Unix() - r.CurrentTick*r.TickMinutes*60
		_, err = tx.ExecContext(ctx,
			"UPDATE round SET status = 'running', started_at = ? WHERE id = ?", startedAt, roundID)
		return err
	})
}

// CompanyForAccount returns the account's company id in the round, or 0.
func CompanyForAccount(ctx context.Context, q db.Querier, roundID, accountID int64) (int64, error) {
	var id int64
	err := q.QueryRowContext(ctx,
		"SELECT company_id FROM player WHERE round_id = ? AND account_id = ?",
		roundID, accountID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// CountCompanies counts the companies in the round, people's and bots'; NPC
// corporations do not take a place.
func CountCompanies(ctx context.Context, q db.Querier, roundID int64) (int, error) {
	var n sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM json_each(state_json, '$.companies')
			WHERE NOT json_extract(value, '$.is_npc'))
		FROM world_state WHERE round_id = ? ORDER BY tick DESC LIMIT 1`, roundID).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return int(n.Int64), err
}

// SubmitAction carries out an instant action now, or queues any other action
// for the next tick, where the engine validates its parameters. An instant
// action the engine refuses is not stored and returns the engine's reason as
// the refusal code.
func SubmitAction(ctx context.Context, conn *sql.DB, roundID, companyID int64, kind string, params engine.Params, now time.Time) (int64, error) {
	if !engine.IsActionKind(kind) {
		return 0, refuse("unknown_action")
	}
	if params == nil {
		params = engine.Params{}
	}
	data, err := json.Marshal(params)
	if err != nil {
		return 0, refuse("invalid_params")
	}
	if len(data) > MaxParamsBytes {
		return 0, refuse("params_too_large")
	}
	if engine.IsInstant(kind) {
		return applyInstant(ctx, conn, roundID, companyID, kind, data, now)
	}
	var id int64
	err = db.Tx(ctx, conn, func(tx *sql.Tx) error {
		r, err := GetRound(ctx, tx, roundID)
		if err != nil {
			return err
		}
		if r == nil || r.Status == "finished" {
			return refuse("round_closed")
		}
		var pending int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM game_action
			WHERE round_id = ? AND company_id = ? AND applied_tick IS NULL`,
			roundID, companyID).Scan(&pending); err != nil {
			return err
		}
		if pending >= MaxPendingActions {
			return refuse("too_many_pending")
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO game_action
			(round_id, company_id, kind, params_json, submitted_at) VALUES (?, ?, ?, ?, ?)`,
			roundID, companyID, kind, data, now.Unix())
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// applyInstant first runs the ticks the clock owes, so the action lands in the
// right tick. It applies the params as they will be read back from the
// database, so a replay sees exactly what this call saw.
func applyInstant(ctx context.Context, conn *sql.DB, roundID, companyID int64, kind string, data []byte, now time.Time) (int64, error) {
	r, err := GetRound(ctx, conn, roundID)
	if err != nil {
		return 0, err
	}
	if r == nil || r.Status != "running" {
		return 0, refuse("round_not_running")
	}
	for range MaxCatchUpTicks {
		_, ran, err := RunTick(ctx, conn, roundID, now, r.DueTick(now))
		if IsRefusal(err) || (err == nil && !ran) {
			break
		}
		if err != nil {
			return 0, err
		}
	}
	params, err := decodeParams(data)
	if err != nil {
		return 0, err
	}
	var id int64
	err = db.Tx(ctx, conn, func(tx *sql.Tx) error {
		r, err := GetRound(ctx, tx, roundID)
		if err != nil {
			return err
		}
		if r == nil || r.Status != "running" {
			return refuse("round_not_running")
		}
		state, err := State(ctx, tx, r)
		if err != nil {
			return err
		}
		at := r.Clock(now, state)
		_, events, err := engine.Apply(state, engine.Action{CompanyID: companyID, Kind: kind, Params: params}, at)
		var rejection *engine.Rejection
		if errors.As(err, &rejection) {
			return refuse(rejection.Reason)
		}
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO game_action
			(round_id, company_id, kind, params_json, submitted_at, applied_tick, at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			roundID, companyID, kind, data, now.Unix(), state.Tick, at)
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		return saveEvents(ctx, tx, roundID, events)
	})
	return id, err
}

func saveEvents(ctx context.Context, tx *sql.Tx, roundID int64, events []engine.Event) error {
	for _, e := range events {
		payload, err := json.Marshal(e.Payload)
		if err != nil {
			return err
		}
		var company any
		if e.CompanyID != 0 {
			company = e.CompanyID
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO game_event
			(round_id, tick, kind, company_id, payload_json, public) VALUES (?, ?, ?, ?, ?, ?)`,
			roundID, e.Tick, e.Kind, company, payload, e.Public); err != nil {
			return err
		}
	}
	return nil
}

type timedAction struct {
	engine.Action
	at int64
}

// instantActions returns the instant actions applied to the state of each
// tick from `from` on, in the order they were applied.
func instantActions(ctx context.Context, q db.Querier, roundID, from int64) (map[int64][]timedAction, error) {
	rows, err := q.QueryContext(ctx, `SELECT company_id, kind, params_json, applied_tick, at
		FROM game_action WHERE round_id = ? AND at IS NOT NULL AND applied_tick >= ?
		ORDER BY applied_tick, at, id`, roundID, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byTick := map[int64][]timedAction{}
	for rows.Next() {
		var a timedAction
		var data []byte
		var tick int64
		if err := rows.Scan(&a.CompanyID, &a.Kind, &data, &tick, &a.at); err != nil {
			return nil, err
		}
		if a.Params, err = decodeParams(data); err != nil {
			return nil, err
		}
		byTick[tick] = append(byTick[tick], a)
	}
	return byTick, rows.Err()
}

// applyAll applies stored instant actions. Each was accepted when given, so a
// refusal now means the stored game no longer replays.
func applyAll(state *engine.World, actions []timedAction) (*engine.World, error) {
	for _, a := range actions {
		next, _, err := engine.Apply(state, a.Action, a.at)
		if err != nil {
			return nil, fmt.Errorf("instant %s of company %d at %d: %w", a.Kind, a.CompanyID, a.at, err)
		}
		state = next
	}
	return state, nil
}

// State returns the round's current state: the snapshot of its current tick
// with the instant actions given since.
func State(ctx context.Context, q db.Querier, r *Round) (*engine.World, error) {
	state, err := LoadState(ctx, q, r.ID, r.CurrentTick)
	if err != nil {
		return nil, err
	}
	instants, err := instantActions(ctx, q, r.ID, r.CurrentTick)
	if err != nil {
		return nil, err
	}
	return applyAll(state, instants[r.CurrentTick])
}

// LiveState is State moved on to the round time of `now` while the round
// runs, so constructions that finished since show as finished. It stores
// nothing; the next action or tick applies the same completions.
func LiveState(ctx context.Context, q db.Querier, r *Round, now time.Time) (*engine.World, error) {
	state, err := State(ctx, q, r)
	if err != nil || r.Status != "running" {
		return state, err
	}
	state, _ = engine.AdvanceTo(state, r.Clock(now, state))
	return state, nil
}

// WithdrawAction removes a queued action that has not run yet.
func WithdrawAction(ctx context.Context, conn *sql.DB, roundID, companyID, actionID int64) error {
	res, err := conn.ExecContext(ctx, `DELETE FROM game_action
		WHERE id = ? AND round_id = ? AND company_id = ? AND applied_tick IS NULL`,
		actionID, roundID, companyID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return refuse("not_found")
	}
	return nil
}

type QueuedAction struct {
	ID          int64         `json:"id"`
	Kind        string        `json:"kind"`
	Params      engine.Params `json:"params"`
	SubmittedAt int64         `json:"submitted_at"`
}

func decodeParams(data []byte) (engine.Params, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	// Numbers stay json.Number, so the engine can refuse fractions instead of
	// silently truncating them.
	dec.UseNumber()
	var params engine.Params
	err := dec.Decode(&params)
	return params, err
}

func PendingActions(ctx context.Context, q db.Querier, roundID, companyID int64) ([]QueuedAction, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, kind, params_json, submitted_at FROM game_action
		WHERE round_id = ? AND company_id = ? AND applied_tick IS NULL ORDER BY id`,
		roundID, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	queued := []QueuedAction{}
	for rows.Next() {
		var a QueuedAction
		var data []byte
		if err := rows.Scan(&a.ID, &a.Kind, &data, &a.SubmittedAt); err != nil {
			return nil, err
		}
		if a.Params, err = decodeParams(data); err != nil {
			return nil, err
		}
		queued = append(queued, a)
	}
	return queued, rows.Err()
}

// RunTick advances the round by one tick and returns the new tick number.
//
// With upTo >= 0 the tick only runs while the round is below that tick; the check
// happens inside the write transaction, so concurrent schedulers cannot overshoot.
// ran is false when nothing ran for that reason.
func RunTick(ctx context.Context, conn *sql.DB, roundID int64, now time.Time, upTo int64) (tick int64, ran bool, err error) {
	err = db.Tx(ctx, conn, func(tx *sql.Tx) error {
		r, err := GetRound(ctx, tx, roundID)
		if err != nil {
			return err
		}
		if r == nil || r.Status != "running" {
			return refuse("round_not_running")
		}
		tick = r.CurrentTick
		if upTo >= 0 && r.CurrentTick >= upTo {
			return nil
		}
		state, err := State(ctx, tx, r)
		if err != nil {
			return err
		}
		var marks [3]int64
		for i, table := range []string{"game_event", "game_action", "llm_job"} {
			if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(id), 0) FROM "+table).Scan(&marks[i]); err != nil {
				return err
			}
		}
		// Bot actions are queued like a player's, so the tick and a later replay
		// apply them from the stored queue.
		for _, a := range bot.Decide(state) {
			params, err := json.Marshal(a.Params)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO game_action
				(round_id, company_id, kind, params_json, submitted_at) VALUES (?, ?, ?, ?, ?)`,
				roundID, a.CompanyID, a.Kind, params, now.Unix()); err != nil {
				return err
			}
		}
		rows, err := tx.QueryContext(ctx, `SELECT id, company_id, kind, params_json FROM game_action
			WHERE round_id = ? AND applied_tick IS NULL ORDER BY id`, roundID)
		if err != nil {
			return err
		}
		var ids []int64
		var queued []engine.Action
		for rows.Next() {
			var id int64
			var a engine.Action
			var data []byte
			if err := rows.Scan(&id, &a.CompanyID, &a.Kind, &data); err != nil {
				rows.Close()
				return err
			}
			if a.Params, err = decodeParams(data); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
			queued = append(queued, a)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		next, events := engine.Step(state, queued)
		if err := saveState(ctx, tx, roundID, next, now, false); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE world_state SET events_after = ?, actions_after = ?, jobs_after = ?
			WHERE round_id = ? AND tick = ?`, marks[0], marks[1], marks[2], roundID, next.Tick); err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx,
				"UPDATE game_action SET applied_tick = ? WHERE id = ?", next.Tick, id); err != nil {
				return err
			}
		}
		if err := saveEvents(ctx, tx, roundID, events); err != nil {
			return err
		}
		for _, l := range engine.DueHearings(next) {
			if l.HearingTick != next.Tick {
				continue
			}
			payload, err := json.Marshal(map[string]int64{"lawsuit_id": l.ID})
			if err != nil {
				return err
			}
			if _, err := jobs.Enqueue(ctx, tx, jobs.Job{RoundID: roundID, Kind: VerdictJob, Priority: jobs.High,
				Payload: payload, DeadlineTick: next.Tick + max(1, next.TicksPerDay/8)}, now); err != nil {
				return err
			}
		}
		for _, e := range events {
			kind, ok := map[string]string{"press_release": PressJob, "interview_requested": InterviewQuestionsJob,
				"answer_interview_done": InterviewRatingJob}[e.Kind]
			if !ok {
				continue
			}
			payload, err := json.Marshal(e.Payload)
			if err != nil {
				return err
			}
			if _, err := jobs.Enqueue(ctx, tx, jobs.Job{RoundID: roundID, Kind: kind, SubjectID: e.CompanyID,
				Priority: jobs.Medium, Payload: payload, DeadlineTick: next.Tick + max(1, next.TicksPerDay/8)}, now); err != nil {
				return err
			}
		}
		status := "running"
		if next.Tick >= r.TotalTicks {
			status = "finished"
			if err := enqueueRoundEnd(ctx, tx, roundID, next, now); err != nil {
				return err
			}
		} else if err := enqueueLLMTurns(ctx, tx, roundID, next, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE round SET current_tick = ?, status = ? WHERE id = ?",
			next.Tick, status, roundID); err != nil {
			return err
		}
		tick, ran = next.Tick, true
		return nil
	})
	return tick, ran, err
}

// RollBack undoes the last tick of a paused or finished round, which stays
// paused. The tick's events, its bot actions and the LLM jobs it queued that
// have not started are removed; actions players and NPCs queued for it wait
// for the next tick again. Instant actions taken after the tick are undone.
func RollBack(ctx context.Context, conn *sql.DB, roundID int64) (int64, error) {
	var tick int64
	err := db.Tx(ctx, conn, func(tx *sql.Tx) error {
		r, err := GetRound(ctx, tx, roundID)
		if err != nil {
			return err
		}
		if r == nil {
			return refuse("not_found")
		}
		if r.Status != "paused" && r.Status != "finished" {
			return refuse("round_not_paused")
		}
		if r.CurrentTick < 1 {
			return refuse("nothing_to_roll_back")
		}
		tick = r.CurrentTick
		var events, actions, jobs sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT events_after, actions_after, jobs_after FROM world_state
			WHERE round_id = ? AND tick = ?`, roundID, tick).Scan(&events, &actions, &jobs); err != nil {
			return err
		}
		if !events.Valid {
			return refuse("tick_not_reversible")
		}
		for _, stmt := range []struct {
			query string
			args  []any
		}{
			{"DELETE FROM game_event WHERE round_id = ? AND id > ?", []any{roundID, events.Int64}},
			{"DELETE FROM game_action WHERE round_id = ? AND applied_tick = ? AND at IS NOT NULL", []any{roundID, tick}},
			// Only the tick itself adds actions that it applies at once: the bots'.
			{"DELETE FROM game_action WHERE round_id = ? AND applied_tick = ? AND at IS NULL AND id > ?", []any{roundID, tick, actions.Int64}},
			{"UPDATE game_action SET applied_tick = NULL WHERE round_id = ? AND applied_tick = ? AND at IS NULL", []any{roundID, tick}},
			{"DELETE FROM llm_job WHERE round_id = ? AND id > ? AND status = 'pending'", []any{roundID, jobs.Int64}},
			{"DELETE FROM world_state WHERE round_id = ? AND tick = ?", []any{roundID, tick}},
			{"UPDATE round SET current_tick = ?, status = 'paused' WHERE id = ?", []any{tick - 1, roundID}},
		} {
			if _, err := tx.ExecContext(ctx, stmt.query, stmt.args...); err != nil {
				return err
			}
		}
		return nil
	})
	return tick - 1, err
}

// RunDueTicks runs the ticks every running round is owed by now and returns how
// many ran. limit caps the catch-up per call, so a server that was down for days
// does not block for minutes; the next call continues where this one stopped.
func RunDueTicks(ctx context.Context, conn *sql.DB, now time.Time, limit int) (int, error) {
	rounds, err := ListRounds(ctx, conn)
	if err != nil {
		return 0, err
	}
	ran := 0
	for _, r := range rounds {
		if r.Status != "running" {
			continue
		}
		due := r.DueTick(now)
		for ran < limit {
			_, didRun, err := RunTick(ctx, conn, r.ID, now, due)
			if IsRefusal(err) || (err == nil && !didRun) {
				break
			}
			if err != nil {
				return ran, err
			}
			ran++
		}
	}
	return ran, nil
}

// Replay recomputes the current state from tick 0 and the applied actions:
// before each tick the instant actions given in its time, then the tick.
func Replay(ctx context.Context, conn *sql.DB, roundID int64) (*engine.World, error) {
	r, err := GetRound(ctx, conn, roundID)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, refuse("not_found")
	}
	state, err := LoadState(ctx, conn, roundID, 0)
	if err != nil {
		return nil, err
	}
	instants, err := instantActions(ctx, conn, roundID, 0)
	if err != nil {
		return nil, err
	}
	rows, err := conn.QueryContext(ctx, `SELECT company_id, kind, params_json, applied_tick
		FROM game_action WHERE round_id = ? AND applied_tick IS NOT NULL AND at IS NULL
		ORDER BY applied_tick, id`, roundID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byTick := map[int64][]engine.Action{}
	for rows.Next() {
		var a engine.Action
		var data []byte
		var tick int64
		if err := rows.Scan(&a.CompanyID, &a.Kind, &data, &tick); err != nil {
			return nil, err
		}
		if a.Params, err = decodeParams(data); err != nil {
			return nil, err
		}
		byTick[tick] = append(byTick[tick], a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for {
		if state, err = applyAll(state, instants[state.Tick]); err != nil {
			return nil, err
		}
		if state.Tick >= r.CurrentTick {
			return state, nil
		}
		state, _ = engine.Step(state, byTick[state.Tick+1])
	}
}

type StoredEvent struct {
	ID        int64           `json:"id"`
	Tick      int64           `json:"tick"`
	Kind      string          `json:"kind"`
	CompanyID *int64          `json:"company_id"`
	Payload   json.RawMessage `json:"payload"`
	Public    bool            `json:"public"`
}

// EventsFor returns recent events a company may see, newest first: its own, plus
// the public ones if includePublic is set.
func EventsFor(ctx context.Context, q db.Querier, roundID, companyID int64, includePublic bool, limit int) ([]StoredEvent, error) {
	visibility := "company_id = ?"
	if includePublic {
		visibility = "(public = 1 OR company_id = ?)"
	}
	feed := func(kinds string, limit int) string {
		return fmt.Sprintf(`SELECT * FROM (SELECT id, tick, kind, company_id, payload_json, public
			FROM game_event WHERE round_id = ? AND %s AND kind %s 'order_filled' ORDER BY id DESC LIMIT %d)`,
			visibility, kinds, limit)
	}
	rows, err := q.QueryContext(ctx, feed("<>", limit)+" UNION ALL "+feed("=", (limit+1)/2)+" ORDER BY id DESC",
		roundID, companyID, roundID, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []StoredEvent{}
	for rows.Next() {
		var e StoredEvent
		var payload []byte
		if err := rows.Scan(&e.ID, &e.Tick, &e.Kind, &e.CompanyID, &payload, &e.Public); err != nil {
			return nil, err
		}
		e.Payload = payload
		events = append(events, e)
	}
	return events, rows.Err()
}

// AdvanceRound runs up to count ticks ahead of the clock (for testing a round)
// and then moves started_at so the regular clock continues from the new tick
// instead of idling until wall-clock time catches up.
func AdvanceRound(ctx context.Context, conn *sql.DB, roundID int64, count int, now time.Time) (int64, error) {
	return AdvanceRoundWith(ctx, conn, roundID, count, now, nil)
}

// AdvanceRoundWith is AdvanceRound, calling between after every tick: with
// the job queue's Drain, NPCs decide every turn even when ticks run faster
// than the LLM answers.
func AdvanceRoundWith(ctx context.Context, conn *sql.DB, roundID int64, count int, now time.Time, between func(context.Context) error) (int64, error) {
	var current int64
	for range count {
		tick, ran, err := RunTick(ctx, conn, roundID, now, -1)
		if err != nil {
			if IsRefusal(err) && current > 0 {
				break
			}
			return current, err
		}
		if !ran {
			break
		}
		current = tick
		if between != nil {
			if err := between(ctx); err != nil {
				return current, err
			}
		}
	}
	r, err := GetRound(ctx, conn, roundID)
	if err != nil || r == nil {
		return current, err
	}
	if r.Status == "running" {
		startedAt := now.Unix() - r.CurrentTick*r.TickMinutes*60
		_, err = conn.ExecContext(ctx, "UPDATE round SET started_at = ? WHERE id = ? AND status = 'running'",
			startedAt, roundID)
	}
	return r.CurrentTick, err
}

// LastSeen returns the tick the account last marked as seen in the round.
func LastSeen(ctx context.Context, q db.Querier, roundID, accountID int64) (int64, error) {
	var tick int64
	err := q.QueryRowContext(ctx, "SELECT last_seen_tick FROM player WHERE round_id = ? AND account_id = ?",
		roundID, accountID).Scan(&tick)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, refuse("not_in_round")
	}
	return tick, err
}

// MarkSeen records that the account has seen the round up to tick. It never
// moves backwards and never past the round's current tick.
func MarkSeen(ctx context.Context, conn *sql.DB, roundID, accountID, tick int64) error {
	_, err := conn.ExecContext(ctx, `UPDATE player SET last_seen_tick = MAX(last_seen_tick,
			MIN(?, (SELECT current_tick FROM round WHERE id = ?)))
		WHERE round_id = ? AND account_id = ?`, tick, roundID, roundID, accountID)
	return err
}

// CountEventsSince counts the company's own events after tick, by kind.
func CountEventsSince(ctx context.Context, q db.Querier, roundID, companyID, tick int64) (map[string]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT kind, COUNT(*) FROM game_event
		WHERE round_id = ? AND company_id = ? AND tick > ? GROUP BY kind`, roundID, companyID, tick)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int64{}
	for rows.Next() {
		var kind string
		var n int64
		if err := rows.Scan(&kind, &n); err != nil {
			return nil, err
		}
		counts[kind] = n
	}
	return counts, rows.Err()
}
