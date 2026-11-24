// Helpers for showing tickets, shared by the views.
import type { Board, Local, Ticket } from "./types";

// ticketPath is a ticket page's route. An empty ID gives a path no route
// matches, which shows the board.
export function ticketPath(id: string): string {
  return "/ticket/" + encodeURIComponent(id);
}

// boardPath is a sprint's board, including the backlog's.
export function boardPath(sprint: string): string {
  return "/board/" + encodeURIComponent(sprint);
}

// chartsPath is a sprint's charts.
export function chartsPath(sprint: string): string {
  return "/charts/" + encodeURIComponent(sprint);
}

// reportPath is a sprint's report.
export function reportPath(sprint: string): string {
  return "/reports/sprint/" + encodeURIComponent(sprint);
}

// epicPath is an epic's report, or the list of epics for "".
export function epicPath(epic: string): string {
  return "/reports/epic" + (epic ? "/" + encodeURIComponent(epic) : "");
}

// sprintPath is where a sprint's tickets are listed: the List for the backlog,
// else the sprint's board.
export function sprintPath(sprint: string): string {
  return sprint === "backlog" ? "/list?scope=backlog" : boardPath(sprint);
}

// Names maps a handle to the name the people setting gives it.
export type Names = Readonly<Record<string, string>>;

// ownerName is the name the people setting gives a handle, "" when it gives
// none, or gives the handle itself. Only names[owner]'s own key counts, so a
// handle such as "constructor" has no name.
export function ownerName(owner: string, names?: Names): string {
  const name = names && Object.hasOwn(names, owner) ? names[owner]!.trim() : "";
  return name === owner ? "" : name;
}

// ownerText is how an owner shows: "Alice Smith (@alice)" with a name,
// "@alice" without one, and "" for no owner.
export function ownerText(owner: string, names?: Names): string {
  if (!owner) return "";
  const name = ownerName(owner, names);
  return name ? `${name} (@${owner})` : "@" + owner;
}

export function sprintLabel(v: string | null | undefined): string {
  if (v === "backlog") return "Backlog";
  if (v === "" || v == null) return "—";
  return /^\d+$/.test(v) ? "Sprint " + v : v;
}

export function isDone(b: Board, status: string): boolean {
  return b.done_statuses.includes(status);
}

// isEpic says whether a ticket is an epic: type: epic in its frontmatter. Its title
// is the label other tickets carry. It isn't work in a sprint, so the board, the
// List and every chart leave it out, wherever it says it is.
export function isEpic(t: { extra?: Record<string, unknown> }): boolean {
  return t.extra?.type === "epic";
}

// inNoList says a ticket has no place in a list: it can't be dragged, or be a
// drop's neighbour. A cancelled ticket and an epic haven't.
export function inNoList(b: Board, t: Ticket): boolean {
  return isCancelled(b, t.status) || isEpic(t);
}

// isCancelled says whether a status is a cancelled one. A cancelled ticket is
// neither done nor open: it's left out of the board, the charts and the reports.
export function isCancelled(b: Board, status: string): boolean {
  return b.cancelled_statuses.includes(status);
}

function idNumber(id: string): number {
  const n = parseInt((id.match(/(\d+)$/) || [])[1] ?? "", 10);
  return isNaN(n) ? Infinity : n;
}

// byID sorts by ID prefix, then by number, so SPD-2 comes before SPD-10.
export function byID(a: Pick<Ticket, "id" | "path">, b: Pick<Ticket, "id" | "path">): number {
  const pa = a.id.replace(/\d+$/, ""), pb = b.id.replace(/\d+$/, "");
  if (pa !== pb) return pa < pb ? -1 : 1;
  const na = idNumber(a.id), nb = idNumber(b.id);
  if (na !== nb) return na - nb;
  return a.path < b.path ? -1 : 1;
}

// byRank is the order of a list of tickets: by rank, lowest first, then the
// tickets without one, by ID. The server sorts the same way (tickets.CompareRank).
export function byRank(a: Ticket, b: Ticket): number {
  const ra = a.rank ?? null, rb = b.rank ?? null;
  if (ra !== null && rb === null) return -1;
  if (ra === null && rb !== null) return 1;
  if (ra !== null && rb !== null && ra !== rb) return ra - rb;
  return byID(a, b);
}

// points adds up the points of tickets, or of anything else with points,
// such as a ticket's part in a sprint's chart. Sums are rounded to hundredths,
// so 0.1 + 0.2 shows as 0.3.
export function points(ts: { points?: number | null }[]): number {
  return roundPoints(ts.reduce((s, t) => s + (t.points || 0), 0));
}

export function roundPoints(n: number): number {
  return Math.round(n * 100) / 100;
}

// pointCount is "1 point" or "n points".
export function pointCount(n: number): string {
  return n + (n === 1 ? " point" : " points");
}

// ticketCount is "1 ticket" or "n tickets".
export function ticketCount(n: number): string {
  return n + (n === 1 ? " ticket" : " tickets");
}

