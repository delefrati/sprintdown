import { beforeEach, describe, expect, it, vi } from "vitest";
import { api, post } from "./api";
import { dropClass, notices, placeTicket, placeTickets, slotAt, slotForAll } from "./moves";
import { board, inOrder, NO_TOKEN, offline, pending, sortedTickets, ticketIndex } from "./store";
import { answer, boardWith, deferred, testBoard, ticket } from "./testdata";
import { byRank } from "./tickets";
import type { Field, Ticket } from "./types";

vi.mock("./api", () => ({ api: vi.fn(), post: vi.fn() }));

const shown = (id: string) => ticketIndex.value.get(id)!;

// moveTicket drops t on a status or a sprint, with no place chosen.
function moveTicket(t: Ticket, field: Field, to: string) {
  return placeTicket(t, { to: { status: t.status, sprint: t.sprint, [field]: to }, list: "column", after: null, before: null });
}

beforeEach(() => {
  board.value = testBoard();
  offline.value = "";
  notices.clear();
  pending.clear();
  vi.mocked(api).mockReset();
  vi.mocked(post).mockReset();
});

describe("moveTicket", () => {
  it("shows the move everywhere while it's in flight, then the board the server reloaded", async () => {
    const reply = deferred<Response>();
    vi.mocked(post).mockReturnValue(reply.promise);
    vi.mocked(api).mockResolvedValue(answer(200, boardWith("SPD-1", { sprint: "backlog" })));
    const moving = moveTicket(shown("SPD-1"), "sprint", "backlog");
    expect(post).toHaveBeenCalledWith("/api/tickets/SPD-1/place", {
      from: { status: "todo", sprint: "1", rank: null }, to: { status: "todo", sprint: "backlog" },
      list: "column", after: null, before: null,
    });
    expect(shown("SPD-1").sprint).toBe("backlog");
    expect(sortedTickets.value.filter((t) => t.sprint === "backlog").map((t) => t.id)).toEqual(["SPD-1", "SPD-4"]);

    reply.resolve(answer(200, { commit: "abc", pushed: true }));
    await moving;
    expect(api).toHaveBeenCalledWith("/api/board", { headers: {}, cache: "no-store" });
    expect(pending.size).toBe(0);
    expect(board.value!.tickets.find((t) => t.id === "SPD-1")!.sprint).toBe("backlog");
    expect(notices.size).toBe(0);
  });

  it("doesn't move a ticket again while its move is in flight", async () => {
    vi.mocked(post).mockReturnValue(new Promise(() => {}));
    moveTicket(shown("SPD-1"), "sprint", "2");
    moveTicket(shown("SPD-1"), "sprint", "backlog");
    expect(post).toHaveBeenCalledTimes(1);
  });

  it("on a conflict, says why and shows the ticket as someone else left it", async () => {
    vi.mocked(post).mockResolvedValue(answer(409, { error: 'SPD-1 changed: its status is "in-progress" now, not "todo"' }));
    vi.mocked(api).mockResolvedValue(answer(200, boardWith("SPD-1", { status: "in-progress" })));
    await moveTicket(shown("SPD-1"), "status", "done");
    expect(shown("SPD-1").status).toBe("in-progress");
    expect(notices.get("SPD-1")).toEqual({
      kind: "error", text: 'Couldn\'t move SPD-1: SPD-1 changed: its status is "in-progress" now, not "todo".',
    });
  });

  it("lists what the checker found when it stops a move", async () => {
    vi.mocked(post).mockResolvedValue(answer(422, {
      error: "SPD-1: the move would break the ticket",
      problems: [{ path: "tickets/SPD-1.md", line: 4, msg: "sprint: 9 isn't in the sprints file" }],
    }));
    vi.mocked(api).mockResolvedValue(answer(304));
    await moveTicket(shown("SPD-1"), "sprint", "9");
    expect(notices.get("SPD-1")!.text).toBe(
      "Couldn't move SPD-1: SPD-1: the move would break the ticket: sprint: 9 isn't in the sprints file.");
    expect(shown("SPD-1").sprint).toBe("1");
  });

  it("warns when the move is committed but not pushed", async () => {
    vi.mocked(post).mockResolvedValue(answer(502, {
      error: "committed in /cache/main but can't push: remote hung up", commit: "abc", pushed: false,
    }));
    vi.mocked(api).mockResolvedValue(answer(200, boardWith("SPD-1", { sprint: "2" })));
    await moveTicket(shown("SPD-1"), "sprint", "2");
    expect(shown("SPD-1").sprint).toBe("2");
    expect(notices.get("SPD-1")!.kind).toBe("warn");
    expect(notices.get("SPD-1")!.text).toContain("Moved SPD-1, but it isn't pushed yet");
  });

  it("says when the server can't be reached or the token is old, and a new move clears the old message", async () => {
    vi.mocked(post).mockRejectedValueOnce(new TypeError("Failed to fetch"));
    await moveTicket(shown("SPD-1"), "status", "done");
    expect(notices.get("SPD-1")!.text).toContain("can't reach the sprintdown server");
    expect(shown("SPD-1").status).toBe("todo");

    vi.mocked(post).mockResolvedValueOnce(answer(401, { error: "missing or wrong token" }));
    await moveTicket(shown("SPD-1"), "status", "done");
    expect(notices.size).toBe(1);
    expect(notices.get("SPD-1")!.text).toContain("doesn't have the server's current token");
    expect(offline.value).toBe(NO_TOKEN);
    expect(api).not.toHaveBeenCalled();
  });

  it("keeps the ticket from the answer when the board can't be fetched after the move", async () => {
    vi.mocked(post).mockResolvedValue(answer(200, {
      ticket: { ...board.value!.tickets[1]!, status: "done" }, commit: "abc", pushed: true,
    }));
    vi.mocked(api).mockRejectedValue(new TypeError("Failed to fetch"));
    await moveTicket(shown("SPD-1"), "status", "done");
    expect(pending.size).toBe(0);
    expect(shown("SPD-1").status).toBe("done");
  });

  it("with a duplicate ID, shows the move on the ticket the server moves: the first", async () => {
    board.value = { ...testBoard(), tickets: [...testBoard().tickets, ticket({ id: "SPD-1", path: "tickets/copy.md" })] };
    vi.mocked(post).mockReturnValue(new Promise(() => {}));
    moveTicket(shown("SPD-1"), "status", "done");
    expect(sortedTickets.value.filter((t) => t.id === "SPD-1").map((t) => t.path + " " + t.status))
      .toEqual(["tickets/SPD-1.md done", "tickets/copy.md todo"]);
  });
});

