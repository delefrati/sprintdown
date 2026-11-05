// sprintdown read-only board. No build step: plain DOM, no innerHTML except the
// ticket body, which the server renders from markdown with raw HTML left out.
"use strict";

const POLL_MS = 2000;

let data = null;      // last /api/board response
let etag = "";
let offline = "";     // why the last /api/board request failed, "" when it didn't
let view = null;      // { refresh() } of the mounted view
let paused = false;   // polling stopped while the tab is hidden

// The startup token comes in the URL that `sprintdown serve` prints. Keep it so
// reloads and new tabs work, and take it out of the address bar so it isn't
// bookmarked or shared by accident. A restart makes a new one.
const TOKEN_KEY = "sprintdown.token";
const token = (() => {
  const params = new URLSearchParams(location.search);
  const fromURL = params.get("token");
  try {
    if (fromURL) localStorage.setItem(TOKEN_KEY, fromURL);
    else return localStorage.getItem(TOKEN_KEY) || "";
  } catch {
    // Storage can be off; the token from the URL still works for this page.
  }
  if (fromURL) {
    params.delete("token");
    history.replaceState(null, "", location.pathname + (params.size ? "?" + params : "") + location.hash);
  }
  return fromURL || "";
})();

// api calls the server with the token every API call must carry.
function api(path, headers = {}) {
  return fetch(path, { headers: { ...headers, "X-Sprintdown-Token": token } });
}

const NO_TOKEN = "This page doesn't have the server's current token. Open the URL that sprintdown serve printed.";

// ---- helpers ----------------------------------------------------------------

function el(tag, attrs, ...children) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v == null || v === false) continue;
    if (k === "class") e.className = v;
    else if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else if (k === "value") e.value = v;
    else e.setAttribute(k, v === true ? "" : v);
  }
  for (const c of children.flat(Infinity)) {
    if (c == null || c === false) continue;
    e.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
  return e;
}

function ticketHref(id) {
  return "#/ticket/" + encodeURIComponent(id);
}

function ticketLink(id) {
  return el("a", { href: ticketHref(id) }, id);
}

function statusTag(status) {
  return el("span", { class: "status" + (isDone(status) ? " done" : "") }, status);
}

function ownerText(owner) {
  return owner ? "@" + owner : "";
}

// boardTitle names the page after the repo, except on ticket pages, which use
// the ticket's title.
function boardTitle() {
  if (data && route().name !== "ticket") document.title = data.name + " · sprintdown";
}

// Sort by ID prefix, then by number, so SPD-2 comes before SPD-10.
function byID(a, b) {
  const pa = a.id.replace(/\d+$/, ""), pb = b.id.replace(/\d+$/, "");
  if (pa !== pb) return pa < pb ? -1 : 1;
  const na = parseInt((a.id.match(/(\d+)$/) || [])[1], 10);
  const nb = parseInt((b.id.match(/(\d+)$/) || [])[1], 10);
  if (na !== nb) return (isNaN(na) ? Infinity : na) - (isNaN(nb) ? Infinity : nb);
  return a.path < b.path ? -1 : 1;
}

function points(ts) {
  const sum = ts.reduce((s, t) => s + (t.points || 0), 0);
  return Math.round(sum * 100) / 100;
}

function isDone(status) {
  return data.done_statuses.includes(status);
}

function ticketsByID() {
  const m = new Map();
  for (const t of data.tickets) if (t.id && !m.has(t.id)) m.set(t.id, t);
  return m;
}

function sprintLabel(v) {
  if (v === "backlog") return "Backlog";
  if (v === "" || v == null) return "—";
  return /^\d+$/.test(v) ? "Sprint " + v : v;
}

function uniq(values) {
  return [...new Set(values.filter((v) => v !== "" && v != null))].sort();
}

// fillSelect replaces a select's options and keeps its value when it still exists.
function fillSelect(sel, options, value) {
  sel.replaceChildren(...options.map(([v, label]) => el("option", { value: v }, label)));
  sel.value = options.some(([v]) => v === value) ? value : options[0][0];
}

// ---- routing ----------------------------------------------------------------

