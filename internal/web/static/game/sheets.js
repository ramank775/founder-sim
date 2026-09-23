// sheets.js — the <dialog> sheets (§5, §6: "Sheets are native <dialog>
// elements"): Bank, People, a plugin Tool, and More (which holds Exit). Plus
// the sheet bar that opens them and the end screen that replaces the board.
import { html, useEffect, useRef, useState, Fragment } from "./dom.js";
import { postJSON, postTool } from "./api.js";
import { rupees } from "./util.js";
import { ZoomedRunLine } from "./hud.js";

// name identifies which sheet this is (ctx.sheet's value when this one is
// the open one). A native "close" event (Esc, a method="dialog" form, or
// this effect's own el.close() below) only clears ctx.sheet when this sheet
// is still the current one — otherwise, since close() fires "close"
// asynchronously, switching straight from one sheet to another lets the
// first one's late close event null out the second (finding).
function Sheet({ ctx, name, open, label, children }) {
  const ref = useRef(null);
  // ToolSheet renders one persistent Sheet instance whose `name` prop
  // changes across renders (null, then "tool:plugin:name", ...); the close
  // listener below is registered once (mount only) and must not close over
  // that first render's `name`, or it keeps comparing against a stale value
  // forever and a later close never clears ctx.sheet (finding).
  const nameRef = useRef(name);
  nameRef.current = name;
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (open && !el.open) el.showModal();
    if (!open && el.open) el.close();
  }, [open]);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const onNativeClose = () => {
      if (ctx.sheet.value === nameRef.current) ctx.closeSheet();
    };
    el.addEventListener("close", onNativeClose);
    return () => el.removeEventListener("close", onNativeClose);
  }, []);
  return html`<dialog ref=${ref} aria-label=${label}>${children}</dialog>`;
}

// ---------- Bank (§5, §7) ----------

export function BankSheet({ ctx }) {
  const state = ctx.state.value;
  const open = ctx.sheet.value === "bank";
  const pinned = (state.pinned || []).includes("money");
  const hasActiveMove = !!(state.acting && state.acting.error === "");
  let disabledReason = "";
  if (hasActiveMove) disabledReason = "";
  else if (state.clock.paused) disabledReason = "Paused";
  // No free watch means the *current* watch isn't free yet (a move already
  // played into it): next_free_watch >= 4 only caught the day being fully
  // spent, leaving Look enabled but failing with a 409 the rest of the time
  // (finding).
  else if (state.next_free_watch > ctx.activeWatch()) disabledReason = "No free watch";

  async function look() {
    const seq = ctx.beginRequest();
    const res = await postJSON(`/api/run/${ctx.runId}/balance`, {});
    if (res.ok) ctx.applyResponse(res.data, seq);
    else ctx.announceError(res.error || "Could not look.");
  }
  async function pin(v) {
    const seq = ctx.beginRequest();
    const res = await postJSON(`/api/run/${ctx.runId}/pin`, { key: "money", pinned: v });
    if (res.ok) ctx.applyResponse(res.data, seq);
  }

  return html`<${Sheet} ctx=${ctx} name="bank" open=${open} label="Bank">
    <h3>Bank</h3>
    <p>
      <button type="button" disabled=${!!disabledReason || hasActiveMove} onClick=${look}>Look</button>
      <span class="muted small">${disabledReason || "takes this watch"}</span>
    </p>
    <p>
      ${pinned
        ? html`<button type="button" class="ghost" onClick=${() => pin(false)}>Unpin</button>`
        : html`<button type="button" class="ghost" onClick=${() => pin(true)}>Pin</button>`}
    </p>
    <form method="dialog"><button type="submit" class="ghost">Close</button></form>
  </${Sheet}>`;
}

// ---------- People (§5, §7) ----------
// §5: a sheet on mobile, the side column on desktop. At >=1024px this is an
// always-visible block, not something opened from behind a button (the
// milestone-A screenshots' "nothing behind sheets" note), so the body is
// split out and desktop renders it directly, unmounted from any <dialog>.

function PeopleBody({ state }) {
  const people = state.people || [];
  return html`<${Fragment}>
    <h3>People</h3>
    ${people.length
      ? html`<ul class="people">
          ${people.map(
            (p) => html`<li><strong>${p.name} · ${p.relation}</strong>${p.note ? html`<p>${p.note}</p>` : null}</li>`
          )}
        </ul>`
      : html`<p class="muted">Nobody yet.</p>`}
  </${Fragment}>`;
}

