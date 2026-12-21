package web_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/praetorianer777/bitfamine/internal/config"
)

func TestAdminsManageLLMBackendsWithoutSeeingKeys(t *testing.T) {
	var gotKey, gotModel string
	llmServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("Authorization")
		var body struct {
			Model string `json:"model"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		gotModel = body.Model
		fmt.Fprint(w, `{"model":"served","choices":[{"message":{"content":"{\"headline\":\"HBM up\"}"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(llmServer.Close)

	c := newClient(t)
	c.server.Settings.LLM = config.LLM{Model: "small", Backends: map[string]config.LLM{"q5": {URL: "http://10.0.0.5:8080", Model: "qwen"}}}
	c.login("root", true)

	save := func(name string, body map[string]any) (int, map[string]any) {
		return c.do("PUT", "/api/admin/llm-backends/"+name, body)
	}
	if status, body := save("router", map[string]any{"url": llmServer.URL + "/v1", "key": "sk-test-123", "model": "big", "slots": 2}); status != 200 {
		t.Fatalf("save: %d %v", status, body)
	}
	if status, body := save("router", map[string]any{"url": llmServer.URL, "model": "bigger", "slots": 2, "thinking": []string{"courier"}}); status != 200 {
		t.Fatalf("edit: %d %v", status, body)
	}
	if status, body := save("q5", map[string]any{"url": "http://x"}); status != 400 || body["error"] != "backend_configured" {
		t.Errorf("environment backend changed: %d %v", status, body)
	}
	if status, body := save("Bad Name", map[string]any{"url": "http://x"}); status != 400 || body["error"] != "invalid_backend_name" {
		t.Errorf("bad name: %d %v", status, body)
	}

	status, list := c.do("GET", "/api/admin/llm-backends", nil)
	raw, _ := json.Marshal(list)
	if status != 200 || strings.Contains(string(raw), "sk-test") || strings.Contains(string(raw), "10.0.0.5") {
		t.Fatalf("list leaks a key or private address: %d %s", status, raw)
	}
	backends := list["backends"].([]any)
	router := backends[1].(map[string]any)
	if len(backends) != 2 || router["model"] != "bigger" || router["has_key"] != true || router["url"] != llmServer.URL ||
		backends[0].(map[string]any)["configured"] != true {
		t.Fatalf("backends %v", backends)
	}

	status, test := c.do("POST", "/api/admin/llm-backends/router/test", map[string]any{})
	if status != 200 || test["ok"] != true || test["headline"] != "HBM up" || gotKey != "Bearer sk-test-123" || gotModel != "bigger" {
		t.Fatalf("test: %d %v, key %q model %q", status, test, gotKey, gotModel)
	}

	round := c.newRound()
	players := fmt.Sprintf("/api/admin/rounds/%d/llm-players", round)
	if status, body := c.do("POST", players, map[string]any{"archetype": "fab_startup", "style": "hbm", "model": "router"}); status != 201 {
		t.Fatalf("add on a stored backend: %d %v", status, body)
	}
	if status, _ := c.do("DELETE", "/api/admin/llm-backends/router", map[string]any{}); status != 200 {
		t.Fatalf("delete: %d", status)
	}
	_, models := c.do("GET", fmt.Sprintf("/api/admin/rounds/%d/llm-models", round), nil)
	if company := models["companies"].([]any)[0].(map[string]any); company["backend"] != "" {
		t.Errorf("company still on a deleted backend: %v", company)
	}
	if status, _ := c.do("DELETE", "/api/admin/llm-backends/router", map[string]any{}); status != 404 {
		t.Errorf("second delete: %d", status)
	}
	if status, _ := c.do("POST", "/api/admin/llm-backends/router/test", map[string]any{}); status != 404 {
		t.Errorf("test of a deleted backend: %d", status)
	}
}
