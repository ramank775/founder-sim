# Run screen: Four Watches

Design for the run screen, 2026-09-24. It replaces the "founder's phone" plan in CLAUDE.md gap 1 and the "desk" note in DECISIONS.md. Raman: "it's a GAME NOT A CHATBOT … keep the game dynamics in picture like story line - timeline. Although user can pause which is fine."

Three concepts were judged: the timeline ("The Line"), the dayboard, and the world map. The dayboard won on game feel: 34 against 32 and 25, with game feel weighted ×3. This design is the dayboard without its plan queue and hand. From the timeline it takes the run-level line, the pause rule, the leak rules and the accessibility plan. From the world map it takes "give it", a move's time budget, and the rule that nothing appears on screen before the player has met it.

## 1. Pitch

A day is a board of four watches: Morning, Afternoon, Evening and Night. They burn in real time whether anyone is looking or not. The founder gets one move per watch. The player writes it in their own words and plays it into the watch the clock is in. While the narrator works it out, the card lies face down and the watch's fuse keeps burning, so the wait reads as the move taking time. The move lands as a stamped headline, prose, and chips for what visibly changed. A move can take more than one watch and cover the ones after it. A watch nobody plays burns out without comment. The world drops its own pieces onto the board, and papers pile up under it until the player takes them up or lets them go. Every past day folds into the **run line**: four cells per day across the top. Together they show the shape of the player's attention over the run, and they are the storyline the player can step back through. There is no transcript, no reply voice and no input bar. Nothing is offered and nothing is scored.

Rule changes (record them in DECISIONS.md when built):
- **Attention is bound to the time of day.** A slot is a watch, and each watch takes one move. A watch that passes unplayed is gone. If this plays badly, `StartWatch` can stop burning earlier watches (a one-line change).
- **There is no free "done".** A paper closes when a move deals with it. Letting it go is free, and the engine remembers it.
- **Pause is explicit, server-side and total.** Nothing that costs a watch can start while paused; a move already under way still lands.
- **The world holds while a move is under way.** No watch or day resolves until the move lands.

## 2. Screen anatomy

Mobile (portrait). The HUD and the sheet bar are sticky; the board and the pile scroll between them.
```
┌──────────────────────────────────────┐
│ Day 12 · 2:40 pm      ₹ ····   Pause │ HUD
│ 3 users · Private Limited            │ only what exists; row absent if empty
│ ▪▫▫▫ ▪▪▫▫ ▫▫▫▫ ▪▪▪▪ ▪▫▪▫ [▪···]      │ run line, scrolls sideways; ◆ over a day = arrivals
├──────────────────────────────────────┤
│ MORNING · 6 am                       │
│ ▣ Three quotes, one very cheap       │ landed move, collapsed (tap: full text)
│   + Pixelcraft (agency) · 1 came up  │ chips
│ ◆ Papa asks about the job            │ arrival, in the watch it came
│ AFTERNOON · noon  ━━━━━━▲░░░░  9:12  │ current watch: fuse + real time left
│ ┌──────────────────────────────────┐ │
│ │ In your own words                │ │ the slot: only when this watch is free
│ │ About ▾    Give it ▾        Go   │ │
│ └──────────────────────────────────┘ │
│ EVENING · 6 pm                       │ ahead: faint
│ NIGHT · midnight                     │
├──────────────────────────────────────┤
│ CAME UP                              │
│ ▤ Meera wants a GST invoice   day 10 │ tap: Take it up · Let it go
│ ▤ Pixelcraft wants a yes      day 11 │
├──────────────────────────────────────┤
│ People    Notepad    ⋯               │ sheet bar; each plugin tool is a tab
└──────────────────────────────────────┘
```
A move under way, and the same move landed:
```
│ AFTERNOON · noon ━━━━━━━━━▲░  2:05   │   │ AFTERNOON · noon                     │
│ ▢ under way · 40 min                 │   │ ▣ Ravi says he will "see"            │ stamp; 2° off square if rolled
│   call Ravi and ask for an intro     │   │   call Ravi and ask for an intro     │ the player's words, verbatim
│   ┆                                  │   │   He picks up on the fourth ring. …  │ prose at reading pace
│ EVENING · 6 pm                       │   │   + Ravi (friend) · 1 came up        │
│                                      │   │ EVENING ┃                            │ covered by the move above
```
Desktop (1024px and wider) shows the same parts, with nothing behind sheets:
```
┌ Day 12 · 2:40 pm · Pause · ₹ ···· · 3 users · Private Limited ────────────────┐
│ 0    1    2    3    4    5    6    7    8    9    10   11   [12]               │ run line, full width
│ ▪▫▫▫ ▪▪▫▫ ▪▪▫▫ ▫▫▫▫ ▫▫▫▫ ▪▪▪▪ ▪▫▪▫ ▪▪▫▫ ▪▫▫▫ ▪▪▪▪ ▪▫▫▫ ▪▪▫▫ [▪▣··]             │
├───────────────────────────────────────────┬───────────────────────────────────┤
│ the day's board (as mobile, max 640px)    │ Came up · People · Notepad        │
│                                           │ ⋯ End this run · Classic view     │
└───────────────────────────────────────────┴───────────────────────────────────┘
```
Run line cells: `▪` played or covered, `▫` gone, `·` ahead. `◆` above a day means something arrived that day. The line is derived on the client from beats (watch + cost). Selecting a day shows its board, read-only and dimmed; `t` or "Today" returns. The line is HTML buttons in a CSS grid, not SVG and not three.js: nothing here is spatial, and three.js would not earn its place.

