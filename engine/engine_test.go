package engine

import (
	"encoding/json"
	"math"
	"testing"
)

func newTestRun() *Run {
	return NewRun("r1", 42, 1_000_000, Player{
		Idea: "invoicing for freelancers", Age: 30, Savings: 500_000, Technical: true,
		Segment:            SegmentB2BSaaS,
		MonthlyObligations: []Obligation{{Label: "rent", Amount: 30_000}, {Label: "EMI", Amount: 20_000}},
	})
}

func TestRNGIsReplayable(t *testing.T) {
	a := newTestRun()
	b := newTestRun()
	for i := 0; i < 100; i++ {
		if a.Float() != b.Float() {
			t.Fatalf("draw %d differs", i)
		}
	}
	// Save/load mid-sequence and continue identically.
	raw, _ := json.Marshal(a)
	var c Run
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		if a.Float() != c.Float() {
			t.Fatalf("post-reload draw %d differs", i)
		}
	}
}

func TestDifferentSeedsDiffer(t *testing.T) {
	a := NewRun("a", 1, 0, Player{})
	b := NewRun("b", 2, 0, Player{})
	same := 0
	for i := 0; i < 100; i++ {
		if a.IntN(1000) == b.IntN(1000) {
			same++
		}
	}
	if same > 5 {
		t.Fatalf("seeds 1 and 2 agreed on %d/100 draws", same)
	}
}

func TestPickHonoursWeights(t *testing.T) {
	r := newTestRun()
	counts := [3]int{}
	for i := 0; i < 10_000; i++ {
		counts[r.Pick([]float64{0.1, 0.3, 0.6})]++
	}
	if counts[2] < counts[1] || counts[1] < counts[0] {
		t.Fatalf("weights not honoured: %v", counts)
	}
	if r.Pick([]float64{0, 0, 0}) != 0 {
		t.Fatal("all-zero weights should pick 0")
	}
}

// ---------- the minute clock (§3.1) ----------

func TestCatchUpResolvesDaysAndBills(t *testing.T) {
	// Day 30 must land on a calendar 1st (§4.6 replaces the old
	// every-30-days rule with the real calendar), so this run starts a day
	// later than newTestRun's (1970-01-02, not -01): 30 days on is 1970-02-01.
	r := NewRun("r1", 42, 1_000_000+86_400_000, Player{
		Idea: "invoicing for freelancers", Age: 30, Savings: 500_000, Technical: true,
		Segment:            SegmentB2BSaaS,
		MonthlyObligations: []Obligation{{Label: "rent", Amount: 30_000}, {Label: "EMI", Amount: 20_000}},
	})
	r.TimeScaleMs = 1000
	reps := r.CatchUp(r.StartedAt+30*1000, 0)
	// Every day the ticks pass through gets a report, even one with nothing
	// in it, exactly as every watch used to (§8's old finding, still true
	// tick by tick): a 30-day jump touches days 0..30.
	if len(reps) != 31 || r.CurrentDay != 30 {
		t.Fatalf("expected 31 day reports (0..30), got %d (day %d)", len(reps), r.CurrentDay)
	}
	if r.World.Money != 500_000-50_000 {
		t.Fatalf("obligations not deducted: %d", r.World.Money)
	}
	last := reps[len(reps)-1]
	if last.Day != 30 || last.Bills != 50_000 {
		t.Fatalf("day 30 report = %+v", last)
	}
	if r.CurrentMin != 60+30*1440 {
		t.Fatalf("expected T=%d, got %d", 60+30*1440, r.CurrentMin)
	}
}

func TestCatchUpIsCapped(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1000
	r.CatchUp(r.StartedAt+10_000*1000, 0)
	if r.CurrentDay != MaxCatchUpDays {
		t.Fatalf("expected cap at day %d, got %d", MaxCatchUpDays, r.CurrentDay)
	}
	// After re-anchoring, a second call at the same time adds nothing.
	if n := len(r.CatchUp(r.StartedAt+10_000*1000, 0)); n != 0 {
		t.Fatalf("re-anchor failed, resolved %d more days", n)
	}
}

func TestSetTimeScaleDoesNotJumpDay(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1000
	now := r.StartedAt + 5*1000
	r.CatchUp(now, 0)
	dayBefore := r.DayAt(now)
	if err := r.SetTimeScale(now, 60_000); err != nil {
		t.Fatal(err)
	}
	next := r.NextDayAtMs(now)
	if r.DayAt(next-1000) != dayBefore || r.DayAt(next) != dayBefore+1 {
		t.Fatalf("time scale change jumped the day: day just before dawn=%d, day at dawn=%d (want %d then %d)",
			r.DayAt(next-1000), r.DayAt(next), dayBefore, dayBefore+1)
	}
}

func TestPendingEventsRollAndSurface(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1000
	r.Apply(Proposal{Pending: []PendingProposal{
		{InDays: 2, Description: "Customer asks for a GST invoice", Probability: 1},
		{InDays: 2, Description: "never happens", Probability: 0},
	}}, Source{Kind: "llm"})
	reps := r.CatchUp(r.StartedAt+3*1000, 0)
	var fired []string
	for _, rep := range reps {
		for _, ev := range rep.Fired {
			fired = append(fired, ev.Description)
		}
	}
	if len(fired) != 1 || fired[0] != "Customer asks for a GST invoice" {
		t.Fatalf("fired = %v", fired)
	}
	if len(r.View().Inbox) != 1 {
		t.Fatalf("expected the event to become a paper, got %d", len(r.View().Inbox))
	}
}

func TestPendingEventFiresAtDueMinNotBefore(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1000 // 1 day = 1000ms, 15 in-game minutes = 1000/1440*15 ≈ 10.4ms
	r.Apply(Proposal{Pending: []PendingProposal{
		{InDays: 5, Description: "the agency calls back", Probability: 1},
	}}, Source{Kind: "llm"})
	r.Pending[0].DueMin = 5*1440 + 300 // pin it to a tick-aligned minute (day 5, 11am)

	msPerMin := float64(r.TimeScaleMs) / 1440
	before := r.StartedAt + int64(float64(r.Pending[0].DueMin-60-15)*msPerMin)
	r.CatchUp(before, 0)
	if r.Pending[0].Fired {
		t.Fatal("event fired before its due minute")
	}

	at := r.StartedAt + int64(float64(r.Pending[0].DueMin-60)*msPerMin)
	reps := r.CatchUp(at, 0)
	var fired bool
	for _, rep := range reps {
		for _, ev := range rep.Fired {
			if ev.Description == "the agency calls back" {
				fired = true
			}
		}
	}
	if !fired {
		t.Fatal("event did not fire on reaching its due minute")
	}
}

// TestDayReportDawnedOnlyOnDayCross: a CatchUp call that only walks ticks
// within the day already current must not report Dawned, or game.catchUp
// would fan out day_advanced several times a day for the same day (finding,
// carried over from the watch-based engine).
func TestDayReportDawnedOnlyOnDayCross(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1440 * 100 // 100ms per in-game minute; T advances 1:1 with (now-StartedAt)/100
	atMinute := func(min int64) int64 { return r.StartedAt + (min-r.AnchorMin)*100 }

	// Walking within day 0 (T runs 60..1439 for a fresh run) must never set
	// Dawned. Checkpoints are multiples of the 15-minute tick (the grid a
	// run that starts at T=60 actually lands on) so none of them overshoots
	// into day 1 the way an arbitrary minute could (§3.1's grain).
	for _, min := range []int64{90, 480, 990, 1425} {
		reps := r.CatchUp(atMinute(min), 0)
		for _, rep := range reps {
			if rep.Dawned {
				t.Fatalf("T=%d (still day 0) reported Dawned: %+v", min, rep)
			}
		}
	}

	// Crossing into day 1 must set Dawned on day 1's report.
	reps := r.CatchUp(atMinute(1440), 0)
	if len(reps) != 1 || reps[0].Day != 1 || !reps[0].Dawned {
		t.Fatalf("expected one Dawned report for day 1, got %+v", reps)
	}

	// Walking further into day 1 must not set Dawned again.
	reps = r.CatchUp(atMinute(1500), 0)
	for _, rep := range reps {
		if rep.Dawned {
			t.Fatalf("further into day 1 reported Dawned again: %+v", rep)
		}
	}
}

