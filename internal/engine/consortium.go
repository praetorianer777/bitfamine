package engine

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// Consortiums (docs/CONCEPT.md §4.5): player companies found alliances
// with a shared treasury. Members' stock covers each other's contract
// shortfalls at the contract price, and the treasury bails out a member
// that ends a day in the red. Anyone may leave with what it paid in, or
// betray the others: take the whole treasury, lose reputation and leave
// evidence of breach behind for every member.

const (
	ConsortiumCost       = 500 * Credit
	MaxConsortiumMembers = 4
	MaxConsortiumName    = 40
	BetrayalReputation   = 8
)

type Consortium struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Members  []int64 `json:"members"`
	Invites  []int64 `json:"invites,omitempty"`
	Treasury int64   `json:"treasury"`
	// Deposits are what each member paid in, less the bailouts it received.
	Deposits map[int64]int64 `json:"deposits,omitempty"`
}

// credit books amount to the member's deposits, whose map is nil after an
// empty one was stored.
func (k *Consortium) credit(id, amount int64) {
	if k.Deposits == nil {
		k.Deposits = map[int64]int64{}
	}
	k.Deposits[id] += amount
}

// ConsortiumOf is the consortium the company is a member of, if any.
func (w *World) ConsortiumOf(companyID int64) *Consortium {
	for i := range w.Consortiums {
		if slices.Contains(w.Consortiums[i].Members, companyID) {
			return &w.Consortiums[i]
		}
	}
	return nil
}

func (w *World) consortium(id int64) *Consortium {
	for i := range w.Consortiums {
		if w.Consortiums[i].ID == id {
			return &w.Consortiums[i]
		}
	}
	return nil
}

func foundConsortium(w *World, c *Company, p Params) (map[string]any, error) {
	if c.IsNPC || c.Betrayer {
		return nil, reject("not_allowed")
	}
	if w.ConsortiumOf(c.ID) != nil {
		return nil, reject("already_member")
	}
	name, _ := p["name"].(string)
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxConsortiumName {
		return nil, reject("invalid_name")
	}
	if err := pay(c, ConsortiumCost); err != nil {
		return nil, err
	}
	k := Consortium{ID: w.NewID(), Name: name, Members: []int64{c.ID}, Deposits: map[int64]int64{}}
	w.Consortiums = append(w.Consortiums, k)
	return map[string]any{"consortium_id": k.ID, "name": name, "cost": ConsortiumCost,
		publicKey: Event{Tick: w.eventTick(), Kind: "consortium_founded", CompanyID: c.ID, Public: true,
			Payload: map[string]any{"consortium": name, "founder": c.Name}}}, nil
}

func inviteConsortium(w *World, c *Company, p Params) (map[string]any, error) {
	k := w.ConsortiumOf(c.ID)
	if k == nil {
		return nil, reject("not_a_member")
	}
	id, err := intParam(p, "company_id", 1, 1<<40)
	if err != nil {
		return nil, err
	}
	other := w.Company(id)
	if other == nil || other.IsNPC || other.Betrayer || w.ConsortiumOf(id) != nil || slices.Contains(k.Invites, id) {
		return nil, reject("invalid_company_id")
	}
	if len(k.Members) >= MaxConsortiumMembers {
		return nil, reject("consortium_full")
	}
	k.Invites = append(k.Invites, id)
	return map[string]any{"consortium_id": k.ID, "consortium": k.Name, "company_id": id, "from": c.Name,
		notifyKey: id, notifyKindKey: "consortium_invited"}, nil
}

func joinConsortium(w *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "consortium_id", 1, 1<<40)
	if err != nil {
		return nil, err
	}
	k := w.consortium(id)
	if k == nil || !slices.Contains(k.Invites, c.ID) {
		return nil, reject("not_invited")
	}
	if w.ConsortiumOf(c.ID) != nil {
		return nil, reject("already_member")
	}
	if len(k.Members) >= MaxConsortiumMembers {
		return nil, reject("consortium_full")
	}
	k.Invites = slices.DeleteFunc(k.Invites, func(i int64) bool { return i == c.ID })
	k.Members = append(k.Members, c.ID)
	return map[string]any{"consortium_id": k.ID, "consortium": k.Name,
		publicKey: Event{Tick: w.eventTick(), Kind: "consortium_joined", CompanyID: c.ID, Public: true,
			Payload: map[string]any{"consortium": k.Name, "name": c.Name}}}, nil
}

func depositConsortium(w *World, c *Company, p Params) (map[string]any, error) {
	k := w.ConsortiumOf(c.ID)
	if k == nil {
		return nil, reject("not_a_member")
	}
	amount, err := intParam(p, "amount", Credit, MaxOrderPrice)
	if err != nil {
		return nil, err
	}
	if err := pay(c, amount); err != nil {
		return nil, err
	}
	k.Treasury += amount
	k.credit(c.ID, amount)
	return map[string]any{"consortium_id": k.ID, "amount": amount, "treasury": k.Treasury}, nil
}

