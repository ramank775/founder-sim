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

## Open

- Should plugins' LLM tools be able to inject text into the narrator's context (a "mentor" plugin)? Powerful; blurs "the game never tells you what to do".
- Plugin discovery: env var of URLs now; a manifest directory or registry later.
- Lower per-turn timeout for tunnelled models; store last N raw model responses per player for debugging.
- HTML sanitiser is an allowlist regex; replace before enabling untrusted remote plugins with panels.
- htmx is loaded from unpkg; vendor it for offline/self-hosted installs.
