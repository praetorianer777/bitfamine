package auth_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/bitfamine/internal/auth"
	"github.com/praetorianer777/bitfamine/internal/db/dbtest"
)

const password = "correct horse battery"

var (
	ctx = context.Background()
	t0  = time.Unix(1_000_000, 0)
)

func code(err error) string {
	var refusal *auth.Error
	if errors.As(err, &refusal) {
		return refusal.Code
	}
	if err != nil {
		return "unexpected: " + err.Error()
	}
	return ""
}

func TestPasswordRoundtrip(t *testing.T) {
	stored, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if !auth.VerifyPassword(password, stored) {
		t.Error("correct password refused")
	}
	if auth.VerifyPassword("wrong password", stored) {
		t.Error("wrong password accepted")
	}
	if auth.VerifyPassword(password, "garbage") {
		t.Error("garbage hash accepted")
	}
}

// Accounts created by the earlier Python version must keep working.
func TestVerifiesPythonHashes(t *testing.T) {
	stored := "scrypt$16384$8$1$000102030405060708090a0b0c0d0e0f$" +
		"e96ec6ba8c63a23698220f37c7fc042925d430c7feadec9ceb04af03cabb9f2f" +
		"1cad3fcfbd59a87b9872dc79dac9824a2cfac809032b2acd343d16464bf99488"
	if !auth.VerifyPassword(password, stored) {
		t.Fatal("python hash refused")
	}
}

func TestInviteIsSingleUse(t *testing.T) {
	conn := dbtest.Open(t)
	token, _ := auth.CreateInvite(ctx, conn, auth.InviteOptions{}, t0)
	account, err := auth.RedeemInvite(ctx, conn, token, "alice", password, t0)
	if err != nil || account.Login != "alice" || account.IsAdmin {
		t.Fatalf("%+v, %v", account, err)
	}
	_, err = auth.RedeemInvite(ctx, conn, token, "bob", password, t0)
	if code(err) != "invite_invalid" {
		t.Fatalf("second use: %v", err)
	}
}

func TestAdminInviteGrantsAdmin(t *testing.T) {
	conn := dbtest.Open(t)
	token, _ := auth.CreateInvite(ctx, conn, auth.InviteOptions{GrantsAdmin: true}, t0)
	account, err := auth.RedeemInvite(ctx, conn, token, "root", password, t0)
	if err != nil || !account.IsAdmin {
		t.Fatalf("%+v, %v", account, err)
	}
}

func TestExpiredInviteIsRefused(t *testing.T) {
	conn := dbtest.Open(t)
	token, _ := auth.CreateInvite(ctx, conn, auth.InviteOptions{DaysValid: 1}, t0)
	later := t0.Add(24 * time.Hour)
	if open, _ := auth.InviteIsOpen(ctx, conn, token, later); open {
		t.Error("expired invite is open")
	}
	_, err := auth.RedeemInvite(ctx, conn, token, "alice", password, later)
	if code(err) != "invite_invalid" {
		t.Fatalf("got %v", err)
	}
}

func TestInviteTokensAreNotStoredInPlain(t *testing.T) {
	conn := dbtest.Open(t)
	token, _ := auth.CreateInvite(ctx, conn, auth.InviteOptions{}, t0)
	var stored string
	conn.QueryRow("SELECT token_hash FROM invite").Scan(&stored)
	if stored == token || strings.Contains(stored, token) {
		t.Fatal("token stored in plain")
	}
}

func TestDuplicateLoginKeepsInviteOpen(t *testing.T) {
	conn := dbtest.Open(t)
	first, _ := auth.CreateInvite(ctx, conn, auth.InviteOptions{}, t0)
	if _, err := auth.RedeemInvite(ctx, conn, first, "alice", password, t0); err != nil {
		t.Fatal(err)
	}
	token, _ := auth.CreateInvite(ctx, conn, auth.InviteOptions{}, t0)
	_, err := auth.RedeemInvite(ctx, conn, token, "ALICE", password, t0)
	if code(err) != "login_taken" {
		t.Fatalf("got %v", err)
	}
	if open, _ := auth.InviteIsOpen(ctx, conn, token, t0); !open {
		t.Fatal("invite was consumed by a failed registration")
	}
}

func TestInvalidCredentialsAreRefused(t *testing.T) {
	cases := []struct{ login, password, code string }{
		{"ab", password, "invalid_login"},
		{"has space", password, "invalid_login"},
		{"<b>", password, "invalid_login"},
		{"alice", "short", "password_length"},
		{"alice", strings.Repeat("x", auth.PasswordMaxLength+1), "password_length"},
	}
	conn := dbtest.Open(t)
	for _, c := range cases {
		token, _ := auth.CreateInvite(ctx, conn, auth.InviteOptions{}, t0)
		_, err := auth.RedeemInvite(ctx, conn, token, c.login, c.password, t0)
		if code(err) != c.code {
			t.Errorf("%q/%d chars: got %v, want %s", c.login, len(c.password), err, c.code)
		}
		if open, _ := auth.InviteIsOpen(ctx, conn, token, t0); !open {
			t.Errorf("%q: invite consumed", c.login)
		}
	}
}

func TestAuthenticate(t *testing.T) {
	conn := dbtest.Open(t)
	token, _ := auth.CreateInvite(ctx, conn, auth.InviteOptions{}, t0)
	auth.RedeemInvite(ctx, conn, token, "alice", password, t0)
	for _, login := range []string{"alice", "Alice"} {
		account, err := auth.Authenticate(ctx, conn, login, password)
		if err != nil || account == nil || account.Login != "alice" {
			t.Errorf("%s: %+v, %v", login, account, err)
		}
	}
	if account, _ := auth.Authenticate(ctx, conn, "alice", "wrong password"); account != nil {
		t.Error("wrong password accepted")
	}
	if account, _ := auth.Authenticate(ctx, conn, "nobody", password); account != nil {
		t.Error("unknown login accepted")
	}
}

func TestSessionLifecycle(t *testing.T) {
	conn := dbtest.Open(t)
	invite, _ := auth.CreateInvite(ctx, conn, auth.InviteOptions{}, t0)
	account, _ := auth.RedeemInvite(ctx, conn, invite, "alice", password, t0)
	token, err := auth.CreateSession(ctx, conn, account.ID, 1, t0)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := auth.AccountForSession(ctx, conn, token, t0.Add(time.Second))
	if got == nil || *got != account {
		t.Fatalf("got %+v, want %+v", got, account)
	}
	if got, _ := auth.AccountForSession(ctx, conn, token, t0.Add(24*time.Hour)); got != nil {
		t.Error("expired session still valid")
	}
	auth.DeleteSession(ctx, conn, token)
	if got, _ := auth.AccountForSession(ctx, conn, token, t0.Add(time.Second)); got != nil {
		t.Error("deleted session still valid")
	}
}

func TestSetLocale(t *testing.T) {
	conn := dbtest.Open(t)
	invite, _ := auth.CreateInvite(ctx, conn, auth.InviteOptions{}, t0)
	account, _ := auth.RedeemInvite(ctx, conn, invite, "alice", password, t0)
	if err := auth.SetLocale(ctx, conn, account.ID, "de"); err != nil {
		t.Fatal(err)
	}
	if code(auth.SetLocale(ctx, conn, account.ID, "fr")) != "invalid_locale" {
		t.Error("unknown locale accepted")
	}
	got, _ := auth.Authenticate(ctx, conn, "alice", password)
	if got.Locale != "de" {
		t.Fatalf("locale %q", got.Locale)
	}
}