Components: App, Hud, RunLine, Board (four Watch rows, each holding Card, Slot or Arrival), Pile, the sheets (Bank, People, Tool, More, End), Lapse, and Live (the aria-live region). One `state` signal holds the last API response, and one `now` signal ticks once a second.

## 3. The loop of one day

At the default scale (1 day = 1 real hour) a watch lasts 15 real minutes, and 1 real minute is 24 in-game minutes.

1. **Dawn.** Yesterday's board shrinks into its run-line column and a fresh board slides in. Arrivals drop into their watch 400 ms apart: month-end, events and things that came back, all at dawn until build step 4. Their papers slide into Came up. The board takes Morning's tint.
2. **Writing.** If the current watch is free, the slot sits in it. There are two optional controls:
   - **About** attaches one open paper. "Take it up" on a paper does the same. The words stay the player's own.
   - **Give it** caps the watches the move may take: "As long as it takes" (the default), "This watch", or "Through {later watch}".

   Enter or Go commits; Shift+Enter adds a new line. The draft is kept in localStorage.
3. **Under way.** `POST act` returns 202. The card turns face down with the words as written and "under way · {n} min" in in-game minutes. The slot, Look and Take it up are disabled; everything else stays live (run line, past days, people, Let it go, tools, pause).
4. **The fuse is the wait.** Most model calls land well inside a watch. If the cursor reaches the watch's end first, it stops there and the card reads "running late". No watch or day resolves until the move lands.
5. **Landing** happens on the first GET that carries the beat: the card takes its real cost and the watches it covers show a bar; the headline stamps, 2° off square if the engine rolled (odds and other branches are never shown); the setup prose reveals sentence by sentence, with a 700 ms beat before the outcome prose on a roll; chips settle, changed HUD values pulse once (the client diffs against the previous state), new papers slide into Came up and a paper taken up leaves the pile. Any key or tap finishes the reveal. The previous landed card collapses to its headline and chips.
6. **Failure.** The card turns back up with the words in it: "The narrator didn't answer ({reason}). Nothing happened." No watch was charged. If the watch ended meanwhile, it is gone like any other.
7. **The next watch.** When the cursor enters a free watch, the slot opens there. A covered watch shows the bar. A free watch the cursor leaves greys out, with no text.
8. **Night ends** at 6 am in-game, and dawn follows.

## 4. Time

**Live clock.** On every response the client sets `offset = clock.now_ms − Date.now()`. While running, `serverNow = Date.now() + offset` and `f = 1 − (next_day_at_ms − serverNow) / time_scale_ms`. In-game time is 6:00 am + f×24 h, the watch is ⌊4f⌋, the fuse shows 4f − ⌊4f⌋, and the countdown is `((⌊4f⌋+1)/4 − f) × time_scale_ms` ("dawn in …" in Night). While paused, the client freezes `serverNow` at `clock.now_ms` and does not tick.

**Fetching** (no SSE, no websockets): 250 ms after each watch boundary (at a day boundary that fetch is dawn); every 2 s while a move is in flight; every 30 s while visible, for other tabs, devices and plugin arrivals; on `visibilitychange` to visible. Nothing is fetched while hidden. Every fetch after the first passes `?since={next}`.

**Day turnover** is resolved by the server's `CatchUp` on GET, as today. The client plays dawn (§3.1). Screen readers hear "Day 13. Morning." and then each arrival.

**Away and return.** The client keeps `{next, day}` per run in localStorage (try/catch; nothing stored means no lapse). If a response lands on a later day, the **lapse** plays: each missed day's run-line column fills in turn, 120 ms for a quiet day and 600 ms for a day with arrivals, capped at 6 s, and any key skips it. Then the "While you were away" sheet lists arrivals by day, over today's board with the watches before now greyed. Past the 60-day cap the engine writes a system beat: "More days went by than anyone counted."

