// Package kb loads the knowledge base: the facts, hidden-checklist items,
// friction templates, NPC archetypes and scenario cards that ground the
// narrator. The engine is easy; this is the moat.
//
// Content lives OUTSIDE the binary, in a directory of JSON Lines files
// (see content/README.md), so story and research can change without
// rebuilding or redeploying the engine. The founder-sim-content tool
// validates a directory and compiles it into one dated Bundle; the server
// loads either a directory (development) or a bundle (production).
//
// Every record says whether it is real, invented or estimated, and when it
// was true. Invented is fine; unmarked is not.
package kb

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/ramank775/founder-sim/engine"
)

// Source is where a record came from.
type Source struct {
	URL       string `json:"url,omitempty"`
	Title     string `json:"title,omitempty"`
	Retrieved string `json:"retrieved,omitempty"` // YYYY-MM-DD
}

// Provenance values.
const (
	ProvReal      = "real"
	ProvInvented  = "invented"
	ProvEstimated = "estimated"
)

// Numbers carries the quantitative part of a fact, all optional.
type Numbers struct {
	CostINRMin *int64 `json:"cost_inr_min,omitempty"`
	CostINRMax *int64 `json:"cost_inr_max,omitempty"`
	DaysMin    *int   `json:"days_min,omitempty"`
	DaysMax    *int   `json:"days_max,omitempty"`
}

// Fact is one grounding statement (research plan §B4).
type Fact struct {
	ID         string   `json:"id"`
	Segment    []string `json:"segment,omitempty"` // empty = all
	Topic      string   `json:"topic"`             // gst, incorporation, payments, build_market, zero_to_one, life...
	Chapter    string   `json:"chapter,omitempty"` // ideation | building | zero_to_one | compliance
	Claim      string   `json:"claim"`
	Numbers    Numbers  `json:"numbers,omitempty"`
	Provenance string   `json:"provenance"`
	Sources    []Source `json:"sources,omitempty"`
	AsOf       string   `json:"as_of,omitempty"`
	Confidence string   `json:"confidence,omitempty"` // high | medium | low
	Wall       string   `json:"wall,omitempty"`       // real | imaginary | ""
	UsedBy     []string `json:"used_by,omitempty"`    // scene ids
	Tags       []string `json:"tags,omitempty"`
	Note       string   `json:"note,omitempty"` // provenance caveats for humans, never shown to the model
}

// Risk is a hidden-checklist template. The engine instantiates per run.
type Risk struct {
	ID                 string   `json:"id"`
	Segment            []string `json:"segment,omitempty"`
	Label              string   `json:"label"`
	BestCase           string   `json:"best_case"`
	WorstCase          string   `json:"worst_case"`
	TriggerProbPerWeek float64  `json:"trigger_prob_per_week"`
	Imaginary          bool     `json:"imaginary,omitempty"`
	AppliesWhen        string   `json:"applies_when,omitempty"`
	Provenance         string   `json:"provenance"`
	Sources            []Source `json:"sources,omitempty"`
	AsOf               string   `json:"as_of,omitempty"`
	Note               string   `json:"note,omitempty"`
}

// Friction is a "person behind the counter" event template (§B4).
type Friction struct {
	ID            string   `json:"id"`
	Process       string   `json:"process"` // company_name_approval, gst_registration, bank_account, gateway_kyc, agency...
	WhatHappens   string   `json:"what_happens"`
	DelayDays     Range    `json:"delay_days"`
	ExtraCostINR  Range    `json:"extra_cost_inr"`
	FrequencyHint string   `json:"frequency_hint"` // rare | occasional | common
	Provenance    string   `json:"provenance"`
	Sources       []Source `json:"sources,omitempty"`
	AsOf          string   `json:"as_of,omitempty"`
	Note          string   `json:"note,omitempty"`
}

type Range struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// Archetype seeds engine-generated characters. The fields below Sketch are
// docs/GAME_SCREEN.md §11's addition, for the inbox: when this person is
// reachable, what they're called, and how they escalate if ignored. All
// optional; a narrator-flavour archetype with none of them (most of the
// existing file) just never sends anything of its own.
type Archetype struct {
	ID         string `json:"id"`
	Relation   string `json:"relation"`
	Sketch     string `json:"sketch"`
	Provenance string `json:"provenance"`
	Name       string `json:"name,omitempty"`      // display name ("Amma"); "" = capitalized relation
	Active     [2]int `json:"active,omitempty"`    // hour range, e.g. [7,22]
	ReplyMin   [2]int `json:"reply_min,omitempty"` // minutes; the model's own reply may not land sooner than [0]
	Ladder     string `json:"ladder,omitempty"`    // an escalation ladder id, or "" for none
}

