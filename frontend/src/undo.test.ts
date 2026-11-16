import { beforeEach, describe, expect, it, vi } from "vitest";
import { api, post } from "./api";
import { notices, placeTicket, postChange, undoSprints } from "./moves";
import { board, offline, pending, ticketIndex } from "./store";
import { answer, boardWith, deferred, testBoard } from "./testdata";
import { history, MAX_UNDO, onUndoKey, redos, saving, undoNotice } from "./undo";

vi.mock("./api", () => ({ api: vi.fn(), post: vi.fn() }));

// moveUndo is what the server lists for a move of SPD-1 to done.
const moveUndo = {
  action: "change", subject: "SPD-1: status todo → done",
  tickets: [{ id: "SPD-1", field: "status", from: "todo", to: "done" }],
};

// move drops SPD-1 on done, answered with undo.
async function move(undo: unknown = moveUndo) {
  vi.mocked(post).mockResolvedValueOnce(answer(200, { commit: "abc", pushed: true, undo }));
  const t = ticketIndex.value.get("SPD-1")!;
  await placeTicket(t, { to: { status: "done", sprint: t.sprint }, list: "column", after: null, before: null });
}

// press sends a keydown to target, and says whether the page took it.
function press(init: KeyboardEventInit, target: EventTarget = document.body): boolean {
  const e = new KeyboardEvent("keydown", { bubbles: true, cancelable: true, ...init });
  Object.defineProperty(e, "target", { value: target });
  onUndoKey(e);
  return e.defaultPrevented;
}

const ctrlZ = { key: "z", ctrlKey: true };

// settle lets an undo started by a key finish.
const settle = () => new Promise((r) => setTimeout(r));

beforeEach(() => {
  board.value = testBoard();
  offline.value = "";
  notices.clear();
  pending.clear();
  history.length = 0;
  redos.length = 0;
  saving.value = 0;
  undoNotice.value = null;
  document.body.innerHTML = "";
  vi.mocked(api).mockReset();
  vi.mocked(api).mockResolvedValue(answer(200, testBoard()));
  vi.mocked(post).mockReset();
});

