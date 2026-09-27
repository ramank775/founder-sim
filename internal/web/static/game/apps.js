// apps.js — the apps drawer (§7.3) and every app's own screen: the
// messenger thread list/card, the feeds, Messages, Phone, Bank, Documents,
// Calendar, Search and a plugin's tool panel.
import { html, useEffect, useRef } from "./dom.js";
import { Sheet } from "./sheet.js";
import { AppFrame } from "./home.js";
import { APP_DEFS } from "./icons.js";
import { fmtAt, fmtClock, minuteOfDay, dayOf, rupees, initials, truncate, classNames } from "./util.js";

const FEED_CHANNELS = new Set(["linkedin", "instagram", "x"]);
const THREAD_CHANNELS = new Set(["whatsapp", "email", "linkedin", "instagram", "x"]);

// ---------- the drawer ----------

// Phone, Bank, Calendar and Documents (the Papers tray) are always in the
// drawer; a messenger is there once state.apps lists it, which the server
// does from the start unless its segment weight is below 0.3 (§4.2) — an
// empty one opens to its own "Nothing here yet." (§7.3). Search waits for
// milestone 5 (no /search route yet) instead of showing an app that would
// fail; flip SHOW_SEARCH once it lands.
const CORE_APP_IDS = new Set(["phone", "bank", "calendar", "docs"]);
const SHOW_SEARCH = false;

export function Drawer({ ctx }) {
  const st = ctx.state.value;
  const badge = (id) => {
    if (id === "phone") return unreadOf(st, "call") + unreadOf(st, "walkin");
    if (id === "docs") return unreadOf(st, "paper");
    if (id === "calendar") return unreadOf(st, "reminder");
    if (id === "bank" || id === "search") return 0;
    return unreadOf(st, id);
  };
  const known = new Set((st.apps || []).map((a) => a.channel));
  const tiles = APP_DEFS.filter((a) => {
    if (a.id === "search") return SHOW_SEARCH;
    return CORE_APP_IDS.has(a.id) || known.has(a.id);
  });
  // A plugin's tool is an app too (§7.3 "plugin apps"), the mockup's own
  // "Runway" tile: no badge (plugins carry no unread channel, §10) and a
  // two-letter mono tile in the same style as LinkedIn/Instagram/X/Runway.
  const toolTiles = (st.tools || []).map((t) => ({ id: `tool:${t.plugin}:${t.name}`, label: t.title || t.name, color: "var(--sage)", mono: monoOf(t.title || t.name) }));
  return html`<${Sheet} open=${ctx.dialog.value === "drawer"} onClose=${ctx.closeDialog} title="Apps" className="drawer-dialog">
    <div class="drawer-grid">
      ${[...tiles, ...toolTiles].map((a) => {
        // `icon` alone excludes a plugin's own mono tile (it never carries a
        // channel to badge), but LinkedIn/Instagram/X are mono tiles too and
        // do carry one — badge by whether this is a plugin tool, not by
        // whether the tile happens to use an SVG icon (finding).
        const n = a.id.startsWith("tool:") ? 0 : badge(a.id);
        return html`<button key=${a.id} class="app-tile" onClick=${() => { ctx.closeDialog(); ctx.openApp(a.id); }}>
          ${n > 0 ? html`<span class="tile-badge">${n}</span>` : null}
          <span class=${classNames("tile-icon", a.mono && "mono")} style=${{ background: a.color }}>${a.mono ? a.mono : html`<${a.icon} />`}</span>
          <span class="tile-label">${a.label}</span>
        </button>`;
      })}
    </div>
  <//>`;
}
function unreadOf(st, channel) {
  return (st.inbox || []).filter((m) => m.channel === channel && m.state === "unread").length;
}
// monoOf makes a plugin tool's tile glyph (§7.3 "a plugin's… the mockup's
// own 'Runway' tile"): initials for a multi-word name ("Task List" → "tl"),
// or just the first letter for a one-word name. A one-word name sliced to
// its first two letters can spell a real, confusing word ("Notepad" → "no"),
// which a single letter never does.
function monoOf(label) {
  const words = label.match(/[A-Za-z]+/g) || [];
  if (words.length > 1) return words.slice(0, 2).map((w) => w[0]).join("").toLowerCase();
  return (words[0] || "").slice(0, 1).toLowerCase();
}

// ---------- routing an "app:<id>" / "thread:<msgId>" screen ----------

