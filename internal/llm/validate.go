package llm

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Decode checks content against schema and unmarshals it into out. The
// server already constrains replies with the schema as a grammar, but a
// server without grammar support, a truncated reply or a schema feature the
// grammar ignores must not reach the game.
func Decode(content string, schema json.RawMessage, out any) error {
	var value any
	dec := json.NewDecoder(strings.NewReader(content))
	dec.UseNumber()
	if err := dec.Decode(&value); err != nil {
		return fmt.Errorf("not JSON: %w", err)
	}
	if dec.More() {
		return fmt.Errorf("not JSON: text after the value")
	}
	if err := Validate(schema, value); err != nil {
		return err
	}
	return json.Unmarshal([]byte(content), out)
}

// Validate checks a decoded JSON value (numbers as json.Number) against a
// JSON schema. It knows the keywords the game's schemas use: type, enum,
// const, properties, required, additionalProperties, items, minItems,
// maxItems, minimum, maximum, minLength, maxLength, oneOf and anyOf.
func Validate(schema json.RawMessage, value any) error {
	var s map[string]any
	dec := json.NewDecoder(bytes.NewReader(schema))
	dec.UseNumber()
	if err := dec.Decode(&s); err != nil {
		return fmt.Errorf("bad schema: %w", err)
	}
	return validate(s, value, "$")
}