describe("Ctrl+Z", () => {
  it("sends back what the last change wrote, and says what it undid", async () => {
    await move();
    vi.mocked(post).mockResolvedValueOnce(answer(200, { commit: "def", pushed: true }));
    expect(press(ctrlZ)).toBe(true);
    await settle();
    expect(post).toHaveBeenLastCalledWith("/api/undo", moveUndo);
    expect(undoNotice.value).toEqual({ kind: "info", text: "Undid SPD-1: status todo → done." });
    expect(history).toEqual([]);
  });

  it("takes Cmd+Z too, and goes back one change at a time, newest first", async () => {
    const older = { ...moveUndo, subject: "SPD-1: status todo → in-progress" };
    await move(older);
    await move();
    vi.mocked(post).mockResolvedValue(answer(200, { pushed: true }));
    press({ key: "z", metaKey: true });
    await settle();
    expect(post).toHaveBeenLastCalledWith("/api/undo", moveUndo);
    press({ key: "Z", metaKey: true });
    await settle();
    expect(post).toHaveBeenLastCalledWith("/api/undo", older);
  });

  it("says when there's nothing to undo", async () => {
    press(ctrlZ);
    await settle();
    expect(post).not.toHaveBeenCalled();
    expect(undoNotice.value).toEqual({ kind: "info", text: "Nothing to undo." });
  });

  it("leaves the key to a box the user types in", async () => {
    await move();
    for (const tag of ["input", "textarea", "select"]) {
      const el = document.createElement(tag);
      document.body.append(el);
      expect(press(ctrlZ, el)).toBe(false);
    }
    expect(press({ ...ctrlZ, altKey: true })).toBe(false);
    expect(press({ key: "z" })).toBe(false);
    await settle();
    expect(post).toHaveBeenCalledTimes(1);
    expect(history).toHaveLength(1);
  });

  it("does nothing on a read-only board, while a dialog or the menu is open, or while a change is saved", async () => {
    await move();
    board.value = { ...testBoard(), read_only: "moves are off" };
    press(ctrlZ);
    board.value = testBoard();
    for (const html of ['<div role="dialog"></div>', '<div class="selection-menu"></div>']) {
      document.body.innerHTML = html;
      press(ctrlZ);
    }
    document.body.innerHTML = "";
    saving.value = 1;
    press(ctrlZ);
    saving.value = 0;
    await settle();
    expect(post).toHaveBeenCalledTimes(1);
    expect(history).toHaveLength(1);
  });

  it("waits for a move in flight", async () => {
    await move();
    const reply = deferred<Response>();
    vi.mocked(post).mockReturnValueOnce(reply.promise);
    const t = ticketIndex.value.get("SPD-2")!;
    const moving = placeTicket(t, { to: { status: "done", sprint: t.sprint }, list: "column", after: null, before: null });
    press(ctrlZ);
    expect(post).toHaveBeenCalledTimes(2);
    reply.resolve(answer(200, { pushed: true }));
    await moving;
  });

  it("on a conflict, says why and drops the change, so the next goes to the one before", async () => {
    const older = { ...moveUndo, subject: "SPD-1: status todo → in-progress" };
    await move(older);
    await move();
    vi.mocked(post).mockResolvedValueOnce(answer(409, { error: "can't undo: SPD-1's status has changed since, so nothing changed" }));
    vi.mocked(api).mockResolvedValue(answer(200, boardWith("SPD-1", { status: "review" })));
    press(ctrlZ);
    await settle();
    expect(undoNotice.value).toEqual({ kind: "error",
      text: "Couldn't undo SPD-1: status todo → done: can't undo: SPD-1's status has changed since, so nothing changed." });
    expect(history.map((h) => h.undo)).toEqual([older]);
  });

  it("keeps the change when the server can't be reached, to try again", async () => {
    await move();
    vi.mocked(post).mockRejectedValueOnce(new TypeError("Failed to fetch"));
    press(ctrlZ);
    await settle();
    expect(undoNotice.value?.kind).toBe("error");
    expect(history).toHaveLength(1);
  });

  it("says so for a change it can't undo, such as a body edit, and drops it", async () => {
    vi.mocked(post).mockResolvedValueOnce(answer(200, { commit: "abc", pushed: true }));
    await postChange("/api/tickets/SPD-1/edit", { field: "body", from: "a", to: "b" }, { failed: "Couldn't save the body", done: "Saved the body" });
    press(ctrlZ);
    await settle();
    expect(post).toHaveBeenCalledTimes(1);
    expect(undoNotice.value).toEqual({ kind: "warn", text: "Can't undo Saved the body: Ctrl+Z doesn't undo that kind of change." });
    expect(history).toEqual([]);
  });

  it("doesn't keep a sync, a setting, or a change that failed", async () => {
    vi.mocked(post).mockResolvedValue(answer(200, { pushed: true }));
    await postChange("/api/sync", { commit: "abc" }, { failed: "Couldn't sync", done: "Synced" });
    await postChange("/api/auto-pull", { on: true }, { failed: "x", done: "y" });
    vi.mocked(post).mockResolvedValue(answer(409, { error: "changed" }));
    const t = ticketIndex.value.get("SPD-1")!;
    await placeTicket(t, { to: { status: "done", sprint: t.sprint }, list: "column", after: null, before: null });
    expect(history).toEqual([]);
  });

  it(`keeps the last ${MAX_UNDO} changes`, async () => {
    for (let i = 0; i < MAX_UNDO + 5; i++) await move({ ...moveUndo, subject: `change ${i}` });
    expect(history).toHaveLength(MAX_UNDO);
    expect(history[0]!.label).toBe("change 5");
  });
});

describe("the sprint Undo", () => {
  const sprintUndo = { action: "start", number: 2, sprints: [], tickets: [] };

  async function startSprint() {
    vi.mocked(post).mockResolvedValueOnce(answer(200, { pushed: true, undo: sprintUndo }));
    await postChange("/api/sprints/run", {}, { failed: "Couldn't change the sprints", done: "Changed the sprints" });
    // As SprintDialog does, with the answer's own undo.
    notices.set("sprints", { kind: "info", text: "Sprint 2 started.", undo: history.at(-1)!.undo });
  }

  it("is in the history too, and Ctrl+Z takes its button away", async () => {
    await startSprint();
    vi.mocked(post).mockResolvedValueOnce(answer(200, { pushed: true }));
    press(ctrlZ);
    await settle();
    expect(post).toHaveBeenLastCalledWith("/api/undo", sprintUndo);
    expect(notices.has("sprints")).toBe(false);
    expect(undoNotice.value?.text).toBe("Undid Sprint 2: start.");
  });

  it("leaves the history once its button is used", async () => {
    await startSprint();
    vi.mocked(post).mockResolvedValueOnce(answer(200, { pushed: true }));
    await undoSprints("sprints");
    expect(post).toHaveBeenLastCalledWith("/api/undo", sprintUndo);
    expect(history).toEqual([]);
  });
});

