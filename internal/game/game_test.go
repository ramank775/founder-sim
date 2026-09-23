package game

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/ramank775/founder-sim/internal/llm"
	"github.com/ramank775/founder-sim/internal/store"
	"github.com/ramank775/founder-sim/kb"
	"github.com/ramank775/founder-sim/plugin"
)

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
