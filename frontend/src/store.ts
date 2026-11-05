import { computed, reactive, ref, shallowRef } from "vue";
import { api } from "./api";
import { byID, ticketsByID } from "./tickets";
import type { Board, Move, Ticket } from "./types";

const POLL_MS = 2000;

export const NO_TOKEN =
  "This page doesn't have the server's current token. Open the URL that sprintdown serve printed.";

// board is the last good /api/board response. Each response replaces it as a
// whole, so it's a shallow ref: nothing inside it is changed in place.
export const board = shallowRef<Board | null>(null);

// offline says why the last /api/board request failed, "" when it didn't.
export const offline = ref("");

// pending maps a ticket ID to its move in flight (see moves.ts). Every view
// shows it over the server's data until the move is answered.
export const pending = reactive(new Map<string, Move>());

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
    return m && serverIndex.value.get(t.id) === t ? { ...t, [m.field]: m.to } : t;
  });
}

// sortedTickets is every ticket as shown, in ID order. A move never changes
// the order, so it doesn't sort again.
const serverSorted = computed(() => [...loadedBoard.value.tickets].sort(byID));
export const sortedTickets = computed(() => shown(serverSorted.value));

// ticketIndex maps each ID to its ticket as shown.
export const ticketIndex = computed(() =>
  pending.size ? ticketsByID(shown(loadedBoard.value.tickets)) : serverIndex.value);

// setTicket puts one ticket the server sent, such as in a move's answer, on
// the board, before the next poll brings the rest.
export function setTicket(t: Ticket): void {
  const b = board.value;
  if (b) board.value = { ...b, tickets: b.tickets.map((x) => (x.path === t.path ? t : x)) };
}

// boardFetcher returns a function that asks for /api/board once and updates
// board and offline. It sends the last ETag, so an unchanged board is a 304.
// When calls overlap, an answer that comes after a newer call's is dropped,
// so a slow poll can't bring back a board from before a move, or a banner.
export function boardFetcher(get: typeof api = api): () => Promise<void> {
  let etag = "";
  let started = 0;
  let finished = 0;
  return async function fetchBoard() {
    const call = ++started;
    let res: Response;
    try {
      res = await get("/api/board", { headers: etag ? { "If-None-Match": etag } : {} });
    } catch {
      if (call < finished) return;
      finished = call;
      offline.value = "Can't reach the sprintdown server.";
      return;
    }
    if (call < finished) return;
    finished = call;
    try {
      if (res.status === 304) {
        offline.value = "";
        return;
      }
      if (res.status === 401) {
        offline.value = NO_TOKEN;
        return;
      }
      const fresh = await res.json().catch(() => null);
      if (!res.ok || !fresh) {
        throw new Error(fresh?.error || "unexpected response, " + res.status + " " + res.statusText);
      }
      offline.value = "";
      etag = res.headers.get("ETag") || "";
      board.value = fresh;
    } catch (err) {
      offline.value = "The sprintdown server failed: " + (err as Error).message + ".";
    }
  };
}

// refreshBoard asks for the board now. The poll and moves share it.
export const refreshBoard = boardFetcher();

// startPolling asks for the board now and every POLL_MS after each answer. A
// hidden tab stops polling, and catches up as soon as it's shown again.
export function startPolling(): void {
  let paused = false;
  const loop = async () => {
    await refreshBoard();
    if (document.hidden) paused = true;
    else setTimeout(loop, POLL_MS);
  };
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden && paused) {
      paused = false;
      loop();
    }
  });
  loop();
}
