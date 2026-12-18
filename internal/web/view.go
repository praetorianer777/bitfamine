package web

import (
	"cmp"

	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
)

// roundView is everything the company dashboard shows, computed on the server so
// the frontend never duplicates game rules.
type roundView struct {
	Round      roundSummary        `json:"round"`
	Now        int64               `json:"now"`
	NextTickAt *int64              `json:"next_tick_at"`
	Day        int64               `json:"day"`
	Company    companyView         `json:"company"`
	Load       loadView            `json:"load"`
	Buildings  []buildingView      `json:"buildings"`
	Options    []buildOption       `json:"build_options"`
	Market     []marketRow         `json:"market"`
	Orders     []engine.Order      `json:"orders"`
	Queued     []game.QueuedAction `json:"queued"`
	Events     []game.StoredEvent  `json:"events"`
	// News are the latest public statements of NPC corporations.
	News       []game.StoredEvent `json:"news"`
	Companies  []companyRef       `json:"companies"`
	Rules      rules              `json:"rules"`
	Production production         `json:"production"`
	// Costs forecasts what the company pays at the coming midnight.
	Costs engine.Costs `json:"costs"`
	Since *sinceView   `json:"since"`
	// Offers are the open contract offers from and to the company.
	Offers    []engine.Offer    `json:"offers"`
	Contracts []engine.Contract `json:"contracts"`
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
	ReputationBreach    int64 `json:"reputation_breach"`
	ReputationCancel    int64 `json:"reputation_cancel"`
	MaxStatement        int   `json:"max_message"`
}

// production is the company's output per game day: what running buildings make
// now and what all of them could make. Chips are counted per grade.
type production struct {
	Wafers         int64            `json:"wafers"`
	WaferCapacity  int64            `json:"wafer_capacity"`
	Tested         int64            `json:"tested"`
	TestedCapacity int64            `json:"tested_capacity"`
	Chips          map[string]int64 `json:"chips"`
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

type companyView struct {
	ID         int64            `json:"id"`
	Name       string           `json:"name"`
	Archetype  string           `json:"archetype"`
	Capital    int64            `json:"capital"`
	Engineers  int64            `json:"engineers"`
	Reputation int64            `json:"reputation"`
	Inventory  map[string]int64 `json:"inventory"`
}

type loadView struct {
	PowerNeeded     int64 `json:"power_needed"`
	Power           int64 `json:"power"`
	EngineersNeeded int64 `json:"engineers_needed"`
	Office          int64 `json:"office"`
	Stored          int64 `json:"stored"`
	Storage         int64 `json:"storage"`
}

type buildingView struct {
	engine.Building
	Ready         bool     `json:"ready"`
	TicksLeft     int64    `json:"ticks_left"`
	Producer      bool     `json:"producer"`
	UpgradeCost   *int64   `json:"upgrade_cost"`
	AllowedGrades []string `json:"allowed_grades"`
	// OutputPerDay is wafers made by a fab, wafers tested by a test lab.
	OutputPerDay int64 `json:"output_per_day"`
	// ChipsPerDay is what a test lab turns its wafers into, at its grade.
	ChipsPerDay int64 `json:"chips_per_day"`
	// BuildTicks is how long the current level took or takes to build.
	BuildTicks int64 `json:"build_ticks"`
}

type buildOption struct {
	Kind string `json:"kind"`
	engine.BuildingSpec
}

type marketRow struct {
	Item      string `json:"item"`
	Reference int64  `json:"reference"`
	Bid       int64  `json:"bid"`
	Ask       int64  `json:"ask"`
	Last      *int64 `json:"last"`
	Stock     int64  `json:"stock"`
}

type companyRef struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Archetype string `json:"archetype"`
	Bot       bool   `json:"bot"`
	NPC       bool   `json:"npc"`
	LLM       bool   `json:"llm"`
}

type rules struct {
	HireCost          int64            `json:"hire_cost"`
	SalaryPerDay      int64            `json:"salary_per_day"`
	MaxConstructions  int              `json:"max_constructions"`
	MaxBuildingLevel  int64            `json:"max_building_level"`
	OrderLifetimeDays int64            `json:"order_lifetime_days"`
	TradeFeeBPS       int64            `json:"trade_fee_bps"`
	MinTestLabLevel   map[string]int64 `json:"min_test_lab_level"`
	ChipsPerWafer     map[string]int64 `json:"chips_per_wafer"`
	Grades            []string         `json:"grades"`
	Items             []string         `json:"items"`
	Contracts         contractRules    `json:"contracts"`
}

