package engine

// Delivery contracts (docs/ECONOMY.md §7). A contract is a fixed set of terms,
// all numbers or ids, so the engine can check, execute and enforce it by rule;
// companies negotiate by sending offers with changed terms.

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// Terms are what a contract says. Money is in cents.
type Terms struct {
	Seller int64  `json:"seller"`
	Buyer  int64  `json:"buyer"`
	Item   string `json:"item"`
	// UnitsPerDay are delivered at every midnight, for Days midnights, starting
	// StartInDays midnights after signing (0 means the coming one).
	UnitsPerDay int64 `json:"units_per_day"`
	Days        int64 `json:"days"`
	StartInDays int64 `json:"start_in_days"`
	Price       int64 `json:"price"`
	// PrepayBPS is the share of the total value the buyer pays at signing.
	PrepayBPS int64 `json:"prepay_bps"`
	// PenaltyPerUnit is what the seller pays for each unit missing at a delivery.
	PenaltyPerUnit int64 `json:"penalty_per_unit"`
	// BreachAfter deliveries in a row with a shortfall break the contract.
	BreachAfter int64 `json:"breach_after"`
	// ExitFee is what a party pays the other for breaking or cancelling.
	ExitFee int64 `json:"exit_fee"`
}

// Value is what all deliveries together cost.
func (t Terms) Value() int64 { return t.UnitsPerDay * t.Days * t.Price }

// Prepayment is what the buyer pays at signing.
func (t Terms) Prepayment() int64 { return t.Value() * t.PrepayBPS / 10_000 }

// Party reports whether the company is the seller or the buyer.
func (t Terms) Party(companyID int64) bool { return t.Seller == companyID || t.Buyer == companyID }

// Other is the party that is not companyID.
func (t Terms) Other(companyID int64) int64 {
	if t.Seller == companyID {
		return t.Buyer
	}
	return t.Seller
}

// Offer is a proposal from one company to another. A counter-offer closes the
// offer it answers and continues its thread.
type Offer struct {
	ID        int64  `json:"id"`
	Thread    int64  `json:"thread"`
	Round     int64  `json:"round"`
	From      int64  `json:"from"`
	To        int64  `json:"to"`
	Terms     Terms  `json:"terms"`
	Message   string `json:"message,omitempty"`
	MadeTick  int64  `json:"made_tick"`
	ExpiresAt int64  `json:"expires_at"`
	// Quest marks an offer an NPC corporation made from a player's
	// situation (docs/CONCEPT.md §5.6).
	Quest bool `json:"quest,omitempty"`
}

// Contract is an accepted offer being carried out.
type Contract struct {
	ID         int64  `json:"id"`
	Terms      Terms  `json:"terms"`
	SignedTick int64  `json:"signed_tick"`
	FirstTick  int64  `json:"first_tick"`
	Status     string `json:"status"`
	Deliveries int64  `json:"deliveries"`
	// Shortfalls counts the deliveries in a row that fell short.
	Shortfalls int64 `json:"shortfalls"`
	// Prepaid is the part of the prepayment not yet used up by deliveries.
	Prepaid   int64 `json:"prepaid"`
	Delivered int64 `json:"delivered"`
	Penalties int64 `json:"penalties"`
	EndTick   int64 `json:"end_tick,omitempty"`
	Quest     bool  `json:"quest,omitempty"`
	// Dumped marks a price that was dumping when the contract was signed. A
	// price that rises later makes no dumper of the seller.
	Dumped bool `json:"dumped,omitempty"`
	// SellerEarned and BuyerEarned tell whether fulfilling it brought the
	// party reputation.
	SellerEarned bool `json:"seller_earned,omitempty"`
	BuyerEarned  bool `json:"buyer_earned,omitempty"`
	// SellerThreshold and BuyerThreshold are the parties' ReputationThreshold
	// at signing. 0 in contracts signed before it was kept.
	SellerThreshold int64 `json:"seller_threshold,omitempty"`
	BuyerThreshold  int64 `json:"buyer_threshold,omitempty"`
	// Refused tells that the buyer had no room for goods that were due.
	Refused bool `json:"refused,omitempty"`
}

const (
	ContractActive    = "active"
	ContractFulfilled = "fulfilled"
	ContractBroken    = "broken"
	ContractCancelled = "cancelled"
)

func (w *World) Offer(id int64) *Offer {
	for i := range w.Offers {
		if w.Offers[i].ID == id {
			return &w.Offers[i]
		}
	}
	return nil
}

func (w *World) Contract(id int64) *Contract {
	for i := range w.Contracts {
		if w.Contracts[i].ID == id {
			return &w.Contracts[i]
		}
	}
	return nil
}