// Scene is a scenario card from the story bible: a situation the player
// may walk into, never a script. The narrator gets the eligible ones.
type Scene struct {
	ID           string   `json:"id"`
	Chapter      string   `json:"chapter"`
	Title        string   `json:"title"`
	Situation    string   `json:"situation"`
	Options      []string `json:"options,omitempty"`  // things a player might phrase; never shown to them
	Truth        string   `json:"truth,omitempty"`    // what's really going on
	Outcomes     []string `json:"outcomes,omitempty"` // outcome range the narrator may roll among
	Consequences []string `json:"delayed_consequences,omitempty"`
	Topics       []string `json:"kb_topics,omitempty"`
	Segment      []string `json:"segment,omitempty"`
	Source       string   `json:"source,omitempty"` // "raman:klixa" etc. — where the beat came from
}

// Channel is one messaging app the inbox uses (docs/GAME_SCREEN.md §4.2,
// §11): content, so a segment's weights and a channel's allowed relations can
// change without a rebuild.
type Channel struct {
	ID         string             `json:"id"`
	Label      string             `json:"label"`
	Weights    map[string]float64 `json:"weights,omitempty"` // segment -> weight; missing/0 = off
	OpenMin    int64              `json:"open_min"`
	Feed       bool               `json:"feed,omitempty"`
	Relations  []string           `json:"relations,omitempty"` // who may act/ask here; empty = unrestricted
	Provenance string             `json:"provenance"`
}

// MessageTemplate is one thing a person or office might send unprompted
// (docs/GAME_SCREEN.md §4.6's day's deal). Gates are the ones §4.6 names.
type MessageTemplate struct {
	ID               string   `json:"id"`
	Role             string   `json:"role,omitempty"`   // an archetype id; "" = a labelled sender
	Sender           string   `json:"sender,omitempty"` // the label when Role == ""
	Channel          string   `json:"channel"`
	Weight           float64  `json:"weight"`
	Technical        *bool    `json:"technical,omitempty"`
	Job              string   `json:"job,omitempty"` // employed|on_notice|resigned; "" = any
	HasUsers         *bool    `json:"has_users,omitempty"`
	MinDay           int      `json:"min_day,omitempty"`
	DispositionBelow *float64 `json:"disposition_below,omitempty"`

	Subject  string           `json:"subject,omitempty"`
	Text     string           `json:"text,omitempty"`
	Question string           `json:"question,omitempty"`
	Accept   []engine.Outcome `json:"accept,omitempty"`
	Decline  []engine.Outcome `json:"decline,omitempty"`
	WorkMin  int64            `json:"work_min,omitempty"`
	Blocking bool             `json:"blocking,omitempty"`
	Stress   int              `json:"stress,omitempty"`
	Grind    bool             `json:"grind,omitempty"`

	DueDays        int    `json:"due_days,omitempty"`
	DueAtMin       int64  `json:"due_at_min,omitempty"`
	OnExpire       string `json:"on_expire,omitempty"` // ""|"accept"|"decline"
	IgnoreAfterMin int64  `json:"ignore_after_min,omitempty"`
	Ladder         string `json:"ladder,omitempty"`
	Provenance     string `json:"provenance"`
}

// Ladder is an escalation schedule (docs/GAME_SCREEN.md §4.5).
type Ladder struct {
	ID         string       `json:"id"`
	Rungs      []LadderRung `json:"rungs"`
	Provenance string       `json:"provenance"`
}

type LadderRung struct {
	Channel  string           `json:"channel"`
	AfterMin int64            `json:"after_min"`
	Subject  string           `json:"subject,omitempty"`
	Text     string           `json:"text,omitempty"`
	Question string           `json:"question,omitempty"`
	Accept   []engine.Outcome `json:"accept,omitempty"`
	Decline  []engine.Outcome `json:"decline,omitempty"`
	WorkMin  int64            `json:"work_min,omitempty"`
	OnIgnore []engine.Delta   `json:"on_ignore,omitempty"`
}

// Line is a flavour string for a kind of moment (docs/GAME_SCREEN.md §11):
// "feed:{app}" for a doomscroll hit, "build"/"test"/"sleep" for later.
type Line struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Text       string `json:"text"`
	Provenance string `json:"provenance"`
}