export function PeopleSheet({ ctx }) {
  const state = ctx.state.value;
  if (ctx.isDesktop.value) {
    return html`<section class="side-block" aria-label="People"><${PeopleBody} state=${state} /></section>`;
  }
  const open = ctx.sheet.value === "people";
  return html`<${Sheet} ctx=${ctx} name="people" open=${open} label="People">
    <${PeopleBody} state=${state} />
    <form method="dialog"><button type="submit" class="ghost">Close</button></form>
  </${Sheet}>`;
}

// ---------- a plugin tool (§5, §10) ----------

function ToolBody({ ctx, spec }) {
  const [input, setInput] = useState("");
  const [result, setResult] = useState(null);
  const [busy, setBusy] = useState(false);

  async function run(withInput) {
    setBusy(true);
    const res = await postTool(ctx.runId, spec.plugin, spec.name, withInput);
    setBusy(false);
    if (res.ok) {
      setResult(res.data);
      ctx.refresh();
    } else {
      ctx.announce(res.error || "That tool failed.");
    }
  }

  // A panel tool renders itself with empty input as soon as it's opened
  // (§5). It can still take input afterwards — the notepad, this game's own
  // reference plugin, is a "panel" whose whole point is typing into it — so
  // the input row below is not gated on spec.panel.
  useEffect(() => {
    if (spec.panel) run("");
  }, [spec.plugin, spec.name]);

  function go() {
    const v = input;
    setInput("");
    run(v);
  }

  return html`<div>
    <p class="muted small">${spec.description}</p>
    <p>
      <input
        type="text"
        aria-label=${spec.title}
        value=${input}
        onInput=${(e) => setInput(e.target.value)}
        onKeyDown=${(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            go();
          }
        }}
      />
      <button type="button" disabled=${busy} onClick=${go}>go</button>
    </p>
    ${result
      ? result.html
        ? html`<div dangerouslySetInnerHTML=${{ __html: result.html }}></div>`
        : result.text
        ? html`<p>${result.text}</p>`
        : null
      : null}
  </div>`;
}

export function ToolSheet({ ctx }) {
  const state = ctx.state.value;
  const key = ctx.sheet.value;
  if (!key || !key.startsWith("tool:")) {
    return html`<${Sheet} ctx=${ctx} name=${key} open=${false} label="Tool" />`;
  }
  const [, plugin, name] = key.split(":");
  const spec = (state.tools || []).find((t) => t.plugin === plugin && t.name === name);
  return html`<${Sheet} ctx=${ctx} name=${key} open=${true} label=${spec ? spec.title : "Tool"}>
    <h3>${spec ? spec.title : ""}</h3>
    ${spec ? html`<${ToolBody} ctx=${ctx} spec=${spec} key=${key} />` : null}
    <form method="dialog"><button type="submit" class="ghost">Close</button></form>
  </${Sheet}>`;
}

// Desktop (>=1024px): every plugin tool is its own always-open block in the
// side column (§5, and the milestone-A screenshots' desktop parity note),
// not a tab behind a dialog. Each tool still gets exactly one ToolBody
// instance — mounting both this and the mobile dialog for the same tool
// would fire its opening panel call twice (finding).
export function ToolBlocks({ ctx }) {
  const state = ctx.state.value;
  const tools = state.tools || [];
  if (!tools.length) return null;
  return html`<div class="side-blocks">
    ${tools.map(
      (t) => html`<section class="side-block" aria-label=${t.title} key=${`${t.plugin}:${t.name}`}>
        <h3>${t.title}</h3>
        <${ToolBody} ctx=${ctx} spec=${t} key=${`${t.plugin}:${t.name}`} />
      </section>`
    )}
  </div>`;
}

// ---------- while you were away (§4, §7, §12 build step 4) ----------
// Opens once the run line's lapse animation finishes (or immediately under
// reduced motion), over today's board — whose watches before now already
// grey themselves out the ordinary way, so nothing extra is needed for that
// part of the sheet.

export function AwaySheet({ ctx }) {
  const open = ctx.sheet.value === "away";
  const range = ctx.awayRange.value;
  const beats = ctx.beats.value;
  const days = [];
  if (range) {
    for (let d = range.from; d <= range.to; d++) {
      const items = beats.filter((b) => b.day === d && (b.kind === "arrival" || b.kind === "system"));
      if (items.length) days.push({ day: d, items });
    }
  }
  return html`<${Sheet} ctx=${ctx} name="away" open=${open} label="While you were away">
    <h3>While you were away</h3>
    ${range ? html`<p class="muted small">Day ${range.from} to Day ${range.to}</p>` : null}
    ${days.map(
      (d) => html`<div class="away-day" key=${d.day}>
        <p class="muted small">Day ${d.day}</p>
        <ul>${d.items.map((b, i) => html`<li key=${i}>${b.setup}${b.from ? html`<span class="muted"> · ${b.from}</span>` : null}</li>`)}</ul>
      </div>`
    )}
    <form method="dialog"><button type="submit" class="ghost">Close</button></form>
  </${Sheet}>`;
}

