import { describe, expect, it } from "vitest";
import {
  activeSprint, addDays, candidates, closingEnd, firstPlanned, keepPickable, lastClosed, lastFinishedPoints, localDay, nextSprint, openTickets, sprintCounts, sprintDays,
} from "./sprintActions";
import { testBoard, ticket } from "./testdata";
import type { Sprint, Ticket } from "./types";

const sprint = (number: number, state: Sprint["state"], start: string, end: string, goal = ""): Sprint => ({ number, state, start, end, goal });
const board = (sprints: Sprint[], tickets: Ticket[] = []) => ({ ...testBoard(), sprints, tickets });

describe("days", () => {
  it("adds across a month and a year", () => {
    expect(addDays("2026-11-30", 1)).toBe("2026-12-01");
    expect(addDays("2026-12-31", 1)).toBe("2027-01-01");
    expect(addDays("2026-03-01", -1)).toBe("2026-02-28");
  });

  it("doesn't slip over a daylight saving change", () => {
    expect(addDays("2026-03-07", 1)).toBe("2026-03-08");
    expect(addDays("2026-03-08", 1)).toBe("2026-03-09");
    expect(sprintDays("2026-03-02", "2026-03-15")).toBe(14);
  });

  it("counts both ends of a sprint", () => {
    expect(sprintDays("2026-11-07", "2026-11-07")).toBe(1);
    expect(sprintDays("2026-11-02", "2026-11-15")).toBe(14);
  });

  it("reads the date on this computer", () => {
    expect(localDay(new Date(2026, 10, 9, 23, 30))).toBe("2026-11-09");
  });
});

describe("closingEnd", () => {
  it("is yesterday", () => expect(closingEnd(sprint(1, "active", "2026-11-02", "2026-11-20"), "2026-11-10")).toBe("2026-11-09"));
  it("is yesterday for a sprint past its end, too", () => expect(closingEnd(sprint(1, "active", "2026-11-07", "2026-11-07"), "2026-11-10")).toBe("2026-11-09"));
  it("is never before its start, for a sprint that started today", () => expect(closingEnd(sprint(1, "active", "2026-11-10", "2026-11-20"), "2026-11-10")).toBe("2026-11-10"));
  it("is never before a start still to come", () => expect(closingEnd(sprint(1, "active", "2026-11-12", "2026-11-20"), "2026-11-10")).toBe("2026-11-12"));
});

describe("nextSprint", () => {
  const closing = sprint(1, "active", "2026-11-02", "2026-11-15");

  it("takes the first planned sprint by start, keeping its length and goal", () => {
    const b = board([closing, sprint(3, "planned", "2026-12-20", "2026-12-30"), sprint(2, "planned", "2026-11-20", "2026-11-29", "Next up")]);
    expect(nextSprint(b, closing, "2026-11-10")).toEqual({ number: 2, planned: true, start: "2026-11-10", end: "2026-11-19", goal: "Next up" });
  });

  it("makes a new one as long as the last, numbered after it", () => {
    expect(nextSprint(board([closing]), closing, "2026-11-10")).toEqual({ number: 2, planned: false, start: "2026-11-10", end: "2026-11-23", goal: "" });
  });

  it("starts the day after a sprint that started today", () => {
    const today = sprint(1, "active", "2026-11-10", "2026-11-10");
    expect(nextSprint(board([today]), today, "2026-11-10").start).toBe("2026-11-11");
  });

  it("starts today with none closing", () => {
    const closed = sprint(1, "closed", "2026-11-02", "2026-11-08");
    expect(nextSprint(board([closed]), undefined, "2026-11-10")).toMatchObject({ number: 2, start: "2026-11-10", end: "2026-11-16" });
  });

  it("suggests two weeks with no sprints yet", () => {
    expect(nextSprint(board([]), undefined, "2026-11-10")).toEqual({ number: 1, planned: false, start: "2026-11-10", end: "2026-11-23", goal: "" });
  });
});