// Alias expands a query term to knowledge-base topics and/or a friction
// process, so a paraphrase the content was never written with ("speak to an
// accountant") retrieves what the corresponding term would ("compliance",
// "tax"). Content, not code (CLAUDE.md rule 8): content/common/aliases.jsonl.
type Alias struct {
	Term    string   `json:"term"`
	Topics  []string `json:"topics,omitempty"`
	Process string   `json:"process,omitempty"`
}

// Manifest names and dates a content set.
type Manifest struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	AsOf    string `json:"as_of"`
}

// Bundle is a whole content set, as compiled by founder-sim-content.
type Bundle struct {
	Manifest   Manifest          `json:"manifest"`
	Facts      []Fact            `json:"facts"`
	Risks      []Risk            `json:"risks"`
	Friction   []Friction        `json:"friction"`
	Archetypes []Archetype       `json:"archetypes"`
	Scenes     []Scene           `json:"scenes"`
	Aliases    []Alias           `json:"aliases,omitempty"`
	Channels   []Channel         `json:"channels,omitempty"`
	Messages   []MessageTemplate `json:"messages,omitempty"`
	Ladders    []Ladder          `json:"ladders,omitempty"`
	Lines      []Line            `json:"lines,omitempty"`
	// Hash is over the sorted record ids and bodies; the server logs it so
	// you know which content a run was played against.
	Hash string `json:"hash"`
	// Index is reserved for a precomputed retrieval index (embeddings), not
	// computed by this build. The in-memory BM25 + link-graph index in
	// index.go covers retrieval for now; embeddings would earn their place
	// once the corpus outgrows what BM25+graph can rank (thousands of
	// records, or facts that paraphrase each other with no shared words at
	// all) or once a segment's chat endpoint exposes one to compute this
	// against — a player brings their own endpoint, which may have no
	// embeddings API, so the engine cannot assume one exists.
	Index json.RawMessage `json:"index,omitempty"`
}

// Base is what the engine queries. idx is the lazily-built retrieval index
// (BM25 + link graph, see index.go); built on first query, rebuilt if Merge
// adds content afterwards.
type Base struct {
	B Bundle

	idxMu sync.Mutex
	idx   *searchIndex
}

func (b *Base) index() *searchIndex {
	b.idxMu.Lock()
	defer b.idxMu.Unlock()
	if b.idx == nil {
		b.idx = buildIndex(&b.B)
	}
	return b.idx
}

// ---------- loading ----------

// Load reads a content directory or a compiled bundle (.json).
func Load(path string) (*Base, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		b, err := LoadDir(path)
		if err != nil {
			return nil, err
		}
		return &Base{B: *b}, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var b Bundle
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, fmt.Errorf("bundle %s: %w", path, err)
	}
	if errs := Validate(&b); len(errs) > 0 {
		return nil, fmt.Errorf("bundle %s: %d validation errors, first: %v", path, len(errs), errs[0])
	}
	return &Base{B: b}, nil
}

// LoadDir reads a content directory:
//
//	manifest.json
//	<segment>/<kind>.jsonl            e.g. common/facts.jsonl
//	<segment>/<kind>.<topic>.jsonl    e.g. common/facts.gst.jsonl (research agent output)
//
// where <kind> is facts, risks, friction, archetypes or scenes, and
// <segment> is b2b_saas, b2c, deep_tech, or "common" (all segments).
// A record's own "segment" field, if set, wins over the directory.
func LoadDir(dir string) (*Bundle, error) {
	b := &Bundle{}
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, fmt.Errorf("content: %w (a content directory needs manifest.json)", err)
	}
	if err := json.Unmarshal(raw, &b.Manifest); err != nil {
		return nil, fmt.Errorf("manifest.json: %w", err)
	}
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) != 2 {
			return fmt.Errorf("%s: content files live one directory deep (<segment>/<kind>.jsonl)", rel)
		}
		seg, kind := parts[0], strings.TrimSuffix(parts[1], ".jsonl")
		if i := strings.Index(kind, "."); i >= 0 {
			kind = kind[:i] // facts.gst.jsonl -> facts
		}
		var segs []string
		if seg != "common" {
			segs = []string{seg}
		}
		return readJSONL(path, kind, segs, b)
	})
	if err != nil {
		return nil, err
	}
	b.Hash = hashBundle(b)
	if errs := Validate(b); len(errs) > 0 {
		return nil, fmt.Errorf("content %s: %d validation errors, first: %v", dir, len(errs), errs[0])
	}
	return b, nil
}