describe("redo", () => {
  // redoInfo is what the server lists after undoing the move.
  const redoInfo = { ...moveUndo, redo: true };
  const ctrlShiftZ = { key: "Z", ctrlKey: true, shiftKey: true };

  // moveAndUndo moves SPD-1 and undoes it with Ctrl+Z.
  async function moveAndUndo() {
    await move();
    vi.mocked(post).mockResolvedValueOnce(answer(200, { commit: "def", pushed: true, undo: redoInfo }));
    press(ctrlZ);
    await settle();
  }

  it("makes the change Ctrl+Z undid again, and it can be undone again", async () => {
    await moveAndUndo();
    vi.mocked(post).mockResolvedValueOnce(answer(200, { commit: "ghi", pushed: true, undo: moveUndo }));
    expect(press(ctrlShiftZ)).toBe(true);
    await settle();
    expect(post).toHaveBeenLastCalledWith("/api/undo", redoInfo);
    expect(undoNotice.value).toEqual({ kind: "info", text: "Redid SPD-1: status todo → done." });
    expect(redos).toEqual([]);
    expect(history.map((h) => h.undo)).toEqual([moveUndo]);
  });

  it("takes Cmd+Shift+Z and Ctrl+Y too, but not Cmd+Y", async () => {
    for (const keys of [{ key: "z", metaKey: true, shiftKey: true }, { key: "y", ctrlKey: true }]) {
      redos.length = 0;
      history.length = 0;
      await moveAndUndo();
      vi.mocked(post).mockResolvedValueOnce(answer(200, { pushed: true, undo: moveUndo }));
      press(keys);
      await settle();
      expect(post).toHaveBeenLastCalledWith("/api/undo", redoInfo);
    }
    expect(press({ key: "y", metaKey: true })).toBe(false);
  });

  it("redoes the newest undone first, and a new change clears what's left", async () => {
    const older = { ...moveUndo, subject: "SPD-1: status todo → in-progress" };
    await move(older);
    await move();
    vi.mocked(post).mockResolvedValueOnce(answer(200, { pushed: true, undo: redoInfo }));
    press(ctrlZ);
    await settle();
    vi.mocked(post).mockResolvedValueOnce(answer(200, { pushed: true, undo: { ...older, redo: true } }));
    press(ctrlZ);
    await settle();
    expect(redos.map((r) => r.label)).toEqual(["SPD-1: status todo → done", "SPD-1: status todo → in-progress"]);
    await move();
    expect(redos).toEqual([]);
    press(ctrlShiftZ);
    await settle();
    expect(undoNotice.value).toEqual({ kind: "info", text: "Nothing to redo." });
  });

  it("leaves the key to a box the user types in", async () => {
    await moveAndUndo();
    const el = document.createElement("input");
    document.body.append(el);
    expect(press(ctrlShiftZ, el)).toBe(false);
    expect(press({ key: "y", ctrlKey: true }, el)).toBe(false);
    expect(redos).toHaveLength(1);
  });

  it("on a conflict, says why and drops it", async () => {
    await moveAndUndo();
    vi.mocked(post).mockResolvedValueOnce(answer(409, { error: "can't redo: SPD-1's status has changed since, so nothing changed" }));
    press(ctrlShiftZ);
    await settle();
    expect(undoNotice.value).toEqual({ kind: "error",
      text: "Couldn't redo SPD-1: status todo → done: can't redo: SPD-1's status has changed since, so nothing changed." });
    expect(redos).toEqual([]);
    expect(history).toEqual([]);
  });

  it("follows the sprint notice's Undo button too", async () => {
    const sprintUndo = { action: "start", number: 2, sprints: [], tickets: [] };
    vi.mocked(post).mockResolvedValueOnce(answer(200, { pushed: true, undo: sprintUndo }));
    await postChange("/api/sprints/run", {}, { failed: "x", done: "y" });
    notices.set("sprints", { kind: "info", text: "Sprint 2 started.", undo: history.at(-1)!.undo });
    vi.mocked(post).mockResolvedValueOnce(answer(200, { pushed: true, undo: { ...sprintUndo, redo: true } }));
    await undoSprints("sprints");
    expect(redos.map((r) => r.label)).toEqual(["Sprint 2: start"]);
  });
});
