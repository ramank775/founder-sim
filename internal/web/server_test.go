package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ramank775/founder-sim/bridge"
	"github.com/ramank775/founder-sim/engine"
	"github.com/ramank775/founder-sim/internal/auth"
	"github.com/ramank775/founder-sim/internal/game"
	"github.com/ramank775/founder-sim/internal/llm"
	"github.com/ramank775/founder-sim/internal/store"
	"github.com/ramank775/founder-sim/kb"
	"github.com/ramank775/founder-sim/plugin"
	"github.com/ramank775/founder-sim/plugins/notepad"
)

func newTestServer(t *testing.T) (*httptest.Server, *game.Service) {
	t.Helper()
	return newTestServerClient(t, func(llm.Config) llm.Client { return &llm.Fake{} })
}

// newTestServerClient is newTestServer with an injectable model client, for
// tests that need to hold a model call open (e.g. to race a second write
// against a move in flight).
func newTestServerClient(t *testing.T, newClient func(llm.Config) llm.Client) (*httptest.Server, *game.Service) {
	t.Helper()
	st, err := store.OpenFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base, err := kb.Load("../../content")
	if err != nil {
		t.Fatal(err)
	}
	reg := plugin.NewRegistry()
	if _, err := reg.Register(context.Background(), notepad.New()); err != nil {
		t.Fatal(err)
	}
	cipher, _ := auth.NewCipher("test-master-key-1234567890")
	ts := httptest.NewServer(http.NotFoundHandler())
	a := &auth.Auth{Store: st, Sender: auth.LogSender{}, BaseURL: ts.URL, DevEcho: true}
	now := int64(1_000_000)
	g := &game.Service{Store: st, KB: base, Plugins: reg,
		NewClient: newClient,
		Now:       func() int64 { return now },
	}
	srv, err := New(a, g, cipher, bridge.NewHub(), true)
	if err != nil {
		t.Fatal(err)
	}
	ts.Config.Handler = srv
	return ts, g
}

func client(t *testing.T) *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

