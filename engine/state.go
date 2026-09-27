// Package engine owns the hard state of a run. It is the single source of
// truth: money, time, obligations, cap table, NPCs, the hidden risk checklist
// and pending events. Nothing outside this package mutates state directly;
// the LLM and plugins *propose* Deltas, and Apply validates and rolls them.
package engine

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Segment is the internal classification of an idea. Never shown to the player.
type Segment string

const (
	SegmentB2C      Segment = "b2c"
	SegmentB2BSaaS  Segment = "b2b_saas"
	SegmentDeepTech Segment = "deep_tech"
)

// Player is what the player told us about themselves at session start.
type Player struct {
	JobDescription     string       `json:"job_description"`
	Idea               string       `json:"idea"`
	Age                int          `json:"age"`
	MaritalStatus      string       `json:"marital_status"`
	Kids               string       `json:"kids"` // none / some / expecting
	Savings            int64        `json:"savings"`
	MonthlyObligations []Obligation `json:"monthly_obligations"`
	Technical          bool         `json:"technical"`
	Segment            Segment      `json:"segment"`
	// MonthlySalary lands by SMS on the 1st while the job still pays
	// (docs/GAME_SCREEN.md §6). Not yet asked on the new-run form (left for
	// whoever wires the form up); 0 means no salary SMS fires.
	MonthlySalary int64 `json:"monthly_salary,omitempty"`
}

// Obligation is a recurring monthly cost that never pauses.
type Obligation struct {
	Label  string `json:"label"`
	Amount int64  `json:"amount"`
}

// World is the mutable world state. Money is in whole rupees.
type World struct {
	Money         int64          `json:"money"`
	PinnedMetrics []string       `json:"pinned_metrics"`
	Entity        Entity         `json:"entity"`
	CapTable      []CapTableRow  `json:"cap_table"`
	Build         Build          `json:"build"`
	Users         int            `json:"users"`
	Metrics       map[string]int `json:"metrics"` // player-chosen metrics, by name
}

type Entity struct {
	Incorporated bool   `json:"incorporated"`
	Type         string `json:"type,omitempty"`
	GSTIN        bool   `json:"gstin"`
}

type CapTableRow struct {
	Holder  string  `json:"holder"`
	Percent float64 `json:"percent"`
	Vesting string  `json:"vesting,omitempty"`
}

type Build struct {
	Phase        int      `json:"phase"`
	HiddenIssues []string `json:"hidden_issues"`
	KnownBugs    []string `json:"known_bugs"`
	Agency       string   `json:"agency,omitempty"`
}

// Phase is one line of the player's own product outline (docs/GAME_SCREEN.md
// §5.1, new-run form). Milestone 4 is what turns an outline into real
// phases: sized estimates, a true hidden size, owner, claim/done hours,
// status. Until then a Phase is just its name, shown as not started (the
// Phases widget's own fallback note for a phase with no numbers and no
// owner already reads that way).
// ponytail: milestone 4 chunks the outline with the model and adds effort;
// this keeps the widget honest until then.
type Phase struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// RiskItem is one entry on the hidden compliance / risk checklist.
type RiskItem struct {
	ID                 string  `json:"id"`
	Label              string  `json:"label"`
	Ticked             bool    `json:"ticked"`
	BestCase           string  `json:"best_case"`
	WorstCase          string  `json:"worst_case"`
	TriggerProbPerWeek float64 `json:"trigger_prob_per_week"`
	Imaginary          bool    `json:"imaginary,omitempty"` // a wall that isn't real
	// AppliesWhen gates the roll: "" (always), unincorporated, incorporated,
	// has_customers, has_gstin, agency_build.
	AppliesWhen      string `json:"applies_when,omitempty"`
	Discovered       bool   `json:"discovered"` // player has learned this item exists
	LastTriggeredDay int    `json:"last_triggered_day,omitempty"`
}

// Job is the founder's day job. It gates office hours (which double the
// awake energy drain, §3.3) and the family's job-talk ladder (milestone 2).
type Job struct {
	Status  string `json:"status"`         // employed | on_notice | resigned
	From    int64  `json:"from,omitempty"` // office hours, weekdays: minute-of-day (0=midnight)
	To      int64  `json:"to,omitempty"`
	LastDay int64  `json:"last_day,omitempty"` // in-game minute of the last day on notice; 0 = none
}

