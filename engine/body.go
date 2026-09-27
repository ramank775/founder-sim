package engine

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// Body is the founder's physical state: energy, caffeine and sleep debt
// (docs/GAME_SCREEN.md §3.2-§3.3). Every field is hidden from the player and
// from plugins (§3.6); the API layer turns it into a bar, a band and a mood.
type Body struct {
	Energy   float64 `json:"energy"`   // 0..Cap()
	Caffeine float64 `json:"caffeine"` // mg; a cup is 100
	DebtMin  float64 `json:"debt_min"` // sleep debt, 0..1440 minutes

	AwakeMin int64 `json:"awake_min"`

	// AsleepFrom/AsleepUntil bound the current sleep, in T. AsleepUntil 0
	// means awake. CaffeineAtBed is the caffeine level captured the instant
	// sleep began: the wake formula (§3.5) needs it, and by wake time
	// Caffeine itself has decayed through the whole night, so it must be
	// remembered separately (not itself part of the documented struct
	// literal in §3.2, but required to implement §3.5's C_bed; a report
	// choice, since nothing else about Body needs to survive a night).
	AsleepFrom    int64   `json:"asleep_from,omitempty"`
	AsleepUntil   int64   `json:"asleep_until,omitempty"`
	CaffeineAtBed float64 `json:"caffeine_at_bed,omitempty"`
	NoWakeUntil   int64   `json:"no_wake_until,omitempty"`

	// ZeroSince is the T at which Energy first hit 0 while awake and free;
	// 0 means "not currently at zero" or "the clock isn't running on it"
	// (busy and asleep both reset it: §3.5's crash rule only counts idle time).
	ZeroSince int64 `json:"zero_since,omitempty"`

	CupsToday   int `json:"cups_today"`
	StressToday int `json:"stress_today"`
}

// Busy is an occupying action: a landed move or a work session. UntilMin is
// when it ends; Drain is energy spent per in-game minute over what remains
// of it (§3.3: "an action's energy spread over its minutes"). There is no
// breaking off: starting another occupying action is refused while Busy is
// set (ErrBusy).
type Busy struct {
	Kind     string  `json:"kind"` // "move" | "work"
	Text     string  `json:"text,omitempty"`
	About    string  `json:"about,omitempty"`
	Phase    string  `json:"phase,omitempty"` // unused until milestone 4 (Product/Phases)
	StartMin int64   `json:"start_min"`
	UntilMin int64   `json:"until_min"`
	Drain    float64 `json:"drain"`
	Taken    int     `json:"taken,omitempty"` // refocus interruptions; unused until messages exist (milestone 2)
}

var (
	ErrBusy   = errors.New("busy")
	ErrAsleep = errors.New("asleep")
	// ErrAlreadyClosed is a message (an ask, a paper) that answering,
	// letting go or settling refuses because it is already answered,
	// missed or let go. A sentinel, not a plain fmt.Errorf, so the game
	// layer can map it to 409 rather than the generic 400 a stale tap
	// (a ring that just ended, say) shouldn't read as a bad request
	// (finding).
	ErrAlreadyClosed = errors.New("already closed")
)

// minuteOfDay is the standard, midnight-based minute of day (0..1439) for T,
// the engine's own minute (which counts from 6am). Office hours and
// midnight-6am both read against this, not against T mod 1440 directly.
func minuteOfDay(t int64) int64 {
	return ((t+360)%1440 + 1440) % 1440
}

// MinuteOfDay is minuteOfDay, exported for the narrator prompt (§12's TIME
// line needs a clock time, not just T).
func MinuteOfDay(t int64) int64 { return minuteOfDay(t) }

// Weekday is the calendar weekday T falls on.
func (r *Run) Weekday(t int64) time.Weekday { return r.dateAt(t).Weekday() }

// CurrentDate is the calendar date (YYYY-MM-DD) of the run's current day,
// for the API's clock block (§13).
func (r *Run) CurrentDate() string { return r.dateAt(r.CurrentMin).Format("2006-01-02") }

