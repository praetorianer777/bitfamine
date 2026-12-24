// Package engine is the deterministic game simulation.
//
// The world state is plain data: Step copies it, changes the copy and returns it,
// so a stored state plus the stored actions always reproduce the next state.
package engine

import (
	"fmt"
	"maps"
	"slices"
)

// Building times are seconds of round time (see World.Time). While a building
// is constructing, Level is the level being built.
type Building struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind"`
	Level int64  `json:"level"`
	// ReadyAt is when the current construction finishes or finished.
	ReadyAt   int64 `json:"ready_at"`
	StartedAt int64 `json:"started_at,omitempty"`
	// Constructing is set until the completion at ReadyAt has been applied.
	Constructing bool `json:"constructing,omitempty"`
	// Progress counts unit-seconds of output toward the next whole unit.
	Progress int64 `json:"progress"`
	// Setting is the grade a test lab produces, empty meaning commodity, or
	// the product an assembly line makes, empty meaning dimm.
	Setting string `json:"setting,omitempty"`
	// NextSetting replaces Setting once the construction that allows it is done.
	NextSetting string `json:"next_setting,omitempty"`
	IdleReason  string `json:"idle_reason,omitempty"`
	// ShortOf is no_power or no_engineers while the building runs only in part
	// for lack of them, and Share the permille of its output it then makes.
	ShortOf string `json:"short_of,omitempty"`
	Share   int64  `json:"share,omitempty"`
	// Paused stops a producer until its owner resumes it.
	Paused bool `json:"paused,omitempty"`
	// Limit is the percent of its output an owner lets a producer make, 0 for
	// all of it.
	Limit int64 `json:"limit,omitempty"`
	// ChipCredit is the thousandths of a chip an assembly line took from
	// stock beyond what its modules used, as it takes whole chips only.
	ChipCredit int64 `json:"chip_credit,omitempty"`
	// Node is 1 for a fab on the advanced process node.
	Node int64 `json:"node,omitempty"`
	// DownUntil is the second of round time until which the building stands
	// still for a node upgrade or a grade switch.
	DownUntil int64 `json:"down_until,omitempty"`
	// Installed are the modules in a data center hall, by item.
	Installed map[string]int64 `json:"installed,omitempty"`
	// ToInstall are modules, by item, that go into the hall once the company
	// has them and there is a free slot.
	ToInstall map[string]int64 `json:"to_install,omitempty"`
	// Wear is the thousandths of a module per item that wore out beyond the
	// whole modules taken out.
	Wear map[string]int64 `json:"wear,omitempty"`
}

// Slots is how many modules the building holds; only halls hold any. A level
// still being built adds none.
func (b *Building) Slots() int64 {
	if b.Kind != "data_hall" {
		return 0
	}
	level := b.Level
	if b.Constructing {
		level--
	}
	return Buildings[b.Kind].Capacity * level
}

// InstalledModules counts the modules in the building.
func (b *Building) InstalledModules() int64 {
	var n int64
	for _, v := range b.Installed {
		n += v
	}
	return n
}

// ComputePerDay is what the building yields a day with its modules.
func (b *Building) ComputePerDay() int64 {
	var n int64
	for item, v := range b.Installed {
		n += v * ComputePerModule[item]
	}
	return n
}

// PowerNeed is the kW the building draws when it runs: a hall's by the slots in
// use, and any producer's by the output its owner allows.
func (b *Building) PowerNeed() int64 {
	need := Buildings[b.Kind].PowerKW * b.Level
	if slots := b.Slots(); slots > 0 {
		need = ceilDiv(need*b.InstalledModules(), slots)
	}
	if b.Limit > 0 {
		need = ceilDiv(need*b.Limit, 100)
	}
	return need
}

// Running is the part of n units a day the building makes with the limit its
// owner set and the power and staff it gets.
func (b *Building) Running(n int64) int64 {
	if b.Limit > 0 {
		n = n * b.Limit / 100
	}
	if b.ShortOf == "" {
		return n
	}
	return n * b.Share / 1000
}

