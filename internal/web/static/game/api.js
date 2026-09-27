// api.js — thin fetch wrappers for the JSON API in docs/GAME_SCREEN.md §13.
// HTTP-level errors ({"error": "…"} bodies) come back as {ok:false}; a
// network failure (offline, DNS, CORS) throws, which callers turn into the
// "Can't reach the server. Retrying." line. Every route not yet built on the
// backend (unplan, search, read, contact, phases — milestones 4-5) still
// gets called exactly as §13 describes it — it just 404s until that lands,
// which callers treat like any other failed action. Reply… goes through
// `act` with `about` set, not a separate route — see game.js's comment.

async function handle(res) {
  let data = null;
  try {
    data = await res.json();
  } catch (e) {
    // no body (e.g. a proxy error page) — data stays null
  }
  if (res.status === 401) {
    location.href = "/";
    return { ok: false, status: 401, error: "no session" };
  }
  if (!res.ok) {
    return { ok: false, status: res.status, error: (data && data.error) || res.statusText };
  }
  return { ok: true, status: res.status, data };
}

function post(runId, path, body) {
  return fetch(`/api/run/${runId}/${path}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body || {}),
  }).then(handle);
}

export function getState(runId, since) {
  const url = `/api/run/${runId}` + (since != null ? `?since=${since}` : "");
  return fetch(url, { headers: { Accept: "application/json" } }).then(handle);
}

export const act = (runId, body) => post(runId, "act", body); // {text, about?, channel?, minutes}
export const work = (runId, body) => post(runId, "work", body); // {phase?, mode?, minutes, at_min?}
export const unplan = (runId, id) => post(runId, "unplan", { id });
export const answer = (runId, id, choice) => post(runId, "answer", { id, choice });
export const openApp = (runId, channel, more) => post(runId, "open", { channel, more });
export const coffee = (runId) => post(runId, "coffee", {});
export const sleep = (runId, body) => post(runId, "sleep", body); // {wake_at} — "HH:MM" off the native time input; the server resolves it against its own clock
export const wake = (runId) => post(runId, "wake", {});
export const search = (runId, q) => post(runId, "search", { q });
export const read = (runId, id) => post(runId, "read", { id });
export const contact = (runId, id) => post(runId, "contact", { id });
export const phases = (runId, ops) => post(runId, "phases", { ops });
export const home = (runId, widgets) => post(runId, "home", { widgets });
export const board = (runId, body) => post(runId, "board", body); // {op,id?,text?,src?,to?}
export const pin = (runId, key, pinned) => post(runId, "pin", { key, pinned });
export const pause = (runId) => post(runId, "pause", {});
export const resume = (runId) => post(runId, "resume", {});
export const exitRun = (runId, type, note) => post(runId, "exit", { type, note });

// tool's success body is {text, html} — not the run state — so it stays out
// of the {ok, data} pattern above's usual "data is the run" assumption.
export function tool(runId, plugin, name, input) {
  return post(runId, "tool", { plugin, tool: name, input });
}
