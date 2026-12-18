package llm

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

var actionSchema = json.RawMessage(`{
  "oneOf": [
    {"type": "object", "additionalProperties": false, "required": ["action", "item", "amount", "price"],
     "properties": {
       "action": {"const": "buy"},
       "item": {"enum": ["hbm", "server"]},
       "amount": {"type": "integer", "minimum": 1, "maximum": 2000},
       "price": {"type": "number", "minimum": 0.01},
       "statement": {"type": "string", "maxLength": 20}}},
    {"type": "object", "additionalProperties": false, "required": ["action"],
     "properties": {"action": {"const": "wait"}, "tags": {"type": "array", "maxItems": 2, "items": {"type": "string"}}}}
  ]
}`)

func TestDecodeAcceptsValidReplies(t *testing.T) {
	var out struct {
		Action string  `json:"action"`
		Amount int     `json:"amount"`
		Price  float64 `json:"price"`
	}
	if err := Decode(`{"action":"buy","item":"hbm","amount":2000,"price":24.7,"statement":"Mine."}`, actionSchema, &out); err != nil {
		t.Fatal(err)
	}
	if out.Action != "buy" || out.Amount != 2000 || out.Price != 24.7 {
		t.Errorf("decoded %+v", out)
	}
	if err := Decode(`{"action":"wait","tags":["a","b"]}`, actionSchema, &out); err != nil {
		t.Error(err)
	}
}

func TestDecodeRejectsInvalidReplies(t *testing.T) {
	for reply, want := range map[string]string{
		`{"action":"buy","statement":"2000 HBM please"}`:                                                   "matches no allowed shape",
		`{"action":"buy","item":"dram","amount":5,"price":1}`:                                              "not one of",
		`{"action":"buy","item":"hbm","amount":2001,"price":1}`:                                            "above 2000",
		`{"action":"buy","item":"hbm","amount":2.5,"price":1}`:                                             "want integer",
		`{"action":"buy","item":"hbm","amount":5,"price":0}`:                                               "below 0.01",
		`{"action":"buy","item":"hbm","amount":5,"price":1,"bonus":true}`:                                  "unexpected field bonus",
		`{"action":"buy","item":"hbm","amount":5,"price":1,"statement":"` + strings.Repeat("x", 21) + `"}`: "longer than 20",
		`{"action":"wait","tags":["a","b","c"]}`:                                                           "more than 2 items",
		`{"action":"wait","tags":[1]}`:                                                                     "want string",
		`{"action":"sell"}`:                                                                                "matches no allowed shape",
		`{"action":"wait"} trailing`:                                                                       "not JSON",
		`{"action":"wa`:                                                                                    "not JSON",
	} {
		var out map[string]any
		err := Decode(reply, actionSchema, &out)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err %v, want %q", reply, err, want)
		}
	}
}

func TestValidateOneOfNeedsExactlyOne(t *testing.T) {
	schema := json.RawMessage(`{"oneOf":[{"type":"integer"},{"type":"number"}]}`)
	if err := Validate(schema, json.Number("3")); err == nil || !strings.Contains(err.Error(), "matches 2 shapes") {
		t.Errorf("err %v", err)
	}
	if err := Validate(schema, json.Number("3.5")); err != nil {
		t.Error(err)
	}
}

func TestUngrounded(t *testing.T) {
	facts := `capital 50000.00, hbm ask 24.70, server bid 4.75, demand +12 %, 1500 units`
	for text, want := range map[string][]string{
		"HBM at 24.70 cr, up 12 %!":              nil,
		"HBM bei 24,70 cr, plus 12 %":            nil,
		"We hold 50,000 credits and 1.500 units": nil,
		"Our 3 engineers love 24.7":              nil,
		"HBM at 25 cr, up 99 %":                  {"25", "99"},
		"Only 49.99 left":                        {"49.99"},
	} {
		if got := Ungrounded(text, facts, 10); !slices.Equal(got, want) {
			t.Errorf("%q: got %v, want %v", text, got, want)
		}
	}
}

func TestMisnamed(t *testing.T) {
	all := []string{"Omnivore Compute", "Steves Silizium", "Claude Cache Works"}
	got := Misnamed("Omnivore Compute thanks steves silizium for the chips", all, []string{"Omnivore Compute"})
	if !slices.Equal(got, []string{"Steves Silizium"}) {
		t.Errorf("got %v", got)
	}
}

func TestLenientDropsOnlyNumberBounds(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{` +
		`"price":{"type":"number","minimum":1,"maximum":2},"count":{"type":"integer","minimum":1,"maximum":2}}}`)
	var out map[string]any
	if err := Decode(`{"price":2.01,"count":2}`, Lenient(schema), &out); err != nil {
		t.Errorf("price bound kept: %v", err)
	}
	if err := Decode(`{"price":1.5,"count":3}`, Lenient(schema), &out); err == nil {
		t.Error("integer bound dropped")
	}
}