// ActiveContracts counts the company's contracts that still run.
func (w *World) ActiveContracts(companyID int64) int64 {
	var n int64
	for _, c := range w.Contracts {
		if c.Status == ContractActive && c.Terms.Party(companyID) {
			n++
		}
	}
	return n
}

// ContractSlots is how many contracts the company may have running at once.
func (c *Company) ContractSlots() int64 {
	slots := int64(ContractSlots)
	switch {
	case c.IsNPC:
		return NPCContractSlots
	case c.Archetype == "broker":
		slots = BrokerContractSlots
	}
	if c.Focus == FocusTrade {
		slots += TradeSlots
	}
	return slots
}

// FreeContractSlots says how many more contracts the company may sign.
func (w *World) FreeContractSlots(c *Company) int64 {
	return max(0, c.ContractSlots()-w.ActiveContracts(c.ID))
}

// termsParams reads the terms of an offer by c. side says whether c sells or
// buys; to is the other company.
func termsParams(w *World, c *Company, p Params) (Terms, error) {
	side, err := choiceParam(p, "side", Sides)
	if err != nil {
		return Terms{}, err
	}
	to, err := intParam(p, "to", 1, 1<<40)
	if err != nil {
		return Terms{}, err
	}
	if to == c.ID || w.Company(to) == nil {
		return Terms{}, reject("invalid_to")
	}
	t := Terms{Seller: c.ID, Buyer: to}
	if side == "buy" {
		t.Seller, t.Buyer = to, c.ID
	}
	if t.Item, err = choiceParam(p, "item", ContractItems); err != nil {
		return Terms{}, err
	}
	fields := []struct {
		key       string
		dst       *int64
		low, high func() int64
	}{
		{"units_per_day", &t.UnitsPerDay, one, func() int64 { return MaxContractUnitsPerDay }},
		{"days", &t.Days, one, func() int64 { return MaxContractDays }},
		{"start_in_days", &t.StartInDays, zero, func() int64 { return MaxContractStartInDays }},
		{"price", &t.Price, func() int64 { return MinPrice }, func() int64 { return MaxOrderPrice }},
		{"prepay_bps", &t.PrepayBPS, zero, func() int64 { return MaxPrepayBPS }},
		{"penalty_per_unit", &t.PenaltyPerUnit, zero, func() int64 { return MaxPenaltyPriceMultiple * t.Price }},
		{"breach_after", &t.BreachAfter, one, func() int64 { return MaxContractDays }},
		{"exit_fee", &t.ExitFee, zero, func() int64 { return t.Value() }},
	}
	for _, f := range fields {
		if *f.dst, err = intParam(p, f.key, f.low(), f.high()); err != nil {
			return Terms{}, err
		}
	}
	// More failed deliveries in a row than there are deliveries never happen, so
	// the cap changes nothing; refusing the offer cost players a whole turn.
	t.BreachAfter = min(t.BreachAfter, t.Days)
	return t, nil
}

func one() int64  { return 1 }
func zero() int64 { return 0 }

func messageParam(p Params) (string, error) {
	text, _ := p["message"].(string)
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > MaxStatement {
		return "", reject("invalid_message")
	}
	return text, nil
}

func offerContract(w *World, c *Company, p Params) (map[string]any, error) {
	t, err := termsParams(w, c, p)
	if err != nil {
		return nil, err
	}
	message, err := messageParam(p)
	if err != nil {
		return nil, err
	}
	if w.FreeContractSlots(c) == 0 {
		return nil, reject("no_contract_slot")
	}
	open := 0
	for _, o := range w.Offers {
		if o.From == c.ID {
			open++
		}
	}
	if open >= MaxOpenOffers {
		return nil, reject("too_many_offers")
	}
	offer := Offer{From: c.ID, To: t.Other(c.ID), Terms: t, Message: message, Round: 1,
		MadeTick: w.Tick, ExpiresAt: w.Tick + w.TicksPerDay}
	offer.Quest = c.IsNPC && p["quest"] == true
	receiver := w.Company(offer.To)
	if receiver != nil && receiver.IsNPC && receiver.DistrustOf(c.ID) >= DistrustRefuse {
		return nil, reject("npc_distrusts")
	}
	if _, given := p["reply_to"]; given {
		replyTo, err := intParam(p, "reply_to", 1, 1<<40)
		if err != nil {
			return nil, err
		}
		answered := w.Offer(replyTo)
		if answered == nil || answered.To != c.ID || answered.From != offer.To {
			return nil, reject("invalid_reply_to")
		}
		if answered.Round >= MaxOfferRounds {
			return nil, reject("negotiation_over")
		}
		offer.Thread, offer.Round = answered.Thread, answered.Round+1
		removeOffer(w, replyTo)
	}
	offer.ID = w.NewID()
	if offer.Thread == 0 {
		offer.Thread = offer.ID
	}
	w.Offers = append(w.Offers, offer)
	out := map[string]any{"offer_id": offer.ID, "thread": offer.Thread, "round": offer.Round, "from": c.ID,
		"terms": t, "message": message, notifyKey: offer.To, notifyKindKey: "offer_received"}
	if offer.Quest {
		out["quest"] = true
	}
	if receiver != nil && receiver.IsNPC && Manipulative(message) {
		receiver.distrust(c.ID, DistrustPerAttempt)
		out["manipulation"], out["distrust"] = true, receiver.DistrustOf(c.ID)
		out[publicKey] = Event{Tick: w.eventTick(), Kind: "manipulation_noticed", CompanyID: receiver.ID, Public: true,
			Payload: map[string]any{"name": receiver.Name, "persona": receiver.Persona}}
	}
	return out, nil
}

