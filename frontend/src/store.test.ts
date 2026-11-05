import { beforeEach, describe, expect, it, vi } from "vitest";
import { board, boardFetcher, NO_TOKEN, offline } from "./store";
import { answer, boardWith, deferred, testBoard } from "./testdata";

describe("boardFetcher", () => {
  beforeEach(() => {
    board.value = null;
    offline.value = "";
  });

  it("loads the board, then sends its ETag", async () => {
    const get = vi.fn().mockResolvedValueOnce(answer(200, testBoard(), { ETag: '"v1"' })).mockResolvedValueOnce(answer(304));
    const fetchBoard = boardFetcher(get);
    await fetchBoard();
    expect(board.value?.name).toBe("demo");
    expect(get).toHaveBeenLastCalledWith("/api/board", { headers: {} });
    const loaded = board.value;
    await fetchBoard();
    expect(get).toHaveBeenLastCalledWith("/api/board", { headers: { "If-None-Match": '"v1"' } });
    expect(board.value).toBe(loaded);
  });

  it("asks for the new URL on a wrong token, and keeps the last board", async () => {
    const get = vi.fn().mockResolvedValueOnce(answer(200, testBoard())).mockResolvedValueOnce(answer(401, { error: "wrong token" }));
    const fetchBoard = boardFetcher(get);
    await fetchBoard();
    await fetchBoard();
    expect(offline.value).toBe(NO_TOKEN);
    expect(board.value?.name).toBe("demo");
  });

  it("says why the server failed, and clears it once it answers", async () => {
    const get = vi.fn()
      .mockResolvedValueOnce(answer(500, { error: "disk full" }))
      .mockRejectedValueOnce(new TypeError("Failed to fetch"))
      .mockResolvedValueOnce(answer(200, testBoard()));
    const fetchBoard = boardFetcher(get);
    await fetchBoard();
    expect(offline.value).toBe("The sprintdown server failed: disk full.");
    await fetchBoard();
    expect(offline.value).toBe("Can't reach the sprintdown server.");
    await fetchBoard();
    expect(offline.value).toBe("");
  });

  it("drops an answer older than the last one it used", async () => {
    const slow = deferred<Response>();
    const get = vi.fn().mockReturnValueOnce(slow.promise)
      .mockResolvedValueOnce(answer(200, boardWith("SPD-1", { status: "done" })));
    const fetchBoard = boardFetcher(get);
    const first = fetchBoard();
    await fetchBoard();
    slow.resolve(answer(200, testBoard()));
    await first;
    expect(board.value?.tickets.find((t) => t.id === "SPD-1")?.status).toBe("done");
  });

  it("keeps the ETag of the answer it used, not of one it dropped", async () => {
    const slow = deferred<Response>();
    const get = vi.fn().mockReturnValueOnce(slow.promise)
      .mockResolvedValueOnce(answer(200, testBoard(), { ETag: '"v2"' }))
      .mockResolvedValueOnce(answer(304));
    const fetchBoard = boardFetcher(get);
    const first = fetchBoard();
    await fetchBoard();
    slow.resolve(answer(200, testBoard(), { ETag: '"v1"' }));
    await first;
    await fetchBoard();
    expect(get).toHaveBeenLastCalledWith("/api/board", { headers: { "If-None-Match": '"v2"' } });
  });

  it("drops an error that comes after a newer answer", async () => {
    const slow = deferred<Response>();
    const get = vi.fn().mockReturnValueOnce(slow.promise).mockResolvedValueOnce(answer(200, testBoard()));
    const fetchBoard = boardFetcher(get);
    const first = fetchBoard();
    await fetchBoard();
    slow.resolve(answer(500, { error: "disk full" }));
    await first;
    expect(offline.value).toBe("");
  });
});
