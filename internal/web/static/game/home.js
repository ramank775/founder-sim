// home.js — home is a column of widgets the player chose (§7.2), plus the
// Edit home picker, the People dossier and the Storyline screen that two of
// those widgets open into.
import { html, useEffect, useRef } from "./dom.js";
import { IconBack } from "./icons.js";
import { fmtAt, minuteOfDay, dayOf, estimateMinute, rupees, initials, classNames, ALL_WIDGETS, WIDGET_LABEL } from "./util.js";

// A plugin tool with a panel is a home widget too (§7.2 "a plugin's": "A
// plugin tool's panel, small, through the same sanitiser as tool panels"),
// addressed the same way apps.js's drawer addresses that tool as an app:
// "tool:<plugin>:<name>". Only panelled tools are offered — one with no
// panel has nothing to preview small.
function pluginWidgetId(t) {
  return `tool:${t.plugin}:${t.name}`;
}
function widgetLabel(id, st) {
  if (WIDGET_LABEL[id]) return WIDGET_LABEL[id];
  if (id.startsWith("tool:")) {
    const [, plugin, name] = id.split(":");
    const spec = (st.tools || []).find((t) => t.plugin === plugin && t.name === name);
    return (spec && spec.title) || name;
  }
  return id;
}

const CHANNEL_DOT = { whatsapp: "var(--wa)", email: "var(--mail)", linkedin: "var(--li)", instagram: "var(--ig)", x: "var(--x)", sms: "var(--amber)", call: "var(--call)", walkin: "var(--call)", reminder: "var(--teal)", paper: "var(--ink-faint)" };
const CHAPTER_LABEL = { ideation: "Ideation", building: "Building", zero_to_one: "Zero to one" };

export function Home({ ctx }) {
  const st = ctx.state.value;
  const widgets = ctx.homeWidgets.value;
  return html`<section class="screen">
    <div class="screen-pad">
      <div class="home-toprow">
        <h1 class="serif">Home</h1>
        <button type="button" class="link-btn" onClick=${() => (ctx.dialog.value = "editHome")}>Edit home</button>
      </div>
      ${widgets.map((id) => html`<${Widget} key=${id} id=${id} ctx=${ctx} st=${st} />`)}
      <p style=${{ textAlign: "center", marginTop: "18px" }}>
        <button type="button" class="link-btn" style=${{ color: "var(--ink-faint)" }} onClick=${() => (ctx.dialog.value = "exit")}>End this run</button>
      </p>
    </div>
  </section>`;
}

function Widget({ id, ctx, st }) {
  switch (id) {
    case "today":
      return html`<${TodayWidget} ctx=${ctx} st=${st} />`;
    case "whiteboard":
      return html`<${WhiteboardWidget} ctx=${ctx} st=${st} />`;
    case "ahead":
      return html`<${AheadWidget} ctx=${ctx} st=${st} />`;
    case "money":
      return html`<${MoneyWidget} ctx=${ctx} st=${st} />`;
    case "phases":
      return html`<${PhasesWidget} ctx=${ctx} st=${st} />`;
    case "people":
      return html`<${PeopleWidget} ctx=${ctx} st=${st} />`;
    case "documents":
      return html`<${DocumentsWidget} ctx=${ctx} st=${st} />`;
    case "storyline":
      return html`<${StorylineWidget} ctx=${ctx} st=${st} />`;
    default:
      return id.startsWith("tool:") ? html`<${PluginWidget} ctx=${ctx} id=${id} st=${st} />` : null;
  }
}

// ---------- a plugin's small panel, §7.2/§7.3 ----------

function PluginWidget({ ctx, id, st }) {
  const [, plugin, name] = id.split(":");
  const key = plugin + ":" + name;
  const result = ctx.toolResults.value[key];
  useEffect(() => {
    if (!result) ctx.runTool(plugin, name, "");
  }, [key]);
  return html`<div class="widget">
    <h3>${widgetLabel(id, st)}</h3>
    <button type="button" class="ahead-row" style=${{ ...rowBtnStyle, display: "block" }} onClick=${() => ctx.openApp(id)}>
      ${result && result.html
        ? html`<span dangerouslySetInnerHTML=${{ __html: result.html }}></span>`
        : html`<span>${(result && result.text) || "Looking…"}</span>`}
    </button>
  </div>`;
}

// ---------- Today: the day as an inked strip, §7.2/§7.6 ----------

