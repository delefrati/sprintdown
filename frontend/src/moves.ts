// Moves: dragging a card to another status or sprint. The server edits one
// line, commits and pushes (POST /api/tickets/{id}/move, see design.md).
import { reactive, shallowRef } from "vue";
import { post } from "./api";
import { board, NO_TOKEN, offline, pending, refreshBoard, setTicket } from "./store";
import { heldText, localText } from "./tickets";
import type { Field, Problem, Ticket } from "./types";

// Notice says how a ticket's move went wrong. A warning is a move that was
// made but isn't pushed yet.
export interface Notice {
  kind: "error" | "warn";
  text: string;
}

// The server's answer to a move, an edit or a new ticket. ticket is the
// ticket as it is now: after the change, or as someone else left it.
// id_taken is set when a new ticket's first ID was taken meanwhile.
export interface ChangeAnswer {
  error?: string;
  ticket?: Ticket;
  commit?: string;
  problems?: Problem[];
  id_taken?: string;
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
  try {
    if (answer?.ticket) setTicket(answer.ticket);
    await refreshBoard();
  } catch (err) {
    return notice({ kind: "error", text: `${words.failed}: the page couldn't show the answer: ${(err as Error).message}.` });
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

// startDrag starts dragging t, unless the user's clone changed it and
// hasn't pushed the change, since a move would race with that edit. It then
// says why instead, and returns false.
export function startDrag(t: Ticket): boolean {
  if (t.local) {
    notices.set(t.id, {
      kind: "warn",
      text: `Can't move ${t.id}: ` + whyHeld(t, "move"),
    });
    return false;
  }
  dragging.value = t;
  return true;
}

// moveTicket moves t's status or sprint to to. A ticket with no ID, a move to
// where it already is, or a ticket whose last move hasn't been answered yet
// doesn't move. While it's in flight, every view shows the move (see
// postChange for its answer).
export async function moveTicket(t: Ticket, field: Field, to: string): Promise<void> {
  const id = t.id;
  const from = t[field];
  if (!id || from === to || pending.has(id)) return;
  notices.delete(id);
  pending.set(id, { field, from, to });
  try {
    const notice = await postChange("/api/tickets/" + encodeURIComponent(id) + "/move", { field, from, to },
      { failed: `Couldn't move ${id}`, done: `Moved ${id}` });
    if (notice) notices.set(id, notice);
  } finally {
    pending.delete(id);
  }
}
