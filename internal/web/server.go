// Package web is the htmx UI. Every handler is thin: resolve the player,
// load the run, call game.Service, render a template or fragment.
package web

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ramank775/founder-sim/bridge"
	"github.com/ramank775/founder-sim/engine"
	"github.com/ramank775/founder-sim/internal/auth"
	"github.com/ramank775/founder-sim/internal/game"
	"github.com/ramank775/founder-sim/internal/llm"
	"github.com/ramank775/founder-sim/internal/store"
	"github.com/ramank775/founder-sim/plugin"
)

//go:embed templates/*.html
var tmplFS embed.FS

//go:embed static
var staticFS embed.FS

func init() {
	// The OS mime.types file, if present, can map .js to something other
	// than a JavaScript type; a module script only runs from one that says
	// "javascript". Force it so /static/ is right on every platform.
	mime.AddExtensionType(".js", "text/javascript; charset=utf-8")
	mime.AddExtensionType(".mjs", "text/javascript; charset=utf-8")
}

type Server struct {
	Auth   *auth.Auth
	Game   *game.Service
	Cipher *auth.Cipher
	Hub    *bridge.Hub // reverse tunnel to services on players' machines
	Dev    bool        // shows raw model output and the magic link inline
	tmpl   *template.Template
	mux    *http.ServeMux
}

type ctxKey int

const playerKey ctxKey = 1

func New(a *auth.Auth, g *game.Service, c *auth.Cipher, hub *bridge.Hub, dev bool) (*Server, error) {
	funcs := template.FuncMap{
		"rupees": func(n int64) string { return "₹" + commas(n) },
		"safe":   func(s string) template.HTML { return template.HTML(sanitizeHTML(s)) },
		"deref":  func(p *int64) int64 { return *p },
		"list":   func(xs ...int) []int { return xs },
		"clock":  engine.ClockString,
		"band":   engine.Band,
		"round5": func(x float64) int { return int(math.Round(x/5) * 5) },
		"nl2p": func(s string) template.HTML {
			var b strings.Builder
			for _, para := range strings.Split(strings.TrimSpace(s), "\n\n") {
				b.WriteString("<p>" + template.HTMLEscapeString(strings.TrimSpace(para)) + "</p>")
			}
			return template.HTML(b.String())
		},
	}
	t, err := template.New("").Funcs(funcs).ParseFS(tmplFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	s := &Server{Auth: a, Game: g, Cipher: c, Hub: hub, Dev: dev, tmpl: t, mux: http.NewServeMux()}
	s.routes()
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

func (s *Server) routes() {
	m := s.mux
	m.HandleFunc("GET /{$}", s.withPlayer(s.home, false))
	m.HandleFunc("POST /login", s.login)
	m.HandleFunc("GET /login/{token}", s.loginComplete)
	m.HandleFunc("POST /logout", s.logout)
	m.HandleFunc("GET /settings", s.withPlayer(s.settings, true))
	m.HandleFunc("POST /settings", s.withPlayer(s.settingsSave, true))
	m.HandleFunc("POST /settings/bridge-token", s.withPlayer(s.bridgeToken, true))
	m.Handle("/bridge/", bridge.Handler(s.Hub, s.Game.Store))
	m.HandleFunc("GET /new", s.withPlayer(s.newRun, true))
	m.HandleFunc("POST /new", s.withPlayer(s.newRunSubmit, true))
	// The new screen (docs/GAME_SCREEN.md §7) is designed separately and
	// lands in milestone 3; until then GET /run/{id} serves the classic,
	// server-rendered view, kept at parity with the engine on this branch.
	// gamePage (the Four Watches Preact board) and its static files are left
	// in place but unrouted: they predate the minute clock and would not
	// work against it.
	m.HandleFunc("GET /run/{id}", s.withRun(s.runPage))
	m.HandleFunc("GET /run/{id}/classic", s.withRun(s.runPage))
	s.apiRoutes()
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err) // the static/ directory is embedded at build time; this cannot fail
	}
	m.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(sub)))
	m.HandleFunc("POST /run/{id}/act", s.withRun(s.act))
	m.HandleFunc("POST /run/{id}/work", s.withRun(s.work))
	m.HandleFunc("POST /run/{id}/coffee", s.withRun(s.coffee))
	m.HandleFunc("POST /run/{id}/sleep", s.withRun(s.sleep))
	m.HandleFunc("POST /run/{id}/wake", s.withRun(s.wake))
	m.HandleFunc("POST /run/{id}/balance", s.withRun(s.balance))
	m.HandleFunc("POST /run/{id}/open", s.withRun(s.open))
	m.HandleFunc("POST /run/{id}/answer", s.withRun(s.answer))
	m.HandleFunc("POST /run/{id}/board", s.withRun(s.board))
	m.HandleFunc("POST /run/{id}/pin", s.withRun(s.pin))
	m.HandleFunc("POST /run/{id}/pause", s.withRun(s.pauseRun))
	m.HandleFunc("POST /run/{id}/resume", s.withRun(s.resumeRun))
	m.HandleFunc("GET /run/{id}/hud", s.withRun(s.hud))
	m.HandleFunc("POST /run/{id}/todo/{todo}/{what}", s.withRun(s.todo))
	m.HandleFunc("POST /run/{id}/tool/{plugin}/{tool}", s.withRun(s.tool))
	m.HandleFunc("POST /run/{id}/exit", s.withRun(s.exit))
	m.HandleFunc("GET /run/{id}/dev", s.withRun(s.devState))
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
}