// ---------- More: idea, exit, classic view, raw state (§5, §7) ----------

const EXIT_TYPES = [
  { v: "walked_away", label: "Walk away" },
  { v: "shutdown", label: "Shut it down" },
  { v: "sold", label: "Sell it" },
];

function ExitFlow({ ctx, onDone }) {
  const [step, setStep] = useState("idle"); // idle | compose | confirm
  const [type, setType] = useState("walked_away");
  const [note, setNote] = useState("");

  async function end() {
    const seq = ctx.beginRequest();
    const res = await postJSON(`/api/run/${ctx.runId}/exit`, { type, note });
    if (res.ok) {
      ctx.applyResponse(res.data, seq);
      onDone();
    } else {
      ctx.announceError(res.error || "Could not end the run.");
      setStep("idle");
    }
  }

  if (step === "idle") {
    return html`<p><button type="button" onClick=${() => setStep("compose")}>End this run</button></p>`;
  }
  if (step === "compose") {
    return html`<div>
      ${EXIT_TYPES.map(
        (t) => html`<label class="radio"
          ><input type="radio" name="exit-type" checked=${type === t.v} onChange=${() => setType(t.v)} /> ${t.label}</label
        >`
      )}
      <label>Note to yourself <input type="text" value=${note} onInput=${(e) => setNote(e.target.value)} /></label>
      <p><button type="button" onClick=${() => setStep("confirm")}>End the run</button></p>
    </div>`;
  }
  return html`<div>
    <p>This can't be undone.</p>
    <button type="button" onClick=${end}>End it</button>
    <button type="button" class="ghost" onClick=${() => setStep("idle")}>Cancel</button>
  </div>`;
}

export function MoreSheet({ ctx }) {
  const state = ctx.state.value;
  const open = ctx.sheet.value === "more";
  return html`<${Sheet} ctx=${ctx} name="more" open=${open} label="More">
    <h3>${state.idea}</h3>
    ${open ? html`<${ExitFlow} ctx=${ctx} onDone=${() => ctx.closeSheet()} />` : null}
    <p><a href="/run/${ctx.runId}/classic">Classic view</a></p>
    ${ctx.dev && state.dev
      ? html`<details><summary>Raw state</summary><pre>${state.dev.raw}</pre></details>`
      : null}
    <form method="dialog"><button type="submit" class="ghost">Close</button></form>
  </${Sheet}>`;
}

// ---------- the sheet bar (§2) ----------

export function SheetBar({ ctx }) {
  const state = ctx.state.value;
  const tools = state.tools || [];
  const desktop = ctx.isDesktop.value;
  // At >=1024px People and each tool already render inline (PeopleSheet,
  // ToolBlocks) — a button that opens the same thing behind a dialog would
  // just be a second, redundant way in. "More" stays a small control there
  // (§12 screenshots note): it's the one thing still worth a sheet.
  return html`<div class="sheet-bar">
    ${!desktop ? html`<button type="button" onClick=${() => ctx.openSheet("people")}>People</button>` : null}
    ${!desktop
      ? tools.map(
          (t) => html`<button type="button" onClick=${() => ctx.openSheet(`tool:${t.plugin}:${t.name}`)}>${t.title}</button>`
        )
      : null}
    <button type="button" class="ghost" aria-label="More" onClick=${() => ctx.openSheet("more")}>⋯</button>
  </div>`;
}

// ---------- the end screen (§5, §7) ----------

const EXIT_PHRASES = { walked_away: "walked away", shutdown: "shut it down", sold: "sold it" };

export function EndScreen({ ctx }) {
  const state = ctx.state.value;
  const exit = state.exit;
  return html`<div class="end-screen">
    <${ZoomedRunLine} ctx=${ctx} />
    <h2>Day ${state.day}. You ${exit ? EXIT_PHRASES[exit.type] || exit.type : ""}.</h2>
    ${exit ? html`<p>Money at the end: ${rupees(exit.money)}</p>` : null}
    ${state.known_risks && state.known_risks.length
      ? html`<div>
          <h3>Things you now know exist</h3>
          <ul>${state.known_risks.map((r) => html`<li>${r}</li>`)}</ul>
        </div>`
      : null}
    <p><a href="/new">New run</a></p>
  </div>`;
}
