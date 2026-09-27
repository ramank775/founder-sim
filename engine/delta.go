package engine

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// A Proposal is what an untrusted party (the LLM, or a plugin) sends back
// after looking at a player action or an engine hook. It never mutates
// anything. Apply validates every piece against the source's rights, rolls
// where a roll is needed, and applies only what survives.
//
// This is the one write path into a Run. Keep it that way.
type Proposal struct {
	// Narration is prose for the player. Ignored from plugins except as a
	// system note (plugins do not narrate; the LLM does).
	Narration string `json:"narration,omitempty"`

	// Headline is at most 8 words saying what happened: the stamp. Optional;
	// Apply falls back when it and every outcome's are empty (see Headline
	// fallback in Apply).
	Headline string `json:"headline,omitempty"`

	// Kind is "move" (default) or "deep": a deep move costs more per hour and
	// has a higher minutes floor (§3.3). Minutes is the model's own fresh
	// (unstretched) estimate; the engine stretches it by S and clamps it.
	// Strain is -4..8 (clamped): a hard conversation costs more, a warm one
	// gives energy back. WorkOn ("" | "p{n}") ties the move to a phase; kept
	// for the wire shape milestone 4 needs, ignored until Product/Phases
	// exists.
	Kind    string  `json:"kind,omitempty"`
	Minutes float64 `json:"minutes,omitempty"`
	Strain  float64 `json:"strain,omitempty"`
	WorkOn  string  `json:"work_on,omitempty"`

	// Outcomes are mutually exclusive alternatives. The engine picks one by
	// weight using the run's seeded RNG. Empty means "no branching".
	Outcomes []Outcome `json:"outcomes,omitempty"`

	// Deltas apply regardless of which outcome is chosen.
	Deltas []Delta `json:"deltas,omitempty"`

	Todos   []string          `json:"todos,omitempty"`
	Pending []PendingProposal `json:"pending,omitempty"`
	NPCs    []NPCProposal     `json:"npcs,omitempty"`

	// Messages are new arrivals the narrator introduces (docs/GAME_SCREEN.md
	// §4.4, §12): at most 3, each gated by validateMessage. Settle resolves
	// the About message's own Accept/Decline branch ("accept"|"decline",
	// ""=leave it open); simplified from §12's `settle: {id, as}` to just the
	// branch, since a Reply is always about the one message it was opened
	// from (a documented choice — see the milestone 2 report). Remind
	// schedules a reminder only when the founder asked for one.
	Messages []MessageProposal `json:"messages,omitempty"`
	Settle   string            `json:"settle,omitempty"`
	Remind   *RemindProposal   `json:"remind,omitempty"`

	// Action and About are never set from JSON: the game layer fills them in
	// (the player's words verbatim, and the text of the paper taken up)
	// before calling Apply, so the model cannot forge them. M, S, GiveMin and
	// StartMin are the body factors the game layer computed when the move
	// began (§3.4: "rolled against the same state the prose was written
	// for"), likewise never settable by the model. GiveMin <= 0 means
	// uncapped ("as long as it takes").
	Action   string  `json:"-"`
	About    string  `json:"-"`
	M        float64 `json:"-"`
	S        float64 `json:"-"`
	GiveMin  int64   `json:"-"`
	StartMin int64   `json:"-"`
	// AboutIdx is About's index into Run.Inbox, likewise filled in by the
	// game layer (never by the model): what Settle resolves.
	AboutIdx int `json:"-"`
}

type Outcome struct {
	Weight    float64 `json:"weight"`
	Narration string  `json:"narration"`
	Headline  string  `json:"headline,omitempty"`
	Deltas    []Delta `json:"deltas,omitempty"`
	// Slip marks the founder's own mistake: its weight is boosted the more
	// tired they are (§3.3) before the roll.
	Slip bool `json:"slip,omitempty"`
}

