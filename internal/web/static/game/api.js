// api.js — thin fetch wrappers for the JSON API in docs/GAME_SCREEN.md §10.
// HTTP-level errors ({"error": "…"} bodies) come back as {ok:false}; a
// network failure (offline, DNS, CORS) throws, which callers turn into the
// "Can't reach the server. Retrying." line.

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

export function getState(runId, since) {
  const url = `/api/run/${runId}` + (since != null ? `?since=${since}` : "");
  return fetch(url, { headers: { Accept: "application/json" } }).then(handle);
}

export function postJSON(path, body) {
  return fetch(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body || {}),
  }).then(handle);
}

// postTool hits /tool, whose success body is {text, html} — not the run
// state — so it is kept separate from postJSON's callers.
export function postTool(runId, plugin, tool, input) {
  return postJSON(`/api/run/${runId}/tool`, { plugin, tool, input });
}
