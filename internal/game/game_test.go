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