type PendingProposal struct {
	InDays      int     `json:"in_days"`
	Description string  `json:"description"`
	Probability float64 `json:"probability"`
}

type NPCProposal struct {
	Name        string `json:"name"`
	Relation    string `json:"relation"`
	Description string `json:"description"`
}

// MessageProposal is a new arrival the narrator introduces (docs/GAME_SCREEN.md
// §4.4, §12): validated against "who can ask" before it is scheduled.
type MessageProposal struct {
	From     string    `json:"from"` // an NPC's name: existing, or introduced this same turn via Proposal.NPCs
	Channel  string    `json:"channel"`
	InMin    int64     `json:"in_min"` // fresh minutes until it arrives; clamped to the sender's own reply_min floor
	Subject  string    `json:"subject,omitempty"`
	Text     string    `json:"text"`
	Question string    `json:"question,omitempty"`
	Accept   []Outcome `json:"accept,omitempty"`
	Decline  []Outcome `json:"decline,omitempty"`
	WorkMin  int64     `json:"work_min,omitempty"`
}

// RemindProposal is a reminder the founder asked for in their own words
// (§12): AtMin is an absolute in-game minute.
type RemindProposal struct {
	AtMin int64  `json:"at_min"`
	Text  string `json:"text"`
}

// Delta is one typed change. Op decides which fields matter.
//
//	money_add        Amount (negative = spend; positive is capped per source)
//	users_add        Amount
//	metric_set       Key, Amount
//	pin              Key  ("money" or a metric name)
//	unpin            Key
//	entity_incorp    Text (entity type)
//	gstin            (no args)
//	build_phase_add  Amount
//	hidden_issue_add Text
//	known_bug_add    Text
//	cap_table_set    Key (holder), Percent
//	npc_disposition  Key (npc id), Percent (delta, -1..1)
//	risk_tick        Key (risk id)
//	risk_discover    Key (risk id)
//	exit             Text (sold|shutdown|walked_away)
//	todo_close       Key (paper id, "t{index}"); LLM only, for a move that
//	                 genuinely dealt with an open paper without taking it up
type Delta struct {
	Op      string  `json:"op"`
	Key     string  `json:"key,omitempty"`
	Amount  int64   `json:"amount,omitempty"`
	Percent float64 `json:"percent,omitempty"`
	Text    string  `json:"text,omitempty"`
}

// Source identifies who proposed something and therefore what it may do.
type Source struct {
	Kind string // "llm" | "plugin" | "engine"
	Name string // plugin name, or empty
}

func (s Source) String() string {
	if s.Name == "" {
		return s.Kind
	}
	return s.Kind + ":" + s.Name
}

// Rejection explains a discarded piece of a proposal. These are logged, and
// surfaced in dev mode, so misbehaving models and plugins are visible.
type Rejection struct {
	What   string `json:"what"`
	Reason string `json:"reason"`
}

// Result is what Apply did.
type Result struct {
	Narration     string      `json:"narration"`
	Headline      string      `json:"headline,omitempty"` // the stamp; see Apply's fallback
	Outcome       string      `json:"outcome,omitempty"`  // the rolled branch's own prose
	Rolled        bool        `json:"rolled,omitempty"`   // len(Outcomes) >= 2
	ChosenOutcome int         `json:"chosen_outcome"`     // -1 if none
	Minutes       int64       `json:"minutes,omitempty"`  // actual minutes the landed move took
	Applied       []Delta     `json:"applied"`
	Rejected      []Rejection `json:"rejected"`
}

// MaxLLMIncomePerTurn caps positive money from a single LLM turn. The model
// cannot hand the player a fortune; real income should come through events
// and metrics the engine tracks. Tune per chapter later.
const MaxLLMIncomePerTurn int64 = 50_000

