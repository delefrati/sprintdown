import { describe, expect, it } from "vitest";
import { byID, epicChoices, fieldValue, localText, matchesEpic, matchesSearch, NO_EPIC, ownerName, ownerSuggestions, ownerText, points, searchWords, sharedFilters, sprintLabel, ticketsByID, timeAgo, uniq, waitingOn } from "./tickets";
import { ticket, testBoard } from "./testdata";

describe("ownerText", () => {
  const names = { ana: "Ana Lee", bo: "bo", cy: "  ", di: " Di Lu " };

  it("shows the name with the handle, or the handle alone", () => {
    expect(ownerText("ana", names)).toBe("Ana Lee (@ana)");
    expect(ownerText("ed", names)).toBe("@ed");
    expect(ownerText("ana")).toBe("@ana");
    expect(ownerText("", names)).toBe("");
  });

  it("leaves out a name that's the handle itself, or blank, and trims one", () => {
    expect(ownerText("bo", names)).toBe("@bo");
    expect(ownerText("cy", names)).toBe("@cy");
    expect(ownerText("di", names)).toBe("Di Lu (@di)");
  });

  it("only counts a handle the names have, not one an object has", () => {
    for (const h of ["constructor", "toString", "__proto__", "hasOwnProperty"]) {
      expect(ownerName(h, names)).toBe("");
      expect(ownerText(h, names)).toBe("@" + h);
    }
  });
});

describe("ownerSuggestions", () => {
  const owners = (...names: string[]) => names.map((owner) => ticket({ owner }));

  it("has the tickets' owners, then the people, then the collaborators", () => {
    expect(ownerSuggestions(owners("zed", "bo"), ["yan", "ana"], ["xi", "cy"])).toEqual(["bo", "zed", "yan", "ana", "xi", "cy"]);
  });

  it("lists a handle once, where it's first found, and skips tickets with no owner", () => {
    expect(ownerSuggestions(owners("bo", "", "bo"), ["bo", "ana", "ana"], ["ana", "bo", "cy"])).toEqual(["bo", "ana", "cy"]);
  });

  it("works from the tickets alone, offline and with no settings", () => {
    expect(ownerSuggestions(owners("bo"))).toEqual(["bo"]);
    expect(ownerSuggestions([])).toEqual([]);
  });

  it("keeps handles that differ in case apart, as owners do", () => {
    expect(ownerSuggestions(owners("bo"), ["Bo"])).toEqual(["bo", "Bo"]);
  });
});

describe("byID", () => {
  it("sorts by prefix, then by number", () => {
    const ids = ["SPD-10", "ABC-3", "SPD-2", "SPD-1"].map((id) => ticket({ id, path: id + ".md" }));
    expect(ids.sort(byID).map((t) => t.id)).toEqual(["ABC-3", "SPD-1", "SPD-2", "SPD-10"]);
  });

  it("puts IDs without a number last, then sorts by path", () => {
    const ts = [ticket({ id: "", path: "b.md" }), ticket({ id: "", path: "a.md" })];
    expect(ts.sort(byID).map((t) => t.path)).toEqual(["a.md", "b.md"]);
  });
});

describe("points", () => {
  it("adds points, counting missing ones as 0, rounded to 2 places", () => {
    expect(points([ticket({ points: 0.1 }), ticket({ points: 0.2 }), ticket({ points: null })])).toBe(0.3);
  });
});

describe("sprintLabel", () => {
  it.each([
    ["backlog", "Backlog"],
    ["7", "Sprint 7"],
    ["", "—"],
    ["someday", "someday"],
  ])("%s is %s", (v, want) => {
    expect(sprintLabel(v)).toBe(want);
  });
});

describe("uniq", () => {
  it("drops empty values and sorts", () => {
    expect(uniq(["b", "", "a", "b", null, undefined])).toEqual(["a", "b"]);
  });
});

