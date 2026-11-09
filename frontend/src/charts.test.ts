import { describe, expect, it } from "vitest";
import { cumulativeFlow, cycleTimes, dayRange, rangeFlow, flowStatuses, formatDuration, median, sprintSeries, timeTicks, valueTicks, velocity, workRange } from "./charts";
import { localDay, sprintRange } from "./history";
import { historyTicket as ticket, localTime as at, testBoard } from "./testdata";
import type { Board, History, Sprint } from "./types";

// Times are local, as the sprints file's dates are. Sprint 1 is 2026-11-02
// to 2026-11-13, and sprint 2 starts on the 16th.

type Fields = Record<string, unknown>;

const f = (status: string, sprint: string, points?: number): Fields =>
  points === undefined ? { status, sprint } : { status, sprint, points };

// history is a sprint 1 like this repo's own: tickets created during the
// sprint, one of them already done, one added later, and most going from
// todo to done in one commit.
function history(): History {
  return {
    head: "abc",
    tickets: [
      ticket("SPD-1", [at(1, 9), f("done", "1", 1)]),
      ticket("SPD-2", [at(1, 9), f("todo", "1", 2)], [at(3, 10), f("in-progress", "1", 2)], [at(4, 15, 30), f("done", "1", 2)]),
      ticket("SPD-3", [at(1, 9), f("todo", "1", 3)], [at(5, 12), f("done", "1", 3)]),
      // Added mid-sprint, without points.
      ticket("SPD-4", [at(6, 8), f("todo", "1")], [at(6, 9), f("done", "1")]),
      // Carried over: not done by the end of sprint 1, done in sprint 2.
      ticket("SPD-5", [at(1, 9), f("todo", "1", 5)], [at(14, 9), f("todo", "2", 5)], [at(17, 9), f("done", "2", 5)]),
      // Taken out of the sprint, then deleted.
      ticket("SPD-6", [at(1, 9), f("todo", "1", 8)], [at(7, 9), f("todo", "backlog", 8)], [at(8, 9), null]),
      // Points re-estimated mid-sprint.
      ticket("SPD-7", [at(1, 9), f("todo", "1", 5)], [at(9, 9), f("todo", "1", 3)]),
      // Never in sprint 1.
      ticket("SPD-8", [at(1, 9), f("todo", "backlog", 13)]),
    ],
  };
}

// board has sprint 1 closed and sprint 2 planned, unless a test says
// otherwise.
function board(): Board {
  const b = testBoard();
  b.current_sprint = null;
  b.sprints[0]!.state = "closed";
  b.sprints[1]!.state = "planned";
  return b;
}

describe("sprintRange", () => {
  const sprint = (state?: Sprint["state"], start = "2026-11-02", end = "2026-11-13"): Sprint =>
    ({ number: 1, start, end, goal: "", state });

  it("covers a closed sprint's days in local time, cut at now", () => {
    expect(sprintRange(sprint("closed"), at(20))).toEqual({ from: at(2), to: at(14) - 1 });
    expect(sprintRange(sprint("closed"), at(5, 12))).toEqual({ from: at(2), to: at(5, 12) }); // closed early
  });

  it("is null for a planned sprint, whatever its dates, or bad dates", () => {
    expect(sprintRange(sprint("planned"), at(20))).toBeNull();
    expect(sprintRange(sprint("closed", "soon"), at(20))).toBeNull();
  });

  it("stretches an active sprint to take in now", () => {
    // started early, on the 12th, though its dates start on the 16th
    expect(sprintRange(sprint("active", "2026-11-16", "2026-11-27"), at(12, 15))).toEqual({ from: at(12), to: at(12, 15) });
    // running late
    expect(sprintRange(sprint("active"), at(16, 10))).toEqual({ from: at(2), to: at(16, 10) });
  });

  it("goes by the dates when there's no state", () => {
    expect(sprintRange(sprint(), at(20))).toEqual({ from: at(2), to: at(14) - 1 });
    expect(sprintRange(sprint(), at(1))).toBeNull();
  });

  it("reads dates as local days", () => {
    expect(localDay("2026-11-04")).toBe(at(4));
    expect(localDay("2026-11-30", 1)).toBe(new Date(2026, 11, 1).getTime());
    expect(localDay("11/04/2026")).toBeNaN();
  });
});