// Apply validates and applies a proposal. It is deterministic given the run's
// RNG sequence.
func (r *Run) Apply(p Proposal, src Source) Result {
	res := Result{ChosenOutcome: -1}
	if r.Status != "active" {
		res.Rejected = append(res.Rejected, Rejection{"proposal", "run is not active"})
		return res
	}

	// The minute this move lands at, read before it advances the clock.
	atMin := r.CurrentMin

	// A landed move: only the LLM proposes minutes/strain, and only the
	// engine (via the game layer, which sets M/S/GiveMin/StartMin before
	// calling Apply) decides what they cost. A plugin proposing minutes is
	// rejected outright; it may not spend the player's time (§3.3, §10).
	if src.Kind == "llm" {
		atMin = r.applyMove(&res, p)
	} else if p.Minutes != 0 || p.Strain != 0 {
		res.Rejected = append(res.Rejected, Rejection{"minutes", src.String() + " may not spend time"})
	}

	// Narration: LLM only.
	if src.Kind == "llm" {
		res.Narration = strings.TrimSpace(p.Narration)
	} else if p.Narration != "" {
		res.Rejected = append(res.Rejected, Rejection{"narration", src.String() + " may not narrate"})
	}

	// Pick an outcome. A slip's weight is boosted the more tired the founder
	// is before the roll (§3.3): at full weight parity this triples at E 0
	// and leaves 50/50 alone at E 90-plus.
	deltas := append([]Delta(nil), p.Deltas...)
	var chosenNarration string
	if len(p.Outcomes) > 0 {
		slipMult := 1 + DefaultTuning.SlipWeightMult*math.Max(0, DefaultTuning.SlipEAt-r.Body.Energy)/DefaultTuning.SlipEAt
		w := make([]float64, len(p.Outcomes))
		for i, o := range p.Outcomes {
			w[i] = o.Weight
			if o.Slip {
				w[i] *= slipMult
			}
		}
		idx := r.Pick(w)
		res.ChosenOutcome = idx
		chosen := p.Outcomes[idx]
		chosenNarration = strings.TrimSpace(chosen.Narration)
		if src.Kind == "llm" && chosenNarration != "" {
			if res.Narration != "" {
				res.Narration += "\n\n"
			}
			res.Narration += chosenNarration
		}
		deltas = append(deltas, chosen.Deltas...)
	}
	res.Rolled = len(p.Outcomes) >= 2

	// Apply deltas one by one, collecting the whitelisted ones as chips.
	var changes []string
	for _, d := range deltas {
		if err := r.applyDelta(d, src); err != nil {
			res.Rejected = append(res.Rejected, Rejection{d.Op + " " + d.Key, err.Error()})
			continue
		}
		res.Applied = append(res.Applied, d)
		if chip, ok := r.changeChip(d); ok {
			changes = append(changes, chip)
		}
	}

	// Todos: anyone may add player-visible papers. Capped per turn.
	newTodos := 0
	for i, t := range p.Todos {
		if i >= 10 {
			res.Rejected = append(res.Rejected, Rejection{"todo", "too many todos in one proposal"})
			break
		}
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		r.addPaper(t, src.String())
		newTodos++
	}
	if newTodos > 0 {
		changes = append(changes, fmt.Sprintf("%d came up", newTodos))
	}

	// Pending events: anyone may schedule; the engine owns the roll.
	for _, pe := range p.Pending {
		if pe.InDays < 1 || pe.InDays > 365 {
			res.Rejected = append(res.Rejected, Rejection{"pending", "in_days must be 1..365"})
			continue
		}
		if strings.TrimSpace(pe.Description) == "" {
			continue
		}
		r.Pending = append(r.Pending, PendingEvent{
			ID:          fmt.Sprintf("ev-%d-%d", r.CurrentDay, len(r.Pending)),
			DueMin:      (int64(r.CurrentDay)+int64(pe.InDays))*1440 + int64(r.Between(0, 1439)),
			Source:      src.String(),
			Description: strings.TrimSpace(pe.Description),
			Probability: clamp01(pe.Probability),
		})
	}

	// NPCs: LLM and plugins may introduce characters. Never duplicates by name.
	for _, np := range p.NPCs {
		name := strings.TrimSpace(np.Name)
		if name == "" {
			continue
		}
		if r.findNPC(name) != nil {
			continue
		}
		r.NPCs = append(r.NPCs, NPC{
			ID: fmt.Sprintf("npc-%d", len(r.NPCs)+1), Name: name,
			Relation: np.Relation, PlayerDescription: np.Description,
			Disposition: 0, Source: src.String(),
		})
		changes = append(changes, fmt.Sprintf("%s (%s)", name, np.Relation))
	}

	// Settle and Messages are the narrator's only (§4.4, §12); a plugin
	// sending either is silently ignored (never spends a person's word).
	if src.Kind == "llm" {
		if p.Settle != "" {
			if p.AboutIdx >= 0 && p.AboutIdx < len(r.Inbox) && r.Inbox[p.AboutIdx].Ask != nil {
				if _, err := r.SettleAsk(p.AboutIdx, p.Settle); err != nil {
					res.Rejected = append(res.Rejected, Rejection{"settle", err.Error()})
				}
			} else {
				res.Rejected = append(res.Rejected, Rejection{"settle", "no open ask to settle"})
			}
		}
		for i, mp := range p.Messages {
			if i >= 3 {
				res.Rejected = append(res.Rejected, Rejection{"messages", "at most 3 per turn"})
				break
			}
			if err := r.scheduleProposedMessage(mp); err != nil {
				res.Rejected = append(res.Rejected, Rejection{"messages[" + strconv.Itoa(i) + "]", err.Error()})
			}
		}
		if p.Remind != nil && strings.TrimSpace(p.Remind.Text) != "" && p.Remind.AtMin > r.CurrentMin {
			r.schedulePendingMessage(p.Remind.AtMin, Message{Channel: "reminder", Text: strings.TrimSpace(p.Remind.Text)})
		}
	} else if len(p.Messages) > 0 || p.Settle != "" || p.Remind != nil {
		res.Rejected = append(res.Rejected, Rejection{"messages", src.String() + " may not send a message"})
	}

	if src.Kind == "llm" {
		res.Outcome = chosenNarration
		switch {
		case res.ChosenOutcome >= 0 && strings.TrimSpace(p.Outcomes[res.ChosenOutcome].Headline) != "":
			res.Headline = strings.TrimSpace(p.Outcomes[res.ChosenOutcome].Headline)
		case strings.TrimSpace(p.Headline) != "":
			res.Headline = strings.TrimSpace(p.Headline)
		default:
			res.Headline = FirstHeadline(res.Narration)
		}
	}

	if res.Narration != "" {
		r.Log = append(r.Log, LogEntry{
			Day: r.CurrentDay, Kind: "narration", Text: res.Narration, Source: src.String(),
			AtMin: atMin, Action: p.Action, About: p.About, Headline: res.Headline,
			Outcome: res.Outcome, Rolled: res.Rolled, Minutes: res.Minutes, Changes: changes,
		})
	}
	return res
}