// ---------- helpers ----------

func (s *Server) render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("render %s: %v", name, err)
	}
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, status int, msg string) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		s.render(w, "error.html", map[string]any{"Error": msg})
		return
	}
	http.Error(w, msg, status)
}

func playerFrom(r *http.Request) *store.Player {
	p, _ := r.Context().Value(playerKey).(*store.Player)
	return p
}

func (s *Server) withPlayer(h http.HandlerFunc, required bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p *store.Player
		if c, err := r.Cookie(auth.CookieName); err == nil {
			p, _ = s.Auth.Resolve(r.Context(), c.Value)
		}
		if p == nil && required {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), playerKey, p)))
	}
}

type runHandler func(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord)

func (s *Server) withRun(h runHandler) http.HandlerFunc {
	return s.withPlayer(func(w http.ResponseWriter, r *http.Request) {
		p := playerFrom(r)
		rec, err := s.Game.Store.GetRun(r.Context(), r.PathValue("id"))
		if err != nil || rec.PlayerID != p.ID {
			s.fail(w, r, http.StatusNotFound, "no such run")
			return
		}
		h(w, r, p, rec)
	}, true)
}

func (s *Server) llmConfig(p *store.Player) (llm.Config, error) {
	key, err := s.Cipher.Decrypt(p.APIKeyEnc)
	if err != nil {
		return llm.Config{}, err
	}
	cfg := llm.Config{BaseURL: p.LLMBaseURL, Model: p.LLMModel, APIKey: key, JSONMode: p.LLMJSONMode}
	// "bridge://llm": the model lives on the player's machine; route through their bridge.
	if svc, ok := bridge.ServiceFromURL(cfg.BaseURL); ok {
		cfg.HTTP = s.Hub.HTTPClient(p.ID, svc)
	}
	return cfg, nil
}

func (s *Server) settingsData(p *store.Player, msg string) map[string]any {
	return map[string]any{
		"Player": p, "HasKey": len(p.APIKeyEnc) > 0, "Message": msg,
		"BridgeConnected": s.Hub.Connected(p.ID), "BaseURL": s.Auth.BaseURL,
	}
}

// commas is the Indian digit grouping; the engine owns the implementation
// (engine.Rupees) since Look's stamped headline needs it too.
func commas(n int64) string { return engine.Rupees(n) }

