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
	"math"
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
	m.HandleFunc("POST /api/run/{id}/work", s.withRunAPI(s.apiWork))
	m.HandleFunc("POST /api/run/{id}/coffee", s.withRunAPI(s.apiCoffee))
	m.HandleFunc("POST /api/run/{id}/sleep", s.withRunAPI(s.apiSleep))
	m.HandleFunc("POST /api/run/{id}/wake", s.withRunAPI(s.apiWake))
	m.HandleFunc("POST /api/run/{id}/balance", s.withRunAPI(s.apiBalance))
	m.HandleFunc("POST /api/run/{id}/open", s.withRunAPI(s.apiOpen))
	m.HandleFunc("POST /api/run/{id}/answer", s.withRunAPI(s.apiAnswer))
	m.HandleFunc("POST /api/run/{id}/board", s.withRunAPI(s.apiBoard))
	m.HandleFunc("POST /api/run/{id}/home", s.withRunAPI(s.apiHome))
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
// §13: known sentinels get their listed status, a not-found store lookup
// is 404, and anything else (validation) is 400.
func (s *Server) writeAPIError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, game.ErrEnded),
		errors.Is(err, game.ErrPaused),
		errors.Is(err, game.ErrNotPaused),
		errors.Is(err, game.ErrInFlight),
		errors.Is(err, game.ErrBusy),
		errors.Is(err, game.ErrAsleep),
		errors.Is(err, game.ErrPaperAttached),
		errors.Is(err, game.ErrAlreadyClosed):
		status = http.StatusConflict
	case errors.Is(err, game.ErrNoSuchPaper), errors.Is(err, store.ErrNotFound), errors.Is(err, game.ErrNoSuchBoardItem):
		status = http.StatusNotFound
	case errors.Is(err, game.ErrStore):
		status = http.StatusInternalServerError
	}
	writeJSONErr(w, status, err.Error())
}

// ---------- response shape (§13) ----------

type apiClock struct {
	NowMs       int64  `json:"now_ms"`
	NextDayAtMs int64  `json:"next_day_at_ms"`
	TimeScaleMs int64  `json:"time_scale_ms"`
	Paused      bool   `json:"paused"`
	Minute      int64  `json:"minute"` // T: in-game minutes since 6am day 0
	Date        string `json:"date"`   // calendar date of the current in-game day
}

// apiBody is the founder's body (§3.6, §13): only the bar, its end-stop, the
// screen-reader band, the portrait's look and mood, and cups today — never
// the number energy, caffeine or debt actually are.
type apiBody struct {
	Bar         int    `json:"bar"`  // rounded to 5
	Stop        int    `json:"stop"` // the end-stop, rounded to 5
	Band        string `json:"band"` // screen reader: full|most|half|low|empty
	Look        string `json:"look"` // portrait eyes: fresh|steady|tired|exhausted|empty
	Mood        string `json:"mood"`
	Cups        int    `json:"cups"`
	AsleepUntil *int64 `json:"asleep_until"` // in-game minute, or null if awake
}

// apiJob is the founder's day job (§6, §13). Resigning (job_set) is
// milestone-later work; milestone 1 always reports "employed".
type apiJob struct {
	Status  string   `json:"status"`
	Office  [2]int64 `json:"office,omitempty"` // [from,to) minute-of-day
	LastDay *int64   `json:"last_day"`
}

// apiBusy is what is occupying the founder right now (§13): a model still
// thinking, a landed move, or a work session. Both a model call in flight
// (game.Acting) and a landed occupying action (engine.Busy) can produce one;
// at most one of them is ever non-nil for a run, so there is no ambiguity in
// picking whichever exists.
type apiBusy struct {
	Kind     string `json:"kind"`
	Text     string `json:"text,omitempty"`
	UntilMin int64  `json:"until_min,omitempty"`
	Late     bool   `json:"late,omitempty"`
	Error    string `json:"error"`
}

type apiPerson struct {
	Name     string `json:"name"`
	Relation string `json:"relation"`
	Note     string `json:"note"`
}

// apiApp is one entry in the apps launcher (§7.3, §13): a channel and its
// unread count, computed from the inbox — never from anything Content-only
// or hidden.
type apiApp struct {
	Channel string `json:"channel"`
	Label   string `json:"label"`
	Unread  int    `json:"unread"`
}

