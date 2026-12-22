package engine

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Lawsuits (docs/CONCEPT.md §5.9): a company sues a rival over evidence in
// the record. The engine computes a base verdict from the evidence; both
// sides may file a statement until the hearing a day later, where the judge,
// the LLM or the rule when it is off, may move the verdict one level at
// most. Damages per level are formulas over the defendant's value and the
// evidence.

const (
	FilingCost = 1_000 * Credit
	// EvidenceDays is how old evidence may be for a suit.
	EvidenceDays = 14
	HearingDays  = 1
	// DismissalCosts is what a plaintiff whose suit is dismissed pays the
	// defendant.
	DismissalCosts   = 500 * Credit
	MinorDamages     = 2_000 * Credit
	MajorDamages     = 6_000 * Credit
	MaxSuitStatement = 400
	// ReputationInjunction is what an injunction costs the defendant.
	ReputationInjunction = 5
)

// Verdicts are the levels a judge may give, mildest first.
var Verdicts = []string{"dismissed", "settled", "minor_damages", "major_damages", "injunction"}

// SuitKinds maps a kind of lawsuit to the evidence it rests on.
var SuitKinds = map[string]string{"patent": "espionage", "breach": "breach", "antitrust": "dumping", "poaching": "poaching",
	"defamation": "defamation"}

// SuitKindList lists the kinds of lawsuit in a fixed order.
var SuitKindList = []string{"patent", "breach", "antitrust", "poaching", "defamation"}

// Lawsuit is a case between two companies.
type Lawsuit struct {
	ID          int64            `json:"id"`
	Kind        string           `json:"kind"`
	Plaintiff   int64            `json:"plaintiff"`
	Defendant   int64            `json:"defendant"`
	Evidence    []int64          `json:"evidence"`
	Base        int64            `json:"base"`
	FiledTick   int64            `json:"filed_tick"`
	HearingTick int64            `json:"hearing_tick"`
	Statements  map[int64]string `json:"statements,omitempty"`
	// Verdict is the level given, -1 while the case is open.
	Verdict int64 `json:"verdict"`
	Damages int64 `json:"damages"`
	// Fee is what filing cost the plaintiff; a settlement refunds it.
	Fee int64 `json:"fee,omitempty"`
}

// Open tells whether the case still waits for its verdict.
func (l Lawsuit) Open() bool { return l.Verdict < 0 }

// UsableEvidence is the evidence a plaintiff may sue the defendant over:
// recent, of the kind the suit rests on, aimed at the plaintiff (or at the
// market, for dumping) and not used in an earlier suit.
func UsableEvidence(w *World, plaintiff, defendant int64, kind string) []Evidence {
	want := SuitKinds[kind]
	used := map[int64]bool{}
	for _, l := range w.Lawsuits {
		for _, id := range l.Evidence {
			used[id] = true
		}
	}
	var out []Evidence
	for _, e := range w.Evidence {
		if e.Kind == want && e.Offender == defendant && (e.Victim == plaintiff || e.Victim == 0) &&
			!used[e.ID] && w.Tick-e.Tick <= EvidenceDays*w.TicksPerDay {
			out = append(out, e)
		}
	}
	return out
}

// BaseVerdict is the level the evidence suggests: none dismisses the case,
// one is worth minor damages, two major damages, three an injunction.
func BaseVerdict(evidence int) int64 {
	return []int64{0, 2, 3, 4}[min(evidence, 3)]
}

// Damages is what the defendant pays the plaintiff at the level, by the
// defendant's value; a dismissal has the plaintiff pay the defendant's costs
// instead, by its own.
func Damages(w *World, l *Lawsuit, level int64, evidence []Evidence) int64 {
	plaintiff, defendant := w.Company(l.Plaintiff), w.Company(l.Defendant)
	var value int64
	for _, e := range evidence {
		value += e.Value
	}
	switch Verdicts[level] {
	case "dismissed":
		return -Stakes(w, plaintiff, DismissalCosts)
	case "settled":
		// Suits filed before the fee was recorded cost the listed amount.
		return cmp.Or(l.Fee, FilingCost)
	case "minor_damages":
		return Stakes(w, defendant, MinorDamages) + value
	}
	return Stakes(w, defendant, MajorDamages) + 2*value
}

