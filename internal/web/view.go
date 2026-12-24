package web

import (
	"cmp"
	"github.com/praetorianer777/bitfamine/internal/advisor"
	"slices"

	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/score"
)

// roundView is everything the company dashboard shows, computed on the server so
// the frontend never duplicates game rules.
type roundView struct {
	Round roundSummary `json:"round"`
	Now   int64        `json:"now"`
	// RoundTime is the second of round time the view shows; ready_at and
	// started_at of buildings count on the same clock.
	RoundTime  int64               `json:"round_time"`
	NextTickAt *int64              `json:"next_tick_at"`
	Day        int64               `json:"day"`
	Company    companyView         `json:"company"`
	Load       loadView            `json:"load"`
	Buildings  []buildingView      `json:"buildings"`
	BuildQueue []queuedView        `json:"build_queue"`
	Options    []buildOption       `json:"build_options"`
	Market     []marketRow         `json:"market"`
	Orders     []engine.Order      `json:"orders"`
	Queued     []game.QueuedAction `json:"queued"`
	Events     []game.StoredEvent  `json:"events"`
	// News are the latest public statements of NPC corporations and world
	// events, newest first.
	News []game.StoredEvent `json:"news"`
	// Rumors are the rumors going round, with their truth only for those
	// who checked them.
	Rumors []rumorView `json:"rumors"`
	// Gray are the gray market's listings; the quality only for companies
	// that tested them.
	Gray []grayView `json:"gray"`
	// Tenders are the big orders of the last days, newest first; rivals' bids
	// stay secret.
	Tenders []tenderView `json:"tenders"`
	Focus   focusView    `json:"focus"`
	// Consortiums are all consortiums with their members; the treasury and
	// deposits only of the viewer's own.
	Consortiums []consortiumView `json:"consortiums"`
	// Shares are the player companies' share registers.
	Shares []shareView `json:"shares"`
	// Interview is the Courier's interview waiting for the company's answer.
	Interview *engine.Interview `json:"interview,omitempty"`
	// Lawsuits are the cases the company is party to, newest first.
	Lawsuits []lawsuitView `json:"lawsuits"`
	// Evidence counts, per rival and kind of suit, the evidence the company
	// could sue over now.
	Evidence map[int64]map[string]int `json:"evidence"`
	// Advisor is the company's latest note from its advisor.
	Advisor *advisor.Note `json:"advisor"`
	// WorldEvents are the world events running now or announced.
	WorldEvents []engine.WorldEvent `json:"world_events"`
	Campaigns   []campaignView      `json:"campaigns"`
	Companies   []companyRef        `json:"companies"`
	Rules       rules               `json:"rules"`
	Production  production          `json:"production"`
	Research    researchView        `json:"research"`
	Megaproject megaprojectView     `json:"megaproject"`
	Progress    progress            `json:"progress"`
	// Standing is the company's score as if the round ended now.
	Standing standingView `json:"standing"`
	// Costs forecasts what the company pays at the coming midnight.
	Costs engine.Costs `json:"costs"`
	Since *sinceView   `json:"since"`
	// Offers are the open contract offers from and to the company.
	Offers    []offerView       `json:"offers"`
	Contracts []engine.Contract `json:"contracts"`
}

// offerView is an offer with the party that has no contract slot for it, if
// one has none.
type offerView struct {
	engine.Offer
	Blocked string `json:"blocked,omitempty"`
}

type contractRules struct {
	Slots               int64 `json:"slots"`
	MaxOpenOffers       int   `json:"max_open_offers"`
	MaxOfferRounds      int64 `json:"max_offer_rounds"`
	MaxUnitsPerDay      int64 `json:"max_units_per_day"`
	MaxDays             int64 `json:"max_days"`
	MaxStartInDays      int64 `json:"max_start_in_days"`
	MaxPrepayBPS        int64 `json:"max_prepay_bps"`
	MaxPenaltyMultiple  int64 `json:"max_penalty_multiple"`
	ReputationFulfilled int64 `json:"reputation_fulfilled"`
	// ReputationValue is the least a contract must be worth to earn reputation.
	ReputationValue  int64 `json:"reputation_value"`
	ReputationBreach int64 `json:"reputation_breach"`
	ReputationCancel int64 `json:"reputation_cancel"`
	MaxStatement     int   `json:"max_message"`
}

type standingView struct {
	Rank         int   `json:"rank"`
	Of           int   `json:"of"`
	Score        int64 `json:"score"`
	Value        int64 `json:"value"`
	Market       int64 `json:"market"`
	Reputation   int64 `json:"reputation"`
	Project      int64 `json:"project"`
	Tender       int64 `json:"tender"`
	CompanyValue int64 `json:"company_value"`
	// Max are the points each part can bring.
	Max map[string]int64 `json:"max"`
}

func standingOf(w *engine.World, companyID int64) standingView {
	all := score.Compute(w).Standings
	for _, s := range all {
		if s.CompanyID == companyID {
			return standingView{Rank: s.Rank, Of: len(all), Score: s.Score, Value: s.ValuePoints,
				Market: s.MarketPoints, Reputation: s.ReputationPoints, Project: s.ProjectPoints, Tender: s.TenderPoints, CompanyValue: s.Value,
				Max: map[string]int64{"value": score.ValuePoints, "market": score.MarketPoints,
					"reputation": score.ReputationPoints, "project": score.ProjectPoints, "tender": score.TenderPoints}}
		}
	}
	return standingView{}
}

