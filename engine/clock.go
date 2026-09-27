package engine

import (
	"fmt"
	"math"
)

// Time is faked in v1: no background workers. When the player returns, the
// engine computes how many in-game minutes elapsed from wall-clock time and
// walks every 15-minute tick in order (docs/GAME_SCREEN.md §3.1). The clock
// keeps running while they are away, and while a move is under way: the
// world no longer holds for anything.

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

// MinuteAt returns T, the in-game minute (from 6am day 0) the clock reads at
// wall-clock nowMs, from the current anchor. It is pause-aware: everything
// built on it inherits the pause through clockNow.
func (r *Run) MinuteAt(nowMs int64) int64 {
	if r.TimeScaleMs <= 0 {
		return r.CurrentMin
	}
	elapsed := r.clockNow(nowMs) - r.anchorAt()
	if elapsed < 0 {
		return r.CurrentMin
	}
	return r.AnchorMin + elapsed*1440/r.TimeScaleMs
}

// WallAtMinute is MinuteAt's inverse while running (ignores pause): the
// wall-clock time at which in-game minute m is reached, from the current
// anchor. Used to tell whether a tick happens while the player is away
// (§3.1 Presence: any tick more than 60 real seconds after the last poll),
// and by the API layer to date "ahead" items.
func (r *Run) WallAtMinute(m int64) int64 {
	if r.TimeScaleMs <= 0 {
		return r.anchorAt()
	}
	return r.anchorAt() + (m-r.AnchorMin)*r.TimeScaleMs/1440
}

// DayAt returns the in-game day for a wall-clock time.
func (r *Run) DayAt(nowMs int64) int { return int(r.MinuteAt(nowMs) / 1440) }