// ---------- auth pages ----------

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	p := playerFrom(r)
	if p == nil {
		s.render(w, "login.html", map[string]any{"Dev": s.Dev})
		return
	}
	runs, _ := s.Game.Store.ListRuns(r.Context(), p.ID)
	s.render(w, "home.html", map[string]any{"Player": p, "Runs": runs, "NeedsLLM": p.LLMBaseURL == ""})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	url, err := s.Auth.Begin(r.Context(), r.FormValue("email"))
	if err != nil {
		s.render(w, "login.html", map[string]any{"Error": err.Error(), "Dev": s.Dev})
		return
	}
	s.render(w, "login.html", map[string]any{"Sent": true, "Link": url, "Dev": s.Dev})
}

func (s *Server) loginComplete(w http.ResponseWriter, r *http.Request) {
	_, tok, err := s.Auth.Complete(r.Context(), r.PathValue("token"))
	if err != nil {
		s.render(w, "login.html", map[string]any{"Error": err.Error(), "Dev": s.Dev})
		return
	}
	http.SetCookie(w, &http.Cookie{Name: auth.CookieName, Value: tok, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Expires: time.Now().Add(30 * 24 * time.Hour)})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.CookieName); err == nil {
		_ = s.Auth.Store.DeleteSession(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: auth.CookieName, Value: "", Path: "/", MaxAge: -1})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// ---------- settings ----------

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	s.render(w, "settings.html", s.settingsData(playerFrom(r), ""))
}

// bridgeToken issues (or rotates) the player's bridge token.
func (s *Server) bridgeToken(w http.ResponseWriter, r *http.Request) {
	p := playerFrom(r)
	if r.FormValue("revoke") == "1" {
		p.BridgeToken = ""
	} else {
		p.BridgeToken = bridge.NewToken()
	}
	if err := s.Game.Store.PutPlayer(r.Context(), p); err != nil {
		s.fail(w, r, 500, err.Error())
		return
	}
	http.Redirect(w, r, "/settings", http.StatusSeeOther)
}

func (s *Server) settingsSave(w http.ResponseWriter, r *http.Request) {
	p := playerFrom(r)
	p.LLMBaseURL = strings.TrimSpace(r.FormValue("base_url"))
	p.LLMModel = strings.TrimSpace(r.FormValue("model"))
	if k := strings.TrimSpace(r.FormValue("api_key")); k != "" {
		enc, err := s.Cipher.Encrypt(k)
		if err != nil {
			s.fail(w, r, 500, err.Error())
			return
		}
		p.APIKeyEnc = enc
	}
	msg := "Saved."
	if r.FormValue("probe") == "1" && p.LLMBaseURL != "" {
		cfg, err := s.llmConfig(p)
		if err == nil {
			cfg, err = llm.Probe(r.Context(), cfg)
		}
		if err != nil {
			msg = "Saved, but the endpoint did not answer: " + err.Error()
		} else {
			p.LLMJSONMode = cfg.JSONMode
			msg = fmt.Sprintf("Saved. Endpoint answered. JSON mode: %v.", cfg.JSONMode)
		}
	}
	if err := s.Game.Store.PutPlayer(r.Context(), p); err != nil {
		s.fail(w, r, 500, err.Error())
		return
	}
	s.render(w, "settings.html", s.settingsData(p, msg))
}

// ---------- new run ----------

func (s *Server) newRun(w http.ResponseWriter, r *http.Request) {
	s.render(w, "new.html", map[string]any{"Player": playerFrom(r), "Plugins": s.Game.Plugins.Manifests()})
}