func post(t *testing.T, c *http.Client, u string, form url.Values, hx bool) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", u, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if hx {
		req.Header.Set("HX-Request", "true")
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func get(t *testing.T, c *http.Client, u string) (int, string) {
	t.Helper()
	resp, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestWholeLoop(t *testing.T) {
	ts, g := newTestServer(t)
	defer ts.Close()
	c := client(t)

	// Login via magic link (dev echo puts it in the page).
	_, body := post(t, c, ts.URL+"/login", url.Values{"email": {"raman@example.com"}}, false)
	m := regexp.MustCompile(`href="(` + regexp.QuoteMeta(ts.URL) + `/login/[a-f0-9]+)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no magic link in page:\n%s", body)
	}
	if code, body := get(t, c, m[1]); code != 200 || !strings.Contains(body, "Runs") {
		t.Fatalf("login did not land on home: %d\n%s", code, body)
	}
	// Second use of the same link must fail.
	if _, body := get(t, c, m[1]); !strings.Contains(body, "invalid or has expired") {
		t.Fatal("magic link was reusable")
	}

	// Configure a model (fake in tests; the config is still stored encrypted).
	post(t, c, ts.URL+"/settings", url.Values{"base_url": {"http://fake"}, "model": {"fake"}, "api_key": {"sk-secret"}}, false)

	// Start a run with the notepad enabled and a 10-second day.
	resp, err := c.PostForm(ts.URL+"/new", url.Values{
		"job": {"backend dev"}, "idea": {"GST invoices over WhatsApp"}, "technical": {"yes"},
		"age": {"30"}, "marital": {"married"}, "kids": {"none"}, "savings": {"6,00,000"},
		"ob_label_1": {"rent"}, "ob_amount_1": {"30000"},
		"time_scale_ms": {"10000"}, "plugins": {"notepad"},
	})
	if err != nil {
		t.Fatal(err)
	}
	runURL := resp.Request.URL.String()
	resp.Body.Close()
	if !strings.Contains(runURL, "/run/") {
		t.Fatalf("expected redirect to run, got %s", runURL)
	}
	runID := strings.TrimPrefix(runURL, ts.URL+"/run/")

	// Take an action.
	status, actBody := apiPost(t, c, ts.URL+"/api/run/"+runID+"/act", map[string]any{"text": "Tell my father about it over dinner"})
	if status != http.StatusAccepted {
		t.Fatalf("act: expected 202, got %d: %v", status, actBody)
	}
	var state map[string]any
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st, b := apiGet(t, c, ts.URL+"/api/run/"+runID)
		if st != 200 {
			t.Fatalf("GET: %d", st)
		}
		if landed, ok := b["busy"].(map[string]any); ok {
			if _, hasUntil := landed["until_min"]; hasUntil {
				state = b
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if state == nil {
		t.Fatal("move never landed within 5s")
	}
	beats, _ := state["beats"].([]any)
	last, _ := beats[len(beats)-1].(map[string]any)
	if act, _ := last["action"].(string); !strings.Contains(act, "Tell my father") {
		t.Fatalf("act failed, last beat: %v", last)
	}
	if dev, _ := state["dev"].(map[string]any); dev == nil || dev["raw"] == "" {
		t.Fatalf("dev mode should expose the raw model output: %v", state["dev"])
	}
	// The landed move should leave the founder busy.
	if busy, _ := state["busy"].(map[string]any); busy == nil || busy["until_min"] == nil {
		t.Fatalf("the landed move should leave the founder busy: %v", state["busy"])
	}

	// Money hidden until pinned; checking the bank is allowed even mid-move
	// (docs/GAME_SCREEN.md §3.4: opening an app is one of the things a busy
	// founder can still do).
	if state["money"] != nil {
		t.Fatal("money shown without pin")
	}
	balStatus, balState := apiPost(t, c, ts.URL+"/api/run/"+runID+"/balance", map[string]any{})
	if balStatus != 200 {
		t.Fatalf("balance: %d %v", balStatus, balState)
	}
	balBeats, _ := balState["beats"].([]any)
	balLast, _ := balBeats[len(balBeats)-1].(map[string]any)
	if setup, _ := balLast["setup"].(string); !strings.Contains(setup, "₹6,00,000") {
		t.Fatalf("balance check wrong, last beat: %v", balLast)
	}
	pinStatus, pinState := apiPost(t, c, ts.URL+"/api/run/"+runID+"/pin", map[string]any{"key": "money", "pinned": true})
	if pinStatus != 200 {
		t.Fatalf("pin: %d %v", pinStatus, pinState)
	}
	if money, ok := pinState["money"].(float64); !ok || int64(money) != 600000 {
		t.Fatalf("pin failed, money = %v", pinState["money"])
	}

	// Notepad tool: add a note, set a reminder.
	_, toolResp := apiPost(t, c, ts.URL+"/api/run/"+runID+"/tool", map[string]any{"plugin": "notepad", "tool": "notepad", "input": "call the CA"})
	if html, _ := toolResp["html"].(string); !strings.Contains(html, "call the CA") {
		t.Fatalf("notepad add failed: %v", toolResp)
	}
	_, remindResp := apiPost(t, c, ts.URL+"/api/run/"+runID+"/tool", map[string]any{"plugin": "notepad", "tool": "notepad", "input": "remind 1: chase the agency"})
	if txt, _ := remindResp["text"].(string); !strings.Contains(txt, "Reminder set for day 1") {
		t.Fatalf("reminder failed: %v", remindResp)
	}

	// Advance the clock two days: reminder fires, notepad metric appears.
	g.Now = func() int64 { return 1_000_000 + 2*10_000 }
	_, state = apiGet(t, c, ts.URL+"/api/run/"+runID)
	if day, _ := state["day"].(float64); day != 2 {
		t.Fatalf("clock did not advance: day=%v", state["day"])
	}
	foundReminder := false
	for _, b := range state["beats"].([]any) {
		bm := b.(map[string]any)
		if bm["kind"] == "arrival" && strings.Contains(fmt.Sprint(bm["setup"]), "Reminder you set: chase the agency") {
			foundReminder = true
		}
	}
	if !foundReminder {
		t.Fatalf("reminder did not fire:\n%v", state["beats"])
	}

	// Let a paper go; the engine remembers. Two papers exist by now (the
	// model's own "Follow up…" from the first move, and the reminder's own
	// arrival) — pick whichever is still open (unread/read), the same as
	// the classic view's per-message "let it go" button only ever showed
	// for one that hadn't already expired to missed.
	var paperID string
	for _, item := range state["inbox"].([]any) {
		im := item.(map[string]any)
		if im["channel"] == "paper" && (im["state"] == "unread" || im["state"] == "read") {
			paperID = im["id"].(string)
			break
		}
	}
	if paperID == "" {
		t.Fatalf("no paper to let go:\n%v", state["inbox"])
	}
	todoStatus, todoBody := apiPost(t, c, ts.URL+"/api/run/"+runID+"/todo", map[string]any{"id": paperID, "action": "let_go"})
	if todoStatus != 200 {
		t.Fatalf("let_go: %d %v", todoStatus, todoBody)
	}
	rec, _ := g.Store.GetRun(context.Background(), runID)
	if len(rec.Run.Missed) == 0 {
		t.Fatal("dismissed todo not recorded as missed")
	}
	// Learned items persisted on the player: nothing discovered yet in 2 days, fine either way.
	if rec.Run.Player.Segment != "b2b_saas" || len(rec.Run.Risks) < 10 {
		t.Fatalf("run not set up: segment=%s risks=%d", rec.Run.Player.Segment, len(rec.Run.Risks))
	}

	// Exit; only the founder can.
	exitStatus, exitState := apiPost(t, c, ts.URL+"/api/run/"+runID+"/exit", map[string]any{"type": "walked_away", "note": "not yet"})
	if exitStatus != 200 {
		t.Fatalf("exit: %d %v", exitStatus, exitState)
	}
	exit, _ := exitState["exit"].(map[string]any)
	if exit == nil || exit["type"] != "walked_away" || exit["day"].(float64) != 2 {
		t.Fatalf("exit state wrong: %v", exit)
	}
	if actStatus2, _ := apiPost(t, c, ts.URL+"/api/run/"+runID+"/act", map[string]any{"text": "anything"}); actStatus2 != http.StatusConflict {
		t.Fatalf("exited run still accepts actions: %d", actStatus2)
	}

	// A different user cannot see this run.
	c2 := client(t)
	_, body = post(t, c2, ts.URL+"/login", url.Values{"email": {"other@example.com"}}, false)
	m = regexp.MustCompile(`href="(` + regexp.QuoteMeta(ts.URL) + `/login/[a-f0-9]+)"`).FindStringSubmatch(body)
	get(t, c2, m[1])
	if code, _ := get(t, c2, runURL); code != 404 {
		t.Fatalf("run leaked to another player: %d", code)
	}
}

// TestAPICupsHiddenAtZeroShownAfterOne is the fix for a finding: the cups
// line used to be unconditional, always reading "0 cups today" even before
// the first one.
func TestAPICupsHiddenAtZeroShownAfterOne(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "hud@example.com")
	runID := apiStartRun(t, ts.URL, c, "10000")

	_, state := apiGet(t, c, ts.URL+"/api/run/"+runID)
	body, _ := state["body"].(map[string]any)
	if cups, _ := body["cups"].(float64); cups != 0 {
		t.Fatalf("a fresh run should have 0 cups, got %v", body["cups"])
	}

	status, state := apiPost(t, c, ts.URL+"/api/run/"+runID+"/coffee", map[string]any{})
	if status != 200 {
		t.Fatalf("coffee: %d", status)
	}
	body, _ = state["body"].(map[string]any)
	if cups, _ := body["cups"].(float64); cups != 1 {
		t.Fatalf("cup not shown: %v", body)
	}
}

// TestAPIRingingCallVisibleAndAnswerable is the fix for a finding: a present
// player only ever saw the classic HUD's own 5s poll auto-refresh; #game
// (which held the ringing call itself and its Answer button) never did, so a
// call could ring out and be missed while the player sat right there. Ported
// to the JSON API: a ringing call's question is visible before pickup (the
// one live-ask exception, §13), and answering stops it ringing.
func TestAPIRingingCallVisibleAndAnswerable(t *testing.T) {
	ts, g := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "ringing@example.com")
	runID := apiStartRun(t, ts.URL, c, "10000")

	ctx := context.Background()
	rec, err := g.Store.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.Run.Inbox) != 0 {
		t.Fatalf("expected an empty inbox on a fresh run, got %+v", rec.Run.Inbox)
	}
	rec.Run.NPCs = append(rec.Run.NPCs, engine.NPC{ID: "npc-1", Name: "Amma", Relation: "parent"})
	rec.Run.Inbox = append(rec.Run.Inbox, engine.Message{
		Channel: "call", From: "npc-1", At: rec.Run.CurrentMin, State: engine.MsgUnread,
		UntilMin: rec.Run.CurrentMin + 10,
		Ask:      &engine.Ask{Question: "Pick up?", Accept: []engine.Outcome{{Weight: 1}}, Decline: []engine.Outcome{{Weight: 1}}},
	})
	if err := g.Store.PutRun(ctx, rec); err != nil {
		t.Fatal(err)
	}

	_, state := apiGet(t, c, ts.URL+"/api/run/"+runID)
	call := findInboxMessage(state, "call")
	if call == nil || call["from"] != "Amma" || call["state"] != "unread" {
		t.Fatalf("the ringing call should be visible, named, and still ringing: %v", call)
	}
	if _, ok := call["ask"]; !ok {
		t.Fatalf("a ringing call needs its ask exposed (the Accept button's minutes, §7.5): %v", call)
	}

	status, body := apiPost(t, c, ts.URL+"/api/run/"+runID+"/answer", map[string]any{"id": call["id"], "choice": "pickup"})
	if status != 200 {
		t.Fatalf("picking up the call: %d %v", status, body)
	}
	_, state = apiGet(t, c, ts.URL+"/api/run/"+runID)
	call = findInboxMessage(state, "call")
	if call == nil || call["state"] == "unread" {
		t.Fatalf("an answered call should stop ringing: %v", call)
	}
}

func findInboxMessage(state map[string]any, channel string) map[string]any {
	for _, item := range state["inbox"].([]any) {
		m := item.(map[string]any)
		if m["channel"] == channel {
			return m
		}
	}
	return nil
}

// TestAPIWhiteboardAddFromInboxItem is the fix for two findings: the "add to
// whiteboard" button posts op=add and src with no text, and the derived line
// used to fall back to a game-written "Follow up" rather than leaving
// genuinely nothing to say as nothing.
func TestAPIWhiteboardAddFromInboxItem(t *testing.T) {
	ts, g := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "board@example.com")
	runID := apiStartRun(t, ts.URL, c, "10000")

	ctx := context.Background()
	rec, err := g.Store.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	due := rec.Run.CurrentMin + 3*1440 + 60 // a few days out, so the weekday actually matters
	rec.Run.Inbox = append(rec.Run.Inbox,
		// t0: a real sender and subject, opened, with a due date.
		engine.Message{Channel: "whatsapp", Sender: "Landlord", Subject: "Rent", DueAt: due,
			State: engine.MsgRead, Opened: true},
		// t1: an unopened, sender-less paper — nothing to derive a line from.
		engine.Message{Channel: "paper", Text: "A paper nobody has read", State: engine.MsgUnread})
	if err := g.Store.PutRun(ctx, rec); err != nil {
		t.Fatal(err)
	}

	status, state := apiPost(t, c, ts.URL+"/api/run/"+runID+"/board", map[string]any{"op": "add", "src": "t0"})
	if status != 200 {
		t.Fatalf("add to whiteboard from an inbox item: %d %v", status, state)
	}
	board, _ := state["board"].([]any)
	if len(board) == 0 {
		t.Fatalf("no whiteboard line added: %v", state)
	}
	item, _ := board[len(board)-1].(map[string]any)
	text, _ := item["text"].(string)
	if !strings.Contains(text, "Landlord · Rent") {
		t.Fatalf("whiteboard line should be derived from the sender and subject, got %q", text)
	}
	if !strings.Contains(text, "· by "+rec.Run.Weekday(due).String()[:3]+" ") {
		t.Fatalf("whiteboard due line should name the weekday, got %q", text)
	}
	if strings.Contains(text, "Follow up") {
		t.Fatalf("whiteboard should never write placeholder text, got %q", text)
	}

	// A message with nothing to derive a line from stays a rejection, not a
	// fabricated line.
	status2, _ := apiPost(t, c, ts.URL+"/api/run/"+runID+"/board", map[string]any{"op": "add", "src": "t1"})
	if status2 != http.StatusBadRequest {
		t.Fatalf("adding from a sender-less unopened paper should be refused, got %d", status2)
	}
}

// TestAPIWhiteboardAddFromInboxItemFallsBackToAskOrText is the fix for a
// finding: a question-only ask (the flatmate's "₹1800 by Sat?") or a plain
// WhatsApp line (family's "Did you eat?") has no Subject at all, and the
// derived line used to drop the message's actual content, leaving nothing
// but the sender's name.
func TestAPIWhiteboardAddFromInboxItemFallsBackToAskOrText(t *testing.T) {
	ts, g := newTestServer(t)
	defer ts.Close()
	c := client(t)
	apiLogin(t, ts.URL, c, "board2@example.com")
	runID := apiStartRun(t, ts.URL, c, "10000")

	ctx := context.Background()
	rec, err := g.Store.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	rec.Run.Inbox = append(rec.Run.Inbox,
		// t0: no subject, a question-only ask.
		engine.Message{Channel: "whatsapp", Sender: "Your flatmate", State: engine.MsgRead, Opened: true,
			Ask: &engine.Ask{Question: "Electricity share ₹1800 by Sat?"}},
		// t1: no subject, no ask, just a plain message body.
		engine.Message{Channel: "whatsapp", Sender: "Amma", Text: "Did you eat? Everything ok at work?",
			State: engine.MsgRead, Opened: true})
	if err := g.Store.PutRun(ctx, rec); err != nil {
		t.Fatal(err)
	}

	status, state := apiPost(t, c, ts.URL+"/api/run/"+runID+"/board", map[string]any{"op": "add", "src": "t0"})
	if status != 200 {
		t.Fatalf("add to whiteboard from a question-only ask: %d %v", status, state)
	}
	board, _ := state["board"].([]any)
	item, _ := board[len(board)-1].(map[string]any)
	if text, _ := item["text"].(string); text != "Your flatmate · Electricity share ₹1800 by Sat?" {
		t.Fatalf("expected the ask's question, got %q", text)
	}

	status2, state2 := apiPost(t, c, ts.URL+"/api/run/"+runID+"/board", map[string]any{"op": "add", "src": "t1"})
	if status2 != 200 {
		t.Fatalf("add to whiteboard from a plain message: %d %v", status2, state2)
	}
	board2, _ := state2["board"].([]any)
	item2, _ := board2[len(board2)-1].(map[string]any)
	// FirstHeadline (the same fallback reminderText/missedLabel already use)
	// cuts at the first sentence: "Did you eat", not the whole two-sentence body.
	if text, _ := item2["text"].(string); text != "Amma · Did you eat" {
		t.Fatalf("expected the message's first sentence, got %q", text)
	}
}

func TestSanitize(t *testing.T) {
	in := `<div class="x" onclick="evil()"><script>alert(1)</script><b>ok</b><a href="x">l</a></div>`
	out := sanitizeHTML(in)
	if strings.Contains(out, "<script") || strings.Contains(out, "onclick") || strings.Contains(out, "<a ") {
		t.Fatalf("sanitizer let something through: %s", out)
	}
	if !strings.Contains(out, `<div class="x">`) || !strings.Contains(out, "<b>ok</b>") {
		t.Fatalf("sanitizer stripped allowed markup: %s", out)
	}
}

func TestIndianCommas(t *testing.T) {
	for n, want := range map[int64]string{0: "0", 999: "999", 1000: "1,000", 100000: "1,00,000", 12345678: "1,23,45,678", -50000: "-50,000"} {
		if got := commas(n); got != want {
			t.Errorf("commas(%d) = %s, want %s", n, got, want)
		}
	}
}