// megaprojectView is how far the viewer's megaproject is and what the next
// stage takes and brings.
type megaprojectView struct {
	engine.Megaproject
	Stages int64 `json:"stages"`
	// Cost is for the next stage, 0 when all are finished or under way.
	Cost    int64 `json:"cost"`
	Seconds int64 `json:"seconds"`
	Points  int64 `json:"points"`
	// Finale is set on the round's last day, when any amount may go into the
	// next stage; PartCost is what that stage still costs then, PartPoints what
	// all of it brings.
	Finale     bool  `json:"finale,omitempty"`
	PartCost   int64 `json:"part_cost,omitempty"`
	PartPoints int64 `json:"part_points,omitempty"`
	// PartnerPercent of an average share of the world's demand is what the
	// partners of each finished stage buy on top.
	PartnerPercent int64 `json:"partner_percent"`
	// Room hides the engine's own count, which is scaled and misleads as a
	// number of units.
	Room *struct{} `json:"room,omitempty"`
	// Partners is what the partners buy now, NextPartners what they would buy
	// with one more stage, in units a day per item.
	Partners     map[string]int64 `json:"partners"`
	NextPartners map[string]int64 `json:"next_partners,omitempty"`
}

func megaprojectOf(w *engine.World, c *engine.Company) megaprojectView {
	v := megaprojectView{Megaproject: c.Megaproject, Stages: engine.MegaprojectStages,
		Seconds: engine.MegaprojectSeconds(w), Points: score.StagePoints(min(c.Megaproject.Stage+1, engine.MegaprojectStages)), PartnerPercent: engine.PartnerPercent}
	if v.ReadyAt == 0 && v.Stage < v.Stages {
		v.Cost = max(0, engine.MegaprojectCost(v.Stage+1)-v.Paid)
	}
	if next, paid := v.Part(); engine.SharesClosed(w) && next <= v.Stages {
		v.Finale, v.PartCost = true, engine.MegaprojectCost(next)-paid
		v.PartPoints = score.StagePoints(next) * v.PartCost / engine.MegaprojectCost(next)
	}
	v.Partners = map[string]int64{}
	for _, item := range engine.SegmentItems {
		v.Partners[item] = engine.PartnersPerDay(w, c, item, v.Stage)
	}
	if v.Stage < v.Stages {
		v.NextPartners = map[string]int64{}
		for _, item := range engine.SegmentItems {
			v.NextPartners[item] = engine.PartnersPerDay(w, c, item, v.Stage+1)
		}
	}
	return v
}

// researchView is how far each program is and the project under way.
type researchView struct {
	Tracks  []researchTrack         `json:"tracks"`
	Project *engine.ResearchProject `json:"project"`
	// Waiting is the program that starts once the company can pay for it.
	Waiting string `json:"waiting,omitempty"`
}

type researchTrack struct {
	Track string `json:"track"`
	Level int64  `json:"level"`
	// Cost and Seconds are for the next level, 0 at the top.
	Cost    int64 `json:"cost"`
	Seconds int64 `json:"seconds"`
}

func researchOf(w *engine.World, c *engine.Company) researchView {
	view := researchView{Project: c.Project, Waiting: c.WantedResearch}
	for _, track := range engine.ResearchTracks {
		row := researchTrack{Track: track, Level: c.Research[track]}
		if next := row.Level + 1; next <= engine.MaxResearchLevel {
			row.Cost, row.Seconds = engine.ResearchCost(next), engine.ResearchSeconds(next, w.SpeedFactor())
		}
		view.Tracks = append(view.Tracks, row)
	}
	return view
}

// production is the company's output per game day: what running buildings make
// now and what all of them could make. Chips are counted per grade.
type production struct {
	Wafers         int64            `json:"wafers"`
	WaferCapacity  int64            `json:"wafer_capacity"`
	Tested         int64            `json:"tested"`
	TestedCapacity int64            `json:"tested_capacity"`
	Chips          map[string]int64 `json:"chips"`
	// Modules is what running assembly lines make a day, by product.
	Modules          map[string]int64 `json:"modules"`
	AssemblyCapacity int64            `json:"assembly_capacity"`
	// Compute is what running halls yield a day, ComputeToday what they made
	// since midnight; it is sold at the coming one at ComputeBid.
	Compute      int64 `json:"compute"`
	ComputeToday int64 `json:"compute_today"`
	ComputeBid   int64 `json:"compute_bid"`
	// ComputeOutlook is the bid expected in outlook_hours, ComputeLow and
	// ComputeHigh its range.
	ComputeOutlook int64 `json:"compute_outlook"`
	ComputeLow     int64 `json:"compute_low"`
	ComputeHigh    int64 `json:"compute_high"`
	// ComputeDemand is what the world buys a day, ComputeSupply what the
	// halls of all companies make at full output.
	ComputeDemand int64 `json:"compute_demand"`
	ComputeSupply int64 `json:"compute_supply"`
	// ComputeOffered is what the company will have to sell at the coming
	// midnight, ComputeSold how much of it the world will take.
	ComputeOffered int64 `json:"compute_offered"`
	ComputeSold    int64 `json:"compute_sold"`
}

// progress are running totals of the round, which the first steps check.
type progress struct {
	Sold     map[string]int64 `json:"sold"`
	Produced map[string]int64 `json:"produced"`
	Invested int64            `json:"invested"`
}

func totals(m map[string]int64) map[string]int64 {
	if m == nil {
		return map[string]int64{}
	}
	return m
}