func (b *Building) Operational() bool { return !b.Constructing }

type Company struct {
	ID         int64            `json:"id"`
	Name       string           `json:"name"`
	Archetype  string           `json:"archetype"`
	Capital    int64            `json:"capital"`
	Engineers  int64            `json:"engineers"`
	Reputation int64            `json:"reputation"`
	Inventory  map[string]int64 `json:"inventory"`
	Buildings  []Building       `json:"buildings"`
	IsNPC      bool             `json:"is_npc"`
	// Strategy names the bot that plays the company; empty for people. The
	// engine ignores it, see package bot.
	Strategy string `json:"strategy,omitempty"`
	// Persona names the character that plays an NPC corporation, see package
	// npc. The engine ignores it.
	Persona string `json:"persona,omitempty"`
	// NPC is set for NPC corporations only.
	NPC *NPCEconomy `json:"npc,omitempty"`
	// PowerUsed sums the kW drawn by running producers in every tick since
	// the last midnight; it is billed and reset then.
	PowerUsed int64 `json:"power_used,omitempty"`
	// Compute is what the company's halls made since the last midnight.
	Compute int64  `json:"compute,omitempty"`
	Loans   []Loan `json:"loans,omitempty"`
	// Day is what the company sold since midnight, for the dumping check.
	Day DayTrade `json:"day,omitempty"`
	// Shares maps the companies holding shares of this one to how many.
	Shares map[int64]int64 `json:"shares,omitempty"`
	// Lots are the shares others bought within the last day, see FreeShares.
	Lots []ShareLot `json:"lots,omitempty"`
	// Noticed maps the holders whose holding was announced to the tick of the
	// announcement, see NoticeShares.
	Noticed map[int64]int64 `json:"noticed,omitempty"`
	// ParentID is the company that took this one over, 0 if independent.
	ParentID  int64     `json:"parent_id,omitempty"`
	SharesDay SharesDay `json:"shares_day,omitzero"`
	// StakeCost maps the companies this one holds shares of to what it paid
	// for the shares it still holds.
	StakeCost map[int64]int64 `json:"stake_cost,omitempty"`
	// Betrayer marks a company that betrayed a consortium; none takes it in
	// again.
	Betrayer bool `json:"betrayer,omitempty"`
	// GrayLots are gray market purchases whose quality has not shown yet.
	GrayLots []GrayLot `json:"gray_lots,omitempty"`
	// Focus is what the company specialises in, "" before it chose.
	Focus string `json:"focus,omitempty"`
	// PremiumSold counts per item the units made that no longer bring a
	// technology leader its premium.
	PremiumSold map[string]int64 `json:"premium_sold,omitempty"`
	// TenderBPS adds up, over the tenders the company delivered in full, the
	// part of the points each brings (Tender.PointsBPS).
	TenderBPS int64 `json:"tender_bps,omitempty"`
	// Distrust is how much an NPC corporation distrusts each company that
	// tried to manipulate it.
	Distrust map[int64]int64 `json:"distrust,omitempty"`
	// Research maps programs to their level, see ResearchTracks.
	Research map[string]int64 `json:"research,omitempty"`
	// Project is the program level being worked on.
	Project     *ResearchProject `json:"project,omitempty"`
	Megaproject Megaproject      `json:"megaproject,omitzero"`
	// TheftDay is the round day, counted from 1, on which the company last
	// sent a spy after research.
	TheftDay int64 `json:"theft_day,omitempty"`
	// Security is the level of the company's security, 0 to MaxSecurity.
	Security int64 `json:"security,omitempty"`
	// MoraleShift is the staff's morale less StartMorale; see Morale.
	MoraleShift int64 `json:"morale_shift,omitempty"`
	// ReleaseDay is the round day, counted from 1, of the last press release.
	ReleaseDay int64 `json:"release_day,omitempty"`
	// RedDays counts the midnights in a row at which capital ended below zero.
	RedDays int64 `json:"red_days,omitempty"`
	Stats   Stats `json:"stats"`
	// Queue holds the constructions that start when a slot frees, in order.
	Queue []QueuedConstruction `json:"queue,omitempty"`
	// WantedEngineers are engineers to hire once there is room and money.
	WantedEngineers int64 `json:"wanted_engineers,omitempty"`
	// WantedResearch is the program that starts once the company can pay for it.
	WantedResearch string `json:"wanted_research,omitempty"`
}

