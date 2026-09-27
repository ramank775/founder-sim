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
	"github.com/ramank775/founder-sim/internal/game"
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

// ---------- the game screen and static assets ----------

// TestGameScreenServedAndClassicViewGone: GET /run/{id} serves the game
// screen (docs/GAME_SCREEN.md §7) and only the game screen — the classic,
// server-rendered view and its htmx assets are deleted, not just unrouted
// (docs/GAME_SCREEN.md §14 milestone 3's build order).
func TestGameScreenServedAndClassicViewGone(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "screenroutes@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000")

	status, body := apiGetRaw(t, c, ts.URL+"/run/"+runID)
	if status != 200 {
		t.Fatalf("GET /run/{id}: %d", status)
	}
	if !strings.Contains(body, `data-run="`+runID+`"`) {
		t.Fatalf("GET /run/{id} did not serve the game screen:\n%s", body)
	}
	if strings.Contains(body, `hx-post="/run/`+runID+`/act"`) {
		t.Fatalf("GET /run/{id} served the classic view's form, not the game screen:\n%s", body)
	}

	if status, _ := apiGetRaw(t, c, ts.URL+"/run/"+runID+"/classic"); status != 404 {
		t.Fatalf("GET /run/{id}/classic: expected 404 (the classic view is deleted), got %d", status)
	}
	if status, _ := apiGetRaw(t, c, ts.URL+"/static/htmx.min.js"); status != 404 {
		t.Fatalf("GET /static/htmx.min.js: expected 404 (htmx is deleted), got %d", status)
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
	// A ringing walk-in: its Question and WorkMin are the one live-ask
	// exception View() exposes before pickup (§7.5's banner needs the
	// Accept button's minutes), but its DueAt must not leak alongside it
	// (finding, milestone 3 review — the same live-ask branch used to send
	// the whole Ask, DueAt included).
	run.Inbox = append(run.Inbox, engine.Message{Channel: "walkin", From: "npc-1",
		At: run.CurrentMin, UntilMin: run.CurrentMin + 20, State: engine.MsgUnread,
		Ask: &engine.Ask{Question: "hidden ringing question nobody has read?", WorkMin: 45}, DueAt: 5 * 1440,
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
		// A ringing walk-in's question and due date, before pickup.
		"hidden ringing question nobody has read", "due_at",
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

// ---------- a second act must not race one whose model call is still in flight (§8) ----------

// TestAPIActRefusesSecondWhileModelCallInFlight holds the first move's model
// call open with a blockingClient (the default fake answers too fast for the
// race window to be reliable) and checks a second act is refused — not just
// once the first has landed and left Busy set (TestAPIActLandsAndRefusesSecondWhileBusy),
// but while the model is still thinking — and that releasing it lands
// exactly one move.
func TestAPIActRefusesSecondWhileModelCallInFlight(t *testing.T) {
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

	status, body := apiPost(t, c, ts.URL+"/api/run/"+runID+"/act", map[string]any{"text": "Call a supplier about pricing"})
	if status != http.StatusAccepted {
		t.Fatalf("act: expected 202, got %d: %v", status, body)
	}

	status2, body2 := apiPost(t, c, ts.URL+"/api/run/"+runID+"/act", map[string]any{"text": "a second, unrelated move"})
	if status2 != http.StatusConflict {
		t.Fatalf("second act while the first's model call is in flight: expected 409, got %d: %v", status2, body2)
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
	if _, state := apiGet(t, c, ts.URL+"/api/run/"+runID); state["busy"] != nil {
		t.Fatalf("the refused act while paused left the founder busy: %v", state)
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

// TestAPISleepWakeAtResolvesAgainstTheRunsOwnClockOnADayAfterDay0 is the fix
// for a finding: the new screen's Sleep sheet only ever has a wall-clock
// time (a native <input type="time">), not an absolute in-game minute, and
// posting that minute-of-day directly as `until_min` only happens to work on
// day 0 — every day after, it's a minute already in the past. `wake_at`
// resolves it server-side, against the run's own minute, the same way the
// classic view's sleep form always has (game.SleepUntilClock).
func TestAPISleepWakeAtResolvesAgainstTheRunsOwnClockOnADayAfterDay0(t *testing.T) {
	ts, g := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "sleepwakeat@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000")

	// Cross into day 2 directly through the engine (this harness's Now is
	// frozen, so there's no real waiting to do it through the API).
	ctx := context.Background()
	rec, err := g.Store.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	rec.Run.CatchUp(rec.Run.WallAtMinute(2880+60), 0) // day 2, 7am (2880 = day 2's dawn)
	if err := g.Store.PutRun(ctx, rec); err != nil {
		t.Fatal(err)
	}
	_, before := apiGet(t, c, ts.URL+"/api/run/"+runID)
	minute, _ := before["clock"].(map[string]any)["minute"].(float64)
	if minute < 2880 {
		t.Fatalf("expected to be on day 2 or later, minute = %v", minute)
	}

	// "09:00" posted as `wake_at`, the way dock.js's native time input
	// posts it, on a day where that minute-of-day (540) is already in T's
	// past (minute > 1440).
	status, state := apiPost(t, c, ts.URL+"/api/run/"+runID+"/sleep", map[string]any{"wake_at": "09:00"})
	if status != 200 {
		t.Fatalf("sleep with wake_at: %d %v", status, state)
	}
	body, _ := state["body"].(map[string]any)
	asleepUntil, ok := body["asleep_until"].(float64)
	if !ok {
		t.Fatalf("no asleep_until in response: %v", state)
	}
	// 09:00 midnight-based is minute-of-day 540 (engine.MinuteOfDay, which
	// shifts T by the 6am day-origin: (T+360) mod 1440, not T mod 1440
	// directly) — the next occurrence after the current minute, same day
	// since 9am is still ahead of the 7am this run is at.
	wantMinuteOfDay := int64(9 * 60)
	if got := (int64(asleepUntil) + 360) % 1440; got != wantMinuteOfDay {
		t.Fatalf("asleep_until's minute-of-day = %v, want %v (9am)", got, wantMinuteOfDay)
	}
	if asleepUntil <= minute {
		t.Fatalf("asleep_until = %v must be after the current minute %v, not a stale day-0 minute", asleepUntil, minute)
	}
}

// ---------- home widgets (§7.2, §13's `home` route) ----------

func TestAPIHomeDefaultsWidgetsPersistAndSyncMoneyPin(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "home@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000")

	// A new run starts with the default set (§14 milestone 3's test) and no
	// Money widget, so opening the bank still costs a check.
	status, state := apiGet(t, c, ts.URL+"/api/run/"+runID)
	if status != 200 {
		t.Fatalf("get: %d", status)
	}
	home, _ := state["home"].([]any)
	if len(home) != 3 || home[0] != "today" || home[1] != "whiteboard" || home[2] != "phases" {
		t.Fatalf("expected the default home (today, whiteboard, phases), got %v", home)
	}
	if pinned, _ := state["pinned"].([]any); containsAny(pinned, "money") {
		t.Fatalf("money should not be pinned by default: %v", pinned)
	}
	if state["money"] != nil {
		t.Fatalf("money should not be visible unpinned: %v", state["money"])
	}
	assertBankOpenCosts(t, c, ts.URL, runID, 3) // §14 milestone 3: 3 min without the Money widget

	// Adding the Money widget pins money in the same call (§7.2: "Money is
	// the pin"): it shows up unmasked without a separate /balance check.
	status, state = apiPost(t, c, ts.URL+"/api/run/"+runID+"/home",
		map[string]any{"widgets": []string{"money", "today", "whiteboard"}})
	if status != 200 {
		t.Fatalf("home: %d %v", status, state)
	}
	home, _ = state["home"].([]any)
	if len(home) != 3 || home[0] != "money" {
		t.Fatalf("home did not save the new order: %v", home)
	}
	if pinned, _ := state["pinned"].([]any); !containsAny(pinned, "money") {
		t.Fatalf("adding the Money widget should pin money: %v", pinned)
	}
	if state["money"] == nil {
		t.Fatalf("money should be visible once pinned")
	}
	assertBankOpenCosts(t, c, ts.URL, runID, 0) // free once the Money widget is on home

	// The layout survives a fresh read (a reload), and removing the widget
	// unpins money again.
	_, reread := apiGet(t, c, ts.URL+"/api/run/"+runID)
	if home, _ := reread["home"].([]any); len(home) != 3 || home[0] != "money" {
		t.Fatalf("home did not survive a reload: %v", home)
	}
	status, state = apiPost(t, c, ts.URL+"/api/run/"+runID+"/home", map[string]any{"widgets": []string{"today"}})
	if status != 200 {
		t.Fatalf("home: %d %v", status, state)
	}
	if pinned, _ := state["pinned"].([]any); containsAny(pinned, "money") {
		t.Fatalf("removing the Money widget should unpin money: %v", pinned)
	}
	if state["money"] != nil {
		t.Fatalf("money should be hidden again once unpinned: %v", state["money"])
	}
	assertBankOpenCosts(t, c, ts.URL, runID, 3) // costs a check again once removed
}

// assertBankOpenCosts posts /open {channel:"bank"} and asserts clock.minute
// moved by exactly want minutes: §14 milestone 3's own check, that opening
// Bank is free with the Money widget on home and costs a check again once
// it is removed, not just that the pinned/money fields look right.
func assertBankOpenCosts(t *testing.T, c *http.Client, base, runID string, want int64) {
	t.Helper()
	_, before := apiGet(t, c, base+"/api/run/"+runID)
	minBefore, _ := before["clock"].(map[string]any)["minute"].(float64)
	status, after := apiPost(t, c, base+"/api/run/"+runID+"/open", map[string]any{"channel": "bank"})
	if status != 200 {
		t.Fatalf("open bank: %d %v", status, after)
	}
	minAfter, _ := after["clock"].(map[string]any)["minute"].(float64)
	if got := int64(minAfter - minBefore); got != want {
		t.Fatalf("opening bank moved the clock by %d minutes, want %d", got, want)
	}
}

// TestAPIHomeEmptiedOnPurposeStaysEmpty is the nil-vs-empty distinction
// game.HomeOf relies on: a player who removes every widget must not find the
// defaults back on the next load, the way "never touched the picker" would.
func TestAPIHomeEmptiedOnPurposeStaysEmpty(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "emptyhome@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000")

	status, state := apiPost(t, c, ts.URL+"/api/run/"+runID+"/home", map[string]any{"widgets": []string{}})
	if status != 200 {
		t.Fatalf("home: %d %v", status, state)
	}
	if home, _ := state["home"].([]any); len(home) != 0 {
		t.Fatalf("expected an empty home right after clearing it, got %v", home)
	}
	_, reread := apiGet(t, c, ts.URL+"/api/run/"+runID)
	if home, _ := reread["home"].([]any); len(home) != 0 {
		t.Fatalf("an emptied home should stay empty on reload, not revert to the defaults: %v", home)
	}
}

// TestPinWithoutHomeStillShowsMoneyOnHome guards a finding: /pin (and the
// classic view's own pin/unpin forms) can flip the money pin without ever
// touching Home, so the two could disagree — and the next Edit home save,
// built from a widget list that never had money in it because of that, would
// silently unpin money again.
func TestPinWithoutHomeStillShowsMoneyOnHome(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "pinsync@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000")

	status, state := apiPost(t, c, ts.URL+"/api/run/"+runID+"/pin", map[string]any{"key": "money", "pinned": true})
	if status != 200 {
		t.Fatalf("pin: %d %v", status, state)
	}
	home, _ := state["home"].([]any)
	if !containsAny(home, "money") {
		t.Fatalf("home should show money once pinned by /pin alone, got %v", home)
	}

	// Saving back exactly the list this response showed (money included, as
	// the Edit home picker itself would send) must keep money pinned, not
	// drop it.
	widgets := make([]string, len(home))
	for i, w := range home {
		widgets[i] = w.(string)
	}
	status, state = apiPost(t, c, ts.URL+"/api/run/"+runID+"/home", map[string]any{"widgets": widgets})
	if status != 200 {
		t.Fatalf("home: %d %v", status, state)
	}
	if pinned, _ := state["pinned"].([]any); !containsAny(pinned, "money") {
		t.Fatalf("saving the reconciled home list should keep money pinned: %v", pinned)
	}
}

func containsAny(xs []any, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

// ---------- beats: every LogEntry.Kind the engine emits maps to something
// (docs/GAME_SCREEN.md §10's kind vocabulary), not just narration/look/event
// ----------

func TestAPIBeatsMapAnswerAndLedgerKinds(t *testing.T) {
	ts, g := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "beatkinds@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000")

	ctx := context.Background()
	rec, err := g.Store.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	// A call/walk-in's Accept/Decline narration is the live conversation
	// itself, logged as an "answer" beat at once; any other channel's
	// narration is the other side's reply, scheduled to arrive later instead
	// (resolveAsk) — so this needs to be a walk-in to get an answer beat now.
	rec.Run.Inbox = append(rec.Run.Inbox, engine.Message{Channel: "walkin", Sender: "A Friend", State: engine.MsgUnread,
		Opened: true, Ask: &engine.Ask{Question: "Coming?",
			Accept:  []engine.Outcome{{Weight: 1, Narration: "Great, see you then."}},
			Decline: []engine.Outcome{{Weight: 1, Narration: "Ok, next time."}}}})
	if err := g.Store.PutRun(ctx, rec); err != nil {
		t.Fatal(err)
	}

	status, state := apiPost(t, c, ts.URL+"/api/run/"+runID+"/answer", map[string]any{"id": "t0", "choice": "accept"})
	if status != 200 {
		t.Fatalf("answer: %d %v", status, state)
	}
	if !beatsHaveKind(state["beats"], "answer", "Great, see you then.") {
		t.Fatalf("expected an answer-kind beat, got %v", state["beats"])
	}

	// Cross a dawn directly through the engine (this test harness's Now is
	// frozen, so there's no real waiting to do it through the API) and check
	// the ledger card comes through with kind "ledger", not blank.
	rec, err = g.Store.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	rec.Run.CatchUp(rec.Run.WallAtMinute(1440+60), 0)
	if err := g.Store.PutRun(ctx, rec); err != nil {
		t.Fatal(err)
	}
	_, state = apiGet(t, c, ts.URL+"/api/run/"+runID)
	if !beatsHaveKind(state["beats"], "ledger", "") {
		t.Fatalf("expected a ledger-kind beat after dawn, got %v", state["beats"])
	}
}

func beatsHaveKind(beats any, kind, outcome string) bool {
	list, _ := beats.([]any)
	for _, b := range list {
		bm, _ := b.(map[string]any)
		if bm["kind"] != kind {
			continue
		}
		if outcome == "" || bm["outcome"] == outcome {
			return true
		}
	}
	return false
}

// ---------- answer: pickup and let_go alongside accept/decline (§4.4, §13)
// ----------

func TestAPIAnswerAcceptsPickupAndLetGo(t *testing.T) {
	ts, g := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "answerchoices@example.com")
	runID := apiStartRun(t, ts.URL, c, "3600000")

	ctx := context.Background()
	rec, err := g.Store.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	rec.Run.Inbox = append(rec.Run.Inbox,
		// t0: a ringing call, answered with "pickup" (the same engine choice
		// as "accept", under the button label a call actually uses).
		engine.Message{Channel: "call", State: engine.MsgUnread,
			Ask: &engine.Ask{Question: "Pick up?", Accept: []engine.Outcome{{Weight: 1}}, Decline: []engine.Outcome{{Weight: 1}}}},
		// t1: a paper, let go with "let_go" (§13's replacement for /todo).
		engine.Message{Channel: "paper", Text: "Renew the domain", State: engine.MsgUnread, Opened: true},
	)
	if err := g.Store.PutRun(ctx, rec); err != nil {
		t.Fatal(err)
	}

	if status, state := apiPost(t, c, ts.URL+"/api/run/"+runID+"/answer", map[string]any{"id": "t0", "choice": "pickup"}); status != 200 {
		t.Fatalf("pickup: %d %v", status, state)
	}
	rec, _ = g.Store.GetRun(ctx, runID)
	if rec.Run.Inbox[0].State != engine.MsgAnswered {
		t.Fatalf("pickup should answer the call like accept would: %+v", rec.Run.Inbox[0])
	}

	if status, state := apiPost(t, c, ts.URL+"/api/run/"+runID+"/answer", map[string]any{"id": "t1", "choice": "let_go"}); status != 200 {
		t.Fatalf("let_go: %d %v", status, state)
	}
	rec, _ = g.Store.GetRun(ctx, runID)
	if rec.Run.Inbox[1].State != engine.MsgLetGo {
		t.Fatalf("let_go should let the paper go: %+v", rec.Run.Inbox[1])
	}

	if status, _ := apiPost(t, c, ts.URL+"/api/run/"+runID+"/answer", map[string]any{"id": "t1", "choice": "go"}); status != http.StatusBadRequest {
		t.Fatalf("'go' (a meeting) isn't modelled yet; expected 400, got %d", status)
	}
}

// ---------- busy.late (§3.4: "if the model is slower than the move, the
// block reads 'running late' until it answers") ----------

func TestApiBusyOfReadsLateAgainstThePromisedMinutes(t *testing.T) {
	run := engine.NewRun("r1", 1, 0, engine.Player{Idea: "x"})
	run.Busy = &engine.Busy{Kind: "move", StartMin: run.CurrentMin, UntilMin: run.CurrentMin}
	acting := &game.Acting{Text: "sketch the checkout screens", GiveMin: 60}

	b := apiBusyOf(run, acting)
	wantUntil := run.Busy.StartMin + 60
	if b == nil || b.Late || b.UntilMin != wantUntil {
		t.Fatalf("not late yet: %+v, want until_min %d", b, wantUntil)
	}

	run.CurrentMin = wantUntil + 1
	if b := apiBusyOf(run, acting); !b.Late {
		t.Fatalf("expected late once the promised minutes passed: %+v", b)
	}

	// "As long as it takes" (GiveMin <= 0) never reads late.
	acting.GiveMin = 0
	if b := apiBusyOf(run, acting); b.Late || b.UntilMin != 0 {
		t.Fatalf("an uncapped move should never be late: %+v", b)
	}

	// A GiveMin over the AsLongAsMinutes ceiling reads the ceiling, not the
	// raw request: applyMove itself clamps a landed move there regardless
	// of any time-stretch, so promising more would read "running late"
	// long after the move could actually have finished (finding).
	run.CurrentMin = run.Busy.StartMin
	acting.GiveMin = 10_000
	wantCeiling := run.Busy.StartMin + engine.DefaultTuning.AsLongAsMinutes
	if b := apiBusyOf(run, acting); b.UntilMin != wantCeiling {
		t.Fatalf("until_min = %d, want the AsLongAsMinutes ceiling %d", b.UntilMin, wantCeiling)
	}
}

// ---------- apps (§7.3, §13: "one row per channel that has ever had
// something arrive, with its unread count") ----------

// TestAPIAppsOfDedupesAChannelWhoseFirstMessageWasAlreadyRead guards a bug
// where the "seen this channel already" check was keyed off the same map as
// the unread count: a channel's first message being already-read (or
// answered/missed) meant its map entry was never created, so every later
// message on that channel re-appended a duplicate row instead of just
// bumping one row's count.
func TestAPIAppsOfDedupesAChannelWhoseFirstMessageWasAlreadyRead(t *testing.T) {
	inbox := []engine.MessageView{
		{ID: "t1", Channel: "whatsapp", State: engine.MsgAnswered},
		{ID: "t2", Channel: "whatsapp", State: engine.MsgUnread},
		{ID: "t3", Channel: "whatsapp", State: engine.MsgUnread},
		{ID: "t4", Channel: "email", State: engine.MsgRead},
	}
	apps := apiAppsOf(inbox, &engine.Run{})
	if len(apps) != 2 {
		t.Fatalf("expected one row per channel (2), got %d: %+v", len(apps), apps)
	}
	byChannel := map[string]apiApp{}
	for _, a := range apps {
		byChannel[a.Channel] = a
	}
	if wa := byChannel["whatsapp"]; wa.Unread != 2 || wa.Label != "WhatsApp" {
		t.Fatalf("whatsapp row: %+v, want unread 2", wa)
	}
	if em := byChannel["email"]; em.Unread != 0 || em.Label != "Mail" {
		t.Fatalf("email row: %+v, want unread 0", em)
	}
}

// TestAPIAppsOfKeepsALowWeightChannelOffUntilSomethingArrives is §4.2/§7.3:
// the drawer lists a segment's usual apps from the start, but one whose
// weight for the segment is below 0.3 (Instagram for B2B) only once
// something has arrived there.
func TestAPIAppsOfKeepsALowWeightChannelOffUntilSomethingArrives(t *testing.T) {
	run := &engine.Run{Player: engine.Player{Segment: engine.SegmentB2BSaaS}, Content: &engine.Content{Channels: map[string]engine.ChannelDef{
		"whatsapp":  {ID: "whatsapp", Weights: map[engine.Segment]float64{engine.SegmentB2BSaaS: 1}},
		"instagram": {ID: "instagram", Weights: map[engine.Segment]float64{engine.SegmentB2BSaaS: 0.1}},
	}}}
	has := func(apps []apiApp, ch string) bool {
		for _, a := range apps {
			if a.Channel == ch {
				return true
			}
		}
		return false
	}
	apps := apiAppsOf(nil, run)
	if !has(apps, "whatsapp") || has(apps, "instagram") {
		t.Fatalf("before any arrival: want whatsapp and not instagram, got %+v", apps)
	}
	apps = apiAppsOf([]engine.MessageView{{ID: "t1", Channel: "instagram", State: engine.MsgUnread}}, run)
	if !has(apps, "instagram") {
		t.Fatalf("after an instagram arrival: want instagram, got %+v", apps)
	}
}