// NPC is a character from the player's real life, populated lazily.
type NPC struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	Relation          string  `json:"relation"` // father, friend, cofounder, agency, clerk...
	PlayerDescription string  `json:"player_description"`
	Disposition       float64 `json:"disposition"` // -1..1, drifts over time
	Source            string  `json:"source"`      // "player" | "engine" | plugin name
	// Archetype is the content archetype/role id this NPC plays (family,
	// manager, a flatmate...), so the day's deal and ladders know who's who.
	// Hidden: never leaves View().
	Archetype string `json:"archetype,omitempty"`
}

// PendingEvent is something the engine has scheduled to surface at DueMin.
// Msg, when set, is the message that arrives when it fires (a ladder rung,
// the model's own message, a reply, a reminder, a dealt ambient arrival);
// nil keeps the older plain-text pending event (a risk surfacing, a
// proposal's free-text `pending`), which becomes a paper instead.
type PendingEvent struct {
	ID          string   `json:"id"`
	DueMin      int64    `json:"due_min"`
	Source      string   `json:"source"` // risk item id, npc id, plugin name, "llm"...
	Description string   `json:"description"`
	Probability float64  `json:"probability"` // chance it actually fires when due; 1 = certain
	Fired       bool     `json:"fired"`
	Msg         *Message `json:"msg,omitempty"`
}

// MissedThing is something the player ignored. It persists in hidden state
// and resurfaces later as an event.
type MissedThing struct {
	Day        int    `json:"day"`
	What       string `json:"what"`
	Resurfaced bool   `json:"resurfaced"`
}

// ChapterMark is one entry in the Storyline widget's history (§7.2): the
// first day the run reached a new chapter (SPEC §4: ideation, building,
// zero_to_one). Never hidden — it's the arc the founder is living, not a
// fact about the world.
type ChapterMark struct {
	Day  int    `json:"day"`
	Name string `json:"name"`
}

// Exit records how the run ended. Only the founder ends a run.
type Exit struct {
	Type  string `json:"type"` // sold | shutdown | walked_away
	Day   int    `json:"day"`
	Money int64  `json:"money"`
	Note  string `json:"note,omitempty"`
}

// Run is the whole persisted state of one playthrough.
type Run struct {
	ID        string `json:"id"`
	Seed      int64  `json:"seed"`
	StartedAt int64  `json:"started_at"` // unix ms, wall clock
	// StartDate is the calendar date (YYYY-MM-DD) of in-game day 0, so
	// weekdays and calendar-driven dates line up with a real calendar even
	// though the clock runs at TimeScaleMs, not the wall's date (§3.1).
	StartDate string `json:"start_date"`
	// TimeScaleMs is real milliseconds per in-game day. Default 1 hour.
	TimeScaleMs int64 `json:"time_scale_ms"`
	AnchorMin   int64 `json:"anchor_min"`             // in-game minute at AnchorAtMs; re-set on pause/resume/scale change
	AnchorAtMs  int64 `json:"anchor_at_ms"`           // 0 means StartedAt
	PausedAtMs  int64 `json:"paused_at_ms,omitempty"` // wall-clock time the run was paused; 0 = running
	// CurrentMin is T, the in-game minute (from 6am day 0) the world has
	// resolved up to: every tick, pending event, risk roll and missed thing
	// this run has processed is at or before this minute. CurrentDay is kept
	// in step (CurrentMin/1440) for convenience elsewhere in the engine and
	// in the store.
	CurrentMin int64  `json:"current_min"`
	CurrentDay int    `json:"current_day"`
	Status     string `json:"status"` // active | exited
	Exit       *Exit  `json:"exit,omitempty"`

	// LastDawnDay is the last day dawn has actually run for (dealt the day's
	// arrivals, posted the ledger card, paid the 1st). CatchUp's own tick
	// loop keeps it in step as it walks past each 1440 boundary; advanceClock
	// also checks it, so a jump that lands past midnight without ever
	// landing exactly on it (a talk, a check) still gets that day's dawn
	// (docs/GAME_SCREEN.md §14 milestone 2 review finding).
	LastDawnDay int `json:"last_dawn_day,omitempty"`
	// NextThreadSeq mints opaque thread ids (newThread): a message's thread
	// must never spell out the template or NPC that produced it (finding,
	// same review).
	NextThreadSeq int64 `json:"next_thread_seq,omitempty"`

	Body Body  `json:"body"`
	Busy *Busy `json:"busy,omitempty"`
	Job  Job   `json:"job"`

	Player Player `json:"player"`
	World  World  `json:"world"`
	// Phases is the player's product outline, one line per phase, from the
	// new-run form (§5.1). No effort numbers yet: see Phase.
	Phases  []Phase        `json:"phases,omitempty"`
	Risks   []RiskItem     `json:"risks"`
	NPCs    []NPC          `json:"npcs"`
	Pending []PendingEvent `json:"pending"`
	// Inbox is the engine's account of what people and offices want (was
	// Todos; old todos are Channel "paper"): docs/GAME_SCREEN.md §4.1. Public
	// ids stay "t{index}" (MsgIndex).
	Inbox  []Message     `json:"inbox"`
	Missed []MissedThing `json:"missed"`
	// Chapters is the Storyline widget's chapter-mark history (§7.2), grown
	// once per dawn only when Chapter() actually changed since the last mark.
	Chapters []ChapterMark `json:"chapters,omitempty"`
	Log      []LogEntry    `json:"log"`
	RollSeq  uint64        `json:"roll_seq"` // number of RNG draws so far; makes the RNG replayable
	Plugins  []string      `json:"plugins"`  // plugins enabled for this run (opt-in per run)
	// Heat is calm|storm (§4.6), flipped at dawn. Hidden: never leaves View().
	Heat string `json:"heat,omitempty"`

	// Content is the message/channel/ladder/archetype template data the
	// inbox deals from (docs/GAME_SCREEN.md §11). The game layer sets it from
	// kb before every CatchUp; it is never persisted (content lives in
	// content/, not in a save file) and never read by anything the player or
	// a plugin sees.
	Content *Content `json:"-"`
}

