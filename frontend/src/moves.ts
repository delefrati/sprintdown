// Moves: dragging a card to a place in a list, or to another status or sprint.
// The server edits the lines, commits and pushes (POST /api/tickets/{id}/place,
// see design.md).
import { computed, reactive, shallowRef } from "vue";
import { post } from "./api";
import { selected, selectedTickets, sendTo, type Sent } from "./selection";
import { board, inOrder, NO_TOKEN, offline, pending, refreshBoard, setTicket, sortedTickets } from "./store";
import { heldText, inNoList, localText, ticketCount } from "./tickets";
import type { Place, PlaceAll, Problem, Ticket } from "./types";
import { forget, labelOf, remember, saving, undid, UNDO_PATH } from "./undo";

// Notice says how a ticket's move went wrong. A warning is a move that was
// made but isn't pushed yet.
export interface Notice {
  kind: "error" | "warn" | "info";
  text: string;
  // link is a ticket the notice points to, shown after the text.
  link?: string;
  // undo is what a sprint action changed, for its Undo button to send back (see
  // undo.ts).
  undo?: unknown;
}

// The server's answer to a move, an edit or a new ticket. ticket is the
// ticket as it is now: after the change, or as someone else left it.
// id_taken is set when a new ticket's first ID was taken meanwhile, and new_epic
// when the change made an epic ticket.
export interface ChangeAnswer {
  error?: string;
  ticket?: Ticket;
  commit?: string;
  problems?: Problem[];
  id_taken?: string;
  new_epic?: string;
  undo?: unknown; // what the change wrote, to send back to undo it (see undo.ts)
}

// Words say what a change is in its notices: failed, such as "Couldn't move
// SPD-1", and done, such as "Moved SPD-1".
export interface Words {
  failed: string;
  done: string;
}

// postChange posts a move or an edit to path. The answer brings the ticket as
// it is now, which shows at once; then the board is asked for again, for the
// rest of what the server reloaded. It waits for that, so a move shown while
// in flight goes away only once the board has it. It answers null once the
// change is made and pushed, or a notice saying why it isn't.
export async function postChange(path: string, body: unknown, words: Words): Promise<Notice | null> {
  return (await sendChange(path, body, words)).notice;
}

// sendChange is postChange that also returns the server's answer, when there
// is one.
export async function sendChange(path: string, body: unknown, words: Words):
  Promise<{ notice: Notice | null; answer: ChangeAnswer | null }> {
  saving.value++;
  try {
    return await send(path, body, words);
  } finally {
    saving.value--;
  }
}

// undoable says whether a change to path goes in the undo history: a change to
// tickets or sprints, and not the undo itself, a sync or a setting.
function undoable(path: string): boolean {
  return path.startsWith("/api/tickets") || (path.startsWith("/api/sprints/") && path !== "/api/sprints/undo");
}

async function send(path: string, body: unknown, words: Words):
  Promise<{ notice: Notice | null; answer: ChangeAnswer | null }> {
  let res: Response;
  try {
    res = await post(path, body);
  } catch {
    return { answer: null, notice: { kind: "error", text: `${words.failed}: can't reach the sprintdown server. The board shows the ticket as it was last loaded.` } };
  }
  if (res.status === 401) {
    offline.value = NO_TOKEN;
    return { answer: null, notice: { kind: "error", text: `${words.failed}: the page doesn't have the server's current token.` } };
  }
  const answer: ChangeAnswer | null = await res.json().catch(() => null);
  const notice = (n: Notice | null) => ({ answer, notice: n });
  if ((res.ok || answer?.commit) && undoable(path)) remember(answer, words.done);
  try {
    if (answer?.ticket) setTicket(answer.ticket);
    await refreshBoard();
  } catch (err) {
    return notice({ kind: "error", text: `${words.failed}: the page couldn't show the answer: ${(err as Error).message}.` });
  }
  // Made by the way, so the page says so, with a link to it.
  if (res.ok && answer?.new_epic && answer.ticket) {
    notices.set(answer.ticket.id, { kind: "info", text: "New epic ticket:", link: answer.new_epic });
  }
  if (res.ok) return notice(null);
  const why = answer?.error || `the server answered ${res.status} ${res.statusText}`;
  if (answer?.commit) return notice({ kind: "warn", text: `${words.done}, but it isn't pushed yet: ${why}. It goes out with the next change.` });
  const problems = (answer?.problems ?? []).map((p) => p.msg);
  return notice({ kind: "error", text: `${words.failed}: ${why}${problems.length ? ": " + problems.join("; ") : ""}.` });
}