func removeOffer(w *World, id int64) {
	w.Offers = slices.DeleteFunc(w.Offers, func(o Offer) bool { return o.ID == id })
}

// offerTo returns a copy of the offer to c: removing an offer from the slice
// overwrites what a pointer into it would see.
func offerTo(w *World, c *Company, p Params) (Offer, error) {
	id, err := intParam(p, "offer_id", 1, 1<<40)
	if err != nil {
		return Offer{}, err
	}
	o := w.Offer(id)
	if o == nil || o.To != c.ID {
		return Offer{}, reject("invalid_offer_id")
	}
	return *o, nil
}

func acceptOffer(w *World, c *Company, p Params) (map[string]any, error) {
	o, err := offerTo(w, c, p)
	if err != nil {
		return nil, err
	}
	t := o.Terms
	seller, buyer := w.Company(t.Seller), w.Company(t.Buyer)
	if reason := w.OfferBlocked(&o); reason != "" {
		return nil, reject(reason)
	}
	prepay := t.Prepayment()
	if prepay > 0 && buyer.Capital < prepay {
		return nil, reject("not_enough_capital")
	}
	buyer.Capital -= prepay
	seller.Capital += prepay
	day := w.Tick / w.TicksPerDay
	contract := Contract{ID: w.NewID(), Terms: t, SignedTick: w.Tick, Status: ContractActive,
		FirstTick: (day + 1 + t.StartInDays) * w.TicksPerDay, Prepaid: prepay, Quest: o.Quest,
		SellerThreshold: ReputationThreshold(w, seller), BuyerThreshold: ReputationThreshold(w, buyer),
		Dumped: t.Item != Compute && t.Price < DumpingLine(w, t.Item)}
	w.Contracts = append(w.Contracts, contract)
	removeOffer(w, o.ID)
	return map[string]any{"offer_id": o.ID, "contract_id": contract.ID, "prepayment": prepay,
		notifyKey: o.From, notifyKindKey: "offer_accepted"}, nil
}

func rejectOffer(w *World, c *Company, p Params) (map[string]any, error) {
	o, err := offerTo(w, c, p)
	if err != nil {
		return nil, err
	}
	removeOffer(w, o.ID)
	return map[string]any{"offer_id": o.ID, notifyKey: o.From, notifyKindKey: "offer_rejected"}, nil
}

func withdrawOffer(w *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "offer_id", 1, 1<<40)
	if err != nil {
		return nil, err
	}
	o := w.Offer(id)
	if o == nil || o.From != c.ID {
		return nil, reject("invalid_offer_id")
	}
	to := o.To
	removeOffer(w, id)
	return map[string]any{"offer_id": id, notifyKey: to, notifyKindKey: "offer_withdrawn"}, nil
}

func cancelContract(w *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "contract_id", 1, 1<<40)
	if err != nil {
		return nil, err
	}
	k := w.Contract(id)
	if k == nil || k.Status != ContractActive || !k.Terms.Party(c.ID) {
		return nil, reject("invalid_contract_id")
	}
	other := w.Company(k.Terms.Other(c.ID))
	fee := k.Terms.ExitFee
	c.Capital -= fee
	other.Capital += fee
	refund := refundPrepayment(w, k)
	c.Reputation = clampReputation(c.Reputation - ReputationCancel)
	k.Status, k.EndTick = ContractCancelled, w.Tick
	return map[string]any{"contract_id": id, "exit_fee": fee, "refund": refund,
		notifyKey: other.ID, notifyKindKey: "contract_cancelled"}, nil
}

