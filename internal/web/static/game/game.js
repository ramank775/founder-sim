// game.js — the founder's phone (docs/GAME_SCREEN.md §7): state, polling,
// navigation and the ctx object every screen reads and writes.
import { html, render, signal } from "./dom.js";
import * as api from "./api.js";
import {
  estimateMinute,
  minuteOfDay,
  clamp,
  nightAlpha,
  prefersReducedMotion,
  sentences,
  sentenceDelayMs,
  truncate,
  DEFAULT_HOME,
} from "./util.js";
import { TopBar, Banners, StampCard, Live, ErrorLine, DevPanel } from "./topbar.js";
import { Home, PeopleScreen, StorylineScreen } from "./home.js";
import { Drawer, AppScreen } from "./apps.js";
import { Dock, OwnWordsSheet, WorkSheet, SleepSheet } from "./dock.js";
import { EditHomeDialog, AwaySheet, ExitSheet, PauseScreen, EndScreen } from "./sheets.js";

const REDUCED_MOTION = prefersReducedMotion();

const root = document.getElementById("app");
const runId = root.dataset.run;
const dev = "dev" in root.dataset;

// ---------- signals ----------

const state = signal(null);
const beats = signal([]);
const offset = signal(0); // serverNow - Date.now(), refreshed on every poll
const tick = signal(0);
const posting = signal(false);
const live = signal("");
const errorText = signal("");
const netError = signal(false);
const dialog = signal(null); // null | drawer | ownwords | work | sleep | editHome | away | exit | dev
const nav = signal(["home"]);
const homeWidgets = signal(DEFAULT_HOME);
// boardDraft (§7.4): "Add to whiteboard" from a message doesn't save at
// once — it prefills the whiteboard's own add box with a suggested line
// (and the message's id, to save as `src`) so the founder's own words are
// what get kept, not the game's guess.
const boardDraft = signal(null);
const dossierPerson = signal(null);
const arrival = signal(null); // a transient {app, who} message-arrival banner
const stamp = signal(null); // the beat currently shown in the stamp card
const stampStep = signal(0);
const awayInfo = signal(null);
const searchResults = signal([]);
const searchPage = signal(null);
const toolResults = signal({}); // "plugin:name" -> {text, html}
const exitType = signal("");
const lastAlarm = signal(""); // §3.5: empty the first time, then the last alarm set

const draft = { mode: signal("act"), aboutLabel: signal(""), about: signal(""), channel: signal(""), minutes: signal(60), text: signal("") };
const workDraft = { phase: signal(""), mode: signal("build"), minutes: signal(60) };

let since = null;
let firstLoadDone = false;
let lapseCheckPending = false;
let sleepStartMin = null;
let revealTimer = null;
let pollTimer = null;
let dismissTimer = null;
let seenMsgIds = new Set();
let arrivalQueue = [];
let arrivalTimer = null;

// ---------- localStorage: last day seen in this browser, best-effort ----------

const seenKey = `founder-sim:seen:${runId}`;
function loadSeen() {
  try {
    const raw = localStorage.getItem(seenKey);
    return raw ? JSON.parse(raw) : null;
  } catch (e) {
    return null;
  }
}
function saveSeen(day, minute) {
  try {
    localStorage.setItem(seenKey, JSON.stringify({ day, minute }));
  } catch (e) {
    /* best effort only */
  }
}

// ---------- clock ----------

function nowMs() {
  tick.value; // subscribe without changing it
  const st = state.value;
  if (st && st.clock.paused) return st.clock.now_ms;
  return Date.now() + offset.value;
}

let busySeen = { sig: null, startMin: null };
function burnFraction(b, now) {
  const sig = b.kind + ":" + b.until_min;
  if (busySeen.sig !== sig) busySeen = { sig, startMin: now };
  const total = b.until_min - busySeen.startMin;
  if (total <= 0) return 1;
  return clamp((now - busySeen.startMin) / total, 0, 1);
}

