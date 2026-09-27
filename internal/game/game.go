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

	// mu guards every load-modify-save the async API makes, and the acting,
	// dev and seen maps below.
	// ponytail: one lock for all runs; per-run locks if contention shows.
	mu     sync.Mutex
	acting map[string]*Acting
	dev    map[string]DevInfo
	// seen is each run's last GET poll (unix ms), in memory only
	// (docs/GAME_SCREEN.md §3.1 Presence). Any tick more than 60 real
	// seconds after it is an away tick; after a restart the map is empty, so
	// every tick is away until the next poll, exactly as specified.
	seen map[string]int64

	// content is the inbox's channel/message/ladder/archetype data (§11),
	// built once from KB and handed to every Run before it ticks; the engine
	// itself never reads content/ (CLAUDE.md rule 8).
	contentOnce sync.Once
	content     *engine.Content
}

// inboxContent is Run.Content for every loaded run: built once from KB (it
// never changes at runtime) and shared, not recomputed per request.
func (s *Service) inboxContent() *engine.Content {
	s.contentOnce.Do(func() { s.content = s.KB.InboxContent() })
	return s.content
}

// loadRun is Store.GetRun plus wiring the run for content-driven ticking
// (Run.Content is never persisted: docs/GAME_SCREEN.md §11).
func (s *Service) loadRun(ctx context.Context, runID string) (*store.RunRecord, error) {
	rec, err := s.Store.GetRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	rec.Run.Content = s.inboxContent()
	return rec, nil
}

// Acting is a move under way: recorded when Act starts, cleared when it
// lands. An entry with Err == "" means a move is in flight; a failed entry
// (Err != "") stays until the next Act so the client can restore the words.
// ponytail: in memory only; a restart loses the move and spends no energy
// (the draft lives in the browser's localStorage).
type Acting struct {
	Text    string
	About   string // the paper's public id ("t7"), or ""
	GiveMin int64  // the player's "Give it" choice; <= 0 = as long as it takes
	SinceMs int64
	Err     string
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
	ErrInFlight      = errors.New("thinking")
	ErrBusy          = errors.New("busy")
	ErrAsleep        = errors.New("asleep")
	ErrNoSuchPaper   = errors.New("no such paper")
	ErrPaperAttached = errors.New("that paper is attached to the move in flight")
	ErrStore         = errors.New("store failure")
	ErrAlreadyClosed = errors.New("already closed")
)