// formatTime shows a time to the second in the viewer's locale, such as in a
// list of changes, where commits can be seconds apart.
const dateTime = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "medium" });
export function formatTime(t: number): string {
  return dateTime.format(t);
}

// localText says how a ticket the user's clone changed differs from what's
// pushed to remote, such as "done here, todo on origin/main". It's "" for a
// ticket the clone didn't change.
export function localText(t: Ticket, remote = "the remote"): string {
  const l = t.local;
  if (!l) return "";
  if (l.deleted) return `deleted here, still on ${remote}`;
  if (l.unparsed) return `doesn't parse here, shown as on ${remote}`;
  const r = l.remote;
  if (!r) return `new here, not on ${remote}`;
  const diffs: string[] = [];
  if (t.status !== r.status) diffs.push(`${t.status} here, ${r.status} on ${remote}`);
  if (t.sprint !== r.sprint) diffs.push(`${sprintLabel(t.sprint)} here, ${sprintLabel(r.sprint)} on ${remote}`);
  return diffs.length ? diffs.join("; ") : `edited here, not on ${remote}`;
}

// HELD says what each kind of change not pushed yet is.
const HELD: Record<string, string> = {
  committed: "committed, not pushed",
  edited: "edited, not committed",
  new: "new, not committed",
};

// heldText says how the user's clone holds t's change, such as "edited, not
// committed", or "" when the board doesn't know.
export function heldText(t: Ticket): string {
  return (t.local?.kinds ?? []).map((k) => HELD[k] ?? k).join("; ");
}

// ticketsByID maps each ID to its first ticket. A duplicate ID is a problem
// the checker reports.
export function ticketsByID(tickets: Ticket[]): Map<string, Ticket> {
  const m = new Map<string, Ticket>();
  for (const t of tickets) if (t.id && !m.has(t.id)) m.set(t.id, t);
  return m;
}

// waitingOn lists the tickets in deps that don't exist or aren't done. A
// cancelled ticket won't get done, so nothing waits on it.
// statusOf gives a ticket's status by ID, undefined when there's none, such
// as the first ticket with that ID's (see ticketsByID).
export function waitingOn(b: Board, deps: string[], statusOf: (id: string) => string | undefined): string[] {
  return deps.filter((d) => {
    const status = statusOf(d);
    return status === undefined || !(isDone(b, status) || isCancelled(b, status));
  });
}

// uniq returns the distinct non-empty values, sorted.
export function uniq(values: (string | null | undefined)[]): string[] {
  return [...new Set(values.filter((v): v is string => v !== "" && v != null))].sort();
}

// ownerSuggestions is the handles the owner box offers, without duplicates: those
// on the tickets, then the people setting's, then the repo's collaborators.
export function ownerSuggestions(tickets: Ticket[], people: string[] = [], collaborators: string[] = []): string[] {
  return [...new Set([...uniq(tickets.map((t) => t.owner)), ...people, ...collaborators])];
}

// epicSuggestions is what the epic box offers: the open epic tickets' titles, then
// the labels in use that have no epic ticket. A closed epic isn't offered, and a
// cancelled ticket is in no epic.
export function epicSuggestions(b: Board): string[] {
  const epics = b.tickets.filter(isEpic);
  const closed = (t: Ticket) => isDone(b, t.status) || isCancelled(b, t.status);
  const titles = new Set(epics.map((t) => t.title));
  const labels = uniq(b.tickets.filter((t) => !isEpic(t) && !isCancelled(b, t.status)).map((t) => t.epic));
  return [...new Set([...uniq(epics.filter((t) => !closed(t)).map((t) => t.title)), ...labels.filter((l) => !titles.has(l))])];
}

// epicHint says what happens with the label typed in an epic box, "" when it's
// one of the suggestions or empty. Labels are free text, so it can still be saved.
export function epicHint(b: Board, typed: string): string {
  const label = typed.trim();
  if (!label || epicSuggestions(b).includes(label)) return "";
  if (b.tickets.some((t) => isEpic(t) && t.title === label)) return "Closed epic: this label's epic ticket is done or cancelled.";
  if (b.tickets.some((t) => t.epic === label)) return ""; // only on cancelled tickets, so no new epic is made
  return b.ids_by_hand
    ? "New label: id_pattern is set, so sprintdown can't pick an ID and no epic ticket is made."
    : "New epic: saving makes an epic ticket for this label.";
}

// searchText is a ticket's lowercased searchable text, built once per load:
// each /api/board response brings new ticket objects.
const searchTexts = new WeakMap<Ticket, string>();
export function searchText(t: Ticket): string {
  let text = searchTexts.get(t);
  if (text === undefined) {
    text = [t.id, t.title, t.owner, t.epic, t.status, t.body].join("\n").toLowerCase();
    searchTexts.set(t, text);
  }
  return text;
}

