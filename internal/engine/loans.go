package engine

import (
	"maps"
	"slices"
)

// Loans (docs/ECONOMY.md §8): a company borrows up to half its value for a
// few days, pays interest at every midnight and the principal at maturity.
// A company that stays below zero capital for two midnights in a row is
// liquidated by the bank until it is not: first its stock, then its
// buildings level by level, the most valuable first.

const (
	LoanStep              = 1_000 * Credit
	MaxLoanValuePercent   = 50
	LoanInterestBPSPerDay = 30
	// LoanReputationBPS is added per LoanReputationStep reputation points
	// below the start reputation.
	LoanReputationBPS  = 10
	LoanReputationStep = 10
	// RedDaysToLiquidate is how many midnights in a row capital may end
	// below zero before the bank sells.
	RedDaysToLiquidate = 2
)

// LoanDays are the terms a loan can run for.
var LoanDays = []int64{5, 10, 20}

// Loan is money a company owes the bank.
type Loan struct {
	ID        int64 `json:"id"`
	Principal int64 `json:"principal"`
	Days      int64 `json:"days"`
	TakenTick int64 `json:"taken_tick"`
	// DueTick is the midnight at which the rest is taken from capital.
	DueTick int64 `json:"due_tick"`
}

// Debt is what the company owes on its loans.
func (c *Company) Debt() int64 {
	var sum int64
	for _, l := range c.Loans {
		sum += l.Principal
	}
	return sum
}

// InterestBPS is the daily interest the company pays on its loans.
func (c *Company) InterestBPS() int64 {
	return LoanInterestBPSPerDay + LoanReputationBPS*max(0, (StartReputation-c.Reputation)/LoanReputationStep)
}

// GoodsValue is what units of the item count toward a company's value: the
// world's bid for as much as the company could sell in a day if every player
// company sold alike, half of it for two more days' sales and a tenth beyond.
// At half for any amount, filling warehouses was the best use of late money.
func GoodsValue(w *World, item string, units int64) int64 {
	day := Demand(w, item) / playerCompanies(w)
	sellable := min(units, day)
	slow := min(units-sellable, 2*day)
	return (sellable + slow/2 + (units-sellable-slow)/10) * WorldBid(w, item)
}

// Worth splits what the company has: capital with the money held in buy
// orders and tender deposits, goods (stock and sell orders by GoodsValue, installed modules at
// the world's bid) and buildings, paid research and the megaproject at book value.
// Debt is not taken off.
func Worth(w *World, c *Company) (capital, goods, buildings int64) {
	capital = c.Capital + deposits(w, c)
	stock := maps.Clone(c.Inventory)
	if stock == nil {
		stock = map[string]int64{}
	}
	for _, b := range c.Buildings {
		for item, amount := range b.Installed {
			goods += amount * WorldBid(w, item)
		}
		for level := int64(1); level <= b.Level; level++ {
			buildings += LevelCost(b.Kind, level, c.Archetype)
		}
	}
	for _, o := range w.Market.Orders {
		if o.CompanyID != c.ID {
			continue
		}
		if o.Side == "buy" {
			capital += o.Price * o.Amount
		} else {
			stock[o.Item] += o.Amount
		}
	}
	for item, units := range stock {
		goods += GoodsValue(w, item, units)
	}
	return capital, goods, (buildings+c.Stats.Researched)*BookValuePercent/100 + c.Megaproject.Spent()*MegaprojectValuePercent/100
}

// Value is the company's value: its worth less its debt.
func Value(w *World, c *Company) int64 {
	capital, goods, buildings := Worth(w, c)
	return capital + goods + buildings - c.Debt()
}

// MaxLoan is the most the company can borrow now, in whole loan steps.
func MaxLoan(w *World, c *Company) int64 {
	room := max(0, Value(w, c))*MaxLoanValuePercent/100 - c.Debt()
	return max(0, room/LoanStep*LoanStep)
}

func takeLoan(w *World, c *Company, p Params) (map[string]any, error) {
	if c.IsNPC {
		return nil, reject("not_a_player")
	}
	amount, err := intParam(p, "amount", LoanStep, MaxOrderPrice)
	if err != nil {
		return nil, err
	}
	if amount%LoanStep != 0 {
		return nil, reject("invalid_amount")
	}
	days, err := intParam(p, "days", 1, MaxContractDays)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(LoanDays, days) {
		return nil, reject("invalid_days")
	}
	if amount > MaxLoan(w, c) {
		return nil, reject("loan_too_large")
	}
	midnight := (w.Tick/w.TicksPerDay + 1) * w.TicksPerDay
	loan := Loan{ID: w.NewID(), Principal: amount, Days: days, TakenTick: w.Tick,
		DueTick: midnight + (days-1)*w.TicksPerDay}
	c.Loans = append(c.Loans, loan)
	c.Capital += amount
	return map[string]any{"loan_id": loan.ID, "amount": amount, "days": days, "due_tick": loan.DueTick,
		"interest_bps": c.InterestBPS()}, nil
}

