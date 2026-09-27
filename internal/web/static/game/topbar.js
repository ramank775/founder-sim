// topbar.js — the top bar that never leaves (§7.1), the call/walk-in
// banners and the message-arrival banner that drop under it (§7.5), and the
// stamp card for a landed move or work session (§7.5). All three read the
// same clock estimate so the ring, the burn bar and "now" never disagree.
import { html } from "./dom.js";
import { IconPause, IconPlay, IconPortrait, IconClose, IconDie, IconPhone } from "./icons.js";
import { fmtClock, minuteOfDay, dayTimeString, estimateMinute, sentences, classNames } from "./util.js";

export function TopBar({ ctx }) {
  const st = ctx.state.value;
  ctx.tick.value; // subscribe: re-render every second so the bar/state line stay live
  const now = estimateMinute(st, ctx.nowMs());
  const paused = st.clock.paused;
  const line = stateLine(ctx, st, now);
  return html`<div id="topbar">
    <div class="tb-row1">
      <div class="tb-daytime">${dayTimeString(st)}</div>
      <div class=${classNames("tb-portrait", "look-" + st.body.look)} title="You">
        <${IconPortrait} />
      </div>
      <button type="button" class="btn-pause" onClick=${ctx.togglePause} aria-pressed=${paused}>
        <${paused ? IconPlay : IconPause} />
        ${paused ? "Resume" : "Pause"}
      </button>
      ${ctx.dev
        ? html`<button type="button" class="dev-btn" onClick=${() => (ctx.dialog.value = ctx.dialog.value === "dev" ? null : "dev")}>dev</button>`
        : null}
    </div>
    <div class="tb-row2">
      <div class="tb-bar-wrap">
        <div class="tb-track" role="img" aria-label=${"Energy: " + st.body.band}>
          <div class="tb-fill" style=${{ width: st.body.bar + "%" }}></div>
          <div class="tb-floor" style=${{ left: st.body.stop + "%" }} title="the end-stop"></div>
        </div>
      </div>
      <div class="tb-state">${line}</div>
    </div>
  </div>`;
}

// stateLine composes §3.6's state line: paused first, then asleep, then
// busy/thinking, then the cup count, exactly one of the first three and the
// cup count tacked on when there have been any today.
function stateLine(ctx, st, now) {
  if (st.clock.paused) return `Paused · Day ${st.day}, ${fmtClock(minuteOfDay(st.clock.minute))}`;
  const cups = st.body.cups > 0 ? ` · ${st.body.cups} cup${st.body.cups === 1 ? "" : "s"} today` : "";
  if (st.body.asleep_until != null) return `asleep · alarm ${fmtClock(minuteOfDay(st.body.asleep_until))}${cups}`;
  const b = st.busy;
  if (b && b.error === "" && !b.until_min) return `thinking…${cups}`;
  if (b && b.until_min) {
    if (b.late) return `running late${cups}`;
    const frac = ctx.burnFraction(b, now);
    return html`busy until ${fmtClock(minuteOfDay(b.until_min))}<span class="tb-burn"><i style=${{ transform: `scaleX(${frac})` }}></i></span>${cups}`;
  }
  return cups;
}

// ---------- banners: a ringing call/walk-in first, else a queued arrival ----------

export function Banners({ ctx }) {
  const st = ctx.state.value;
  ctx.tick.value;
  const now = estimateMinute(st, ctx.nowMs());
  const ringing = (st.inbox || []).find(
    (m) => (m.channel === "call" || m.channel === "walkin") && m.state === "unread" && m.at <= now && now < m.until_min
  );
  return html`<div id="banner-slot" aria-live="assertive">
    ${ringing ? html`<${RingBanner} ctx=${ctx} msg=${ringing} now=${now} />` : html`<${ArrivalBanner} ctx=${ctx} />`}
  </div>`;
}

