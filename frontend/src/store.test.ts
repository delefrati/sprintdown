import { beforeEach, describe, expect, it, vi } from "vitest";
import { board, boardFetcher, NO_TOKEN, offline } from "./store";
import { testBoard } from "./testdata";

function answer(status: number, body?: unknown, headers: Record<string, string> = {}): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), { status, headers });
}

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
    expect(get).toHaveBeenLastCalledWith("/api/board", {});
    const loaded = board.value;
    await fetchBoard();
    expect(get).toHaveBeenLastCalledWith("/api/board", { "If-None-Match": '"v1"' });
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
});
