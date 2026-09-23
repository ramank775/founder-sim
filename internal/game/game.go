// Package game orchestrates one player action end to end: catch the clock
// up, ask the narrator, validate and apply, fan out to plugins, persist.
// The web layer calls this; nothing here knows about HTTP.
package game

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/ramank775/founder-sim/engine"
	"github.com/ramank775/founder-sim/internal/llm"
	"github.com/ramank775/founder-sim/internal/store"
	"github.com/ramank775/founder-sim/kb"
	"github.com/ramank775/founder-sim/plugin"
)

type Service struct {
	Store   store.Store
	KB      *kb.Base
	Plugins *plugin.Registry
	// NewClient builds a model client for a player. Lets main swap in the
	// fake for development.
	NewClient func(cfg llm.Config) llm.Client
	Now       func() int64 // unix ms; injectable for tests

	// mu guards every load-modify-save the async API makes, and the acting
	// and dev maps below.
	// ponytail: one lock for all runs; per-run locks if contention shows.
	mu     sync.Mutex
	acting map[string]*Acting
	dev    map[string]DevInfo
}

// Acting is a move under way: recorded when Act starts, cleared when it
// lands. An entry with Err == "" means a move is in flight; a failed entry
// (Err != "") stays until the next Act so the client can restore the words.
// ponytail: in memory only; a restart loses the move and spends no watch
// (the draft lives in the browser's localStorage).
type Acting struct {
	Text     string
	About    string // the paper's public id ("t7"), or ""
	Watch    int
	Day      int // run.CurrentDay when the move started; guards against landing on the wrong day
	Budget   int // the most watches this move may take (already clamped to what's left in the day)
	SinceMs  int64
	EndsAtMs int64
	Err      string
}

// DevInfo is the last raw model output and rejections for a run, kept in
// memory for the dev panel.
type DevInfo struct {
	Raw      string
	Rejected []engine.Rejection
}

// Sentinel errors the web layer maps to specific HTTP statuses.
var (
	ErrEnded         = errors.New("this run has ended")
	ErrPaused        = errors.New("paused")
	ErrNotPaused     = errors.New("not paused")
	ErrInFlight      = errors.New("a move is in flight")
	ErrNoFreeWatch   = errors.New("no free watch")
	ErrNoSuchPaper   = errors.New("no such paper")
	ErrPaperAttached = errors.New("that paper is attached to the move in flight")
	ErrStore         = errors.New("store failure")
)

func (s *Service) ensureMaps() {
	if s.acting == nil {
		s.acting = map[string]*Acting{}
	}
	if s.dev == nil {
		s.dev = map[string]DevInfo{}
	}
}

func (s *Service) inFlight(runID string) bool {
	a, ok := s.acting[runID]
	return ok && a.Err == ""
}

// ActingFor returns a copy of runID's in-flight (or last-failed) move, or nil
// when idle.
func (s *Service) ActingFor(runID string) *Acting {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.acting[runID]
	if !ok {
		return nil
	}
	cp := *a
	return &cp
}

// DevFor returns the last raw model output and rejections recorded for runID.
func (s *Service) DevFor(runID string) DevInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dev[runID]
}

// NowMs is the service's clock, exported so the web layer can stamp the
// clock block of the JSON state with the same "now" everything else used.
func (s *Service) NowMs() int64 { return s.now() }

func nowMs() int64 { return time.Now().UnixMilli() }

func (s *Service) now() int64 {
	if s.Now != nil {
		return s.Now()
	}
	return nowMs()
}

func randomSeed() int64 {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return int64(binary.LittleEndian.Uint64(b[:]) >> 1)
}

// StartInput is the session-start questionnaire.
type StartInput struct {
	JobDescription string
	Idea           string
	Age            int
	MaritalStatus  string
	Kids           string
	Savings        int64
	Obligations    []engine.Obligation
	Technical      bool
	TimeScaleMs    int64    // 0 = default (1 day = 1 hour)
	Plugins        []string // enabled plugin names, opt-in
}