**Pause.** "Pause" in the HUD, or `p`, sends `POST pause`. It is server-side: every tab and device sees it, and it survives closing the tab. While paused, the board desaturates, the cursor and in-game time stop, and a banner reads "Paused · Day 12, 2:40 pm". Go and Look are disabled (the slot shows "Paused" in place of Go); drafting, reading, Let it go, pin, people, tools and exit still work. Resume continues at the same day, watch and minute (§8). A move under way when the player pauses still lands, and the run then catches up only to the pause point. Leaving without pausing lets the clock run, and nothing on screen says so.

## 5. Where everything lives

**People.** A sheet on mobile, the side column on desktop. Each entry reads "{name} · {relation}", followed by what the player said about them. The sheet grows only as people are met; there are no placeholders. Disposition is never shown or sent: a meter would grade a relationship.

**Money** is the HUD tile. Unpinned, it shows "₹ ····", or after a look "₹3,42,000 · day 12", muted: the last amount the player actually saw, from the latest look beat. The tile opens the Bank sheet:
- **Look** ("takes this watch") is a card in the current watch, stamped with the amount, with no model call. It is disabled ("No free watch" / "Paused") when it can't be played.
- **Pin** is free: the live number shows and money chips appear on later cards. **Unpin** reverses it.
- Month-end stays an engine system beat at dawn; the obligations are the ones the player declared.

**Came up** (todos). A pile under the board on mobile, the side column on desktop, oldest at the bottom. Each paper shows its text, "day {n}", and the plugin name if a plugin raised it. Papers three or more days old look yellowed: a fact about the paper, not a counter; nothing is red. A paper offers **Take it up** (attaches it to the slot; disabled when the slot is) and **Let it go** (free; the paper fades and the engine records a missed thing). It leaves the pile when a move that took it up lands, when the narrator closes it because a move dealt with it (`todo_close`, §9), or when it is let go.

**Plugin tools.** Each tool gets a tab in the sheet bar (a block in the side column on desktop), titled by `ToolSpec.Title`. A panel tool is called with empty input when opened and renders its sanitised HTML; a one-shot tool is an input plus its result. Tools are free at any time, including while paused or with a move under way. What a plugin adds arrives as ordinary arrivals and papers, labelled with the plugin's name.

**Exit.** ⋯ opens the More sheet: the idea as the player wrote it, "End this run", "Classic view" (until parity) and "Raw state" (dev).
- "End this run" offers "Walk away", "Shut it down" or "Sell it", a "Note to yourself" field, and "End the run".
- A second step reads "This can't be undone.", with "End it" and "Cancel".
- Afterwards the end screen replaces the board. It shows the whole run line zoomed to fit (headlines on focus), "Day 40. You walked away.", "Money at the end: ₹12,000", "Things you now know exist" (known risks, shown only here) and "New run". There is no score.

## 6. Motion and pacing

| Moment | Motion | Reduced motion |
|---|---|---|
| Dawn | board slides into its run-line column, 300 ms; arrivals drop 400 ms apart | swap; all at once |
| Commit | card turns 250 ms; a dashed tail grows below it with the cursor | swap; tail static |
| Fuse, cursor | width set once a second | same (it is state) |
| Stamp | scale 1.2→1 in 150 ms, rotated 2° if rolled | no scale; rotation kept |
| Prose | next sentence after max(350 ms, 60 ms × words) | all at once |
| Roll | 700 ms pause before the outcome prose | none |
| Chips, HUD | chips staggered 120 ms; changed HUD value pulses once, 400 ms | at once; no pulse |
| Watch passes unplayed | greys over 600 ms | instant |
| Tint | one tint per watch, 2 s crossfade | instant |
| Lapse | 120 or 600 ms per day, 6 s cap, any key skips | skipped; sheet only |

**Screen readers.**
- One `aria-live="polite"` region gets each item's full text once, never word by word: landings ("{Watch}. {headline}. {setup} {outcome} {chips}."), arrivals ("{Watch}: {text}"), dawn, pause, resume and errors.
- The countdown has `role="timer"` and is not live.
- The board is an `<ol>` of four `<li>` watches, each headed by an `<h3>`. Cards are `<article>` elements with the headline as their `<h4>`.
- The run line is a `<nav>` of day buttons labelled "Day 11: {headlines}". Sheets are native `<dialog>` elements.

**Keys** (ignored while typing, except Enter and Esc):