function announce(text) {
  live.value = text;
}
function announceError(text) {
  live.value = text;
  errorText.value = text;
  setTimeout(() => {
    if (errorText.value === text) errorText.value = "";
  }, 4000);
}

// ---------- applying a server response ----------

function applyResponse(resp) {
  const prev = state.value;
  offset.value = resp.clock.now_ms - Date.now();

  const known = new Set(beats.value.map((b) => b.n));
  const fresh = resp.beats.filter((b) => !known.has(b.n));
  beats.value = beats.value.concat(fresh).sort((a, b) => a.n - b.n);
  since = resp.next;

  // §7.5's stamp card: the latest freshly landed move, work session or look.
  // A move's own beat isn't in this very response — it only lands once the
  // busy block it opens actually elapses in-game (§3.4) — so this catches it
  // on whichever later poll or action first sees it, same as any other beat.
  if (firstLoadDone) {
    const primary = fresh.filter((b) => b.kind === "move" || b.kind === "work" || b.kind === "look");
    if (primary.length) showStamp(primary[primary.length - 1]);
  }

  // §7.5 "While you slept": body.asleep_until clearing is waking up.
  let lapseTriggered = false;
  if (prev && prev.body.asleep_until != null && resp.body.asleep_until == null && sleepStartMin != null) {
    openAwaySheet("While you slept", sleepStartMin, resp.clock.minute, resp.inbox);
    lapseTriggered = true;
    sleepStartMin = null;
  } else if (resp.body.asleep_until != null) {
    if (sleepStartMin == null) sleepStartMin = resp.clock.minute;
  } else {
    sleepStartMin = null;
  }

  // §4/§7.5 "While you were away": a day jump discovered only on the two
  // moments state can genuinely be stale — first load and regained
  // visibility (checkLapse fetches), never an ordinary background poll.
  if (lapseCheckPending) {
    const seen = loadSeen();
    if (seen && resp.day > seen.day) {
      openAwaySheet("While you were away", seen.minute, resp.clock.minute, resp.inbox);
      lapseTriggered = true;
    }
    lapseCheckPending = false;
  }
  saveSeen(resp.day, resp.clock.minute);
  processArrivals(resp, lapseTriggered);

  if (draft.about.value && !(resp.inbox || []).some((m) => m.id === draft.about.value && m.state !== "answered" && m.state !== "missed" && m.state !== "let_go")) {
    draft.about.value = "";
  }

  // §3.4 "the draft comes back": a move that failed (the model didn't
  // answer) leaves busy.error set and no landed beat — submitOwnWords
  // already cleared the draft and closed the sheet optimistically when it
  // posted, so restore the words into the now-empty draft and reopen it,
  // exactly once, on the edge from ok to failing rather than every later
  // poll while it stays that way.
  const wasFailing = !!(prev && prev.busy && prev.busy.error);
  const nowFailing = !!(resp.busy && resp.busy.error);
  if (nowFailing && !wasFailing) {
    if (!draft.text.value) draft.text.value = resp.busy.text || "";
    dialog.value = "ownwords";
    announceError(`The narrator didn't answer (${resp.busy.error}). Nothing happened.`);
  }

  if (resp.home) homeWidgets.value = resp.home;

  state.value = resp;
  netError.value = false;
  firstLoadDone = true;
  scheduleNext();
}

function openAwaySheet(title, fromMin, toMin, inbox) {
  const items = (inbox || [])
    .filter((m) => m.at > (fromMin || 0) && m.at <= toMin)
    .sort((a, b) => a.at - b.at)
    .map((m) => ({ at: m.at, who: m.from || m.sender, app: appLabelOf(m.channel) }));
  awayInfo.value = { title, items };
  dialog.value = "away";
  announce(title);
}
const CHANNEL_LABEL = { whatsapp: "WhatsApp", email: "Mail", linkedin: "LinkedIn", instagram: "Instagram", x: "X", sms: "Messages", call: "Phone", walkin: "Phone", reminder: "Calendar", paper: "Documents" };
function appLabelOf(ch) {
  return CHANNEL_LABEL[ch] || ch;
}
// A channel arrives as its own id (paper, reminder), but the app that shows
// it uses the drawer tile's own id (docs, calendar) — apps.js's tile ids and
// engine channels agree everywhere else (whatsapp, email, call, walk-in via
// the "phone" alias…), so only these two need a table.
const CHANNEL_APP_ID = { paper: "docs", reminder: "calendar" };
function appIdOf(ch) {
  return CHANNEL_APP_ID[ch] || ch;
}