// Start creates a run: classify the idea, generate the hidden checklist,
// pre-tick what this player learned in earlier runs.
func (s *Service) Start(ctx context.Context, p *store.Player, cfg llm.Config, in StartInput) (*store.RunRecord, error) {
	if strings.TrimSpace(in.Idea) == "" {
		return nil, errors.New("describe the idea first")
	}
	n := &llm.Narrator{C: s.NewClient(cfg), KB: s.KB}
	seg, err := n.Classify(ctx, in.Idea, in.JobDescription)
	if err != nil && seg == "" {
		return nil, fmt.Errorf("could not classify the idea: %w", err)
	}
	player := engine.Player{
		JobDescription: in.JobDescription, Idea: in.Idea, Age: in.Age, MaritalStatus: in.MaritalStatus,
		Kids: in.Kids, Savings: in.Savings, MonthlyObligations: in.Obligations, Technical: in.Technical, Segment: seg,
	}
	run := engine.NewRun(store.NewRunID(), randomSeed(), s.now(), player)
	if in.TimeScaleMs > 0 {
		run.TimeScaleMs = in.TimeScaleMs
	}
	run.Risks = s.KB.RisksFor(seg)
	// Cross-run learning, faked: items met before start discovered (the
	// player knows they exist), not ticked (they still have to do them).
	for i := range run.Risks {
		for _, l := range p.Learned {
			if l == run.Risks[i].ID {
				run.Risks[i].Discovered = true
			}
		}
	}
	for _, name := range in.Plugins {
		if _, _, ok := s.Plugins.Get(name); ok {
			run.Plugins = append(run.Plugins, name)
		}
	}
	run.Log = append(run.Log, engine.LogEntry{Day: 0, Kind: "system",
		Text: "Day 0. You still have a job. Nobody knows about the idea yet except you."})

	rec := &store.RunRecord{PlayerID: p.ID, Run: run, PluginState: map[string]map[string][]byte{}}
	s.fanOutHook(ctx, rec, plugin.HookRunStarted, nil)
	if err := s.Store.PutRun(ctx, rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// TurnResult is what the web layer renders after an action.
type TurnResult struct {
	Narration string
	Result    engine.Result
	Reports   []engine.DayReport
	Raw       string // raw model output, for the dev panel
}

// Turn runs one free-text action for the classic view. It delegates to Act
// so both views share one lock, one watch rule (StartWatch(WatchAt(now)))
// and one save path — a run must never be mutated outside the service lock
// (docs/GAME_SCREEN.md §8) — then blocks until the move lands, since the
// classic template renders the result synchronously rather than polling.
func (s *Service) Turn(ctx context.Context, p *store.Player, cfg llm.Config, rec *store.RunRecord, action string) (*TurnResult, error) {
	runID := rec.Run.ID
	if _, err := s.Act(ctx, p, cfg, runID, action, "", 0); err != nil {
		return nil, err
	}
	for {
		a := s.ActingFor(runID)
		if a == nil {
			break
		}
		if a.Err != "" {
			return nil, errors.New(a.Err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
	fresh, err := s.Store.GetRun(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStore, err)
	}
	*rec = *fresh
	dev := s.DevFor(runID)
	return &TurnResult{Raw: dev.Raw, Result: engine.Result{Rejected: dev.Rejected}}, nil
}

// Refresh catches the clock up without taking an action (page load).
func (s *Service) Refresh(ctx context.Context, rec *store.RunRecord) ([]engine.DayReport, error) {
	reports := s.catchUp(ctx, rec)
	if len(reports) > 0 {
		if err := s.Store.PutRun(ctx, rec); err != nil {
			return nil, err
		}
	}
	return reports, nil
}

func (s *Service) catchUp(ctx context.Context, rec *store.RunRecord) []engine.DayReport {
	reports := rec.Run.CatchUp(s.now())
	for _, rep := range reports {
		// Only a report that actually crossed into a new day fans out
		// day_advanced (plugin.go: "once per resolved day"); a report from a
		// CatchUp call that only walked a watch within the day already
		// current must not (finding).
		if rep.Dawned {
			payload, _ := json.Marshal(plugin.DayPayload{Day: rep.Day})
			s.fanOutHook(ctx, rec, plugin.HookDayAdvanced, payload)
		}
		for _, ev := range rep.Fired {
			pl, _ := json.Marshal(plugin.EventPayload{Source: pluginSource(ev.Source), Description: ev.Description})
			s.fanOutHook(ctx, rec, plugin.HookEventFired, pl)
		}
	}
	return reports
}

// pluginSource keeps only a plugin's own name for anything sent to a plugin
// listener; "llm", "risk:<id>" and other internal sources must not leak
// through a hook payload any more than through View() (engine.playerSource
// does the same filtering for what the player sees).
func pluginSource(s string) string {
	if strings.HasPrefix(s, "plugin:") {
		return s
	}
	return ""
}

// learn records discovered checklist items on the player profile. It reloads
// the player fresh rather than trusting p (which resolveAct may be holding
// from well before a slow model call returned): otherwise a settings change
// saved while the move was in flight would be silently overwritten.
func (s *Service) learn(ctx context.Context, p *store.Player, run *engine.Run) {
	var newlyLearned []string
	for _, ri := range run.Risks {
		if !ri.Discovered {
			continue
		}
		known := false
		for _, l := range p.Learned {
			if l == ri.ID {
				known = true
			}
		}
		if !known {
			newlyLearned = append(newlyLearned, ri.ID)
		}
	}
	if len(newlyLearned) == 0 {
		return
	}
	fresh, err := s.Store.GetPlayer(ctx, p.ID)
	if err != nil {
		log.Printf("learn: reload player: %v", err)
		fresh = p
	}
	changed := false
	for _, id := range newlyLearned {
		known := false
		for _, l := range fresh.Learned {
			if l == id {
				known = true
			}
		}
		if !known {
			fresh.Learned = append(fresh.Learned, id)
			changed = true
		}
	}
	if changed {
		if err := s.Store.PutPlayer(ctx, fresh); err != nil {
			log.Printf("learn: %v", err)
		}
	}
}

func chapterFor(run *engine.Run) string {
	switch {
	case run.World.Users > 0:
		return "zero_to_one"
	case run.World.Build.Phase > 0:
		return "building"
	default:
		return "ideation"
	}
}

// ---------- the async API (docs/GAME_SCREEN.md §8) ----------

// withLock loads runID under the service lock, catches up unless a move is
// in flight (the world holds while a move is under way), runs fn, and saves
// only if fn returns nil.
func (s *Service) withLock(ctx context.Context, runID string, fn func(rec *store.RunRecord) error) (*store.RunRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureMaps()
	rec, err := s.Store.GetRun(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStore, err)
	}
	if !s.inFlight(runID) {
		s.catchUp(ctx, rec)
	}
	if err := fn(rec); err != nil {
		return nil, err
	}
	if err := s.Store.PutRun(ctx, rec); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStore, err)
	}
	return rec, nil
}

// State catches runID up (unless a move is in flight) for GET /api/run/{id}.
// Unlike withLock's callers, it only saves when catch-up actually did
// something, so a bare poll does not rewrite the run every time.
func (s *Service) State(ctx context.Context, runID string) (*store.RunRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureMaps()
	rec, err := s.Store.GetRun(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStore, err)
	}
	if !s.inFlight(runID) {
		if reports := s.catchUp(ctx, rec); len(reports) > 0 {
			if err := s.Store.PutRun(ctx, rec); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrStore, err)
			}
		}
	}
	return rec, nil
}

