package engine

import "slices"

// Tunable numbers of the simulation.
//
// Money is counted in cents (1 credit = 100), power in kW. Rates given "per day"
// are spread over the ticks of a game day by the engine.

const Credit = 100

const Wafer = "wafer"

var Grades = []string{"commodity", "server", "hbm"}

func Chip(grade string) string { return "chip:" + grade }

// Products are the modules an assembly line can make.
var Products = []string{"dimm", "rdimm", "hbm_stack"}

func Module(product string) string { return "module:" + product }

// Recipe is what one module of a product takes: chips of one grade and a part
// bought from the world at a fixed price (a PCB or an interposer), which is no
// market item, only a cost of assembling.
type Recipe struct {
	Chip     string
	Chips    int64
	PartCost int64
	// MinLevel is the assembly line level the product needs.
	MinLevel int64
}

var Recipes = map[string]Recipe{
	"dimm":      {Chip: Chip("commodity"), Chips: 8, PartCost: 1 * Credit, MinLevel: 1},
	"rdimm":     {Chip: Chip("server"), Chips: 9, PartCost: 1 * Credit, MinLevel: 1},
	"hbm_stack": {Chip: Chip("hbm"), Chips: 8, PartCost: 20 * Credit, MinLevel: 2},
}

// Items is ordered; the market clears items in this order every tick.
var Items = []string{Wafer, Chip("commodity"), Chip("server"), Chip("hbm"),
	Module("dimm"), Module("rdimm"), Module("hbm_stack")}

// Compute is what data center halls make from installed modules. It cannot be
// stored or traded on the exchange: it goes to contracts and the AI segment at
// every midnight.
const Compute = "compute"

// SegmentItems are the items the world has a segment for: the exchange items
// and compute.
var SegmentItems = append(slices.Clone(Items), Compute)

// ContractItems are what contracts can be about.
var ContractItems = SegmentItems

// ComputePerModule is the compute a day one installed module yields.
var ComputePerModule = map[string]int64{Module("rdimm"): 2, Module("hbm_stack"): 12}

// HallModules are the modules a data center hall takes, in this order.
var HallModules = []string{Module("rdimm"), Module("hbm_stack")}

// WearBPSPerDay of the installed modules, times the round's speed, fail every
// midnight.
const WearBPSPerDay = 150

var Archetypes = []string{"fab_startup", "module_assembler", "broker", "data_center"}

// NPCArchetype marks NPC corporations; players cannot pick it.
const NPCArchetype = "corporation"

const (
	// NPCStorage is the free storage of an NPC corporation: as good as endless.
	NPCStorage = 1 << 40
	// MaxStatement is the longest public statement in runes.
	MaxStatement = 280
)

const (
	// StartKitValue is what every start kit is worth in the score, cash plus
	// the buildings at their book value, before the StartBonus.
	StartKitValue = 15_000 * Credit
	// BookValuePercent is the share of their building cost that buildings are
	// worth: nobody pays full price for a used fab.
	BookValuePercent = 50
	StartEngineers   = 5
	StartReputation  = 50

	HireCost                   = 300 * Credit
	SalaryPerDay               = 50 * Credit
	MaxConcurrentConstructions = 2
	MaxQueuedConstructions     = 10
	MaxBuildingLevel           = 5
	// BuildTimeGrowthPercent is how much longer each level takes than the one
	// before.
	BuildTimeGrowthPercent = 180
	// CancelRefundPercent is what cancelling a running construction pays back.
	CancelRefundPercent = 75
)

// Speeds are the round speeds an admin can pick. A round's speed divides
// construction times and multiplies production and world demand.
var Speeds = []int64{1, 2, 5, 10}

const DaySeconds = 24 * 60 * 60

