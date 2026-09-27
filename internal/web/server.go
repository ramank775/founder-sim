// Package web is the game's UI: a JSON API (api.go) plus the plain-form
// pages (login, home, settings, new run) and the game screen shell that
// mounts on top of the API. Every handler is thin: resolve the player, load
// the run, call game.Service, render a template.
package web

import (
	"context"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log"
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
	// list is the one template func the surviving plain-form pages need
	// (new.html's four obligation rows); the game screen and everything
	// else builds its markup client-side from the JSON API.
	funcs := template.FuncMap{
		"list": func(xs ...int) []int { return xs },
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
	// The game screen (docs/GAME_SCREEN.md §7): a standalone shell that gets
	// all its state from the JSON API below.
	m.HandleFunc("GET /run/{id}", s.withRun(s.gamePage))
	s.apiRoutes()
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err) // the static/ directory is embedded at build time; this cannot fail
	}
	m.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(sub)))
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
		Outline: strings.Split(r.FormValue("outline"), "\n"),
	}
	rec, err := s.Game.Start(r.Context(), p, cfg, in)
	if err != nil {
		s.render(w, "new.html", map[string]any{"Player": p, "Plugins": s.Game.Plugins.Manifests(), "Error": err.Error()})
		return
	}
	http.Redirect(w, r, "/run/"+rec.Run.ID, http.StatusSeeOther)
}

// ---------- run ----------

// parseClockTime reads a native time input's "HH:MM" value. Shared with the
// JSON API's sleep route (api.go's apiSleep), which resolves a wall-clock
// wake time against the run's own minute the same way.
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

// gamePage renders the game screen (docs/GAME_SCREEN.md §7): a standalone
// shell that gets all its state from GET /api/run/{id}, a single code path.
// It does not itself load or catch up the run; the ownership check in
// withRun is enough.
func (s *Server) gamePage(w http.ResponseWriter, r *http.Request, p *store.Player, rec *store.RunRecord) {
	s.render(w, "game.html", map[string]any{"RunID": rec.Run.ID, "Dev": s.Dev})
}