// applyMove computes a landed move's actual minutes and energy cost against
// the body factors captured when it began (p.M, p.S: §3.4, "rolled against
// the same state the prose was written for"), sets the resulting Busy, and
// returns the minute the move started at (for the log entry and for dating
// whatever todos/pending events it creates). The energy is deducted in one
// shot rather than spread tick by tick over the busy stretch that follows:
// the total is the same either way, and nothing can interleave with a move
// in progress (§3.4, "no breaking off"), so the difference is unobservable.
func (r *Run) applyMove(res *Result, p Proposal) int64 {
	deep := p.Kind == "deep"
	floor := DefaultTuning.MoveFloorMin
	perHour := DefaultTuning.MovePerHour
	if deep {
		floor = DefaultTuning.DeepFloorMin
		perHour = DefaultTuning.DeepPerHour
	}
	m, s := p.M, p.S
	if m <= 0 {
		m = 1
	}
	if s <= 0 {
		s = 1
	}
	fresh := p.Minutes
	if fresh <= 0 {
		fresh = floor
	}
	actual := fresh * s
	if actual < floor {
		actual = floor
	}
	// GiveMin is untrusted here: it started as whatever the client's own
	// request carried, and 0 or less means "as long as it takes" — never
	// "uncapped". Both are clamped to the same budget the prompt itself was
	// told (§3.4's 8 h), or a hostile or mistaken minutes/give_min could
	// occupy the founder for days (finding).
	give := p.GiveMin
	if give <= 0 || give > DefaultTuning.AsLongAsMinutes {
		give = DefaultTuning.AsLongAsMinutes
	}
	if actual > float64(give) {
		actual = float64(give)
	}
	minutes := int64(math.Round(actual))
	if minutes < 1 {
		minutes = 1
	}

	strain := clampStrain(p.Strain)
	cost := (DefaultTuning.MoveBase+perHour*float64(minutes)/60)*m + strain
	r.spendEnergy(cost)

	start := p.StartMin
	if start <= 0 {
		start = r.CurrentMin
	}
	// The provisional Busy the game layer recorded while the model was still
	// thinking (Act) may already have been pushed back by whatever the
	// player did meanwhile — Accept a call, a coffee, opening an app (§3.4
	// allows all of these mid-move). That time was genuinely spent; landing
	// the real move must not overwrite it away for free (finding).
	var pushed int64
	if r.Busy != nil {
		pushed = r.Busy.UntilMin - r.Busy.StartMin
	}
	until := start + minutes + pushed
	if until < r.CurrentMin {
		until = r.CurrentMin
	}
	r.Busy = &Busy{Kind: "move", Text: p.Action, About: p.About, StartMin: start, UntilMin: until}
	res.Minutes = minutes
	return start
}