const (
	// PowerCostPerKWDay is charged for the power running producers draw,
	// averaged over the day; grid capacity itself is free.
	PowerCostPerKWDay = 20
	// MaintenanceBPSPerDay is charged on the level cost of every finished
	// building, idle or not.
	MaintenanceBPSPerDay = 50
	// StorageCostPerUnitDay is charged per unit stored above the warehouse
	// capacity.
	StorageCostPerUnitDay = 5
)

// KitBuilding is a building a company starts with.
type KitBuilding struct {
	Kind    string
	Level   int64
	Setting string
}

// StartKits are the buildings each archetype starts with: the core of its
// business.
var StartKits = map[string][]KitBuilding{
	"fab_startup":      {{"office", 1, ""}, {"warehouse", 1, ""}, {"grid", 1, ""}, {"fab", 1, ""}},
	"module_assembler": {{"office", 1, ""}, {"warehouse", 1, ""}, {"grid", 1, ""}, {"assembly_line", 1, "dimm"}},
	"broker":           {{"office", 1, ""}, {"warehouse", 2, ""}},
	"data_center":      {{"office", 1, ""}, {"warehouse", 1, ""}, {"grid", 2, ""}, {"data_hall", 1, ""}},
}

// CoreBuildings are the producers an archetype builds at the normal price;
// other producers cost OffCoreSurchargePercent more. Support buildings cost
// the same for everyone.
var CoreBuildings = map[string][]string{
	"fab_startup":      {"fab", "test_lab"},
	"module_assembler": {"assembly_line", "test_lab"},
	"data_center":      {"data_hall"},
}

// StartBonus is extra cash for the archetypes that do not start with a fab. All
// need wafers sooner or later, and by the time the others could pay for a fab
// the fab startups had twice their value.
var StartBonus = map[string]int64{
	"module_assembler": 4_000 * Credit,
	"broker":           2_000 * Credit,
	"data_center":      2_000 * Credit,
}

// StartModules are installed in the first hall. Until it can pay for the first
// stacks a data center earns nothing, and in round 13 it lost touch with the
// others in those first days.
var StartModules = map[string]map[string]int64{"data_center": {Module("hbm_stack"): 15}}

// StartCapitalFor is the cash an archetype starts with: the kit value less
// the book value of its start buildings, plus its bonus.
func StartCapitalFor(archetype string) int64 {
	var cost int64
	for _, b := range StartKits[archetype] {
		for level := int64(1); level <= b.Level; level++ {
			cost += LevelCost(b.Kind, level, archetype)
		}
	}
	return StartKitValue - cost*BookValuePercent/100 + StartBonus[archetype]
}

type BuildingSpec struct {
	Cost int64 `json:"cost"`
	// BuildMinutes is the construction time of level 1 at speed 1.
	BuildMinutes int64 `json:"build_minutes"`
	PowerKW      int64 `json:"power_kw"`
	Engineers    int64 `json:"engineers"`
	OutputPerDay int64 `json:"output_per_day"`
	Capacity     int64 `json:"capacity"`
}

// BuildingKinds is ordered as players see the build menu.
var BuildingKinds = []string{"office", "warehouse", "grid", "fab", "test_lab", "assembly_line", "data_hall"}

var Buildings = map[string]BuildingSpec{
	"office":    {Cost: 2_000 * Credit, BuildMinutes: 10, Capacity: 10},
	"warehouse": {Cost: 1_500 * Credit, BuildMinutes: 10, Capacity: 10_000},
	"grid":      {Cost: 2_000 * Credit, BuildMinutes: 15, Capacity: 2_000},
	"fab": {Cost: 6_000 * Credit, BuildMinutes: 60, PowerKW: 1_000, Engineers: 2,
		OutputPerDay: 85},
	"test_lab": {Cost: 3_000 * Credit, BuildMinutes: 30, PowerKW: 500, Engineers: 1,
		OutputPerDay: 55},
	"assembly_line": {Cost: 3_500 * Credit, BuildMinutes: 40, PowerKW: 400, Engineers: 2,
		OutputPerDay: 200},
	// Capacity is the module slots per level.
	"data_hall": {Cost: 8_000 * Credit, BuildMinutes: 90, PowerKW: 3_000, Engineers: 1, Capacity: 50},
}