func (s *Server) newRunSubmit(w http.ResponseWriter, r *http.Request) {
	p := playerFrom(r)
	cfg, err := s.llmConfig(p)
	if err != nil {
		s.fail(w, r, 500, err.Error())
		return
	}
	age, _ := strconv.Atoi(r.FormValue("age"))
	savings, _ := strconv.ParseInt(strings.ReplaceAll(r.FormValue("savings"), ",", ""), 10, 64)
	var obs []engine.Obligation
	for i := 1; i <= 4; i++ {
		label := strings.TrimSpace(r.FormValue(fmt.Sprintf("ob_label_%d", i)))
		amt, _ := strconv.ParseInt(strings.ReplaceAll(r.FormValue(fmt.Sprintf("ob_amount_%d", i)), ",", ""), 10, 64)
		if label != "" && amt > 0 {
			obs = append(obs, engine.Obligation{Label: label, Amount: amt})
		}
	}
	scale, _ := strconv.ParseInt(r.FormValue("time_scale_ms"), 10, 64)
	in := game.StartInput{
		JobDescription: r.FormValue("job"), Idea: r.FormValue("idea"), Age: age,
		MaritalStatus: r.FormValue("marital"), Kids: r.FormValue("kids"), Savings: savings, Obligations: obs,
		Technical: r.FormValue("technical") == "yes", TimeScaleMs: scale, Plugins: r.Form["plugins"],
	}
	rec, err := s.Game.Start(r.Context(), p, cfg, in)
	if err != nil {
		s.render(w, "new.html", map[string]any{"Player": p, "Plugins": s.Game.Plugins.Manifests(), "Error": err.Error()})
		return
	}
	http.Redirect(w, r, "/run/"+rec.Run.ID, http.StatusSeeOther)
}

// ---------- run ----------

type toolView struct {
	Plugin string
	Spec   plugin.ToolSpec
	HTML   template.HTML
}

func (s *Server) runData(r *http.Request, p *store.Player, rec *store.RunRecord, extra map[string]any) map[string]any {
	run := rec.Run
	var tools []toolView
	for _, name := range run.Plugins {
		pl, m, ok := s.Game.Plugins.Get(name)
		if !ok || !m.Has(plugin.CapTools) {
			continue
		}
		specs, _ := pl.Tools(r.Context())
		for _, sp := range specs {
			tools = append(tools, toolView{Plugin: name, Spec: sp})
		}
	}
	view := run.View()
	d := map[string]any{
		"Player": p, "Run": run, "View": view, "Tools": tools, "Dev": s.Dev,
		"Log": lastN(run.Log, 40), "Inbox": groupInbox(view), "Board": rec.Board,
		// Clock is T mapped from real now, not the stored, tick-quantized
		// CurrentMin: CatchUp only stops on a 15-minute grid line, so
		// CurrentMin itself can sit up to 14 minutes ahead of "now" and hold
		// there till the next grid line — the sticky bar's clock jumping
		// ahead of, then waiting on, real time (finding, milestone 2
		// review). Only the display changes here; CatchUp's own stepping is
		// untouched.
		"Clock": engine.ClockString(run.MinuteAt(s.Game.NowMs())),
	}
	for k, v := range extra {
		d[k] = v
	}
	return d
}

// inboxGroup is one app's worth of messages, for the classic view's plain
// "grouped by app" list (docs/GAME_SCREEN.md §14 milestone 2, simplified for
// the classic view per the milestone brief: no apps drawer, no thread cards).
type inboxGroup struct {
	Channel string
	Label   string
	Unread  int
	Items   []engine.MessageView
}

func groupInbox(view engine.PlayerView) []inboxGroup {
	order := []string{}
	groups := map[string]*inboxGroup{}
	for _, m := range view.Inbox {
		g, ok := groups[m.Channel]
		if !ok {
			g = &inboxGroup{Channel: m.Channel, Label: channelLabel(m.Channel)}
			groups[m.Channel] = g
			order = append(order, m.Channel)
		}
		if m.State == engine.MsgUnread {
			g.Unread++
		}
		g.Items = append(g.Items, m)
	}
	out := make([]inboxGroup, 0, len(order))
	for _, ch := range order {
		out = append(out, *groups[ch])
	}
	return out
}

func lastN(l []engine.LogEntry, n int) []engine.LogEntry {
	if len(l) <= n {
		return l
	}
	return l[len(l)-n:]
}

func (s *Server) runPage(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	// State (not Refresh) takes the service lock and skips catch-up while a
	// move from the new screen is in flight: the world holds while a move is
	// under way (docs/GAME_SCREEN.md §8), and this is the classic view's only
	// unlocked read of the run, so it must go through the same gate.
	if fresh, err := s.Game.State(r.Context(), rec.Run.ID); err != nil {
		log.Printf("state: %v", err)
	} else {
		rec = fresh
	}
	s.render(w, "run.html", s.runData(r, p, rec, nil))
}