// refundPrepayment hands the unused prepayment back to the buyer.
func refundPrepayment(w *World, k *Contract) int64 {
	refund := k.Prepaid
	w.Company(k.Terms.Seller).Capital -= refund
	w.Company(k.Terms.Buyer).Capital += refund
	k.Prepaid = 0
	return refund
}

func clampReputation(r int64) int64 { return min(max(r, 0), MaxReputation) }

func expireOffers(w *World, events *[]Event) {
	for _, o := range slices.Clone(w.Offers) {
		if o.ExpiresAt <= w.Tick {
			removeOffer(w, o.ID)
			for _, party := range []int64{o.From, o.To} {
				emit(events, w, "offer_expired", party, map[string]any{"offer_id": o.ID})
			}
		}
	}
}

// ReputationContractValue is the least a contract must be worth, at stakes,
// for its fulfilment to earn reputation, and ReputationPairDays how long a
// pair of companies waits until another one does. Otherwise partners would
// farm reputation with contracts over a single wafer. MaxReputationValue caps
// what stakes make of it: at a value of a million, contracts worth 20,000
// credits earned nothing.
const (
	ReputationContractValue = 2_000 * Credit
	MaxReputationValue      = 10_000 * Credit
	ReputationPairDays      = 3
)

// ReputationThreshold is the least a contract must be worth now for its
// fulfilment to earn the company reputation.
func ReputationThreshold(w *World, c *Company) int64 {
	return min(MaxReputationValue, Stakes(w, c, ReputationContractValue))
}

// earned tells whether the contract's fulfilment brought the company reputation.
func (k *Contract) earned(companyID int64) bool {
	return companyID == k.Terms.Seller && k.SellerEarned || companyID == k.Terms.Buyer && k.BuyerEarned
}

// threshold is what the contract must be worth to earn the party reputation:
// what it was at signing, so that growing does not devalue a running contract.
func (k *Contract) threshold(w *World, party *Company) int64 {
	signed := k.BuyerThreshold
	if party.ID == k.Terms.Seller {
		signed = k.SellerThreshold
	}
	now := ReputationThreshold(w, party)
	if signed == 0 {
		return now
	}
	return min(signed, now)
}

// earnsReputation tells whether fulfilling k raises the party's reputation.
func earnsReputation(w *World, k *Contract, party *Company) bool {
	// What counts is what changed hands: a buyer with a full warehouse takes
	// nothing and pays no penalty, so the terms alone prove no deal.
	if k.Delivered*k.Terms.Price < k.threshold(w, party) {
		return false
	}
	if party.ID == k.Terms.Buyer && k.Refused {
		return false
	}
	for i := range w.Contracts {
		o := &w.Contracts[i]
		if o.ID != k.ID && o.Status == ContractFulfilled && o.earned(party.ID) && o.Terms.Party(k.Terms.Seller) &&
			o.Terms.Party(k.Terms.Buyer) && w.Tick-o.EndTick < ReputationPairDays*w.TicksPerDay {
			return false
		}
	}
	return true
}

// Reserved is how much of the item the company owes at the coming midnight.
// Its producers leave that much in stock.
func (w *World) Reserved(c *Company, item string) int64 {
	midnight := (w.Tick/w.TicksPerDay + 1) * w.TicksPerDay
	var units int64
	for i := range w.Contracts {
		k := &w.Contracts[i]
		if k.Status == ContractActive && k.Terms.Seller == c.ID && k.Terms.Item == item && k.FirstTick <= midnight {
			units += k.Terms.UnitsPerDay
		}
	}
	return units
}

// OfferBlocked says which party has no contract slot left for the offer, as
// the code accepting it would be refused with, or "".
func (w *World) OfferBlocked(o *Offer) string {
	switch {
	case w.FreeContractSlots(w.Company(o.To)) == 0:
		return "no_contract_slot"
	case w.FreeContractSlots(w.Company(o.From)) == 0:
		return "partner_has_no_contract_slot"
	case o.Terms.Buyer == o.From && o.Terms.Prepayment() > 0 && w.Company(o.From).Capital < o.Terms.Prepayment():
		return "partner_cannot_prepay"
	}
	return ""
}

