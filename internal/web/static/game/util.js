// util.js — pure helpers: the clock math from docs/GAME_SCREEN.md §4, money
// formatting, sentence splitting for the reading-pace reveal, and the
// reduced-motion check. No DOM, no signals, easy to eyeball against the spec.

export const WATCH_NAMES = ["Morning", "Afternoon", "Evening", "Night"];
export const WATCH_LABELS = [
  "Morning · 6 am",
  "Afternoon · noon",
  "Evening · 6 pm",
  "Night · midnight",
];

export function clampWatch(w) {
  return Math.min(3, Math.max(0, w | 0));
}

// deriveClock implements §4's live-clock formula:
//   f = 1 - (next_day_at_ms - serverNow) / time_scale_ms
//   watch = floor(4f), fuse = 4f - floor(4f)
//   countdown = ((floor(4f)+1)/4 - f) * time_scale_ms
export function deriveClock(clock, serverNowMs) {
  const scale = clock.time_scale_ms || 1;
  const f = 1 - (clock.next_day_at_ms - serverNowMs) / scale;
  const raw = 4 * f;
  const watch = clampWatch(Math.floor(raw));
  const fuse = Math.min(1, Math.max(0, raw - Math.floor(raw)));
  const countdownMs = Math.max(0, ((Math.floor(raw) + 1) / 4 - f) * scale);
  const gameMinutes = ((6 * 60 + f * 24 * 60) % (24 * 60) + 24 * 60) % (24 * 60);
  return { f, watch, fuse, countdownMs, gameMinutes };
}

// fuseForWatch gives a specific watch's own fill fraction, saturating at 1
// once real time has passed it — this is what lets an "under way" watch's
// bar keep drawing all the way over while the world holds (§3.4).
export function fuseForWatch(clock, serverNowMs, w) {
  const scale = clock.time_scale_ms || 1;
  const dayStart = clock.next_day_at_ms - scale;
  const watchStart = dayStart + w * (scale / 4);
  return Math.min(1, Math.max(0, (serverNowMs - watchStart) / (scale / 4)));
}

export function formatTimeOfDay(gameMinutes) {
  let mins = Math.round(gameMinutes) % (24 * 60);
  if (mins < 0) mins += 24 * 60;
  const h = Math.floor(mins / 60);
  const m = mins % 60;
  const ampm = h < 12 ? "am" : "pm";
  let h12 = h % 12;
  if (h12 === 0) h12 = 12;
  return `${h12}:${String(m).padStart(2, "0")} ${ampm}`;
}

export function formatCountdown(ms, watch) {
  const totalSec = Math.max(0, Math.round(ms / 1000));
  const m = Math.floor(totalSec / 60);
  const s = totalSec % 60;
  const mmss = `${m}:${String(s).padStart(2, "0")}`;
  return watch === 3 ? `dawn in ${mmss}` : mmss;
}

// formatUnderWay is the "under way" card's live line, ticking in in-game
// minutes (24 game-minutes per real minute at the default scale), or
// "running late" once the watch's own end has passed.
export function formatUnderWay(acting, serverNowMs, timeScaleMs) {
  if (serverNowMs > acting.ends_at_ms) return "running late";
  const elapsedReal = Math.max(0, serverNowMs - acting.since_ms);
  const gameMinPerRealMs = 24 * 60 / (timeScaleMs || 1);
  const gameMin = Math.round(elapsedReal * gameMinPerRealMs);
  if (gameMin < 60) return `under way · ${gameMin} min`;
  return `under way · ${Math.floor(gameMin / 60)} h ${gameMin % 60} min`;
}

// rupees mirrors engine.Rupees / the old web.commas: Indian digit grouping,
// last 3 then pairs, with the ₹ sign.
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

// sentences splits reveal prose on sentence boundaries for the reading-pace
// animation (§6): "next sentence after max(350ms, 60ms × words)".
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