// TestSpendMinutesCrossingMidnightStillDawns is the fix for a finding:
// spendMinutes (a talk, an open) jumps CurrentMin straight forward, unlike
// CatchUp's tick-by-tick walk, so a jump that crosses midnight without ever
// landing exactly on it used to skip that day's dawn — its ledger card, cup
// reset and day's deal — entirely.
func TestSpendMinutesCrossingMidnightStillDawns(t *testing.T) {
	r := newTestRun()
	r.CurrentMin = 1410 // 5:30am, day 0
	r.CurrentDay = 0
	r.Body.CupsToday = 3
	r.spendMinutes(1410, 65) // 65 min, landing at 1475: past 1440, never on it
	if r.CurrentMin != 1475 {
		t.Fatalf("CurrentMin = %d, want 1475", r.CurrentMin)
	}
	if r.CurrentDay != 1 {
		t.Fatalf("CurrentDay = %d, want 1", r.CurrentDay)
	}
	if r.LastDawnDay != 1 {
		t.Fatalf("LastDawnDay = %d, want 1: dawn never ran", r.LastDawnDay)
	}
	if r.Body.CupsToday != 0 {
		t.Fatalf("CupsToday = %d, want 0: dawn's reset never ran", r.Body.CupsToday)
	}
	found := false
	for _, e := range r.Log {
		if e.Kind == "ledger" {
			found = true
		}
	}
	if !found {
		t.Fatal("no ledger entry: dawn never ran")
	}

	// A second jump, later the same day, must not dawn again.
	before := len(r.Log)
	r.spendMinutes(r.CurrentMin, 10)
	for _, e := range r.Log[before:] {
		if e.Kind == "ledger" {
			t.Fatal("dawn ran a second time within the same day")
		}
	}
}

// TestCatchUpCapAnchorsAtClockNow: the 60-day cap must anchor at clockNow,
// not raw nowMs, so hitting the cap while paused (e.g. a move that was in
// flight when the player paused, landing after the pause) does not leave the
// clock anchored after the pause point (§8, finding; still true tick by tick).
func TestCatchUpCapAnchorsAtClockNow(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1000
	r.PausedAtMs = r.StartedAt + 100*1000
	landedAt := r.PausedAtMs + 5_000

	reps := r.CatchUp(landedAt, 0)
	// The cap adds exactly MaxCatchUpDays worth of minutes to wherever T was
	// (60, a fresh run's own start), preserving time-of-day rather than
	// landing on a day boundary.
	wantMin := int64(60 + MaxCatchUpDays*1440)
	if r.CurrentDay != MaxCatchUpDays || r.CurrentMin != wantMin {
		t.Fatalf("expected the cap at day %d, T=%d; got day %d, T=%d", MaxCatchUpDays, wantMin, r.CurrentDay, r.CurrentMin)
	}
	if len(reps) == 0 || reps[len(reps)-1].Day != MaxCatchUpDays {
		t.Fatalf("expected the last report to be for the cap day, got %+v", reps)
	}
	last := r.Log[len(r.Log)-1]
	if last.Text != "More days went by than anyone counted." {
		t.Fatalf("cap beat missing or on the wrong day: %+v", last)
	}

	dayBefore := r.DayAt(landedAt)
	if err := r.Resume(landedAt + 10_000); err != nil {
		t.Fatal(err)
	}
	if got := r.DayAt(landedAt + 10_000); got != dayBefore {
		t.Fatalf("resume changed the day: before=%d after=%d", dayBefore, got)
	}
}

func TestTickStampsAtMinOnLogEntries(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1440 * 100 // 100ms per in-game minute
	r.Apply(Proposal{Pending: []PendingProposal{
		{InDays: 1, Description: "an event", Probability: 1},
	}}, Source{Kind: "llm"})
	r.Pending[0].DueMin = 1440 + 60 // day 1, 7am: exactly on a tick

	r.CatchUp(r.StartedAt+(1440+60)*100, 0)
	found := false
	for _, e := range r.Log {
		if e.Text == "an event" {
			found = true
			if e.AtMin != 1440+60 {
				t.Fatalf("expected AtMin %d, got %d", 1440+60, e.AtMin)
			}
		}
	}
	if !found {
		t.Fatal("event never landed in the log")
	}
}

func TestDawnResetsCupsAndStress(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1440 * 100
	r.Body.CupsToday = 3
	r.Body.StressToday = 5
	r.CatchUp(r.StartedAt+1440*100, 0) // cross into day 1
	if r.Body.CupsToday != 0 || r.Body.StressToday != 0 {
		t.Fatalf("dawn did not reset cups/stress: %+v", r.Body)
	}
}

// TestChapterMarksGrowOnlyOnAChange is the Storyline widget's chapter-mark
// history (docs/GAME_SCREEN.md §7.2): NewRun seeds one ideation mark, dawn
// appends a new one only the first day Chapter() actually changed, and never
// again while it holds.
func TestChapterMarksGrowOnlyOnAChange(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1440 * 100
	if len(r.Chapters) != 1 || r.Chapters[0] != (ChapterMark{Day: 0, Name: "ideation"}) {
		t.Fatalf("a fresh run should start with one ideation mark, got %+v", r.Chapters)
	}

	r.CatchUp(r.StartedAt+3*1440*100, 0) // three ordinary dawns, nothing changed
	if len(r.Chapters) != 1 {
		t.Fatalf("no chapter change should add no marks, got %+v", r.Chapters)
	}

	r.World.Build.Phase = 1
	r.CatchUp(r.StartedAt+4*1440*100, 0)
	if len(r.Chapters) != 2 || r.Chapters[1].Name != "building" || r.Chapters[1].Day != r.CurrentDay {
		t.Fatalf("expected a building mark on day %d, got %+v", r.CurrentDay, r.Chapters)
	}

	r.CatchUp(r.StartedAt+5*1440*100, 0) // still building: no further mark
	if len(r.Chapters) != 2 {
		t.Fatalf("still building should add no further mark, got %+v", r.Chapters)
	}

	r.World.Users = 1
	r.CatchUp(r.StartedAt+6*1440*100, 0)
	if len(r.Chapters) != 3 || r.Chapters[2].Name != "zero_to_one" {
		t.Fatalf("expected a zero_to_one mark, got %+v", r.Chapters)
	}
}

// ---------- pause and resume ----------

