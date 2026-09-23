// game.js — the run screen: docs/GAME_SCREEN.md. A board of four watches,
// not a chat transcript. This wires the ctx object every component reads
// and writes, the polling schedule (§4), and the keyboard map (§6).
import { html, render, signal, useEffect } from "./dom.js";
import { getState, postJSON } from "./api.js";
import { deriveClock, fuseForWatch, WATCH_NAMES, prefersReducedMotion } from "./util.js";
import { Hud, Live } from "./hud.js";
import { Board, Pile } from "./board.js";
import { BankSheet, PeopleSheet, ToolSheet, ToolBlocks, MoreSheet, AwaySheet, SheetBar, EndScreen } from "./sheets.js";

const REDUCED_MOTION = prefersReducedMotion();

const root = document.getElementById("app");
const runId = root.dataset.run;
const dev = "dev" in root.dataset;

// ---------- signals ----------

const state = signal(null);
const beats = signal([]);
const offset = signal(0);
const tick = signal(0);
const posting = signal(false);
// live is the aria-live region only (§6): full sentences for screen readers,
// never rendered as visible text. errorText is the separate, sighted
// "something went wrong" line (§7's Network row and every failed action) —
// splitting them stops a move's whole narration from also reappearing as a
// permanent status line under the board on every successful action (finding).
const live = signal("");
const errorText = signal("");
const sheet = signal(null); // null | "bank" | "people" | "more" | "tool:plugin:name"
const pulses = signal({});
const revealing = signal(-1);
const finishActiveReveal = signal(null);
const netError = signal(false);
const slotInputRef = { current: null };
const draft = { text: signal(""), about: signal(""), watches: signal(0) };
// viewedDay: null means "today's live board"; otherwise a past day picked
// from the run line, read-only (§5, §12 build step 5).
const viewedDay = signal(null);
// lapse: null when idle, else {from, to, revealed} while the run line is
// filling in the days missed while away (§4). awayRange is the {from, to}
// the "While you were away" sheet reads once the lapse finishes.
const lapse = signal(null);
const awayRange = signal(null);
// isDesktop mirrors game.css's own breakpoint so People and each plugin
// tool can render as always-visible blocks there instead of behind a
// sheet (the milestone-A screenshots' desktop parity note).
const DESKTOP_MQ = "(min-width: 1024px)";
let desktopMql = null;
try {
  desktopMql = window.matchMedia(DESKTOP_MQ);
} catch (e) {
  /* no matchMedia (very old browser, or a test DOM) — stay mobile */
}
const isDesktop = signal(desktopMql ? desktopMql.matches : false);
if (desktopMql) {
  const onMqlChange = (e) => (isDesktop.value = e.matches);
  if (desktopMql.addEventListener) desktopMql.addEventListener("change", onMqlChange);
  else if (desktopMql.addListener) desktopMql.addListener(onMqlChange); // older Safari
}

let since = null;
let firstLoadDone = false;
// lapseCheckPending is sticky, not a one-shot argument: page load and
// regaining visibility are the only two moments §4 calls a lapse check, but
// if that fetch itself fails, the retry (an ordinary boundary/background
// poll) must still run the check when it finally lands, or a lapse that
// happened during the outage is lost for good (finding). Cleared only once
// a response is actually applied.
let lapseCheckPending = false;
let lastPrimaryN = -1;
let boundaryTimer = null;
let backgroundTimer = null;
let lapseTimer = null;
// Every request that can call applyResponse gets a sequence number when it
// is sent; a response older than the last one applied is dropped, so a slow
// GET landing after a POST can't put stale state back on screen (finding).
let reqSeq = 0;
let lastAppliedSeq = -1;
function beginRequest() {
  return ++reqSeq;
}

// ---------- localStorage draft (§3.2), best-effort ----------