// Act starts a move: the caller gets the run back at once with an "acting"
// entry recorded, and the model runs in a goroutine so the watch's fuse
// keeps burning while it works. watches is the player's "give it" choice:
// 0 = as long as it takes, else the most watches this move may take.
func (s *Service) Act(ctx context.Context, p *store.Player, cfg llm.Config, runID, text, about string, watches int) (*store.RunRecord, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("say what you do")
	}
	if len([]rune(text)) > 2000 {
		return nil, errors.New("that's too long")
	}
	if watches < 0 {
		return nil, errors.New("bad watches")
	}

	s.mu.Lock()
	s.ensureMaps()
	rec, err := s.Store.GetRun(ctx, runID)
	if err != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: %v", ErrStore, err)
	}
	run := rec.Run
	var reports []engine.DayReport
	if !s.inFlight(runID) {
		reports = s.catchUp(ctx, rec)
	}
	switch {
	case run.Status != "active":
		s.mu.Unlock()
		return nil, ErrEnded
	case run.PausedAtMs != 0:
		s.mu.Unlock()
		return nil, ErrPaused
	case s.inFlight(runID):
		s.mu.Unlock()
		return nil, ErrInFlight
	}
	now := s.now()
	watch := run.WatchAt(now)
	if run.NextFreeWatch() > watch {
		s.mu.Unlock()
		return nil, ErrNoFreeWatch
	}
	left := 4 - watch
	if watches > left {
		s.mu.Unlock()
		return nil, errors.New("bad watches")
	}
	budget := left
	if watches > 0 {
		budget = watches
	}
	aboutText := ""
	if about != "" {
		idx, ok := engine.TodoIndex(about)
		if !ok || idx < 0 || idx >= len(run.Todos) || run.Todos[idx].Done || run.Todos[idx].Dismissed {
			s.mu.Unlock()
			return nil, errors.New("that paper is not open")
		}
		aboutText = run.Todos[idx].Text
	}

	var since []engine.LogEntry
	for _, rep := range reports {
		for _, ev := range rep.Fired {
			since = append(since, engine.LogEntry{Day: rep.Day, Text: ev.Description})
		}
		for _, ri := range rep.Risks {
			since = append(since, engine.LogEntry{Day: rep.Day, Text: ri.Label + " surfaced"})
		}
	}
	extra := s.pluginContext(ctx, rec)
	in := llm.TurnInput{Run: run, Action: text, Watch: watch, WatchCap: budget, About: aboutText,
		SinceLast: since, Extra: extra, Chapter: chapterFor(run)}

	dayStart := run.NextDayAtMs(now) - run.TimeScaleMs
	endsAt := dayStart + int64(watch+1)*run.TimeScaleMs/4
	s.acting[runID] = &Acting{Text: text, About: about, Watch: watch, Day: run.CurrentDay, Budget: budget, SinceMs: now, EndsAtMs: endsAt}
	if err := s.Store.PutRun(ctx, rec); err != nil {
		delete(s.acting, runID)
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: %v", ErrStore, err)
	}
	s.mu.Unlock()

	go s.resolveAct(context.WithoutCancel(ctx), p, cfg, runID, about, in)
	return rec, nil
}