// searchWords is a search as the lowercased words a ticket must all have, in any
// order, as the board and the List search.
export function searchWords(q: string): string[] {
  return q.toLowerCase().split(/\s+/).filter(Boolean);
}

// matchesSearch says whether t has every one of words in its searchable text.
export function matchesSearch(t: Ticket, words: string[]): boolean {
  return words.every((w) => searchText(t).includes(w));
}

// NO_EPIC stands for tickets with no epic in an epic filter.
export const NO_EPIC = "-";

// matchesEpic says whether t passes an epic filter: "" is any epic, NO_EPIC none.
export function matchesEpic(t: Ticket, epic: string): boolean {
  return epic === NO_EPIC ? !t.epic : !epic || t.epic === epic;
}

// epicChoices are an epic filter's choices, as [value, label]: any, none, then
// each epic the tickets have.
export function epicChoices(tickets: Ticket[]): [string, string][] {
  return [["", "Any epic"], [NO_EPIC, "No epic"], ...uniq(tickets.map((t) => t.epic)).map((e): [string, string] => [e, e])];
}

// SHARED_FILTERS are the filters the board and the List both have, with the
// same names in their URLs, so going from one to the other keeps them. The
// owner isn't one: the board picks several, the List one.
export const SHARED_FILTERS = ["q", "epic"] as const;

// sharedFilters is the part of a URL's query a view passes on to the other.
export function sharedFilters(query: Record<string, unknown>): Record<string, string> {
  const out: Record<string, string> = {};
  for (const k of SHARED_FILTERS) {
    const v = query[k];
    if (typeof v === "string" && v) out[k] = v;
  }
  return out;
}

// fieldValue shows a frontmatter value: "—" for none, a list of plain values
// as its items, and other structured values as JSON.
export function fieldValue(v: unknown): string {
  if (v == null || v === "") return "—";
  if (Array.isArray(v) && v.every((x) => x === null || typeof x !== "object")) return v.length ? v.join(", ") : "—";
  if (typeof v === "object") return JSON.stringify(v);
  return String(v);
}

const units: [Intl.RelativeTimeFormatUnit, number][] = [
  ["year", 365 * 24 * 3600], ["month", 30 * 24 * 3600], ["week", 7 * 24 * 3600],
  ["day", 24 * 3600], ["hour", 3600], ["minute", 60],
];
const relative = new Intl.RelativeTimeFormat("en", { numeric: "auto" });

// timeAgo says how long ago iso was, such as "2 days ago" or "just now".
export function timeAgo(iso: string, now: number = Date.now()): string {
  const secs = Math.round((new Date(iso).getTime() - now) / 1000);
  for (const [unit, size] of units) {
    if (Math.abs(secs) >= size) return relative.format(Math.trunc(secs / size), unit);
  }
  return "just now";
}

// syncLabel is the Sync button's label: what a click brings in and sends out.
export function syncLabel(l: Local): string {
  return `Sync with ${l.remote}: ${l.sync_in ?? 0} in, ${l.sync_out ?? 0} out`;
}

// syncNote says what a sync goes through, beyond the label, or "" when there's
// nothing to add.
export function syncNote(l: Local): string {
  const parts: string[] = [];
  if (l.sync_out) {
    parts.push(l.sync_in
      ? `Your commits are rebased onto ${l.remote}, then pushed: only ticket changes go out.`
      : "Only ticket changes go out, as your clone has them committed.");
  }
  if (l.sync_other === 1) parts.push("1 file other than tickets comes along too.");
  else if (l.sync_other) parts.push(`${l.sync_other} files other than tickets come along too.`);
  return parts.join(" ");
}

// sprintChoices are the scopes to choose from: every sprint in the sprints file's
// order, each with its state, then Backlog. shown, the one open, is there even when
// the sprints file doesn't have it.
export function sprintChoices(b: Board, shown: string): [string, string][] {
  const choices = b.sprints.map((s): [string, string] => {
    const state = s.number === b.current_sprint ? "current" : s.state;
    return [String(s.number), sprintLabel(String(s.number)) + (state ? ` (${state})` : "")];
  });
  choices.push(["backlog", "Backlog"]);
  if (!choices.some(([v]) => v === shown)) choices.unshift([shown, sprintLabel(shown) + " (not in the sprints file)"]);
  return choices;
}

// isClosedSprint says whether the sprint or Backlog v is a closed sprint.
export function isClosedSprint(b: Board, v: string): boolean {
  return b.sprints.some((s) => String(s.number) === v && s.state === "closed");
}

// pullWhy and pushWhy say why the switches aren't doing their job, "" when
// there's nothing to say.
export function pullWhy(l: Local | undefined): string {
  return l?.auto_pull && l.auto_pull_why ? `Not pulling: ${l.auto_pull_why.replace(/\.$/, "")}.` : "";
}
export function pushWhy(l: Local | undefined): string {
  return l?.auto_push && l.auto_push_why ? `Not pushing: ${l.auto_push_why.replace(/\.$/, "")}.` : "";
}