const draftKey = `founder-sim:draft:${runId}`;
function loadDraft() {
  try {
    const raw = localStorage.getItem(draftKey);
    if (!raw) return;
    const d = JSON.parse(raw);
    draft.text.value = d.text || "";
    draft.about.value = d.about || "";
    draft.watches.value = d.watches || 0;
  } catch (e) {
    /* private mode, blocked storage, or nothing saved — start blank */
  }
}
function saveDraft() {
  try {
    localStorage.setItem(
      draftKey,
      JSON.stringify({ text: draft.text.value, about: draft.about.value, watches: draft.watches.value })
    );
  } catch (e) {
    /* best effort only */
  }
}
loadDraft();

// ---------- last-seen day, for the lapse (§4), best-effort ----------
// "nothing stored means no lapse": a fresh browser, or storage that never
// took, just plays normally with no away sheet.

const seenKey = `founder-sim:seen:${runId}`;
function loadSeen() {
  try {
    const raw = localStorage.getItem(seenKey);
    return raw ? JSON.parse(raw) : null;
  } catch (e) {
    return null;
  }
}
function saveSeen(day, next) {
  try {
    localStorage.setItem(seenKey, JSON.stringify({ day, next }));
  } catch (e) {
    /* best effort only */
  }
}

// startLapse plays the run line's "each missed day's column fills in turn"
// beat (§4, §6) for the days strictly between what was last seen and today,
// then opens the "While you were away" sheet over today's board. Reduced
// motion skips straight to the sheet, as the motion table says.
function startLapse(fromDay, toDay) {
  clearTimeout(lapseTimer);
  const arrivalDays = new Set(beats.value.filter((b) => b.kind === "arrival" || b.kind === "system").map((b) => b.day));
  const openAway = () => {
    lapse.value = null;
    awayRange.value = { from: fromDay + 1, to: toDay };
    sheet.value = "away";
    announce(`While you were away. Day ${fromDay + 1} to Day ${toDay}.`);
  };
  if (REDUCED_MOTION || toDay - fromDay <= 1) {
    openAway();
    return;
  }
  let revealed = fromDay;
  let elapsed = 0;
  const step = () => {
    revealed++;
    lapse.value = { from: fromDay, to: toDay, revealed };
    if (revealed >= toDay - 1 || elapsed >= 6000) {
      openAway();
      return;
    }
    const dur = arrivalDays.has(revealed + 1) ? 600 : 120;
    elapsed += dur;
    lapseTimer = setTimeout(step, dur);
  };
  lapse.value = { from: fromDay, to: toDay, revealed };
  lapseTimer = setTimeout(step, arrivalDays.has(fromDay + 1) ? 600 : 120);
}

function skipLapse() {
  clearTimeout(lapseTimer);
  const l = lapse.value;
  if (!l) return;
  lapse.value = null;
  awayRange.value = { from: l.from + 1, to: l.to };
  sheet.value = "away";
}

// ---------- the ctx object every component reads ----------

function serverNowMs() {
  tick.value; // subscribe to the 1Hz tick without changing the value
  const st = state.value;
  // Frozen, not ticking, while paused (§4) — otherwise the countdown and
  // in-game time keep creeping forward off Date.now() even though the
  // server's clock stopped at the pause point (finding).
  if (st && st.clock.paused) return st.clock.now_ms;
  return Date.now() + offset.value;
}

function activeWatch() {
  const st = state.value;
  const hasActiveMove = !!(st.acting && st.acting.error === "");
  if (hasActiveMove) return st.acting.watch;
  return deriveClock(st.clock, serverNowMs()).watch;
}

// clampedNowMs is serverNowMs, but held at the acting watch's own end while
// a move is under way: otherwise a move running late (or crossing dawn)
// keeps advancing the HUD's time-of-day past the watch it's still in,
// disagreeing with the server, which holds the day until it lands (finding).
function clampedNowMs() {
  const st = state.value;
  const now = serverNowMs();
  if (st && st.acting && st.acting.error === "") {
    return Math.min(now, st.acting.ends_at_ms);
  }
  return now;
}

function announce(text) {
  live.value = text;
}

// announceError is for a failed call: heard (aria-live) and seen (the
// visible .error-line), unlike ordinary narration which is heard only.
function announceError(text) {
  live.value = text;
  errorText.value = text;
}

