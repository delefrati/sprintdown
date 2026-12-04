// Selecting several cards, to drag them together or act on them from a menu.
// Moves are in moves.ts, which uses this.
import { computed, onMounted, onUnmounted, reactive, shallowRef, watch } from "vue";
import { inOrder, pending } from "./store";
import { inNoList, sprintLabel } from "./tickets";
import type { Board, PlaceAll, Ticket } from "./types";

// selected is the IDs of the cards selected. It's kept by ID, since each poll
// brings new ticket objects.
export const selected = reactive(new Set<string>());

// lastClicked is the card a Shift and click's range starts from.
let lastClicked = "";

// shownLists gets the lists the page shows now, such as a board's columns.
const shownLists = shallowRef<() => Ticket[][]>(() => []);

// selectedTickets is the cards selected, in the order the page shows them.
export const selectedTickets = computed(() => shownLists.value().flat().filter((t) => selected.has(t.id)));

// menu is where the right-click menu is open, null while it's closed.
export const menu = shallowRef<{ x: number; y: number } | null>(null);

export function clearSelection(): void {
  selected.clear();
  lastClicked = "";
}

// selectClick is a click on a card in list. Ctrl or Cmd and click adds or removes
// it, and Shift and click selects the range from the last card clicked. Any other
// click is left alone, and opens the ticket.
export function selectClick(e: MouseEvent, t: Ticket, list: Ticket[]): void {
  const add = e.ctrlKey || e.metaKey;
  if (!add && !e.shiftKey) return;
  e.preventDefault();
  if (!t.id) return;
  if (e.shiftKey) {
    const from = list.findIndex((x) => x.id === lastClicked);
    const to = list.findIndex((x) => x.id === t.id);
    const range = from < 0 ? [t] : list.slice(Math.min(from, to), Math.max(from, to) + 1);
    for (const x of range) if (x.id) selected.add(x.id);
    window.getSelection()?.removeAllRanges(); // Shift and click also selects text
  } else if (!selected.delete(t.id)) {
    selected.add(t.id);
  }
  lastClicked = t.id;
}

// openMenu is a right-click on a card. On a selected card the menu acts on the
// whole selection, and any other card becomes the selection. The card's ID, or a
// link in a row of the List, is left to the browser before this, so its menu can
// copy the link or open it in a new tab.
export function openMenu(e: MouseEvent, t: Ticket): void {
  if (!t.id) return;
  e.preventDefault();
  if (!selected.has(t.id)) {
    clearSelection();
    selected.add(t.id);
  }
  lastClicked = t.id;
  menu.value = { x: e.clientX, y: e.clientY };
}

// useSelection keeps the selection for a page while it's open. lists gets the
// lists it shows: a card that leaves them, as when a filter hides it, leaves the
// selection, unless it's only in flight. Esc closes the menu, or else clears the
// selection, and so does a plain click outside the cards and the menu. With Ctrl,
// Cmd or Shift held, a click that misses a card leaves the selection as it is.
export function useSelection(lists: () => Ticket[][]): void {
  shownLists.value = lists;
  watch(() => [lists().flat().map((t) => t.id), pending.size] as const, ([ids]) => {
    const shown = new Set(ids);
    for (const id of selected) if (!shown.has(id) && !pending.has(id)) selected.delete(id);
  });
  const onKey = (e: KeyboardEvent) => {
    if (e.key !== "Escape") return;
    if (menu.value) menu.value = null;
    else clearSelection();
  };
  const onClick = (e: MouseEvent) => {
    if (e.ctrlKey || e.metaKey || e.shiftKey) return;
    if (!(e.target as Element).closest(".card, .tickets tbody.rows tr, .selection-menu")) clearSelection();
  };
  onMounted(() => {
    document.addEventListener("keydown", onKey);
    document.addEventListener("click", onClick);
  });
  onUnmounted(() => {
    document.removeEventListener("keydown", onKey);
    document.removeEventListener("click", onClick);
    // The next page has already set up by now, when it's one with a selection too.
    if (shownLists.value === lists) shownLists.value = () => [];
    menu.value = null;
    clearSelection();
  });
}

// Sent is a card an action moves, and the status and sprint it has after.
export interface Sent {
  ticket: Ticket;
  to: { status: string; sprint: string };
}

// sendTo is what sending cards to a sprint or the backlog posts: each keeps its
// status, at the bottom of its list there. The backlog is one list; a sprint has
// one for each status.
export function sendTo(cards: Ticket[], sprint: string): { sent: Sent[]; where: PlaceAll } {
  return {
    sent: cards.map((t) => ({ ticket: t, to: { status: t.status, sprint } })),
    where: { list: sprint === "backlog" ? "sprint" : "column", at: "bottom" },
  };
}

// MenuItem is one item of the right-click menu: why is set when it's off, and
// sent and where are what it posts.
export interface MenuItem {
  label: string;
  why: string;
  sent: Sent[];
  where: PlaceAll;
}

// nextSprint is the first planned sprint by start.
function nextSprint(b: Board): string | null {
  const planned = b.sprints.filter((s) => s.state === "planned").sort((x, y) => x.start.localeCompare(y.start));
  return planned.length ? String(planned[0]!.number) : null;
}

// sendItem is an item that sends cards to sprint. Cards already there are skipped.
function sendItem(label: string, none: string, cards: Ticket[], sprint: string | null): MenuItem {
  if (sprint === null) return { label, why: none, sent: [], where: { list: "column" } };
  const name = sprintLabel(sprint);
  const { sent, where } = sendTo(cards.filter((t) => t.sprint !== sprint), sprint);
  return {
    label: sprint === "backlog" ? label : `${label}: ${name}`,
    why: sent.length ? "" : (cards.length === 1 ? "It's" : "They're") + ` already in ${sprint === "backlog" ? "the backlog" : name}`,
    sent,
    where,
  };
}

// endItem is an item that moves cards to one end of their own lists. It's off when
// each list already has them there, in that order. all is every ticket as shown,
// filtered or not, since the list is the whole list.
function endItem(b: Board, label: string, cards: Ticket[], all: Ticket[], list: PlaceAll["list"], at: "top" | "bottom"): MenuItem {
  const inList = (x: Ticket, t: Ticket) => x.sprint === t.sprint && (list === "sprint" || x.status === t.status);
  const there = cards.every((t) => {
    const own = cards.filter((c) => inList(c, t)).map((c) => c.id);
    const ids = inOrder(all.filter((x) => inList(x, t) && !inNoList(b, x))).map((x) => x.id);
    const end = at === "top" ? ids.slice(0, own.length) : ids.slice(ids.length - own.length);
    return end.join() === own.join();
  });
  return {
    label,
    why: there ? (cards.length === 1 ? "It's" : "They're") + ` already at the ${at}` : "",
    sent: cards.map((t) => ({ ticket: t, to: { status: t.status, sprint: t.sprint } })),
    where: { list, at },
  };
}

// menuItems is the right-click menu for cards, the selection in the order shown.
// list says what a card's own list is on this page: its status column, or the
// whole sprint on the List.
export function menuItems(b: Board, cards: Ticket[], all: Ticket[], list: PlaceAll["list"]): MenuItem[] {
  const current = b.current_sprint != null ? String(b.current_sprint) : null;
  return [
    sendItem("Send to the current sprint", "There's no current sprint", cards, current),
    sendItem("Send to the next sprint", "There's no planned sprint", cards, nextSprint(b)),
    sendItem("Send to the backlog", "", cards, "backlog"),
    endItem(b, "Move to the top", cards, all, list, "top"),
    endItem(b, "Move to the bottom", cards, all, list, "bottom"),
  ];
}