// ClockString renders T as a 12-hour clock time ("8:35 am"): the narrator
// prompt's TIME line and the classic view both want this, so it lives here
// once rather than twice.
func ClockString(t int64) string {
	m := minuteOfDay(t)
	h, mm := m/60, m%60
	ampm := "am"
	switch {
	case h == 0:
		h = 12
	case h == 12:
		ampm = "pm"
	case h > 12:
		h -= 12
		ampm = "pm"
	}
	return fmt.Sprintf("%d:%02d %s", h, mm, ampm)
}

// Cap is the bar's end-stop, exported for the narrator prompt (§12's BODY
// line: "short on sleep" is Cap() < 100) and never for the player-facing API
// (§3.6: only the bar and its end-stop are shown, never the number).
func (r *Run) Cap() float64 { return r.cap() }

// Band is the energy band the narrator prompt and the player's bar both use
// (§3.6, §12): fresh (70+), steady (45-69), tired (20-44), exhausted (1-19),
// empty (0).
func Band(energy float64) string {
	switch {
	case energy <= 0:
		return "empty"
	case energy < 20:
		return "exhausted"
	case energy < 45:
		return "tired"
	case energy < 70:
		return "steady"
	default:
		return "fresh"
	}
}

// Mood is the face's mood from today's accumulated stress (§3.6, §12): a
// player-facing label, never the stress number itself. Milestone 1 has
// nothing that adds stress yet (message templates and content's `stress`
// field arrive in milestones 2 and 5), so this always reads "calm" for now.
func Mood(stressToday int) string {
	switch {
	case stressToday >= 6:
		return "frayed"
	case stressToday >= 2:
		return "tense"
	default:
		return "calm"
	}
}

// dateAt is the calendar date T's day falls on, from the run's StartDate.
func (r *Run) dateAt(t int64) time.Time {
	start, err := time.Parse("2006-01-02", r.StartDate)
	if err != nil {
		start = time.UnixMilli(r.StartedAt).UTC()
	}
	day := t / 1440
	return start.AddDate(0, 0, int(day))
}

// inOfficeHours reports whether T falls inside the founder's job's hours, on
// a weekday, while the job still binds them (employed or on notice; §3.3).
func (r *Run) inOfficeHours(t int64) bool {
	if r.Job.Status != "employed" && r.Job.Status != "on_notice" {
		return false
	}
	switch r.dateAt(t).Weekday() {
	case time.Saturday, time.Sunday:
		return false
	}
	m := minuteOfDay(t)
	return m >= r.Job.From && m < r.Job.To
}

// cap is the bar's end-stop (§3.3): lower with more accumulated sleep debt,
// never below the floor.
func (r *Run) cap() float64 {
	return math.Max(DefaultTuning.CapFloor, DefaultTuning.CapBase-DefaultTuning.CapPerDebtHour*r.Body.DebtMin/60)
}

// factors computes F_e, F_c, F_n, F_o, M and S at T for an action of this
// kind (§3.3). F_o (startup work costing more while the day job still owns
// office hours) applies to "work" and "move": the only kinds a founder
// spends on the startup itself; tap/talk/check/read/coffee/sleep never see it.
func (r *Run) factors(t int64, kind string) (fe, fc, fn, fo, m, s float64) {
	b := r.Body
	fe = 1 + math.Max(0, 50-b.Energy)/DefaultTuning.FeDivisor
	fc = 1 + b.Caffeine/DefaultTuning.FcDivisor
	fn = 1.0
	if minuteOfDay(t) < 360 {
		fn = DefaultTuning.FnMult
	}
	fo = 1.0
	if (kind == "work" || kind == "move" || kind == "deep") && r.inOfficeHours(t) {
		fo = DefaultTuning.FoMult
	}
	m = math.Min(DefaultTuning.MMax, fe*fc*fn*fo)
	s = 1 + (m-1)/2
	return
}

