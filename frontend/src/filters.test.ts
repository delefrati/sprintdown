import { describe, expect, it } from "vitest";
import { choices, passes, pickCount, readAll, readPicks, sharedQuery, teamFields, toggled, valueOf, withPicks, writePicks, type Picks } from "./filters";
import { ticket } from "./testdata";

const none: Picks = { status: [], owner: [], epic: [] };

describe("readPicks", () => {
  it("reads owners joined with commas, and statuses and epics from repeated keys", () => {
    expect(readPicks({ owner: "ana,-" }, "owner")).toEqual(["ana", "-"]);
    expect(readPicks({ epic: ["a, b", "c"] }, "epic")).toEqual(["a, b", "c"]);
    expect(readPicks({ status: "todo" }, "status")).toEqual(["todo"]);
  });

  it("leaves out empty values and repeats, and reads nothing from a missing key", () => {
    expect(readPicks({ owner: ",ana,,ana" }, "owner")).toEqual(["ana"]);
    expect(readPicks({ epic: ["", null, "x", "x"] }, "epic")).toEqual(["x"]);
    expect(readAll({})).toEqual({ ...none, points: [], waiting: [] });
    expect(readAll({ component: "api" }, ["component"])).toEqual({ component: ["api"] });
  });
});

describe("writePicks", () => {
  it("writes what readPicks reads, one value as it always was, and none as no key", () => {
    expect(writePicks("owner", ["ana", "-"])).toBe("ana,-");
    expect(writePicks("epic", ["a, b", "c"])).toEqual(["a, b", "c"]);
    expect(writePicks("status", ["todo"])).toBe("todo");
    expect(writePicks("epic", [])).toBeUndefined();
    expect(withPicks({ q: "x", epic: "a" }, "epic", [])).toEqual({ q: "x", epic: undefined });
  });
});

describe("passes", () => {
  const t = ticket({ id: "SPD-1", status: "todo", owner: "ana", epic: "views" });
  const bare = ticket({ id: "SPD-2", status: "done" });

  it("takes any value checked in a filter, and every filter that has one", () => {
    expect(passes(t, none)).toBe(true);
    expect(passes(t, { ...none, status: ["done", "todo"] })).toBe(true);
    expect(passes(t, { ...none, status: ["done"] })).toBe(false);
    expect(passes(t, { ...none, owner: ["bo", "ana"], epic: ["-"] })).toBe(false);
  });

  it("counts no owner and no epic as values", () => {
    expect(passes(bare, { ...none, owner: ["-"], epic: ["-"] })).toBe(true);
    expect(passes(t, { ...none, owner: ["-"] })).toBe(false);
  });
});

describe("points, waiting and a team's fields", () => {
  const t = ticket({ id: "SPD-1", points: 2, extra: { component: "api", size: 3, flagged: true, tags: ["a"] } });
  const bare = ticket({ id: "SPD-2" });

  it("give each ticket a value, with none for a field it hasn't", () => {
    const value = valueOf((x) => x.id === "SPD-1");
    expect(["points", "waiting", "component", "size", "flagged"].map((k) => value(t, k))).toEqual(["2", "waiting", "api", "3", "true"]);
    expect(["points", "waiting", "component"].map((k) => value(bare, k))).toEqual(["-", "ready", "-"]);
    expect(valueOf()(ticket({ extra: { component: "" } }), "component")).toBe("-");
  });

  it("filter as the others, with any value checked in each", () => {
    const value = valueOf(() => false);
    expect(passes(t, { points: ["1", "2"], component: ["api"] }, value)).toBe(true);
    expect(passes(t, { points: ["2"], waiting: ["waiting"] }, value)).toBe(false);
    expect(passes(bare, { points: ["-"], component: ["-"], waiting: ["ready"] }, value)).toBe(true);
  });

  it("offer a team's field with plain values, and not one with a list on any ticket, or one named like a filter", () => {
    const ts = [t, bare, ticket({ extra: { component: null, tags: "b", q: "x", points: "x", Area: "z" } })];
    expect(teamFields(ts)).toEqual(["Area", "component", "flagged", "size"]);
  });

  it("list the values the tickets have, numbers by size, then none", () => {
    const ts = [10, 2, null, 1, 2].map((points) => ticket({ points }));
    expect(choices(ts, "points", "No points")).toEqual([["1", "1"], ["2", "2"], ["10", "10"], ["-", "No points"]]);
    expect(choices([t], "component")).toEqual([["api", "api"], ["-", "None"]]);
  });
});

describe("the rest", () => {
  it("toggles a value, and counts the values checked", () => {
    expect(toggled(["a"], "b")).toEqual(["a", "b"]);
    expect(toggled(["a", "b"], "a")).toEqual(["b"]);
    expect(pickCount({ status: ["a"], owner: ["b", "c"], epic: [] })).toBe(3);
  });

  it("passes on the search and every filter, and not the statuses, the scope or another key", () => {
    expect(sharedQuery({ q: "zoom", owner: "ana,-", epic: ["a", "b"], status: "todo", scope: "all" }))
      .toBe("q=zoom&owner=ana%2C-&epic=a&epic=b");
    expect(sharedQuery({ points: ["1", "2"], waiting: "ready", component: "api", other: "x" }, ["component"]))
      .toBe("points=1&points=2&waiting=ready&component=api");
    expect(sharedQuery({ status: "todo" })).toBe("");
  });
});