// processArrivals is §7.5's short "{App} · {sender}" banner for a message
// that just arrived. A ringing call/walk-in gets the interactive RingBanner
// instead, and a batch already summarised by "While you were away/slept"
// doesn't also flood the screen with one of these per message.
function processArrivals(resp, skip) {
  const inbox = resp.inbox || [];
  const isFresh = firstLoadDone;
  const freshMsgs = isFresh ? inbox.filter((m) => !seenMsgIds.has(m.id)) : [];
  for (const m of inbox) seenMsgIds.add(m.id);
  if (!isFresh || skip) return;
  for (const m of freshMsgs) {
    if ((m.channel === "call" || m.channel === "walkin") && m.state === "unread") continue;
    arrivalQueue.push({ app: appLabelOf(m.channel), who: m.from || m.sender, channel: m.channel });
  }
  pumpArrivalQueue();
}
function pumpArrivalQueue() {
  if (arrival.value || arrivalQueue.length === 0) return;
  const next = arrivalQueue.shift();
  arrival.value = next;
  announce(`${next.app}: ${next.who}`);
  clearTimeout(arrivalTimer);
  arrivalTimer = setTimeout(dismissArrival, 3500);
}
function dismissArrival() {
  clearTimeout(arrivalTimer);
  arrival.value = null;
  pumpArrivalQueue();
}

// stamp reveal at reading pace (§7.5): sentence by sentence, then the
// outcome, then an auto-dismiss a few seconds later. Reduced motion, and a
// backgrounded tab (nobody watching a reveal happen, and Chrome throttles
// its timers there anyway), jump straight to the full text.
function showStamp(beat) {
  clearTimeout(revealTimer);
  clearTimeout(dismissTimer);
  stamp.value = beat;
  const total = sentences(beat.setup).length + (beat.outcome ? 1 : 0);
  if (REDUCED_MOTION || document.hidden || total === 0) {
    stampStep.value = total;
    dismissTimer = setTimeout(() => (stamp.value === beat ? (stamp.value = null) : null), 5000);
    return;
  }
  stampStep.value = 0;
  const sents = sentences(beat.setup);
  const step = (i) => {
    stampStep.value = i + 1;
    if (i + 1 < total) {
      const delay = i < sents.length ? sentenceDelayMs(sents[i]) : 1200;
      revealTimer = setTimeout(() => step(i + 1), delay);
    } else {
      dismissTimer = setTimeout(() => (stamp.value === beat ? (stamp.value = null) : null), 5000);
    }
  };
  revealTimer = setTimeout(() => step(0), 350);
}

// ---------- fetch + polling (presence needs a poll well under 60s, §3.1) ----------

async function refresh() {
  try {
    const res = await api.getState(runId, since);
    if (res.ok) applyResponse(res.data);
    else {
      netError.value = true;
      scheduleNext();
    }
  } catch (e) {
    netError.value = true;
    scheduleNext();
  }
}

function scheduleNext() {
  clearTimeout(pollTimer);
  if (document.hidden) return;
  pollTimer = setTimeout(refresh, 4000);
}

document.addEventListener("visibilitychange", () => {
  if (document.hidden) {
    clearTimeout(pollTimer);
  } else {
    lapseCheckPending = true;
    refresh();
  }
});

// ---------- generic action runner ----------