describe("byRank", () => {
  it("puts ranked tickets first, lowest first, then the rest by ID, and ties by ID", () => {
    const list = [
      ticket({ id: "SPD-10" }), ticket({ id: "SPD-2", rank: null }), ticket({ id: "SPD-9", rank: 2 }),
      ticket({ id: "SPD-8", rank: 1 }), ticket({ id: "SPD-4", rank: 1 }), ticket({ id: "SPD-7", rank: -0.5 }),
    ];
    expect(list.sort(byRank).map((t) => t.id)).toEqual(["SPD-7", "SPD-4", "SPD-8", "SPD-9", "SPD-2", "SPD-10"]);
  });
});

describe("inOrder", () => {
  const list = () => [ticket({ id: "SPD-1", rank: 1 }), ticket({ id: "SPD-2", rank: 2 }), ticket({ id: "SPD-3", rank: 3 })];
  const place = { to: { status: "todo", sprint: "1" }, list: "column" as const };
  const ids = (ts: Ticket[]) => ts.map((t) => t.id);

  it("shows a card in flight where it was dropped", () => {
    pending.set("SPD-3", { ...place, after: "SPD-1", before: "SPD-2" });
    expect(ids(inOrder(list()))).toEqual(["SPD-1", "SPD-3", "SPD-2"]);
    pending.set("SPD-3", { ...place, after: null, before: "SPD-1" });
    expect(ids(inOrder(list()))).toEqual(["SPD-3", "SPD-1", "SPD-2"]);
    pending.set("SPD-1", { ...place, after: "SPD-2", before: null });
    pending.delete("SPD-3");
    expect(ids(inOrder(list()))).toEqual(["SPD-2", "SPD-1", "SPD-3"]);
  });

  it("leaves a card in flight in rank order when no place was chosen, or its neighbours aren't there", () => {
    pending.set("SPD-1", { ...place, after: null, before: null });
    expect(ids(inOrder(list()))).toEqual(["SPD-1", "SPD-2", "SPD-3"]);
    pending.set("SPD-1", { ...place, after: "SPD-99", before: null });
    expect(ids(inOrder(list()))).toEqual(["SPD-1", "SPD-2", "SPD-3"]);
  });
});