// NPCEconomy ties an NPC corporation to the world outside the game: the money
// it earns there and the goods it uses up or makes there every day. It is
// what turns an NPC into lasting demand or supply instead of a stockpile.
type NPCEconomy struct {
	Income int64 `json:"income"`
	// Daily changes the stock per item at the end of each day: negative uses
	// goods up (as far as there are any), positive makes them.
	Daily map[string]int64 `json:"daily"`
}

// Stats are running totals over the round, kept for scoring and titles.
type Stats struct {
	// Produced and Sold count units per item.
	Produced map[string]int64 `json:"produced,omitempty"`
	Sold     map[string]int64 `json:"sold,omitempty"`
	// SoldValue is what sales brought in per item, before fees.
	SoldValue map[string]int64 `json:"sold_value,omitempty"`
	// BoughtValue is what purchases on the exchange and by contract cost per
	// item.
	BoughtValue map[string]int64 `json:"bought_value,omitempty"`
	// Revenue is what sales brought in after fees.
	Revenue  int64 `json:"revenue"`
	Fees     int64 `json:"fees"`
	Trades   int64 `json:"trades"`
	Salaries int64 `json:"salaries"`
	Invested int64 `json:"invested"`
	// Researched is what research cost; levels that spies brought do not count.
	Researched int64 `json:"researched,omitempty"`
	// Parts is what assembling paid for PCBs and interposers.
	Parts int64 `json:"parts,omitempty"`
	// Power, Maintenance and Storage are the running costs paid.
	Power       int64 `json:"power,omitempty"`
	Maintenance int64 `json:"maintenance,omitempty"`
	Storage     int64 `json:"storage,omitempty"`

	ContractsFulfilled int64 `json:"contracts_fulfilled,omitempty"`
	ContractsBroken    int64 `json:"contracts_broken,omitempty"`
	Interest           int64 `json:"interest,omitempty"`
	// Worn counts the installed modules that wore out, by item.
	Worn map[string]int64 `json:"worn,omitempty"`
}

func count(m *map[string]int64, item string, amount int64) {
	if *m == nil {
		*m = map[string]int64{}
	}
	(*m)[item] += amount
}

func (c *Company) Amount(item string) int64 { return c.Inventory[item] }

// Add changes the stock of item; callers must have checked that it stays >= 0.
func (c *Company) Add(item string, amount int64) {
	total := c.Inventory[item] + amount
	if total < 0 {
		panic(fmt.Sprintf("inventory of %s would become negative", item))
	}
	if c.Inventory == nil {
		c.Inventory = map[string]int64{}
	}
	if total == 0 {
		delete(c.Inventory, item)
	} else {
		c.Inventory[item] = total
	}
}

func (c *Company) StoredUnits() int64 {
	var sum int64
	for _, amount := range c.Inventory {
		sum += amount
	}
	return sum
}

func (c *Company) FreeStorage() int64 {
	if c.IsNPC {
		return NPCStorage
	}
	return max(0, c.Capacity("warehouse")-c.StoredUnits())
}

func (c *Company) Building(id int64) *Building {
	for i := range c.Buildings {
		if c.Buildings[i].ID == id {
			return &c.Buildings[i]
		}
	}
	return nil
}

func (c *Company) Capacity(kind string) int64 {
	spec := Buildings[kind]
	var sum int64
	for i := range c.Buildings {
		b := &c.Buildings[i]
		if b.Kind != kind {
			continue
		}
		level := b.Level
		if b.Constructing {
			level--
		}
		sum += spec.Capacity * level
	}
	return sum
}