function route() {
  const hash = location.hash.replace(/^#\/?/, "");
  const [path, query] = hash.split("?");
  const parts = path.split("/").map(decodeURIComponent);
  return { name: parts[0] || "board", arg: parts[1], params: new URLSearchParams(query || "") };
}

function mount() {
  if (!data) return;
  const r = route();
  for (const a of document.querySelectorAll("nav a")) {
    a.classList.toggle("active", a.dataset.view === r.name);
  }
  const app = document.getElementById("app");
  app.replaceChildren();
  if (r.name === "backlog") view = backlogView(app, r.params);
  else if (r.name === "ticket" && r.arg) view = ticketView(app, r.arg);
  else view = boardView(app, r.arg);
  window.scrollTo(0, 0);
}

// ---- banners ----------------------------------------------------------------

function renderBanners() {
  const box = document.getElementById("banners");
  box.replaceChildren();
  if (offline) {
    box.append(el("div", { class: "banner error" }, offline === NO_TOKEN ? offline : offline + " Retrying…"));
  }
  if (!data) return;
  if (data.error) {
    box.append(el("div", { class: "banner error" },
      "The files changed but couldn't be reloaded: " + data.error + ". Showing the last good load."));
  }
  if (data.problems.length) {
    box.append(el("details", { class: "banner warn" },
      el("summary", {}, data.problems.length === 1 ? "1 problem in the tickets" : data.problems.length + " problems in the tickets"),
      el("ul", {}, data.problems.map((p) =>
        el("li", {}, el("code", {}, p.path + (p.line ? ":" + p.line : "")), " ", p.msg)))));
  }
}

// ---- board ------------------------------------------------------------------

function boardView(app, arg) {
  const sprintSel = el("select", { "aria-label": "Sprint", onchange: () => { location.hash = "#/board/" + sprintSel.value; } });
  const info = el("div", { class: "sprint-info" });
  const columns = el("div", { class: "columns" });
  app.append(el("div", { class: "toolbar" }, sprintSel, info), columns);

  function refresh() {
    let sprint = arg;
    if (!sprint) sprint = data.current_sprint != null ? String(data.current_sprint) : "backlog";
    const opts = data.sprints.map((s) => [String(s.number),
      sprintLabel(String(s.number)) + (s.number === data.current_sprint ? " (current)" : "")]);
    opts.push(["backlog", "Backlog"]);
    if (!opts.some(([v]) => v === sprint)) opts.unshift([sprint, sprintLabel(sprint) + " (not in the sprints file)"]);
    fillSelect(sprintSel, opts, sprint);

    const ts = data.tickets.filter((t) => t.sprint === sprint).sort(byID);
    const sp = data.sprints.find((s) => String(s.number) === sprint);
    const done = ts.filter((t) => isDone(t.status));
    info.replaceChildren(...[
      sp ? el("span", {}, sp.start + " → " + sp.end) : null,
      sp && sp.goal ? el("span", { class: "goal" }, sp.goal) : null,
      el("span", { class: "muted" }, `${ts.length} tickets · ${points(done)} of ${points(ts)} points done`),
    ].filter(Boolean));

    const known = new Set(data.statuses);
    const cols = data.statuses.map((s) => [s, ts.filter((t) => t.status === s)]);
    const other = ts.filter((t) => !known.has(t.status));
    if (other.length) cols.push(["other", other]);
    const all = ticketsByID();
    columns.replaceChildren(...cols.map(([status, list]) => {
      const pts = points(list);
      return el("section", { class: "column" + (status === "other" ? " other" : "") },
        el("h2", {}, status === "other" ? "Unknown status" : status,
          el("span", { class: "count" }, list.length + (pts ? " · " + pts + " pts" : ""))),
        list.length ? list.map((t) => card(t, all)) : el("p", { class: "empty" }, "No tickets"));
    }));
  }
  refresh();
  return { refresh };
}

function card(t, all) {
  const waiting = t.depends_on.filter((d) => !all.has(d) || !isDone(all.get(d).status));
  return el("a", { class: "card", href: ticketHref(t.id) },
    el("div", { class: "card-id" }, t.id || t.path, t.status && !data.statuses.includes(t.status) ? " · " + t.status : ""),
    el("div", { class: "card-title" }, t.title || "(no title)"),
    el("div", { class: "card-meta" },
      t.owner ? el("span", {}, ownerText(t.owner)) : null,
      t.points != null ? el("span", { class: "pill" }, t.points + " pts") : null,
      t.epic ? el("span", { class: "pill epic" }, t.epic) : null,
      waiting.length && !isDone(t.status) ? el("span", { class: "pill wait" }, "waits on " + waiting.join(", ")) : null));
}

// ---- backlog ----------------------------------------------------------------

const FILTER_DEFAULTS = { sprint: "backlog", status: "", owner: "", epic: "", q: "" };

// searchText is a ticket's lowercased searchable text, built once per load:
// each /api/board response brings new ticket objects.
const searchTexts = new WeakMap();
function searchText(t) {
  let text = searchTexts.get(t);
  if (text === undefined) {
    text = [t.id, t.title, t.owner, t.epic, t.status, t.body].join("\n").toLowerCase();
    searchTexts.set(t, text);
  }
  return text;
}

function backlogView(app, params) {
  const f = {};
  for (const [k, v] of Object.entries(FILTER_DEFAULTS)) f[k] = params.get(k) ?? v;

  // Filters live in the URL, so a reload or a shared link keeps them.
  const save = () => {
    const p = new URLSearchParams();
    for (const [k, v] of Object.entries(f)) if (v !== FILTER_DEFAULTS[k]) p.set(k, v);
    history.replaceState(null, "", "#/backlog" + (p.size ? "?" + p : ""));
    results();
  };
  const select = (key, label) => el("select", { "aria-label": label, name: key,
    onchange: (e) => { f[key] = e.target.value; save(); } });
  const sel = {
    sprint: select("sprint", "Sprint"), status: select("status", "Status"),
    owner: select("owner", "Owner"), epic: select("epic", "Epic"),
  };
  const search = el("input", { type: "search", name: "q", placeholder: "Search ID, title, text…",
    "aria-label": "Search", value: f.q, oninput: (e) => { f.q = e.target.value; save(); } });
  // The plain backlog URL remounts the view with the defaults.
  const clear = el("button", { type: "button", onclick: () => { location.hash = "#/backlog"; } }, "Clear");
  const summary = el("p", { class: "muted summary" });
  const table = el("table", { class: "tickets" });
  app.append(el("div", { class: "toolbar" }, search, sel.sprint, sel.status, sel.owner, sel.epic, clear), summary, table);

  function options() {
    fillSelect(sel.sprint, [["backlog", "Backlog"], ["all", "All sprints"],
      ...data.sprints.map((s) => [String(s.number), sprintLabel(String(s.number))])], f.sprint);
    fillSelect(sel.status, [["", "Any status"], ...uniq([...data.statuses, ...data.tickets.map((t) => t.status)]).map((s) => [s, s])], f.status);
    fillSelect(sel.owner, [["", "Anyone"], ["-", "Unassigned"], ...uniq(data.tickets.map((t) => t.owner)).map((o) => [o, ownerText(o)])], f.owner);
    fillSelect(sel.epic, [["", "Any epic"], ["-", "No epic"], ...uniq(data.tickets.map((t) => t.epic)).map((e) => [e, e])], f.epic);
    // A value from the URL that no longer exists falls back to the first option.
    for (const k of Object.keys(sel)) f[k] = sel[k].value;
  }

  function matches(t, words) {
    if (f.sprint !== "all" && t.sprint !== f.sprint) return false;
    if (f.status && t.status !== f.status) return false;
    if (f.owner === "-" ? t.owner : f.owner && t.owner !== f.owner) return false;
    if (f.epic === "-" ? t.epic : f.epic && t.epic !== f.epic) return false;
    return words.every((w) => searchText(t).includes(w));
  }

  function results() {
    const words = f.q.toLowerCase().split(/\s+/).filter(Boolean);
    const ts = data.tickets.filter((t) => matches(t, words)).sort(byID);
    summary.textContent = `${ts.length} of ${data.tickets.length} tickets · ${points(ts)} points`;
    table.replaceChildren(
      el("thead", {}, el("tr", {}, ["ID", "Title", "Status", "Sprint", "Owner", "Points", "Epic", "Depends on"].map((h) => el("th", {}, h)))),
      el("tbody", {}, ts.length ? ts.map((t) => el("tr", {},
        el("td", { class: "id" }, t.id ? ticketLink(t.id) : t.path),
        el("td", {}, t.title),
        el("td", {}, statusTag(t.status)),
        el("td", {}, sprintLabel(t.sprint)),
        el("td", {}, ownerText(t.owner)),
        el("td", { class: "num" }, t.points ?? ""),
        el("td", {}, t.epic),
        el("td", {}, t.depends_on.flatMap((d, i) => [i ? ", " : null, ticketLink(d)])),
      )) : el("tr", {}, el("td", { colspan: 8, class: "empty" }, "No tickets match these filters"))));
  }

  function refresh() {
    options();
    results();
  }
  refresh();
  return { refresh };
}

// ---- ticket page ------------------------------------------------------------

function ticketView(app, id) {
  let alive = true;
  let t = null;     // last /api/tickets response
  let seen = null;  // this ticket's /api/board entry when t was fetched
  let calls = 0;    // refresh calls so far; only the latest one renders

  // refresh fetches the ticket again only when its own entry changed. Other
  // changes, such as a ticket that now depends on this one, only re-render.
  async function refresh() {
    const call = ++calls;
    const entry = JSON.stringify(data.tickets.find((x) => x.id === id) ?? null);
    if (!t || entry !== seen) {
      try {
        const res = await api("/api/tickets/" + encodeURIComponent(id));
        const fresh = await res.json();
        if (!res.ok) throw new Error(fresh.error || res.statusText);
        // A newer refresh started while this one waited: it renders instead,
        // so an older response can't overwrite a newer one.
        if (call !== calls) return;
        t = fresh;
        seen = entry;
      } catch (err) {
        if (call !== calls) return;
        if (alive) app.replaceChildren(el("p", {}, "Couldn't load " + id + ": " + err.message), el("p", {}, el("a", { href: "#/backlog?sprint=all" }, "Back to the backlog")));
        return;
      }
    }
    if (!alive) return;
    const all = ticketsByID();
    const blocks = data.tickets.filter((x) => x.depends_on.includes(t.id)).sort(byID);
    const depList = (ids) => ids.length ? el("ul", { class: "deps" }, ids.map((d) => el("li", {}, ticketLink(d),
      all.has(d) ? [" ", all.get(d).title, " ", statusTag(all.get(d).status)]
        : el("span", { class: "pill wait" }, "doesn't exist")))) : "—";
    const problems = data.problems.filter((p) => p.path === t.path);
    const field = (k, v) => [el("dt", {}, k), el("dd", {}, v === "" || v == null ? "—" : v)];
    const body = el("div", { class: "markdown" });
    body.innerHTML = t.body_html; // rendered by the server, raw HTML left out

    app.replaceChildren(el("article", { class: "ticket" },
      el("p", { class: "crumbs" }, el("a", { href: t.sprint === "backlog" ? "#/backlog" : "#/board/" + encodeURIComponent(t.sprint) }, sprintLabel(t.sprint)), " / ", t.id),
      el("h1", {}, t.title || "(no title)"),
      problems.length ? el("div", { class: "banner warn" }, el("ul", {}, problems.map((p) => el("li", {}, p.msg)))) : null,
      el("dl", { class: "fields" },
        field("Status", statusTag(t.status)),
        field("Sprint", sprintLabel(t.sprint)),
        field("Owner", ownerText(t.owner)),
        field("Points", t.points),
        field("Epic", t.epic),
        Object.entries(t.extra).map(([k, v]) => field(k, typeof v === "object" ? JSON.stringify(v) : String(v))),
        field("File", el("code", {}, t.path))),
      el("h2", {}, "Depends on"), depList(t.depends_on),
      el("h2", {}, "Blocks"), depList(blocks.map((x) => x.id)),
      el("hr"),
      body));
    document.title = t.id + " " + t.title + " · sprintdown";
  }
  app.append(el("p", { class: "muted" }, "Loading " + id + "…"));
  refresh();
  window.addEventListener("hashchange", () => { alive = false; }, { once: true });
  return { refresh };
}

// ---- data -------------------------------------------------------------------

async function poll() {
  let res;
  try {
    res = await api("/api/board", etag ? { "If-None-Match": etag } : {});
  } catch {
    setOffline("Can't reach the sprintdown server.");
    schedule();
    return;
  }
  try {
    if (res.status === 304) {
      setOffline("");
      return;
    }
    if (res.status === 401) {
      setOffline(NO_TOKEN);
      return;
    }
    const fresh = await res.json().catch(() => null);
    if (!res.ok || !fresh) throw new Error(fresh?.error || "unexpected response, " + res.status + " " + res.statusText);
    offline = "";
    etag = res.headers.get("ETag") || "";
    const first = !data;
    data = fresh;
    document.getElementById("repo-name").textContent = data.name;
    boardTitle();
    renderBanners();
    if (first) mount();
    else if (view) view.refresh();
  } catch (err) {
    setOffline("The sprintdown server failed: " + err.message + ".");
  } finally {
    schedule();
  }
}

function setOffline(msg) {
  if (offline !== msg) {
    offline = msg;
    renderBanners();
  }
}

// schedule polls again soon. A hidden tab stops polling, and catches up as
// soon as it's shown again.
function schedule() {
  if (document.hidden) paused = true;
  else setTimeout(poll, POLL_MS);
}

document.addEventListener("visibilitychange", () => {
  if (!document.hidden && paused) {
    paused = false;
    poll();
  }
});
window.addEventListener("hashchange", () => {
  mount();
  boardTitle();
});
poll();