// gamePage renders the new screen (docs/GAME_SCREEN.md §11): a standalone
// shell that gets all its state from GET /api/run/{id}, a single code path.
// It does not itself load or catch up the run; the ownership check in
// withRun is enough.
func (s *Server) gamePage(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	s.render(w, "game.html", map[string]any{"RunID": rec.Run.ID, "Dev": s.Dev})
}

func (s *Server) act(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	cfg, err := s.llmConfig(p)
	if err != nil {
		s.fail(w, r, 500, err.Error())
		return
	}
	giveMin, _ := strconv.ParseInt(r.FormValue("give_min"), 10, 64)
	res, err := s.Game.Turn(r.Context(), p, cfg, rec, r.FormValue("action"), r.FormValue("about"), giveMin)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	s.render(w, "frag_turn.html", s.runData(r, p, rec, map[string]any{"Turn": res}))
}

func (s *Server) work(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	minutes, _ := strconv.ParseInt(r.FormValue("minutes"), 10, 64)
	fresh, err := s.Game.Work(r.Context(), rec.Run.ID, minutes)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	s.render(w, "frag_turn.html", s.runData(r, p, fresh, nil))
}

func (s *Server) coffee(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	fresh, err := s.Game.Coffee(r.Context(), rec.Run.ID)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	s.render(w, "frag_turn.html", s.runData(r, p, fresh, nil))
}

// sleep takes a wake time from a native <input type="time"> (HH:MM). The
// service resolves it against the run's minute after catch-up, inside its
// own lock, not the stale CurrentMin withRun's raw read handed this handler
// (finding).
func (s *Server) sleep(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	hh, mm, ok := parseClockTime(r.FormValue("wake_at"))
	if !ok {
		s.fail(w, r, http.StatusBadRequest, "bad wake time")
		return
	}
	fresh, err := s.Game.SleepUntilClock(r.Context(), rec.Run.ID, hh*60+mm)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	s.render(w, "frag_turn.html", s.runData(r, p, fresh, nil))
}

func (s *Server) wake(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	fresh, err := s.Game.WakeUp(r.Context(), rec.Run.ID)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	s.render(w, "frag_turn.html", s.runData(r, p, fresh, nil))
}

// parseClockTime reads a native time input's "HH:MM" value.
func parseClockTime(s string) (hh, mm int64, ok bool) {
	var h, m int
	if n, err := fmt.Sscanf(s, "%d:%d", &h, &m); n != 2 || err != nil {
		return 0, 0, false
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, false
	}
	return int64(h), int64(m), true
}

func (s *Server) balance(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	pinned := false
	for _, m := range rec.Run.World.PinnedMetrics {
		if m == "money" {
			pinned = true
		}
	}
	// Route through the locked service, the same as the new screen's
	// balance route: allowed even mid-move, refused only while paused or
	// ended, and never races an unlocked save.
	fresh, err := s.Game.Look(r.Context(), rec.Run.ID)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	rec = fresh
	s.render(w, "frag_turn.html", s.runData(r, p, rec, map[string]any{"Balance": rec.Run.World.Money, "BalanceCost": !pinned, "ShowBalance": true}))
}

// open is checking an app (§7.3): a channel's own check cost, no model call.
func (s *Server) open(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	fresh, err := s.Game.Open(r.Context(), rec.Run.ID, r.FormValue("channel"))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	s.render(w, "frag_turn.html", s.runData(r, p, fresh, nil))
}

// answer is Accept or Decline on an inbox message (§4.4): no model call.
func (s *Server) answer(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	fresh, err := s.Game.Answer(r.Context(), rec.Run.ID, r.FormValue("id"), r.FormValue("choice"))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	s.render(w, "frag_turn.html", s.runData(r, p, fresh, nil))
}

