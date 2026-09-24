# Spend the day: time and energy on what people ask and what you build

This is the design for the run, dated 2026-09-24. It replaces "Four Watches", which git keeps (`git show d4d854c:docs/GAME_SCREEN.md`). Three part-designs were written without seeing each other: the human model, world pressure with the product, and the screen directions. This document is the one design that reconciles them. Every number is tuning and lives in one engine `Tuning` struct unless it is marked as content. The energy figures below come from a throwaway per-minute simulation of exactly these formulas. Raman decides the forks in §15.

## 1. What changed and why

| Raman | What it became |
|---|---|
| "It's a GAME NOT A CHATBOT … keep the game dynamics in picture like story line - timeline. Although user can pause which is fine." | No feed, no chat box, and no chat bubbles anywhere, apps included (§7.1). Most decisions are taps and time the player gives to things. Own words are kept for open situations. The day is drawn as the founder spent it, and the days stack into a storyline with chapter marks. What the founder knows is coming is drawn ahead of now. Pause stays. |
| "Daily interactive items we should have: email, messages, call, person walk in, reminders as interrupts to build the pressures." | Every day deals arrivals, including a call and a walk-in whenever someone could make one. Reminders fire for every deadline the founder has seen. Silence escalates (§4). |
| "Based on the role tech vs non-tech product timeline. User should outline its product … boring parts have to be highlighted and decisions need to be made." | The outline becomes phases drawn as lanes on a timeline (§5). `Player.Technical` decides how fast the founder builds and whether they see the truth of the build. The grind arrives as forms with their real time cost printed on them. For each one the founder does it, pays someone, or lets it slide. |
| "NPC asks, you answer" | Only a person asks, and only about something already between them and the founder. Accept and Decline cost a tap and no model call. Reply… takes the player's own words. Silence is remembered. |
| "Don't divide the day into blocks; let me choose when and how long … track an energy bar" | Watches and slots are gone. The player acts now or plans a work session for later, and chooses its length. Every action costs minutes and energy. |
| "Treat energy and time as game currency … Sleep recharges energy … coffee to gain energy, but it builds up decision cost and slows down energy recovery." | Only sleep restores energy fully. Coffee lifts the bar, but while it is in the system every decision is slower, and a late cup lowers the next morning's end-stop. |
| "Use multiple messengers, basically represents social media as well, few famous ones only." | WhatsApp, Email, LinkedIn, Instagram and X, plus SMS for the bank and OTPs. Each app is an inbox and also a place to act. Opening one costs time, and feeds can eat an evening. |
| "Search tool: allow them to search for the specific decision they want to make." Then: "It gives hint but they have to find." | Search runs over content with no model. Snippets stop short, and numbers show only their low end. Reading further costs time and still stops short. Threads never resolve, and some results are wrong (§5.6). |
| Preact + htm + signals; Citizen Sleeper, Cultist Simulator, Papers Please, Pentiment, Suzerain, 80 Days | Kept. §7.1 says where each reference shows. Raman picks one of three screens. |

Where the parts disagreed, this won:
- **Grain.** The world ticks every 15 in-game minutes. Chance rolls happen once per in-game hour.
- **Energy.** The human model's formulas are kept, with two removals. Tolerance is gone: instead each cup later in the day gives 10% less. The separate focus factor is gone, because the fatigue stretch already does that job. Caffeine at bedtime also lowers the end-stop, so its cost to recovery is felt after a full night too.
- **Two ways of doing things.** A work session on a phase (build or test) runs in the engine only: no model call, one flavour line from content, and it can be planned for later. A move in the player's own words is one model call and happens now.
- **A move lands when the model answers.** The outcome is rolled against the same state the prose was written for, and then the founder is busy for the move's minutes. No proposal is held, so interrupts that land in the meantime can't make the narration contradict the state.
- **Presence.** The service keeps each run's last poll in memory, beside `acting`. Rings, waits and the bedtime rule use it.
- **Cut:** voicemail, putting the phone face down, "Not now", a count of people waiting, search discovering risks, caffeine jitter on the portrait, stars on listings, a queue of model calls, and held proposals.

## 2. Core loop of a day

The clock runs. The founder tires, sleeps and drinks coffee. People and offices reach them by message, call, knock and reminder on their own clock, in calm weeks and stormy ones. The player spends minutes and energy on these: a tap to answer someone, a work session on a phase, a move in their own words, opening an app, a search, a coffee, sleep. Whatever they leave alone is remembered and comes back sharper. Nothing is offered and nothing is scored.

Thursday, day 12, at the default scale: 1 day is 1 real hour, so an in-game minute is 2.5 real seconds. Meera is non-technical and still employed (office 10 to 7). Her B2C app's Sign-in phase is being built by Pixelcraft, an agency. E is hidden; she sees only the bar. The screen words assume direction C.

| Real | In-game | What happens | E |
|---|---|---|---|
| 0:00 | 6:45 am | The alarm goes. After a short night the bar stops at an end-stop below full. Today's strip shows the office block ahead. | 95 |
| 0:50 | 7:05 | Two WhatsApp pins drop. Their banners name only the app and the sender: Amma, College gang. | |
| 0:58 | 7:08 | She opens WhatsApp (3 min). Amma: "Papa is asking about Sunday. Did you eat?" There is nothing to tap, and on Amma's side it now shows as seen. | 94 |
| 1:15 | 7:15 | She searches "razorpay without company" (5 min). One of the six results is a forum thread, "Razorpay without a company??": "tried last year, they asked for a COI and I gave up…". Reading further (10 min): one reply says PAN worked, another is stuck in review, and the thread ends there. The hint is wrong and the wall is imaginary, and nothing on screen says so. | 90 |
| 1:53 | 7:30 | In her own words: "sketch the checkout screens in Figma", given 1 h. The model answers in 20 real seconds. The stamp "Three screens, one you already hate" shows with its prose, and the block burns until 8:30. | |
| 2:18 | 7:40 | Rohan from Pixelcraft calls. It rings for 20 real seconds, which is 8 in-game minutes. She is mid-block and lets it ring out, so a missed-call pin drops. | |
| 3:58 | 8:20 | An email pin drops. | |
| 4:23 | 8:30 | The block ends. She opens Email (5 min). Rohan has two threads. One: "Invoice #3, Sign-in: ₹40,000 … Can you release ₹40,000?", due Sat 6 pm. The other: "Sign-in is ready. Demo Fri 7 pm at our office?" On the invoice she taps Reply… and writes "after I see the demo" (10 min, one model call). It gives a stamp, not a chat, and the ask stays open. She taps Accept on the demo (2 min), and Friday 7 pm appears ahead on the strip. | 82 at 8:30, 77 at 8:47 |
| 5:05 | 8:47 | She closes the tab. | |
| – | to 7:30 pm | She is away, and office hours drain energy twice as fast. Ten arrivals pile up. Rohan's answer (9:25): "Ok sir, we'll wait for your go." A LinkedIn recruiter. The college group. The flatmate: "Electricity share ₹1,800 by Sat?" An Instagram DM: "is this live?" Amma calls at 3 pm and the call is missed at once, because nobody was there; at 3:20 she writes "call me when free". Pixelcraft emails: "Need logo files by 10 am tomorrow" (blocking). A debit SMS. | |
| 31:53 | 7:30 pm | She comes back. "While you were away" lists the arrivals by time, sender and app, without their text. She opens WhatsApp (3 min). | 47 |
| 33:08 | 8:00 | A knock. Papa waits at the door for 24 in-game minutes (60 real seconds): "Your mother says you've stopped eating with us. Coming for dinner?" She taps Accept · about 45 min. The engine rolls the warm branch, which gives back a little energy. Dinner takes 47 minutes. | 44 at 8:47 |
| 35:38 | 9:00 | A reminder: "Tomorrow 7 pm · Demo at Pixelcraft". None comes for the logo files: that email is unread, so as far as she knows it doesn't exist. She has a coffee (10 min). | 58 |
| 36:03 | 9:10 | Work: she tests Sign-in for 2 h. There is no model call. With the coffee in her, the 2 h holds 107 fresh minutes of checking. The stamp comes from content: "You click through Sign-in until the bugs feel familiar." A chip carries a die mark, because the engine rolled: "New bug: OTPs don't arrive on some numbers." | 40 at 11:10 |
| 41:15 | 11:15 | She opens Instagram (8 min). The feed roll hits: 25 more minutes gone, and "Someone from your batch raised a seed round." | 39 |
| 42:38 | 11:48 | She goes to sleep with the alarm at 6:45. The night takes 17.5 real minutes, so she leaves. | |
| 58:08 | 6:00 am | Dawn. Thursday's strip thins into the storyline. Its ledger card reads: 1 h on screens, 2 h testing Sign-in, dinner with Papa, missed calls from Rohan and Amma, ₹649 out by SMS. | |
| 60:00 | 6:45 | She wakes with the end-stop lower, after a short night and a 9 pm cup. The logo files are due in 3 h 15 min, still unread. | 87 |

