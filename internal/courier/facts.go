// Package courier writes the Memory Courier, the daily trade paper: the
// engine's facts of the day before, ranked, and the LLM's text around them,
// or the facts alone for the client's templates when the LLM is off.
package courier

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/praetorianer777/bitfamine/internal/db"
	"github.com/praetorianer777/bitfamine/internal/deal"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/score"
)

// MaxFacts is how many facts an edition reports.
const MaxFacts = 8

// Fact is one thing that happened. Money is in cents.
type Fact struct {
	Kind    string `json:"kind"`
	Company string `json:"company,omitempty"`
	Other   string `json:"other,omitempty"`
	Item    string `json:"item,omitempty"`
	Event   string `json:"event,omitempty"`
	Amount  int64  `json:"amount,omitempty"`
	Days    int64  `json:"days,omitempty"`
	Percent int64  `json:"percent,omitempty"`
	Price   int64  `json:"price,omitempty"`
	Value   int64  `json:"value,omitempty"`
	Level   int64  `json:"level,omitempty"`
	Text    string `json:"text,omitempty"`
	weight  int64
}

// Describe is the fact as the LLM reads it.
func (f Fact) Describe() string {
	cr := engine.FormatCredits
	switch f.Kind {
	case "world_event":
		return fmt.Sprintf("World event %s: %s %+d %% for %d days (%s).", f.Event, deal.ItemName(f.Item), f.Percent, f.Days, f.Text)
	case "campaign":
		return fmt.Sprintf("%s runs a campaign for its %s: customers for %d more units a day, for %d days.", f.Company, deal.ItemName(f.Item), f.Amount, f.Days)
	case "price_move":
		return fmt.Sprintf("The price of %s moved %+d %% to %s cr.", deal.ItemName(f.Item), f.Percent, cr(f.Price))
	case "volume":
		return fmt.Sprintf("The most traded item was %s: %d units for %s cr.", deal.ItemName(f.Item), f.Amount, cr(f.Value))
	case "contract_signed":
		return fmt.Sprintf("%s signed to deliver %d %s a day for %d days to %s at %s cr each.",
			f.Company, f.Amount, deal.ItemName(f.Item), f.Days, f.Other, cr(f.Price))
	case "contract_broken":
		return fmt.Sprintf("The %s contract between %s (seller) and %s (buyer) broke.", deal.ItemName(f.Item), f.Company, f.Other)
	case "liquidated":
		return fmt.Sprintf("The bank sold off assets of %s, whose capital stayed below zero.", f.Company)
	case "construction":
		return fmt.Sprintf("%s finished a %s at level %d.", f.Company, strings.ReplaceAll(f.Event, "_", " "), f.Level)
	case "statement":
		return fmt.Sprintf("%s said: %q", f.Company, f.Text)
	case "press":
		return fmt.Sprintf("%s put out a press release about %s; credibility %d of 10, hype %d of 10.",
			f.Company, deal.ItemName(f.Item), f.Amount, f.Level)
	case "consortium":
		return fmt.Sprintf("%s founded the consortium %q.", f.Company, f.Text)
	case "consortium_joined":
		return fmt.Sprintf("%s joined the consortium %q.", f.Company, f.Text)
	case "betrayal":
		return fmt.Sprintf("Betrayal: %s emptied the treasury of the consortium %q (%s cr) and left.",
			f.Company, f.Text, cr(f.Value))
	case "takeover":
		return fmt.Sprintf("Takeover: %s now holds %d of 100 shares of %s, which plays on as its subsidiary.",
			f.Company, f.Amount, f.Other)
	case "takeover_notice":
		return fmt.Sprintf("Takeover bid: %s announced that it holds %d of 100 shares of %s, which now has a few days to defend itself.",
			f.Company, f.Amount, f.Other)
	case "independence":
		return fmt.Sprintf("%s bought back its shares and is independent of %s again.", f.Company, f.Other)
	case "focus":
		return fmt.Sprintf("%s will from now on specialise as a %s.", f.Company,
			map[string]string{engine.FocusMass: "mass producer", engine.FocusTech: "technology leader", engine.FocusTrade: "trading house"}[f.Event])
	case "tender_awarded":
		return fmt.Sprintf("%s won the tender for %d %s at %s cr each and has to deliver in time.", f.Company, f.Amount, deal.ItemName(f.Item), cr(f.Price))
	case "tender_failed":
		return fmt.Sprintf("%s failed to deliver the %d %s of its tender and lost its deposit.", f.Company, f.Amount, deal.ItemName(f.Item))
	case "gray_scandal":
		return fmt.Sprintf("Scandal: %d %s that %s bought on the gray market turned out to be relabeled %s.",
			f.Amount, deal.ItemName(f.Item), f.Company, deal.ItemName(f.Other))
	case "interview":
		return fmt.Sprintf("%s gave the Courier an interview about %s and said: %q", f.Company,
			strings.ReplaceAll(f.Event, "_", " "), f.Text)
	case "no_comment":
		return fmt.Sprintf("%s declined to comment on %s.", f.Company, strings.ReplaceAll(f.Event, "_", " "))
	case "verdict":
		return fmt.Sprintf("Court: in the %s suit of %s against %s the verdict is %s; damages %s cr.",
			f.Text, f.Company, f.Other, strings.ReplaceAll(f.Event, "_", " "), cr(f.Value))
	case "antitrust":
		return fmt.Sprintf("The regulator fined %s %s cr for price dumping.", f.Company, cr(f.Value))
	case "rumor":
		claims := map[string]string{"low_cash": "is short of cash", "hoarding": "is hoarding " + deal.ItemName(f.Item),
			"expanding": "is quietly expanding", "contract_trouble": "is struggling to deliver on a contract"}
		return fmt.Sprintf("Gossip, unconfirmed: it is whispered that %s %s.", f.Company, claims[f.Event])
	case "leader":
		return fmt.Sprintf("%s leads the round, worth %s cr.", f.Company, cr(f.Value))
	}
	return ""
}

