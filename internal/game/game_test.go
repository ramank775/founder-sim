package game

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ramank775/founder-sim/engine"
	"github.com/ramank775/founder-sim/internal/llm"
	"github.com/ramank775/founder-sim/internal/store"
	"github.com/ramank775/founder-sim/kb"
	"github.com/ramank775/founder-sim/plugin"
)

// gatedClient blocks Complete until release is closed, then answers like
// llm.Fake: used to hold a move open so a test can probe the window between
// Act and the move actually landing (finding).
type gatedClient struct {
	release chan struct{}
	fake    llm.Fake
}

func (g *gatedClient) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	select {
	case <-g.release:
	case <-ctx.Done():
		return llm.Response{}, ctx.Err()
	}
	return g.fake.Complete(ctx, req)
}

// errorClient always fails, for testing what resolveAct does on a model error.
type errorClient struct{}

func (errorClient) Complete(context.Context, llm.Request) (llm.Response, error) {
	return llm.Response{}, errors.New("no model configured")
}

// waitIdle blocks until runID has no move in flight.
func waitIdle(t *testing.T, s *Service, runID string) {
	t.Helper()
	for i := 0; ; i++ {
		if s.ActingFor(runID) == nil {
			return
		}
		if i > 2000 {
			t.Fatal("timed out waiting for the move to land")
		}
		time.Sleep(time.Millisecond)
	}
}

// waitFailed blocks until runID's in-flight move has failed.
func waitFailed(t *testing.T, s *Service, runID string) *Acting {
	t.Helper()
	for i := 0; ; i++ {
		if a := s.ActingFor(runID); a != nil && a.Err != "" {
			return a
		}
		if i > 2000 {
			t.Fatal("timed out waiting for the move to fail")
		}
		time.Sleep(time.Millisecond)
	}
}

// countingHookPlugin counts every day_advanced hook call it receives, to
// prove game.catchUp fans it out at most once per day actually crossed
// (docs/GAME_SCREEN.md §8, finding).
type countingHookPlugin struct {
	plugin.Base
	mu    sync.Mutex
	Count int
	Days  []int
}

func (p *countingHookPlugin) Manifest(context.Context) (plugin.Manifest, error) {
	return plugin.Manifest{Name: "counter", Version: "1", ProtocolVersion: plugin.ProtocolVersion,
		Capabilities: []string{plugin.CapHooks}, Hooks: []string{plugin.HookDayAdvanced}}, nil
}