// An epic ticket in the sprint, with points, and later done, as an import can leave
// one: it counts in nothing.
describe("an epic ticket", () => {
  const withEpic = (): History => {
    const h = history();
    const epic = { type: "epic", title: "Filters" };
    h.tickets.push(ticket("SPD-30", [at(1, 9), { ...f("todo", "1", 21), ...epic }], [at(4, 9), { ...f("in-progress", "1", 21), ...epic }], [at(6, 9), { ...f("done", "1", 21), ...epic }]));
    return h;
  };
  const r = { from: at(2), to: at(14) - 1 };

  it("isn't in the burndown or the burn-up", () => expect(sprintSeries(board(), withEpic(), "1", r)).toEqual(sprintSeries(board(), history(), "1", r)));
  it("isn't in the cumulative flow", () => expect(cumulativeFlow(board(), withEpic(), "1", r)).toEqual(cumulativeFlow(board(), history(), "1", r)));
  it("isn't in the velocity", () => expect(velocity(board(), withEpic(), at(30))).toEqual(velocity(board(), history(), at(30))));
  it("isn't in the cycle times", () => expect(cycleTimes(board(), withEpic(), "1", r)).toEqual(cycleTimes(board(), history(), "1", r)));
});

describe("sprintSeries", () => {
  const range = { from: at(2), to: at(14) - 1 };

  it("follows the sprint's scope and done points from its history", () => {
    const pts = sprintSeries(board(), history(), "1", range);
    expect(pts.map((p) => [new Date(p.time).getDate(), p.scope, p.done, p.tickets, p.doneTickets, p.changed.join(" ")])).toEqual([
      [2, 24, 1, 6, 1, ""], // what it had at the start: SPD-1, 2, 3, 5, 6 and 7
      [4, 24, 3, 6, 2, "SPD-2"], // SPD-2 done; going in-progress on the 3rd changes nothing
      [5, 24, 6, 6, 3, "SPD-3"],
      [6, 24, 6, 7, 3, "SPD-4"], // added, with no points
      [6, 24, 6, 7, 4, "SPD-4"],
      [7, 16, 6, 6, 4, "SPD-6"], // taken out; its delete on the 8th isn't a change here
      [9, 14, 6, 6, 4, "SPD-7"],
      [13, 14, 6, 6, 4, ""], // the end of the sprint
    ]);
    expect(pts.at(-1)!.time).toBe(range.to);
  });

  it("starts from the state before the range and ignores changes after it", () => {
    const pts = sprintSeries(board(), history(), "1", { from: at(5, 13), to: at(6, 8, 30) });
    expect(pts.map((p) => [p.time, p.scope, p.done, p.tickets])).toEqual([
      [at(5, 13), 24, 6, 6],
      [at(6, 8), 24, 6, 7],
      [at(6, 8, 30), 24, 6, 7],
    ]);
  });

  it("is a flat line for a sprint nothing is in", () => {
    const pts = sprintSeries(board(), history(), "9", range);
    expect(pts.map((p) => [p.time, p.scope, p.tickets])).toEqual([[range.from, 0, 0], [range.to, 0, 0]]);
  });

  it("uses the board's done statuses", () => {
    const b = board();
    b.done_statuses = ["done", "in-progress"];
    const pts = sprintSeries(b, history(), "1", { from: at(3, 11), to: at(3, 11) });
    expect(pts[0]!.done).toBe(3);
  });
});

describe("cumulativeFlow", () => {
  it("counts the sprint's tickets and points in each status over time", () => {
    const flow = cumulativeFlow(board(), history(), "1", { from: at(2), to: at(14) - 1 });
    const show = (st: string) => flow.map((f) => {
      const n = f.statuses[st];
      return n ? n.tickets + "/" + n.points : "-";
    });
    expect(flow.map((f) => new Date(f.time).getDate())).toEqual([2, 3, 4, 5, 6, 6, 7, 9, 13]);
    expect(show("todo")).toEqual(["5/23", "4/21", "4/21", "3/18", "4/18", "3/18", "2/10", "2/8", "2/8"]);
    expect(show("in-progress")).toEqual(["-", "1/2", "-", "-", "-", "-", "-", "-", "-"]);
    expect(show("done")).toEqual(["1/1", "1/1", "2/3", "3/6", "3/6", "4/6", "4/6", "4/6", "4/6"]);
  });

  it("stacks done first, then the other statuses from the last, then unknown ones", () => {
    const flow = [{ time: 0, statuses: { blocked: { tickets: 1, points: 0 }, todo: { tickets: 1, points: 0 } } }];
    expect(flowStatuses(board(), flow)).toEqual(["done", "in-progress", "todo", "blocked"]);
  });
});

describe("velocity", () => {
  it("counts the points done in each sprint as of its end", () => {
    // Sprint 2 is planned, so it has no bar yet.
    const v = velocity(board(), history(), at(30));
    expect(v.map((x) => [x.sprint.number, x.points, x.tickets])).toEqual([[1, 6, 4]]);
  });

  it("counts a carried-over ticket in the sprint it got done in", () => {
    const b = board();
    b.sprints[1]!.state = "closed";
    const v = velocity(b, history(), at(30));
    expect(v.map((x) => [x.sprint.number, x.points, x.tickets])).toEqual([[1, 6, 4], [2, 5, 1]]);
  });
});

