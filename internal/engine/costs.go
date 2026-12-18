package engine

// Costs are what a company pays at midnight for one day, in cents.
type Costs struct {
	Salaries    int64 `json:"salaries"`
	Power       int64 `json:"power"`
	Maintenance int64 `json:"maintenance"`
	Storage     int64 `json:"storage"`
	Total       int64 `json:"total"`
}

// PowerDraw is the kW the company's running producers draw now.
func (c *Company) PowerDraw(tick int64) int64 {
	var sum int64
	for i := range c.Buildings {
		b := &c.Buildings[i]
		if isProducer(b.Kind) && b.Operational(tick) && b.IdleReason == "" {
			sum += Buildings[b.Kind].PowerKW * b.Level
		}
	}
	return sum
}

// DailyCosts forecasts what the company pays at the coming midnight: the
// power used so far today plus the current draw until then, and the
// buildings, staff and stock as they are now. NPC corporations pay salaries
// only.
func DailyCosts(w *World, c *Company) Costs {
	return costs(w, c, w.TicksPerDay-w.Tick%w.TicksPerDay)
}

// costs assumes the current power draw for ticksLeft more ticks of the day.
func costs(w *World, c *Company, ticksLeft int64) Costs {
	k := Costs{Salaries: c.Engineers * SalaryPerDay}
	if !c.IsNPC {
		used := c.PowerUsed + c.PowerDraw(w.Tick)*ticksLeft
		k.Power = used * PowerCostPerKWDay / w.TicksPerDay
		var value int64
		for i := range c.Buildings {
			b := &c.Buildings[i]
			if b.Operational(w.Tick) {
				value += LevelCost(b.Kind, b.Level, c.Archetype)
			}
		}
		k.Maintenance = value * MaintenanceBPSPerDay / 10_000
		over := max(0, c.StoredUnits()-c.Capacity("warehouse", w.Tick))
		k.Storage = over * StorageCostPerUnitDay
	}
	k.Total = k.Salaries + k.Power + k.Maintenance + k.Storage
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
			emit(events, w, "running_costs", c.ID, map[string]any{
				"power": k.Power, "maintenance": k.Maintenance, "storage": k.Storage,
				"amount": k.Power + k.Maintenance + k.Storage,
			})
		}
		if c.Capital < 0 {
			emit(events, w, "overdrawn", c.ID, map[string]any{"capital": c.Capital})
		}
	}
}