If she never settles the invoice, it expires on Saturday at 6 pm. A missed thing is recorded and the decline branch rolls: with p 0.6 Pixelcraft holds the next sprint, otherwise they only note it. Then the vendor-payment ladder (§4.5) runs: a WhatsApp "gentle reminder" a day later (half the usual two days, because she had read it), a call a day after that, and then "work on hold".

## 3. Time and energy

### 3.1 Clock
- `T` is the in-game minute counted from 6 am on day 0. The day is `T/1440`, so a day turns at 6 am and 3 am belongs to the night before. `MinuteAt(now) = AnchorMin + (clockNow(now) − anchorAt()) × 1440 / TimeScaleMs`. The pause and resume anchors work as they do today, with `AnchorDay` becoming `AnchorMin`.
- Day 0 takes the real date the run started (`StartDate`), so weekdays, the 1st and GST due dates fall where a calendar puts them. After that the calendar runs at the time scale: dates are consistent with a calendar but are not the wall's date. A run starts at 7 am, awake, at E 80.
- Catch-up walks 15-minute ticks from `CurrentMin` to `MinuteAt(now)`, capped at 60 days (5,760 ticks). Each tick runs, in order: (1) the body; (2) at 6 am, dawn: heat, the day's deal of arrivals, vendor progress, resetting cups and stress, the 1st, and the ledger card; (3) due items in `T` order: arrivals, rungs, expiries, rings and waits that end, planned blocks, pending events; (4) on the hour: risks at `1−(1−p_week)^(1/168)`, and missed things three or more days old resurfacing at `1−0.92^(1/24)`; (5) the crash and bedtime checks.
- **The world no longer holds while a move is under way.** A move may run past midnight or dawn.
- **Presence.** `seen[run]` is the last GET poll, kept in memory. Any tick more than 60 real seconds after it is an away tick. After a restart, every tick is away until the next poll.

### 3.2 State (`engine/body.go`)
```go
type Body struct {
    Energy, Caffeine, DebtMin float64 // E 0..Cap; mg (a cup is 100); sleep debt 0..1440 min
    AwakeMin, AsleepFrom, AsleepUntil, NoWakeUntil, ZeroSince int64 // AsleepUntil 0 = awake
    CupsToday, StressToday int                                       // reset at dawn
}
type Busy struct { Kind, Text, About, Phase string; StartMin, UntilMin int64; Drain float64; Taken int }
type Block struct { ID, Kind, Phase string; AtMin, Len int64 } // Run.Plan: planned build, test or sleep
```

### 3.3 Formulas
```
awake   E −= dt/60 × 1.5 × (2 in office hours) × (2 once awake ≥ 18 h); 1/h more while ≥ 10 asks are open
busy    E −= Drain × dt       an action's energy spread over its minutes; taps and checks are charged at once
asleep  E += dt/60 × 12 / (1 + C/200), up to Cap
always  C ×= 0.5^(dt/300)     caffeine half-life 5 h
Cap   = max(50, 100 − 2.5 × DebtMin/60)                the bar's end-stop
F_e = 1 + max(0, 50 − E)/35   F_c = 1 + C/400   F_n = 1.2 midnight–6 am   F_o = 1.5 startup work in office hours
M   = min(4, F_e × F_c × F_n × F_o), taken when the action starts;   S = 1 + (M − 1)/2, a time stretch of at most 2.5×
energy = (base + rate × minutes/60) × M + strain (the model's, −4..+8) + stress (content, 0..10, not × M)
overdraft  E would go below 0 → E = 0 and DebtMin += 3 × the unpaid part
slip       outcomes marked slip weigh × (1 + 2 × max(0, 30 − E)/30) before the roll (×3 at E 0)
```
**Strain** is added to the cost: positive for a hard conversation, negative to give energy back, as a warm dinner does. **Office hours** are the job's hours on weekdays, while employed or on notice.

| Kind | What | Base | Per h | Minutes | Stretched by S | Model |
|---|---|---|---|---|---|---|
| `tap` | Accept, Decline, Pick up, Decline call, Let it go | 1 | 0 | 2 | yes | no |
| `talk` | a call picked up, a visitor, a meeting, an accepted ask's work | 1 | 4 | the template's or the ask's | yes, never capped | no |
| `check` | open an app or the bank, "More" on a feed | 0.5 | 0 | the app's: SMS 1, WhatsApp 3, Bank 3, Email 5, feeds 8 | no | no |
| `read` | search, read further, contact a lead | 1 | 4 | 5 · the result's · 5 | yes | no |
| `work` | a session on a phase: Build or Test | 2 | 5 | exactly the length given | no: the output is divided by S | no |
| `move` | own words: call, meet, file, post, outreach, Reply… | 2 | 3 (`deep`: 5) | the model's fresh estimate × S, floor 10 (deep 30), capped by Give it (Reply…: 60) | yes | yes |
| `coffee` | a cup | 0 | 0 | 10 | no | no |
| `sleep` | until a chosen time | – | recovery | chosen, 20 min–12 h | no | no |

- **Buttons** show fresh minutes ("about 45 min"), and the block shows the real length once it is done. `M` is never printed. That tired work takes longer is meant to be felt.
- **Doomscroll.** Opening LinkedIn, Instagram or X, or tapping More, rolls `p = 0.15 + 0.35 × (1 − E/100)`. A hit adds `Between(10, 40)` minutes and one feed line from content.

**Checked by simulation.** The sample day in §2 is one. Two more:
- **A disciplined Saturday.** 3 h of work from 8 am, an hour's call, a cup at 2 pm, 2 h of work, dinner, then bed at 11 pm at E 39. She wakes at 99.5 (the afternoon cup cost half a point of end-stop), and the next morning's hour-long call takes 61 minutes.
- **The same day as an all-nighter, with no afternoon cup.** Cups at 10 pm, 1:15, 3:30 and 5:30 am, the boosts shrinking: 15, 13.5, 12.2, 10.9. Work 10:10–1:10, 1:25–3:25 and 3:40–5:10. That is 390 minutes of night work for 243 fresh minutes. E hits 0 in the second session, and overdraft turns the rest into debt. At 9 am E is about 0 with 164 mg of caffeine in her. The same hour-long call takes 132 minutes on borrowed energy, leaving 4.3 h of debt. After 30 idle minutes at E 0, at 11:42, she falls asleep in her chair. She wakes 8 h later at 72, under an end-stop of 77.

**Coffee never makes a decision cheaper.** It raises `M` at every level of energy. What it buys is bar: staying above 0, fewer slips, no crash. What it costs is speed and sleep. That is Raman's rule as he stated it.

### 3.4 Doing things
- **A move in own words.** The player writes the move and can attach an About (a message `t{n}` or a phase `p{n}`) and an app, for posting or messaging there. "Give it" offers 15 min, 30 min, 1 h, 2 h, 3 h, 4 h, or "As long as it takes" (8 h). `Act` records `Busy{StartMin}` and `M` along with the `acting` entry, then calls the model and tells it the fresh budget, `given / S`.
- **When the model answers,** `Apply` rolls and applies at once. The engine clamps the minutes, sets `UntilMin = max(StartMin + minutes, now)`, and spreads the energy over what remains of the move. If the model is slower than the move, the block reads "running late" until it answers. Waiting on the model costs time, not energy.
- **If the model fails,** the beat reads "The narrator didn't answer ({reason}). Nothing happened." No energy is spent, the time still passes, and the draft comes back.
- **A work session.** The player picks a phase, Build or Test, and a length: 30 min, 1 h, 2 h, 3 h or 4 h. It can start now, or at a time later today or tomorrow as a planned block, with at most 3 planned ahead. The session runs in the engine only. A planned block starts on its own at its minute if the founder is awake and free, even while the player is away. Otherwise it is marked "didn't happen". Planned sleep works the same way.
- **While busy,** the player can pick up a call, Accept, Decline, Reply… (if no model call is in flight), open an app, search, read, have a coffee, or let a paper go. Each of these pushes `UntilMin` back by its own minutes. Inside a work session or a `deep` move it also costs 10 minutes of refocus (`Taken++`). A work session still gets its full length of work. Starting a new move, a work session or sleep is refused with 409 `busy`. There is no breaking off.
- **One model call in flight per run.** A second own-words action gets 409 `thinking`, and the client keeps the draft.

