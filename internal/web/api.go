// JSON API for the new run screen (docs/GAME_SCREEN.md §10). Every handler
// is thin: withRunAPI enforces the session and ownership checks and the
// per-POST content-type/body-size rules, the handler calls exactly one
// game.Service method, and the response is built only from the leak-safe
// engine.PlayerView plus the clock, the acting entry and the tool specs —
// never from engine.Run directly.
package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/ramank775/founder-sim/engine"
	"github.com/ramank775/founder-sim/internal/auth"
	"github.com/ramank775/founder-sim/internal/game"
	"github.com/ramank775/founder-sim/internal/store"
	"github.com/ramank775/founder-sim/plugin"
)

// maxAPIBodyBytes bounds a POST body. The largest legitimate payload is the
// player's action text, capped at 2000 characters; this leaves generous room.
const maxAPIBodyBytes = 1 << 16

func (s *Server) apiRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/run/{id}", s.withRunAPI(s.apiState))
	m.HandleFunc("POST /api/run/{id}/act", s.withRunAPI(s.apiAct))
	m.HandleFunc("POST /api/run/{id}/balance", s.withRunAPI(s.apiBalance))
	m.HandleFunc("POST /api/run/{id}/pin", s.withRunAPI(s.apiPin))
	m.HandleFunc("POST /api/run/{id}/todo", s.withRunAPI(s.apiTodo))
	m.HandleFunc("POST /api/run/{id}/tool", s.withRunAPI(s.apiTool))
	m.HandleFunc("POST /api/run/{id}/pause", s.withRunAPI(s.apiPause))
	m.HandleFunc("POST /api/run/{id}/resume", s.withRunAPI(s.apiResume))
	m.HandleFunc("POST /api/run/{id}/exit", s.withRunAPI(s.apiExit))
}

// ---------- auth, ownership and content-type wrapper ----------

type apiHandler func(w http.ResponseWriter, r *http.Request, p *store.Player, runID string)

func writeJSONErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = writeJSON(w, map[string]string{"error": msg})
}

// withRunAPI enforces login (401), ownership (404) and, for a POST, the
// application/json content type (415) and a body size limit, then hands the
// handler the caller and the run id. It never hands the handler a *RunRecord:
// game.Service methods load fresh under their own lock.
func (s *Server) withRunAPI(h apiHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(auth.CookieName)
		if err != nil {
			writeJSONErr(w, http.StatusUnauthorized, "no session")
			return
		}
		p, err := s.Auth.Resolve(r.Context(), c.Value)
		if err != nil || p == nil {
			writeJSONErr(w, http.StatusUnauthorized, "no session")
			return
		}
		id := r.PathValue("id")
		rec, err := s.Game.Store.GetRun(r.Context(), id)
		if err != nil || rec.PlayerID != p.ID {
			writeJSONErr(w, http.StatusNotFound, "no such run")
			return
		}
		if r.Method == http.MethodPost {
			ct := r.Header.Get("Content-Type")
			if i := strings.IndexByte(ct, ';'); i >= 0 {
				ct = ct[:i]
			}
			if strings.TrimSpace(ct) != "application/json" {
				writeJSONErr(w, http.StatusUnsupportedMediaType, "expected application/json")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxAPIBodyBytes)
		}
		h(w, r, p, id)
	}
}

// decodeBody reads a POST's JSON body. Every route in §10 takes an object
// (possibly "{}"), so an empty body or malformed JSON is bad input.
func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeJSONErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return false
	}
	return true
}

// writeAPIError classifies a game.Service error into the status table in
// §10: known sentinels get their listed status, a not-found store lookup
// is 404, and anything else (validation) is 400.
func (s *Server) writeAPIError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, game.ErrEnded),
		errors.Is(err, game.ErrPaused),
		errors.Is(err, game.ErrNotPaused),
		errors.Is(err, game.ErrInFlight),
		errors.Is(err, game.ErrNoFreeWatch),
		errors.Is(err, game.ErrPaperAttached):
		status = http.StatusConflict
	case errors.Is(err, game.ErrNoSuchPaper), errors.Is(err, store.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, game.ErrStore):
		status = http.StatusInternalServerError
	}
	writeJSONErr(w, status, err.Error())
}

// ---------- response shape (§10) ----------

type apiClock struct {
	NowMs       int64 `json:"now_ms"`
	NextDayAtMs int64 `json:"next_day_at_ms"`
	TimeScaleMs int64 `json:"time_scale_ms"`
	Paused      bool  `json:"paused"`
}