// resolveAct is Act's goroutine: it calls the model, then lands the move
// under the lock. No watch is charged, and the run is left untouched, if the
// model call fails.
func (s *Service) resolveAct(ctx context.Context, p *store.Player, cfg llm.Config, runID, about string, in llm.TurnInput) {
	n := &llm.Narrator{C: s.NewClient(cfg), KB: s.KB}
	prop, raw, err := n.Turn(ctx, in)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureMaps()
	a, ok := s.acting[runID]
	if !ok {
		return // Act's own record vanished; nothing sane to do
	}
	if err != nil {
		a.Err = err.Error()
		s.dev[runID] = DevInfo{Raw: raw}
		return
	}
	rec, gerr := s.Store.GetRun(ctx, runID)
	if gerr != nil {
		a.Err = gerr.Error()
		return
	}
	run := rec.Run
	// The world holds while a move is under way (docs/GAME_SCREEN.md §8): no
	// locked caller advances the day while inFlight is true. If it somehow
	// did anyway, landing on a day the move never played in would spend a
	// watch that isn't the one the player watched burn; refuse instead.
	if run.CurrentDay != a.Day {
		a.Err = "the day moved on while this move was under way"
		return
	}
	if serr := run.StartWatch(a.Watch); serr != nil {
		a.Err = serr.Error()
		return
	}
	if prop.SlotCost > a.Budget {
		prop.SlotCost = a.Budget
	}
	prop.Action = in.Action
	prop.About = in.About // resolved paper text, not its id
	res := run.Apply(prop, engine.Source{Kind: "llm"})
	if about != "" {
		if idx, ok := engine.TodoIndex(about); ok {
			_ = run.CloseTodo(idx) // already closed via todo_close is fine
		}
	}
	if len(res.Rejected) > 0 {
		log.Printf("run %s: rejected from model: %+v", runID, res.Rejected)
	}
	s.learn(ctx, p, run)
	payload, _ := json.Marshal(plugin.TurnPayload{Action: in.Action, Narration: res.Narration, SlotCost: res.SlotCost})
	s.fanOutHook(ctx, rec, plugin.HookTurnResolved, payload)
	s.catchUp(ctx, rec)
	if serr := s.Store.PutRun(ctx, rec); serr != nil {
		a.Err = serr.Error()
		return
	}
	s.dev[runID] = DevInfo{Raw: raw, Rejected: res.Rejected}
	delete(s.acting, runID)
}

