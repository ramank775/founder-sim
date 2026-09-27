// sheets.js — the dialogs and full-screen states that aren't tied to one
// app: Edit home, While you were away/slept, ending the run, Pause and the
// end screen (§7.2, §7.5, §14).
import { html, useRef } from "./dom.js";
import { Sheet } from "./sheet.js";
import { EditHomePicker } from "./home.js";
import { IconPause } from "./icons.js";
import { fmtClock, minuteOfDay, rupees } from "./util.js";

export function EditHomeDialog({ ctx }) {
  return html`<${Sheet} open=${ctx.dialog.value === "editHome"} onClose=${ctx.closeDialog} title="Edit home" closeText="Done">
    <${EditHomePicker} ctx=${ctx} />
  <//>`;
}

export function AwaySheet({ ctx }) {
  const info = ctx.awayInfo.value;
  return html`<${Sheet} open=${ctx.dialog.value === "away"} onClose=${ctx.closeDialog} title=${info ? info.title : ""}>
    <div class="away-list">
      ${info && info.items.length === 0 ? html`<p class="away-row">Nothing arrived.</p> ` : null}
      ${(info ? info.items : []).map((it, i) => html`<div key=${i} class="away-row"><b>${fmtClock(minuteOfDay(it.at))}</b> · ${it.app} · ${it.who}</div>`)}
    </div>
  <//>`;
}

export function ExitSheet({ ctx }) {
  const ref = useRef(null);
  return html`<${Sheet} open=${ctx.dialog.value === "exit"} onClose=${ctx.closeDialog} title="End the run">
    <div class="give-it-row" style=${{ padding: "0 16px" }}>
      ${[
        ["walked_away", "Walk away"],
        ["shutdown", "Shut it down"],
        ["sold", "Sell it"],
      ].map(([t, label]) => html`<button key=${t} type="button" class="chip-btn" aria-pressed=${ctx.exitType.value === t} onClick=${() => (ctx.exitType.value = t)}>${label}</button>`)}
    </div>
    <div class="ow-box"><textarea ref=${ref} class="ow-textarea" style=${{ minHeight: "70px" }} placeholder="A note to yourself, if you want one."></textarea></div>
    <button type="button" class="sheet-send" disabled=${!ctx.exitType.value || ctx.posting.value} onClick=${() => ctx.submitExit(ref.current.value)}>End the run</button>
    <p style=${{ textAlign: "center", fontSize: "11.5px", color: "var(--ink-faint)", margin: "0 16px 16px" }}>Only you can end it. There is no game over.</p>
  <//>`;
}

export function PauseScreen({ ctx }) {
  const st = ctx.state.value;
  return html`<section class="screen">
    <div class="pause-wrap">
      <${IconPause} />
      <h2 class="serif">Paused</h2>
      <p>Nothing moves while you're here. Day ${st.day}, ${fmtClock(minuteOfDay(st.clock.minute))}.</p>
      <button type="button" class="pause-resume" onClick=${ctx.togglePause}>Resume</button>
    </div>
  </section>`;
}

export function EndScreen({ ctx }) {
  const st = ctx.state.value;
  const exit = st.exit;
  return html`<div class="end-wrap">
    <h2 class="serif">${exit ? exitLabel(exit.type) : "The run has ended."}</h2>
    ${exit ? html`<p>Day ${exit.day} · ${rupees(exit.money)}</p>` : null}
    ${exit && exit.note ? html`<p>“${exit.note}”</p>` : null}
    ${(st.known_risks || []).length
      ? html`<div class="end-risks">${st.known_risks.map((r, i) => html`<div key=${i}>${r}</div>`)}</div>`
      : null}
    <div class="end-actions">
      <a class="end-action" href="/">Back to your runs</a>
    </div>
  </div>`;
}
function exitLabel(type) {
  if (type === "sold") return "You sold it.";
  if (type === "shutdown") return "You shut it down.";
  return "You walked away.";
}
