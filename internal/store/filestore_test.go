package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ramank775/founder-sim/engine"
)

// TestGetRunMigratesOldShape: a run record written by the watch-based engine
// (no start_date/body/job, current_watch/anchor_day instead) must load
// through the current Run shape via engine.Run.Migrate, not fail or come
// back with a dead (zero-energy) founder (docs/GAME_SCREEN.md §10).
func TestGetRunMigratesOldShape(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	old := `{
		"player_id": "p1",
		"run": {
			"id": "old1", "seed": 1, "started_at": 1000000,
			"time_scale_ms": 3600000, "anchor_day": 0, "current_day": 2, "current_watch": 1,
			"status": "active", "player": {"idea": "x"}, "world": {"money": 500000}
		}
	}`
	if err := os.WriteFile(filepath.Join(dir, "runs", "old1.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}

	rec, err := st.GetRun(context.Background(), "old1")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Run.StartDate == "" {
		t.Fatal("old run did not get a StartDate")
	}
	if rec.Run.Body.Energy != 80 {
		t.Fatalf("old run's body should migrate to a fresh E80, got %+v", rec.Run.Body)
	}
	if rec.Run.Job.Status != "employed" {
		t.Fatalf("old run's job should default to employed, got %+v", rec.Run.Job)
	}
	// One tick short of the watch boundary, so the catch-up that follows
	// still crosses it (and any dawn sitting on it) instead of migration
	// landing exactly on it and skipping over it (engine/state.go finding).
	if want := int64(2*1440+360*2) - engine.DefaultTuning.TickMinutes; rec.Run.CurrentMin != want {
		t.Fatalf("CurrentMin = %d, want %d", rec.Run.CurrentMin, want)
	}
	if rec.Run.World.Money != 500000 {
		t.Fatal("an ordinary field should survive migration untouched")
	}
}