func TestPauseFreezesTheClock(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1000
	now := r.StartedAt + 600 // 0.6 into day 0
	if err := r.Pause(now); err != nil {
		t.Fatal(err)
	}
	minute := r.MinuteAt(now)
	later := now + 3*24*60*60*1000 // 3 real days later
	if r.MinuteAt(later) != minute {
		t.Fatalf("clock moved while paused: T=%d (was %d)", r.MinuteAt(later), minute)
	}
	// CatchUp resolves in whole 15-minute ticks, so a pause instant that
	// isn't itself tick-aligned is reached by the first tick at or after it,
	// which can overshoot by up to one tick (§3.1's grain); it must never
	// overshoot by more than that, and a second call must not move further.
	r.CatchUp(later, 0)
	if r.CurrentMin < minute || r.CurrentMin >= minute+DefaultTuning.TickMinutes {
		t.Fatalf("CatchUp should stop within one tick of the pause point: T=%d (pause at %d)", r.CurrentMin, minute)
	}
	settledAt := r.CurrentMin
	if reps := r.CatchUp(later, 0); len(reps) != 0 || r.CurrentMin != settledAt {
		t.Fatalf("a second CatchUp moved further past the pause point: T=%d (was %d), %d reports", r.CurrentMin, settledAt, len(reps))
	}
	if err := r.Resume(later); err != nil {
		t.Fatal(err)
	}
	if r.MinuteAt(later) != minute {
		t.Fatalf("resume did not preserve the moment: T=%d (was %d)", r.MinuteAt(later), minute)
	}
}

func TestPauseResumeErrors(t *testing.T) {
	r := newTestRun()
	if err := r.Resume(r.StartedAt); err == nil {
		t.Fatal("resuming a run that isn't paused should error")
	}
	if err := r.Pause(r.StartedAt); err != nil {
		t.Fatal(err)
	}
	if err := r.Pause(r.StartedAt); err == nil {
		t.Fatal("pausing twice should error")
	}
	if err := r.Resume(r.StartedAt); err != nil {
		t.Fatal(err)
	}
	if err := r.Resume(r.StartedAt); err == nil {
		t.Fatal("resuming twice should error")
	}

	r2 := newTestRun()
	if err := r2.PlayerExit("shutdown", ""); err != nil {
		t.Fatal(err)
	}
	if err := r2.Pause(r2.StartedAt); err == nil {
		t.Fatal("pausing an exited run should error")
	}
}

// TestThreeDayPauseLeavesBodyAndMinuteUnchanged is the milestone-1 test named
// in docs/GAME_SCREEN.md §14: pausing must freeze the body along with the
// clock, not just the day counter.
func TestThreeDayPauseLeavesBodyAndMinuteUnchanged(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1000
	r.Body.Energy = 55
	r.Body.Caffeine = 40
	before := r.Body
	minute := r.MinuteAt(r.StartedAt)
	if err := r.Pause(r.StartedAt); err != nil {
		t.Fatal(err)
	}
	later := r.StartedAt + 3*24*60*60*1000
	r.CatchUp(later, 0)
	if r.Body != before {
		t.Fatalf("body changed while paused: before=%+v after=%+v", before, r.Body)
	}
	if r.MinuteAt(later) != minute {
		t.Fatalf("T moved while paused: before=%d after=%d", minute, r.MinuteAt(later))
	}
}

// ---------- the body: coffee, sleep, wake, crash (§3.2-§3.5) ----------

// TestCoffeeFalloffAndCaffeine is the milestone-1 test named in §14: "four
// cups at E 20 give 15, 13.5, 12.15 and 10.93."
func TestCoffeeFalloffAndCaffeine(t *testing.T) {
	r := newTestRun()
	r.Body.Energy = 20
	want := []float64{15, 13.5, 12.15, 10.935}
	for i, w := range want {
		before := r.Body.Energy
		beforeMin := r.CurrentMin
		if _, err := r.Coffee(r.CurrentMin); err != nil {
			t.Fatalf("cup %d: %v", i, err)
		}
		got := r.Body.Energy - before
		if math.Abs(got-w) > 0.01 {
			t.Fatalf("cup %d: gained %.4f, want %.4f", i, got, w)
		}
		if r.Body.Caffeine != float64(i+1)*100 {
			t.Fatalf("cup %d: caffeine = %v, want %d", i, r.Body.Caffeine, (i+1)*100)
		}
		if r.CurrentMin != beforeMin+10 {
			t.Fatalf("cup %d: coffee should cost 10 minutes at once", i)
		}
	}

	// A cup jumps CurrentMin off the 15-minute grid (docs/DECISIONS.md
	// 2026-09-24: instant taps jump the clock by their own minutes); CatchUp
	// must still dawn correctly afterwards rather than never realigning to
	// the grid again (finding, fixed in CatchUp, not here).
	r.TimeScaleMs = 1440 * 1000
	reps := r.CatchUp(r.StartedAt+r.TimeScaleMs, 0)
	dawned := false
	for _, rep := range reps {
		dawned = dawned || rep.Dawned
	}
	if !dawned {
		t.Fatal("the day never dawned after cups: CatchUp is off the 15-minute grid")
	}
}

func TestCoffeeCapsAtEndStop(t *testing.T) {
	r := newTestRun()
	r.Body.DebtMin = 720 // Cap = max(50, 100-2.5*12) = 70
	r.Body.Energy = 65
	if _, err := r.Coffee(r.CurrentMin); err != nil {
		t.Fatal(err)
	}
	if r.Body.Energy != 70 {
		t.Fatalf("coffee should never lift energy past the end-stop: got %v", r.Body.Energy)
	}
}

func TestCoffeeRefusedWhileAsleep(t *testing.T) {
	r := newTestRun()
	r.Body.AsleepUntil = r.CurrentMin + 100
	if _, err := r.Coffee(r.CurrentMin); err != ErrAsleep {
		t.Fatalf("expected ErrAsleep, got %v", err)
	}
}

// TestWakeFormula is the milestone-1 test named in §14: "E 40 at 11 pm after
// 16 h awake, then 8 h asleep: with C 0 the founder wakes at 100, with C 87
// (a 10 pm cup) at 94."
func TestWakeFormula(t *testing.T) {
	sleep8h := func(caffeineAtBed float64) float64 {
		r := newTestRun()
		r.Job.Status = "resigned" // isolate the wake formula from office hours
		r.Body.Energy = 40
		r.Body.AwakeMin = 16 * 60
		r.Body.Caffeine = caffeineAtBed
		t0 := r.CurrentMin
		r.startSleep(t0, t0+480)
		for m := t0; m < t0+480; m += 15 {
			r.tickBody(m+15, 15)
		}
		r.wake(t0 + 480)
		return r.Body.Energy
	}
	if got := sleep8h(0); math.Abs(got-100) > 0.5 {
		t.Fatalf("no cup: wakes at %.2f, want ~100", got)
	}
	if got := sleep8h(87); math.Abs(got-94) > 1.5 {
		t.Fatalf("10pm cup: wakes at %.2f, want ~94", got)
	}
}

func TestNapCreditsHalfAwakeMinutes(t *testing.T) {
	r := newTestRun()
	r.Body.AwakeMin = 200
	t0 := r.CurrentMin
	r.startSleep(t0, t0+60) // a 60-minute nap, below WakeNapMinutes (180)
	r.wake(t0 + 60)
	if r.Body.AwakeMin != 200-2*60 {
		t.Fatalf("nap should credit 2x its length off AwakeMin: got %d", r.Body.AwakeMin)
	}
	if r.Body.DebtMin != 0 {
		t.Fatal("a nap should not touch sleep debt")
	}
}

