package engine

import (
	"fmt"
	"hash/fnv"
	"strings"
	"unicode/utf8"
)

// Interviews (docs/CONCEPT.md §5.8): when a player was in the news the day
// before, the Courier's journalist may ask for an interview. The LLM asks
// the questions and rates the answer on fixed scales; the engine turns the
// rating into a bounded change of reputation. A player who lets the
// deadline pass is printed as declining to comment.

const (
	MaxInterviewAnswer = 600
	// InterviewPercent is the chance a player in the news is asked.
	InterviewPercent = 50
	// InterviewGapDays is the least number of days between two interviews
	// of a company.
	InterviewGapDays = 4
	// MaxInterviewSwing bounds the reputation an interview moves.
	MaxInterviewSwing = 3
	DeclinePenalty    = 1
	MaxQuestions      = 3
	MaxQuestion       = 200
)

// InterviewScales are what the LLM rates an answer on, 0 to MaxRating.
var InterviewScales = []string{"evasive", "honest", "arrogant", "funny"}

type Interview struct {
	ID        int64 `json:"id"`
	CompanyID int64 `json:"company_id"`
	// Topic is why the company is in the news: a kind of evidence against
	// it, press_release, lawsuit or rumor.
	Topic        string   `json:"topic"`
	AskedTick    int64    `json:"asked_tick"`
	DeadlineTick int64    `json:"deadline_tick"`
	Questions    []string `json:"questions,omitempty"`
	Answer       string   `json:"answer,omitempty"`
	// Status is requested, answered, published or declined.
	Status     string           `json:"status"`
	Ratings    map[string]int64 `json:"ratings,omitempty"`
	Reputation int64            `json:"reputation"`
}

// Interview finds an interview by id.
func (w *World) Interview(id int64) *Interview {
	for i := range w.Interviews {
		if w.Interviews[i].ID == id {
			return &w.Interviews[i]
		}
	}
	return nil
}

// OpenInterview is the company's interview waiting for an answer, if any.
func (w *World) OpenInterview(companyID int64) *Interview {
	for i := range w.Interviews {
		if iv := &w.Interviews[i]; iv.CompanyID == companyID && iv.Status == "requested" {
			return iv
		}
	}
	return nil
}

// InterviewSwing is what a rating does to reputation.
func InterviewSwing(r map[string]int64) int64 {
	return min(max((r["honest"]+r["funny"]-r["evasive"]-r["arrogant"])/4, -MaxInterviewSwing), MaxInterviewSwing)
}

// newsTopic is why the company was in the news the day before, or "".
func newsTopic(w *World, c *Company) string {
	since := w.Tick - w.TicksPerDay
	for i := len(w.Evidence) - 1; i >= 0; i-- {
		if e := w.Evidence[i]; e.Offender == c.ID && e.Tick >= since {
			return e.Kind
		}
	}
	for _, l := range w.Lawsuits {
		if (l.Plaintiff == c.ID || l.Defendant == c.ID) && (l.FiledTick >= since || l.HearingTick >= since && l.HearingTick < w.Tick) {
			return "lawsuit"
		}
	}
	if c.ReleaseDay == w.Tick/w.TicksPerDay {
		return "press_release"
	}
	for _, r := range w.Market.Rumors {
		if r.Subject == c.ID && r.Tick >= since {
			return "rumor"
		}
	}
	return ""
}