func sue(w *World, c *Company, p Params) (map[string]any, error) {
	if c.IsNPC {
		return nil, reject("not_a_player")
	}
	id, err := intParam(p, "defendant_id", 1, 1<<40)
	if err != nil {
		return nil, err
	}
	defendant := w.Company(id)
	if defendant == nil || defendant.ID == c.ID || defendant.IsNPC {
		return nil, reject("invalid_target")
	}
	kind, err := choiceParam(p, "kind", SuitKindList)
	if err != nil {
		return nil, err
	}
	for _, l := range w.Lawsuits {
		if l.Open() && l.Plaintiff == c.ID && l.Defendant == defendant.ID {
			return nil, reject("suit_pending")
		}
	}
	fee := HostileCost(w, c, FilingCost)
	if err := pay(c, fee); err != nil {
		return nil, err
	}
	evidence := UsableEvidence(w, c.ID, defendant.ID, kind)
	ids := make([]int64, 0, len(evidence))
	for _, e := range evidence {
		ids = append(ids, e.ID)
	}
	l := Lawsuit{ID: w.NewID(), Kind: kind, Plaintiff: c.ID, Defendant: defendant.ID, Evidence: ids,
		Base: BaseVerdict(len(ids)), FiledTick: w.Tick, HearingTick: w.Tick + HearingDays*w.TicksPerDay, Verdict: -1, Fee: fee}
	w.Lawsuits = append(w.Lawsuits, l)
	return map[string]any{"lawsuit_id": l.ID, "kind": kind, "defendant_id": defendant.ID, "defendant": defendant.Name,
		"plaintiff": c.Name, "evidence": len(ids), "hearing_tick": l.HearingTick, "cost": fee,
		notifyKey: defendant.ID, notifyKindKey: "sued"}, nil
}

func suitStatement(w *World, c *Company, p Params) (map[string]any, error) {
	id, err := intParam(p, "lawsuit_id", 1, 1<<40)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(w.Lawsuits, func(l Lawsuit) bool { return l.ID == id })
	if i < 0 {
		return nil, reject("invalid_lawsuit_id")
	}
	l := &w.Lawsuits[i]
	if !l.Open() || (c.ID != l.Plaintiff && c.ID != l.Defendant) {
		return nil, reject("invalid_lawsuit_id")
	}
	if _, done := l.Statements[c.ID]; done {
		return nil, reject("already_stated")
	}
	text, _ := p["text"].(string)
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > MaxSuitStatement {
		return nil, reject("invalid_text")
	}
	if l.Statements == nil {
		l.Statements = map[int64]string{}
	}
	l.Statements[c.ID] = text
	return map[string]any{"lawsuit_id": l.ID}, nil
}

// DueHearings are the open cases whose hearing is at the tick.
func DueHearings(w *World) []Lawsuit {
	var out []Lawsuit
	for _, l := range w.Lawsuits {
		if l.Open() && l.HearingTick <= w.Tick {
			out = append(out, l)
		}
	}
	return out
}

// giveVerdict applies the judge's verdict, which the game queued for
// nobody's company: at most one level from the base.
func giveVerdict(w *World, p Params, events *[]Event) error {
	id, err := intParam(p, "lawsuit_id", 1, 1<<40)
	if err != nil {
		return err
	}
	level, err := intParam(p, "level", 0, int64(len(Verdicts)-1))
	if err != nil {
		return err
	}
	i := slices.IndexFunc(w.Lawsuits, func(l Lawsuit) bool { return l.ID == id })
	if i < 0 || !w.Lawsuits[i].Open() {
		return reject("invalid_lawsuit_id")
	}
	l := &w.Lawsuits[i]
	if level < l.Base-1 || level > l.Base+1 {
		return reject("verdict_out_of_bounds")
	}
	var evidence []Evidence
	for _, e := range w.Evidence {
		if slices.Contains(l.Evidence, e.ID) {
			evidence = append(evidence, e)
		}
	}
	plaintiff, defendant := w.Company(l.Plaintiff), w.Company(l.Defendant)
	if plaintiff == nil || defendant == nil {
		return reject("invalid_lawsuit_id")
	}
	damages := Damages(w, l, level, evidence)
	defendant.Capital -= damages
	plaintiff.Capital += damages
	switch Verdicts[level] {
	case "dismissed":
		plaintiff.Reputation = clampReputation(plaintiff.Reputation - 1)
	case "injunction":
		defendant.Reputation = clampReputation(defendant.Reputation - ReputationInjunction)
	}
	l.Verdict, l.Damages = level, damages
	text, _ := p["text"].(string)
	wire, _ := p["wire"].(bool)
	*events = append(*events, Event{Tick: w.eventTick(), Kind: "verdict", Public: true, Payload: map[string]any{
		"lawsuit_id": l.ID, "kind": l.Kind, "plaintiff": plaintiff.Name, "defendant": defendant.Name,
		"plaintiff_id": plaintiff.ID, "defendant_id": defendant.ID, "evidence": len(l.Evidence),
		"base": Verdicts[l.Base], "verdict": Verdicts[level], "damages": damages,
		"text": clip(strings.TrimSpace(text), MaxEventText), "wire": wire || text == ""}})
	return nil
}