// TestIdleCrashAtZeroEnergy is the milestone-1 test named in §14: "30 idle
// minutes at E 0 end in a sleep with NoWakeUntil set and the run still
// active."
func TestIdleCrashAtZeroEnergy(t *testing.T) {
	r := newTestRun()
	r.CurrentMin = 1000 // avoid T=0, which collides with ZeroSince's "unset" sentinel
	r.Body.Energy = 0
	for i := 0; i < 2; i++ {
		r.CurrentMin += 15
		r.tick(r.CurrentMin, DefaultTuning.TickMinutes, false, &DayReport{Day: r.CurrentDay})
		if i == 0 && r.Body.AsleepUntil != 0 {
			t.Fatalf("crashed after only %d idle minutes", (i+1)*15)
		}
	}
	if r.Body.AsleepUntil == 0 {
		t.Fatal("expected a crash after 30 idle minutes at E 0")
	}
	if r.Body.NoWakeUntil != r.CurrentMin+DefaultTuning.CrashNoWakeMin {
		t.Fatalf("NoWakeUntil = %d, want %d", r.Body.NoWakeUntil, r.CurrentMin+DefaultTuning.CrashNoWakeMin)
	}
	if r.Status != "active" {
		t.Fatal("a crash must not end the run")
	}
	if err := r.WakeUp(r.Body.AsleepFrom + 10); err != ErrAsleep {
		t.Fatalf("waking inside NoWakeUntil should refuse, got %v", err)
	}
}

func TestBusyTimeDoesNotCountTowardIdleCrash(t *testing.T) {
	r := newTestRun()
	r.CurrentMin = 1000
	r.Body.Energy = 0
	r.Busy = &Busy{Kind: "work", StartMin: r.CurrentMin, UntilMin: r.CurrentMin + 1000}
	for i := 0; i < 6; i++ { // 90 minutes, well past the 30-minute idle threshold
		r.CurrentMin += 15
		r.tick(r.CurrentMin, DefaultTuning.TickMinutes, false, &DayReport{Day: r.CurrentDay})
	}
	if r.Body.AsleepUntil != 0 {
		t.Fatal("busy time must not count toward the idle-at-zero crash timer")
	}
}

// TestFortyHoursAwakeForcesACrash: the second crash trigger (§3.5).
func TestFortyHoursAwakeForcesACrash(t *testing.T) {
	r := newTestRun()
	r.Body.AwakeMin = 40 * 60
	r.Busy = &Busy{Kind: "work", StartMin: r.CurrentMin, UntilMin: r.CurrentMin + 10}
	r.endBusy(r.CurrentMin + 10)
	if r.Body.AsleepUntil == 0 {
		t.Fatal("40 hours awake should force a crash once free")
	}
}

// TestBedtimeWhileAwayReachesSteadyState is the milestone-1 test named in
// §14: "Away for 3 days from 7 pm after a 7 am wake: each night runs 11 pm
// to 7 am, and at 7 am on day 3 E is 100 and DebtMin 0."
func TestBedtimeWhileAwayReachesSteadyState(t *testing.T) {
	r := newTestRun()
	r.Job.Status = "resigned" // office hours are a separate concern (see below)
	r.TimeScaleMs = 1440 * 1000
	target := r.StartedAt + 3*1440*1000 // 3 in-game days later, 7am day 3
	r.CatchUp(target, 0)                // seen=0: always away
	if math.Abs(r.Body.Energy-100) > 0.5 {
		t.Fatalf("energy = %v, want ~100", r.Body.Energy)
	}
	if r.Body.DebtMin > 0.5 {
		t.Fatalf("debt = %v, want ~0", r.Body.DebtMin)
	}
	if r.CurrentMin != 60+3*1440 {
		t.Fatalf("T = %d, want %d", r.CurrentMin, 60+3*1440)
	}
}

func TestBedtimeNeverFiresWhilePresent(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1440 * 1000
	now := func() int64 { return r.StartedAt }
	target := r.StartedAt + 3*1440*1000
	// seen == target: the player is at the screen for the whole span, so no
	// tick is ever "away", and the bedtime rule must never fire.
	r.CatchUp(target, target)
	_ = now
	if r.Body.AsleepUntil != 0 {
		t.Fatal("bedtime-while-away fired while the player was present")
	}
}

// ---------- office hours and the body's other factors (§3.3) ----------

func TestOfficeHoursGateByWeekdayAndHours(t *testing.T) {
	r := newTestRun()
	// Day 0 (1970-01-01) is a Thursday; office hours are 10:00-19:00. T=0 is
	// 6am day 0, so noon day 0 is T=360 and 7am day 0 is T=60.
	if wd := r.Weekday(0); wd.String() != "Thursday" {
		t.Fatalf("test assumes day 0 is a Thursday, got %s", wd)
	}
	weekdayNoon := int64(360)
	if !r.inOfficeHours(weekdayNoon) {
		t.Fatal("noon on a weekday should be office hours")
	}
	weekdayEarly := int64(60) // 7am
	if r.inOfficeHours(weekdayEarly) {
		t.Fatal("7am should be before office hours")
	}
	saturdayNoon := weekdayNoon + 2*1440 // Thursday+2 = Saturday
	if r.inOfficeHours(saturdayNoon) {
		t.Fatal("noon on a Saturday should not be office hours")
	}
	r.Job.Status = "resigned"
	if r.inOfficeHours(weekdayNoon) {
		t.Fatal("a resigned founder has no office hours")
	}
}

func TestAwakeDrainDoublesInOfficeHours(t *testing.T) {
	weekdayNoon := int64(360)
	r := newTestRun()
	r.Body.Energy = 90
	r.tickBody(weekdayNoon, 60) // 1 hour, in office hours
	inOffice := 90 - r.Body.Energy

	r2 := newTestRun()
	r2.Job.Status = "resigned"
	r2.Body.Energy = 90
	r2.tickBody(weekdayNoon, 60)
	outOfOffice := 90 - r2.Body.Energy

	if math.Abs(inOffice-2*outOfOffice) > 0.001 {
		t.Fatalf("office hours should double the awake drain: in office %.3f, outside %.3f", inOffice, outOfOffice)
	}
}

func TestNightFactorMakesActionsCostMore(t *testing.T) {
	r := newTestRun()
	r.Job.Status = "resigned"
	night := int64(1200) // 2am
	day := int64(480)    // 2pm
	_, _, fnNight, _, mNight, _ := r.factors(night, "move")
	_, _, fnDay, _, mDay, _ := r.factors(day, "move")
	if fnNight <= fnDay {
		t.Fatalf("night factor should exceed the day factor: night=%v day=%v", fnNight, fnDay)
	}
	if mNight <= mDay {
		t.Fatalf("M should be higher at night: night=%v day=%v", mNight, mDay)
	}
}

func TestOverdraftCreatesSleepDebtAndNeverGoesNegative(t *testing.T) {
	r := newTestRun()
	r.Body.Energy = 2
	r.spendEnergy(10) // 8 unpaid
	if r.Body.Energy != 0 {
		t.Fatalf("energy should floor at 0, got %v", r.Body.Energy)
	}
	if r.Body.DebtMin != DefaultTuning.OverdraftDebtMult*8 {
		t.Fatalf("debt = %v, want %v", r.Body.DebtMin, DefaultTuning.OverdraftDebtMult*8)
	}
}

func TestCapLowersWithSleepDebt(t *testing.T) {
	r := newTestRun()
	if r.Cap() != 100 {
		t.Fatalf("cap with no debt should be 100, got %v", r.Cap())
	}
	r.Body.DebtMin = 1440 // a full day of debt
	if got := r.Cap(); got != DefaultTuning.CapFloor {
		t.Fatalf("cap should floor at %v with a full day of debt, got %v", DefaultTuning.CapFloor, got)
	}
}

// ---------- moves: minutes, strain, slip (§3.3-§3.4) ----------

