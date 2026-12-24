package engine

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const tpd = 96

func newTestWorld(t *testing.T) *World {
	t.Helper()
	w := NewWorld("seed", tpd)
	for _, c := range []struct{ name, archetype string }{
		{"Acme Memory", "fab_startup"},
		{"Bytes R Us", "module_assembler"},
	} {
		company, err := FoundCompany(w, c.name, c.archetype, false)
		if err != nil {
			t.Fatal(err)
		}
		bare(company)
	}
	return w
}

// bare strips a company to office, warehouse and grid with 10,000 credits,
// so tests of the mechanics do not depend on the start kits.
func bare(c *Company) {
	c.Buildings = c.Buildings[:0]
	for _, kind := range []string{"office", "warehouse", "grid"} {
		c.Buildings = append(c.Buildings, Building{ID: int64(len(c.Buildings)) + 1 + c.ID*100, Kind: kind, Level: 1})
	}
	c.Capital = bareCapital
}

const bareCapital = 10_000 * Credit

func act(companyID int64, kind string, params Params) Action {
	return Action{CompanyID: companyID, Kind: kind, Params: params}
}

func run(w *World, ticks int, actionsAt map[int64][]Action) (*World, []Event) {
	var all []Event
	for range ticks {
		var events []Event
		w, events = Step(w, actionsAt[w.Tick+1])
		all = append(all, events...)
	}
	return w, all
}

const anyCompany = -1

func kinds(events []Event, companyID int64) []string {
	var out []string
	for _, e := range events {
		if companyID == anyCompany || e.CompanyID == companyID {
			out = append(out, e.Kind)
		}
	}
	return out
}

func reasons(events []Event) []string {
	var out []string
	for _, e := range events {
		if e.Kind == "action_rejected" {
			out = append(out, e.Payload["reason"].(string))
		}
	}
	return out
}