// apiAhead is one thing the founder knows is coming (§7.2's Ahead widget,
// §13): a deadline they've read. Meetings and job dates are milestones
// 2's-later additions (Meet isn't modelled yet; see the milestone 2 report).
type apiAhead struct {
	AtMin int64  `json:"at_min"`
	What  string `json:"what"`
	Kind  string `json:"kind"`
}

// apiBoardItem mirrors store.BoardItem; a thin passthrough, since the
// whiteboard is already player-facing state with nothing to redact.
type apiBoardItem struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Done bool   `json:"done"`
	Src  string `json:"src,omitempty"`
}

// apiPhase mirrors engine.Phase: a thin passthrough, since a Phase carries
// nothing hidden yet (see engine.Phase's own ponytail note). The Phases
// widget's own fallback note already reads a phase with no est_h/done_h/
// owner/claim_pct as not started, so there's nothing more to send.
type apiPhase struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func apiPhasesOf(phases []engine.Phase) []apiPhase {
	out := make([]apiPhase, 0, len(phases))
	for _, p := range phases {
		out = append(out, apiPhase{ID: p.ID, Name: p.Name})
	}
	return out
}

// channelLabels names the apps the classic and new screens both show
// (§7.3's table). A channel missing here (a plugin's own, say) falls back to
// its id.
var channelLabels = map[string]string{
	"whatsapp": "WhatsApp", "email": "Mail", "linkedin": "LinkedIn", "instagram": "Instagram", "x": "X",
	"sms": "Messages", "call": "Phone", "walkin": "Phone", "reminder": "Calendar", "paper": "Documents",
}

func channelLabel(ch string) string {
	if l, ok := channelLabels[ch]; ok {
		return l
	}
	return ch
}

// apiAppsOf is the apps drawer's badges (§7.3): one row per channel that has
// ever had something arrive, with its unread count, plus every channel whose
// weight for the founder's segment is at least 0.3 even before anything
// arrives there (§4.2: a lower one stays off the phone until something does).
func apiAppsOf(inbox []engine.MessageView, run *engine.Run) []apiApp {
	order := []string{}
	seen := map[string]bool{}
	unread := map[string]int{}
	for _, m := range inbox {
		if !seen[m.Channel] {
			seen[m.Channel] = true
			order = append(order, m.Channel)
		}
		if m.State == engine.MsgUnread {
			unread[m.Channel]++
		}
	}
	if run.Content != nil {
		var idle []string
		for id, ch := range run.Content.Channels {
			if !seen[id] && (len(ch.Weights) == 0 || ch.Weights[run.Player.Segment] >= 0.3) {
				idle = append(idle, id)
			}
		}
		sort.Strings(idle)
		order = append(order, idle...)
	}
	out := make([]apiApp, 0, len(order))
	for _, ch := range order {
		out = append(out, apiApp{Channel: ch, Label: channelLabel(ch), Unread: unread[ch]})
	}
	return out
}

// apiAheadOf is the next five stated deadlines the founder has read and not
// yet closed (§7.2), earliest first.
func apiAheadOf(inbox []engine.MessageView) []apiAhead {
	out := []apiAhead{}
	for _, m := range inbox {
		if m.Ask == nil || m.Ask.DueAt <= 0 || m.State != engine.MsgRead {
			continue
		}
		what := m.Subject
		if what == "" {
			what = m.Ask.Question
		}
		out = append(out, apiAhead{AtMin: m.Ask.DueAt, What: what, Kind: m.Channel})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AtMin < out[j].AtMin })
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

func apiBoardOf(items []store.BoardItem) []apiBoardItem {
	out := make([]apiBoardItem, 0, len(items))
	for _, it := range items {
		out = append(out, apiBoardItem{ID: it.ID, Text: it.Text, Done: it.Done, Src: it.Src})
	}
	return out
}