describe("cycleTimes", () => {
  it("runs from first leaving todo to done, for the tickets done in the sprint", () => {
    const { cycles, createdDone } = cycleTimes(board(), history(), "1", { from: at(2), to: at(14) - 1 });
    expect(cycles.map((c) => [c.path, c.done - c.start])).toEqual([
      ["tickets/SPD-2.md", at(4, 15, 30) - at(3, 10)],
      ["tickets/SPD-3.md", 0], // todo to done in one commit
      ["tickets/SPD-4.md", 0],
    ]);
    expect(createdDone).toEqual(["SPD-1"]);
  });

  it("starts when a ticket is created past todo, and ends when it last got done", () => {
    const h: History = {
      head: "x",
      tickets: [ticket("SPD-9", [at(3, 8), f("in-progress", "1")], [at(3, 9), f("done", "1")],
        [at(3, 10), f("in-progress", "1")], [at(3, 12), f("done", "1")], [at(20), f("todo", "1")])],
    };
    const { cycles } = cycleTimes(board(), h, "1", { from: at(2), to: at(14) - 1 });
    expect(cycles).toEqual([{ id: "SPD-9", path: "tickets/SPD-9.md", start: at(3, 8), done: at(3, 12) }]);
    // Reopened after the sprint, so not done in it as of now.
    expect(cycleTimes(board(), h, "1", { from: at(2), to: at(21) }).cycles).toEqual([]);
  });

  it("has none for a ticket created done and edited while done, until it's reopened", () => {
    const r = { from: at(2), to: at(14) - 1 };
    const steps: [number, Record<string, unknown>][] = [[at(3, 9), f("done", "1", 1)], [at(3, 11), f("done", "1", 2)]];
    const h = (...more: typeof steps): History => ({ head: "x", tickets: [ticket("SPD-9", ...steps, ...more)] });
    expect(cycleTimes(board(), h(), "1", r)).toEqual({ cycles: [], createdDone: ["SPD-9"] });
    const reopened = h([at(4, 9), f("in-progress", "1", 2)], [at(4, 10), f("done", "1", 2)]);
    expect(cycleTimes(board(), reopened, "1", r).cycles).toEqual([{ id: "SPD-9", path: "tickets/SPD-9.md", start: at(4, 9), done: at(4, 10) }]);
  });
});

describe("cancelled tickets", () => {
  const r = { from: at(2), to: at(14) - 1 };
  const h = (): History => ({
    head: "h",
    tickets: [
      ticket("SPD-1", [at(1, 9), f("todo", "1", 2)], [at(3, 12), f("done", "1", 2)]),
      // Cancelled during the sprint.
      ticket("SPD-2", [at(1, 9), f("todo", "1", 3)], [at(5, 12), f("cancelled", "1", 3)]),
      // Cancelled before it, then brought back during it.
      ticket("SPD-3", [at(1, 9), f("cancelled", "1", 5)], [at(6, 12), f("todo", "1", 5)]),
    ],
  });

  it("takes them out of a sprint's scope, without counting them as done", () => {
    const s = sprintSeries(board(), h(), "1", r);
    expect(s.map((p) => [p.scope, p.done, p.remaining, p.tickets, p.changed])).toEqual([
      [5, 0, 5, 2, []],
      [5, 2, 3, 2, ["SPD-1"]],
      [2, 2, 0, 1, ["SPD-2"]],
      [7, 2, 5, 2, ["SPD-3"]],
      [7, 2, 5, 2, []],
    ]);
  });

  it("leaves them out of the cumulative flow", () => {
    for (const flow of [cumulativeFlow(board(), h(), "1", r), rangeFlow(board(), h(), r)]) {
      expect(flow[0]!.statuses).toEqual({ todo: { tickets: 2, points: 5 } });
      expect(flow.flatMap((p) => Object.keys(p.statuses))).not.toContain("cancelled");
    }
  });

  it("leaves them out of velocity and cycle times", () => {
    const history: History = { head: "h", tickets: [ticket("SPD-1", [at(1, 9), f("todo", "1", 2)], [at(3, 12), f("cancelled", "1", 2)])] };
    expect(velocity(board(), history, at(30))[0]).toMatchObject({ points: 0, tickets: 0 });
    expect(cycleTimes(board(), history, "1", r)).toEqual({ cycles: [], createdDone: [] });
  });
});

