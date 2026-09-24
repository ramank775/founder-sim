// Package engine owns the hard state of a run. It is the single source of
// truth: money, time, obligations, cap table, NPCs, the hidden risk checklist
// and pending events. Nothing outside this package mutates state directly;
// the LLM and plugins *propose* Deltas, and Apply validates and rolls them.
package engine

import (
	"encoding/json"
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
}

// PendingEvent is something the engine has scheduled to surface at DueMin.
type PendingEvent struct {
	ID          string  `json:"id"`
	DueMin      int64   `json:"due_min"`
	Source      string  `json:"source"` // risk item id, npc id, plugin name, "llm"...
	Description string  `json:"description"`
	Probability float64 `json:"probability"` // chance it actually fires when due; 1 = certain
	Fired       bool    `json:"fired"`
}

// Todo is a player-visible item that came up. The engine surfaces up to ~10/day.
type Todo struct {
	ID        string `json:"id"`
	Day       int    `json:"day"`
	Text      string `json:"text"`
	Source    string `json:"source"`
	Done      bool   `json:"done"`
	Dismissed bool   `json:"dismissed"`
}

// MissedThing is something the player ignored. It persists in hidden state
// and resurfaces later as an event.
type MissedThing struct {
	Day        int    `json:"day"`
	What       string `json:"what"`
	Resurfaced bool   `json:"resurfaced"`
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

	Body Body  `json:"body"`
	Busy *Busy `json:"busy,omitempty"`
	Job  Job   `json:"job"`

	Player  Player         `json:"player"`
	World   World          `json:"world"`
	Risks   []RiskItem     `json:"risks"`
	NPCs    []NPC          `json:"npcs"`
	Pending []PendingEvent `json:"pending"`
	Todos   []Todo         `json:"todos"`
	Missed  []MissedThing  `json:"missed"`
	Log     []LogEntry     `json:"log"`
	RollSeq uint64         `json:"roll_seq"` // number of RNG draws so far; makes the RNG replayable
	Plugins []string       `json:"plugins"`  // plugins enabled for this run (opt-in per run)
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
	}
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
	Todos         []Todo         `json:"todos"`
	KnownRisks    []string       `json:"known_risks"` // labels of discovered checklist items
	Log           []LogEntry     `json:"log"`
	Exit          *Exit          `json:"exit,omitempty"` // set once the run has ended
}

// View projects the run into what the player may see. It is leak-safe: NPC
// disposition and source, the stored (risk-embedding) todo id, and any log
// or todo source other than a plugin's own name never leave this method.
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
	for i, t := range r.Todos {
		if t.Done || t.Dismissed {
			continue
		}
		t.ID = "t" + strconv.Itoa(i)
		t.Source = playerSource(t.Source)
		v.Todos = append(v.Todos, t)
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
	if r.StartDate != "" {
		return
	}
	var legacy struct {
		CurrentWatch int `json:"current_watch"`
		AnchorDay    int `json:"anchor_day"`
		Pending      []struct {
			DueDay   int `json:"due_day"`
			DueWatch int `json:"due_watch"`
		} `json:"pending"`
	}
	_ = json.Unmarshal(raw, &legacy)
	r.StartDate = dateOfMs(r.StartedAt)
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