export function AppScreen({ ctx, screen }) {
  if (screen.startsWith("thread:")) return html`<${ThreadCard} ctx=${ctx} id=${screen.slice(7)} />`;
  const id = screen.slice(4);
  if (THREAD_CHANNELS.has(id)) return html`<${ThreadList} ctx=${ctx} channel=${id} />`;
  if (id === "sms") return html`<${FlatList} ctx=${ctx} channel="sms" title="Messages" />`;
  if (id === "phone") return html`<${PhoneList} ctx=${ctx} />`;
  if (id === "bank") return html`<${BankScreen} ctx=${ctx} />`;
  if (id === "docs") return html`<${DocumentsScreen} ctx=${ctx} />`;
  if (id === "calendar") return html`<${CalendarScreen} ctx=${ctx} />`;
  if (id === "search") return html`<${SearchScreen} ctx=${ctx} />`;
  if (id.startsWith("tool:")) {
    const [, plugin, name] = id.split(":");
    const spec = (ctx.state.value.tools || []).find((t) => t.plugin === plugin && t.name === name);
    return html`<${PluginScreen} ctx=${ctx} plugin=${plugin} name=${name} spec=${spec} />`;
  }
  return null;
}

// ---------- messenger apps: thread list -> thread card, §7.3 ----------

function threadsOf(st, channel) {
  const byThread = new Map();
  for (const m of st.inbox || []) {
    if (m.channel !== channel) continue;
    const key = m.thread || m.id;
    const cur = byThread.get(key);
    if (!cur || m.at > cur.at) byThread.set(key, m);
  }
  return [...byThread.values()].sort((a, b) => b.at - a.at);
}

// ThreadList, FlatList and PhoneList no longer check their own channel on
// mount: entering the app already paid that (ctx.openApp, from the drawer
// tile or an arrival banner), and a mount effect here charged it again on
// every Back and on the automatic back() after Accept/Decline (finding).
function ThreadList({ ctx, channel }) {
  const st = ctx.state.value;
  const label = (APP_DEFS.find((a) => a.id === channel) || {}).label || channel;
  const rows = threadsOf(st, channel);
  return html`<${AppFrame} ctx=${ctx} title=${label}>
    ${FEED_CHANNELS.has(channel) && st.followers && st.followers[channel] != null ? html`<div class="followers-row">${st.followers[channel]} followers</div>` : null}
    ${rows.length === 0
      ? html`<div class="plain-row">Nothing here yet.</div>`
      : rows.map(
          (m) => html`<button key=${m.id} class=${classNames("thread-row", m.state === "unread" && "unread")} onClick=${() => ctx.go("thread:" + m.id)}>
            <span class="thread-avatar">${initials(m.from || m.sender)}</span>
            <span class="thread-main">
              <span class="thread-top"><span class="thread-name">${m.from || m.sender}</span><span class="thread-time">${fmtClock(minuteOfDay(m.at))}</span></span>
              <span class="thread-preview">${m.subject || m.ask?.question || (m.text ? truncate(m.text, 60) : "")}</span>
            </span>
            ${m.ask && m.ask.due_at ? html`<span class="thread-due">due ${fmtAt(st, m.ask.due_at)}</span>` : m.state === "unread" ? html`<span class="thread-dot"></span>` : null}
          </button>`
        )}
    ${FEED_CHANNELS.has(channel) ? html`<button type="button" class="feed-more" onClick=${() => ctx.checkApp(channel, { more: true })}>More</button>` : null}
  <//>`;
}

function ThreadCard({ ctx, id }) {
  const st = ctx.state.value;
  const m = (st.inbox || []).find((x) => x.id === id);
  // A message that arrived after the list itself was opened is still
  // unread/redacted (its own channel check hasn't run since): pay that
  // channel's check once, on entering this specific thread, rather than
  // leaving it permanently blank with only Reply… (finding).
  useEffect(() => {
    if (m && m.state === "unread") ctx.checkApp(m.channel);
  }, [id]);
  if (!m) return html`<${AppFrame} ctx=${ctx} title="Not found"><div class="plain-row">This thread is gone.</div><//>`;
  const canAsk = m.ask && m.state !== "answered" && m.state !== "missed" && m.state !== "let_go";
  const openOnly = !m.ask && m.from; // a person's message with no ask: Reply… alone
  return html`<${AppFrame} ctx=${ctx} title=${m.from || m.sender} subtitle=${(APP_DEFS.find((a) => a.id === m.channel) || {}).label}>
    <div class="ask-card">
      <div class="ask-from">${m.from || m.sender} · ${fmtClock(minuteOfDay(m.at))}</div>
      <div class="ask-text">${m.subject ? html`<b>${m.subject}</b><br />` : null}${m.text}${m.ask ? html`<br />${m.ask.question}` : null}</div>
      ${canAsk || openOnly
        ? html`<div class="ask-actions">
            ${canAsk ? html`<button type="button" class="ask-btn accept" onClick=${() => ctx.answer(m.id, "accept")}>Accept${m.ask.work_min ? ` · about ${m.ask.work_min} min` : ""}</button>` : null}
            ${canAsk ? html`<button type="button" class="ask-btn decline" onClick=${() => ctx.answer(m.id, "decline")}>Decline</button>` : null}
            <button type="button" class="ask-btn reply" onClick=${() => ctx.openReply(m)}>Reply…</button>
          </div>`
        : null}
      <button type="button" class="ask-board" onClick=${() => ctx.addToBoard(m)}>Add to whiteboard</button>
    </div>
    ${(m.ledger || []).length
      ? html`<div class="ledger-title">Thread</div>${m.ledger.map((l, i) => html`<div key=${i} class="ledger-row">${l}</div>`)}`
      : null}
  <//>`;
}

