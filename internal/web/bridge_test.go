package web

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ramank775/founder-sim/bridge"
	"github.com/ramank775/founder-sim/internal/llm"
)

// A fake Ollama on "the player's machine": OpenAI-compatible, returns a
// valid turn proposal. It must only ever be reached through the bridge.
func fakeOllama(t *testing.T, hits *int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits++
		var req struct {
			Messages []llm.Message `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		last := req.Messages[len(req.Messages)-1].Content
		content := `{"narration":"Narrated on your own GPU.","kind":"move","minutes":30}`
		if strings.Contains(last, `"segment"`) {
			content = `{"segment":"b2c"}`
		}
		if strings.Contains(last, `{"ok":true}`) {
			content = `{"ok":true}`
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "llama3.1", "choices": []map[string]any{{"message": map[string]string{"content": content}}},
		})
	}))
}

func TestTurnThroughBridgeToLocalModel(t *testing.T) {
	ts, g := newTestServer(t)
	defer ts.Close()
	// Real OpenAI-compatible client this time; the fake model is the local one.
	g.NewClient = func(cfg llm.Config) llm.Client { return llm.NewOpenAICompat(cfg) }

	hits := 0
	local := fakeOllama(t, &hits)
	defer local.Close()

	c := client(t)
	_, body := post(t, c, ts.URL+"/login", url.Values{"email": {"gpu@example.com"}}, false)
	m := regexp.MustCompile(`href="(` + regexp.QuoteMeta(ts.URL) + `/login/[a-f0-9]+)"`).FindStringSubmatch(body)
	get(t, c, m[1])

	// Create a bridge token from Settings and read it off the page.
	post(t, c, ts.URL+"/settings/bridge-token", nil, false)
	_, body = get(t, c, ts.URL+"/settings")
	tm := regexp.MustCompile(`-token ([a-f0-9]{48})`).FindStringSubmatch(body)
	if tm == nil {
		t.Fatalf("no bridge token on settings page:\n%s", body)
	}
	token := tm[1]

	// Without a bridge running, saving bridge://llm with probe reports it plainly.
	_, body = post(t, c, ts.URL+"/settings", url.Values{"base_url": {"bridge://llm"}, "model": {"llama3.1"}, "probe": {"1"}}, false)
	if !strings.Contains(body, "not connected") {
		t.Fatalf("expected a 'bridge not connected' message:\n%s", body)
	}

	// Start the bridge on "the player's machine".
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go (&bridge.Client{Server: ts.URL, Token: token, Services: map[string]string{"llm": local.URL}, Log: log.New(io.Discard, "", 0)}).Run(ctx)
	srv := ts.Config.Handler.(*Server)
	deadline := time.Now().Add(5 * time.Second)
	for {
		p, _ := srv.Auth.Store.GetPlayerByEmail(context.Background(), "gpu@example.com")
		if srv.Hub.Connected(p.ID) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("bridge never connected")
		}
		time.Sleep(20 * time.Millisecond)
	}
	_, body = get(t, c, ts.URL+"/settings")
	if !strings.Contains(body, "<b>connected</b>") {
		t.Fatal("settings page does not show the bridge as connected")
	}

	// Now probe succeeds through the bridge.
	_, body = post(t, c, ts.URL+"/settings", url.Values{"base_url": {"bridge://llm"}, "model": {"llama3.1"}, "probe": {"1"}}, false)
	if !strings.Contains(body, "Endpoint answered") {
		t.Fatalf("probe through bridge failed:\n%s", body)
	}

	// Start a run and take a turn: classification and narration both go
	// server -> hub -> bridge -> local model.
	resp, err := c.PostForm(ts.URL+"/new", url.Values{"job": {"x"}, "idea": {"a diet app"}, "technical": {"yes"}, "age": {"25"}, "savings": {"100000"}, "time_scale_ms": {"3600000"}})
	if err != nil {
		t.Fatal(err)
	}
	runURL := resp.Request.URL.String()
	resp.Body.Close()
	runID := strings.TrimPrefix(runURL, ts.URL+"/run/")
	actStatus, actBody := apiPost(t, c, ts.URL+"/api/run/"+runID+"/act", map[string]any{"text": "build a landing page"})
	if actStatus != http.StatusAccepted {
		t.Fatalf("act through bridge: expected 202, got %d: %v", actStatus, actBody)
	}
	var state map[string]any
	deadline = time.Now().Add(5 * time.Second)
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
		t.Fatal("turn through bridge never landed within 5s")
	}
	beats, _ := state["beats"].([]any)
	last, _ := beats[len(beats)-1].(map[string]any)
	if setup, _ := last["setup"].(string); !strings.Contains(setup, "Narrated on your own GPU.") {
		t.Fatalf("turn through bridge failed, last beat: %v", last)
	}
	if hits < 3 { // probe + classify + turn
		t.Fatalf("local model hit %d times, expected >= 3", hits)
	}
	rec, _ := g.Store.GetRun(context.Background(), runID)
	if rec.Run.Player.Segment != "b2c" {
		t.Fatalf("classification did not come from the local model: %s", rec.Run.Player.Segment)
	}

	// Revoke the token: the bridge's next poll is rejected and turns fail
	// cleanly. Move well past the previous move's busy window first, so the
	// failure is the bridge being gone, not the founder still occupied.
	g.Now = func() int64 { return 1_000_000 + 1_000_000 }
	post(t, c, ts.URL+"/settings/bridge-token", url.Values{"revoke": {"1"}}, false)
	srv.Hub.StaleAfter = time.Millisecond
	time.Sleep(5 * time.Millisecond)
	status, body2 := apiPost(t, c, ts.URL+"/api/run/"+runID+"/act", map[string]any{"text": "anything"})
	if status != http.StatusAccepted {
		t.Fatalf("act while the bridge is down: expected 202, got %d: %v", status, body2)
	}
	// The model call itself fails once the goroutine actually reaches it;
	// poll busy.error the same way every other async-failure check does.
	var failErr string
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, b := apiGet(t, c, ts.URL+"/api/run/"+runID)
		if busy, ok := b["busy"].(map[string]any); ok {
			if e, _ := busy["error"].(string); e != "" {
				failErr = e
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(failErr, "not connected") {
		t.Fatalf("expected a clean 'bridge not connected' failure, got %q", failErr)
	}
}