describe("which sprints", () => {
  const b = board([sprint(1, "closed", "2026-10-01", "2026-10-02"), sprint(2, "closed", "2026-10-03", "2026-10-04"), sprint(3, "active", "2026-11-01", "2026-11-20"), sprint(4, "planned", "2026-12-01", "2026-12-02")]);
  it("finds the active one", () => expect(activeSprint(b)?.number).toBe(3));
  it("finds the last closed one", () => expect(lastClosed(b)?.number).toBe(2));
  it("finds the first planned one", () => expect(firstPlanned(b)?.number).toBe(4));
  it("finds none of them on an empty file", () => {
    expect([activeSprint(board([])), lastClosed(board([])), firstPlanned(board([]))]).toEqual([undefined, undefined, undefined]);
  });
});

describe("tickets", () => {
  const tickets = [
    ticket({ id: "SPD-1", sprint: "1", points: 3 }), ticket({ id: "SPD-2", sprint: "1", status: "done", points: 2 }),
    ticket({ id: "SPD-3", sprint: "1", status: "cancelled", points: 8 }), ticket({ id: "SPD-4", sprint: "1", points: 21, extra: { type: "epic" } }),
    ticket({ id: "SPD-5", sprint: "2", points: 5 }),
  ];
  const b = board([sprint(1, "active", "2026-11-02", "2026-11-20")], tickets);

  it("only moves the open tickets of the sprint", () => expect(openTickets(b, "1").map((t) => t.id)).toEqual(["SPD-1"]));
  it("counts what's done and open, without cancelled tickets and epics", () => {
    expect(sprintCounts(b, "1")).toEqual({ doneTickets: 1, donePoints: 2, openTickets: 1, openPoints: 3 });
  });
  it("goes by the closing sprint for the guide, or the last closed", () => {
    expect(lastFinishedPoints(b, b.sprints[0])).toBe(2);
    expect(lastFinishedPoints(board([sprint(1, "closed", "2026-11-02", "2026-11-20")], tickets), undefined)).toBe(2);
    expect(lastFinishedPoints(board([]), undefined)).toBeNull();
  });
});

describe("picking from the backlog", () => {
  const backlog = [
    ticket({ id: "SPD-1", sprint: "backlog" }), // ready
    ticket({ id: "SPD-2", sprint: "backlog", depends_on: ["SPD-1"] }), // waits on a backlog ticket
    ticket({ id: "SPD-3", sprint: "backlog", depends_on: ["SPD-2"] }), // waits on that one
    ticket({ id: "SPD-4", sprint: "backlog", depends_on: ["SPD-9"] }), // waits on an open ticket elsewhere
    ticket({ id: "SPD-5", sprint: "backlog", depends_on: ["SPD-8"] }), // its dependency is done
    ticket({ id: "SPD-6", sprint: "backlog", status: "done" }),
    ticket({ id: "SPD-7", sprint: "backlog", extra: { type: "epic" } }),
  ];
  const b = board([], [...backlog, ticket({ id: "SPD-8", sprint: "1", status: "done" }), ticket({ id: "SPD-9", sprint: "1" })]);
  const waits = (picked: string[]) => Object.fromEntries(candidates(b, backlog, new Set(picked)).map((c) => [c.ticket.id, c.waits]));

  it("offers the open tickets, and says what each waits on", () => {
    expect(waits([])).toEqual({ "SPD-1": [], "SPD-2": ["SPD-1"], "SPD-3": ["SPD-2"], "SPD-4": ["SPD-9"], "SPD-5": [] });
  });

  it("lets a ticket be picked once what it waits on is picked", () => {
    expect(waits(["SPD-1"])["SPD-2"]).toEqual([]);
    expect(waits(["SPD-1"])["SPD-3"]).toEqual(["SPD-2"]);
    expect(waits(["SPD-1", "SPD-2"])["SPD-3"]).toEqual([]);
  });

  it("drops what can't stay when one it waits on is unpicked", () => {
    expect([...keepPickable(b, backlog, new Set(["SPD-2", "SPD-3", "SPD-5"]))]).toEqual(["SPD-5"]);
    expect([...keepPickable(b, backlog, new Set(["SPD-1", "SPD-2", "SPD-3"]))]).toEqual(["SPD-1", "SPD-2", "SPD-3"]);
  });
});
