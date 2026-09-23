// hud.js — the status bar, pause banner and run line. docs/GAME_SCREEN.md
// §2, §6 (nav of day buttons), §7 (every HUD string). Also the zoomed run
// line the end screen uses (§5 Exit: "the whole run line zoomed to fit").
import { html, useEffect, useRef, useState } from "./dom.js";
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

// ---------- run line cells (§2: "▪ played or covered, ▫ gone, · ahead") ----------
// A cell carries its game state so CSS can draw it as a distinct board cell
// (§ visual pass) rather than leaning on a lone Unicode glyph for meaning;
// the glyph stays only as aria-hidden decoration.

export function dayCells(beats, day, isToday, activeWatch) {
  const today = beats.filter((b) => b.day === day);
  const cells = [];
  const headlines = [];
  for (let w = 0; w < 4; w++) {
    const primary = today.find((b) => (b.kind === "move" || b.kind === "look") && b.watch === w);
    const covered = today.some(
      (b) => (b.kind === "move" || b.kind === "look") && b.watch < w && w < b.watch + Math.max(1, b.cost || 1)
    );
    if (primary) headlines.push(primary.headline);
    if (primary || covered) cells.push({ ch: "▪", state: "played" });
    else if (isToday && w >= activeWatch) cells.push({ ch: "·", state: "ahead" });
    else cells.push({ ch: "▫", state: "gone" });
  }
  const arrived = today.some((b) => b.kind === "arrival" || b.kind === "system");
  return { day, cells, arrived, headline: headlines.join("; ") };
}

function Cells({ cells }) {
  return html`<span class="run-cells" aria-hidden="true">
    ${cells.map((c, i) => html`<span class="cell cell-${c.state}" key=${i}></span>`)}
  </span>`;
}

// ---------- run line (§2, §6: a nav of day buttons; §5/§12: selectable,
// dimmed past-day boards, ◆ arrival marks) ----------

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
  const viewing = ctx.viewedDay.value;
  const lapse = ctx.lapse.value;
  const days = [];
  for (let d = 0; d <= state.day; d++) {
    days.push(dayCells(beats, d, d === state.day, active));
  }
  return html`<nav class="run-line" ref=${navRef} aria-label="Run so far">
    ${days.map((d) => {
      // While the lapse is filling in (§4, §6), a fully-missed day the
      // reveal hasn't reached yet shows as a blank cell rather than the
      // headline the player hasn't been told about yet.
      const pending = lapse && d.day > lapse.from && d.day < lapse.to && d.day > lapse.revealed;
      const isToday = d.day === state.day;
      const isViewing = viewing == null ? isToday : viewing === d.day;
      return html`<button
        type="button"
        class="run-day ${isToday ? "today" : ""} ${isViewing ? "viewing" : ""} ${pending ? "pending" : ""}"
        aria-label="Day ${d.day}${!pending && d.headline ? ": " + d.headline : ""}"
        onClick=${() => (ctx.viewedDay.value = isToday ? null : d.day)}
      >
        <span class="run-arrival" aria-hidden="true">${!pending && d.arrived ? "◆" : " "}</span>
        <${Cells} cells=${d.cells} />
      </button>`;
    })}
  </nav>`;
}

// ---------- the zoomed run line for the end screen (§5) ----------
// "the whole run line zoomed to fit (headlines on focus)": every day shown
// at once, no scrolling, with the focused/hovered day's headline read out
// below rather than crammed into the cell itself.

export function ZoomedRunLine({ ctx }) {
  const state = ctx.state.value;
  const beats = ctx.beats.value;
  const [focused, setFocused] = useState(null);
  const days = [];
  for (let d = 0; d <= state.day; d++) days.push(dayCells(beats, d, false, 4));
  return html`<div class="zoomed-line">
    <div class="zoomed-cells" role="list" aria-label="The whole run">
      ${days.map(
        (d) => html`<button
          type="button"
          class="zoomed-day"
          role="listitem"
          aria-label="Day ${d.day}${d.headline ? ": " + d.headline : ""}"
          onFocus=${() => setFocused(d)}
          onMouseEnter=${() => setFocused(d)}
          onMouseLeave=${() => setFocused((f) => (f === d ? null : f))}
        ><${Cells} cells=${d.cells} /></button>`
      )}
    </div>
    <p class="zoomed-headline muted small">${focused ? `Day ${focused.day}${focused.headline ? ": " + focused.headline : ""}` : " "}</p>
  </div>`;
}
