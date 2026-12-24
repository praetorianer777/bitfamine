package score

import (
	"testing"

	"github.com/praetorianer777/bitfamine/internal/engine"
)

func world(t *testing.T, archetypes ...string) *engine.World {
	t.Helper()
	w := engine.NewWorld("seed", 96)
	for _, a := range archetypes {
		if _, err := engine.FoundCompany(w, a, a, false); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func byID(r Result, id int64) Standing {
	for _, s := range r.Standings {
		if s.CompanyID == id {
			return s
		}
	}
	panic("no standing")
}

func TestValueCountsCapitalGoodsOrdersAndBuildings(t *testing.T) {
	w := world(t, "fab_startup")
	c := &w.Companies[0]
	c.Buildings = c.Buildings[:3]
	c.Add(engine.Wafer, 10)
	w, _ = engine.Step(w, []engine.Action{
		{CompanyID: 1, Kind: "place_order", Params: engine.Params{
			"item": engine.Wafer, "side": "sell", "price": engine.MaxOrderPrice, "amount": 4}},
		{CompanyID: 1, Kind: "place_order", Params: engine.Params{
			"item": engine.Chip("hbm"), "side": "buy", "price": 100, "amount": 3}},
	})
	s := byID(Compute(w), 1)
	if s.Capital != engine.StartCapitalFor("fab_startup") || s.Goods != 10*engine.WorldBid(w, engine.Wafer) {
		t.Fatalf("capital %d goods %d", s.Capital, s.Goods)
	}
	start := (engine.Buildings["office"].Cost + engine.Buildings["warehouse"].Cost + engine.Buildings["grid"].Cost) / 2
	if s.Buildings != start || s.Value != s.Capital+s.Goods+s.Buildings {
		t.Fatalf("buildings %d value %d", s.Buildings, s.Value)
	}
}

func TestScoreParts(t *testing.T) {
	w := world(t, "fab_startup", "broker", "data_center")
	w.Companies[0].Capital *= 3
	w.Companies[0].Stats.SoldValue = map[string]int64{hbm: 1000, engine.Chip("server"): 1000}
	w.Companies[1].Stats.SoldValue = map[string]int64{engine.Chip("commodity"): 1000, engine.Wafer: 9000}
	w.Companies[2].Reputation = 100
	r := Compute(w)
	first, second := byID(r, 1), byID(r, 2)
	if first.Rank != 1 || first.ValuePoints != ValuePoints || first.MarketShareBPS != 7_500 ||
		first.MarketPoints != MarketPoints*3/4 || first.ReputationPoints != ReputationPoints/2 {
		t.Fatalf("first %+v", first)
	}
	if second.MarketPoints != MarketPoints/4 || second.ValuePoints >= ValuePoints/2 {
		t.Fatalf("second %+v", second)
	}
	if third := byID(r, 3); third.ReputationPoints != ReputationPoints || third.Score != third.ValuePoints+ReputationPoints {
		t.Fatalf("third %+v", third)
	}
	if r.Standings[0].CompanyID != 1 {
		t.Fatalf("order %+v", r.Standings)
	}
}

func TestTiesShareRankButNoTitle(t *testing.T) {
	w := world(t, "fab_startup", "fab_startup", "broker")
	w.Companies[0].Stats.Trades = 5
	w.Companies[1].Stats.Trades = 5
	w.Companies[2].Stats.Trades = 1
	w.Companies[2].Capital -= engine.StartBonus["broker"]
	r := Compute(w)
	if r.Standings[0].Rank != 1 || r.Standings[1].Rank != 1 {
		t.Fatalf("ranks %+v", r.Standings)
	}
	if len(r.Awards) != 0 || len(byID(r, 1).Titles) != 0 {
		t.Fatalf("a shared lead won a title: %+v", r.Awards)
	}
	w.Companies[1].Stats.Trades = 4
	r = Compute(w)
	if len(r.Awards) != 1 || r.Awards[0].CompanyIDs[0] != 1 || r.Awards[0].Figure != 5 ||
		len(byID(r, 1).Titles) != 1 {
		t.Fatalf("awards %+v", r.Awards)
	}
}

func TestNegativeValueScoresNothing(t *testing.T) {
	w := world(t, "fab_startup", "broker")
	w.Companies[1].Capital = -1_000_000 * engine.Credit
	if s := byID(Compute(w), 2); s.ValuePoints != 0 || s.Rank != 2 {
		t.Fatalf("%+v", s)
	}
}

func TestNPCsAreNotRanked(t *testing.T) {
	w := world(t, "fab_startup")
	npc := engine.FoundNPC(w, "Omnivore Compute", 1_000_000*engine.Credit, nil, engine.NPCEconomy{})
	npc.Stats.Trades = 99
	r := Compute(w)
	if len(r.Standings) != 1 || r.Standings[0].CompanyID != 1 || r.Standings[0].ValuePoints != ValuePoints {
		t.Errorf("standings %+v", r.Standings)
	}
	for _, a := range r.Awards {
		if a.CompanyIDs[0] == npc.ID {
			t.Errorf("the NPC won %s", a.Title)
		}
	}
}

func TestOpenContractsCountTowardValue(t *testing.T) {
	w := world(t, "fab_startup", "fab_startup")
	bid := engine.WorldBid(w, engine.Wafer)
	w.Contracts = append(w.Contracts, engine.Contract{ID: 1, Status: engine.ContractActive, Deliveries: 1,
		Terms: engine.Terms{Seller: 1, Buyer: 2, Item: engine.Wafer, UnitsPerDay: 10, Days: 3, Price: bid + 100}})
	r := Compute(w)
	if got := byID(r, 1).Contracts; got != 2*10*100 {
		t.Errorf("seller %d", got)
	}
	if got := byID(r, 2).Contracts; got != -2*10*100 {
		t.Errorf("buyer %d", got)
	}
}

func TestSharesMoveValueToTheHolder(t *testing.T) {
	w := world(t, "fab_startup", "broker")
	before := Compute(w)
	w.Companies[1].Shares = map[int64]int64{w.Companies[0].ID: 60}
	after := Compute(w)
	a, b := byID(after, w.Companies[0].ID), byID(after, w.Companies[1].ID)
	stake := byID(before, w.Companies[1].ID).Value * 60 / engine.TotalShares
	if a.Shares != stake || b.Shares != -stake || a.Value+b.Value != byID(before, w.Companies[0].ID).Value+byID(before, w.Companies[1].ID).Value {
		t.Errorf("holder %+v, held %+v, stake %d", a, b, stake)
	}
}

func TestSellingBackWhatWasBoughtIsNoMarketShare(t *testing.T) {
	w := engine.NewWorld("s", 96)
	for _, name := range []string{"Churn", "Maker"} {
		if _, err := engine.FoundCompany(w, name, "broker", false); err != nil {
			t.Fatal(err)
		}
	}
	w.Companies[0].Stats.SoldValue = map[string]int64{hbm: 9000}
	w.Companies[0].Stats.BoughtValue = map[string]int64{hbm: 9500}
	w.Companies[1].Stats.SoldValue = map[string]int64{engine.Chip("server"): 1000}
	for _, s := range Compute(w).Standings {
		if want := map[string]int64{"Churn": 0, "Maker": MarketPoints}[s.Name]; s.MarketPoints != want {
			t.Errorf("%s: %d market points, want %d", s.Name, s.MarketPoints, want)
		}
	}
}

func TestDeliveredTendersBringPoints(t *testing.T) {
	w := world(t, "fab_startup", "broker")
	w.Companies[0].TenderBPS = 10_000
	w.EndTick = 4 * w.TicksPerDay
	if got := byID(Compute(w), 1).TenderPoints; got != 25 || got != PointsPerTender(w) {
		t.Errorf("the only tender of a short round brings %d points", got)
	}
	w.EndTick = 35 * w.TicksPerDay
	w.Companies[0].TenderBPS = 10_000 * engine.PlannedTenders(w)
	if got := byID(Compute(w), 1); got.TenderPoints != TenderPoints || got.Score < TenderPoints {
		t.Errorf("all tenders bring %d points", got.TenderPoints)
	}
}

func TestFinishedMegaprojectStagesBringPoints(t *testing.T) {
	w := world(t, "fab_startup", "broker")
	w.Companies[0].Megaproject = engine.Megaproject{Stage: 2, ReadyAt: 1}
	r := Compute(w)
	if got := byID(r, 1).ProjectPoints; got != StagePoints(1)+StagePoints(2) || got >= StagePoints(4) {
		t.Errorf("%d points for two stages", got)
	}
	w.Companies[0].Megaproject = engine.Megaproject{Stage: 2, Paid: engine.MegaprojectCost(3) / 2}
	if got := byID(Compute(w), 1).ProjectPoints; got != StagePoints(1)+StagePoints(2)+StagePoints(3)/2 {
		t.Errorf("half a stage more brings %d points", got)
	}
	var sum int64
	for stage := range int64(engine.MegaprojectStages) {
		sum += StagePoints(stage + 1)
	}
	if sum != ProjectPoints {
		t.Errorf("all stages bring %d points, want %d", sum, ProjectPoints)
	}
	if ValuePoints+MarketPoints+ProjectPoints+ReputationPoints+TenderPoints != 1_000 {
		t.Error("the parts do not add up to 1,000 points")
	}
}
