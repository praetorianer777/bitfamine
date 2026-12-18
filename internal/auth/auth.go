// Package auth manages accounts, single-use invites and cookie sessions.
//
// Invite and session tokens are only ever stored as SHA-256 hashes, so a copy of the
// database does not hand out working links or sessions.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/scrypt"

	"github.com/praetorianer777/bitfamine/internal/db"
)

const (
	PasswordMinLength = 10
	PasswordMaxLength = 256

	scryptN = 1 << 14
	scryptR = 8
	scryptP = 1
)

var loginPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,32}$`)

// Locales the UI is translated into. An empty locale means "follow the browser".
var Locales = []string{"de", "en"}

// Error is a refusal the player can act on. Code is stable and machine-readable;
// the frontend translates it.
type Error struct{ Code string }

func (e *Error) Error() string { return e.Code }

func (e *Error) RefusalCode() string { return e.Code }

func refuse(code string) error { return &Error{Code: code} }

type Account struct {
	ID      int64  `json:"id"`
	Login   string `json:"login"`
	IsAdmin bool   `json:"is_admin"`
	Locale  string `json:"locale"`
}

func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	rand.Read(salt)
	digest, err := scrypt.Key([]byte(password), salt, scryptN, scryptR, scryptP, 64)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("scrypt$%d$%d$%d$%x$%x", scryptN, scryptR, scryptP, salt, digest), nil
}

func VerifyPassword(password, stored string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 6 || parts[0] != "scrypt" {
		return false
	}
	n, errN := strconv.Atoi(parts[1])
	r, errR := strconv.Atoi(parts[2])
	p, errP := strconv.Atoi(parts[3])
	salt, errS := hex.DecodeString(parts[4])
	want, errD := hex.DecodeString(parts[5])
	if errors.Join(errN, errR, errP, errS, errD) != nil || len(want) == 0 {
		return false
	}
	got, err := scrypt.Key([]byte(password), salt, n, r, p, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash makes logins for unknown accounts cost the same as wrong passwords.
var dummyHash = func() string {
	h, err := HashPassword(newToken(16))
	if err != nil {
		panic(err)
	}
	return h
}()

func newToken(size int) string {
	b := make([]byte, size)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

type InviteOptions struct {
	DaysValid   int
	GrantsAdmin bool
	Note        string
	CreatedBy   int64
}

// CreateInvite stores an invite and returns its plain token, which cannot be
// recovered later.
func CreateInvite(ctx context.Context, conn *sql.DB, opts InviteOptions, now time.Time) (string, error) {
	days := opts.DaysValid
	if days <= 0 {
		days = 7
	}
	var createdBy any
	if opts.CreatedBy != 0 {
		createdBy = opts.CreatedBy
	}
	token := newToken(24)
	_, err := conn.ExecContext(ctx,
		`INSERT INTO invite (token_hash, grants_admin, note, created_by, created_at, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		tokenHash(token), opts.GrantsAdmin, opts.Note, createdBy,
		now.Unix(), now.Unix()+int64(days)*86400)
	return token, err
}

func InviteIsOpen(ctx context.Context, conn *sql.DB, token string, now time.Time) (bool, error) {
	var one int
	err := conn.QueryRowContext(ctx,
		"SELECT 1 FROM invite WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?",
		tokenHash(token), now.Unix()).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func ValidateCredentials(login, password string) error {
	if !loginPattern.MatchString(login) {
		return refuse("invalid_login")
	}
	length := utf8.RuneCountInString(password)
	if length < PasswordMinLength || length > PasswordMaxLength {
		return refuse("password_length")
	}
	return nil
}

// RedeemInvite creates an account from an open invite and consumes the invite in
// the same transaction.
func RedeemInvite(ctx context.Context, conn *sql.DB, token, login, password string, now time.Time) (Account, error) {
	if err := ValidateCredentials(login, password); err != nil {
		return Account{}, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return Account{}, err
	}
	account := Account{Login: login}
	err = db.Tx(ctx, conn, func(tx *sql.Tx) error {
		var inviteID int64
		err := tx.QueryRowContext(ctx,
			`SELECT id, grants_admin FROM invite
			 WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?`,
			tokenHash(token), now.Unix()).Scan(&inviteID, &account.IsAdmin)
		if errors.Is(err, sql.ErrNoRows) {
			return refuse("invite_invalid")
		}
		if err != nil {
			return err
		}
		var taken int
		if err := tx.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM account WHERE login = ?", login).Scan(&taken); err != nil {
			return err
		}
		if taken > 0 {
			return refuse("login_taken")
		}
		res, err := tx.ExecContext(ctx,
			"INSERT INTO account (login, password_hash, is_admin, created_at) VALUES (?, ?, ?, ?)",
			login, hash, account.IsAdmin, now.Unix())
		if err != nil {
			return err
		}
		if account.ID, err = res.LastInsertId(); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE invite SET used_at = ?, used_by = ? WHERE id = ?",
			now.Unix(), account.ID, inviteID)
		return err
	})
	return account, err
}

// Authenticate returns the account for a login and password, or nil if they do
// not match.
func Authenticate(ctx context.Context, conn *sql.DB, login, password string) (*Account, error) {
	var account Account
	var hash string
	err := conn.QueryRowContext(ctx,
		"SELECT id, login, password_hash, is_admin, locale FROM account WHERE login = ?", login).
		Scan(&account.ID, &account.Login, &hash, &account.IsAdmin, &account.Locale)
	if errors.Is(err, sql.ErrNoRows) {
		VerifyPassword(password, dummyHash)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !VerifyPassword(password, hash) {
		return nil, nil
	}
	return &account, nil
}

func CreateSession(ctx context.Context, conn *sql.DB, accountID int64, days int, now time.Time) (string, error) {
	token := newToken(32)
	_, err := conn.ExecContext(ctx,
		"INSERT INTO session (token_hash, account_id, created_at, expires_at) VALUES (?, ?, ?, ?)",
		tokenHash(token), accountID, now.Unix(), now.Unix()+int64(days)*86400)
	return token, err
}

func AccountForSession(ctx context.Context, conn *sql.DB, token string, now time.Time) (*Account, error) {
	var account Account
	err := conn.QueryRowContext(ctx,
		`SELECT account.id, account.login, account.is_admin, account.locale FROM session
		 JOIN account ON account.id = session.account_id
		 WHERE session.token_hash = ? AND session.expires_at > ?`,
		tokenHash(token), now.Unix()).
		Scan(&account.ID, &account.Login, &account.IsAdmin, &account.Locale)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &account, nil
}

func DeleteSession(ctx context.Context, conn *sql.DB, token string) error {
	_, err := conn.ExecContext(ctx, "DELETE FROM session WHERE token_hash = ?", tokenHash(token))
	return err
}

func PurgeExpired(ctx context.Context, conn *sql.DB, now time.Time) error {
	_, err := conn.ExecContext(ctx, "DELETE FROM session WHERE expires_at <= ?", now.Unix())
	return err
}

func SetLocale(ctx context.Context, conn *sql.DB, accountID int64, locale string) error {
	if locale != "" && !slices.Contains(Locales, locale) {
		return refuse("invalid_locale")
	}
	_, err := conn.ExecContext(ctx, "UPDATE account SET locale = ? WHERE id = ?", locale, accountID)
	return err
}
