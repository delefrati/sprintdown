import { computed, effectScope, onScopeDispose, onUnmounted, reactive, ref, shallowRef, watch, type EffectScope } from "vue";
import { api, post } from "./api";
import { epicColors } from "./epicColor";
import { byID, byRank, isDone, isEpic, ticketsByID, waitingOn, type Names } from "./tickets";
import { teamFields } from "./filters";
import type { Board, History, Place, Ticket } from "./types";

// WAIT_S is how long, in seconds, the page asks the server to hold its
// request for the board until the board changes (Prefer: wait). The server
// answers at once on a change, so an idle page asks a few times a minute.
const WAIT_S = 25;

// RETRY_MS is how long the page waits before it asks again after a request
// failed.
export const RETRY_MS = 2000;

export const NO_TOKEN =
  "This page doesn't have the server's current token. Open the URL that sprintdown serve printed.";

// board is the last good /api/board response. Each response replaces it as a
// whole, so it's a shallow ref: nothing inside it is changed in place.
export const board = shallowRef<Board | null>(null);

// names are the people setting's names, by handle, for the page to show next
// to owners' handles (see ownerText). It's empty before the board loads.
export const names = computed((): Names => board.value?.names ?? {});

// offline says why the last /api/board request failed, "" when it didn't.
export const offline = ref("");

// pending maps a ticket ID to its move in flight (see moves.ts). Every view
// shows it over the server's data until the move is answered.
export const pending = reactive(new Map<string, Place>());

// loadedBoard is the board for the views, which App shows only once it has
// loaded.
export const loadedBoard = computed((): Board => {
  if (!board.value) throw new Error("the board hasn't loaded yet");
  return board.value;
});

// serverIndex maps each ID to the server's ticket, the first one with that
// ID, which is the one a move changes.
export const serverIndex = computed(() => ticketsByID(loadedBoard.value.tickets));

// shown is tickets with the moves in flight made, for the views. It copies
// nothing while no move is in flight.
function shown(tickets: Ticket[]): Ticket[] {
  if (!pending.size) return tickets;
  return tickets.map((t) => {
    const m = pending.get(t.id);
    return m && serverIndex.value.get(t.id) === t ? { ...t, ...m.to } : t;
  });
}

// sortedTickets is every ticket as shown, in ID order. A move never changes
// the order, so it doesn't sort again.
const serverSorted = computed(() => [...loadedBoard.value.tickets].sort(byID));
export const sortedTickets = computed(() => shown(serverSorted.value));

// epicColorMap is the colors the epic tickets give their labels.
export const epicColorMap = computed(() => epicColors(loadedBoard.value));

// inOrder is the tickets of one list, in its order: by rank, with each card in
// flight where it was dropped, since its new rank isn't known yet.
export function inOrder(tickets: Ticket[]): Ticket[] {
  const list = [...tickets].sort(byRank);
  for (const [id, m] of pending) {
    const from = list.findIndex((t) => t.id === id);
    const below = m.after ? list.findIndex((t) => t.id === m.after) : -1;
    const above = m.before ? list.findIndex((t) => t.id === m.before) : -1;
    if (from < 0 || (below < 0 && above < 0)) continue;
    const [card] = list.splice(from, 1);
    const anchor = list.findIndex((t) => t.id === (below >= 0 ? m.after : m.before));
    list.splice(below >= 0 ? anchor + 1 : anchor, 0, card!);
  }
  return list;
}

// ticketIndex maps each ID to its ticket as shown.
export const ticketIndex = computed(() =>
  pending.size ? ticketsByID(shown(loadedBoard.value.tickets)) : serverIndex.value);

// isWaiting says t waits on another ticket, as the "waits on" tag on its card
// says: one it depends on isn't done or cancelled, and it isn't done itself.
export function isWaiting(t: Ticket): boolean {
  const b = loadedBoard.value;
  return !isDone(b, t.status) && waitingOn(b, t.depends_on, (id) => ticketIndex.value.get(id)?.status).length > 0;
}

// filterFields are the fields the team added to its tickets that the board and
// the List filter by (see filters.ts).
export const filterFields = computed(() => teamFields((board.value?.tickets ?? []).filter((t) => !isEpic(t))));

// setTicket puts one ticket the server sent, such as in a move's answer, on
// the board, before the next poll brings the rest.
export function setTicket(t: Ticket): void {
  const b = board.value;
  if (b) board.value = { ...b, tickets: b.tickets.map((x) => (x.path === t.path ? t : x)) };
}

// Got is one conditional GET's answer: a new body, the same as last time (a
// 304), a sentence saying why it failed, or stale: a newer call has already
// answered, so this one is dropped.
export type Got<T> = { body: T } | { same: true } | { error: string } | { stale: true };

