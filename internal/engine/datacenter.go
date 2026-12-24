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
	free := Buildings[b.Kind].Capacity*c.PlannedLevel(b) - b.InstalledModules()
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

// settleCompute sells the compute that no contract took to the AI segment and
// wears out installed modules. It runs after the contract deliveries.
func settleCompute(w *World, events *[]Event) {
	demand := Demand(w, Compute)
	var offered, seen int64
	// What the customers of a company's campaign and the partners of its
	// megaproject take comes on top.
	own, partners := make([]int64, len(w.Companies)), make([]int64, len(w.Companies))
	for i := range w.Companies {
		c := &w.Companies[i]
		if RunningCampaign(w, Compute, c.ID) != nil {
			own[i] = CampaignPerDay(w, Compute)
		}
		partners[i] = PartnersPerDay(w, Compute, c.Megaproject.Stage)
		own[i] = min(max(0, c.Compute), own[i]+partners[i])
		offered += max(0, c.Compute) - own[i]
	}
	taken := min(offered, demand)
	for i := range w.Companies {
		c := &w.Companies[i]
		if c.Compute > 0 {
			// The difference of the running totals, so that rounding loses no
			// unit of the demand.
			units, rest := own[i], c.Compute-own[i]
			if rest > 0 {
				units += taken*(seen+rest)/offered - taken*seen/offered
				seen += rest
			}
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
				"units": units, "lost": c.Compute - units, "price": WorldBid(w, Compute)})
			c.Compute = 0
		}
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