// checkLapse is true only for the fetches where "away" genuinely means
// away: the first load of a page, and the fetch on regaining visibility
// (§4's own two triggers for stale state). The boundary/in-flight/30s
// fetches that carry a session along live never pass it, so an ordinary
// dawn while the tab sits open and watched never itself looks like a lapse
// (finding).
async function refresh() {
  const seq = beginRequest();
  try {
    const res = await getState(runId, since);
    if (res.ok) {
      applyResponse(res.data, seq);
    } else {
      netError.value = true;
      scheduleNext();
    }
  } catch (e) {
    netError.value = true;
    scheduleNext();
  }
}

function scheduleNext() {
  clearTimeout(boundaryTimer);
  if (document.hidden) return;
  const st = state.value;
  const hasActiveMove = st && st.acting && st.acting.error === "";
  let delay = 30000;
  if (hasActiveMove) {
    delay = 2000;
  } else if (st && st.clock.paused) {
    delay = 30000; // frozen clock: nothing to count down to until resumed
  } else if (st) {
    const c = deriveClock(st.clock, serverNowMs());
    delay = Math.min(35000, Math.max(200, c.countdownMs + 250));
  }
  boundaryTimer = setTimeout(refresh, delay);
}

function applyResponse(resp, seq) {
  // Drop a response older than the last one already applied (e.g. a slow
  // poll that resolves after a POST's response), so state never jumps
  // backward on screen (finding).
  if (seq != null) {
    if (seq < lastAppliedSeq) return;
    lastAppliedSeq = seq;
  }
  const prev = state.value;
  offset.value = resp.clock.now_ms - Date.now();

  const known = new Set(beats.value.map((b) => b.n));
  const fresh = resp.beats.filter((b) => !known.has(b.n));
  beats.value = beats.value.concat(fresh).sort((a, b) => a.n - b.n);
  since = resp.next;

  // §4 "Away and return": a lapse is a day the player was never present to
  // watch play out live, which only the two checkLapse fetches (first load,
  // regained visibility) can discover.
  let lapseStarted = false;
  if (lapseCheckPending) {
    const seen = loadSeen();
    if (seen && resp.day > seen.day) {
      startLapse(seen.day, resp.day);
      lapseStarted = true;
    }
    lapseCheckPending = false;
  }
  saveSeen(resp.day, resp.next);

  // Screen-reader announcements (§6): dawn first, then each arrival, then
  // each landed move or look, collected into one string and spoken once per
  // response — the single-slot aria-live region only ever holds the last of
  // several separate announce() calls, so a screen-reader user would
  // otherwise miss everything but the final one (finding). History a first
  // load brings in is never announced as if it just happened, and a lapse
  // that just opened "While you were away" is left to speak for itself
  // rather than being talked over by the same beats restated as if fresh.
  if (firstLoadDone && !lapseStarted) {
    const parts = [];
    if (prev && prev.day !== resp.day && resp.status === "active") {
      parts.push(`Day ${resp.day}. ${WATCH_NAMES[0]}.`);
    }
    for (const b of fresh) {
      if (b.kind === "arrival" || b.kind === "system") {
        parts.push(`${WATCH_NAMES[b.watch]}: ${b.setup}`);
      } else if (b.kind === "move" || b.kind === "look") {
        parts.push(
          [WATCH_NAMES[b.watch], b.headline, b.setup, b.rolled ? b.outcome : "", (b.changes || []).join(", ")]
            .filter(Boolean)
            .join(". ")
        );
      }
    }
    if (parts.length) announce(parts.join(" "));
  }

  // A move that failed turns the slot back up with the words in it (§3.6),
  // but only restore into an empty draft so we never clobber new typing.
  const wasFailing = prev && prev.acting && prev.acting.error;
  const nowFailing = resp.acting && resp.acting.error;
  if (nowFailing && !wasFailing && !draft.text.value) {
    draft.text.value = resp.acting.text || "";
    draft.about.value = resp.acting.about || "";
  }

  // A paper picked in "About" that has since closed (taken up, let go, or
  // dealt with by another move) can no longer be sent; clear it rather than
  // let every later Go fail with an invisible 400 (finding).
  if (draft.about.value && !(resp.came_up || []).some((p) => p.id === draft.about.value)) {
    draft.about.value = "";
  }

  // Sentence-by-sentence reveal is only for what just landed, never for the
  // history a first load brings in.
  const newPrimary = fresh.filter((b) => b.kind === "move" || b.kind === "look");
  if (!firstLoadDone) {
    firstLoadDone = true;
    lastPrimaryN = newPrimary.reduce((m, b) => Math.max(m, b.n), -1);
  } else if (newPrimary.length) {
    lastPrimaryN = Math.max(...newPrimary.map((b) => b.n));
    revealing.value = lastPrimaryN;
  }

  // HUD values pulse once when they change (§6).
  if (prev) {
    const changed = {};
    if (prev.money !== resp.money) changed.money = true;
    if (prev.day !== resp.day) changed.day = true;
    const pm = resp.metrics || {};
    const ppm = prev.metrics || {};
    for (const k of Object.keys(pm)) if (pm[k] !== ppm[k]) changed[k] = true;
    if (Object.keys(changed).length) {
      pulses.value = { ...pulses.value, ...changed };
      setTimeout(() => {
        const next = { ...pulses.value };
        for (const k of Object.keys(changed)) delete next[k];
        pulses.value = next;
      }, 400);
    }
  }

  state.value = resp;
  netError.value = false;
  errorText.value = "";
  scheduleNext();
}