function TodayWidget({ ctx, st }) {
  ctx.tick.value;
  const now = estimateMinute(st, ctx.nowMs());
  const nowMin = minuteOfDay(now);
  // ponytail: blocks come only from beats that carry both at_min and
  // minutes (work/move/look); sleep has no logged span yet (only the
  // instant "turn in"/crash lines), so a slept stretch doesn't draw a block
  // until the engine logs one — add it here once it does.
  const blocks = (ctx.beats.value || [])
    .filter((b) => b.day === st.day && b.minutes > 0 && (b.kind === "work" || b.kind === "move" || b.kind === "look"))
    .map((b) => ({ left: pct(minuteOfDay(b.at_min)), width: pct(b.minutes), color: b.kind === "work" ? "var(--sage)" : b.kind === "look" ? "var(--plum)" : "var(--amber)", label: b.headline || b.action || b.kind }));
  if (st.job.status === "employed" && isWeekday(st.clock.date)) {
    blocks.unshift({ left: pct(st.job.office[0]), width: pct(st.job.office[1] - st.job.office[0]), color: "var(--teal)", label: "office" });
  }
  const pins = (st.inbox || []).filter((m) => dayOf(m.at) === st.day).map((m) => ({ left: pct(minuteOfDay(m.at)), color: CHANNEL_DOT[m.channel] || "var(--ink-faint)" }));
  const ahead = (st.ahead || []).find((a) => dayOf(a.at_min) === st.day);
  return html`<div class="widget">
    <h3>Today</h3>
    <div class="today-track">
      ${blocks.map((b, i) => html`<div key=${i} class="today-block" title=${b.label} style=${{ left: b.left + "%", width: Math.max(1.5, b.width) + "%", background: b.color }}></div>`)}
      <div class="today-now" style=${{ left: pct(nowMin) + "%" }}></div>
    </div>
    <div class="today-pins">${pins.map((p, i) => html`<span key=${i} class="today-pin" style=${{ left: p.left + "%", background: p.color }}></span>`)}</div>
    <div class="today-ticks"><span>12a</span><span>6a</span><span>12p</span><span>6p</span><span>12a</span></div>
    ${ahead ? html`<div class="today-ahead">${fmtAt(st, ahead.at_min)} · ${ahead.what}</div>` : null}
  </div>`;
}
function pct(minuteOfDayValue) {
  return (minuteOfDayValue / 1440) * 100;
}
function isWeekday(iso) {
  const dow = new Date(iso + "T12:00:00Z").getUTCDay();
  return dow !== 0 && dow !== 6;
}

// ---------- Whiteboard: the player's own list, §7.4 ----------

function WhiteboardWidget({ ctx, st }) {
  const items = st.board || [];
  const draft = ctx.boardDraft.value;
  const addRef = useRef(null);
  // A suggested line from addToBoard (§7.4) prefills the add box and takes
  // focus once, the moment it arrives — an HTML `autofocus` attribute never
  // fires here, since Preact reuses this same input across renders rather
  // than inserting a fresh node (finding).
  useEffect(() => {
    if (draft && addRef.current) {
      addRef.current.value = draft.text;
      addRef.current.focus();
      const n = draft.text.length;
      addRef.current.setSelectionRange(n, n);
    }
  }, [draft]);
  return html`<div class="widget">
    <h3>Whiteboard</h3>
    <ul class="board-list">
      ${items.map(
        (it) => html`<li key=${it.id} class=${classNames("board-item", it.done && "done")}>
          <input type="checkbox" checked=${it.done} onChange=${() => ctx.boardOp(it.done ? "untick" : "tick", it.id)} aria-label=${"Tick " + it.text} />
          <input class="board-text" defaultValue=${it.text} onBlur=${(e) => onEdit(ctx, it, e)} onKeyDown=${(e) => e.key === "Enter" && e.target.blur()} />
          <button type="button" class="board-remove" onClick=${() => ctx.boardOp("remove", it.id)} aria-label=${"Remove " + it.text}>✕</button>
        </li>`
      )}
    </ul>
    <div class="board-add-row">
      <input ref=${addRef} class="board-add" placeholder="Add to the whiteboard" onKeyDown=${(e) => onAdd(ctx, e)} />
      <button type="button" class="board-add-btn" onClick=${(e) => onAdd(ctx, { key: "Enter", target: e.target.previousElementSibling })}>Add</button>
    </div>
    ${items.length ? html`<button type="button" class="link-btn board-wipe" onClick=${() => ctx.boardOp("wipe")}>Wipe</button>` : null}
  </div>`;
}
function onEdit(ctx, item, e) {
  const v = e.target.value.trim();
  if (v && v !== item.text) ctx.boardOp("edit", item.id, v);
  else e.target.value = item.text;
}
function onAdd(ctx, e) {
  if (e.key !== "Enter") return;
  const v = e.target.value.trim();
  if (!v) return;
  const draft = ctx.boardDraft.value;
  ctx.boardOp("add", null, v, draft ? draft.src : "");
  ctx.boardDraft.value = null;
  e.target.value = "";
}