// sinceView sums up what changed since the player last looked.
type sinceView struct {
	FromTick  int64            `json:"from_tick"`
	Capital   int64            `json:"capital"`
	Inventory map[string]int64 `json:"inventory"`
	Events    map[string]int64 `json:"events"`
}

func buildSince(then, now *engine.World, companyID int64, events map[string]int64) *sinceView {
	before, after := then.Company(companyID), now.Company(companyID)
	if before == nil || after == nil {
		return nil
	}
	since := &sinceView{FromTick: then.Tick, Capital: after.Capital - before.Capital,
		Inventory: map[string]int64{}, Events: events}
	for _, item := range engine.Items {
		if delta := after.Amount(item) - before.Amount(item); delta != 0 {
			since.Inventory[item] = delta
		}
	}
	return since
}

type rumorView struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	Item    string `json:"item,omitempty"`
	Tick    int64  `json:"tick"`
	Checked bool   `json:"checked"`
	True    *bool  `json:"true,omitempty"`
	Planter string `json:"planter,omitempty"`
	Mine    bool   `json:"mine"`
}

type lawsuitView struct {
	ID          int64  `json:"id"`
	Kind        string `json:"kind"`
	Plaintiff   string `json:"plaintiff"`
	Defendant   string `json:"defendant"`
	Plaintive   bool   `json:"plaintive"`
	Evidence    int    `json:"evidence"`
	HearingTick int64  `json:"hearing_tick"`
	Stated      bool   `json:"stated"`
	Verdict     string `json:"verdict,omitempty"`
	Damages     int64  `json:"damages"`
}

func lawsuitViews(w *engine.World, companyID int64) ([]lawsuitView, map[int64]map[string]int) {
	out := []lawsuitView{}
	name := func(id int64) string {
		if c := w.Company(id); c != nil {
			return c.Name
		}
		return ""
	}
	for i := len(w.Lawsuits) - 1; i >= 0; i-- {
		l := w.Lawsuits[i]
		if l.Plaintiff != companyID && l.Defendant != companyID {
			continue
		}
		_, stated := l.Statements[companyID]
		v := lawsuitView{ID: l.ID, Kind: l.Kind, Plaintiff: name(l.Plaintiff), Defendant: name(l.Defendant),
			Plaintive: l.Plaintiff == companyID, Evidence: len(l.Evidence), HearingTick: l.HearingTick, Stated: stated,
			Damages: l.Damages}
		if !l.Open() {
			v.Verdict = engine.Verdicts[l.Verdict]
		}
		out = append(out, v)
	}
	evidence := map[int64]map[string]int{}
	for _, c := range w.Companies {
		if c.ID == companyID || c.IsNPC {
			continue
		}
		for _, kind := range engine.SuitKindList {
			if n := len(engine.UsableEvidence(w, companyID, c.ID, kind)); n > 0 {
				if evidence[c.ID] == nil {
					evidence[c.ID] = map[string]int{}
				}
				evidence[c.ID][kind] = n
			}
		}
	}
	return out, evidence
}

func securityCost(c *engine.Company) int64 {
	if c.Security >= engine.MaxSecurity {
		return 0
	}
	return engine.SecurityCost(c.Security + 1)
}

type consortiumView struct {
	ID       int64           `json:"id"`
	Name     string          `json:"name"`
	Members  []int64         `json:"members"`
	Mine     bool            `json:"mine"`
	Invited  bool            `json:"invited"`
	Treasury int64           `json:"treasury,omitempty"`
	Deposits map[int64]int64 `json:"deposits,omitempty"`
}

func consortiumViews(w *engine.World, companyID int64) []consortiumView {
	out := []consortiumView{}
	for _, k := range w.Consortiums {
		v := consortiumView{ID: k.ID, Name: k.Name, Members: k.Members, Mine: slices.Contains(k.Members, companyID),
			Invited: slices.Contains(k.Invites, companyID)}
		if v.Mine {
			v.Treasury, v.Deposits = k.Treasury, k.Deposits
		}
		out = append(out, v)
	}
	return out
}

type campaignView struct {
	Item string `json:"item"`
	Cost int64  `json:"cost"`
	// Units is what the customers of a campaign buy a day.
	Units int64 `json:"units"`
	// EndTick is when the viewer's own campaign ends, 0 for none.
	EndTick int64 `json:"end_tick,omitempty"`
	// Rivals run campaigns for the item too.
	Rivals []int64 `json:"rivals"`
}

func campaignViews(w *engine.World, companyID int64) []campaignView {
	out := []campaignView{}
	for _, item := range engine.SegmentItems {
		v := campaignView{Item: item, Cost: engine.CampaignCost(w, item),
			Units: engine.CampaignPerDay(w, item), Rivals: []int64{}}
		for _, k := range w.Market.Campaigns {
			switch {
			case k.Item != item || !k.Active(w.Tick) || k.CompanyID == companyID && k.Spent(w.Tick):
			case k.CompanyID == companyID:
				v.EndTick = k.EndTick
			default:
				v.Rivals = append(v.Rivals, k.CompanyID)
			}
		}
		out = append(out, v)
	}
	return out
}