// FirstHeadline is the Headline fallback when neither the chosen outcome nor
// the proposal gave one: the first sentence of the prose, cut to 8 words.
// Exported so the API layer can apply the same fallback to log entries
// written before Headline existed.
func FirstHeadline(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	end := len(s)
	for i, ch := range s {
		if ch == '.' || ch == '!' || ch == '?' || ch == '\n' {
			end = i
			break
		}
	}
	const maxWords = 8
	words := strings.Fields(s[:end])
	if len(words) > maxWords {
		words = words[:maxWords]
	}
	return strings.Join(words, " ")
}

// changeChip formats a delta as a player-facing chip when it is on the
// whitelist, or reports it should stay invisible. Never surfaced: hidden
// issues, risk state, disposition, build phase, pending events, pin/unpin,
// exit, and money or a metric that is not pinned at the moment it changes.
func (r *Run) changeChip(d Delta) (string, bool) {
	switch d.Op {
	case "users_add":
		if d.Amount < 0 {
			return fmt.Sprintf("−%d users", -d.Amount), true
		}
		return fmt.Sprintf("+%d users", d.Amount), true
	case "entity_incorp":
		return d.Text, true
	case "gstin":
		return "GSTIN", true
	case "known_bug_add":
		return "Known bug: " + d.Text, true
	case "cap_table_set":
		return fmt.Sprintf("%s %s%%", d.Key, strconv.FormatFloat(d.Percent, 'f', -1, 64)), true
	case "money_add":
		if !r.isPinned("money") {
			return "", false
		}
		if d.Amount < 0 {
			return "−₹" + Rupees(-d.Amount), true
		}
		return "+₹" + Rupees(d.Amount), true
	case "metric_set":
		if !r.isPinned(d.Key) {
			return "", false
		}
		return fmt.Sprintf("%s %d", d.Key, d.Amount), true
	default:
		return "", false
	}
}