async function run(promise, { closeOnSuccess } = {}) {
  posting.value = true;
  try {
    const res = await promise;
    if (res.ok) {
      applyResponse(res.data);
      if (closeOnSuccess) dialog.value = null;
      return res;
    }
    announceError(friendlyError(res.error, res.status));
    return res;
  } catch (e) {
    announceError("Can't reach the server. Retrying.");
    return { ok: false };
  } finally {
    posting.value = false;
  }
}

// friendlyError keeps rule 1 (no judging words, no advice) even for a
// refusal: it names what happened, never what to do about it.
function friendlyError(msg, status) {
  switch (msg) {
    case "busy":
      return "Busy right now.";
    case "thinking":
      return "Still thinking about the last one.";
    case "asleep":
      return "Asleep right now.";
    case "paused":
      return "Paused.";
    case "ended":
      return "The run has ended.";
    default:
      return status === 404 ? "That's gone." : "Nothing happened.";
  }
}

// ---------- navigation ----------

function go(screen) {
  nav.value = [...nav.value, screen];
}
function back() {
  if (nav.value.length > 1) nav.value = nav.value.slice(0, -1);
}
function closeDialog() {
  dialog.value = null;
}

// ---------- ctx methods used by the screens ----------

function togglePause() {
  const willPause = !state.value.clock.paused;
  run(willPause ? api.pause(runId) : api.resume(runId));
  announce(willPause ? "Paused." : "Resumed.");
}

function answer(id, choice) {
  run(api.answer(runId, id, choice)).then(() => {
    // a banner or a thread card closes on its own answer (§4.4)
    if (nav.value[nav.value.length - 1] === "thread:" + id) back();
  });
}

function openOwnWords(label, { about, channel } = {}) {
  draft.mode.value = "act";
  draft.aboutLabel.value = label;
  draft.about.value = about || "";
  draft.channel.value = channel || "";
  draft.minutes.value = 60;
  draft.text.value = "";
  dialog.value = "ownwords";
}
function openReply(msg) {
  draft.mode.value = "reply";
  draft.aboutLabel.value = `Replying to ${msg.from || msg.sender}`;
  draft.about.value = msg.id;
  draft.text.value = "";
  dialog.value = "ownwords";
}
// submitOwnWords reads the draft signal, not a plain argument. The HTTP call
// itself only ever reports the move was accepted (202) — whether the model
// actually answered lands later, asynchronously (§3.4) — so this closes the
// sheet optimistically; if that later turns out to be a failed move,
// applyResponse's own busy.error edge detection reopens it with the words
// restored (§3.4 "the draft comes back").
async function submitOwnWords() {
  const text = draft.text.value.trim();
  if (!text) return;
  // Reply… goes through the same /act route as a fresh move, with `about`
  // set to the message id — the backend has no separate /reply route yet
  // (§13 deviation: a nested-interrupt busy model is bigger than a route
  // split, deferred past milestone 3).
  const res = await run(api.act(runId, { text, about: draft.about.value, channel: draft.channel.value, minutes: draft.minutes.value }));
  if (!res.ok) return; // stays open with the draft, as it already was
  draft.text.value = "";
  dialog.value = null;
}

function checkApp(channel, opts = {}) {
  api.openApp(runId, channel, !!opts.more).then((res) => {
    if (res.ok) applyResponse(res.data);
    else if (res.error && res.error !== "unknown channel") announceError(friendlyError(res.error, res.status));
  });
}

// openChannelOf maps a drawer tile's (or an arrival's) app id to the one
// engine channel opening it charges for — Bank has its own explicit Look
// button (§7.3, not an automatic charge on entry) and Search and a plugin's
// own tool carry no channel at all.
const OPEN_CHANNEL = { docs: "paper", calendar: "reminder" };
function openChannelOf(appId) {
  if (appId === "bank" || appId === "search" || appId.startsWith("tool:")) return null;
  return OPEN_CHANNEL[appId] || appId;
}
// openApp is entering an app — from the drawer tile or an arrival banner
// tap — the one place that pays its check (§7.3): a list or thread screen's
// own mount effect used to pay it again on every Back and remount, which
// this replaces (finding).
function openApp(appId) {
  const ch = openChannelOf(appId);
  if (ch) checkApp(ch);
  go("app:" + appId);
}