func (p *countingHookPlugin) OnHook(_ context.Context, req plugin.HookRequest) (plugin.HookResponse, error) {
	if req.Kind != plugin.HookDayAdvanced {
		return plugin.HookResponse{}, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.Count++
	var day struct {
		Day int `json:"day"`
	}
	_ = json.Unmarshal(req.Payload, &day)
	p.Days = append(p.Days, day.Day)
	return plugin.HookResponse{}, nil
}

func newTestService(t *testing.T) (*Service, *store.RunRecord, *countingHookPlugin) {
	t.Helper()
	st, err := store.OpenFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base, err := kb.Load("../../content")
	if err != nil {
		t.Fatal(err)
	}
	reg := plugin.NewRegistry()
	counter := &countingHookPlugin{}
	if _, err := reg.Register(context.Background(), counter); err != nil {
		t.Fatal(err)
	}
	now := int64(1_000_000)
	s := &Service{Store: st, KB: base, Plugins: reg,
		NewClient: func(llm.Config) llm.Client { return &llm.Fake{} },
		Now:       func() int64 { return now },
	}
	p := &store.Player{ID: "p1", Email: "p1@example.com"}
	if err := st.PutPlayer(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	rec, err := s.Start(context.Background(), p, llm.Config{}, StartInput{
		Idea: "GST invoices over WhatsApp", TimeScaleMs: 1000, Plugins: []string{"counter"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, rec, counter
}

// ---------- Start seeds an opening hand and the product outline (docs/GAME_SCREEN.md §6, §5.1) ----------

func TestStartSeedsAnOpeningHandAndTheProductOutline(t *testing.T) {
	st, err := store.OpenFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base, err := kb.Load("../../content")
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{Store: st, KB: base, Plugins: plugin.NewRegistry(),
		NewClient: func(llm.Config) llm.Client { return &llm.Fake{} },
		Now:       func() int64 { return 1_000_000 },
	}
	p := &store.Player{ID: "p1", Email: "p1@example.com"}
	if err := st.PutPlayer(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	rec, err := s.Start(context.Background(), p, llm.Config{}, StartInput{
		Idea: "GST invoices over WhatsApp", TimeScaleMs: 1000,
		Outline: []string{"Sign-in", "", "  Checkout  ", "Dashboard"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// The first screen would otherwise sit empty until the next dawn
	// (finding): a fresh run gets 3-4 arrivals due within the first few
	// in-game hours, scheduled but not yet arrived.
	if n := len(rec.Run.Pending); n < 3 || n > 4 {
		t.Fatalf("expected an opening hand of 3-4 arrivals, got %d: %+v", n, rec.Run.Pending)
	}
	for _, ev := range rec.Run.Pending {
		if ev.DueMin < rec.Run.CurrentMin || ev.DueMin > rec.Run.CurrentMin+180 {
			t.Fatalf("opening arrival due at %d, want within [%d, %d]", ev.DueMin, rec.Run.CurrentMin, rec.Run.CurrentMin+180)
		}
	}
	if len(rec.Run.Inbox) != 0 {
		t.Fatalf("nothing should have arrived yet, only be scheduled: %+v", rec.Run.Inbox)
	}

	// The outline becomes plain phases, blank lines dropped, no effort yet.
	wantNames := []string{"Sign-in", "Checkout", "Dashboard"}
	wantIDs := []string{"p1", "p2", "p3"}
	if len(rec.Run.Phases) != len(wantNames) {
		t.Fatalf("expected %d phases from the outline, got %+v", len(wantNames), rec.Run.Phases)
	}
	for i, name := range wantNames {
		if rec.Run.Phases[i].Name != name || rec.Run.Phases[i].ID != wantIDs[i] {
			t.Fatalf("phase %d = %+v, want {%s %s}", i, rec.Run.Phases[i], wantIDs[i], name)
		}
	}
}

// ---------- busy/asleep gate Act, Work, Coffee and Sleep (docs/GAME_SCREEN.md §14) ----------

// TestActRefusedWhileBusy is the milestone-1 rule behind §14's "act inside
// that window gives 409 asleep": the sibling case, a landed action still
// occupying the founder, refuses with ErrBusy instead.
func TestActRefusedWhileBusy(t *testing.T) {
	s, rec, _ := newTestService(t)
	ctx := context.Background()
	p := &store.Player{ID: "p1"}

	rec.Run.Busy = &engine.Busy{Kind: "work", StartMin: rec.Run.CurrentMin, UntilMin: rec.Run.CurrentMin + 60}
	if err := s.Store.PutRun(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Act(ctx, p, llm.Config{}, rec.Run.ID, "do something", "", 0); !errors.Is(err, ErrBusy) {
		t.Fatalf("expected ErrBusy, got %v", err)
	}
}

// TestActRefusedWhileAsleepInCrashWindow is the milestone-1 test named in
// §14: "act inside that window gives 409 asleep."
func TestActRefusedWhileAsleepInCrashWindow(t *testing.T) {
	s, rec, _ := newTestService(t)
	ctx := context.Background()
	p := &store.Player{ID: "p1"}

	rec.Run.Body.AsleepFrom = rec.Run.CurrentMin - 10
	rec.Run.Body.AsleepUntil = rec.Run.CurrentMin + 500
	rec.Run.Body.NoWakeUntil = rec.Run.CurrentMin + 500 // still inside the crash's no-wake window
	if err := s.Store.PutRun(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Act(ctx, p, llm.Config{}, rec.Run.ID, "do something", "", 0); !errors.Is(err, ErrAsleep) {
		t.Fatalf("expected ErrAsleep, got %v", err)
	}
	if s.ActingFor(rec.Run.ID) != nil {
		t.Fatal("a refused act must not record an in-flight move")
	}
}

// TestActWakesTheFounderOutsideACrashWindow: the same setup, but past
// NoWakeUntil, should wake the founder and let the move proceed.
func TestActWakesTheFounderOutsideACrashWindow(t *testing.T) {
	s, rec, _ := newTestService(t)
	ctx := context.Background()
	p := &store.Player{ID: "p1"}

	rec.Run.Body.AsleepFrom = rec.Run.CurrentMin - 400
	rec.Run.Body.AsleepUntil = rec.Run.CurrentMin + 500
	rec.Run.Body.NoWakeUntil = 0 // no longer inside a crash window
	if err := s.Store.PutRun(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Act(ctx, p, llm.Config{}, rec.Run.ID, "do something", "", 0); err != nil {
		t.Fatalf("expected the action to wake the founder and proceed, got %v", err)
	}
	fresh, err := s.Store.GetRun(ctx, rec.Run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Run.Body.AsleepUntil != 0 {
		t.Fatal("the action should have woken the founder")
	}
}

// TestActRecordsProvisionalBusySoWorkAndSleepAreRefusedMidCall is the fix for
// a finding: without a provisional Busy, Work or Sleep taken while the model
// is still thinking would land and then be silently overwritten (or worse)
// once the real move applied.
func TestActRecordsProvisionalBusySoWorkAndSleepAreRefusedMidCall(t *testing.T) {
	s, rec, _ := newTestService(t)
	ctx := context.Background()
	p := &store.Player{ID: "p1"}
	runID := rec.Run.ID

	gate := &gatedClient{release: make(chan struct{})}
	s.NewClient = func(llm.Config) llm.Client { return gate }

	if _, err := s.Act(ctx, p, llm.Config{}, runID, "call the agency", "", 60); err != nil {
		t.Fatalf("act: %v", err)
	}

	fresh, err := s.Store.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Run.Busy == nil || fresh.Run.Busy.Kind != "move" {
		t.Fatalf("expected a provisional move Busy while the model thinks, got %+v", fresh.Run.Busy)
	}
	if _, err := s.Work(ctx, runID, 60); !errors.Is(err, ErrBusy) {
		t.Fatalf("work mid-call: expected ErrBusy, got %v", err)
	}
	if _, err := s.Sleep(ctx, runID, fresh.Run.CurrentMin+480); !errors.Is(err, ErrBusy) {
		t.Fatalf("sleep mid-call: expected ErrBusy, got %v", err)
	}

	close(gate.release)
	waitIdle(t, s, runID)

	fresh, err = s.Store.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Run.Busy == nil || fresh.Run.Busy.Kind != "move" || fresh.Run.Busy.Text != "call the agency" {
		t.Fatalf("the landed move should replace the provisional busy: %+v", fresh.Run.Busy)
	}
}

// TestActClearsProvisionalBusyOnModelError is the other half of the same
// finding: a failed call must not leave the founder occupied forever.
func TestActClearsProvisionalBusyOnModelError(t *testing.T) {
	s, rec, _ := newTestService(t)
	ctx := context.Background()
	p := &store.Player{ID: "p1"}
	runID := rec.Run.ID
	s.NewClient = func(llm.Config) llm.Client { return errorClient{} }

	if _, err := s.Act(ctx, p, llm.Config{}, runID, "call the agency", "", 60); err != nil {
		t.Fatalf("act: %v", err)
	}
	waitFailed(t, s, runID)

	fresh, err := s.Store.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Run.Busy != nil {
		t.Fatalf("a failed model call must not leave the founder occupied: %+v", fresh.Run.Busy)
	}
}

// TestResolveActDoesNotMarkSeenPresent is the fix for a finding: seen[run]
// must reflect an actual poll, not the moment resolveAct's own catch-up
// happens to run after the model finally answers. Answering late is not the
// player being at the screen.
func TestResolveActDoesNotMarkSeenPresent(t *testing.T) {
	s, rec, _ := newTestService(t)
	ctx := context.Background()
	p := &store.Player{ID: "p1"}
	runID := rec.Run.ID

	tActed := int64(2_000_000)
	s.Now = func() int64 { return tActed }

	gate := &gatedClient{release: make(chan struct{})}
	s.NewClient = func(llm.Config) llm.Client { return gate }

	if _, err := s.Act(ctx, p, llm.Config{}, runID, "call the agency", "", 60); err != nil {
		t.Fatalf("act: %v", err)
	}
	s.mu.Lock()
	seenAfterAct := s.seen[runID]
	s.mu.Unlock()
	if seenAfterAct != tActed {
		t.Fatalf("seen after Act = %d, want %d (Act's own catch-up is a real poll)", seenAfterAct, tActed)
	}

	// Time moves on while the model "thinks".
	s.Now = func() int64 { return tActed + 999_999 }
	close(gate.release)
	waitIdle(t, s, runID)

	s.mu.Lock()
	seenAfterLand := s.seen[runID]
	s.mu.Unlock()
	if seenAfterLand != tActed {
		t.Fatalf("resolveAct's catch-up marked the player seen at %d; want it to stay at %d", seenAfterLand, tActed)
	}
}

// TestSleepUntilClockResolvesAfterCatchUp is the fix for a finding: a wake
// time from a native time input must resolve against the run's minute after
// catch-up lands, not a stale read taken before it, or a wake time that has
// since passed can hand Sleep a nonsensical negative duration instead of
// correctly wrapping to tomorrow.
func TestSleepUntilClockResolvesAfterCatchUp(t *testing.T) {
	s, rec, _ := newTestService(t)
	ctx := context.Background()
	runID := rec.Run.ID

	fresh, err := s.Store.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	run := fresh.Run
	run.TimeScaleMs = 1440 * 1000 // 1 game minute = 1 real second
	// Anchor the run's clock at 6:40 am, as if that were the last minute
	// anyone caught it up to.
	t640 := run.CurrentMin - engine.MinuteOfDay(run.CurrentMin) + 6*60 + 40
	run.CurrentMin, run.CurrentDay, run.AnchorMin = t640, int(t640/1440), t640
	requestedAt := int64(5_000_000)
	run.AnchorAtMs = requestedAt
	if err := s.Store.PutRun(ctx, fresh); err != nil {
		t.Fatal(err)
	}

	// 48 real seconds pass (48 in-game minutes at this scale) before the
	// sleep request is actually handled, ticking the founder to 7:30 am.
	s.Now = func() int64 { return requestedAt + 48_000 }

	// "Wake at 7:00" has, by request time, already passed. Resolved against
	// the stale 6:40 reading, 7:00 still looks 20 minutes ahead, and handing
	// that untilMin to Sleep once catch-up lands at 7:30 gives a negative
	// duration. Resolved after catch-up, it correctly wraps to tomorrow's
	// 7:00 — too long to accept (>12h), but never negative.
	if _, err := s.SleepUntilClock(ctx, runID, 7*60); err == nil {
		t.Fatal("expected a wake time already in the past to be rejected (too long, once wrapped)")
	} else if strings.Contains(err.Error(), "-") {
		t.Fatalf("resolved against a stale pre-catch-up minute, got a negative duration: %v", err)
	}
}

// TestWorkCoffeeSleepWakeThroughTheService exercises the four new engine-only
// service methods §14 lists (Work, Coffee, Sleep) plus Get up, and their
// busy/asleep refusals.
func TestWorkCoffeeSleepWakeThroughTheService(t *testing.T) {
	s, rec, _ := newTestService(t)
	ctx := context.Background()
	runID := rec.Run.ID

	if _, err := s.Coffee(ctx, runID); err != nil {
		t.Fatalf("coffee: %v", err)
	}
	fresh, err := s.Store.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Run.Body.CupsToday != 1 {
		t.Fatalf("cups = %d, want 1", fresh.Run.Body.CupsToday)
	}

	if _, err := s.Work(ctx, runID, 60); err != nil {
		t.Fatalf("work: %v", err)
	}
	fresh, _ = s.Store.GetRun(ctx, runID)
	if fresh.Run.Busy == nil || fresh.Run.Busy.Kind != "work" {
		t.Fatalf("expected a work session to occupy the founder: %+v", fresh.Run.Busy)
	}

	// Busy now: Sleep and a second Work are both refused.
	if _, err := s.Sleep(ctx, runID, fresh.Run.CurrentMin+480); !errors.Is(err, ErrBusy) {
		t.Fatalf("sleep while busy: expected ErrBusy, got %v", err)
	}
	if _, err := s.Work(ctx, runID, 60); !errors.Is(err, ErrBusy) {
		t.Fatalf("work while busy: expected ErrBusy, got %v", err)
	}
	// Coffee is allowed mid-work (§3.5).
	if _, err := s.Coffee(ctx, runID); err != nil {
		t.Fatalf("coffee while busy: %v", err)
	}

	// Clear the session and go to sleep.
	fresh, _ = s.Store.GetRun(ctx, runID)
	fresh.Run.Busy = nil
	if err := s.Store.PutRun(ctx, fresh); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Sleep(ctx, runID, fresh.Run.CurrentMin+480); err != nil {
		t.Fatalf("sleep: %v", err)
	}
	fresh, _ = s.Store.GetRun(ctx, runID)
	if fresh.Run.Body.AsleepUntil == 0 {
		t.Fatal("sleep did not take effect")
	}
	if _, err := s.Sleep(ctx, runID, fresh.Run.CurrentMin+480); !errors.Is(err, ErrAsleep) {
		t.Fatalf("sleeping again: expected ErrAsleep, got %v", err)
	}
	if _, err := s.WakeUp(ctx, runID); err != nil {
		t.Fatalf("wake up: %v", err)
	}
	fresh, _ = s.Store.GetRun(ctx, runID)
	if fresh.Run.Body.AsleepUntil != 0 {
		t.Fatal("get up did not end sleep")
	}
}

// TestDayAdvancedFansOutOncePerDayNotPerWatch: a poll that only crosses a
// watch boundary within the same day must not fan out day_advanced; only the
// call that actually dawns a new day may (finding).
func TestDayAdvancedFansOutOncePerDayNotPerWatch(t *testing.T) {
	s, rec, counter := newTestService(t)
	ctx := context.Background()
	base := int64(1_000_000) // Now() at Start
	scale := int64(1000)     // 1 watch = 250ms

	// Poll once per watch boundary across day 0 (as the client's "250ms
	// after each watch boundary" fetch does), never crossing into day 1.
	for w := 0; w <= 3; w++ {
		nowAt := base + int64(w)*scale/4
		s.Now = func() int64 { return nowAt }
		if _, err := s.Refresh(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}
	if counter.Count != 0 {
		t.Fatalf("day_advanced fired %d times before any day advanced (days=%v)", counter.Count, counter.Days)
	}

	// Cross into day 1: exactly one day_advanced, for day 1.
	s.Now = func() int64 { return base + scale }
	if _, err := s.Refresh(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if counter.Count != 1 || counter.Days[len(counter.Days)-1] != 1 {
		t.Fatalf("expected exactly one day_advanced for day 1, got count=%d days=%v", counter.Count, counter.Days)
	}

	// Poll across day 1's own watch boundaries: still no further fan-out.
	for w := 1; w <= 3; w++ {
		nowAt := base + scale + int64(w)*scale/4
		s.Now = func() int64 { return nowAt }
		if _, err := s.Refresh(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}
	if counter.Count != 1 {
		t.Fatalf("day_advanced fired again within day 1 without a day crossing: count=%d days=%v", counter.Count, counter.Days)
	}
}

// ---------- Reply… about an unopened message (docs/GAME_SCREEN.md §4.3-§4.4) ----------

// capturingClient records the last request's messages, for asserting what
// the prompt actually told the model, and answers like llm.Fake.
type capturingClient struct {
	mu   sync.Mutex
	last []llm.Message
	fake llm.Fake
}

func (c *capturingClient) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	c.mu.Lock()
	c.last = req.Messages
	c.mu.Unlock()
	return c.fake.Complete(ctx, req)
}

func (c *capturingClient) userPrompt() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range c.last {
		if m.Role == "user" {
			return m.Content
		}
	}
	return ""
}

// TestReplyOnAnUnopenedMessagePaysTheOpenCostAndSchedulesReminders is the fix
// for a finding: Reply… (About) was allowed on a still-unread message, which
// skipped the channel's own open cost, its stress and scheduleReminders —
// none of which Open() alone (never called) would have run.
func TestReplyOnAnUnopenedMessagePaysTheOpenCostAndSchedulesReminders(t *testing.T) {
	s, rec, _ := newTestService(t)
	ctx := context.Background()
	p := &store.Player{ID: "p1"}
	before := rec.Run.CurrentMin
	due := before + 2000
	rec.Run.Inbox = append(rec.Run.Inbox, engine.Message{Channel: "whatsapp", Subject: "Invoice due", DueAt: due,
		State: engine.MsgUnread, Stress: 3})
	if err := s.Store.PutRun(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Act(ctx, p, llm.Config{}, rec.Run.ID, "I'll get to it", "t0", 15); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, s, rec.Run.ID)

	fresh, err := s.Store.GetRun(ctx, rec.Run.ID)
	if err != nil {
		t.Fatal(err)
	}
	m := fresh.Run.Inbox[0]
	if !m.Opened {
		t.Fatalf("replying should open the message, got %+v", m)
	}
	if fresh.Run.Body.StressToday < 3 {
		t.Fatalf("opening should have added the message's stress, got %v", fresh.Run.Body.StressToday)
	}
	remindersFound := 0
	for _, pe := range fresh.Run.Pending {
		if pe.Msg != nil && pe.Msg.Channel == "reminder" {
			remindersFound++
		}
	}
	if remindersFound != 2 {
		t.Fatalf("expected the usual 2 reminders (9pm before, 60 min before) scheduled, got %d", remindersFound)
	}
	if fresh.Run.CurrentMin <= before {
		t.Fatal("the implicit open should have spent some time")
	}
}

// TestReplyAboutAQuestionOnlyAskFallsBackToItsQuestion is the fix for a
// finding: a question-only ask (no subject or text, e.g. the flatmate's
// "₹1800 by Sat?") left TAKING UP blank, so the narrator had no idea which
// thread the reply was even about.
func TestReplyAboutAQuestionOnlyAskFallsBackToItsQuestion(t *testing.T) {
	s, rec, _ := newTestService(t)
	ctx := context.Background()
	p := &store.Player{ID: "p1"}
	capture := &capturingClient{}
	s.NewClient = func(llm.Config) llm.Client { return capture }

	rec.Run.Inbox = append(rec.Run.Inbox, engine.Message{Channel: "whatsapp", State: engine.MsgRead, Opened: true,
		Ask: &engine.Ask{Question: "₹1800 by Sat?", Accept: []engine.Outcome{{Weight: 1}}, Decline: []engine.Outcome{{Weight: 1}}}})
	if err := s.Store.PutRun(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Act(ctx, p, llm.Config{}, rec.Run.ID, "sure, I'll pay", "t0", 15); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, s, rec.Run.ID)

	if !strings.Contains(capture.userPrompt(), "TAKING UP: ₹1800 by Sat?") {
		t.Fatalf("expected TAKING UP to fall back to the ask's own question, got:\n%s", capture.userPrompt())
	}
}

// TestReplyOnARingingCallOrWalkinClosesInsteadOfMissing is the fix for a
// finding: Reply… on a live call or visitor used TouchMessage, which only
// extends the ignore clock — but expireAt() for a call/walk-in ignores that
// and always closes on UntilMin regardless of state, so a live conversation
// still ended up missed and advanced the family ladder. Act must also
// extend the ring window itself, or the world ticking on (or a slow model)
// while the reply is in flight can miss it before resolveAct ever lands.
func TestReplyOnARingingCallOrWalkinClosesInsteadOfMissing(t *testing.T) {
	s, rec, _ := newTestService(t)
	ctx := context.Background()
	p := &store.Player{ID: "p1"}
	runID := rec.Run.ID
	now := rec.Run.CurrentMin
	rec.Run.Inbox = append(rec.Run.Inbox, engine.Message{Channel: "walkin", Sender: "Amma", State: engine.MsgUnread,
		At: now, UntilMin: now + 10,
		Ask: &engine.Ask{Question: "Coming for dinner?", Accept: []engine.Outcome{{Weight: 1}}, Decline: []engine.Outcome{{Weight: 1}}}})
	if err := s.Store.PutRun(ctx, rec); err != nil {
		t.Fatal(err)
	}

	gate := &gatedClient{release: make(chan struct{})}
	s.NewClient = func(llm.Config) llm.Client { return gate }

	if _, err := s.Act(ctx, p, llm.Config{}, runID, "Sure, be there by 8", "t0", 15); err != nil {
		t.Fatalf("act: %v", err)
	}

	// Act should have pushed the ring window out past its original 10
	// minutes, covering the move's own promised (Give it) budget, so
	// expireDue cannot close it out while the model still thinks.
	mid, err := s.Store.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := mid.Run.Inbox[0].UntilMin, now+15; got < want {
		t.Fatalf("Act did not extend the ring window: until_min = %d, want at least %d", got, want)
	}
	if mid.Run.Inbox[0].State == engine.MsgMissed {
		t.Fatal("the walk-in should not be missed while the reply is still in flight")
	}

	close(gate.release)
	waitIdle(t, s, runID)

	landed, err := s.Store.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if landed.Run.Inbox[0].State != engine.MsgAnswered {
		t.Fatalf("a reply to a live walk-in should close it, not miss it: %+v", landed.Run.Inbox[0])
	}
	if len(landed.Run.Missed) != 0 {
		t.Fatalf("expected no MissedThing recorded for a walk-in the founder just replied to, got %+v", landed.Run.Missed)
	}
}

// ---------- the whiteboard (docs/GAME_SCREEN.md §14 milestone 2, §7.4) ----------

// TestBoardOpsWriteOnlyRunRecordBoardAndMakeNoModelCall: add/tick/wipe never
// call the model and leave engine.Run untouched — RunRecord.Board is the only
// thing they write.
func TestBoardOpsWriteOnlyRunRecordBoardAndMakeNoModelCall(t *testing.T) {
	s, rec, _ := newTestService(t)
	ctx := context.Background()
	runID := rec.Run.ID
	fake := &llm.Fake{}
	s.NewClient = func(llm.Config) llm.Client { return fake }

	before, err := s.Store.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	beforeRun, _ := json.Marshal(before.Run)

	if _, err := s.Board(ctx, runID, "add", "", "call the CA", "", ""); err != nil {
		t.Fatalf("add: %v", err)
	}
	afterAdd, err := s.Store.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterAdd.Board) != 1 || afterAdd.Board[0].Text != "call the CA" || afterAdd.Board[0].Done {
		t.Fatalf("add did not write the expected item: %+v", afterAdd.Board)
	}
	id := afterAdd.Board[0].ID
	if _, err := s.Board(ctx, runID, "tick", id, "", "", ""); err != nil {
		t.Fatalf("tick: %v", err)
	}
	afterTick, _ := s.Store.GetRun(ctx, runID)
	if !afterTick.Board[0].Done {
		t.Fatal("tick did not mark the item done")
	}
	if _, err := s.Board(ctx, runID, "wipe", "", "", "", ""); err != nil {
		t.Fatalf("wipe: %v", err)
	}
	afterWipe, _ := s.Store.GetRun(ctx, runID)
	if len(afterWipe.Board) != 0 {
		t.Fatalf("wipe left items behind: %+v", afterWipe.Board)
	}

	afterRun, _ := json.Marshal(afterWipe.Run)
	if string(beforeRun) != string(afterRun) {
		t.Fatalf("board ops changed engine.Run:\nbefore=%s\nafter=%s", beforeRun, afterRun)
	}
	if len(fake.Calls) != 0 {
		t.Fatalf("board ops made %d model calls, want 0", len(fake.Calls))
	}
}

// todoProposingPlugin proposes a plain-text to-do (a paper, not the
// whiteboard) on every day_advanced hook, so TestWhiteboardStaysEmpty can
// prove the whiteboard never picks up anything a plugin or the model
// proposes (§7.4: "The engine, the narrator and plugins never add to it").
type todoProposingPlugin struct{ plugin.Base }

func (p *todoProposingPlugin) Manifest(context.Context) (plugin.Manifest, error) {
	return plugin.Manifest{Name: "todoer", Version: "1", ProtocolVersion: plugin.ProtocolVersion,
		Capabilities: []string{plugin.CapHooks}, Hooks: []string{plugin.HookDayAdvanced}}, nil
}

func (p *todoProposingPlugin) OnHook(_ context.Context, req plugin.HookRequest) (plugin.HookResponse, error) {
	if req.Kind != plugin.HookDayAdvanced {
		return plugin.HookResponse{}, nil
	}
	return plugin.HookResponse{Proposal: &engine.Proposal{Todos: []string{"a plugin's paper"}}}, nil
}

// TestWhiteboardStaysEmptyOverSeededDaysDespitePluginTodos: 60 seeded days of
// the fake model and a plugin proposing to-dos (papers) every day must never
// put anything on RunRecord.Board — it is written only by the board route.
func TestWhiteboardStaysEmptyOverSeededDaysDespitePluginTodos(t *testing.T) {
	st, err := store.OpenFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base, err := kb.Load("../../content")
	if err != nil {
		t.Fatal(err)
	}
	reg := plugin.NewRegistry()
	if _, err := reg.Register(context.Background(), &todoProposingPlugin{}); err != nil {
		t.Fatal(err)
	}
	now := int64(1_000_000)
	s := &Service{Store: st, KB: base, Plugins: reg,
		NewClient: func(llm.Config) llm.Client { return &llm.Fake{} },
		Now:       func() int64 { return now },
	}
	p := &store.Player{ID: "p1", Email: "p1@example.com"}
	if err := st.PutPlayer(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	rec, err := s.Start(context.Background(), p, llm.Config{}, StartInput{
		Idea: "GST invoices over WhatsApp", TimeScaleMs: 1000, Plugins: []string{"todoer"},
	})
	if err != nil {
		t.Fatal(err)
	}

	for day := 1; day <= 60; day++ {
		now = 1_000_000 + int64(day)*1000
		if _, err := s.Refresh(context.Background(), rec); err != nil {
			t.Fatal(err)
		}
		// A couple of real moves through the fake model too (finding: this
		// test's own doc comment claimed "the fake model", but only ever
		// called Refresh, which never calls it at all): the model's own
		// `todos` (llm.Fake always proposes one) must land as papers, same
		// as the plugin's, never on the whiteboard.
		if day == 10 || day == 40 {
			// The seed is random, so the founder may be asleep at this
			// minute; let the clock run (an in-game hour a step) until
			// they wake, rather than depending on the draw.
			for step := 0; ; step++ {
				_, err := s.Act(context.Background(), p, llm.Config{}, rec.Run.ID, "check on the build", "", 30)
				if err == nil {
					break
				}
				if !errors.Is(err, ErrAsleep) || step > 48 {
					t.Fatal(err)
				}
				now += 1000 / 24
			}
			waitIdle(t, s, rec.Run.ID)
		}
	}
	fresh, err := s.Store.GetRun(context.Background(), rec.Run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(fresh.Board) != 0 {
		t.Fatalf("whiteboard should stay empty with nobody writing to it, got %+v", fresh.Board)
	}
	papers := 0
	for _, m := range fresh.Run.Inbox {
		if m.Channel == "paper" {
			papers++
		}
	}
	if papers == 0 {
		t.Fatal("expected the plugin's daily to-dos to still land as papers in the inbox")
	}
}
