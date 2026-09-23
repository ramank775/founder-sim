package engine

import (
	"fmt"
	"math"
)

// Time is faked in v1: no background workers. When the player returns, the
// engine computes how many in-game days elapsed from wall-clock time and
// resolves each day in order. The clock keeps running while they are away.

// anchorAt is AnchorAtMs, or StartedAt when that is still zero (a run that
// has never had its time scale changed).
func (r *Run) anchorAt() int64 {
	if r.AnchorAtMs == 0 {
		return r.StartedAt
	}
	return r.AnchorAtMs
}

// clockNow is the wall-clock time the run's clock reads at now: now itself,
// or the moment it was paused, frozen, while paused.
func (r *Run) clockNow(now int64) int64 {
	if r.PausedAtMs != 0 {
		return r.PausedAtMs
	}
	return now
}

// DayAt returns the in-game day for a wall-clock time, from the current
// anchor. It is pause-aware: everything built on it (CatchUp, WatchAt,
// NextDayAtMs) inherits the pause through clockNow.
func (r *Run) DayAt(nowMs int64) int {
	if r.TimeScaleMs <= 0 {
		return r.CurrentDay
	}
	elapsed := r.clockNow(nowMs) - r.anchorAt()
	if elapsed < 0 {
		return r.CurrentDay
	}
	return r.AnchorDay + int(elapsed/r.TimeScaleMs)
}

// dayStartAt is the wall-clock time the day DayAt(nowMs) began.
func (r *Run) dayStartAt(nowMs int64) int64 {
	return r.anchorAt() + int64(r.DayAt(nowMs)-r.AnchorDay)*r.TimeScaleMs
}

// WatchAt returns which of the day's four watches (0 Morning .. 3 Night)
// nowMs falls in, clamped to range.
func (r *Run) WatchAt(nowMs int64) int {
	if r.TimeScaleMs <= 0 {
		return 0
	}
	frac := float64(r.clockNow(nowMs)-r.dayStartAt(nowMs)) / float64(r.TimeScaleMs)
	w := int(math.Floor(4 * frac))
	if w < 0 {
		return 0
	}
	if w > 3 {
		return 3
	}
	return w
}

// NextDayAtMs is the wall-clock time dawn next arrives. While paused, it is
// instead when dawn would arrive if the run were resumed right now.
func (r *Run) NextDayAtMs(nowMs int64) int64 {
	next := r.dayStartAt(nowMs) + r.TimeScaleMs
	if r.PausedAtMs != 0 {
		next += nowMs - r.PausedAtMs
	}
	return next
}

// NextFreeWatch is the earliest watch (0..3) not yet spent, covered or gone;
// SlotsPerDay (4) means none is left today.
func (r *Run) NextFreeWatch() int {
	return SlotsPerDay - r.SlotsLeft
}

// StartWatch marks every watch up to and including w as spent, which is how
// a watch that passed unplayed becomes gone. It refuses a watch outside
// 0..3, or one a move has already been played into (NextFreeWatch() > w).
func (r *Run) StartWatch(w int) error {
	if w < 0 || w > 3 {
		return fmt.Errorf("watch %d out of range", w)
	}
	if r.NextFreeWatch() > w {
		return fmt.Errorf("watch %d already spent", w)
	}
	if left := SlotsPerDay - w; left < r.SlotsLeft {
		r.SlotsLeft = left
	}
	return nil
}

// Pause freezes the clock at now. It refuses a run that is not active, or
// already paused.
func (r *Run) Pause(now int64) error {
	if r.Status != "active" {
		return fmt.Errorf("run is not active")
	}
	if r.PausedAtMs != 0 {
		return fmt.Errorf("already paused")
	}
	r.PausedAtMs = now
	return nil
}

// Resume unfreezes the clock, re-anchoring so the day, watch and in-day
// fraction at now are exactly what they were at the moment of Pause. It
// refuses a run that is not paused.
func (r *Run) Resume(now int64) error {
	if r.PausedAtMs == 0 {
		return fmt.Errorf("run is not paused")
	}
	wait := now - r.PausedAtMs
	if wait < 0 {
		wait = 0
	}
	r.AnchorAtMs = r.anchorAt() + wait
	r.PausedAtMs = 0
	return nil
}