// ---------- Ahead: the next five stated deadlines, §7.2 ----------

function AheadWidget({ ctx, st }) {
  const items = st.ahead || [];
  return html`<div class="widget">
    <div class="widget-head"><h3>Ahead</h3></div>
    ${items.length === 0
      ? html`<div class="widget-empty">Nothing ahead yet.</div>`
      : items.map((a, i) => html`<button key=${i} class="ahead-row" style=${rowBtnStyle} onClick=${() => ctx.openApp("calendar")}><span>${a.what}</span><span>${fmtAt(st, a.at_min)}</span></button>`)}
  </div>`;
}
const rowBtnStyle = { background: "none", border: "none", width: "100%", textAlign: "left", font: "inherit", color: "inherit", cursor: "pointer", padding: "5px 0" };

// ---------- Money: the pin, §6/§7.2 ----------

function MoneyWidget({ ctx, st }) {
  return html`<div class="widget">
    <h3>Money</h3>
    ${st.money == null
      ? html`<div class="widget-empty">Looking…</div>`
      : html`<div class="money-pin">
          <div><div class="money-figure">${rupees(st.money)}</div><div class="money-caption">current balance</div></div>
        </div>`}
  </div>`;
}

// ---------- Phases: one lane per phase, §5.1/§7.2 ----------

// ponytail: read-only until Product/Phases exists server-side; wire tap ->
// a Phases sheet with revise ops (§5.1, api.phases) once state.phases is real.
function PhasesWidget({ ctx, st }) {
  const phases = st.phases || [];
  return html`<div class="widget">
    <h3>Phases</h3>
    ${phases.length === 0
      ? html`<div class="widget-empty">Nothing outlined yet.</div>`
      : phases.map(
          (p) => html`<div key=${p.id} class="phase-row">
            <span class="phase-dot" style=${{ background: p.status === "shipped" ? "var(--good)" : p.status === "demo" ? "var(--amber)" : "var(--ink-faint)" }}></span>
            <b>${p.name}</b>
            <span class="phase-note">${phaseNote(p)}</span>
          </div>`
        )}
  </div>`;
}
function phaseNote(p) {
  if (p.owner && p.claim_pct != null) return `· ${p.owner} says ${p.claim_pct}%`;
  if (p.done_h != null) return `· ${p.done_h} of ${p.est_h} h`;
  if (p.est_h != null) return `· about ${p.est_h} h`;
  return "";
}

// ---------- People: Suzerain's dossier, §6/§7.2 ----------

function PeopleWidget({ ctx, st }) {
  const people = st.people || [];
  return html`<div class="widget">
    <h3>People</h3>
    ${people.length === 0
      ? html`<div class="widget-empty">Nobody yet.</div>`
      : people.map(
          (p, i) => html`<button key=${i} class="people-row" onClick=${() => { ctx.dossierPerson.value = p.name; ctx.go("people"); }}>
            <span style=${{ display: "flex", alignItems: "center", gap: "9px" }}><span class="thread-avatar">${initials(p.name)}</span>${p.name}</span>
            <span>${p.relation}</span>
          </button>`
        )}
  </div>`;
}

export function PeopleScreen({ ctx }) {
  const st = ctx.state.value;
  const name = ctx.dossierPerson.value;
  const p = (st.people || []).find((x) => x.name === name);
  const theirs = (st.inbox || []).filter((m) => m.from === name && (m.subject || m.text));
  return html`<${AppFrame} ctx=${ctx} title=${name || "Person"} subtitle=${p ? p.relation : ""}>
    ${p && p.note ? html`<div class="plain-row">${p.note}</div>` : null}
    <div class="section-title">Asked</div>
    ${theirs.length === 0 ? html`<div class="plain-row">Nothing yet.</div>` : theirs.map((m, i) => html`<div key=${i} class="plain-row">${m.subject || m.ask?.question || "(a message)"}</div>`)}
  <//>`;
}

// ---------- Documents widget: the papers tray count, §6/§7.2 ----------

function DocumentsWidget({ ctx, st }) {
  const waiting = (st.inbox || []).filter((m) => m.channel === "paper" && m.state !== "let_go" && m.state !== "answered");
  return html`<div class="widget">
    <h3>Documents</h3>
    <button type="button" class="ahead-row" style=${rowBtnStyle} onClick=${() => ctx.openApp("docs")}>
      <span>Papers tray</span><span>${waiting.length} waiting</span>
    </button>
  </div>`;
}