func buildView(w *engine.World, companyID int64) roundView {
	c := w.Company(companyID)
	view := roundView{
		Day: w.Tick/w.TicksPerDay + 1,
		Company: companyView{ID: c.ID, Name: c.Name, Archetype: c.Archetype, Capital: c.Capital,
			Engineers: c.Engineers, Reputation: c.Reputation, Inventory: c.Inventory},
		Orders:     []engine.Order{},
		Offers:     []engine.Offer{},
		Contracts:  []engine.Contract{},
		Production: production{Chips: map[string]int64{}},
		Costs:      engine.DailyCosts(w, c),
	}
	if view.Company.Inventory == nil {
		view.Company.Inventory = map[string]int64{}
	}

	view.Load = loadView{
		Power:   c.Capacity("grid", w.Tick),
		Office:  c.Capacity("office", w.Tick),
		Stored:  c.StoredUnits(),
		Storage: c.Capacity("warehouse", w.Tick),
	}
	for _, b := range c.Buildings {
		producer := b.Kind == "fab" || b.Kind == "test_lab"
		if producer && b.Operational(w.Tick) {
			spec := engine.Buildings[b.Kind]
			view.Load.PowerNeeded += spec.PowerKW * b.Level
			view.Load.EngineersNeeded += spec.Engineers * b.Level
		}
		row := buildingView{
			Building:      b,
			Ready:         b.Operational(w.Tick),
			TicksLeft:     max(0, b.ReadyAt-w.Tick),
			Producer:      producer,
			AllowedGrades: []string{},
		}
		if b.Level < engine.MaxBuildingLevel {
			cost := engine.LevelCost(b.Kind, b.Level+1, c.Archetype)
			row.UpgradeCost = &cost
		}
		row.OutputPerDay = engine.Buildings[b.Kind].OutputPerDay * b.Level
		row.BuildTicks = engine.LevelBuildTicks(b.Kind, b.Level, w.TicksPerDay)
		running := row.Ready && b.IdleReason == ""
		switch b.Kind {
		case "fab":
			view.Production.WaferCapacity += row.OutputPerDay
			if running {
				view.Production.Wafers += row.OutputPerDay
			}
		case "test_lab":
			grade := cmp.Or(b.Setting, "commodity")
			row.ChipsPerDay = row.OutputPerDay * engine.ChipsPerWaferFor(grade, c.Archetype)
			view.Production.TestedCapacity += row.OutputPerDay
			if running {
				view.Production.Tested += row.OutputPerDay
				view.Production.Chips[grade] += row.ChipsPerDay
			}
		}
		if b.Kind == "test_lab" {
			for _, grade := range engine.Grades {
				if engine.MinTestLabLevel[grade] <= b.Level {
					row.AllowedGrades = append(row.AllowedGrades, grade)
				}
			}
		}
		view.Buildings = append(view.Buildings, row)
	}

	for _, kind := range engine.BuildingKinds {
		spec := engine.Buildings[kind]
		spec.Cost = engine.LevelCost(kind, 1, c.Archetype)
		view.Options = append(view.Options, buildOption{Kind: kind, BuildingSpec: spec})
	}

	for _, item := range engine.Items {
		row := marketRow{
			Item:      item,
			Reference: w.Market.Prices[item],
			Bid:       engine.WorldBid(w, item),
			Ask:       engine.WorldAsk(w, item),
			Stock:     c.Amount(item),
		}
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
			view.Offers = append(view.Offers, o)
		}
	}
	for _, k := range w.Contracts {
		if k.Terms.Party(companyID) {
			view.Contracts = append(view.Contracts, k)
		}
	}
	for _, other := range w.Companies {
		view.Companies = append(view.Companies,
			companyRef{ID: other.ID, Name: other.Name, Archetype: other.Archetype,
				Bot: other.Strategy != "" && other.Strategy != game.LLMStrategy, NPC: other.IsNPC,
				LLM: other.Strategy == game.LLMStrategy})
	}

	fee := int64(engine.TradeFeeBPS)
	if c.Archetype == "broker" {
		fee = engine.BrokerTradeFeeBPS
	}
	chips := map[string]int64{}
	for _, grade := range engine.Grades {
		chips[grade] = engine.ChipsPerWaferFor(grade, c.Archetype)
	}
	view.Rules = rules{
		HireCost:          engine.HireCost,
		SalaryPerDay:      engine.SalaryPerDay,
		MaxConstructions:  engine.MaxConcurrentConstructions,
		MaxBuildingLevel:  engine.MaxBuildingLevel,
		OrderLifetimeDays: engine.OrderLifetimeDays,
		TradeFeeBPS:       fee,
		MinTestLabLevel:   engine.MinTestLabLevel,
		ChipsPerWafer:     chips,
		Grades:            engine.Grades,
		Items:             engine.Items,
		Contracts: contractRules{
			Slots: engine.ContractSlots, MaxOpenOffers: engine.MaxOpenOffers, MaxOfferRounds: engine.MaxOfferRounds,
			MaxUnitsPerDay: engine.MaxContractUnitsPerDay, MaxDays: engine.MaxContractDays,
			MaxStartInDays: engine.MaxContractStartInDays, MaxPrepayBPS: engine.MaxPrepayBPS,
			MaxPenaltyMultiple: engine.MaxPenaltyPriceMultiple, ReputationFulfilled: engine.ReputationFulfilled,
			ReputationBreach: engine.ReputationBreach, ReputationCancel: engine.ReputationCancel,
			MaxStatement: engine.MaxStatement,
		},
	}
	return view
}