// isPinned reports whether key (a metric name, or "money") is pinned.
func (r *Run) isPinned(key string) bool {
	for _, m := range r.World.PinnedMetrics {
		if m == key {
			return true
		}
	}
	return false
}

func (r *Run) findNPC(name string) *NPC {
	for i := range r.NPCs {
		if strings.EqualFold(r.NPCs[i].Name, name) {
			return &r.NPCs[i]
		}
	}
	return nil
}

func (r *Run) findRisk(id string) *RiskItem {
	for i := range r.Risks {
		if r.Risks[i].ID == id {
			return &r.Risks[i]
		}
	}
	return nil
}

// coreOps are the operations that touch world state. Only the LLM (via a
// validated turn) and the engine itself may use them. Plugins may not.
var coreOps = map[string]bool{
	"money_add": true, "users_add": true, "entity_incorp": true, "gstin": true,
	"build_phase_add": true, "hidden_issue_add": true, "known_bug_add": true,
	"cap_table_set": true, "risk_tick": true, "risk_discover": true, "exit": true,
	"todo_close": true,
}

func (r *Run) applyDelta(d Delta, src Source) error {
	if src.Kind == "plugin" && coreOps[d.Op] {
		return fmt.Errorf("plugins may not change core state")
	}
	switch d.Op {
	case "money_add":
		if d.Amount > 0 && src.Kind == "llm" && d.Amount > MaxLLMIncomePerTurn {
			return fmt.Errorf("income %d exceeds per-turn cap %d", d.Amount, MaxLLMIncomePerTurn)
		}
		if d.Amount < 0 && r.World.Money+d.Amount < 0 {
			// No credit in v1. The model must narrate "you can't afford it".
			return fmt.Errorf("insufficient funds: balance %d, spend %d", r.World.Money, -d.Amount)
		}
		r.World.Money += d.Amount
	case "users_add":
		if r.World.Users+int(d.Amount) < 0 {
			return fmt.Errorf("users cannot go negative")
		}
		r.World.Users += int(d.Amount)
	case "metric_set":
		key := strings.TrimSpace(d.Key)
		if key == "" || key == "money" {
			return fmt.Errorf("invalid metric key")
		}
		if src.Kind == "plugin" && !strings.HasPrefix(key, src.Name+".") {
			return fmt.Errorf("plugin metrics must be namespaced as %s.<name>", src.Name)
		}
		if r.World.Metrics == nil {
			r.World.Metrics = map[string]int{}
		}
		r.World.Metrics[key] = int(d.Amount)
	case "pin":
		if src.Kind == "plugin" {
			return fmt.Errorf("only the player pins metrics")
		}
		for _, m := range r.World.PinnedMetrics {
			if m == d.Key {
				return nil
			}
		}
		r.World.PinnedMetrics = append(r.World.PinnedMetrics, d.Key)
	case "unpin":
		if src.Kind == "plugin" {
			return fmt.Errorf("only the player pins metrics")
		}
		out := r.World.PinnedMetrics[:0]
		for _, m := range r.World.PinnedMetrics {
			if m != d.Key {
				out = append(out, m)
			}
		}
		r.World.PinnedMetrics = out
	case "entity_incorp":
		if r.World.Entity.Incorporated {
			return fmt.Errorf("already incorporated")
		}
		r.World.Entity.Incorporated = true
		r.World.Entity.Type = d.Text
	case "gstin":
		r.World.Entity.GSTIN = true
	case "build_phase_add":
		if d.Amount < 0 {
			return fmt.Errorf("build phase cannot go backwards")
		}
		r.World.Build.Phase += int(d.Amount)
	case "hidden_issue_add":
		r.World.Build.HiddenIssues = append(r.World.Build.HiddenIssues, d.Text)
	case "known_bug_add":
		r.World.Build.KnownBugs = append(r.World.Build.KnownBugs, d.Text)
	case "cap_table_set":
		if d.Percent < 0 || d.Percent > 100 {
			return fmt.Errorf("percent out of range")
		}
		total := d.Percent
		found := false
		for i := range r.World.CapTable {
			if r.World.CapTable[i].Holder == d.Key {
				r.World.CapTable[i].Percent = d.Percent
				found = true
				continue
			}
			total += r.World.CapTable[i].Percent
		}
		if total > 100.0001 {
			return fmt.Errorf("cap table would exceed 100%%")
		}
		if !found {
			r.World.CapTable = append(r.World.CapTable, CapTableRow{Holder: d.Key, Percent: d.Percent, Vesting: d.Text})
		}
	case "npc_disposition":
		var n *NPC
		for i := range r.NPCs {
			if r.NPCs[i].ID == d.Key || strings.EqualFold(r.NPCs[i].Name, d.Key) {
				n = &r.NPCs[i]
			}
		}
		if n == nil {
			return fmt.Errorf("unknown npc %q", d.Key)
		}
		if d.Percent < -1 || d.Percent > 1 {
			return fmt.Errorf("disposition delta out of range")
		}
		n.Disposition += d.Percent
		if n.Disposition > 1 {
			n.Disposition = 1
		}
		if n.Disposition < -1 {
			n.Disposition = -1
		}
	case "risk_tick":
		ri := r.findRisk(d.Key)
		if ri == nil {
			return fmt.Errorf("unknown risk %q", d.Key)
		}
		ri.Ticked = true
		ri.Discovered = true
	case "risk_discover":
		ri := r.findRisk(d.Key)
		if ri == nil {
			return fmt.Errorf("unknown risk %q", d.Key)
		}
		ri.Discovered = true
	case "exit":
		// Only the founder ends a run (spec rule 7). coreOps above already
		// blocks plugins; the LLM must be blocked here too, or a narrator
		// reply carrying {"op":"exit",...} would end the run on its own.
		if src.Kind != "engine" {
			return fmt.Errorf("only the founder ends a run")
		}
		switch d.Text {
		case "sold", "shutdown", "walked_away":
		default:
			return fmt.Errorf("invalid exit type %q", d.Text)
		}
		r.Status = "exited"
		r.Exit = &Exit{Type: d.Text, Day: r.CurrentDay, Money: r.World.Money}
	case "todo_close":
		i, ok := MsgIndex(d.Key)
		if !ok {
			return fmt.Errorf("bad paper id %q", d.Key)
		}
		return r.CloseMessage(i)
	default:
		return fmt.Errorf("unknown op %q", d.Op)
	}
	return nil
}

