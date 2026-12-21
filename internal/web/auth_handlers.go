package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/praetorianer777/bitfamine/internal/auth"
)

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, account auth.Account) error {
	days := s.Settings.SessionDays
	token, err := auth.CreateSession(r.Context(), s.DB, account.ID, days, s.now())
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   days * 86400,
		HttpOnly: true,
		Secure:   s.Settings.SecureCookies,
		SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	account, err := s.currentAccount(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": account})
}

func (s *Server) setLocale(w http.ResponseWriter, r *http.Request, account *auth.Account) {
	var body struct {
		Locale string `json:"locale"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	if err := auth.SetLocale(r.Context(), s.DB, account.ID, body.Locale); err != nil {
		s.fail(w, r, err)
		return
	}
	account.Locale = body.Locale
	writeJSON(w, http.StatusOK, map[string]any{"account": account})
}

type credentials struct {
	Login          string `json:"login"`
	Password       string `json:"password"`
	PasswordRepeat string `json:"password_repeat"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var body credentials
	if err := readJSON(r, &body); err != nil || len(body.Password) > auth.PasswordMaxLength*4 {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	keys := loginKeys(r, body.Login)
	if wait := s.logins.begin(keys, s.now()); wait > 0 {
		seconds := int(wait.Seconds() + 0.999)
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "too_many_attempts", "retry_after": seconds})
		return
	}
	defer s.logins.done(keys)
	account, err := auth.Authenticate(r.Context(), s.DB, strings.TrimSpace(body.Login), body.Password)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if account == nil {
		s.logins.fail(keys, s.now())
		writeError(w, http.StatusUnauthorized, "wrong_credentials")
		return
	}
	s.logins.succeed(keys)
	if err := s.startSession(w, r, *account); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": account})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(SessionCookie); err == nil && cookie.Value != "" {
		if err := auth.DeleteSession(r.Context(), s.DB, cookie.Value); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.Settings.SecureCookies, SameSite: http.SameSiteLaxMode})
	writeJSON(w, http.StatusOK, map[string]any{"account": nil})
}

func (s *Server) inviteStatus(w http.ResponseWriter, r *http.Request) {
	open, err := auth.InviteIsOpen(r.Context(), s.DB, r.PathValue("token"), s.now())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !open {
		writeError(w, http.StatusNotFound, "invite_invalid")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"open": true})
}

func (s *Server) redeemInvite(w http.ResponseWriter, r *http.Request) {
	var body credentials
	if err := readJSON(r, &body); err != nil || len(body.Password) > auth.PasswordMaxLength*4 {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	if body.Password != body.PasswordRepeat {
		writeError(w, http.StatusBadRequest, "password_mismatch")
		return
	}
	account, err := auth.RedeemInvite(r.Context(), s.DB, r.PathValue("token"),
		strings.TrimSpace(body.Login), body.Password, s.now())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.startSession(w, r, account); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"account": account})
}

type inviteRow struct {
	Note        string  `json:"note"`
	GrantsAdmin bool    `json:"grants_admin"`
	CreatedAt   int64   `json:"created_at"`
	ExpiresAt   int64   `json:"expires_at"`
	UsedAt      *int64  `json:"used_at"`
	UsedBy      *string `json:"used_by"`
}

func (s *Server) listInvites(w http.ResponseWriter, r *http.Request, _ *auth.Account) {
	rows, err := s.DB.QueryContext(r.Context(), `
		SELECT invite.note, invite.grants_admin, invite.created_at, invite.expires_at,
		       invite.used_at, account.login
		FROM invite LEFT JOIN account ON account.id = invite.used_by
		ORDER BY invite.created_at DESC, invite.id DESC LIMIT 50`)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer rows.Close()
	invites := []inviteRow{}
	for rows.Next() {
		var row inviteRow
		if err := rows.Scan(&row.Note, &row.GrantsAdmin, &row.CreatedAt, &row.ExpiresAt,
			&row.UsedAt, &row.UsedBy); err != nil {
			s.fail(w, r, err)
			return
		}
		invites = append(invites, row)
	}
	if err := rows.Err(); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": invites, "now": s.now().Unix()})
}

func (s *Server) createInvite(w http.ResponseWriter, r *http.Request, account *auth.Account) {
	var body struct {
		Note string `json:"note"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	note := strings.TrimSpace(body.Note)
	if len([]rune(note)) > 100 {
		writeError(w, http.StatusBadRequest, "note_too_long")
		return
	}
	token, err := auth.CreateInvite(r.Context(), s.DB,
		auth.InviteOptions{Note: note, CreatedBy: account.ID}, s.now())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{
		"link": s.Settings.BaseURL + "/invite/" + token,
	})
}