describe("axes and numbers", () => {
  it("marks an hour in minutes, a day in hours and a sprint in days", () => {
    const day = timeTicks({ from: at(4), to: at(5) - 1 });
    expect(day.map((t) => t.label)).toEqual(["00:00", "03:00", "06:00", "09:00", "12:00", "15:00", "18:00", "21:00"]);
    const hour = timeTicks({ from: at(4, 22, 42), to: at(4, 23, 50) });
    expect(hour.map((t) => t.label)).toEqual(["22:50", "23:00", "23:10", "23:20", "23:30", "23:40", "23:50"]);
    const halves = timeTicks({ from: at(4, 20), to: at(4, 23, 30) });
    expect(halves.map((t) => t.label)).toEqual(["20:00", "20:30", "21:00", "21:30", "22:00", "22:30", "23:00", "23:30"]);
    const hours = timeTicks({ from: at(4, 18), to: at(4, 23, 30) });
    expect(hours.map((t) => t.label)).toEqual(["18:00", "19:00", "20:00", "21:00", "22:00", "23:00"]);
    const sprint = timeTicks({ from: at(2), to: at(14) - 1 });
    expect(sprint.map((t) => new Date(t.time).getDate())).toEqual([2, 4, 6, 8, 10, 12]);
  });

  it("rounds the value axis", () => {
    expect(valueTicks(0)).toEqual([0, 1]);
    expect(valueTicks(4)).toEqual([0, 1, 2, 3, 4]);
    expect(valueTicks(17)).toEqual([0, 5, 10, 15, 20]);
    expect(valueTicks(24)).toEqual([0, 5, 10, 15, 20, 25]);
  });

  it("formats durations and takes medians", () => {
    expect([0, 59e3, 5 * 60e3, 3 * 3600e3 + 120e3, 26 * 3600e3].map(formatDuration))
      .toEqual(["0 min", "1 min", "5 min", "3 h 2 min", "1 d 2 h"]);
    expect(median([])).toBeNull();
    expect(median([3, 1, 2])).toBe(2);
    expect(median([4, 1, 2, 3])).toBe(2.5);
  });
});

describe("workRange", () => {
  const r = { from: 0, to: 1000 * 60 * 60 * 24 };
  it("spans the first change to the last, with a little room", () => {
    const h = 60 * 60 * 1000;
    expect(workRange([10 * h, 11 * h, 10.5 * h], r)).toEqual({ from: 10 * h - 0.03 * h, to: 11 * h + 0.03 * h });
  });
  it("keeps inside the range, and needs two changes", () => {
    expect(workRange([10, 20], r)).toEqual({ from: 0, to: 20 + 60000 });
    expect(workRange([10], r)).toBeNull();
    expect(workRange([], r)).toBeNull();
  });
});

describe("cumulative flow over days", () => {
  // SPD-1 is in sprint 1, todo then done on the 3rd; SPD-2 in sprint 2,
  // todo then in-progress on the 17th; SPD-3 in no sprint.
  const h: History = {
    head: "h",
    tickets: [
      ticket("SPD-1", [at(1, 9), { status: "todo", sprint: "1", points: 2 }], [at(3, 12), { status: "done", sprint: "1", points: 2 }]),
      ticket("SPD-2", [at(1, 9), { status: "todo", sprint: "2", points: 3 }], [at(17, 12), { status: "in-progress", sprint: "2", points: 3 }]),
      ticket("SPD-3", [at(1, 9), { status: "todo", sprint: "backlog" }]),
    ],
  };

  it("counts every ticket in each status, whatever its sprint", () => {
    const r = dayRange("2026-11-02", "2026-11-20", at(30))!;
    const flow = rangeFlow(board(), h, r).map((f) => [new Date(f.time).getDate(), f.statuses]);
    expect(flow).toEqual([
      [2, { todo: { tickets: 3, points: 5 } }],
      [3, { todo: { tickets: 2, points: 3 }, done: { tickets: 1, points: 2 } }],
      [17, { todo: { tickets: 1, points: 0 }, done: { tickets: 1, points: 2 }, "in-progress": { tickets: 1, points: 3 } }],
      [20, { todo: { tickets: 1, points: 0 }, done: { tickets: 1, points: 2 }, "in-progress": { tickets: 1, points: 3 } }],
    ]);
  });

  it("takes whole days, up to now, in order", () => {
    expect(dayRange("2026-11-02", "2026-11-03", at(30))).toEqual({ from: at(2), to: at(4) - 1 });
    expect(dayRange("2026-11-02", "2026-11-30", at(10, 12))).toEqual({ from: at(2), to: at(10, 12) });
    expect(dayRange("2026-11-05", "2026-11-02", at(30))).toBeNull();
    expect(dayRange("", "2026-11-02", at(30))).toBeNull();
  });
});
