// Moves: dragging a card to another status or sprint. The server edits one
// line, commits and pushes (POST /api/tickets/{id}/move, see design.md).
import { reactive, shallowRef } from "vue";
import { post } from "./api";
import { board, NO_TOKEN, offline, pending, refreshBoard, setTicket } from "./store";
import { localText } from "./tickets";
import type { Field, Problem, Ticket } from "./types";

// Notice says how a ticket's move went wrong. A warning is a move that was
// made but isn't pushed yet.
export interface Notice {
  kind: "error" | "warn";
  text: string;
}

// The server's answer to a move. ticket is the ticket as it is now: after
// the move, or as someone else left it.
interface MoveAnswer {
  error?: string;
  ticket?: Ticket;
  commit?: string;
  problems?: Problem[];
}

// notices maps a ticket ID to how its last move went wrong, until it's
// dismissed or the ticket moves again.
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
      text: `Can't move ${t.id}: it's changed in your clone and not pushed (${localText(t, board.value?.local?.remote)}). ` +
        "Commit and push the change, or discard it, then move it.",
    });
    return false;
  }
  dragging.value = t;
  return true;
}

// moveTicket moves t's status or sprint to to. A ticket with no ID, a move to
// where it already is, or a ticket whose last move hasn't been answered yet
// doesn't move. While it's in flight, every view shows the move. The answer
// brings the ticket as it is now, which shows at once. Then the board is
// fetched again, for the rest of what the server reloaded after the move.
export async function moveTicket(t: Ticket, field: Field, to: string): Promise<void> {
  const id = t.id;
  const from = t[field];
  if (!id || from === to || pending.has(id)) return;
  notices.delete(id);
  pending.set(id, { field, from, to });
  let answered = false;
  try {
    const res = await post("/api/tickets/" + encodeURIComponent(id) + "/move", { field, from, to });
    if (res.status === 401) {
      offline.value = NO_TOKEN;
      notices.set(id, { kind: "error", text: `Couldn't move ${id}: the page doesn't have the server's current token.` });
      return;
    }
    answered = true;
    const ans: MoveAnswer | null = await res.json().catch(() => null);
    if (ans?.ticket) setTicket(ans.ticket);
    if (!res.ok) {
      const why = ans?.error || `the server answered ${res.status} ${res.statusText}`;
      const problems = (ans?.problems ?? []).map((p) => p.msg);
      notices.set(id, ans?.commit
        ? { kind: "warn", text: `Moved ${id}, but it isn't pushed yet: ${why}. It goes out with the next move.` }
        : { kind: "error", text: `Couldn't move ${id}: ${why}${problems.length ? ": " + problems.join("; ") : ""}.` });
    }
  } catch {
    notices.set(id, {
      kind: "error",
      text: `Couldn't move ${id}: can't reach the sprintdown server. The board shows the ticket as it was last loaded.`,
    });
  } finally {
    pending.delete(id);
  }
  if (answered) await refreshBoard();
}
