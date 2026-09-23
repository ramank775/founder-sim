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

// ---------- game page and static assets (§11) ----------

func TestGamePageAndVendoredJS(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "gamepage@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000")

	status, body := apiGetRaw(t, c, ts.URL+"/run/"+runID)
	if status != 200 {
		t.Fatalf("GET /run/{id}: %d", status)
	}
	if !strings.Contains(body, "importmap") || !strings.Contains(body, `data-run="`+runID+`"`) {
		t.Fatalf("game page missing import map or data-run:\n%s", body)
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
	run.Pending = append(run.Pending, engine.PendingEvent{ID: "ev-1", DueDay: 5,
		Description: "a hidden future event nobody has seen", Source: "llm", Probability: 1})
	run.Missed = append(run.Missed, engine.MissedThing{Day: 0, What: "a missed secret thing"})
	run.Todos = append(run.Todos, engine.Todo{ID: "todo-0-risk-gst-secret-risk", Day: 0,
		Text: "A paper that came from a risk", Source: "risk:gst-secret-risk"})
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
	if rec.Run.SlotsLeft != 3 {
		t.Fatalf("slots left = %d, want 3 (one watch spent, not two)", rec.Run.SlotsLeft)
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

	if status, state := apiGet(t, c, ts.URL+"/api/run/"+runID); status != 200 || state["next_free_watch"] != float64(0) {
		t.Fatalf("a watch was spent by the refused classic act: %v", state)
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

// ---------- act loop: 202 -> acting -> landed beat with headline; 409 on repeat (§10) ----------

func TestAPIActLandsAndRefusesSecondInSameWatch(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "actloop@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000") // 1h/day -> a 15-real-minute watch; plenty of margin

	status, body := apiPost(t, c, ts.URL+"/api/run/"+runID+"/act", map[string]any{"text": "Call a supplier about pricing"})
	if status != http.StatusAccepted {
		t.Fatalf("act: expected 202, got %d: %v", status, body)
	}
	acting, _ := body["acting"].(map[string]any)
	if acting == nil || acting["text"] != "Call a supplier about pricing" || acting["error"] != "" {
		t.Fatalf("202 body missing acting: %v", body)
	}

	var final map[string]any
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st, b := apiGet(t, c, ts.URL+"/api/run/"+runID)
		if st != 200 {
			t.Fatalf("GET: %d", st)
		}
		if b["acting"] == nil {
			final = b
			break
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

	// A second act in the same watch is refused.
	status2, body2 := apiPost(t, c, ts.URL+"/api/run/"+runID+"/act", map[string]any{"text": "Do something else"})
	if status2 != http.StatusConflict {
		t.Fatalf("second act in same watch: expected 409, got %d: %v", status2, body2)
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
