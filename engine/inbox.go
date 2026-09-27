package engine

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Message is one arrival in the founder's inbox (docs/GAME_SCREEN.md §4.1):
// a person's ask or note, a call, a walk-in, a reminder, or a paper with no
// sender. Old Todos are Channel "paper"; public ids stay "t{index}" (MsgIndex).
type Message struct {
	Channel  string `json:"channel"`          // whatsapp|email|linkedin|instagram|x|sms|call|walkin|reminder|paper
	From     string `json:"from,omitempty"`   // NPC id, so Reply… exists and silence is remembered
	Sender   string `json:"sender,omitempty"` // a label when From is ""
	Thread   string `json:"thread,omitempty"` // one ask per thread; a ladder's rungs share it
	At       int64  `json:"at"`
	DueAt    int64  `json:"due_at,omitempty"`    // the deadline the sender stated; 0 = none
	UntilMin int64  `json:"until_min,omitempty"` // when a ring or wait ends
	Subject  string `json:"subject,omitempty"`
	Text     string `json:"text,omitempty"`
	Ask      *Ask   `json:"ask,omitempty"`
	Grind    bool   `json:"grind,omitempty"`
	State    string `json:"state"` // unread|read|answered|let_go|missed

	// Hidden: never leave View(), the JSON API or a plugin hook.
	Opened bool `json:"opened,omitempty"`
	// Source marks who authored this message's own Ask branches, so
	// resolving them (resolveAsk) applies as that source rather than always
	// as the engine: "" or "engine" for content (trusted, like any other
	// server data), "llm" for one the narrator proposed itself via
	// `messages` (untrusted — the exit guard and the income cap must still
	// apply when the player taps Accept/Decline, finding, milestone 2
	// review).
	Source         string `json:"source,omitempty"`
	Template       string `json:"template,omitempty"`
	Ladder         string `json:"ladder,omitempty"`
	Rung           int    `json:"rung,omitempty"` // -1 = the seed message, not itself a rung
	Blocking       bool   `json:"blocking,omitempty"`
	Stress         int    `json:"stress,omitempty"`
	IgnoreAfterMin int64  `json:"ignore_after_min,omitempty"`
	OnExpireBranch string `json:"on_expire,omitempty"` // ""|"accept"|"decline"
	// Role is an archetype id whose NPC has not been resolved/created yet:
	// set by a template or a ladder trigger that fires before the message
	// actually arrives, so the sender's NPC is created in arriveMessage, at
	// the moment the founder could actually notice them, not at deal or
	// trigger time (finding, milestone 2 review: creating it early leaked
	// arrivals — and the manager ladder's hidden "noticed" roll — through
	// KnownNPCs and the narrator's PEOPLE list before anything had happened).
	// Cleared once resolved into From.
	Role string `json:"role,omitempty"`
}

// Ask is a yes/no question a message carries (docs/GAME_SCREEN.md §4.4).
type Ask struct {
	Question string    `json:"question"`
	Accept   []Outcome `json:"accept,omitempty"`
	Decline  []Outcome `json:"decline,omitempty"`
	WorkMin  int64     `json:"work_min,omitempty"` // 0 = a tap; >0 = talk for this long
}

// Message states.
const (
	MsgUnread   = "unread"
	MsgRead     = "read"
	MsgAnswered = "answered"
	MsgLetGo    = "let_go"
	MsgMissed   = "missed"
)

