package web

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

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

	// Take an action.
	code, body := post(t, c, runURL+"/act", url.Values{"action": {"Tell my father about it over dinner"}}, true)
	if code != 200 || !strings.Contains(body, "Tell my father") || !strings.Contains(body, "raw model output") {
		t.Fatalf("act failed: %d\n%s", code, body)
	}
	// The HUD lives outside #game now (finding: it used to scroll away with
	// the log, since it sat inside #game), so "busy until" shows on its own
	// fragment, not on /act's own #game response.
	_, hud := get(t, c, runURL+"/hud")
	if !strings.Contains(hud, "busy until") {
		t.Fatalf("the landed move should leave the founder busy:\n%s", hud)
	}

	// Money hidden until pinned; checking the bank is allowed even mid-move
	// (docs/GAME_SCREEN.md §3.4: opening an app is one of the things a busy
	// founder can still do).
	if strings.Contains(body, "money <b>") {
		t.Fatal("money shown without pin")
	}
	_, body = post(t, c, runURL+"/balance", nil, true)
	if !strings.Contains(body, "₹6,00,000") {
		t.Fatalf("balance check wrong:\n%s", body)
	}
	_, body = post(t, c, runURL+"/pin", nil, true)
	if !strings.Contains(body, "money <b>₹6,00,000</b>") {
		t.Fatalf("pin failed:\n%s", body)
	}

	// Notepad tool: add a note, set a reminder.
	_, body = post(t, c, runURL+"/tool/notepad/notepad", url.Values{"input": {"call the CA"}}, true)
	if !strings.Contains(body, "call the CA") {
		t.Fatalf("notepad add failed:\n%s", body)
	}
	_, body = post(t, c, runURL+"/tool/notepad/notepad", url.Values{"input": {"remind 1: chase the agency"}}, true)
	if !strings.Contains(body, "Reminder set for day 1") {
		t.Fatalf("reminder failed:\n%s", body)
	}

	// Advance the clock two days: reminder fires, notepad metric appears.
	g.Now = func() int64 { return 1_000_000 + 2*10_000 }
	_, body = get(t, c, runURL+"/classic")
	if !strings.Contains(body, "Reminder you set: chase the agency") {
		t.Fatalf("reminder did not fire:\n%s", body)
	}
	if !strings.Contains(body, "Day <b>2</b>") {
		t.Fatalf("clock did not advance:\n%s", body)
	}

	// Let a paper go; the engine remembers.
	m = regexp.MustCompile(`/todo/(t\d+)/dismiss`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no todo to dismiss:\n%s", body)
	}
	post(t, c, runURL+"/todo/"+m[1]+"/dismiss", nil, true)
	rec, _ := g.Store.GetRun(context.Background(), strings.TrimPrefix(runURL, ts.URL+"/run/"))
	if len(rec.Run.Missed) == 0 {
		t.Fatal("dismissed todo not recorded as missed")
	}
	// Learned items persisted on the player: nothing discovered yet in 2 days, fine either way.
	if rec.Run.Player.Segment != "b2b_saas" || len(rec.Run.Risks) < 10 {
		t.Fatalf("run not set up: segment=%s risks=%d", rec.Run.Player.Segment, len(rec.Run.Risks))
	}

	// Exit; only the founder can.
	resp, _ = c.PostForm(runURL+"/exit", url.Values{"kind": {"walked_away"}, "note": {"not yet"}})
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "Run over") || !strings.Contains(string(b), "walked_away on day 2") {
		t.Fatalf("exit page wrong:\n%s", b)
	}
	if code, _ := post(t, c, runURL+"/act", url.Values{"action": {"anything"}}, true); code != 400 {
		t.Fatalf("exited run still accepts actions: %d", code)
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

// TestClassicHUDTopBarPauseAndPoll is the fix for a finding: the day/time/
// energy HUD sits at the top of the classic screen, above the log, with
// Pause/Resume and a cups line that stays hidden until there is a cup, and
// its own poll route keeps the run's `seen` presence current.
func TestClassicHUDTopBarPauseAndPoll(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	c := client(t)

	_, body := post(t, c, ts.URL+"/login", url.Values{"email": {"hud@example.com"}}, false)
	m := regexp.MustCompile(`href="(` + regexp.QuoteMeta(ts.URL) + `/login/[a-f0-9]+)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no magic link in page:\n%s", body)
	}
	get(t, c, m[1])
	post(t, c, ts.URL+"/settings", url.Values{"base_url": {"http://fake"}, "model": {"fake"}, "api_key": {"sk-secret"}}, false)

	resp, err := c.PostForm(ts.URL+"/new", url.Values{
		"job": {"backend dev"}, "idea": {"A HUD"}, "technical": {"yes"},
		"age": {"30"}, "marital": {"single"}, "kids": {"none"}, "savings": {"1,00,000"},
		"time_scale_ms": {"10000"},
	})
	if err != nil {
		t.Fatal(err)
	}
	runURL := resp.Request.URL.String()
	resp.Body.Close()

	// The classic view moved to its own /classic path (milestone 3: GET
	// /run/{id} itself now serves the new screen).
	code, body := get(t, c, runURL+"/classic")
	if code != 200 {
		t.Fatalf("run page: %d", code)
	}
	if hudAt, logAt := strings.Index(body, `id="hud"`), strings.Index(body, `class="log"`); hudAt < 0 || logAt < 0 || hudAt > logAt {
		t.Fatalf("HUD is not above the log:\n%s", body)
	}
	// The HUD must sit outside #game (finding): nested inside it, the sticky
	// bar scrolled away with #game once the page grew past a phone screen,
	// since a sticky element can't stay pinned once its own container has
	// scrolled out of view.
	if hudAt, gameAt := strings.Index(body, `id="hud"`), strings.Index(body, `id="game"`); gameAt < 0 || hudAt > gameAt {
		t.Fatalf("HUD is not outside #game:\n%s", body)
	}
	if strings.Contains(body, "cups today") {
		t.Fatal("cups line should be hidden at zero cups")
	}
	if strings.Contains(body, "that took a slot") {
		t.Fatal("leftover slot copy")
	}
	if !strings.Contains(body, ">Pause<") {
		t.Fatalf("expected a Pause control in the HUD:\n%s", body)
	}

	// A cup shows the count once there is one (finding: the cups line was
	// unconditional before, always reading "0 cups today"). The HUD lives
	// outside #game (finding: it used to scroll away with the log, since it
	// sat inside #game), so it's checked on its own fragment, not on the
	// action's own #game response.
	post(t, c, runURL+"/coffee", nil, true)
	_, body = get(t, c, runURL+"/hud")
	if !strings.Contains(body, "1 cup today") {
		t.Fatalf("cup not shown:\n%s", body)
	}

	// Pause, then Resume, through the classic routes (finding).
	post(t, c, runURL+"/pause", nil, true)
	_, body = get(t, c, runURL+"/hud")
	if !strings.Contains(body, ">Resume<") {
		t.Fatalf("pause did not flip the control:\n%s", body)
	}
	post(t, c, runURL+"/resume", nil, true)
	_, body = get(t, c, runURL+"/hud")
	if !strings.Contains(body, ">Pause<") {
		t.Fatalf("resume did not flip the control back:\n%s", body)
	}

	// The HUD's own poll route renders just the fragment (finding, presence).
	code, body = get(t, c, runURL+"/hud")
	if code != 200 || !strings.Contains(body, `id="hud"`) {
		t.Fatalf("hud poll: %d\n%s", code, body)
	}
}

// TestHUDShowsRingingCallAndAnswers is the fix for a finding: a present
// player only ever saw the HUD's own 5s poll auto-refresh; #game (which held
// the ringing call itself and its Answer button) never did, so a call could
// ring out and be missed while the player sat right there.
func TestHUDShowsRingingCallAndAnswers(t *testing.T) {
	ts, g := newTestServer(t)
	defer ts.Close()
	c := client(t)

	_, body := post(t, c, ts.URL+"/login", url.Values{"email": {"ringing@example.com"}}, false)
	m := regexp.MustCompile(`href="(` + regexp.QuoteMeta(ts.URL) + `/login/[a-f0-9]+)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no magic link in page:\n%s", body)
	}
	get(t, c, m[1])
	post(t, c, ts.URL+"/settings", url.Values{"base_url": {"http://fake"}, "model": {"fake"}, "api_key": {"sk-secret"}}, false)

	resp, err := c.PostForm(ts.URL+"/new", url.Values{
		"job": {"backend dev"}, "idea": {"A ringing phone"}, "technical": {"yes"},
		"age": {"30"}, "marital": {"single"}, "kids": {"none"}, "savings": {"1,00,000"},
		"time_scale_ms": {"10000"},
	})
	if err != nil {
		t.Fatal(err)
	}
	runURL := resp.Request.URL.String()
	resp.Body.Close()
	runID := strings.TrimPrefix(runURL, ts.URL+"/run/")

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

	_, hud := get(t, c, runURL+"/hud")
	if !strings.Contains(hud, "Amma") || !strings.Contains(hud, "calling") || !strings.Contains(hud, "Pick up") {
		t.Fatalf("HUD should show the ringing call with an answerable button:\n%s", hud)
	}

	code, _ := post(t, c, runURL+"/answer", url.Values{"id": {"t0"}, "choice": {"accept"}}, true)
	if code != 200 {
		t.Fatalf("answering the call from the HUD's own button: %d", code)
	}
	_, hud = get(t, c, runURL+"/hud")
	if strings.Contains(hud, "calling") {
		t.Fatalf("an answered call should stop ringing in the HUD:\n%s", hud)
	}
}