// board is the whiteboard (§7.4): player state only, no model call, engine.Run
// untouched.
func (s *Server) board(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	op, text, src := r.FormValue("op"), r.FormValue("text"), r.FormValue("src")
	if op == "add" && strings.TrimSpace(text) == "" && src != "" {
		// "add to whiteboard" on an inbox item sends only op and src, no
		// text — the same as the JSON API's apiBoard, which fills in a
		// derived line; the classic handler skipped that and always 400'd on
		// this button (finding, milestone 2 review).
		text = defaultBoardLine(rec.Run, src)
	}
	fresh, err := s.Game.Board(r.Context(), rec.Run.ID, op, r.FormValue("id"), text, src, r.FormValue("to"))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	s.render(w, "frag_turn.html", s.runData(r, p, fresh, nil))
}

func (s *Server) pin(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	pinned := r.FormValue("unpin") != "1"
	key := r.FormValue("key")
	if key == "" {
		key = "money"
	}
	fresh, err := s.Game.Pin(r.Context(), rec.Run.ID, key, pinned)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	s.render(w, "frag_turn.html", s.runData(r, p, fresh, nil))
}

// pauseRun and resumeRun are the classic view's escape from the running
// clock (docs/GAME_SCREEN.md §3.1: "Pause is the only escape"); the sticky
// top bar carries the button (finding).
func (s *Server) pauseRun(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	fresh, err := s.Game.Pause(r.Context(), rec.Run.ID)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	s.render(w, "frag_turn.html", s.runData(r, p, fresh, nil))
}

func (s *Server) resumeRun(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	fresh, err := s.Game.Resume(r.Context(), rec.Run.ID)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	s.render(w, "frag_turn.html", s.runData(r, p, fresh, nil))
}

// hud serves the sticky top bar's own poll target: a small, frequent GET
// through the same locked State() path as a page load, so the classic view
// keeps `seen` current while the player is reading it rather than acting
// (finding, docs/GAME_SCREEN.md §3.1 Presence).
func (s *Server) hud(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	fresh, err := s.Game.State(r.Context(), rec.Run.ID)
	if err != nil {
		log.Printf("hud: %v", err)
		fresh = rec
	}
	s.render(w, "hud", s.runData(r, p, fresh, nil))
}

// todo lets a paper go. There is no free "done": a paper only closes when a
// move deals with it. The web layer does not mutate the run itself; it asks
// the locked service (LetGo), which also records the miss.
func (s *Server) todo(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	if r.PathValue("what") != "dismiss" {
		s.fail(w, r, http.StatusBadRequest, "no such paper")
		return
	}
	fresh, err := s.Game.LetGo(r.Context(), rec.Run.ID, r.PathValue("todo"))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	s.render(w, "frag_turn.html", s.runData(r, p, fresh, nil))
}

func (s *Server) tool(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	name, tool := r.PathValue("plugin"), r.PathValue("tool")
	res, err := s.Game.InvokeTool(r.Context(), rec.Run.ID, name, tool, r.FormValue("input"))
	if err != nil {
		if errors.Is(err, plugin.ErrNoSuchTool) {
			s.fail(w, r, 404, "no such tool")
			return
		}
		s.fail(w, r, 400, err.Error())
		return
	}
	body := res.HTML
	if body == "" {
		body = "<p>" + template.HTMLEscapeString(res.Text) + "</p>"
	}
	s.render(w, "frag_panel.html", map[string]any{"Plugin": name, "Tool": tool, "Body": template.HTML(sanitizeHTML(body)), "RunID": rec.Run.ID})
}

func (s *Server) exit(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	if _, err := s.Game.Exit(r.Context(), rec.Run.ID, r.FormValue("kind"), r.FormValue("note")); err != nil {
		s.fail(w, r, 400, err.Error())
		return
	}
	http.Redirect(w, r, "/run/"+rec.Run.ID+"/classic", http.StatusSeeOther)
}

func (s *Server) devState(w http.ResponseWriter, r *http.Request, _ *store.Player, rec *store.RunRecord) {
	if !s.Dev {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = writeJSON(w, rec)
}
