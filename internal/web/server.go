// Package web serves the JSON API under /api and the built React frontend.
package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/praetorianer777/bitfamine/internal/auth"
	"github.com/praetorianer777/bitfamine/internal/config"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/llmbackend"
	"github.com/praetorianer777/bitfamine/internal/notify"
)

const (
	SessionCookie = "bf_session"
	maxBodyBytes  = 64 << 10
)

type Server struct {
	DB       *sql.DB
	Settings config.Settings
	// Frontend holds the built single-page app; index.html is served for every
	// path that is not a file, so client-side routes survive a reload.
	Frontend fs.FS
	Now      func() time.Time
	Log      *slog.Logger
	// Jobs runs LLM jobs; admins can wait for NPC turns while advancing.
	Jobs *jobs.Queue
	// LLMBackends hands the queue the LLM servers again after an admin
	// changes them; nil when no queue runs.
	LLMBackends *llmbackend.Registry

	// Notify sends push notifications; nil or without a server it is off.
	Notify *notify.Notifier

	logins loginLimiter
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)

	mux.HandleFunc("GET /api/me", s.me)
	mux.HandleFunc("PUT /api/me/locale", s.authed(s.setLocale))
	mux.HandleFunc("GET /api/me/notifications", s.authed(s.notifications))
	mux.HandleFunc("PUT /api/me/notifications", s.authed(s.subscribe))
	mux.HandleFunc("DELETE /api/me/notifications", s.authed(s.unsubscribe))
	mux.HandleFunc("POST /api/me/notifications/test", s.authed(s.testNotification))
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", s.logout)
	mux.HandleFunc("GET /api/invites/{token}", s.inviteStatus)
	mux.HandleFunc("POST /api/invites/{token}", s.redeemInvite)
	mux.HandleFunc("GET /api/rounds", s.authed(s.listRounds))
	mux.HandleFunc("POST /api/rounds/{id}/join", s.authed(s.joinRound))
	mux.HandleFunc("GET /api/rounds/{id}", s.authed(s.roundView))
	mux.HandleFunc("GET /api/rounds/{id}/results", s.authed(s.roundResults))
	mux.HandleFunc("GET /api/rounds/{id}/courier", s.authed(s.roundCourier))
	mux.HandleFunc("POST /api/rounds/{id}/seen", s.authed(s.markSeen))
	mux.HandleFunc("POST /api/rounds/{id}/actions", s.authed(s.submitAction))
	mux.HandleFunc("DELETE /api/rounds/{id}/actions/{action}", s.authed(s.withdrawAction))
	mux.HandleFunc("GET /api/admin/rounds", s.admin(s.adminListRounds))
	mux.HandleFunc("POST /api/admin/rounds", s.admin(s.adminCreateRound))
	mux.HandleFunc("POST /api/admin/rounds/{id}/{op}", s.admin(s.adminRoundOperation))
	mux.HandleFunc("DELETE /api/admin/rounds/{id}", s.admin(s.adminDeleteRound))
	mux.HandleFunc("POST /api/admin/rounds/{id}/bots", s.admin(s.adminAddBot))
	mux.HandleFunc("POST /api/admin/rounds/{id}/npcs", s.admin(s.adminAddNPC))
	mux.HandleFunc("POST /api/admin/rounds/{id}/llm-players", s.admin(s.adminAddLLMPlayer))
	mux.HandleFunc("GET /api/admin/rounds/{id}/llm-models", s.admin(s.adminLLMModels))
	mux.HandleFunc("PUT /api/admin/rounds/{id}/llm-models/{company}", s.admin(s.adminSetLLMModel))
	mux.HandleFunc("GET /api/admin/llm", s.admin(s.adminLLMLog))
	mux.HandleFunc("GET /api/admin/llm-backends", s.admin(s.adminListBackends))
	mux.HandleFunc("PUT /api/admin/llm-backends/{name}", s.admin(s.adminSaveBackend))
	mux.HandleFunc("DELETE /api/admin/llm-backends/{name}", s.admin(s.adminDeleteBackend))
	mux.HandleFunc("POST /api/admin/llm-backends/{name}/test", s.admin(s.adminTestBackend))
	mux.HandleFunc("GET /api/admin/llm/calls/{id}", s.admin(s.adminLLMCall))
	mux.HandleFunc("GET /api/admin/invites", s.admin(s.listInvites))
	mux.HandleFunc("POST /api/admin/invites", s.admin(s.createInvite))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found")
	})

	mux.Handle("/", s.frontend())
	return securityHeaders(sameOriginWrites(mux))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; "+
			"object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		// Invite links carry their token in the path; never leak it to other sites.
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// sameOriginWrites is the CSRF guard: state-changing API calls must be JSON, which a
// foreign page cannot send without a CORS preflight that this server never answers,
// and if the browser names an Origin it has to be this host.
func sameOriginWrites(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead ||
			!strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mediaType != "application/json" {
			writeError(w, http.StatusUnsupportedMediaType, "json_required")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host != r.Host {
				writeError(w, http.StatusForbidden, "cross_origin")
				return
			}
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func readJSON(r *http.Request, into any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("trailing data")
	}
	return nil
}

// refusal is an error the player caused and can act on, such as a taken login.
type refusal interface {
	error
	RefusalCode() string
}

// fail answers with the refusal code of err, or logs err and answers 500.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var refused refusal
	if errors.As(err, &refused) {
		status := http.StatusBadRequest
		if refused.RefusalCode() == "not_found" {
			status = http.StatusNotFound
		}
		writeError(w, status, refused.RefusalCode())
		return
	}
	s.Log.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "err", err)
	writeError(w, http.StatusInternalServerError, "internal")
}

type accountKey struct{}

func (s *Server) currentAccount(r *http.Request) (*auth.Account, error) {
	if account, ok := r.Context().Value(accountKey{}).(*auth.Account); ok {
		return account, nil
	}
	cookie, err := r.Cookie(SessionCookie)
	if err != nil || cookie.Value == "" {
		return nil, nil
	}
	return auth.AccountForSession(r.Context(), s.DB, cookie.Value, s.now())
}

type accountHandler func(w http.ResponseWriter, r *http.Request, account *auth.Account)

func (s *Server) authed(next accountHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		account, err := s.currentAccount(r)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if account == nil {
			writeError(w, http.StatusUnauthorized, "login_required")
			return
		}
		ctx := context.WithValue(r.Context(), accountKey{}, account)
		next(w, r.WithContext(ctx), account)
	}
}

func (s *Server) admin(next accountHandler) http.HandlerFunc {
	return s.authed(func(w http.ResponseWriter, r *http.Request, account *auth.Account) {
		if !account.IsAdmin {
			writeError(w, http.StatusForbidden, "admin_required")
			return
		}
		next(w, r, account)
	})
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	if err := s.DB.PingContext(r.Context()); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) frontend() http.Handler {
	files := http.FileServerFS(s.Frontend)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name != "" && name != "index.html" {
			if info, err := fs.Stat(s.Frontend, name); err == nil && !info.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					// Vite puts a content hash into every asset file name.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		index, err := fs.ReadFile(s.Frontend, "index.html")
		if err != nil {
			http.Error(w, "The frontend is not built. Run `npm run build` in frontend/.",
				http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(index)
	})
}
