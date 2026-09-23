package engine

import (
	"encoding/json"
	"strings"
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

func TestCatchUpResolvesDaysAndBills(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1000
	reps := r.CatchUp(r.StartedAt + 30*1000)
	// Day 0's own watches are now walked too (the world moves within the
	// day, docs/GAME_SCREEN.md §8), so a 30-day jump touches days 0..30.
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
	if r.SlotsLeft != SlotsPerDay {
		t.Fatal("slots not reset")
	}
}

func TestCatchUpIsCapped(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1000
	r.CatchUp(r.StartedAt + 10_000*1000)
	if r.CurrentDay != MaxCatchUpDays {
		t.Fatalf("expected cap at %d, got %d", MaxCatchUpDays, r.CurrentDay)
	}
	// After re-anchoring, a second call at the same time adds nothing.
	if n := len(r.CatchUp(r.StartedAt + 10_000*1000)); n != 0 {
		t.Fatalf("re-anchor failed, resolved %d more days", n)
	}
}

func TestSetTimeScaleDoesNotJumpDay(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1000
	now := r.StartedAt + 5*1000
	r.CatchUp(now)
	if err := r.SetTimeScale(now, 60_000); err != nil {
		t.Fatal(err)
	}
	if r.DayAt(now+59_000) != 5 || r.DayAt(now+60_000) != 6 {
		t.Fatalf("time scale change jumped the day: %d / %d", r.DayAt(now+59_000), r.DayAt(now+60_000))
	}
}

func TestPendingEventsRollAndSurface(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1000
	r.Apply(Proposal{Pending: []PendingProposal{
		{InDays: 2, Description: "Customer asks for a GST invoice", Probability: 1},
		{InDays: 2, Description: "never happens", Probability: 0},
	}}, Source{Kind: "llm"})
	reps := r.CatchUp(r.StartedAt + 3*1000)
	var fired []string
	for _, rep := range reps {
		for _, ev := range rep.Fired {
			fired = append(fired, ev.Description)
		}
	}
	if len(fired) != 1 || fired[0] != "Customer asks for a GST invoice" {
		t.Fatalf("fired = %v", fired)
	}
	if len(r.View().Todos) != 1 {
		t.Fatalf("expected the event to become a todo, got %d", len(r.View().Todos))
	}
}

// ---------- the world moves within the day (docs/GAME_SCREEN.md §8) ----------

func TestPendingEventFiresAtItsWatchNotBefore(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1000 // 1 day = 1000ms, 1 watch = 250ms
	r.Apply(Proposal{Pending: []PendingProposal{
		{InDays: 5, Description: "the agency calls back", Probability: 1},
	}}, Source{Kind: "llm"})
	r.Pending[0].DueWatch = 2 // pin the RNG draw so the test is deterministic

	r.CatchUp(r.StartedAt + 5*1000 + 250) // day 5, watch 1
	if r.CurrentDay != 5 || r.CurrentWatch != 1 {
		t.Fatalf("test setup: expected day 5 watch 1, got day %d watch %d", r.CurrentDay, r.CurrentWatch)
	}
	if r.Pending[0].Fired {
		t.Fatal("event due at watch 2 fired early, at watch 1")
	}

	reps := r.CatchUp(r.StartedAt + 5*1000 + 500) // day 5, watch 2
	if r.CurrentWatch != 2 {
		t.Fatalf("test setup: expected watch 2, got %d", r.CurrentWatch)
	}
	var fired bool
	for _, rep := range reps {
		for _, ev := range rep.Fired {
			if ev.Description == "the agency calls back" {
				fired = true
			}
		}
	}
	if !fired {
		t.Fatal("event due at watch 2 did not fire on entering it")
	}
}

// TestDayReportDawnedOnlyOnDayCross: a CatchUp call that only walks a watch
// within the day already current must not report Dawned, or game.catchUp
// would fan out day_advanced several times a day for the same day (finding).
func TestDayReportDawnedOnlyOnDayCross(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1000 // 1 watch = 250ms

	// The very first CatchUp of a new run only enters watch 0 of day 0 (from
	// CurrentWatch -1): a watch advanced, but no day did.
	reps := r.CatchUp(r.StartedAt)
	for _, rep := range reps {
		if rep.Dawned {
			t.Fatalf("day 0's own first watch reported Dawned: %+v", rep)
		}
	}

	// Walking watch by watch within day 0 must never set Dawned.
	for w := 1; w <= 3; w++ {
		reps := r.CatchUp(r.StartedAt + int64(w)*250)
		for _, rep := range reps {
			if rep.Dawned {
				t.Fatalf("watch %d of day 0 reported Dawned: %+v", w, rep)
			}
		}
	}

	// Crossing into day 1 must set Dawned on day 1's report.
	reps = r.CatchUp(r.StartedAt + 1000)
	if len(reps) != 1 || reps[0].Day != 1 || !reps[0].Dawned {
		t.Fatalf("expected one Dawned report for day 1, got %+v", reps)
	}
}

// TestCatchUpCapAnchorsAtClockNow: the 60-day cap must anchor at clockNow,
// not raw nowMs, so hitting the cap while paused (e.g. a move that was in
// flight when the player paused, landing after the pause) does not leave the
// clock anchored after the pause point (§8, finding).
func TestCatchUpCapAnchorsAtClockNow(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1000
	// Pause 100 days ahead of CurrentDay (0), simulating a run whose clock
	// froze there while a move stayed in flight.
	r.PausedAtMs = r.StartedAt + 100*1000
	// resolveAct's later CatchUp call happens after the model answers, i.e.
	// at a wall-clock time strictly after the pause point.
	landedAt := r.PausedAtMs + 5_000

	reps := r.CatchUp(landedAt)
	if r.CurrentDay != MaxCatchUpDays || r.CurrentWatch != 0 {
		t.Fatalf("expected the cap at (day %d, watch 0), got (day %d, watch %d)", MaxCatchUpDays, r.CurrentDay, r.CurrentWatch)
	}
	if len(reps) == 0 || reps[len(reps)-1].Day != MaxCatchUpDays {
		t.Fatalf("expected the last report to be for the cap day, got %+v", reps)
	}
	last := r.Log[len(r.Log)-1]
	if last.Text != "More days went by than anyone counted." {
		t.Fatalf("cap beat missing or on the wrong day: %+v", last)
	}

	// Resume: the day and in-day fraction must be exactly what they were the
	// instant the cap was hit (still paused, at landedAt).
	dayBefore, watchBefore := r.DayAt(landedAt), r.WatchAt(landedAt)
	if err := r.Resume(landedAt + 10_000); err != nil {
		t.Fatal(err)
	}
	if got := r.DayAt(landedAt + 10_000); got != dayBefore {
		t.Fatalf("resume changed the day: before=%d after=%d", dayBefore, got)
	}
	if got := r.WatchAt(landedAt + 10_000); got != watchBefore {
		t.Fatalf("resume changed the watch: before=%d after=%d", watchBefore, got)
	}
}

func TestResolveWatchStampsTheWatchOnLogEntries(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1000
	r.Apply(Proposal{Pending: []PendingProposal{
		{InDays: 1, Description: "an event", Probability: 1},
	}}, Source{Kind: "llm"})
	r.Pending[0].DueWatch = 3
	r.CatchUp(r.StartedAt + 2*1000)
	found := false
	for _, e := range r.Log {
		if e.Text == "an event" {
			found = true
			if e.Watch != 3 {
				t.Fatalf("expected the arrival stamped with watch 3, got %d", e.Watch)
			}
		}
	}
	if !found {
		t.Fatal("event never landed in the log")
	}
}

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
	res := r.Apply(Proposal{
		SlotCost:  2,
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
	if r.World.Money != 500_000 || r.World.Users != 0 || r.SlotsLeft != SlotsPerDay {
		t.Fatal("plugin changed core state")
	}
	if len(res.Applied) != 1 || res.Applied[0].Key != "notepad.notes" {
		t.Fatalf("applied = %+v", res.Applied)
	}
	if len(res.Rejected) != 5 { // slot_cost, narration, money, users, metric
		t.Fatalf("expected 5 rejections, got %d: %+v", len(res.Rejected), res.Rejected)
	}
	if len(r.Todos) != 1 || len(r.Pending) != 1 || len(r.NPCs) != 1 {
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
		a.SlotsLeft, b.SlotsLeft = SlotsPerDay, SlotsPerDay
	}
}

func TestSlotsClampAndDayEnds(t *testing.T) {
	r := newTestRun()
	res := r.Apply(Proposal{SlotCost: 99}, Source{Kind: "llm"})
	if res.SlotCost != SlotsPerDay || !res.DayEnded || r.SlotsLeft != 0 {
		t.Fatalf("clamp failed: %+v slots=%d", res, r.SlotsLeft)
	}
}

func TestViewHidesChecklistUntilDiscovered(t *testing.T) {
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
	before := r.SlotsLeft
	if _, err := r.Look(r.NextFreeWatch()); err != nil {
		t.Fatal(err)
	}
	if r.SlotsLeft != before-1 {
		t.Fatal("checking balance should cost a slot")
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

// TestLLMCannotExitTheRun: nothing stops a narrator reply from carrying an
// exit delta unless applyDelta itself checks the source (finding).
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

// ---------- pause and resume ----------

func TestPauseFreezesTheClock(t *testing.T) {
	r := newTestRun()
	r.TimeScaleMs = 1000
	now := r.StartedAt + 600 // 0.6 into day 0: watch 2 (Evening)
	if err := r.Pause(now); err != nil {
		t.Fatal(err)
	}
	day, watch := r.DayAt(now), r.WatchAt(now)
	if watch != 2 {
		t.Fatalf("test setup: expected watch 2, got %d", watch)
	}
	later := now + 3*24*60*60*1000 // 3 real days later
	if r.DayAt(later) != day || r.WatchAt(later) != watch {
		t.Fatalf("clock moved while paused: day %d (was %d), watch %d (was %d)", r.DayAt(later), day, r.WatchAt(later), watch)
	}
	// The watches up to the pause point (0, 1, 2 of day 0) resolve once, since
	// they are at or before the pause, not past it; a second call at an even
	// later wall-clock time must not push the world any further while paused.
	r.CatchUp(later)
	if r.CurrentDay != day || r.CurrentWatch != watch {
		t.Fatalf("CatchUp moved past the pause point: day %d watch %d (want day %d watch %d)", r.CurrentDay, r.CurrentWatch, day, watch)
	}
	if reps := r.CatchUp(later); len(reps) != 0 {
		t.Fatalf("a second CatchUp resolved %d more reports past the pause point", len(reps))
	}
	if err := r.Resume(later); err != nil {
		t.Fatal(err)
	}
	if r.DayAt(later) != day || r.WatchAt(later) != watch {
		t.Fatalf("resume did not preserve the moment: day %d (was %d), watch %d (was %d)", r.DayAt(later), day, r.WatchAt(later), watch)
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

// ---------- watches ----------

func TestStartWatchGatesRepeats(t *testing.T) {
	r := newTestRun()
	if err := r.StartWatch(0); err != nil {
		t.Fatal(err)
	}
	r.Apply(Proposal{SlotCost: 1}, Source{Kind: "llm"}) // spends watch 0
	if err := r.StartWatch(0); err == nil {
		t.Fatal("a second move in the same watch should be refused")
	}
}

func TestStartWatchSkipsUnplayedWatches(t *testing.T) {
	r := newTestRun()
	if err := r.StartWatch(2); err != nil { // Evening; Morning and Afternoon go unplayed
		t.Fatal(err)
	}
	if r.SlotsLeft != 2 {
		t.Fatalf("expected 2 slots left, got %d", r.SlotsLeft)
	}
	res := r.Apply(Proposal{SlotCost: 4}, Source{Kind: "llm"})
	if res.SlotCost != 2 || r.SlotsLeft != 0 {
		t.Fatalf("a cost of 4 should clamp to 2: %+v slots=%d", res, r.SlotsLeft)
	}
}

func TestLookCostsTheWatchAndIsRefusedWhenSpent(t *testing.T) {
	r := newTestRun()
	money, err := r.Look(0)
	if err != nil || money != r.World.Money || r.SlotsLeft != SlotsPerDay-1 {
		t.Fatalf("look = %d, %v; slots=%d", money, err, r.SlotsLeft)
	}
	if _, err := r.Look(0); err == nil {
		t.Fatal("looking again into an already-spent watch should be refused")
	}
	r.SlotsLeft = 0
	if _, err := r.Look(3); err == nil {
		t.Fatal("look should be refused with no free watch")
	}
}

// ---------- changes (chips) ----------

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

// ---------- papers ----------

func TestLetGoRecordsMissedThing(t *testing.T) {
	r := newTestRun()
	r.Todos = append(r.Todos, Todo{ID: "todo-1-x", Day: 0, Text: "Call the CA"})
	if err := r.LetGo(0); err != nil {
		t.Fatal(err)
	}
	if !r.Todos[0].Dismissed {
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
	r.Todos = append(r.Todos,
		Todo{ID: "todo-1-a", Day: 0, Text: "Reply to Meera"},
		Todo{ID: "todo-1-b", Day: 0, Text: "Chase the agency"},
	)
	// "about": once a move that took the paper up lands, the game layer
	// closes it directly.
	if err := r.CloseTodo(0); err != nil {
		t.Fatal(err)
	}
	if !r.Todos[0].Done {
		t.Fatal("paper taken up was not closed")
	}

	// todo_close: the narrator decides a move dealt with a paper without
	// taking it up.
	res := r.Apply(Proposal{Narration: "x", Deltas: []Delta{{Op: "todo_close", Key: "t1"}}}, Source{Kind: "llm"})
	if len(res.Rejected) != 0 {
		t.Fatalf("todo_close rejected: %+v", res.Rejected)
	}
	if !r.Todos[1].Done {
		t.Fatal("todo_close did not close its paper")
	}
}

func TestPluginsCannotUseTodoClose(t *testing.T) {
	r := newTestRun()
	r.Todos = append(r.Todos, Todo{ID: "todo-1-a", Day: 0, Text: "Reply to Meera"})
	res := r.Apply(Proposal{Deltas: []Delta{{Op: "todo_close", Key: "t0"}}}, Source{Kind: "plugin", Name: "notepad"})
	if len(res.Rejected) != 1 {
		t.Fatalf("expected todo_close to be rejected from a plugin: %+v", res.Rejected)
	}
	if r.Todos[0].Done {
		t.Fatal("plugin closed a paper")
	}
}

// ---------- leak-safe View ----------

func TestViewIsLeakSafe(t *testing.T) {
	r := newTestRun()
	r.NPCs = []NPC{{ID: "npc-1", Name: "Papa", Relation: "father", Disposition: 0.7, Source: "player"}}
	r.Todos = []Todo{
		{ID: "todo-0-risk-gst", Day: 0, Text: "GST notice", Source: "risk:gst"},
		{ID: "todo-1-x", Day: 1, Text: "Notepad reminder", Source: "plugin:notepad"},
	}
	r.Log = []LogEntry{
		{Day: 0, Kind: "narration", Text: "x", Source: "llm"},
		{Day: 0, Kind: "event", Text: "y", Source: "risk:gst"},
		{Day: 0, Kind: "system", Text: "z", Source: "missed"},
		{Day: 0, Kind: "narration", Text: "w", Source: "plugin:notepad"},
	}
	v := r.View()

	if v.KnownNPCs[0].Disposition != 0 || v.KnownNPCs[0].Source != "" {
		t.Fatalf("npc leaked: %+v", v.KnownNPCs[0])
	}
	if v.Todos[0].ID != "t0" || v.Todos[0].Source != "" {
		t.Fatalf("todo 0 leaked: %+v", v.Todos[0])
	}
	if v.Todos[1].ID != "t1" || v.Todos[1].Source != "plugin:notepad" {
		t.Fatalf("todo 1 wrong: %+v", v.Todos[1])
	}
	for _, e := range v.Log {
		if e.Source != "" && e.Source != "plugin:notepad" {
			t.Fatalf("log source leaked: %q", e.Source)
		}
	}
	for _, td := range v.Todos {
		if strings.Contains(td.ID, "risk") {
			t.Fatalf("stored todo id (embeds a risk id) leaked: %q", td.ID)
		}
	}
}
