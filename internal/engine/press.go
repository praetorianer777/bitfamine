package engine

import (
	"strings"
	"unicode/utf8"
)

// Press releases (docs/CONCEPT.md §5.7): a player publishes one a day for a
// fee. The LLM, or a neutral rule when it is off, rates its credibility and
// hype; the engine turns the rating into a day of demand sentiment for the
// item, capped at MaxSentimentBPS, and a small change of reputation.

const (
	PressReleaseCost = 200 * Credit
	MaxRelease       = 400
	// MaxSentimentBPS caps the demand change of all releases about an item.
	MaxSentimentBPS = 500
	// SentimentDays is how long a release moves demand.
	SentimentDays = 1
	MaxRating     = 10
)

// Sentiment is a rated press release moving an item's demand.
type Sentiment struct {
	ReleaseID int64  `json:"release_id"`
	CompanyID int64  `json:"company_id"`
	Item      string `json:"item"`
	BPS       int64  `json:"bps"`
	EndTick   int64  `json:"end_tick"`
}

// SentimentBPS is the demand change of the releases about the item now.
func SentimentBPS(w *World, item string) int64 {
	var sum int64
	for _, s := range w.Market.Sentiment {
		if s.Item == item && w.Tick < s.EndTick {
			sum += s.BPS
		}
	}
	return min(max(sum, -MaxSentimentBPS), MaxSentimentBPS)
}

func pressRelease(w *World, c *Company, p Params) (map[string]any, error) {
	if c.IsNPC {
		return nil, reject("not_a_player")
	}
	text, _ := p["text"].(string)
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > MaxRelease {
		return nil, reject("invalid_text")
	}
	item, _ := p["item"].(string)
	if !isSegmentItem(item) {
		return nil, reject("invalid_item")
	}
	day := w.Tick/w.TicksPerDay + 1
	if c.ReleaseDay == day {
		return nil, reject("release_today")
	}
	if c.Capital < PressReleaseCost {
		return nil, reject("not_enough_capital")
	}
	c.Capital -= PressReleaseCost
	c.ReleaseDay = day
	return map[string]any{"release_id": w.NewID(), "company_id": c.ID, "name": c.Name, "item": item, "text": text,
		"cost": PressReleaseCost}, nil
}

func isSegmentItem(item string) bool {
	for _, i := range SegmentItems {
		if i == item {
			return true
		}
	}
	return false
}

// ReleaseEffect is what a rating does: the demand change in basis points
// and the change of reputation. Hype moves demand as far as it is credible;
// hype nobody believes costs reputation, a credible release earns some.
func ReleaseEffect(credibility, hype int64) (bps, reputation int64) {
	bps = hype * credibility * MaxSentimentBPS / (MaxRating * MaxRating)
	switch {
	case credibility <= 3 && hype >= 7:
		reputation = -2
	case credibility >= 7:
		reputation = 1
	}
	return bps, reputation
}

// rateRelease applies the rating the game queued for nobody's company.
func rateRelease(w *World, p Params, events *[]Event) error {
	release, err := intParam(p, "release_id", 1, 1<<40)
	if err != nil {
		return err
	}
	companyID, err := intParam(p, "company_id", 1, 1<<40)
	if err != nil {
		return err
	}
	credibility, err := intParam(p, "credibility", 0, MaxRating)
	if err != nil {
		return err
	}
	hype, err := intParam(p, "hype", 0, MaxRating)
	if err != nil {
		return err
	}
	item, _ := p["item"].(string)
	c := w.Company(companyID)
	if c == nil || !isSegmentItem(item) {
		return reject("invalid_release")
	}
	for _, s := range w.Market.Sentiment {
		if s.ReleaseID == release {
			return reject("already_rated")
		}
	}
	bps, reputation := ReleaseEffect(credibility, hype)
	kept := w.Market.Sentiment[:0]
	for _, s := range w.Market.Sentiment {
		if w.Tick < s.EndTick {
			kept = append(kept, s)
		}
	}
	w.Market.Sentiment = append(kept, Sentiment{ReleaseID: release, CompanyID: c.ID, Item: item, BPS: bps,
		EndTick: w.Tick + SentimentDays*w.TicksPerDay})
	c.Reputation = clampReputation(c.Reputation + reputation)
	reaction, _ := p["reaction"].(string)
	wire, _ := p["wire"].(bool)
	*events = append(*events, Event{Tick: w.eventTick(), Kind: "release_rated", CompanyID: c.ID, Public: true,
		Payload: map[string]any{"release_id": release, "name": c.Name, "item": item, "credibility": credibility,
			"hype": hype, "bps": bps, "reputation": reputation, "reaction": clip(strings.TrimSpace(reaction), MaxStatement),
			"wire": wire || reaction == ""}})
	return nil
}