// takeFromOrders moves up to units of the item from the company's sell orders
// back into its stock, the dearest first as they are the least likely to sell.
func takeFromOrders(w *World, c *Company, item string, units int64) {
	for units > 0 {
		var from *Order
		for i := range w.Market.Orders {
			o := &w.Market.Orders[i]
			if o.CompanyID == c.ID && o.Side == "sell" && o.Item == item && o.Amount > 0 && (from == nil || o.Price > from.Price) {
				from = o
			}
		}
		if from == nil {
			break
		}
		n := min(units, from.Amount)
		from.Amount -= n
		c.Add(item, n)
		units -= n
	}
	w.Market.Orders = slices.DeleteFunc(w.Market.Orders, func(o Order) bool { return o.done() })
}

// deliverContracts carries out every due delivery; it runs at midnight before
// salaries, so a delivery's money counts for the payroll.
func deliverContracts(w *World, events *[]Event) {
	for i := range w.Contracts {
		k := &w.Contracts[i]
		if k.Status != ContractActive || w.Tick < k.FirstTick {
			continue
		}
		t := k.Terms
		seller, buyer := w.Company(t.Seller), w.Company(t.Buyer)
		// Only the seller's stock counts against the seller: units that do not
		// fit into the buyer's storage are not delivered, but cost no penalty.
		var available, units int64
		if t.Item == Compute {
			// Compute is used where it is made; the buyer stores nothing.
			available = min(t.UnitsPerDay, seller.Compute)
			units = available
			seller.Compute -= units
		} else {
			if short := t.UnitsPerDay - seller.Amount(t.Item); short > 0 {
				takeFromOrders(w, seller, t.Item, short)
			}
			if short := t.UnitsPerDay - seller.Amount(t.Item); short > 0 {
				coverFromConsortium(w, seller, t.Item, short, t.Price, events)
			}
			available = min(t.UnitsPerDay, seller.Amount(t.Item))
			units = min(available, buyer.FreeStorage())
			if units > 0 {
				seller.Add(t.Item, -units)
				buyer.Add(t.Item, units)
			}
		}
		value := units * t.Price
		credit := min(k.Prepaid, value*t.PrepayBPS/10_000)
		k.Prepaid -= credit
		buyer.Capital -= value - credit
		seller.Capital += value - credit
		var bonus int64
		if buyer.IsNPC && seller.Focus == FocusTrade {
			bonus = value * TradeBonusPercent / 100
			seller.Capital += bonus
		}
		missing := t.UnitsPerDay - available
		penalty := missing * t.PenaltyPerUnit
		seller.Capital -= penalty
		buyer.Capital += penalty
		k.Refused = k.Refused || units < available
		k.Deliveries++
		k.Delivered += units
		k.Penalties += penalty
		if missing > 0 {
			k.Shortfalls++
		} else {
			k.Shortfalls = 0
		}
		countSale(w, seller, k, units)
		count(&seller.Stats.Sold, t.Item, units)
		count(&seller.Stats.SoldValue, t.Item, value)
		count(&buyer.Stats.BoughtValue, t.Item, value)
		payload := map[string]any{"contract_id": k.ID, "item": t.Item, "units": units, "due": t.UnitsPerDay,
			"paid": value - credit, "penalty": penalty, "delivery": k.Deliveries, "of": t.Days, "refused": available - units, "bonus": bonus}
		emit(events, w, "contract_delivery", seller.ID, payload)
		emit(events, w, "contract_delivery", buyer.ID, payload)
		switch {
		case k.Shortfalls >= t.BreachAfter:
			seller.Capital -= t.ExitFee
			buyer.Capital += t.ExitFee
			refund := refundPrepayment(w, k)
			seller.Reputation = clampReputation(seller.Reputation - ReputationBreach)
			seller.Stats.ContractsBroken++
			k.Status, k.EndTick = ContractBroken, w.Tick
			addEvidence(w, "breach", seller.ID, buyer.ID, k.ID)
			payload := map[string]any{"contract_id": k.ID, "exit_fee": t.ExitFee, "refund": refund}
			emit(events, w, "contract_broken", seller.ID, payload)
			emit(events, w, "contract_broken", buyer.ID, payload)
		case k.Deliveries >= t.Days:
			refund := refundPrepayment(w, k)
			k.EndTick = w.Tick
			for _, party := range []*Company{seller, buyer} {
				earned := int64(0)
				if earnsReputation(w, k, party) {
					earned = ReputationFulfilled
					if party == seller {
						k.SellerEarned = true
					} else {
						k.BuyerEarned = true
					}
				}
				party.Reputation = clampReputation(party.Reputation + earned)
				party.Stats.ContractsFulfilled++
				emit(events, w, "contract_fulfilled", party.ID, map[string]any{"contract_id": k.ID, "refund": refund,
					"delivered": k.Delivered, "reputation": earned})
			}
			k.Status = ContractFulfilled
		}
	}
}