| Key | Action |
|---|---|
| `/` | focus the slot |
| Enter | commit |
| Shift+Enter | new line |
| Esc | leave the field or close a sheet |
| Space | finish a reveal or skip the lapse |
| `[` and `]` | step through days |
| `t` | today |
| `p` | pause or resume |
| `b` | Bank |

## 7. Copy rules and every UI string

**Rules**
1. **Never tell the player what to do.** No questions to the player, no example actions, and none of "try", "you should", "consider" or "don't forget". This drops "What do you do?" from the Day 0 line in `game.Start`.
2. **A control names only its own effect**, such as "Look" or "Let it go". No label proposes a move in the world.
3. **No judging words:** good, bad, risky, warning, urgent, overdue or missed. No red, no exclamation marks, no emoji.
4. **Facts, not nudges.** Age reads "day 10". Nothing counts hidden things.
5. **The player's words appear verbatim**, never rephrased.

| Where | Strings |
|---|---|
| HUD | `Day {n}` · `{h:mm am/pm}` · `Pause` / `Resume` · `₹ ····` · `₹{x} · day {d}` (last look) · `₹{x}` (pinned) · `{metric} {n}` · `{n} users` · `{entity type}` · `GSTIN` |
| Pause banner | `Paused · Day {n}, {time}` |
| Watches | `Morning · 6 am` · `Afternoon · noon` · `Evening · 6 pm` · `Night · midnight`; countdown `{m:ss}`, in Night `dawn in {m:ss}` |
| Slot | placeholder `In your own words`; screen-reader label `Your move, {watch}`; `About`; `Give it`: `As long as it takes`, `This watch`, `Through {watch}`; `Go`; while paused `Paused` |
| Under way | `under way · {n} min` / `under way · {h} h {m} min` · `running late` |
| Failure | `The narrator didn't answer ({reason}). Nothing happened.` |
| Covered or gone watch | no visible text; screen reader `{watch}, taken by the move above` / `{watch}, gone` |
| Chips | `+{n} users` · `−{n} users` · `{entity type}` · `GSTIN` · `Known bug: {text}` · `{holder} {p}%` · `{name} ({relation})` · `{n} came up` · pinned only: `−₹{x}` / `+₹{x}` · `{metric} {n}` |
| Look | stamp `₹{x}`; beat text `You check the balance: ₹{x}.` |
| Came up | `Came up` · `day {n}` · `{plugin}` · `Take it up` · `Let it go` (the section is absent when empty) |
| Bank | `Look` · `takes this watch` · `No free watch` · `Paused` · `Pin` · `Unpin` |
| People | `People` · `{name} · {relation}` · `Nobody yet.` |
| Away | `While you were away` · `Day {a} to Day {b}` · engine beat `More days went by than anyone counted.` |
| More | `End this run` · `Classic view` · `Raw state` (dev) |
| End | `Walk away` · `Shut it down` · `Sell it` · `Note to yourself` · `End the run` · `This can't be undone.` · `End it` · `Cancel` |
| End screen | `Day {n}. You {walked away / shut it down / sold it}.` · `Money at the end: ₹{x}` · `Things you now know exist` · `New run` |
| Network | `Can't reach the server. Retrying.` |

## 8. Engine changes

**Pause and resume** (`engine/clock.go`). Today `DayAt` counts days from `AnchorAtMs`, or `StartedAt` when that is 0, plus `AnchorDay`. The `CatchUp` cap branch re-anchors, and `game.untilNextDay` repeats the same anchor arithmetic.
```go
PausedAtMs   int64 `json:"paused_at_ms,omitempty"` // on Run; 0 = running
CurrentWatch int   `json:"current_watch"`          // on Run; build step 4
func (r *Run) anchorAt() int64          // AnchorAtMs, or StartedAt when 0
func (r *Run) clockNow(now int64) int64 // PausedAtMs if paused, else now
```
- `DayAt(now)` measures elapsed time from `clockNow(now)`. Everything built on it (`CatchUp`, `WatchAt`, `NextDayAtMs`) inherits the pause.
- `Pause(now)` errors if the run is not active or already paused; otherwise it sets `PausedAtMs = now`. It does not catch up; the game layer catches up first, so hooks fire.
- `Resume(now)` errors if the run is not paused; otherwise it sets `AnchorAtMs = anchorAt() + max(0, now − PausedAtMs)` and `PausedAtMs = 0`, leaving `AnchorDay` alone. Because `now − newAnchor = PausedAtMs − oldAnchor`, the day and the within-day fraction at `now` equal those at the pause.
- `CatchUp`'s cap branch anchors at `clockNow(now)` and appends the system beat "More days went by than anyone counted." `SetTimeScale` (used only in tests) also uses `clockNow`.
- Clock queries replace `game.untilNextDay`. With `dayStart = anchorAt() + (DayAt(now) − AnchorDay) × TimeScaleMs`:
  - `WatchAt(now) = clamp(⌊4 × (clockNow(now) − dayStart) / TimeScaleMs⌋, 0, 3)`
  - `NextDayAtMs(now) = dayStart + TimeScaleMs`, plus `now − PausedAtMs` while paused ("if resumed now")