type shareView struct {
	ID      int64           `json:"id"`
	Name    string          `json:"name"`
	Price   int64           `json:"price"`
	Own     int64           `json:"own"`
	Holders map[int64]int64 `json:"holders"`
	// Free is how many of a holder's shares are not locked against buying back.
	Free map[int64]int64 `json:"free"`
	// Unlocks maps holders to the tick their next locked shares come free.
	Unlocks map[int64]int64 `json:"unlocks"`
	Parent  int64           `json:"parent,omitempty"`
	// Paid is what the viewer paid for the shares it holds of this company.
	Paid int64 `json:"paid,omitempty"`
	// BoughtToday is how many shares of this company the viewer bought today.
	BoughtToday int64 `json:"bought_today"`
	// Notices maps holders whose holding was announced to the tick from
	// which they may buy more.
	Notices map[int64]int64 `json:"notices"`
	// Costs are what the first 1, 2, 3… shares cost the viewer: to buy from a
	// rival up to the daily limit, or to buy back its own.
	Costs []int64 `json:"costs"`
	// Counts are what those shares would add to the buyer's score value at once.
	Counts []int64 `json:"counts,omitempty"`
	// Stake is what the viewer's holding counts now.
	Stake int64 `json:"stake,omitempty"`
}

func shareViews(w *engine.World, companyID int64) []shareView {
	out := []shareView{}
	me := w.Company(companyID)
	day := w.Tick / w.TicksPerDay
	for i := range w.Companies {
		c := &w.Companies[i]
		if c.IsNPC {
			continue
		}
		v := shareView{ID: c.ID, Name: c.Name, Price: engine.ShareCost(w, c, 1), Own: c.OwnShares(),
			Holders: map[int64]int64{}, Free: map[int64]int64{}, Unlocks: map[int64]int64{}, Costs: []int64{}, Parent: c.ParentID, Notices: map[int64]int64{}}
		if c.ID == companyID {
			for n := int64(1); n <= engine.FreeShares(w, c, engine.BuyBackHolder(w, c)); n++ {
				cost := engine.BuyBackCost(w, c, n)
				v.Costs = append(v.Costs, cost)
				v.Counts = append(v.Counts, engine.BuyBackCounts(w, c, n, cost))
			}
		} else if me != nil {
			value, held := engine.ShareValue(w, c), c.Shares[me.ID]
			v.Stake = value * held / engine.TotalShares
			for n := int64(1); n <= min(engine.SharesPerDay(w), c.OwnShares()); n++ {
				cost := engine.ShareCost(w, c, n)
				v.Costs = append(v.Costs, cost)
				v.Counts = append(v.Counts, (value+cost)*(held+n)/engine.TotalShares-v.Stake)
			}
		}
		for id, n := range c.Shares {
			v.Holders[id], v.Free[id] = n, engine.FreeShares(w, c, id)
			if tick := engine.UnlockTick(w, c, id); tick > 0 {
				v.Unlocks[id] = tick
			}
			if end := engine.NoticeEnds(w, c, id); end > 0 {
				v.Notices[id] = end
			}
		}
		if me != nil {
			v.Paid = me.StakeCost[c.ID]
		}
		if me != nil && me.SharesDay.Day == day {
			v.BoughtToday = me.SharesDay.Bought[c.ID]
		}
		out = append(out, v)
	}
	return out
}

type grayView struct {
	ID        int64  `json:"id"`
	Item      string `json:"item"`
	Units     int64  `json:"units"`
	Price     int64  `json:"price"`
	ExpiresAt int64  `json:"expires_at"`
	Quality   string `json:"quality,omitempty"`
	BadBPS    int64  `json:"bad_bps,omitempty"`
	// Available is how many units the viewer may still buy.
	Available int64 `json:"available"`
	TestCost  int64 `json:"test_cost"`
}

func grayViews(w *engine.World, companyID int64) []grayView {
	out := []grayView{}
	for _, l := range w.Gray {
		if l.Units == 0 || w.Tick >= l.ExpiresAt {
			continue
		}
		v := grayView{ID: l.ID, Item: l.Item, Units: l.Units, Price: l.Price, ExpiresAt: l.ExpiresAt,
			Available: l.Available(w, companyID), TestCost: l.TestCost(w.Company(companyID))}
		if l.TestedBy(companyID) {
			v.Quality, v.BadBPS = l.Quality, l.BadBPS
		}
		out = append(out, v)
	}
	return out
}

// focusView is the company's focus and what each choice brings.
type focusView struct {
	Chosen    string                      `json:"chosen,omitempty"`
	Open      bool                        `json:"open"`
	OpensTick int64                       `json:"opens_tick"`
	Options   []string                    `json:"options"`
	Numbers   map[string]map[string]int64 `json:"numbers"`
}

func focusOf(w *engine.World, c *engine.Company) focusView {
	return focusView{Chosen: c.Focus, Open: c.Focus == "" && engine.FocusOpen(w), OpensTick: engine.FocusTick(w), Options: engine.Focuses,
		Numbers: map[string]map[string]int64{
			engine.FocusMass: {"output": engine.MassOutputPercent, "customers": engine.MassCustomersPercent, "hbm": engine.MassHBMPercent},
			engine.FocusTech: {"price": engine.TechPricePercent, "cost": engine.TechCostPercent},
			engine.FocusTrade: {"customers": engine.TradeCustomersPercent, "tenders": engine.TradeTenders, "slots": engine.TradeSlots,
				"bonus": engine.TradeBonusPercent, "output": engine.TradeOutputPercent},
		}}
}

type tenderView struct {
	engine.Tender
	// Bids hides the sealed bids.
	Bids any  `json:"bids,omitempty"`
	Open bool `json:"open"`
	// Bidders is how many companies have bid, MyPrice what the viewer asks.
	Bidders    int    `json:"bidders"`
	MyPrice    int64  `json:"my_price,omitempty"`
	Mine       bool   `json:"mine"`
	WinnerName string `json:"winner_name,omitempty"`
	Points     int64  `json:"points"`
	// Points is what the order brings at the reference price or above.
	// Bid is what the world pays now, CanDeliver what the viewer would have
	// for the order in time if it changed nothing.
	Bid        int64 `json:"bid"`
	CanDeliver int64 `json:"can_deliver"`
}