// ---------- Storyline: past days, §6/§7.2 ----------

function StorylineWidget({ ctx, st }) {
  const chapter = (st.chapters || []).slice(-1)[0];
  const latest = (ctx.beats.value || []).filter((b) => b.day === st.day && (b.headline || b.setup)).slice(-1)[0];
  return html`<div class="widget">
    <h3>Storyline</h3>
    <button type="button" style=${{ ...rowBtnStyle, display: "block" }} onClick=${() => ctx.go("storyline")}>
      <div class="storyline-day"><b>${chapter ? CHAPTER_LABEL[chapter.name] || chapter.name : "Day " + st.day}</b><span>${latest ? latest.headline || latest.setup : "The day is still ahead."}</span></div>
    </button>
  </div>`;
}

export function StorylineScreen({ ctx }) {
  const st = ctx.state.value;
  const chapterAt = {};
  for (const c of st.chapters || []) chapterAt[c.day] = c.name;
  const byDay = {};
  for (const b of ctx.beats.value || []) {
    if (!b.headline && !b.setup) continue;
    (byDay[b.day] = byDay[b.day] || []).push(b);
  }
  const days = new Set([...Object.keys(byDay).map(Number), ...Object.keys(chapterAt).map(Number)]);
  const sorted = [...days].sort((a, b) => b - a);
  return html`<${AppFrame} ctx=${ctx} title="Storyline">
    ${sorted.map(
      (d) => html`<div key=${d}>
        ${chapterAt[d] ? html`<div class="section-title" style=${{ color: "var(--amber)" }}>${CHAPTER_LABEL[chapterAt[d]] || chapterAt[d]}</div>` : null}
        <div class="section-title">Day ${d}</div>
        ${(byDay[d] || []).map((b, i) => html`<div key=${i} class="storyline-day" style=${{ padding: "6px 14px" }}><span>${b.headline || b.setup}</span></div>`)}
      </div>`
    )}
  <//>`;
}

// ---------- Edit home (the widget picker), §7.2 ----------

export function EditHomePicker({ ctx }) {
  const st = ctx.state.value;
  const on = ctx.homeWidgets.value;
  const pluginIds = (st.tools || []).filter((t) => t.panel).map(pluginWidgetId);
  const off = [...ALL_WIDGETS, ...pluginIds].filter((w) => !on.includes(w));
  return html`<div class="screen-pad" style=${{ padding: "0 16px 16px" }}>
    <p class="picker-note">Doesn't cost time.</p>
    <div class="section-title" style=${{ margin: "6px 0" }}>On your home</div>
    <div class="picker-list">
      ${on.length === 0
        ? html`<div class="plain-row">Nothing on your home.</div>`
        : on.map(
            (id, i) => html`<div key=${id} class="picker-row">
              <span class="picker-name">${widgetLabel(id, st)}</span>
              <div class="picker-ctl">
                <button type="button" class="picker-btn" disabled=${i === 0} onClick=${() => ctx.moveWidget(id, -1)} aria-label="Move up">▲</button>
                <button type="button" class="picker-btn" disabled=${i === on.length - 1} onClick=${() => ctx.moveWidget(id, 1)} aria-label="Move down">▼</button>
                <button type="button" class="picker-remove" onClick=${() => ctx.removeWidget(id)} aria-label=${"Remove " + widgetLabel(id, st)}>✕</button>
              </div>
            </div>`
          )}
    </div>
    <div class="section-title" style=${{ margin: "6px 0" }}>More widgets</div>
    <div class="picker-list">
      ${off.length === 0
        ? html`<div class="plain-row">Everything is on your home.</div>`
        : off.map((id) => html`<div key=${id} class="picker-row"><span class="picker-name">${widgetLabel(id, st)}</span><button type="button" class="picker-add" onClick=${() => ctx.addWidget(id)}>Add +</button></div>`)}
    </div>
  </div>`;
}

// AppFrame is the shared "‹ Home / title" screen shell every non-home,
// non-list screen (dossier, storyline, and apps.js's app screens) uses.
export function AppFrame({ ctx, title, subtitle, children }) {
  return html`<section class="screen">
    <div class="scr-header">
      <button type="button" class="scr-back" onClick=${ctx.back} aria-label="Back"><${IconBack} /></button>
      <div class="scr-title">${title}${subtitle ? html`<small>${subtitle}</small>` : null}</div>
    </div>
    ${children}
  </section>`;
}