// spendEnergy applies a (possibly negative, i.e. a gain) energy cost,
// clamping gains at the current cap and turning an unpaid cost into sleep
// debt rather than letting Energy go negative (§3.3 overdraft).
func (r *Run) spendEnergy(cost float64) {
	b := &r.Body
	if cost <= 0 {
		b.Energy = math.Min(b.Energy-cost, r.cap())
		return
	}
	if cost > b.Energy {
		unpaid := cost - b.Energy
		b.Energy = 0
		b.DebtMin += DefaultTuning.OverdraftDebtMult * unpaid
		return
	}
	b.Energy -= cost
}

// clampStrain bounds the model's proposed strain to what §3.3 allows.
func clampStrain(x float64) float64 {
	return clampF(x, DefaultTuning.StrainMin, DefaultTuning.StrainMax)
}

// tickBody applies one tick's worth (dt minutes) of the body formulas at T
// (§3.3): caffeine always decays; energy moves by whichever of asleep, busy
// or awake applies. It also runs the E-0 idle crash check (§3.5): 30 idle
// minutes (busy time and sleep don't count) end in a crash.
func (r *Run) tickBody(t, dt int64) {
	b := &r.Body
	fdt := float64(dt)
	b.Caffeine *= math.Pow(0.5, fdt/DefaultTuning.CaffeineHalfLifeMin)

	switch {
	case b.AsleepUntil != 0:
		gain := fdt / 60 * DefaultTuning.AsleepBase / (1 + b.Caffeine/200)
		b.Energy = math.Min(b.Energy+gain, r.cap())
		b.ZeroSince = 0
	case r.Busy != nil:
		b.AwakeMin += dt
		r.spendEnergy(r.Busy.Drain * fdt)
		b.ZeroSince = 0
	default:
		b.AwakeMin += dt
		mult := 1.0
		if r.inOfficeHours(t) {
			mult *= 2
		}
		if float64(b.AwakeMin) >= DefaultTuning.AwakeLongHours*60 {
			mult *= 2
		}
		// wasZero, not just the post-drain b.Energy<=0 check below: energy
		// already sitting at 0 when this tick began means the whole dt was
		// idle at zero, not just its last instant, so ZeroSince must
		// back-date to the start of the tick, not its end (finding:
		// stamping it at t made the crash arrive 15 minutes late, at 45
		// idle minutes instead of 30).
		wasZero := b.Energy <= 0
		r.spendEnergy(fdt / 60 * DefaultTuning.AwakeBase * mult)
		if b.Energy <= 0 {
			if b.ZeroSince == 0 {
				if wasZero {
					b.ZeroSince = t - dt
				} else {
					b.ZeroSince = t
				}
			}
			if t-b.ZeroSince >= DefaultTuning.CrashIdleMinutes {
				r.crash(t)
			}
		} else {
			b.ZeroSince = 0
		}
	}
}

// endBusy clears an occupying action once its UntilMin has passed, and
// checks the other crash trigger: 40 hours awake forces a crash at the next
// chance to take one (§3.5), i.e. as soon as the founder is free.
func (r *Run) endBusy(t int64) {
	r.Busy = nil
	if float64(r.Body.AwakeMin) >= DefaultTuning.CrashAwakeHours*60 {
		r.crash(t)
	}
}

// crash puts the founder to sleep in their chair: a long, hard-to-wake sleep
// that still leaves the run active (§3.5).
func (r *Run) crash(t int64) {
	dur := int64(r.Between(int(DefaultTuning.CrashMinSleepMin), int(DefaultTuning.CrashMaxSleepMin)))
	r.startSleep(t, t+dur)
	r.Body.NoWakeUntil = t + DefaultTuning.CrashNoWakeMin
	r.Log = append(r.Log, LogEntry{Day: r.CurrentDay, Kind: "system", AtMin: t, Text: "You fall asleep in your chair."})
}