func tenderViews(w *engine.World, companyID int64) []tenderView {
	out := []tenderView{}
	for _, t := range slices.Backward(w.Tenders) {
		if w.Tick > t.DueTick+w.TicksPerDay {
			continue
		}
		v := tenderView{Tender: t, Open: t.Open(w), Bidders: len(t.Bids), MyPrice: t.Bids[companyID].Price,
			Mine: t.Winner == companyID, Points: score.PointsPerTender(w),
			Bid: engine.WorldBid(w, t.Item), CanDeliver: t.CanDeliver(w, w.Company(companyID))}
		if winner := w.Company(t.Winner); winner != nil {
			v.WinnerName = winner.Name
		}
		out = append(out, v)
	}
	return out
}

func rumorViews(w *engine.World, companyID int64) []rumorView {
	out := []rumorView{}
	for _, r := range w.Market.Rumors {
		if !r.Active(w) {
			continue
		}
		v := rumorView{ID: r.ID, Kind: r.Kind, Item: r.Item, Tick: r.Tick, Mine: r.PlantedBy == companyID}
		if s := w.Company(r.Subject); s != nil {
			v.Subject = s.Name
		}
		if traced, checked := r.Checks[companyID]; checked || v.Mine {
			truth := r.True
			v.Checked, v.True = checked, &truth
			if traced {
				if p := w.Company(r.PlantedBy); p != nil {
					v.Planter = p.Name
				}
			}
		}
		out = append(out, v)
	}
	return out
}

type companyView struct {
	ID         int64            `json:"id"`
	Name       string           `json:"name"`
	Archetype  string           `json:"archetype"`
	Capital    int64            `json:"capital"`
	Engineers  int64            `json:"engineers"`
	Reputation int64            `json:"reputation"`
	Inventory  map[string]int64 `json:"inventory"`
	Loans      []engine.Loan    `json:"loans"`
	Debt       int64            `json:"debt"`
	// MaxLoan is the most the company can borrow now; InterestBPS what its
	// loans cost a day.
	MaxLoan     int64 `json:"max_loan"`
	InterestBPS int64 `json:"interest_bps"`
	RedDays     int64 `json:"red_days"`
	// ReleaseDay is the round day of the company's last press release.
	ReleaseDay int64 `json:"release_day"`
	Morale     int64 `json:"morale"`
	Security   int64 `json:"security"`
	// SecurityCost is what the next security level costs, 0 at the top.
	SecurityCost int64 `json:"security_cost"`
}

type loadView struct {
	PowerNeeded     int64 `json:"power_needed"`
	Power           int64 `json:"power"`
	EngineersNeeded int64 `json:"engineers_needed"`
	Office          int64 `json:"office"`
	// Hiring are engineers who wait for a finished office or for money.
	Hiring  int64 `json:"hiring"`
	Stored  int64 `json:"stored"`
	Storage int64 `json:"storage"`
}

type buildingView struct {
	engine.Building
	Ready       bool   `json:"ready"`
	SecondsLeft int64  `json:"seconds_left"`
	Producer    bool   `json:"producer"`
	UpgradeCost *int64 `json:"upgrade_cost"`
	// AllowedGrades are what a test lab can make at its planned level.
	AllowedGrades []string `json:"allowed_grades"`
	// AllowedProducts are what an assembly line can make at its planned level.
	AllowedProducts []string `json:"allowed_products"`
	// Outputs are at the round's speed. OutputPerDay is wafers made by a fab, wafers tested by a test lab,
	// modules made by an assembly line.
	OutputPerDay int64 `json:"output_per_day"`
	// ChipsPerDay is what a test lab turns its wafers into, at its grade.
	ChipsPerDay int64 `json:"chips_per_day"`
	// BuildSeconds is how long the current level took or takes to build.
	BuildSeconds int64 `json:"build_seconds"`
	// Refund is what cancelling the running construction pays back.
	Refund *int64 `json:"refund"`
	// NodeCost is what moving a fab to the advanced node costs, 0 once it is
	// there.
	NodeCost int64 `json:"node_cost"`
	// Slots and ComputePerDay describe a data center hall.
	Slots         int64 `json:"slots"`
	ComputePerDay int64 `json:"compute_per_day"`
}

// queuedView is a construction in the build queue with what it will cost and
// take when it starts.
type queuedView struct {
	engine.QueuedConstruction
	Level        int64 `json:"level"`
	Cost         int64 `json:"cost"`
	BuildSeconds int64 `json:"build_seconds"`
}

type buildOption struct {
	Kind string `json:"kind"`
	engine.BuildingSpec
	BuildSeconds int64 `json:"build_seconds"`
	OffCore      bool  `json:"off_core"`
}

type marketRow struct {
	Item      string `json:"item"`
	Reference int64  `json:"reference"`
	Bid       int64  `json:"bid"`
	Ask       int64  `json:"ask"`
	Last      *int64 `json:"last"`
	Stock     int64  `json:"stock"`
	// Demand is what the world buys a day, Wanted what it still takes now.
	Demand int64 `json:"demand"`
	Wanted int64 `json:"wanted"`
	// Outlook is the bid expected in the outlook hours of the rules, between
	// OutlookLow and OutlookHigh depending on what companies sell.
	Outlook     int64 `json:"outlook"`
	OutlookLow  int64 `json:"outlook_low"`
	OutlookHigh int64 `json:"outlook_high"`
	// Reserved is what contracts take from the stock at the coming midnight.
	Reserved int64 `json:"reserved"`
	// History is the quoted price at past midnights, oldest first.
	History []int64 `json:"history"`
}