// TestClassicAddToWhiteboardFromInboxItem is the fix for two findings: the
// classic "add to whiteboard" button posts op=add and src with no text, and
// the classic handler used to pass that empty text straight through and
// always 400 (htmx does not swap a 4xx, so the button silently did nothing);
// and the derived line used to fall back to a game-written "Follow up"
// rather than leaving genuinely nothing to say as nothing.
func TestClassicAddToWhiteboardFromInboxItem(t *testing.T) {
	ts, g := newTestServer(t)
	defer ts.Close()
	c := client(t)

	_, body := post(t, c, ts.URL+"/login", url.Values{"email": {"board@example.com"}}, false)
	m := regexp.MustCompile(`href="(` + regexp.QuoteMeta(ts.URL) + `/login/[a-f0-9]+)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no magic link in page:\n%s", body)
	}
	get(t, c, m[1])
	post(t, c, ts.URL+"/settings", url.Values{"base_url": {"http://fake"}, "model": {"fake"}, "api_key": {"sk-secret"}}, false)

	resp, err := c.PostForm(ts.URL+"/new", url.Values{
		"job": {"backend dev"}, "idea": {"A whiteboard"}, "technical": {"yes"},
		"age": {"30"}, "marital": {"single"}, "kids": {"none"}, "savings": {"1,00,000"},
		"time_scale_ms": {"10000"},
	})
	if err != nil {
		t.Fatal(err)
	}
	runURL := resp.Request.URL.String()
	resp.Body.Close()
	runID := strings.TrimPrefix(runURL, ts.URL+"/run/")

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

	code, body := post(t, c, runURL+"/board", url.Values{"op": {"add"}, "src": {"t0"}}, true)
	if code != 200 {
		t.Fatalf("add to whiteboard from an inbox item: %d\n%s", code, body)
	}
	if !strings.Contains(body, "Landlord · Rent") {
		t.Fatalf("whiteboard line should be derived from the sender and subject, got:\n%s", body)
	}
	if !strings.Contains(body, "· by "+rec.Run.Weekday(due).String()[:3]+" ") {
		t.Fatalf("whiteboard due line should name the weekday, got:\n%s", body)
	}
	if strings.Contains(body, "Follow up") {
		t.Fatalf("whiteboard should never write placeholder text:\n%s", body)
	}
	if strings.Contains(body, "add a line") {
		t.Fatalf("the whiteboard's own add box should carry no placeholder copy:\n%s", body)
	}

	// A message with nothing to derive a line from stays a rejection, not a
	// fabricated line.
	code, _ = post(t, c, runURL+"/board", url.Values{"op": {"add"}, "src": {"t1"}}, true)
	if code != http.StatusBadRequest {
		t.Fatalf("adding from a sender-less unopened paper should be refused, got %d", code)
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
