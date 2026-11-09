import { describe, expect, it } from "vitest";
import { sprintReport } from "./reports";
import { historyTicket as ticket, localTime as at, testBoard } from "./testdata";
import type { History } from "./types";

// Sprint 1 is 2026-11-02 to 2026-11-13, local time.
const range = { from: at(2), to: at(14) - 1 };
const f = (status: string, sprint: string, points: number, owner = "") =>
  ({ title: "T", status, sprint, points, ...(owner ? { owner } : {}) });

function history(): History {
  return {
    head: "abc",
    tickets: [
      // Committed and done, by ana.
      ticket("SPD-1", [at(1, 9), f("todo", "1", 2, "ana")], [at(4, 9), f("done", "1", 2, "ana")]),
      // Committed, not finished, carried over to sprint 2.
      ticket("SPD-2", [at(1, 9), f("todo", "1", 3)], [at(14, 9), f("todo", "2", 3)]),
      // Added mid-sprint, then done, by bo.
      ticket("SPD-3", [at(1, 9), f("todo", "backlog", 5, "bo")], [at(6, 10), f("todo", "1", 5, "bo")],
        [at(8, 10), f("done", "1", 5, "bo")]),
      // Committed, taken out to the backlog.
      ticket("SPD-4", [at(1, 9), f("todo", "1", 8)], [at(7, 9), f("todo", "backlog", 8)]),
      // Added, then deleted.
      ticket("SPD-5", [at(3, 9), f("todo", "1", 1)], [at(9, 9), null]),
      // Committed, done, unassigned; and never in sprint 1.
      ticket("SPD-6", [at(1, 9), f("done", "1", 1)]),
      ticket("SPD-7", [at(1, 9), f("todo", "2", 13)]),
    ],
  };
}

describe("sprintReport and epic tickets", () => {
  it("leaves one out, even if it says it's in the sprint", () => {
    const h = history();
    const epic = { title: "Filters", type: "epic" };
    h.tickets.push(ticket("SPD-30", [at(1, 9), { ...f("todo", "1", 21), ...epic }], [at(5, 9), { ...f("done", "1", 21), ...epic }]));
    expect(sprintReport(testBoard(), h, "1", range)).toEqual(sprintReport(testBoard(), history(), "1", range));
  });
});

describe("sprintReport", () => {
  const r = sprintReport(testBoard(), history(), "1", range);
  const ids = (ts: { id: string }[]) => ts.map((t) => t.id);

  it("counts what was committed at the start, and what got done by the end", () => {
    expect(ids(r.committed)).toEqual(["SPD-1", "SPD-2", "SPD-4", "SPD-6"]);
    expect(ids(r.committedDone)).toEqual(["SPD-1", "SPD-6"]);
    expect(ids(r.completed)).toEqual(["SPD-1", "SPD-3", "SPD-6"]);
  });

  it("lists tickets added and taken out after the start, with when, by whom and to where", () => {
    expect(r.changes.map((c) => [new Date(c.time).getDate(), c.kind, c.ticket.id, c.ticket.points, c.author, c.to])).toEqual([
      [3, "added", "SPD-5", 1, "Ana", undefined],
      [6, "added", "SPD-3", 5, "Ana", undefined],
      [7, "removed", "SPD-4", 8, "Ana", "backlog"],
      [9, "removed", "SPD-5", 1, "Ana", null],
    ]);
  });

  it("lists the tickets not finished, and the sprint they went to", () => {
    expect(r.unfinished.map((u) => [u.ticket.id, u.status, u.now])).toEqual([["SPD-2", "todo", "2"]]);
  });

  it("adds up the points completed per owner, unassigned last", () => {
    expect(r.byOwner).toEqual([
      { owner: "bo", points: 5, tickets: 1 },
      { owner: "ana", points: 2, tickets: 1 },
      { owner: "", points: 1, tickets: 1 },
    ]);
  });

  it("counts a cancelled ticket as out of the sprint, and says it was cancelled", () => {
    const h: History = {
      head: "abc",
      tickets: [
        ticket("SPD-1", [at(1, 9), f("todo", "1", 2)], [at(5, 9), f("cancelled", "1", 2)]),
        ticket("SPD-2", [at(1, 9), f("cancelled", "1", 3)]),
        // Not finished at the end, cancelled since.
        ticket("SPD-3", [at(1, 9), f("todo", "1", 1)], [at(20, 9), f("cancelled", "1", 1)]),
      ],
    };
    const c = sprintReport(testBoard(), h, "1", range);
    expect(ids(c.committed)).toEqual(["SPD-1", "SPD-3"]);
    expect(ids(c.completed)).toEqual([]);
    expect(c.changes.map((x) => [x.kind, x.ticket.id, x.cancelled])).toEqual([["removed", "SPD-1", true]]);
    expect(c.unfinished.map((u) => [u.ticket.id, u.status, u.now])).toEqual([["SPD-3", "todo", "cancelled"]]);
  });

  it("says a ticket taken out by clearing its sprint went to no sprint", () => {
    const h = history();
    h.tickets.push(ticket("SPD-8", [at(1, 9), f("todo", "1", 1)], [at(5, 9), { title: "T", status: "todo" }]));
    const c = sprintReport(testBoard(), h, "1", range).changes.find((x) => x.ticket.id === "SPD-8");
    expect([c?.kind, c?.to]).toEqual(["removed", ""]);
  });

  it("reads changes by time, as the start and the end are, when a rebase made times go backwards", () => {
    // In branch order: backlog on the 1st, sprint 1 on the 5th, sprint 2 on the 3rd.
    const h: History = {
      head: "x",
      tickets: [ticket("SPD-9", [at(1, 9), f("todo", "backlog", 1)], [at(5, 9), f("todo", "1", 1)], [at(3, 9), f("todo", "2", 1)])],
    };
    const r9 = sprintReport(testBoard(), h, "1", range);
    expect([r9.changes, r9.unfinished, r9.completed]).toEqual([[], [], []]);
  });

  it("counts a carried-over ticket in the sprint it got done in", () => {
    const h = history();
    h.tickets[1] = ticket("SPD-2", [at(1, 9), f("todo", "1", 3)], [at(14, 9), f("todo", "2", 3)], [at(17, 9), f("done", "2", 3)]);
    const r2 = sprintReport(testBoard(), h, "2", { from: at(16), to: at(28) - 1 });
    expect(ids(r2.committed)).toEqual(["SPD-2", "SPD-7"]);
    expect(ids(r2.completed)).toEqual(["SPD-2"]);
    expect(r2.changes).toEqual([]);
  });
});
