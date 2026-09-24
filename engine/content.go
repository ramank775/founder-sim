package engine

// Content is the template data the inbox needs: which channels exist, what
// people may say on their own (the day's deal), and how silence escalates
// (docs/GAME_SCREEN.md §4, §11). It is loaded from content/ by kb and handed
// to the engine at run time (Run.Content); the engine itself never reads
// content/ (CLAUDE.md rule 8) and never persists it (Run.Content is
// json:"-") — it is process-wide, not per-run state.
type Content struct {
	Channels   map[string]ChannelDef
	Archetypes map[string]ArchetypeDef // keyed by archetype/role id
	Messages   []MessageTemplate
	Ladders    map[string]LadderDef
	Lines      map[string][]string // kind -> lines, e.g. "feed:linkedin"
}

// ChannelDef is one app (docs/GAME_SCREEN.md §4.2, §7.3).
type ChannelDef struct {
	ID        string
	Weights   map[Segment]float64 // segment -> weight; missing/0 = off for that segment
	OpenMin   int64               // the check cost to open it
	Feed      bool                // LinkedIn/Instagram/X: doomscroll on open (§3.3)
	Relations map[string]bool     // relations allowed to act/ask on this channel; empty = unrestricted
}

// ArchetypeDef is the messaging-relevant part of an NPC archetype
// (docs/GAME_SCREEN.md §11's archetypes.jsonl additions): when they're
// reachable, how they nag, and what happens if they're ignored.
type ArchetypeDef struct {
	ID         string
	Relation   string
	Name       string // display name ("Amma"); "" = capitalized relation
	ActiveFrom int64  // hour, 0-23
	ActiveTo   int64  // hour, 0-23 (exclusive)
	ReplyMinLo int64  // minutes; the model's own reply may not land sooner
	ReplyMinHi int64
	Ladder     string // "" = no escalation ladder for this person
}

// MessageTemplate is one thing a person or office might send unprompted, as
// part of the day's deal (docs/GAME_SCREEN.md §4.6). Gates are deliberately
// simple (CLAUDE.md rule: no unrequested generality): the ones §4.6 actually
// names, nothing more.
type MessageTemplate struct {
	ID      string
	Role    string // archetype id ("" = a labelled sender, no NPC)
	Sender  string // label when Role == "" ("HDFC Bank")
	Channel string
	Weight  float64

	// Gates: all that are set must pass.
	Technical        *bool
	Job              string // employed|on_notice|resigned; "" = any
	HasUsers         *bool
	MinDay           int
	DispositionBelow *float64

	Subject  string
	Text     string
	Question string
	Accept   []Outcome
	Decline  []Outcome
	WorkMin  int64
	Blocking bool
	Stress   int
	Grind    bool

	DueDays        int    // the ask's stated deadline, days after arrival; 0 = none
	DueAtMin       int64  // minute-of-day for that deadline; default 18*60 (6pm)
	OnExpire       string // ""|"accept"|"decline": which branch rolls if ignored
	IgnoreAfterMin int64  // default DefaultTuning.DefaultIgnoreAfterMin
	Ladder         string // "" = no escalation
}

// LadderDef is an escalation schedule (docs/GAME_SCREEN.md §4.5): rungs fire
// in order as each prior one is ignored. The seed message that started the
// thread is not itself a rung (Message.Rung == -1 for it).
type LadderDef struct {
	ID    string
	Rungs []LadderRung
}

type LadderRung struct {
	Channel  string
	AfterMin int64 // minutes after the previous rung expired, halved if it was read
	Subject  string
	Text     string
	Question string
	Accept   []Outcome
	Decline  []Outcome
	WorkMin  int64
	OnIgnore []Delta // applied once, when this rung itself is ignored
}
