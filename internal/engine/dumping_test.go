package engine

import "testing"

func TestDumpingDrawsAFineOnTheSecondDay(t *testing.T) {
	w := newTestWorld(t)
	item := Chip("commodity")
	dump := func(w *World) *World {
		c := w.Company(1)
		c.Add(item, 1_000)
		line := DumpingLine(w, item)
		// Only when the world has bought its fill does a rival get the goods.
		w.Market.WorldBuckets[bucketKey("buy", item)] = -w.TicksPerDay * w.TicksPerDay * 1_000
		w, _ = Step(w, []Action{
			act(1, "place_order", Params{"item": item, "side": "sell", "price": line / 2, "amount": int64(500)}),
			act(2, "place_order", Params{"item": item, "side": "buy", "price": line / 2, "amount": int64(500)}),
		})
		return w
	}
	w.Company(2).Capital = 100_000 * Credit
	w = dump(w)
	for w.Tick%tpd != 0 {
		w, _ = Step(w, nil)
	}
	if len(w.Evidence) != 1 || w.Evidence[0].Kind != "dumping" || w.Evidence[0].Value <= 0 {
		t.Fatalf("evidence after a dumping day: %+v", w.Evidence)
	}
	w = dump(w)
	var events []Event
	for w.Tick%tpd != 0 {
		var more []Event
		w, more = Step(w, nil)
		events = append(events, more...)
	}
	fines := kindsOf(events, "antitrust_fine")
	if len(fines) != 1 || w.Company(1).Reputation != StartReputation-ReputationAntitrust {
		t.Fatalf("fines %+v, reputation %d", fines, w.Company(1).Reputation)
	}
	if fine := fines[0].Payload["fine"].(int64); fine < MinAntitrustFine {
		t.Errorf("fine %d", fine)
	}
}
