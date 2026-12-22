package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/bitfamine/internal/config"
	"github.com/praetorianer777/bitfamine/internal/db/dbtest"
)

func TestEveryTextExistsInBothLanguages(t *testing.T) {
	names := regexp.MustCompile(`\{\w+\}`)
	for kind, de := range texts["de"] {
		en, ok := texts["en"][kind]
		if !ok || len(names.FindAllString(de, -1)) != len(names.FindAllString(en, -1)) {
			t.Errorf("%s: %q and %q", kind, de, en)
		}
	}
	if len(texts["de"]) != len(texts["en"]) {
		t.Error("the languages differ in their texts")
	}
}

func TestPlayersGetOnePushForWhatHappened(t *testing.T) {
	ctx := context.Background()
	conn := dbtest.Open(t)
	type push struct{ Topic, Title, Message, Click string }
	var got []push
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("no token sent")
		}
		var p push
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Error(err)
		}
		got = append(got, p)
	}))
	defer server.Close()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := conn.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO round (id, name, seed, tick_minutes, total_ticks, created_at) VALUES (1, 'Famine', 's', 15, 96, 0)`)
	for i, name := range []string{"anna", "ben", "cleo"} {
		exec(`INSERT INTO account (id, login, password_hash, created_at) VALUES (?, ?, '', 0)`, i+1, name)
		exec(`INSERT INTO player (round_id, account_id, company_id, joined_at) VALUES (1, ?, ?, 0)`, i+1, i+11)
	}
	event := func(kind string, company any, payload string) {
		t.Helper()
		exec(`INSERT INTO game_event (round_id, tick, kind, company_id, payload_json, public) VALUES (1, 1, ?, ?, ?, 0)`,
			kind, company, payload)
	}
	anna, err := Subscribe(ctx, conn, 1, "de")
	if err != nil {
		t.Fatal(err)
	}
	ben, err := Subscribe(ctx, conn, 2, "en")
	if err != nil || anna == ben {
		t.Fatalf("topics %q and %q, %v", anna, ben, err)
	}
	event("sued", 11, `{"plaintiff":"Old News"}`)

	n, err := New(ctx, conn, config.Settings{BaseURL: "http://game", Ntfy: config.Ntfy{URL: server.URL, Token: "secret"}})
	if err != nil {
		t.Fatal(err)
	}
	event("sued", 11, `{"plaintiff":"Chipwerk"}`)
	event("shares_bought_by", 11, `{"buyer":"Chipwerk","held":30,"days":3,"notice":true}`)
	event("payroll", 11, `{}`)
	event("sued", 13, `{"plaintiff":"Chipwerk"}`)
	event("verdict", nil, `{"plaintiff_id":12,"defendant_id":13,"plaintiff":"Ben","defendant":"Cleo"}`)
	now := time.Now()
	if err := n.Once(ctx, now); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("pushes %+v, want one each for anna and ben", got)
	}
	if p := got[0]; p.Topic != anna || p.Title != "Famine" || p.Click != "http://game/round/1" ||
		!strings.HasPrefix(p.Message, "Chipwerk verklagt dich") || !strings.Contains(p.Message, "\nÜbernahmeversuch! Chipwerk hält 30") {
		t.Errorf("anna got %+v", p)
	}
	if p := got[1]; p.Topic != ben || p.Message != "Verdict in Ben against Cleo." {
		t.Errorf("ben got %+v", p)
	}

	got = nil
	if err := n.Once(ctx, now); err != nil || len(got) != 0 {
		t.Errorf("sent again: %+v, %v", got, err)
	}
	if err := Viewed(ctx, conn, 1, 1, now); err != nil {
		t.Fatal(err)
	}
	if err := Unsubscribe(ctx, conn, 2); err != nil {
		t.Fatal(err)
	}
	event("poached", 11, `{"poacher":"X"}`)
	event("poached", 12, `{"poacher":"X"}`)
	if err := n.Once(ctx, now); err != nil || len(got) != 0 {
		t.Errorf("sent to someone watching or unsubscribed: %+v, %v", got, err)
	}
	event("overdrawn", 11, `{}`)
	if err := n.Once(ctx, now.Add(2*ViewingSeconds*time.Second)); err != nil || len(got) != 1 {
		t.Errorf("after leaving: %+v, %v", got, err)
	}
}