- Tests: pause, advance the wall clock 3 days, resume, and the day, watch and fraction are unchanged; `CatchUp` while paused resolves nothing past the pause point; pausing or resuming twice, or pausing an exited run, errors.

**Watches bind attention.** `SlotsLeft` stays, and the watches give it meaning.
- `NextFreeWatch() = SlotsPerDay − SlotsLeft`, which is 4 when none is left. Watches before it are spent, covered or gone.
- `StartWatch(w)` refuses if `w ∉ 0..3` or `NextFreeWatch() > w`. Otherwise it sets `SlotsLeft = min(SlotsLeft, SlotsPerDay − w)`, which makes earlier unplayed watches gone.
- `Apply` for the LLM source is unchanged, except that its log entry records `Watch = NextFreeWatch()` (read before the cost is subtracted) and `Cost`.
- `Look(w) (int64, error)` replaces `CheckBalance`. Pinned: the balance, no cost, no entry. Otherwise: `StartWatch(w)`, decrement `SlotsLeft`, append `{Kind: "look", Watch: w, Cost: 1, Headline: "₹{x}", Text: "You check the balance: ₹{x}."}`. This fixes today's free look at 0 slots. Move the Indian-grouping `commas` from `web` into the engine as `Rupees`.
- Tests: a second move in the same watch is refused; playing Evening with Morning and Afternoon unplayed leaves 2 slots, and a cost of 4 clamps to 2; Look costs the watch and is refused when it is spent.

**Beats.** `LogEntry` gains the fields below. `Text` stays the full joined prose, so the prompt and the classic view keep working.
```go
Watch    int      `json:"watch"`
Action   string   `json:"action,omitempty"`   // the player's words, verbatim (not stored today)
About    string   `json:"about,omitempty"`    // text of the paper taken up
Headline string   `json:"headline,omitempty"`
Outcome  string   `json:"outcome,omitempty"`  // rolled branch prose; also the tail of Text
Rolled   bool     `json:"rolled,omitempty"`   // len(Outcomes) >= 2
Cost     int      `json:"cost,omitempty"`
Changes  []string `json:"changes,omitempty"`  // chip strings, already formatted
```
- `Proposal` and `Outcome` gain `Headline`. The chosen outcome's headline wins, then the proposal's, then the first sentence of the prose cut to 8 words. `Result` gains `Headline`, `Outcome` and `Rolled`.
- `Proposal` gains `Action` and `About` tagged `json:"-"`. The game layer sets them, so the model can't.
- `Apply` builds `Changes` from applied deltas with a whitelist: `users_add`, `entity_incorp`, `gstin`, `known_bug_add`, `cap_table_set`, new NPCs and the count of new todos; `money_add` and `metric_set` only if pinned at that moment. Never `hidden_issue_add`, `risk_*`, `npc_disposition`, `build_phase_add`, pending events, pin or exit. Test: hidden, risk, disposition and unpinned money deltas yield no chips; a pinned `money_add` yields one.

**Papers.**
- A paper's public id is `t{index}` into `Run.Todos`, which is append-only. Stored `Todo.ID` values embed risk ids (`todo-{day}-risk-{id}`) and are never sent.
- `LetGo(i)` sets `Dismissed` and appends a `MissedThing`. This moves out of the web handler; the web layer must not mutate a run.
- `CloseTodo(i)` sets `Done`. It is called when a move with `about` lands, and by the new LLM-only op `todo_close` (key `t{index}`, added to `coreOps`).
- The free `done` route and button go.
- Tests: letting a paper go records a missed thing; `about` and `todo_close` close their paper; plugins can't use `todo_close`.

**`View()` is made leak-safe**, which also fixes today's leaks to plugins and `frag_turn.html`:
- NPC copies drop `Disposition` (zeroed) and `Source`.
- Log and todo `Source` is kept only for `plugin:…`. Today `risk:<id>`, `llm` and `missed` get through.
- Todo copies carry `ID = t{index}`, so stored IDs (which embed risk ids) never leave the engine.