// A call and a walk-in both live in the Phone bucket (§7.3's channel
// table) — the mockup's ringing banner names it under the caller, so this
// does too.
function RingBanner({ ctx, msg, now }) {
  const isCall = msg.channel === "call";
  const total = Math.max(1, msg.until_min - msg.at);
  const left = Math.max(0, Math.min(1, (msg.until_min - now) / total));
  const answer = (choice) => ctx.answer(msg.id, choice);
  // The walk-in variant's three text buttons need their own row at phone
  // widths (§7.6) — the call variant's two round icon buttons don't, so
  // only "walkin" gets the class that wraps them (finding).
  return html`<div class=${classNames("banner", "ringing", !isCall && "walkin")}>
    <span class="banner-dot"></span>
    <div class="banner-text">
      <b>${msg.from || msg.sender} ${isCall ? "calling" : "is at the door"}</b>
      <div class="banner-app">Phone</div>
      <div class="banner-ring"><i style=${{ transform: `scaleX(${left})` }}></i></div>
    </div>
    <div class="banner-actions">
      ${isCall
        ? html`<button type="button" class="banner-btn round decline" onClick=${() => answer("decline")} aria-label="Decline"><${IconClose} /></button>
            <button type="button" class="banner-btn round accept" onClick=${() => answer("pickup")} aria-label="Pick up"><${IconPhone} /></button>`
        : html`<button type="button" class="banner-btn decline" onClick=${() => answer("decline")}>Decline</button>
            <button type="button" class="banner-btn reply" onClick=${() => ctx.openReply(msg)}>Reply…</button>
            <button type="button" class="banner-btn accept" onClick=${() => answer("accept")}>
              Accept${msg.ask && msg.ask.work_min ? ` · about ${msg.ask.work_min} min` : ""}
            </button>`}
    </div>
  </div>`;
}

function ArrivalBanner({ ctx }) {
  const a = ctx.arrival.value;
  if (!a) return null;
  // A real <button>, keyboard-reachable, that opens the app it names at its
  // usual cost (§7.5) — a plain div only ever dismissed itself (finding).
  const open = () => {
    ctx.dismissArrival();
    ctx.openApp(ctx.appIdOf(a.channel));
  };
  return html`<button type="button" class="banner" onClick=${open}>
    <div class="banner-text"><b>${a.app}</b>${a.who}</div>
  </button>`;
}

// ---------- the stamp card (§7.5) ----------

export function StampCard({ ctx }) {
  const b = ctx.stamp.value;
  if (!b) return null;
  const shown = sentences(b.setup).slice(0, ctx.stampStep.value).join(" ");
  const outcomeShown = ctx.stampStep.value > sentences(b.setup).length ? b.outcome : "";
  const advance = () => {
    const total = sentences(b.setup).length + (b.outcome ? 1 : 0);
    if (ctx.stampStep.value < total) ctx.stampStep.value = total;
    else ctx.stamp.value = null;
  };
  return html`<div id="stamp-wrap">
    <div class="stamp-card" role="status" tabIndex="0" onClick=${advance} onKeyDown=${(e) => (e.key === "Enter" || e.key === " ") && advance()}>
      <div class="stamp-head">
        ${b.rolled ? html`<${IconDie} />` : null}
        <span>${b.headline || (b.kind === "work" ? "Work" : b.kind === "look" ? "Look" : "Done")}</span>
      </div>
      <div class="stamp-body">${shown}${outcomeShown ? " " + outcomeShown : ""}</div>
      ${(b.changes || []).length ? html`<div class="stamp-chips">${b.changes.map((c) => html`<span class="chip">${c}</span>`)}</div>` : null}
    </div>
  </div>`;
}

export function Live({ ctx }) {
  return html`<div class="visually-hidden" role="status" aria-live="polite">${ctx.live.value}</div>`;
}

export function ErrorLine({ ctx }) {
  if (!ctx.errorText.value) return null;
  return html`<p class="error-line">${ctx.errorText.value}</p>`;
}

// DevPanel is just the raw-output overlay now; the toggle button that opens
// it lives in TopBar's own row (a flex child of tb-row1, next to Pause),
// not floated on top of it (finding: an absolutely-positioned "dev" badge
// pinned to the phone's own top-right corner landed exactly on the Pause
// button it shared that corner with).
export function DevPanel({ ctx }) {
  const st = ctx.state.value;
  if (!ctx.dev || !st.dev || ctx.dialog.value !== "dev") return null;
  return html`<pre class="dev-pre" style=${{ position: "absolute", top: 66, right: 6, left: 6, zIndex: 46, maxHeight: "60vh", overflow: "auto" }}>${st.dev.raw}${st.dev.rejected.length
    ? "\n\nRejected:\n" + st.dev.rejected.map((r) => `${r.what}: ${r.reason}`).join("\n")
    : ""}</pre>`;
}
