package engine

import "testing"

func TestDumpingDrawsAFineOnTheSecondDay(t *testing.T) {
	line := DumpingLine(newMarketWorld(t), hbm)
	w, k := signed(t, Params{"units_per_day": 200, "price": line / 2, "prepay_bps": 0})
	if !k.Dumped {
		t.Fatalf("a price of %d is no dumping below %d", k.Terms.Price, line)
	}
	w, _ = toMidnight(t, w)
	if len(w.Evidence) != 1 || w.Evidence[0].Kind != "dumping" || w.Evidence[0].Value <= 0 {
		t.Fatalf("evidence after a dumping day: %+v", w.Evidence)
	}
	w, events := toMidnight(t, w)
	fines := kindsOf(events, "antitrust_fine")
	if len(fines) != 1 || w.Company(1).Reputation != StartReputation-ReputationAntitrust {
		t.Fatalf("fines %+v, reputation %d", fines, w.Company(1).Reputation)
	}
	if fine := fines[0].Payload["fine"].(int64); fine < MinAntitrustFine {
		t.Errorf("fine %d", fine)
	}
}

func TestARisingPriceMakesNoDumper(t *testing.T) {
	w, k := signed(t, Params{"units_per_day": 200, "price": WorldBid(newMarketWorld(t), hbm), "prepay_bps": 0})
	if k.Dumped {
		t.Fatal("the world's bid counts as dumping")
	}
	w.Market.Prices[hbm] *= 3
	w, _ = toMidnight(t, w)
	if len(w.Evidence) != 0 {
		t.Errorf("evidence %+v", w.Evidence)
	}
}
