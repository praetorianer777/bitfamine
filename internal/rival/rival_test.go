package rival

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/bitfamine/internal/db/dbtest"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/llm"
	"github.com/praetorianer777/bitfamine/internal/score"
)

func company(t *testing.T) (*engine.World, *engine.Company) {
	t.Helper()
	w := engine.NewWorld("seed", 96)
	c, err := engine.FoundCompany(w, "Qwen 1", "fab_startup", false)
	if err != nil {
		t.Fatal(err)
	}
	c.Strategy, c.Persona = game.LLMStrategy, "hbm"
	bare(c)
	return w, c
}

// bare leaves a company only office, warehouse and grid with 10,000 credits,
// the state before the start kits.
func bare(c *engine.Company) {
	c.Buildings = c.Buildings[:3]
	c.Capital = 10_000 * engine.Credit
}

func TestParseTurnsRepliesIntoActions(t *testing.T) {
	w, c := company(t)
	c.Add(engine.Wafer, 50)
	c.Buildings = append(c.Buildings, engine.Building{ID: w.NewID(), Kind: "fab", Level: 1})
	turn := Plan(w, c, 3360, nil)
	actions, err := turn.Parse(`{"plan":"Build a fab and sell wafers.","actions":[
		{"action":"build","kind":"fab"},
		{"action":"build","kind":"test_lab","grade":"server"},
		{"action":"hire","count":2},
		{"action":"sell","item":"wafer","amount":50,"price":19.5}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(actions) != 4 || actions[1].Params["grade"] != "server" || actions[3].Kind != "place_order" ||
		actions[3].Params["price"] != int64(1950) || actions[3].Params["item"] != engine.Wafer {
		t.Fatalf("actions %+v", actions)
	}
	next, events := engine.Step(w, actions)
	for _, e := range events {
		if e.Kind == "action_rejected" {
			t.Errorf("rejected %v", e.Payload)
		}
	}
	if len(next.Company(c.ID).Buildings) != 6 {
		t.Errorf("buildings %v", next.Company(c.ID).Buildings)
	}

	for reply, why := range map[string]string{
		`{"plan":"x","actions":[{"action":"sell","item":"hbm","amount":1,"price":20}]}`:                                      "selling what it does not hold",
		`{"plan":"x","actions":[{"action":"hire","count":99}]}`:                                                              "more engineers than the office holds",
		`{"plan":"x","actions":[{"action":"upgrade","building_id":99999}]}`:                                                  "a building it does not own",
		`{"plan":"x","actions":[{"action":"build","kind":"test_lab","grade":"hbm"}]}`:                                        "an HBM lab at level 1",
		`{"plan":"x","actions":[{"action":"wait"},{"action":"wait"},{"action":"wait"},{"action":"wait"},{"action":"wait"}]}`: "too many actions",
		`{"actions":[]}`: "no plan",
	} {
		if _, err := turn.Parse(reply); err == nil {
			t.Errorf("accepted %s", why)
		}
	}
	if actions, err := turn.Parse(`{"plan":"Wait for the fab.","actions":[]}`); err != nil || len(actions) != 0 {
		t.Errorf("waiting: %v %v", actions, err)
	}
}

func TestFactsAndRulesTellWhatMatters(t *testing.T) {
	w, c := company(t)
	turn := Plan(w, c, 3360, []string{"your build was rejected: not_enough_capital"})
	req := turn.Request()
	for _, want := range []string{"counts double in the market share", "fab: costs 5400.00 cr", "One wafer becomes 12 commodity or 7 server or 2 hbm chips",
		"up to 500 points for company value", "power at 0.20 cr per kW", "maintenance of 0.5 %", "0.05 cr per unit a day",
		"15 % of the chips a line uses fail", "outside your business (fab, test_lab) cost 25 % more", "assembly_line: costs 4375.00 cr"} {
		if !strings.Contains(req.Messages[0].Content, want) {
			t.Errorf("system prompt lacks %q", want)
		}
	}
	for _, want := range []string{"Day 1 of 35", "Capital 10000.00 cr", "#", "office level 1", "rejected: not_enough_capital", "HBM: bid",
		"Due at the coming midnight: 277.50 cr (salaries 250.00, power 0.00, maintenance 27.50, storage 0.00)"} {
		if !strings.Contains(req.Messages[1].Content, want) {
			t.Errorf("facts lack %q:\n%s", want, req.Messages[1].Content)
		}
	}
	var schema map[string]any
	if err := json.Unmarshal(req.Schema, &schema); err != nil {
		t.Fatal(err)
	}
}

func TestFallbackPlaysTheArchetypeBot(t *testing.T) {
	w, c := company(t)
	if actions := Plan(w, c, 3360, nil).Fallback(); len(actions) == 0 || actions[0].CompanyID != c.ID {
		t.Errorf("fallback %+v", actions)
	}
}

type fakeLLM struct{ calls int }

func (f *fakeLLM) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	f.calls++
	if !strings.Contains(req.Messages[1].Content, "fab level 1") {
		return llm.Response{Content: `{"plan":"First a fab.","actions":[{"action":"build","kind":"fab"}]}`}, nil
	}
	return llm.Response{Content: `{"plan":"Wait.","actions":[]}`}, nil
}

func TestLLMPlayerIsRanked(t *testing.T) {
	ctx := t.Context()
	conn := dbtest.Open(t)
	now := time.Unix(1_800_000_000, 0)
	round, err := game.CreateRound(ctx, conn, "Rivals", 15, 2, "seed", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := game.AddLLMPlayer(ctx, conn, round, "", engine.NPCArchetype, "hbm", "", now); !game.IsRefusal(err) {
		t.Errorf("an archetype without a fallback bot was accepted: %v", err)
	}
	id, err := game.AddLLMPlayer(ctx, conn, round, "", "fab_startup", "hbm", "", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := game.AddBot(ctx, conn, round, "", "integrated", now); err != nil {
		t.Fatal(err)
	}
	if err := game.StartRound(ctx, conn, round, now); err != nil {
		t.Fatal(err)
	}
	model := &fakeLLM{}
	queue := &jobs.Queue{DB: conn, LLM: model, MaxAttempts: 2, Now: func() time.Time { return now },
		Handlers: map[string]jobs.Handler{game.PlayerTurnJob: Handler()}}
	if _, err := game.AdvanceRoundWith(ctx, conn, round, 192, now, queue.Drain); err != nil {
		t.Fatal(err)
	}
	if model.calls != 2*game.NPCTurnsPerDay {
		t.Errorf("%d LLM calls, want %d", model.calls, 2*game.NPCTurnsPerDay)
	}
	r, _ := game.GetRound(ctx, conn, round)
	w, err := game.LoadState(ctx, conn, round, r.CurrentTick)
	if err != nil {
		t.Fatal(err)
	}
	c := w.Company(id)
	if c.Name != "Qwen 1" || c.Persona != "hbm" {
		t.Errorf("company %s, style %s", c.Name, c.Persona)
	}
	fabs := 0
	for _, b := range c.Buildings {
		if b.Kind == "fab" {
			fabs++
		}
	}
	if fabs != 1 {
		t.Errorf("%d fabs, want the one the LLM built", fabs)
	}
	ranked := false
	for _, s := range score.Compute(w).Standings {
		ranked = ranked || s.CompanyID == id
	}
	if !ranked {
		t.Error("the LLM player is not ranked")
	}
}

func TestLLMPlayerOffersContracts(t *testing.T) {
	w, c := company(t)
	c.Add(engine.Wafer, 400)
	buyer, err := engine.FoundCompany(w, "Steves Silizium", "module_assembler", false)
	if err != nil {
		t.Fatal(err)
	}
	turn := Plan(w, c, 3360, nil)
	var key string
	for _, p := range turn.Proposals {
		if p.Partner.ID == buyer.ID && p.Limits.Side == "sell" && p.Limits.Item == engine.Wafer {
			key = p.Key()
		}
	}
	if key == "" {
		t.Fatalf("no proposal to sell wafers to the buyer: %+v", turn.Proposals)
	}
	if !strings.Contains(turn.Facts(), key) {
		t.Error("the facts do not list the proposal")
	}
	p := turn.Proposals[0]
	for _, q := range turn.Proposals {
		if q.Key() == key {
			p = q
		}
	}
	offer := `{"action":"offer","offer":"` + key + `","message":"Wafers for your labs.","units_per_day":10,"days":4,` +
		`"start_in_days":1,"price":` + strings.TrimRight(strings.TrimRight(cr(p.Limits.Price+100), "0"), ".") +
		`,"prepay_percent":20,"penalty_per_unit":2,"breach_after":2,"exit_fee":20}`
	actions, err := turn.Parse(`{"plan":"Lock in a buyer.","actions":[` + offer + `,` + offer + `]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(actions) != 1 || actions[0].Kind != "offer_contract" {
		t.Fatalf("actions %+v", actions)
	}
	next, events := engine.Step(w, actions)
	for _, e := range events {
		if e.Kind == "action_rejected" {
			t.Fatalf("rejected %v", e.Payload)
		}
	}
	if len(next.Offers) != 1 || next.Offers[0].Terms.Buyer != buyer.ID || next.Offers[0].Terms.Days != 4 {
		t.Fatalf("offers %+v", next.Offers)
	}
	if got := Plan(next, next.Company(c.ID), 3360, nil); strings.Contains(got.Facts(), key+"\"") {
		t.Error("offers the same partner and item again while the offer is open")
	}
}

func TestOptionsLeaveOutPointlessMoves(t *testing.T) {
	w, c := company(t)
	turn := Plan(w, c, 3360, nil)
	schema := string(turn.Schema())
	if strings.Contains(schema, `"warehouse"`) {
		t.Error("offers a warehouse while storage is empty")
	}
	if strings.Contains(schema, `"const":"commodity"`) && strings.Contains(schema, `"buy"`) {
		t.Error("a producer without a test lab may buy chips")
	}
	if !strings.Contains(turn.Facts(), "build a fab first") {
		t.Error("the situation does not point a new company to a fab")
	}
	if strings.Contains(schema, `"test_lab"`) {
		t.Error("offers a test lab without a fab to feed it")
	}
	c.Capital = engine.DailyCosts(w, c).Total * 2
	if strings.Contains(string(Plan(w, c, 3360, nil).Schema()), `"build"`) {
		t.Error("offers building with less than three days of costs in the bank")
	}
}

func TestModuleAssemblerIsOfferedLinesAndChips(t *testing.T) {
	w := engine.NewWorld("seed", 96)
	c, err := engine.FoundCompany(w, "Qwen Modules", "module_assembler", false)
	if err != nil {
		t.Fatal(err)
	}
	c.Strategy = game.LLMStrategy
	bare(c)
	schema := string(Plan(w, c, 3360, nil).Schema())
	if !strings.Contains(Plan(w, c, 3360, nil).Facts(), "build an assembly line first") {
		t.Error("a new module assembler is not pointed to an assembly line")
	}
	if !strings.Contains(schema, `"assembly_line"`) || strings.Contains(schema, `"const":"commodity"`) {
		t.Fatalf("a new module assembler is not offered a line, or may buy chips: %s", schema)
	}
	c.Buildings = append(c.Buildings, engine.Building{ID: 50, Kind: "assembly_line", Level: 1, Setting: "dimm"})
	turn := Plan(w, c, 3360, nil)
	if !strings.Contains(string(turn.Schema()), `"const":"commodity"`) {
		t.Error("a line making DIMMs may not buy commodity chips")
	}
	if !strings.Contains(turn.Facts(), "Assembly line #50 makes consumer DIMMs") {
		t.Errorf("the situation does not describe the line:\n%s", turn.Facts())
	}
	actions, err := turn.Parse(`{"plan":"Switch.","actions":[{"action":"build","kind":"assembly_line","product":"rdimm"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(actions) != 1 || actions[0].Params["product"] != "rdimm" {
		t.Fatalf("actions %+v", actions)
	}
}

func TestDataCenterInstallsModulesAndSellsCompute(t *testing.T) {
	w := engine.NewWorld("seed", 96)
	c, err := engine.FoundCompany(w, "Qwen Halls", "data_center", false)
	if err != nil {
		t.Fatal(err)
	}
	c.Strategy = game.LLMStrategy
	c.Add(engine.Module("hbm_stack"), 5)
	var hall int64
	for _, b := range c.Buildings {
		if b.Kind == "data_hall" {
			hall = b.ID
		}
	}
	turn := Plan(w, c, 3360, nil)
	schema := string(turn.Schema())
	if !strings.Contains(schema, `"install"`) || !strings.Contains(schema, `"const":"rdimm"`) {
		t.Fatalf("a data center may not install or buy RDIMMs: %s", schema)
	}
	if strings.Contains(schema, `"data_hall"`) || strings.Contains(schema, `"fab"`) {
		t.Error("offers a second hall with free slots, or a fab")
	}
	if !strings.Contains(turn.Facts(), fmt.Sprintf("hall #%d holds 15 of 50 modules", hall)) {
		t.Errorf("the situation does not describe the hall:\n%s", turn.Facts())
	}
	actions, err := turn.Parse(fmt.Sprintf(`{"plan":"Install the stacks.","actions":[
		{"action":"install","building_id":%d,"item":"hbm_stack","amount":5}]}`, hall))
	if err != nil {
		t.Fatal(err)
	}
	next, events := engine.Step(w, actions)
	for _, e := range events {
		if e.Kind == "action_rejected" {
			t.Errorf("rejected %v", e.Payload)
		}
	}
	if b := next.Company(c.ID).Building(hall); b.Installed[engine.Module("hbm_stack")] != 20 {
		t.Errorf("installed %v", b.Installed)
	}
}

func TestParseKeepsOrderPricesInTheirRange(t *testing.T) {
	w, c := company(t)
	c.Add(engine.Wafer, 50)
	turn := Plan(w, c, 3360, nil)
	actions, err := turn.Parse(`{"plan":"Dump wafers.","actions":[{"action":"sell","item":"wafer","amount":50,"price":0.01}]}`)
	if err != nil {
		t.Fatal(err)
	}
	low, _ := priceBounds(w, engine.Wafer, "sell")
	if len(actions) != 1 || actions[0].Params["price"] != low {
		t.Fatalf("actions %+v, want price %d", actions, low)
	}
}

func TestARichPlayerMayCampaignAndBuyStakes(t *testing.T) {
	w, c := company(t)
	other, err := engine.FoundCompany(w, "Other", "broker", false)
	if err != nil {
		t.Fatal(err)
	}
	c = w.Company(c.ID)
	if schema := string(Plan(w, c, 3360, nil).Schema()); strings.Contains(schema, `"campaign"`) {
		t.Error("offers a campaign for goods it never sold")
	}
	c.Capital = 1_000_000 * engine.Credit
	c.Stats.SoldValue = map[string]int64{engine.Wafer: 1}
	turn := Plan(w, c, 3360, nil)
	actions, err := turn.Parse(fmt.Sprintf(`{"plan":"Use the cash.","actions":[
		{"action":"campaign","item":"wafer"},
		{"action":"buy_shares","company_id":%d,"count":10}]}`, other.ID))
	if err != nil {
		t.Fatal(err)
	}
	next, events := engine.Step(w, actions)
	for _, e := range events {
		if e.Kind == "action_rejected" {
			t.Errorf("rejected %v", e.Payload)
		}
	}
	if engine.RunningCampaign(next, engine.Wafer, c.ID) == nil || next.Company(other.ID).Shares[c.ID] != 10 {
		t.Errorf("campaigns %v, shares %v", next.Market.Campaigns, next.Company(other.ID).Shares)
	}
	next.Company(other.ID).Shares[c.ID] = engine.NoticeShares - 1
	if schema := string(Plan(next, next.Company(c.ID), 3360, nil).Schema()); strings.Contains(schema, `"buy_shares"`) {
		t.Error("offers a holding that would be announced as a takeover")
	}
}