// LogEntry is a narrated moment. This is what the player reads.
type LogEntry struct {
	Day    int    `json:"day"`
	Kind   string `json:"kind"` // narration | event | system | look | work
	Text   string `json:"text"` // full joined prose: setup, then Outcome if rolled
	Source string `json:"source,omitempty"`

	// Beat fields, set on moves (Kind "narration") and looks (Kind "look").
	AtMin    int64    `json:"at_min"`
	Action   string   `json:"action,omitempty"`   // the player's words, verbatim
	About    string   `json:"about,omitempty"`    // text of the paper taken up
	Headline string   `json:"headline,omitempty"` // at most 8 words; the stamp
	Outcome  string   `json:"outcome,omitempty"`  // the rolled branch's own prose
	Rolled   bool     `json:"rolled,omitempty"`   // len(Outcomes) >= 2
	Minutes  int64    `json:"minutes,omitempty"`
	Changes  []string `json:"changes,omitempty"` // chip strings, already formatted
}

// DefaultTimeScaleMs is 1 in-game day = 1 real hour.
const DefaultTimeScaleMs int64 = 60 * 60 * 1000

// startMinute is T at the moment a fresh run begins: 7am on day 0, 60
// minutes after the 6am day boundary (docs/GAME_SCREEN.md §3.1's worked
// example: "A run starts at 7 am, awake, at E 80").
const startMinute int64 = 60

// NewRun creates a fresh active run at 7am, day 0, from a player profile.
func NewRun(id string, seed int64, startedAt int64, p Player) *Run {
	return &Run{
		ID:          id,
		Seed:        seed,
		StartedAt:   startedAt,
		StartDate:   dateOfMs(startedAt),
		TimeScaleMs: DefaultTimeScaleMs,
		AnchorMin:   startMinute,
		CurrentMin:  startMinute,
		CurrentDay:  0,
		Status:      "active",
		Player:      p,
		Body:        Body{Energy: 80},
		Job:         Job{Status: "employed", From: 600, To: 1140}, // 10am-7pm; see the CLAUDE.md report for why this is fixed rather than asked at start
		World: World{
			Money:   p.Savings,
			Metrics: map[string]int{},
		},
		Heat:     "calm",
		Chapters: []ChapterMark{{Day: 0, Name: "ideation"}},
	}
}