type apiBeat struct {
	N        int      `json:"n"`
	Day      int      `json:"day"`
	AtMin    int64    `json:"at_min"`
	Kind     string   `json:"kind"`
	Headline string   `json:"headline,omitempty"`
	Action   string   `json:"action,omitempty"`
	About    string   `json:"about,omitempty"`
	Setup    string   `json:"setup,omitempty"`
	Outcome  string   `json:"outcome,omitempty"`
	Rolled   bool     `json:"rolled,omitempty"`
	Minutes  int64    `json:"minutes,omitempty"`
	Changes  []string `json:"changes,omitempty"`
	From     string   `json:"from,omitempty"`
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
	RunID    string               `json:"run_id"`
	Status   string               `json:"status"`
	Idea     string               `json:"idea"`
	Day      int                  `json:"day"`
	Clock    apiClock             `json:"clock"`
	Body     apiBody              `json:"body"`
	Job      apiJob               `json:"job"`
	Money    *int64               `json:"money,omitempty"`
	Pinned   []string             `json:"pinned"`
	Metrics  map[string]int       `json:"metrics"`
	Users    int                  `json:"users"`
	Entity   engine.Entity        `json:"entity"`
	People   []apiPerson          `json:"people"`
	Apps     []apiApp             `json:"apps"`
	Inbox    []engine.MessageView `json:"inbox"`
	Ahead    []apiAhead           `json:"ahead"`
	Phases   []apiPhase           `json:"phases"`
	Board    []apiBoardItem       `json:"board"`
	Home     []string             `json:"home"`
	Chapters []engine.ChapterMark `json:"chapters"`
	Beats    []apiBeat            `json:"beats"`
	Next     int                  `json:"next"`
	Busy     *apiBusy             `json:"busy"`
	Tools    []apiTool            `json:"tools"`
	Exit     *engine.Exit         `json:"exit"`
	// A pointer, not a plain slice: encoding/json's omitempty drops a
	// zero-length slice whether or not it is nil, which would make an exited
	// run with no discovered risks look pre-exit again (the key must be
	// present, if empty, once the run has ended, and absent only before).
	KnownRisks *[]string `json:"known_risks,omitempty"`
	Dev        *apiDev   `json:"dev,omitempty"`
}

// beatKind translates the engine's own (older) LogEntry.Kind values to the
// client vocabulary docs/GAME_SCREEN.md §10 settled on
// (move|work|reply|answer|look|arrival|ledger|chapter|system): the engine
// kept its existing internal names rather than a rename across every call
// site, so this is the one place that bridges them.
var beatKind = map[string]string{
	"narration": "move", "look": "look", "event": "arrival", "system": "system",
	"work": "work", "answer": "answer", "ledger": "ledger",
}

func fromPluginSource(source string) string { return strings.TrimPrefix(source, "plugin:") }

// round5 is the only precision the bar (and its end-stop) ever draws at
// (§13: "exactly what the bar draws, and nothing finer").
func round5(x float64) int { return int(math.Round(x/5) * 5) }

// screenReaderBand is what §3.6 says a screen reader hears for the bar: a
// coarser, separate vocabulary from the portrait's look (engine.Band).
// Milestone 1 chooses even fifths of the 0-100 bar for the boundaries; the
// doc names the five labels but not their cutoffs.
func screenReaderBand(bar int) string {
	switch {
	case bar <= 0:
		return "empty"
	case bar < 40:
		return "low"
	case bar < 60:
		return "half"
	case bar < 80:
		return "most"
	default:
		return "full"
	}
}

// apiBodyOf turns the hidden Body into the player-facing shape (§3.6, §13):
// never the raw energy, caffeine or debt.
func apiBodyOf(run *engine.Run) apiBody {
	b := run.Body
	bar := round5(b.Energy)
	var asleep *int64
	if b.AsleepUntil != 0 {
		// An in-game minute, like busy.until_min, not wall-clock ms: the
		// client already has clock.minute to read it against.
		u := b.AsleepUntil
		asleep = &u
	}
	return apiBody{
		Bar: bar, Stop: round5(run.Cap()), Band: screenReaderBand(bar), Look: engine.Band(b.Energy),
		Mood: engine.Mood(b.StressToday), Cups: b.CupsToday, AsleepUntil: asleep,
	}
}

// apiJobOf is the founder's day job (§6, §13). Resigning is later work;
// milestone 1's Job never leaves "employed".
func apiJobOf(run *engine.Run) apiJob {
	j := run.Job
	return apiJob{Status: j.Status, Office: [2]int64{j.From, j.To}}
}