// TestMoveCostAtDifferentEnergy is the milestone-1 test named in §14: "A
// move with fresh 60 and 'Give it 60' takes 60 min either way, but costs 5
// energy at E 90 and 9.3 at E 20, where the prompt's budget is 42 fresh
// minutes [at E 20]."
func TestMoveCostAtDifferentEnergy(t *testing.T) {
	run := func(energy float64) (minutes int64, cost float64, fresh float64) {
		r := newTestRun()
		r.Job.Status = "resigned" // isolate the E/M/S formula from office hours
		r.Body.Energy = energy
		ms := r.BeginMove(r.CurrentMin, 60)
		before := r.Body.Energy
		res := r.Apply(Proposal{Minutes: 60, M: ms.M, S: ms.S, GiveMin: ms.GiveMin, StartMin: ms.StartMin}, Source{Kind: "llm"})
		return res.Minutes, before - r.Body.Energy, ms.FreshMinutes()
	}

	minutes90, cost90, _ := run(90)
	if minutes90 != 60 {
		t.Fatalf("at E90: minutes = %d, want 60", minutes90)
	}
	if math.Abs(cost90-5) > 0.05 {
		t.Fatalf("at E90: cost = %v, want 5", cost90)
	}

	minutes20, cost20, fresh20 := run(20)
	if minutes20 != 60 {
		t.Fatalf("at E20: minutes = %d, want 60 (capped by Give it)", minutes20)
	}
	if math.Abs(cost20-9.2857) > 0.01 {
		t.Fatalf("at E20: cost = %v, want ~9.29", cost20)
	}
	if math.Abs(fresh20-42) > 0.1 {
		t.Fatalf("at E20: fresh budget = %v, want 42", fresh20)
	}
}

// TestStrainIsClampedAndAddedToCost is the milestone-1 test named in §14:
// "strain +50 costs 8 more and −50 gives back 4."
func TestStrainIsClampedAndAddedToCost(t *testing.T) {
	if got := clampStrain(50); got != DefaultTuning.StrainMax {
		t.Fatalf("clampStrain(50) = %v, want %v", got, DefaultTuning.StrainMax)
	}
	if got := clampStrain(-50); got != DefaultTuning.StrainMin {
		t.Fatalf("clampStrain(-50) = %v, want %v", got, DefaultTuning.StrainMin)
	}

	baseline := func(strain float64) float64 {
		r := newTestRun()
		r.Job.Status = "resigned"
		before := r.Body.Energy
		r.Apply(Proposal{Minutes: 10, Strain: strain, M: 1, S: 1, GiveMin: 0, StartMin: r.CurrentMin}, Source{Kind: "llm"})
		return before - r.Body.Energy
	}
	plain := baseline(0)
	if got := baseline(50) - plain; math.Abs(got-8) > 0.001 {
		t.Fatalf("strain +50 (clamped to 8) should cost 8 more, cost %v more", got)
	}
	if got := plain - baseline(-50); math.Abs(got-4) > 0.001 {
		t.Fatalf("strain -50 (clamped to -4) should give back 4, gave back %v", got)
	}
}

// TestApplyMoveClampsGiveMinAsLongAsItTakes is the fix for a finding:
// GiveMin <= 0 ("as long as it takes") must cap at AsLongAsMinutes rather
// than run uncapped, and an oversized GiveMin (whatever a client's own
// request happened to carry) must clamp to the same budget, not the minutes
// themselves.
func TestApplyMoveClampsGiveMinAsLongAsItTakes(t *testing.T) {
	r := newTestRun()
	r.Job.Status = "resigned"
	res := r.Apply(Proposal{Minutes: 6000, M: 1, S: 1, GiveMin: 0, StartMin: r.CurrentMin}, Source{Kind: "llm"})
	if res.Minutes != DefaultTuning.AsLongAsMinutes {
		t.Fatalf("as long as it takes: minutes = %d, want the budget %d", res.Minutes, DefaultTuning.AsLongAsMinutes)
	}

	r2 := newTestRun()
	r2.Job.Status = "resigned"
	res2 := r2.Apply(Proposal{Minutes: 6000, M: 1, S: 1, GiveMin: 6000, StartMin: r2.CurrentMin}, Source{Kind: "llm"})
	if res2.Minutes != DefaultTuning.AsLongAsMinutes {
		t.Fatalf("an oversized GiveMin: minutes = %d, want clamped to %d", res2.Minutes, DefaultTuning.AsLongAsMinutes)
	}
}

// TestPluginCannotSpendMinutes is the milestone-1 test named in §14: "a
// plugin's minutes is rejected."
func TestPluginCannotSpendMinutes(t *testing.T) {
	r := newTestRun()
	before := r.Body.Energy
	res := r.Apply(Proposal{Minutes: 30, Strain: 5}, Source{Kind: "plugin", Name: "notepad"})
	if len(res.Rejected) == 0 {
		t.Fatal("expected the minutes/strain to be rejected from a plugin")
	}
	if r.Body.Energy != before || r.Busy != nil {
		t.Fatal("a plugin must not spend the player's time or energy")
	}
}

// TestSlipWeighting is the milestone-1 test named in §14: "Over 200 seeds
// the slip branch is picked 75 ± 7% of the time at E 0 and 50 ± 7% at E 90."
func TestSlipWeighting(t *testing.T) {
	frac := func(energy float64, seeds int) float64 {
		hits := 0
		p := Proposal{Outcomes: []Outcome{
			{Weight: 1, Narration: "a slip", Slip: true},
			{Weight: 1, Narration: "no slip"},
		}}
		for seed := 0; seed < seeds; seed++ {
			r := NewRun("s", int64(seed), 0, Player{})
			r.Body.Energy = energy
			res := r.Apply(p, Source{Kind: "llm"})
			if res.ChosenOutcome == 0 {
				hits++
			}
		}
		return float64(hits) / float64(seeds)
	}
	if got := frac(0, 200); got < 0.68 || got > 0.82 {
		t.Fatalf("slip fraction at E0 = %.3f, want 0.75 ± 0.07", got)
	}
	if got := frac(90, 200); got < 0.43 || got > 0.57 {
		t.Fatalf("slip fraction at E90 = %.3f, want 0.50 ± 0.07", got)
	}
}

// TestMoveAppliedBeforeUntilMinAndWorldKeepsTicking is the milestone-1 test
// named in §14: "An own-words move is applied before UntilMin, and an
// arrival due mid-move shows while the founder is busy."
func TestMoveAppliedBeforeUntilMinAndWorldKeepsTicking(t *testing.T) {
	r := newTestRun()
	r.Job.Status = "resigned"
	r.TimeScaleMs = 1440 * 1000
	start := r.CurrentMin
	ms := r.BeginMove(start, 0) // as long as it takes
	res := r.Apply(Proposal{Minutes: 120, M: ms.M, S: ms.S, GiveMin: ms.GiveMin, StartMin: ms.StartMin}, Source{Kind: "llm"})
	if res.Minutes != 120 {
		t.Fatalf("expected a 120-minute move, got %d", res.Minutes)
	}
	// Busy (and its UntilMin) exists the instant Apply returns: it is not
	// waiting for a tick to notice the move landed.
	if r.Busy == nil || r.Busy.UntilMin != start+120 {
		t.Fatalf("Busy not set immediately: %+v", r.Busy)
	}

	r.Pending = append(r.Pending, PendingEvent{ID: "ev-1", DueMin: start + 30, Description: "a call comes in", Probability: 1})
	// The world no longer holds for a move in flight (§3.1): catching up 60
	// minutes into a 120-minute move must still process the due arrival.
	r.CatchUp(r.StartedAt+int64(60)*1000, r.StartedAt+int64(60)*1000)
	if !r.Pending[0].Fired {
		t.Fatal("an arrival due mid-move should fire while the founder is busy")
	}
	if r.Busy == nil {
		t.Fatal("the move should still be in progress 60 of its 120 minutes in")
	}
}