// whyHeld says why t can't be moved or edited, verb: the user's clone
// changed it and hasn't pushed that, so a change here would race with
// theirs. It says how the clone holds it, and the commands that clear it.
export function whyHeld(t: Ticket, verb: string): string {
  const held = heldText(t);
  const l = t.local;
  const how = l?.push
    ? `To push it, run ${l.push}` + (l.discard ? `, or to discard it, ${l.discard}` : "") + `, then ${verb} it.`
    : `Commit and push the change, or discard it, then ${verb} it.`;
  return `it's changed in your clone and not pushed (${localText(t, board.value?.local?.remote)}${held ? "; " + held : ""}). ` + how;
}

// notices maps a ticket ID to what the page says about its last change made
// here, such as how a move went wrong, until it's dismissed or the ticket
// moves again.
export const notices = reactive(new Map<string, Notice>());

// dragging is the ticket being dragged, which the drop targets need to know
// before the drop.
export const dragging = shallowRef<Ticket | null>(null);

// dragged is every card a drag carries: the selection when the card grabbed is
// in it, and else that card alone.
export const dragged = computed((): Ticket[] => {
  const t = dragging.value;
  if (!t) return [];
  return selected.has(t.id) && selectedTickets.value.length > 1 ? selectedTickets.value : [t];
});

// refuseHeld says why when the user's clone changed one of cards and hasn't
// pushed the change, since a move would race with that edit. It returns whether
// it did.
export function refuseHeld(cards: Ticket[]): boolean {
  const t = cards.find((c) => c.local);
  if (!t) return false;
  notices.set(t.id, {
    kind: "warn",
    text: `Can't move ${t.id}: ` + whyHeld(t, "move"),
  });
  return true;
}

// startDrag starts dragging t, and the selection with it when it's in one,
// unless a card can't move. It then says why instead, and returns false.
export function startDrag(t: Ticket): boolean {
  dragging.value = t;
  if (!refuseHeld(dragged.value)) return true;
  dragging.value = null;
  return false;
}

// showCount makes a drag of several cards show how many instead of the one
// grabbed. The browser copies the element as the drag starts.
function showCount(e: DragEvent, n: number): void {
  if (!e.dataTransfer?.setDragImage) return;
  const el = document.createElement("div");
  el.className = "drag-count";
  el.textContent = ticketCount(n);
  document.body.append(el);
  e.dataTransfer.setDragImage(el, 0, 0);
  setTimeout(() => el.remove());
}

// onDragStart is a draggable card's or row's dragstart.
export function onDragStart(e: DragEvent, t: Ticket): void {
  if (!startDrag(t)) {
    e.preventDefault();
    return;
  }
  e.dataTransfer?.setData("text/plain", t.id); // Firefox won't start a drag without data
  if (e.dataTransfer) e.dataTransfer.effectAllowed = "move";
  if (dragged.value.length > 1) showCount(e, dragged.value.length);
}

// Slot is where a drop lands in a list: before the card at index, or at the
// end at its length, between the cards after and before. Those two are the
// nearest the server can find: a card only in the user's clone isn't on its list.
export interface Slot {
  index: number;
  after: string | null;
  before: string | null;
}

// slotAt is the slot for a drop at height y, given the height of the middle of
// each card in list. It's null where the dragged card already is.
export function slotAt(list: Ticket[], middles: number[], y: number, dragged: Ticket): Slot | null {
  return slotForAll(list, middles, y, [dragged]);
}

// slotForAll is slotAt for several cards, which land together. It's null where
// they already are, side by side in that order.
export function slotForAll(list: Ticket[], middles: number[], y: number, cards: Ticket[]): Slot | null {
  const below = middles.findIndex((m) => y < m);
  const index = below < 0 ? list.length : below;
  const paths = new Set(cards.map((c) => c.path));
  const first = list.findIndex((t) => t.path === cards[0]!.path);
  const together = first >= 0 && cards.every((c, i) => list[first + i]?.path === c.path);
  if (together && index >= first && index <= first + cards.length) return null;
  const anchor = (t: Ticket) => !!t.id && !t.local && !paths.has(t.path);
  return {
    index,
    after: list.slice(0, index).filter(anchor).at(-1)?.id ?? null,
    before: list.slice(index).find(anchor)?.id ?? null,
  };
}