describe("waitingOn", () => {
  it("lists dependencies that don't exist or aren't done", () => {
    const b = testBoard();
    const all = ticketsByID(b.tickets);
    const t = ticket({ depends_on: ["SPD-1", "SPD-2", "SPD-99"] });
    expect(waitingOn(b, t.depends_on, (id) => all.get(id)?.status)).toEqual(["SPD-1", "SPD-99"]);
  });

  it("doesn't wait on a cancelled ticket", () => {
    const statuses: Record<string, string> = { "SPD-1": "cancelled", "SPD-2": "todo" };
    expect(waitingOn(testBoard(), ["SPD-1", "SPD-2"], (id) => statuses[id])).toEqual(["SPD-2"]);
  });
});

describe("timeAgo", () => {
  const now = Date.parse("2026-11-06T12:00:00Z");
  it.each([
    ["2026-11-06T11:59:40Z", "just now"],
    ["2026-11-06T11:55:00Z", "5 minutes ago"],
    ["2026-11-06T09:00:00Z", "3 hours ago"],
    ["2026-11-05T12:00:00Z", "yesterday"],
    ["2026-11-04T10:00:00Z", "2 days ago"],
    ["2026-10-20T12:00:00Z", "2 weeks ago"],
  ])("%s is %s", (iso, want) => {
    expect(timeAgo(iso, now)).toBe(want);
  });
});

describe("fieldValue", () => {
  it.each([
    [null, "—"], ["", "—"], ["todo", "todo"], [3, "3"], [["SPD-1", "SPD-2"], "SPD-1, SPD-2"], [[], "—"],
    [{ a: 1 }, '{"a":1}'], [false, "false"], [[{ url: "x" }], '[{"url":"x"}]'],
  ])("%j is %s", (v, want) => {
    expect(fieldValue(v)).toBe(want);
  });
});

describe("localText", () => {
  const remote = ticket({ id: "SPD-1" });
  it.each([
    [ticket({ id: "SPD-1" }), ""],
    [ticket({ id: "SPD-1", status: "done", local: { remote } }), "done here, todo on origin/main"],
    [ticket({ id: "SPD-1", sprint: "backlog", local: { remote } }), "Backlog here, Sprint 1 on origin/main"],
    [ticket({ id: "SPD-1", status: "done", sprint: "2", local: { remote } }),
      "done here, todo on origin/main; Sprint 2 here, Sprint 1 on origin/main"],
    [ticket({ id: "SPD-1", title: "Renamed", local: { remote } }), "edited here, not on origin/main"],
    [ticket({ id: "SPD-1", local: { remote: null } }), "new here, not on origin/main"],
    [ticket({ id: "SPD-1", local: { remote: null, deleted: true } }), "deleted here, still on origin/main"],
    [ticket({ id: "SPD-1", local: { remote: null, unparsed: true } }), "doesn't parse here, shown as on origin/main"],
  ])("%#: %s", (t, want) => {
    expect(localText(t, "origin/main")).toBe(want);
  });
});

describe("the shared filters", () => {
  const t = ticket({ id: "SPD-7", title: "Saved filters", epic: "views" });
  const bare = ticket({ id: "SPD-8" });

  it("matches every word of a search, in any order, case aside", () => {
    expect(searchWords("  Filters  SAVED ")).toEqual(["filters", "saved"]);
    expect(matchesSearch(t, searchWords("filters saved"))).toBe(true);
    expect(matchesSearch(t, searchWords("saved boards"))).toBe(false);
    expect(matchesSearch(t, [])).toBe(true);
  });

  it("matches any epic, no epic, or one epic", () => {
    expect([matchesEpic(t, ""), matchesEpic(bare, "")]).toEqual([true, true]);
    expect([matchesEpic(t, NO_EPIC), matchesEpic(bare, NO_EPIC)]).toEqual([false, true]);
    expect([matchesEpic(t, "views"), matchesEpic(bare, "views")]).toEqual([true, false]);
  });

  it("offers any, none, then each epic once", () => {
    expect(epicChoices([t, bare, { ...t, id: "SPD-9" }])).toEqual([["", "Any epic"], ["-", "No epic"], ["views", "views"]]);
  });

  it("passes on only a search and an epic that are set", () => {
    expect(sharedFilters({ q: "saved", epic: "views", owner: "ana", scope: "all" })).toEqual({ q: "saved", epic: "views" });
    expect(sharedFilters({ q: "", epic: ["a", "b"] })).toEqual({});
  });
});