// SetTimeScale changes real-ms-per-day without jumping the current day.
func (r *Run) SetTimeScale(nowMs int64, scaleMs int64) error {
	if scaleMs < 1000 {
		return fmt.Errorf("time scale too small: %d ms/day", scaleMs)
	}
	r.CurrentDay = r.DayAt(nowMs)
	r.AnchorDay = r.CurrentDay
	r.AnchorAtMs = r.clockNow(nowMs)
	r.TimeScaleMs = scaleMs
	return nil
}

// DayReport is what happened during one resolved day while the player was
// away. One report still covers the whole day; the world now resolves it
// watch by watch, but plugin hooks only need the day's shape.
type DayReport struct {
	Day int
	// Dawned is true only for the report that actually crossed into Day (the
	// dawn() call that started it), not for every CatchUp call that happens
	// to resolve a watch on a day already begun. game.catchUp gates the
	// day_advanced hook on this so a poll landing between two watch
	// boundaries of the same day does not fan it out again (plugin.go §8:
	// "once per resolved day").
	Dawned bool
	Fired  []PendingEvent
	Risks  []RiskItem // checklist items that triggered
	Missed []MissedThing
	Bills  int64 // obligations deducted
}

// MaxCatchUpDays bounds batch resolution on return.
const MaxCatchUpDays = 60

// before reports whether (day, watch) is strictly earlier than (day2, watch2).
func before(day, watch, day2, watch2 int) bool {
	return day < day2 || (day == day2 && watch < watch2)
}

// CatchUp advances the run to the (day, watch) implied by nowMs, walking
// every intermediate watch in order so pending events, risks and things the
// player let slide surface in the watch they were due, not all at once at
// dawn. It caps at MaxCatchUpDays so a run abandoned for a year does not
// resolve thousands of days on one request; the remainder is dropped and the
// clock re-anchored to the start of the cap day, with a system beat recorded.
// Returns one report per day touched.
func (r *Run) CatchUp(nowMs int64) []DayReport {
	if r.Status != "active" {
		return nil
	}
	capped := false
	if r.DayAt(nowMs)-r.CurrentDay > MaxCatchUpDays {
		r.AnchorDay = r.CurrentDay + MaxCatchUpDays
		// clockNow, not nowMs: while paused, nowMs may be later than the
		// pause point (e.g. a move that was in flight when the player
		// paused finally lands), and anchoring at raw nowMs would put the
		// new anchor after PausedAtMs, making DayAt see negative elapsed
		// time and fall back to the pre-cap CurrentDay (§8, finding).
		r.AnchorAtMs = r.clockNow(nowMs)
		capped = true
	}
	// Recomputed after any re-anchoring above, so a capped return targets the
	// start of the cap day (watch 0) rather than the pre-cap moment.
	targetDay, targetWatch := r.DayAt(nowMs), r.WatchAt(nowMs)
	if !before(r.CurrentDay, r.CurrentWatch, targetDay, targetWatch) {
		return nil
	}

	var reports []DayReport
	reportFor := func(day int) *DayReport {
		if n := len(reports); n > 0 && reports[n-1].Day == day {
			return &reports[n-1]
		}
		reports = append(reports, DayReport{Day: day})
		return &reports[len(reports)-1]
	}
	for before(r.CurrentDay, r.CurrentWatch, targetDay, targetWatch) {
		if r.CurrentWatch >= 3 {
			r.CurrentDay++
			r.CurrentWatch = -1
			r.dawn(reportFor(r.CurrentDay))
			continue
		}
		r.CurrentWatch++
		r.resolveWatch(r.CurrentWatch, reportFor(r.CurrentDay))
	}
	if capped {
		r.Log = append(r.Log, LogEntry{Day: r.CurrentDay, Kind: "system",
			Text: "More days went by than anyone counted."})
	}
	return reports
}