func (s *Service) ensureMaps() {
	if s.acting == nil {
		s.acting = map[string]*Acting{}
	}
	if s.dev == nil {
		s.dev = map[string]DevInfo{}
	}
	if s.seen == nil {
		s.seen = map[string]int64{}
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
// so both views share one lock and one save path — a run must never be
// mutated outside the service lock (docs/GAME_SCREEN.md §3.1) — then blocks
// until the move lands, since the classic template renders the result
// synchronously rather than polling. giveMin <= 0 means "as long as it takes".
func (s *Service) Turn(ctx context.Context, p *store.Player, cfg llm.Config, rec *store.RunRecord, action, about string, giveMin int64) (*TurnResult, error) {
	runID := rec.Run.ID
	if _, err := s.Act(ctx, p, cfg, runID, action, about, giveMin); err != nil {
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
	fresh, err := s.loadRun(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStore, err)
	}
	*rec = *fresh
	dev := s.DevFor(runID)
	return &TurnResult{Raw: dev.Raw, Result: engine.Result{Rejected: dev.Rejected}}, nil
}

// Refresh catches the clock up without taking an action (page load).
func (s *Service) Refresh(ctx context.Context, rec *store.RunRecord) ([]engine.DayReport, error) {
	s.mu.Lock()
	s.ensureMaps()
	s.mu.Unlock()
	reports := s.catchUp(ctx, rec)
	if len(reports) > 0 {
		if err := s.Store.PutRun(ctx, rec); err != nil {
			return nil, err
		}
	}
	return reports, nil
}

func (s *Service) catchUp(ctx context.Context, rec *store.RunRecord) []engine.DayReport {
	return s.catchUpSeen(ctx, rec, true)
}

// catchUpSeen is catchUp with control over whether this call itself counts
// as the player being at the screen (docs/GAME_SCREEN.md §3.1 Presence).
// resolveAct calls this with present=false: the model taking its time to
// answer is not a poll, and must not mark the player seen at the (possibly
// much later) moment the answer happens to land (finding).
func (s *Service) catchUpSeen(ctx context.Context, rec *store.RunRecord, present bool) []engine.DayReport {
	runID := rec.Run.ID
	now := s.now()
	reports := rec.Run.CatchUp(now, s.seen[runID])
	if present {
		s.seen[runID] = now
	}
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

// ---------- the async API (docs/GAME_SCREEN.md §8) ----------

// withLock loads runID under the service lock, catches it up (the world no
// longer holds while a move is under way: docs/GAME_SCREEN.md §3.1), runs
// fn, and saves only if fn returns nil.
func (s *Service) withLock(ctx context.Context, runID string, fn func(rec *store.RunRecord) error) (*store.RunRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureMaps()
	rec, err := s.loadRun(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStore, err)
	}
	s.catchUp(ctx, rec)
	if err := fn(rec); err != nil {
		return nil, err
	}
	if err := s.Store.PutRun(ctx, rec); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStore, err)
	}
	return rec, nil
}

// State catches runID up for GET /api/run/{id}. Unlike withLock's callers,
// it only saves when catch-up actually did something, so a bare poll does
// not rewrite the run every time.
func (s *Service) State(ctx context.Context, runID string) (*store.RunRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureMaps()
	rec, err := s.loadRun(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStore, err)
	}
	if reports := s.catchUp(ctx, rec); len(reports) > 0 {
		if err := s.Store.PutRun(ctx, rec); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrStore, err)
		}
	}
	return rec, nil
}