type companyRef struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Archetype string `json:"archetype"`
	Focus     string `json:"focus,omitempty"`
	Bot       bool   `json:"bot"`
	NPC       bool   `json:"npc"`
	LLM       bool   `json:"llm"`
}

type recipe struct {
	Chip     string `json:"chip"`
	Chips    int64  `json:"chips"`
	PartCost int64  `json:"part_cost"`
	MinLevel int64  `json:"min_level"`
	// ChipMilli is the thousandths of a chip one module uses up, scrap
	// included.
	ChipMilli int64 `json:"chip_milli"`
}

type rules struct {
	HireCost          int64             `json:"hire_cost"`
	MaxQueue          int               `json:"max_queue"`
	RefundPercent     int64             `json:"refund_percent"`
	Speed             int64             `json:"speed"`
	SalaryPerDay      int64             `json:"salary_per_day"`
	MaxConstructions  int               `json:"max_constructions"`
	MaxBuildingLevel  int64             `json:"max_building_level"`
	OrderLifetimeDays int64             `json:"order_lifetime_days"`
	TradeFeeBPS       int64             `json:"trade_fee_bps"`
	MinTestLabLevel   map[string]int64  `json:"min_test_lab_level"`
	ChipsPerWafer     map[string]int64  `json:"chips_per_wafer"`
	Grades            []string          `json:"grades"`
	Products          []string          `json:"products"`
	Recipes           map[string]recipe `json:"recipes"`
	ComputePerModule  map[string]int64  `json:"compute_per_module"`
	HallModules       []string          `json:"hall_modules"`
	WearBPS           int64             `json:"wear_bps"`
	Items             []string          `json:"items"`
	ContractItems     []string          `json:"contract_items"`
	LoanDays          []int64           `json:"loan_days"`
	LoanStep          int64             `json:"loan_step"`
	PressReleaseCost  int64             `json:"press_release_cost"`
	RumorCheckCost    int64             `json:"rumor_check_cost"`
	MaxSharesPerDay   int64             `json:"max_shares_per_day"`
	ControlShares     int64             `json:"control_shares"`
	NoticeShares      int64             `json:"notice_shares"`
	NoticeDays        int64             `json:"notice_days"`
	OffCorePercent    int64             `json:"off_core_percent"`
	// SharesClosed is set on the round's last day, when nobody buys shares of
	// others anymore.
	SharesClosed bool `json:"shares_closed"`
	// SharesOpenTick is the tick from which companies buy shares of others.
	SharesOpenTick         int64         `json:"shares_open_tick"`
	CampaignPercent        int64         `json:"campaign_percent"`
	TenderFailedReputation int64         `json:"tender_failed_reputation"`
	CampaignDays           int64         `json:"campaign_days"`
	OutlookHours           int64         `json:"outlook_hours"`
	ConsortiumCost         int64         `json:"consortium_cost"`
	MaxMembers             int           `json:"max_members"`
	RumorPlantCost         int64         `json:"rumor_plant_cost"`
	RumorKinds             []string      `json:"rumor_kinds"`
	PoachBonus             int64         `json:"poach_bonus"`
	SpyCost                int64         `json:"spy_cost"`
	SpyMissions            []string      `json:"spy_missions"`
	SecurityUpkeep         int64         `json:"security_upkeep"`
	FilingCost             int64         `json:"filing_cost"`
	MaxAnswer              int           `json:"max_answer"`
	SuitKinds              []string      `json:"suit_kinds"`
	MaxPoach               int64         `json:"max_poach"`
	MaxRelease             int64         `json:"max_release"`
	Contracts              contractRules `json:"contracts"`
}