async function togglePause() {
  if (!state.value) return;
  const willPause = !state.value.clock.paused;
  const route = willPause ? "pause" : "resume";
  const seq = beginRequest();
  const res = await postJSON(`/api/run/${runId}/${route}`, {});
  if (res.ok) {
    applyResponse(res.data, seq);
    announce(willPause ? "Paused." : "Resumed.");
  } else announceError(res.error || "Could not do that.");
}

const ctx = {
  runId,
  dev,
  state,
  beats,
  posting,
  live,
  sheet,
  pulses,
  revealing,
  finishActiveReveal,
  slotInputRef,
  draft,
  viewedDay,
  lapse,
  awayRange,
  isDesktop,
  serverNowMs,
  // The HUD's time-of-day uses the clamped now, so it stops advancing at the
  // end of the watch a move is under way in rather than creeping into a day
  // the server still hasn't turned over (finding).
  deriveNow: () => deriveClock(state.value.clock, clampedNowMs()),
  // Each watch row asks for its own time left, not the real current watch's
  // (finding): a covered or under-way row's fuse already saturates at 1 once
  // real time passes it (fuseForWatch), so its countdown must saturate at 0
  // the same way, instead of showing whatever watch the wall clock is in now.
  countdownFor: (w) => {
    const st = state.value;
    const f = fuseForWatch(st.clock, serverNowMs(), w);
    return (1 - f) * st.clock.time_scale_ms / 4;
  },
  activeWatch,
  announce,
  announceError,
  applyResponse,
  beginRequest,
  saveDraft,
  setNetError: (v) => (netError.value = v),
  togglePause,
  openBank: () => (sheet.value = "bank"),
  openSheet: (name) => (sheet.value = name),
  closeSheet: () => (sheet.value = null),
  finishReveal: (n) => {
    if (revealing.value === n) revealing.value = -1;
  },
  refresh,
};

// ---------- app ----------