// Pause freezes runID's clock. A move already under way still lands.
func (s *Service) Pause(ctx context.Context, runID string) (*store.RunRecord, error) {
	return s.withLock(ctx, runID, func(rec *store.RunRecord) error {
		if rec.Run.Status != "active" {
			return ErrEnded
		}
		if err := rec.Run.Pause(s.now()); err != nil {
			return ErrPaused
		}
		return nil
	})
}

// Resume unfreezes runID's clock, at the same day, watch and minute.
func (s *Service) Resume(ctx context.Context, runID string) (*store.RunRecord, error) {
	return s.withLock(ctx, runID, func(rec *store.RunRecord) error {
		if err := rec.Run.Resume(s.now()); err != nil {
			return ErrNotPaused
		}
		return nil
	})
}

// Look is the player deliberately checking the bank: a card in the current
// watch, stamped with the amount, no model call.
func (s *Service) Look(ctx context.Context, runID string) (*store.RunRecord, error) {
	return s.withLock(ctx, runID, func(rec *store.RunRecord) error {
		if rec.Run.Status != "active" {
			return ErrEnded
		}
		if s.inFlight(runID) {
			return ErrInFlight
		}
		if rec.Run.PausedAtMs != 0 {
			return ErrPaused
		}
		if _, err := rec.Run.Look(rec.Run.WatchAt(s.now())); err != nil {
			return ErrNoFreeWatch
		}
		return nil
	})
}

// LetGo lets paper id go: free, and the engine remembers it. It refuses the
// paper attached to the move in flight.
func (s *Service) LetGo(ctx context.Context, runID, id string) (*store.RunRecord, error) {
	return s.withLock(ctx, runID, func(rec *store.RunRecord) error {
		if rec.Run.Status != "active" {
			return ErrEnded
		}
		idx, ok := engine.TodoIndex(id)
		if !ok {
			return ErrNoSuchPaper
		}
		if a, ok := s.acting[runID]; ok && a.Err == "" && a.About == id {
			return ErrPaperAttached
		}
		if err := rec.Run.LetGo(idx); err != nil {
			return ErrNoSuchPaper
		}
		return nil
	})
}

// Pin toggles whether money or a metric shows live.
func (s *Service) Pin(ctx context.Context, runID, key string, pinned bool) (*store.RunRecord, error) {
	return s.withLock(ctx, runID, func(rec *store.RunRecord) error {
		op := "pin"
		if !pinned {
			op = "unpin"
		}
		rec.Run.Apply(engine.Proposal{Deltas: []engine.Delta{{Op: op, Key: key}}}, engine.Source{Kind: "engine"})
		return nil
	})
}

// ---------- plugins ----------

func (s *Service) pluginState(rec *store.RunRecord, name string) json.RawMessage {
	if m, ok := rec.PluginState[name]; ok {
		return m[""]
	}
	return nil
}

func (s *Service) setPluginState(rec *store.RunRecord, name string, st json.RawMessage) {
	if st == nil {
		return
	}
	if len(st) > plugin.MaxStateBytes {
		log.Printf("plugin %s: state too large (%d bytes), dropped", name, len(st))
		return
	}
	if rec.PluginState == nil {
		rec.PluginState = map[string]map[string][]byte{}
	}
	if rec.PluginState[name] == nil {
		rec.PluginState[name] = map[string][]byte{}
	}
	rec.PluginState[name][""] = st
}