var ChipsPerWafer = map[string]int64{"commodity": 12, "server": 7, "hbm": 2}

var MinTestLabLevel = map[string]int64{"commodity": 1, "server": 1, "hbm": 2}

const (
	// A node upgrade costs NodeCostMultiple times what the fab cost, stops it
	// for NodeDowntimeDays and raises its yield by NodeYieldPercent.
	NodeCostMultiple = 3
	NodeDowntimeDays = 3
	NodeYieldPercent = 30
	// Switching a test lab to another grade stops it for half a day.
	SwitchDowntimeSeconds = DaySeconds / 2
)

// NodeCost is what upgrading the fab to the advanced node costs.
func NodeCost(b *Building, archetype string) int64 {
	var cost int64
	for level := int64(1); level <= b.Level; level++ {
		cost += LevelCost(b.Kind, level, archetype)
	}
	return cost * NodeCostMultiple
}

// OutputPerDay is what the building makes or processes a day at full output.
func (b *Building) OutputPerDay() int64 {
	out := Buildings[b.Kind].OutputPerDay * b.Level
	if b.Node > 0 {
		out = out * (100 + NodeYieldPercent) / 100
	}
	return out
}

const (
	FabStartupFabDiscountPercent = 10
	OffCoreSurchargePercent      = 25
	// AssemblyScrapPercent of the chips an assembly line uses fail; module
	// assemblers lose none.
	AssemblyScrapPercent = 15
)

// ChipMilliPerModule is how many chips, in thousandths, one module of the
// product uses up with the archetype's scrap.
func ChipMilliPerModule(product, archetype string) int64 {
	scrap := int64(AssemblyScrapPercent)
	if archetype == "module_assembler" {
		scrap = 0
	}
	return Recipes[product].Chips * 1000 * 100 / (100 - scrap)
}

// UpgradeCostPercent is what a further level costs against a new building,
// which adds the same output. Upgrades save money, new buildings time.
const UpgradeCostPercent = 90

// LevelCost is the cost of bringing a building of `kind` up to `level`
// (level 1 is a new building).
func LevelCost(kind string, level int64, archetype string) int64 {
	cost := Buildings[kind].Cost
	if level > 1 {
		cost = cost * UpgradeCostPercent / 100
	}
	if kind == "fab" && archetype == "fab_startup" {
		cost = cost * (100 - FabStartupFabDiscountPercent) / 100
	}
	if OffCore(kind, archetype) {
		cost = cost * (100 + OffCoreSurchargePercent) / 100
	}
	return cost
}

// OffCore tells whether kind is a producer outside the archetype's core
// business, which costs it a surcharge. NPC corporations build nothing.
func OffCore(kind, archetype string) bool {
	_, player := StartKits[archetype]
	return player && IsProducer(kind) && !slices.Contains(CoreBuildings[archetype], kind)
}

// LevelBuildSeconds is how long bringing a building of `kind` up to `level`
// takes in a round of the given speed.
func LevelBuildSeconds(kind string, level, speed int64) int64 {
	seconds := Buildings[kind].BuildMinutes * 60
	for range level - 1 {
		seconds = seconds * BuildTimeGrowthPercent / 100
	}
	return max(1, seconds/max(1, speed))
}

var BasePrices = map[string]int64{
	Wafer:               20 * Credit,
	Chip("commodity"):   2 * Credit,
	Chip("server"):      5 * Credit,
	Chip("hbm"):         25 * Credit,
	Module("dimm"):      27 * Credit,
	Module("rdimm"):     68 * Credit,
	Module("hbm_stack"): 280 * Credit,
	Compute:             9 * Credit,
}

