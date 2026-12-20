package web_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/praetorianer777/bitfamine/internal/auth"
	"github.com/praetorianer777/bitfamine/internal/config"
	"github.com/praetorianer777/bitfamine/internal/db/dbtest"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/npc"
	"github.com/praetorianer777/bitfamine/internal/web"
)

const password = "correct horse battery"

type client struct {
	t      *testing.T
	base   string
	http   *http.Client
	conn   *sql.DB
	server *web.Server
}

func newClient(t *testing.T) *client {
	t.Helper()
	conn := dbtest.Open(t)
	server := &web.Server{
		DB:       conn,
		Settings: config.Settings{BaseURL: "http://game.test", SessionDays: 30},
		Frontend: fstest.MapFS{
			"index.html":      {Data: []byte("<!doctype html><div id=root></div>")},
			"assets/app-1.js": {Data: []byte("console.log(1)")},
		},
		Log:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Jobs: &jobs.Queue{DB: conn, Handlers: map[string]jobs.Handler{game.NPCTurnJob: npc.Handler()}},
	}
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	return &client{t: t, base: ts.URL, http: &http.Client{Jar: jar}, conn: conn, server: server}
}

func (c *client) do(method, path string, body any) (int, map[string]any) {
	c.t.Helper()
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	}
	req, _ := http.NewRequest(method, c.base+path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	var decoded map[string]any
	json.NewDecoder(resp.Body).Decode(&decoded)
	return resp.StatusCode, decoded
}

func (c *client) invite(admin bool) string {
	c.t.Helper()
	token, err := auth.CreateInvite(context.Background(), c.conn,
		auth.InviteOptions{GrantsAdmin: admin}, time.Now())
	if err != nil {
		c.t.Fatal(err)
	}
	return token
}

func (c *client) register(token, login string) (int, map[string]any) {
	return c.do("POST", "/api/invites/"+token,
		map[string]string{"login": login, "password": password, "password_repeat": password})
}

func TestHealthz(t *testing.T) {
	c := newClient(t)
	status, body := c.do("GET", "/healthz", nil)
	if status != 200 || body["status"] != "ok" {
		t.Fatalf("%d %v", status, body)
	}
}

func TestAnonymousHasNoAccount(t *testing.T) {
	c := newClient(t)
	status, body := c.do("GET", "/api/me", nil)
	if status != 200 || body["account"] != nil {
		t.Fatalf("%d %v", status, body)
	}
	if status, body := c.do("GET", "/api/admin/invites", nil); status != 401 ||
		body["error"] != "login_required" {
		t.Fatalf("%d %v", status, body)
	}
}

func TestRegisterViaInviteLogsIn(t *testing.T) {
	c := newClient(t)
	token := c.invite(false)
	if status, _ := c.do("GET", "/api/invites/"+token, nil); status != 200 {
		t.Fatalf("open invite answered %d", status)
	}
	if status, body := c.register(token, "alice"); status != 201 {
		t.Fatalf("%d %v", status, body)
	}
	_, body := c.do("GET", "/api/me", nil)
	if account, _ := body["account"].(map[string]any); account["login"] != "alice" {
		t.Fatalf("me: %v", body)
	}
	if status, _ := c.do("GET", "/api/invites/"+token, nil); status != 404 {
		t.Fatalf("used invite answered %d", status)
	}
}

func TestRegisterWithMismatchedPasswords(t *testing.T) {
	c := newClient(t)
	status, body := c.do("POST", "/api/invites/"+c.invite(false), map[string]string{
		"login": "alice", "password": password, "password_repeat": password + "x"})
	if status != 400 || body["error"] != "password_mismatch" {
		t.Fatalf("%d %v", status, body)
	}
}

func TestLoginAndLogout(t *testing.T) {
	c := newClient(t)
	c.register(c.invite(false), "alice")
	c.do("POST", "/api/logout", map[string]string{})

	status, body := c.do("POST", "/api/login", map[string]string{"login": "alice", "password": "nope nope nope"})
	if status != 401 || body["error"] != "wrong_credentials" {
		t.Fatalf("%d %v", status, body)
	}
	if status, _ := c.do("POST", "/api/login", map[string]string{"login": "alice", "password": password}); status != 200 {
		t.Fatalf("login answered %d", status)
	}
	if _, body := c.do("GET", "/api/me", nil); body["account"] == nil {
		t.Fatal("not logged in after login")
	}
	c.do("POST", "/api/logout", map[string]string{})
	if _, body := c.do("GET", "/api/me", nil); body["account"] != nil {
		t.Fatal("still logged in after logout")
	}
}