**The world moves within the day** (build step 4):
- `CatchUp` walks (day, watch) pairs up to `(DayAt, WatchAt)`.
- Entering a day runs the dawn part of `resolveDay`: the slot reset, month-end, and old papers becoming missed things.
- Entering watch `w` runs `resolveWatch(w)`: due pending events fire (`DueDay < day`, or `DueDay == day && DueWatch ≤ w`), risks roll at `1 − (1 − p)^(1/28)`, missed things resurface at `1 − 0.92^(1/4)`, and their entries get `Watch = w`.
- `PendingEvent.DueWatch` is drawn from the run's RNG when the event is scheduled. It stays hidden like the rest of `Pending`.
- One `DayReport` per day still feeds the plugin hooks. The log never holds the future, so no read-side filter is needed.
- Test: an event due on day 5, watch 2 is absent at watch 1 and present at watch 2.

**Game service** (`internal/game`). Service methods take a run ID and load it under the lock.
- One `sync.Mutex` guards every load-modify-save. `// ponytail: one lock for all runs; per-run locks if contention shows.`
- `acting map[runID]*Acting{Text, About, Watch, Budget, SinceMs, EndsAtMs, Err}`. An entry with `Err == ""` means a move is in flight. A failed entry stays until the next act so the client can restore the words.
- `Act`, under the lock: load and catch up; refuse (409) if the run has ended, is paused or has a move in flight, or if `NextFreeWatch() > WatchAt(now)`; record `acting`, build the prompt input, save, unlock, and start a goroutine on `context.WithoutCancel` (the model client's own timeout bounds it).
- The goroutine calls the model, then under the lock reloads the run, calls `StartWatch(Watch)`, clamps `SlotCost` to `min(budget, 4 − Watch)`, calls `Apply` with `Action` and `About` set and then `CloseTodo(about)`, runs `learn` and the hooks, catches up, saves, and clears the `acting` entry (or sets `Err`). `// ponytail: in memory; a restart loses the move, spends no watch; the draft is in localStorage.`
- GET's `Refresh` skips catch-up while a move is in flight. This is the "world holds" rule, and it keeps the move's watch and day valid.
- Pause, Resume, Look, LetGo, Pin, Tool and Exit each lock, load, catch up (unless a move is in flight), call the engine and save.
  - Look and Exit refuse while a move is in flight; Look also refuses while paused.
  - LetGo refuses the paper attached to the move in flight.
- The last raw model output and rejections are kept per run in memory, for dev mode.
- The classic `Turn` calls `StartWatch(WatchAt(now))`, so both views obey one rule until the classic view is deleted.

## 9. Narrator output changes

**Output** (`internal/llm/turn.go`):
- A `headline` field, optional, at the top level and on each outcome. It is at most 8 words and says what happened, never judges or advises: "Papa hears it over lunch", not "A bold move". It is the stamp, and everything collapsed reads it: cards, the run line and screen-reader labels. `ParseProposal` is unchanged, and a missing headline falls back (§8).
- A `todo_close(key=t{n})` op, for when the action genuinely deals with an open paper. It exists because a player who answers Meera without attaching her paper should not later be told they let it slide.

**Input.** The following go before the final `Founder's action:` line, which the fake model relies on:
- The watch line, in place of the "Slots left" line: `DAY 12, AFTERNOON (noon to 6 pm). This action takes at most {n} watch(es): slot_cost ≤ {n}. Keep the narration in this time of day.` Here n = min(the player's budget, 4 − watch). This keeps the prose consistent with the board.
- `TAKING UP: {paper text}`, when the move took a paper up.
- `CAME UP AND STILL OPEN`, one line per open paper: `- t12 (day 10): {text}`. There are no sources.
- `RECENT MOVES`, the last four as `- day N {watch}: "{action}" → {headline}`. It goes beside the existing recent-narration and memory blocks, not in place of them.

**System prompt:**
- The time rule becomes: "A day has four watches: morning, afternoon, evening, night. slot_cost is how many watches the action takes, starting with the current one; never exceed the cap you are given."
- Add the headline rule and the `todo_close` op.

**Fake model:** it emits headlines on the proposal and on both outcomes.

## 10. JSON API contract

Rules for every route:
- Auth is the session cookie. A missing session returns 401 JSON; it never redirects.
- Every POST requires `Content-Type: application/json`, or it gets 415. With `SameSite=Lax`, that is the CSRF guard.
- Errors are `{"error": "…"}`:

| Status | Meaning |
|---|---|
| 400 | bad input |
| 401 | no session |
| 404 | no such run, or not this player's |
| 409 | a move is in flight, no free watch, paused or not paused, or the run has ended |
| 415 | wrong content type |
| 500 | store failure |
| 502 | plugin failure |

The body is built only from `View()` plus the clock, the `acting` entry and the tool specs.

**`GET /api/run/{id}?since=N`** catches up (unless a move is in flight) and returns 200 with the state below. Every POST except `tool` returns the same body.
```json
{
  "run_id": "…", "status": "active", "idea": "…", "day": 12,
  "clock": {"now_ms": 0, "next_day_at_ms": 0, "time_scale_ms": 3600000, "paused": false},
  "next_free_watch": 1,
  "money": 342000,
  "pinned": ["money", "signups"], "metrics": {"signups": 12},
  "users": 3, "entity": {"incorporated": true, "type": "Private Limited", "gstin": false},
  "people": [{"name": "Papa", "relation": "father", "note": "…"}],
  "came_up": [{"id": "t7", "day": 10, "text": "…", "from": "notepad"}],
  "beats": [{"n": 41, "day": 12, "watch": 1, "kind": "move", "headline": "…", "action": "…",
             "about": "…", "setup": "…", "outcome": "…", "rolled": true, "cost": 2,
             "changes": ["+2 users"], "from": "notepad"}],
  "next": 42,
  "acting": {"text": "…", "about": "t7", "watch": 1, "since_ms": 0, "ends_at_ms": 0, "error": ""},
  "tools": [{"plugin": "notepad", "name": "notes", "title": "Notepad", "description": "…", "panel": true}],
  "exit": null, "known_risks": [],
  "dev": {"raw": "…", "rejected": [{"what": "…", "reason": "…"}]}
}
```
| Field | Rule |
|---|---|
| `clock` | Wall clock, pause-aware (§8). There is no watch field; the client derives it from f. |
| `day`, `next_free_watch` | Resolved state. `next_free_watch` is 4 when no watch is left. |
| `money` | Present only when pinned. `metrics` holds pinned metrics only. |
| `people` | Name, relation and note. No id, no disposition, no source. |
| `came_up` | Open papers only. `from` is set only for plugin sources. |
| `beats` | All beats, or those with `n ≥ since`. `kind` is one of `move`, `look`, `arrival` or `system` (from `narration`, `look`, `event` and `system`). `setup` is `Text` with `Outcome` trimmed from its end. `headline` falls back for old entries. `from` is set only for plugin sources. |
| `next` | `len(Log)`, to pass back as `since`. |
| `acting` | `null` when idle. `ends_at_ms` is when the played watch ends, and drives "running late". |
| `exit`, `known_risks` | `exit` is `{type, day, money, note}` or `null`. `known_risks` is present only after exit. |
| `dev` | Only with `-dev`. |

The body never includes pending events, missed things, risks or risk ids, disposition, hidden issues, build phase, weights, unchosen outcomes, stored todo IDs, or the `llm`, `missed` or `risk:` sources.

POST routes:

| Route | Body | Success | Errors |
|---|---|---|---|
| `/api/run/{id}/act` | `{"text": "…", "about": "t7", "watches": 0}`. `about` is optional. `watches`: 0 = as long as it takes, 1..(4 − watch) = at most. | 202 + state | 400: empty text, text over 2000 chars, `about` not open, bad `watches`. 409: in flight, paused, no free watch, ended. |
| `/api/run/{id}/balance` | `{}` | 200 + state; a look beat is added unless pinned | 409: in flight, paused, no free watch |
| `/api/run/{id}/pin` | `{"key": "money", "pinned": true}` | 200 + state | 400: empty key |
| `/api/run/{id}/todo` | `{"id": "t7", "action": "let_go"}`. `let_go` is the only action. | 200 + state | 400: unknown action. 404: no open paper. 409: attached to the move in flight. |
| `/api/run/{id}/tool` | `{"plugin": "…", "tool": "…", "input": "…"}` | 200 `{"text": "…", "html": "…"}`; `html` goes through `sanitizeHTML` | 404: no such tool. 502: plugin error. |
| `/api/run/{id}/pause` | `{}` | 200 + state | 409: already paused, ended |
| `/api/run/{id}/resume` | `{}` | 200 + state | 409: not paused |
| `/api/run/{id}/exit` | `{"type": "sold\|shutdown\|walked_away", "note": "…"}` | 200 + state | 400: bad type. 409: in flight, ended. |

Tests:
- Leak test: a seeded run with pending events, risks, disposition, missed things, unpinned money, a risk-sourced paper, and a move carrying hidden, risk and disposition deltas. Its GET JSON contains none of them.
- The whole loop with the fake model: act → 202 → GET shows `acting` → GET shows the beat with a headline. A second act in the same watch returns 409.
- Pause → act returns 409 → resume → the clock fraction is unchanged.

## 11. Page contract

- **`GET /run/{id}`** renders `templates/game.html`, a standalone page that does not use `layout.html`: viewport meta, `<title>Founder Sim</title>`, `/static/game/game.css`, the import map, `<script type="module" src="/static/game/game.js">`, `<main id="app" data-run="{{.RunID}}" {{if .Dev}}data-dev{{end}}>`, and a `<noscript>` link to the classic view. All state comes from `GET /api/run/{id}`, a single code path.
- **Classic view.** The old view moves to `GET /run/{id}/classic`, still rendered by `run.html`. Its htmx POST routes stay until the new screen reaches parity; then `run.html`, `frag_turn.html` and those routes are deleted.
- **Static files.** `//go:embed static`, then `m.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(sub)))`. This also serves the `htmx.min.js` that `layout.html` already references and that is not routed today.
- **Vendored modules** live in `/static/vendor/`: `preact.module.js`, `hooks.module.js`, `htm.module.js`, `signals-core.module.js` and `signals.module.js`, taken from the `dist/*.module.js` files of `npm pack preact htm @preact/signals-core @preact/signals`. `static/vendor/VERSIONS` records name@version and licence (MIT). Each file may import only the bare specifiers mapped below.
```html
<script type="importmap">{"imports":{
  "preact":"/static/vendor/preact.module.js", "preact/hooks":"/static/vendor/hooks.module.js",
  "htm":"/static/vendor/htm.module.js", "@preact/signals-core":"/static/vendor/signals-core.module.js",
  "@preact/signals":"/static/vendor/signals.module.js"}}</script>
```
- **App code.** `game.js` is one module (`const html = htm.bind(h)`), split only when a part passes about 400 lines. `game.css` reuses the layout tokens (`--bg --ink --muted --line --accent --panel`), follows `prefers-color-scheme`, and adds four watch-tint tokens. No web fonts, no CDN, no build step.
- **Handlers.** JSON handlers go in `internal/web/api.go`, with a `withRunAPI` wrapper, and reuse `writeJSON`.
- **Tests:** `GET /run/{id}` returns 200 with the import map and `data-run`; `/static/vendor/preact.module.js` is served with a JavaScript content type; the existing htmx loop test passes against `/classic`.

## 12. Build order

Each step leaves the game playable, and `go test ./...` passes before each commit.
1. **The smallest playable board.**
   - Engine: `anchorAt`, `WatchAt`, `NextDayAtMs`, `NextFreeWatch` and `StartWatch`; the beat fields and the headline fallback; a leak-safe `View()`.
   - Game: the lock, the `acting` map and async `Act`.
   - Narrator: the watch line and `headline`; the fake model emits headlines.
   - Web: the static route, the vendored modules, `game.html`, `/classic`, `GET` and `POST act`.
   - UI: the HUD (day, time, fuse), today's board with slot → under way → landing, gone and covered watches, tints, and a run line of cells only.
   - Tests: the leak test and the loop test.
   - Put it in front of Raman with `FOUNDER_SIM_FAKE_LLM=1` at 1 day = 10 minutes (a 2.5-minute watch) before polishing anything.
2. **Consequences, money and pause.**
   - Engine: `Changes`, `Look`, `LetGo`, `CloseTodo`, `todo_close`, `Pause` and `Resume`, plus `POST balance|pin|todo|pause|resume`. The free "done" goes.
   - Narrator: open papers, taking up and recent moves in the prompt.
   - UI: chips, HUD pulses, the Bank sheet, the pile with Take it up and Let it go, the pause banner, People, and "Give it".
3. **The world moves within the day.** Watch-level resolution, arrivals dropping into their watch, and the fetch at each boundary.
4. **Away and return.** The lapse, "While you were away", and the cap beat.
5. **Parity.**
   - Tools, exit and the end screen, past-day boards from the run line, and `◆` marks.
   - The keyboard map, a screen-reader pass and a reduced-motion pass.
   - Delete the classic view and its routes, write the DECISIONS.md entries (§1), and update CLAUDE.md gap 1.

## 13. Out of scope for now

- **The dayboard's plan queue:** cards written into later watches that play on return, the hand, bumped cards, and drag-to-stretch. Add the queue first if playtests say the default-scale day feels dead. It needs a catch-up that stops for due cards, and up to four model calls on return.
- **The world map:** nodes, targets, recency drift and money flows. The timeline's person threads across the run line and aging thread lines are out too.
- **Delivery:** three.js, SSE and websockets, sound, push notifications, streamed narration, model-written day titles, and the two-call turn (gap 4 stands).
- **Anything that shows hidden state or offers a way out:** odds, unchosen branches, a disposition display, counts of hidden things, a free "done", and a pause that lapses after inactivity (Raman accepted a plain pause).
- **Scale:** per-run locks and `acting` state shared across processes. The SQLite step can move `acting` into the store.
