// game.js — the run screen: docs/GAME_SCREEN.md. A board of four watches,
// not a chat transcript. This wires the ctx object every component reads
// and writes, the polling schedule (§4), and the keyboard map (§6).
import { html, render, signal, useEffect } from "./dom.js";
import { getState, postJSON } from "./api.js";
import { deriveClock, fuseForWatch } from "./util.js";
import { Hud, Live } from "./hud.js";
import { Board, Pile } from "./board.js";
import { BankSheet, PeopleSheet, ToolSheet, MoreSheet, SheetBar, EndScreen } from "./sheets.js";

const root = document.getElementById("app");
const runId = root.dataset.run;
const dev = "dev" in root.dataset;

// ---------- signals ----------

const state = signal(null);
const beats = signal([]);
const offset = signal(0);
const tick = signal(0);
const posting = signal(false);
const live = signal("");
const sheet = signal(null); // null | "bank" | "people" | "more" | "tool:plugin:name"
const pulses = signal({});
const revealing = signal(-1);
const finishActiveReveal = signal(null);
const netError = signal(false);
const slotInputRef = { current: null };
const draft = { text: signal(""), about: signal(""), watches: signal(0) };

let since = null;
let firstLoadDone = false;
let lastPrimaryN = -1;
let boundaryTimer = null;
let backgroundTimer = null;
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
  scheduleNext();
}

async function togglePause() {
  if (!state.value) return;
  const route = state.value.clock.paused ? "resume" : "pause";
  const seq = beginRequest();
  const res = await postJSON(`/api/run/${runId}/${route}`, {});
  if (res.ok) applyResponse(res.data, seq);
  else announce(res.error || "Could not do that.");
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
  return html`<div class="app">
    <${Hud} ctx=${ctx} />
    <${Board} ctx=${ctx} />
    <${Pile} ctx=${ctx} />
    <${SheetBar} ctx=${ctx} />
    <${BankSheet} ctx=${ctx} />
    <${PeopleSheet} ctx=${ctx} />
    <${ToolSheet} ctx=${ctx} />
    <${MoreSheet} ctx=${ctx} />
    ${netError.value ? html`<p class="net-error">Can't reach the server. Retrying.</p>` : null}
    ${live.value ? html`<p class="error-line">${live.value}</p>` : null}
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
    refresh();
    startBackground();
  }
});

if (!document.hidden) startBackground();
refresh();

// ---------- keyboard map (§6) ----------

function isTyping(el) {
  return el && (el.tagName === "TEXTAREA" || el.tagName === "INPUT" || el.tagName === "SELECT");
}

window.addEventListener("keydown", (e) => {
  const typing = isTyping(document.activeElement);
  if (e.key === "Escape") {
    if (isTyping(document.activeElement)) document.activeElement.blur();
    return;
  }
  if (typing) return;
  if (e.key === "/") {
    e.preventDefault();
    slotInputRef.current && slotInputRef.current.focus();
  } else if (e.key === "p") {
    togglePause();
  } else if (e.key === "b") {
    ctx.openBank();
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