### 3.5 Sleep, coffee, empty, away
- **Sleep** takes a wake time from a native time input, 20 minutes to 12 hours. The first time it is empty; after that it shows the last alarm set. It is refused while busy. "Get up" ends sleep early, and any action taken while asleep wakes the founder first. Inside `NoWakeUntil`, both are refused with 409 `asleep`.
- **Waking** after `S` minutes of sleep: if `S ≥ 180`: `need = min(600, AwakeMin/2)`, `S_eff = S / (1 + max(0, C_bed − 25)/150)`, `DebtMin = clamp(DebtMin + need − S_eff, 0, 1440)`, and `AwakeMin = 0`. A nap (`S < 180`) sets `AwakeMin = max(0, AwakeMin − 2S)`. Then `E = min(E, Cap)`. So 16 h awake and 8 h asleep settle to nothing. A cup at 10 pm costs that night about 140 minutes of credit, and the bar stops near 94 the next morning.
- **While asleep,** calls are missed and messages pile up. Visitors come back at the wake minute, and family keep their place in line. Asks keep running down to their deadlines. Waking shows "While you slept".
- **Coffee** takes 10 min: `E += 15 × 0.9^CupsToday` up to `Cap`, `C += 100`, and `CupsToday++`. It is allowed while busy.
- **Empty.** E never goes below 0; any unpaid cost becomes debt. The founder crashes after 30 idle minutes at E 0. Busy time doesn't count, and a cup in that window resets the count. They also crash at the end of any busy stretch once `AwakeMin ≥ 40 h`. A crash is a sleep of `Between(360, 600)` minutes, and they can't be woken for the first 240. The beat reads "You fall asleep in your chair." The run stays active.
- **Bedtime while away.** Take an away tick between 11 pm and 3 am, with the founder awake, free, and no planned block left that night. The founder then sleeps `clamp(need + DebtMin, 360, 720)` minutes, and the beat reads "You turn in." Being away costs the founder what went unanswered, not their health. A player who is at the screen is never put to bed.

### 3.6 Shown and hidden
| Shown | Hidden |
|---|---|
| The bar, with no number and never red, and its end-stop, which is the only trace of debt. Screen readers hear full, most, half, low or empty. | E, caffeine, `M`, `S`, hours awake, `DebtMin` |
| The portrait: eyes by energy band, and a tense or frayed face from today's stress | each stress value, `StressToday` |
| `{n} cups today` · `busy until 4:10 pm` with a burn bar · `asleep · alarm 7:00 am` | the crash timer, the bedtime rule, slip weights, the doomscroll roll |
| "about {n} min" on buttons, and the real length once done | the energy any action cost |

## 4. Interrupts and pressure

### 4.1 Data: `Run.Todos` becomes `Run.Inbox []Message`
```go
type Message struct {
    Channel string // whatsapp|email|linkedin|instagram|x|sms|call|walkin|reminder|paper
    From    string // NPC id: a person, so Reply… exists and silence is remembered
    Sender  string // a label when From is "": "HDFC Bank", "College gang", "App Review"
    Thread  string // one ask per thread; the rungs of a ladder share it
    At, DueAt, UntilMin int64 // arrived; the deadline the sender stated (0 = none); when a ring or wait ends
    Subject, Text string
    Ask     *Ask
    Grind   bool
    State   string // unread|read|answered|let_go|missed
    // hidden: Source, Template string; Rung int; Blocking bool; Vars map[string]int64; Stress int
}
type Ask struct { Question string; Accept, Decline []Outcome; WorkMin int; Meet *Meet /* at, here|there */ }
```
Old todos become `paper` messages. Public ids stay `t{index}`, and `LetGo`, `Close` and `MissedThing` are kept. `PendingEvent` gains `Msg *Message`, so rungs, the model's messages, replies and candidates all wait in the one queue that exists today.

### 4.2 Channels (content: `channels.jsonl`)
| App | Who reaches the founder there | Acting there | B2B · B2C · deep tech |
|---|---|---|---|
| WhatsApp | family, friends, agency PM, freelancer, CA, early customers, groups | Message… | 1 · 1 · 1 |
| Email | CA, procurement, invoices, bank, MCA and GST notices, the agency's formal mail | Write… | 1 · 0.5 · 0.8 |
| LinkedIn | old colleagues, recruiters, candidates, B2B replies | Post…, Message…, a job post | 0.9 · 0.3 · 0.7 |
| Instagram | users' DMs, comments, "collab?" | Post…, Message… | 0.1 · 1 · 0.2 |
| X | the startup crowd, mentions, a competitor's launch | Post… | 0.4 · 0.6 · 0.8 |
| SMS (Messages) | OTPs, debits and credits (the amount, never the balance), salary, "Payment failed" | – | all |
| Call, walk-in | anyone with the number; household, landlord, a courier with the DSC token, a colleague at the office | calling is a move | – |
| Reminder, Papers | the founder's calendar; grind and things with no sender (risks surfacing, events, plugins) | Let it go | – |

An app whose segment weight is below 0.3 stays off the phone until something arrives there. The app verbs are tools, like a keyboard, and nothing suggests what to write.

### 4.3 How each one arrives
- **Messages** land at their minute and show three things: an unread badge, a pin on the day, and a banner that names only the app and the sender. The text, subject, ask and deadline reach the client only after the app has been opened since the message arrived; that open is the check the player paid for. Opening an app reads everything in it. WhatsApp, LinkedIn, Instagram and X show the sender "seen"; email and SMS don't. Bad news costs its stress when it is read.
- **Calls.** With the player present, a call rings for 20 real seconds, converted into in-game minutes when it arrives (8 at the default scale). Pick up is `talk` for the template's talk time; Decline is a tap. A call that isn't answered, or arrives while away or asleep, is missed at once, and its thread moves to the next rung.
- **Walk-ins.** With the player present, the visitor waits in a banner for 60 real seconds (24 in-game minutes at the default scale). The choices are Accept, Decline or Reply…, and the talk time is spent whatever the answer. Unanswered, or while away: "{name} came by." It counts as ignored twice. While asleep: the visitor comes at the wake minute.
- **Meetings.** An accepted `Meet` is drawn ahead on the strip. When the time comes: `here`: the person arrives as a call or a walk-in; `there`: a banner "{what} · now" offers `Go · about {n} min`. If nobody taps it, the meeting passes and counts as ignored.
- **Reminders** come from the founder's own calendar. Every stated deadline the founder has seen, and every meeting they accepted, gets one at 9 pm the evening before and one 60 min before. So does any "remind me at 5" the founder writes (the model's `remind` op). A reminder is never made for anything unseen or hidden, and receiving one decides nothing, so it is free.

### 4.4 Asks: yes/no and open
- **Who can ask.** A yes/no question exists only with a person in `From`, and only about something already between that person and the founder: a thread either of them started, work the founder hired them for, a household matter (family, flatmate, landlord), or a meeting. The validator rejects a model ask in three cases: the sender is neither someone the founder has exchanged with nor someone this very action reached out to; a branch is missing; or content doesn't allow that channel for the sender's relation. A content template carrying an ask needs a gate on either state the founder created (a vendor hired, a lead contacted, a document applied for, the job, users) or a household relation. So "Shall I register your Pvt Ltd? ₹6,999" can only come from a CA the founder went to.
- **Accept and Decline** make no model call. Each is a tap, or the ask's `WorkMin` spent as `talk`, and then the button says "about 45 min". The engine rolls the branch and applies its deltas as `Source{engine}`. The person's reply arrives later as a message with no ask: after `Between(5, 60)` minutes for a template, or after the sender's `reply_min` for a model message. Accepting a payment with too little in the bank changes nothing. An SMS says "Payment failed: insufficient balance", and the ask stays open.
- **Reply…** is an own-words move about that message. The model may settle the ask (`settle: accept|decline`), in which case the engine rolls that branch. Otherwise the ask stays open. Replying resets its ignore clock but never a stated deadline. The model schedules the person's answer as a message that arrives no sooner than their `reply_min`. Nothing appears in the thread instantly.
- **Open messages.** A person's message without an ask offers only Reply…. A labelled sender offers nothing, and papers offer Let it go.