func repayLoan(w *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "loan_id", 1, 1<<40)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(c.Loans, func(l Loan) bool { return l.ID == id })
	if i < 0 {
		return nil, reject("invalid_loan_id")
	}
	amount := c.Loans[i].Principal
	if _, given := p["amount"]; given {
		if amount, err = intParam(p, "amount", 1, c.Loans[i].Principal); err != nil {
			return nil, err
		}
	}
	if c.Capital < amount {
		return nil, reject("not_enough_capital")
	}
	c.Capital -= amount
	c.Loans[i].Principal -= amount
	left := c.Loans[i].Principal
	if left == 0 {
		c.Loans = slices.Delete(c.Loans, i, i+1)
	}
	return map[string]any{"loan_id": id, "amount": amount, "left": left}, nil
}

// settleLoans runs after the midnight bills: loans that are due are taken
// from capital, and a company that has now been below zero for
// RedDaysToLiquidate midnights is liquidated.
func settleLoans(w *World, events *[]Event) {
	for i := range w.Companies {
		c := &w.Companies[i]
		if c.IsNPC {
			continue
		}
		var keep []Loan
		for _, l := range c.Loans {
			if w.Tick < l.DueTick {
				keep = append(keep, l)
				continue
			}
			c.Capital -= l.Principal
			emit(events, w, "loan_due", c.ID, map[string]any{"loan_id": l.ID, "amount": l.Principal})
		}
		c.Loans = keep
		if c.Capital >= 0 {
			c.RedDays = 0
			continue
		}
		c.RedDays++
		if c.RedDays >= RedDaysToLiquidate {
			liquidate(w, c, events)
		}
	}
}

// liquidate sells the company's stock at the world's bid, then its buildings
// at book value, one top level at a time, until capital is not negative.
func liquidate(w *World, c *Company, events *[]Event) {
	sold := map[string]any{}
	for _, item := range Items {
		bid := WorldBid(w, item)
		if c.Capital >= 0 || bid <= 0 || c.Amount(item) == 0 {
			continue
		}
		units := min(c.Amount(item), (-c.Capital+bid-1)/bid)
		c.Add(item, -units)
		c.Capital += units * bid
		s := w.Market.Segments[item]
		s.Flow += units
		w.Market.Segments[item] = s
		sold[item] = units
	}
	var levels []map[string]any
	// The most valuable top level goes first. Office, warehouse and grid go
	// last: without them nothing else runs.
	rank := func(b *Building) (bool, int64) {
		support := b.Kind == "office" || b.Kind == "warehouse" || b.Kind == "grid"
		return !support, LevelCost(b.Kind, b.Level, c.Archetype)
	}
	for c.Capital < 0 {
		best := -1
		for j := range c.Buildings {
			b := &c.Buildings[j]
			if !b.Operational() {
				continue
			}
			if best < 0 {
				best = j
				continue
			}
			first, value := rank(b)
			bestFirst, bestValue := rank(&c.Buildings[best])
			if first && !bestFirst || first == bestFirst && value > bestValue {
				best = j
			}
		}
		if best < 0 {
			break
		}
		b := &c.Buildings[best]
		price := LevelCost(b.Kind, b.Level, c.Archetype) * BookValuePercent / 100
		c.Capital += price
		levels = append(levels, map[string]any{"building_id": b.ID, "kind": b.Kind, "level": b.Level, "price": price})
		b.Level--
		for _, item := range HallModules {
			if over := b.InstalledModules() - b.Slots(); over > 0 && b.Installed[item] > 0 {
				back := min(over, b.Installed[item])
				b.Installed[item] -= back
				c.Add(item, back)
			}
		}
		if b.Level == 0 {
			c.Buildings = slices.Delete(c.Buildings, best, best+1)
		}
	}
	c.shiftMorale(MoraleLiquidated)
	emit(events, w, "liquidated", c.ID, map[string]any{"stock": sold, "buildings": levels, "capital": c.Capital})
}