// requestInterviews runs at midnight: it closes interviews past their
// deadline and asks players who were in the news.
func requestInterviews(w *World, events *[]Event) {
	for i := range w.Interviews {
		iv := &w.Interviews[i]
		if iv.Status != "requested" || w.Tick < iv.DeadlineTick {
			continue
		}
		iv.Status = "declined"
		iv.Reputation = -DeclinePenalty
		c := w.Company(iv.CompanyID)
		if c == nil {
			continue
		}
		c.Reputation = clampReputation(c.Reputation - DeclinePenalty)
		*events = append(*events, Event{Tick: w.eventTick(), Kind: "interview_declined", CompanyID: c.ID, Public: true,
			Payload: map[string]any{"interview_id": iv.ID, "name": c.Name, "topic": iv.Topic, "reputation": -DeclinePenalty}})
	}
	for i := range w.Companies {
		c := &w.Companies[i]
		if c.IsNPC || c.Strategy != "" || w.OpenInterview(c.ID) != nil || recentlyInterviewed(w, c.ID) {
			continue
		}
		topic := newsTopic(w, c)
		if topic == "" {
			continue
		}
		h := fnv.New64a()
		fmt.Fprintf(h, "%s/interview/%d/%d", w.RoundSeed, w.Tick, c.ID)
		if h.Sum64()%100 >= InterviewPercent {
			continue
		}
		iv := Interview{ID: w.NewID(), CompanyID: c.ID, Topic: topic, AskedTick: w.Tick,
			DeadlineTick: w.Tick + w.TicksPerDay, Status: "requested"}
		w.Interviews = append(w.Interviews, iv)
		*events = append(*events, Event{Tick: w.eventTick(), Kind: "interview_requested", CompanyID: c.ID,
			Payload: map[string]any{"interview_id": iv.ID, "company_id": c.ID, "name": c.Name, "topic": topic,
				"deadline_tick": iv.DeadlineTick}})
	}
}

func recentlyInterviewed(w *World, companyID int64) bool {
	for _, iv := range w.Interviews {
		if iv.CompanyID == companyID && w.Tick-iv.AskedTick < InterviewGapDays*w.TicksPerDay {
			return true
		}
	}
	return false
}

func answerInterview(w *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "interview_id", 1, 1<<40)
	if err != nil {
		return nil, err
	}
	iv := w.Interview(id)
	if iv == nil || iv.CompanyID != c.ID || iv.Status != "requested" {
		return nil, reject("invalid_interview_id")
	}
	text, _ := p["text"].(string)
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > MaxInterviewAnswer {
		return nil, reject("invalid_text")
	}
	iv.Answer, iv.Status = text, "answered"
	return map[string]any{"interview_id": iv.ID, "company_id": c.ID, "name": c.Name, "topic": iv.Topic,
		"questions": iv.Questions, "text": text}, nil
}

// askInterview stores the questions the game queued for nobody's company.
func askInterview(w *World, p Params) error {
	id, err := intParam(p, "interview_id", 1, 1<<40)
	if err != nil {
		return err
	}
	iv := w.Interview(id)
	if iv == nil || iv.Status != "requested" || len(iv.Questions) > 0 {
		return reject("invalid_interview_id")
	}
	raw, _ := p["questions"].([]any)
	if len(raw) == 0 || len(raw) > MaxQuestions {
		return reject("invalid_questions")
	}
	for _, q := range raw {
		s, _ := q.(string)
		if s = strings.TrimSpace(s); s == "" {
			return reject("invalid_questions")
		}
		iv.Questions = append(iv.Questions, clip(s, MaxQuestion))
	}
	return nil
}

// rateInterview applies the rating the game queued for nobody's company.
func rateInterview(w *World, p Params, events *[]Event) error {
	id, err := intParam(p, "interview_id", 1, 1<<40)
	if err != nil {
		return err
	}
	iv := w.Interview(id)
	if iv == nil || iv.Status != "answered" {
		return reject("invalid_interview_id")
	}
	ratings := map[string]int64{}
	for _, scale := range InterviewScales {
		if ratings[scale], err = intParam(p, scale, 0, MaxRating); err != nil {
			return err
		}
	}
	c := w.Company(iv.CompanyID)
	if c == nil {
		return reject("unknown_company")
	}
	iv.Ratings, iv.Status, iv.Reputation = ratings, "published", InterviewSwing(ratings)
	c.Reputation = clampReputation(c.Reputation + iv.Reputation)
	headline, _ := p["headline"].(string)
	headline = clip(strings.TrimSpace(headline), MaxStatement)
	*events = append(*events, Event{Tick: w.eventTick(), Kind: "interview_published", CompanyID: c.ID, Public: true,
		Payload: map[string]any{"interview_id": iv.ID, "name": c.Name, "topic": iv.Topic, "questions": iv.Questions,
			"answer": iv.Answer, "ratings": ratings, "reputation": iv.Reputation, "headline": headline,
			"wire": headline == ""}})
	return nil
}