// Chapter is the story chapter the run is currently in (SPEC.md §4, "Chapters
// for v1"): ideation until the product is being built, building until there
// are users. Moved here from the game package (it was internal/game's own
// chapterFor) so dawn can also use it to grow Chapters, without a second copy
// of the rule.
func (r *Run) Chapter() string {
	switch {
	case r.World.Users > 0:
		return "zero_to_one"
	case r.World.Build.Phase > 0:
		return "building"
	default:
		return "ideation"
	}
}

// markChapter appends a Storyline chapter mark (§7.2) the first dawn a new
// chapter is reached; a no-op every other day, and the first call ever
// (Chapters starts seeded by NewRun/Migrate) so it only ever grows on an
// actual change.
func (r *Run) markChapter() {
	name := r.Chapter()
	if len(r.Chapters) > 0 && r.Chapters[len(r.Chapters)-1].Name == name {
		return
	}
	r.Chapters = append(r.Chapters, ChapterMark{Day: r.CurrentDay, Name: name})
}

// AskView is a message's Ask, leak-safe: never the Accept/Decline branches
// themselves (weights, deltas, narration), only what a button needs
// (docs/GAME_SCREEN.md §13's example: `{"question","work_min","due_at"}`).
type AskView struct {
	Question string `json:"question"`
	WorkMin  int64  `json:"work_min,omitempty"`
	DueAt    int64  `json:"due_at,omitempty"`
}

// MessageView is one inbox item, leak-safe. Subject, Text and Ask are blank
// until the message has been opened at least once (§4.3, §13's "Left out").
type MessageView struct {
	ID       string   `json:"id"`
	Channel  string   `json:"channel"`
	From     string   `json:"from,omitempty"` // a display name, resolved from the NPC or the label
	Relation string   `json:"relation,omitempty"`
	Thread   string   `json:"thread,omitempty"`
	At       int64    `json:"at"`
	UntilMin int64    `json:"until_min,omitempty"`
	Subject  string   `json:"subject,omitempty"`
	Text     string   `json:"text,omitempty"`
	Grind    bool     `json:"grind,omitempty"`
	State    string   `json:"state"`
	Ask      *AskView `json:"ask,omitempty"`
	// Ledger is the thread's own history (§7.3's thread card, §13): the last
	// three other, already-opened messages on the same thread, oldest first.
	// Computed at view time, not stored: a thread is just every message that
	// shares a Thread id.
	Ledger []string `json:"ledger,omitempty"`
}

// PlayerView is what the player (and plugins) are allowed to see. It
// deliberately omits the hidden checklist, unresolved pending events and
// missed things. Money is present only if pinned; otherwise the player
// spends a slot to check it.
type PlayerView struct {
	RunID         string         `json:"run_id"`
	Day           int            `json:"day"`
	Status        string         `json:"status"`
	Idea          string         `json:"idea"`
	Technical     bool           `json:"technical"`
	PinnedMetrics map[string]int `json:"pinned_metrics"`
	Money         *int64         `json:"money,omitempty"`
	Entity        Entity         `json:"entity"`
	Users         int            `json:"users"`
	KnownNPCs     []NPC          `json:"known_npcs"`
	Inbox         []MessageView  `json:"inbox"`
	KnownRisks    []string       `json:"known_risks"` // labels of discovered checklist items
	Log           []LogEntry     `json:"log"`
	Exit          *Exit          `json:"exit,omitempty"` // set once the run has ended
}

// threadLedger is a thread card's own history (§7.3): the other, already
// arrived and opened messages sharing thread, oldest first, at most 3. An
// unopened message never contributes a line, the same redaction §13's "Left
// out" applies everywhere else.
func (r *Run) threadLedger(thread string, excludeIdx int) []string {
	if thread == "" {
		return nil
	}
	type entry struct {
		at   int64
		line string
	}
	var entries []entry
	for i, m := range r.Inbox {
		if i == excludeIdx || m.Thread != thread || !m.Opened || m.At > r.CurrentMin {
			continue
		}
		label := m.Subject
		if label == "" {
			label = FirstHeadline(m.Text)
		}
		if label == "" {
			continue
		}
		when := r.Weekday(m.At).String()[:3] + " " + ClockString(m.At)
		entries = append(entries, entry{m.At, when + " · " + label})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].at < entries[j].at })
	if len(entries) > 3 {
		entries = entries[len(entries)-3:]
	}
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.line
	}
	return out
}

