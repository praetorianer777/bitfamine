package llmbackend

import (
	"errors"
	"testing"
	"time"

	"github.com/praetorianer777/bitfamine/internal/config"
	"github.com/praetorianer777/bitfamine/internal/db/dbtest"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
)

func TestNormalizeFillsDefaultsAndRefusesWhatCannotWork(t *testing.T) {
	b, err := Normalize(Backend{Name: " Router ", URL: "https://openrouter.ai/api/v1/", Thinking: []string{"npc_turn", " ", "courier", "npc_turn"}})
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "router" || b.URL != "https://openrouter.ai/api" || b.Slots != 1 || b.TimeoutSeconds != DefaultTimeoutSeconds ||
		len(b.Thinking) != 2 || b.Thinking[0] != "courier" {
		t.Errorf("normalized %+v", b)
	}
	for reason, bad := range map[string]Backend{
		"invalid_backend_name":    {Name: "no spaces", URL: "http://x"},
		"invalid_backend_url":     {Name: "a", URL: "ftp://x"},
		"invalid_backend_slots":   {Name: "a", URL: "http://x", Slots: MaxSlots + 1},
		"invalid_backend_timeout": {Name: "a", URL: "http://x", TimeoutSeconds: 5},
	} {
		var invalid *ErrInvalid
		if _, err := Normalize(bad); !errors.As(err, &invalid) || invalid.Reason != reason {
			t.Errorf("%+v: %v, want %s", bad, err, reason)
		}
	}
}

func TestSaveKeepsTheKeyAndLeavesEnvironmentBackendsAlone(t *testing.T) {
	ctx, conn, now := t.Context(), dbtest.Open(t), time.Unix(1_800_000_000, 0)
	env := map[string]config.LLM{"q5": {URL: "http://q5", Model: "qwen", Slots: 2, Timeout: time.Minute}}
	if _, err := Save(ctx, conn, env, Backend{Name: "router", URL: "https://r", Key: "secret", Model: "a"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := Save(ctx, conn, env, Backend{Name: "router", URL: "https://r", Model: "b"}, now); err != nil {
		t.Fatal(err)
	}
	var invalid *ErrInvalid
	if _, err := Save(ctx, conn, env, Backend{Name: "router", URL: "https://elsewhere", Model: "b"}, now); !errors.As(err, &invalid) || invalid.Reason != "backend_key_required" {
		t.Errorf("the stored key would go to a new address: %v", err)
	}
	if _, err := Save(ctx, conn, env, Backend{Name: "q5", URL: "https://elsewhere"}, now); err == nil {
		t.Error("an environment backend was overwritten")
	}
	all, err := All(ctx, conn, env)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || !all[0].Configured || all[0].TimeoutSeconds != 60 || all[1].Key != "secret" || all[1].Model != "b" {
		t.Fatalf("all %+v", all)
	}
	for name, want := range map[string]bool{"": true, "q5": true, "router": true, "gone": false} {
		if ok, err := Exists(ctx, conn, env, name); err != nil || ok != want {
			t.Errorf("exists %q: %v, %v", name, ok, err)
		}
	}
}

func TestDeleteMovesCompaniesBackToTheMainServer(t *testing.T) {
	ctx, conn, now := t.Context(), dbtest.Open(t), time.Unix(1_800_000_000, 0)
	if _, err := Save(ctx, conn, nil, Backend{Name: "router", URL: "https://r"}, now); err != nil {
		t.Fatal(err)
	}
	round, err := game.CreateRound(ctx, conn, "R", 15, 35, "seed", now)
	if err != nil {
		t.Fatal(err)
	}
	company, err := game.AddLLMPlayer(ctx, conn, round, "", "fab_startup", "hbm", "router", now)
	if err != nil {
		t.Fatal(err)
	}
	if found, err := Delete(ctx, conn, "router"); err != nil || !found {
		t.Fatalf("delete: %v, %v", found, err)
	}
	if backend, err := game.LLMModel(ctx, conn, round, company); err != nil || backend != "" {
		t.Errorf("company still on %q (%v)", backend, err)
	}
	if found, _ := Delete(ctx, conn, "router"); found {
		t.Error("deleted twice")
	}
}

func TestReloadKeepsClientsWhoseSettingsHold(t *testing.T) {
	ctx, conn, now := t.Context(), dbtest.Open(t), time.Unix(1_800_000_000, 0)
	queue := &jobs.Queue{}
	r := &Registry{DB: conn, Queue: queue, BaseWorkers: 2,
		Env: map[string]config.LLM{"q5": {URL: "http://q5", Slots: 2}}}
	for _, name := range []string{"a", "b"} {
		if _, err := Save(ctx, conn, r.Env, Backend{Name: name, URL: "https://" + name, Slots: 3}, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	before := queue.Backends
	if len(before) != 3 {
		t.Fatalf("backends %v", before)
	}
	if _, err := Save(ctx, conn, r.Env, Backend{Name: "b", URL: "https://b", Slots: 3, Model: "new", Thinking: []string{"courier"}}, now); err != nil {
		t.Fatal(err)
	}
	if err := r.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	after := queue.Backends
	if after["a"].LLM != before["a"].LLM || after["q5"].LLM != before["q5"].LLM {
		t.Error("an unchanged backend got a new client")
	}
	if after["b"].LLM == before["b"].LLM || !after["b"].Thinking["courier"] {
		t.Error("a changed backend kept its old client")
	}
}
