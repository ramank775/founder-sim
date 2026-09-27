// dock.js — the dock (§7.5): Apps, Work, Own words, Coffee, Sleep, and the
// two sheets Work and Own words open.
import { html, useRef } from "./dom.js";
import { Sheet } from "./sheet.js";
import { IconGrid, IconWork, IconPencil, IconCoffee, IconSleep } from "./icons.js";
import { GIVE_IT, WORK_LENGTHS } from "./util.js";

export function Dock({ ctx }) {
  const st = ctx.state.value;
  const unread = (st.apps || []).reduce((n, a) => n + a.unread, 0);
  const asleep = st.body.asleep_until != null;
  const busy = !!(st.busy && st.busy.error === "");
  return html`<div id="dock">
    <button type="button" class="dock-btn" onClick=${() => (ctx.dialog.value = "drawer")}>
      <${IconGrid} /><span>Apps</span>
      ${unread > 0 ? html`<span class="dock-badge">${unread}</span>` : null}
    </button>
    <button type="button" class="dock-btn" disabled=${busy || asleep} onClick=${() => (ctx.dialog.value = "work")}><${IconWork} /><span>Work</span></button>
    <button type="button" class="dock-btn" disabled=${busy} onClick=${() => ctx.openOwnWords("", {})}><${IconPencil} /><span>Own words</span></button>
    <button type="button" class="dock-btn" disabled=${asleep} onClick=${ctx.coffee}><${IconCoffee} /><span>Coffee</span></button>
    <button type="button" class="dock-btn" disabled=${busy && !asleep} onClick=${() => (asleep ? ctx.wake() : (ctx.dialog.value = "sleep"))}><${IconSleep} /><span>${asleep ? "Get up" : "Sleep"}</span></button>
  </div>`;
}

// ---------- Own words (§7.5): opened from the dock or a thread's Reply…/Post…/Message… ----------

export function OwnWordsSheet({ ctx }) {
  const d = ctx.draft;
  return html`<${Sheet} open=${ctx.dialog.value === "ownwords"} onClose=${ctx.closeDialog} title="In your own words">
    ${d.aboutLabel.value ? html`<div class="ow-context">${d.aboutLabel.value}</div>` : null}
    <div class="ow-box"><textarea class="ow-textarea" placeholder="In your own words…" value=${d.text.value} onInput=${(e) => (d.text.value = e.target.value)}></textarea></div>
    ${d.mode.value === "act"
      ? html`<div class="sheet-label">Give it</div>
          <div class="give-it-row">
            ${GIVE_IT.map((g) => html`<button key=${g.min} type="button" class="chip-btn" aria-pressed=${d.minutes.value === g.min} onClick=${() => (d.minutes.value = g.min)}>${g.label}</button>`)}
          </div>`
      : null}
    <button type="button" class="sheet-send" disabled=${ctx.posting.value || !d.text.value.trim()} onClick=${ctx.submitOwnWords}>Go</button>
  <//>`;
}

// ---------- Work (§7.5): a phase, Build or Test, a length, Now or At ----------

export function WorkSheet({ ctx }) {
  const st = ctx.state.value;
  const w = ctx.workDraft;
  const phases = st.phases || [];
  const send = () => ctx.submitWork();
  return html`<${Sheet} open=${ctx.dialog.value === "work"} onClose=${ctx.closeDialog} title="Work">
    ${phases.length
      ? html`<div class="sheet-label">Phase</div>
          <select class="sheet-select" onChange=${(e) => (w.phase.value = e.target.value)}>
            ${phases.map((p) => html`<option key=${p.id} value=${p.id} selected=${w.phase.value === p.id}>${p.name}</option>`)}
          </select>`
      : null}
    <div class="sheet-label">Mode</div>
    <div class="give-it-row" style=${{ padding: "0 16px" }}>
      ${["build", "test"].map((m) => html`<button key=${m} type="button" class="chip-btn" aria-pressed=${w.mode.value === m} onClick=${() => (w.mode.value = m)}>${m === "build" ? "Build" : "Test"}</button>`)}
    </div>
    <div class="sheet-label">Length</div>
    <div class="give-it-row" style=${{ padding: "0 16px" }}>
      ${WORK_LENGTHS.map((g) => html`<button key=${g.min} type="button" class="chip-btn" aria-pressed=${w.minutes.value === g.min} onClick=${() => (w.minutes.value = g.min)}>${g.label}</button>`)}
    </div>
    <button type="button" class="sheet-send" disabled=${ctx.posting.value} onClick=${send}>Go</button>
  <//>`;
}

// ---------- Sleep: a wake time, §3.5/§7.5 ----------

export function SleepSheet({ ctx }) {
  const ref = useRef(null);
  const send = () => {
    if (!ref.current.value) return;
    ctx.submitSleep(ref.current.value);
  };
  return html`<${Sheet} open=${ctx.dialog.value === "sleep"} onClose=${ctx.closeDialog} title="Sleep">
    <div class="sheet-label">Wake at</div>
    <input ref=${ref} class="sheet-time" type="time" value=${ctx.lastAlarm.value} />
    <button type="button" class="sheet-send" disabled=${ctx.posting.value} onClick=${send}>Sleep</button>
  <//>`;
}