// dawn runs everything that happens once, at the start of a new day: the
// slot reset, month-end obligations, and papers left over from two days ago
// becoming missed things.
func (r *Run) dawn(rep *DayReport) {
	rep.Dawned = true
	r.SlotsLeft = SlotsPerDay

	// Monthly obligations never pause.
	if r.CurrentDay > 0 && r.CurrentDay%30 == 0 {
		for _, o := range r.Player.MonthlyObligations {
			r.World.Money -= o.Amount
			rep.Bills += o.Amount
		}
		if rep.Bills > 0 {
			r.Log = append(r.Log, LogEntry{Day: r.CurrentDay, Kind: "system",
				Text: fmt.Sprintf("Month-end. Obligations went out: ₹%d.", rep.Bills)})
		}
	}

	// Whatever was left undone yesterday becomes a missed thing.
	for i := range r.Todos {
		t := &r.Todos[i]
		if t.Done || t.Dismissed || t.Day >= r.CurrentDay-1 {
			continue
		}
		if r.CurrentDay-t.Day == 2 { // exactly once, two days after it came up
			r.Missed = append(r.Missed, MissedThing{Day: t.Day, What: t.Text})
		}
	}
}

// resolveWatch runs everything the world may do as watch w of the current
// day is entered: pending events due by now fire, unticked risks may
// surface, and things the player let slide may resurface. Weekly and daily
// probabilities are converted to a per-watch rate (28 watches/week, 4/day)
// so the same content numbers read the same regardless of the watch grain.
func (r *Run) resolveWatch(w int, rep *DayReport) {
	day := r.CurrentDay

	// Pending events due by this watch roll against their probability.
	for i := range r.Pending {
		ev := &r.Pending[i]
		if ev.Fired {
			continue
		}
		if ev.DueDay > day || (ev.DueDay == day && ev.DueWatch > w) {
			continue
		}
		ev.Fired = true // due events are consumed whether or not they fire
		if r.Roll(ev.Probability) {
			rep.Fired = append(rep.Fired, *ev)
			r.Log = append(r.Log, LogEntry{Day: day, Kind: "event", Watch: w, Text: ev.Description, Source: ev.Source})
			r.Todos = append(r.Todos, Todo{
				ID: fmt.Sprintf("todo-%d-%s", day, ev.ID), Day: day,
				Text: ev.Description, Source: ev.Source,
			})
		}
	}

	// Unticked risk items may surface. Weekly probability -> per-watch.
	for i := range r.Risks {
		ri := &r.Risks[i]
		if ri.Ticked || ri.TriggerProbPerWeek <= 0 || !r.riskApplies(ri) {
			continue
		}
		perWatch := 1 - math.Pow(1-clamp01(ri.TriggerProbPerWeek), 1.0/28.0)
		if r.Roll(perWatch) {
			ri.LastTriggeredDay = day
			ri.Discovered = true
			rep.Risks = append(rep.Risks, *ri)
			// The consequence is best or worst case; the engine rolls 50/50 in v1.
			text := ri.BestCase
			if r.Roll(0.5) {
				text = ri.WorstCase
			}
			r.Log = append(r.Log, LogEntry{Day: day, Kind: "event", Watch: w, Text: text, Source: "risk:" + ri.ID})
			r.Todos = append(r.Todos, Todo{
				ID: fmt.Sprintf("todo-%d-risk-%s", day, ri.ID), Day: day,
				Text: text, Source: "risk:" + ri.ID,
			})
		}
	}

	// Things the player ignored resurface, each with a small per-watch chance
	// (0.08/day -> 1-0.92^(1/4) per watch).
	for i := range r.Missed {
		m := &r.Missed[i]
		if m.Resurfaced {
			continue
		}
		if day-m.Day < 3 {
			continue
		}
		if r.Roll(1 - math.Pow(0.92, 0.25)) {
			m.Resurfaced = true
			rep.Missed = append(rep.Missed, *m)
			r.Log = append(r.Log, LogEntry{Day: day, Kind: "event", Watch: w,
				Text: "Something you let slide comes back: " + m.What, Source: "missed"})
		}
	}
}

// riskApplies evaluates a risk item's AppliesWhen gate against world state.
func (r *Run) riskApplies(ri *RiskItem) bool {
	switch ri.AppliesWhen {
	case "", "always":
		return true
	case "unincorporated":
		return !r.World.Entity.Incorporated
	case "incorporated":
		return r.World.Entity.Incorporated
	case "has_customers":
		return r.World.Users > 0
	case "has_gstin":
		return r.World.Entity.GSTIN
	case "agency_build":
		return r.World.Build.Agency != ""
	default:
		return false // unknown gate never fires; content authors see it in tests
	}
}

func clamp01(x float64) float64 {
	if x < 0 || math.IsNaN(x) {
		return 0
	}
	if x > 1 {
		return 1
	}
	return x
}