// ---------- Messages (SMS) and Phone: flat, no thread card, §7.3 ----------

function FlatList({ ctx, channel, title }) {
  const st = ctx.state.value;
  const rows = (st.inbox || []).filter((m) => m.channel === channel).sort((a, b) => b.at - a.at);
  return html`<${AppFrame} ctx=${ctx} title=${title}>
    ${rows.length === 0 ? html`<div class="plain-row">Nothing here yet.</div>` : rows.map((m, i) => html`<div key=${i} class="plain-row"><span>${m.sender || m.from}: ${m.text || m.subject}</span><span>${fmtClock(minuteOfDay(m.at))}</span></div>`)}
  <//>`;
}

function PhoneList({ ctx }) {
  const st = ctx.state.value;
  const rows = (st.inbox || []).filter((m) => m.channel === "call" || m.channel === "walkin").sort((a, b) => b.at - a.at);
  return html`<${AppFrame} ctx=${ctx} title="Phone">
    ${rows.length === 0
      ? html`<div class="plain-row">Nothing here yet.</div>`
      : rows.map(
          (m, i) => html`<div key=${i} class="plain-row" style=${m.state === "missed" ? { color: "var(--warn)", fontWeight: 600 } : null}>
            <span style=${{ display: "flex", alignItems: "center", gap: "9px" }}><span class="thread-avatar">${initials(m.from || m.sender)}</span>${m.from || m.sender}${m.state === "missed" ? " · missed" : m.channel === "walkin" ? " · came by" : ""}</span>
            <span>${fmtClock(minuteOfDay(m.at))}</span>
          </div>`
        )}
  <//>`;
}

// ---------- Bank, §6/§7.3 ----------

function BankScreen({ ctx }) {
  const st = ctx.state.value;
  // A feed's doomscroll hit is also logged as kind "look" (engine/inbox.go)
  // but carries no headline — skip past one of those to the actual balance
  // beat, or a look at LinkedIn right after checking the bank would blank
  // out the figure the player just paid to see (finding).
  const lastLook = [...(ctx.beats.value || [])].reverse().find((b) => b.kind === "look" && b.headline);
  return html`<${AppFrame} ctx=${ctx} title="Bank">
    <div class="bank-card">
      ${st.money != null
        ? html`<div class="bank-figure">${rupees(st.money)}</div><div class="bank-caption">current balance</div>`
        : lastLook
        ? html`<div class="bank-figure">${lastLook.headline}</div><div class="bank-caption">as of your last look</div>`
        : html`<div class="bank-figure">₹ ····</div><div class="bank-caption">balance hidden</div>`}
      ${st.money == null ? html`<button type="button" class="bank-look" onClick=${() => ctx.checkApp("bank")}>Look · 3 min</button>` : null}
    </div>
  <//>`;
}

// ---------- Documents, §6/§7.3 ----------

function DocumentsScreen({ ctx }) {
  const st = ctx.state.value;
  const papers = (st.inbox || []).filter((m) => m.channel === "paper").sort((a, b) => b.at - a.at);
  const docs = st.docs || [];
  return html`<${AppFrame} ctx=${ctx} title="Documents">
    <div class="section-title" style=${{ margin: "12px 14px 2px" }}>Papers tray</div>
    ${papers.length === 0
      ? html`<div class="plain-row">Nothing waiting.</div>`
      : papers.map((m) => {
          const days = Math.max(0, Math.floor((st.clock.minute - m.at) / 1440));
          const open = m.state === "unread" || m.state === "read";
          return html`<div key=${m.id} class="paper-row">
            <div class="paper-title">${m.subject || m.text || "A form"}</div>
            <div class="paper-sub">${days === 0 ? "today" : days + " day" + (days === 1 ? "" : "s") + " waiting"}</div>
            <div style=${{ marginTop: "6px" }}>
              <button type="button" class="ask-board" onClick=${() => ctx.addToBoard(m)}>Add to whiteboard</button>
              ${open ? html`<button type="button" class="ask-board" style=${{ marginLeft: "12px" }} onClick=${() => ctx.letGo(m.id)}>Let it go</button>` : null}
            </div>
          </div>`;
        })}
    ${docs.length ? html`<div class="section-title">Folder</div>${docs.map((d, i) => html`<div key=${i} class="plain-row"><span>${d.label || d.key}</span><span>${d.state}</span></div>`)}` : null}
  <//>`;
}

