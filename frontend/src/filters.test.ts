import { describe, expect, it } from "vitest";
import { passes, pickCount, readAll, readPicks, sharedQuery, toggled, withPicks, writePicks, type Picks } from "./filters";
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
    expect(readAll({})).toEqual(none);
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

describe("the rest", () => {
  it("toggles a value, and counts the values checked", () => {
    expect(toggled(["a"], "b")).toEqual(["a", "b"]);
    expect(toggled(["a", "b"], "a")).toEqual(["b"]);
    expect(pickCount({ status: ["a"], owner: ["b", "c"], epic: [] })).toBe(3);
  });

  it("passes on the search, the owners and the epics, and not the statuses or the scope", () => {
    expect(sharedQuery({ q: "zoom", owner: "ana,-", epic: ["a", "b"], status: "todo", scope: "all" }))
      .toBe("q=zoom&owner=ana%2C-&epic=a&epic=b");
    expect(sharedQuery({ status: "todo" })).toBe("");
  });
});