describe("slotAt", () => {
  const list = [ticket({ id: "SPD-1" }), ticket({ id: "SPD-2" }), ticket({ id: "SPD-3" })];
  const dragged = ticket({ id: "SPD-9" });
  const mids = [10, 30, 50];

  it("finds the cards above and below a height", () => {
    expect(slotAt(list, mids, 0, dragged)).toEqual({ index: 0, after: null, before: "SPD-1" });
    expect(slotAt(list, mids, 20, dragged)).toEqual({ index: 1, after: "SPD-1", before: "SPD-2" });
    expect(slotAt(list, mids, 60, dragged)).toEqual({ index: 3, after: "SPD-3", before: null });
    expect(slotAt([], [], 60, dragged)).toEqual({ index: 0, after: null, before: null });
  });

  it("is null right above and right below the dragged card, where it already is", () => {
    expect(slotAt(list, mids, 20, list[1]!)).toBeNull();
    expect(slotAt(list, mids, 40, list[1]!)).toBeNull();
    expect(slotAt(list, mids, 0, list[1]!)).toEqual({ index: 0, after: null, before: "SPD-1" });
  });

  it("leaves out the dragged card and cards the server may not have as neighbours", () => {
    const held = [ticket({ id: "SPD-1" }), ticket({ id: "SPD-2", local: { remote: null } }), ticket({ id: "" , path: "tickets/x.md"}), ticket({ id: "SPD-3" })];
    expect(slotAt(held, [10, 30, 50, 70], 40, dragged)).toEqual({ index: 2, after: "SPD-1", before: "SPD-3" });
    expect(slotAt(list, mids, 60, list[0]!)).toEqual({ index: 3, after: "SPD-3", before: null });
  });
});

describe("dropClass", () => {
  it("draws the line above the card at the slot, or below the last one", () => {
    expect(dropClass(1, 1, 3)).toBe("drop-above");
    expect(dropClass(1, 0, 3)).toBeUndefined();
    expect(dropClass(3, 2, 3)).toBe("drop-below");
    expect(dropClass(3, 1, 3)).toBeUndefined();
    expect(dropClass(-1, 0, 3)).toBeUndefined();
  });
});

describe("slotForAll", () => {
  const list = ["SPD-1", "SPD-2", "SPD-3", "SPD-4"].map((id) => ticket({ id }));
  const mids = [10, 30, 50, 70];

  it("leaves the cards out of the neighbours, and lands between the others", () => {
    expect(slotForAll(list, mids, 60, [list[0]!, list[2]!])).toEqual({ index: 3, after: "SPD-2", before: "SPD-4" });
  });

  it("is nowhere inside or next to cards already side by side in that order", () => {
    const cards = [list[1]!, list[2]!];
    for (const y of [20, 40, 60]) expect(slotForAll(list, mids, y, cards)).toBeNull();
    expect(slotForAll(list, mids, 0, cards)).toEqual({ index: 0, after: null, before: "SPD-1" });
    expect(slotForAll(list, mids, 80, cards)).toEqual({ index: 4, after: "SPD-4", before: null });
  });

  it("gathers cards with others between them, wherever they land", () => {
    expect(slotForAll(list, mids, 40, [list[0]!, list[2]!])).toEqual({ index: 2, after: "SPD-2", before: "SPD-4" });
  });

  it("lands anywhere for cards from another list", () => {
    const other = ticket({ id: "SPD-9", status: "done" });
    expect(slotForAll(list, mids, 20, [other, list[1]!])).toEqual({ index: 1, after: "SPD-1", before: "SPD-3" });
  });
});

