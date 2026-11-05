import { computed, ref, shallowRef } from "vue";
import { api } from "./api";
import { byID, ticketsByID } from "./tickets";
import type { Board } from "./types";

const POLL_MS = 2000;

export const NO_TOKEN =
  "This page doesn't have the server's current token. Open the URL that sprintdown serve printed.";

// board is the last good /api/board response. Each response replaces it as a
// whole, so it's a shallow ref: nothing inside it is changed in place.
export const board = shallowRef<Board | null>(null);

// offline says why the last /api/board request failed, "" when it didn't.
export const offline = ref("");

// loadedBoard is the board for the views, which App shows only once it has
// loaded.
export const loadedBoard = computed((): Board => {
  if (!board.value) throw new Error("the board hasn't loaded yet");
  return board.value;
});

// sortedTickets is every ticket in ID order, sorted once per load.
export const sortedTickets = computed(() => [...loadedBoard.value.tickets].sort(byID));

// ticketIndex maps each ID to its ticket, built once per load.
export const ticketIndex = computed(() => ticketsByID(loadedBoard.value));

// boardFetcher returns a function that asks for /api/board once and updates
// board and offline. It sends the last ETag, so an unchanged board is a 304.
export function boardFetcher(get: typeof api = api): () => Promise<void> {
  let etag = "";
  return async function fetchBoard() {
    let res: Response;
    try {
      res = await get("/api/board", etag ? { "If-None-Match": etag } : {});
    } catch {
      offline.value = "Can't reach the sprintdown server.";
      return;
    }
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

// startPolling asks for the board now and every POLL_MS after each answer. A
// hidden tab stops polling, and catches up as soon as it's shown again.
export function startPolling(): void {
  const fetchBoard = boardFetcher();
  let paused = false;
  const loop = async () => {
    await fetchBoard();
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