// Order is an open exchange order. Its goods (sell) or its money (buy) are held
// in escrow until it is filled, cancelled or expires.
type Order struct {
	ID        int64  `json:"id"`
	CompanyID int64  `json:"company_id"`
	Item      string `json:"item"`
	Side      string `json:"side"`
	Price     int64  `json:"price"`
	Amount    int64  `json:"amount"`
	// Waiting are the units the company could not pay for or store yet, or for a
	// sell order did not have yet, and WaitingFor is the reason. They join
	// Amount once it can.
	Waiting    int64  `json:"waiting,omitempty"`
	WaitingFor string `json:"waiting_for,omitempty"`
	PlacedTick int64  `json:"placed_tick"`
	ExpiresAt  int64  `json:"expires_at"`
	// Standing marks a sell order that offers whatever the company has to
	// spare, at the world's bid but not below Floor, until it is cancelled.
	Standing bool  `json:"standing,omitempty"`
	Floor    int64 `json:"floor,omitempty"`
}

type Market struct {
	Prices       map[string]int64 `json:"prices"`
	WorldBuckets map[string]int64 `json:"world_buckets"`
	LastTrade    map[string]int64 `json:"last_trade"`
	Orders       []Order          `json:"orders"`
	// Segments is the world's demand and supply per item.
	Segments map[string]Segment `json:"segments,omitempty"`
	// BrokerPot is today's broker share so far, see BrokerShareBPS.
	BrokerPot int64 `json:"broker_pot,omitempty"`
	// History is the quoted price of each item at the last PriceHistoryDays
	// midnights, oldest first.
	History map[string][]int64 `json:"history,omitempty"`
	// Events are the world events of the round, oldest first.
	Events []WorldEvent `json:"events,omitempty"`
	// Campaigns are the companies' campaigns, see Campaign.
	Campaigns []Campaign `json:"campaigns,omitempty"`
	// Warned maps items to the tick of their last price warning, negative for
	// a warning of a fall.
	Warned map[string]int64 `json:"warned,omitempty"`
	// Sentiment are the rated press releases still moving demand.
	Sentiment []Sentiment `json:"sentiment,omitempty"`
	// Rumors are the rumors going round.
	Rumors []Rumor `json:"rumors,omitempty"`
}

func (m *Market) Order(id int64) *Order {
	for i := range m.Orders {
		if m.Orders[i].ID == id {
			return &m.Orders[i]
		}
	}
	return nil
}

// Event is something that happened in a tick. CompanyID 0 means no company.
type Event struct {
	Tick      int64          `json:"tick"`
	Kind      string         `json:"kind"`
	CompanyID int64          `json:"company_id"`
	Payload   map[string]any `json:"payload"`
	Public    bool           `json:"public"`
}

type Params map[string]any

type Action struct {
	CompanyID int64  `json:"company_id"`
	Kind      string `json:"kind"`
	Params    Params `json:"params"`
}

type World struct {
	RoundSeed   string `json:"round_seed"`
	TicksPerDay int64  `json:"ticks_per_day"`
	Tick        int64  `json:"tick"`
	// Time is the second of round time the state stands at: Tick times
	// TickSeconds after a tick, later once instant actions were applied.
	Time int64 `json:"time"`
	// EndTick is the round's last tick, 0 while the round is not planned to end.
	EndTick int64 `json:"end_tick,omitempty"`
	// Speed is the round speed, see Speeds; 0 counts as 1.
	Speed     int64      `json:"speed,omitempty"`
	NextID    int64      `json:"next_id"`
	Companies []Company  `json:"companies"`
	Market    Market     `json:"market"`
	Offers    []Offer    `json:"offers,omitempty"`
	Contracts []Contract `json:"contracts,omitempty"`
	// Evidence is what companies did to each other that a court can weigh.
	Evidence    []Evidence   `json:"evidence,omitempty"`
	Lawsuits    []Lawsuit    `json:"lawsuits,omitempty"`
	Consortiums []Consortium `json:"consortiums,omitempty"`
	// Gray are the gray market's listings.
	Gray []GrayListing `json:"gray,omitempty"`
	// Tenders are all big orders put out so far.
	Tenders []Tender `json:"tenders,omitempty"`
	// Interviewing lets the Courier's journalist ask players for interviews.
	Interviewing bool `json:"interviewing,omitempty"`
	// Interviews are the Courier's interviews with players.
	Interviews []Interview `json:"interviews,omitempty"`
}

