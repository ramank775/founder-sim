// board.js — the board itself: today's four watches, cards, the slot, and
// the Came-up pile. docs/GAME_SCREEN.md §2-§3, §5, §7. The HUD and run line
// live in hud.js.
import { html, useEffect, useRef, useState, Fragment } from "./dom.js";
import { postJSON } from "./api.js";
import {
  WATCH_NAMES,
  WATCH_LABELS,
  fuseForWatch,
  formatCountdown,
  formatUnderWay,
  truncate,
  sentences,
  sentenceDelayMs,
  prefersReducedMotion,
} from "./util.js";

const REDUCED = prefersReducedMotion();

// ---------- chips (§7) ----------

function Chips({ changes }) {
  if (!changes || !changes.length) return null;
  return html`<div class="chips">
    ${changes.map((c, i) => html`<span class="chip" style=${{ "--i": i }}>${c}</span>`)}
  </div>`;
}

// ---------- a landed card, revealing or settled (§3.5, §6) ----------

// Card is one persistent component for a beat's whole life on screen, from
// the moment it lands through every later render, so the reveal→settled
// transition never remounts the DOM node: a fresh mount is what replayed the
// stamp and chip animations (finding), and made every history card stamp at
// once on a reload (isLatest && isRevealing is false for those from their
// very first render, so revealNow is false and .landing is never applied).
function Card({ beat, ctx, isLatest, isRevealing }) {
  const setup = sentences(beat.setup || beat.text || "");
  const outcome = beat.rolled ? sentences(beat.outcome || "") : [];
  const all = [...setup, ...outcome];
  const revealNow = isLatest && isRevealing;

  const [shown, setShown] = useState(revealNow && !REDUCED ? 0 : all.length);
  const [manual, setManual] = useState(false);

  useEffect(() => {
    if (!revealNow || REDUCED || shown >= all.length) {
      if (revealNow && shown >= all.length) ctx.finishReveal(beat.n);
      return;
    }
    const pauseBeforeOutcome = beat.rolled && shown === setup.length ? 700 : 0;
    const delay = pauseBeforeOutcome + sentenceDelayMs(all[shown] || "");
    const t = setTimeout(() => setShown((n) => n + 1), delay);
    return () => clearTimeout(t);
  }, [shown, revealNow]);

  const finish = () => setShown(all.length);
  useEffect(() => {
    if (!revealNow) return;
    ctx.finishActiveReveal.value = finish;
    return () => {
      if (ctx.finishActiveReveal.value === finish) ctx.finishActiveReveal.value = null;
    };
  }, [revealNow]);

  const stillRevealing = revealNow && shown < all.length;
  const expanded = isLatest || manual || stillRevealing;
  const prose = stillRevealing
    ? all.slice(0, shown).join(" ")
    : [setup.join(" "), outcome.join(" ")].filter(Boolean).join(" ");

  // The article's own onClick (tap anywhere on the card, §3.5) stays; the
  // button below adds no handler of its own and simply lets its native click
  // (which Enter/Space already fire on a <button>) bubble up to it, so a
  // collapsed past-day card's headline becomes keyboard- and
  // screen-reader-reachable without a second, conflicting toggle (finding).
  return html`<article
    class="card ${expanded ? "" : "collapsed"} ${revealNow ? "landing" : ""}"
    onClick=${() => (stillRevealing ? finish() : setManual((v) => !v))}
  >
    <h4 class="stamp ${beat.rolled ? "rolled" : ""}" style=${{ "--rot": beat.rolled ? "2deg" : "0deg" }}>
      <button type="button" class="stamp-btn" aria-expanded=${expanded}>${beat.headline}</button>
    </h4>
    ${expanded
      ? html`${beat.action ? html`<p class="action">${beat.action}</p>` : null}
          <p class="prose">${prose}</p>`
      : null}
    ${!stillRevealing ? html`<${Chips} changes=${beat.changes} />` : null}
  </article>`;
}

// ---------- the slot: writing a move (§3.2, §7) ----------