function App() {
  const st = state.value;
  if (!st) {
    return html`<p class="loading">${netError.value ? "Can't reach the server. Retrying." : "Loading…"}</p>`;
  }
  if (st.status !== "active") {
    return html`<${EndScreen} ctx=${ctx} />`;
  }
  // Source order matters at >=1024px: .side (game.css) is one flex-column
  // grid child, so this order is the visual "Came up · People · {tool}"
  // stacking, not just markup (§2's desktop anatomy).
  return html`<div class="app">
    <${Hud} ctx=${ctx} />
    <${Board} ctx=${ctx} />
    <div class="side">
      <${Pile} ctx=${ctx} />
      <${PeopleSheet} ctx=${ctx} />
      ${isDesktop.value ? html`<${ToolBlocks} ctx=${ctx} />` : html`<${ToolSheet} ctx=${ctx} />`}
      <${SheetBar} ctx=${ctx} />
    </div>
    <${BankSheet} ctx=${ctx} />
    <${MoreSheet} ctx=${ctx} />
    <${AwaySheet} ctx=${ctx} />
    ${netError.value ? html`<p class="net-error">Can't reach the server. Retrying.</p>` : null}
    ${errorText.value ? html`<p class="error-line">${errorText.value}</p>` : null}
    <${Live} ctx=${ctx} />
  </div>`;
}

render(html`<${App} />`, root);

// ---------- the 1Hz clock tick, paused/hidden aware ----------

let tickTimer = null;
function startTick() {
  if (tickTimer) return;
  tickTimer = setInterval(() => {
    if (!state.value || !state.value.clock.paused) tick.value++;
  }, 1000);
}
function stopTick() {
  clearInterval(tickTimer);
  tickTimer = null;
}
startTick();

// ---------- fetch schedule (§4): boundary timer + 30s baseline + visibility ----------

function startBackground() {
  clearInterval(backgroundTimer);
  backgroundTimer = setInterval(refresh, 30000);
}
function stopBackground() {
  clearInterval(backgroundTimer);
  backgroundTimer = null;
}

document.addEventListener("visibilitychange", () => {
  if (document.hidden) {
    stopBackground();
    clearTimeout(boundaryTimer);
  } else {
    lapseCheckPending = true; // regaining visibility is one of the two lapse checks (§4)
    refresh();
    startBackground();
  }
});

if (!document.hidden) startBackground();
lapseCheckPending = true; // page load is the other lapse check (§4)
refresh();

// ---------- keyboard map (§6) ----------

function isTyping(el) {
  return el && (el.tagName === "TEXTAREA" || el.tagName === "INPUT" || el.tagName === "SELECT");
}

// stepDay moves the viewed day by delta, clamped to [0, today]; landing back
// on today clears viewedDay rather than leaving it pinned at the same number
// so the board resumes following the live day (§5, §6: "t" or "Today").
function stepDay(delta) {
  const st = state.value;
  if (!st) return;
  const from = viewedDay.value == null ? st.day : viewedDay.value;
  const next = Math.min(st.day, Math.max(0, from + delta));
  viewedDay.value = next === st.day ? null : next;
}

window.addEventListener("keydown", (e) => {
  // "any key skips it" (§3.4, §6) — the lapse animation takes over the run
  // line, so skipping it comes before every other key handling, typing or not.
  if (lapse.value) {
    e.preventDefault();
    skipLapse();
    return;
  }
  // A modifier held down means a browser/OS shortcut (Ctrl/Cmd+P to print,
  // Cmd+[ / Cmd+] for back/forward on macOS, ...), not a game key, so this
  // map must get out of its way rather than also firing (finding).
  if (e.ctrlKey || e.metaKey || e.altKey) return;
  const typing = isTyping(document.activeElement);
  if (e.key === "Escape") {
    if (isTyping(document.activeElement)) document.activeElement.blur();
    return;
  }
  if (typing) return;
  if (e.key === "/") {
    e.preventDefault();
    // A past day may have no Slot mounted at all; return to today first, or
    // there is nothing to focus (finding).
    viewedDay.value = null;
    requestAnimationFrame(() => slotInputRef.current && slotInputRef.current.focus());
  } else if (e.key === "p") {
    togglePause();
  } else if (e.key === "b") {
    ctx.openBank();
  } else if (e.key === "[") {
    stepDay(-1);
  } else if (e.key === "]") {
    stepDay(1);
  } else if (e.key === "t") {
    viewedDay.value = null;
  } else if (e.key === " ") {
    // Only intercept Space to finish a reveal; otherwise let it activate
    // whatever's focused (a button, a sheet's Close, a run-line day) as the
    // browser normally would (finding).
    if (finishActiveReveal.value && !(document.activeElement && document.activeElement.closest("button,a,summary"))) {
      e.preventDefault();
      finishActiveReveal.value();
    }
  }
});