func (w *World) TickSeconds() int64 { return DaySeconds / w.TicksPerDay }

func (w *World) SpeedFactor() int64 { return max(1, w.Speed) }

func (w *World) NewID() int64 {
	id := w.NextID
	w.NextID++
	return id
}

func (w *World) Company(id int64) *Company {
	for i := range w.Companies {
		if w.Companies[i].ID == id {
			return &w.Companies[i]
		}
	}
	return nil
}

func cloneMap(m map[string]int64) map[string]int64 {
	if m == nil {
		return nil
	}
	return maps.Clone(m)
}

func (w *World) Clone() *World {
	clone := *w
	clone.Companies = slices.Clone(w.Companies)
	for i := range clone.Companies {
		c := &clone.Companies[i]
		c.Inventory = cloneMap(c.Inventory)
		c.Buildings = slices.Clone(c.Buildings)
		for j := range c.Buildings {
			c.Buildings[j].Installed = cloneMap(c.Buildings[j].Installed)
			c.Buildings[j].Wear = cloneMap(c.Buildings[j].Wear)
			c.Buildings[j].ToInstall = cloneMap(c.Buildings[j].ToInstall)
		}
		c.Queue = slices.Clone(c.Queue)
		c.Loans = slices.Clone(c.Loans)
		c.Stats.Produced = cloneMap(c.Stats.Produced)
		c.Stats.Sold = cloneMap(c.Stats.Sold)
		c.Stats.SoldValue = cloneMap(c.Stats.SoldValue)
		c.Stats.BoughtValue = cloneMap(c.Stats.BoughtValue)
		c.Stats.Worn = cloneMap(c.Stats.Worn)
		c.Distrust = maps.Clone(c.Distrust)
		c.Research = maps.Clone(c.Research)
		c.Megaproject.Room = maps.Clone(c.Megaproject.Room)
		c.PremiumSold = cloneMap(c.PremiumSold)
		if c.Project != nil {
			project := *c.Project
			c.Project = &project
		}
		c.GrayLots = slices.Clone(c.GrayLots)
		c.Shares = maps.Clone(c.Shares)
		c.Noticed = maps.Clone(c.Noticed)
		c.Lots = slices.Clone(c.Lots)
		c.StakeCost = maps.Clone(c.StakeCost)
		c.SharesDay.Bought = maps.Clone(c.SharesDay.Bought)
		c.Day.Sold = cloneMap(c.Day.Sold)
		c.Day.Dumped = cloneMap(c.Day.Dumped)
		if c.NPC != nil {
			economy := *c.NPC
			economy.Daily = cloneMap(economy.Daily)
			c.NPC = &economy
		}
	}
	clone.Offers = slices.Clone(w.Offers)
	clone.Contracts = slices.Clone(w.Contracts)
	clone.Market = Market{
		Prices:       cloneMap(w.Market.Prices),
		WorldBuckets: cloneMap(w.Market.WorldBuckets),
		LastTrade:    cloneMap(w.Market.LastTrade),
		Orders:       slices.Clone(w.Market.Orders),
		Segments:     maps.Clone(w.Market.Segments),
		BrokerPot:    w.Market.BrokerPot,
		Warned:       cloneMap(w.Market.Warned),
	}
	clone.Tenders = slices.Clone(w.Tenders)
	for i, t := range clone.Tenders {
		clone.Tenders[i].Bids = maps.Clone(t.Bids)
	}
	clone.Evidence = slices.Clone(w.Evidence)
	clone.Lawsuits = slices.Clone(w.Lawsuits)
	for i, l := range clone.Lawsuits {
		clone.Lawsuits[i].Evidence = slices.Clone(l.Evidence)
		clone.Lawsuits[i].Statements = maps.Clone(l.Statements)
	}
	clone.Consortiums = slices.Clone(w.Consortiums)
	for i, k := range clone.Consortiums {
		clone.Consortiums[i].Members = slices.Clone(k.Members)
		clone.Consortiums[i].Invites = slices.Clone(k.Invites)
		clone.Consortiums[i].Deposits = maps.Clone(k.Deposits)
	}
	clone.Gray = slices.Clone(w.Gray)
	for i, l := range clone.Gray {
		clone.Gray[i].Tested = slices.Clone(l.Tested)
		clone.Gray[i].Bought = maps.Clone(l.Bought)
		clone.Gray[i].TestedAt = maps.Clone(l.TestedAt)
	}
	clone.Interviews = slices.Clone(w.Interviews)
	for i, iv := range clone.Interviews {
		clone.Interviews[i].Questions = slices.Clone(iv.Questions)
		clone.Interviews[i].Ratings = maps.Clone(iv.Ratings)
	}
	clone.Market.Events = slices.Clone(w.Market.Events)
	clone.Market.Campaigns = slices.Clone(w.Market.Campaigns)
	clone.Market.Sentiment = slices.Clone(w.Market.Sentiment)
	clone.Market.Rumors = slices.Clone(w.Market.Rumors)
	for i, r := range clone.Market.Rumors {
		clone.Market.Rumors[i].Checks = maps.Clone(r.Checks)
	}
	if w.Market.History != nil {
		clone.Market.History = make(map[string][]int64, len(w.Market.History))
		for item, prices := range w.Market.History {
			clone.Market.History[item] = slices.Clone(prices)
		}
	}
	return &clone
}