func readJSONL(path, kind string, segs []string, b *Bundle) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	line := 0
	for sc.Scan() {
		line++
		raw := strings.TrimSpace(sc.Text())
		if raw == "" || strings.HasPrefix(raw, "//") || strings.HasPrefix(raw, "#") {
			continue
		}
		var err error
		switch kind {
		case "facts":
			var r Fact
			if err = json.Unmarshal([]byte(raw), &r); err == nil {
				if len(r.Segment) == 0 {
					r.Segment = segs
				}
				b.Facts = append(b.Facts, r)
			}
		case "risks":
			var r Risk
			if err = json.Unmarshal([]byte(raw), &r); err == nil {
				if len(r.Segment) == 0 {
					r.Segment = segs
				}
				b.Risks = append(b.Risks, r)
			}
		case "friction":
			var r Friction
			if err = json.Unmarshal([]byte(raw), &r); err == nil {
				b.Friction = append(b.Friction, r)
			}
		case "archetypes":
			var r Archetype
			if err = json.Unmarshal([]byte(raw), &r); err == nil {
				b.Archetypes = append(b.Archetypes, r)
			}
		case "scenes":
			var r Scene
			if err = json.Unmarshal([]byte(raw), &r); err == nil {
				if len(r.Segment) == 0 {
					r.Segment = segs
				}
				b.Scenes = append(b.Scenes, r)
			}
		case "aliases":
			var r Alias
			if err = json.Unmarshal([]byte(raw), &r); err == nil {
				b.Aliases = append(b.Aliases, r)
			}
		case "channels":
			var r Channel
			if err = json.Unmarshal([]byte(raw), &r); err == nil {
				b.Channels = append(b.Channels, r)
			}
		case "messages":
			var r MessageTemplate
			if err = json.Unmarshal([]byte(raw), &r); err == nil {
				b.Messages = append(b.Messages, r)
			}
		case "ladders":
			var r Ladder
			if err = json.Unmarshal([]byte(raw), &r); err == nil {
				b.Ladders = append(b.Ladders, r)
			}
		case "lines":
			var r Line
			if err = json.Unmarshal([]byte(raw), &r); err == nil {
				b.Lines = append(b.Lines, r)
			}
		default:
			return fmt.Errorf("%s: unknown record kind %q (want facts, risks, friction, archetypes, scenes, aliases, channels, messages, ladders, lines)", path, kind)
		}
		if err != nil {
			return fmt.Errorf("%s:%d: %w", path, line, err)
		}
	}
	return sc.Err()
}