// maybeBedtime is the bedtime-while-away rule (§3.5): the first away tick
// between 11pm and 3am with the founder awake and free puts them to bed for
// clamp(need+DebtMin, 360, 720) minutes. "No planned block left that night"
// is vacuous until milestone 4 adds planned blocks.
func (r *Run) maybeBedtime(t int64, away bool) {
	if !away || r.Body.AsleepUntil != 0 || r.Busy != nil {
		return
	}
	m := t % 1440
	if m < DefaultTuning.BedtimeWindowStartMin || m >= DefaultTuning.BedtimeWindowEndMin {
		return
	}
	need := math.Min(DefaultTuning.WakeNeedCapMin, float64(r.Body.AwakeMin)/2)
	dur := clampF(need+r.Body.DebtMin, float64(DefaultTuning.BedtimeMinSleepMin), float64(DefaultTuning.BedtimeMaxSleepMin))
	r.startSleep(t, t+int64(math.Round(dur)))
	r.Log = append(r.Log, LogEntry{Day: r.CurrentDay, Kind: "system", AtMin: t, Text: "You turn in."})
}

// startSleep marks the founder asleep from t until untilMin, remembering the
// caffeine level at the moment they went down for the wake formula (§3.5).
func (r *Run) startSleep(t, untilMin int64) {
	b := &r.Body
	b.AsleepFrom = t
	b.AsleepUntil = untilMin
	b.CaffeineAtBed = b.Caffeine
	b.ZeroSince = 0
}

// wake applies the waking formula (§3.5) at t, ending sleep that began at
// AsleepFrom.
func (r *Run) wake(t int64) {
	b := &r.Body
	slept := t - b.AsleepFrom
	if slept >= DefaultTuning.WakeNapMinutes {
		need := math.Min(DefaultTuning.WakeNeedCapMin, float64(b.AwakeMin)/2)
		sEff := float64(slept) / (1 + math.Max(0, b.CaffeineAtBed-DefaultTuning.WakeCBedFloor)/DefaultTuning.WakeCBedDivisor)
		b.DebtMin = clampF(b.DebtMin+need-sEff, 0, 1440)
		b.AwakeMin = 0
	} else {
		b.AwakeMin -= 2 * slept
		if b.AwakeMin < 0 {
			b.AwakeMin = 0
		}
	}
	if b.Energy > r.cap() {
		b.Energy = r.cap()
	}
	b.AsleepFrom, b.AsleepUntil, b.NoWakeUntil, b.ZeroSince = 0, 0, 0, 0
}

// pushBusy is what §3.4 says every action allowed mid-move does to the
// occupying action still running: push its UntilMin back by the
// interrupting action's own minutes. (The extra 10-minute refocus charge for
// interrupting a work session or a deep move, and Busy.Taken, are left for
// when messages and calls — the actions that mostly trigger it — exist in
// milestone 2; Coffee and a bank check are the only interrupts milestone 1
// has, and neither is a refocus-charging kind.)
func (r *Run) pushBusy(minutes int64) {
	if r.Busy != nil {
		r.Busy.UntilMin += minutes
	}
}

// AutoWake wakes the founder first if an action reaches them while asleep,
// unless it is within NoWakeUntil (a crash), which refuses instead (§3.5).
func (r *Run) AutoWake(t int64) error {
	if r.Body.AsleepUntil == 0 {
		return nil
	}
	if t < r.Body.NoWakeUntil {
		return ErrAsleep
	}
	r.wake(t)
	return nil
}

// MoveStart is the body factors captured the instant a move begins, before
// the model is asked (§3.4: "rolled against the same state the prose was
// written for"). GiveMin is the player's "Give it" choice; <= 0 means
// uncapped ("as long as it takes").
type MoveStart struct {
	StartMin int64
	M, S     float64
	GiveMin  int64
}