// TestApplyMoveKeepsProvisionalBusyPushedWhileThinking guards a finding: the
// game layer records a provisional Busy at BeginMove and pushes it back
// (pushBusy) for whatever the player does while the model still thinks
// (Accept a call, a coffee...); landing the real move must add that pushed
// time to the new Busy rather than silently discard it.
func TestApplyMoveKeepsProvisionalBusyPushedWhileThinking(t *testing.T) {
	r := newTestRun()
	r.Job.Status = "resigned"
	start := r.CurrentMin
	ms := r.BeginMove(start, 0)
	// The game layer's provisional Busy, then 45 minutes pushed onto it by
	// something the player did mid-think (a coffee, answering a call).
	r.Busy = &Busy{Kind: "move", StartMin: start, UntilMin: start}
	r.pushBusy(45)

	res := r.Apply(Proposal{Minutes: 15, M: ms.M, S: ms.S, GiveMin: ms.GiveMin, StartMin: ms.StartMin}, Source{Kind: "llm"})
	if res.Minutes != 15 {
		t.Fatalf("expected a 15-minute move, got %d", res.Minutes)
	}
	want := start + 15 + 45
	if r.Busy == nil || r.Busy.UntilMin != want {
		t.Fatalf("UntilMin = %v, want %d (the move's own 15 plus the 45 already pushed)", r.Busy, want)
	}
}

// ---------- work sessions (§3.4) ----------

func TestWorkSessionCostsEnergyAndOccupies(t *testing.T) {
	r := newTestRun()
	r.Job.Status = "resigned"
	before := r.Body.Energy
	t0 := r.CurrentMin
	if err := r.Work(t0, 120); err != nil {
		t.Fatal(err)
	}
	if r.Busy == nil || r.Busy.Kind != "work" || r.Busy.UntilMin != t0+120 {
		t.Fatalf("Busy not set correctly: %+v", r.Busy)
	}
	// M=1 here (fresh run, no debt/caffeine): (2 + 5*120/60)*1 = 12, spread
	// over the 120 minutes.
	wantDrain := 12.0 / 120
	if math.Abs(r.Busy.Drain-wantDrain) > 1e-9 {
		t.Fatalf("drain = %v, want %v", r.Busy.Drain, wantDrain)
	}
	for m := t0; m < t0+120; m += 15 {
		r.tick(m+15, DefaultTuning.TickMinutes, false, &DayReport{Day: r.CurrentDay})
	}
	if math.Abs((before-r.Body.Energy)-12) > 0.01 {
		t.Fatalf("total energy spent = %v, want 12", before-r.Body.Energy)
	}
	if r.Busy != nil {
		t.Fatal("the session should have ended")
	}
}

func TestWorkRefusedWhileBusyOrAsleep(t *testing.T) {
	r := newTestRun()
	r.Busy = &Busy{Kind: "move", StartMin: r.CurrentMin, UntilMin: r.CurrentMin + 10}
	if err := r.Work(r.CurrentMin, 60); err != ErrBusy {
		t.Fatalf("expected ErrBusy, got %v", err)
	}
	r.Busy = nil
	r.Body.AsleepUntil = r.CurrentMin + 500
	r.Body.NoWakeUntil = r.CurrentMin + 500 // inside a crash window
	if err := r.Work(r.CurrentMin, 60); err != ErrAsleep {
		t.Fatalf("expected ErrAsleep inside NoWakeUntil, got %v", err)
	}
}

func TestActionWakesTheFounderUnlessInCrashWindow(t *testing.T) {
	r := newTestRun()
	r.Body.AsleepUntil = r.CurrentMin + 500
	r.Body.AsleepFrom = r.CurrentMin - 100
	if err := r.Work(r.CurrentMin, 60); err != nil {
		t.Fatalf("an action should wake the founder first, got %v", err)
	}
	if r.Body.AsleepUntil != 0 {
		t.Fatal("the founder should be awake now")
	}
}

// ---------- sleep and "get up" (§3.5) ----------

func TestSleepBounds(t *testing.T) {
	r := newTestRun()
	if err := r.Sleep(r.CurrentMin, r.CurrentMin+19); err == nil {
		t.Fatal("19 minutes is below the 20-minute floor")
	}
	if err := r.Sleep(r.CurrentMin, r.CurrentMin+721); err == nil {
		t.Fatal("721 minutes is above the 12-hour ceiling")
	}
	if err := r.Sleep(r.CurrentMin, r.CurrentMin+480); err != nil {
		t.Fatal(err)
	}
	if r.Body.AsleepUntil == 0 {
		t.Fatal("sleep did not take effect")
	}
}

func TestSleepRefusedWhileBusyOrAlreadyAsleep(t *testing.T) {
	r := newTestRun()
	r.Busy = &Busy{Kind: "work", StartMin: r.CurrentMin, UntilMin: r.CurrentMin + 10}
	if err := r.Sleep(r.CurrentMin, r.CurrentMin+480); err != ErrBusy {
		t.Fatalf("expected ErrBusy, got %v", err)
	}
	r.Busy = nil
	_ = r.Sleep(r.CurrentMin, r.CurrentMin+480)
	if err := r.Sleep(r.CurrentMin, r.CurrentMin+480); err != ErrAsleep {
		t.Fatalf("expected ErrAsleep, got %v", err)
	}
}

func TestGetUpEndsSleepEarlyButNotDuringACrash(t *testing.T) {
	r := newTestRun()
	_ = r.Sleep(r.CurrentMin, r.CurrentMin+480)
	if err := r.WakeUp(r.CurrentMin + 100); err != nil {
		t.Fatal(err)
	}
	if r.Body.AsleepUntil != 0 {
		t.Fatal("Get up should end sleep early")
	}

	r.crash(r.CurrentMin)
	if err := r.WakeUp(r.Body.AsleepFrom + 10); err != ErrAsleep {
		t.Fatalf("waking inside NoWakeUntil should refuse, got %v", err)
	}
	if err := r.WakeUp(r.Body.NoWakeUntil + 1); err != nil {
		t.Fatalf("waking after NoWakeUntil should succeed, got %v", err)
	}
}

// ---------- coffee/bank-check pushing an occupying action back (§3.4) ----------

func TestCoffeeWhileBusyPushesUntilMinBack(t *testing.T) {
	r := newTestRun()
	t0 := r.CurrentMin
	r.Busy = &Busy{Kind: "work", StartMin: t0, UntilMin: t0 + 60}
	if _, err := r.Coffee(t0); err != nil {
		t.Fatal(err)
	}
	if r.Busy.UntilMin != t0+60+DefaultTuning.CoffeeMinutes {
		t.Fatalf("UntilMin = %d, want %d", r.Busy.UntilMin, t0+60+DefaultTuning.CoffeeMinutes)
	}
}

// ---------- money, exit, chips, papers, leak-safety: unaffected by the clock rewrite ----------

func TestLLMCannotMintMoney(t *testing.T) {
	r := newTestRun()
	res := r.Apply(Proposal{Narration: "A VC wires you money.", Deltas: []Delta{{Op: "money_add", Amount: 10_000_000}}}, Source{Kind: "llm"})
	if len(res.Rejected) != 1 || r.World.Money != 500_000 {
		t.Fatalf("mint not rejected: %+v money=%d", res.Rejected, r.World.Money)
	}
	res = r.Apply(Proposal{Deltas: []Delta{{Op: "money_add", Amount: -600_000}}}, Source{Kind: "llm"})
	if len(res.Rejected) != 1 || r.World.Money != 500_000 {
		t.Fatalf("overspend not rejected: %+v", res.Rejected)
	}
}

