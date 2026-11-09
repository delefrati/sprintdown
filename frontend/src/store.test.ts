import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { board, boardFetcher, NO_TOKEN, offline, RETRY_MS, startPolling } from "./store";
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
    expect(get).toHaveBeenLastCalledWith("/api/board", { headers: {}, cache: "no-store" });
    const loaded = board.value;
    await fetchBoard();
    expect(get).toHaveBeenLastCalledWith("/api/board", { headers: { "If-None-Match": '"v1"' }, cache: "no-store" });
    expect(board.value).toBe(loaded);
  });

  // A browser can line up a second request for a URL behind one in flight, and the
  // long-poll is held for up to 25 s, so a change that leaves the board as it was
  // would wait that long to say why.
  it("keeps every request out of the browser's cache, held or not", async () => {
    const get = vi.fn().mockImplementation(async () => answer(304));
    const fetchBoard = boardFetcher(get);
    await fetchBoard();
    await fetchBoard(25);
    for (const [, init] of get.mock.calls) expect(init.cache).toBe("no-store");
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
    expect(get).toHaveBeenLastCalledWith("/api/board", { headers: { "If-None-Match": '"v2"' }, cache: "no-store" });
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

describe("startPolling", () => {
  beforeEach(() => {
    board.value = null;
    offline.value = "";
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  // never is an answer that doesn't come, so the polling stops there.
  const never = () => new Promise<Response>(() => {});

  it("asks the server to hold each request until the board changes, and asks again as soon as it's answered", async () => {
    const get = vi.fn()
      .mockResolvedValueOnce(answer(200, testBoard(), { ETag: '"v1"' }))
      .mockResolvedValueOnce(answer(304))
      .mockImplementation(never);
    startPolling(boardFetcher(get));
    // Each request goes out once the last one is answered, with no wait:
    // a few milliseconds, where a failed one waits RETRY_MS.
    for (let i = 0; i < 5; i++) await vi.advanceTimersByTimeAsync(1);
    expect(get.mock.calls.map((c) => c[1])).toEqual([
      { headers: {}, cache: "no-store" },
      { headers: { "If-None-Match": '"v1"', Prefer: "wait=25" }, cache: "no-store" },
      { headers: { "If-None-Match": '"v1"', Prefer: "wait=25" }, cache: "no-store" },
    ]);
  });

  it("waits before it asks again after a failed request", async () => {
    const get = vi.fn().mockRejectedValueOnce(new TypeError("Failed to fetch")).mockImplementation(never);
    startPolling(boardFetcher(get));
    await vi.advanceTimersByTimeAsync(RETRY_MS - 1);
    expect(get).toHaveBeenCalledTimes(1);
    expect(offline.value).toBe("Can't reach the sprintdown server.");
    await vi.advanceTimersByTimeAsync(1);
    expect(get).toHaveBeenCalledTimes(2);
  });

  it("answers a one-off request at once: only the poll asks to be held", async () => {
    const get = vi.fn()
      .mockResolvedValueOnce(answer(200, testBoard(), { ETag: '"v1"' }))
      .mockResolvedValueOnce(answer(304));
    const fetchBoard = boardFetcher(get);
    await fetchBoard();
    await fetchBoard();
    expect(get).toHaveBeenLastCalledWith("/api/board", { headers: { "If-None-Match": '"v1"' }, cache: "no-store" });
  });
});