// npcDisplay resolves an NPC id to (name, relation), for a leak-safe view
// that never hands out the id itself, disposition or source.
func (r *Run) npcDisplay(id string) (string, string) {
	if n := r.findNPCByID(id); n != nil {
		return n.Name, n.Relation
	}
	return "", ""
}

// View projects the run into what the player may see. It is leak-safe: NPC
// disposition and source, ids, hidden message fields (source, template,
// ladder, rung, blocking, stress, ignore window) and any log source other
// than a plugin's own name never leave this method; an unopened message's
// subject, text and ask are blanked out too.
func (r *Run) View() PlayerView {
	v := PlayerView{
		RunID:         r.ID,
		Day:           r.CurrentDay,
		Status:        r.Status,
		Idea:          r.Player.Idea,
		Technical:     r.Player.Technical,
		PinnedMetrics: map[string]int{},
		Entity:        r.World.Entity,
		Users:         r.World.Users,
	}
	for _, n := range r.NPCs {
		n.Disposition = 0
		n.Source = ""
		n.Archetype = ""
		v.KnownNPCs = append(v.KnownNPCs, n)
	}
	for _, e := range r.Log {
		e.Source = playerSource(e.Source)
		v.Log = append(v.Log, e)
	}
	for _, m := range r.World.PinnedMetrics {
		if m == "money" {
			money := r.World.Money
			v.Money = &money
			continue
		}
		v.PinnedMetrics[m] = r.World.Metrics[m]
	}
	for i, m := range r.Inbox {
		if m.At > r.CurrentMin {
			continue // scheduled but not yet arrived (shouldn't happen; defence in depth)
		}
		from, relation := "", ""
		if m.From != "" {
			from, relation = r.npcDisplay(m.From)
		} else {
			from = m.Sender
		}
		mv := MessageView{
			ID: "t" + strconv.Itoa(i), Channel: m.Channel, From: from, Relation: relation,
			Thread: m.Thread, At: m.At, UntilMin: m.UntilMin, Grind: m.Grind, State: m.State,
		}
		if m.Opened {
			mv.Subject, mv.Text = m.Subject, m.Text
			if m.Ask != nil {
				mv.Ask = &AskView{Question: m.Ask.Question, WorkMin: m.Ask.WorkMin, DueAt: m.DueAt}
			}
			mv.Ledger = r.threadLedger(m.Thread, i)
		} else if m.Ask != nil && m.State == MsgUnread && (m.Channel == "call" || m.Channel == "walkin") && r.CurrentMin < m.expireAt() {
			// A ringing call or a visitor at the door (§4.3, §7.5's banners)
			// needs its Accept button's minutes right now — there is nothing
			// to "open" yet, it's live. Everything else — the question itself,
			// any due date — stays hidden the same way Subject and Text do
			// until it is picked up (§13's "Left out": "the ask of an
			// unopened message" and "a call's text before it is picked up";
			// finding: WorkMin is the only field the banner reads).
			mv.Ask = &AskView{WorkMin: m.Ask.WorkMin}
		}
		v.Inbox = append(v.Inbox, mv)
	}
	for _, ri := range r.Risks {
		if ri.Discovered {
			v.KnownRisks = append(v.KnownRisks, ri.Label)
		}
	}
	v.Exit = r.Exit
	return v
}

// playerSource keeps only a plugin's own name; "llm", "risk:<id>", "missed"
// and anything else that would name an internal source is dropped.
func playerSource(s string) string {
	if strings.HasPrefix(s, "plugin:") {
		return s
	}
	return ""
}

