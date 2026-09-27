package game

import (
	"context"
	"errors"
	"strings"

	"github.com/ramank775/founder-sim/engine"
	"github.com/ramank775/founder-sim/internal/store"
)

// DefaultHome is what a fresh run's home starts with (docs/GAME_SCREEN.md
// §7.2, "First run"): Today, Whiteboard and Phases, in that order. Nothing is
// ever added to home for the player after this.
var DefaultHome = []string{"today", "whiteboard", "phases"}

// maxHomeWidgets is a generous ceiling over the known widgets (nine) plus a
// handful of plugin ones, just enough to keep a malformed request from
// growing the record without bound.
const maxHomeWidgets = 40

var ErrTooManyWidgets = errors.New("too many widgets")

// HomeOf is rec.Home, or DefaultHome if the player (or an old save) never set
// one. nil is "never touched the picker"; a non-nil, possibly empty, slice is
// the player's own layout, including one they emptied on purpose. The Money
// widget on home *is* the money pin (§7.2), but /pin and the classic view's
// own pin/unpin forms can flip that pin without going through Home, so the
// two can otherwise disagree: reconciling here, on every read, means the
// Edit home picker always shows money as on home when it is pinned, so the
// player can see and remove it if they want to unpin it — instead of the
// next save silently unpinning money because it was never in the list to
// begin with (finding).
func HomeOf(rec *store.RunRecord) []string {
	widgets := rec.Home
	if widgets == nil {
		widgets = DefaultHome
	}
	if contains(rec.Run.World.PinnedMetrics, "money") && !contains(widgets, "money") {
		widgets = append(append([]string{}, widgets...), "money")
	}
	return widgets
}

// Home sets the home screen's widget order (docs/GAME_SCREEN.md §7.2, §13's
// `home` route): player state, kept in RunRecord.Home beside plugin state,
// costing no in-game time and calling no model. Adding or removing "money"
// pins or unpins money in the same call — the Money widget on home *is* the
// money pin (§7.2: "the one exception is the money pin, which stays the
// engine's").
func (s *Service) Home(ctx context.Context, runID string, widgets []string) (*store.RunRecord, error) {
	return s.withLock(ctx, runID, func(rec *store.RunRecord) error {
		clean := make([]string, 0, len(widgets))
		for _, w := range widgets {
			if w = strings.TrimSpace(w); w != "" {
				clean = append(clean, w)
			}
		}
		if len(clean) > maxHomeWidgets {
			return ErrTooManyWidgets
		}
		rec.Home = clean
		moneyIn := contains(clean, "money")
		moneyPinned := contains(rec.Run.World.PinnedMetrics, "money")
		if moneyIn != moneyPinned {
			op := "unpin"
			if moneyIn {
				op = "pin"
			}
			rec.Run.Apply(engine.Proposal{Deltas: []engine.Delta{{Op: op, Key: "money"}}}, engine.Source{Kind: "engine"})
		}
		return nil
	})
}
