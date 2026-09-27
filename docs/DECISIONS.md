# Decisions

Running log of choices made while building. The spec (SPEC.md) says what the game is; this says what we picked when the spec left it open, and what is a deliberate v1 shortcut versus a real decision.

## 2026-09-23 — engine skeleton

**Stack: Go single binary, server-authoritative.** The spec suggested React + Vite with browser-only persistence. Changed to a Go backend because keys and clock live server-side now, and Raman wants one thing to host. UI is Go-rendered HTML + htmx. No JS build.

**Keys are stored server-side, encrypted (AES-256-GCM, master key from env).** This departs from the spec's "key never touches our server". BYOK still holds in spirit: players supply the key, the server never pays for inference. Per-user key derivation can replace the single master key later without changing the stored shape.

**LLM interface is OpenAI-compatible chat completions**, so LiteLLM, Ollama, vLLM, OpenRouter and OpenAI all work by changing a base URL. An Anthropic-native adapter can sit behind the same `llm.Client` if needed. JSON mode is probed per endpoint; without it the parser tolerates prose wrapping and fences.

**Bridge is a separate binary and is generic.** `founder-sim-bridge` runs on a player's machine, dials out to the server and long-polls (stdlib HTTP, no WebSocket dependency, NAT-friendly). It exposes named local services (`-service llm=...`, `-service myplugin=...`); the server addresses them as `bridge://<service>` and gets an `http.RoundTripper`, so any component that takes an HTTP client can reach a player's machine. Per-player tokens, many players per server. The LLM is the first user; plugins in development are the intended second.

**Content is data, outside the binary.** `content/` holds JSONL in the research plan's §B4 shapes plus scenario cards from the story bible. The engine loads a directory or a compiled bundle at startup. `founder-sim-content` validates and builds the bundle; that step is where an embedding index will be computed and stored in the bundle so the engine never does it at runtime. Story and research ship on their own cadence.

**One LLM call per turn for now.** The spec worried narration might contradict applied state after the roll. We ship one call, keep raw model output visible in dev mode, and split into parse-then-narrate only if drift is observed.

**Time cost of an action: the model proposes, the engine clamps** to 1..slots-left. A KB-defined per-action-type range is a later refinement.

**Plugins: one Go interface, two transports.** Built-ins compile in; remote plugins speak the same interface over HTTP+JSON. The conformance suite runs both against the notepad. Plugins see the player's view only, and may add (todos, events, NPCs, namespaced metrics) but never mutate core state. Per-run state is an opaque blob carried on each call.

**Plugins are per-run opt-in.** A notepad that exists changes how the game feels; the spec makes using one a choice.

**Persistence: file store (one JSON per record) in v1.** Deliberate shortcut, not a decision — the Go module proxy was unreachable from the sandbox where this was built. `store.Store` is the seam; a SQLite implementation (`modernc.org/sqlite`, no cgo) is the intended next step and should reuse `store_test` once written.

**Auth: email magic link, printed to the server log.** No SMTP until there is a second player. `auth.Sender` is the seam.

**Randomness: hash of (seed, draw index).** Replayable from JSON without storing generator state. Weekly risk probabilities are converted to daily as `1-(1-p)^(1/7)`.

**Catch-up cap: 60 days per return.** A run abandoned for a year resolves 60 days and re-anchors rather than grinding 8,000 days.

**Cross-run learning, faked:** discovered checklist items are stored on the player; next run they start `discovered` (the founder knows they exist) but not `ticked` (still has to do them).

**Best/worst case on a triggered risk is a 50/50 roll.** Placeholder; should depend on how long the item has been unticked and on disposition of the NPC involved.

**Seed content:** 14 facts, 12 checklist items, 8 friction templates, 10 archetypes, 14 scenes, each provenance-tagged (`real` / `estimated` / `invented`). Fee ranges and probabilities are mostly estimates and say so; the research agents in STORY_AND_RESEARCH.md §B5 replace them.

