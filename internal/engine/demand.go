package engine

// World demand: every item has a segment of outside customers and outside
// suppliers. The world market buys up to the segment's demand and sells up to its
// outside supply, and its price follows a fair price from demand against total
// supply (outside plus what players sold to the world, net). Selling more than the
// world wants pushes the price down; when players sell less, it recovers.
//
// The market runs at the round's speed like production does: a day at speed 5
// brings five days of growth, cycle and reaction. Otherwise a fast round would
// be over before demand grows or a glut lowers the price.
//
// Everything is integer math: rates are in milli-units per day, so that small
// flows per tick do not round away.

import "hash/fnv"

// Segment is the world's side of one item.
type Segment struct {
	// Demand is the base demand per day in milli-units, grown by the trend; the
	// cycle and the number of companies apply on top.
	Demand int64 `json:"demand"`
	// Outside is what outside suppliers deliver per day, in milli-units.
	Outside int64 `json:"outside"`
	// Players is what companies sold to the world minus what they bought from it,
	// per day in milli-units, averaged over SupplyWindowDays.
	Players int64 `json:"players"`
	// Recent is Players averaged over only the last OutlookHours: it tells
	// where Players is heading.
	Recent int64 `json:"recent"`
	// Flow is the net units companies sold to the world in the current tick.
	Flow int64 `json:"flow,omitempty"`
}

func ensureSegments(w *World) {
	if w.Market.Segments == nil {
		w.Market.Segments = map[string]Segment{}
	}
	for _, item := range SegmentItems {
		if _, ok := w.Market.Prices[item]; !ok {
			w.Market.Prices[item] = BasePrices[item]
		}
		if _, ok := w.Market.Segments[item]; !ok {
			demand := WorldDailyVolume[item] * 1000
			w.Market.Segments[item] = Segment{Demand: demand, Outside: demand * OutsideSupplyStartPercent / 100}
		}
	}
}

// playerCompanies counts the companies that are not NPCs, at least one.
func playerCompanies(w *World) int64 {
	var n int64
	for _, c := range w.Companies {
		if !c.IsNPC {
			n++
		}
	}
	return max(1, n)
}

func seedHash(w *World, item string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(w.RoundSeed + "/" + item))
	return h.Sum64()
}

// CyclePermille is where the item's demand cycle stands, from -1000 (trough) to
// 1000 (peak). Period and phase come from the round seed.
func CyclePermille(w *World, item string) int64 {
	h := seedHash(w, item)
	days := CycleMinDays + int64(h%uint64(CycleMaxDays-CycleMinDays+1))
	period := days * w.TicksPerDay
	x := (w.Tick*w.SpeedFactor() + int64((h>>16)%uint64(period))) % period
	half := period / 2
	if x < half {
		return -1000 + 2000*x/half
	}
	return 1000 - 2000*(x-half)/(period-half)
}

// Demand is the world's demand for the item right now, in units per day. What
// campaigns add comes on top and belongs to the companies that pay for them.
func Demand(w *World, item string) int64 {
	return demandMilli(w, item) / 1000
}

func demandMilli(w *World, item string) int64 {
	s := w.Market.Segments[item]
	scaled := s.Demand * w.SpeedFactor() * playerCompanies(w) / ReferenceCompanies
	scaled = scaled * (1000 + CycleAmplitudePercent*CyclePermille(w, item)/100) / 1000
	scaled = scaled * (100 + EventPercent(w, EventDemand, item)) / 100
	return scaled * (10_000 + SentimentBPS(w, item)) / 10_000
}

// OutsideSupply is what outside suppliers deliver per day right now, in units.
func OutsideSupply(w *World, item string) int64 {
	return outsideMilli(w, item) / 1000
}

func outsideMilli(w *World, item string) int64 {
	outside := w.Market.Segments[item].Outside * w.SpeedFactor() * playerCompanies(w) / ReferenceCompanies
	return outside * (100 + EventPercent(w, EventSupply, item)) / 100
}

