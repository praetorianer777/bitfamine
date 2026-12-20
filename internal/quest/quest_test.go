package quest

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/bitfamine/internal/auth"
	"github.com/praetorianer777/bitfamine/internal/db/dbtest"
	"github.com/praetorianer777/bitfamine/internal/engine"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/llm"
	"github.com/praetorianer777/bitfamine/internal/npc"
)

func TestAQuestFitsThePlayer(t *testing.T) {
	w := engine.NewWorld("seed", 96)
	player, err := engine.FoundCompany(w, "Steves Silizium", "fab_startup", false)
	if err != nil {
		t.Fatal(err)
	}
	id := player.ID
	p, _ := npc.Lookup("omnivore")
	n := engine.FoundNPC(w, p.Name, p.Capital, p.Inventory, p.Economy)
	n.Persona = p.Key
	item := p.Buys[0]
	w.Company(id).Inventory[item] = 400
	o, ok := Find(w, w.Company(id))
	if !ok || o.Kind != "overstock" || o.Item != item || o.NPC.Name != p.Name {
		t.Fatalf("opportunity %+v %v", o, ok)
	}
	easy, hard := o.Terms(w, MinDifficulty), o.Terms(w, MaxDifficulty)
	if easy.UnitsPerDay >= hard.UnitsPerDay || easy.Price >= hard.Price || hard.Price <= engine.WorldAsk(w, item) {
		t.Errorf("easy %+v hard %+v", easy, hard)
	}
	all := []string{player.Name, p.Name, "Carol Chips"}
	reply := func(d int64, msg string) string { return fmt.Sprintf(`{"difficulty":%d,"message":%q}`, d, msg) }
	if _, _, err := Parse(w, o, reply(2, "Our launch demo is tomorrow. Deliver and we are friends."), all); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{reply(4, "Hurry."), reply(1, "We pay 99999 cr, trust us."), reply(1, "Carol Chips failed us.")} {
		if _, _, err := Parse(w, o, bad, all); err == nil {
			t.Errorf("%s passed", bad)
		}
	}
	w.Company(n.ID).Distrust = map[int64]int64{id: 30}
	if _, ok := Find(w, w.Company(id)); ok {
		t.Error("a distrustful NPC offered a quest")
	}
}

type fakeLLM struct{}

func (fakeLLM) Chat(_ context.Context, req llm.Request) (llm.Response, error) {
	return llm.Response{Content: `{"difficulty":3,"message":"Our investors visit tomorrow."}`, Model: "fake"}, nil
}

func TestPlayersGetQuestOffers(t *testing.T) {
	for _, llmOn := range []bool{true, false} {
		t.Run(fmt.Sprintf("llm %v", llmOn), func(t *testing.T) {
			ctx := t.Context()
			conn := dbtest.Open(t)
			now := time.Unix(1_800_000_000, 0)
			token, _ := auth.CreateInvite(ctx, conn, auth.InviteOptions{}, now)
			a, err := auth.RedeemInvite(ctx, conn, token, "steve", "correct horse battery", now)
			if err != nil {
				t.Fatal(err)
			}
			round, _ := game.CreateRound(ctx, conn, "Quests", 15, 3, "seed", now)
			player, err := game.JoinRound(ctx, conn, round, a.ID, "Steves Silizium", "module_assembler", now)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := npc.Add(ctx, conn, round, "bitlocker", now); err != nil {
				t.Fatal(err)
			}
			if err := game.StartRound(ctx, conn, round, now); err != nil {
				t.Fatal(err)
			}
			queue := &jobs.Queue{DB: conn, MaxAttempts: 2, Now: func() time.Time { return now },
				Handlers: map[string]jobs.Handler{game.QuestJob: Handler()}}
			if llmOn {
				queue.LLM = fakeLLM{}
			}
			if _, err := game.AdvanceRoundWith(ctx, conn, round, 2*96+4, now, queue.Drain); err != nil {
				t.Fatal(err)
			}
			events, err := game.EventsFor(ctx, conn, round, player, false, 200)
			if err != nil {
				t.Fatal(err)
			}
			var quests []string
			for _, e := range events {
				if e.Kind == "offer_received" && strings.Contains(string(e.Payload), `"quest":true`) {
					quests = append(quests, string(e.Payload))
				}
			}
			if len(quests) != 1 {
				t.Fatalf("%d quest offers: %v", len(quests), quests)
			}
			if llmOn != strings.Contains(quests[0], "investors") {
				t.Errorf("quest %s", quests[0])
			}
		})
	}
}