**Story pipeline (`founder-sim-content ingest`).** Raw story in any form → normalised story with told/inferred marking → records in the content shapes → id prefixing and collision drop → validate → write files and a report with research to-dos. Anecdotes never become `real`; the research agents confirm them. Raw and normalised stories are kept for re-runs.

**Research agents.** Brief in `content/reports/AGENT_BRIEF.md`; §B5's seven runs as subagents (sonnet for gathering, opus for the reviewer). Only the incorporation run has been executed so far; the rest are on hold at Raman's request.

**Licence: AGPL-3.0 for code, CC BY-SA 4.0 for content.** MIT was rejected because the content is the moat and the server will be hosted: AGPL keeps hosted forks open, share-alike keeps republished content open. An AGPL §7 additional permission exempts plugins and bridged services that only speak the protocols, so community plugins can use any licence. Sole copyright holder retains the option of a commercial licence later (needs a CLA before accepting large outside contributions).

**UI: not three.js.** A text sim feels like a game through a single persistent screen, a visible clock, interruptions that arrive, paced narration and a diegetic frame (desk, phone, notebook), not 3D. Plan: add a JSON API beside the htmx pages and build the run screen as one "desk" view; 3D stays optional on top of that API.

## 2026-09-24 — retrieval and the run screen

**Retrieval is in-memory BM25 plus a link graph, no vector store.** Raman asked for "vector db or graph as needed" if it improves play. The problems were real: hard-coded keyword maps in `internal/llm` missed paraphrases, scenes came back in file order, and the narrator only saw the last four log entries. `kb/index.go` builds BM25 over facts, scenes and friction at load, expands one hop over links the content already has (`used_by`, `kb_topics`, friction process), and reads a new `aliases` record kind (`content/common/aliases.jsonl`) for words the content never uses ("accountant"). `internal/llm/memory.go` recalls up to five earlier log lines per turn (BM25 over the run's own log, plus named-NPC recall) under "EARLIER". No embeddings: players bring a chat endpoint that may have no embeddings API, and the corpus is ~100 records. `Bundle.Index` stays reserved for when that changes.

**The run screen is a game, not a chat.** Raman rejected the phone/message-feed plan ("it's a GAME NOT A CHATBOT"). Three concepts were judged; the design is `docs/GAME_SCREEN.md` ("Four Watches"): a day is four watches that burn in real time, one move per watch in the player's own words, the model's latency is the watch fuse, a run line across the top is the storyline. The player may pause (explicit, server-side). Frontend is Preact + htm + signals vendored as ES modules, no build step; three.js was considered and rejected (nothing spatial).

**Rule changes that came with the board** (docs/GAME_SCREEN.md §1, built 2026-09-24):
- *Attention is bound to the time of day.* A slot is a watch (morning, afternoon, evening, night); each takes one move; a watch that passes unplayed is gone. `engine.StartWatch` is the knob if burning unplayed watches plays badly.
- *No free "done".* A paper that came up closes when a move deals with it (taken up, or the narrator's `todo_close`); letting it go is free and remembered as a missed thing.
- *Pause is explicit, server-side and total.* Nothing that costs a watch starts while paused; resume keeps the day, watch and minute. This amends "the clock always runs": it still runs while the player is away unless they paused.
- *The world holds while a move is under way.* No watch or day resolves until the narrator answers, so a slow local model reads as the move taking time.
- *The world moves within the day.* Catch-up walks (day, watch) pairs; pending events carry a hidden `DueWatch`; risk and missed-thing rolls are per watch at the same weekly/daily rates. Day 0 now resolves watch by watch too.
- *`View()` is leak-safe*, which also changes what plugins see: NPC disposition and source are dropped, log/todo sources are kept only for `plugin:*`, todo ids are opaque `t{index}` (stored ids embed risk ids).
- *Acts are asynchronous* (202, then poll). In-flight moves live in memory under one lock; a restart loses the move and spends no watch (the draft is kept in the browser). Moves into SQLite with the store.

## 2026-09-24 — Spend the Day, milestone 1: minutes, a body and a job

Watches and slots are gone (`docs/GAME_SCREEN.md` §14 milestone 1, replacing "Four Watches"). `Run.CurrentMin` (`T`, in-game minutes from 6am day 0) replaces `CurrentDay`/`CurrentWatch`; `CatchUp` walks 15-minute ticks (`Run.tick`) instead of watches, and now takes `seenMs` (the last GET poll) so a tick can tell whether it happens while the player is away — all `game.Service` entry points always catch up, since the world no longer holds for a move in flight. `Run.Body` (energy, caffeine, sleep debt, awake minutes, asleep/crash state) and `Run.Job` (status, office hours) are new. `Proposal.SlotCost`/`Result.SlotCost`/`DayEnded` are gone; `Proposal` gains `Kind` ("move"/"deep"), `Minutes` (the model's fresh estimate) and `Strain` (-4..8, clamped), plus `M`/`S`/`GiveMin`/`StartMin` (`json:"-"`, set by the game layer from `Run.BeginMove` before `Apply`, so a move is judged against the body it started with, not whatever it drifted to by the time the model answered). `Outcome` gains `Slip`, weighted by tiredness before the roll. `PendingEvent.DueMin` replaces `DueDay`/`DueWatch`. Every constant the body/clock/cost formulas use lives in `engine.DefaultTuning` (one struct, per the doc's "every number is tuning" rule).

**A move's energy is spent in one shot when it lands, not spread over the busy stretch that follows**, even though §3.4 says "spreads the energy over what remains of the move". Total spend is identical either way, and nothing can interleave with a move in progress (no breaking off), so the difference isn't observable; spreading it would have meant a placeholder `Busy` during the model wait purely to get `Drain` right, for no visible gain at this milestone.

**Short, instant actions (coffee, a bank check) jump the clock by their fixed minutes at once**, the same way the old engine's watch-spend was instant; long occupying ones (work, a move, sleep) never jump the clock — they set `Busy`/`AsleepUntil` and wait for real elapsed time to tick through them. This is what "no clock skipping: real time only" means in practice: nothing lets a player fast-forward through a session or a night, but a two-minute tap isn't made to cost real wall-clock waiting either.

**Job defaults to `employed`, office 10am-7pm, fixed for the whole run.** Resigning (`job_set`) is content/M2+ work; the new-run form doesn't ask.

**The classic view stays the UI for this milestone**, extended with the clock, the energy bar, Work/Coffee/Sleep and a "Give it" selector on the move box; `GET /run/{id}` now serves it (`/run/{id}/classic` is kept as an alias). The Four Watches Preact board (`game.html`, `static/game/*`, `static/vendor/*`) is left in place but unrouted rather than converted, since it predates the minute clock and the real screen is milestone 3's design.

**Old (pre-minute-clock) runs migrate on load** (`Run.Migrate`, called from `FileStore.GetRun` with the run's raw JSON, since the fields it needs — the old resolved watch, the old day anchor — no longer exist on `Run` and would otherwise be silently dropped by the ordinary `Unmarshal`): `StartDate` from `StartedAt`, `CurrentMin`/`AnchorMin` from the old day/watch/anchor-day, a fresh `Body{Energy:80}`, `Job` defaulted to employed. Dev data only, per the doc's own note; there are no other players yet.

**Screen-reader band thresholds (full/most/half/low/empty on the bar) are evenly spaced fifths**, invented: the doc names the five labels but not their cutoffs. They're independent of the portrait's band (fresh/steady/tired/exhausted/empty, thresholds the doc does give), which is also what the narrator prompt uses.

**Hidden stays hidden across every boundary that matters differently.** The narrator prompt gets exact numbers (`BODY: steady (energy 81/100)…`) because it must voice tiredness without ever naming it; `engine.PlayerView` (what plugins and the old classic pipeline's leak-checked paths see) carries none of `Body`/`Job`; the JSON API builds `body`/`job`/`busy` straight from `engine.Run` (like it already did for `clock`), never through `View()`, and only ever the derived bar/band/look/mood/cups — never energy, caffeine, debt or awake minutes.

**`Act` records a provisional `Busy{Kind:"move", Drain:0}` the instant it starts**, not just the `acting` entry (revising this milestone's original "left undone, deliberately": the gap turned out to let a `Work` or `Sleep` taken while the model is still thinking land and then get silently overwritten once the real move applies — sometimes onto a founder the idle-crash check had since put to sleep, which "no breaking off" (§3.4) forbids). Engine `Work`/`Sleep` refuse it exactly like any other `Busy`; `applyMove` replaces it once the model answers, and a failed call clears it instead. It still means "waiting costs time, not energy" only to the extent the wait doesn't advance real minutes at all — a slow model at a fast time scale still drains nothing during the wait now, since Drain is 0, but was already true before this fix; what changed is that Work/Sleep can no longer race it.

**Left undone, deliberately:** `Reply…`/apps/asks (`Inbox`, milestone 2 — todos/`Pending`/`Missed` are unchanged); planned blocks (`Run.Plan`/`Block` — nothing needs planning until Work has a phase to plan, milestone 4); the 10-minute refocus surcharge and `Busy.Taken` for interrupting a work session or a deep move (only Coffee and a bank check can interrupt anything yet, and neither is a refocus-charging kind).

## 2026-09-24 — Spend the Day, milestone 2: people who ask

`Run.Todos` is gone; `Run.Inbox []Message` replaces it (`docs/GAME_SCREEN.md` §4.1). Old todos migrate to `Channel:"paper"` messages (`Run.Migrate`). Public ids stay `t{index}` (`engine.MsgIndex`, was `TodoIndex`); `engine.LetGo`/`CloseMessage` replace `LetGo`/`CloseTodo`. A `Message` carries `Ask` (a yes/no question with `Accept`/`Decline` branches) and hidden fields (`Source`, `Template`, `Ladder`, `Rung`, `Blocking`, `Stress`, `IgnoreAfterMin`, `OnExpireBranch`, `Opened`) that never leave `View()`; an unopened message's `Subject`/`Text`/`Ask` are blanked there too (§13's "Left out"). `Run.Heat` (calm/storm) is new and equally hidden.

**Content gets a new shape the engine never embeds: `engine.Content`** (`Channels`, `Archetypes`, `Messages`, `Ladders`, `Lines`), built once by `kb.Base.InboxContent()` from four new content kinds (`channels.jsonl`, `messages.jsonl`, `ladders.jsonl`, `lines.jsonl`) plus `archetypes.jsonl`'s new optional fields (`name`, `active`, `reply_min`, `ladder`). `game.Service` builds it once (`inboxContent`, memoized) and sets it on `Run.Content` (`json:"-"`, never persisted) before every `CatchUp`; a nil `Content` (every milestone-1 test) degrades to "nothing dealt, nothing escalates" rather than failing, which is what let the whole milestone-1 suite pass unchanged.

**Every future arrival — a ladder rung, the day's deal, the model's own `messages`, a reply, a reminder — waits in the one existing `Run.Pending` queue**, now carrying `Msg *Message` (§10). `tick()`'s pending loop either fires the old free-text path (→ `addPaper`) or `arriveMessage`, which is where "missed while away/asleep" is decided.

**A call is missed at once if away or asleep; a walk-in is missed if away, but waits for the wake minute if only asleep** (§4.3's actual asymmetry — easy to read past on a first pass, since most of §4.3 talks about calls and walk-ins together as if they were the same case).

**The day's deal in-place swap to guarantee "at least one call and one walk-in" picks a slot that isn't already a call or a walk-in**, not a fixed last/second-to-last slot: the fixed-slot version (my first draft) could silently clobber a naturally-drawn walk-in while only forcing in a call, and the resulting day would have neither the forced type's partner nor what it just overwrote. Caught by `TestActiveHoursHeatAndCallWalkinPairingOverSeededDays`.

**Reply… is the existing `act`/`Turn`/`Act` path with `about` set** — no new engine method. `Proposal` gains `Messages []MessageProposal`, `Settle string` (simplified from the doc's `settle:{id,as}` to just the branch: a Reply is always about the one message it opened from, so `id` was redundant) and `Remind *RemindProposal`, plus `AboutIdx int` (`json:"-"`, the game layer's resolved index, mirroring how `M`/`S`/`GiveMin` already cross that boundary). Settling or not is entirely the model's call; replying with no settle only resets the message's own ignore clock (`Run.TouchMessage`), never a stated deadline.

**The model's own `messages` are gated exactly three ways** (§4.4): the sender must be an NPC already known or introduced in the same proposal (`Proposal.NPCs` is applied first), a `question` needs both branches, and a channel with a `relations` list must include the sender's relation. Arrival is floored at the archetype's `reply_min` low end, never the model's own (possibly too-eager) estimate.

**One family/household/manager archetype each, not a cast**, for milestone 2: `findOrCreateArchNPC` gives a content role exactly one recurring NPC per run. Multiple distinct people per archetype (several vendors under "agency") is milestone 4's problem, once there's a reason (hiring) to need more than one.

**The manager ladder starts from an hourly roll during startup work in office hours, not from a message expiring** — the one ladder whose seed isn't a dealt template. `startManagerLadder` checks both `Inbox` and unfired `Pending` before starting a second thread, the latter added after a seeded test caught the trigger's own delay (15-90 min) spanning more than one hourly check.

**The ledger card is one line (a missed-thing count), not the fuller day-card §6 describes** (hours slept, work by phase, money in/out, who was seen). Phase/vendor state doesn't exist until milestone 4; money in/out and sleep hours are trackable now but weren't worth a new per-day accumulator for a card nothing currently tests. Extending it is cheap once phases land.

**A thread's `ledger` (§13) is computed at view time, not stored**: every other opened message sharing the same `Thread`, oldest-first, capped at 3. No history field to keep in sync, and it's automatically leak-safe (an unopened message contributes nothing) for the same reason the rest of `View()` is.

**Meetings (`Ask.Meet`, the "Go/there" banner, `here` becoming a call or walk-in) are not built.** Nothing in the milestone 2 gate list needs them, and half a mechanism (an ask with a place but no travel/"Go" verb) seemed worse than none; left for whichever later milestone actually wants them.

**The whiteboard is genuinely player-only state**: `store.RunRecord.Board []BoardItem`, written by `game.Service.Board`/`internal/game/board.go`'s pure `applyBoardOp`, never touching `engine.Run` and never read by `Apply`, a hook, or the narrator prompt. The `board` route's "add from inbox item" is `add` with `src` set; if the caller leaves `text` blank the server derives one (`{sender} · {subject}`, plus a due date, only from what that message has already revealed — never more than `GET` would show).

**Salary is a new, still-unwired `Player.MonthlySalary`.** Nothing collects it from the new-run form yet (0 = no salary SMS on the 1st); the field exists so `theFirst` has something to credit once the form does.

**Left undone, deliberately:** meetings (above); the vendor-payment and customer ladders (need `Product`/`Phases` and named users, milestone 4); the content lint (`validate` rejecting "should"/"better"/… in searchable text, milestone 5's own item); doomscroll's flavour lines are wired but `content/common/lines.jsonl` only has one per feed app; `Blocking` is stored on every message but nothing yet reads it (no mechanism depends on a blocking ask being open); the classic view's per-message Reply… form is a single text input with a fixed "Give it" (no length selector), since the milestone brief asked for minimal, not full parity with the async API.

## 2026-09-27 — Spend the Day, milestone 3: the screen itself

**Desktop stays the same centred phone as mobile — no two-pane layout with home and the open app side by side.** Raman approved the mockup and said so directly ("these screens look way better," no request for a wider one); `game.css`'s own header comment already said as much, but it was never written down here or reflected in `GAME_SCREEN.md` §7.2/§7.6, so the mockup and the spec quietly disagreed. Recorded now rather than building a second layout nobody asked for; revisit if a later desktop-specific request actually comes in.

## 2026-09-27 — Spend the Day, milestone 3 cleanup: the classic view is deleted

The game screen (Preact, phone-shaped on desktop by default, above) is now the only view: `templates/run.html`, `frag_turn.html`, `frag_hud.html`, `frag_panel.html`, `error.html`, `static/htmx.min.js`, the classic htmx routes (`/run/{id}/classic` and every `/run/{id}/{act,work,coffee,sleep,wake,balance,open,answer,board,pin,pause,resume,hud,todo/…,tool/…,exit}`) and their handlers in `server.go` are deleted, not just unrouted. `game.Service.Turn`/`TurnResult` go too — they existed only to give the classic view a synchronous wrapper around the async `Act`, and nothing else ever called them. `layout.html` loses the htmx script tag and every CSS rule that only the classic templates used (`.log`, `.todos`, `.hud`, `.bar`, `.controls`, `.ring`, `.pins`, `.panel`, the `.htmx-request` spinner rule, `details summary`); it keeps `.card`/`.err`/`.muted`/`.row`/`pre` and the rest, since the plain-form pages (login, home, settings, new run) still use them and were never htmx to begin with — nothing there needed converting. The template `FuncMap` drops every func the classic templates alone called (`rupees`, `safe`, `deref`, `clock`, `band`, `round5`, `nl2p`); `list` (new.html's four obligation rows) is the one survivor. `GET /run/{id}/dev` goes with it too: it only ever supported `run.html`'s own dev link, and the JSON API's `dev` field on every state response already supersedes it.

Every classic-route test's coverage moved to the JSON API rather than being deleted: `TestWholeLoop` and the bridge test now drive `/api/run/{id}/act` and poll for landing the way every other async test does; the HUD-position/`#game`-scroll and leftover-copy checks were classic-markup-only and had no JSON equivalent to move (the state they guarded — `clock.paused`, `body.cups` — is asserted directly instead); the ringing-call and whiteboard-derived-line tests are now plain API round trips (`TestAPIRingingCallVisibleAndAnswerable`, `TestAPIWhiteboardAddFromInboxItem`) and turned up two things worth naming for whoever writes the next one: a live ringing call's `ask` never carries its `question` (only `work_min` — the Accept button's minutes, §7.5), and a paper can cross `PaperIgnoreAfterMin` and flip to `missed` between two calls that are seconds apart in wall time if the run's own clock happens to land exactly there, so a test (or a client) picking "the open paper" must filter on state, not just channel.

CLAUDE.md, `docs/SPEC.md` §1 rule 4 and `docs/PLUGIN_PROTOCOL.md` are updated to match: slots and watches are gone from every rule that still named them, and rule 1 now states the NPC-ask carve-out (`docs/GAME_SCREEN.md` §9) in the working notes themselves, not just in the design doc.

## Open

- Should plugins' LLM tools be able to inject text into the narrator's context (a "mentor" plugin)? Powerful; blurs "the game never tells you what to do".
- Plugin discovery: env var of URLs now; a manifest directory or registry later.
- Lower per-turn timeout for tunnelled models; store last N raw model responses per player for debugging.
- HTML sanitiser is an allowlist regex; replace before enabling untrusted remote plugins with panels.
