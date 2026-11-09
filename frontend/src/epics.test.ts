import { describe, expect, it } from "vitest";
import { epicRange, epics, epicSeries } from "./epics";
import { historyTicket as ticket, localTime as at, testBoard } from "./testdata";
import type { History } from "./types";

const f = (status: string, epic: string, points: number, extra: Record<string, unknown> = {}) =>
  ({ title: "T", status, sprint: "1", points, ...(epic ? { epic } : {}), ...extra });

function history(): History {
  return {
    head: "abc",
    tickets: [
      // Done in filters.
      ticket("SPD-1", [at(2, 9), f("todo", "filters", 2)], [at(3, 9), f("done", "filters", 2)]),
      // Blocked: waits on SPD-3, which isn't done, and on SPD-99, which doesn't exist.
      ticket("SPD-2", [at(2, 9), f("todo", "filters", 3, { depends_on: ["SPD-1", "SPD-3", "SPD-99"], sprint: "2" })]),
      // Moved from search to filters on the 4th.
      ticket("SPD-3", [at(2, 9), f("todo", "search", 5)], [at(4, 9), f("in-progress", "filters", 5)]),
      // Deleted: not in any epic now.
      ticket("SPD-4", [at(2, 9), f("todo", "search", 8)], [at(4, 12), null]),
      // No epic, in the backlog.
      ticket("SPD-5", [at(2, 9), f("todo", "", 1, { sprint: "backlog" })]),
    ],
  };
}

describe("epics", () => {
  const all = epics(testBoard(), history());
  const byName = (n: string) => all.find((e) => e.name === n)!;

  it("lists each epic as pushed now, with the tickets without one last", () => {
    expect(all.map((e) => [e.name, e.tickets.map((t) => t.id), e.doneTickets, e.donePoints, e.points])).toEqual([
      ["filters", ["SPD-1", "SPD-2", "SPD-3"], 1, 2, 10],
      ["", ["SPD-5"], 0, 0, 1],
    ]);
  });

  it("counts a ticket that moved in the epic it's in now", () => {
    expect(byName("search")).toBeUndefined(); // SPD-3 left it, SPD-4 was deleted
    expect(byName("filters").tickets.find((t) => t.id === "SPD-3")!.status).toBe("in-progress");
  });

  it("lists the sprints it spans in the sprints file's order, then the backlog", () => {
    expect(byName("filters").sprints).toEqual(["1", "2"]);
    expect(byName("").sprints).toEqual(["backlog"]);
  });

  it("says what a ticket that isn't done waits on", () => {
    expect(byName("filters").tickets.map((t) => [t.id, t.waitsOn])).toEqual([
      ["SPD-1", []], ["SPD-2", ["SPD-3", "SPD-99"]], ["SPD-3", []],
    ]);
  });
});

describe("epicSeries", () => {
  it("burns up from the first time a ticket was in the epic, following tickets that move", () => {
    const h = history();
    const r = epicRange(h, "filters", at(5))!;
    expect(r).toEqual({ from: at(2, 9), to: at(5) });
    const steps = epicSeries(testBoard(), h, "filters", r).map((p) => [p.time, p.scope, p.done, p.changed]);
    expect(steps).toEqual([
      [at(2, 9), 5, 0, []],
      [at(3, 9), 5, 2, ["SPD-1"]],
      [at(4, 9), 10, 2, ["SPD-3"]],
      [at(5), 10, 2, []],
    ]);
    // In search, SPD-3 counts until it moved.
    const search = epicSeries(testBoard(), h, "search", epicRange(h, "search", at(5))!).map((p) => [p.time, p.scope]);
    expect(search).toEqual([[at(2, 9), 13], [at(4, 9), 8], [at(4, 12), 0], [at(5), 0]]);
  });

  it("leaves cancelled tickets out, and nothing waits on them", () => {
    const h: History = {
      head: "abc",
      tickets: [
        ticket("SPD-1", [at(2, 9), f("todo", "filters", 2)], [at(4, 9), f("cancelled", "filters", 2)]),
        ticket("SPD-2", [at(2, 9), f("todo", "filters", 3, { depends_on: ["SPD-1"] })]),
        ticket("SPD-3", [at(2, 9), f("cancelled", "search", 5)]),
      ],
    };
    const [only, ...rest] = epics(testBoard(), h);
    expect(rest).toEqual([]);
    expect([only!.name, only!.points, only!.tickets.map((t) => [t.id, t.waitsOn])]).toEqual(["filters", 3, [["SPD-2", []]]]);
    const s = epicSeries(testBoard(), h, "filters", { from: at(3), to: at(5) });
    expect(s.map((p) => p.scope)).toEqual([5, 3, 3]);
  });

  it("has no range for an epic no ticket was ever in", () => {
    expect(epicRange(history(), "nothing", at(5))).toBeNull();
  });
});