// addToBoard puts a suggested line — {sender} · {what} — into the
// whiteboard's own add box rather than saving it at once (§7.4): the
// founder keeps or changes it, and it's their tap on Add that writes it,
// carrying the message's id along as `src`. `what` uses the same
// subject-else-ask-else-text fallback a thread row's own preview does
// (apps.js's ThreadList): a question-only ask (the flatmate's "₹1800 by
// Sat?") or a plain WhatsApp line (family's "Did you eat?") has no subject
// at all, and this used to leave nothing here but the sender's name
// (finding).
function addToBoard(msg) {
  const who = msg.from || msg.sender || "";
  const what = msg.subject || msg.ask?.question || (msg.text ? truncate(msg.text, 60) : "");
  let line = who;
  if (what) line += (line ? " · " : "") + what;
  boardDraft.value = { text: line, src: msg.id };
  nav.value = ["home"];
}
function boardOp(op, id, text, src) {
  run(api.board(runId, { op, id: id || "", text: text || "", src: src || "" }));
}

function letGo(id) {
  run(api.answer(runId, id, "let_go"));
}
function unplan(id) {
  run(api.unplan(runId, id));
}
function coffee() {
  run(api.coffee(runId));
}
function wake() {
  run(api.wake(runId));
}
// submitSleep only ever has a wall-clock time from the native <input
// type="time">, never an absolute in-game minute — T keeps moving while the
// sheet is open, and a minute-of-day sent as `until_min` directly is only
// ever right on day 0 (finding). The server resolves `wake_at` against its
// own, current clock (game.SleepUntilClock), the same way the classic view's
// sleep form always has.
function submitSleep(clockValue) {
  lastAlarm.value = clockValue;
  run(api.sleep(runId, { wake_at: clockValue }), { closeOnSuccess: true });
}
// ponytail: no "At" (planned block) here — POST /work has no at_min yet
// (§13 milestone 4); add the picker back once that lands, so it never
// promises a future start it can't keep.
function submitWork() {
  const w = workDraft;
  const body = { minutes: w.minutes.value };
  if (w.phase.value) body.phase = w.phase.value;
  body.mode = w.mode.value;
  run(api.work(runId, body), { closeOnSuccess: true });
}

function runSearch(q) {
  if (!q || !q.trim()) return;
  searchPage.value = null;
  run(api.search(runId, q.trim())).then((res) => {
    if (res.ok) searchResults.value = res.data.results || [];
  });
}
function readMore(id) {
  run(api.read(runId, id)).then((res) => {
    if (res.ok) searchPage.value = res.data.page || null;
  });
}
function contactLead(id) {
  run(api.contact(runId, id));
}
function runTool(plugin, name, input) {
  api.tool(runId, plugin, name, input).then((res) => {
    if (res.ok) toolResults.value = { ...toolResults.value, [plugin + ":" + name]: res.data };
  });
}

// §13's home route pins/unpins money itself when "money" enters or leaves
// the list, so this only ever has to save the list.
function saveHome(widgets) {
  homeWidgets.value = widgets;
  api.home(runId, widgets).then((res) => res.ok && applyResponse(res.data));
}
function addWidget(id) {
  saveHome([...homeWidgets.value, id]);
}
function removeWidget(id) {
  saveHome(homeWidgets.value.filter((w) => w !== id));
}
function moveWidget(id, dir) {
  const arr = [...homeWidgets.value];
  const i = arr.indexOf(id);
  const j = i + dir;
  if (j < 0 || j >= arr.length) return;
  [arr[i], arr[j]] = [arr[j], arr[i]];
  saveHome(arr);
}

function submitExit(note) {
  run(api.exitRun(runId, exitType.value, note));
}

