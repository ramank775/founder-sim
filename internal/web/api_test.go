package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ramank775/founder-sim/engine"
	"github.com/ramank775/founder-sim/internal/llm"
)

// ---------- shared helpers ----------

func apiLogin(t *testing.T, tsURL string, c *http.Client, email string) {
	t.Helper()
	_, body := post(t, c, tsURL+"/login", url.Values{"email": {email}}, false)
	m := regexp.MustCompile(`href="(` + regexp.QuoteMeta(tsURL) + `/login/[a-f0-9]+)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no magic link in page:\n%s", body)
	}
	get(t, c, m[1])
}

func apiStartRun(t *testing.T, tsURL string, c *http.Client, timeScaleMs string) string {
	t.Helper()
	resp, err := c.PostForm(tsURL+"/new", url.Values{
		"job": {"backend dev"}, "idea": {"GST invoices over WhatsApp"}, "technical": {"yes"},
		"age": {"30"}, "marital": {"single"}, "kids": {"none"}, "savings": {"100000"},
		"time_scale_ms": {timeScaleMs},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	runURL := resp.Request.URL.String()
	if !strings.Contains(runURL, "/run/") {
		t.Fatalf("expected redirect to run, got %s", runURL)
	}
	return strings.TrimSuffix(strings.TrimPrefix(runURL, tsURL+"/run/"), "/")
}

func apiGetRaw(t *testing.T, c *http.Client, u string) (int, string) {
	t.Helper()
	resp, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func apiGet(t *testing.T, c *http.Client, u string) (int, map[string]any) {
	t.Helper()
	status, raw := apiGetRaw(t, c, u)
	var v map[string]any
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			t.Fatalf("bad json from %s: %v\n%s", u, err, raw)
		}
	}
	return status, v
}

func apiPost(t *testing.T, c *http.Client, u string, body any) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Post(u, "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var v map[string]any
	if len(b) > 0 {
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatalf("bad json from POST %s: %v\n%s", u, err, b)
		}
	}
	return resp.StatusCode, v
}

// ---------- the classic view and static assets ----------

// TestClassicRunPageServed: on this branch GET /run/{id} serves the classic,
// server-rendered view (docs/GAME_SCREEN.md §14 milestone 1's UI note) — the
// new screen (the old Preact board included) is milestone 3's job and stays
// unrouted until then.
func TestClassicRunPageServed(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "classicpage@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000")

	status, body := apiGetRaw(t, c, ts.URL+"/run/"+runID)
	if status != 200 {
		t.Fatalf("GET /run/{id}: %d", status)
	}
	if strings.Contains(body, "importmap") || strings.Contains(body, `data-run="`+runID+`"`) {
		t.Fatalf("GET /run/{id} served the new (Preact) shell, not the classic view:\n%s", body)
	}
	if !strings.Contains(body, `hx-post="/run/`+runID+`/act"`) {
		t.Fatalf("classic view missing the move form:\n%s", body)
	}

	resp, err := c.Get(ts.URL + "/static/vendor/preact.module.js")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET /static/vendor/preact.module.js: %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Fatalf("preact.module.js content-type = %q, want a JavaScript type", ct)
	}
}

// ---------- leak test (§10) ----------

func TestAPILeaksNothingHidden(t *testing.T) {
	ts, g := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "leaktest@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000")

	ctx := context.Background()
	rec, err := g.Store.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	run := rec.Run
	run.NPCs = append(run.NPCs, engine.NPC{ID: "npc-1", Name: "Papa", Relation: "father", Disposition: 0.87, Source: "player"})
	run.Risks = append(run.Risks, engine.RiskItem{ID: "gst-secret-risk", Label: "GST secret label",
		TriggerProbPerWeek: 1, Discovered: true})
	run.Pending = append(run.Pending, engine.PendingEvent{ID: "ev-1", DueMin: 5 * 1440,
		Description: "a hidden future event nobody has seen", Source: "llm", Probability: 1})
	run.Missed = append(run.Missed, engine.MissedThing{Day: 0, What: "a missed secret thing"})
	run.Heat = "storm"
	// A paper (old-style Todo) that came from a risk.
	run.Inbox = append(run.Inbox, engine.Message{Channel: "paper", Text: "A paper that came from a risk",
		Source: "risk:gst-secret-risk", State: engine.MsgUnread})
	// An unopened ask: its subject, text, ask (question/due) and every
	// hidden inbox field (ladder, rung, template, blocking, stress,
	// ignore_after_min) must not leak (§13's "Left out").
	run.Inbox = append(run.Inbox, engine.Message{Channel: "whatsapp", From: "npc-1",
		Subject: "hidden subject nobody has read", Text: "hidden text nobody has read",
		Ask:   &engine.Ask{Question: "hidden question nobody has read?"},
		DueAt: 5 * 1440, State: engine.MsgUnread,
		Source: "engine", Template: "hidden.template.id", Ladder: "hidden_ladder", Rung: 1,
		Blocking: true, Stress: 7, IgnoreAfterMin: 1440,
	})
	run.Apply(engine.Proposal{
		Narration: "You take a quiet action.",
		Deltas: []engine.Delta{
			{Op: "hidden_issue_add", Text: "a hidden bug nobody should ever see"},
			{Op: "risk_discover", Key: "gst-secret-risk"},
			{Op: "npc_disposition", Key: "npc-1", Percent: 0.13},
			// Within MaxLLMIncomePerTurn so Apply actually applies it (a
			// rejected delta never reaches View() regardless of leak
			// filtering, which would make this check vacuous): balance goes
			// from the starting 100000 to 81727, unpinned, so it must not leak.
			{Op: "money_add", Amount: -18273},
		},
	}, engine.Source{Kind: "llm"})
	// Body hidden state (§3.6): the API shows only the rounded bar/end-stop,
	// the screen-reader band, the portrait's look and mood, and cups today —
	// never energy, caffeine, sleep debt or hours awake themselves. Set
	// after Apply, which would otherwise spend a little energy itself.
	run.Body.Energy = 63 // deliberately not a multiple of 5, so it can't be confused with a rounded bar
	run.Body.Caffeine = 273.5
	run.Body.DebtMin = 91.25
	run.Body.AwakeMin = 737
	if err := g.Store.PutRun(ctx, rec); err != nil {
		t.Fatal(err)
	}

	status, raw := apiGetRaw(t, c, ts.URL+"/api/run/"+runID)
	if status != 200 {
		t.Fatalf("GET /api/run: %d\n%s", status, raw)
	}
	for _, needle := range []string{
		"gst-secret-risk", "GST secret label", "0.87", "0.13", "disposition",
		"hidden_issue", "a hidden bug nobody should ever see",
		"a hidden future event nobody has seen", "a missed secret thing",
		"81727", "\"money\":", "risk:", "\"llm\"", "\"missed\"", "trigger_prob",
		// Body (§3.6): never the raw energy, caffeine, sleep debt or awake
		// minutes, only their derived bar/band/look/mood/cups.
		"\"energy\"", "\"caffeine\"", "273.5", "\"debt_min\"", "91.25", "\"awake_min\"", "737",
		"due_min",
		// The inbox (§13, §11 milestone 2): hidden fields, and an unopened
		// message's subject/text/ask/due.
		"heat", "storm", "hidden subject nobody has read", "hidden text nobody has read",
		"hidden question nobody has read", "hidden_ladder", "hidden.template.id",
		"\"rung\"", "\"blocking\"", "\"stress\"", "ignore_after",
	} {
		if strings.Contains(raw, needle) {
			t.Fatalf("leak: response contains %q\n%s", needle, raw)
		}
	}
}

// blockingClient answers a classification call at once (so starting a run
// never hangs) but holds any turn call open until release is closed, so a
// test can make a move stay "in flight" long enough to race a second write
// against it.
type blockingClient struct {
	release chan struct{}
	inner   llm.Client
}

func (c *blockingClient) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	if len(req.Messages) > 0 && strings.Contains(req.Messages[len(req.Messages)-1].Content, `"segment"`) {
		return c.inner.Complete(ctx, req)
	}
	select {
	case <-c.release:
	case <-ctx.Done():
		return llm.Response{}, ctx.Err()
	}
	return c.inner.Complete(ctx, req)
}

// ---------- classic view must not race an in-flight async move (§8) ----------

func TestClassicTurnRefusesWhileAsyncActInFlight(t *testing.T) {
	release := make(chan struct{})
	var bc *blockingClient
	ts, g := newTestServerClient(t, func(llm.Config) llm.Client {
		if bc == nil {
			bc = &blockingClient{release: release, inner: &llm.Fake{}}
		}
		return bc
	})
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "raceclassic@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000")
	runURL := ts.URL + "/run/" + runID

	// Start an async move from the new screen; its model call blocks.
	status, body := apiPost(t, c, ts.URL+"/api/run/"+runID+"/act", map[string]any{"text": "Call a supplier about pricing"})
	if status != http.StatusAccepted {
		t.Fatalf("act: expected 202, got %d: %v", status, body)
	}

	// The classic view must refuse rather than doing its own unlocked
	// load-modify-save alongside it (finding: it used to double-spend the
	// watch and silently lose whichever move saved first).
	code, classicBody := post(t, c, runURL+"/act", url.Values{"action": {"a second, unrelated move"}}, true)
	if code != http.StatusBadRequest {
		t.Fatalf("classic act while an async move is in flight: expected 400, got %d\n%s", code, classicBody)
	}

	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && g.ActingFor(runID) != nil {
		time.Sleep(20 * time.Millisecond)
	}
	if a := g.ActingFor(runID); a != nil {
		t.Fatalf("move never landed: %+v", a)
	}

	rec, err := g.Store.GetRun(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	moves := 0
	for _, e := range rec.Run.Log {
		if e.Kind == "narration" {
			moves++
		}
	}
	if moves != 1 {
		t.Fatalf("expected exactly one landed move, got %d: %+v", moves, rec.Run.Log)
	}
	if rec.Run.Busy == nil {
		t.Fatal("the one landed move should still be occupying the founder")
	}
}

// TestClassicTurnRefusesWhilePaused: a paused run must not let the classic
// view spend a watch either (finding: it used to ignore pause entirely).
func TestClassicTurnRefusesWhilePaused(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "classicpause@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000")
	runURL := ts.URL + "/run/" + runID

	if status, _ := apiPost(t, c, ts.URL+"/api/run/"+runID+"/pause", map[string]any{}); status != 200 {
		t.Fatalf("pause: %d", status)
	}

	code, body := post(t, c, runURL+"/act", url.Values{"action": {"try to act while paused"}}, true)
	if code != http.StatusBadRequest {
		t.Fatalf("classic act while paused: expected 400, got %d\n%s", code, body)
	}

	if status, state := apiGet(t, c, ts.URL+"/api/run/"+runID); status != 200 || state["busy"] != nil {
		t.Fatalf("the refused classic act left the founder busy: %v", state)
	}
}

// ---------- known_risks: absent before exit, present (even if empty) after (§10) ----------
// (finding: a plain []string with omitempty drops a zero-length slice
// whether or not it is nil, so an exit with no discovered risks looked
// pre-exit again; apiState.KnownRisks is a *[]string so the pointer, not the
// slice's length, is what omitempty sees.)

func TestKnownRisksAbsentBeforeExitPresentAfter(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "knownrisks@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000")

	_, raw := apiGetRaw(t, c, ts.URL+"/api/run/"+runID)
	if strings.Contains(raw, "known_risks") {
		t.Fatalf("known_risks present before exit:\n%s", raw)
	}

	status, body := apiPost(t, c, ts.URL+"/api/run/"+runID+"/exit", map[string]any{"type": "walked_away", "note": ""})
	if status != 200 {
		t.Fatalf("exit: %d %v", status, body)
	}
	kr, ok := body["known_risks"]
	if !ok {
		t.Fatal("known_risks missing after exit (with zero discovered risks, it must still be present)")
	}
	if kr == nil {
		t.Fatal("known_risks is null after exit, want []")
	}
	if arr, ok := kr.([]any); !ok || len(arr) != 0 {
		t.Fatalf("known_risks after exit = %v, want []", kr)
	}
}

// ---------- act loop: 202 -> busy (thinking) -> landed beat with headline; 409 while busy (§13) ----------

func TestAPIActLandsAndRefusesSecondWhileBusy(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "actloop@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000")

	status, body := apiPost(t, c, ts.URL+"/api/run/"+runID+"/act", map[string]any{"text": "Call a supplier about pricing"})
	if status != http.StatusAccepted {
		t.Fatalf("act: expected 202, got %d: %v", status, body)
	}
	busy, _ := body["busy"].(map[string]any)
	if busy == nil || busy["text"] != "Call a supplier about pricing" || busy["error"] != "" {
		t.Fatalf("202 body missing busy: %v", body)
	}

	// "busy" while the model is still thinking has no until_min; it gains
	// one only once the move lands (§13's shape: a thinking game.Acting vs a
	// landed engine.Busy).
	var final map[string]any
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st, b := apiGet(t, c, ts.URL+"/api/run/"+runID)
		if st != 200 {
			t.Fatalf("GET: %d", st)
		}
		if landed, ok := b["busy"].(map[string]any); ok {
			if _, hasUntil := landed["until_min"]; hasUntil {
				final = b
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if final == nil {
		t.Fatal("move never landed within 5s")
	}
	beats, _ := final["beats"].([]any)
	if len(beats) == 0 {
		t.Fatal("no beats after landing")
	}
	last, ok := beats[len(beats)-1].(map[string]any)
	if !ok {
		t.Fatalf("bad beat shape: %v", beats[len(beats)-1])
	}
	if hl, _ := last["headline"].(string); hl == "" {
		t.Fatalf("landed beat has no headline: %v", last)
	}
	if act, _ := last["action"].(string); !strings.Contains(act, "Call a supplier") {
		t.Fatalf("landed beat missing the player's words: %v", last)
	}
	if last["kind"] != "move" {
		t.Fatalf("landed beat kind = %v, want move", last["kind"])
	}

	// A second act while still occupied by the first is refused.
	status2, body2 := apiPost(t, c, ts.URL+"/api/run/"+runID+"/act", map[string]any{"text": "Do something else"})
	if status2 != http.StatusConflict {
		t.Fatalf("second act while busy: expected 409, got %d: %v", status2, body2)
	}
}

// ---------- pause blocks act; resume preserves the clock fraction (§10) ----------

func fractionOf(t *testing.T, clock map[string]any) float64 {
	t.Helper()
	scale := clock["time_scale_ms"].(float64)
	now := clock["now_ms"].(float64)
	next := clock["next_day_at_ms"].(float64)
	return 1 - (next-now)/scale
}

func TestAPIPauseBlocksActAndResumePreservesFraction(t *testing.T) {
	ts, g := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "pausetest@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000") // 1h/day

	g.Now = func() int64 { return 1_000_000 + 600_000 } // 10 min into day 0
	stBefore, bBefore := apiGet(t, c, ts.URL+"/api/run/"+runID)
	if stBefore != 200 {
		t.Fatalf("GET before pause: %d", stBefore)
	}
	fBefore := fractionOf(t, bBefore["clock"].(map[string]any))

	stPause, bPause := apiPost(t, c, ts.URL+"/api/run/"+runID+"/pause", map[string]any{})
	if stPause != 200 || bPause["clock"].(map[string]any)["paused"] != true {
		t.Fatalf("pause: %d %v", stPause, bPause)
	}

	stAct, _ := apiPost(t, c, ts.URL+"/api/run/"+runID+"/act", map[string]any{"text": "try to act while paused"})
	if stAct != http.StatusConflict {
		t.Fatalf("act while paused: expected 409, got %d", stAct)
	}

	// Real (simulated) time passes while paused.
	g.Now = func() int64 { return 1_000_000 + 600_000 + 5_000_000 }
	stResume, bResume := apiPost(t, c, ts.URL+"/api/run/"+runID+"/resume", map[string]any{})
	if stResume != 200 || bResume["clock"].(map[string]any)["paused"] != false {
		t.Fatalf("resume: %d %v", stResume, bResume)
	}
	fAfter := fractionOf(t, bResume["clock"].(map[string]any))
	if math.Abs(fAfter-fBefore) > 1e-9 {
		t.Fatalf("clock fraction changed across pause/resume: before=%v after=%v", fBefore, fAfter)
	}
}

// ---------- balance and todo must refuse an ended run (§8, finding) ----------

func TestBalanceAndTodoRefuseAfterExit(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "endedrun@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000")

	status, body := apiPost(t, c, ts.URL+"/api/run/"+runID+"/exit", map[string]any{"type": "walked_away", "note": ""})
	if status != 200 {
		t.Fatalf("exit: %d %v", status, body)
	}
	beforeStatus, beforeBody := apiGet(t, c, ts.URL+"/api/run/"+runID)
	if beforeStatus != 200 {
		t.Fatalf("GET after exit: %d", beforeStatus)
	}
	beforeBeats := beforeBody["beats"].([]any)

	st, b := apiPost(t, c, ts.URL+"/api/run/"+runID+"/balance", map[string]any{})
	if st != http.StatusConflict {
		t.Fatalf("balance on an ended run: expected 409, got %d: %v", st, b)
	}
	st2, b2 := apiPost(t, c, ts.URL+"/api/run/"+runID+"/todo", map[string]any{"id": "t0", "action": "let_go"})
	if st2 != http.StatusConflict {
		t.Fatalf("todo let_go on an ended run: expected 409, got %d: %v", st2, b2)
	}

	afterStatus, afterBody := apiGet(t, c, ts.URL+"/api/run/"+runID)
	if afterStatus != 200 {
		t.Fatalf("GET after refused calls: %d", afterStatus)
	}
	afterBeats := afterBody["beats"].([]any)
	if len(afterBeats) != len(beforeBeats) {
		t.Fatalf("a refused call on an ended run still changed the beats: before=%d after=%d", len(beforeBeats), len(afterBeats))
	}
}

// ---------- body/job/clock shape and the work/coffee/sleep/wake routes (§13) ----------

func TestAPIBodyJobAndClockShape(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "bodyshape@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000")

	status, state := apiGet(t, c, ts.URL+"/api/run/"+runID)
	if status != 200 {
		t.Fatalf("GET: %d", status)
	}
	body, _ := state["body"].(map[string]any)
	if body == nil {
		t.Fatalf("no body in state: %v", state)
	}
	if bar, _ := body["bar"].(float64); bar != 80 {
		t.Fatalf("bar = %v, want 80 (a fresh run starts at E 80)", body["bar"])
	}
	if stop, _ := body["stop"].(float64); stop != 100 {
		t.Fatalf("stop = %v, want 100", body["stop"])
	}
	if body["look"] != "fresh" {
		t.Fatalf("look = %v, want fresh", body["look"])
	}
	job, _ := state["job"].(map[string]any)
	if job == nil || job["status"] != "employed" {
		t.Fatalf("job = %v, want status employed", job)
	}
	clock, _ := state["clock"].(map[string]any)
	if clock == nil || clock["minute"] == nil || clock["date"] == nil {
		t.Fatalf("clock missing minute/date: %v", clock)
	}
}

func TestAPIWorkCoffeeSleepWake(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "worksleep@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000")

	status, state := apiPost(t, c, ts.URL+"/api/run/"+runID+"/work", map[string]any{"minutes": 60})
	if status != 200 {
		t.Fatalf("work: %d %v", status, state)
	}
	busy, _ := state["busy"].(map[string]any)
	if busy == nil || busy["kind"] != "work" {
		t.Fatalf("expected a work session to occupy the founder: %v", state["busy"])
	}

	// Coffee is allowed mid-work (§3.5); a second work session is not (§3.4).
	if status, _ := apiPost(t, c, ts.URL+"/api/run/"+runID+"/coffee", map[string]any{}); status != 200 {
		t.Fatalf("coffee while busy: %d", status)
	}
	if status, _ := apiPost(t, c, ts.URL+"/api/run/"+runID+"/work", map[string]any{"minutes": 60}); status != http.StatusConflict {
		t.Fatalf("second work session: expected 409, got %d", status)
	}
	if status, _ := apiPost(t, c, ts.URL+"/api/run/"+runID+"/sleep", map[string]any{"until_min": 99999}); status != http.StatusConflict {
		t.Fatalf("sleep while busy: expected 409, got %d", status)
	}

	// Get up with nothing to wake from is a plain 400, not a 409.
	if status, _ := apiPost(t, c, ts.URL+"/api/run/"+runID+"/wake", map[string]any{}); status != http.StatusBadRequest {
		t.Fatalf("get up while not asleep: expected 400, got %d", status)
	}

	// A fresh, unoccupied run can sleep; asleep_until is an in-game minute
	// (like busy.until_min), directly comparable to clock.minute, not ms.
	runID2 := apiStartRun(t, ts.URL, c, "3600000")
	_, before := apiGet(t, c, ts.URL+"/api/run/"+runID2)
	minute, _ := before["clock"].(map[string]any)["minute"].(float64)
	status, state = apiPost(t, c, ts.URL+"/api/run/"+runID2+"/sleep", map[string]any{"until_min": int64(minute) + 480})
	if status != 200 {
		t.Fatalf("sleep: %d %v", status, state)
	}
	body, _ := state["body"].(map[string]any)
	asleepUntil, ok := body["asleep_until"].(float64)
	if !ok || asleepUntil != minute+480 {
		t.Fatalf("asleep_until = %v, want %v (an in-game minute)", body["asleep_until"], minute+480)
	}
}