// middles is the height of the middle of each element matching selector in el.
export function middles(el: Element, selector: string): number[] {
  return [...el.querySelectorAll(selector)].map((c) => {
    const r = c.getBoundingClientRect();
    return r.top + r.height / 2;
  });
}

// dropClass marks the item at index i of a list of n with a line where a drop
// lands, at the slot's index: above the item, or below the last one.
export function dropClass(slot: number, i: number, n: number): string | undefined {
  if (slot === i) return "drop-above";
  return slot === n && i === n - 1 ? "drop-below" : undefined;
}

// placeTicket drops t at a place. A ticket with no ID, or one whose last move
// hasn't been answered yet, doesn't move. While it's in flight, every view shows
// it there (see postChange for its answer).
export async function placeTicket(t: Ticket, place: Place): Promise<void> {
  const id = t.id;
  if (!id || pending.has(id)) return;
  notices.delete(id);
  pending.set(id, place);
  try {
    const from = { status: t.status, sprint: t.sprint, rank: t.rank ?? null };
    const notice = await postChange("/api/tickets/" + encodeURIComponent(id) + "/place", { from, ...place },
      { failed: `Couldn't move ${id}`, done: `Moved ${id}` });
    if (notice) notices.set(id, notice);
  } finally {
    pending.delete(id);
  }
}

// dropOnSprint moves cards to a sprint with no place chosen, as a drop on the strip
// or on a List section's header does, since the page doesn't show that sprint's
// list. Cards already there are skipped.
export function dropOnSprint(cards: Ticket[], sprint: string): void {
  const moving = cards.filter((c) => c.sprint !== sprint);
  if (moving.length === 1) {
    const t = moving[0]!;
    placeTicket(t, { to: { status: t.status, sprint }, list: "column", after: null, before: null });
  } else if (moving.length) {
    const { sent, where } = sendTo(moving, sprint);
    placeTickets(sent, where);
  }
}

// undoSprints undoes the sprint action a notice is about. It says why if it can't.
export async function undoSprints(key: string): Promise<void> {
  const undo = notices.get(key)?.undo;
  if (!undo) return;
  forget(undo);
  const { notice, answer } = await sendChange(UNDO_PATH, undo, { failed: "Couldn't undo", done: "Undid it" });
  undid(labelOf(undo), answer);
  if (notice) notices.set(key, notice);
  else notices.delete(key);
}

// inFlight is where each card shows while they're in flight: the first by the
// neighbours the page knows, and the others right below it, in order.
function inFlight(sent: Sent[], where: PlaceAll): Map<string, Place> {
  const out = new Map<string, Place>();
  const ids = new Set(sent.map((c) => c.ticket.id));
  const last = new Map<string, string>();
  for (const { ticket, to } of sent) {
    const key = where.list === "sprint" ? to.sprint : to.sprint + "/" + to.status;
    const prev = last.get(key);
    let after = where.after ?? null, before = where.before ?? null;
    if (prev) {
      after = prev;
      before = null;
    } else if (where.at) {
      const others = inOrder(sortedTickets.value.filter((t) => t.sprint === to.sprint
        && (where.list === "sprint" || t.status === to.status)
        && !ids.has(t.id) && !inNoList(board.value!, t)));
      after = where.at === "bottom" ? others.at(-1)?.id ?? null : null;
      before = where.at === "top" ? others[0]?.id ?? null : null;
    }
    out.set(ticket.id, { to, list: where.list, after, before });
    last.set(key, ticket.id);
  }
  return out;
}

// placeTickets puts several cards in their lists together, in one commit. Nothing
// is sent while one of them can't move: its clone changed it, or its last move
// hasn't been answered yet. Every view shows them there while it's in flight.
export async function placeTickets(sent: Sent[], where: PlaceAll): Promise<void> {
  const cards = sent.map((c) => c.ticket);
  if (!cards.length || cards.some((t) => !t.id || pending.has(t.id)) || refuseHeld(cards)) return;
  const label = cards.map((t) => t.id).join(", ");
  for (const t of cards) notices.delete(t.id);
  for (const [id, place] of inFlight(sent, where)) pending.set(id, place);
  try {
    const body = {
      ...where,
      cards: sent.map(({ ticket: t, to }) => ({ id: t.id, from: { status: t.status, sprint: t.sprint, rank: t.rank ?? null }, to })),
    };
    const notice = await postChange("/api/tickets/place", body, { failed: `Couldn't move ${label}`, done: `Moved ${label}` });
    if (notice) notices.set(cards[0]!.id, notice);
  } finally {
    for (const t of cards) pending.delete(t.id);
  }
}