// FairPrice is the price the world's quote moves toward: the base price scaled by
// demand against supply to the power of 1/elasticity, within FairPriceMinPercent
// and FairPriceMaxPercent of the base price.
func FairPrice(w *World, item string) int64 {
	demand := demandMilli(w, item) * (100 + CampaignPercent*runningCampaigns(w, item)) / 100
	supply := max(outsideMilli(w, item)+w.Market.Segments[item].Players,
		demand*MinSupplyPercent/100, 1)
	base := BasePrices[item]
	exp := PriceExponent[item]
	fair := base * ratioPow(demand, supply, exp[0], exp[1]) / ratioScale
	return min(max(fair, base*FairPriceMinPercent/100, MinPrice), base*FairPriceMaxPercent/100)
}

const ratioScale = 10_000

// ratioPow returns (num/den)^(p/q) in units of ratioScale, for small p and q. The
// ratio is clamped to [1/16, 16] first; FairPrice clamps the result tighter.
func ratioPow(num, den, p, q int64) int64 {
	r := min(max(num*ratioScale/den, ratioScale/16), 16*ratioScale)
	y := int64(ratioScale)
	for range p {
		y = y * r / ratioScale
	}
	if q == 1 {
		return y
	}
	target := y
	for range q - 1 {
		target *= ratioScale
	}
	lo, hi := int64(0), int64(64*ratioScale)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		cube := int64(1)
		for range q {
			cube *= mid
		}
		if cube <= target {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}

// supplyWindow is over how many ticks the player supply of the item is averaged.
// Compute is sold only a few times a day at any speed: in a shorter window a
// sale would be forgotten by the next one and never lower the price.
func supplyWindow(w *World, item string) int64 {
	window := SupplyWindowDays * w.TicksPerDay
	if item == Compute {
		return window
	}
	return window / w.SpeedFactor()
}

// settleSegments averages this tick's flows into the player supply and moves
// each quote toward its fair price.
func settleSegments(w *World) {
	for _, item := range SegmentItems {
		s := w.Market.Segments[item]
		s.Players += (s.Flow*w.TicksPerDay*1000 - s.Players) / supplyWindow(w, item)
		s.Recent += (s.Flow*w.TicksPerDay*1000 - s.Recent) / max(1, OutlookHours(w)*w.TicksPerDay/24)
		s.Flow = 0
		w.Market.Segments[item] = s

		w.Market.Prices[item] = approachPrice(w, w.Market.Prices[item], FairPrice(w, item))
	}
}

// approachPrice is the quote after one more tick on its way to the fair price.
func approachPrice(w *World, price, fair int64) int64 {
	approach := PriceApproachBPSPerHour * 24 * w.SpeedFactor() / w.TicksPerDay
	step := (fair - price) * approach / 10_000
	if step == 0 && fair != price {
		step = 1
		if fair < price {
			step = -1
		}
	}
	return max(MinPrice, price+step)
}

// dailyMarket grows demand by its trend and lets outside suppliers react to the
// price: they cut output while it is below their cost and expand while it is high.
func dailyMarket(w *World) {
	if w.Market.History == nil {
		w.Market.History = map[string][]int64{}
	}
	for _, item := range SegmentItems {
		history := append(w.Market.History[item], w.Market.Prices[item])
		w.Market.History[item] = history[max(0, len(history)-PriceHistoryDays):]
	}
	for _, item := range SegmentItems {
		s := w.Market.Segments[item]
		base, price := BasePrices[item], w.Market.Prices[item]
		for range w.SpeedFactor() {
			s.Demand = min(s.Demand*(10_000+DemandTrendBPSPerDay[item])/10_000, WorldDailyVolume[item]*1000*MaxDemandMultiple)
			switch {
			case price*100 < base*OutsideCutBelowPercent:
				s.Outside = s.Outside * (10_000 - OutsideCutBPSPerDay) / 10_000
			case price*100 > base*OutsideGrowAbovePercent:
				s.Outside += max(s.Outside*OutsideGrowBPSPerDay/10_000, s.Demand/100)
			}
		}
		s.Outside = min(s.Outside, s.Demand*OutsideMaxPercent/100)
		w.Market.Segments[item] = s
	}
}
