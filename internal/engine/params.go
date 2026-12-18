package engine

import (
	"encoding/json"
	"math"
	"slices"
)

// Rejection refuses an action. Reason is a machine-readable code that reaches the
// player in an action_rejected event.
type Rejection struct{ Reason string }

func (r *Rejection) Error() string { return r.Reason }

func reject(reason string) error { return &Rejection{Reason: reason} }

// intParam accepts whole numbers only: Go ints from tests and bots, and JSON
// numbers from stored actions. Strings and booleans are refused, never coerced.
func intParam(p Params, key string, low, high int64) (int64, error) {
	var n int64
	ok := false
	switch v := p[key].(type) {
	case int:
		n, ok = int64(v), true
	case int64:
		n, ok = v, true
	case json.Number:
		parsed, err := v.Int64()
		n, ok = parsed, err == nil
	case float64:
		if v == math.Trunc(v) && math.Abs(v) <= 1<<53 {
			n, ok = int64(v), true
		}
	}
	if !ok || n < low || n > high {
		return 0, reject("invalid_" + key)
	}
	return n, nil
}

func choiceParam(p Params, key string, choices []string) (string, error) {
	value, ok := p[key].(string)
	if !ok || !slices.Contains(choices, value) {
		return "", reject("invalid_" + key)
	}
	return value, nil
}

func pay(c *Company, amount int64) error {
	if c.Capital < amount {
		return reject("not_enough_capital")
	}
	c.Capital -= amount
	return nil
}