// MsgIndex parses a message's public id ("t{index}") into its index in
// Run.Inbox. Kept as "t" (not "m") so it reads the same in a URL and a
// screen-reader as the papers it replaces.
func MsgIndex(publicID string) (int, bool) {
	if len(publicID) < 2 || publicID[0] != 't' {
		return 0, false
	}
	n, err := strconv.Atoi(publicID[1:])
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func (r *Run) msgAt(i int) (*Message, error) {
	if i < 0 || i >= len(r.Inbox) {
		return nil, fmt.Errorf("no such message")
	}
	return &r.Inbox[i], nil
}

// expireAt is when this message closes itself out if nobody acts on it: the
// ring/wait window for a call or walk-in, else the sender's stated deadline,
// else the template's ignore window. 0 means it never auto-expires (a
// reminder or an SMS receipt, which carry no ask).
func (m *Message) expireAt() int64 {
	if m.Channel == "call" || m.Channel == "walkin" {
		return m.UntilMin
	}
	if m.DueAt > 0 {
		return m.DueAt
	}
	if m.IgnoreAfterMin <= 0 {
		// No stated deadline and no ignore window at all (an SMS receipt, a
		// reminder): m.At+0 expired the instant it arrived, marking every
		// salary/debit SMS and every reminder missed on the very next tick
		// (finding, milestone 2 review).
		return 0
	}
	return m.At + m.IgnoreAfterMin
}

// spendMinutes advances the clock by minutes: pushes an occupying action's
// UntilMin back if one is running (§3.4: "each of these pushes UntilMin back
// by its own minutes"), or otherwise advances CurrentMin directly, the way
// Coffee and Look already do.
func (r *Run) spendMinutes(t, minutes int64) {
	if r.Busy != nil {
		r.pushBusy(minutes)
		return
	}
	r.advanceClock(t, minutes)
}

// tapTalkCost is §3.3's Kind table for `tap` (base 1, no per-hour) and `talk`
// (base 1, 4/h), the two kinds Accept/Decline/Pick-up/Answer spend.
func tapTalkCost(kind string, minutes int64, m float64) float64 {
	base, perHour := 1.0, 0.0
	if kind == "talk" {
		perHour = 4.0
	}
	return (base + perHour*float64(minutes)/60) * m
}

// resolveDeltas fills in a content author's shorthand: an npc_disposition
// delta with no key means "the message's own sender" (content can't know a
// run's NPC ids ahead of time).
func resolveDeltas(deltas []Delta, npcID string) []Delta {
	if len(deltas) == 0 {
		return deltas
	}
	out := make([]Delta, len(deltas))
	copy(out, deltas)
	for i := range out {
		if out[i].Op == "npc_disposition" && out[i].Key == "" {
			out[i].Key = npcID
		}
	}
	return out
}

// pickDeltas rolls a weighted branch (Accept or Decline, or a template's
// on_expire branch) the same way Apply rolls an LLM's outcomes, and records
// what it chose onto res.
func pickDeltas(r *Run, outcomes []Outcome, res *Result) []Delta {
	if len(outcomes) == 0 {
		return nil
	}
	w := make([]float64, len(outcomes))
	for i, o := range outcomes {
		w[i] = o.Weight
	}
	idx := r.Pick(w)
	res.ChosenOutcome = idx
	res.Rolled = len(outcomes) >= 2
	chosen := outcomes[idx]
	res.Outcome = strings.TrimSpace(chosen.Narration)
	res.Headline = chosen.Headline
	return append([]Delta(nil), chosen.Deltas...)
}

// moneyWouldFail reports the first money_add delta that would take the
// balance negative (§4.4: "Accepting a payment with too little in the bank
// changes nothing").
func (r *Run) moneyWouldFail(deltas []Delta) (Delta, bool) {
	for _, d := range deltas {
		if d.Op == "money_add" && d.Amount < 0 && r.World.Money+d.Amount < 0 {
			return d, true
		}
	}
	return Delta{}, false
}

// resolveAsk rolls the chosen branch and applies it as the engine (never the
// model): the shared core of AnswerAsk (a tap/talk) and settling a Reply
// (which spent its time as the move itself). It never fails on insufficient
// funds; it substitutes the "Payment failed" SMS instead and leaves the
// message open, exactly as a template Accept would.
func (r *Run) resolveAsk(idx int, choice string) Result {
	res := Result{ChosenOutcome: -1}
	m := &r.Inbox[idx]
	var outcomes []Outcome
	switch choice {
	case "accept":
		outcomes = m.Ask.Accept
	case "decline":
		outcomes = m.Ask.Decline
	}
	deltas := pickDeltas(r, outcomes, &res)
	if _, fail := r.moneyWouldFail(deltas); fail {
		r.pushMessage(Message{Channel: "sms", Sender: "Bank", At: r.CurrentMin, State: MsgUnread, Opened: false,
			Text: "Payment failed: insufficient balance"})
		res.ChosenOutcome = -1
		res.Outcome = ""
		res.Headline = ""
		res.Rolled = false
		return res
	}
	// The branch runs as whoever authored it: content (trusted, "engine")
	// unless the narrator itself proposed this ask via `messages` ("llm"),
	// which must still clear the exit guard and the income cap the way any
	// other LLM delta does — otherwise a model's own Accept/Decline branch
	// could end the run or hand out unlimited money merely by being tapped
	// (finding, milestone 2 review).
	src := Source{Kind: "engine"}
	if m.Source == "llm" {
		src = Source{Kind: "llm"}
	}
	for _, d := range resolveDeltas(deltas, m.From) {
		if err := r.applyDelta(d, src); err != nil {
			res.Rejected = append(res.Rejected, Rejection{d.Op + " " + d.Key, err.Error()})
			continue
		}
		res.Applied = append(res.Applied, d)
	}
	m.State = MsgAnswered
	m.Opened = true
	if res.Outcome != "" && m.Channel != "call" && m.Channel != "walkin" {
		// A live call or visit already carries its own conversation (the
		// tap/talk cost above paid for it); anything else is a silent tap,
		// so the branch's narration is the other side's reply, which never
		// arrives in the same breath as the tap that triggered it (§4.4) —
		// it lands later, as its own message on the thread (finding,
		// milestone 2 review).
		at := r.CurrentMin + int64(r.Between(5, 60))
		r.schedulePendingMessage(at, Message{Channel: m.Channel, From: m.From, Sender: m.Sender,
			Thread: m.Thread, Text: res.Outcome, IgnoreAfterMin: DefaultTuning.DefaultIgnoreAfterMin})
	} else if res.Outcome != "" {
		r.Log = append(r.Log, LogEntry{Day: r.CurrentDay, Kind: "answer", AtMin: r.CurrentMin, Text: res.Outcome,
			Action: choice, About: m.Subject, Headline: res.Headline, Outcome: res.Outcome, Rolled: res.Rolled})
	}
	return res
}

// AnswerAsk is Accept or Decline on message idx (docs/GAME_SCREEN.md §4.4):
// no model call, a tap (2 min) or the ask's own talk time, the branch rolled
// and applied at once as the engine.
func (r *Run) AnswerAsk(t int64, idx int, choice string) (Result, error) {
	res := Result{ChosenOutcome: -1}
	m, err := r.msgAt(idx)
	if err != nil {
		return res, err
	}
	if m.Ask == nil {
		return res, fmt.Errorf("nothing to answer")
	}
	if m.State == MsgAnswered || m.State == MsgMissed || m.State == MsgLetGo {
		return res, ErrAlreadyClosed
	}
	if choice != "accept" && choice != "decline" {
		return res, fmt.Errorf("choice must be accept or decline")
	}
	if err := r.AutoWake(t); err != nil {
		return res, err
	}
	// Decline is a tap everywhere except a visitor at the door: hanging up or
	// letting it ring out costs nothing like the conversation would have,
	// but a walk-in is standing there whatever the answer (§4.3/§3.3;
	// finding, milestone 2 review).
	kind := "tap"
	minutes := int64(2)
	if m.Ask.WorkMin > 0 && (choice == "accept" || m.Channel == "walkin") {
		kind = "talk"
		minutes = m.Ask.WorkMin
	}
	_, _, _, _, mult, s := r.factors(t, kind)
	actual := int64(math.Round(float64(minutes) * s))
	if actual < 1 {
		actual = 1
	}
	r.spendEnergy(tapTalkCost(kind, actual, mult))
	r.spendMinutes(t, actual)
	res = r.resolveAsk(idx, choice)
	res.Minutes = actual
	return res, nil
}

// CloseMessage marks the message at index i answered without rolling a
// branch: a move genuinely dealt with it (About), or the narrator's
// todo_close op says so (docs/GAME_SCREEN.md §4.1).
func (r *Run) CloseMessage(i int) error {
	m, err := r.msgAt(i)
	if err != nil {
		return err
	}
	if m.State == MsgLetGo || m.State == MsgAnswered || m.State == MsgMissed {
		return ErrAlreadyClosed
	}
	m.State = MsgAnswered
	m.Opened = true
	return nil
}

// LetGo dismisses a paper at index i: free, and the engine remembers it as a
// thing that may resurface (§4.4: "papers offer Let it go"; only a paper —
// with no sender and no ask — offers it).
func (r *Run) LetGo(i int) error {
	m, err := r.msgAt(i)
	if err != nil {
		return err
	}
	if m.Channel != "paper" {
		return fmt.Errorf("only a paper can be let go")
	}
	if m.State == MsgLetGo || m.State == MsgAnswered || m.State == MsgMissed {
		return ErrAlreadyClosed
	}
	m.State = MsgLetGo
	m.Opened = true
	r.Missed = append(r.Missed, MissedThing{Day: r.CurrentDay, What: missedLabel(m)})
	return nil
}

// addPaper is how the engine's own pending events, risk surfacing and a
// proposal's plain `todos` land in the inbox now that Run.Todos is gone: a
// channel-less message with no sender and no ask.
func (r *Run) addPaper(text, source string) {
	// Sender is deliberately left blank: a paper has no sender (§4.1),
	// unlike the old Todo, whose Source a plugin's own name could make
	// player-visible. Source itself is hidden state (§4.1's struct
	// comment), kept only for the engine's own bookkeeping.
	r.Inbox = append(r.Inbox, Message{
		Channel: "paper", At: r.CurrentMin, Text: text, Source: source,
		State: MsgUnread, IgnoreAfterMin: DefaultTuning.PaperIgnoreAfterMin,
	})
}

// pushMessage appends a message that has already arrived (an SMS receipt: no
// scheduling needed, it lands the instant the engine decides to send it).
func (r *Run) pushMessage(m Message) {
	if m.State == "" {
		m.State = MsgUnread
	}
	r.Inbox = append(r.Inbox, m)
}

// schedulePendingMessage queues a message to arrive at dueMin, through the
// same one queue every future arrival waits in (rungs, the day's deal, the
// model's own messages, replies): docs/GAME_SCREEN.md §10.
func (r *Run) schedulePendingMessage(dueMin int64, msg Message) {
	r.Pending = append(r.Pending, PendingEvent{
		ID: fmt.Sprintf("msg-%d-%d", dueMin, len(r.Pending)), DueMin: dueMin,
		Source: "engine", Probability: 1, Msg: &msg,
	})
}

// newThread mints an opaque thread id. A thread id is player-visible
// (MessageView.Thread, unlike the hidden Template field it used to be
// derived from), so it must never spell out the template or NPC that
// started it — that let an unopened message's hidden content leak through
// GET /api/run/{id} (finding, milestone 2 review).
func (r *Run) newThread() string {
	r.NextThreadSeq++
	return fmt.Sprintf("h%d", r.NextThreadSeq)
}

// missedLabel is the short, player-facing description of a message that
// expired unanswered, for MissedThing.What and the dawn ledger.
func missedLabel(m *Message) string {
	if m.Subject != "" {
		return m.Subject
	}
	if m.Text != "" {
		return FirstHeadline(m.Text)
	}
	switch m.Channel {
	case "call":
		return "a missed call"
	case "walkin":
		return "a visitor who came by"
	default:
		return "something left unanswered"
	}
}

// defaultRingAsk is the fallback Accept/Decline for a call or walk-in whose
// content forgot to give it a question: Pick up/Answer must always be
// answerable (§4.3), whatever the template said.
func defaultRingAsk(channel string) *Ask {
	q := "Pick up?"
	if channel == "walkin" {
		q = "Answer the door?"
	}
	return &Ask{Question: q, Accept: []Outcome{{Weight: 1}}, Decline: []Outcome{{Weight: 1}}}
}

// ringMinutes converts a real-seconds ring/wait window into in-game minutes
// at the run's own time scale (§4.3: 20s calls, 60s walk-ins; 8 and 24
// in-game minutes at the default 1h/day scale).
func (r *Run) ringMinutes(realSeconds int64) int64 {
	if r.TimeScaleMs <= 0 {
		return realSeconds
	}
	v := realSeconds * 1000 * 1440 / r.TimeScaleMs
	if v < 1 {
		v = 1
	}
	return v
}

func (r *Run) findNPCByID(id string) *NPC {
	for i := range r.NPCs {
		if r.NPCs[i].ID == id {
			return &r.NPCs[i]
		}
	}
	return nil
}

func (r *Run) findArchetypeNPC(role string) *NPC {
	for i := range r.NPCs {
		if r.NPCs[i].Archetype == role {
			return &r.NPCs[i]
		}
	}
	return nil
}

// findOrCreateArchNPC is the one recurring character an archetype/role plays
// in this run (§4.6's day's deal and the ladders that follow it): milestone 2
// gives each role (family, the manager, a flatmate...) exactly one person,
// not a cast; a vendor's own many-people roster is milestone 4.
func (r *Run) findOrCreateArchNPC(role string) *NPC {
	if n := r.findArchetypeNPC(role); n != nil {
		return n
	}
	name, relation := role, ""
	if r.Content != nil {
		if a, ok := r.Content.Archetypes[role]; ok {
			relation = a.Relation
			if a.Name != "" {
				name = a.Name
			} else if relation != "" {
				name = strings.Title(relation)
			}
		}
	}
	r.NPCs = append(r.NPCs, NPC{ID: fmt.Sprintf("npc-%d", len(r.NPCs)+1), Name: name, Relation: relation,
		Archetype: role, Source: "engine"})
	return &r.NPCs[len(r.NPCs)-1]
}

// TouchMessage marks a message read/opened and, if it carries no stated
// deadline, resets its ignore clock (§4.4: "Replying resets its ignore clock
// but never a stated deadline"). It is a no-op once the message is closed.
func (r *Run) TouchMessage(idx int) {
	m, err := r.msgAt(idx)
	if err != nil || m.State == MsgAnswered || m.State == MsgMissed || m.State == MsgLetGo {
		return
	}
	m.State = MsgRead
	m.Opened = true
	if m.DueAt == 0 {
		m.IgnoreAfterMin = (r.CurrentMin - m.At) + DefaultTuning.DefaultIgnoreAfterMin
	}
}

// Open is the player checking an app (§3.3, §7.3): the channel's own cost (3
// min if Content doesn't say, so an old test with none wired still works),
// marking every arrived message in it read and rolling the doomscroll check
// on a feed channel (§3.3). Allowed mid-move (§3.4). "phone" is the one Apps
// tile for both a live call and a walk-in (§7.3's channel table): it checks
// both channels for the one charge the tile promises, rather than the
// player paying twice for what is shown as a single app (finding).
func (r *Run) Open(t int64, channel string) (int64, error) {
	if err := r.AutoWake(t); err != nil {
		return 0, err
	}
	billOn := channel
	if channel == "phone" {
		billOn = "call"
	}
	openMin, feed := int64(3), false
	if r.Content != nil {
		if ch, ok := r.Content.Channels[billOn]; ok {
			openMin, feed = ch.OpenMin, ch.Feed
		}
	}
	for i := range r.Inbox {
		m := &r.Inbox[i]
		matches := m.Channel == channel || (channel == "phone" && (m.Channel == "call" || m.Channel == "walkin"))
		if !matches || m.At > r.CurrentMin {
			continue
		}
		// A live call or a visitor still inside its ring/wait window isn't
		// something to "open" yet — it's ringing (§4.3, §7.5's banner).
		// Marking it read here hid the banner (which keys off state ==
		// "unread") and let it expire unanswered while the player looked at
		// the very app meant to show it (finding).
		if (m.Channel == "call" || m.Channel == "walkin") && m.State == MsgUnread && t < m.expireAt() {
			continue
		}
		if m.State == MsgUnread {
			m.State = MsgRead
		}
		if !m.Opened {
			m.Opened = true
			r.Body.StressToday += m.Stress
			r.scheduleReminders(m)
		}
	}
	minutes := openMin
	if feed {
		p := DefaultTuning.DoomscrollBaseP + DefaultTuning.DoomscrollSpread*(1-r.Body.Energy/100)
		if r.Roll(p) {
			extra := int64(r.Between(DefaultTuning.DoomscrollMinExtra, DefaultTuning.DoomscrollMaxExtra))
			minutes += extra
			r.Log = append(r.Log, LogEntry{Day: r.CurrentDay, Kind: "look", AtMin: t, Minutes: extra, Text: r.feedLine(channel)})
		}
	}
	r.spendMinutes(t, minutes)
	return minutes, nil
}

// feedLine is one flavour line for a doomscroll hit, from content, falling
// back to something generic if none is authored for this channel yet.
func (r *Run) feedLine(channel string) string {
	if r.Content != nil {
		if ls := r.Content.Lines["feed:"+channel]; len(ls) > 0 {
			return ls[r.IntN(len(ls))]
		}
	}
	return "You keep scrolling."
}

// scheduleReminders is §4.5's reminder rule for a message the founder has
// just read for the first time: every stated deadline gets one at 9pm the
// evening before (if that's still ahead) and one 60 minutes before.
func (r *Run) scheduleReminders(m *Message) {
	if m.DueAt <= 0 {
		return
	}
	day := int(m.DueAt / 1440)
	nightBefore := int64(day-1)*1440 + (21*60-360+1440)%1440 // 9pm the evening before
	for _, at := range []int64{nightBefore, m.DueAt - 60} {
		if at > r.CurrentMin {
			r.schedulePendingMessage(at, Message{Channel: "reminder", Text: reminderText(m)})
		}
	}
}

func reminderText(m *Message) string {
	if m.Subject != "" {
		return m.Subject
	}
	if m.Text != "" {
		return FirstHeadline(m.Text)
	}
	if m.Ask != nil {
		// A question-only ask (no subject or text, e.g. the flatmate's
		// "₹1800 by Sat?") has nothing else to name the reminder after
		// (finding, milestone 2 review).
		return m.Ask.Question
	}
	return ""
}

// SettleAsk resolves message idx's Accept or Decline as the model asked
// (§4.4's `settle`), spending no further time or energy: the Reply move that
// carried it already paid for the exchange.
func (r *Run) SettleAsk(idx int, choice string) (Result, error) {
	m, err := r.msgAt(idx)
	if err != nil {
		return Result{ChosenOutcome: -1}, err
	}
	if m.Ask == nil {
		return Result{ChosenOutcome: -1}, fmt.Errorf("nothing to settle")
	}
	if m.State == MsgAnswered || m.State == MsgMissed || m.State == MsgLetGo {
		return Result{ChosenOutcome: -1}, ErrAlreadyClosed
	}
	if choice != "accept" && choice != "decline" {
		return Result{ChosenOutcome: -1}, fmt.Errorf("settle must be accept or decline")
	}
	return r.resolveAsk(idx, choice), nil
}
