import { beforeEach, describe, expect, it, vi } from "vitest";
import { api, post } from "./api";
import { moveTicket, notices } from "./moves";
import { board, NO_TOKEN, offline, pending, sortedTickets, ticketIndex } from "./store";
import { answer, boardWith, deferred, testBoard, ticket } from "./testdata";

vi.mock("./api", () => ({ api: vi.fn(), post: vi.fn() }));

const shown = (id: string) => ticketIndex.value.get(id)!;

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
    expect(post).toHaveBeenCalledWith("/api/tickets/SPD-1/move", { field: "sprint", from: "1", to: "backlog" });
    expect(shown("SPD-1").sprint).toBe("backlog");
    expect(sortedTickets.value.filter((t) => t.sprint === "backlog").map((t) => t.id)).toEqual(["SPD-1", "SPD-4"]);

    reply.resolve(answer(200, { commit: "abc", pushed: true }));
    await moving;
    expect(api).toHaveBeenCalledWith("/api/board", { headers: {} });
    expect(pending.size).toBe(0);
    expect(board.value!.tickets.find((t) => t.id === "SPD-1")!.sprint).toBe("backlog");
    expect(notices.size).toBe(0);
  });

  it("doesn't move a ticket again while its move is in flight, or to where it is", async () => {
    vi.mocked(post).mockReturnValue(new Promise(() => {}));
    moveTicket(shown("SPD-1"), "sprint", "2");
    moveTicket(shown("SPD-1"), "sprint", "backlog");
    moveTicket(shown("SPD-2"), "status", "done");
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