describe("epic tickets", () => {
  const epicTicket = (status: string, title: string, sprint = "backlog", more: Record<string, unknown> = {}) =>
    ({ title, status, sprint, type: "epic", points: 13, ...more });
  const withEpics = (...extra: History["tickets"]): History => ({ head: "abc", tickets: [...history().tickets, ...extra] });
  const byName = (es: ReturnType<typeof epics>, n: string) => es.find((e) => e.name === n);

  it("lists an epic with no tickets yet", () => {
    const e = byName(epics(testBoard(), withEpics(ticket("SPD-20", [at(2, 9), epicTicket("todo", "billing")]))), "billing")!;
    expect(e).toMatchObject({ tickets: [], points: 0, doneTickets: 0, sprints: [], ticket: { id: "SPD-20", status: "todo", closed: false } });
  });

  it("backs the label with its ticket, by exact title", () => {
    const es = epics(testBoard(), withEpics(ticket("SPD-20", [at(2, 9), epicTicket("todo", "filters")]), ticket("SPD-21", [at(2, 9), epicTicket("todo", "Filters")])));
    expect(byName(es, "filters")!.ticket!.id).toBe("SPD-20");
    expect(byName(es, "filters")!.tickets.map((t) => t.id)).toEqual(["SPD-1", "SPD-2", "SPD-3"]);
    expect(byName(es, "Filters")!.tickets).toEqual([]);
  });

  for (const status of ["done", "cancelled"]) {
    it(`keeps a ${status} epic in the report, closed`, () => {
      const e = byName(epics(testBoard(), withEpics(ticket("SPD-20", [at(2, 9), epicTicket("todo", "filters")], [at(4, 9), epicTicket(status, "filters")]))), "filters")!;
      expect(e.ticket).toEqual({ id: "SPD-20", status, closed: true });
      expect(e.tickets).toHaveLength(3);
    });
  }

  it("never lists an epic ticket as work, in any epic or under no epic", () => {
    const es = epics(testBoard(), withEpics(
      ticket("SPD-20", [at(2, 9), epicTicket("todo", "billing", "1")]),
      ticket("SPD-21", [at(2, 9), epicTicket("todo", "payments", "backlog", { epic: "filters" })]),
    ));
    const listed = es.flatMap((e) => e.tickets.map((t) => t.id));
    expect(listed).not.toContain("SPD-20");
    expect(listed).not.toContain("SPD-21");
    expect(byName(es, "")!.tickets.map((t) => t.id)).toEqual(["SPD-5"]);
    expect(byName(es, "filters")!.points).toBe(10);
  });

  it("leaves a label with no epic ticket as it is", () => {
    expect(byName(epics(testBoard(), history()), "filters")!.ticket).toBeUndefined();
  });

  it("leaves an epic ticket out of the burn-up", () => {
    const h = withEpics(ticket("SPD-20", [at(2, 9), epicTicket("todo", "payments", "1", { epic: "filters" })]));
    const r = { from: at(2), to: at(5) };
    expect(epicSeries(testBoard(), h, "filters", r)).toEqual(epicSeries(testBoard(), history(), "filters", r));
  });
});
