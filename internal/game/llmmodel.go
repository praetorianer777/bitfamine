package game

import (
	"context"
	"database/sql"
	"errors"

	"github.com/praetorianer777/bitfamine/internal/db"
)

// SetLLMModel puts an LLM-played company on a named LLM backend; an empty
// backend puts it back on the main server. It refuses companies that no LLM
// plays: bots and people.
func SetLLMModel(ctx context.Context, q db.Querier, roundID, companyID int64, backend string) error {
	r, err := GetRound(ctx, q, roundID)
	if err != nil {
		return err
	}
	if r == nil {
		return refuse("not_found")
	}
	w, err := LoadState(ctx, q, roundID, 0)
	if err != nil {
		return err
	}
	c := w.Company(companyID)
	if c == nil {
		return refuse("not_found")
	}
	if !c.IsNPC && c.Strategy != LLMStrategy {
		return refuse("not_llm_played")
	}
	if backend == "" {
		_, err = q.ExecContext(ctx, "DELETE FROM llm_model WHERE round_id = ? AND company_id = ?", roundID, companyID)
		return err
	}
	_, err = q.ExecContext(ctx, `INSERT INTO llm_model (round_id, company_id, backend) VALUES (?, ?, ?)
		ON CONFLICT (round_id, company_id) DO UPDATE SET backend = excluded.backend`, roundID, companyID, backend)
	return err
}

// LLMModel is the backend a company plays on, "" for the main server.
func LLMModel(ctx context.Context, q db.Querier, roundID, companyID int64) (string, error) {
	var backend string
	err := q.QueryRowContext(ctx, "SELECT backend FROM llm_model WHERE round_id = ? AND company_id = ?",
		roundID, companyID).Scan(&backend)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return backend, err
}

// LLMModels maps the companies of a round that play on a backend of their
// own to it.
func LLMModels(ctx context.Context, q db.Querier, roundID int64) (map[int64]string, error) {
	rows, err := q.QueryContext(ctx, "SELECT company_id, backend FROM llm_model WHERE round_id = ?", roundID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var backend string
		if err := rows.Scan(&id, &backend); err != nil {
			return nil, err
		}
		out[id] = backend
	}
	return out, rows.Err()
}
