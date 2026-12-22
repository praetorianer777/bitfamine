package web

import (
	"net/http"

	"github.com/praetorianer777/bitfamine/internal/auth"
	"github.com/praetorianer777/bitfamine/internal/notify"
)

type notificationView struct {
	// Available is false while the server has no ntfy server configured.
	Available bool   `json:"available"`
	Server    string `json:"server"`
	Topic     string `json:"topic"`
}

func (s *Server) writeNotifications(w http.ResponseWriter, r *http.Request, account *auth.Account) {
	if !s.Notify.Enabled() {
		writeJSON(w, http.StatusOK, notificationView{})
		return
	}
	topic, err := notify.Topic(r.Context(), s.DB, account.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, notificationView{Available: true, Server: s.Notify.Settings.URL, Topic: topic})
}

func (s *Server) notifications(w http.ResponseWriter, r *http.Request, account *auth.Account) {
	s.writeNotifications(w, r, account)
}

func (s *Server) subscribe(w http.ResponseWriter, r *http.Request, account *auth.Account) {
	var body struct {
		Locale string `json:"locale"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	if !s.Notify.Enabled() {
		writeError(w, http.StatusBadRequest, "notifications_off")
		return
	}
	if _, err := notify.Subscribe(r.Context(), s.DB, account.ID, body.Locale); err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeNotifications(w, r, account)
}

func (s *Server) unsubscribe(w http.ResponseWriter, r *http.Request, account *auth.Account) {
	if err := notify.Unsubscribe(r.Context(), s.DB, account.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeNotifications(w, r, account)
}

func (s *Server) testNotification(w http.ResponseWriter, r *http.Request, account *auth.Account) {
	if !s.Notify.Enabled() {
		writeError(w, http.StatusBadRequest, "notifications_off")
		return
	}
	topic, err := notify.Topic(r.Context(), s.DB, account.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if topic == "" {
		writeError(w, http.StatusBadRequest, "notifications_off")
		return
	}
	if err := s.Notify.Test(r.Context(), topic, account.Locale); err != nil {
		s.Log.WarnContext(r.Context(), "test notification failed", "err", err)
		writeError(w, http.StatusBadGateway, "notification_failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"sent": true})
}
