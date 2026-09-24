package engine

// Tuning is every numeric constant the clock, the body and the action-cost
// formulas use (docs/GAME_SCREEN.md §3). One struct, so "every number is
// tuning" stays true in one place instead of scattered magic numbers.
// Content (facts, templates, rates) lives in content/; this is mechanics.
type Tuning struct {
	TickMinutes int64 // the world ticks this often (§3.1)

	AwakeBase      float64 // base awake energy drain per hour
	AwakeLongHours float64 // once awake this many hours, drain doubles
	AsleepBase     float64 // energy recovered per hour asleep at zero caffeine

	CaffeineHalfLifeMin float64 // caffeine half-life, minutes

	CapFloor       float64 // the bar's end-stop never falls below this
	CapBase        float64 // the end-stop at zero sleep debt
	CapPerDebtHour float64 // end-stop lost per hour of sleep debt

	FeDivisor float64 // fatigue factor: 1 + max(0,50-E)/FeDivisor
	FcDivisor float64 // caffeine factor: 1 + C/FcDivisor
	FnMult    float64 // night factor, midnight-6am
	FoMult    float64 // office-hours factor for startup work while employed
	MMax      float64 // the combined multiplier's ceiling

	OverdraftDebtMult float64 // sleep debt added per unpaid energy point

	SlipWeightMult float64 // slip weight formula: 1 + SlipWeightMult*max(0,SlipEAt-E)/SlipEAt
	SlipEAt        float64

	CoffeeMinutes  int64
	CoffeeBase     float64
	CoffeeFalloff  float64 // per cup already had today
	CoffeeCaffeine float64 // mg added per cup

	CrashIdleMinutes int64   // idle minutes at E 0 before a crash
	CrashAwakeHours  float64 // awake hours that force a crash at the next chance
	CrashMinSleepMin int64
	CrashMaxSleepMin int64
	CrashNoWakeMin   int64

	WakeNapMinutes  int64   // below this, a nap (partial AwakeMin credit) rather than a full wake
	WakeNeedCapMin  float64 // "need" caps here regardless of how long awake
	WakeCBedFloor   float64 // caffeine-at-bedtime below this has no effect on sleep credit
	WakeCBedDivisor float64

	// BedtimeWindow{Start,End}Min are T mod 1440 (minutes after 6am, the
	// engine's own day origin, §3.1): 11pm is 17h after 6am, 3am is 21h
	// after 6am. Checking T mod 1440 directly (not a midnight-based
	// minute-of-day) avoids the window wrapping around a day boundary,
	// since the engine's day already turns at 6am, well clear of both ends.
	BedtimeWindowStartMin int64
	BedtimeWindowEndMin   int64
	BedtimeMinSleepMin    int64
	BedtimeMaxSleepMin    int64

	StrainMin float64
	StrainMax float64

	MoveFloorMin    float64
	DeepFloorMin    float64
	MoveBase        float64
	MovePerHour     float64
	DeepPerHour     float64
	WorkBase        float64
	WorkPerHour     float64
	AsLongAsMinutes int64 // "as long as it takes" maps to this many minutes at the API layer

	RiskWeekHours   float64 // hours/week, for converting a weekly probability to hourly
	MissedDayHours  float64 // hours/day, for converting the daily resurface probability to hourly
	MissedAfterDays int     // a missed thing may resurface once it is at least this many days old

	// The inbox (docs/GAME_SCREEN.md §4).
	DefaultIgnoreAfterMin int64   // a message with no stated due and no template override expires after this long
	PaperIgnoreAfterMin   int64   // a paper becomes missed after this long unread/unlet-go
	CallRingSeconds       int64   // real seconds a call rings for, converted to in-game minutes at the run's time scale
	WalkinRingSeconds     int64   // real seconds a visitor waits
	CalmToStorm           float64 // heat flip probability at dawn, calm -> storm
	StormToCalm           float64 // heat flip probability at dawn, storm -> calm
	ManagerNoticeProb     float64 // per hour of startup work in office hours
	ManagerDelayLoMin     int64   // delay before the manager's first call after being noticed
	ManagerDelayHiMin     int64
	DoomscrollBaseP       float64 // p = base + spread*(1-E/100)
	DoomscrollSpread      float64
	DoomscrollMinExtra    int
	DoomscrollMaxExtra    int
}

// DefaultTuning is what every run uses. Exported so a test can read the
// numbers it is asserting against instead of re-typing them.
var DefaultTuning = Tuning{
	TickMinutes: 15,

	AwakeBase:      1.5,
	AwakeLongHours: 18,
	AsleepBase:     12,

	CaffeineHalfLifeMin: 300,

	CapFloor:       50,
	CapBase:        100,
	CapPerDebtHour: 2.5,

	FeDivisor: 35,
	FcDivisor: 400,
	FnMult:    1.2,
	FoMult:    1.5,
	MMax:      4,

	OverdraftDebtMult: 3,

	SlipWeightMult: 2,
	SlipEAt:        30,

	CoffeeMinutes:  10,
	CoffeeBase:     15,
	CoffeeFalloff:  0.9,
	CoffeeCaffeine: 100,

	CrashIdleMinutes: 30,
	CrashAwakeHours:  40,
	CrashMinSleepMin: 360,
	CrashMaxSleepMin: 600,
	CrashNoWakeMin:   240,

	WakeNapMinutes:  180,
	WakeNeedCapMin:  600,
	WakeCBedFloor:   25,
	WakeCBedDivisor: 150,

	BedtimeWindowStartMin: 17 * 60, // 11pm = 17h after the 6am day-start
	BedtimeWindowEndMin:   21 * 60, // 3am = 21h after the 6am day-start
	BedtimeMinSleepMin:    360,
	BedtimeMaxSleepMin:    720,

	StrainMin: -4,
	StrainMax: 8,

	MoveFloorMin:    10,
	DeepFloorMin:    30,
	MoveBase:        2,
	MovePerHour:     3,
	DeepPerHour:     5,
	WorkBase:        2,
	WorkPerHour:     5,
	AsLongAsMinutes: 480,

	RiskWeekHours:   168,
	MissedDayHours:  24,
	MissedAfterDays: 3,

	DefaultIgnoreAfterMin: 1440,
	PaperIgnoreAfterMin:   2880,
	CallRingSeconds:       20,
	WalkinRingSeconds:     60,
	CalmToStorm:           0.15,
	StormToCalm:           0.35,
	ManagerNoticeProb:     0.05,
	ManagerDelayLoMin:     15,
	ManagerDelayHiMin:     90,
	DoomscrollBaseP:       0.15,
	DoomscrollSpread:      0.35,
	DoomscrollMinExtra:    10,
	DoomscrollMaxExtra:    40,
}

func clampF(x, lo, hi float64) float64 {
	if x < lo {
		return lo
	}
	if x > hi {
		return hi
	}
	return x
}
