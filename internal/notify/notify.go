// Package notify pushes the events a player has to react to, such as a
// lawsuit or a takeover attempt, to their phone. It publishes to an ntfy
// server (https://ntfy.sh, or one of your own): each account that turns
// notifications on gets a random topic to subscribe to in the ntfy app.
package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/praetorianer777/bitfamine/internal/config"
	"github.com/praetorianer777/bitfamine/internal/db"
)

const (
	// ViewingSeconds after loading a round a player counts as looking at it.
	ViewingSeconds = 120
	// MaxLines is how many events one push lists.
	MaxLines = 5
	timeout  = 10 * time.Second
)

// texts are the messages per event kind, in German and English. Names in
// braces come from the event's payload.
var texts = map[string]map[string]string{
	"de": {
		"sued":                "{plaintiff} verklagt dich. Bis zur Verhandlung morgen kannst du Stellung nehmen.",
		"verdict":             "Urteil im Verfahren {plaintiff} gegen {defendant}.",
		"offer_received":      "Du hast ein neues Vertragsangebot.",
		"contract_broken":     "Ein Vertrag wurde gebrochen.",
		"contract_cancelled":  "Ein Vertrag wurde gekündigt.",
		"interview_requested": "Der Memory Courier bittet um ein Interview. Du hast einen Tag Zeit.",
		"shares_bought_by":    "{buyer} hat Anteile an dir gekauft und hält jetzt {held} von 100.",
		"takeover_notice":     "Übernahmeversuch! {buyer} hält {held} deiner Anteile und darf in {days} Tagen weiter kaufen.",
		"taken_over":          "{buyer} hat dich übernommen.",
		"poached":             "{poacher} hat dir Ingenieure abgeworben.",
		"spy_caught":          "Ein Spion von {spy} wurde bei dir erwischt.",
		"consortium_invited":  "{from} lädt dich in ein Konsortium ein.",
		"overdrawn":           "Dein Konto ist überzogen.",
		"liquidated":          "Die Bank hat Ware und Gebäude von dir verkauft.",
		"more":                "… und {n} weitere.",
		"test":                "Benachrichtigungen funktionieren.",
	},
	"en": {
		"sued":                "{plaintiff} is suing you. You can file a statement until the hearing tomorrow.",
		"verdict":             "Verdict in {plaintiff} against {defendant}.",
		"offer_received":      "You have a new contract offer.",
		"contract_broken":     "A contract was broken.",
		"contract_cancelled":  "A contract was cancelled.",
		"interview_requested": "The Memory Courier asks for an interview. You have a day.",
		"shares_bought_by":    "{buyer} bought shares of yours and now holds {held} of 100.",
		"takeover_notice":     "Takeover bid! {buyer} holds {held} of your shares and may buy more in {days} days.",
		"taken_over":          "{buyer} took you over.",
		"poached":             "{poacher} poached engineers from you.",
		"spy_caught":          "You caught a spy sent by {spy}.",
		"consortium_invited":  "{from} invites you to a consortium.",
		"overdrawn":           "Your account is overdrawn.",
		"liquidated":          "The bank sold goods and buildings of yours.",
		"more":                "… and {n} more.",
		"test":                "Notifications work.",
	},
}

func text(locale, kind string, payload map[string]any) string {
	table, ok := texts[locale]
	if !ok {
		table = texts["en"]
	}
	if kind == "shares_bought_by" {
		switch {
		case payload["takeover"] == true:
			kind = "taken_over"
		case payload["notice"] == true:
			kind = "takeover_notice"
		}
	}
	out := table[kind]
	for key, value := range payload {
		switch value.(type) {
		case string, float64, int:
			out = strings.ReplaceAll(out, "{"+key+"}", fmt.Sprint(value))
		}
	}
	return out
}

// Notifier sends events to the subscribed accounts.
type Notifier struct {
	DB       *sql.DB
	Settings config.Ntfy
	BaseURL  string

	client http.Client
	// seen is the last event looked at. It is kept in memory only: after a
	// restart, events from before it are old news.
	seen int64
}