// Act starts a move: the caller gets the run back at once with an "acting"
// entry recorded, and the model runs in a goroutine while the clock keeps
// ticking (the world no longer holds for a move in flight: §3.1). giveMin is
// the player's "Give it" choice in minutes; <= 0 means "as long as it takes".
func (s *Service) Act(ctx context.Context, p *store.Player, cfg llm.Config, runID, text, about string, giveMin int64) (*store.RunRecord, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("say what you do")
	}
	if len([]rune(text)) > 2000 {
		return nil, errors.New("that's too long")
	}

	s.mu.Lock()
	s.ensureMaps()
	rec, err := s.loadRun(ctx, runID)
	if err != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: %v", ErrStore, err)
	}
	run := rec.Run
	reports := s.catchUp(ctx, rec)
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
	case run.Busy != nil:
		s.mu.Unlock()
		return nil, ErrBusy
	}
	now := run.CurrentMin
	if err := mapBodyErr(run.AutoWake(now)); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	aboutText := ""
	if about != "" {
		idx, ok := engine.MsgIndex(about)
		if !ok || idx < 0 || idx >= len(run.Inbox) {
			s.mu.Unlock()
			return nil, errors.New("that paper is not open")
		}
		m := run.Inbox[idx]
		if m.State != engine.MsgUnread && m.State != engine.MsgRead {
			s.mu.Unlock()
			return nil, errors.New("that paper is not open")
		}
		if m.State == engine.MsgUnread {
			// Reply… on a message the founder never actually opened must
			// still pay that app's own check: the open cost, its reminders
			// and its stress, exactly as tapping "open" first would
			// (finding, milestone 2 review) — the classic view offers
			// Reply… straight off an unread item.
			if _, err := run.Open(now, m.Channel); err != nil {
				s.mu.Unlock()
				return nil, mapBodyErr(err)
			}
			now = run.CurrentMin
		}
		aboutText = m.Text
		if aboutText == "" {
			aboutText = m.Subject
		}
		if aboutText == "" && m.Ask != nil {
			// A question-only ask (no subject or text, e.g. the flatmate's
			// "₹1800 by Sat?") would otherwise leave TAKING UP blank, so the
			// narrator has no idea which thread this reply is about
			// (finding, milestone 2 review).
			aboutText = m.Ask.Question
		}
		if m.Channel == "call" || m.Channel == "walkin" {
			// Reply… on a ringing call or visitor is a live conversation
			// under way: its ring window must not run out and hand it to
			// expireDue while the model still thinks (a slow model, or the
			// world simply ticking on while it's in flight, §3.1). Extend it
			// to cover the move's own promised budget, the same ceiling
			// applyMove itself clamps to; resolveAct closes it outright once
			// the move lands (finding).
			guard := giveMin
			if guard <= 0 || guard > engine.DefaultTuning.AsLongAsMinutes {
				guard = engine.DefaultTuning.AsLongAsMinutes
			}
			if until := now + guard; run.Inbox[idx].UntilMin < until {
				run.Inbox[idx].UntilMin = until
			}
		}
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
	move := run.BeginMove(now, giveMin)
	in := llm.TurnInput{Run: run, Action: text, Move: move, About: aboutText,
		SinceLast: since, Extra: extra, Chapter: run.Chapter()}

	// Record a provisional Busy right away, not just the acting entry: the
	// world does not hold while the model thinks, so without this a Work or
	// Sleep taken in that window lands and is then silently overwritten (or
	// worse, an idle tick crashes the founder) once the real move applies
	// (finding). Drain 0: no energy is spent for merely waiting.
	// resolveAct's applyMove replaces this with the landed move's own Busy;
	// a failed call clears it instead.
	run.Busy = &engine.Busy{Kind: "move", Text: text, About: aboutText, StartMin: now, UntilMin: now}

	s.acting[runID] = &Acting{Text: text, About: about, GiveMin: giveMin, SinceMs: s.now()}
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
// under the lock. No energy is spent, and the run is left untouched, if the
// model call fails. There is no day guard any more: the world does not hold
// for a move in flight, so it may land on a later day than it started, or
// even past midnight (§3.4).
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
		// The provisional Busy Act recorded must not outlive a failed call:
		// no energy was spent, so the founder must not stay occupied either.
		if rec, gerr := s.Store.GetRun(ctx, runID); gerr == nil {
			rec.Run.Busy = nil
			_ = s.Store.PutRun(ctx, rec)
		}
		return
	}
	rec, gerr := s.loadRun(ctx, runID)
	if gerr != nil {
		a.Err = gerr.Error()
		return
	}
	run := rec.Run
	prop.Action = in.Action
	prop.About = in.About // resolved paper text, not its id
	prop.M, prop.S, prop.GiveMin, prop.StartMin = in.Move.M, in.Move.S, in.Move.GiveMin, in.Move.StartMin
	prop.AboutIdx = -1
	aboutIdx, aboutOK := -1, false
	if about != "" {
		if idx, ok := engine.MsgIndex(about); ok && idx < len(run.Inbox) {
			aboutIdx, aboutOK = idx, true
			prop.AboutIdx = idx
		}
	}
	res := run.Apply(prop, engine.Source{Kind: "llm"})
	if aboutOK {
		switch {
		case run.Inbox[aboutIdx].Channel == "call" || run.Inbox[aboutIdx].Channel == "walkin":
			// A call or a visitor already carries its own conversation — the
			// Reply… was that conversation, not a note left for someone to
			// read later. TouchMessage only bumps the ignore clock, which
			// left it "read" but still open; its ring window (Act extended
			// it to cover the move in flight) would then run past its
			// expiry the moment that guard let go and the founder would
			// find the talk they'd just had recorded as a missed call
			// (finding).
			_ = run.CloseMessage(aboutIdx) // already closed via todo_close is fine
		case run.Inbox[aboutIdx].Ask != nil:
			// A reply to an ask (Settle, above, may have just closed it)
			// resets the ignore clock rather than auto-closing (§4.4: "the
			// ask stays open").
			run.TouchMessage(aboutIdx)
		default:
			// A plain paper taken up closes the way it always has.
			_ = run.CloseMessage(aboutIdx) // already closed via todo_close is fine
		}
	}
	if len(res.Rejected) > 0 {
		log.Printf("run %s: rejected from model: %+v", runID, res.Rejected)
	}
	s.learn(ctx, p, run)
	payload, _ := json.Marshal(plugin.TurnPayload{Action: in.Action, Narration: res.Narration, Minutes: res.Minutes})
	s.fanOutHook(ctx, rec, plugin.HookTurnResolved, payload)
	// present=false: the model answering is not the player polling, however
	// long it took (finding).
	s.catchUpSeen(ctx, rec, false)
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