func withdrawConsortium(w *World, c *Company, p Params) (map[string]any, error) {
	k := w.ConsortiumOf(c.ID)
	if k == nil {
		return nil, reject("not_a_member")
	}
	amount, err := intParam(p, "amount", Credit, MaxOrderPrice)
	if err != nil {
		return nil, err
	}
	if amount > k.Deposits[c.ID] || amount > k.Treasury {
		return nil, reject("more_than_deposited")
	}
	k.Treasury -= amount
	k.credit(c.ID, -amount)
	c.Capital += amount
	return map[string]any{"consortium_id": k.ID, "amount": amount, "treasury": k.Treasury}, nil
}

func leaveConsortium(w *World, c *Company, _ Params) (map[string]any, error) {
	k := w.ConsortiumOf(c.ID)
	if k == nil {
		return nil, reject("not_a_member")
	}
	share := min(max(0, k.Deposits[c.ID]), k.Treasury)
	if len(k.Members) == 1 {
		share = k.Treasury
	}
	k.Treasury -= share
	c.Capital += share
	name := k.Name
	removeMember(w, k, c.ID)
	return map[string]any{"consortium": name, "amount": share,
		publicKey: Event{Tick: w.eventTick(), Kind: "consortium_left", CompanyID: c.ID, Public: true,
			Payload: map[string]any{"consortium": name, "name": c.Name}}}, nil
}

func betrayConsortium(w *World, c *Company, _ Params) (map[string]any, error) {
	k := w.ConsortiumOf(c.ID)
	if k == nil {
		return nil, reject("not_a_member")
	}
	if len(k.Members) < 2 {
		return nil, reject("nobody_to_betray")
	}
	loot := k.Treasury
	k.Treasury = 0
	c.Capital += loot
	c.Reputation = clampReputation(c.Reputation - BetrayalReputation)
	c.Betrayer = true
	for _, m := range k.Members {
		if m != c.ID {
			w.Evidence = append(w.Evidence, Evidence{ID: w.NewID(), Kind: "breach", Offender: c.ID, Victim: m,
				Tick: w.Tick, Ref: k.ID, Value: max(0, k.Deposits[m])})
		}
	}
	name := k.Name
	removeMember(w, k, c.ID)
	return map[string]any{"consortium": name, "amount": loot,
		publicKey: Event{Tick: w.eventTick(), Kind: "consortium_betrayed", CompanyID: c.ID, Public: true,
			Payload: map[string]any{"consortium": name, "name": c.Name, "amount": loot,
				"reputation": -BetrayalReputation}}}, nil
}

func removeMember(w *World, k *Consortium, id int64) {
	k.Members = slices.DeleteFunc(k.Members, func(m int64) bool { return m == id })
	delete(k.Deposits, id)
	if len(k.Members) == 0 {
		gone := k.ID
		w.Consortiums = slices.DeleteFunc(w.Consortiums, func(c Consortium) bool { return c.ID == gone })
	}
}

// coverFromConsortium moves up to need units of item from the seller's
// fellow members to the seller, paying them the contract price, and
// returns how many it moved.
func coverFromConsortium(w *World, seller *Company, item string, need, price int64, events *[]Event) int64 {
	k := w.ConsortiumOf(seller.ID)
	if k == nil || need <= 0 || item == Compute {
		return 0
	}
	var moved int64
	for _, id := range k.Members {
		m := w.Company(id)
		if m == nil || m.ID == seller.ID || moved == need {
			continue
		}
		n := min(need-moved, m.Amount(item))
		if n == 0 {
			continue
		}
		m.Add(item, -n)
		seller.Add(item, n)
		m.Capital += n * price
		seller.Capital -= n * price
		moved += n
		emit(events, w, "consortium_cover", m.ID, map[string]any{"for": seller.Name, "item": item, "units": n,
			"paid": n * price})
	}
	return moved
}

// bailOut runs at midnight after the bills: the treasury covers members in
// the red as far as it can.
func bailOut(w *World, events *[]Event) {
	for i := range w.Consortiums {
		k := &w.Consortiums[i]
		for _, id := range k.Members {
			c := w.Company(id)
			if c == nil || c.Capital >= 0 || k.Treasury == 0 {
				continue
			}
			n := min(-c.Capital, k.Treasury)
			k.Treasury -= n
			k.credit(id, -n)
			c.Capital += n
			emit(events, w, "consortium_bailout", c.ID, map[string]any{"consortium": k.Name, "amount": n})
		}
	}
}
