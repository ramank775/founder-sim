// hud.js — the status bar, pause banner and run line. docs/GAME_SCREEN.md
// §2, §6 (nav of day buttons), §7 (every HUD string).
import { html, useEffect, useRef } from "./dom.js";
import { rupees, formatTimeOfDay } from "./util.js";

// ---------- aria-live region (§6) ----------

export function Live({ ctx }) {
  return html`<div aria-live="polite" class="sr-only">${ctx.live.value}</div>`;
}

// ---------- HUD (§2, §7) ----------

function moneyText(state, beats) {
  if (state.money != null) return rupees(state.money);
  for (let i = beats.length - 1; i >= 0; i--) {
    if (beats[i].kind === "look") return `${beats[i].headline} · day ${beats[i].day}`;
  }
  return "₹ ····";
}

export function Hud({ ctx }) {
  const state = ctx.state.value;
  if (!state) return null;
  const clock = state.clock;
  const timeLabel = formatTimeOfDay(ctx.deriveNow().gameMinutes);
  const paused = clock.paused;
  const pinnedMetrics = Object.keys(state.metrics || {});
  const entityBits = [];
  if (state.users > 0) entityBits.push(`${state.users} users`);
  if (state.entity && state.entity.incorporated && state.entity.type) entityBits.push(state.entity.type);
  if (state.entity && state.entity.gstin) entityBits.push("GSTIN");

  const money = moneyText(state, ctx.beats.value);
  const pulses = ctx.pulses.value;

  return html`<div class="hud">
    <div class="hud-row">
      <span class="hud-day ${pulses.day ? "pulse" : ""}">Day ${state.day}</span>
      <span class="hud-time">${timeLabel}</span>
      <button
        class="ghost hud-money ${pulses.money ? "pulse" : ""}"
        type="button"
        onClick=${() => ctx.openBank()}
      >${money}</button>
      <button class="ghost hud-pause" type="button" onClick=${() => ctx.togglePause()}>
        ${paused ? "Resume" : "Pause"}
      </button>
    </div>
    ${entityBits.length || pinnedMetrics.length
      ? html`<div class="hud-row hud-sub muted">
          ${entityBits.join(" · ")}
          ${pinnedMetrics.map(
            (k) => html`<span class="hud-metric ${pulses[k] ? "pulse" : ""}">${k} ${state.metrics[k]}</span>`
          )}
        </div>`
      : null}
    ${paused ? html`<div class="pause-banner">Paused · Day ${state.day}, ${timeLabel}</div>` : null}
    <${RunLine} ctx=${ctx} />
  </div>`;
}

// ---------- run line (§2, §6: a nav of day buttons) ----------

function dayCells(beats, day, isToday, activeWatch) {
  const today = beats.filter((b) => b.day === day);
  const cells = [];
  const headlines = [];
  for (let w = 0; w < 4; w++) {
    const primary = today.find((b) => (b.kind === "move" || b.kind === "look") && b.watch === w);
    const covered = today.some(
      (b) => (b.kind === "move" || b.kind === "look") && b.watch < w && w < b.watch + Math.max(1, b.cost || 1)
    );
    if (primary) headlines.push(primary.headline);
    if (primary || covered) cells.push("▪");
    else if (isToday && w >= activeWatch) cells.push("·");
    else cells.push("▫");
  }
  const arrived = today.some((b) => b.kind === "arrival" || b.kind === "system");
  return { day, cells, arrived, headline: headlines.join("; ") };
}

export function RunLine({ ctx }) {
  const state = ctx.state.value;
  const navRef = useRef(null);
  // Keep today's column in view: the strip only ever grows to the right, so
  // beyond about six days on a phone it scrolls off unless something pulls
  // it back into view on every new day (finding).
  useEffect(() => {
    const el = navRef.current;
    if (el && el.lastElementChild) {
      el.lastElementChild.scrollIntoView({ inline: "end", block: "nearest" });
    }
  }, [state && state.day]);
  if (!state) return null;
  const beats = ctx.beats.value;
  const active = ctx.activeWatch();
  const days = [];
  for (let d = 0; d <= state.day; d++) {
    days.push(dayCells(beats, d, d === state.day, active));
  }
  return html`<nav class="run-line" ref=${navRef} aria-label="Run so far">
    ${days.map(
      (d) => html`<button
        type="button"
        class="run-day ${d.day === state.day ? "today" : ""}"
        aria-label="Day ${d.day}${d.headline ? ": " + d.headline : ""}"
      >
        <span class="run-arrival" aria-hidden="true">${d.arrived ? "◆" : " "}</span>
        <span class="run-cells" aria-hidden="true">${d.cells.join("")}</span>
      </button>`
    )}
  </nav>`;
}