### 4.5 Silence escalates (the engine runs the ladders, content writes them)
- **Expiry.** A message expires at `DueAt`, or else at the template's `ignore_after` (default 24 h, never shown). On expiry, in order: (1) `State` becomes `missed`, and a `MissedThing` is recorded. (2) The template's `on_expire` branch rolls, so the default still lands. (3) The rung's `on_ignore` applies. (4) The next rung is scheduled after its `after_min`, halved if the message was seen.
- **Closing.** Accept or Decline on any rung closes the thread, and so does the narrator settling it. After the last rung the thread closes with that rung's `on_ignore`. Engine-only ops are idempotent, so a vendor who is already paused stays paused.
- **Ladders** (content): **Family:** WhatsApp, then a call (+1 d), then a walk-in (+2 d), each costing −0.1 disposition. Below −0.5, templates gated on disposition turn sharper: the same conversation, sharper each time. **Vendor payment:** email, then a WhatsApp "gentle reminder" (+2 d), then a call (+1 d), then "work on hold" with the vendor paused (+2 d), then a final notice (+7 d). After that the vendor leaves, with a hidden "handover without docs" issue. **Customer:** WhatsApp, then an email "any update?" (+2 d), then silence and one user fewer. **Manager:** startup work in office hours is noticed with p 0.05 per hour, which brings a call and then an email from HR. **Bank KYC:** an SMS and an email, then "frozen on {date}", then a frozen account where payments fail until a branch visit.
- **Hours.** People send only in their `active` hours (archetype, default 7 to 22). A rung that would fall outside them moves to the next start. Labelled senders (the bank, OTPs, the apps' own notifications) arrive at any hour.

### 4.6 Cadence
- **Heat** flips at dawn: calm to storm with p 0.15, storm to calm with p 0.35. That makes storms about 3 days long and calm spells about 6.
- **The day's deal.** At dawn the engine deals `Between(4, 7)` ambient templates on a calm day and `Between(10, 16)` in a storm. Templates are drawn by weight from those whose gates pass: segment, technical, builder, job, has users, has a person of a given relation, from day N on, and disposition below a value. Each is timed inside its sender's active hours. When both a call and a walk-in are eligible, at least one of each is dealt, by swapping the last draws.
- **Dates.** On the 1st: the salary SMS while employed or on notice, the declared obligations as debit SMS (replacing the every-30-days month-end), and the team's salaries. Once a GSTIN exists, the CA's WhatsApp asks for GSTR-1 data by the 11th and GSTR-3B by the 20th. The engine charges ₹50 for each day late (₹20 for a nil return).
- **Follow-ups are never capped:** rungs, vendor schedules, replies and the model's messages. The pressure is whatever is left open. A calm weekday reads as 8–12 things and a storm day as 15–25.

## 5. The product and the two paths

### 5.1 Outline to phases
- **The outline.** The new-run form asks, after the idea: "What does it do? In your own words." It also asks technical or not (`Player.Technical`, as it does today). One start call classifies the segment and splits the outline into 3–6 phases, guided by the nearest `phases.jsonl` template (BM25). If the model fails, or the fake model is in use, the nearest template is used as written.
- **Sizes.** The engine rolls each phase's estimate in hours of a competent developer from the template, and clamps it to 8–80 h per phase and 60–300 h in total. It also rolls a hidden true size: the estimate × an overrun drawn from {0.8, 1, 1.3, 1.7, 2.5}, weighted {10, 30, 30, 20, 10}, which averages ×1.36.
- **Revising** the plan (rename, reorder, drop, or add a phase, which rolls 10–40 h) costs 10 min and makes no model call.
- **The timeline.** The Phases sheet has one lane per phase: when it started, done hours or the vendor's claim, and when it shipped. A vendor's promised date is drawn ahead once they have given one. The storyline's week and run zooms show the same lanes under the day strips.

### 5.2 Building it yourself
- **Building.** Build `p{n}` adds `minutes/S/60 × skill` hours to the phase. Skill is 1.0 for a technical founder. A non-technical founder starts at 0.25 and gains 0.05 for every 10 clock hours spent in build or test sessions and demo reviews, up to 0.6. A deep own-words move with `work_on: p{n}` counts the same way.
- **Bugs.** Each fresh hour built rolls a known bug (p 0.03) and a hidden issue (p 0.02), both ×1.5 when `M > 1.5`.
- **Testing.** Test `p{n}` reveals each hidden issue with p 0.3 per fresh hour for a technical founder, and 0.1 otherwise. It works on a vendor's phase too, as a way to check their work.
- **Shipping** is the founder's call, in their own words (`phase_ship`), finished or not. Shipping short of the true size adds a hidden "half-built" issue. A payments phase can't ship until gateway approval is in the folder.
- **What shows.** A technical founder sees done hours out of the estimate. Nobody sees the true size, and "done" is never flagged.
- **After launch,** once the product is live with users, each hidden issue sends a symptom, never its cause, as a user's DM or email, with p 0.1 a day.
- **How long, counting overrun,** for a 120 h estimate (163 h true on average, 300 at worst): employed, about 3 evening hours on weekdays and 6 on weekend days (about 3.7 fresh hours a day): 32 days to reach the estimate, 44 on average, up to 81. Full-time, about 6.5 h a day: 18, 25 and 46 days.

### 5.3 Hiring it done (archetypes gain a `vendor` block)
- **Engaging a vendor.** The founder asks a known person, or a lead they contacted, for a quote in their own words. The model proposes `quote_request {npc, phases}`. One to three days later the engine sends the quote as that person's ask: "Shall we start? 30% advance, ₹{amount}". The amount is `rate × the phases' estimates × Between(0.9, 1.3)`. Several quotes can be open at once. They are all polite, and they all say yes. Accept pays the advance (`vendor_hire`) and sets the phases' owner, and the vendor starts at the next dawn.

| Kind | ₹ per hour | Hours a day | Reliability | Optimism | Hidden issues per hour | Money | What they send |
|---|---|---|---|---|---|---|---|
| agency | 1,500–3,000 | 6–10 | 0.75 | 1.3 | 0.03 | 30% advance, then an invoice with each demo | weekly status call, need-inputs (blocking), paid change requests, delay notices |
| freelancer | 600–1,500 | 3–6 | 0.55 | 1.5 | 0.05 | a weekly invoice on claimed hours | WhatsApp only; vanishes with p 0.06 a week and comes back after 3–10 days with p 0.5 |
| own team | ₹40k–1.2L a month | 4–7, half for the first 14 days | 0.85 | 1.1 | 0.025 | salary on the 1st | a daily standup ask; if ignored, the next day runs 20% slower |

- **Progress.** Each dawn, if a reliability roll succeeds, the vendor adds `rand(hours a day)` true hours. They add nothing while paused or while any blocking ask from them is open.
- **The claim.** The vendor reports `min(100, done × optimism / estimate)`% in their messages. A non-technical founder sees only that claim; a technical one also sees done hours, because they can read the code.
- **Demo and invoice.** When the claim reaches 100%, the demo invite ("Demo Fri 7 pm at our office?") and the phase's invoice arrive together, in separate threads. For an agency that happens at about 77% of the estimate, and less of the truth. Reviewing the demo is 60–120 min of `talk`. It reveals the known bugs, plus each hidden issue with p 0.6 for a technical founder or 0.2 otherwise. Fixes are asked for in the founder's own words.
- **Hiring your own team.** (1) A LinkedIn job post is a move. (2) Candidates message over 1–10 days, more of them when the offer beats the band in content. (3) "Interview Thursday 4 pm?" arrives as a yes/no. The interview is a 45-min call that leaves a noisy impression; quality (0.3–1.0) stays hidden. (4) The offer is made in the founder's own words, and acceptance grows likelier with pay. (5) A notice period of 30–90 days follows, with p 0.2 that the candidate backs out.
- **How long, for 120 h:** an agency takes 16–50 days of work, a freelancer 40–120, plus waits on blocking asks and vanishings. An own team spends 30–90 days on hiring and notice first. A technical founder can hire, and a non-technical one can build: only skill and what they can see differ.

### 5.4 Marketing
- **Followers** are visible, the way the apps show them: LinkedIn starts at 300 if employed (100 otherwise), Instagram at 150 and X at 40.
- **A post** is an own-words move made in an app. The model proposes outcomes with a `resonance` from {0.3, 1, 3, 15}, and the engine rolls one. `reach = (20 + 0.1 × followers) × resonance`. Replies are reach × 1–3% and arrive in that app over 1–72 h. Some are yes/no ("Is there a beta? Can I try?"), where Accept adds a user if the product is live, or a waitlist signup if not. Followers grow by reach × 2%.
- **Outreach** ("Message…" sent to many) is a move. The model proposes `reach {channel, n, warmth}` from the player's words. Replies come at a rate content sets for that segment, app and warmth: cold LinkedIn B2B 5%, a warm intro 35%, cold Instagram 2%.
- **A landing page** is a 4–8 h mini-phase. The waitlist is a metric: seeing it takes a look unless it is pinned.

### 5.5 The boring parts
- **Marked, not judged.** Grind templates carry `grind: true` and arrive as papers that look like forms (typed, with a stamp box and the office's name), not as a person's message. They land on the Papers tray and in the app they came through. Each shows its real work on its face: "Bank statements for the CA · by the 5th · about 45 min".
- **The founder's grind:** statements for the CA, the invoice procurement needs before it pays, bank KYC, full and final settlement during notice, GST returns.
- **The builder's grind:** after a phase ships, deploying it (a paper, 1–3 h); for a B2C app, app store review: submit, and App Review answers in 1–7 days, sometimes with a rejection and its reason; domain and hosting renewals; users' symptom reports piling up for triage.
- **Every one is a decision.** Do it yourself, at a cost in time and energy. Pay someone: a person the founder already works with may ask, such as the CA's "Shall I file your GST every month? ₹1,500". Or let it slide, and its ladder runs.
- **Neglect** brings ladders, paused vendors, held payments, a frozen account and late fees. Nothing completes itself.

### 5.6 Search: a hint, not the answer
- **Where results come from.** Search is engine plus content, with no model call. It runs `kb/index.go` (aliases, BM25, one hop of links) over facts, friction, scenes (shown only as forum threads), `hints.jsonl` and `leads.jsonl`. Risks and archetypes are never searched.
- **Cost and order.** A query costs 5 min and returns six results in `score × (1 + 0.3 × noise)` order, with noise from the run's RNG. There are no stars, no ratings and no "best".

| Kind | From | Snippet (free) | Read further |
|---|---|---|---|
| article | a fact whose source isn't `.gov.in` | kind · where · `as_of`, then the claim's first 14 words, with numbers shown as their low end ("from ₹1,000 …") | 15 min: the first sentence and the full range, never the whole claim |
| govt page | a fact with a `.gov.in` source | the same | 30 min ("the FAQ PDF"): the first sentence and the full range; always accurate, often about the neighbouring rule |
| forum thread | friction, or a scene's `situation` | the opening post, 100 characters | 10 min: one reply ("took me 3–14 days", or one of the scene's delayed consequences told as someone's story). It ends unresolved |
| post, blog, video | a hint | the authored snippet | the hint's cost: its `more`, still partial |
| listing | a lead | "{title} · {line}" | Contact · 5 min: a person made from the archetype. The first message is sent and the reply comes later |

- **What search never gives.** Whole claims, fees in full, decisions and comparisons come only from people (the CA, the agency) or from trying. Results older than 18 months show their date first.
- **Wrong results.** Hints carry a hidden `truth`: accurate, partial, outdated or wrong. All four render the same, with the same JSON keys. A wrong hint about an imaginary wall is how the wall gets planted. Reading never changes the founder's known risks.
- **Rabbit holes, memory, ids.** Every read lists 2–3 related results. `Run.Read` goes to the narrator (§12). Result ids are `r{n}` into the last search, never kb ids.
- **Lint.** `validate` rejects "should", "recommend", "best", "better", "cheaper", "avoid", "make sure", "don't forget", "you must" and "you need to" in any text search can show (fact claims, friction, scene situations, hints, leads) and in `lines.jsonl`. Records that trip it are reworded in the same commit. People's message templates are exempt, because people nag, but §4.4 binds them.

## 6. The founder's sheet
- **Body:** the portrait, the bar with its end-stop, cups today, busy or asleep (§3.6).
- **Job:** `Employed · office 10–7` (weekdays, set at the start), `On notice · last day 14 Nov`, or `Resigned`. Salary lands by SMS on the 1st. The founder resigns in their own words: the narrator proposes `job_set notice`, and the engine sets the last day (60 days unless the new-run form said otherwise). The last day is drawn ahead on the strip. The family's job-talk ladder starts at the resignation, and again at the first month without a salary.
- **Documents** (if kept, §15): a folder that starts with PAN, Aadhaar and address proof. DSC, DIN, incorporation certificate, GSTIN, current account, Udyam, trademark, domain and gateway approval appear once applied for. Shown: each document's state (applied, issued or rejected), its dates, and any rejection reason. Hidden: flaws, such as PAN and Aadhaar names that differ (p 0.15) or address proof in the landlord's name (p 0.3), and the date a document will be ready. The narrator proposes `doc_apply`, and the engine checks what the document requires and whether a flaw bites. Either a query arrives from the office (a surprise document, a name mismatch), or the email announcing the issue does, on a date rolled from the document's range plus friction. Gates: SPICe+ needs a DSC and a DIN; a B2B invoice needs a current account, and procurement needs a GSTIN; a payments phase needs gateway approval.
- **Money:** the Bank app, a 3-minute check unless money is pinned. It shows the balance, money in and out over the last 30 days, and, when out exceeds in, "At that rate, about {n} months". That is runway as arithmetic, not advice. SMS show amounts, never the balance.
- **The ledger (Papers, Please).** At dawn, the day just gone gets a card: hours slept, work by phase, money in and out (amounts the SMS already showed), who the founder saw, and what they missed that they could have seen (missed calls, expired asks). No score, and no totals across days.
- **People (Suzerain's dossier):** Faces come from a seeded hash of the id: face shape, six skin tones, hair, glasses, beard, bindi, age lines, plus an archetype's `look`. Each person shows name, relation, what the player said about them, what they have asked, and the thread's ledger. Disposition is never shown.
- **Followers and waitlist,** as in §5.4.

## 7. The screen

### 7.1 Shared by every direction
- **HUD:** the day, weekday and time, and Pause. The portrait, the bar and cups. Busy or asleep.
- **The day and the storyline.** Today's hours show where time went, with pins where things arrived, and ahead of now what is known to be coming: accepted meetings, deadlines the founder has seen, the last day at the office, a vendor's promised date, the 1st, GST dates. Past days thin into the storyline. It carries chapter marks set after the fact when the engine's `chapterFor` changes (Ideation, Building, Zero to one), and job marks (Resigned, Last day). All three directions carry this: as the calendar wall in A, and as the ledger rail in B.
- **Apps: no chat.** Each app is our glyph with its name and an unread badge. An opened app is a list of threads, each with a face, the name, its latest line, and a due chip plus a draining ring once a seen deadline is near. A thread opens as a card: the latest message in full, set like a letter, its buttons, and below it the thread's ledger, one line per exchange ("Thu 8:35 · You replied: 'after I see the demo'"), showing the last three. There are no bubbles, no text field and no typing dots. Reply…, Post… and Message… all open the one own-words sheet.
- **Also on every screen:** banners for a ringing call and for a visitor at the door, with rings that drain in real seconds; the Papers tray (grind, and things with no sender, yellowing with age); Work (a phase, Build or Test, a length, Now or At); and the sheets Phases, People, Documents, Bank, Search, with plugin tools as apps. The own-words sheet (In your own words · About · Give it · Go) opens from Reply…, Post…, Message… or the day; there is no always-open input.
- **App glyphs** are our own, never logos. Channel tokens: `--wa #2f7a55`, `--in #2c5b8c`, `--ig #9c3f6c`, `--x var(--ink)`, `--mail #8a6a12`, `--call var(--accent)`, each lighter in dark mode.
- **The references:** Citizen Sleeper: energy as the resource that shrinks with the founder's condition, a die mark on any stamp the engine rolled (odds are never shown), portraits, and rings as progress clocks. Cultist Simulator: draining rings, papers that yellow, and expired things that turn over. Papers, Please: forms, the folder, and the ledger at dawn. Pentiment: the strip as time spent, with typography as the art. Suzerain: people who each want something, whose consequences land later, and the dossier. 80 Days: the days ahead read as an itinerary.

### 7.2 Three directions (Raman picks)
**A. The Desk (Papers, Please).** A desk under a window. Every interrupt is an object on it.
```
│ Day 12 · Thu 2:40 pm                        Pause │
│ [window: light by hour] [calendar wall = storyline + days ahead] [door: knock knock]
│ [whiteboard: Login ███▌ Orders ▌ Payments]        │  phases as lanes
│ [laptop: mail · search · pad]  papers ▤▤▤ (forms) │  pad = the own-words sheet
│ mug ×1   lamp = sleep   folder = docs             │
│ (face) ▬▬▬▬▭   phone WA 3 · in 1 · X 5  (((       │  the phone buzzes across the desk
│ tape: 2:12 pm Ravi says he will "see"             │  today's stamps on receipt tape
```
**For:** it reads as a game at once, and the pressure is literal: the pile gets taller and the phone walks across the desk. **Against:** it is cramped at 360 px, the phone must open apps as lists and letters (§7.1), not chat, and the timeline is pushed to the wall. **Build:** about 10–12 UI days, as SVG with HTML buttons.

**B. The Table of Cards (Cultist Simulator).** Every message, call, visitor, paper, phase and lead is a card with a draining ring. The verbs sit in a row.
```
│ Day 12 · Thu 2:40 pm ━━━━━━━╸──             Pause │
│ [you ▬▬▬▭] [WORK] [COFFEE ×1] [SLEEP] [SEARCH]    │  drop a card on a verb, or tap then tap
│ ┌WA · Amma ──◕┐ ┌CALL · Ravi ◔┐ ┌MAIL ×4┐         │  ring = time left
│ │"Coming for  │ │ Pick up     │ └───────┘         │
│ │ Sunday?"    │ └─────────────┘  ┌PHASE Orders ▓▓░┐
│ ledger rail: D9 ▤ D10 ▤ D11 ▤ · ahead: Fri demo ◇ │  expired cards turn over into Gone ▤
```
**For:** the strongest pressure, and neglect visibly rots. **Against:** the weakest timeline, drag is fiddly, and a phone gets cramped past about 8 cards. **Build:** about 8–10 UI days.

**C. The Day Strip (Citizen Sleeper and Pentiment).** The day is an inked strip of hours with a burning now-line. The player places work on it, and the world drops pins onto it. Past days stack above it as thinner strips: the storyline.
```
│ (face) ▬▬▬▭▭ cups 1         Thu · Day 12 · 9:10 pm   Pause │
│ ── Building ───────── D9 ▁▂▁  D10 ▁▃▂  D11 ▂▁▃ (thin)       │  chapter mark, set after the fact
│ 06 ┆▒▒ slept 6 h ▒▒                                         │
│ 07 ┆█ "sketch the checkout screens" 1 h ▣ Three screens…    │  her words, then the stamp
│ 10 ┆░░ office ░░░░░░░░ ◆WA ◆in ◆call missed                  │  pins where things arrived
│ 21 ┼━━━━━━━━ now ━━ ▓▓ Test Sign-in · 2 h ▓▓                │  a work block burning
│ Fri ┆ 7 pm ◇ Demo at Pixelcraft   Sat ┆ 6 pm ◇ Invoice #3 due │  what she knows is ahead
│ door: Papa ◔                              call Rohan (((    │  banners with draining rings
│ WA 3 · Mail 2 · in 1 · IG 1 · X · Search · Bank ····        │
│ Work · Papers 4 · Phases · People · Docs                    │
```
**For:** it is the only direction where the timeline, and choosing when and for how long, are the interface itself. Neglect shows as gaps and unopened pins, and vertical time suits a phone. It is the cheapest (about 6–8 UI days) and the most accessible, since the strip is also an `<ol>` in time order. **Against:** it can read as a calendar app unless the ink, the portrait and the stamps carry it.

**Recommendation: C,** with A's knock and buzzing call as physical banners and B's draining ring on every ask with a deadline. **Raman picks.** Nothing in §3–§6 depends on which direction wins, and none of them uses three.js.

## 8. Copy rules and key strings
1. Never tell the player what to do: no example actions, and none of "try", "you should", "consider" or "don't forget". The only questions on screen come from people in the world.
2. A control names only its own effect.
3. No judging words and no red: no "urgent", "overdue", "risky" or "warning", no exclamation marks, and no emoji in UI copy. People's own messages may use them, and app strings stay the apps' own ("Missed call").
4. Facts, not nudges. A deadline shows only when the sender stated it and the founder has read it. Nothing counts hidden things.
5. The player's words appear verbatim.
6. Energy is never a number, and nothing says why something took longer.

| Where | Strings |
|---|---|
| HUD | `Day {n} · {Thu} · {9:10 pm}` · `Pause` / `Resume` · `Paused · Day {n}, {time}` |
| Body | `Energy` (screen reader: `full`, `most`, `half`, `low`, `empty`) · `{n} cups today` · `busy until {time}` · `running late` · `asleep · alarm {time}` · `Coffee` · `Sleep` · `Wake at` · `Get up` |
| Doing | `In your own words` · `About` · `Give it` · `15 min` … `4 h` · `As long as it takes` · `Go` · `Work` · `Build` · `Test` · `Now` · `At` · `didn't happen` |
| People | `Accept · about {n} min` · `Decline` · `Reply…` · `due {Sat 6 pm}` · `{name} calling` · `Pick up` · `Missed call` · `{name} is at the door` · `{name} came by.` · `Go · about {n} min` · `Seen` |
| Apps | `WhatsApp` · `Email` · `LinkedIn` · `Instagram` · `X` · `Messages` · `Bank` · `Post…` · `Message…` · `Write…` · `More` · `Payment failed: insufficient balance` |
| Papers | `Papers` · `Let it go` · `by {the 5th}` |
| Search | `Search` · `{kind} · {where} · {as_of}` · `Read further · {n} min` · `Contact · 5 min` · `Related` |
| Product | `{phase} · about {n} h` · `{done} of {n} h` · `{vendor} says {p}%` · `Shipped` |
| Sheet | `Employed · office 10–7` · `On notice · last day {date}` · `Resigned` · `Applied {date}` · `Issued {date}` · `Rejected: {reason}` · `At that rate, about {n} months` |
| Beats | `You turn in.` · `You fall asleep in your chair.` · `While you were away` · `While you slept` · `More days went by than anyone counted.` · `The narrator didn't answer ({reason}). Nothing happened.` |

## 9. Rule changes
**CLAUDE.md rule 1**, which also replaces SPEC §1.1 in spirit:
> 1. The game never tells the player what to do. No prompts to incorporate, no "you should", no suggested actions, no ranking of options; search returns information and leads, never advice. One carve-out: a person in the world may ask the founder a yes/no question in their own voice about something already between them ("Can you release ₹40,000?"), answered with Accept, Decline or Reply…; the game itself never asks. The narrator prompt enforces this; UI copy, the validator and the content lint must too.

**CLAUDE.md rule 4**, which also replaces SPEC §1.4's "Every day has limited slots" with "Every day has limited hours and energy":
> 4. Time and energy are currencies. The day is continuous: every action costs in-game minutes and energy; tiredness, night and caffeine make both dearer, and only sleep recovers fully. The clock runs in real time (default 1 day = 1 real hour) and while the player is away (faked on return, capped at 60 days) unless they paused, and the world does not wait for a move to finish.

**DECISIONS.md entries**, added as each piece is built: watches and slots are dropped; the world no longer holds during a move; a move applies when the model answers, and the founder is then busy, with no breaking off; work sessions run in the engine only and can be planned; the bedtime rule applies when away, and presence is inferred from polls; the day still turns at 6 am; the ask carve-out and its "already between them" rule; one model call in flight per run; runs follow the calendar from their start date; search runs in the engine only, never gives the whole answer, and may be wrong; tolerance is replaced by a daily cup falloff, and caffeine at bedtime reduces the night's credit.

CLAUDE.md known gap 1 is replaced by a pointer to this document.

## 10. Engine changes
- **Add.** On `Run`: `StartDate`, `AnchorMin`, `CurrentMin`, `Body`, `Busy *Busy`, `Plan []Block`, `Inbox` (was `Todos`), `Product{Outline, Phases, Live, Skill, SkillHours}` (replaces `World.Build`), `Docs map[string]Doc` (if kept), `Job{Status, From, To, LastDay}`, `Followers`, `Heat`, `Read`, and `LastSearch` (hidden kb refs). `NPC` gains `Archetype` and vendor state (rate, paused, left). `Phase{Name, What, EstH, TrueH, DoneH, ClaimPct, Owner, Status /*todo|building|demo|shipped*/, Bugs, Hidden, NeedsDocs, PromisedMin}`. `TrueH` and `Hidden` are hidden. `Status` never reads the true size: `demo` comes only from a vendor's claim, and `shipped` only from the founder. One `Tuning` struct holds every constant (`// ponytail: code constants; a data file if hot tuning is ever needed`).
- **Change.** `PendingEvent.DueDay/DueWatch` becomes `DueMin`. For `in_days` it is drawn inside the sender's active hours. It gains `Msg`. `LogEntry.Watch/Cost` becomes `AtMin/Minutes`, and `Kind` becomes `move|work|reply|answer|look|arrival|ledger|chapter|system`. `Rolled` drives the die mark. `resolveWatch` becomes `tick(t)`, and `CatchUp` walks ticks. `dawn()` adds heat, the deal, vendors, the resets, the 1st and the ledger. `Look(w)` becomes opening `bank`. The proposal: `SlotCost` is replaced by `Kind`, `Minutes`, `Strain` and `WorkOn`. `Outcome` gains `Slip` and `Resonance`. The proposal gains `Messages`, `Settle`, `Reach` and `Remind`. A plugin sending any of these is rejected.
- **Ops.** The model may propose `doc_apply`, `job_set`, `phase_ship`, `todo_close`, `quote_request` and `remind`. Engine-only: `vendor_hire`, `vendor_pause`, `vendor_unpause`, `vendor_leave`, `doc_issue`, `account_frozen`, and `Delta.Var`, which binds a template variable at spawn. If documents are kept, `gstin` becomes `doc_issue gstin`, and the incorporation certificate's issue applies `entity_incorp`.
- **Delete.** `SlotsPerDay`, `SlotsLeft`, `CurrentWatch`, `NextFreeWatch`, `StartWatch`, `WatchAt`, `ErrNoFreeWatch`, `watchNames`/`watchHours`, `Result.SlotCost/DayEnded`, `Acting.Watch/Budget/EndsAtMs/Day`, the `inFlight` catch-up guard, `resolveAct`'s day guard, and `World.Build`.
- **Game service.** The one lock stays. `acting` tracks only the in-flight model call. `seen` is kept beside it. A restart loses an in-flight call with no energy spent, as today. New methods: `Work`, `Plan`, `Answer`, `Reply`, `Open`, `Coffee`, `Sleep`, `Wake`, `Search`, `Read`, `Contact`, `Phases`.
- **Old runs** (dev data only): `CurrentMin = CurrentDay×1440 + 360×(CurrentWatch+1)` and `AnchorMin = AnchorDay×1440`. A fresh `Body` at E 80. `Todos` become `paper` messages. `StartDate` is the date of `StartedAt`. `Job` is `employed` with office 10 to 7.
- **Plugins** see arrived messages, without the text of unread ones. They may add papers, pending events, NPCs and namespaced metrics, but never a person's message, an ask, time or energy. `TurnPayload.SlotCost` becomes `Minutes`; update PLUGIN_PROTOCOL.md.

## 11. Content
Every record carries `provenance`. Rates, reply percentages and ranges start as `estimated`, and templates as `invented`. Names are invented, never a real firm.

| File | Shape (abridged) |
|---|---|
| `common/channels.jsonl` | `{"id":"linkedin","label":"LinkedIn","weights":{"b2b_saas":0.9,"b2c":0.3,"deep_tech":0.7},"open_min":8,"feed":true,"relations":["recruiter","colleague","candidate","customer"]}` |
| `common/messages.jsonl` | `{"id":"agency.milestone_invoice","role":"agency_pm","channel":"email","gates":{"builder":"vendor","vendor_claim":100},"weight":1,"subject":"Invoice #{n}: {phase}","text":"PFA invoice for ₹{amount}. Kindly process by {due}.","question":"Can you release ₹{amount}?","due":{"days":2,"at":"18:00"},"blocking":true,"work_min":5,"stress":2,"grind":false,"accept":[{"weight":1,"text":"Received, thanks 🙏","deltas":[{"op":"money_add","var":"-amount"},{"op":"vendor_unpause"}]}],"decline":[{"weight":0.6,"text":"Ok sir, we will hold the next sprint.","deltas":[{"op":"vendor_pause"}]},{"weight":0.4,"text":"Noted."}],"on_expire":"decline","ignore_after":1440,"ladder":"vendor_payment"}` |
| `common/ladders.jsonl` | `{"id":"vendor_payment","rungs":[{"after_min":2880,"channel":"whatsapp","text":"Hi {you}, gentle reminder on invoice #{n}","on_ignore":[{"op":"npc_disposition","percent":-0.1}]},{"after_min":1440,"channel":"call","talk_min":10},…]}` |
| `common/lines.jsonl` | `{"id":"line.test.1","kind":"test","text":"You click through {phase} until the bugs feel familiar."}`. Kinds: `feed:{app}`, `build`, `test`, `sleep`. |
| `<segment>/phases.jsonl` | `{"id":"b2c.marketplace","match":["orders","sellers","checkout"],"phases":[{"name":"Sign-in","hours":[12,25]},{"name":"Payments","hours":[10,30],"needs_docs":["gateway_approval"]}]}` |
| `common/archetypes.jsonl` | gains `"active":[7,22]`, `"reply_min":[20,240]`, `"ladder":"family"`, `"look":"…"`, `"vendor":{"kind":"agency","rate_inr_per_h":[1500,3000],"h_per_day":[6,10],"reliability":0.75,"optimism":1.3,"hidden_per_h":0.03,"advance_pct":30}` |
| `common/hints.jsonl` | `{"id":"hint.pg_company_forum","kind":"forum","title":"Razorpay without a company??","snippet":"tried last year, they asked for a COI and I gave up…","more":"…one reply says PAN worked, another says stuck in review.","truth":"wrong","about":["pg_needs_company"],"links":["lead.ca_koramangala"],"as_of":"2023-04","cost_min":10}` |
| `common/leads.jsonl` | `{"id":"lead.ca_koramangala","archetype":"ca_incorporator","title":"CA firm, Koramangala","line":"Pvt Ltd registration from ₹6,999*","channel":"whatsapp","first":"ca.first_reply"}` |
| `common/docs.jsonl` (if kept) | `{"id":"gstin","label":"GST registration certificate","requires":["pan","aadhaar","address_proof"],"process":"gst_registration","days":[3,21],"checks_name":true,"provenance":"real","sources":[…]}` |
| risks, friction, scenes | gain an optional `stress` (0–10, default 3). A risk's worst case costs `stress`, its best case half. |

`validate` gains these checks: the lint (§5.6); a `question` needs both `accept` and `decline`; an ask template needs a founder-state gate or a household relation; the channel must be allowed for the role's relation; and every ladder, lead, line and gate a record references must exist.

## 12. Narrator changes
- **Input.** These lines go before the final `Founder's action:` line, which the fake model relies on: `TIME: Thursday, day 12, 8:35 am. The founder gives this at most 60 min ≈ 60 fresh minutes of work.` `BODY: steady (energy 81/100), awake 2 h, no cups, short on sleep, tense.` The bands are fresh (70+), steady (45–69), tired (20–44), exhausted (1–19) and empty (0). `JOB`, `PRODUCT` and `DOCS`: what the founder sees, plus the truth for the narrator's eyes only (true sizes, hidden issues, flaws). `OPEN THREADS`, one line each, for example: `t14 email from Rohan (agency_pm, Pixelcraft) 8:20 am, read: "…" ASKS "Can you release ₹40,000?" due Sat 6 pm`. `TAKING UP` follows when the move has an About. `FOUNDER HAS READ (truth for your eyes; let wrong beliefs stand until tested)`: the top 5 by BM25 against the action, plus every `wrong` item read in the last 14 days, each at the depth read. `RECENT MOVES` now carries clock times.
- **Output.** `slot_cost` goes. New fields: `kind` (`move` or `deep`), `minutes` (fresh), `strain`, and `work_on`; `outcomes[].slip` and `outcomes[].resonance`; `settle: {id, as}`, `reach: {channel, n, warmth}`, and `remind: {at_min, text}`; `messages: [{from, channel, in_min, subject, text, question, accept, decline, due, blocking, work_min}]`, at most 3; the ops in §10.
- **System prompt.** The time rule replaces the watch rule. New rules: voice tiredness through the body (rereading a line, a typo, a short temper with Papa), never with numbers; never advise sleep, rest or coffee; questions come only from people, about what is already between them and the founder, and always carry both answers; a person's answer comes later as a message, never in the same breath; `slip` marks the founder's own mistake; write a reminder only when the founder asked for one; prose stays under 90 words.
- **Start call.** One call classifies the segment and splits the outline into phases. If it fails, the segment defaults and the nearest template is used.
- **Fake model.** It emits `kind`, `minutes`, a headline, and one message from a known NPC with a question and both branches, so tests can drive it.

## 13. JSON API changes
**GET `/api/run/{id}`** keeps its fields except `next_free_watch`, and `acting` becomes `busy`. It records `seen`. It adds:
```json
"clock": {"now_ms":0,"next_day_at_ms":0,"time_scale_ms":3600000,"paused":false,"minute":17565,"date":"2026-10-01"},
"body": {"bar":55,"stop":95,"band":"half","look":"tired","mood":"tense","cups":1,"asleep_until":null},
"busy": {"kind":"work","text":"Test Sign-in","until_min":0,"late":false,"error":""}, "plan": [{"id":"b1","kind":"build","phase":"p2","at_min":0,"len":120}],
"apps": [{"channel":"whatsapp","label":"WhatsApp","unread":3}],
"inbox": [{"id":"t14","channel":"email","from":"Rohan","relation":"agency","face":"a3f1","at":0,"state":"read","thread":"h3",
           "subject":"…","text":"…","grind":false,"ask":{"question":"…","work_min":5,"due_at":0},"until_min":0,"ledger":["…"]}],
"ahead": [{"at_min":0,"what":"Demo at Pixelcraft","kind":"meeting"}], "chapters": [{"day":3,"name":"Building"}],
"phases": [{"id":"p1","name":"Sign-in","est_h":18,"done_h":null,"claim_pct":100,"owner":"Pixelcraft","status":"demo"}],
"job": {"status":"employed","office":[600,1140],"last_day":null}, "docs": [{"key":"pan","state":"issued","at":0}],
"followers": {"linkedin":300}, "beats": [{"n":41,"at_min":0,"minutes":120,"kind":"work","headline":"…","rolled":true}]
```
- **Left out:** the `text`, `subject`, `ask` and `due` of messages whose app hasn't been opened since they arrived; a call's text before it is picked up; `done_h` on a vendor's phase when the founder is non-technical; and any deadline in `ahead` that the founder hasn't read.
- **Rounding.** `bar` and `stop` are rounded to 5: exactly what the bar draws, and nothing finer.
- **Never carried:** `M`, awake hours, debt, stress, rungs, `Blocking`, templates, truths, heat, true sizes, flaws, messages not yet arrived, disposition.

| POST route | Body | Notes |
|---|---|---|
| `act` | `{text, about?, channel?, minutes}` | 202. `minutes` 0 means "as long as it takes". 409 `busy`, `thinking`, `asleep`, paused, ended |
| `work` | `{phase, mode: build\|test, minutes, at_min?}` | 200. With `at_min` it plans a block, at most 3. 409 `busy` when it would start now |
| `unplan` | `{id}` | 200 |
| `reply` | `{id, text}` | 202. Allowed while busy. 409 `thinking` |
| `answer` | `{id, choice: accept\|decline\|pickup\|go\|let_go}` | 200. 409 if the call stopped ringing or the ask is closed |
| `open` | `{channel, more?}` | 200. Includes `bank` (replaces `balance`) |
| `coffee` | | 200. Allowed while busy. 409 `asleep` |
| `sleep` | `{until_min, at_min?}` | 409 `busy`; with `at_min` it plans sleep |
| `wake` | | 409 inside the crash window |
| `search {q}` · `read {id}` · `contact {id}` | | 200 plus `results` or `page`: `{kind, where, as_of, title, text, cost_min, links}` |
| `phases` | `{ops:[{op:rename\|move\|drop\|add, id, name, to}]}` | 10 min |
| `pin` · `pause` · `resume` · `tool` · `exit` | unchanged | `todo` is replaced by `answer … let_go` |

## 14. Build order
Every milestone is playable, and `go test ./...` passes before each commit. Tests use the fake model with a call counter, a fixed seed and an injected `Now`; the numbers come from the simulation.

1. **Minutes, a body and a job.** The minute clock, ticks, `seen`, `Body`, sleep, coffee, the crash, the bedtime rule, `Job` and office hours, the kinds and their costs, `strain`, slips, applying on answer, `TIME` and `BODY`, the fake model's `kind` and `minutes`, the deletions and the migration. Todos stay as they are.
   - UI: the Four Watches board is converted, not dropped. Its run line becomes the storyline, and its four watch boxes become one day strip listing blocks by time. The HUD gets the clock, the bar with its end-stop, the busy bar, Coffee and Sleep.
   - Tests: four cups at E 20 give 15, 13.5, 12.15 and 10.93. E 40 at 11 pm after 16 h awake, then 8 h asleep: with C 0 the founder wakes at 100, with C 87 (a 10 pm cup) at 94. A move with fresh 60 and "Give it 60" takes 60 min either way, but costs 5 energy at E 90 and 9.3 at E 20, where the prompt's budget is 42 fresh minutes. `strain` +50 costs 8 more and −50 gives back 4; a plugin's `minutes` is rejected. 30 idle minutes at E 0 end in a sleep with `NoWakeUntil` set and the run still active, and `act` inside that window gives 409 `asleep`. A 3-day pause leaves the body and `MinuteAt` unchanged. Away for 3 days from 7 pm after a 7 am wake: each night runs 11 pm to 7 am, and at 7 am on day 3 E is 100 and `DebtMin` 0. Over 200 seeds the slip branch is picked 75 ± 7% of the time at E 0 and 50 ± 7% at E 90. An own-words move is applied before `UntilMin`, and an arrival due mid-move shows while the founder is busy.
2. **People who ask.** `Inbox` and its migration, channels, opening apps, read receipts, asks (templated and the model's), Reply… with a delayed answer, calls, walk-ins, meetings, reminders, expiry, the family, manager and household ladders, the dawn deal and heat, active hours, the 1st (salary and obligations), and the ledger card.
   - UI: the app row, the app sheet (thread list and thread card, no chat), call and door banners with rings, reminders, "While you were away", and ahead-of-now items on the strip.
   - Tests: Amma's unanswered WhatsApp becomes a call (missed while away) and then a walk-in on the ladder's schedule, with one `MissedThing` per expiry, and answering the walk-in closes the thread. The flatmate's ₹1,800 Accept makes zero model calls and rolls the same branch on replay; with ₹1,000 in the bank no delta applies, a "Payment failed" SMS arrives and the ask stays open. With the player present a call rings for its converted minutes, then is missed; away, it is missed at its minute. A walk-in during sleep arrives at the wake minute. The model's asks are rejected from a stranger nobody contacted, with a branch missing, or on LinkedIn from a parent; a CA this action called may ask. A Reply… settles nothing unless the model says so, and the answer lands no sooner than `reply_min`. A seen deadline gets its 9 pm and 60-min reminders; an unread one gets none. Over 60 seeded days no person's message arrives outside their active hours, storm days average more than 2× the ambient arrivals of calm days, and every day with an eligible caller and visitor has a call and a walk-in. GET carries no unread text, ask or due, and no rung, template, `Blocking` or heat.
3. **The screen Raman picked, at parity.** The chosen direction on the milestone-2 API, with chapter marks, days ahead, the die mark, the dossier, plugin tools as apps, exit and the end screen, and keyboard, screen-reader and reduced-motion passes. Then delete `run.html` and its routes, and update CLAUDE.md (rules 1 and 4, gap 1), SPEC §1.4 and PLUGIN_PROTOCOL.md.
4. **The product and the two paths.** Outline to phases, work sessions and planned blocks, testing, skill, shipping, quotes, the agency and the freelancer (progress, claims, demos with invoices, the vendor-payment ladder), the builder's grind, users and the customer ladder, posts, outreach, followers, the waitlist, and hiring a team.
   - UI: the Work picker, phase lanes, the Papers tray with grind as forms, Post… and Message….
   - Tests: the same 4 h Build at M 1 adds 4 h for a technical founder and 1 h for a non-technical one, and after 40 clock hours non-technical skill is 0.45. A vendor progresses with no player action and stops while a blocking ask is open. A non-technical GET shows `claim_pct` and never `done_h`, and no phase status changes when the true size is reached. An ignored invoice escalates on schedule to "work on hold", with progress at 0 and one `MissedThing` per expiry; accepting at any rung pays once, closes the thread and unpauses the vendor. Accepting a quote pays 30% and sets the owner. A planned block starts while the player is away with zero model calls, and one that falls while the founder is asleep shows "didn't happen".
5. **Search.** Hints, leads, scenes as threads, `Read` in the prompt, and the lint.
   - UI: the search sheet.
   - Tests: a snippet is at most 140 characters and shows only the low end of a range, and "Read further" never equals the whole claim. No result carries `truth`, a kb id, or a scene's `truth` or `options`, and a wrong result has the same keys as an accurate one. A read appears in the next prompt and known risks are unchanged. `validate` fails a hint containing "better".
6. **Documents and compliance dates.** The folder and its gates (or the flags, per §15), GST dates and late fees, and the bank KYC ladder with `account_frozen`.
   - UI: the folder sheet.
   - Tests: a name-mismatch flaw brings an office query, the late fee accrues per day, and a frozen account fails payments until the visit.

## 15. Open questions for Raman
1. **Which screen: A (the Desk), B (the Cards) or C (the Day Strip)?** C is recommended, with A's knock and B's rings. Pick from §7.2. If you would rather see them first, each can be mocked up in about a day as a static, scripted version of the 8:20 to 9 am stretch of §2, before milestone 3.
2. **May the player ever jump the clock?** For example, "sleep through" to the alarm, or "skip to the end" of a work session. As designed, nights and sessions run in real time (an 8 h sleep is 20 real minutes, and a 2 h session is 5), which makes them the natural moments to leave. Jumping keeps an active player busy but lets the run drift ahead of the wall clock.
3. **Keep the documents folder, or drop it?** Keeping it makes clerks' asks and name mismatches concrete (milestone 6). Dropping it keeps incorporation and the GSTIN as flags.
4. **How harsh is absence?** As designed, three days away means expired asks, ladders at their last rung, and perhaps a vendor gone. Is that the cost of leaving, or should people's ladders slow down while nobody is playing?
5. **Should moves in own words be plannable too?** Today only engine-only work and sleep can be planned. Planning "call the CA at 4 pm" would mean one model call per block when the player returns, which is slow on local models.