func firstOfKind(t *testing.T, c *Company, kind string) *Building {
	t.Helper()
	for i := range c.Buildings {
		if c.Buildings[i].Kind == kind {
			return &c.Buildings[i]
		}
	}
	t.Fatalf("no %s", kind)
	return nil
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestStepDoesNotMutateInput(t *testing.T) {
	w := newTestWorld(t)
	w, _ = Step(w, []Action{act(1, "place_order", Params{"item": Wafer, "side": "buy", "price": 2_000, "amount": 5})})
	before := mustJSON(t, w)
	Step(w, []Action{
		act(1, "build", Params{"kind": "fab"}),
		act(1, "cancel_order", Params{"order_id": w.Market.Orders[0].ID}),
		act(2, "hire", Params{"count": 1}),
	})
	if after := mustJSON(t, w); after != before {
		t.Fatalf("input changed:\n%s\n%s", before, after)
	}
}

func TestStateSurvivesJSONRoundtrip(t *testing.T) {
	w, _ := Step(newTestWorld(t), []Action{act(1, "build", Params{"kind": "test_lab", "grade": "server"})})
	var back World
	if err := json.Unmarshal([]byte(mustJSON(t, w)), &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(&back, w) {
		t.Fatalf("roundtrip differs:\n%+v\n%+v", back, *w)
	}
}

func TestReplayIsDeterministic(t *testing.T) {
	w := newTestWorld(t)
	actionsAt := map[int64][]Action{
		1: {act(1, "build", Params{"kind": "fab"})},
		5: {act(2, "hire", Params{"count": 2})},
	}
	first, firstEvents := run(w, 2*tpd, actionsAt)
	second, secondEvents := run(w, 2*tpd, actionsAt)
	if mustJSON(t, first) != mustJSON(t, second) {
		t.Fatal("states differ")
	}
	if mustJSON(t, firstEvents) != mustJSON(t, secondEvents) {
		t.Fatal("events differ")
	}
}

func TestFabStartupBuildsCheaperFab(t *testing.T) {
	w, events := Step(newTestWorld(t), []Action{
		act(1, "build", Params{"kind": "fab"}),
		act(2, "build", Params{"kind": "fab"}),
	})
	fabCost := Buildings["fab"].Cost
	if got := w.Company(1).Capital; got != bareCapital-fabCost*(100-FabStartupFabDiscountPercent)/100 {
		t.Errorf("fab startup capital %d", got)
	}
	if got := w.Company(2).Capital; got != bareCapital-fabCost*(100+OffCoreSurchargePercent)/100 {
		t.Errorf("assembler capital %d, want the off-core surcharge", got)
	}
	if got := kinds(events, anyCompany); !slices.Equal(got, []string{"build_done", "build_done"}) {
		t.Errorf("events %v", got)
	}
}

// The fab is ordered 100 s into the round and takes an hour, so it finishes
// 100 s into tick 5 and produces for the remaining 800 s of that tick only.
func TestConstructionTakesTimeAndThenProduces(t *testing.T) {
	w, _, err := Apply(newTestWorld(t), act(1, "build", Params{"kind": "fab"}), 100)
	if err != nil {
		t.Fatal(err)
	}
	fab := w.Company(1).Buildings[len(w.Company(1).Buildings)-1]
	if fab.ReadyAt != 100+3600 || fab.StartedAt != 100 || !fab.Constructing {
		t.Fatalf("fab %+v", fab)
	}
	w, events := run(w, 4, nil)
	if slices.Contains(kinds(events, 1), "building_completed") {
		t.Fatal("fab finished early")
	}
	w, events = run(w, 1, nil)
	if !slices.Contains(kinds(events, 1), "building_completed") || events[0].Tick != 5 {
		t.Fatalf("events %v", events)
	}
	perDay := Buildings["fab"].OutputPerDay
	if got := w.Company(1).Building(fab.ID).Progress; got != perDay*800 {
		t.Fatalf("progress %d after 800 s", got)
	}
	w, _ = run(w, tpd, nil)
	if got := w.Company(1).Amount(Wafer); got != perDay*(w.Time-fab.ReadyAt)/DaySeconds {
		t.Fatalf("wafers %d", got)
	}
}

func TestRejectionsAreReportedNotRaised(t *testing.T) {
	w, events := Step(newTestWorld(t), []Action{
		act(1, "build", Params{"kind": "casino"}),
		act(1, "build", Params{"kind": "test_lab", "grade": "nope"}),
		act(1, "hire", Params{"count": 999}),
		act(1, "hire", Params{"count": "5"}),
		act(1, "hire", Params{"count": true}),
		act(1, "hire", Params{"count": 2.5}),
		act(1, "upgrade", Params{"building_id": 12345}),
		act(1, "teleport", Params{}),
	})
	want := []string{
		"invalid_kind", "invalid_grade", "invalid_count", "invalid_count", "invalid_count",
		"invalid_count", "invalid_building_id", "unknown_action",
	}
	if got := reasons(events); !slices.Equal(got, want) {
		t.Fatalf("reasons %v", got)
	}
	if w.Company(1).Capital != bareCapital {
		t.Fatal("rejected actions cost money")
	}
}

func TestStoredJSONNumbersAreAccepted(t *testing.T) {
	var params Params
	if err := json.Unmarshal([]byte(`{"count": 2}`), &params); err != nil {
		t.Fatal(err)
	}
	w, events := Step(newTestWorld(t), []Action{act(1, "hire", params)})
	if w.Company(1).Engineers != StartEngineers+2 {
		t.Fatalf("events %v", events)
	}
}

func TestConstructionSlotsAreLimited(t *testing.T) {
	var actions []Action
	for range 3 {
		actions = append(actions, act(1, "build", Params{"kind": "warehouse"}))
	}
	w, events := Step(newTestWorld(t), actions)
	want := []string{"build_done", "build_done", "build_done"}
	if got := kinds(events, anyCompany); !slices.Equal(got, want) {
		t.Fatalf("events %v", got)
	}
	if events[2].Payload["queued"] != true || len(w.Company(1).Queue) != 1 || w.Company(1).Constructions() != 2 {
		t.Fatalf("third build %v, queue %v", events[2].Payload, w.Company(1).Queue)
	}
}

func TestHiringNeedsOfficeSpaceAndMoney(t *testing.T) {
	w, events := Step(newTestWorld(t), []Action{
		act(1, "hire", Params{"count": 5}),
		act(1, "hire", Params{"count": 1}),
	})
	c := w.Company(1)
	if c.Engineers != 10 || c.Capital != bareCapital-5*HireCost {
		t.Fatalf("engineers %d capital %d", c.Engineers, c.Capital)
	}
	if got := reasons(events); !slices.Equal(got, []string{"no_office_space"}) {
		t.Fatalf("reasons %v", got)
	}
}

func TestPayrollOncePerDay(t *testing.T) {
	w, events := run(newTestWorld(t), tpd, nil)
	if got := kinds(events, 1); !slices.Equal(got, []string{"payroll", "running_costs"}) {
		t.Fatalf("events %v", got)
	}
	upkeep := startMaintenance("fab_startup")
	if got := w.Company(1).Capital; got != bareCapital-StartEngineers*SalaryPerDay-upkeep {
		t.Fatalf("capital %d", got)
	}
}

func startMaintenance(archetype string) int64 {
	var value int64
	for _, kind := range []string{"office", "warehouse", "grid"} {
		value += LevelCost(kind, 1, archetype)
	}
	return value * MaintenanceBPSPerDay / 10_000
}

func runningCosts(t *testing.T, events []Event, companyID int64) map[string]any {
	t.Helper()
	for _, e := range events {
		if e.Kind == "running_costs" && e.CompanyID == companyID {
			return e.Payload
		}
	}
	t.Fatalf("no running costs for company %d", companyID)
	return nil
}

func TestMaintenanceSkipsBuildingsUnderConstruction(t *testing.T) {
	upkeep := func(kind string) int64 { return LevelCost(kind, 1, "fab_startup") * MaintenanceBPSPerDay / 10_000 }
	w := readyCompany(newTestWorld(t), 1, "fab")
	w, _ = run(w, int(tpd-w.Tick%tpd-1), nil)
	fab := firstOfKind(t, w.Company(1), "fab").ID
	w, events := Step(w, []Action{act(1, "build", Params{"kind": "test_lab"})})
	if got, want := runningCosts(t, events, 1)["maintenance"], startMaintenance("fab_startup")+upkeep("fab"); got != want {
		t.Fatalf("maintenance %v, want %d", got, want)
	}

	w, _ = run(w, int(tpd-1), nil)
	_, events = Step(w, []Action{act(1, "upgrade", Params{"building_id": fab})})
	if got, want := runningCosts(t, events, 1)["maintenance"], startMaintenance("fab_startup")+upkeep("test_lab"); got != want {
		t.Fatalf("maintenance during the fab's upgrade %v, want %d", got, want)
	}
}

func TestPowerIsBilledForWhatRunningProducersUse(t *testing.T) {
	w := readyCompany(newTestWorld(t), 1, "fab")
	w, _ = run(w, int(tpd-w.Tick%tpd), nil)
	forecast := DailyCosts(w, w.Company(1))
	if forecast.Power != Buildings["fab"].PowerKW*PowerCostPerKWDay {
		t.Fatalf("forecast %+v", forecast)
	}
	w, _ = run(w, tpd/2, nil)
	w.Company(1).Engineers = 0
	if got := DailyCosts(w, w.Company(1)).Power; got != forecast.Power {
		t.Fatalf("forecast before the fab notices %d", got)
	}
	var events []Event
	w, events = run(w, tpd/2, nil)
	if got := runningCosts(t, events, 1)["power"]; got != forecast.Power/2 {
		t.Fatalf("power for half a day %v, want %d", got, forecast.Power/2)
	}
	if got := DailyCosts(w, w.Company(1)).Power; got != 0 || w.Company(1).PowerUsed != 0 {
		t.Fatalf("forecast %d, used %d after midnight", got, w.Company(1).PowerUsed)
	}
	if got := w.Company(1).Stats.Power; got < forecast.Power/2 {
		t.Fatalf("stats %d", got)
	}
}

func TestStorageAboveCapacityCosts(t *testing.T) {
	w := newTestWorld(t)
	c := w.Company(1)
	c.Add(Chip("commodity"), c.Capacity("warehouse")+1_000)
	w.Company(2).Add(Chip("commodity"), 1_000)
	w, events := run(w, tpd, nil)
	if got := runningCosts(t, events, 1)["storage"]; got != int64(1_000*StorageCostPerUnitDay) {
		t.Fatalf("storage %v", got)
	}
	if got := runningCosts(t, events, 2)["storage"]; got != int64(0) {
		t.Fatalf("storage within capacity %v", got)
	}
	k := runningCosts(t, events, 1)
	if k["amount"] != k["power"].(int64)+k["maintenance"].(int64)+k["storage"].(int64) {
		t.Fatalf("total %v", k)
	}
	if s := w.Company(1).Stats; s.Storage != 1_000*StorageCostPerUnitDay || s.Maintenance != startMaintenance("fab_startup") {
		t.Fatalf("stats %+v", s)
	}
}

func TestForecastMatchesTheBill(t *testing.T) {
	w := readyCompany(newTestWorld(t), 1, "fab", "test_lab")
	w.Company(1).Add(Wafer, 500)
	w, _ = run(w, int(tpd-w.Tick%tpd), nil)
	forecast := DailyCosts(w, w.Company(1))
	before := w.Company(1).Capital
	w, events := run(w, tpd, nil)
	k := runningCosts(t, events, 1)
	if k["power"] != forecast.Power || k["maintenance"] != forecast.Maintenance || forecast.Total != forecast.Salaries+forecast.Power+forecast.Maintenance {
		t.Fatalf("bill %v, forecast %+v", k, forecast)
	}
	if got := before - w.Company(1).Capital; got != forecast.Total {
		t.Fatalf("paid %d, forecast %d", got, forecast.Total)
	}
}

// readyCompany gives company id finished buildings of the given kinds.
func readyCompany(w *World, id int64, extra ...string) *World {
	w.Company(id).Capital += 100_000 * Credit
	for _, kind := range extra {
		w, _ = Step(w, []Action{act(id, "build", Params{"kind": kind})})
		w, _ = run(w, tpd, nil)
	}
	return w
}

func TestTestLabTurnsWafersIntoChips(t *testing.T) {
	w := readyCompany(newTestWorld(t), 2, "test_lab")
	w.Company(2).Add(Wafer, 1_000)
	w, _ = run(w, tpd, nil)
	c := w.Company(2)
	used := 1_000 - c.Amount(Wafer)
	if used != Buildings["test_lab"].OutputPerDay {
		t.Fatalf("used %d wafers", used)
	}
	perWafer := ChipsPerWafer["commodity"]
	if got := c.Amount(Chip("commodity")); got != used*perWafer {
		t.Fatalf("chips %d", got)
	}
}

func TestHBMNeedsTestLabLevelTwo(t *testing.T) {
	w := readyCompany(newTestWorld(t), 2, "test_lab")
	lab := firstOfKind(t, w.Company(2), "test_lab").ID
	w, events := Step(w, []Action{act(2, "configure", Params{"building_id": lab, "grade": "hbm"})})
	if got := reasons(events); !slices.Equal(got, []string{"level_too_low"}) {
		t.Fatalf("reasons %v", got)
	}
	w, _ = Step(w, []Action{act(2, "upgrade", Params{"building_id": lab})})
	w, _ = run(w, 2*tpd, nil)
	_, events = Step(w, []Action{act(2, "configure", Params{"building_id": lab, "grade": "hbm"})})
	if got := kinds(events, 2); len(got) == 0 || got[0] != "configure_done" {
		t.Fatalf("events %v", got)
	}
}

func TestIdleReasonsAreReportedOnce(t *testing.T) {
	w, events := run(newTestWorld(t), 2*tpd,
		map[int64][]Action{1: {act(2, "build", Params{"kind": "test_lab"})}})
	var idle []Event
	for _, e := range events {
		if e.Kind == "building_idle" {
			idle = append(idle, e)
		}
	}
	if len(idle) != 1 || idle[0].Payload["reason"] != "no_wafers" {
		t.Fatalf("idle events %v", idle)
	}
	w.Company(2).Add(Wafer, 10)
	_, events = run(w, 2, nil)
	if !slices.Contains(kinds(events, 2), "building_running") {
		t.Fatalf("events %v", kinds(events, 2))
	}
}

func idleByKind(c *Company) map[string][]string {
	out := map[string][]string{}
	for _, b := range c.Buildings {
		if IsProducer(b.Kind) {
			out[b.Kind] = append(out[b.Kind], b.IdleReason)
		}
	}
	return out
}

func TestPowerLimitsProduction(t *testing.T) {
	w := readyCompany(newTestWorld(t), 1, "fab", "fab", "test_lab")
	w, _ = run(w, 1, nil)
	want := map[string][]string{"fab": {"", ""}, "test_lab": {"no_power"}}
	if got := idleByKind(w.Company(1)); !reflect.DeepEqual(got, want) {
		t.Fatalf("idle %v", got)
	}
}

func TestEngineersLimitProduction(t *testing.T) {
	w := readyCompany(newTestWorld(t), 1, "fab", "fab")
	w, _ = Step(w, []Action{act(1, "fire", Params{"count": 2})})
	c := w.Company(1)
	before := c.Amount(Wafer)
	w, _ = run(w, int(tpd), nil)
	c = w.Company(1)
	if full, half := c.Buildings[len(c.Buildings)-2], c.Buildings[len(c.Buildings)-1]; full.ShortOf != "" || half.ShortOf != "no_engineers" || half.Share != 500 {
		t.Fatalf("full %+v, half %+v", full, half)
	}
	if got, want := c.Amount(Wafer)-before, Buildings["fab"].OutputPerDay*3/2; got < want-1 || got > want+1 {
		t.Errorf("made %d wafers, want %d", got, want)
	}
	w.Company(1).Engineers = 0
	w, _ = run(w, 1, nil)
	if b := w.Company(1).Buildings[len(w.Company(1).Buildings)-1]; b.ShortOf != "" || b.Share != 0 {
		t.Errorf("standing still, but short %q at %d", b.ShortOf, b.Share)
	}
	want := map[string][]string{"fab": {"no_engineers", "no_engineers"}}
	if got := idleByKind(w.Company(1)); !reflect.DeepEqual(got, want) {
		t.Fatalf("idle %v", got)
	}
}

func TestFullWarehouseStopsFab(t *testing.T) {
	w := readyCompany(newTestWorld(t), 1, "fab")
	c := w.Company(1)
	c.Add(Chip("server"), c.FreeStorage())
	wafers := c.Amount(Wafer)
	w, _ = run(w, tpd, nil)
	if fab := firstOfKind(t, w.Company(1), "fab"); fab.IdleReason != "storage_full" {
		t.Fatalf("fab idle reason %q", fab.IdleReason)
	}
	if got := w.Company(1).Amount(Wafer); got != wafers {
		t.Fatalf("wafers %d, want %d", got, wafers)
	}
}

func TestFiringEveryoneIsAllowedOnce(t *testing.T) {
	w, events := Step(newTestWorld(t), []Action{
		act(1, "fire", Params{"count": StartEngineers}),
		act(1, "fire", Params{"count": 1}),
	})
	if w.Company(1).Engineers != 0 {
		t.Fatalf("engineers %d", w.Company(1).Engineers)
	}
	if got := reasons(events); !slices.Equal(got, []string{"invalid_count"}) {
		t.Fatalf("reasons %v", got)
	}
}

// Paused fabs do not draw power, so the test lab gets it back.
func TestIdleFabsFreeTheirPower(t *testing.T) {
	w := readyCompany(newTestWorld(t), 1, "fab", "fab", "test_lab")
	w, _ = run(w, 1, nil)
	lab := firstOfKind(t, w.Company(1), "test_lab").ID
	w.Company(1).Add(Wafer, 1_000)
	w, _ = Step(w, []Action{act(1, "pause", Params{"building_id": firstOfKind(t, w.Company(1), "fab").ID})})
	if reason := w.Company(1).Building(lab).IdleReason; reason != "" {
		t.Fatalf("lab idle: %q", reason)
	}
}

func TestStatsCountProductionInvestmentAndSalaries(t *testing.T) {
	w := newTestWorld(t)
	w, _ = run(w, tpd*3, map[int64][]Action{1: {act(1, "build", Params{"kind": "fab"})}})
	s := w.Company(1).Stats
	if s.Invested != LevelCost("fab", 1, "fab_startup") || s.Salaries != 3*StartEngineers*SalaryPerDay {
		t.Fatalf("stats %+v", s)
	}
	if s.Produced[Wafer] != w.Company(1).Amount(Wafer) || s.Produced[Wafer] == 0 {
		t.Fatalf("produced %v, stock %d", s.Produced, w.Company(1).Amount(Wafer))
	}
}

func TestNPCCorporations(t *testing.T) {
	w := NewWorld("seed", 4)
	player, _ := FoundCompany(w, "Player", "fab_startup", false)
	playerID := player.ID
	npc := FoundNPC(w, "Omnivore Compute", 1000*Credit, map[string]int64{Chip("hbm"): 50, Wafer: 5},
		NPCEconomy{Income: 200 * Credit, Daily: map[string]int64{Chip("hbm"): -30, Wafer: -10, Chip("server"): 7}})
	npcID := npc.ID
	if npc.Archetype != NPCArchetype || npc.Engineers != 0 || len(npc.Buildings) != 0 {
		t.Fatalf("npc %+v", npc)
	}

	w, events := Step(w, []Action{
		{CompanyID: npcID, Kind: "announce", Params: Params{"text": "  We need more HBM.  ", "wire": true}},
		{CompanyID: playerID, Kind: "announce", Params: Params{"text": "Hello"}},
		{CompanyID: npcID, Kind: "announce", Params: Params{"text": strings.Repeat("x", MaxStatement+1)}},
		{CompanyID: npcID, Kind: "place_order", Params: Params{"item": Chip("hbm"), "side": "buy", "price": 1, "amount": 100_000}},
	})
	var statement *Event
	var rejections []string
	for i, e := range events {
		switch e.Kind {
		case "statement":
			statement = &events[i]
		case "action_rejected":
			rejections = append(rejections, e.Payload["reason"].(string))
		}
	}
	if statement == nil || !statement.Public || statement.Payload["text"] != "We need more HBM." ||
		statement.Payload["name"] != "Omnivore Compute" || statement.Payload["wire"] != true {
		t.Errorf("statement %+v", statement)
	}
	if !slices.Equal(rejections, []string{"npc_only", "invalid_text"}) {
		t.Errorf("rejections %v; an NPC buy needs no warehouse", rejections)
	}

	before := w.Clone()
	for w.Tick%w.TicksPerDay != 0 {
		w, _ = Step(w, nil)
	}
	c := w.Company(npcID)
	if c.Amount(Chip("hbm")) != 20 || c.Amount(Wafer) != 0 || c.Amount(Chip("server")) != 7 {
		t.Errorf("inventory after a day %v", c.Inventory)
	}
	if got := c.Capital - before.Company(npcID).Capital; got != 200*Credit {
		t.Errorf("capital changed by %d, want the income", got)
	}
	if k := DailyCosts(w, c); k.Total != 0 {
		t.Errorf("an NPC pays running costs: %+v", k)
	}
	c.NPC.Daily[Wafer] = 99
	if before.Company(npcID).NPC == c.NPC || before.Company(npcID).NPC.Daily[Wafer] != -10 {
		t.Error("Clone shares the NPC economy")
	}
}

func TestFormatCredits(t *testing.T) {
	for cents, want := range map[int64]string{0: "0.00", 5: "0.05", 1234: "12.34", -1234: "-12.34", -5: "-0.05"} {
		if got := FormatCredits(cents); got != want {
			t.Errorf("%d: %q, want %q", cents, got, want)
		}
	}
}

func TestAssemblyLineTurnsChipsIntoModules(t *testing.T) {
	w := readyCompany(newTestWorld(t), 2, "assembly_line")
	c := w.Company(2)
	c.Add(Chip("commodity"), 1_000)
	capital := c.Capital
	w, _ = run(w, tpd, nil)
	c = w.Company(2)
	made := c.Amount(Module("dimm"))
	if made != 1_000/8 {
		t.Fatalf("made %d dimms", made)
	}
	if c.Amount(Chip("commodity")) != 1_000-made*8 || c.Stats.Parts != made*Recipes["dimm"].PartCost {
		t.Fatalf("chips %d, parts %d", c.Amount(Chip("commodity")), c.Stats.Parts)
	}
	if line := firstOfKind(t, c, "assembly_line"); line.IdleReason != "no_chips" {
		t.Fatalf("idle %q", line.IdleReason)
	}
	if c.Capital >= capital-made*Recipes["dimm"].PartCost {
		t.Fatal("parts were not paid")
	}
}

func TestAssemblyLineNeedsCashForParts(t *testing.T) {
	w := readyCompany(newTestWorld(t), 2, "assembly_line")
	c := w.Company(2)
	c.Add(Chip("commodity"), 10_000)
	c.Capital = 10 * Credit
	w, _ = run(w, tpd/4, nil)
	c = w.Company(2)
	if c.Amount(Module("dimm")) != 10 || firstOfKind(t, c, "assembly_line").IdleReason != "no_cash" {
		t.Fatalf("dimms %d, idle %q", c.Amount(Module("dimm")), firstOfKind(t, c, "assembly_line").IdleReason)
	}
}

func TestHBMStacksNeedLineLevelTwo(t *testing.T) {
	w := readyCompany(newTestWorld(t), 2, "assembly_line")
	line := firstOfKind(t, w.Company(2), "assembly_line").ID
	_, events := Step(w, []Action{act(2, "configure", Params{"building_id": line, "product": "hbm_stack"})})
	if got := reasons(events); !slices.Equal(got, []string{"level_too_low"}) {
		t.Fatalf("reasons %v", got)
	}
	built, _ := Step(w, []Action{act(2, "build", Params{"kind": "assembly_line", "product": "hbm_stack"})})
	if b := built.Company(2).Buildings[len(built.Company(2).Buildings)-1]; b.Kind != "assembly_line" || b.Setting != "dimm" || b.NextSetting != "hbm_stack" {
		t.Fatalf("new line %+v", b)
	}
	w, events = Step(w, []Action{act(2, "configure", Params{"building_id": line, "product": "rdimm"})})
	if got := kinds(events, 2); len(got) == 0 || got[0] != "configure_done" || firstOfKind(t, w.Company(2), "assembly_line").Setting != "rdimm" {
		t.Fatalf("events %v", got)
	}
}

func TestStartKitsAreWorthTheSame(t *testing.T) {
	w := NewWorld("seed", tpd)
	for _, archetype := range Archetypes {
		c, err := FoundCompany(w, archetype, archetype, false)
		if err != nil {
			t.Fatal(err)
		}
		var cost int64
		for _, b := range c.Buildings {
			for level := int64(1); level <= b.Level; level++ {
				cost += LevelCost(b.Kind, level, archetype)
			}
		}
		worth := c.Capital + cost*BookValuePercent/100
		if archetype == "data_center" && c.Buildings[3].Installed[Module("hbm_stack")] == 0 {
			t.Error("the data center starts with an empty hall")
		}
		if worth != StartKitValue+StartBonus[c.Archetype] || c.Capital <= 0 {
			t.Errorf("%s: worth %d with capital %d", archetype, worth, c.Capital)
		}
	}
	if !slices.ContainsFunc(w.Company(1).Buildings, func(b Building) bool { return b.Kind == "fab" && b.Operational() }) {
		t.Error("the fab startup has no working fab")
	}
	if OffCore("warehouse", "fab_startup") || !OffCore("assembly_line", "fab_startup") || OffCore("fab", "corporation") {
		t.Error("the surcharge hits the wrong buildings")
	}
}

func TestAssemblyScrapsChipsExceptForAssemblers(t *testing.T) {
	w := newTestWorld(t)
	for _, id := range []int64{1, 2} {
		w = readyCompany(w, id, "assembly_line")
	}
	start := map[int64][2]int64{}
	for _, id := range []int64{1, 2} {
		c := w.Company(id)
		c.Add(Chip("commodity"), 100_000)
		start[id] = [2]int64{c.Amount(Chip("commodity")), c.Amount(Module("dimm"))}
	}
	w, _ = run(w, tpd, nil)
	for id, want := range map[int64]int64{1: 200 * 8 * 100 / 85, 2: 200 * 8} {
		c := w.Company(id)
		if made := c.Amount(Module("dimm")) - start[id][1]; made != 200 {
			t.Fatalf("company %d made %d dimms", id, made)
		}
		if used := start[id][0] - c.Amount(Chip("commodity")); used < want || used > want+1 {
			t.Errorf("company %d used %d chips, want %d", id, used, want)
		}
	}
}

func TestNodeUpgradeStopsTheFabAndRaisesItsYield(t *testing.T) {
	w := readyCompany(newTestWorld(t), 1, "fab")
	var fab int64
	for _, b := range w.Company(1).Buildings {
		if b.Kind == "fab" {
			fab = b.ID
		}
	}
	for w.Tick%tpd != 0 {
		w, _ = Step(w, nil)
	}
	capital := w.Company(1).Capital
	w, events := Step(w, []Action{act(1, "upgrade_node", Params{"building_id": fab}),
		act(1, "upgrade_node", Params{"building_id": fab})})
	if got := reasons(events); len(got) != 1 || got[0] != "building_busy" {
		t.Fatalf("rejections %v", got)
	}
	cost := LevelCost("fab", 1, "fab_startup") * NodeCostMultiple
	if paid := capital - w.Company(1).Capital; paid != cost {
		t.Errorf("paid %d, want %d", paid, cost)
	}
	wafers := w.Company(1).Amount(Wafer)
	w, _ = run(w, NodeDowntimeDays*tpd-1, nil)
	if got := w.Company(1).Amount(Wafer); got != wafers {
		t.Fatalf("the fab made %d wafers while down", got-wafers)
	}
	wafers = w.Company(1).Amount(Wafer)
	w, _ = run(w, tpd+1, nil)
	want := Buildings["fab"].OutputPerDay * (100 + NodeYieldPercent) / 100
	if made := w.Company(1).Amount(Wafer) - wafers; made < want-1 || made > want+1 {
		t.Errorf("made %d wafers a day after the upgrade, want %d", made, want)
	}
}

func TestSwitchingAGradeStopsTheLabForHalfADay(t *testing.T) {
	w := readyCompany(newTestWorld(t), 1, "test_lab")
	c := w.Company(1)
	c.Add(Wafer, 1_000)
	var lab int64
	for _, b := range c.Buildings {
		if b.Kind == "test_lab" {
			lab = b.ID
		}
	}
	w, _ = Step(w, []Action{act(1, "configure", Params{"building_id": lab, "grade": "server"})})
	w, _ = run(w, tpd/2-1, nil)
	if got := w.Company(1).Amount(Chip("server")); got != 0 {
		t.Fatalf("the lab tested while switching: %d chips", got)
	}
	w, _ = run(w, tpd/2+1, nil)
	if w.Company(1).Amount(Chip("server")) == 0 {
		t.Error("the lab did not resume after half a day")
	}
}