func validate(s map[string]any, v any, path string) error {
	if t, ok := s["type"]; ok {
		var types []string
		switch t := t.(type) {
		case string:
			types = []string{t}
		case []any:
			for _, x := range t {
				if name, ok := x.(string); ok {
					types = append(types, name)
				}
			}
		}
		if !slices.ContainsFunc(types, func(name string) bool { return isType(v, name) }) {
			return fmt.Errorf("%s: want %s, got %s", path, strings.Join(types, " or "), describe(v))
		}
	}
	if c, ok := s["const"]; ok && !equal(c, v) {
		return &mismatch{fmt.Sprintf("%s: must be %v", path, c)}
	}
	if e, ok := s["enum"].([]any); ok && !slices.ContainsFunc(e, func(x any) bool { return equal(x, v) }) {
		return fmt.Errorf("%s: %v is not one of %v", path, v, e)
	}
	switch v := v.(type) {
	case json.Number:
		f, _ := v.Float64()
		if lo, ok := number(s["minimum"]); ok && f < lo {
			return fmt.Errorf("%s: %v is below %v", path, v, lo)
		}
		if hi, ok := number(s["maximum"]); ok && f > hi {
			return fmt.Errorf("%s: %v is above %v", path, v, hi)
		}
	case string:
		n := float64(utf8.RuneCountInString(v))
		if lo, ok := number(s["minLength"]); ok && n < lo {
			return fmt.Errorf("%s: shorter than %v characters", path, lo)
		}
		if hi, ok := number(s["maxLength"]); ok && n > hi {
			return fmt.Errorf("%s: longer than %v characters", path, hi)
		}
	case []any:
		if lo, ok := number(s["minItems"]); ok && float64(len(v)) < lo {
			return fmt.Errorf("%s: fewer than %v items", path, lo)
		}
		if hi, ok := number(s["maxItems"]); ok && float64(len(v)) > hi {
			return fmt.Errorf("%s: more than %v items", path, hi)
		}
		if items, ok := s["items"].(map[string]any); ok {
			for i, x := range v {
				if err := validate(items, x, fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
		}
	case map[string]any:
		props, _ := s["properties"].(map[string]any)
		// Fields with a const go first, so a reply of another shape fails as a
		// mismatch and firstMatch reports the shape it was meant to be; the rest
		// go in name order, so the error is the same on every run.
		names := slices.Sorted(maps.Keys(v))
		slices.SortStableFunc(names, func(a, b string) int {
			return cmp.Compare(hasConst(props, b), hasConst(props, a))
		})
		for _, name := range names {
			x := v[name]
			sub, known := props[name].(map[string]any)
			if !known {
				if extra, ok := s["additionalProperties"].(bool); ok && !extra {
					return fmt.Errorf("%s: unexpected field %s", path, name)
				}
				if extra, ok := s["additionalProperties"].(map[string]any); ok {
					sub, known = extra, true
				}
			}
			if known {
				if err := validate(sub, x, path+"."+name); err != nil {
					return err
				}
			}
		}
		if required, ok := s["required"].([]any); ok {
			for _, r := range required {
				if name, ok := r.(string); ok {
					if _, present := v[name]; !present {
						return fmt.Errorf("%s: %s is missing", path, name)
					}
				}
			}
		}
	}
	if all, ok := s["anyOf"].([]any); ok {
		if err := firstMatch(all, v, path, false); err != nil {
			return err
		}
	}
	if all, ok := s["oneOf"].([]any); ok {
		if err := firstMatch(all, v, path, true); err != nil {
			return err
		}
	}
	return nil
}

func hasConst(props map[string]any, name string) int {
	if sub, ok := props[name].(map[string]any); ok {
		if _, ok := sub["const"]; ok {
			return 1
		}
	}
	return 0
}

func firstMatch(options []any, v any, path string, exactlyOne bool) error {
	matches := 0
	var first error
	for _, o := range options {
		sub, ok := o.(map[string]any)
		if !ok {
			continue
		}
		if err := validate(sub, v, path); err != nil {
			// Report the shape whose constants fit, e.g. the "buy" shape for a
			// reply with action "buy", rather than the first shape tried.
			var m *mismatch
			if first == nil || errors.As(first, &m) && !errors.As(err, &m) {
				first = err
			}
			continue
		}
		matches++
	}
	switch {
	case matches == 0:
		return fmt.Errorf("%s: matches no allowed shape (%v)", path, first)
	case exactlyOne && matches > 1:
		return fmt.Errorf("%s: matches %d shapes, want one", path, matches)
	}
	return nil
}

// mismatch is a value that differs from a schema's const: within oneOf it
// means "a different shape", not "this shape, but wrong".
type mismatch struct{ msg string }

func (m *mismatch) Error() string { return m.msg }

func isType(v any, name string) bool {
	switch name {
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "null":
		return v == nil
	case "number":
		_, ok := v.(json.Number)
		return ok
	case "integer":
		n, ok := v.(json.Number)
		if !ok {
			return false
		}
		f, err := n.Float64()
		return err == nil && f == math.Trunc(f)
	}
	return false
}

func describe(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case bool:
		return "boolean"
	}
	return "number"
}

func number(v any) (float64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	f, err := n.Float64()
	return f, err == nil
}

func equal(a, b any) bool {
	if x, ok := number(a); ok {
		y, ok := number(b)
		return ok && x == y
	}
	return a == b
}

var numberToken = regexp.MustCompile(`\d(?:[\d.,]*\d)?`)

// readings returns what a number written in text may mean: "1.500" is 1500
// in German and 1.5 in English, "24,70" is 24.7 in German.
func readings(token string) []float64 {
	var out []float64
	for _, s := range []string{
		strings.ReplaceAll(token, ",", ""),
		strings.ReplaceAll(strings.ReplaceAll(token, ".", ""), ",", "."),
	} {
		if f, err := strconv.ParseFloat(s, 64); err == nil && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

// Ungrounded returns the numbers in text that appear nowhere in facts. Small
// models misread figures (93 % becomes "ninety-nine"), so a text that states
// a number the engine never gave it is not trusted. Whole numbers up to
// smallest are allowed freely, for phrases like "the 3 of us".
func Ungrounded(text, facts string, smallest float64) []string {
	var known []float64
	for _, token := range numberToken.FindAllString(facts, -1) {
		known = append(known, readings(token)...)
	}
	var out []string
	for _, token := range numberToken.FindAllString(text, -1) {
		ok := false
		for _, r := range readings(token) {
			if r <= smallest && r == math.Trunc(r) || slices.ContainsFunc(known, func(k float64) bool { return math.Abs(k-r) < 0.005 }) {
				ok = true
				break
			}
		}
		if !ok {
			out = append(out, token)
		}
	}
	return out
}

// Misnamed returns the names from all that text mentions but that are not in
// allowed. It catches a model that pins a fact on the wrong company.
func Misnamed(text string, all, allowed []string) []string {
	lower := strings.ToLower(text)
	var out []string
	for _, name := range all {
		if name != "" && !slices.Contains(allowed, name) && strings.Contains(lower, strings.ToLower(name)) {
			out = append(out, name)
		}
	}
	return out
}

// Lenient drops the bounds of every number in the schema. llama.cpp's grammar
// enforces the bounds of integers but not of numbers, so a model may miss a
// price limit by a cent; callers that clamp numbers themselves decode with
// the lenient schema instead of throwing the whole reply away.
func Lenient(schema json.RawMessage) json.RawMessage {
	var s any
	dec := json.NewDecoder(bytes.NewReader(schema))
	dec.UseNumber()
	if err := dec.Decode(&s); err != nil {
		return schema
	}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if x["type"] == "number" {
				delete(x, "minimum")
				delete(x, "maximum")
			}
			for _, child := range x {
				walk(child)
			}
		case []any:
			for _, child := range x {
				walk(child)
			}
		}
	}
	walk(s)
	out, err := json.Marshal(s)
	if err != nil {
		return schema
	}
	return out
}