type apiPerson struct {
	Name     string `json:"name"`
	Relation string `json:"relation"`
	Note     string `json:"note"`
}

type apiPaper struct {
	ID   string `json:"id"`
	Day  int    `json:"day"`
	Text string `json:"text"`
	From string `json:"from,omitempty"`
}

type apiBeat struct {
	N        int      `json:"n"`
	Day      int      `json:"day"`
	Watch    int      `json:"watch"`
	Kind     string   `json:"kind"`
	Headline string   `json:"headline,omitempty"`
	Action   string   `json:"action,omitempty"`
	About    string   `json:"about,omitempty"`
	Setup    string   `json:"setup,omitempty"`
	Outcome  string   `json:"outcome,omitempty"`
	Rolled   bool     `json:"rolled,omitempty"`
	Cost     int      `json:"cost,omitempty"`
	Changes  []string `json:"changes,omitempty"`
	From     string   `json:"from,omitempty"`
}

type apiActing struct {
	Text     string `json:"text"`
	About    string `json:"about,omitempty"`
	Watch    int    `json:"watch"`
	SinceMs  int64  `json:"since_ms"`
	EndsAtMs int64  `json:"ends_at_ms"`
	Error    string `json:"error"`
}

type apiTool struct {
	Plugin      string `json:"plugin"`
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Panel       bool   `json:"panel"`
}

type apiRejected struct {
	What   string `json:"what"`
	Reason string `json:"reason"`
}

type apiDev struct {
	Raw      string        `json:"raw"`
	Rejected []apiRejected `json:"rejected"`
}

type apiState struct {
	RunID         string         `json:"run_id"`
	Status        string         `json:"status"`
	Idea          string         `json:"idea"`
	Day           int            `json:"day"`
	Clock         apiClock       `json:"clock"`
	NextFreeWatch int            `json:"next_free_watch"`
	Money         *int64         `json:"money,omitempty"`
	Pinned        []string       `json:"pinned"`
	Metrics       map[string]int `json:"metrics"`
	Users         int            `json:"users"`
	Entity        engine.Entity  `json:"entity"`
	People        []apiPerson    `json:"people"`
	CameUp        []apiPaper     `json:"came_up"`
	Beats         []apiBeat      `json:"beats"`
	Next          int            `json:"next"`
	Acting        *apiActing     `json:"acting"`
	Tools         []apiTool      `json:"tools"`
	Exit          *engine.Exit   `json:"exit"`
	// A pointer, not a plain slice: encoding/json's omitempty drops a
	// zero-length slice whether or not it is nil, which would make an exited
	// run with no discovered risks look pre-exit again (the key must be
	// present, if empty, once the run has ended, and absent only before).
	KnownRisks *[]string `json:"known_risks,omitempty"`
	Dev        *apiDev   `json:"dev,omitempty"`
}

var beatKind = map[string]string{"narration": "move", "look": "look", "event": "arrival", "system": "system"}

func fromPluginSource(source string) string { return strings.TrimPrefix(source, "plugin:") }

// setupOf is Text with Outcome trimmed from its end (Apply joins them with a
// blank line when both are non-empty; older or narration-less entries may
// have no separator at all).
func setupOf(e engine.LogEntry) string {
	if e.Outcome == "" {
		return e.Text
	}
	if s, ok := strings.CutSuffix(e.Text, "\n\n"+e.Outcome); ok {
		return s
	}
	if s, ok := strings.CutSuffix(e.Text, e.Outcome); ok {
		return s
	}
	return e.Text
}

func beatFromLog(n int, e engine.LogEntry) apiBeat {
	setup := setupOf(e)
	headline := e.Headline
	if headline == "" && e.Kind == "narration" {
		headline = engine.FirstHeadline(setup) // falls back for entries written before Headline existed
	}
	return apiBeat{
		N: n, Day: e.Day, Watch: e.Watch, Kind: beatKind[e.Kind], Headline: headline,
		Action: e.Action, About: e.About, Setup: setup, Outcome: e.Outcome, Rolled: e.Rolled,
		Cost: e.Cost, Changes: e.Changes, From: fromPluginSource(e.Source),
	}
}

