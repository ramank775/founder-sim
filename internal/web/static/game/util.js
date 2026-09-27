// util.js — pure helpers for the phone screen (docs/GAME_SCREEN.md §3, §7,
// §8): the minute clock's real-time estimate, time/weekday formatting, the
// night tint, Indian rupee grouping and the reading-pace reveal. No DOM, no
// signals, easy to eyeball against the spec.

const WEEKDAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];

// addDaysISO shifts an ISO date ("2026-10-01") by whole days without a
// timezone ever entering the arithmetic (UTC noon avoids DST-style
// off-by-ones in browsers that still apply a local offset to a bare date).
export function addDaysISO(iso, days) {
  const d = new Date(iso + "T12:00:00Z");
  d.setUTCDate(d.getUTCDate() + days);
  return d.toISOString().slice(0, 10);
}

export function weekdayOf(iso) {
  return WEEKDAYS[new Date(iso + "T12:00:00Z").getUTCDay()];
}

// fmtClock renders a minute-of-day (0 = midnight) as "8:35 am", matching
// engine.ClockString so UI-formatted times read the same as narrated ones.
export function fmtClock(minuteOfDay) {
  let m = Math.round(minuteOfDay) % 1440;
  if (m < 0) m += 1440;
  const h = Math.floor(m / 60);
  const mm = m % 60;
  const ampm = h < 12 ? "am" : "pm";
  let h12 = h % 12;
  if (h12 === 0) h12 = 12;
  return `${h12}:${String(mm).padStart(2, "0")} ${ampm}`;
}

// minuteOfDay converts T (in-game minutes since 6am day 0, §3.1) to a
// midnight-based minute-of-day.
export function minuteOfDay(t) {
  return (((t + 360) % 1440) + 1440) % 1440;
}

export function dayOf(t) {
  return Math.floor(t / 1440);
}

// dayTimeString is the top bar's own string (§7.1, §8): "Day 12 · Thu · 9:10 pm".
export function dayTimeString(state) {
  return `Day ${state.day} · ${weekdayOf(state.clock.date)} · ${fmtClock(minuteOfDay(state.clock.minute))}`;
}

// fmtAt renders an arbitrary T minute (a due date, a promised date) as
// "Sat 6:00 pm": the weekday is derived from the *current* day's calendar
// date plus the day offset, since the wire never carries StartDate (§13
// leaves it hidden on purpose — only clock.date, for today, crosses over).
export function fmtAt(state, t) {
  const deltaDays = dayOf(t) - state.day;
  const iso = addDaysISO(state.clock.date, deltaDays);
  return `${weekdayOf(iso)} ${fmtClock(minuteOfDay(t))}`;
}

// minutesPerMs is how many in-game minutes one real millisecond is worth at
// the run's current time scale (§3.1).
export function minutesPerMs(state) {
  return 1440 / (state.clock.time_scale_ms || 3600000);
}

// estimateMinute is T ticking forward in real time between polls (§3.1),
// frozen at the last known value while paused so nothing creeps ahead of a
// clock the server has actually stopped.
export function estimateMinute(state, nowMs) {
  if (state.clock.paused) return state.clock.minute;
  const elapsed = Math.max(0, nowMs - state.clock.now_ms);
  return state.clock.minute + elapsed * minutesPerMs(state);
}

export function clamp(n, lo, hi) {
  return Math.min(hi, Math.max(lo, n));
}

export function classNames(...xs) {
  return xs.filter(Boolean).join(" ");
}

export function initials(name) {
  if (!name) return "?";
  const parts = name.trim().split(/\s+/);
  const a = parts[0] ? parts[0][0] : "";
  const b = parts.length > 1 ? parts[parts.length - 1][0] : "";
  return (a + b).toUpperCase();
}

// nightAlpha is the night tint's own strength at a given hour (§7's "light +
// night tint that follows the in-game hour"): none through the day, full
// from 10pm to 4am, fading over the two hours either side.
export function nightAlpha(hour) {
  const fadeIn = clamp((hour - 20) / 2, 0, 1); // 8pm -> 10pm
  const fadeOut = clamp((6 - hour) / 2, 0, 1); // 4am -> 6am
  const late = hour >= 20 ? fadeIn : hour <= 6 ? fadeOut : 0;
  return clamp(late, 0, 1);
}

// rupees mirrors engine.Rupees: Indian digit grouping, last 3 then pairs.
export function rupees(n) {
  const neg = n < 0;
  let s = String(Math.trunc(Math.abs(n)));
  if (s.length > 3) {
    let head = s.slice(0, -3);
    const tail = s.slice(-3);
    const parts = [];
    while (head.length > 2) {
      parts.unshift(head.slice(-2));
      head = head.slice(0, -2);
    }
    if (head) parts.unshift(head);
    s = parts.join(",") + "," + tail;
  }
  return (neg ? "-" : "") + "₹" + s;
}

export function sentences(text) {
  if (!text) return [];
  return text
    .split(/(?<=[.?!])\s+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

export function sentenceDelayMs(sentence) {
  const words = sentence.split(/\s+/).filter(Boolean).length;
  return Math.max(350, 60 * words);
}

export function prefersReducedMotion() {
  try {
    return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  } catch (e) {
    return false;
  }
}

export function truncate(s, n) {
  if (!s) return "";
  return s.length > n ? s.slice(0, n - 1) + "…" : s;
}

// giveItMinutes is the dock's own duration ladder for a plain own-words move
// (§3.4, §7.5): 0 stands for "As long as it takes" (8h fresh budget).
export const GIVE_IT = [
  { min: 15, label: "15 min" },
  { min: 30, label: "30 min" },
  { min: 60, label: "1 h" },
  { min: 120, label: "2 h" },
  { min: 180, label: "3 h" },
  { min: 240, label: "4 h" },
  { min: 0, label: "As long as it takes" },
];

export const WORK_LENGTHS = [
  { min: 30, label: "30 min" },
  { min: 60, label: "1 h" },
  { min: 120, label: "2 h" },
  { min: 180, label: "3 h" },
  { min: 240, label: "4 h" },
];

export const DEFAULT_HOME = ["today", "whiteboard", "phases"];
export const ALL_WIDGETS = ["today", "whiteboard", "ahead", "money", "phases", "people", "documents", "storyline"];
export const WIDGET_LABEL = {
  today: "Today",
  whiteboard: "Whiteboard",
  ahead: "Ahead",
  money: "Money",
  phases: "Phases",
  people: "People",
  documents: "Documents",
  storyline: "Storyline",
};