// Look is the player deliberately checking the bank: a "check", 3 minutes,
// no model call, allowed even mid-move (§3.4: opening an app is one of the
// things allowed while busy or while the model is still thinking).
func (s *Service) Look(ctx context.Context, runID string) (*store.RunRecord, error) {
	return s.withLock(ctx, runID, func(rec *store.RunRecord) error {
		if rec.Run.Status != "active" {
			return ErrEnded
		}
		if rec.Run.PausedAtMs != 0 {
			return ErrPaused
		}
		if _, err := rec.Run.Look(rec.Run.CurrentMin); err != nil {
			if errors.Is(err, engine.ErrAsleep) {
				return ErrAsleep
			}
			return err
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
		idx, ok := engine.MsgIndex(id)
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

// Open is the player checking an app (§3.3, §7.3): a check, at its channel's
// own cost, no model call, allowed even mid-move. It marks every arrived
// message in that channel read — the redaction in engine.Run.View() lifts
// once a message has been opened — and rolls the doomscroll check on a feed
// channel.
func (s *Service) Open(ctx context.Context, runID, channel string) (*store.RunRecord, error) {
	return s.withLock(ctx, runID, func(rec *store.RunRecord) error {
		if rec.Run.Status != "active" {
			return ErrEnded
		}
		if rec.Run.PausedAtMs != 0 {
			return ErrPaused
		}
		_, err := rec.Run.Open(rec.Run.CurrentMin, channel)
		return mapBodyErr(err)
	})
}

// Answer is Accept or Decline on inbox message id (§4.4): a tap or the ask's
// own talk time, no model call, rolled and applied at once. Allowed even
// mid-move (§3.4), the same as LetGo and Coffee.
func (s *Service) Answer(ctx context.Context, runID, id, choice string) (*store.RunRecord, error) {
	return s.withLock(ctx, runID, func(rec *store.RunRecord) error {
		if rec.Run.Status != "active" {
			return ErrEnded
		}
		if rec.Run.PausedAtMs != 0 {
			return ErrPaused
		}
		idx, ok := engine.MsgIndex(id)
		if !ok {
			return ErrNoSuchPaper
		}
		if a, ok := s.acting[runID]; ok && a.Err == "" && a.About == id {
			return ErrPaperAttached
		}
		_, err := rec.Run.AnswerAsk(rec.Run.CurrentMin, idx, choice)
		if err != nil && strings.Contains(err.Error(), "no such message") {
			return ErrNoSuchPaper
		}
		return mapBodyErr(err)
	})
}

// Board is the whiteboard (§7.4): the player's own list, kept in
// store.RunRecord beside plugin state. add/edit/tick/untick/move/remove/wipe
// write RunRecord.Board only — no time passes, no model is called, and
// engine.Run is never touched.
func (s *Service) Board(ctx context.Context, runID string, op, id, text, src, to string) (*store.RunRecord, error) {
	return s.withLock(ctx, runID, func(rec *store.RunRecord) error {
		return applyBoardOp(rec, op, id, text, src, to)
	})
}

// Work starts a work session (§3.4): no model call, exactly the given
// length, occupying (busy) the founder for it. Milestone 1 has no
// Product/Phases yet, so this is a generic block; the phase id §13's `work`
// route lists is added in milestone 4.
func (s *Service) Work(ctx context.Context, runID string, minutes int64) (*store.RunRecord, error) {
	return s.withLock(ctx, runID, func(rec *store.RunRecord) error {
		if rec.Run.Status != "active" {
			return ErrEnded
		}
		if rec.Run.PausedAtMs != 0 {
			return ErrPaused
		}
		return mapBodyErr(rec.Run.Work(rec.Run.CurrentMin, minutes))
	})
}

// Coffee is a cup: 10 minutes, allowed even while busy (§3.5).
func (s *Service) Coffee(ctx context.Context, runID string) (*store.RunRecord, error) {
	return s.withLock(ctx, runID, func(rec *store.RunRecord) error {
		if rec.Run.Status != "active" {
			return ErrEnded
		}
		if rec.Run.PausedAtMs != 0 {
			return ErrPaused
		}
		_, err := rec.Run.Coffee(rec.Run.CurrentMin)
		return mapBodyErr(err)
	})
}

// Sleep puts the founder down until untilMin (an absolute in-game minute the
// web layer has already worked out from a wall-clock wake time; §3.5).
func (s *Service) Sleep(ctx context.Context, runID string, untilMin int64) (*store.RunRecord, error) {
	return s.withLock(ctx, runID, func(rec *store.RunRecord) error {
		if rec.Run.Status != "active" {
			return ErrEnded
		}
		if rec.Run.PausedAtMs != 0 {
			return ErrPaused
		}
		return mapBodyErr(rec.Run.Sleep(rec.Run.CurrentMin, untilMin))
	})
}

// SleepUntilClock puts the founder down until the next occurrence of
// minuteOfDay (0..1439, midnight-based), resolved against the run's current
// minute after catch-up has landed, not a stale read taken before it (a
// native time input only ever gives a clock time, not an absolute in-game
// minute; finding).
func (s *Service) SleepUntilClock(ctx context.Context, runID string, minuteOfDay int64) (*store.RunRecord, error) {
	return s.withLock(ctx, runID, func(rec *store.RunRecord) error {
		if rec.Run.Status != "active" {
			return ErrEnded
		}
		if rec.Run.PausedAtMs != 0 {
			return ErrPaused
		}
		now := rec.Run.CurrentMin
		delta := minuteOfDay - engine.MinuteOfDay(now)
		if delta <= 0 {
			delta += 1440
		}
		return mapBodyErr(rec.Run.Sleep(now, now+delta))
	})
}

// WakeUp is "Get up": ends sleep early, refused during a crash's first 240
// minutes (§3.5).
func (s *Service) WakeUp(ctx context.Context, runID string) (*store.RunRecord, error) {
	return s.withLock(ctx, runID, func(rec *store.RunRecord) error {
		if rec.Run.Status != "active" {
			return ErrEnded
		}
		return mapBodyErr(rec.Run.WakeUp(rec.Run.CurrentMin))
	})
}

// mapBodyErr translates the engine's body sentinels to the game package's
// own (which the web layer's status-code table keys off), and passes
// anything else (a bad duration, say) through as an ordinary 400.
func mapBodyErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, engine.ErrBusy):
		return ErrBusy
	case errors.Is(err, engine.ErrAsleep):
		return ErrAsleep
	case errors.Is(err, engine.ErrAlreadyClosed):
		return ErrAlreadyClosed
	default:
		return err
	}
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
	rec, err := s.loadRun(ctx, runID)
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
