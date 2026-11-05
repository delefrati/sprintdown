// Test data for the page's tests.
import type { Board, Ticket, TicketPage } from "./types";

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
  return { ...ticket(fields), body_html: "<p>Body</p>", ...fields };
}

// testBoard is a small repo: sprint 1 has a ticket in each column, one
// with a status that isn't configured, and one waiting on a missing ticket.
export function testBoard(): Board {
  return {
    name: "demo",
    statuses: ["todo", "in-progress", "done"],
    done_statuses: ["done"],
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