// Migrate upgrades a run saved before the minute clock (docs/GAME_SCREEN.md
// §10, "Old runs (dev data only)"; `data/` is never committed, and this run
// has no other users, so this is a courtesy for whoever has a run open on
// disk, not a production migration). raw is the exact bytes the ordinary
// json.Unmarshal into r already ran on: the fields this needs (the old
// resolved watch and day anchor) no longer exist on Run, so that unmarshal
// silently dropped them, and they can only be recovered from raw. A no-op on
// any run StartDate already dates, which every run NewRun creates does.
func (r *Run) Migrate(raw []byte) {
	var legacy struct {
		CurrentWatch int `json:"current_watch"`
		AnchorDay    int `json:"anchor_day"`
		Pending      []struct {
			DueDay   int `json:"due_day"`
			DueWatch int `json:"due_watch"`
		} `json:"pending"`
		Todos []struct {
			Day       int    `json:"day"`
			Text      string `json:"text"`
			Source    string `json:"source"`
			Done      bool   `json:"done"`
			Dismissed bool   `json:"dismissed"`
		} `json:"todos"`
	}
	_ = json.Unmarshal(raw, &legacy)

	// Old todos become paper messages (§10); a closed one keeps its closed
	// state instead of coming back as an open paper. Independent of the
	// watch-era guard below: a run saved by milestone 1 already has
	// StartDate (the minute clock existed then too) but still has a `todos`
	// array, since Inbox didn't exist yet. Gating this on StartDate skipped
	// the conversion for exactly those runs and lost every open todo on load
	// (finding, milestone 2 review); len(r.Inbox)==0 keeps it a no-op on any
	// run that already has messages of its own.
	if len(legacy.Todos) > 0 && len(r.Inbox) == 0 {
		for _, t := range legacy.Todos {
			state := MsgUnread
			switch {
			case t.Done:
				state = MsgAnswered
			case t.Dismissed:
				state = MsgLetGo
			}
			r.Inbox = append(r.Inbox, Message{Channel: "paper", Text: t.Text, Source: t.Source,
				At: int64(t.Day) * 1440, State: state, Opened: true, IgnoreAfterMin: DefaultTuning.PaperIgnoreAfterMin})
		}
	}

	// LastDawnDay is new; an older save unmarshals it as 0. Left alone, the
	// first direct clock jump (a talk, a check) after this upgrade would
	// replay every dawn from day 1 to today at once — every one of those
	// days already had its dawn the ordinary way, so there is nothing to
	// replay (finding, milestone 2 review).
	if r.LastDawnDay == 0 && r.CurrentDay > 0 {
		r.LastDawnDay = r.CurrentDay
	}

	// Chapters is new; a save from before it unmarshals it as nil, same
	// reasoning as LastDawnDay above (it must not be gated on the
	// watch-era-only guard below, or every run saved by milestones 1-2 would
	// load with an empty Storyline history forever).
	if len(r.Chapters) == 0 {
		r.Chapters = []ChapterMark{{Day: r.CurrentDay, Name: r.Chapter()}}
	}

	if r.StartDate != "" {
		return
	}
	r.StartDate = dateOfMs(r.StartedAt)
	r.Heat = "calm"
	// One tick short of the boundary the old watch count implies: landing
	// exactly on it (current_watch 3, the last watch before dawn) would put
	// CurrentMin exactly on the next day's dawn minute, and the catch-up
	// loop only runs dawn on the tick that *crosses into* a multiple of
	// 1440, not one that starts already sitting on it — skipping that day's
	// dawn entirely (finding). Landing one tick early lets the very next
	// catch-up step cross the boundary normally.
	r.CurrentMin = int64(r.CurrentDay)*1440 + 360*int64(legacy.CurrentWatch+1) - DefaultTuning.TickMinutes
	r.AnchorMin = int64(legacy.AnchorDay) * 1440
	r.Body = Body{Energy: 80}
	r.Job = Job{Status: "employed", From: 600, To: 1140}
	// PendingEvent used to carry DueDay/DueWatch; the plain Unmarshal into r
	// above silently dropped them (Run.Pending only knows DueMin today), so
	// every migrated pending event would otherwise read DueMin 0 and fire on
	// the very first tick after load instead of when it was actually due.
	for i := range r.Pending {
		if i < len(legacy.Pending) {
			r.Pending[i].DueMin = int64(legacy.Pending[i].DueDay)*1440 + 360*int64(legacy.Pending[i].DueWatch)
		}
	}
}

// dateOfMs is the calendar date (YYYY-MM-DD, UTC) of a wall-clock instant.
func dateOfMs(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2006-01-02")
}

// Rupees formats an amount with Indian digit grouping (##,##,###), no symbol.
func Rupees(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.FormatInt(n, 10)
	if len(s) > 3 {
		head, tail := s[:len(s)-3], s[len(s)-3:]
		var parts []string
		for len(head) > 2 {
			parts = append([]string{head[len(head)-2:]}, parts...)
			head = head[:len(head)-2]
		}
		if head != "" {
			parts = append([]string{head}, parts...)
		}
		s = strings.Join(parts, ",") + "," + tail
	}
	if neg {
		return "-" + s
	}
	return s
}