// New starts after the events stored so far.
func New(ctx context.Context, conn *sql.DB, settings config.Settings) (*Notifier, error) {
	n := &Notifier{DB: conn, Settings: settings.Ntfy, BaseURL: settings.BaseURL, client: http.Client{Timeout: timeout,
		// A redirect would carry the message, maybe the token, elsewhere.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	var err error
	n.seen, err = n.last(ctx)
	return n, err
}

func (n *Notifier) last(ctx context.Context) (int64, error) {
	var id int64
	err := n.DB.QueryRowContext(ctx, "SELECT COALESCE(MAX(id), 0) FROM game_event").Scan(&id)
	return id, err
}

// Enabled tells whether an ntfy server is configured.
func (n *Notifier) Enabled() bool { return n != nil && n.Settings.URL != "" }

// Work sends what is new every interval until ctx ends.
func (n *Notifier) Work(ctx context.Context, interval time.Duration, log *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if err := n.Once(ctx, time.Now()); err != nil && ctx.Err() == nil {
			log.Error("notifications failed", "err", err)
		}
	}
}

type target struct {
	round int64
	topic string
}

// Once sends one push per player and round for the events since the last
// call. A push that fails is not repeated: the events are in the game anyway.
func (n *Notifier) Once(ctx context.Context, now time.Time) error {
	last, err := n.last(ctx)
	if err != nil {
		return err
	}
	// Rolling back a tick deletes events, and their ids are used again.
	from := min(n.seen, last)
	rows, err := n.DB.QueryContext(ctx, `SELECT e.round_id, e.kind, e.payload_json, r.name, a.notify_topic, a.locale
		FROM game_event e
		JOIN round r ON r.id = e.round_id
		JOIN player p ON p.round_id = e.round_id AND (p.company_id = e.company_id OR (e.kind = 'verdict'
			AND p.company_id IN (json_extract(e.payload_json, '$.plaintiff_id'), json_extract(e.payload_json, '$.defendant_id'))))
		JOIN account a ON a.id = p.account_id
		WHERE e.id > ? AND e.id <= ? AND a.notify_topic != '' AND p.viewed_at < ?
			AND e.kind IN ('sued', 'verdict', 'offer_received', 'contract_broken', 'contract_cancelled', 'interview_requested',
				'shares_bought_by', 'poached', 'spy_caught', 'consortium_invited', 'overdrawn', 'liquidated')
		ORDER BY e.id`, from, last, now.Unix()-ViewingSeconds)
	if err != nil {
		return err
	}
	defer rows.Close()
	lines := map[target][]string{}
	titles := map[target]string{}
	locales := map[target]string{}
	var order []target
	for rows.Next() {
		var to target
		var kind, title, locale string
		var data []byte
		if err := rows.Scan(&to.round, &kind, &data, &title, &to.topic, &locale); err != nil {
			return err
		}
		var payload map[string]any
		if err := json.Unmarshal(data, &payload); err != nil {
			return err
		}
		if _, ok := lines[to]; !ok {
			order = append(order, to)
			titles[to], locales[to] = title, locale
		}
		lines[to] = append(lines[to], text(locale, kind, payload))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	n.seen = last
	var failed error
	for _, to := range order {
		list := lines[to]
		if more := len(list) - MaxLines; more > 0 {
			list = append(list[:MaxLines], text(locales[to], "more", map[string]any{"n": more}))
		}
		err := n.send(ctx, to.topic, titles[to], strings.Join(list, "\n"), fmt.Sprintf("%s/round/%d", n.BaseURL, to.round))
		if err != nil {
			failed = err
		}
	}
	return failed
}

func (n *Notifier) send(ctx context.Context, topic, title, message, link string) error {
	body, err := json.Marshal(map[string]any{"topic": topic, "title": title, "message": message, "click": link})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.Settings.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if n.Settings.Token != "" {
		req.Header.Set("Authorization", "Bearer "+n.Settings.Token)
	}
	resp, err := n.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("ntfy answered %s", resp.Status)
	}
	return nil
}

// Test sends the account a push right away.
func (n *Notifier) Test(ctx context.Context, topic, locale string) error {
	return n.send(ctx, topic, "Bit Famine", text(locale, "test", nil), n.BaseURL)
}

// Topic is the account's topic, empty while its notifications are off.
func Topic(ctx context.Context, q db.Querier, accountID int64) (string, error) {
	var topic string
	err := q.QueryRowContext(ctx, "SELECT notify_topic FROM account WHERE id = ?", accountID).Scan(&topic)
	return topic, err
}

// Subscribe turns the account's notifications on and returns its topic. Who
// knows a topic can read it, so it is random. An account without a language
// takes the given one: the server has no browser to follow.
func Subscribe(ctx context.Context, q db.Querier, accountID int64, locale string) (string, error) {
	if _, ok := texts[locale]; !ok {
		locale = ""
	}
	if _, err := q.ExecContext(ctx, `UPDATE account SET
		notify_topic = CASE notify_topic WHEN '' THEN ? ELSE notify_topic END,
		locale = CASE locale WHEN '' THEN ? ELSE locale END WHERE id = ?`,
		"bitfamine-"+strings.ToLower(rand.Text()), locale, accountID); err != nil {
		return "", err
	}
	return Topic(ctx, q, accountID)
}

// Unsubscribe turns them off; subscribing again gives a new topic.
func Unsubscribe(ctx context.Context, q db.Querier, accountID int64) error {
	_, err := q.ExecContext(ctx, "UPDATE account SET notify_topic = '' WHERE id = ?", accountID)
	return err
}

// Viewed records that the player has the round on screen.
func Viewed(ctx context.Context, q db.Querier, roundID, accountID int64, now time.Time) error {
	_, err := q.ExecContext(ctx, `UPDATE player SET viewed_at = ?1
		WHERE round_id = ?2 AND account_id = ?3 AND viewed_at < ?1 - 30`, now.Unix(), roundID, accountID)
	return err
}
