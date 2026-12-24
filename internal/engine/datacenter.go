package engine

// Data centers (docs/ECONOMY.md §5.2): halls hold installed modules, which
// yield compute every tick while the hall has power and engineers. Compute is
// not stored: at every midnight it goes to the contracts that buy it, the rest
// to the AI segment at the world's bid up to its demand, shared among the
// companies in proportion to what they offer, and what the segment does not
// take is lost. Then a share of the installed modules wears out.

// install moves modules from stock into a hall.
func install(w *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "building_id", 1, 1<<31)
	if err != nil {
		return nil, err
	}
	b := c.Building(id)
	if b == nil || b.Kind != "data_hall" {
		return nil, reject("invalid_building_id")
	}
	item, err := choiceParam(p, "item", HallModules)
	if err != nil {
		return nil, err
	}
	amount, err := intParam(p, "amount", 1, MaxOrderAmount)
	if err != nil {
		return nil, err
	}
	// A full hall may have as many modules again waiting: they replace worn ones,
	// which players otherwise had to reorder every day.
	free := Buildings[b.Kind].Capacity * c.PlannedLevel(b)
	for _, n := range b.ToInstall {
		free -= n
	}
	if free <= 0 {
		return nil, reject("no_slots")
	}
	if b.ToInstall == nil {
		b.ToInstall = map[string]int64{}
	}
	b.ToInstall[item] += min(amount, free)
	payload := map[string]any{"building_id": b.ID, "item": item, "amount": c.fillHall(b, item, c.Amount(item))}
	if waiting := b.ToInstall[item]; waiting > 0 {
		payload["waiting"] = waiting
	}
	return payload, nil
}

// fillHall installs waiting modules of the item as far as the available stock
// and the free slots allow, and returns how many.
func (c *Company) fillHall(b *Building, item string, available int64) int64 {
	n := max(0, min(b.ToInstall[item], available, b.Slots()-b.InstalledModules()))
	if n > 0 {
		c.Add(item, -n)
		if b.Installed == nil {
			b.Installed = map[string]int64{}
		}
		b.Installed[item] += n
		b.ToInstall[item] -= n
	}
	if b.ToInstall[item] == 0 {
		delete(b.ToInstall, item)
	}
	return n
}

// installWaiting fills the halls with modules that have arrived since. What
// contracts need stays in stock.
func installWaiting(w *World, c *Company, events *[]Event) {
	for i := range c.Buildings {
		b := &c.Buildings[i]
		for _, item := range HallModules {
			if b.ToInstall[item] == 0 {
				continue
			}
			if n := c.fillHall(b, item, c.Amount(item)-w.Reserved(c, item)); n > 0 {
				emit(events, w, "modules_installed", c.ID, map[string]any{"building_id": b.ID, "item": item, "amount": n})
			}
		}
	}
}

func cancelInstall(_ *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "building_id", 1, 1<<31)
	if err != nil {
		return nil, err
	}
	b := c.Building(id)
	if b == nil || len(b.ToInstall) == 0 {
		return nil, reject("no_install_waiting")
	}
	b.ToInstall = nil
	return map[string]any{"building_id": id}, nil
}

// runHall adds the compute the hall yields in this tick to the company's.
func runHall(w *World, c *Company, b *Building) string {
	perDay := c.ComputePerDay(b)
	if perDay == 0 {
		return "no_modules"
	}
	seconds := max(0, min(w.TickSeconds(), w.Time-b.ReadyAt))
	b.Progress += b.Running(perDay) * w.SpeedFactor() * seconds
	made := b.Progress / DaySeconds
	b.Progress %= DaySeconds
	c.Compute += made
	count(&c.Stats.Produced, Compute, made)
	return ""
}

// ComputeSupply is what the halls of all companies make a day at full output.
func ComputeSupply(w *World) int64 {
	var sum int64
	for i := range w.Companies {
		for j := range w.Companies[i].Buildings {
			if b := &w.Companies[i].Buildings[j]; b.Kind == "data_hall" && b.Operational() {
				sum += w.Companies[i].ComputePerDay(b) * w.SpeedFactor()
			}
		}
	}
	return sum
}