func (s *Server) apiToolSpecs(run *engine.Run) []apiTool {
	out := []apiTool{}
	for _, name := range run.Plugins {
		pl, m, ok := s.Game.Plugins.Get(name)
		if !ok || !m.Has(plugin.CapTools) {
			continue
		}
		specs, err := pl.Tools(context.Background())
		if err != nil {
			continue
		}
		for _, sp := range specs {
			out = append(out, apiTool{Plugin: name, Name: sp.Name, Title: sp.Title, Description: sp.Description, Panel: sp.Panel})
		}
	}
	return out
}

// apiStateBody builds the wire body from the leak-safe View plus the clock,
// the acting entry, the dev info and the tool specs. It never touches
// rec.Run for anything the View does not already carry, except the plugin
// list (Run.Plugins), which is which tool tabs to show and no more secret
// than the tools themselves.
func (s *Server) apiStateBody(rec *store.RunRecord, now int64, acting *game.Acting, dev game.DevInfo, since int) apiState {
	run := rec.Run
	view := run.View()

	pinned := []string{}
	if view.Money != nil {
		pinned = append(pinned, "money")
	}
	for k := range view.PinnedMetrics {
		pinned = append(pinned, k)
	}
	sort.Strings(pinned)

	people := make([]apiPerson, 0, len(view.KnownNPCs))
	for _, npc := range view.KnownNPCs {
		people = append(people, apiPerson{Name: npc.Name, Relation: npc.Relation, Note: npc.PlayerDescription})
	}

	cameUp := make([]apiPaper, 0, len(view.Todos))
	for _, t := range view.Todos {
		cameUp = append(cameUp, apiPaper{ID: t.ID, Day: t.Day, Text: t.Text, From: fromPluginSource(t.Source)})
	}

	beats := make([]apiBeat, 0, len(view.Log))
	for i, e := range view.Log {
		if i < since {
			continue
		}
		beats = append(beats, beatFromLog(i, e))
	}

	var actingOut *apiActing
	if acting != nil {
		actingOut = &apiActing{Text: acting.Text, About: acting.About, Watch: acting.Watch,
			SinceMs: acting.SinceMs, EndsAtMs: acting.EndsAtMs, Error: acting.Err}
	}

	var devOut *apiDev
	if s.Dev {
		rejected := make([]apiRejected, 0, len(dev.Rejected))
		for _, rj := range dev.Rejected {
			rejected = append(rejected, apiRejected{What: rj.What, Reason: rj.Reason})
		}
		devOut = &apiDev{Raw: dev.Raw, Rejected: rejected}
	}

	var knownRisks *[]string
	if view.Status == "exited" {
		kr := view.KnownRisks
		if kr == nil {
			kr = []string{}
		}
		knownRisks = &kr
	}

	return apiState{
		RunID: view.RunID, Status: view.Status, Idea: view.Idea, Day: view.Day,
		Clock:         apiClock{NowMs: now, NextDayAtMs: run.NextDayAtMs(now), TimeScaleMs: run.TimeScaleMs, Paused: run.PausedAtMs != 0},
		NextFreeWatch: run.NextFreeWatch(), Money: view.Money, Pinned: pinned, Metrics: view.PinnedMetrics,
		Users: view.Users, Entity: view.Entity, People: people, CameUp: cameUp, Beats: beats, Next: len(view.Log),
		Acting: actingOut, Tools: s.apiToolSpecs(run), Exit: view.Exit, KnownRisks: knownRisks, Dev: devOut,
	}
}

// writeState is what every route but tool responds with: the current state,
// re-read fresh (acting and dev live outside the run record).
func (s *Server) writeState(w http.ResponseWriter, status int, rec *store.RunRecord, since int) {
	acting := s.Game.ActingFor(rec.Run.ID)
	dev := s.Game.DevFor(rec.Run.ID)
	body := s.apiStateBody(rec, s.Game.NowMs(), acting, dev, since)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = writeJSON(w, body)
}

// ---------- routes ----------

func (s *Server) apiState(w http.ResponseWriter, r *http.Request, p *store.Player, runID string) {
	rec, err := s.Game.State(r.Context(), runID)
	if err != nil {
		s.writeAPIError(w, err)
		return
	}
	since := 0
	if v := r.URL.Query().Get("since"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			since = n
		}
	}
	s.writeState(w, http.StatusOK, rec, since)
}

type actBody struct {
	Text    string `json:"text"`
	About   string `json:"about"`
	Watches int    `json:"watches"`
}