func TestPluginsCannotTouchCoreState(t *testing.T) {
	r := newTestRun()
	src := Source{Kind: "plugin", Name: "notepad"}
	beforeEnergy := r.Body.Energy
	res := r.Apply(Proposal{
		Minutes:   30,
		Narration: "plugins do not narrate",
		Deltas: []Delta{
			{Op: "money_add", Amount: -1},
			{Op: "users_add", Amount: 5},
			{Op: "metric_set", Key: "signups", Amount: 3},       // not namespaced
			{Op: "metric_set", Key: "notepad.notes", Amount: 3}, // ok
		},
		Todos:   []string{"Call the CA"},
		Pending: []PendingProposal{{InDays: 1, Description: "Alarm: follow up with agency", Probability: 1}},
		NPCs:    []NPCProposal{{Name: "Ravi", Relation: "friend"}},
	}, src)
	if r.World.Money != 500_000 || r.World.Users != 0 || r.Body.Energy != beforeEnergy || r.Busy != nil {
		t.Fatal("plugin changed core state")
	}
	if len(res.Applied) != 1 || res.Applied[0].Key != "notepad.notes" {
		t.Fatalf("applied = %+v", res.Applied)
	}
	if len(res.Rejected) != 5 { // minutes, narration, money, users, metric
		t.Fatalf("expected 5 rejections, got %d: %+v", len(res.Rejected), res.Rejected)
	}
	if len(r.Inbox) != 1 || len(r.Pending) != 1 || len(r.NPCs) != 1 {
		t.Fatal("plugin additions not applied")
	}
}

func TestOutcomeChoiceIsSeeded(t *testing.T) {
	p := Proposal{Outcomes: []Outcome{
		{Weight: 1, Narration: "agency ghosts you"},
		{Weight: 1, Narration: "agency delivers", Deltas: []Delta{{Op: "build_phase_add", Amount: 1}}},
	}}
	a := newTestRun()
	b := newTestRun()
	for i := 0; i < 20; i++ {
		ra := a.Apply(p, Source{Kind: "llm"})
		rb := b.Apply(p, Source{Kind: "llm"})
		if ra.ChosenOutcome != rb.ChosenOutcome {
			t.Fatalf("turn %d: same seed chose different outcomes", i)
		}
	}
}

func TestViewHidesChecklistUntilDiscoveredAndLookCosts(t *testing.T) {
	r := newTestRun()
	r.Risks = []RiskItem{{ID: "gst", Label: "No GSTIN"}}
	if len(r.View().KnownRisks) != 0 {
		t.Fatal("hidden risk leaked")
	}
	r.Apply(Proposal{Deltas: []Delta{{Op: "risk_discover", Key: "gst"}}}, Source{Kind: "llm"})
	if len(r.View().KnownRisks) != 1 {
		t.Fatal("discovered risk not shown")
	}
	if r.View().Money != nil {
		t.Fatal("money shown without pin")
	}
	before := r.CurrentMin
	if _, err := r.Look(r.CurrentMin); err != nil {
		t.Fatal(err)
	}
	if r.CurrentMin != before+3 {
		t.Fatal("checking balance should cost 3 minutes")
	}
}

func TestLookIsFreeAndSilentWhenPinned(t *testing.T) {
	r := newTestRun()
	r.Apply(Proposal{Deltas: []Delta{{Op: "pin", Key: "money"}}}, Source{Kind: "engine"})
	before := r.CurrentMin
	logsBefore := len(r.Log)
	if _, err := r.Look(r.CurrentMin); err != nil {
		t.Fatal(err)
	}
	if r.CurrentMin != before {
		t.Fatal("a pinned look should cost no time")
	}
	if len(r.Log) != logsBefore {
		t.Fatal("a pinned look should make no log entry")
	}
}

func TestOnlyFounderEndsRun(t *testing.T) {
	r := newTestRun()
	if err := r.PlayerExit("shutdown", "burnt out"); err != nil {
		t.Fatal(err)
	}
	if r.Status != "exited" || r.Exit.Note != "burnt out" {
		t.Fatal("exit not recorded")
	}
	res := r.Apply(Proposal{Narration: "x"}, Source{Kind: "llm"})
	if len(res.Rejected) == 0 {
		t.Fatal("exited run accepted a proposal")
	}
}

func TestLLMCannotExitTheRun(t *testing.T) {
	r := newTestRun()
	res := r.Apply(Proposal{Narration: "x", Deltas: []Delta{{Op: "exit", Text: "shutdown"}}}, Source{Kind: "llm"})
	if r.Status == "exited" {
		t.Fatal("an LLM-sourced exit delta ended the run; only the founder may")
	}
	if len(res.Rejected) == 0 {
		t.Fatal("expected the exit delta to be rejected")
	}
}

func TestChangesWhitelist(t *testing.T) {
	r := newTestRun()
	r.Risks = []RiskItem{{ID: "gst", Label: "No GSTIN"}}
	r.NPCs = []NPC{{ID: "npc-1", Name: "Papa", Relation: "father"}}

	r.Apply(Proposal{
		Narration: "A quiet day.",
		Deltas: []Delta{
			{Op: "hidden_issue_add", Text: "a bug nobody noticed"},
			{Op: "risk_discover", Key: "gst"},
			{Op: "risk_tick", Key: "gst"},
			{Op: "npc_disposition", Key: "npc-1", Percent: 0.2},
			{Op: "build_phase_add", Amount: 1},
			{Op: "money_add", Amount: -100}, // unpinned
		},
	}, Source{Kind: "llm"})
	if entry := r.Log[len(r.Log)-1]; len(entry.Changes) != 0 {
		t.Fatalf("hidden, risk, disposition and unpinned money deltas should yield no chips, got %v", entry.Changes)
	}

	r.Apply(Proposal{Deltas: []Delta{{Op: "pin", Key: "money"}}}, Source{Kind: "engine"})
	r.Apply(Proposal{Narration: "Payday.", Deltas: []Delta{{Op: "money_add", Amount: 500}}}, Source{Kind: "llm"})
	entry := r.Log[len(r.Log)-1]
	if len(entry.Changes) != 1 || entry.Changes[0] != "+₹500" {
		t.Fatalf("a pinned money_add should yield one chip, got %v", entry.Changes)
	}
}

func TestLetGoRecordsMissedThing(t *testing.T) {
	r := newTestRun()
	r.addPaper("Call the CA", "llm")
	if err := r.LetGo(0); err != nil {
		t.Fatal(err)
	}
	if r.Inbox[0].State != MsgLetGo {
		t.Fatal("paper not dismissed")
	}
	if len(r.Missed) != 1 || r.Missed[0].What != "Call the CA" {
		t.Fatalf("missed thing not recorded: %+v", r.Missed)
	}
	if err := r.LetGo(0); err == nil {
		t.Fatal("letting go an already-closed paper should error")
	}
}

func TestCloseTodoViaAboutAndTodoClose(t *testing.T) {
	r := newTestRun()
	r.addPaper("Reply to Meera", "llm")
	r.addPaper("Chase the agency", "llm")
	if err := r.CloseMessage(0); err != nil {
		t.Fatal(err)
	}
	if r.Inbox[0].State != MsgAnswered {
		t.Fatal("paper taken up was not closed")
	}

	res := r.Apply(Proposal{Narration: "x", Deltas: []Delta{{Op: "todo_close", Key: "t1"}}}, Source{Kind: "llm"})
	if len(res.Rejected) != 0 {
		t.Fatalf("todo_close rejected: %+v", res.Rejected)
	}
	if r.Inbox[1].State != MsgAnswered {
		t.Fatal("todo_close did not close its paper")
	}
}

