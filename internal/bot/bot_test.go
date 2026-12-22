package bot

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/praetorianer777/bitfamine/internal/engine"
)

func world(t *testing.T, strategies ...string) *engine.World {
	t.Helper()
	w := engine.NewWorld("seed", 96)
	for _, name := range strategies {
		s, ok := Lookup(name)
		if !ok {
			t.Fatalf("unknown strategy %q", name)
		}
		c, err := engine.FoundCompany(w, name, s.Archetype, false)
		if err != nil {
			t.Fatal(err)
		}
		c.Strategy = name
	}
	return w
}

func TestRoundWithEveryStrategy(t *testing.T) {
	w := world(t, Names()...)
	rejected := map[string]int{}
	w = Simulate(w, 30*w.TicksPerDay, func(_ *engine.World, events []engine.Event) {
		for _, e := range events {
			if e.Kind == "action_rejected" {
				rejected[e.Payload["action"].(string)+": "+e.Payload["reason"].(string)]++
			}
		}
	})
	if len(rejected) > 0 {
		t.Errorf("the engine rejected bot actions: %v", rejected)
	}
	for i := range w.Companies {
		c := &w.Companies[i]
		t.Logf("%-10s capital %7d value %7d buildings %2d engineers %2d",
			c.Strategy, c.Capital/engine.Credit, Value(w, c)/engine.Credit, len(c.Buildings), c.Engineers)
		if c.Capital < 0 {
			t.Errorf("%s is overdrawn", c.Strategy)
		}
		if c.Strategy == "trader" {
			if Value(w, c) <= engine.StartCapitalFor("fab_startup") {
				t.Errorf("the trader lost money: %d", Value(w, c))
			}
		} else if len(c.Buildings) <= len(engine.StartKits["fab_startup"])+2 {
			t.Errorf("%s did not grow: %d buildings", c.Strategy, len(c.Buildings))
		}
	}
}

func TestSimulationIsDeterministic(t *testing.T) {
	run := func() string {
		w := Simulate(world(t, Names()...), 5*96, nil)
		data, err := json.Marshal(w)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if run() != run() {
		t.Error("two runs from the same start differ")
	}
}

func TestPeopleAreLeftAlone(t *testing.T) {
	w := world(t, "foundry")
	if _, err := engine.FoundCompany(w, "Human Inc", "fab_startup", false); err != nil {
		t.Fatal(err)
	}
	for _, a := range Decide(w) {
		if a.CompanyID != 1 {
			t.Errorf("bot acted for company %d", a.CompanyID)
		}
	}
	if len(Decide(w)) == 0 {
		t.Error("the foundry bot did nothing on its first turn")
	}
}

func TestABotBuysItselfFreeOfAnAnnouncedHolder(t *testing.T) {
	w := engine.NewWorld("defense", 96)
	for _, name := range []string{"trader", "foundry"} {
		s, _ := Lookup(name)
		c, err := engine.FoundCompany(w, name, s.Archetype, false)
		if err != nil {
			t.Fatal(err)
		}
		c.Strategy = name
	}
	holder, c := w.Companies[0].ID, &w.Companies[1]
	c.Capital = 200_000 * engine.Credit
	c.Shares = map[int64]int64{holder: engine.NoticeShares - 1}
	if got := Defend(w, c); len(got) != 0 {
		t.Errorf("defended against a small holding: %+v", got)
	}
	c.Shares[holder] = engine.NoticeShares + 5
	w, _ = engine.Step(w, Decide(w))
	if held := w.Companies[1].Shares[holder]; held != engine.NoticeShares-1 {
		t.Errorf("the holder still has %d shares", held)
	}
}

func TestBotsResearchOnceTheyAreRich(t *testing.T) {
	w := engine.NewWorld("research", 96)
	c, err := engine.FoundCompany(w, "Fab", "fab_startup", false)
	if err != nil {
		t.Fatal(err)
	}
	researches := func() bool {
		return slices.ContainsFunc(Play(w, c, "foundry"), func(a engine.Action) bool { return a.Kind == "research" })
	}
	if researches() {
		t.Error("a new company researches before it builds")
	}
	c.Capital = 100_000 * engine.Credit
	if !researches() {
		t.Error("a rich company does not research")
	}
}