// Look is the player deliberately looking at their money: a "check", 3
// minutes (§3.3's Bank row), allowed while busy (opening an app is one of
// the things §3.4 allows mid-move), waking the founder first if asleep.
// Pinned, it is free and makes no log entry. Like Coffee, it jumps the clock
// by its own fixed minutes at once (docs/DECISIONS.md 2026-09-24); CatchUp,
// not Look, is what must tolerate that (finding, fixed in CatchUp).
func (r *Run) Look(t int64) (int64, error) {
	if r.isPinned("money") {
		return r.World.Money, nil
	}
	if err := r.AutoWake(t); err != nil {
		return 0, err
	}
	amt := r.World.Money
	headline := "₹" + Rupees(amt)
	r.Log = append(r.Log, LogEntry{
		Day: r.CurrentDay, Kind: "look", AtMin: t, Minutes: 3,
		Headline: headline, Text: "You check the balance: " + headline + ".",
	})
	r.pushBusy(3)
	r.advanceClock(t, 3)
	return amt, nil
}

// PlayerExit ends the run. Only the founder can do this.
func (r *Run) PlayerExit(kind, note string) error {
	err := r.applyDelta(Delta{Op: "exit", Text: kind}, Source{Kind: "engine"})
	if err == nil && r.Exit != nil {
		r.Exit.Note = note
	}
	return err
}