// BeginMove records what a move's outcome will be judged against. The game
// layer calls this once, when the player commits to the move, before
// calling the model; the resulting M/S/GiveMin/StartMin travel on the
// Proposal (json:"-") to Apply when the answer lands.
func (r *Run) BeginMove(t, giveMin int64) MoveStart {
	_, _, _, _, m, s := r.factors(t, "move")
	return MoveStart{StartMin: t, M: m, S: s, GiveMin: giveMin}
}

// FreshMinutes is the budget told to the model (§3.4): what the player's
// "Give it" minutes buy in fresh, unstretched effort.
func (ms MoveStart) FreshMinutes() float64 {
	give := ms.GiveMin
	if give <= 0 {
		give = DefaultTuning.AsLongAsMinutes
	}
	return float64(give) / ms.S
}

// Coffee is a cup: 10 minutes, allowed while busy (§3.5), refused while
// asleep (having a cup would first require waking, which "Get up" is for).
// It jumps the clock by its own fixed minutes at once, same as a bank check
// (docs/DECISIONS.md 2026-09-24: "a two-minute tap isn't made to cost real
// wall-clock waiting"); CatchUp is the one that must not assume CurrentMin
// stays on the 15-minute grid because of it (finding, fixed in CatchUp).
func (r *Run) Coffee(t int64) (int64, error) {
	if r.Body.AsleepUntil != 0 {
		return 0, ErrAsleep
	}
	b := &r.Body
	gain := DefaultTuning.CoffeeBase * math.Pow(DefaultTuning.CoffeeFalloff, float64(b.CupsToday))
	b.Energy = math.Min(b.Energy+gain, r.cap())
	b.Caffeine += DefaultTuning.CoffeeCaffeine
	b.CupsToday++
	b.ZeroSince = 0
	r.pushBusy(DefaultTuning.CoffeeMinutes)
	r.advanceClock(t, DefaultTuning.CoffeeMinutes)
	return r.CurrentMin, nil
}

// Sleep puts the founder down from t until untilMin (20 min to 12 h),
// refused while busy or already asleep (§3.5).
func (r *Run) Sleep(t, untilMin int64) error {
	if r.Busy != nil {
		return ErrBusy
	}
	if r.Body.AsleepUntil != 0 {
		return ErrAsleep
	}
	dur := untilMin - t
	if dur < 20 || dur > 720 {
		return fmt.Errorf("sleep must be 20 min to 12 h, got %d", dur)
	}
	r.startSleep(t, untilMin)
	return nil
}

// WakeUp is "Get up": ends sleep early. Refused inside NoWakeUntil (a crash
// still running its first 240 minutes), with ErrAsleep (§3.5).
func (r *Run) WakeUp(t int64) error {
	if r.Body.AsleepUntil == 0 {
		return errors.New("not asleep")
	}
	if t < r.Body.NoWakeUntil {
		return ErrAsleep
	}
	r.wake(t)
	return nil
}

// Work starts a work session: exactly the given length (30 min-4h), no model
// call, its energy spread evenly over the session (§3.3-§3.4). Milestone 1
// has no Product/Phases yet, so this is a generic, phase-less block; a phase
// id is added in milestone 4 (Busy.Phase already carries the field).
func (r *Run) Work(t, minutes int64) error {
	if r.Busy != nil {
		return ErrBusy
	}
	if err := r.AutoWake(t); err != nil {
		return err
	}
	if minutes < 30 || minutes > 240 {
		return fmt.Errorf("a work session is 30 min to 4 h, got %d", minutes)
	}
	_, _, _, _, m, _ := r.factors(t, "work")
	total := (DefaultTuning.WorkBase + DefaultTuning.WorkPerHour*float64(minutes)/60) * m
	r.Busy = &Busy{Kind: "work", Text: "Work", StartMin: t, UntilMin: t + minutes, Drain: total / float64(minutes)}
	r.Log = append(r.Log, LogEntry{Day: r.CurrentDay, Kind: "work", AtMin: t, Minutes: minutes,
		Text: "You put in a work session.", Headline: "A work session"})
	return nil
}
