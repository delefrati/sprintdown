// Test data for the page's tests.
import type { Board, HistoryEvent, HistoryTicket, Ticket, TicketPage } from "./types";

export function ticket(fields: Partial<Ticket> = {}): Ticket {
  const id = fields.id ?? "SPD-1";
  return {
    id,
    path: "tickets/" + id + ".md",
    title: "Ticket " + id,
    status: "todo",
    sprint: "1",
    owner: "",
    points: null,
    epic: "",
    depends_on: [],
    extra: {},
    body: "",
    ...fields,
  };
}

export function ticketPage(fields: Partial<TicketPage> = {}): TicketPage {
  return { ...ticket(fields), body_html: "<p>Body</p>", attachments: [], history: [], ...fields };
}

// testBoard is a small repo: sprint 1 has a ticket in each column, one
// with a status that isn't configured, and one waiting on a missing ticket.
export function testBoard(): Board {
  return {
    name: "demo",
    statuses: ["todo", "in-progress", "done"],
    done_statuses: ["done"],
    cancelled_statuses: ["cancelled"],
    current_sprint: 1,
    sprints: [
      { number: 1, start: "2026-11-02", end: "2026-11-13", goal: "First goal" },
      { number: 2, start: "2026-11-16", end: "2026-11-27", goal: "" },
    ],
    tickets: [
      ticket({ id: "SPD-10", depends_on: ["SPD-99"], points: 1 }),
      ticket({ id: "SPD-1", owner: "ana", points: 2, epic: "filters", depends_on: ["SPD-2"], body: "Saved filters" }),
      ticket({ id: "SPD-2", status: "done", points: 3 }),
      ticket({ id: "SPD-3", status: "blocked" }),
      ticket({ id: "SPD-4", sprint: "backlog", owner: "bo", depends_on: ["SPD-1"] }),
    ],
    problems: [{ path: "tickets/SPD-10.md", line: 7, msg: "depends_on: SPD-99 doesn't exist" }],
  };
}

// answer is a fake API response: status, a JSON body and headers.
export function answer(status: number, body?: unknown, headers: Record<string, string> = {}): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), { status, headers });
}

// deferred is a promise the test settles when it wants, such as an answer
// that hasn't arrived yet.
export function deferred<T>(): { promise: Promise<T>; resolve: (v: T) => void } {
  let resolve!: (v: T) => void;
  const promise = new Promise<T>((r) => { resolve = r; });
  return { promise, resolve };
}

// boardWith is the test board with one ticket's fields changed, as the
// server would load it after a move.
export function boardWith(id: string, fields: Partial<Ticket>): Board {
  const b = testBoard();
  b.tickets = b.tickets.map((t) => (t.id === id ? { ...t, ...fields } : t));
  return b;
}

// historyTicket is one ticket's history, from [time, fields] steps. null
// fields are a delete.
export function historyTicket(id: string, ...steps: [number, Record<string, unknown> | null][]): HistoryTicket {
  let before: Record<string, unknown> | null = null;
  const events: HistoryEvent[] = steps.map(([time, fields], i) => {
    const kind = fields === null ? "deleted" : before === null ? "created" : "changed";
    before = fields;
    return { commit: id + "-" + i, time: new Date(time).toISOString(), author: "Ana", kind, fields };
  });
  return { path: "tickets/" + id + ".md", id, events };
}

// localTime is a time in November 2026, local time, as the sprints file's
// dates are, so tests pass in any time zone.
export function localTime(day: number, hour = 0, min = 0): number {
  return new Date(2026, 10, day, hour, min).getTime();
}