func buildView(w *engine.World, companyID int64) roundView {
	c := w.Company(companyID)
	view := roundView{
		Day: w.Tick/w.TicksPerDay + 1,
		Company: companyView{ID: c.ID, Name: c.Name, Archetype: c.Archetype, Capital: c.Capital,
			Engineers: c.Engineers, Reputation: c.Reputation, Inventory: c.Inventory,
			Loans: append([]engine.Loan{}, c.Loans...), Debt: c.Debt(), MaxLoan: engine.MaxLoan(w, c),
			InterestBPS: c.InterestBPS() * w.SpeedFactor(), RedDays: c.RedDays, ReleaseDay: c.ReleaseDay,
			Morale: c.Morale(), Security: c.Security, SecurityCost: securityCost(c)},
		Orders:      []engine.Order{},
		Campaigns:   campaignViews(w, companyID),
		WorldEvents: append(append([]engine.WorldEvent{}, engine.ActiveEvents(w)...), engine.ComingEvents(w)...),
		Rumors:      rumorViews(w, companyID),
		Gray:        grayViews(w, companyID),
		Tenders:     tenderViews(w, companyID),
		Focus:       focusOf(w, c),
		Shares:      shareViews(w, companyID),
		Consortiums: consortiumViews(w, companyID),
		Offers:      []offerView{},
		Contracts:   []engine.Contract{},
		Production: production{Chips: map[string]int64{}, Modules: map[string]int64{},
			ComputeToday: c.Compute, ComputeBid: engine.WorldBid(w, engine.Compute),
			ComputeDemand: engine.Demand(w, engine.Compute), ComputeSupply: engine.ComputeSupply(w)},
		Costs:       engine.DailyCosts(w, c),
		Research:    researchOf(w, c),
		Megaproject: megaprojectOf(w, c),
		Standing:    standingOf(w, companyID),
		Progress:    progress{Sold: totals(c.Stats.Sold), Produced: totals(c.Stats.Produced), Invested: c.Stats.Invested},
	}
	compute := engine.PriceOutlook(w, engine.Compute)
	view.Production.ComputeOutlook, view.Production.ComputeLow, view.Production.ComputeHigh = compute.Bid, compute.Low, compute.High
	view.Production.ComputeOffered, view.Production.ComputeSold = engine.ComputeOutlook(w, companyID)
	if view.Company.Inventory == nil {
		view.Company.Inventory = map[string]int64{}
	}

	view.Load = loadView{
		Power:   c.Capacity("grid"),
		Office:  c.Capacity("office"),
		Hiring:  c.WantedEngineers,
		Stored:  c.StoredUnits(),
		Storage: c.Capacity("warehouse"),
	}
	speed := w.SpeedFactor()
	for _, b := range c.Buildings {
		producer := engine.IsProducer(b.Kind)
		if producer && b.Operational() && b.IdleReason != "no_modules" && !b.Paused {
			spec := engine.Buildings[b.Kind]
			view.Load.PowerNeeded += b.PowerNeed()
			view.Load.EngineersNeeded += spec.Engineers * b.Level
		}
		row := buildingView{
			Building:        b,
			Ready:           b.Operational(),
			SecondsLeft:     max(0, b.ReadyAt-w.Time),
			Producer:        producer,
			AllowedGrades:   []string{},
			AllowedProducts: []string{},
		}
		if b.Level < engine.MaxBuildingLevel {
			cost := c.LevelCost(b.Kind, b.Level+1)
			row.UpgradeCost = &cost
		}
		row.OutputPerDay = c.OutputPerDay(&b) * speed
		row.BuildSeconds = c.BuildSeconds(b.Kind, b.Level, speed)
		if b.Constructing {
			refund := engine.LevelCost(b.Kind, b.Level, c.Archetype) * engine.CancelRefundPercent / 100
			row.Refund = &refund
		}
		running := row.Ready && b.IdleReason == "" && !b.Paused
		switch b.Kind {
		case "test_lab":
			grade := cmp.Or(b.Setting, "commodity")
			row.ChipsPerDay = row.OutputPerDay * engine.ChipsPerWafer[grade]
			view.Production.TestedCapacity += row.OutputPerDay
			if running {
				view.Production.Tested += b.Running(row.OutputPerDay)
				view.Production.Chips[grade] += b.Running(row.ChipsPerDay)
			}
		case "fab":
			if b.Node == 0 {
				row.NodeCost = engine.NodeCost(&b, c.Archetype)
			}
			view.Production.WaferCapacity += row.OutputPerDay
			if running {
				view.Production.Wafers += b.Running(row.OutputPerDay)
			}
		case "data_hall":
			row.Slots, row.ComputePerDay = b.Slots(), c.ComputePerDay(&b)*speed
			if running {
				view.Production.Compute += b.Running(row.ComputePerDay)
			}
		case "assembly_line":
			view.Production.AssemblyCapacity += row.OutputPerDay
			if running {
				view.Production.Modules[cmp.Or(b.Setting, "dimm")] += b.Running(row.OutputPerDay)
			}
			for _, p := range engine.Products {
				if engine.SettingLevel(b.Kind, p) <= c.PlannedLevel(&b) {
					row.AllowedProducts = append(row.AllowedProducts, p)
				}
			}
		}
		if b.Kind == "test_lab" {
			for _, grade := range engine.Grades {
				if engine.SettingLevel(b.Kind, grade) <= c.PlannedLevel(&b) {
					row.AllowedGrades = append(row.AllowedGrades, grade)
				}
			}
		}
		view.Buildings = append(view.Buildings, row)
	}

	view.BuildQueue = []queuedView{}
	planned := map[int64]int64{}
	for _, q := range c.Queue {
		level := int64(1)
		if b := c.Building(q.BuildingID); b != nil {
			planned[b.ID]++
			level = b.Level + planned[b.ID]
		} else if q.After != 0 {
			planned[q.After]++
			level = 1 + planned[q.After]
		}
		view.BuildQueue = append(view.BuildQueue, queuedView{QueuedConstruction: q, Level: level,
			Cost:         c.LevelCost(q.Kind, level),
			BuildSeconds: c.BuildSeconds(q.Kind, level, speed)})
	}

	for _, kind := range engine.BuildingKinds {
		spec := engine.Buildings[kind]
		spec.Cost = c.LevelCost(kind, 1)
		spec.OutputPerDay *= speed
		view.Options = append(view.Options, buildOption{Kind: kind, BuildingSpec: spec,
			BuildSeconds: c.BuildSeconds(kind, 1, speed), OffCore: engine.OffCore(kind, c.Archetype)})
	}

	for _, item := range engine.Items {
		row := marketRow{
			Item:      item,
			Reference: w.Market.Prices[item],
			Bid:       engine.WorldBid(w, item),
			Ask:       engine.WorldAsk(w, item),
			Stock:     c.Amount(item),
			Demand:    engine.Demand(w, item),
			Wanted:    engine.WorldAvailable(w, item, "buy"),
			Reserved:  w.Reserved(c, item),
			History:   append([]int64{}, w.Market.History[item]...),
		}
		outlook := engine.PriceOutlook(w, item)
		row.Outlook, row.OutlookLow, row.OutlookHigh = outlook.Bid, outlook.Low, outlook.High
		if last, ok := w.Market.LastTrade[item]; ok {
			row.Last = &last
		}
		view.Market = append(view.Market, row)
	}
	for _, o := range w.Market.Orders {
		if o.CompanyID == companyID {
			view.Orders = append(view.Orders, o)
		}
	}
	for _, o := range w.Offers {
		if o.From == companyID || o.To == companyID {
			view.Offers = append(view.Offers, offerView{Offer: o, Blocked: w.OfferBlocked(&o)})
		}
	}
	for _, k := range w.Contracts {
		if k.Terms.Party(companyID) {
			view.Contracts = append(view.Contracts, k)
		}
	}
	for _, other := range w.Companies {
		view.Companies = append(view.Companies,
			companyRef{ID: other.ID, Name: other.Name, Archetype: other.Archetype, Focus: other.Focus,
				Bot: other.Strategy != "" && other.Strategy != game.LLMStrategy, NPC: other.IsNPC,
				LLM: other.Strategy == game.LLMStrategy})
	}

	fee := int64(engine.TradeFeeBPS)
	if c.Archetype == "broker" {
		fee = engine.BrokerTradeFeeBPS
	}
	chips := map[string]int64{}
	for _, grade := range engine.Grades {
		chips[grade] = engine.ChipsPerWafer[grade]
	}
	recipes := map[string]recipe{}
	for p, r := range engine.Recipes {
		recipes[p] = recipe{Chip: r.Chip, Chips: r.Chips, PartCost: r.PartCost, MinLevel: r.MinLevel,
			ChipMilli: engine.ChipMilliPerModule(p, c.Archetype)}
	}
	view.Rules = rules{
		HireCost:               engine.HireCost,
		MaxQueue:               engine.MaxQueuedConstructions,
		RefundPercent:          engine.CancelRefundPercent,
		Speed:                  speed,
		SalaryPerDay:           engine.SalaryPerDay * w.SpeedFactor(),
		MaxConstructions:       c.MaxSites(),
		MaxBuildingLevel:       engine.MaxBuildingLevel,
		OrderLifetimeDays:      engine.OrderLifetimeDays,
		TradeFeeBPS:            fee,
		MinTestLabLevel:        engine.MinTestLabLevel,
		ChipsPerWafer:          chips,
		Grades:                 engine.Grades,
		Products:               engine.Products,
		Recipes:                recipes,
		ComputePerModule:       engine.ComputePerModule,
		HallModules:            engine.HallModules,
		WearBPS:                engine.WearBPSPerDay * w.SpeedFactor(),
		Items:                  engine.Items,
		ContractItems:          engine.ContractItems,
		LoanDays:               engine.LoanDays,
		LoanStep:               engine.LoanStep,
		PressReleaseCost:       engine.PressReleaseCost,
		RumorCheckCost:         engine.RumorCheckCost,
		MaxSharesPerDay:        engine.SharesPerDay(w),
		ControlShares:          engine.ControlShares,
		NoticeShares:           engine.NoticeShares,
		NoticeDays:             engine.NoticeLength(w),
		OffCorePercent:         engine.OffCoreSurchargePercent,
		SharesClosed:           engine.SharesClosed(w),
		SharesOpenTick:         engine.SharesOpenTick(w),
		CampaignPercent:        engine.CampaignPercent,
		TenderFailedReputation: engine.TenderFailedReputation,
		CampaignDays:           engine.CampaignLength(w),
		OutlookHours:           engine.OutlookHours(w),
		ConsortiumCost:         engine.ConsortiumCost,
		MaxMembers:             engine.MaxConsortiumMembers,
		RumorPlantCost:         engine.HostileCost(w, c, engine.RumorPlantCost),
		RumorKinds:             engine.RumorKinds,
		PoachBonus:             engine.PoachBonus(w, c),
		SpyCost:                engine.HostileCost(w, c, engine.SpyCost),
		SpyMissions:            engine.SpyMissions,
		SecurityUpkeep:         engine.SecurityUpkeepPerDay * w.SpeedFactor(),
		FilingCost:             engine.HostileCost(w, c, engine.FilingCost),
		MaxAnswer:              engine.MaxInterviewAnswer,
		SuitKinds:              engine.SuitKindList,
		MaxPoach:               engine.MaxPoach,
		MaxRelease:             engine.MaxRelease,
		Contracts: contractRules{
			Slots: c.ContractSlots(), MaxOpenOffers: engine.MaxOpenOffers, MaxOfferRounds: engine.MaxOfferRounds,
			MaxUnitsPerDay: engine.MaxContractUnitsPerDay, MaxDays: engine.MaxContractDays,
			MaxStartInDays: engine.MaxContractStartInDays, MaxPrepayBPS: engine.MaxPrepayBPS,
			MaxPenaltyMultiple: engine.MaxPenaltyPriceMultiple, ReputationFulfilled: engine.ReputationFulfilled,
			ReputationValue: engine.ReputationThreshold(w, c), ReputationBreach: engine.ReputationBreach, ReputationCancel: engine.ReputationCancel,
			MaxStatement: engine.MaxStatement,
		},
	}
	view.Lawsuits, view.Evidence = lawsuitViews(w, companyID)
	view.Interview = w.OpenInterview(companyID)
	return view
}