// ---------- Calendar, §6/§7.3 ----------

function CalendarScreen({ ctx }) {
  const st = ctx.state.value;
  const reminders = (st.inbox || []).filter((m) => m.channel === "reminder").sort((a, b) => b.at - a.at);
  const plan = st.plan || [];
  return html`<${AppFrame} ctx=${ctx} title="Calendar">
    <div class="section-title" style=${{ margin: "12px 14px 2px" }}>Ahead</div>
    ${(st.ahead || []).length === 0 ? html`<div class="plain-row">Nothing stated yet.</div>` : st.ahead.map((a, i) => html`<div key=${i} class="plain-row"><span>${a.what}</span><span>${fmtAt(st, a.at_min)}</span></div>`)}
    ${plan.length
      ? html`<div class="section-title">Planned</div>${plan.map((b) => html`<div key=${b.id} class="plain-row"><span>${b.kind} · ${b.phase || ""}</span><button type="button" class="ask-board" onClick=${() => ctx.unplan(b.id)}>Unplan</button></div>`)}`
      : null}
    ${reminders.length ? html`<div class="section-title">Reminders</div>${reminders.map((m) => html`<div key=${m.id} class="plain-row">${m.text}</div>`)}` : null}
  <//>`;
}

// ---------- Search, §5.6/§7.3 ----------

function SearchScreen({ ctx }) {
  const inputRef = useRef(null);
  const results = ctx.searchResults.value;
  const page = ctx.searchPage.value;
  return html`<${AppFrame} ctx=${ctx} title="Search">
    <div class="search-box">
      <input ref=${inputRef} class="board-add" placeholder="Search" onKeyDown=${(e) => e.key === "Enter" && ctx.runSearch(inputRef.current.value)} />
      <button type="button" class="board-add-btn" onClick=${() => ctx.runSearch(inputRef.current.value)}>Go</button>
    </div>
    ${page
      ? html`<div class="search-result">
          <div class="search-kind">${page.kind} · ${page.where} · ${page.as_of}</div>
          <div class="search-title">${page.title}</div>
          <div class="search-snippet">${page.text}</div>
        </div>
        ${(page.links || []).length
          ? html`<div class="section-title">Related</div>${page.links.map((l, i) => html`<button key=${i} type="button" class="search-more" style=${{ display: "block" }} onClick=${() => ctx.readMore(typeof l === "string" ? l : l.id)}>${typeof l === "string" ? l : l.title || l.id}</button>`)}`
          : null}`
      : (results || []).map(
          (r, i) => html`<div key=${i} class="search-result">
            <div class="search-kind">${r.kind} · ${r.where} · ${r.as_of}</div>
            <div class="search-title">${r.title}</div>
            <div class="search-snippet">${r.text}</div>
            ${r.kind === "listing"
              ? html`<button type="button" class="search-more" onClick=${() => ctx.contactLead(r.id)}>Contact · 5 min</button>`
              : html`<button type="button" class="search-more" onClick=${() => ctx.readMore(r.id)}>Read further · ${r.cost_min} min</button>`}
          </div>`
        )}
  <//>`;
}

// ---------- a plugin's tool, as an app (§7.3) ----------

function PluginScreen({ ctx, plugin, name, spec }) {
  const key = plugin + ":" + name;
  const state = ctx.toolResults.value[key];
  const ref = useRef(null);
  useEffect(() => {
    if (spec && spec.panel && !state) ctx.runTool(plugin, name, "");
  }, [key]);
  return html`<${AppFrame} ctx=${ctx} title=${(spec && spec.title) || name} subtitle=${plugin}>
    ${spec && spec.description ? html`<div class="plain-row">${spec.description}</div>` : null}
    ${state && state.html ? html`<div class="screen-pad" dangerouslySetInnerHTML=${{ __html: state.html }}></div>` : null}
    ${state && state.text ? html`<div class="plain-row" style=${{ whiteSpace: "pre-wrap" }}>${state.text}</div>` : null}
    <div class="ow-box" style=${{ margin: "12px 14px" }}>
      <textarea ref=${ref} class="ow-textarea" style=${{ minHeight: "60px" }} placeholder="Send to ${(spec && spec.title) || name}"></textarea>
    </div>
    <button type="button" class="sheet-send" style=${{ margin: "0 14px 16px", width: "calc(100% - 28px)" }} onClick=${() => { ctx.runTool(plugin, name, ref.current.value); ref.current.value = ""; }}>Send</button>
  <//>`;
}
