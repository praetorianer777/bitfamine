package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/praetorianer777/bitfamine/internal/db"
)

// Stats sums up the LLM work, of one round or, with roundID 0, of all.
type Stats struct {
	Calls            int64 `json:"calls"`
	Failed           int64 `json:"failed"`
	Rejected         int64 `json:"rejected"`
	AvgMillis        int64 `json:"avg_ms"`
	MaxMillis        int64 `json:"max_ms"`
	PromptTokens     int64 `json:"prompt_tokens"`
	CachedTokens     int64 `json:"cached_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	// PromptPerSecond and OutputPerSecond are the server's speed for reading
	// uncached prompt tokens and writing reply tokens, over the calls that
	// report timings; 0 without any.
	PromptPerSecond int64 `json:"prompt_per_second"`
	OutputPerSecond int64 `json:"output_per_second"`
	// Jobs counts jobs per kind and status.
	Jobs map[string]map[string]int64 `json:"jobs"`
}

func roundFilter(roundID int64) (string, []any) {
	if roundID == 0 {
		return "1 = 1", nil
	}
	return "j.round_id = ?", []any{roundID}
}

func LoadStats(ctx context.Context, q db.Querier, roundID int64) (Stats, error) {
	where, args := roundFilter(roundID)
	var s Stats
	err := q.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(c.error != ''), 0), coalesce(sum(c.rejected != ''), 0),
			CAST(coalesce(avg(c.duration_ms), 0) AS INTEGER), coalesce(max(c.duration_ms), 0),
			coalesce(sum(c.prompt_tokens), 0), coalesce(sum(c.cached_tokens), 0), coalesce(sum(c.completion_tokens), 0),
			CAST(coalesce(1000.0 * sum(CASE WHEN c.prompt_ms > 0 THEN c.prompt_tokens - c.cached_tokens END) /
				nullif(sum(c.prompt_ms), 0), 0) AS INTEGER),
			CAST(coalesce(1000.0 * sum(CASE WHEN c.generation_ms > 0 THEN c.completion_tokens END) /
				nullif(sum(c.generation_ms), 0), 0) AS INTEGER)
		FROM llm_call c JOIN llm_job j ON j.id = c.job_id WHERE `+where, args...).
		Scan(&s.Calls, &s.Failed, &s.Rejected, &s.AvgMillis, &s.MaxMillis, &s.PromptTokens, &s.CachedTokens, &s.CompletionTokens,
			&s.PromptPerSecond, &s.OutputPerSecond)
	if err != nil {
		return s, err
	}
	rows, err := q.QueryContext(ctx, `SELECT j.kind, j.status, count(*) FROM llm_job j WHERE `+where+
		` GROUP BY j.kind, j.status`, args...)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	s.Jobs = map[string]map[string]int64{}
	for rows.Next() {
		var kind, status string
		var n int64
		if err := rows.Scan(&kind, &status, &n); err != nil {
			return s, err
		}
		if s.Jobs[kind] == nil {
			s.Jobs[kind] = map[string]int64{}
		}
		s.Jobs[kind][status] = n
	}
	return s, rows.Err()
}

// CallSummary is one logged call without its prompt.
type CallSummary struct {
	ID               int64  `json:"id"`
	JobID            int64  `json:"job_id"`
	Kind             string `json:"kind"`
	RoundID          int64  `json:"round_id"`
	SubjectID        int64  `json:"subject_id"`
	JobStatus        string `json:"job_status"`
	Model            string `json:"model"`
	Output           string `json:"output"`
	Error            string `json:"error"`
	Rejected         string `json:"rejected"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	DurationMillis   int64  `json:"duration_ms"`
	CreatedAt        int64  `json:"created_at"`
}

// CallFilter selects logged calls; zero values select everything.
type CallFilter struct {
	RoundID int64
	Kind    string
	// Problems keeps only failed and rejected calls.
	Problems bool
	// Before pages backwards: only calls with a smaller id.
	Before int64
	Limit  int
}

// ListCalls returns logged calls, newest first.
func ListCalls(ctx context.Context, q db.Querier, f CallFilter) ([]CallSummary, error) {
	where, args := roundFilter(f.RoundID)
	if f.Kind != "" {
		where += " AND j.kind = ?"
		args = append(args, f.Kind)
	}
	if f.Problems {
		where += " AND (c.error != '' OR c.rejected != '')"
	}
	if f.Before > 0 {
		where += " AND c.id < ?"
		args = append(args, f.Before)
	}
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := q.QueryContext(ctx, `SELECT c.id, j.id, j.kind, coalesce(j.round_id, 0), coalesce(j.subject_id, 0), j.status,
			c.model, c.output, c.error, c.rejected, c.prompt_tokens, c.completion_tokens, c.duration_ms, c.created_at
		FROM llm_call c JOIN llm_job j ON j.id = c.job_id WHERE `+where+` ORDER BY c.id DESC LIMIT ?`,
		append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	calls := []CallSummary{}
	for rows.Next() {
		var c CallSummary
		if err := rows.Scan(&c.ID, &c.JobID, &c.Kind, &c.RoundID, &c.SubjectID, &c.JobStatus, &c.Model, &c.Output,
			&c.Error, &c.Rejected, &c.PromptTokens, &c.CompletionTokens, &c.DurationMillis, &c.CreatedAt); err != nil {
			return nil, err
		}
		calls = append(calls, c)
	}
	return calls, rows.Err()
}

// CallDetail is one logged call with everything sent and received.
type CallDetail struct {
	CallSummary
	PromptHash string          `json:"prompt_hash"`
	Params     json.RawMessage `json:"params"`
	Messages   json.RawMessage `json:"messages"`
	Schema     json.RawMessage `json:"schema"`
	LastError  string          `json:"last_error"`
}

// LoadCall returns one logged call, or nil if there is none with that id.
func LoadCall(ctx context.Context, q db.Querier, id int64) (*CallDetail, error) {
	var c CallDetail
	var params, messages string
	var schema sql.NullString
	err := q.QueryRowContext(ctx, `SELECT c.id, j.id, j.kind, coalesce(j.round_id, 0), coalesce(j.subject_id, 0), j.status,
			c.model, c.output, c.error, c.rejected, c.prompt_tokens, c.completion_tokens, c.duration_ms, c.created_at,
			c.prompt_hash, c.params_json, c.messages_json, c.schema_json, j.last_error
		FROM llm_call c JOIN llm_job j ON j.id = c.job_id WHERE c.id = ?`, id).
		Scan(&c.ID, &c.JobID, &c.Kind, &c.RoundID, &c.SubjectID, &c.JobStatus, &c.Model, &c.Output, &c.Error,
			&c.Rejected, &c.PromptTokens, &c.CompletionTokens, &c.DurationMillis, &c.CreatedAt,
			&c.PromptHash, &params, &messages, &schema, &c.LastError)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.Params, c.Messages = json.RawMessage(params), json.RawMessage(messages)
	if schema.Valid {
		c.Schema = json.RawMessage(schema.String)
	}
	return &c, nil
}