func hashBundle(b *Bundle) string {
	h := sha256.New()
	enc := json.NewEncoder(h)
	_ = enc.Encode(b.Manifest)
	_ = enc.Encode(b.Facts)
	_ = enc.Encode(b.Risks)
	_ = enc.Encode(b.Friction)
	_ = enc.Encode(b.Archetypes)
	_ = enc.Encode(b.Scenes)
	_ = enc.Encode(b.Aliases)
	_ = enc.Encode(b.Channels)
	_ = enc.Encode(b.Messages)
	_ = enc.Encode(b.Ladders)
	_ = enc.Encode(b.Lines)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// Compile finalises a bundle read from a directory (hash, sorted order).
func Compile(b *Bundle) *Bundle {
	sort.Slice(b.Facts, func(i, j int) bool { return b.Facts[i].ID < b.Facts[j].ID })
	sort.Slice(b.Risks, func(i, j int) bool { return b.Risks[i].ID < b.Risks[j].ID })
	sort.Slice(b.Friction, func(i, j int) bool { return b.Friction[i].ID < b.Friction[j].ID })
	sort.Slice(b.Archetypes, func(i, j int) bool { return b.Archetypes[i].ID < b.Archetypes[j].ID })
	sort.Slice(b.Scenes, func(i, j int) bool { return b.Scenes[i].ID < b.Scenes[j].ID })
	sort.Slice(b.Aliases, func(i, j int) bool { return b.Aliases[i].Term < b.Aliases[j].Term })
	sort.Slice(b.Channels, func(i, j int) bool { return b.Channels[i].ID < b.Channels[j].ID })
	sort.Slice(b.Messages, func(i, j int) bool { return b.Messages[i].ID < b.Messages[j].ID })
	sort.Slice(b.Ladders, func(i, j int) bool { return b.Ladders[i].ID < b.Ladders[j].ID })
	sort.Slice(b.Lines, func(i, j int) bool { return b.Lines[i].ID < b.Lines[j].ID })
	b.Hash = hashBundle(b)
	return b
}

// ---------- validation ----------

var validProv = map[string]bool{ProvReal: true, ProvInvented: true, ProvEstimated: true}
var validGates = map[string]bool{"": true, "always": true, "unincorporated": true, "incorporated": true, "has_customers": true, "has_gstin": true, "agency_build": true}
var validSegments = map[string]bool{"b2b_saas": true, "b2c": true, "deep_tech": true}
var validChapters = map[string]bool{"": true, "ideation": true, "building": true, "zero_to_one": true, "compliance": true}

// Validate returns every problem in a bundle. Empty means publishable.
func Validate(b *Bundle) []error {
	var errs []error
	add := func(f string, a ...any) { errs = append(errs, fmt.Errorf(f, a...)) }
	if b.Manifest.Name == "" || b.Manifest.Version == "" || b.Manifest.AsOf == "" {
		add("manifest needs name, version and as_of")
	}
	ids := map[string]bool{}
	dup := func(kind, id string) {
		if id == "" {
			add("%s record with empty id", kind)
			return
		}
		if ids[kind+":"+id] {
			add("duplicate %s id %q", kind, id)
		}
		ids[kind+":"+id] = true
	}
	prov := func(kind, id, p string, srcs []Source) {
		if !validProv[p] {
			add("%s %s: provenance must be real|invented|estimated, got %q", kind, id, p)
		}
		if p == ProvReal && len(srcs) == 0 {
			add("%s %s: claims real but has no sources", kind, id)
		}
	}
	segs := func(kind, id string, ss []string) {
		for _, s := range ss {
			if !validSegments[s] {
				add("%s %s: unknown segment %q", kind, id, s)
			}
		}
	}
	for _, f := range b.Facts {
		dup("fact", f.ID)
		prov("fact", f.ID, f.Provenance, f.Sources)
		segs("fact", f.ID, f.Segment)
		if f.Claim == "" || f.Topic == "" {
			add("fact %s: needs topic and claim", f.ID)
		}
		if !validChapters[f.Chapter] {
			add("fact %s: unknown chapter %q", f.ID, f.Chapter)
		}
		if f.Wall != "" && f.Wall != "real" && f.Wall != "imaginary" {
			add("fact %s: wall must be real|imaginary", f.ID)
		}
	}
	for _, r := range b.Risks {
		dup("risk", r.ID)
		prov("risk", r.ID, r.Provenance, r.Sources)
		segs("risk", r.ID, r.Segment)
		if r.Label == "" || r.BestCase == "" || r.WorstCase == "" {
			add("risk %s: needs label, best_case, worst_case", r.ID)
		}
		if r.TriggerProbPerWeek <= 0 || r.TriggerProbPerWeek > 1 {
			add("risk %s: trigger_prob_per_week must be in (0,1]", r.ID)
		}
		if !validGates[r.AppliesWhen] {
			add("risk %s: unknown applies_when %q", r.ID, r.AppliesWhen)
		}
	}
	for _, f := range b.Friction {
		dup("friction", f.ID)
		prov("friction", f.ID, f.Provenance, f.Sources)
		if f.Process == "" || f.WhatHappens == "" {
			add("friction %s: needs process and what_happens", f.ID)
		}
		if f.DelayDays.Max < f.DelayDays.Min || f.ExtraCostINR.Max < f.ExtraCostINR.Min {
			add("friction %s: ranges must have min <= max", f.ID)
		}
	}
	for _, a := range b.Archetypes {
		dup("archetype", a.ID)
		if a.Relation == "" || a.Sketch == "" {
			add("archetype %s: needs relation and sketch", a.ID)
		}
	}
	sceneIDs := map[string]bool{}
	for _, s := range b.Scenes {
		dup("scene", s.ID)
		sceneIDs[s.ID] = true
		segs("scene", s.ID, s.Segment)
		if s.Situation == "" || s.Title == "" || !validChapters[s.Chapter] || s.Chapter == "" {
			add("scene %s: needs title, situation and a valid chapter", s.ID)
		}
	}
	for _, f := range b.Facts {
		for _, u := range f.UsedBy {
			if !sceneIDs[u] {
				add("fact %s: used_by references unknown scene %q", f.ID, u)
			}
		}
	}
	factTopics := map[string]bool{}
	for _, f := range b.Facts {
		factTopics[strings.ToLower(f.Topic)] = true
	}
	fricProcs := map[string]bool{}
	for _, f := range b.Friction {
		fricProcs[strings.ToLower(f.Process)] = true
	}
	for _, a := range b.Aliases {
		if a.Term == "" {
			add("alias record with empty term")
			continue
		}
		if len(a.Topics) == 0 && a.Process == "" {
			add("alias %q: needs at least one topic or a process", a.Term)
		}
		for _, t := range a.Topics {
			if !factTopics[strings.ToLower(t)] {
				add("alias %q: unknown topic %q", a.Term, t)
			}
		}
		if a.Process != "" && !fricProcs[strings.ToLower(a.Process)] {
			add("alias %q: unknown process %q", a.Term, a.Process)
		}
	}

	// The inbox (docs/GAME_SCREEN.md §11's validate additions).
	archetypes := map[string]Archetype{}
	for _, a := range b.Archetypes {
		archetypes[a.ID] = a
	}
	channels := map[string]Channel{}
	for _, c := range b.Channels {
		dup("channel", c.ID)
		prov("channel", c.ID, c.Provenance, nil)
		if c.Label == "" {
			add("channel %s: needs a label", c.ID)
		}
		channels[c.ID] = c
	}
	ladderIDs := map[string]bool{}
	askNeedsBothBranches := func(kind, id, question string, accept, decline []engine.Outcome) {
		if question != "" && (len(accept) == 0 || len(decline) == 0) {
			add("%s %s: a question needs both accept and decline", kind, id)
		}
	}
	// householdRelations mirrors §4.4's carve-out for who may ask a yes/no
	// question with no founder-state gate: "a household matter (family,
	// flatmate, landlord)".
	householdRelations := map[string]bool{"parent": true, "spouse": true, "flatmate": true, "landlord": true}
	for _, m := range b.Messages {
		dup("message", m.ID)
		prov("message", m.ID, m.Provenance, nil)
		if m.Channel == "" {
			add("message %s: needs a channel", m.ID)
		} else if len(channels) > 0 && channels[m.Channel].ID == "" {
			add("message %s: unknown channel %q", m.ID, m.Channel)
		}
		askNeedsBothBranches("message", m.ID, m.Question, m.Accept, m.Decline)
		if m.Role != "" {
			a, ok := archetypes[m.Role]
			if !ok {
				add("message %s: unknown role %q", m.ID, m.Role)
			} else if a.Active == [2]int{} && a.ReplyMin == [2]int{} && a.Ladder == "" && a.Name == "" {
				// InboxContent skips exactly this archetype shape ("a
				// narrator-flavour archetype with nothing for the inbox"),
				// so a message naming it as Role could never resolve to a
				// real sender — it would call every day with its own raw
				// role id as its name and no relation (finding, milestone 2
				// review: shipped with agency.checkin_call in this shape).
				add("message %s: role %q archetype has no inbox fields (active/reply_min/ladder/name), so it can never appear as a sender", m.ID, m.Role)
			}
			if ok && m.Question != "" {
				gated := m.Technical != nil || m.Job != "" || m.HasUsers != nil || m.MinDay > 0 || m.DispositionBelow != nil
				if !gated && !householdRelations[a.Relation] {
					add("message %s: an ask needs a founder-state gate or a household relation", m.ID)
				}
				if ch, ok := channels[m.Channel]; ok && len(ch.Relations) > 0 && !contains(ch.Relations, a.Relation) {
					add("message %s: channel %q doesn't reach relation %q", m.ID, m.Channel, a.Relation)
				}
			}
		}
		if m.Ladder != "" {
			// Deferred to the ladder-existence pass below, once every ladder
			// id has been collected.
		}
	}
	for _, l := range b.Ladders {
		dup("ladder", l.ID)
		prov("ladder", l.ID, l.Provenance, nil)
		ladderIDs[l.ID] = true
		if len(l.Rungs) == 0 {
			add("ladder %s: needs at least one rung", l.ID)
		}
		for i, rg := range l.Rungs {
			if rg.Channel == "" {
				add("ladder %s: rung %d needs a channel", l.ID, i)
			} else if len(channels) > 0 && channels[rg.Channel].ID == "" {
				add("ladder %s: rung %d has unknown channel %q", l.ID, i, rg.Channel)
			}
			askNeedsBothBranches("ladder", fmt.Sprintf("%s[%d]", l.ID, i), rg.Question, rg.Accept, rg.Decline)
		}
	}
	for _, m := range b.Messages {
		if m.Ladder != "" && !ladderIDs[m.Ladder] {
			add("message %s: unknown ladder %q", m.ID, m.Ladder)
		}
	}
	for _, ln := range b.Lines {
		dup("line", ln.ID)
		prov("line", ln.ID, ln.Provenance, nil)
		if ln.Kind == "" || ln.Text == "" {
			add("line %s: needs kind and text", ln.ID)
		}
	}
	return errs
}

func contains(xs []string, x string) bool {
	for _, s := range xs {
		if s == x {
			return true
		}
	}
	return false
}

// Merge adds another bundle's records (e.g. a plugin's content pack).
func (b *Base) Merge(o Bundle) {
	b.B.Facts = append(b.B.Facts, o.Facts...)
	b.B.Risks = append(b.B.Risks, o.Risks...)
	b.B.Friction = append(b.B.Friction, o.Friction...)
	b.B.Archetypes = append(b.B.Archetypes, o.Archetypes...)
	b.B.Scenes = append(b.B.Scenes, o.Scenes...)
	b.B.Aliases = append(b.B.Aliases, o.Aliases...)
	b.B.Channels = append(b.B.Channels, o.Channels...)
	b.B.Messages = append(b.B.Messages, o.Messages...)
	b.B.Ladders = append(b.B.Ladders, o.Ladders...)
	b.B.Lines = append(b.B.Lines, o.Lines...)
	// ponytail: drop-and-rebuild rather than an incremental index update;
	// Merge only runs at startup (plugin content packs) before any query,
	// so the rebuild's cost is paid once, not per request.
	b.idxMu.Lock()
	b.idx = nil
	b.idxMu.Unlock()
}

// ---------- queries ----------

func inSegment(segs []string, seg engine.Segment) bool {
	if len(segs) == 0 {
		return true
	}
	for _, s := range segs {
		if s == string(seg) {
			return true
		}
	}
	return false
}

// RisksFor instantiates the hidden checklist for a segment.
func (b *Base) RisksFor(seg engine.Segment) []engine.RiskItem {
	var out []engine.RiskItem
	for _, r := range b.B.Risks {
		if !inSegment(r.Segment, seg) {
			continue
		}
		out = append(out, engine.RiskItem{
			ID: r.ID, Label: r.Label, BestCase: r.BestCase, WorstCase: r.WorstCase,
			TriggerProbPerWeek: r.TriggerProbPerWeek, Imaginary: r.Imaginary, AppliesWhen: r.AppliesWhen,
		})
	}
	return out
}

// FactsFor ranks facts for a segment/chapter/topic-tags a caller already
// has in hand. FactsForQuery is the sibling for free text (the narrator's
// grounding); this one stays for a caller that starts from tags, not prose.
func (b *Base) FactsFor(seg engine.Segment, chapter string, tags []string, max int) []Fact {
	var out []Fact
	for _, f := range b.B.Facts {
		if inSegment(f.Segment, seg) {
			out = append(out, f)
		}
	}
	score := func(f Fact) int {
		s := 0
		if len(f.Segment) > 0 {
			s += 2 // segment-specific beats generic
		}
		if f.Chapter == chapter {
			s += 2
		}
		for _, t := range tags {
			if strings.EqualFold(t, f.Topic) {
				s += 3
			}
			for _, ft := range f.Tags {
				if strings.EqualFold(t, ft) {
					s++
				}
			}
		}
		return s
	}
	sort.SliceStable(out, func(i, j int) bool { return score(out[i]) > score(out[j]) })
	if max > 0 && len(out) > max {
		out = out[:max]
	}
	return out
}

// ScenesFor returns eligible scenario cards for a chapter, ranked by
// relevance to query (BM25 + graph, see index.go). An empty query leaves
// them in file order, so a caller with nothing to rank against still gets a
// stable, sensible list.
func (b *Base) ScenesFor(seg engine.Segment, chapter, query string, max int) []Scene {
	_, sceneScores, _ := b.index().scores(&b.B, query)
	type cand struct {
		i     int
		score float64
	}
	var out []cand
	for i, s := range b.B.Scenes {
		if s.Chapter == chapter && inSegment(s.Segment, seg) {
			out = append(out, cand{i, sceneScores[i]})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	if max > 0 && len(out) > max {
		out = out[:max]
	}
	res := make([]Scene, len(out))
	for j, c := range out {
		res[j] = b.B.Scenes[c.i]
	}
	return res
}

// FactsForQuery ranks facts by relevance to free text (typically the
// founder's action): BM25 over claim/topic/tags, an exact-topic boost from
// aliases.jsonl expansion, and a 1-hop graph boost from scenes and friction
// the same query matches, then the segment/chapter bonus FactsFor uses.
func (b *Base) FactsForQuery(seg engine.Segment, chapter, query string, max int) []Fact {
	factScores, _, _ := b.index().scores(&b.B, query)
	type cand struct {
		i     int
		score float64
	}
	var out []cand
	for i, f := range b.B.Facts {
		if !inSegment(f.Segment, seg) {
			continue
		}
		s := factScores[i]
		if len(f.Segment) > 0 {
			s += 2 // segment-specific beats generic, as FactsFor does
		}
		if f.Chapter == chapter {
			s += 2
		}
		out = append(out, cand{i, s})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	if max > 0 && len(out) > max {
		out = out[:max]
	}
	res := make([]Fact, len(out))
	for j, c := range out {
		res[j] = b.B.Facts[c.i]
	}
	return res
}

// ProcessesFor returns the friction processes a free-text query hints at,
// via aliases.jsonl (e.g. "current account" -> bank_account). Sorted and
// deduped, so it does not depend on alias file order.
func (b *Base) ProcessesFor(query string) []string {
	_, _, procs := b.index().expand(query)
	out := make([]string, 0, len(procs))
	for p := range procs {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// FrictionFor returns event templates for a government/agency process.
func (b *Base) FrictionFor(process string) []Friction {
	var out []Friction
	for _, f := range b.B.Friction {
		if strings.EqualFold(f.Process, process) {
			out = append(out, f)
		}
	}
	return out
}

// Archetypes returns all NPC archetypes.
func (b *Base) Archetypes() []Archetype { return b.B.Archetypes }

// InboxContent converts the loaded channels/messages/ladders/archetypes/lines
// into the plain-data shape the engine's inbox mechanics run on
// (docs/GAME_SCREEN.md §4, §11). The engine never reads content/ itself
// (CLAUDE.md rule 8); this is the one place that bridges the two, the same
// way RisksFor already does for the hidden checklist.
func (b *Base) InboxContent() *engine.Content {
	c := &engine.Content{
		Channels:   map[string]engine.ChannelDef{},
		Archetypes: map[string]engine.ArchetypeDef{},
		Ladders:    map[string]engine.LadderDef{},
		Lines:      map[string][]string{},
	}
	for _, ch := range b.B.Channels {
		weights := map[engine.Segment]float64{}
		for seg, w := range ch.Weights {
			weights[engine.Segment(seg)] = w
		}
		relations := map[string]bool{}
		for _, r := range ch.Relations {
			relations[r] = true
		}
		c.Channels[ch.ID] = engine.ChannelDef{ID: ch.ID, Weights: weights, OpenMin: ch.OpenMin, Feed: ch.Feed, Relations: relations}
	}
	for _, a := range b.B.Archetypes {
		if a.Active == [2]int{} && a.ReplyMin == [2]int{} && a.Ladder == "" && a.Name == "" {
			continue // a narrator-flavour archetype with nothing for the inbox
		}
		active := a.Active
		if active == [2]int{} {
			active = [2]int{7, 22}
		}
		reply := a.ReplyMin
		if reply == [2]int{} {
			reply = [2]int{20, 240}
		}
		c.Archetypes[a.ID] = engine.ArchetypeDef{ID: a.ID, Relation: a.Relation, Name: a.Name,
			ActiveFrom: int64(active[0]), ActiveTo: int64(active[1]),
			ReplyMinLo: int64(reply[0]), ReplyMinHi: int64(reply[1]), Ladder: a.Ladder}
	}
	for _, m := range b.B.Messages {
		c.Messages = append(c.Messages, engine.MessageTemplate{
			ID: m.ID, Role: m.Role, Sender: m.Sender, Channel: m.Channel, Weight: m.Weight,
			Technical: m.Technical, Job: m.Job, HasUsers: m.HasUsers, MinDay: m.MinDay, DispositionBelow: m.DispositionBelow,
			Subject: m.Subject, Text: m.Text, Question: m.Question, Accept: m.Accept, Decline: m.Decline,
			WorkMin: m.WorkMin, Blocking: m.Blocking, Stress: m.Stress, Grind: m.Grind,
			DueDays: m.DueDays, DueAtMin: m.DueAtMin, OnExpire: m.OnExpire, IgnoreAfterMin: m.IgnoreAfterMin, Ladder: m.Ladder,
		})
	}
	for _, l := range b.B.Ladders {
		var rungs []engine.LadderRung
		for _, rg := range l.Rungs {
			rungs = append(rungs, engine.LadderRung{Channel: rg.Channel, AfterMin: rg.AfterMin, Subject: rg.Subject,
				Text: rg.Text, Question: rg.Question, Accept: rg.Accept, Decline: rg.Decline, WorkMin: rg.WorkMin, OnIgnore: rg.OnIgnore})
		}
		c.Ladders[l.ID] = engine.LadderDef{ID: l.ID, Rungs: rungs}
	}
	for _, ln := range b.B.Lines {
		c.Lines[ln.Kind] = append(c.Lines[ln.Kind], ln.Text)
	}
	return c
}

// ErrEmpty is returned by callers that need at least some content.
var ErrEmpty = errors.New("knowledge base is empty")
