package engine

// Costs are what a company pays at midnight for one day, in cents.
type Costs struct {
	Salaries    int64 `json:"salaries"`
	Power       int64 `json:"power"`
	Maintenance int64 `json:"maintenance"`
	Storage     int64 `json:"storage"`
	Interest    int64 `json:"interest"`
	Total       int64 `json:"total"`
}

// PowerDraw is the kW the company's running producers draw now.
func (c *Company) PowerDraw() int64 {
	var sum int64
	for i := range c.Buildings {
		b := &c.Buildings[i]
		if IsProducer(b.Kind) && b.Operational() && b.IdleReason == "" {
			sum += b.PowerNeed()
		}
	}
	return sum
}

// DailyCosts forecasts what the company pays at the coming midnight: the
// power used so far today plus the current draw until then, and the
// buildings, staff and stock as they are now. NPC corporations pay salaries
// only. Costs run at the round's speed like production; without that a fast
// round would be almost free to run.
func DailyCosts(w *World, c *Company) Costs {
	return costs(w, c, w.TicksPerDay-w.Tick%w.TicksPerDay)
}

// accruedCosts is the part of the coming midnight's costs that the day so far
// has run up. What waits for money leaves it alone. With the whole day's costs
// kept back from the first hour on, two players of round 13 could not buy
// wafers for most of the first day; with nothing kept back, the build queue
// spent the payroll.
func accruedCosts(w *World, c *Company) int64 {
	return DailyCosts(w, c).Total * (w.Tick%w.TicksPerDay + 1) / w.TicksPerDay
}

// costs assumes the current power draw for ticksLeft more ticks of the day.
func costs(w *World, c *Company, ticksLeft int64) Costs {
	k := Costs{Salaries: c.Engineers * SalaryPerDay}
	if !c.IsNPC {
		used := c.PowerUsed + c.PowerDraw()*ticksLeft
		k.Power = used * PowerCostPerKWDay * (100 + EventPercent(w, EventPower, "")) / 100 / w.TicksPerDay
		var value int64
		for i := range c.Buildings {
			b := &c.Buildings[i]
			if b.Operational() {
				value += LevelCost(b.Kind, b.Level, c.Archetype)
			}
		}
		k.Maintenance = value*MaintenanceBPSPerDay/10_000 + c.Security*SecurityUpkeepPerDay
		over := max(0, c.StoredUnits()-c.Capacity("warehouse"))
		k.Storage = over * StorageCostPerUnitDay
		k.Interest = c.Debt() * c.InterestBPS() / 10_000
		saved := 100 - EfficiencyPercentPerLevel*c.Research["efficiency"]
		k.Salaries = k.Salaries * saved / 100
		k.Power = k.Power * saved / 100
		k.Maintenance = k.Maintenance * saved / 100
		speed := w.SpeedFactor()
		k.Salaries *= speed
		k.Power *= speed
		k.Maintenance *= speed
		k.Storage *= speed
		k.Interest *= speed
	}
	k.Total = k.Salaries + k.Power + k.Maintenance + k.Storage + k.Interest
	return k
}

func payDay(w *World, events *[]Event) {
	for i := range w.Companies {
		c := &w.Companies[i]
		k := costs(w, c, 0)
		c.Capital -= k.Total
		c.PowerUsed = 0
		c.Stats.Salaries += k.Salaries
		emit(events, w, "payroll", c.ID, map[string]any{"amount": k.Salaries})
		if !c.IsNPC {
			c.Stats.Power += k.Power
			c.Stats.Maintenance += k.Maintenance
			c.Stats.Storage += k.Storage
			c.Stats.Interest += k.Interest
			emit(events, w, "running_costs", c.ID, map[string]any{
				"power": k.Power, "maintenance": k.Maintenance, "storage": k.Storage, "interest": k.Interest,
				"amount": k.Power + k.Maintenance + k.Storage + k.Interest,
			})
		}
		if c.Capital < 0 {
			c.shiftMorale(MoraleOverdrawn)
			emit(events, w, "overdrawn", c.ID, map[string]any{"capital": c.Capital})
		}
	}
}