func TestPluginsCannotUseTodoClose(t *testing.T) {
	r := newTestRun()
	r.addPaper("Reply to Meera", "llm")
	res := r.Apply(Proposal{Deltas: []Delta{{Op: "todo_close", Key: "t0"}}}, Source{Kind: "plugin", Name: "notepad"})
	if len(res.Rejected) != 1 {
		t.Fatalf("expected todo_close to be rejected from a plugin: %+v", res.Rejected)
	}
	if r.Inbox[0].State == MsgAnswered {
		t.Fatal("plugin closed a paper")
	}
}

// ---------- migrating a run saved before the minute clock (§10) ----------

func TestMigrateOldRunShape(t *testing.T) {
	// A run as the watch-based engine would have saved it: no start_date,
	// body or job, current_watch and anchor_day instead of the fields Run
	// now has.
	old := []byte(`{
		"id": "old1", "seed": 7, "started_at": 1000000,
		"time_scale_ms": 3600000, "anchor_day": 3, "current_day": 5, "current_watch": 2,
		"status": "active", "player": {"idea": "x"}, "world": {"money": 42},
		"pending": [{"id": "ev-1", "due_day": 6, "due_watch": 1, "source": "llm", "description": "callback", "probability": 1}]
	}`)
	var r Run
	if err := json.Unmarshal(old, &r); err != nil {
		t.Fatal(err)
	}
	r.Migrate(old)

	if r.StartDate == "" {
		t.Fatal("StartDate not backfilled")
	}
	// day 5, watch 2 resolved -> 3rd 360-min block, one tick short of it so
	// the next catch-up still crosses any boundary that lands on (finding).
	if want := int64(5)*1440 + 360*3 - DefaultTuning.TickMinutes; r.CurrentMin != want {
		t.Fatalf("CurrentMin = %d, want %d", r.CurrentMin, want)
	}
	if len(r.Pending) != 1 || r.Pending[0].DueMin != 6*1440+360*1 {
		t.Fatalf("pending DueMin not migrated from due_day/due_watch: %+v", r.Pending)
	}
	if r.AnchorMin != 3*1440 {
		t.Fatalf("AnchorMin = %d, want %d", r.AnchorMin, 3*1440)
	}
	if r.Body.Energy != 80 {
		t.Fatalf("Body not reset to a fresh E80: %+v", r.Body)
	}
	if r.Job.Status != "employed" || r.Job.From != 600 || r.Job.To != 1140 {
		t.Fatalf("Job not defaulted: %+v", r.Job)
	}
	if r.World.Money != 42 {
		t.Fatal("an ordinary field (money) should survive the plain Unmarshal untouched")
	}

	// A no-op on a current-shape run (StartDate already set).
	r.Body.Energy = 12 // a value Migrate would clobber if it ran again
	r.Migrate(old)
	if r.Body.Energy != 12 {
		t.Fatal("Migrate should be a no-op once StartDate is set")
	}
}

// TestMigrateConvertsTodosEvenWithStartDateAlreadySet is the fix for a
// finding: Migrate returned before converting `todos` whenever StartDate was
// already set, which is true of every run saved by milestone 1 (the minute
// clock, and so StartDate, already existed then) that still had a `todos`
// array, since Inbox didn't exist yet — losing every open todo on load. It
// also checks LastDawnDay is backfilled from the day already reached, so the
// same load doesn't replay every dawn since day 1 at once (a second,
// unrelated new-field migration finding this same review raised).
func TestMigrateConvertsTodosEvenWithStartDateAlreadySet(t *testing.T) {
	old := []byte(`{
		"id": "old2", "seed": 7, "started_at": 1000000, "start_date": "2026-01-01",
		"time_scale_ms": 3600000, "current_min": 7200, "current_day": 5,
		"status": "active", "player": {"idea": "x"}, "world": {"money": 42},
		"todos": [
			{"day": 1, "text": "open todo", "source": "llm"},
			{"day": 2, "text": "done todo", "source": "llm", "done": true},
			{"day": 3, "text": "dismissed todo", "source": "llm", "dismissed": true}
		]
	}`)
	var r Run
	if err := json.Unmarshal(old, &r); err != nil {
		t.Fatal(err)
	}
	if r.StartDate == "" {
		t.Fatal("fixture should already look like a milestone-1 save (StartDate set)")
	}
	r.Migrate(old)

	if len(r.Inbox) != 3 {
		t.Fatalf("expected all 3 todos converted to papers, got %+v", r.Inbox)
	}
	byText := map[string]Message{}
	for _, m := range r.Inbox {
		byText[m.Text] = m
	}
	if byText["open todo"].State != MsgUnread {
		t.Fatalf("an open todo should stay open: %+v", byText["open todo"])
	}
	if byText["done todo"].State != MsgAnswered {
		t.Fatalf("a done todo should stay closed: %+v", byText["done todo"])
	}
	if byText["dismissed todo"].State != MsgLetGo {
		t.Fatalf("a dismissed todo should stay let go: %+v", byText["dismissed todo"])
	}

	if r.LastDawnDay != 5 {
		t.Fatalf("LastDawnDay = %d, want 5 (the day already reached, so nothing replays)", r.LastDawnDay)
	}

	// A run that already has Inbox entries of its own is untouched (the
	// StartDate-shape guard on the rest of Migrate is unaffected).
	r.Inbox = append(r.Inbox, Message{Channel: "paper", Text: "already migrated"})
	r.Migrate(old)
	if len(r.Inbox) != 4 {
		t.Fatalf("todos should not convert again once Inbox is non-empty: %+v", r.Inbox)
	}
}

func TestViewIsLeakSafe(t *testing.T) {
	r := newTestRun()
	r.NPCs = []NPC{{ID: "npc-1", Name: "Papa", Relation: "father", Disposition: 0.7, Source: "player", Archetype: "practical_parent"}}
	r.addPaper("GST notice", "risk:gst")
	r.addPaper("Notepad reminder", "plugin:notepad")
	// A message no app has opened yet: its subject/text/ask must not appear
	// in the view at all (§13's "Left out"), whatever channel or hidden
	// fields it carries.
	r.Inbox = append(r.Inbox, Message{Channel: "email", From: "npc-1", Subject: "secret subject", Text: "secret text",
		Ask: &Ask{Question: "secret question?"}, State: MsgUnread, Ladder: "family", Rung: 2, Template: "family.checkin"})
	r.Log = []LogEntry{
		{Day: 0, Kind: "narration", Text: "x", Source: "llm"},
		{Day: 0, Kind: "event", Text: "y", Source: "risk:gst"},
		{Day: 0, Kind: "system", Text: "z", Source: "missed"},
		{Day: 0, Kind: "narration", Text: "w", Source: "plugin:notepad"},
	}
	v := r.View()

	if v.KnownNPCs[0].Disposition != 0 || v.KnownNPCs[0].Source != "" || v.KnownNPCs[0].Archetype != "" {
		t.Fatalf("npc leaked: %+v", v.KnownNPCs[0])
	}
	if v.Inbox[0].ID != "t0" {
		t.Fatalf("paper 0 id wrong: %+v", v.Inbox[0])
	}
	if v.Inbox[1].ID != "t1" {
		t.Fatalf("paper 1 id wrong: %+v", v.Inbox[1])
	}
	for _, e := range v.Log {
		if e.Source != "" && e.Source != "plugin:notepad" {
			t.Fatalf("log source leaked: %q", e.Source)
		}
	}
	unread := v.Inbox[2]
	if unread.Subject != "" || unread.Text != "" || unread.Ask != nil {
		t.Fatalf("an unopened message leaked its content: %+v", unread)
	}
}