func (s *Server) apiAct(w http.ResponseWriter, r *http.Request, p *store.Player, runID string) {
	var in actBody
	if !decodeBody(w, r, &in) {
		return
	}
	cfg, err := s.llmConfig(p)
	if err != nil {
		writeJSONErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	rec, err := s.Game.Act(r.Context(), p, cfg, runID, in.Text, in.About, in.Watches)
	if err != nil {
		s.writeAPIError(w, err)
		return
	}
	s.writeState(w, http.StatusAccepted, rec, 0)
}

func (s *Server) apiBalance(w http.ResponseWriter, r *http.Request, p *store.Player, runID string) {
	var in struct{}
	if !decodeBody(w, r, &in) {
		return
	}
	rec, err := s.Game.Look(r.Context(), runID)
	if err != nil {
		s.writeAPIError(w, err)
		return
	}
	s.writeState(w, http.StatusOK, rec, 0)
}

type pinBody struct {
	Key    string `json:"key"`
	Pinned bool   `json:"pinned"`
}

func (s *Server) apiPin(w http.ResponseWriter, r *http.Request, p *store.Player, runID string) {
	var in pinBody
	if !decodeBody(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Key) == "" {
		writeJSONErr(w, http.StatusBadRequest, "empty key")
		return
	}
	rec, err := s.Game.Pin(r.Context(), runID, in.Key, in.Pinned)
	if err != nil {
		s.writeAPIError(w, err)
		return
	}
	s.writeState(w, http.StatusOK, rec, 0)
}

type todoBody struct {
	ID     string `json:"id"`
	Action string `json:"action"`
}

func (s *Server) apiTodo(w http.ResponseWriter, r *http.Request, p *store.Player, runID string) {
	var in todoBody
	if !decodeBody(w, r, &in) {
		return
	}
	if in.Action != "let_go" {
		writeJSONErr(w, http.StatusBadRequest, "unknown action")
		return
	}
	rec, err := s.Game.LetGo(r.Context(), runID, in.ID)
	if err != nil {
		s.writeAPIError(w, err)
		return
	}
	s.writeState(w, http.StatusOK, rec, 0)
}

type toolBody struct {
	Plugin string `json:"plugin"`
	Tool   string `json:"tool"`
	Input  string `json:"input"`
}

// apiTool's success body is {"text", "html"}, not the run state (§10).
func (s *Server) apiTool(w http.ResponseWriter, r *http.Request, p *store.Player, runID string) {
	var in toolBody
	if !decodeBody(w, r, &in) {
		return
	}
	res, err := s.Game.InvokeTool(r.Context(), runID, in.Plugin, in.Tool, in.Input)
	if err != nil {
		switch {
		case errors.Is(err, plugin.ErrNoSuchTool):
			writeJSONErr(w, http.StatusNotFound, "no such tool")
		case errors.Is(err, game.ErrStore):
			writeJSONErr(w, http.StatusInternalServerError, err.Error())
		default:
			writeJSONErr(w, http.StatusBadGateway, err.Error())
		}
		return
	}
	html := res.HTML
	if html != "" {
		html = sanitizeHTML(html)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = writeJSON(w, map[string]string{"text": res.Text, "html": html})
}

func (s *Server) apiPause(w http.ResponseWriter, r *http.Request, p *store.Player, runID string) {
	var in struct{}
	if !decodeBody(w, r, &in) {
		return
	}
	rec, err := s.Game.Pause(r.Context(), runID)
	if err != nil {
		s.writeAPIError(w, err)
		return
	}
	s.writeState(w, http.StatusOK, rec, 0)
}

func (s *Server) apiResume(w http.ResponseWriter, r *http.Request, p *store.Player, runID string) {
	var in struct{}
	if !decodeBody(w, r, &in) {
		return
	}
	rec, err := s.Game.Resume(r.Context(), runID)
	if err != nil {
		s.writeAPIError(w, err)
		return
	}
	s.writeState(w, http.StatusOK, rec, 0)
}

type exitBody struct {
	Type string `json:"type"`
	Note string `json:"note"`
}

func (s *Server) apiExit(w http.ResponseWriter, r *http.Request, p *store.Player, runID string) {
	var in exitBody
	if !decodeBody(w, r, &in) {
		return
	}
	switch in.Type {
	case "sold", "shutdown", "walked_away":
	default:
		writeJSONErr(w, http.StatusBadRequest, "bad type")
		return
	}
	rec, err := s.Game.Exit(r.Context(), runID, in.Type, in.Note)
	if err != nil {
		s.writeAPIError(w, err)
		return
	}
	s.writeState(w, http.StatusOK, rec, 0)
}