const ctx = {
  runId,
  dev,
  state,
  beats,
  posting,
  live,
  errorText,
  dialog,
  nav,
  homeWidgets,
  boardDraft,
  dossierPerson,
  arrival,
  stamp,
  stampStep,
  awayInfo,
  searchResults,
  searchPage,
  toolResults,
  exitType,
  lastAlarm,
  draft,
  workDraft,
  tick,
  nowMs,
  burnFraction,
  announce,
  announceError,
  go,
  back,
  closeDialog,
  dismissArrival,
  togglePause,
  answer,
  openOwnWords,
  openReply,
  submitOwnWords,
  checkApp,
  openApp,
  appIdOf,
  addToBoard,
  boardOp,
  letGo,
  unplan,
  coffee,
  wake,
  submitSleep,
  submitWork,
  runSearch,
  readMore,
  contactLead,
  runTool,
  addWidget,
  removeWidget,
  moveWidget,
  submitExit,
};

// ---------- night tint (§7: "light + night tint that follows the in-game hour") ----------

function updateNightTint() {
  const st = state.value;
  if (!st) return;
  const hour = minuteOfDay(estimateMinute(st, nowMs())) / 60;
  // Set on the root, not #phone: #phone doesn't exist in the DOM yet during
  // the very first render that creates it, and a custom property set on
  // :root is inherited down to #phone's background rule just the same.
  document.documentElement.style.setProperty("--night-alpha", String(nightAlpha(hour)));
}

// ---------- the app shell ----------

function App() {
  const st = state.value;
  if (!st) {
    return html`<div id="phone"><p class="loading">${netError.value ? "Can't reach the server. Retrying." : "Loading…"}</p></div>`;
  }
  updateNightTint();
  if (st.status !== "active") {
    return html`<div id="phone"><${EndScreen} ctx=${ctx} /></div>`;
  }
  if (st.clock.paused) {
    return html`<div id="phone">
      <${TopBar} ctx=${ctx} />
      <${PauseScreen} ctx=${ctx} />
    </div>`;
  }
  const screen = nav.value[nav.value.length - 1];
  return html`<div id="phone">
    <${TopBar} ctx=${ctx} />
    <${Banners} ctx=${ctx} />
    <div id="content">
      ${screen === "home"
        ? html`<${Home} ctx=${ctx} />`
        : screen === "people"
        ? html`<${PeopleScreen} ctx=${ctx} />`
        : screen === "storyline"
        ? html`<${StorylineScreen} ctx=${ctx} />`
        : html`<${AppScreen} ctx=${ctx} screen=${screen} />`}
    </div>
    <${StampCard} ctx=${ctx} />
    <${Dock} ctx=${ctx} />
    <${Drawer} ctx=${ctx} />
    <${OwnWordsSheet} ctx=${ctx} />
    <${WorkSheet} ctx=${ctx} />
    <${SleepSheet} ctx=${ctx} />
    <${EditHomeDialog} ctx=${ctx} />
    <${AwaySheet} ctx=${ctx} />
    <${ExitSheet} ctx=${ctx} />
    ${ctx.dev ? html`<${DevPanel} ctx=${ctx} />` : null}
    ${netError.value ? html`<p class="net-error" style=${{ position: "absolute", top: 4, left: 4 }}>Can't reach the server. Retrying.</p>` : null}
    <${ErrorLine} ctx=${ctx} />
    <${Live} ctx=${ctx} />
  </div>`;
}

// The container still holds game.html's static "Loading…" paragraph;
// Preact's first render doesn't clear pre-existing non-Preact markup on its
// own, so without this it sits in the DOM forever alongside #app-outer.
root.textContent = "";
render(html`<div id="app-outer"><${App} /></div>`, root);

// ---------- the 1Hz clock tick, paused/hidden aware ----------

setInterval(() => {
  if (!document.hidden && state.value && !state.value.clock.paused) tick.value++;
}, 1000);

// ---------- boot ----------

lapseCheckPending = true; // page load is one of the two "away" checks (§4)
refresh();
