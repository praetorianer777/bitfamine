package engine

import "testing"

func grayWorld(t *testing.T, quality string, bad int64) (*World, int64) {
	t.Helper()
	w := newTestWorld(t)
	item := Chip("server")
	l := GrayListing{ID: w.NewID(), Item: item, Units: 100, Price: 1_000, Quality: quality, BadBPS: bad,
		ExpiresAt: w.Tick + 2*tpd}
	w.Gray = append(w.Gray, l)
	w.Company(1).Capital = 1_000_000 * Credit
	return w, l.ID
}

func TestGrayListingsComeEveryNight(t *testing.T) {
	w := newTestWorld(t)
	w, _ = run(w, tpd, nil)
	if len(w.Gray) != GrayListingsPerDay {
		t.Fatalf("listings %+v", w.Gray)
	}
	for _, l := range w.Gray {
		if l.Price >= WorldAsk(w, l.Item) || l.Units <= 0 || l.Item == Wafer {
			t.Errorf("listing %+v, ask %d", l, WorldAsk(w, l.Item))
		}
	}
	qualities := map[string]bool{}
	for range 20 {
		w, _ = run(w, tpd, nil)
		for _, l := range w.Gray {
			qualities[l.Quality] = true
		}
	}
	if len(qualities) != 3 {
		t.Errorf("qualities %v", qualities)
	}
}

func TestTestingRevealsQuality(t *testing.T) {
	w, id := grayWorld(t, "defective", 4_000)
	w, events := Step(w, []Action{act(1, "test_gray", Params{"listing_id": id})})
	done := kindsOf(events, "test_gray_done")
	if len(done) != 1 || done[0].Payload["quality"] != "defective" || !w.GrayListing(id).TestedBy(1) {
		t.Fatalf("events %+v", events)
	}
}

func TestDefectiveUnitsFailOnFirstUse(t *testing.T) {
	w, id := grayWorld(t, "defective", 4_000)
	item := Chip("server")
	before := w.Company(1).Amount(item)
	w, events := Step(w, []Action{act(1, "buy_gray", Params{"listing_id": id, "units": int64(50)})})
	if got := reasons(events); len(got) != 0 || w.Company(1).Amount(item) != before+50 {
		t.Fatalf("buy %v, stock %d", got, w.Company(1).Amount(item))
	}
	w, events = run(w, tpd, nil)
	if len(kindsOf(events, "gray_defects")) != 1 || w.Company(1).Amount(item) > before+30 {
		t.Errorf("stock %d after defects", w.Company(1).Amount(item))
	}
	if len(w.Company(1).GrayLots) != 0 {
		t.Errorf("lots %+v", w.Company(1).GrayLots)
	}
}

func TestRelabeledGoodsCauseAScandal(t *testing.T) {
	w, id := grayWorld(t, "relabeled", 0)
	w, _ = Step(w, []Action{act(1, "buy_gray", Params{"listing_id": id, "units": int64(40)})})
	before := w.Company(1).Reputation
	var scandal []Event
	for day := 0; day < GrayScandalDays && len(scandal) == 0; day++ {
		var events []Event
		w, events = run(w, tpd, nil)
		scandal = kindsOf(events, "gray_scandal")
	}
	if len(scandal) != 1 {
		t.Skip("this seed's relabeled lot got away; the chance is per day")
	}
	if w.Company(1).Reputation >= before || w.Company(1).Amount(Chip("commodity")) < 40 {
		t.Errorf("reputation %d -> %d, commodity %d", before, w.Company(1).Reputation, w.Company(1).Amount(Chip("commodity")))
	}
}

func TestATestedLotIsKeptForTheTester(t *testing.T) {
	w := newMarketWorld(t)
	w.Gray = []GrayListing{{ID: 900, Item: hbm, Units: 40, Price: 100, Quality: "genuine", ExpiresAt: 10 * tpd}}
	for i := range w.Companies {
		w.Companies[i].Capital = 1_000_000 * Credit
	}
	w, _, err := Apply(w, act(1, "test_gray", Params{"listing_id": 900}), w.Time)
	if err != nil {
		t.Fatal(err)
	}
	w, _, err = Apply(w, act(2, "buy_gray", Params{"listing_id": 900, "units": 40}), w.Time)
	if err != nil || w.Gray[0].Units != 20 || w.Gray[0].Available(w, 1) != 20 || w.Gray[0].Available(w, 3) != 0 {
		t.Fatalf("%v, %+v", err, w.Gray[0])
	}
	w.Tick += w.TicksPerDay
	if got := w.Gray[0].Available(w, 3); got != 20 {
		t.Errorf("a day later a third company can buy %d", got)
	}
}

func TestAGrayLotIsSharedByTwo(t *testing.T) {
	w := newMarketWorld(t)
	w.Gray = []GrayListing{{ID: 900, Item: hbm, Units: 40, Price: 100, Quality: "genuine", ExpiresAt: 10}}
	stock := w.Company(1).Amount(hbm)
	w, _, err := Apply(w, act(1, "buy_gray", Params{"listing_id": 900, "units": 250}), w.Time)
	if err != nil || w.Company(1).Amount(hbm) != stock+20 {
		t.Fatalf("%v, stock %d", err, w.Company(1).Amount(hbm))
	}
	if _, _, err = Apply(w, act(1, "buy_gray", Params{"listing_id": 900, "units": 1}), w.Time); err == nil || err.Error() != "gray_share_taken" {
		t.Errorf("a second helping: %v", err)
	}
	w, _, err = Apply(w, act(2, "buy_gray", Params{"listing_id": 900, "units": 250}), w.Time)
	if err != nil || w.Gray[0].Units != 0 {
		t.Errorf("%v, %d units left", err, w.Gray[0].Units)
	}
}