func TestWritesMustBeJSONFromThisOrigin(t *testing.T) {
	c := newClient(t)
	resp, err := c.http.Post(c.base+"/api/login", "application/x-www-form-urlencoded",
		strings.NewReader("login=alice&password=x"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("form post answered %d", resp.StatusCode)
	}

	req, _ := http.NewRequest("POST", c.base+"/api/logout", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	resp, err = c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin post answered %d", resp.StatusCode)
	}
}

func TestLocaleIsStoredOnTheAccount(t *testing.T) {
	c := newClient(t)
	c.register(c.invite(false), "alice")
	if status, body := c.do("PUT", "/api/me/locale", map[string]string{"locale": "de"}); status != 200 {
		t.Fatalf("%d %v", status, body)
	}
	_, body := c.do("GET", "/api/me", nil)
	if account, _ := body["account"].(map[string]any); account["locale"] != "de" {
		t.Fatalf("me: %v", body)
	}
	if status, body := c.do("PUT", "/api/me/locale", map[string]string{"locale": "xx"}); status != 400 ||
		body["error"] != "invalid_locale" {
		t.Fatalf("%d %v", status, body)
	}
}

func TestAdminEndpointsNeedAdmin(t *testing.T) {
	c := newClient(t)
	c.register(c.invite(false), "alice")
	if status, _ := c.do("GET", "/api/admin/invites", nil); status != 403 {
		t.Fatalf("non-admin got %d", status)
	}
}

func TestAdminCanCreateInvites(t *testing.T) {
	c := newClient(t)
	c.register(c.invite(true), "root")
	status, body := c.do("POST", "/api/admin/invites", map[string]string{"note": "for bob"})
	link, _ := body["link"].(string)
	if status != 201 || !strings.HasPrefix(link, "http://game.test/invite/") {
		t.Fatalf("%d %v", status, body)
	}
	_, body = c.do("GET", "/api/admin/invites", nil)
	invites, _ := body["invites"].([]any)
	if len(invites) != 2 || invites[0].(map[string]any)["note"] != "for bob" {
		t.Fatalf("invites: %v", body)
	}

	c.do("POST", "/api/logout", map[string]string{})
	token := strings.TrimPrefix(link, "http://game.test/invite/")
	if status, _ := c.register(token, "bob"); status != 201 {
		t.Fatalf("bob could not register: %d", status)
	}
}

func TestFrontendFallsBackToIndex(t *testing.T) {
	c := newClient(t)
	for _, path := range []string{"/", "/invite/abc", "/round/3"} {
		resp, err := c.http.Get(c.base + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(string(body), `id=root`) {
			t.Errorf("%s: %d %q", path, resp.StatusCode, body)
		}
		if resp.Header.Get("Content-Security-Policy") == "" {
			t.Errorf("%s: no CSP header", path)
		}
	}
	resp, err := c.http.Get(c.base + "/assets/app-1.js")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !strings.Contains(resp.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("asset cache header %q", resp.Header.Get("Cache-Control"))
	}
	if status, _ := c.do("GET", "/api/nope", nil); status != 404 {
		t.Errorf("unknown api path answered %d", status)
	}
}

func TestLoginsLockAfterRepeatedFailures(t *testing.T) {
	c := newClient(t)
	c.register(c.invite(false), "alice")
	c.do("POST", "/api/logout", map[string]string{})
	for i := range web.FreeLoginFailures {
		if status, _ := c.do("POST", "/api/login", map[string]string{"login": "alice", "password": "wrong guess " + strconv.Itoa(i)}); status != 401 {
			t.Fatalf("failure %d answered %d", i, status)
		}
	}
	status, body := c.do("POST", "/api/login", map[string]string{"login": "Alice", "password": password})
	if status != 429 || body["error"] != "too_many_attempts" || body["retry_after"].(float64) < 1 {
		t.Fatalf("locked login: %d %v", status, body)
	}
}
