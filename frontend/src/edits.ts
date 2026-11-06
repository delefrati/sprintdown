// Edits: changing a ticket's title, status, owner, points, epic or depends_on on
// its page. The server changes that one line, checks, commits and pushes, as for
// a move (POST /api/tickets/{id}/edit, see design.md).
import { postChange, type Notice } from "./moves";
import type { Ticket } from "./types";

// EditField is a field the ticket page edits.
export type EditField = "title" | "status" | "owner" | "points" | "epic" | "depends_on";

// Value is a field's value as an edit sends it: null for a field that isn't
// set.
export type Value = string | number | string[] | null;

// current is t's field as an edit sends it.
export function current(t: Ticket, field: EditField): Value {
  const v = t[field];
  return v === "" || (Array.isArray(v) && v.length === 0) ? null : v;
}

// inputText is t's field as its edit box starts out.
export function inputText(t: Ticket, field: EditField): string {
  const v = current(t, field);
  return v === null ? "" : Array.isArray(v) ? v.join(", ") : String(v);
}

// parseInput reads what was typed in field's edit box. Empty clears the
// field. It throws an Error saying what's wrong with it.
export function parseInput(field: EditField, text: string): Value {
  const s = text.trim();
  if (field === "points") {
    if (s === "") return null;
    const n = Number(s);
    if (!Number.isFinite(n)) throw new Error(`Points must be a number, not "${s}".`);
    return n;
  }
  if (field === "depends_on") {
    const ids = s.split(/[\s,]+/).filter(Boolean);
    return ids.length ? ids : null;
  }
  return s === "" ? null : s;
}

// editTicket sets t's field to to (see postChange for its answer). The same
// value sends nothing.
export async function editTicket(t: Ticket, field: EditField, to: Value): Promise<Notice | null> {
  const from = current(t, field);
  if (JSON.stringify(from) === JSON.stringify(to)) return null;
  return postChange("/api/tickets/" + encodeURIComponent(t.id) + "/edit", { field, from, to },
    { failed: `Couldn't save the ${field}`, done: `Saved the ${field}` });
}

// saveInput saves what was typed in field's edit box for t, or says what's
// wrong with it.
export async function saveInput(t: Ticket, field: EditField, text: string): Promise<Notice | null> {
  let to: Value;
  try {
    to = parseInput(field, text);
  } catch (err) {
    return { kind: "error", text: (err as Error).message };
  }
  return editTicket(t, field, to);
}