function Slot({ ctx, w, restore }) {
  const draft = ctx.draft;
  const paused = ctx.state.value.clock.paused;
  const cap = 4 - w;
  const openPapers = ctx.state.value.came_up || [];
  const ref = useRef(null);

  useEffect(() => {
    ctx.slotInputRef.current = ref.current;
    // "Give it" is a count of watches from this one; a Slot for a new watch
    // is a fresh mount (the previous watch's Slot already unmounted), so a
    // choice left over from an earlier watch would otherwise keep its
    // number but silently point at a different, later watch (finding).
    draft.watches.value = 0;
    if (restore && !draft.text.value) {
      draft.text.value = restore.text || "";
      draft.about.value = restore.about || "";
    }
    return () => {
      if (ctx.slotInputRef.current === ref.current) ctx.slotInputRef.current = null;
    };
  }, []);

  function onKeyDown(e) {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      go();
    }
  }

  async function go() {
    const text = draft.text.value.trim();
    if (!text || ctx.posting.value || paused) return;
    ctx.posting.value = true;
    const body = { text };
    if (draft.about.value) body.about = draft.about.value;
    if (draft.watches.value) body.watches = draft.watches.value;
    const seq = ctx.beginRequest();
    try {
      const res = await postJSON(`/api/run/${ctx.runId}/act`, body);
      if (res.ok) {
        ctx.applyResponse(res.data, seq);
        draft.text.value = "";
        draft.about.value = "";
        draft.watches.value = 0;
        ctx.saveDraft();
      } else {
        ctx.announceError(res.error || "That didn't go through.");
      }
    } catch (e) {
      ctx.setNetError(true);
    } finally {
      ctx.posting.value = false;
    }
  }

  const giveIt = [{ v: 0, label: "As long as it takes" }];
  for (let k = 1; k <= cap; k++) {
    giveIt.push({ v: k, label: k === 1 ? "This watch" : `Through ${WATCH_NAMES[w + k - 1]}` });
  }

  return html`<div class="slot">
    ${restore
      ? html`<p class="slot-error">The narrator didn't answer (${restore.error}). Nothing happened.</p>`
      : null}
    <textarea
      ref=${ref}
      class="slot-input"
      placeholder="In your own words"
      aria-label="Your move, ${WATCH_NAMES[w]}"
      maxlength="2000"
      value=${draft.text.value}
      onInput=${(e) => {
        draft.text.value = e.target.value;
        ctx.saveDraft();
      }}
      onKeyDown=${onKeyDown}
    ></textarea>
    <div class="slot-row">
      <select
        aria-label="About"
        value=${draft.about.value}
        onChange=${(e) => (draft.about.value = e.target.value)}
      >
        <option value="">About</option>
        ${openPapers.map((p) => html`<option value=${p.id}>${truncate(p.text, 40)}</option>`)}
      </select>
      <select
        aria-label="Give it"
        value=${draft.watches.value}
        onChange=${(e) => (draft.watches.value = Number(e.target.value))}
      >
        ${giveIt.map((o) => html`<option value=${o.v}>${o.label}</option>`)}
      </select>
      <button
        type="button"
        class="go"
        disabled=${paused || ctx.posting.value || !draft.text.value.trim()}
        onClick=${go}
      >
        ${paused ? "Paused" : "Go"}
      </button>
    </div>
  </div>`;
}

function UnderWayCard({ acting, ctx }) {
  const line = formatUnderWay(acting, ctx.serverNowMs(), ctx.state.value.clock.time_scale_ms);
  return html`<article class="card face-down">
    <p class="under-way">${line}</p>
    <p class="action">${acting.text}</p>
  </article>`;
}

// ---------- one watch row (§2, §6) ----------

// WatchRow draws one watch of a day's board. `past` marks a day the player
// explicitly stepped back to from the run line (§12 build step 5): dimmed,
// with a "Today" button above the board. `readOnly` is broader — any board
// that is not showing state.day right now, which also covers a beat
// revealing from a day dawn has already moved past (Board's own boardDay
// fallback) — and is what actually gates today's live mechanics: no fuse, no
// slot, no under-way card, and an unplayed watch reads as gone rather than
// ahead, since "ahead" only means something on the live day (finding).
function WatchRow({ ctx, w, active, boardDay, past, readOnly }) {
  const state = ctx.state.value;
  const beats = ctx.beats.value.filter((b) => b.day === boardDay);
  const acting = state.acting;
  const primary = beats.find((b) => (b.kind === "move" || b.kind === "look") && b.watch === w);
  const covering = beats.find(
    (b) => (b.kind === "move" || b.kind === "look") && b.watch < w && w < b.watch + Math.max(1, b.cost || 1)
  );
  const side = beats.filter((b) => (b.kind === "arrival" || b.kind === "system") && b.watch === w);
  const latestPrimaryN = beats
    .filter((b) => b.kind === "move" || b.kind === "look")
    .reduce((m, b) => Math.max(m, b.n), -1);

  let body = null;
  let rowClass = "";
  let srExtra = "";
  const isActive = !readOnly && w === active;

  if (covering) {
    rowClass = "covered";
    body = html`<div class="bar" aria-hidden="true"></div>`;
    srExtra = `${WATCH_NAMES[w]}, taken by the move above`;
  } else if (!readOnly && acting && acting.error === "" && acting.watch === w) {
    body = html`<${UnderWayCard} acting=${acting} ctx=${ctx} />`;
  } else if (primary) {
    body = html`<${Card}
      beat=${primary}
      ctx=${ctx}
      isLatest=${!past && primary.n === latestPrimaryN}
      isRevealing=${!past && ctx.revealing.value === primary.n}
    />`;
  } else if (isActive) {
    const restore = acting && acting.error !== "" && acting.watch === w ? acting : null;
    body = html`<${Slot} ctx=${ctx} w=${w} restore=${restore} />`;
  } else if (readOnly || w < active) {
    rowClass = "gone";
    srExtra = `${WATCH_NAMES[w]}, gone`;
  } else {
    rowClass = "ahead";
  }

  return html`<li class="watch ${rowClass}">
    <h3>
      ${WATCH_LABELS[w]}
      ${isActive
        ? html`<${Fragment}>
            <span class="fuse" role="timer">
              <span class="fuse-fill" style=${{ width: `${fuseForWatch(state.clock, ctx.serverNowMs(), w) * 100}%` }}></span>
            </span>
            <span class="fuse-time">${formatCountdown(ctx.countdownFor(w), w)}</span>
          </${Fragment}>`
        : null}
    </h3>
    ${srExtra ? html`<span class="sr-only">${srExtra}</span>` : null}
    ${side.map(
      (b, i) => html`<p class="arrival" style=${{ "--i": i }} key=${b.n}>◆ ${b.setup}${b.from ? html`<span class="muted"> · ${b.from}</span>` : null}</p>`
    )}
    ${body}
  </li>`;
}

export function Board({ ctx }) {
  const state = ctx.state.value;
  if (!state) return null;
  const active = ctx.activeWatch();
  // While a beat is revealing, draw the board for that beat's day: a move
  // played late in a watch (or with a slow model) can land after dawn has
  // already moved state.day on, and would otherwise never appear (finding).
  const revBeat = ctx.revealing.value >= 0 ? ctx.beats.value.find((b) => b.n === ctx.revealing.value) : null;
  const viewing = ctx.viewedDay.value;
  const past = viewing != null && viewing !== state.day;
  const boardDay = past ? viewing : revBeat ? revBeat.day : state.day;
  // readOnly is broader than past (see WatchRow): also true while revealing
  // a beat whose day dawn has since moved past, even though the player never
  // stepped back (finding).
  const readOnly = boardDay !== state.day;
  // .board-wrap, not .board, is the grid child game.css places in the left
  // column at >=1024px — the past-day bar needed a place above the <ol>
  // without moving it out from under that placement (finding).
  return html`<div class="board-wrap">
    ${past
      ? html`<div class="past-bar">
          <strong>Day ${boardDay}</strong>
          <button type="button" class="ghost" onClick=${() => (ctx.viewedDay.value = null)}>Today</button>
        </div>`
      : null}
    <ol class="board ${state.clock.paused ? "paused" : ""} ${past ? "past" : ""}" aria-label=${past ? `Day ${boardDay}, read-only` : `Day ${boardDay}`}>
      ${[0, 1, 2, 3].map(
        (w) => html`<${WatchRow} ctx=${ctx} w=${w} active=${active} boardDay=${boardDay} past=${past} readOnly=${readOnly} />`
      )}
    </ol>
  </div>`;
}

// ---------- came up pile (§5, §7) ----------

export function Pile({ ctx }) {
  const state = ctx.state.value;
  if (!state || !state.came_up || !state.came_up.length) return null;
  const hasActiveMove = !!(state.acting && state.acting.error === "");

  async function letGo(id) {
    const seq = ctx.beginRequest();
    const res = await postJSON(`/api/run/${ctx.runId}/todo`, { id, action: "let_go" });
    if (res.ok) ctx.applyResponse(res.data, seq);
    else ctx.announceError(res.error || "Could not let that go.");
  }

  function takeUp(p) {
    if (hasActiveMove) return;
    ctx.draft.about.value = p.id;
    // A past day may have no Slot mounted at all; return to today first (or
    // the paper is silently attached with nothing visible happening), then
    // focus once that render has landed (finding).
    ctx.viewedDay.value = null;
    requestAnimationFrame(() => ctx.slotInputRef.current && ctx.slotInputRef.current.focus());
  }

  return html`<section class="pile">
    <h3>Came up</h3>
    <ul>
      ${state.came_up.map((p) => {
        const aged = state.day - p.day >= 3;
        // The paper attached to a move already under way can't be let go
        // (the server refuses it with 409); disable it rather than leaving
        // the click to silently do nothing (finding).
        const attachedToActing = hasActiveMove && state.acting.about === p.id;
        return html`<li class="paper ${aged ? "aged" : ""}">
          <p>${p.text}</p>
          <p class="muted small">day ${p.day}${p.from ? " · " + p.from : ""}</p>
          <button type="button" disabled=${hasActiveMove} onClick=${() => takeUp(p)}>Take it up</button>
          <button type="button" class="ghost" disabled=${attachedToActing} onClick=${() => letGo(p.id)}>Let it go</button>
        </li>`;
      })}
    </ul>
  </section>`;
}