// conditionalGet returns a function that asks for the JSON at path. It sends
// the ETag of the last body it returned, so an unchanged answer is a 304.
// Given wait, in seconds, it asks the server to hold the request until the
// answer changes, for at most that long (see design.md, Reading). When calls
// overlap, an answer that comes after a newer call's is stale, so
// a slow poll can't bring back data from before a move, or an error.
export function conditionalGet<T>(path: string, get: typeof api = api): (wait?: number) => Promise<Got<T>> {
  let etag = "";
  let started = 0;
  let finished = 0;
  async function ask(wait: number): Promise<[Got<T>, string]> {
    let res: Response;
    const headers: Record<string, string> = etag ? { "If-None-Match": etag } : {};
    if (etag && wait > 0) headers.Prefer = "wait=" + wait;
    try {
      // Without no-store the browser can line a request up behind the held one
      // for the same URL, for up to 20 s when the board doesn't change. The ETag
      // is sent by hand above, so a 304 still works.
      res = await get(path, { headers, cache: "no-store" });
    } catch {
      return [{ error: "Can't reach the sprintdown server." }, ""];
    }
    if (res.status === 304) return [{ same: true }, ""];
    if (res.status === 401) return [{ error: NO_TOKEN }, ""];
    const body = await res.json().catch(() => null);
    if (!res.ok || !body) {
      return [{ error: "The sprintdown server failed: " + (body?.error || "unexpected response, " + res.status + " " + res.statusText) + "." }, ""];
    }
    return [{ body }, res.headers.get("ETag") || ""];
  }
  return async (wait = 0) => {
    const call = ++started;
    const [got, tag] = await ask(wait);
    if (call < finished) return { stale: true };
    finished = call;
    if ("body" in got) etag = tag;
    return got;
  };
}

// boardFetcher returns a function that asks for /api/board once and updates
// board and offline. Given wait, the server holds the request until the board
// changes, for at most that many seconds.
export function boardFetcher(get: typeof api = api): (wait?: number) => Promise<void> {
  const getBoard = conditionalGet<Board>("/api/board", get);
  return async function fetchBoard(wait = 0) {
    const got = await getBoard(wait);
    if ("stale" in got) return;
    if ("error" in got) {
      offline.value = got.error;
      return;
    }
    offline.value = "";
    if ("body" in got) board.value = got.body;
  };
}

// refreshBoard asks for the board now. The poll and moves share it.
export const refreshBoard = boardFetcher();

// pullNow asks the server to pull from the remote now, then asks for the
// board. The usual case is a push from a terminal or an agent, then a switch
// to the board's tab, so the page does this when it comes back into view.
// A failed pull shows on the board, so its answer isn't looked at here.
export async function pullNow(): Promise<void> {
  try {
    await post("/api/pull", {});
  } catch {
    // the board's own request says why
  }
  await refreshBoard();
}

// startPolling asks for the board now, then again as soon as each answer
// comes. The server holds each request until the board changes, so a change
// shows at once. After a failed request it waits RETRY_MS. A hidden tab stops
// asking. When it's shown again, it asks for a pull, and catches up.
export function startPolling(fetchBoard: (wait?: number) => Promise<void> = refreshBoard): void {
  let paused = false;
  const loop = async () => {
    await fetchBoard(WAIT_S);
    if (document.hidden) paused = true;
    else setTimeout(loop, offline.value ? RETRY_MS : 0);
  };
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) return;
    pullNow();
    if (paused) {
      paused = false;
      loop();
    }
  });
  loop();
}

// history is the last good /api/history response, shared by the pages built
// on it, such as the charts and the reports. Moving between them asks for it
// again, but that's a 304, and the timelines built on it are reused.
// historyError says why the last request failed. now is
// the time, moved each minute while one of those pages is open, so the
// active sprint runs up to it.
export const history = shallowRef<History | null>(null);
export const historyError = ref("");
export const now = ref(Date.now());

let getHistory = conditionalGet<History>("/api/history");

// collaborators is who the server says can push to the repo, for the owner box's
// suggestions: null until it answers, and none when it can't say, which isn't an
// error. It can take a while, as the server may have to ask the git host.
export const collaborators = shallowRef<string[] | null>(null);
let askedCollaborators = false;

// loadCollaborators asks the server once, when an owner box first needs them. Only
// a request that didn't get through is tried again, the next time one does.
export async function loadCollaborators(): Promise<void> {
  if (askedCollaborators) return;
  askedCollaborators = true;
  try {
    const res = await api("/api/collaborators");
    collaborators.value = (res.ok && (await res.json()).collaborators) || [];
  } catch {
    askedCollaborators = false;
    collaborators.value = [];
  }
}

// forgetCollaborators drops the answer, for tests.
export function forgetCollaborators(): void {
  collaborators.value = null;
  askedCollaborators = false;
}

// forgetHistory drops the history and its ETag, for tests.
export function forgetHistory(): void {
  history.value = null;
  historyError.value = "";
  getHistory = conditionalGet<History>("/api/history");
}

async function refreshHistory(): Promise<void> {
  const got = await getHistory();
  if ("stale" in got) return;
  historyError.value = "error" in got ? got.error : "";
  if ("body" in got) history.value = got.body;
}

let users = 0;
let keeping: EffectScope | null = null;

// useHistory keeps history and now up to date while the calling page is
// open. Pages call it in setup. The history changes when the branch moves,
// which mostly brings a new board too, but not always, as when commits
// change files and change them back, so it's also asked for each minute. An
// unchanged one is a 304, which only costs the server a look at HEAD.
export function useHistory() {
  if (users++ === 0) {
    now.value = Date.now();
    keeping = effectScope(true);
    keeping.run(() => {
      const timer = setInterval(() => { now.value = Date.now(); }, 60 * 1000);
      onScopeDispose(() => clearInterval(timer));
      watch([board, now], refreshHistory, { immediate: true });
    });
  }
  onUnmounted(() => {
    if (--users === 0) {
      keeping?.stop();
      keeping = null;
    }
  });
  return { history, error: historyError, now };
}