// apiBusyOf is what is occupying the founder (§13): a model still thinking
// takes priority (game.Acting) over a landed occupying action (engine.Busy),
// though in practice at most one of the two is ever set at a time. While the
// model thinks, UntilMin and Late are judged against the move's own "Give
// it" promise (§3.3: "buttons show fresh minutes… the block shows the real
// length once it is done"; §3.4: "if the model is slower than the move, the
// block reads 'running late' until it answers") — <= 0 means "as long as it
// takes", which never reads late. The promise is GiveMin itself, clamped to
// the same ceiling applyMove clamps to (engine.DefaultTuning.AsLongAsMinutes)
// — not GiveMin scaled by the body's time-stretch S: applyMove's own clamp
// caps the landed move at GiveMin regardless of S (S can only shrink how
// far fresh minutes get before that ceiling bites, never raise the
// ceiling), so multiplying by S here promised more time than the move could
// ever actually take, reading "running late" only well after it truly was
// (finding).
func apiBusyOf(run *engine.Run, acting *game.Acting) *apiBusy {
	if acting != nil {
		b := &apiBusy{Kind: "move", Text: acting.Text, Error: acting.Err}
		if acting.Err == "" && run.Busy != nil && acting.GiveMin > 0 {
			give := acting.GiveMin
			if give > engine.DefaultTuning.AsLongAsMinutes {
				give = engine.DefaultTuning.AsLongAsMinutes
			}
			b.UntilMin = run.Busy.StartMin + give
			b.Late = run.CurrentMin > b.UntilMin
		}
		return b
	}
	if run.Busy != nil {
		return &apiBusy{Kind: run.Busy.Kind, Text: run.Busy.Text, UntilMin: run.Busy.UntilMin}
	}
	return nil
}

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
		N: n, Day: e.Day, AtMin: e.AtMin, Kind: beatKind[e.Kind], Headline: headline,
		Action: e.Action, About: e.About, Setup: setup, Outcome: e.Outcome, Rolled: e.Rolled,
		Minutes: e.Minutes, Changes: e.Changes, From: fromPluginSource(e.Source),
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

	beats := make([]apiBeat, 0, len(view.Log))
	for i, e := range view.Log {
		if i < since {
			continue
		}
		beats = append(beats, beatFromLog(i, e))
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

	inbox := view.Inbox
	if inbox == nil {
		inbox = []engine.MessageView{}
	}
	chapters := run.Chapters
	if chapters == nil {
		chapters = []engine.ChapterMark{}
	}
	return apiState{
		RunID: view.RunID, Status: view.Status, Idea: view.Idea, Day: view.Day,
		Clock: apiClock{NowMs: now, NextDayAtMs: run.NextDayAtMs(now), TimeScaleMs: run.TimeScaleMs, Paused: run.PausedAtMs != 0,
			Minute: run.CurrentMin, Date: run.CurrentDate()},
		Body: apiBodyOf(run), Job: apiJobOf(run), Money: view.Money, Pinned: pinned, Metrics: view.PinnedMetrics,
		Users: view.Users, Entity: view.Entity, People: people,
		Apps: apiAppsOf(inbox, run), Inbox: inbox, Ahead: apiAheadOf(inbox), Phases: apiPhasesOf(run.Phases), Board: apiBoardOf(rec.Board),
		Home: game.HomeOf(rec), Chapters: chapters,
		Beats: beats, Next: len(view.Log),
		Busy: apiBusyOf(run, acting), Tools: s.apiToolSpecs(run), Exit: view.Exit, KnownRisks: knownRisks, Dev: devOut,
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
	Minutes int64  `json:"minutes"` // the player's "Give it" choice; 0 = as long as it takes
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
	rec, err := s.Game.Act(r.Context(), p, cfg, runID, in.Text, in.About, in.Minutes)
	if err != nil {
		s.writeAPIError(w, err)
		return
	}
	s.writeState(w, http.StatusAccepted, rec, 0)
}

type workBody struct {
	Minutes int64 `json:"minutes"`
}

// apiWork is a work session (§13): engine-only, no model call. Milestone 1
// has no Product/Phases yet, so there is no phase field until milestone 4.
func (s *Server) apiWork(w http.ResponseWriter, r *http.Request, p *store.Player, runID string) {
	var in workBody
	if !decodeBody(w, r, &in) {
		return
	}
	rec, err := s.Game.Work(r.Context(), runID, in.Minutes)
	if err != nil {
		s.writeAPIError(w, err)
		return
	}
	s.writeState(w, http.StatusOK, rec, 0)
}

func (s *Server) apiCoffee(w http.ResponseWriter, r *http.Request, p *store.Player, runID string) {
	var in struct{}
	if !decodeBody(w, r, &in) {
		return
	}
	rec, err := s.Game.Coffee(r.Context(), runID)
	if err != nil {
		s.writeAPIError(w, err)
		return
	}
	s.writeState(w, http.StatusOK, rec, 0)
}

// sleepBody's UntilMin is an absolute in-game minute (§13). WakeAt is a
// native <input type="time"> value ("HH:MM"), which is all a wall-clock
// picker can ever give — the client can't turn that into an absolute T
// itself without risking a stale one (the run's minute keeps moving while
// the sheet is open), so when it's set this resolves against the run's own
// minute after catch-up, the same way the classic view's sleep form always
// has (finding: the new screen's client sent WakeAt's own minutes as
// UntilMin directly, which is only ever right at T<1440 on day 0).
type sleepBody struct {
	UntilMin int64  `json:"until_min"`
	WakeAt   string `json:"wake_at,omitempty"`
}

func (s *Server) apiSleep(w http.ResponseWriter, r *http.Request, p *store.Player, runID string) {
	var in sleepBody
	if !decodeBody(w, r, &in) {
		return
	}
	var rec *store.RunRecord
	var err error
	if in.WakeAt != "" {
		hh, mm, ok := parseClockTime(in.WakeAt)
		if !ok {
			writeJSONErr(w, http.StatusBadRequest, "bad wake_at")
			return
		}
		rec, err = s.Game.SleepUntilClock(r.Context(), runID, hh*60+mm)
	} else {
		rec, err = s.Game.Sleep(r.Context(), runID, in.UntilMin)
	}
	if err != nil {
		s.writeAPIError(w, err)
		return
	}
	s.writeState(w, http.StatusOK, rec, 0)
}

func (s *Server) apiWake(w http.ResponseWriter, r *http.Request, p *store.Player, runID string) {
	var in struct{}
	if !decodeBody(w, r, &in) {
		return
	}
	rec, err := s.Game.WakeUp(r.Context(), runID)
	if err != nil {
		s.writeAPIError(w, err)
		return
	}
	s.writeState(w, http.StatusOK, rec, 0)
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

type openBody struct {
	Channel string `json:"channel"`
}

// apiOpen is checking an app (§7.3, §13). "bank" keeps Look's own free-while-
// pinned behaviour rather than duplicating it under a new name.
func (s *Server) apiOpen(w http.ResponseWriter, r *http.Request, p *store.Player, runID string) {
	var in openBody
	if !decodeBody(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Channel) == "" {
		writeJSONErr(w, http.StatusBadRequest, "empty channel")
		return
	}
	var rec *store.RunRecord
	var err error
	if in.Channel == "bank" {
		rec, err = s.Game.Look(r.Context(), runID)
	} else {
		rec, err = s.Game.Open(r.Context(), runID, in.Channel)
	}
	if err != nil {
		s.writeAPIError(w, err)
		return
	}
	s.writeState(w, http.StatusOK, rec, 0)
}

type answerBody struct {
	ID     string `json:"id"`
	Choice string `json:"choice"`
}

// apiAnswer is Accept, Decline, "Pick up" or "Let it go" on a message (§4.4,
// §13): no model call. "pickup" (a ringing call's own Accept label) is the
// same engine choice as "accept"; "let_go" is §13's replacement for the
// separate `todo` route, folded in here rather than removed, since nothing
// stops calling either. "go" (heading to a meeting away from home) has no
// engine counterpart yet — Meet isn't modelled (milestone 4) — and is
// rejected the same as any unknown choice.
func (s *Server) apiAnswer(w http.ResponseWriter, r *http.Request, p *store.Player, runID string) {
	var in answerBody
	if !decodeBody(w, r, &in) {
		return
	}
	var rec *store.RunRecord
	var err error
	switch in.Choice {
	case "accept", "pickup":
		rec, err = s.Game.Answer(r.Context(), runID, in.ID, "accept")
	case "decline":
		rec, err = s.Game.Answer(r.Context(), runID, in.ID, "decline")
	case "let_go":
		rec, err = s.Game.LetGo(r.Context(), runID, in.ID)
	default:
		writeJSONErr(w, http.StatusBadRequest, "choice must be accept, decline, pickup or let_go")
		return
	}
	if err != nil {
		s.writeAPIError(w, err)
		return
	}
	s.writeState(w, http.StatusOK, rec, 0)
}

type boardBody struct {
	Op   string `json:"op"`
	ID   string `json:"id"`
	Text string `json:"text"`
	Src  string `json:"src"`
	To   string `json:"to"`
}

// apiBoard is the whiteboard's own route (§7.4, §13): writes
// store.RunRecord.Board only, never engine.Run, and calls no model. Adding a
// line from an inbox item ("add from inbox item") is the same `add` op with
// `src` set and, if the caller left `text` blank, a line derived from that
// message.
func (s *Server) apiBoard(w http.ResponseWriter, r *http.Request, p *store.Player, runID string) {
	var in boardBody
	if !decodeBody(w, r, &in) {
		return
	}
	text := in.Text
	if in.Op == "add" && strings.TrimSpace(text) == "" && in.Src != "" {
		if rec, err := s.Game.Store.GetRun(r.Context(), runID); err == nil {
			text = defaultBoardLine(rec.Run, in.Src)
		}
	}
	rec, err := s.Game.Board(r.Context(), runID, in.Op, in.ID, text, in.Src, in.To)
	if err != nil {
		s.writeAPIError(w, err)
		return
	}
	s.writeState(w, http.StatusOK, rec, 0)
}

// defaultBoardLine is §7.4's suggested line for "Add to whiteboard":
// "{sender} · {subject}", plus its due if the message has been read.
func defaultBoardLine(run *engine.Run, src string) string {
	idx, ok := engine.MsgIndex(src)
	if !ok || idx < 0 || idx >= len(run.Inbox) {
		return ""
	}
	m := run.Inbox[idx]
	who := m.Sender
	if m.From != "" {
		for _, n := range run.NPCs {
			if n.ID == m.From {
				who = n.Name
				break
			}
		}
	}
	line := who
	if m.Opened {
		// Same fallback order as a thread row's own preview (apps.js
		// ThreadList: "m.subject || m.ask?.question || truncate(m.text)"):
		// a question-only ask (the flatmate's "₹1800 by Sat?") or a plain
		// WhatsApp line (family's "Did you eat?") has no subject at all, and
		// this used to leave nothing here but the sender's name (finding).
		what := m.Subject
		if what == "" && m.Ask != nil {
			what = m.Ask.Question
		}
		if what == "" && m.Text != "" {
			what = engine.FirstHeadline(m.Text)
		}
		if what != "" {
			if line != "" {
				line += " · "
			}
			line += what
		}
	}
	// No "Follow up" fallback (§7.4: "no placeholder text and no example
	// line" — this is the founder's board, not the game's copy): a message
	// with no sender and nothing else to name it just has nothing to
	// suggest, and applyBoardOp's own empty-text rejection is the right
	// outcome, not a canned line (finding, milestone 2 review).
	if line != "" && m.Opened && m.DueAt > 0 {
		// The weekday too, not just the time: "by 6:00 pm" alone doesn't say
		// whether that's today, tomorrow or days out (finding, same review).
		line += " · by " + run.Weekday(m.DueAt).String()[:3] + " " + engine.ClockString(m.DueAt)
	}
	return line
}

type homeBody struct {
	Widgets []string `json:"widgets"`
}

// apiHome is the widget picker's own route (§7.2, §13's `home` route):
// writes RunRecord.Home only, no in-game time, no model call. Adding or
// removing "money" from the list pins or unpins money in the same call
// (game.Home does the syncing).
func (s *Server) apiHome(w http.ResponseWriter, r *http.Request, p *store.Player, runID string) {
	var in homeBody
	if !decodeBody(w, r, &in) {
		return
	}
	rec, err := s.Game.Home(r.Context(), runID, in.Widgets)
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