// Gather collects the facts of the day that ended at the world's tick, a
// midnight, most important first.
func Gather(ctx context.Context, q db.Querier, roundID int64, w *engine.World) ([]Fact, error) {
	from, to := w.Tick-w.TicksPerDay, w.Tick
	name := func(id int64) string {
		if c := w.Company(id); c != nil {
			return c.Name
		}
		return ""
	}
	var facts []Fact
	rows, err := q.QueryContext(ctx, `SELECT kind, COALESCE(company_id, 0), payload_json FROM game_event
		WHERE round_id = ? AND tick > ? AND tick <= ?
		AND kind IN ('world_event', 'campaign_started', 'statement', 'liquidated', 'building_completed', 'trade', 'release_rated', 'rumor', 'antitrust_fine', 'verdict', 'interview_published', 'interview_declined', 'gray_scandal', 'tender_awarded', 'tender_failed', 'focus_chosen', 'takeover', 'takeover_notice', 'independence', 'consortium_founded', 'consortium_joined', 'consortium_betrayed') ORDER BY id`,
		roundID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	volume := map[string][2]int64{}
	for rows.Next() {
		var kind string
		var company int64
		var data []byte
		if err := rows.Scan(&kind, &company, &data); err != nil {
			return nil, err
		}
		var p struct {
			Kind     string `json:"kind"`
			Item     string `json:"item"`
			Percent  int64  `json:"percent"`
			Days     int64  `json:"days"`
			Headline string `json:"headline"`
			Text     string `json:"text"`
			Level    int64  `json:"level"`
			Amount   int64  `json:"amount"`
			Price    int64  `json:"price"`
			Hype     int64  `json:"hype"`
			Reaction string `json:"reaction"`
			Cred     int64  `json:"credibility"`
			Subject  int64  `json:"subject"`
			Fine     int64  `json:"fine"`
			Verdict  string `json:"verdict"`
			Plaint   string `json:"plaintiff"`
			Defend   string `json:"defendant"`
			Damages  int64  `json:"damages"`
			Topic    string `json:"topic"`
			Answer   string `json:"answer"`
			Rep      int64  `json:"reputation"`
			Real     string `json:"real"`
			Parent   string `json:"parent"`
			Sub      string `json:"subsidiary"`
			Held     int64  `json:"held"`
			Name     string `json:"name"`
			Focus    string `json:"focus"`
			Cons     string `json:"consortium"`
			Founder  string `json:"founder"`
			Units    int64  `json:"units"`
			Buyer    string `json:"buyer"`
			Target   string `json:"target"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return nil, err
		}
		switch kind {
		case "world_event":
			facts = append(facts, Fact{Kind: kind, Event: p.Kind, Item: p.Item, Percent: p.Percent, Days: p.Days,
				Text: p.Headline, weight: 90})
		case "campaign_started":
			facts = append(facts, Fact{Kind: "campaign", Company: name(company), Item: p.Item, Amount: p.Units, Days: p.Days, weight: 60})
		case "statement":
			facts = append(facts, Fact{Kind: kind, Company: name(company), Text: p.Text, weight: 30})
		case "liquidated":
			facts = append(facts, Fact{Kind: kind, Company: name(company), weight: 85})
		case "building_completed":
			if p.Level >= 3 || p.Kind == "data_hall" || p.Kind == "fab" {
				facts = append(facts, Fact{Kind: "construction", Company: name(company), Event: p.Kind, Level: p.Level,
					weight: 30 + p.Level})
			}
		case "release_rated":
			facts = append(facts, Fact{Kind: "press", Company: name(company), Item: p.Item, Amount: p.Cred, Level: p.Hype,
				Text: p.Reaction, weight: 35 + p.Hype})
		case "consortium_founded":
			facts = append(facts, Fact{Kind: "consortium", Company: p.Founder, Text: p.Cons, weight: 50})
		case "consortium_joined":
			facts = append(facts, Fact{Kind: "consortium_joined", Company: p.Name, Text: p.Cons, weight: 45})
		case "consortium_betrayed":
			facts = append(facts, Fact{Kind: "betrayal", Company: p.Name, Text: p.Cons, Value: p.Amount, weight: 95})
		case "takeover":
			facts = append(facts, Fact{Kind: "takeover", Company: p.Parent, Other: p.Sub, Amount: p.Held, weight: 95})
		case "takeover_notice":
			facts = append(facts, Fact{Kind: "takeover_notice", Company: p.Buyer, Other: p.Target, Amount: p.Held, weight: 85})
		case "independence":
			facts = append(facts, Fact{Kind: "independence", Company: p.Name, Other: p.Parent, weight: 80})
		case "focus_chosen":
			facts = append(facts, Fact{Kind: "focus", Company: p.Name, Event: p.Focus, weight: 78})
		case "tender_awarded", "tender_failed":
			facts = append(facts, Fact{Kind: kind, Company: p.Name, Item: p.Item, Amount: p.Units, Price: p.Price, weight: 75})
		case "gray_scandal":
			facts = append(facts, Fact{Kind: "gray_scandal", Company: name(company), Item: p.Item, Other: p.Real,
				Amount: p.Units, weight: 80})
		case "interview_published":
			facts = append(facts, Fact{Kind: "interview", Company: name(company), Event: p.Topic,
				Text: clipRunes(p.Answer, 240), Value: p.Rep, weight: 70})
		case "interview_declined":
			facts = append(facts, Fact{Kind: "no_comment", Company: name(company), Event: p.Topic, weight: 40})
		case "verdict":
			facts = append(facts, Fact{Kind: "verdict", Company: p.Plaint, Other: p.Defend, Event: p.Verdict,
				Value: p.Damages, Text: p.Kind, weight: 75})
		case "antitrust_fine":
			facts = append(facts, Fact{Kind: "antitrust", Company: name(company), Value: p.Fine, weight: 80})
		case "rumor":
			facts = append(facts, Fact{Kind: "rumor", Company: name(p.Subject), Event: p.Kind, Item: p.Item, weight: 25})
		case "trade":
			v := volume[p.Item]
			volume[p.Item] = [2]int64{v[0] + p.Amount, v[1] + p.Amount*p.Price}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var top string
	for item, v := range volume {
		if top == "" || v[1] > volume[top][1] || v[1] == volume[top][1] && item < top {
			top = item
		}
	}
	if top != "" {
		facts = append(facts, Fact{Kind: "volume", Item: top, Amount: volume[top][0], Value: volume[top][1], weight: 20})
	}
	for _, item := range engine.SegmentItems {
		h := w.Market.History[item]
		if len(h) < 2 || h[len(h)-2] == 0 {
			continue
		}
		before, now := h[len(h)-2], h[len(h)-1]
		if pct := (now - before) * 100 / before; pct >= 10 || pct <= -10 {
			facts = append(facts, Fact{Kind: "price_move", Item: item, Percent: pct, Price: now, weight: 45 + min(40, abs(pct))})
		}
	}
	for _, k := range w.Contracts {
		t := k.Terms
		switch {
		case k.SignedTick > from && k.SignedTick <= to:
			facts = append(facts, Fact{Kind: "contract_signed", Company: name(t.Seller), Other: name(t.Buyer), Item: t.Item,
				Amount: t.UnitsPerDay, Days: t.Days, Price: t.Price, weight: 55 + min(20, t.UnitsPerDay*t.Days*t.Price/(10_000*engine.Credit))})
		case k.Status == engine.ContractBroken && k.EndTick > from && k.EndTick <= to:
			facts = append(facts, Fact{Kind: "contract_broken", Company: name(t.Seller), Other: name(t.Buyer), Item: t.Item, weight: 70})
		}
	}
	if standings := score.Compute(w).Standings; len(standings) > 0 {
		facts = append(facts, Fact{Kind: "leader", Company: standings[0].Name, Value: standings[0].Value, weight: 40})
	}
	slices.SortStableFunc(facts, func(a, b Fact) int { return cmp.Compare(b.weight, a.weight) })
	statements := 0
	facts = slices.DeleteFunc(facts, func(f Fact) bool {
		if f.Kind != "statement" {
			return false
		}
		statements++
		return statements > 2
	})
	return facts[:min(len(facts), MaxFacts)], nil
}

func abs(n int64) int64 { return max(n, -n) }

// Bundle is the facts as the LLM reads them, one per line.
func Bundle(day int64, facts []Fact) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Facts of day %d:\n", day)
	for _, f := range facts {
		fmt.Fprintf(&b, "- %s\n", f.Describe())
	}
	if len(facts) == 0 {
		b.WriteString("- A quiet day: nothing of note happened.\n")
	}
	return b.String()
}

// Names are the companies the facts mention.
func Names(facts []Fact) []string {
	var out []string
	for _, f := range facts {
		for _, n := range []string{f.Company, f.Other} {
			if n != "" && !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out
}

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