// NextDayAtMs is the wall-clock time dawn next arrives. While paused, it is
// instead when dawn would arrive if the run were resumed right now.
func (r *Run) NextDayAtMs(nowMs int64) int64 {
	m := r.MinuteAt(nowMs)
	nextDayMin := (m/1440 + 1) * 1440
	next := r.WallAtMinute(nextDayMin)
	if r.PausedAtMs != 0 {
		next += nowMs - r.PausedAtMs
	}
	return next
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

// Resume unfreezes the clock, re-anchoring so T at now is exactly what it
// was at the moment of Pause. It refuses a run that is not paused.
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

// SetTimeScale changes real-ms-per-minute without jumping T.
func (r *Run) SetTimeScale(nowMs int64, scaleMs int64) error {
	if scaleMs < 1000 {
		return fmt.Errorf("time scale too small: %d ms/day", scaleMs)
	}
	r.CurrentMin = r.MinuteAt(nowMs)
	r.CurrentDay = int(r.CurrentMin / 1440)
	r.AnchorMin = r.CurrentMin
	r.AnchorAtMs = r.clockNow(nowMs)
	r.TimeScaleMs = scaleMs
	return nil
}

// DayReport is what happened during one in-game day while the player was
// away or the world ticked past it. One report still covers the whole day,
// resolved tick by tick.
type DayReport struct {
	Day    int
	Dawned bool // true only for the tick that actually crossed into Day
	Fired  []PendingEvent
	Risks  []RiskItem // checklist items that triggered
	Missed []MissedThing
	Bills  int64 // obligations deducted
}

// MaxCatchUpDays bounds batch resolution on return.
const MaxCatchUpDays = 60
const maxCatchUpMinutes = MaxCatchUpDays * 1440

// CatchUp advances the run to the minute implied by nowMs, walking every
// 15-minute tick in order so pending events, risks and things the player let
// slide surface at the minute they were due, not all at once. seenMs is the
// last time the player was known to be looking at the screen (a GET poll);
// any tick whose wall-clock moment lands more than 60 real seconds after it
// is an away tick (§3.1 Presence), which is all the bedtime-while-away rule
// needs. It caps at MaxCatchUpDays so a run abandoned for a year does not
// resolve thousands of days on one request; the remainder is dropped and the
// clock re-anchored to the cap, with a system beat recorded. Returns one
// report per day touched.
func (r *Run) CatchUp(nowMs, seenMs int64) []DayReport {
	if r.Status != "active" {
		return nil
	}
	capped := false
	target := r.MinuteAt(nowMs)
	if target-r.CurrentMin > maxCatchUpMinutes {
		r.AnchorMin = r.CurrentMin + maxCatchUpMinutes
		// clockNow, not nowMs: see the note this replaces below.
		r.AnchorAtMs = r.clockNow(nowMs)
		capped = true
		target = r.MinuteAt(nowMs)
	}
	if target <= r.CurrentMin {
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

	// Walk to the next 15-minute grid line, not just +TickMinutes from
	// wherever CurrentMin happens to sit: a caller that left CurrentMin off
	// the grid (a stale save, say) would otherwise never land on a multiple
	// of 60 or 1440 again, and the dawn and hourly checks would never fire
	// (finding). Once the first step lands on the grid, every following step
	// is a full, grid-aligned tick, exactly as before.
	tm := DefaultTuning.TickMinutes
	next := (r.CurrentMin/tm + 1) * tm
	for r.CurrentMin < target {
		dt := next - r.CurrentMin
		r.CurrentMin = next
		r.CurrentDay = int(r.CurrentMin / 1440)
		away := r.WallAtMinute(r.CurrentMin) > seenMs+60_000
		rep := reportFor(r.CurrentDay)
		if r.CurrentMin%1440 == 0 {
			r.dawn(rep)
		}
		r.tick(r.CurrentMin, dt, away, rep)
		next += tm
	}
	if capped {
		r.Log = append(r.Log, LogEntry{Day: r.CurrentDay, Kind: "system",
			Text: "More days went by than anyone counted."})
	}
	return reports
}

// advanceClock jumps the clock straight to t+minutes, the way an action's
// own cost does (a talk, a check, a cup of coffee) rather than walking every
// 15-minute tick the way CatchUp does. CatchUp only runs dawn on the tick
// that lands exactly on a multiple of 1440; a jump that crosses midnight
// without ever landing there skipped that day's dawn — its ledger card,
// salary/obligations and day's deal — entirely (finding, milestone 2
// review). LastDawnDay lets this catch up on it without needing to walk
// every minute in between.
func (r *Run) advanceClock(t, minutes int64) {
	r.CurrentMin = t + minutes
	r.CurrentDay = int(r.CurrentMin / 1440)
	real := r.CurrentDay
	for r.LastDawnDay < real {
		// dawn reads r.CurrentDay for which day it's dealing (dealTemplate's
		// own day-start minute); theFirst instead reads r.CurrentMin's
		// calendar date, which already is the real, final minute throughout
		// this loop. A single jump crossing more than one midnight (an
		// unrealistically large ask or move) would still get every skipped
		// day's ledger and deal, but theFirst's month-end check would run
		// against the final day's date on every iteration rather than each
		// skipped day's own — a ceiling worth an upgrade only once some move
		// can actually span days, not minutes.
		r.CurrentDay = r.LastDawnDay + 1
		r.dawn(&DayReport{Day: r.CurrentDay})
	}
	r.CurrentDay = real
}

// dawn runs everything that happens once, at the start of a new day
// (docs/GAME_SCREEN.md §3.1, §4.6): cups and stress reset, yesterday's ledger
// card, the 1st's salary and obligations, heat and the day's deal of
// arrivals. A paper left unread/unlet-go for two days becomes missed through
// the same generic expiry every other message uses (its IgnoreAfterMin is
// set to that when it's created: addPaper), not a special case here any more.
func (r *Run) dawn(rep *DayReport) {
	rep.Dawned = true
	r.LastDawnDay = r.CurrentDay
	r.Body.CupsToday = 0
	r.Body.StressToday = 0
	r.ledgerCard(r.CurrentDay - 1)
	r.theFirst(rep)
	r.dealDay()
	r.markChapter()
}

// tick runs everything the world may do at minute t: the body, the
// bedtime-while-away rule, an occupying action ending, pending events due by
// now, and (on the hour) risk and missed-thing rolls (§3.1). dt is how many
// minutes actually elapsed to reach t: ordinarily TickMinutes, but shorter
// for the one catch-up step that realigns onto the 15-minute grid.
func (r *Run) tick(t, dt int64, away bool, rep *DayReport) {
	r.maybeBedtime(t, away)
	r.tickBody(t, dt)
	if r.Body.AsleepUntil != 0 && t >= r.Body.AsleepUntil {
		r.wake(t)
	}
	if r.Busy != nil && t >= r.Busy.UntilMin {
		r.endBusy(t)
	}

	for i := range r.Pending {
		ev := &r.Pending[i]
		if ev.Fired || ev.DueMin > t {
			continue
		}
		ev.Fired = true // due events are consumed whether or not they fire
		if ev.Msg != nil {
			r.arriveMessage(t, away, *ev.Msg)
			continue
		}
		if r.Roll(ev.Probability) {
			rep.Fired = append(rep.Fired, *ev)
			r.Log = append(r.Log, LogEntry{Day: r.CurrentDay, Kind: "event", AtMin: t, Text: ev.Description, Source: ev.Source})
			r.addPaper(ev.Description, ev.Source)
		}
	}

	r.expireDue(t)

	if t%60 != 0 {
		return
	}

	if r.Content != nil && r.inOfficeHours(t) && r.Busy != nil && (r.Busy.Kind == "work" || r.Busy.Kind == "move") {
		if r.Roll(DefaultTuning.ManagerNoticeProb) {
			r.startManagerLadder(t)
		}
	}

	for i := range r.Risks {
		ri := &r.Risks[i]
		if ri.Ticked || ri.TriggerProbPerWeek <= 0 || !r.riskApplies(ri) {
			continue
		}
		perHour := 1 - math.Pow(1-clamp01(ri.TriggerProbPerWeek), 1.0/DefaultTuning.RiskWeekHours)
		if r.Roll(perHour) {
			ri.LastTriggeredDay = r.CurrentDay
			ri.Discovered = true
			rep.Risks = append(rep.Risks, *ri)
			// The consequence is best or worst case; the engine rolls 50/50 in v1.
			text := ri.BestCase
			if r.Roll(0.5) {
				text = ri.WorstCase
			}
			r.Log = append(r.Log, LogEntry{Day: r.CurrentDay, Kind: "event", AtMin: t, Text: text, Source: "risk:" + ri.ID})
			r.addPaper(text, "risk:"+ri.ID)
		}
	}

	for i := range r.Missed {
		m := &r.Missed[i]
		if m.Resurfaced || r.CurrentDay-m.Day < DefaultTuning.MissedAfterDays {
			continue
		}
		perHour := 1 - math.Pow(0.92, 1.0/DefaultTuning.MissedDayHours)
		if r.Roll(perHour) {
			m.Resurfaced = true
			rep.Missed = append(rep.Missed, *m)
			r.Log = append(r.Log, LogEntry{Day: r.CurrentDay, Kind: "event", AtMin: t,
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