describe("placeTickets", () => {
  const sent = (...ids: string[]) => ids.map((id) => ({ ticket: shown(id), to: { status: "done", sprint: "1" } }));

  it("posts them together, and shows them together in that order while in flight", async () => {
    const reply = deferred<Response>();
    vi.mocked(post).mockReturnValue(reply.promise);
    vi.mocked(api).mockResolvedValue(answer(200, testBoard()));
    const moving = placeTickets(sent("SPD-10", "SPD-1"), { list: "column", after: "SPD-2", before: null });
    expect(post).toHaveBeenCalledWith("/api/tickets/place", {
      list: "column", after: "SPD-2", before: null,
      cards: [
        { id: "SPD-10", from: { status: "todo", sprint: "1", rank: null }, to: { status: "done", sprint: "1" } },
        { id: "SPD-1", from: { status: "todo", sprint: "1", rank: null }, to: { status: "done", sprint: "1" } },
      ],
    });
    const done = inOrder(sortedTickets.value.filter((t) => t.status === "done")).map((t) => t.id);
    expect(done).toEqual(["SPD-2", "SPD-10", "SPD-1"]);

    reply.resolve(answer(200, { commit: "abc", pushed: true }));
    await moving;
    expect(pending.size).toBe(0);
    expect(notices.size).toBe(0);
  });

  it("shows them at the end of their list while in flight", () => {
    vi.mocked(post).mockReturnValue(new Promise(() => {}));
    placeTickets([{ ticket: shown("SPD-1"), to: { status: "todo", sprint: "1" } }], { list: "column", at: "top" });
    expect(pending.get("SPD-1")).toEqual({ to: { status: "todo", sprint: "1" }, list: "column", after: null, before: "SPD-10" });
    expect(inOrder(sortedTickets.value.filter((t) => t.status === "todo" && t.sprint === "1")).map((t) => t.id)).toEqual(["SPD-1", "SPD-10"]);
  });

  it("on a conflict, says why under one notice, and every card goes back", async () => {
    vi.mocked(post).mockResolvedValue(answer(409, { error: 'SPD-1 changed: its status is "done" now, not "todo"' }));
    vi.mocked(api).mockResolvedValue(answer(200, testBoard()));
    await placeTickets(sent("SPD-10", "SPD-1"), { list: "column" });
    expect(pending.size).toBe(0);
    expect(shown("SPD-10").status).toBe("todo");
    expect([...notices.values()].map((n) => n.text)).toEqual(['Couldn\'t move SPD-10, SPD-1: SPD-1 changed: its status is "done" now, not "todo".']);
  });

  it("sends nothing while one of them has a move in flight, or is changed in the clone", async () => {
    vi.mocked(post).mockReturnValue(new Promise(() => {}));
    moveTicket(shown("SPD-1"), "status", "done");
    vi.mocked(post).mockClear();
    await placeTickets(sent("SPD-10", "SPD-1"), { list: "column" });
    expect(post).not.toHaveBeenCalled();
    pending.clear();

    const b = testBoard();
    b.tickets.find((t) => t.id === "SPD-1")!.local = { remote: null, kinds: ["edited"] };
    board.value = b;
    await placeTickets(sent("SPD-10", "SPD-1"), { list: "column" });
    expect(post).not.toHaveBeenCalled();
    expect(notices.get("SPD-1")?.text).toContain("Can't move SPD-1");
  });
});