func NewWorld(seed string, ticksPerDay int64) *World {
	w := &World{
		RoundSeed:   seed,
		TicksPerDay: ticksPerDay,
		NextID:      1,
		Companies:   []Company{},
		Market: Market{
			Prices:       maps.Clone(BasePrices),
			WorldBuckets: map[string]int64{},
			LastTrade:    map[string]int64{},
			Orders:       []Order{},
		},
	}
	ensureSegments(w)
	return w
}

// FoundCompany adds a company with the starting package; its buildings are
// ready immediately. Company ids count from 1 and are separate from the ids of
// buildings and orders.
func FoundCompany(w *World, name, archetype string, isNPC bool) (*Company, error) {
	if !slices.Contains(Archetypes, archetype) {
		return nil, fmt.Errorf("unknown archetype %q", archetype)
	}
	company := Company{
		ID:         int64(len(w.Companies)) + 1,
		Name:       name,
		Archetype:  archetype,
		Capital:    StartCapitalFor(archetype),
		Engineers:  StartEngineers,
		Reputation: StartReputation,
		Inventory:  map[string]int64{},
		IsNPC:      isNPC,
	}
	for _, b := range StartKits[archetype] {
		company.Buildings = append(company.Buildings,
			Building{ID: w.NewID(), Kind: b.Kind, Level: b.Level, Setting: b.Setting, ReadyAt: 0})
		if b.Kind == "data_hall" {
			company.Buildings[len(company.Buildings)-1].Installed = maps.Clone(StartModules[archetype])
		}
	}
	w.Companies = append(w.Companies, company)
	return &w.Companies[len(w.Companies)-1], nil
}

// FoundNPC adds an NPC corporation. It owns no buildings and has no staff:
// it only trades, and its economy supplies or consumes goods.
func FoundNPC(w *World, name string, capital int64, inventory map[string]int64, economy NPCEconomy) *Company {
	economy.Daily = cloneMap(economy.Daily)
	company := Company{
		ID:         int64(len(w.Companies)) + 1,
		Name:       name,
		Archetype:  NPCArchetype,
		Capital:    capital,
		Reputation: StartReputation,
		Inventory:  maps.Clone(inventory),
		IsNPC:      true,
		NPC:        &economy,
	}
	if company.Inventory == nil {
		company.Inventory = map[string]int64{}
	}
	w.Companies = append(w.Companies, company)
	return &w.Companies[len(w.Companies)-1]
}

// FormatCredits writes cents as credits with two decimals, as the LLM prompts
// show money: -1234 becomes "-12.34".
func FormatCredits(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}