const (
	MaxOpenOrders     = 20
	OrderLifetimeDays = 7
	MaxOrderPrice     = 1_000_000 * Credit
	MaxOrderAmount    = 1_000_000

	TradeFeeBPS       = 200
	BrokerTradeFeeBPS = 50
	// BrokerShareBPS of what the other companies sell to the world goes to
	// the round's brokers, split evenly, so that they grow with the market.
	// Trades between players do not count: friends could trade in circles.
	BrokerShareBPS = 500

	WorldBucketCapDaysDivisor = 4
	WorldSpreadBPS            = 500
	MinPrice                  = 1

	// ReferenceCompanies is the number of player companies the world's demand
	// and outside supply are sized for; they scale linearly with the real number.
	ReferenceCompanies        = 6
	OutsideSupplyStartPercent = 90
	OutsideMaxPercent         = 150
	OutsideCutBelowPercent    = 70
	OutsideCutBPSPerDay       = 1_000
	OutsideGrowAbovePercent   = 120
	OutsideGrowBPSPerDay      = 500
	SupplyWindowDays          = 3
	MinSupplyPercent          = 10
	FairPriceMinPercent       = 25
	FairPriceMaxPercent       = 400
	PriceApproachBPSPerHour   = 200
	CycleAmplitudePercent     = 20
	CycleMinDays              = 12
	CycleMaxDays              = 20
	PriceHistoryDays          = 35
)

const (
	ContractSlots           = 3
	BrokerContractSlots     = 6
	NPCContractSlots        = 50
	MaxOpenOffers           = 10
	MaxOfferRounds          = 6
	MaxContractUnitsPerDay  = 100_000
	MaxContractDays         = 35
	MaxContractStartInDays  = 7
	MaxPrepayBPS            = 5_000
	MaxPenaltyPriceMultiple = 10

	MaxReputation       = 100
	ReputationFulfilled = 1
	ReputationBreach    = 3
	ReputationCancel    = 2
)

// InputStockTicks is for how many ticks waiting sell orders leave goods to the
// company's own labs and lines.
const InputStockTicks = 3

// DemandTrendBPSPerDay is how fast each segment's demand grows.
var DemandTrendBPSPerDay = map[string]int64{
	Wafer:               50,
	Chip("commodity"):   0,
	Chip("server"):      50,
	Chip("hbm"):         200,
	Module("dimm"):      0,
	Module("rdimm"):     50,
	Module("hbm_stack"): 200,
	Compute:             300,
}

// MaxDemandMultiple caps how often its start volume a segment can grow to. A
// round of 35 days at speed 1 stays below it; without a cap a long fast round
// would end with a segment nobody can fill.
const MaxDemandMultiple = 4

// PriceExponent is 1/elasticity as a fraction {p, q}: the fair price moves with
// (demand/supply)^(p/q). Commodity buyers switch easily; AI buyers pay anything.
var PriceExponent = map[string][2]int64{
	Wafer:               {1, 1},
	Chip("commodity"):   {2, 3},
	Chip("server"):      {1, 1},
	Chip("hbm"):         {1, 1},
	Module("dimm"):      {2, 3},
	Module("rdimm"):     {1, 1},
	Module("hbm_stack"): {1, 1},
	Compute:             {1, 1},
}

// WorldDailyVolume is each segment's demand per day at round start, for
// ReferenceCompanies companies.
var WorldDailyVolume = map[string]int64{
	Wafer:               2_000,
	Chip("commodity"):   20_000,
	Chip("server"):      10_000,
	Chip("hbm"):         2_000,
	Module("dimm"):      1_500,
	Module("rdimm"):     800,
	Module("hbm_stack"): 120,
	Compute:             3_000,
}

func TradeFee(value int64, archetype string) int64 {
	bps := int64(TradeFeeBPS)
	if archetype == "broker" {
		bps = BrokerTradeFeeBPS
	}
	return value * bps / 10_000
}