// ComputeSalesPerDay is how often a day the world buys compute. When it paid
// only at midnight, a data center had no money for the first days of a round
// while fabs were paid around the clock.
const ComputeSalesPerDay = 4

// computeSaleDue tells whether the world buys compute in this tick. The last
// sale of a day falls on midnight.
func computeSaleDue(w *World) bool {
	return w.Tick*ComputeSalesPerDay/w.TicksPerDay != (w.Tick-1)*ComputeSalesPerDay/w.TicksPerDay
}

// shareCompute splits a demand for compute among the companies' offers, in
// proportion to them. Half of it goes to data centers first: compute is all
// they live on, and in rounds 11 and 12 the other companies' halls crowded
// them out.
func shareCompute(w *World, offers []int64, demand int64) []int64 {
	taken := make([]int64, len(offers))
	share := func(part int64, all bool) int64 {
		var offered, seen int64
		left := make([]int64, len(offers))
		for i, n := range offers {
			if all || w.Companies[i].Archetype == "data_center" {
				left[i] = n - taken[i]
				offered += left[i]
			}
		}
		if offered == 0 {
			return 0
		}
		buys := min(offered, part)
		for i, n := range left {
			// The difference of the running totals, so that rounding loses no
			// unit of the demand.
			taken[i] += buys*(seen+n)/offered - buys*seen/offered
			seen += n
		}
		return buys
	}
	demand -= share(demand/2, false)
	share(demand, true)
	return taken
}

// settleCompute sells the compute that no contract needs to the AI segment. At
// midnight it runs after the contract deliveries.
func settleCompute(w *World, events *[]Event) {
	n := len(w.Companies)
	// What the customers of a company's campaign and the partners of its
	// megaproject take comes on top.
	own, partners, offers := make([]int64, n), make([]int64, n), make([]int64, n)
	for i := range w.Companies {
		c := &w.Companies[i]
		sellable := c.Compute
		if w.Tick%w.TicksPerDay != 0 && (w.EndTick == 0 || w.Tick < w.EndTick) {
			sellable -= w.Reserved(c, Compute)
		}
		sellable = max(0, sellable)
		if RunningCampaign(w, Compute, c.ID) != nil {
			own[i] = CampaignPerDay(w, Compute) / ComputeSalesPerDay
		}
		partners[i] = PartnersPerDay(w, c, Compute, c.Megaproject.Stage) / ComputeSalesPerDay
		own[i] = min(sellable, own[i]+partners[i])
		offers[i] = sellable - own[i]
	}
	taken := shareCompute(w, offers, Demand(w, Compute)/ComputeSalesPerDay)
	for i := range w.Companies {
		c := &w.Companies[i]
		offered := own[i] + offers[i]
		if offered == 0 {
			continue
		}
		units := own[i] + taken[i]
		if units > 0 {
			value := units * WorldBid(w, Compute)
			paid := value + c.brandBonus(value)
			c.Capital += paid
			c.Stats.Revenue += paid
			count(&c.Stats.Sold, Compute, units)
			count(&c.Stats.SoldValue, Compute, value)
			soldToWorld(w, Compute, max(0, units-partners[i]))
		}
		emit(events, w, "compute_sold", c.ID, map[string]any{
			"units": units, "lost": offered - units, "price": WorldBid(w, Compute)})
		c.Compute -= offered
	}
}

// wearModules takes the modules that failed today out of the halls.
func wearModules(w *World, events *[]Event) {
	for i := range w.Companies {
		c := &w.Companies[i]
		for j := range c.Buildings {
			b := &c.Buildings[j]
			worn := map[string]any{}
			for _, item := range HallModules {
				if b.Installed[item] == 0 {
					continue
				}
				if b.Wear == nil {
					b.Wear = map[string]int64{}
				}
				milli := b.Installed[item]*WearBPSPerDay*w.SpeedFactor()/10 + b.Wear[item]
				lost := min(b.Installed[item], milli/1000)
				b.Wear[item] = milli - lost*1000
				b.Installed[item] -= lost
				if lost > 0 {
					worn[item] = lost
					count(&c.Stats.Worn, item, lost)
				}
			}
			if len(worn) > 0 {
				emit(events, w, "modules_worn", c.ID, map[string]any{"building_id": b.ID, "worn": worn})
			}
		}
	}
}