// fanOutHook sends a hook to every plugin enabled for the run that
// subscribed to it, and applies whatever they propose under plugin rights.
func (s *Service) fanOutHook(ctx context.Context, rec *store.RunRecord, kind string, payload json.RawMessage) {
	view := rec.Run.View()
	for _, name := range rec.Run.Plugins {
		p, m, ok := s.Plugins.Get(name)
		if !ok || !m.Has(plugin.CapHooks) || !contains(m.Hooks, kind) {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, plugin.CallTimeout)
		res, err := p.OnHook(cctx, plugin.HookRequest{Kind: kind, View: view, Payload: payload, State: s.pluginState(rec, name)})
		cancel()
		if err != nil {
			log.Printf("plugin %s hook %s: %v", name, kind, err)
			continue
		}
		s.setPluginState(rec, name, res.State)
		if res.Proposal != nil {
			r := rec.Run.Apply(*res.Proposal, engine.Source{Kind: "plugin", Name: name})
			if len(r.Rejected) > 0 {
				log.Printf("plugin %s hook %s: rejected %+v", name, kind, r.Rejected)
			}
		}
	}
}

// pluginContext pre-runs argument-less LLM tools so the narrator sees
// their output. v1 shortcut: real tool-calling mid-turn comes later.
func (s *Service) pluginContext(ctx context.Context, rec *store.RunRecord) []string {
	var out []string
	view := rec.Run.View()
	for _, name := range rec.Run.Plugins {
		p, m, ok := s.Plugins.Get(name)
		if !ok || !m.Has(plugin.CapLLMTools) {
			continue
		}
		tools, err := p.LLMTools(ctx)
		if err != nil {
			continue
		}
		for _, t := range tools {
			if !argless(t.Schema) {
				continue
			}
			cctx, cancel := context.WithTimeout(ctx, plugin.CallTimeout)
			res, err := p.CallLLMTool(cctx, plugin.LLMToolRequest{Tool: t.Name, Args: json.RawMessage(`{}`), View: view, State: s.pluginState(rec, name)})
			cancel()
			if err != nil {
				continue
			}
			s.setPluginState(rec, name, res.State)
			out = append(out, fmt.Sprintf("PLUGIN %s/%s (%s):\n%s", name, t.Name, t.Description, res.Result))
		}
	}
	return out
}

func argless(schema json.RawMessage) bool {
	var s struct {
		Required   []string       `json:"required"`
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(schema, &s); err != nil {
		return false
	}
	return len(s.Required) == 0
}

// InvokeTool is the player using a plugin's tool. Tools are free at any
// time, including while paused or with a move under way; it still locks,
// loads and catches up (unless a move is in flight) like every other
// service method, so it never races Act's own load-modify-save.
func (s *Service) InvokeTool(ctx context.Context, runID, name, tool, input string) (*plugin.InvokeResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureMaps()
	rec, err := s.Store.GetRun(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStore, err)
	}
	if !s.inFlight(runID) {
		s.catchUp(ctx, rec)
	}
	if !contains(rec.Run.Plugins, name) {
		return nil, plugin.ErrNoSuchTool
	}
	p, m, ok := s.Plugins.Get(name)
	if !ok || !m.Has(plugin.CapTools) {
		return nil, plugin.ErrNoSuchTool
	}
	cctx, cancel := context.WithTimeout(ctx, plugin.CallTimeout)
	defer cancel()
	res, err := p.Invoke(cctx, plugin.InvokeRequest{Tool: tool, Input: input, View: rec.Run.View(), State: s.pluginState(rec, name)})
	if err != nil {
		return nil, err
	}
	s.setPluginState(rec, name, res.State)
	if res.Proposal != nil {
		r := rec.Run.Apply(*res.Proposal, engine.Source{Kind: "plugin", Name: name})
		if len(r.Rejected) > 0 {
			log.Printf("plugin %s tool %s: rejected %+v", name, tool, r.Rejected)
		}
	}
	if err := s.Store.PutRun(ctx, rec); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStore, err)
	}
	return &res, nil
}

// Exit ends the run on the founder's word. It refuses (ErrInFlight) while a
// move is under way, the same as Look: the player's last word should not
// race a move still landing.
func (s *Service) Exit(ctx context.Context, runID, kind, note string) (*store.RunRecord, error) {
	return s.withLock(ctx, runID, func(rec *store.RunRecord) error {
		if s.inFlight(runID) {
			return ErrInFlight
		}
		if rec.Run.Status != "active" {
			return ErrEnded
		}
		if err := rec.Run.PlayerExit(kind, note); err != nil {
			return err
		}
		s.fanOutHook(ctx, rec, plugin.HookRunExited, nil)
		return nil
	})
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}
