import { enableAutoUnmount, flushPromises, mount, type DOMWrapper, type VueWrapper } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory } from "vue-router";
import { defineComponent, h } from "vue";
import { addPage } from "./pages";
import App from "./App.vue";
import { api, post } from "./api";
import { dragging, notices, placeTicket } from "./moves";
import { parseInput } from "./edits";
import { hashColor, textOn } from "./epicColor";
import { createAppRouter } from "./router";
import { board, forgetCollaborators, forgetHistory, NO_TOKEN, offline, pending, pullNow } from "./store";
import { answer, boardWith, deferred, historyTicket, localTime as at, testBoard, ticket, ticketPage } from "./testdata";
import type { History, Settings } from "./types";
import styles from "./style.css?raw";

vi.mock("./api", () => ({ api: vi.fn(), post: vi.fn() }));

// The board is shared, so a page left mounted would react to the next test's polls.
enableAutoUnmount(afterEach);

function card(wrapper: VueWrapper, id: string) {
  return wrapper.findAll(".card").find((c) => c.find(".card-id").text() === id)!;
}

// rightClick right-clicks el, and says whether the page kept the event from the
// browser, which then shows no menu of its own.
function rightClick(el: { element: Element }, init: MouseEventInit = {}): boolean {
  const e = new MouseEvent("contextmenu", { bubbles: true, cancelable: true, ...init });
  el.element.dispatchEvent(e);
  return e.defaultPrevented;
}

// show mounts the whole page at path, with the test board loaded.
async function show(path: string, attachTo?: Element) {
  const router = createAppRouter(createMemoryHistory());
  router.push(path);
  await router.isReady();
  const wrapper = mount(App, { global: { plugins: [router] }, attachTo });
  await flushPromises();
  return { wrapper, router };
}

// poll stands in for a poll that brings a changed board.
async function poll(change: (b: ReturnType<typeof testBoard>) => void = () => {}) {
  const b = structuredClone(board.value!);
  change(b);
  board.value = b;
  await flushPromises();
}

beforeEach(() => {
  board.value = testBoard();
  forgetHistory();
  forgetCollaborators();
  offline.value = "";
  notices.clear();
  pending.clear();
  vi.mocked(api).mockReset();
  vi.mocked(post).mockReset();
});

// drag drags the card with this ID and drops it on target, at height y. The
// test page has no layout, so a drop lands at the end of a list unless the test
// lays it out (see layOut).
async function drag(wrapper: VueWrapper, id: string, target: ReturnType<VueWrapper["find"]>, y = 0) {
  await card(wrapper, id).trigger("dragstart");
  await target.trigger("dragover", { clientY: y });
  await target.trigger("drop", { clientY: y });
  await flushPromises();
}

// layOut gives the elements matching selector in el a height of 100 each, one
// below the other from the top, so their middles are at 50, 150, 250...
function layOut(el: ReturnType<VueWrapper["find"]>, selector: string) {
  el.findAll(selector).forEach((c, i) => {
    vi.spyOn(c.element, "getBoundingClientRect").mockReturnValue({ top: i * 100, height: 100 } as DOMRect);
  });
}

// ranked is the test board with these ranks on its tickets.
function ranked(ranks: Record<string, number>) {
  const b = testBoard();
  return { ...b, tickets: b.tickets.map((t) => (t.id in ranks ? { ...t, rank: ranks[t.id] } : t)) };
}

// panel opens the Filter panel, if it's closed, and gives it.
async function panel(wrapper: VueWrapper) {
  if (!wrapper.find(".filter-panel").exists()) await wrapper.find(".filter-button").trigger("click");
  return wrapper.find(".filter-panel");
}

// choices are the labels of a filter's checkboxes, with a * on those checked.
async function choices(wrapper: VueWrapper, key: string) {
  return (await panel(wrapper)).findAll(`fieldset.filter-${key} label`)
    .map((l) => l.text() + ((l.find("input").element as HTMLInputElement).checked ? "*" : ""));
}

// check clicks the checkbox of a filter's value in the panel.
async function check(wrapper: VueWrapper, key: string, value: string) {
  await (await panel(wrapper)).find(`fieldset.filter-${key} input[value="${value}"]`).trigger("change");
  await flushPromises();
}

const chips = (wrapper: VueWrapper) => wrapper.findAll(".chip").map((c) => c.text().replace(/×$/, ""));

const columnTitles = (wrapper: VueWrapper) =>
  wrapper.findAll(".column").map((c) => c.find("h2").text() + ": " + c.findAll(".card-id").map((x) => x.text()).join(" "));

describe("shell", () => {
  const navText = (w: VueWrapper) => w.findAll("nav a").map((a) => a.text() + (a.classes("active") ? "*" : ""));

  it("lists the pages in the navigation, marking the one shown", async () => {
    let { wrapper, router } = await show("/board/2");
    expect(navText(wrapper)).toEqual(["Board*", "List", "Charts", "Sprint report", "Epic report", "New ticket", "Settings"]);
    await router.push("/backlog?sprint=all");
    await flushPromises();
    expect(navText(wrapper)).toEqual(["Board", "List*", "Charts", "Sprint report", "Epic report", "New ticket", "Settings"]);
    ({ wrapper } = await show("/ticket/SPD-1"));
    expect(navText(wrapper)).toEqual(["Board", "List", "Charts", "Sprint report", "Epic report", "New ticket", "Settings"]);
  });

  it("keeps every existing URL", async () => {
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({ id: "SPD-1" })));
    const cases: [string, string][] = [
      ["/", ".columns"], ["/board", ".columns"], ["/board/2", ".columns"], ["/board/backlog", ".columns"],
      ["/backlog", "table.tickets"], ["/backlog?sprint=all&q=x", "table.tickets"],
      ["/ticket/SPD-1", "article.ticket"], ["/reports/epic", ".toolbar"], ["/reports/epic/x", ".toolbar"],
      ["/no/such/page", ".columns"],
    ];
    for (const [path, view] of cases) {
      const { wrapper } = await show(path);
      expect(wrapper.find(view).exists(), path).toBe(true);
    }
  });

  it("adds a page and its link with one addPage call", async () => {
    const { wrapper, router } = await show("/board");
    addPage(router, {
      name: "reports", path: "/reports",
      component: defineComponent({ render: () => h("p", { class: "reports" }, "Reports page") }),
      nav: { label: "Reports", order: 70 },
    });
    await flushPromises();
    expect(navText(wrapper)).toEqual(["Board*", "List", "Charts", "Sprint report", "Epic report", "New ticket", "Settings", "Reports"]);
    await wrapper.findAll("nav a")[7]!.trigger("click");
    await flushPromises();
    expect(wrapper.find("main .reports").text()).toBe("Reports page");
    expect(navText(wrapper)).toEqual(["Board", "List", "Charts", "Sprint report", "Epic report", "New ticket", "Settings", "Reports*"]);
  });

  it("shows plugin pages in their own group, only when there are any", async () => {
    const { wrapper, router } = await show("/board");
    expect(wrapper.find(".nav-group.plugins").exists()).toBe(false);
    addPage(router, {
      name: "plugin:points", path: "/plugins/points",
      component: defineComponent({ render: () => h("p", "Points by owner") }),
      nav: { label: "Points by owner", group: "plugins", order: 10 },
    });
    await flushPromises();
    expect(wrapper.find(".nav-group.plugins").text()).toBe("Points by owner");
  });

  // The test DOM has no layout, so these ask the real stylesheet what the
  // header does; a browser check at 380 pixels wide is what shows it fitting.
  describe("on a narrow window", () => {
    // The test DOM's window width, which its @media rules follow.
    const setWidth = (width: number) =>
      (window as unknown as { happyDOM: { setViewport(v: { width: number }): void } }).happyDOM.setViewport({ width });
    let sheet: HTMLStyleElement;
    beforeEach(() => {
      sheet = document.createElement("style");
      sheet.textContent = styles;
      document.head.append(sheet);
    });
    afterEach(() => {
      sheet.remove();
      setWidth(1024);
    });

    async function withPlugins() {
      const { wrapper, router } = await show("/board", document.body);
      addPage(router, {
        name: "plugin:points", path: "/plugins/points",
        component: defineComponent({ render: () => h("p", "Points by owner") }),
        nav: { label: "Points by owner", group: "plugins", order: 10 },
      });
      addPage(router, {
        name: "plugin:ages", path: "/plugins/ages",
        component: defineComponent({ render: () => h("p", "Ticket ages") }),
        nav: { label: "Ticket ages", group: "plugins", order: 20, icon: "M12 6v6l4 2" },
      });
      await flushPromises();
      return wrapper;
    }
    const link = (w: VueWrapper, label: string) => w.findAll("nav a").find((a) => a.text() === label)!;
    const labelShows = (w: VueWrapper, label: string) =>
      getComputedStyle(link(w, label).find(".nav-label").element).position !== "absolute";

    it("gives each built-in page an icon, with its name as the link's title", async () => {
      const { wrapper } = await show("/board");
      for (const a of wrapper.findAll("nav a")) {
        expect(a.find("svg.nav-icon path").attributes("d"), a.text()).toMatch(/^M/);
        expect(a.find("svg.nav-icon").attributes("aria-hidden"), a.text()).toBe("true");
        expect(a.attributes("title")).toBe(a.text());
      }
    });

    it("shows only the icons, and keeps the label of a link without one", async () => {
      setWidth(380);
      const wrapper = await withPlugins();
      for (const label of ["Board", "Sprint report", "Settings", "Ticket ages"]) {
        expect(labelShows(wrapper, label), label).toBe(false);
        expect(link(wrapper, label).text(), "the label is still the link's name").toBe(label);
      }
      expect(labelShows(wrapper, "Points by owner"), "a plugin's link without an icon").toBe(true);
      expect(link(wrapper, "Points by owner").find("svg").exists()).toBe(false);
      expect(link(wrapper, "Points by owner").attributes("title")).toBeUndefined();
    });

    it("shows the labels on a wide window", async () => {
      const wrapper = await withPlugins();
      for (const label of ["Board", "Settings", "Ticket ages", "Points by owner"]) {
        expect(labelShows(wrapper, label), label).toBe(true);
      }
    });

    it("wraps the header, so a link without an icon stays reachable", async () => {
      const wrapper = await withPlugins();
      const style = (selector: string) => getComputedStyle(wrapper.find(selector).element);
      for (const box of ["header", "nav", ".nav-group.plugins"]) expect(style(box).flexWrap, box).toBe("wrap");
      for (const a of wrapper.findAll("nav a")) {
        expect(getComputedStyle(a.element).whiteSpace, `${a.text()} stays on one line`).toBe("nowrap");
      }
      expect(style("#repo-name").overflowWrap, "a long project name breaks").toBe("anywhere");
    });
  });
});

describe("board", () => {
  it("shows the current sprint's tickets in status columns", async () => {
    const { wrapper } = await show("/board");
    const columns = wrapper.findAll(".column");
    expect(columns.map((c) => c.find("h2").text())).toEqual([
      "todo2 · 3 pts", "in-progress0", "done1 · 3 pts", "Unknown status1",
    ]);
    expect(columns[0]!.findAll(".card-id").map((c) => c.text())).toEqual(["SPD-1", "SPD-10"]);
    expect(columns[1]!.text()).toContain("No tickets");
    expect(columns[3]!.classes()).toContain("other");
    expect(columns[3]!.find(".card-id").text()).toBe("SPD-3 · blocked");
    expect(wrapper.find(".sprint-info").text()).toBe("2026-11-02 → 2026-11-13First goal4 tickets · 3 of 6 points doneSprint report");
  });

  it("marks tickets that wait on others", async () => {
    const { wrapper } = await show("/board/1");
    const waits = wrapper.findAll(".card").map((c) => c.find(".wait").exists() ? c.find(".wait").text() : "");
    expect(waits).toEqual(["", "waits on SPD-99", "", ""]);
  });

  it("keeps the same card elements across polls, so focus and drags survive", async () => {
    const { wrapper } = await show("/board/1");
    const before = card(wrapper, "SPD-1").element;
    await poll((b) => { b.tickets[1]!.title = "Renamed"; });
    const after = card(wrapper, "SPD-1");
    expect(after.element).toBe(before);
    expect(after.text()).toContain("Renamed");
  });

  it("switches sprints with the select, and lists a sprint that isn't in the file", async () => {
    const { wrapper, router } = await show("/board/9");
    const select = wrapper.find("select");
    expect(select.findAll("option").map((o) => o.text())).toEqual([
      "Sprint 9 (not in the sprints file)", "Sprint 1 (current)", "Sprint 2", "Backlog",
    ]);
    await select.setValue("backlog");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/board/backlog");
    expect(wrapper.findAll(".card-id").map((c) => c.text())).toEqual(["SPD-4"]);
  });
});

describe("cancelled tickets", () => {
  const withCancelled = () => boardWith("SPD-1", { status: "cancelled" });

  it("doesn't show them on the board, in its counts or in its owner filter", async () => {
    board.value = withCancelled();
    const { wrapper } = await show("/board/1");
    expect(columnTitles(wrapper)).toEqual(["todo1 · 1 pts: SPD-10", "in-progress0: ", "done1 · 3 pts: SPD-2", "Unknown status1: SPD-3 · blocked"]);
    expect(wrapper.text()).not.toContain("cancelled");
    expect(wrapper.find(".sprint-info").text()).toContain("3 tickets · 3 of 4 points done");
    expect(wrapper.findAll(".owner-pick").map((o) => o.attributes("aria-label"))).toEqual(["Unassigned"]);
  });

  it("lists them in the backlog page only when their status is picked", async () => {
    board.value = withCancelled();
    const rows = (w: VueWrapper) => w.findAll("tbody.rows tr:not(.no-tickets)").map((r) => r.find("td").text());
    let { wrapper } = await show("/backlog?sprint=all");
    expect(rows(wrapper)).toEqual(["SPD-2", "SPD-3", "SPD-10", "SPD-4"]);
    expect(wrapper.find("fieldset.filter-status legend").exists(), "the panel is closed").toBe(false);
    expect(await choices(wrapper, "status")).not.toContainEqual(expect.stringContaining("*"));
    ({ wrapper } = await show("/backlog?sprint=all&status=cancelled"));
    expect(rows(wrapper)).toEqual(["SPD-1"]);
    expect(wrapper.find("tbody .status").classes()).toContain("cancelled");
  });

  it("offers their status in the backlog's filter before any ticket has it", async () => {
    const { wrapper } = await show("/backlog");
    expect(await choices(wrapper, "status")).toContain("cancelled");
  });

  it("can't be dragged in the backlog", async () => {
    board.value = boardWith("SPD-4", { status: "cancelled" });
    const { wrapper } = await show("/backlog?status=cancelled");
    expect(wrapper.find("tbody.rows tr:not(.no-tickets)").attributes("draggable")).toBeUndefined();
  });

  it("doesn't leave a card waiting on one", async () => {
    board.value = boardWith("SPD-2", { status: "todo" });
    let { wrapper } = await show("/board/1");
    expect(card(wrapper, "SPD-1").text()).toContain("waits on SPD-2");
    board.value = boardWith("SPD-2", { status: "cancelled" });
    ({ wrapper } = await show("/board/1"));
    expect(card(wrapper, "SPD-1").text()).not.toContain("waits on");
  });

  it("isn't listed as a ticket this one blocks", async () => {
    board.value = boardWith("SPD-4", { status: "cancelled" });
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({ id: "SPD-1" })));
    const { wrapper } = await show("/ticket/SPD-1");
    expect(wrapper.text()).not.toContain("SPD-4");
  });

  it("isn't offered for a new ticket", async () => {
    const { wrapper } = await show("/new");
    expect(wrapper.findAll("select option").map((o) => o.text())).not.toContain("cancelled");
  });
});

describe("the ticket page's status", () => {
  const select = (w: VueWrapper) => w.find<HTMLSelectElement>('select[aria-label="Status"]');
  const statusPage = (fields = {}) => ticketPage({ id: "SPD-1", ...fields });
  // answering makes the API answer as the server would with the ticket's status
  // as given.
  const answering = (status: string) => vi.mocked(api).mockImplementation(async (path: string) =>
    path === "/api/board" ? answer(200, boardWith("SPD-1", { status })) : answer(200, statusPage({ status })));
  const load = async (status = "todo") => {
    answering(status);
    return (await show("/ticket/SPD-1")).wrapper;
  };

  it("offers the board's columns, the cancelled statuses and its own", async () => {
    const wrapper = await load("blocked");
    expect(select(wrapper).findAll("option").map((o) => o.text())).toEqual(["todo", "in-progress", "done", "cancelled", "blocked"]);
    expect(select(wrapper).element.value).toBe("blocked");
  });

  it("cancels the ticket with an edit, and says what that means", async () => {
    const wrapper = await load();
    expect(wrapper.find(".fields").text()).not.toContain("Not on the board");
    vi.mocked(post).mockResolvedValue(answer(200, { pushed: true }));
    answering("cancelled");
    await select(wrapper).setValue("cancelled");
    await flushPromises();
    expect(vi.mocked(post)).toHaveBeenCalledWith("/api/tickets/SPD-1/edit", { field: "status", from: "todo", to: "cancelled" });
    expect(select(wrapper).element.value).toBe("cancelled");
    expect(wrapper.find(".fields").text()).toContain("Not on the board");
  });

  it("brings a cancelled ticket back", async () => {
    board.value = boardWith("SPD-1", { status: "cancelled" });
    const wrapper = await load("cancelled");
    vi.mocked(post).mockResolvedValue(answer(200, { pushed: true }));
    answering("in-progress");
    await select(wrapper).setValue("in-progress");
    await flushPromises();
    expect(vi.mocked(post)).toHaveBeenCalledWith("/api/tickets/SPD-1/edit", { field: "status", from: "cancelled", to: "in-progress" });
    expect(select(wrapper).element.value).toBe("in-progress");
    expect(wrapper.find(".fields").text()).not.toContain("Not on the board");
  });

  it("goes back to what it was and says why when the edit fails", async () => {
    const wrapper = await load();
    vi.mocked(post).mockResolvedValue(answer(409, { error: "SPD-1 changed" }));
    await select(wrapper).setValue("cancelled");
    await flushPromises();
    expect(select(wrapper).element.value).toBe("todo");
    expect(wrapper.find(".field-notice").text()).toBe("Couldn't save the status: SPD-1 changed.");
  });

  it("shows a tag instead when the clone changed the ticket", async () => {
    const local = { remote: { status: "todo", sprint: "1" }, kinds: ["edited"] };
    board.value = boardWith("SPD-1", { local } as never);
    vi.mocked(api).mockResolvedValue(answer(200, statusPage({ local } as never)));
    const { wrapper } = await show("/ticket/SPD-1");
    expect(select(wrapper).exists()).toBe(false);
    expect(wrapper.find(".fields .status").text()).toBe("todo");
  });
});

describe("moves", () => {
  it("drags a card to another column, showing it there while the move is in flight", async () => {
    const reply = deferred<Response>();
    vi.mocked(post).mockReturnValue(reply.promise);
    vi.mocked(api).mockResolvedValue(answer(200, boardWith("SPD-1", { status: "done" })));
    const { wrapper } = await show("/board/1");
    await drag(wrapper, "SPD-1", wrapper.findAll(".column")[2]!);
    expect(post).toHaveBeenCalledWith("/api/tickets/SPD-1/place", {
      from: { status: "todo", sprint: "1", rank: null }, to: { status: "done", sprint: "1" },
      list: "column", after: "SPD-2", before: null,
    });
    expect(columnTitles(wrapper)[2]).toBe("done2 · 5 pts: SPD-2 SPD-1");
    expect(card(wrapper, "SPD-1").find(".moving").text()).toBe("moving…");
    expect(card(wrapper, "SPD-1").attributes("draggable")).toBe("false");

    reply.resolve(answer(200, { commit: "abc", pushed: true }));
    await flushPromises();
    expect(card(wrapper, "SPD-1").find(".moving").exists()).toBe(false);
    expect(card(wrapper, "SPD-1").attributes("draggable")).toBe("true");
  });

  it("drags a card to another sprint, which it leaves this board for at once", async () => {
    const reply = deferred<Response>();
    vi.mocked(post).mockReturnValue(reply.promise);
    vi.mocked(api).mockResolvedValue(answer(200, boardWith("SPD-1", { sprint: "backlog" })));
    const { wrapper, router } = await show("/board/1");
    const targets = wrapper.findAll(".sprint-target");
    expect(targets.map((t) => t.text())).toEqual(["Sprint 2", "Backlog"]);
    await drag(wrapper, "SPD-1", targets[1]!);
    expect(post).toHaveBeenCalledWith("/api/tickets/SPD-1/place", {
      from: { status: "todo", sprint: "1", rank: null }, to: { status: "todo", sprint: "backlog" },
      list: "column", after: null, before: null,
    });
    expect(card(wrapper, "SPD-1")).toBeUndefined();

    reply.resolve(answer(200, { commit: "abc", pushed: true }));
    await flushPromises();
    await router.push("/board/backlog");
    await flushPromises();
    expect(wrapper.findAll(".card-id").map((c) => c.text())).toEqual(["SPD-1", "SPD-4"]);
  });

  // withStates is the test board with a third sprint, and these states.
  function withStates(...states: ("closed" | "active" | "planned")[]) {
    const sprints = [...testBoard().sprints, { number: 3, start: "2026-11-30", end: "2026-12-11", goal: "" }];
    return { ...testBoard(), current_sprint: 2, sprints: sprints.map((s, i) => ({ ...s, state: states[i] })) };
  }
  const picker = (wrapper: VueWrapper) => wrapper.find("select").findAll("option").map((o) => o.text());

  it("lists every sprint in the file's order with its state, then Backlog", async () => {
    board.value = withStates("closed", "active", "planned");
    const { wrapper } = await show("/board");
    expect(picker(wrapper)).toEqual(["Sprint 1 (closed)", "Sprint 2 (current)", "Sprint 3 (planned)", "Backlog"]);
    expect((wrapper.find("select").element as HTMLSelectElement).value).toBe("2");
  });

  it("keeps the file's order, not one by state or number", async () => {
    const b = withStates("planned", "closed", "active");
    board.value = { ...b, current_sprint: 3, sprints: [b.sprints[2]!, b.sprints[0]!, b.sprints[1]!] };
    const { wrapper } = await show("/board");
    expect(picker(wrapper)).toEqual(["Sprint 3 (current)", "Sprint 1 (planned)", "Sprint 2 (closed)", "Backlog"]);
  });

  it("marks another active sprint as active", async () => {
    board.value = withStates("closed", "active", "active");
    const { wrapper } = await show("/board");
    expect(picker(wrapper)).toEqual(["Sprint 1 (closed)", "Sprint 2 (current)", "Sprint 3 (active)", "Backlog"]);
  });

  it("still lists a sprint the file doesn't have, while it's the one open", async () => {
    board.value = withStates("closed", "active", "planned");
    const { wrapper } = await show("/board/9");
    expect(picker(wrapper)).toEqual(["Sprint 9 (not in the sprints file)", "Sprint 1 (closed)", "Sprint 2 (current)", "Sprint 3 (planned)", "Backlog"]);
  });

  it("opens a closed sprint from the picker", async () => {
    board.value = withStates("closed", "active", "planned");
    const { wrapper, router } = await show("/board");
    await wrapper.find("select").setValue("1");
    await flushPromises();
    expect(router.currentRoute.value.path).toBe("/board/1");
    expect(wrapper.findAll(".card")).toHaveLength(4); // sprint 1's tickets
  });

  it("never offers a closed sprint as a drop target", async () => {
    board.value = withStates("closed", "active", "planned");
    let { wrapper } = await show("/board");
    expect(wrapper.findAll(".sprint-target").map((t) => t.text())).toEqual(["Sprint 3", "Backlog"]);
    ({ wrapper } = await show("/board/3"));
    expect(wrapper.findAll(".sprint-target").map((t) => t.text())).toEqual(["Sprint 2", "Backlog"]);
  });

  describe("a closed sprint's board", () => {
    beforeEach(() => {
      board.value = withStates("closed", "active", "planned");
    });

    it("has cards that can't be dragged", async () => {
      const { wrapper } = await show("/board/1");
      expect(card(wrapper, "SPD-1").attributes("draggable")).toBe("false");
      await drag(wrapper, "SPD-1", wrapper.findAll(".column")[1]!);
      expect(dragging.value).toBeNull();
      expect(post).not.toHaveBeenCalled();
    });

    it("has cards that can't be selected", async () => {
      const { wrapper } = await show("/board/1");
      await card(wrapper, "SPD-1").trigger("click", { ctrlKey: true });
      await card(wrapper, "SPD-1").trigger("click", { shiftKey: true });
      expect(wrapper.findAll(".card.selected")).toHaveLength(0);
    });

    it("has no right-click menu on its cards: the right-click is the browser's", async () => {
      const { wrapper } = await show("/board/1");
      expect(rightClick(card(wrapper, "SPD-1").find(".card-title"))).toBe(false);
      await flushPromises();
      expect(wrapper.find(".selection-menu").exists()).toBe(false);
    });

    it("still opens a ticket on a click", async () => {
      const { wrapper } = await show("/board/1");
      expect(card(wrapper, "SPD-1").attributes("href")).toContain("/ticket/SPD-1");
    });

    it("takes no drop", async () => {
      const { wrapper } = await show("/board/1");
      dragging.value = testBoard().tickets.find((t) => t.id === "SPD-1")!;
      const column = wrapper.findAll(".column")[1]!;
      const over = new Event("dragover", { bubbles: true, cancelable: true });
      column.element.dispatchEvent(over);
      await column.trigger("drop", { clientY: 0 });
      await flushPromises();
      expect(over.defaultPrevented).toBe(false);
      expect(wrapper.findAll(".column.over")).toHaveLength(0);
      expect(post).not.toHaveBeenCalled();
      dragging.value = null;
    });

    it("has no drop strip, and only the unknown statuses' column is marked", async () => {
      const { wrapper } = await show("/board/1");
      expect(wrapper.find(".sprint-targets").exists()).toBe(false);
      expect(wrapper.findAll(".column.other").map((c) => c.find("h2").text())).toEqual([expect.stringContaining("Unknown status")]);
    });
  });

  it("leaves another sprint's cards movable", async () => {
    board.value = withStates("closed", "active", "planned");
    const { wrapper } = await show("/board/2");
    expect(wrapper.findAll(".card").every((c) => c.attributes("draggable") === "true")).toBe(true);
  });

  it("lists every other sprint as a target, including one the sprints file doesn't have", async () => {
    const { wrapper } = await show("/board/9");
    expect(wrapper.findAll(".sprint-target").map((t) => t.text())).toEqual(["Sprint 1", "Sprint 2", "Backlog"]);
  });

  it("doesn't move a card to where it already is, or onto Unknown status", async () => {
    const { wrapper } = await show("/board/1");
    const todo = wrapper.findAll(".column")[0]!;
    layOut(todo, ".card");
    await drag(wrapper, "SPD-1", todo, 10);
    await drag(wrapper, "SPD-1", todo, 120);
    await drag(wrapper, "SPD-1", wrapper.findAll(".column")[3]!);
    expect(post).not.toHaveBeenCalled();
  });

  it("orders a column by rank, with the tickets without a rank below, by ID", async () => {
    board.value = ranked({ "SPD-10": 1 });
    let { wrapper } = await show("/board/1");
    expect(columnTitles(wrapper)[0]).toBe("todo2 · 3 pts: SPD-10 SPD-1");
    board.value = testBoard();
    ({ wrapper } = await show("/board/1"));
    expect(columnTitles(wrapper)[0]).toBe("todo2 · 3 pts: SPD-1 SPD-10");
  });

  it("drags a card to a place in its column, showing it there while the move is in flight", async () => {
    const reply = deferred<Response>();
    vi.mocked(post).mockReturnValue(reply.promise);
    vi.mocked(api).mockResolvedValue(answer(200, ranked({ "SPD-1": 1, "SPD-10": 0.5 })));
    board.value = ranked({ "SPD-1": 1, "SPD-10": 2 });
    const { wrapper } = await show("/board/1");
    const todo = wrapper.findAll(".column")[0]!;
    layOut(todo, ".card");
    await drag(wrapper, "SPD-10", todo, 10);
    expect(post).toHaveBeenCalledWith("/api/tickets/SPD-10/place", {
      from: { status: "todo", sprint: "1", rank: 2 }, to: { status: "todo", sprint: "1" },
      list: "column", after: null, before: "SPD-1",
    });
    expect(columnTitles(wrapper)[0]).toBe("todo2 · 3 pts: SPD-10 SPD-1");

    reply.resolve(answer(200, { commit: "abc", pushed: true }));
    await flushPromises();
    expect(columnTitles(wrapper)[0]).toBe("todo2 · 3 pts: SPD-10 SPD-1");
    expect(card(wrapper, "SPD-10").find(".moving").exists()).toBe(false);
  });

  it("draws a line where the drop would land, and none where the card already is", async () => {
    const { wrapper } = await show("/board/1");
    const todo = wrapper.findAll(".column")[0]!;
    layOut(todo, ".card");
    await card(wrapper, "SPD-10").trigger("dragstart");
    await todo.trigger("dragover", { clientY: 10 });
    expect(card(wrapper, "SPD-1").classes()).toContain("drop-above");
    expect(todo.classes()).toContain("over");
    await todo.trigger("dragover", { clientY: 120 });
    expect(wrapper.findAll(".drop-above, .drop-below")).toHaveLength(0);
    expect(todo.classes()).not.toContain("over");
    const done = wrapper.findAll(".column")[2]!;
    layOut(done, ".card");
    await done.trigger("dragover", { clientY: 500 });
    expect(card(wrapper, "SPD-2").classes()).toContain("drop-below");
    await done.trigger("dragleave");
    expect(wrapper.findAll(".drop-above, .drop-below")).toHaveLength(0);
  });

  it("places a card between the cards shown, on another column too", async () => {
    vi.mocked(post).mockReturnValue(new Promise(() => {}));
    board.value = { ...testBoard(), tickets: [...testBoard().tickets, { ...testBoard().tickets[2]!, id: "SPD-5", path: "tickets/SPD-5.md", points: 1 }] };
    const { wrapper } = await show("/board/1");
    const done = wrapper.findAll(".column")[2]!;
    layOut(done, ".card");
    await drag(wrapper, "SPD-1", done, 120);
    expect(post).toHaveBeenCalledWith("/api/tickets/SPD-1/place", {
      from: { status: "todo", sprint: "1", rank: null }, to: { status: "done", sprint: "1" },
      list: "column", after: "SPD-2", before: "SPD-5",
    });
    expect(columnTitles(wrapper)[2]).toBe("done3 · 6 pts: SPD-2 SPD-1 SPD-5");
  });

  describe("a column shorter than the others", () => {
    let sheet: HTMLStyleElement;
    beforeEach(() => {
      sheet = document.createElement("style");
      sheet.textContent = styles;
      document.head.append(sheet);
    });
    afterEach(() => sheet.remove());

    it("takes a drop below its cards, putting the card last", async () => {
      vi.mocked(post).mockReturnValue(new Promise(() => {}));
      const { wrapper } = await show("/board/1");
      const done = wrapper.findAll(".column")[2]!;
      layOut(done, ".card");
      // Far below its one card, level with the bottom of a long column.
      await drag(wrapper, "SPD-1", done, 900);
      expect(post).toHaveBeenCalledWith("/api/tickets/SPD-1/place", {
        from: { status: "todo", sprint: "1", rank: null }, to: { status: "done", sprint: "1" },
        list: "column", after: "SPD-2", before: null,
      });
      expect(columnTitles(wrapper)[2]).toBe("done2 · 5 pts: SPD-2 SPD-1");
    });

    it("is as tall as the longest, with its header kept in view", async () => {
      const { wrapper } = await show("/board/1", document.body);
      const columns = wrapper.find(".columns").element;
      expect(getComputedStyle(columns).alignItems).toBe("stretch");
      expect(getComputedStyle(columns).overflow).toBe("auto");
      const h2 = wrapper.find(".column h2").element;
      expect(getComputedStyle(h2).position).toBe("sticky");
      expect(getComputedStyle(h2).top).toBe("0px");
    });

    it("scrolls in a box sized to the window, and not on paper", async () => {
      const { wrapper } = await show("/board/1", document.body);
      const columns = wrapper.find(".columns").element as HTMLElement;
      expect(columns.style.getPropertyValue("--fit-height")).toMatch(/^\d+px$/);
      const print = styles.slice(styles.indexOf("@media print"));
      expect(print).toContain(".columns { max-height: none; overflow: visible; }");
    });

    it("scrolls the box while a card is held near its bottom edge, until the drag ends", async () => {
      const frames: FrameRequestCallback[] = [];
      vi.spyOn(window, "requestAnimationFrame").mockImplementation((f) => frames.push(f));
      const { wrapper } = await show("/board/1", document.body);
      const columns = wrapper.find(".columns").element as HTMLElement;
      vi.spyOn(columns, "getBoundingClientRect").mockReturnValue({ top: 100, bottom: 700, left: 0, right: 1000 } as DOMRect);
      const scrollBy = vi.spyOn(columns, "scrollBy").mockImplementation(() => {});
      await card(wrapper, "SPD-1").trigger("dragstart");
      document.dispatchEvent(Object.assign(new Event("dragover"), { clientX: 500, clientY: 699 }));
      frames.shift()!(0);
      expect(scrollBy).toHaveBeenLastCalledWith(0, expect.any(Number));
      expect(scrollBy.mock.lastCall![1]).toBeGreaterThan(0);

      document.dispatchEvent(Object.assign(new Event("dragover"), { clientX: 500, clientY: 400 }));
      scrollBy.mockClear();
      frames.shift()!(0);
      expect(scrollBy, "in the middle").not.toHaveBeenCalled();

      dragging.value = null;
      document.dispatchEvent(new Event("dragend"));
      frames.splice(0).forEach((f) => f(0));
      expect(frames, "no frame after the drag").toHaveLength(0);
    });
  });

  it("shows why a move failed on the board, until it's dismissed", async () => {
    vi.mocked(post).mockResolvedValue(answer(409, { error: 'SPD-1 changed: its status is "in-progress" now, not "todo"' }));
    vi.mocked(api).mockResolvedValue(answer(200, boardWith("SPD-1", { status: "in-progress" })));
    const { wrapper } = await show("/board/1");
    await drag(wrapper, "SPD-1", wrapper.findAll(".column")[2]!);
    expect(columnTitles(wrapper)[1]).toBe("in-progress1 · 2 pts: SPD-1");
    const notice = wrapper.find(".notices .banner.error");
    expect(notice.text()).toContain("Couldn't move SPD-1: SPD-1 changed");
    await notice.find("button").trigger("click");
    expect(wrapper.find(".notices").exists()).toBe(false);
  });
});

describe("ordering the backlog", () => {
  // backlog has three tickets in the backlog, SPD-6 ranked.
  function backlog() {
    const b = testBoard();
    const more = [{ id: "SPD-5" }, { id: "SPD-6", rank: 1 }].map((f) => ({ ...b.tickets[4]!, ...f, path: "tickets/" + f.id + ".md" }));
    return { ...b, tickets: [...b.tickets, ...more] };
  }
  const rows = (w: VueWrapper) => w.findAll("tbody.rows tr:not(.no-tickets)").map((r) => r.find(".id").text());
  const row = (w: VueWrapper, id: string) => w.findAll("tbody.rows tr:not(.no-tickets)").find((r) => r.find(".id").text() === id)!;

  it("lists the backlog by rank", async () => {
    board.value = backlog();
    const { wrapper } = await show("/backlog");
    expect(rows(wrapper)).toEqual(["SPD-6", "SPD-4", "SPD-5"]);
  });

  it("drags a row to a place in the backlog, across its statuses", async () => {
    vi.mocked(post).mockReturnValue(new Promise(() => {}));
    board.value = backlog();
    const { wrapper } = await show("/backlog");
    const body = wrapper.find("tbody.rows");
    layOut(body, "tr");
    await row(wrapper, "SPD-5").trigger("dragstart");
    await body.trigger("dragover", { clientY: 10 });
    expect(row(wrapper, "SPD-6").classes()).toContain("drop-above");
    await body.trigger("drop", { clientY: 10 });
    await flushPromises();
    expect(post).toHaveBeenCalledWith("/api/tickets/SPD-5/place", {
      from: { status: "todo", sprint: "backlog", rank: null }, to: { status: "todo", sprint: "backlog" },
      list: "sprint", after: null, before: "SPD-6",
    });
    expect(rows(wrapper)).toEqual(["SPD-5", "SPD-6", "SPD-4"]);
    expect(row(wrapper, "SPD-5").classes()).toContain("pending");
    expect(row(wrapper, "SPD-5").attributes("draggable")).toBeUndefined();
  });

  it("drags rows in any section that isn't closed", async () => {
    board.value = backlog();
    let { wrapper } = await show("/backlog");
    expect(row(wrapper, "SPD-5").attributes("draggable")).toBe("true");
    ({ wrapper } = await show("/backlog?sprint=1"));
    expect(row(wrapper, "SPD-1").attributes("draggable")).toBe("true");
    ({ wrapper } = await show("/backlog?sprint=all"));
    expect(row(wrapper, "SPD-5").attributes("draggable")).toBe("true");
  });

  it("shows why a move failed", async () => {
    vi.mocked(post).mockResolvedValue(answer(409, { error: "SPD-5 changed" }));
    vi.mocked(api).mockResolvedValue(answer(304));
    board.value = backlog();
    const { wrapper } = await show("/backlog");
    const body = wrapper.find("tbody.rows");
    layOut(body, "tr");
    await row(wrapper, "SPD-5").trigger("dragstart");
    await body.trigger("drop", { clientY: 10 });
    await flushPromises();
    expect(wrapper.find(".notices .banner.error").text()).toContain("Couldn't move SPD-5: SPD-5 changed");
  });
});

describe("changes in the clone not pushed yet", () => {
  // localBoard has SPD-1 done in the clone and todo on origin/main.
  function localBoard() {
    const remote = { ...testBoard().tickets.find((t) => t.id === "SPD-1")!, body: "" };
    const b = boardWith("SPD-1", { status: "done", local: { remote } });
    b.local = { remote: "origin/main", branch: "main", other_branch: false };
    return b;
  }

  it("shows the card where the clone has it, marked, and says how many changed", async () => {
    board.value = localBoard();
    const { wrapper } = await show("/board/1");
    expect(columnTitles(wrapper)[2]).toBe("done2 · 5 pts: SPD-1 SPD-2");
    expect(card(wrapper, "SPD-1").find(".card-local").text()).toBe("Not pushed: done here, todo on origin/main");
    expect(card(wrapper, "SPD-1").classes()).toContain("local");
    expect(card(wrapper, "SPD-2").find(".card-local").exists()).toBe(false);
    expect(wrapper.find("#banners .banner.warn").text()).toContain("1 ticket changed in your clone and not pushed to origin/main.");
  });

  it("doesn't move it, and says why", async () => {
    board.value = localBoard();
    const { wrapper } = await show("/board/1");
    await drag(wrapper, "SPD-1", wrapper.findAll(".column")[1]!);
    expect(post).not.toHaveBeenCalled();
    expect(wrapper.find(".notices .banner.warn").text()).toContain(
      "Can't move SPD-1: it's changed in your clone and not pushed (done here, todo on origin/main). " +
      "Commit and push the change, or discard it, then move it.");
    // Other cards still move.
    vi.mocked(post).mockResolvedValue(answer(200, { commit: "abc", pushed: true }));
    vi.mocked(api).mockResolvedValue(answer(200, localBoard()));
    await drag(wrapper, "SPD-2", wrapper.findAll(".column")[1]!);
    expect(post).toHaveBeenCalledWith("/api/tickets/SPD-2/place", {
      from: { status: "done", sprint: "1", rank: null }, to: { status: "in-progress", sprint: "1" },
      list: "column", after: null, before: null,
    });
  });

  it("says when the clone is on another branch, or can't be read", async () => {
    board.value = { ...testBoard(), local: { remote: "origin/main", branch: "spike", other_branch: true } };
    let { wrapper } = await show("/board/1");
    expect(wrapper.find("#banners .banner.warn").text()).toBe(
      "Your clone is on branch spike, so the board shows origin/main only, without that branch's changes.");
    board.value = { ...testBoard(), local: { remote: "origin/main", branch: "", other_branch: true } };
    ({ wrapper } = await show("/board/1"));
    expect(wrapper.find("#banners .banner.warn").text()).toContain("Your clone is on a detached HEAD");
    board.value = { ...testBoard(), local: { remote: "origin/main", branch: "main", other_branch: false, error: "can't read the changes in /x: boom" } };
    ({ wrapper } = await show("/board/1"));
    expect(wrapper.find("#banners .banner.warn").text()).toBe("can't read the changes in /x: boom, so the board shows only what's pushed to origin/main.");
  });

  it("says how each change is held, and the commands that clear it", async () => {
    const b = localBoard();
    b.tickets = b.tickets.map((t) => t.id === "SPD-1"
      ? { ...t, local: { ...t.local!, kinds: ["edited"], push: "git commit -- tickets/SPD-1.md && git push origin main", discard: "git restore --staged --worktree -- tickets/SPD-1.md" } }
      : t.id === "SPD-2" ? { ...t, local: { remote: { ...t }, kinds: ["committed"], push: "git push origin main" } } : t);
    board.value = b;
    const { wrapper } = await show("/board/1");
    expect(card(wrapper, "SPD-1").find(".card-local").text()).toBe("Not pushed: done here, todo on origin/main (edited, not committed)");
    expect(wrapper.findAll("#banners .held li").map((li) => li.text())).toEqual([
      "SPD-1: edited, not committed. To push it: git commit -- tickets/SPD-1.md && git push origin main, " +
        "or to discard it: git restore --staged --worktree -- tickets/SPD-1.md",
      "SPD-2: committed, not pushed. To push it: git push origin main",
    ]);
    await drag(wrapper, "SPD-2", wrapper.findAll(".column")[1]!);
    expect(wrapper.find(".notices .banner.warn").text()).toContain(
      "Can't move SPD-2: it's changed in your clone and not pushed (edited here, not on origin/main; committed, not pushed). " +
      "To push it, run git push origin main, then move it.");
  });

  it("says nothing when the clone has no changes", async () => {
    board.value = { ...testBoard(), problems: [], local: { remote: "origin/main", branch: "main", other_branch: false } };
    const { wrapper } = await show("/board/1");
    expect(wrapper.find("#banners").text()).toBe("");
  });

  it("marks the ticket page", async () => {
    board.value = localBoard();
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({ ...board.value.tickets.find((t) => t.id === "SPD-1")! })));
    const { wrapper } = await show("/ticket/SPD-1");
    expect(wrapper.find(".ticket .banner.local").text()).toBe(
      "Not pushed: done here, todo on origin/main. This is the ticket as your clone has it. Its history is what's pushed.");
  });
});

describe("backlog", () => {
  it("filters from the URL, falling back when a value no longer exists", async () => {
    const { wrapper } = await show("/backlog?sprint=all&owner=ana&epic=gone");
    expect(wrapper.findAll("tbody.rows tr:not(.no-tickets)").map((r) => r.find("td").text())).toEqual(["SPD-1"]);
    expect(wrapper.find("tbody.rows tr:not(.no-tickets) td:last-child").text()).toBe("SPD-2");
    expect(chips(wrapper)).toEqual(["Owner: @ana"]);
    expect(wrapper.find(".summary").text()).toBe("1 of 5 tickets · 2 points");
  });

  it("lists every dependency, comma-separated", async () => {
    board.value!.tickets[3]!.depends_on = ["SPD-1", "SPD-2"];
    const { wrapper } = await show("/backlog?sprint=all&status=blocked");
    expect(wrapper.find("tbody.rows tr:not(.no-tickets) td:last-child").text()).toBe("SPD-1, SPD-2");
  });

  it("searches the body too, and keeps the filters in the URL", async () => {
    const { wrapper, router } = await show("/list?scope=all");
    await wrapper.find('input[type="search"]').setValue("saved FILTERS");
    await flushPromises();
    expect(router.currentRoute.value.query).toEqual({ scope: "all", q: "saved FILTERS" });
    expect(wrapper.findAll("tbody.rows tr:not(.no-tickets)").map((r) => r.find("td").text())).toEqual(["SPD-1"]);

    await wrapper.find('select[name="scope"]').setValue("backlog");
    await flushPromises();
    expect(router.currentRoute.value.query).toEqual({ scope: "backlog", q: "saved FILTERS" });
    expect(wrapper.find("tbody.rows").text()).toBe("No tickets match these filters");

    await wrapper.find(".toolbar .clear").trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/list");
    expect(wrapper.findAll("tbody.rows tr:not(.no-tickets)").map((r) => r.find("td").text())).toEqual(["SPD-1", "SPD-2", "SPD-3", "SPD-10", "SPD-4"]);
  });
});

describe("the List", () => {
  function listBoard() {
    const b = testBoard();
    b.current_sprint = 2;
    b.sprints = [
      { number: 1, start: "2026-10-01", end: "2026-10-14", goal: "", state: "closed" },
      { number: 2, start: "2026-11-01", end: "2026-11-14", goal: "", state: "active" },
      { number: 3, start: "2026-12-01", end: "2026-12-14", goal: "", state: "planned" },
    ];
    b.tickets = [
      ticket({ id: "SPD-1", sprint: "1", points: 2 }), ticket({ id: "SPD-2", sprint: "1", status: "done" }),
      ticket({ id: "SPD-3", sprint: "2", points: 3 }), ticket({ id: "SPD-4", sprint: "2", status: "done", points: 1, rank: 1 }),
      ticket({ id: "SPD-5", sprint: "2" }), ticket({ id: "SPD-6", sprint: "backlog", owner: "ana" }),
    ];
    b.problems = [];
    return b;
  }
  const ROW = "tbody.rows tr:not(.no-tickets)";
  const names = (w: VueWrapper) => w.findAll(".section-name").map((n) => n.text());
  const totals = (w: VueWrapper) => w.findAll(".section-totals").map((n) => n.text());
  const ids = (w: VueWrapper) => w.findAll("tbody.rows").map((b) => b.findAll(ROW).map((r) => r.find(".id").text()));
  const row = (w: VueWrapper, id: string) => w.findAll(ROW).find((r) => r.find(".id").text() === id)!;
  const section = (w: VueWrapper, name: string) => {
    const i = names(w).findIndex((n) => n.startsWith(name));
    return w.findAll("tbody.rows")[i]!;
  };
  const selected = (w: VueWrapper) => w.findAll("tbody.rows tr.selected").map((r) => r.find(".id").text());
  const menuItem = (w: VueWrapper, label: string) => w.findAll(".selection-menu button").find((x) => x.text().startsWith(label))!;

  beforeEach(() => {
    board.value = listBoard();
    dragging.value = null;
  });

  it("is in the navigation, and opens on Open", async () => {
    const { wrapper, router } = await show("/list");
    expect(wrapper.find("nav a.active").text()).toBe("List");
    expect((wrapper.find('select[name="scope"]').element as HTMLSelectElement).value).toBe("open");
    expect(router.currentRoute.value.fullPath).toBe("/list");
  });

  it("offers the presets, then the board's choices", async () => {
    const { wrapper } = await show("/list");
    expect(wrapper.find('select[name="scope"]').findAll("option").map((o) => o.text())).toEqual([
      "Open", "All", "Sprint 1 (closed)", "Sprint 2 (current)", "Sprint 3 (planned)", "Backlog",
    ]);
  });

  it("shows the active and planned sprints and the backlog on Open", async () => {
    const { wrapper } = await show("/list");
    expect(names(wrapper)).toEqual(["Sprint 2 (current)", "Sprint 3 (planned)", "Backlog"]);
    expect(wrapper.text()).not.toContain("SPD-1");
  });

  it("adds the closed sprints on All, and keeps the backlog to its own tickets", async () => {
    const { wrapper } = await show("/list?scope=all");
    expect(names(wrapper)).toEqual(["Sprint 1 (closed)", "Sprint 2 (current)", "Sprint 3 (planned)", "Backlog"]);
    expect(ids(wrapper)[3]).toEqual(["SPD-6"]);
  });

  for (const [scope, name, want] of [["1", "Sprint 1 (closed)", ["SPD-1", "SPD-2"]], ["2", "Sprint 2 (current)", ["SPD-4", "SPD-3", "SPD-5"]], ["3", "Sprint 3 (planned)", []], ["backlog", "Backlog", ["SPD-6"]]] as const) {
    it(`shows only ${name} when that's the scope`, async () => {
      const { wrapper } = await show("/list?scope=" + scope);
      expect(names(wrapper)).toEqual([name]);
      expect(ids(wrapper)).toEqual([want]);
    });
  }

  it("falls back to Open for a scope that no longer exists", async () => {
    const { wrapper } = await show("/list?scope=gone");
    expect((wrapper.find('select[name="scope"]').element as HTMLSelectElement).value).toBe("open");
  });

  it("orders each section by rank, and totals it", async () => {
    const { wrapper } = await show("/list");
    expect(ids(wrapper)).toEqual([["SPD-4", "SPD-3", "SPD-5"], [], ["SPD-6"]]);
    expect(totals(wrapper)).toEqual(["3 tickets · 4 points", "0 tickets · 0 points", "1 ticket · 0 points"]);
  });

  it("totals what the filters leave", async () => {
    const { wrapper } = await show("/list?status=done");
    expect(totals(wrapper)[0]).toBe("1 ticket · 1 point");
  });

  it("still shows a section with no tickets", async () => {
    const { wrapper } = await show("/list");
    expect(section(wrapper, "Sprint 3").find(".no-tickets").text()).toBe("No tickets");
  });

  it("has no Sprint column", async () => {
    const { wrapper } = await show("/list");
    expect(wrapper.findAll("thead th").map((h) => h.text())).toEqual(["ID", "Title", "Status", "Owner", "Points", "Epic", "Depends on"]);
  });

  describe("Export CSV", () => {
    let saved: { name: string; blob: Blob }[] = [];
    beforeEach(() => {
      saved = [];
      let blob: Blob | undefined;
      URL.createObjectURL = vi.fn((b: Blob) => { blob = b; return "blob:test"; });
      URL.revokeObjectURL = vi.fn();
      vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
        saved.push({ name: this.download, blob: blob! });
      });
    });
    afterEach(() => vi.restoreAllMocks());

    const dialog = (w: VueWrapper) => w.find(".export-dialog");
    const button = (w: VueWrapper, label: string) => dialog(w).findAll("button").find((x) => x.text() === label)!;

    // exported opens the dialog, does what's asked in it, and downloads. It returns
    // the file saved: its name, its text, its header and its rows' first cells, the IDs.
    async function exported(path: string, { before, inDialog }: { before?: (w: VueWrapper) => Promise<void>; inDialog?: (w: VueWrapper) => Promise<void> } = {}) {
      const { wrapper } = await show(path);
      if (before) await before(wrapper);
      await wrapper.find("button.export").trigger("click");
      if (inDialog) await inDialog(wrapper);
      await button(wrapper, "Download").trigger("click");
      expect(dialog(wrapper).exists()).toBe(false);
      expect(saved).toHaveLength(1);
      const text = await saved[0]!.blob.text();
      const lines = text.split("\r\n");
      return { name: saved[0]!.name, text, header: lines[0]!.replace("\ufeff", ""), ids: lines.slice(1, -1).map((l) => l.split(",")[0]) };
    }

    it("saves nothing until Download, and says what it will save", async () => {
      const { wrapper } = await show("/list?scope=2");
      expect(wrapper.find("button.export").text()).toBe("Export CSV…");
      await wrapper.find("button.export").trigger("click");
      expect(dialog(wrapper).text()).toContain("3 tickets, as the List shows them now, saved as demo-sprint-2.csv");
      expect(dialog(wrapper).find(".export-columns").text()).toBe("id, title, status, sprint, owner, points, epic, depends_on, rank");
      await dialog(wrapper).find('input[name="with-body"]').setValue(true);
      expect(dialog(wrapper).find(".export-columns").text()).toMatch(/, rank, body$/);
      expect(saved).toEqual([]);
    });

    it("closes with Cancel or Escape, saving nothing", async () => {
      const { wrapper } = await show("/list");
      await wrapper.find("button.export").trigger("click");
      await button(wrapper, "Cancel").trigger("click");
      expect(dialog(wrapper).exists()).toBe(false);
      await wrapper.find("button.export").trigger("click");
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
      await flushPromises();
      expect(dialog(wrapper).exists()).toBe(false);
      expect(saved).toEqual([]);
    });

    it("saves the tickets shown, in the List's order, one column per field", async () => {
      board.value!.tickets[2]!.extra = { reporter: "ana" }; // SPD-3, in sprint 2
      const got = await exported("/list");
      expect(got.name).toBe("demo-open.csv");
      expect(got.header).toBe("id,title,status,sprint,owner,points,epic,depends_on,rank,reporter");
      expect(got.ids).toEqual(["SPD-4", "SPD-3", "SPD-5", "SPD-6"]);
    });

    it("saves only what the filters leave, collapsed sections too", async () => {
      const got = await exported("/list?scope=all&status=done", { before: (w) => w.findAll(".section-toggle")[0]!.trigger("click") });
      expect(got.name).toBe("demo-all.csv");
      expect(got.ids).toEqual(["SPD-2", "SPD-4"]);
    });

    it("adds the body as a last column when asked, and only then", async () => {
      board.value!.tickets[2]!.body = "First line, with a comma\n\n- a list\n";
      const got = await exported("/list?scope=2", { inDialog: (w) => dialog(w).find('input[name="with-body"]').setValue(true) });
      expect(got.header).toBe("id,title,status,sprint,owner,points,epic,depends_on,rank,body");
      expect(got.text).toContain('SPD-3,Ticket SPD-3,todo,2,,3,,,,"First line, with a comma\n\n- a list"\r\n');
      expect(got.text).toContain("SPD-5,Ticket SPD-5,todo,2,,,,,,\r\n");
      saved = [];
      expect((await exported("/list?scope=2")).header).not.toContain("body");
    });

    it("can't open when nothing is shown", async () => {
      const { wrapper } = await show("/list?q=nothing-matches");
      expect(wrapper.find("button.export").attributes("disabled")).toBeDefined();
    });
  });

  it("gives a sprint the file doesn't have a section before Backlog", async () => {
    board.value!.tickets.push(ticket({ id: "SPD-7", sprint: "9" }));
    const { wrapper } = await show("/list");
    expect(names(wrapper)).toEqual(["Sprint 2 (current)", "Sprint 3 (planned)", "Sprint 9 (not in the sprints file)", "Backlog"]);
    expect(ids(wrapper)[2]).toEqual(["SPD-7"]);
  });

  it("collapses a section from its header, with every section starting open and nothing in the URL", async () => {
    const { wrapper, router } = await show("/list");
    expect(wrapper.findAll("tbody.rows")).toHaveLength(3);
    const toggle = wrapper.findAll(".section-toggle")[0]!;
    expect(toggle.attributes("aria-expanded")).toBe("true");
    await toggle.trigger("click");
    expect(wrapper.findAll("tbody.rows")).toHaveLength(2);
    expect(toggle.attributes("aria-expanded")).toBe("false");
    expect(names(wrapper)).toHaveLength(3);
    expect(router.currentRoute.value.fullPath).toBe("/list");
    await toggle.trigger("click");
    expect(wrapper.findAll("tbody.rows")).toHaveLength(3);
  });

  it("reorders a row in its own section, with several showing", async () => {
    vi.mocked(post).mockReturnValue(new Promise(() => {}));
    const { wrapper } = await show("/list");
    const body = section(wrapper, "Sprint 2");
    layOut(body, "tr");
    await row(wrapper, "SPD-5").trigger("dragstart");
    await body.trigger("dragover", { clientY: 110 });
    expect(row(wrapper, "SPD-3").classes()).toContain("drop-above");
    await body.trigger("drop", { clientY: 110 });
    await flushPromises();
    expect(post).toHaveBeenCalledWith("/api/tickets/SPD-5/place", {
      from: { status: "todo", sprint: "2", rank: null }, to: { status: "todo", sprint: "2" },
      list: "sprint", after: "SPD-4", before: "SPD-3",
    });
    expect(ids(wrapper)[0]).toEqual(["SPD-4", "SPD-5", "SPD-3"]);
  });

  describe("dragging rows between sections", () => {
    const heads = (w: VueWrapper) => w.findAll("tbody.section-head");
    const head = (w: VueWrapper, name: string) => heads(w)[names(w).findIndex((n) => n.startsWith(name))]!;
    const strip = (w: VueWrapper, name: string) => w.findAll(".sprint-target").find((t) => t.text() === name)!;
    const accepts = (el: Element) => {
      const over = new Event("dragover", { bubbles: true, cancelable: true });
      el.dispatchEvent(over);
      return over.defaultPrevented;
    };
    const ctrl = (w: VueWrapper, id: string) => row(w, id).trigger("click", { ctrlKey: true });

    beforeEach(() => {
      vi.mocked(post).mockReturnValue(new Promise(() => {}));
    });

    it("drops one row at a place in another section", async () => {
      const { wrapper } = await show("/list");
      const body = section(wrapper, "Sprint 2");
      layOut(body, "tr");
      await row(wrapper, "SPD-6").trigger("dragstart");
      await body.trigger("dragover", { clientY: 110 });
      expect(row(wrapper, "SPD-3").classes()).toContain("drop-above");
      await body.trigger("drop", { clientY: 110 });
      await flushPromises();
      expect(post).toHaveBeenCalledWith("/api/tickets/SPD-6/place", {
        from: { status: "todo", sprint: "backlog", rank: null }, to: { status: "todo", sprint: "2" },
        list: "sprint", after: "SPD-4", before: "SPD-3",
      });
    });

    it("drops one row in a section with no tickets", async () => {
      const { wrapper } = await show("/list");
      await row(wrapper, "SPD-6").trigger("dragstart");
      const body = section(wrapper, "Sprint 3");
      await body.trigger("dragover", { clientY: 10 });
      expect(body.find(".no-tickets").classes()).toContain("over");
      await body.trigger("drop", { clientY: 10 });
      await flushPromises();
      expect(post).toHaveBeenCalledWith("/api/tickets/SPD-6/place", {
        from: { status: "todo", sprint: "backlog", rank: null }, to: { status: "todo", sprint: "3" },
        list: "sprint", after: null, before: null,
      });
    });

    it("drops several rows at a place in another section, in the order shown", async () => {
      const { wrapper } = await show("/list");
      await ctrl(wrapper, "SPD-3");
      await ctrl(wrapper, "SPD-5");
      const body = section(wrapper, "Backlog");
      layOut(body, "tr");
      await row(wrapper, "SPD-3").trigger("dragstart");
      await body.trigger("drop", { clientY: 10 });
      await flushPromises();
      expect(post).toHaveBeenCalledWith("/api/tickets/place", {
        list: "sprint", after: null, before: "SPD-6",
        cards: [
          { id: "SPD-3", from: { status: "todo", sprint: "2", rank: null }, to: { status: "todo", sprint: "backlog" } },
          { id: "SPD-5", from: { status: "todo", sprint: "2", rank: null }, to: { status: "todo", sprint: "backlog" } },
        ],
      });
    });

    it("drops one row on a header, with no place chosen", async () => {
      const { wrapper } = await show("/list");
      await row(wrapper, "SPD-6").trigger("dragstart");
      expect(accepts(head(wrapper, "Sprint 2").element)).toBe(true);
      await head(wrapper, "Sprint 2").trigger("drop");
      await flushPromises();
      expect(post).toHaveBeenCalledWith("/api/tickets/SPD-6/place", {
        from: { status: "todo", sprint: "backlog", rank: null }, to: { status: "todo", sprint: "2" },
        list: "column", after: null, before: null,
      });
    });

    it("drops several rows on a header", async () => {
      const { wrapper } = await show("/list");
      await ctrl(wrapper, "SPD-3");
      await ctrl(wrapper, "SPD-5");
      await row(wrapper, "SPD-3").trigger("dragstart");
      await head(wrapper, "Sprint 3").trigger("drop");
      await flushPromises();
      expect(post).toHaveBeenCalledWith("/api/tickets/place", {
        list: "column", at: "bottom",
        cards: [
          { id: "SPD-3", from: { status: "todo", sprint: "2", rank: null }, to: { status: "todo", sprint: "3" } },
          { id: "SPD-5", from: { status: "todo", sprint: "2", rank: null }, to: { status: "todo", sprint: "3" } },
        ],
      });
    });

    it("takes a drop on a collapsed section's header", async () => {
      const { wrapper } = await show("/list");
      await wrapper.findAll(".section-toggle")[0]!.trigger("click");
      await row(wrapper, "SPD-6").trigger("dragstart");
      expect(accepts(head(wrapper, "Sprint 2").element)).toBe(true);
      await head(wrapper, "Sprint 2").trigger("drop");
      await flushPromises();
      expect(vi.mocked(post).mock.lastCall![1]).toMatchObject({ to: { sprint: "2" } });
    });

    it("doesn't take a row on its own section's header", async () => {
      const { wrapper } = await show("/list");
      await row(wrapper, "SPD-3").trigger("dragstart");
      expect(accepts(head(wrapper, "Sprint 2").element)).toBe(false);
      await head(wrapper, "Sprint 2").trigger("drop");
      await flushPromises();
      expect(post).not.toHaveBeenCalled();
    });

    it("shows the strip, with the sprints that can take a drop", async () => {
      const { wrapper } = await show("/list?scope=2");
      expect(wrapper.findAll(".sprint-target").map((t) => t.text())).toEqual(["Sprint 2", "Sprint 3", "Backlog"]);
    });

    it("drops one row on the strip, reaching a sprint outside the scope", async () => {
      const { wrapper } = await show("/list?scope=2");
      await row(wrapper, "SPD-3").trigger("dragstart");
      expect(accepts(strip(wrapper, "Sprint 3").element)).toBe(true);
      await strip(wrapper, "Sprint 3").trigger("drop");
      await flushPromises();
      expect(post).toHaveBeenCalledWith("/api/tickets/SPD-3/place", {
        from: { status: "todo", sprint: "2", rank: null }, to: { status: "todo", sprint: "3" },
        list: "column", after: null, before: null,
      });
    });

    it("drops several rows on the strip", async () => {
      const { wrapper } = await show("/list");
      await ctrl(wrapper, "SPD-3");
      await ctrl(wrapper, "SPD-5");
      await row(wrapper, "SPD-3").trigger("dragstart");
      await strip(wrapper, "Backlog").trigger("drop");
      await flushPromises();
      expect(post).toHaveBeenCalledWith("/api/tickets/place", {
        list: "sprint", at: "bottom",
        cards: [
          { id: "SPD-3", from: { status: "todo", sprint: "2", rank: null }, to: { status: "todo", sprint: "backlog" } },
          { id: "SPD-5", from: { status: "todo", sprint: "2", rank: null }, to: { status: "todo", sprint: "backlog" } },
        ],
      });
    });

    it("changes nothing when dropped on the strip's target for its own sprint", async () => {
      const { wrapper } = await show("/list");
      await row(wrapper, "SPD-3").trigger("dragstart");
      expect(accepts(strip(wrapper, "Sprint 2").element)).toBe(false);
      await strip(wrapper, "Sprint 2").trigger("drop");
      await flushPromises();
      expect(post).not.toHaveBeenCalled();
    });

    it("skips the rows already there, when others go", async () => {
      const { wrapper } = await show("/list");
      await ctrl(wrapper, "SPD-3");
      await ctrl(wrapper, "SPD-6");
      await row(wrapper, "SPD-3").trigger("dragstart");
      await strip(wrapper, "Sprint 2").trigger("drop");
      await flushPromises();
      expect(post).toHaveBeenCalledTimes(1);
      expect(vi.mocked(post).mock.lastCall![0]).toBe("/api/tickets/SPD-6/place");
    });

    describe("a closed section", () => {
      it("takes no drop on its rows, its header or the strip", async () => {
        const { wrapper } = await show("/list?scope=all");
        await row(wrapper, "SPD-3").trigger("dragstart");
        expect(accepts(section(wrapper, "Sprint 1").element)).toBe(false);
        expect(accepts(head(wrapper, "Sprint 1").element)).toBe(false);
        expect(wrapper.findAll(".sprint-target").map((t) => t.text())).toEqual(["Sprint 2", "Sprint 3", "Backlog"]);
        await section(wrapper, "Sprint 1").trigger("drop", { clientY: 0 });
        await head(wrapper, "Sprint 1").trigger("drop");
        await flushPromises();
        expect(post).not.toHaveBeenCalled();
      });
    });

    it("moves no row to a sprint the file doesn't have, but reorders inside it", async () => {
      board.value!.tickets.push(ticket({ id: "SPD-7", sprint: "9" }), ticket({ id: "SPD-8", sprint: "9" }));
      const { wrapper } = await show("/list");
      await row(wrapper, "SPD-6").trigger("dragstart");
      expect(accepts(section(wrapper, "Sprint 9").element)).toBe(false);
      expect(accepts(head(wrapper, "Sprint 9").element)).toBe(false);
      dragging.value = null;
      await row(wrapper, "SPD-8").trigger("dragstart");
      const body = section(wrapper, "Sprint 9");
      layOut(body, "tr");
      await body.trigger("drop", { clientY: 10 });
      await flushPromises();
      expect(vi.mocked(post).mock.lastCall![0]).toBe("/api/tickets/SPD-8/place");
    });
  });

  it("selects within a section, and a Shift range stays in it", async () => {
    const { wrapper } = await show("/list");
    await row(wrapper, "SPD-4").trigger("click", { ctrlKey: true });
    await row(wrapper, "SPD-5").trigger("click", { shiftKey: true });
    expect(selected(wrapper)).toEqual(["SPD-4", "SPD-3", "SPD-5"]);
    await row(wrapper, "SPD-6").trigger("click", { shiftKey: true });
    expect(selected(wrapper)).toEqual(["SPD-4", "SPD-3", "SPD-5", "SPD-6"]);
  });

  it("moves to the top of the row's own section from the menu", async () => {
    vi.mocked(post).mockReturnValue(new Promise(() => {}));
    const { wrapper } = await show("/list");
    await row(wrapper, "SPD-5").trigger("contextmenu");
    await menuItem(wrapper, "Move to the top").trigger("click");
    await flushPromises();
    expect(vi.mocked(post).mock.lastCall).toEqual(["/api/tickets/place", {
      list: "sprint", at: "top",
      cards: [{ id: "SPD-5", from: { status: "todo", sprint: "2", rank: null }, to: { status: "todo", sprint: "2" } }],
    }]);
  });

  it("leaves a collapsed section's rows out of the selection", async () => {
    const { wrapper } = await show("/list");
    await row(wrapper, "SPD-3").trigger("click", { ctrlKey: true });
    expect(selected(wrapper)).toEqual(["SPD-3"]);
    await wrapper.findAll(".section-toggle")[0]!.trigger("click");
    await wrapper.findAll(".section-toggle")[0]!.trigger("click");
    await flushPromises();
    expect(selected(wrapper)).toEqual([]);
  });

  describe("a closed sprint's section", () => {
    it("has rows that can't be dragged", async () => {
      const { wrapper } = await show("/list?scope=all");
      expect(row(wrapper, "SPD-1").attributes("draggable")).toBeUndefined();
      await row(wrapper, "SPD-1").trigger("dragstart");
      expect(dragging.value).toBeNull();
    });

    it("has rows that can't be selected and have no menu", async () => {
      const { wrapper } = await show("/list?scope=all");
      await row(wrapper, "SPD-1").trigger("click", { ctrlKey: true });
      await row(wrapper, "SPD-1").trigger("contextmenu");
      expect(selected(wrapper)).toEqual([]);
      expect(wrapper.find(".selection-menu").exists()).toBe(false);
    });

    it("takes no drop", async () => {
      const { wrapper } = await show("/list?scope=all");
      dragging.value = board.value!.tickets[0]!;
      const body = section(wrapper, "Sprint 1");
      const over = new Event("dragover", { bubbles: true, cancelable: true });
      body.element.dispatchEvent(over);
      await body.trigger("drop", { clientY: 0 });
      await flushPromises();
      expect(over.defaultPrevented).toBe(false);
      expect(post).not.toHaveBeenCalled();
      dragging.value = null;
    });

    it("still links to its tickets", async () => {
      const { wrapper } = await show("/list?scope=1");
      expect(row(wrapper, "SPD-1").find("a").attributes("href")).toContain("/ticket/SPD-1");
    });
  });

  describe("an old link to the Backlog page", () => {
    for (const [from, to] of [
      ["/backlog", "/list?scope=backlog"],
      ["/backlog?sprint=all", "/list?scope=all"],
      ["/backlog?sprint=1&owner=ana&q=x", "/list?owner=ana&q=x&scope=1"],
      ["/backlog?status=done&epic=-", "/list?status=done&epic=-&scope=backlog"],
    ] as const) {
      it(`${from} opens ${to}`, async () => {
        const { router } = await show(from);
        expect(router.currentRoute.value.fullPath).toBe(to);
      });
    }

    it("shows what it showed", async () => {
      const { wrapper } = await show("/backlog?owner=ana");
      expect(names(wrapper)).toEqual(["Backlog"]);
      expect(ids(wrapper)).toEqual([["SPD-6"]]);
      expect(chips(wrapper)).toEqual(["Owner: @ana"]);
    });
  });
});

describe("epic tickets", () => {
  const epic = (id: string, sprint: string, more = {}) =>
    ticket({ id, sprint, title: "Epic " + id, owner: "zed", epic: "elsewhere", status: "secret", points: 21, extra: { type: "epic" }, ...more });
  function withEpics(): ReturnType<typeof testBoard> {
    const b = testBoard();
    b.tickets = [...b.tickets, epic("SPD-20", "backlog"), epic("SPD-21", "1")];
    return b;
  }

  describe.each([["in the backlog", "backlog", "SPD-20"], ["in a sprint", "1", "SPD-21"]])("%s", (_, sprint, id) => {
    beforeEach(() => {
      board.value = withEpics();
    });

    it("isn't on the board, or in its counts or owner filter", async () => {
      const { wrapper } = await show("/board/" + sprint);
      expect(wrapper.findAll(".card-id").map((c) => c.text())).not.toContain(id);
      expect(wrapper.findAll(".owner-pick").map((o) => o.attributes("aria-label")).join()).not.toContain("zed");
      const info = wrapper.find(".sprint-info").text();
      board.value = testBoard();
      await flushPromises();
      expect(wrapper.find(".sprint-info").text()).toBe(info);
    });

    it("isn't on the List, or in its totals or filters", async () => {
      const { wrapper } = await show("/list?scope=" + sprint);
      expect(wrapper.text()).not.toContain(id);
      expect(wrapper.find(".section-totals").text()).not.toContain("21");
      expect(wrapper.find(".summary").text()).toMatch(/ of 5 tickets/);
      for (const [name, value] of [["owner", "zed"], ["epic", "elsewhere"], ["status", "secret"]] as const) {
        const offered = (await panel(wrapper)).findAll(`fieldset.filter-${name} input`).map((i) => i.attributes("value"));
        expect(offered, name).not.toContain(value);
      }
    });

    it("can't be found by a search", async () => {
      const { wrapper } = await show("/list?scope=all&q=" + id);
      expect(wrapper.findAll("tbody.rows tr:not(.no-tickets)")).toHaveLength(0);
    });
  });

  it("has a ticket page that links to its report", async () => {
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({ id: "SPD-20", title: "My epic", sprint: "backlog", extra: { type: "epic" } })));
    const { wrapper } = await show("/ticket/SPD-20");
    expect(wrapper.find("a.epic-report").attributes("href")).toContain("/reports/epic/My%20epic");
  });

  it("gives other tickets no link to a report", async () => {
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({ id: "SPD-1", extra: { type: "story" } })));
    const { wrapper } = await show("/ticket/SPD-1");
    expect(wrapper.find("a.epic-report").exists()).toBe(false);
  });
});

describe("ticket page", () => {
  it("shows the ticket, what it depends on and what it blocks", async () => {
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({
      id: "SPD-1", owner: "ana", points: 2, depends_on: ["SPD-2", "SPD-99"], extra: { team: "web", meta: { a: 1 } },
    })));
    const { wrapper } = await show("/ticket/SPD-1");
    expect(api).toHaveBeenCalledWith("/api/tickets/SPD-1");
    expect(wrapper.find("h1").text()).toBe("Ticket SPD-1");
    expect(wrapper.find(".crumbs").text()).toBe("Sprint 1 / SPD-1");
    expect(wrapper.findAll(".fields dt").map((d) => d.text())).toEqual(["Status", "Sprint", "Owner", "Points", "Epic", "team", "meta", "Depends on", "Blocks", "File"]);
    expect(wrapper.findAll(".fields dd").map((d) => (d.find(".value").exists() ? d.find(".value") : d).text()))
      .toEqual(["todoin-progressdonecancelledtodo", "Sprint 1", "A @ana", "2", "—", "web", '{"a":1}',
        "SPD-2 Ticket SPD-2 doneSPD-99doesn't exist", "SPD-4 Ticket SPD-4 todo", "tickets/SPD-1.md"]);
    expect(wrapper.find(".markdown").html()).toContain("<p>Body</p>");
    expect(document.title).toBe("SPD-1 Ticket SPD-1 · sprintdown");
  });

  it("fetches the ticket again only when its own entry changes", async () => {
    vi.mocked(api).mockImplementation(async () => answer(200, ticketPage({ id: "SPD-1" })));
    await show("/ticket/SPD-1");
    expect(api).toHaveBeenCalledTimes(1);
    await poll((b) => { b.tickets[0]!.title = "Another ticket changed"; });
    expect(api).toHaveBeenCalledTimes(1);
    await poll((b) => { b.tickets[1]!.body = "This ticket changed"; });
    expect(api).toHaveBeenCalledTimes(2);
  });

  it("fetches the ticket again when a move made while it was open is answered", async () => {
    const reply = deferred<Response>();
    vi.mocked(post).mockReturnValue(reply.promise);
    vi.mocked(api).mockImplementation(async (path: string) =>
      path === "/api/board" ? answer(304) : answer(200, ticketPage({ id: "SPD-1" })));
    placeTicket(board.value!.tickets[1]!, { to: { status: "done", sprint: "1" }, list: "column", after: null, before: null });
    await show("/ticket/SPD-1");
    expect(vi.mocked(api).mock.calls.filter(([p]) => p === "/api/tickets/SPD-1")).toHaveLength(1);
    reply.resolve(answer(200, { ticket: { ...board.value!.tickets[1]!, status: "done" }, pushed: true }));
    await flushPromises();
    expect(vi.mocked(api).mock.calls.filter(([p]) => p === "/api/tickets/SPD-1")).toHaveLength(2);
  });

  it("lists the ticket's history, newest first", async () => {
    const ago = (h: number) => new Date(Date.now() - h * 3600 * 1000).toISOString();
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({
      id: "SPD-1",
      history: [
        { commit: "a1", time: ago(50), author: "Ana", kind: "created",
          changes: [{ field: "status", from: null, to: "todo" }], fields: { status: "todo" } },
        { commit: "b2", time: ago(3), author: "Bo", kind: "changed",
          changes: [{ field: "status", from: "todo", to: "in-progress" }, { field: "depends_on", from: null, to: ["SPD-2"] }],
          fields: { status: "in-progress", depends_on: ["SPD-2"] } },
      ],
    })));
    const { wrapper } = await show("/ticket/SPD-1");
    expect(wrapper.findAll(".history li").map((li) => li.text())).toEqual([
      "status todo → in-progress, depends_on — → SPD-2 by Bo, 3 hours ago",
      "Created by Ana, 2 days ago",
    ]);
  });

  it("says when there's no history", async () => {
    vi.mocked(api).mockResolvedValueOnce(answer(200, ticketPage({ id: "SPD-1", history_error: "history: git rev-parse HEAD: not a git repository" })));
    let { wrapper } = await show("/ticket/SPD-1");
    expect(wrapper.find(".history").exists()).toBe(false);
    expect(wrapper.text()).toContain("No history: history: git rev-parse HEAD: not a git repository");
    vi.mocked(api).mockResolvedValueOnce(answer(200, ticketPage({ id: "SPD-1" })));
    ({ wrapper } = await show("/ticket/SPD-1"));
    expect(wrapper.text()).toContain("Not committed yet.");
  });

  it("says why it couldn't load the ticket", async () => {
    vi.mocked(api).mockResolvedValue(answer(404, { error: "no ticket SPD-77" }));
    const { wrapper } = await show("/ticket/SPD-77");
    expect(wrapper.find("main").text()).toBe("Couldn't load SPD-77: no ticket SPD-77Back to the list");
    expect(document.title).toBe("SPD-77 · sprintdown");
  });
});

describe("pulling", () => {
  it("asks the server to pull, then for the board", async () => {
    const order: string[] = [];
    vi.mocked(post).mockImplementation(async (path) => { order.push("POST " + path); return answer(204); });
    vi.mocked(api).mockImplementation(async (path) => { order.push("GET " + path); return answer(304); });
    await pullNow();
    expect(order).toEqual(["POST /api/pull", "GET /api/board"]);
  });

  it("still asks for the board when the pull can't be asked for", async () => {
    vi.mocked(post).mockRejectedValue(new TypeError("Failed to fetch"));
    vi.mocked(api).mockResolvedValue(answer(304));
    await pullNow();
    expect(vi.mocked(api)).toHaveBeenCalledWith("/api/board", expect.anything());
  });
});

describe("charts page", () => {
  // Sprint 1, 2026-11-02 to 2026-11-13: SPD-1 goes from todo to done on the
  // 3rd, SPD-2 stays todo, and SPD-3 was created done.
  const history = (): History => ({
    head: "h1",
    tickets: [
      historyTicket("SPD-1", [at(1, 9), { status: "todo", sprint: "1", points: 2 }], [at(3, 12), { status: "done", sprint: "1", points: 2 }]),
      historyTicket("SPD-2", [at(1, 9), { status: "todo", sprint: "1", points: 3 }]),
      historyTicket("SPD-3", [at(1, 9), { status: "done", sprint: "1", points: 1 }]),
    ],
  });

  // answering makes /api/history answer with the history, or with reply.
  function answering(reply: () => Response = () => answer(200, history(), { ETag: '"h1"' })) {
    vi.mocked(api).mockImplementation(async (path) => (path === "/api/history" ? reply() : answer(304)));
  }
  const historyCalls = () => vi.mocked(api).mock.calls.filter(([p]) => p === "/api/history");

  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date", "setInterval", "clearInterval"] });
    vi.setSystemTime(at(15));
    const b = testBoard();
    b.current_sprint = null;
    b.sprints[0]!.state = "closed";
    b.sprints[1]!.state = "planned";
    board.value = b;
  });
  afterEach(() => vi.useRealTimers());

  it("draws a sprint's charts from the history", async () => {
    answering();
    const { wrapper } = await show("/charts/1");
    expect(wrapper.find(".sprint-info").text()).toContain("2 of 3 tickets · 3 of 6 points done");
    expect(wrapper.findAll("figure.chart")).toHaveLength(3);
    expect(wrapper.findAll("path.line").map((p) => p.classes().filter((c) => c !== "line"))).toEqual([["remaining"], ["scope"], ["done"]]);
    expect(wrapper.findAll(".chart-data tbody tr").map((r) => r.findAll("td").slice(1).map((td) => td.text()))).toEqual([
      ["SPD-1", "6", "3", "3"],
    ]);
    const bars = wrapper.findAll("table.bars");
    expect(bars[0]!.findAll("tr").map((r) => r.text())).toEqual(["Sprint 13 pts · 2 tickets"]);
    expect(bars[0]!.find("tr").classes()).toContain("current");
    expect(bars[1]!.findAll("tr").map((r) => r.text())).toEqual(["SPD-10 min"]);
    expect(wrapper.text()).toContain("Created done, so with no cycle time: SPD-3");
  });

  it("draws the cumulative flow in tickets or points", async () => {
    answering();
    const { wrapper } = await show("/charts/1");
    const flowChart = () => wrapper.findAll("figure.chart")[2]!;
    expect(flowChart().findAll("path.area").map((p) => p.classes().filter((c) => c !== "area" && c !== "band")))
      .toEqual([["done"], ["b1"], ["b0"]]);
    expect(flowChart().find(".legend").text()).toBe("donein-progresstodo");
    const yLabels = () => flowChart().findAll(".grid text").map((t) => t.text()).filter((t) => /^\d+$/.test(t));
    expect(yLabels().at(-1)).toBe("3"); // 3 tickets
    await wrapper.findAll("section")[2]!.findAll(".toggle button")[1]!.trigger("click");
    expect(yLabels().at(-1)).toBe("6"); // 6 points
    expect(wrapper.findAll("section")[2]!.find(".toggle button.on").text()).toBe("Points");
  });

  it("zooms to when the sprint had work, and back to its whole dates", async () => {
    // SPD-1 moves at 10:00 and 11:00 on the 3rd: an hour of a 12-day sprint.
    answering(() => answer(200, {
      head: "h1",
      tickets: [historyTicket("SPD-1", [at(1, 9), { status: "todo", sprint: "1", points: 2 }],
        [at(3, 10), { status: "in-progress", sprint: "1", points: 2 }], [at(3, 11), { status: "done", sprint: "1", points: 2 }])],
    }, { ETag: '"h1"' }));
    const { wrapper, router } = await show("/charts/1");
    const ticks = () => wrapper.findAll("figure.chart")[0]!.findAll(".grid text").map((t) => t.text()).filter((t) => !/^\d+$/.test(t));
    const whole = ticks();
    await wrapper.findAll(".fit button")[1]!.trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/charts/1?fit=work");
    expect(ticks()).not.toEqual(whole);
    expect(ticks()).toEqual(["10:00", "10:10", "10:20", "10:30", "10:40", "10:50", "11:00"]); // minutes, not days
    await wrapper.findAll(".fit button")[0]!.trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.query.fit).toBeUndefined();
    expect(ticks()).toEqual(whole);
  });

  it("draws the cumulative flow over the days picked, of every sprint, and keeps them in the URL", async () => {
    answering(() => answer(200, {
      head: "h1",
      tickets: [
        historyTicket("SPD-1", [at(1, 9), { status: "todo", sprint: "1", points: 2 }], [at(3, 12), { status: "done", sprint: "1", points: 2 }]),
        historyTicket("SPD-4", [at(1, 9), { status: "todo", sprint: "2", points: 1 }]),
      ],
    }, { ETag: '"h1"' }));
    const { wrapper, router } = await show("/charts/1");
    expect(wrapper.find(".days-flow figure").exists()).toBe(false);
    await wrapper.find('.days-flow input[aria-label="From"]').setValue("2026-11-02");
    await wrapper.find('.days-flow input[aria-label="From"]').trigger("change");
    await wrapper.find('.days-flow input[aria-label="To"]').setValue("2026-11-10");
    await wrapper.find('.days-flow input[aria-label="To"]').trigger("change");
    await flushPromises();
    expect(router.currentRoute.value.query).toEqual({ from: "2026-11-02", to: "2026-11-10" });
    const chart = wrapper.find(".days-flow figure.chart");
    expect(chart.find(".legend").text()).toBe("donein-progresstodo");
    const yLabels = chart.findAll(".grid text").map((t) => t.text()).filter((t) => /^\d+$/.test(t));
    expect(yLabels.at(-1)).toBe("2"); // SPD-1 of sprint 1 and SPD-4 of sprint 2

    const again = await show("/charts/1?from=2026-11-02&to=2026-11-10");
    expect((again.wrapper.find('.days-flow input[aria-label="From"]').element as HTMLInputElement).value).toBe("2026-11-02");
    expect(again.wrapper.find(".days-flow figure.chart").exists()).toBe(true);
  });

  it("offers no zoom with fewer than two changes", async () => {
    answering();
    const { wrapper } = await show("/charts/1?fit=work");
    expect(wrapper.find(".fit").exists()).toBe(false);
    expect(wrapper.findAll("figure.chart")).toHaveLength(3);
  });

  it("opens on the current sprint, and lists only sprints that have started", async () => {
    answering();
    const b = structuredClone(board.value!);
    b.current_sprint = 1;
    b.sprints[0]!.state = "active";
    board.value = b;
    const { wrapper } = await show("/charts");
    const select = wrapper.find("select");
    expect((select.element as HTMLSelectElement).value).toBe("1");
    expect(select.findAll("option").map((o) => o.text())).toEqual(["Sprint 1 (current)"]);
  });

  it("says when a sprint hasn't started or doesn't exist", async () => {
    answering();
    let { wrapper } = await show("/charts/2");
    expect(wrapper.text()).toContain("Sprint 2 starts on 2026-11-16.");
    expect(wrapper.find("figure.chart").exists()).toBe(false);
    ({ wrapper } = await show("/charts/7"));
    expect(wrapper.text()).toContain("There's no Sprint 7 in the sprints file.");
    board.value = { ...board.value!, sprints: [{ number: 1, start: "2026-11-20", end: "2026-11-10", goal: "", state: "closed" }] };
    ({ wrapper } = await show("/charts/1"));
    expect(wrapper.text()).toContain("Sprint 1 has no history to show: its dates, 2026-11-20 → 2026-11-10, aren't a range.");
  });

  it("says why it couldn't load the history", async () => {
    answering(() => answer(503, { error: "no history: not a git repository" }));
    const { wrapper } = await show("/charts/1");
    expect(wrapper.text()).toContain("Couldn't load the history. The sprintdown server failed: no history: not a git repository.");
  });

  it("asks for the new URL on a wrong token", async () => {
    answering(() => answer(401, { error: "wrong token" }));
    const { wrapper } = await show("/charts/1");
    expect(wrapper.text()).toContain(NO_TOKEN);
  });

  it("asks again on a new board, with the last ETag", async () => {
    answering();
    const { wrapper } = await show("/charts/1");
    answering(() => answer(304));
    await poll((b) => { b.name = "renamed"; });
    expect(historyCalls()).toHaveLength(2);
    expect(historyCalls()[1]![1]).toEqual({ headers: { "If-None-Match": '"h1"' }, cache: "no-store" });
    expect(wrapper.findAll("figure.chart")).toHaveLength(3);
  });

  it("asks again each minute, as commits can change the history but not the board", async () => {
    answering();
    await show("/charts/1");
    expect(historyCalls()).toHaveLength(1);
    vi.advanceTimersByTime(60 * 1000);
    await flushPromises();
    expect(historyCalls()).toHaveLength(2);
  });
});

describe("sprint report page", () => {
  // Sprint 1: SPD-1 committed and done by ana, SPD-2 committed and carried
  // over to sprint 2, SPD-3 added on the 6th.
  const history = (): History => ({
    head: "h1",
    tickets: [
      historyTicket("SPD-1", [at(1, 9), { title: "One", status: "todo", sprint: "1", points: 2, owner: "ana" }],
        [at(3, 12), { title: "One", status: "done", sprint: "1", points: 2, owner: "ana" }]),
      historyTicket("SPD-2", [at(1, 9), { title: "Two", status: "todo", sprint: "1", points: 3 }],
        [at(14, 9), { title: "Two", status: "todo", sprint: "2", points: 3 }]),
      historyTicket("SPD-3", [at(6, 10), { title: "Three", status: "in-progress", sprint: "1", points: 1 }]),
    ],
  });

  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date", "setInterval", "clearInterval"] });
    vi.setSystemTime(at(15));
    const b = testBoard();
    b.current_sprint = 2;
    b.sprints[0]!.state = "closed";
    b.sprints[1]!.state = "active";
    board.value = b;
    vi.mocked(api).mockImplementation(async (path) =>
      (path === "/api/history" ? answer(200, history(), { ETag: '"h1"' }) : answer(304)));
  });
  afterEach(() => vi.useRealTimers());

  it("has a button that prints the report, headed by its sprint in place of the picker", async () => {
    const print = stubPrint();
    const { wrapper } = await show("/reports/sprint/1");
    expect(wrapper.find("h1.print-only").text()).toBe("Sprint 1 report");
    await wrapper.find(".toolbar .print-button").trigger("click");
    expect(print).toHaveBeenCalledOnce();
  });

  const rows = (w: VueWrapper, section: number) =>
    w.findAll(".report section")[section]!.findAll("tbody tr").map((r) => r.findAll("td").map((td) => td.text()));

  it("reports what the sprint committed to, its scope changes, what it didn't finish, and owners", async () => {
    const { wrapper } = await show("/reports/sprint/1");
    expect(wrapper.find(".report .fields").text()).toBe(
      "Committed2 tickets, 5 points, in the sprint at its start" +
      "Completed of those1 ticket, 2 points" +
      "Completed in all1 ticket, 2 points, with the ones added during the sprint");
    expect(rows(wrapper, 1).map((r) => r.slice(1))).toEqual([["Added", "SPD-3 Three", "1", "Ana"]]);
    expect(rows(wrapper, 2)).toEqual([["SPD-2 Two", "todo", "3", "Sprint 2"], ["SPD-3 Three", "in-progress", "1", "Sprint 1"]]);
    expect(rows(wrapper, 3)).toEqual([["@ana", "2", "1"]]);
  });

  it("shows an owner's name in By owner, with the handle as its tooltip", async () => {
    board.value = { ...board.value!, names: { ana: "Ana Lee" } };
    const { wrapper } = await show("/reports/sprint/1");
    expect(rows(wrapper, 3)).toEqual([["Ana Lee", "2", "1"]]);
    expect(wrapper.findAll(".report section")[3]!.find("tbody td").attributes("title")).toBe("@ana");
  });

  it("links a finished sprint to the ones around it", async () => {
    let { wrapper } = await show("/reports/sprint/1");
    expect(wrapper.findAll(".pager a").map((a) => [a.text(), a.attributes("href")])).toEqual([["Sprint 2 →", "/reports/sprint/2"]]);
    ({ wrapper } = await show("/reports/sprint/2")); // active, so not finished
    expect(wrapper.find(".pager").exists()).toBe(false);
  });

  it("is linked from the board for the sprint it shows", async () => {
    const { wrapper } = await show("/board/1");
    expect(wrapper.find(".report-link").attributes("href")).toBe("/reports/sprint/1");
    expect((await show("/board/backlog")).wrapper.find(".report-link").exists()).toBe(false);
    board.value!.sprints[1]!.state = "planned";
    expect((await show("/board/2")).wrapper.find(".report-link").exists()).toBe(false);
  });

  it("keeps a loaded report when a refresh fails", async () => {
    const { wrapper } = await show("/reports/sprint/1");
    vi.mocked(api).mockImplementation(async (path) =>
      (path === "/api/history" ? answer(500, { error: "disk full" }) : answer(304)));
    vi.advanceTimersByTime(60 * 1000);
    await flushPromises();
    expect(wrapper.find(".report").exists()).toBe(true);
    expect(wrapper.text()).not.toContain("disk full");
  });
});

describe("banners", () => {
  it("lists the problems in the tickets", async () => {
    const { wrapper } = await show("/board");
    expect(wrapper.find("#banners summary").text()).toBe("1 problem in the tickets");
    expect(wrapper.find("#banners li").text()).toBe("tickets/SPD-10.md:7 depends_on: SPD-99 doesn't exist");
  });

  it("says when the server can't be reached, without a retry for a wrong token", async () => {
    offline.value = "Can't reach the sprintdown server.";
    const { wrapper } = await show("/board");
    expect(wrapper.find(".banner.error").text()).toBe("Can't reach the sprintdown server. Retrying…");
    offline.value = NO_TOKEN;
    await flushPromises();
    expect(wrapper.find(".banner.error").text()).toBe(NO_TOKEN);
  });

  it("says when the server can't pull, so the board may be behind", async () => {
    board.value = { ...testBoard(), pull_error: "can't fetch origin: could not read from remote." };
    const { wrapper } = await show("/board");
    expect(wrapper.find("#banners .banner.warn").text()).toBe(
      "Can't pull the latest changes, so the board shows the branch as of the last pull that worked: " +
      "can't fetch origin: could not read from remote. Retrying…");
  });

  describe("commits set aside", () => {
    const local = { remote: "origin/main", branch: "main", other_branch: false };
    const aside = {
      ref: "refs/sprintdown/unpushed/20261109T120000Z-abc1234",
      commits: ["SPD-1: status todo → done", "SPD-2: sprint 1 → 2"],
      get_back: "git cherry-pick origin/main..abc",
      delete: "git update-ref -d abc",
    };

    it("names the ref, its commits and the commands", async () => {
      board.value = { ...testBoard(), local: { ...local, set_aside: [aside] } };
      const { wrapper } = await show("/board");
      const banner = wrapper.find(".banner.set-aside");
      expect(banner.text()).toContain("no longer applied on origin/main");
      expect(banner.text()).toContain(aside.ref);
      expect(banner.findAll("ul ul li").map((li) => li.text())).toEqual(aside.commits);
      expect(banner.findAll("code").map((c) => c.text())).toEqual(expect.arrayContaining([aside.get_back, aside.delete]));
    });

    it("goes away when the ref does", async () => {
      board.value = { ...testBoard(), local: { ...local, set_aside: [aside] } };
      const { wrapper } = await show("/board");
      await poll((b) => { delete b.local!.set_aside; });
      expect(wrapper.find(".banner.set-aside").exists()).toBe(false);
    });

    it("says when a ref's commits are all on the remote, or can't be read", async () => {
      const none = { ...aside, commits: undefined };
      const broken = { ...aside, ref: "refs/sprintdown/unpushed/x", commits: undefined, error: "bad ref" };
      board.value = { ...testBoard(), local: { ...local, set_aside: [none, broken] } };
      const { wrapper } = await show("/board");
      const text = wrapper.find(".banner.set-aside").text();
      expect(text).toContain("origin/main has all its commits now.");
      expect(text).toContain("can't read its commits: bad ref.");
    });

    it("says when the refs can't be read", async () => {
      board.value = { ...testBoard(), local: { ...local, set_aside_error: "git failed" } };
      const { wrapper } = await show("/board");
      expect(wrapper.find("#banners .banner.warn").text()).toBe("Can't tell whether commits were set aside: git failed.");
    });
  });

  it("shows Loading until the first board arrives", async () => {
    board.value = null;
    const { wrapper } = await show("/board");
    expect(wrapper.find("main").text()).toBe("Loading…");
  });
});

describe("epic report page", () => {
  // SPD-1 in filters, done; SPD-2 in filters, waiting on SPD-3, which is in
  // search and open; SPD-4 moved from search to filters.
  const history = (): History => ({
    head: "h1",
    tickets: [
      historyTicket("SPD-1", [at(2, 9), { title: "One", status: "todo", sprint: "1", points: 2, epic: "filters" }],
        [at(3, 9), { title: "One", status: "done", sprint: "1", points: 2, epic: "filters" }]),
      historyTicket("SPD-2", [at(2, 9), { title: "Two", status: "todo", sprint: "2", points: 3, epic: "filters", depends_on: ["SPD-3"] }]),
      historyTicket("SPD-3", [at(2, 9), { title: "Three", status: "in-progress", sprint: "1", points: 1, epic: "search" }]),
      historyTicket("SPD-4", [at(2, 9), { title: "Four", status: "todo", sprint: "backlog", points: 5, epic: "search" }],
        [at(4, 9), { title: "Four", status: "todo", sprint: "backlog", points: 5, epic: "filters" }]),
      historyTicket("SPD-5", [at(2, 9), { title: "Five", status: "todo", sprint: "1" }]),
    ],
  });

  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date", "setInterval", "clearInterval"] });
    vi.setSystemTime(at(5));
    vi.mocked(api).mockImplementation(async (path) =>
      (path === "/api/history" ? answer(200, history(), { ETag: '"h1"' }) : answer(304)));
  });
  afterEach(() => vi.useRealTimers());

  it("has a button that prints the report, for every epic and for one", async () => {
    const print = stubPrint();
    const { wrapper, router } = await show("/reports/epic");
    expect(wrapper.find("h1.print-only").text()).toBe("Epic report");
    await wrapper.find(".toolbar .print-button").trigger("click");
    expect(print).toHaveBeenCalledOnce();
    await router.push("/reports/epic/filters");
    await flushPromises();
    expect(wrapper.find("h1.print-only").text()).toBe("Epic report: filters");
    expect(wrapper.find(".toolbar .print-button").exists()).toBe(true);
    await router.push("/reports/epic/nothing");
    await flushPromises();
    expect(wrapper.find(".toolbar .print-button").exists()).toBe(false);
  });

  const rows = (w: VueWrapper, sel: string) =>
    w.findAll(sel + " tbody tr").map((r) => r.findAll("td").map((td) => td.text()));

  it("lists every epic with its tickets, points and sprints", async () => {
    const { wrapper } = await show("/reports/epic");
    expect(rows(wrapper, "table.epics")).toEqual([
      ["filters", "", "1 of 3", "2 of 10", "Sprint 1, Sprint 2, Backlog"],
      ["search", "", "0 of 1", "0 of 1", "Sprint 1"],
      ["No epic", "", "0 of 1", "0 of 0", "Sprint 1"],
    ]);
    expect(wrapper.find("table.epics a").attributes("href")).toBe("/reports/epic/filters");
  });

  describe("with epic tickets", () => {
    const withEpics = (): History => {
      const h = history();
      h.tickets.push(
        historyTicket("SPD-20", [at(2, 9), { title: "filters", status: "done", sprint: "backlog", type: "epic", points: 13 }]),
        historyTicket("SPD-21", [at(2, 9), { title: "billing", status: "todo", sprint: "1", type: "epic" }]),
      );
      return h;
    };

    beforeEach(() => {
      vi.mocked(api).mockImplementation(async (path) =>
        (path === "/api/history" ? answer(200, withEpics(), { ETag: '"h1"' }) : answer(304)));
    });

    it("lists each one by title with its status, linked to its ticket, even with no tickets", async () => {
      const { wrapper } = await show("/reports/epic");
      expect(rows(wrapper, "table.epics")).toEqual([
        ["billing", "SPD-21todo", "0 of 0", "0 of 0", "—"],
        ["filters", "SPD-20done", "1 of 3", "2 of 10", "Sprint 1, Sprint 2, Backlog"],
        ["search", "", "0 of 1", "0 of 1", "Sprint 1"],
        ["No epic", "", "0 of 1", "0 of 0", "Sprint 1"],
      ]);
      expect(wrapper.find("td.epic-ticket a").attributes("href")).toBe("/ticket/SPD-21");
    });

    it("opens one with no tickets, and links to its ticket", async () => {
      const { wrapper } = await show("/reports/epic/billing");
      expect(wrapper.find(".epic-ticket a").attributes("href")).toBe("/ticket/SPD-21");
      expect(wrapper.text()).toContain("No open tickets that can start.");
    });
  });

  it("shows an epic's burn-up, open tickets and blocked ones", async () => {
    const { wrapper } = await show("/reports/epic/filters");
    expect(wrapper.find(".sprint-info").text()).toContain("1 of 3 tickets · 2 of 10 points done");
    expect(wrapper.find("svg[aria-label='Burn-up of the epic filters']").exists()).toBe(true);
    expect(rows(wrapper, ".report .open")).toEqual([["SPD-4 Four", "todo", "Backlog", "5"]]);
    expect(rows(wrapper, ".report .blocked")).toEqual([["SPD-2 Two", "todo", "Sprint 2", "3", "SPD-3"]]);
    expect(wrapper.find(".report .blocked p").text()).toBe("Open tickets that depend on something that isn't done or cancelled, 3 points.");
  });

  it("says so for an epic no ticket is in", async () => {
    const { wrapper } = await show("/reports/epic/nothing");
    expect(wrapper.text()).toContain("No ticket has been in the epic nothing.");
  });

  it("shows the burn-up of an epic every ticket has left", async () => {
    vi.mocked(api).mockImplementation(async (path) => {
      if (path !== "/api/history") return answer(304);
      const h = history();
      h.tickets[2] = historyTicket("SPD-3",
        [at(2, 9), { title: "Three", status: "in-progress", sprint: "1", points: 1, epic: "search" }],
        [at(4, 10), { title: "Three", status: "in-progress", sprint: "1", points: 1, epic: "filters" }]);
      return answer(200, h, { ETag: '"h2"' });
    });
    const { wrapper } = await show("/reports/epic/search");
    expect(wrapper.find("svg[aria-label='Burn-up of the epic search']").exists()).toBe(true);
    expect(wrapper.find(".sprint-info").text()).toContain("0 of 0 tickets · 0 of 0 points done");
    expect(wrapper.find(".report .open p").text()).toBe("No open tickets that can start.");
  });
});

describe("the ticket page's tabs", () => {
  const entry = { commit: "a1", time: new Date().toISOString(), author: "Ana", kind: "created" as const, changes: [], fields: {} };
  const panel = (wrapper: VueWrapper, name: string) => wrapper.find<HTMLElement>("#ticket-panel-" + name);
  const open = (wrapper: VueWrapper) => wrapper.findAll<HTMLElement>('[role="tabpanel"]')
    .filter((p) => p.element.style.display !== "none").map((p) => p.attributes("id"));
  const tabButton = (wrapper: VueWrapper, name: string) => wrapper.find("#ticket-tab-" + name);
  async function page(path = "/ticket/SPD-1") {
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({ id: "SPD-1", history: [entry] })));
    return show(path);
  }

  it("has the body first, open, then the history", async () => {
    const { wrapper, router } = await page();
    expect(wrapper.findAll('[role="tab"]').map((t) => t.text())).toEqual(["Body", "History (1)"]);
    expect(wrapper.findAll('[role="tabpanel"]').map((p) => p.attributes("id"))).toEqual(["ticket-panel-body", "ticket-panel-history"]);
    expect(open(wrapper)).toEqual(["ticket-panel-body"]);
    expect(tabButton(wrapper, "body").attributes("aria-selected")).toBe("true");
    expect(tabButton(wrapper, "history").attributes("aria-selected")).toBe("false");
    expect(tabButton(wrapper, "history").attributes("aria-controls")).toBe("ticket-panel-history");
    expect(panel(wrapper, "history").attributes("aria-labelledby")).toBe("ticket-tab-history");
    expect(router.currentRoute.value.query).toEqual({});
  });

  it("keeps the tab in the URL, with no fetch and no new history entry", async () => {
    const { wrapper, router } = await page();
    const calls = vi.mocked(api).mock.calls.length;
    const replace = vi.spyOn(router, "replace");
    await tabButton(wrapper, "history").trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/ticket/SPD-1?tab=history");
    expect(replace).toHaveBeenCalled();
    expect(open(wrapper)).toEqual(["ticket-panel-history"]);
    expect(tabButton(wrapper, "history").attributes("aria-selected")).toBe("true");
    expect(vi.mocked(api).mock.calls.length).toBe(calls);

    await tabButton(wrapper, "body").trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/ticket/SPD-1");
    expect(open(wrapper)).toEqual(["ticket-panel-body"]);
  });

  it("opens the tab a reload or a shared link names", async () => {
    const { wrapper } = await page("/ticket/SPD-1?tab=history");
    expect(open(wrapper)).toEqual(["ticket-panel-history"]);
    expect(wrapper.find(".history").text()).toContain("Created by Ana");
  });

  it("opens the body for a tab it doesn't know", async () => {
    const { wrapper } = await page("/ticket/SPD-1?tab=nope");
    expect(open(wrapper)).toEqual(["ticket-panel-body"]);
  });

  it("says when the history is empty, or can't be read, with no count", async () => {
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({ id: "SPD-1", history: [] })));
    const { wrapper } = await show("/ticket/SPD-1?tab=history");
    expect(tabButton(wrapper, "history").text()).toBe("History");
    expect(panel(wrapper, "history").text()).toBe("Not committed yet.");
  });

  it("moves between tabs with the keyboard, with only the open tab in the Tab order", async () => {
    const { wrapper, router } = await page();
    expect(tabButton(wrapper, "body").attributes("tabindex")).toBe("0");
    expect(tabButton(wrapper, "history").attributes("tabindex")).toBe("-1");
    for (const [key, query] of [["ArrowRight", "history"], ["ArrowRight", undefined], ["ArrowLeft", "history"], ["Home", undefined], ["End", "history"]] as const) {
      await tabButton(wrapper, router.currentRoute.value.query.tab === "history" ? "history" : "body").trigger("keydown", { key });
      await flushPromises();
      expect(router.currentRoute.value.query.tab, key).toBe(query);
    }
    expect(tabButton(wrapper, "history").attributes("tabindex")).toBe("0");
    expect(tabButton(wrapper, "body").attributes("tabindex")).toBe("-1");
  });

  it("doesn't lose a body being edited on the way to another tab", async () => {
    const { wrapper } = await page();
    await wrapper.find('button[aria-label="Edit body"]').trigger("click");
    await wrapper.find('textarea[aria-label="body"]').setValue("Still typing");
    await tabButton(wrapper, "history").trigger("click");
    await flushPromises();
    await tabButton(wrapper, "body").trigger("click");
    await flushPromises();
    expect(wrapper.find<HTMLTextAreaElement>('textarea[aria-label="body"]').element.value).toBe("Still typing");
  });

  it("keeps the edit button above a long body, in reach without scrolling", async () => {
    const { wrapper } = await page();
    const editor = wrapper.find("#ticket-panel-body .body-editor");
    expect(editor.element.firstElementChild?.getAttribute("aria-label")).toBe("Edit body");
  });
});

describe("links to a part of a ticket", () => {
  const html = '<h2 id="user-content-decision">Decision</h2><p>Some text, <strong>bold</strong> in it.</p>' +
    '<p id="user-content-ana-lee-2026-05-29"><strong>Ana Lee, 2026-05-29</strong></p>' +
    '<h2 id="user-content-revisão">Revisão</h2>';
  // scrolled are the parts scrolled into view, by id, in order.
  let scrolled: string[];
  let toTop: ReturnType<typeof vi.fn>;
  beforeEach(() => {
    scrolled = [];
    vi.spyOn(Element.prototype, "scrollIntoView").mockImplementation(function (this: Element) { scrolled.push(this.id); });
    toTop = vi.fn();
    vi.spyOn(window, "scrollTo").mockImplementation(toTop as never);
  });
  afterEach(() => vi.restoreAllMocks());

  async function page(path: string) {
    vi.mocked(api).mockImplementation(async () => answer(200, ticketPage({ id: "SPD-1", body_html: html })));
    return show(path);
  }
  const part = (wrapper: VueWrapper, name: string) => wrapper.find<HTMLElement>(`[id="user-content-${name}"]`);
  const mark = (wrapper: VueWrapper, name: string) => wrapper.find<HTMLAnchorElement>(`[id="user-content-${name}"] + .part-link`);
  const missing = (wrapper: VueWrapper) => wrapper.find(".missing-part");

  it("ends each heading and bold-only paragraph with a link to it", async () => {
    const { wrapper } = await page("/ticket/SPD-1");
    expect(wrapper.findAll(".markdown .part-link").map((a) => a.attributes("href"))).toEqual([
      "#/ticket/SPD-1#decision", "#/ticket/SPD-1#ana-lee-2026-05-29", "#/ticket/SPD-1#revisão",
    ]);
    expect(mark(wrapper, "decision").attributes("aria-label")).toBe("Link to Decision");
    expect(scrolled).toEqual([]);
    expect(missing(wrapper).exists()).toBe(false);
  });

  it("opens a link at its part once the body has loaded, and marks it", async () => {
    const reply = deferred<Response>();
    vi.mocked(api).mockReturnValue(reply.promise);
    const { wrapper } = await show("/ticket/SPD-1#ana-lee-2026-05-29");
    expect(scrolled).toEqual([]);
    reply.resolve(answer(200, ticketPage({ id: "SPD-1", body_html: html })));
    await flushPromises();
    expect(scrolled).toEqual(["user-content-ana-lee-2026-05-29"]);
    expect(part(wrapper, "ana-lee-2026-05-29").classes()).toContain("part-shown");
    expect(missing(wrapper).exists()).toBe(false);
  });

  it("opens a link with letters such as ã, as a new tab sends it too", async () => {
    let { wrapper } = await page("/ticket/SPD-1#revisão");
    expect(scrolled).toEqual(["user-content-revisão"]);
    wrapper.unmount();
    scrolled = [];
    ({ wrapper } = await page("/ticket/SPD-1#revis%C3%A3o"));
    expect(scrolled).toEqual(["user-content-revisão"]);
    expect(missing(wrapper).exists()).toBe(false);
  });

  it("puts a mark's link in the address bar when it's clicked, and scrolls there", async () => {
    const { wrapper, router } = await page("/ticket/SPD-1");
    const push = vi.spyOn(router, "push");
    await mark(wrapper, "decision").trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/ticket/SPD-1#decision");
    expect(scrolled).toEqual(["user-content-decision"]);
    // Clicked again, it scrolls there again, with no new entry in the history.
    await mark(wrapper, "decision").trigger("click");
    await flushPromises();
    expect(scrolled).toEqual(["user-content-decision", "user-content-decision"]);
    expect(push).toHaveBeenCalledTimes(1);
  });

  it("leaves a click with Ctrl to the browser, which opens the link in a new tab", async () => {
    const { wrapper, router } = await page("/ticket/SPD-1");
    await mark(wrapper, "decision").trigger("click", { ctrlKey: true });
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/ticket/SPD-1");
    expect(scrolled).toEqual([]);
  });

  it("goes back to the part the back button leads to", async () => {
    const { wrapper, router } = await page("/ticket/SPD-1#decision");
    await mark(wrapper, "revisão").trigger("click");
    await flushPromises();
    router.back();
    await flushPromises();
    expect(router.currentRoute.value.hash).toBe("#decision");
    expect(scrolled).toEqual(["user-content-decision", "user-content-revisão", "user-content-decision"]);
  });

  it("doesn't scroll again when the body is drawn again", async () => {
    const { wrapper } = await page("/ticket/SPD-1#decision");
    vi.mocked(api).mockImplementation(async () => answer(200, ticketPage({ id: "SPD-1", body_html: html + "<p>More</p>" })));
    await poll((b) => { b.tickets[1]!.body = "Changed"; });
    expect(wrapper.find(".markdown").text()).toContain("More");
    expect(wrapper.findAll(".markdown .part-link")).toHaveLength(3);
    expect(scrolled).toEqual(["user-content-decision"]);
  });

  it("opens a link to a part that isn't there now at the top, and says so", async () => {
    const { wrapper, router } = await page("/ticket/SPD-1#old-heading");
    expect(scrolled).toEqual([]);
    expect(toTop).toHaveBeenCalledWith(0, 0);
    expect(missing(wrapper).text()).toContain(
      "The link leads to #old-heading, which isn't in this ticket now: its heading may have been renamed, or its comment removed.");
    expect(wrapper.findAll(".part-shown")).toHaveLength(0);

    // A link to a part that's there takes the notice away.
    await router.push("/ticket/SPD-1#decision");
    await flushPromises();
    expect(missing(wrapper).exists()).toBe(false);
    expect(scrolled).toEqual(["user-content-decision"]);

    // And it can be dismissed.
    await router.push("/ticket/SPD-1#gone");
    await flushPromises();
    await missing(wrapper).find("button").trigger("click");
    expect(missing(wrapper).exists()).toBe(false);
  });

  it("finds no part among the page's own ids", async () => {
    const { wrapper } = await page("/ticket/SPD-1#ticket-panel-body");
    expect(scrolled).toEqual([]);
    expect(missing(wrapper).text()).toContain("#ticket-panel-body");
  });

  it("puts each mark beside its part, not in it, so a heading's name and text are its own", async () => {
    const { wrapper } = await page("/ticket/SPD-1");
    expect(part(wrapper, "decision").text()).toBe("Decision");
    expect(part(wrapper, "decision").find(".part-link").exists()).toBe(false);
    expect(mark(wrapper, "decision").element.parentElement!.className).toBe("part");
  });

  it("hides a mark from the pointer until its part is hovered, and shows it faintly with no hover", async () => {
    const sheet = document.createElement("style");
    sheet.textContent = styles;
    document.head.append(sheet);
    try {
      vi.mocked(api).mockImplementation(async () => answer(200, ticketPage({ id: "SPD-1", body_html: html })));
      const { wrapper } = await show("/ticket/SPD-1", document.body);
      const style = getComputedStyle(mark(wrapper, "decision").element);
      expect([style.opacity, style.pointerEvents]).toEqual(["0", "none"]);
      // The test DOM has no :hover, nor a screen with no hover, so these read
      // as written; a browser check is what shows them working.
      expect(styles).toContain(".markdown .part:hover > .part-link, .markdown .part-link:focus-visible { opacity: 1; pointer-events: auto; }");
      expect(styles).toContain("@media (hover: none) { .markdown .part-link { opacity: 0.45; pointer-events: auto; } }");
    } finally {
      sheet.remove();
    }
  });

  it("keeps the part in the address when the tab changes, and doesn't scroll", async () => {
    const { wrapper, router } = await page("/ticket/SPD-1#decision");
    await wrapper.find("#ticket-tab-history").trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/ticket/SPD-1?tab=history#decision");
    await wrapper.find("#ticket-tab-body").trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/ticket/SPD-1#decision");
    expect(scrolled).toEqual(["user-content-decision"]);
  });

  it("opens a link with the History tab open at its part once the Body tab is open", async () => {
    const { wrapper } = await page("/ticket/SPD-1?tab=history#decision");
    expect(scrolled).toEqual([]);
    expect(missing(wrapper).exists()).toBe(false);
    await wrapper.find("#ticket-tab-body").trigger("click");
    await flushPromises();
    expect(scrolled).toEqual(["user-content-decision"]);
    expect(part(wrapper, "decision").classes()).toContain("part-shown");
  });

  it("scrolls to the part once the Body tab a link opens is shown", async () => {
    // shown says, for each scroll, whether the body was shown then.
    const shown: boolean[] = [];
    vi.mocked(Element.prototype.scrollIntoView).mockImplementation(function (this: Element) {
      scrolled.push(this.id);
      shown.push(this.closest<HTMLElement>("#ticket-panel-body")!.style.display !== "none");
    });
    const { router } = await page("/ticket/SPD-1?tab=history");
    await router.push("/ticket/SPD-1#decision");
    await flushPromises();
    expect(scrolled).toEqual(["user-content-decision"]);
    expect(shown).toEqual([true]);
  });

  it("keeps the part in view while an image above it loads", async () => {
    // The test DOM has every image complete at once; a browser's is still loading.
    vi.spyOn(HTMLImageElement.prototype, "complete", "get").mockReturnValue(false);
    const withImage = '<p><img src="shot.png" alt="shot"></p>' + html;
    vi.mocked(api).mockImplementation(async () => answer(200, ticketPage({ id: "SPD-1", body_html: withImage })));
    const { wrapper } = await show("/ticket/SPD-1#decision");
    expect(scrolled).toEqual(["user-content-decision"]);
    wrapper.find("img").element.dispatchEvent(new Event("load"));
    expect(scrolled).toEqual(["user-content-decision", "user-content-decision"]);
  });

  it("opens a part from a link to it in the body, as a git host does", async () => {
    const withLink = html + '<p>See <a href="#decision">the decision</a>.</p>';
    vi.mocked(api).mockImplementation(async () => answer(200, ticketPage({ id: "SPD-1", body_html: withLink })));
    const { wrapper, router } = await show("/ticket/SPD-1");
    const link = wrapper.find('.markdown p a[href*="decision"]');
    expect(link.attributes("href")).toBe("#/ticket/SPD-1#decision");
    await link.trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/ticket/SPD-1#decision");
    expect(scrolled).toEqual(["user-content-decision"]);
  });

  it("takes the notice away when a poll brings the part back, and doesn't scroll", async () => {
    const renamed = html.replace('"user-content-decision">Decision<', '"user-content-decisions">Decisions<');
    vi.mocked(api).mockImplementation(async () => answer(200, ticketPage({ id: "SPD-1", body_html: renamed })));
    const { wrapper } = await show("/ticket/SPD-1#decision");
    expect(missing(wrapper).exists()).toBe(true);
    vi.mocked(api).mockImplementation(async () => answer(200, ticketPage({ id: "SPD-1", body_html: html })));
    await poll((b) => { b.tickets[1]!.body = "Changed"; });
    expect(part(wrapper, "decision").exists()).toBe(true);
    expect(missing(wrapper).exists()).toBe(false);
    expect(scrolled).toEqual([]);
  });

  it("takes the notice away when the link changes while the body is being edited", async () => {
    const { wrapper, router } = await page("/ticket/SPD-1#gone");
    expect(missing(wrapper).exists()).toBe(true);
    await wrapper.find('button[aria-label="Edit body"]').trigger("click");
    await flushPromises();
    expect(wrapper.find(".markdown").exists()).toBe(false);
    await router.push("/ticket/SPD-1#decision");
    await flushPromises();
    expect(missing(wrapper).exists()).toBe(false);
  });
});

// The rules are in the stylesheet, so these ask a real one what they do.
// stubPrint stands in for the browser's print, which the test DOM doesn't have.
function stubPrint() {
  const print = vi.fn();
  Object.defineProperty(window, "print", { value: print, configurable: true, writable: true });
  return print;
}

describe("printing the ticket page", () => {
  it("has a button that opens the browser's print, which saves a PDF too", async () => {
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({ id: "SPD-1" })));
    const print = stubPrint();
    const { wrapper } = await show("/ticket/SPD-1");
    const button = wrapper.find(".ticket-top .print-button");
    expect(button.text()).toBe("Print or save as PDF");
    await button.trigger("click");
    expect(print).toHaveBeenCalledOnce();
  });

  it("prints the status as text, where the page has its dropdown", async () => {
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({ id: "SPD-1", status: "todo" })));
    const { wrapper } = await show("/ticket/SPD-1");
    const status = wrapper.find(".fields .field-editor");
    expect(status.find("select").exists()).toBe(true);
    expect(status.find(".print-only").text()).toBe("todo");
  });

  // The test DOM doesn't apply @media print, so these read the rules as
  // written; printing in a browser is what shows them working.
  it("leaves out what's for working on the page, and keeps the body with the History tab open", () => {
    const print = styles.slice(styles.indexOf("@media print"));
    for (const what of ["header", "#banners", ".print-button", ".ticket-tabs", "#ticket-panel-history", ".field-editor select",
      ".field-editor .edit", ".body-editor > .edit", ".toolbar select", ".toolbar .pager"]) {
      expect(print.slice(0, print.indexOf("{ display: none !important; }")), what).toContain(what);
    }
    expect(print).toContain("#ticket-panel-body { display: block !important; }");
  });
});

describe("the ticket page's buttons", () => {
  let sheet: HTMLStyleElement;
  beforeEach(() => {
    sheet = document.createElement("style");
    sheet.textContent = styles;
    document.head.append(sheet);
  });
  afterEach(() => sheet.remove());

  const opacity = (el: Element) => getComputedStyle(el).opacity;

  // The test DOM has no :hover or :focus-within, so these read as written; a
  // browser check is what shows them working.
  const shows = (what: string) => {
    for (const on of [":hover", ":focus-within"]) expect(styles).toContain(".field-editor" + on + " " + what);
  };

  it("hide each field's button, for the pointer or the focus to show", async () => {
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({ id: "SPD-1" })));
    const { wrapper } = await show("/ticket/SPD-1", document.body);
    const buttons = wrapper.findAll<HTMLButtonElement>("button.edit");
    expect(buttons.map((b) => b.attributes("aria-label"))).toEqual(
      ["Edit title", "Edit owner", "Edit points", "Edit epic", "Edit depends_on", "Edit body"]);
    for (const b of buttons) {
      expect(opacity(b.element), b.attributes("aria-label")).toBe("0");
      expect(b.attributes("tabindex"), "a button stays in the Tab order").toBeUndefined();
      expect(b.element.hidden).toBe(false);
    }
    shows(".edit");
    for (const on of [":hover", ":focus-within"]) expect(styles).toContain(".body-editor" + on + " > .edit");
    expect(styles, "the field's label counts as the field").toContain(".fields dt:hover + dd .edit");
  });

  it("get the focus back when an edit ends, so the keyboard keeps its place", async () => {
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({ id: "SPD-1" })));
    vi.mocked(post).mockResolvedValue(answer(200, { pushed: true, commit: "abc" }));
    const { wrapper } = await show("/ticket/SPD-1", document.body);
    const focused = () => document.activeElement?.getAttribute("aria-label");

    await wrapper.find('button[aria-label="Edit points"]').trigger("click");
    await flushPromises();
    expect(focused()).toBe("points");
    await wrapper.find('input[aria-label="points"]').trigger("keydown", { key: "Escape" });
    await flushPromises();
    expect(focused(), "after Escape").toBe("Edit points");

    await wrapper.find('button[aria-label="Edit owner"]').trigger("click");
    await flushPromises();
    await wrapper.find('input[aria-label="owner"]').setValue("someone-new");
    await wrapper.find(".field-edit").trigger("submit");
    await flushPromises();
    expect(post).toHaveBeenCalled();
    expect(focused(), "after saving").toBe("Edit owner");

    await wrapper.find('button[aria-label="Edit body"]').trigger("click");
    await flushPromises();
    await wrapper.findAll(".body-actions button")[1]!.trigger("click");
    await flushPromises();
    expect(focused(), "after cancelling the body").toBe("Edit body");
  });

  it("treat \"can't edit\" the same way, and it can be reached by keyboard", async () => {
    vi.mocked(api).mockImplementation(async (path: string) => path === "/api/board" ? answer(304)
      : answer(200, ticketPage({ ...board.value!.tickets[1]!, local: { remote: null } })));
    const { wrapper } = await show("/ticket/SPD-1", document.body);
    const locked = wrapper.findAll<HTMLElement>(".edit-locked");
    expect(locked).toHaveLength(6);
    for (const l of locked) {
      expect(opacity(l.element)).toBe("0");
      expect(l.attributes("tabindex")).toBe("0");
    }
    shows(".edit-locked");
  });

  it("always show where there's nothing to hover with, as on a touch screen", () => {
    expect(styles).toMatch(/@media \(hover: hover\) \{\s*\.field-editor \.edit,[^{]*\{ opacity: 0; \}/);
    const outside = styles.replace(/@media \(hover: hover\) \{[\s\S]*?\n\}/, "");
    expect(outside).not.toMatch(/\.edit[^{}]*\{[^}]*opacity: 0/);
  });
});

describe("editing a ticket", () => {
  // edit opens the editor for label on the ticket page, types text and saves.
  async function edit(wrapper: VueWrapper, label: string, text: string) {
    await wrapper.find(`button[aria-label="Edit ${label}"]`).trigger("click");
    await wrapper.find(`input[aria-label="${label}"]`).setValue(text);
    await wrapper.find(".field-edit").trigger("submit");
    await flushPromises();
  }

  beforeEach(() => {
    vi.mocked(api).mockImplementation(async (path: string) =>
      path === "/api/board" ? answer(304) : answer(200, ticketPage({ ...board.value!.tickets[1]! })));
  });

  it("sends each field with the value the page showed", async () => {
    vi.mocked(post).mockImplementation(async () => answer(200, { pushed: true }));
    const { wrapper } = await show("/ticket/SPD-1");
    await edit(wrapper, "title", "  Fix: the crash ");
    await edit(wrapper, "owner", "");
    await edit(wrapper, "points", "3.5");
    await edit(wrapper, "epic", "reports");
    await edit(wrapper, "depends_on", "SPD-2, SPD-3 SPD-4");
    expect(vi.mocked(post).mock.calls).toEqual([
      ["/api/tickets/SPD-1/edit", { field: "title", from: "Ticket SPD-1", to: "Fix: the crash" }],
      ["/api/tickets/SPD-1/edit", { field: "owner", from: "ana", to: null }],
      ["/api/tickets/SPD-1/edit", { field: "points", from: 2, to: 3.5 }],
      ["/api/tickets/SPD-1/edit", { field: "epic", from: "filters", to: "reports" }],
      ["/api/tickets/SPD-1/edit", { field: "depends_on", from: ["SPD-2"], to: ["SPD-2", "SPD-3", "SPD-4"] }],
    ]);
    expect(wrapper.find(".field-edit").exists()).toBe(false);
  });

  it("shows the ticket the answer brings, and closes the box", async () => {
    vi.mocked(post).mockResolvedValue(answer(200, { pushed: true, ticket: { ...board.value!.tickets[1]!, title: "Renamed" } }));
    const { wrapper } = await show("/ticket/SPD-1");
    await edit(wrapper, "title", "Renamed");
    expect(board.value!.tickets[1]!.title).toBe("Renamed");
    expect(wrapper.find(".field-edit").exists()).toBe(false);
    expect(wrapper.find(".field-notice").exists()).toBe(false);
  });

  it("keeps the box open and says why when the edit fails", async () => {
    vi.mocked(post).mockResolvedValue(answer(422, {
      error: "SPD-1: the edit would break the ticket",
      problems: [{ path: "tickets/SPD-1.md", line: 7, msg: "depends_on: SPD-99 doesn't exist" }],
    }));
    const { wrapper } = await show("/ticket/SPD-1");
    await edit(wrapper, "depends_on", "SPD-99");
    expect(wrapper.find(".field-edit").exists()).toBe(true);
    expect(wrapper.find(".field-notice.error").text())
      .toBe("Couldn't save the depends_on: SPD-1: the edit would break the ticket: depends_on: SPD-99 doesn't exist.");
  });

  it("says when the points aren't a number, without asking the server", async () => {
    const { wrapper } = await show("/ticket/SPD-1");
    await edit(wrapper, "points", "three");
    expect(post).not.toHaveBeenCalled();
    expect(wrapper.find(".field-notice.error").text()).toBe('Points must be a number, not "three".');
  });

  it("sends nothing when the value is the same", async () => {
    const { wrapper } = await show("/ticket/SPD-1");
    await edit(wrapper, "depends_on", " SPD-2 ");
    expect(post).not.toHaveBeenCalled();
    expect(wrapper.find(".field-edit").exists()).toBe(false);
  });

  it("starts an edit right after another from the value just saved", async () => {
    vi.mocked(post).mockResolvedValue(answer(200, { pushed: true, ticket: { ...board.value!.tickets[1]!, owner: "bob" } }));
    const { wrapper } = await show("/ticket/SPD-1");
    await edit(wrapper, "owner", "bob");
    await wrapper.find('button[aria-label="Edit owner"]').trigger("click");
    expect((wrapper.find('input[aria-label="owner"]').element as HTMLInputElement).value).toBe("bob");
    await wrapper.find('input[aria-label="owner"]').setValue("cy");
    await wrapper.find(".field-edit").trigger("submit");
    await flushPromises();
    expect(vi.mocked(post).mock.calls[1]).toEqual(["/api/tickets/SPD-1/edit", { field: "owner", from: "bob", to: "cy" }]);
  });

  it("puts the box back on Escape", async () => {
    const { wrapper } = await show("/ticket/SPD-1");
    await wrapper.find('button[aria-label="Edit owner"]').trigger("click");
    await wrapper.find('input[aria-label="owner"]').setValue("someone");
    await wrapper.find(".field-edit").trigger("keydown", { key: "Escape" });
    expect(wrapper.find(".field-edit").exists()).toBe(false);
    expect(post).not.toHaveBeenCalled();
  });

  it("can't edit a ticket changed in the clone and not pushed", async () => {
    vi.mocked(api).mockImplementation(async (path: string) => path === "/api/board" ? answer(304)
      : answer(200, ticketPage({ ...board.value!.tickets[1]!, local: { remote: null } })));
    const { wrapper } = await show("/ticket/SPD-1");
    expect(wrapper.find("button.edit").exists()).toBe(false);
    expect(wrapper.findAll(".edit-locked")).toHaveLength(6);
  });
});

describe("the owner box's suggestions", () => {
  const box = (w: VueWrapper) => w.find('input[aria-label="owner"]');
  const options = (w: VueWrapper) => w.findAll("#owner-suggestions [role=option]");
  const offered = (w: VueWrapper) => options(w).map((o) => o.find(".suggest-value").text());
  // listed is what the list shows, none while it's closed.
  const listed = (w: VueWrapper) => (box(w).attributes("aria-expanded") === "true" ? offered(w) : []);
  const option = (w: VueWrapper, handle: string) => options(w).find((o) => o.find(".suggest-value").text() === handle)!;
  const hint = (w: VueWrapper) => w.find(".field-hint");
  const asked = () => vi.mocked(api).mock.calls.filter(([path]) => path === "/api/collaborators").length;
  const press = async (w: VueWrapper, key: string) => {
    const e = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true });
    box(w).element.dispatchEvent(e);
    await flushPromises();
    return e.defaultPrevented;
  };
  // open shows the ticket page with collaborators answering as given, and opens
  // the owner box of a ticket that has owner, in the document so the box takes
  // the focus.
  const open = async (collaborators: () => Promise<Response>, names?: Record<string, string>, owner = "bob") => {
    board.value = boardWith("SPD-1", { owner });
    board.value.people = ["ana", "bob"];
    if (names) board.value.names = names;
    board.value.problems = []; // the test board's own, so only a new banner would show
    const b = board.value;
    vi.mocked(api).mockImplementation(async (path: string) =>
      path === "/api/collaborators" ? collaborators()
        : path === "/api/board" ? answer(200, b)
          : answer(200, ticketPage({ id: "SPD-1", owner })));
    const { wrapper } = await show("/ticket/SPD-1", document.body);
    await wrapper.find('button[aria-label="Edit owner"]').trigger("click");
    await flushPromises();
    return wrapper;
  };

  it("offers the tickets' owners, the people and the collaborators, in that order", async () => {
    const wrapper = await open(async () => answer(200, { collaborators: ["cy", "ana"] }));
    expect(box(wrapper).attributes("aria-controls")).toBe("owner-suggestions");
    expect(offered(wrapper)).toEqual(["bo", "bob", "ana", "cy"]);
  });

  it("lists every handle when it opens, with the owner marked and its text selected", async () => {
    const wrapper = await open(async () => answer(200, { collaborators: ["cy"] }));
    expect(listed(wrapper)).toEqual(["bo", "bob", "ana", "cy"]);
    expect(options(wrapper).filter((o) => o.classes("current")).map((o) => o.find(".suggest-value").text())).toEqual(["bob"]);
    expect(option(wrapper, "bob").find(".suggest-current").text()).toBe("current");
    const input = box(wrapper).element as HTMLInputElement;
    expect(document.activeElement).toBe(input);
    expect([input.value, input.selectionStart, input.selectionEnd]).toEqual(["bob", 0, 3]);
  });

  it("opens empty on a ticket with no owner, with the same list and none marked", async () => {
    const wrapper = await open(async () => answer(200, { collaborators: ["cy"] }), undefined, "");
    expect((box(wrapper).element as HTMLInputElement).value).toBe("");
    expect(listed(wrapper)).toEqual(["bo", "ana", "bob", "cy"]); // bob owns no ticket now, so comes with the people
    expect(wrapper.findAll("#owner-suggestions .current")).toHaveLength(0);
  });

  it("filters once the text changes, by handle or name, in any case, and shows them all again when cleared", async () => {
    const wrapper = await open(async () => answer(200, { collaborators: ["cy"] }), { ana: "Ana Lee", cy: "Cy Ode" });
    await box(wrapper).setValue("LEE");
    expect(listed(wrapper)).toEqual(["ana"]);
    await box(wrapper).setValue(" Bo");
    expect(listed(wrapper)).toEqual(["bo", "bob"]);
    await box(wrapper).setValue("");
    expect(listed(wrapper)).toEqual(["bo", "bob", "ana", "cy"]);
    await box(wrapper).setValue("zed");
    expect(listed(wrapper)).toEqual([]);
    expect(box(wrapper).attributes("aria-expanded")).toBe("false");
  });

  it("labels a handle with its name, and a click on it puts the handle in the box and saves that", async () => {
    const wrapper = await open(async () => answer(200, { collaborators: ["cy"] }), { ana: "Ana Lee", cy: "Cy Ode" });
    const shown = options(wrapper).map((o) => [o.find(".suggest-value").text(), o.find(".suggest-label").exists() ? o.find(".suggest-label").text() : undefined]);
    expect(shown).toEqual([["bo", undefined], ["bob", undefined], ["ana", "Ana Lee"], ["cy", "Cy Ode"]]);
    vi.mocked(post).mockResolvedValue(answer(200, { commit: "abc", pushed: true, ticket: ticket({ id: "SPD-1", owner: "ana" }) }));
    await box(wrapper).setValue("lee");
    await option(wrapper, "ana").trigger("click");
    expect((box(wrapper).element as HTMLInputElement).value).toBe("ana");
    expect(listed(wrapper)).toEqual([]);
    expect(wrapper.find("form.field-edit").exists()).toBe(true);
    expect(hint(wrapper).exists()).toBe(false);
    await wrapper.find("form.field-edit").trigger("submit");
    await flushPromises();
    expect(vi.mocked(post).mock.calls[0]![1]).toMatchObject({ to: "ana" });
  });

  it("Down and Up reach a handle, and Enter puts it in the box and closes the list", async () => {
    const wrapper = await open(async () => answer(200, { collaborators: ["cy"] }));
    const on = () => wrapper.find("#owner-suggestions .active .suggest-value").text();
    expect(await press(wrapper, "ArrowDown")).toBe(true);
    expect(on()).toBe("bo");
    await press(wrapper, "ArrowDown");
    await press(wrapper, "ArrowDown");
    expect(on()).toBe("ana");
    await press(wrapper, "ArrowUp");
    expect(on()).toBe("bob");
    expect(await press(wrapper, "Enter"), "Enter picks, and doesn't save yet").toBe(true);
    expect((box(wrapper).element as HTMLInputElement).value).toBe("bob");
    expect(listed(wrapper)).toEqual([]);
    expect(await press(wrapper, "Enter"), "with no entry reached, Enter is the form's, which saves").toBe(false);
    await press(wrapper, "ArrowDown");
    expect(listed(wrapper), "Down opens the list again, with every handle").toEqual(["bo", "bob", "ana", "cy"]);
  });

  it("goes round the ends, and from none Up goes to the last", async () => {
    const wrapper = await open(async () => answer(200, { collaborators: ["cy"] }));
    const on = () => wrapper.find("#owner-suggestions .active .suggest-value").text();
    await press(wrapper, "ArrowUp");
    expect(on()).toBe("cy");
    await press(wrapper, "ArrowDown");
    expect(on()).toBe("bo");
  });

  it("Escape closes the list first, then cancels the edit", async () => {
    const wrapper = await open(async () => answer(200, { collaborators: [] }));
    expect(await press(wrapper, "Escape")).toBe(true);
    expect(listed(wrapper)).toEqual([]);
    expect(wrapper.find("form.field-edit").exists()).toBe(true);
    await press(wrapper, "Escape");
    expect(wrapper.find("form.field-edit").exists()).toBe(false);
    expect(post).not.toHaveBeenCalled();
  });

  it("Tab or a click outside closes the list and leaves the edit open", async () => {
    const wrapper = await open(async () => answer(200, { collaborators: [] }));
    expect(await press(wrapper, "Tab")).toBe(false);
    expect(listed(wrapper)).toEqual([]);
    await box(wrapper).trigger("click");
    expect(listed(wrapper)).toEqual(["bo", "bob", "ana"]);
    await box(wrapper).trigger("blur");
    expect(listed(wrapper)).toEqual([]);
    expect(wrapper.find("form.field-edit").exists()).toBe(true);
  });

  it("is a combobox and its listbox for a screen reader, with the entry the keyboard is on", async () => {
    const wrapper = await open(async () => answer(200, { collaborators: [] }));
    expect(box(wrapper).attributes()).toMatchObject({ role: "combobox", "aria-expanded": "true", "aria-autocomplete": "list", "aria-controls": "owner-suggestions" });
    expect(wrapper.find("#owner-suggestions").attributes("role")).toBe("listbox");
    expect(box(wrapper).attributes("aria-activedescendant")).toBeUndefined();
    await press(wrapper, "ArrowDown");
    await press(wrapper, "ArrowDown");
    const id = box(wrapper).attributes("aria-activedescendant")!;
    expect(wrapper.find("#" + id).find(".suggest-value").text()).toBe("bob");
    expect(wrapper.find("#" + id).attributes("aria-selected")).toBe("true");
    expect(options(wrapper).filter((o) => o.attributes("aria-selected") === "true")).toHaveLength(1);
  });

  it("shows a long list over the page, as wide as the box, scrolling in a set height", () => {
    // The test DOM has no layout, so this reads the rules; a browser check shows them.
    const rule = styles.match(/\.suggest-list \{([^}]*)\}/)![1]!;
    for (const part of ["position: absolute", "top: 100%", "left: 0", "right: 0", "max-height:", "overflow-y: auto"]) expect(rule).toContain(part);
    expect(styles).toMatch(/\.suggest \{[^}]*position: relative/);
    expect(styles).toMatch(/\.suggest-list li \{[^}]*overflow-wrap: anywhere/);
  });

  it("keeps the press in the list from taking the focus out of the box", async () => {
    const wrapper = await open(async () => answer(200, { collaborators: [] }));
    const down = new MouseEvent("mousedown", { bubbles: true, cancelable: true });
    option(wrapper, "ana").element.dispatchEvent(down);
    expect(down.defaultPrevented).toBe(true);
  });

  it("offers the rest while the collaborators are on their way", async () => {
    const later = deferred<Response>();
    const wrapper = await open(() => later.promise);
    expect(listed(wrapper)).toEqual(["bo", "bob", "ana"]);
    later.resolve(answer(200, { collaborators: ["cy"] }));
    await flushPromises();
    expect(listed(wrapper)).toEqual(["bo", "bob", "ana", "cy"]);
  });

  it("adds collaborators that come later to the end, filtered by what's typed, and the keyboard stays on its entry", async () => {
    const later = deferred<Response>();
    const wrapper = await open(() => later.promise);
    await box(wrapper).setValue("b");
    await press(wrapper, "ArrowDown");
    await press(wrapper, "ArrowDown");
    const on = () => wrapper.find("#owner-suggestions .active .suggest-value").text();
    expect(on()).toBe("bob");
    later.resolve(answer(200, { collaborators: ["cy", "bea"] }));
    await flushPromises();
    expect(listed(wrapper)).toEqual(["bo", "bob", "bea"]);
    expect(on()).toBe("bob");
  });

  it.each([
    ["none", async () => answer(200, { collaborators: [] })],
    ["a failed answer", async () => answer(500, { error: "no" })],
    ["no answer", async () => { throw new Error("offline"); }],
  ])("still offers the rest, with no message, when the server gives %s", async (_name, collaborators) => {
    const wrapper = await open(collaborators);
    expect(offered(wrapper)).toEqual(["bo", "bob", "ana"]);
    expect(wrapper.find(".banner").exists()).toBe(false);
  });

  it("says a handle that's in none of them is new, and still saves it", async () => {
    const wrapper = await open(async () => answer(200, { collaborators: ["cy"] }));
    expect(hint(wrapper).exists()).toBe(false);
    await box(wrapper).setValue(" cy ");
    expect(hint(wrapper).exists()).toBe(false);
    await box(wrapper).setValue("cyy");
    expect(hint(wrapper).text()).toContain("New owner");
    await box(wrapper).setValue("");
    expect(hint(wrapper).exists()).toBe(false);

    vi.mocked(post).mockResolvedValue(answer(200, { commit: "abc", pushed: true, ticket: ticket({ id: "SPD-1", owner: "cyy" }) }));
    await box(wrapper).setValue("cyy");
    await wrapper.find("form.field-edit").trigger("submit");
    await flushPromises();
    expect(vi.mocked(post).mock.calls[0]![1]).toMatchObject({ to: "cyy" });
  });

  it("doesn't call a handle new until the collaborators are in", async () => {
    const later = deferred<Response>();
    const wrapper = await open(() => later.promise);
    await box(wrapper).setValue("cy");
    expect(hint(wrapper).exists()).toBe(false);
    later.resolve(answer(200, { collaborators: ["cy"] }));
    await flushPromises();
    expect(hint(wrapper).exists()).toBe(false);
  });

  it("asks for the collaborators only when the box opens, and once", async () => {
    const wrapper = await open(async () => answer(200, { collaborators: [] }));
    expect(asked()).toBe(1);
    await wrapper.find("form.field-edit button[type=button]").trigger("click");
    await wrapper.find('button[aria-label="Edit owner"]').trigger("click");
    await flushPromises();
    expect(asked()).toBe(1);
  });

  it("doesn't ask before an owner box opens, or for another field", async () => {
    vi.mocked(api).mockImplementation(async () => answer(200, ticketPage({ id: "SPD-1" })));
    const { wrapper } = await show("/ticket/SPD-1");
    await wrapper.find('button[aria-label="Edit points"]').trigger("click");
    await flushPromises();
    expect(asked()).toBe(0);
    expect(wrapper.find('input[aria-label="points"]').attributes("list")).toBeUndefined();
    expect(wrapper.find("#owner-suggestions").exists()).toBe(false);
  });
});

describe("parseInput", () => {
  it("reads what was typed for each field", () => {
    expect(parseInput("title", "  A title ")).toBe("A title");
    expect(parseInput("owner", "   ")).toBeNull();
    expect(parseInput("points", "")).toBeNull();
    expect(parseInput("points", " 0.5 ")).toBe(0.5);
    expect(() => parseInput("points", "1e")).toThrow("Points must be a number");
    expect(parseInput("depends_on", "SPD-1,SPD-2  SPD-3,")).toEqual(["SPD-1", "SPD-2", "SPD-3"]);
    expect(parseInput("depends_on", " , ")).toBeNull();
  });
});

describe("owners' avatars", () => {
  it("shows initials on cards, with the handle as the tooltip, and a dashed circle for no owner", async () => {
    const { wrapper } = await show("/board");
    const avatar = card(wrapper, "SPD-1").find(".avatar");
    expect(avatar.text()).toBe("A");
    expect(avatar.attributes("title")).toBe("@ana");
    expect(avatar.classes().some((c) => /^c\d+$/.test(c))).toBe(true);
    expect(card(wrapper, "SPD-2").find(".avatar.none").exists()).toBe(true);
  });

  it("shows the avatar and the handle in the backlog, and nothing for no owner", async () => {
    const { wrapper } = await show("/backlog?sprint=all");
    expect(wrapper.findAll("tbody .who").map((w) => w.text())).toEqual(["A @ana", "B @bo"]);
    expect(wrapper.findAll("tbody .avatar")).toHaveLength(2);
  });

  it("shows the picture from avatar_url, and the initials when it doesn't load", async () => {
    board.value = { ...testBoard(), avatar_url: "https://github.com/{owner}.png?size=64" };
    const { wrapper } = await show("/board");
    const img = card(wrapper, "SPD-1").find("img.avatar");
    expect(img.attributes("src")).toBe("https://github.com/ana.png?size=64");
    expect(img.attributes("title")).toBe("@ana");
    await img.trigger("error");
    expect(card(wrapper, "SPD-1").find("img.avatar").exists()).toBe(false);
    expect(card(wrapper, "SPD-1").find(".avatar").text()).toBe("A");
  });
});

describe("owners' names", () => {
  const named = () => ({ ...testBoard(), names: { ana: "Ana Lee" } });

  it("shows the name with the handle on cards, initials from the name, and the handle's colour", async () => {
    const plain = card((await show("/board")).wrapper, "SPD-1").find(".avatar").classes();
    board.value = named();
    const { wrapper } = await show("/board");
    const avatar = card(wrapper, "SPD-1").find(".avatar");
    expect(avatar.text()).toBe("AL");
    expect(avatar.attributes("title")).toBe("Ana Lee (@ana)");
    expect(avatar.attributes("aria-label")).toBe("Ana Lee (@ana)");
    expect(avatar.classes()).toEqual(plain);
    expect(wrapper.findAll(".owner-pick").map((b) => b.attributes("aria-label"))).toEqual(["Ana Lee (@ana)", "Unassigned"]);
  });

  it("shows the name with the picture from avatar_url too", async () => {
    board.value = { ...named(), avatar_url: "https://github.com/{owner}.png" };
    const img = card((await show("/board")).wrapper, "SPD-1").find("img.avatar");
    expect([img.attributes("title"), img.attributes("alt")]).toEqual(["Ana Lee (@ana)", "Ana Lee (@ana)"]);
  });

  it("shows the name in the List and its owner filter, and the handle alone for an owner with no name", async () => {
    board.value = named();
    const { wrapper } = await show("/backlog?sprint=all");
    expect(wrapper.findAll("tbody .who").map((w) => w.text())).toEqual(["AL Ana Lee (@ana)", "B @bo"]);
    expect(await choices(wrapper, "owner")).toEqual(["Unassigned", "Ana Lee (@ana)", "@bo"]);
  });

  it("shows the name on the ticket page", async () => {
    board.value = named();
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({ id: "SPD-1", owner: "ana" })));
    const { wrapper } = await show("/ticket/SPD-1");
    const owner = wrapper.findAll(".fields dd")[2]!.find(".value");
    expect(owner.text()).toBe("AL Ana Lee (@ana)");
  });

  it("shows a name as text, never as HTML", async () => {
    board.value = { ...testBoard(), names: { ana: "<b>Ana</b>" } };
    const { wrapper } = await show("/backlog?sprint=all");
    const who = wrapper.find("tbody .who");
    expect(who.text()).toBe("< <b>Ana</b> (@ana)");
    expect(who.find("b").exists()).toBe(false);
  });
});

describe("the board's owner filter", () => {
  const picks = (wrapper: VueWrapper) => wrapper.findAll(".owner-pick").map((b) => b.attributes("aria-label") + (b.classes("on") ? "*" : ""));
  const pick = async (wrapper: VueWrapper, label: string) => {
    await wrapper.find(`.owner-pick[aria-label="${label}"]`).trigger("click");
    await flushPromises();
  };

  it("shows only the picked owners' tickets, counts only those, and keeps the pick in the URL", async () => {
    const { wrapper, router } = await show("/board/1");
    expect(picks(wrapper)).toEqual(["@ana", "Unassigned"]);
    await pick(wrapper, "@ana");
    expect(router.currentRoute.value.fullPath).toBe("/board/1?owner=ana");
    expect(wrapper.findAll(".card-id").map((c) => c.text())).toEqual(["SPD-1"]);
    expect(columnTitles(wrapper)[0]).toBe("todo1 · 2 pts: SPD-1");
    expect(wrapper.find(".sprint-info .muted").text()).toBe("1 ticket · 0 of 2 points done");

    await pick(wrapper, "Unassigned");
    expect(router.currentRoute.value.query.owner).toBe("ana,-");
    expect(wrapper.findAll(".card").length).toBe(4);
    await wrapper.find(".board-filters .clear").trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.query.owner).toBeUndefined();
    expect(wrapper.find(".board-filters .clear").exists()).toBe(false);
  });

  it("shows only unassigned tickets from a link, and keeps the pick when the sprint changes", async () => {
    const { wrapper, router } = await show("/board/1?owner=-");
    expect(picks(wrapper)).toEqual(["@ana", "Unassigned*"]);
    expect(wrapper.findAll(".card-id").map((c) => c.text()).sort()).toEqual(["SPD-10", "SPD-2", "SPD-3 · blocked"]);
    await wrapper.find('select[aria-label="Sprint"]').setValue("backlog");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/board/backlog?owner=-");
    expect(wrapper.findAll(".card").length).toBe(0);
    expect(picks(wrapper)).toEqual(["@bo", "Unassigned*"]);
  });
});

describe("the filters", () => {
  const ids = (wrapper: VueWrapper) => wrapper.findAll(".card-id").map((c) => c.text());
  const rows = (wrapper: VueWrapper) => wrapper.findAll("tbody.rows tr:not(.no-tickets)").map((r) => r.find("td").text());
  const navTo = (wrapper: VueWrapper, label: string) =>
    wrapper.findAll("nav a").find((a) => a.text() === label)!.attributes("href");

  it("search the board as the List does, count only the cards shown, and keep the search in the URL", async () => {
    const { wrapper, router } = await show("/board/1");
    await wrapper.find('.board-filters input[type="search"]').setValue("saved FILTERS");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/board/1?q=saved+FILTERS");
    expect(ids(wrapper)).toEqual(["SPD-1"]);
    expect(columnTitles(wrapper)[0]).toBe("todo1 · 2 pts: SPD-1");
    expect(wrapper.find(".sprint-info .muted").text()).toBe("1 ticket · 0 of 2 points done");
    expect(wrapper.findAll(".column")[1]!.text()).toContain("No tickets match these filters");
  });

  it("open a panel from the Filter button, which counts the values checked, and close on Escape or a click outside", async () => {
    const { wrapper } = await show("/board/1", document.body);
    expect(wrapper.find(".filter-button").text()).toBe("Filter");
    expect(wrapper.find(".filter-panel").exists()).toBe(false);
    expect(await choices(wrapper, "owner")).toEqual(["@ana", "Unassigned"]);
    expect(await choices(wrapper, "epic")).toEqual(["No epic", "filters"]);
    expect(wrapper.find("fieldset.filter-status").exists(), "the board's columns are its statuses").toBe(false);
    await check(wrapper, "epic", "filters");
    await check(wrapper, "owner", "-");
    expect(wrapper.find(".filter-button").text()).toBe("Filter · 2");
    expect(wrapper.find(".filter-panel").exists(), "it stays open while checking").toBe(true);
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    await flushPromises();
    expect(wrapper.find(".filter-panel").exists()).toBe(false);
    await panel(wrapper);
    document.body.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    await flushPromises();
    expect(wrapper.find(".filter-panel").exists()).toBe(false);
  });

  it("show the tickets with any of the values checked, and a chip for each, with a × that takes it out", async () => {
    const { wrapper, router } = await show("/board/1");
    await check(wrapper, "epic", "filters");
    expect(router.currentRoute.value.fullPath).toBe("/board/1?epic=filters");
    expect(ids(wrapper)).toEqual(["SPD-1"]);
    await check(wrapper, "epic", "-");
    expect(router.currentRoute.value.fullPath).toBe("/board/1?epic=filters&epic=-");
    expect(ids(wrapper)).toHaveLength(4);
    await check(wrapper, "owner", "ana");
    expect(chips(wrapper)).toEqual(["Owner: @ana", "Epic: No epic", "Epic: filters"]);
    expect(ids(wrapper)).toEqual(["SPD-1"]);
    await wrapper.findAll(".chip-remove")[0]!.trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.query.owner).toBeUndefined();
    expect(chips(wrapper)).toEqual(["Epic: No epic", "Epic: filters"]);
  });

  it("pick the same owners with the avatars as with the panel", async () => {
    const { wrapper, router } = await show("/board/1");
    await wrapper.find('.owner-pick[aria-label="@ana"]').trigger("click");
    await flushPromises();
    expect(await choices(wrapper, "owner")).toEqual(["@ana*", "Unassigned"]);
    await check(wrapper, "owner", "-");
    expect(router.currentRoute.value.query.owner).toBe("ana,-");
    expect(wrapper.find('.owner-pick[aria-label="Unassigned"]').classes()).toContain("on");
  });

  it("show a card only when it passes every filter, and Clear clears them all", async () => {
    const { wrapper, router } = await show("/board/1?owner=-&epic=filters&q=x");
    expect(ids(wrapper)).toEqual([]);
    await wrapper.find(".board-filters .clear").trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/board/1");
    expect(ids(wrapper)).toHaveLength(4);
    expect(wrapper.find(".board-filters .clear").exists()).toBe(false);
    expect(wrapper.findAll(".column")[1]!.text()).toContain("No tickets");
    expect(wrapper.findAll(".column")[1]!.text()).not.toContain("match");
  });

  it("stay when the sprint changes, with the values picked still choices", async () => {
    const { wrapper, router } = await show("/board/1?epic=filters&q=saved");
    await wrapper.find('select[aria-label="Sprint"]').setValue("backlog");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/board/backlog?epic=filters&q=saved");
    expect(await choices(wrapper, "epic")).toContain("filters*");
    expect(chips(wrapper)).toEqual(["Epic: filters"]);
  });

  it("keep an epic with a comma whole", async () => {
    board.value = boardWith("SPD-1", { epic: "a, b" });
    const { wrapper, router } = await show("/board/1");
    await check(wrapper, "epic", "a, b");
    expect(router.currentRoute.value.query.epic).toBe("a, b");
    expect(ids(wrapper)).toEqual(["SPD-1"]);
  });

  it("pick several statuses and owners on the List, and keep them in the URL", async () => {
    const { wrapper, router } = await show("/list?scope=all");
    expect(await choices(wrapper, "status")).toEqual(["blocked", "cancelled", "done", "in-progress", "todo"]);
    expect(wrapper.find("fieldset.filter-status legend").text()).toBe("Status · none checked: all but cancelled");
    await check(wrapper, "status", "done");
    await check(wrapper, "status", "blocked");
    expect(router.currentRoute.value.fullPath).toBe("/list?scope=all&status=done&status=blocked");
    expect(rows(wrapper)).toEqual(["SPD-2", "SPD-3"]);
    await check(wrapper, "owner", "ana");
    await check(wrapper, "owner", "bo");
    expect(router.currentRoute.value.query.owner).toBe("ana,bo");
    expect(rows(wrapper)).toEqual([]);
    await check(wrapper, "status", "todo");
    expect(rows(wrapper)).toEqual(["SPD-1", "SPD-4"]);
    expect(wrapper.find(".filter-button").text()).toBe("Filter · 5");
  });

  it("open a List link made before, with one value each, the same as it did", async () => {
    const { wrapper } = await show("/list?scope=all&status=todo&owner=ana&epic=filters");
    expect(rows(wrapper)).toEqual(["SPD-1"]);
    expect(chips(wrapper)).toEqual(["Status: todo", "Owner: @ana", "Epic: filters"]);
  });

  it("keep the search, the owners and the epics going to the List and back, but not the statuses", async () => {
    const { wrapper, router } = await show("/board/1?owner=ana,-&epic=filters&epic=-&q=saved");
    expect(navTo(wrapper, "List")).toBe("/list?q=saved&owner=ana%2C-&epic=filters&epic=-");
    expect(navTo(wrapper, "Charts")).not.toContain("?");
    await router.push("/list?q=saved&owner=ana%2C-&epic=filters&epic=-&status=todo");
    await flushPromises();
    expect(rows(wrapper)).toEqual(["SPD-1"]);
    expect(chips(wrapper)).toEqual(["Status: todo", "Owner: Unassigned", "Owner: @ana", "Epic: No epic", "Epic: filters"]);
    expect((wrapper.find('input[name="q"]').element as HTMLInputElement).value).toBe("saved");
    expect(navTo(wrapper, "Board")).toBe("/board?q=saved&owner=ana%2C-&epic=filters&epic=-");
  });

  it("pass nothing on with no filter, or from another page", async () => {
    let { wrapper } = await show("/list?status=done");
    expect(navTo(wrapper, "Board")).toBe("/board");
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({ id: "SPD-1" })));
    ({ wrapper } = await show("/ticket/SPD-1?q=saved"));
    expect(navTo(wrapper, "List")).toBe("/list");
  });

  // withFields is the test board with a team's fields: component, plain on
  // every ticket, and tags, a list on one.
  function withFields() {
    const b = testBoard();
    const extra: Record<string, Record<string, unknown>> = {
      "SPD-1": { component: "api" }, "SPD-2": { component: "web" }, "SPD-3": { tags: ["x"] }, "SPD-4": { component: "api", tags: "y" },
    };
    b.tickets = b.tickets.map((t) => ({ ...t, extra: extra[t.id] ?? {} }));
    return b;
  }

  it("pick points and waiting on the board, alone and with the others", async () => {
    const { wrapper, router } = await show("/board/1");
    expect(await choices(wrapper, "points")).toEqual(["1", "2", "3", "No points"]);
    expect(await choices(wrapper, "waiting")).toEqual(["Waiting", "Ready"]);
    await check(wrapper, "points", "1");
    await check(wrapper, "points", "2");
    expect(router.currentRoute.value.fullPath).toBe("/board/1?points=1&points=2");
    expect(ids(wrapper)).toEqual(["SPD-1", "SPD-10"]);
    await check(wrapper, "waiting", "ready");
    expect(ids(wrapper)).toEqual(["SPD-1"]);
    expect(chips(wrapper)).toEqual(["Points: 1", "Points: 2", "Waiting: Ready"]);
    await check(wrapper, "owner", "-");
    expect(ids(wrapper)).toEqual([]);
    expect(wrapper.find(".filter-button").text()).toBe("Filter · 4");
  });

  it("show waiting as a card's waits on tag does: a done ticket waits on nothing", async () => {
    board.value = boardWith("SPD-2", { depends_on: ["SPD-99"] });
    const { wrapper } = await show("/board/1?waiting=waiting");
    expect(ids(wrapper)).toEqual(["SPD-10"]);
    expect(wrapper.findAll(".card .wait")).toHaveLength(1);
  });

  it("offer a team's field under More, with its values and None, and not one with list values", async () => {
    board.value = withFields();
    const { wrapper, router } = await show("/board/1");
    const p = await panel(wrapper);
    expect(p.find("h3.filter-more").text()).toBe("More");
    expect(p.findAll("legend").map((l) => l.text())).toEqual(["Owner", "Epic", "Points", "Waiting", "component"]);
    expect(await choices(wrapper, "component")).toEqual(["api", "web", "None"]);
    expect(p.find("fieldset.filter-tags").exists()).toBe(false);
    await check(wrapper, "component", "api");
    expect(router.currentRoute.value.fullPath).toBe("/board/1?component=api");
    expect(ids(wrapper)).toEqual(["SPD-1"]);
    await check(wrapper, "component", "-");
    expect(ids(wrapper)).toEqual(["SPD-1", "SPD-10", "SPD-3 · blocked"]);
    expect(chips(wrapper)).toEqual(["component: api", "component: None"]);
  });

  it("show no More when the sprint's tickets have no field of the team's", async () => {
    const { wrapper } = await show("/board/1");
    expect((await panel(wrapper)).find("h3.filter-more").exists()).toBe(false);
  });

  it("clear points, waiting and a team's field on the board, and keep them going to the List", async () => {
    board.value = withFields();
    const { wrapper, router } = await show("/board/1?points=2&waiting=ready&component=api");
    expect(ids(wrapper)).toEqual(["SPD-1"]);
    expect(navTo(wrapper, "List")).toBe("/list?points=2&waiting=ready&component=api");
    await wrapper.find(".board-filters .clear").trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/board/1");
    expect(ids(wrapper)).toHaveLength(4);
  });

  it("pick points and waiting on the List, and keep them in the URL", async () => {
    const { wrapper, router } = await show("/list?scope=all");
    expect(await choices(wrapper, "points")).toEqual(["1", "2", "3", "No points"]);
    await check(wrapper, "waiting", "waiting");
    expect(rows(wrapper)).toEqual(["SPD-10", "SPD-4"]);
    await check(wrapper, "waiting", "waiting");
    await check(wrapper, "points", "1");
    await check(wrapper, "points", "2");
    await check(wrapper, "waiting", "ready");
    expect(router.currentRoute.value.fullPath).toBe("/list?scope=all&points=1&points=2&waiting=ready");
    expect(rows(wrapper)).toEqual(["SPD-1"]);
    expect(wrapper.find(".summary").text()).toContain("1 of 5 tickets");
  });

  it("filter the List by a team's field, from a link too, and pass it on to the board", async () => {
    board.value = withFields();
    const { wrapper, router } = await show("/list?scope=all&component=api&points=-");
    expect(rows(wrapper)).toEqual(["SPD-4"]);
    expect(chips(wrapper)).toEqual(["Points: No points", "component: api"]);
    expect(await choices(wrapper, "component")).toEqual(["api*", "web", "None"]);
    expect(wrapper.find("fieldset.filter-tags").exists()).toBe(false);
    await check(wrapper, "status", "done");
    await check(wrapper, "points", "-");
    await check(wrapper, "component", "web");
    expect(router.currentRoute.value.fullPath).toBe("/list?scope=all&status=done&component=api&component=web");
    expect(rows(wrapper)).toEqual(["SPD-2"]);
    expect(navTo(wrapper, "Board")).toBe("/board?component=api&component=web");
  });
});

describe("the epic box", () => {
  const epicTicket = (id: string, title: string, status = "todo") =>
    ticket({ id, title, status, sprint: "backlog", extra: { type: "epic" } });
  function epicBoard() {
    const b = testBoard();
    b.problems = [];
    b.tickets = [
      ticket({ id: "SPD-1", epic: "Zebra" }), // backs an open epic
      ticket({ id: "SPD-2", epic: "beta label" }), ticket({ id: "SPD-3", epic: "alpha label" }),
      ticket({ id: "SPD-4", epic: "Finished" }), // its epic is closed
      ticket({ id: "SPD-5", epic: "only cancelled", status: "cancelled" }),
      epicTicket("SPD-20", "Zebra"), epicTicket("SPD-21", "Apple", "in-progress"), epicTicket("SPD-22", "Finished", "done"), epicTicket("SPD-23", "Dropped", "cancelled"),
    ];
    return b;
  }
  const WANT = ["Apple", "Zebra", "alpha label", "beta label"];

  describe("on the ticket page", () => {
    const box = (w: VueWrapper) => w.find('input[aria-label="epic"]');
    const hint = (w: VueWrapper) => w.find(".field-hint");
    const options = (w: VueWrapper) => w.findAll("#epic-suggestions [role=option]");
    // listed is what the list shows, none while it's closed.
    const listed = (w: VueWrapper) => (box(w).attributes("aria-expanded") === "true" ? options(w).map((o) => o.find(".suggest-value").text()) : []);
    const marked = (w: VueWrapper) => w.findAll("#epic-suggestions .current .suggest-value").map((o) => o.text());
    // open opens the epic box of the ticket the page shows, in the document so
    // the box takes the focus.
    async function open(page: Parameters<typeof ticketPage>[0] = { id: "SPD-1", epic: "Zebra" }, change = (_b: ReturnType<typeof epicBoard>) => {}) {
      board.value = epicBoard();
      change(board.value);
      vi.mocked(api).mockImplementation(async (path: string) =>
        path === "/api/board" ? answer(304) : answer(200, ticketPage(page)));
      const { wrapper } = await show("/ticket/" + page.id, document.body);
      await wrapper.find('button[aria-label="Edit epic"]').trigger("click");
      await flushPromises();
      return wrapper;
    }

    it("lists open epics, then labels with no epic ticket, and no closed ones, as soon as it opens", async () => {
      const wrapper = await open();
      expect(box(wrapper).attributes()).toMatchObject({ role: "combobox", "aria-controls": "epic-suggestions" });
      expect(listed(wrapper)).toEqual(WANT);
    });

    it("has the ticket's label in the box, selected, and marked in the list", async () => {
      const wrapper = await open();
      const input = box(wrapper).element as HTMLInputElement;
      expect(document.activeElement).toBe(input);
      expect([input.value, input.selectionStart, input.selectionEnd]).toEqual(["Zebra", 0, 5]);
      expect(marked(wrapper)).toEqual(["Zebra"]);
    });

    it("opens empty on a ticket with no epic, with the same list and none marked", async () => {
      // Zebra's epic ticket is still open, so Zebra is still offered.
      const wrapper = await open({ id: "SPD-1", epic: "" }, (b) => { b.tickets[0]!.epic = ""; });
      expect((box(wrapper).element as HTMLInputElement).value).toBe("");
      expect(listed(wrapper)).toEqual(WANT);
      expect(marked(wrapper)).toEqual([]);
    });

    it("filters once the text changes, in any case, and shows them all again when cleared", async () => {
      const wrapper = await open();
      await box(wrapper).setValue("LABEL");
      expect(listed(wrapper)).toEqual(["alpha label", "beta label"]);
      await box(wrapper).setValue("p");
      expect(listed(wrapper)).toEqual(["Apple", "alpha label"]);
      await box(wrapper).setValue("");
      expect(listed(wrapper)).toEqual(WANT);
    });

    it("puts the label reached with Down and Enter in the box, and saves it", async () => {
      vi.mocked(post).mockResolvedValue(answer(200, { pushed: true }));
      const wrapper = await open();
      for (const key of ["ArrowDown", "Enter"]) {
        box(wrapper).element.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }));
        await flushPromises();
      }
      expect((box(wrapper).element as HTMLInputElement).value).toBe("Apple");
      expect(listed(wrapper)).toEqual([]);
      await wrapper.find(".field-edit").trigger("submit");
      await flushPromises();
      expect(post).toHaveBeenCalledWith("/api/tickets/SPD-1/edit", expect.objectContaining({ field: "epic", from: "Zebra", to: "Apple" }));
    });

    it("says nothing about a label it offers", async () => {
      const wrapper = await open();
      await box(wrapper).setValue("alpha label");
      expect(hint(wrapper).exists()).toBe(false);
    });

    it("says when a label is new, comparing exactly, and still saves it", async () => {
      vi.mocked(post).mockResolvedValue(answer(200, { pushed: true }));
      const wrapper = await open();
      await box(wrapper).setValue("zebra");
      expect(hint(wrapper).text()).toContain("New epic");
      await wrapper.find(".field-edit").trigger("submit");
      await flushPromises();
      expect(post).toHaveBeenCalledWith("/api/tickets/SPD-1/edit", expect.objectContaining({ field: "epic", to: "zebra" }));
    });

    for (const label of ["Finished", "Dropped"]) {
      it(`says when ${label}'s epic is closed, and still saves it`, async () => {
        vi.mocked(post).mockResolvedValue(answer(200, { pushed: true }));
        const wrapper = await open();
        await box(wrapper).setValue(label);
        expect(hint(wrapper).text()).toContain("Closed epic");
        await wrapper.find(".field-edit").trigger("submit");
        await flushPromises();
        expect(post).toHaveBeenCalledWith("/api/tickets/SPD-1/edit", expect.objectContaining({ field: "epic", to: label }));
      });
    }

    it("says an epic ticket will be made for a new label", async () => {
      const wrapper = await open();
      await box(wrapper).setValue("Brand new");
      expect(hint(wrapper).text()).toContain("saving makes an epic ticket");
    });

    it("says no epic ticket is made with id_pattern set", async () => {
      const wrapper = await open();
      board.value = { ...board.value!, ids_by_hand: true };
      await box(wrapper).setValue("Brand new");
      expect(hint(wrapper).text()).toContain("no epic ticket is made");
    });

    it("links to the new epic afterwards", async () => {
      vi.mocked(post).mockResolvedValue(answer(200, { pushed: true, new_epic: "SPD-31", ticket: { ...board.value!.tickets[0]!, id: "SPD-1" } }));
      const wrapper = await open();
      await box(wrapper).setValue("Brand new");
      await wrapper.find(".field-edit").trigger("submit");
      await flushPromises();
      expect(wrapper.find(".ticket .banner.info").text()).toContain("New epic ticket: SPD-31");
      expect(wrapper.find(".ticket .banner.info a").attributes("href")).toContain("/ticket/SPD-31");
      notices.delete("SPD-1");
    });

    it("says nothing about a new label on an epic ticket's own field", async () => {
      board.value = epicBoard();
      vi.mocked(api).mockImplementation(async (path: string) =>
        path === "/api/board" ? answer(304) : answer(200, ticketPage({ id: "SPD-20", title: "Zebra", extra: { type: "epic" } })));
      const { wrapper } = await show("/ticket/SPD-20");
      await wrapper.find('button[aria-label="Edit epic"]').trigger("click");
      await flushPromises();
      expect(listed(wrapper), "it gets the list too").toEqual(WANT);
      await box(wrapper).setValue("Brand new");
      expect(hint(wrapper).exists()).toBe(false);
    });

    it("doesn't touch the other boxes", async () => {
      board.value = epicBoard();
      vi.mocked(api).mockImplementation(async (path: string) =>
        path === "/api/board" ? answer(304) : answer(200, ticketPage({ id: "SPD-1" })));
      const { wrapper } = await show("/ticket/SPD-1");
      await wrapper.find('button[aria-label="Edit points"]').trigger("click");
      await flushPromises();
      expect(wrapper.find('input[aria-label="points"]').attributes("list")).toBeUndefined();
      expect(wrapper.find("#epic-suggestions").exists()).toBe(false);
    });
  });

  describe("on the New ticket form", () => {
    const box = (w: VueWrapper) => w.findAll(".new-ticket label").find((l) => l.text().startsWith("Epic"))!.find("input");
    const offered = (w: VueWrapper) => w.findAll("#epic-suggestions option").map((o) => o.attributes("value"));
    const hint = (w: VueWrapper) => w.find(".new-ticket .field-hint");
    const open = async () => {
      board.value = epicBoard();
      return (await show("/new")).wrapper;
    };

    it("offers open epics, then labels with no epic ticket, and no closed ones, in the browser's own list", async () => {
      const wrapper = await open();
      expect(box(wrapper).attributes("list")).toBe("epic-suggestions");
      expect(box(wrapper).attributes("role")).toBeUndefined();
      expect(offered(wrapper)).toEqual(WANT);
      expect(hint(wrapper).exists()).toBe(false);
    });

    it("says nothing about a label it offers", async () => {
      const wrapper = await open();
      await box(wrapper).setValue("Apple");
      expect(hint(wrapper).exists()).toBe(false);
    });

    it("says when a label is new, and that an epic ticket will be made", async () => {
      const wrapper = await open();
      await box(wrapper).setValue("Brand new");
      expect(hint(wrapper).text()).toContain("saving makes an epic ticket");
    });

    it("says no epic ticket is made with id_pattern set", async () => {
      const wrapper = await open();
      board.value = { ...board.value!, ids_by_hand: true };
      await box(wrapper).setValue("Brand new");
      expect(hint(wrapper).text()).toContain("no epic ticket is made");
    });

    it("says nothing about a label only cancelled tickets carry", async () => {
      const wrapper = await open();
      await box(wrapper).setValue("only cancelled");
      expect(hint(wrapper).exists()).toBe(false);
    });

    it("links to the new epic after creating the ticket", async () => {
      vi.mocked(post).mockResolvedValue(answer(201, { pushed: true, new_epic: "SPD-31", ticket: { ...board.value!.tickets[1]!, id: "SPD-30" } }));
      vi.mocked(api).mockImplementation(async (path: string) => path === "/api/board" ? answer(304) : answer(200, ticketPage({ id: "SPD-30" })));
      const wrapper = await open();
      await box(wrapper).setValue("Brand new");
      await wrapper.findAll(".new-ticket label").find((l) => l.text().startsWith("Title"))!.find("input").setValue("A title");
      await wrapper.find(".new-ticket").trigger("submit");
      await flushPromises();
      expect(wrapper.find(".ticket .banner.info").text()).toContain("New epic ticket: SPD-31");
      expect(wrapper.find(".ticket .banner.info a").attributes("href")).toContain("/ticket/SPD-31");
      notices.delete("SPD-30");
    });

    it("keeps the link when the ticket's first ID was taken", async () => {
      vi.mocked(post).mockResolvedValue(answer(201, { pushed: true, new_epic: "SPD-32", id_taken: "SPD-29", ticket: { ...board.value!.tickets[1]!, id: "SPD-30" } }));
      vi.mocked(api).mockImplementation(async (path: string) => path === "/api/board" ? answer(304) : answer(200, ticketPage({ id: "SPD-30" })));
      const wrapper = await open();
      await box(wrapper).setValue("Brand new");
      await wrapper.findAll(".new-ticket label").find((l) => l.text().startsWith("Title"))!.find("input").setValue("A title");
      await wrapper.find(".new-ticket").trigger("submit");
      await flushPromises();
      const banner = wrapper.find(".ticket .banner.warn");
      expect(banner.text()).toContain("SPD-29 was taken");
      expect(banner.find("a").text()).toBe("SPD-32");
      notices.delete("SPD-30");
    });

    it("says when a label's epic is closed, and sends it", async () => {
      vi.mocked(post).mockResolvedValue(answer(201, { pushed: true, ticket: { ...board.value!.tickets[1]!, id: "SPD-30" } }));
      vi.mocked(api).mockImplementation(async (path: string) => path === "/api/board" ? answer(304) : answer(200, ticketPage({ id: "SPD-30" })));
      const wrapper = await open();
      await box(wrapper).setValue("Finished");
      expect(hint(wrapper).text()).toContain("Closed epic");
      await wrapper.findAll(".new-ticket label").find((l) => l.text().startsWith("Title"))!.find("input").setValue("A title");
      await wrapper.find(".new-ticket").trigger("submit");
      await flushPromises();
      expect(post).toHaveBeenCalledWith("/api/tickets", expect.objectContaining({ epic: "Finished" }));
    });
  });
});

describe("epic colors", () => {
  const epicTicket = (id: string, title: string, color?: unknown) =>
    ticket({ id, title, sprint: "backlog", extra: color === undefined ? { type: "epic" } : { type: "epic", color } });
  function coloredBoard() {
    const b = testBoard();
    b.problems = [];
    b.tickets = [
      ticket({ id: "SPD-1", epic: "stored" }), ticket({ id: "SPD-2", epic: "plain" }), ticket({ id: "SPD-3", epic: "bad" }), ticket({ id: "SPD-4", epic: "uncolored" }),
      epicTicket("SPD-20", "stored", "#ffee88"), epicTicket("SPD-21", "bad", "red"), epicTicket("SPD-22", "uncolored"),
    ];
    return b;
  }
  const style = (w: VueWrapper, label: string) => w.findAll(".pill.epic").find((p) => p.text() === label)!.attributes("style");
  const has = (css: string | undefined, hex: string) => {
    const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
    expect(css?.toLowerCase().includes(hex) || css?.replace(/\s/g, "").includes(`rgb(${r},${g},${b})`), `${css} has ${hex}`).toBe(true);
  };

  beforeEach(() => {
    board.value = coloredBoard();
  });

  it("uses an epic ticket's stored color on the board, with text that reads on it", async () => {
    const { wrapper } = await show("/board/1");
    has(style(wrapper, "stored"), "#ffee88");
    has(style(wrapper, "stored"), textOn("#ffee88"));
  });

  it("colors a label with no epic ticket from its text", async () => {
    const { wrapper } = await show("/board/1");
    has(style(wrapper, "plain"), hashColor("plain"));
    has(style(wrapper, "plain"), textOn(hashColor("plain")));
  });

  it("uses the fallback for a bad color and for an epic with none", async () => {
    const { wrapper } = await show("/board/1");
    has(style(wrapper, "bad"), hashColor("bad"));
    has(style(wrapper, "uncolored"), hashColor("uncolored"));
  });

  it("is the same on the List's rows, which have a pill", async () => {
    const { wrapper } = await show("/list?scope=1");
    has(style(wrapper, "stored"), "#ffee88");
    has(style(wrapper, "plain"), hashColor("plain"));
  });

  it("shows on the ticket page", async () => {
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({ id: "SPD-1", epic: "stored" })));
    const { wrapper } = await show("/ticket/SPD-1");
    has(style(wrapper, "stored"), "#ffee88");
  });

  it("shows no pill for no epic", async () => {
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({ id: "SPD-1", epic: "" })));
    const { wrapper } = await show("/ticket/SPD-1");
    expect(wrapper.find(".fields .pill.epic").exists()).toBe(false);
  });

  describe("the epic report", () => {
    const history = (): History => ({
      head: "h1",
      tickets: [historyTicket("SPD-1", [at(2, 9), { title: "One", status: "todo", sprint: "1", epic: "stored" }])],
    });

    beforeEach(() => {
      vi.useFakeTimers({ toFake: ["Date", "setInterval", "clearInterval"] });
      vi.setSystemTime(at(5));
      vi.mocked(api).mockImplementation(async (path) =>
        (path === "/api/history" ? answer(200, history(), { ETag: '"h1"' }) : answer(304)));
    });
    afterEach(() => vi.useRealTimers());

    it("colors each epic in the list", async () => {
      const { wrapper } = await show("/reports/epic");
      has(style(wrapper, "stored"), "#ffee88");
    });

    it("colors the one that's open", async () => {
      const { wrapper } = await show("/reports/epic/stored");
      has(style(wrapper, "stored"), "#ffee88");
    });
  });

  describe("the color input", () => {
    const input = (w: VueWrapper) => w.find<HTMLInputElement>('input[type="color"]');
    async function open(page: NonNullable<Parameters<typeof ticketPage>[0]>) {
      vi.mocked(api).mockImplementation(async (path: string) => path === "/api/board" ? answer(304) : answer(200, ticketPage({ sprint: "backlog", ...page })));
      return (await show("/ticket/" + page.id)).wrapper;
    }

    it("isn't on a ticket that isn't an epic, whose color stays an unknown field", async () => {
      const wrapper = await open({ id: "SPD-1", extra: { color: "red" } });
      expect(input(wrapper).exists()).toBe(false);
      expect(wrapper.findAll(".fields dt").map((d) => d.text())).toContain("color");
    });

    it("starts on the stored color, and sends a new one as an edit", async () => {
      vi.mocked(post).mockResolvedValue(answer(200, { pushed: true }));
      const wrapper = await open({ id: "SPD-20", title: "stored", extra: { type: "epic", color: "#ffee88" } });
      expect(input(wrapper).element.value).toBe("#ffee88");
      expect(wrapper.findAll(".fields dt").map((d) => d.text())).not.toContain("color");
      input(wrapper).element.value = "#d9775f";
      await input(wrapper).trigger("change");
      await flushPromises();
      expect(post).toHaveBeenCalledWith("/api/tickets/SPD-20/edit", { field: "color", from: "#ffee88", to: "#d9775f" });
    });

    it("clears a stored color", async () => {
      vi.mocked(post).mockResolvedValue(answer(200, { pushed: true }));
      const wrapper = await open({ id: "SPD-20", title: "stored", extra: { type: "epic", color: "#ffee88" } });
      await wrapper.find(".clear-color").trigger("click");
      await flushPromises();
      expect(post).toHaveBeenCalledWith("/api/tickets/SPD-20/edit", { field: "color", from: "#ffee88", to: null });
    });

    it("starts on the fallback with no color, with nothing to clear", async () => {
      const wrapper = await open({ id: "SPD-22", title: "uncolored", extra: { type: "epic" } });
      expect(input(wrapper).element.value).toBe(hashColor("uncolored"));
      expect(wrapper.find(".clear-color").exists()).toBe(false);
    });

    it("starts on the fallback for a bad color, sends what's stored, and can clear it", async () => {
      vi.mocked(post).mockResolvedValue(answer(200, { pushed: true }));
      const wrapper = await open({ id: "SPD-21", title: "bad", extra: { type: "epic", color: "red" } });
      expect(input(wrapper).element.value).toBe(hashColor("bad"));
      input(wrapper).element.value = "#d9775f";
      await input(wrapper).trigger("change");
      await flushPromises();
      expect(post).toHaveBeenCalledWith("/api/tickets/SPD-21/edit", { field: "color", from: "red", to: "#d9775f" });
    });

    it("says so when it can't be saved", async () => {
      vi.mocked(post).mockResolvedValue(answer(422, { error: "the edit would break the ticket" }));
      const wrapper = await open({ id: "SPD-20", title: "stored", extra: { type: "epic", color: "#ffee88" } });
      input(wrapper).element.value = "#d9775f";
      await input(wrapper).trigger("change");
      await flushPromises();
      expect(wrapper.find(".epic-color .banner.error").text()).toContain("Couldn't save the color");
    });

    it("can't be changed on a ticket changed in the clone", async () => {
      const wrapper = await open({ id: "SPD-20", title: "stored", extra: { type: "epic", color: "#ffee88" }, local: { remote: null } as never });
      expect(input(wrapper).attributes("disabled")).toBeDefined();
    });
  });
});

describe("renaming an epic", () => {
  function renameBoard() {
    const b = testBoard();
    b.problems = [];
    b.tickets = [
      ticket({ id: "SPD-1", epic: "billing" }), ticket({ id: "SPD-2", epic: "billing", status: "done" }), ticket({ id: "SPD-3", epic: "billing", status: "cancelled" }),
      ticket({ id: "SPD-4", epic: "other" }), ticket({ id: "SPD-20", title: "billing", sprint: "backlog", extra: { type: "epic" } }),
    ];
    return b;
  }
  const box = (w: VueWrapper) => w.find('input[aria-label="title"]');
  const hint = (w: VueWrapper) => w.find(".field-hint");
  async function open(page: NonNullable<Parameters<typeof ticketPage>[0]>) {
    board.value = renameBoard();
    vi.mocked(api).mockImplementation(async (path: string) => path === "/api/board" ? answer(304) : answer(200, ticketPage(page)));
    const { wrapper } = await show("/ticket/" + page.id);
    await wrapper.find('button[aria-label="Edit title"]').trigger("click");
    await flushPromises();
    return wrapper;
  }
  const epicPage = { id: "SPD-20", title: "billing", sprint: "backlog", extra: { type: "epic" } };

  it("says how many tickets a new title changes, counting done and cancelled", async () => {
    const wrapper = await open(epicPage);
    await box(wrapper).setValue("payments");
    expect(hint(wrapper).text()).toBe("Saving also changes the epic label on 3 tickets.");
  });

  it("says nothing until the title differs", async () => {
    const wrapper = await open(epicPage);
    expect(hint(wrapper).exists()).toBe(false);
    await box(wrapper).setValue("  ");
    expect(hint(wrapper).exists()).toBe(false);
  });

  it("says nothing on a ticket that isn't an epic", async () => {
    const wrapper = await open({ id: "SPD-1", title: "billing" });
    await box(wrapper).setValue("payments");
    expect(hint(wrapper).exists()).toBe(false);
  });
});

describe("closing, starting and reopening sprints", () => {
  type Sp = NonNullable<ReturnType<typeof testBoard>["sprints"]>[number];
  const sp = (number: number, state: Sp["state"], start: string, end: string, goal = ""): Sp => ({ number, state, start, end, goal });
  function sprintBoard(sprints: Sp[], tickets: ReturnType<typeof ticket>[] = []) {
    const b = testBoard();
    b.problems = [];
    b.current_sprint = sprints.find((x) => x.state === "active")?.number ?? null;
    b.sprints = sprints;
    b.tickets = tickets;
    b.local = { remote: "origin/main", branch: "main", other_branch: false };
    return b;
  }
  const active = sp(1, "active", "2026-11-02", "2026-11-15", "First");
  const planned = sp(2, "planned", "2026-11-20", "2026-11-29", "Second");
  const cards = [ticket({ id: "SPD-1", points: 3 }), ticket({ id: "SPD-2", status: "done", points: 2 })];
  const undo = { action: "start", number: 2, sprints: [], tickets: [] };
  const form = (w: VueWrapper) => w.find(".sprint-dialog");
  const lastBody = () => vi.mocked(post).mock.lastCall![1] as Record<string, unknown>;

  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(at(10, 12));
    vi.mocked(api).mockImplementation(async () => answer(304));
    vi.mocked(post).mockResolvedValue(answer(200, { pushed: true, undo }));
  });
  afterEach(() => {
    vi.useRealTimers();
    notices.delete("sprints");
  });

  describe("the options", () => {
    const has = (w: VueWrapper, c: string) => w.find("button." + c).exists();

    it("aren't on a read-only board", async () => {
      board.value = { ...sprintBoard([active]), local: undefined };
      const { wrapper } = await show("/board/1");
      expect(wrapper.find(".sprint-actions").exists()).toBe(false);
    });

    it("offer closing on the current sprint's board only", async () => {
      board.value = sprintBoard([active, planned]);
      let { wrapper } = await show("/board/1");
      expect(has(wrapper, "close-sprint")).toBe(true);
      expect(has(wrapper, "start-sprint")).toBe(false);
      ({ wrapper } = await show("/board/2"));
      expect(has(wrapper, "close-sprint")).toBe(false);
    });

    it("offer starting on every board when no sprint is current", async () => {
      board.value = sprintBoard([sp(1, "closed", "2026-11-02", "2026-11-09"), planned]);
      for (const path of ["/board/1", "/board/2", "/board/backlog"]) {
        const { wrapper } = await show(path);
        expect(has(wrapper, "start-sprint"), path).toBe(true);
      }
    });

    it("offer reopening on the last closed sprint's board only", async () => {
      board.value = sprintBoard([sp(1, "closed", "2026-10-01", "2026-10-09"), sp(2, "closed", "2026-10-10", "2026-10-19")]);
      let { wrapper } = await show("/board/2");
      expect(has(wrapper, "reopen-sprint")).toBe(true);
      expect(wrapper.find("button.reopen-sprint").attributes("disabled")).toBeUndefined();
      ({ wrapper } = await show("/board/1"));
      expect(has(wrapper, "reopen-sprint")).toBe(false);
    });

    it("turn reopening off while another sprint is active, and say why", async () => {
      board.value = sprintBoard([sp(1, "closed", "2026-10-01", "2026-10-09"), sp(2, "active", "2026-11-01", "2026-11-20")]);
      const { wrapper } = await show("/board/1");
      expect(wrapper.find("button.reopen-sprint").attributes("disabled")).toBeDefined();
      expect(wrapper.find(".why-not").text()).toContain("Sprint 2 is active");
    });
  });

  describe("closing a sprint", () => {
    async function open(sprints = [active, planned], tickets = cards) {
      board.value = sprintBoard(sprints, tickets);
      const { wrapper, router } = await show("/board/1");
      await wrapper.find("button.close-sprint").trigger("click");
      return { wrapper, router };
    }

    it("says what's done and open, and changes nothing until it's confirmed", async () => {
      const { wrapper } = await open();
      expect(form(wrapper).find(".closing-counts").text()).toBe("1 ticket and 2 points done, 1 ticket and 3 points open.");
      expect(post).not.toHaveBeenCalled();
      await form(wrapper).findAll(".dialog-buttons button")[1]!.trigger("click");
      expect(form(wrapper).exists()).toBe(false);
      expect(post).not.toHaveBeenCalled();
    });

    it("shows the planned sprint's dates and goal, and starts it by default", async () => {
      const { wrapper } = await open();
      expect(form(wrapper).find("legend").text()).toBe("Sprint 2 (planned)");
      expect((form(wrapper).find('input[name="start"]').element as HTMLInputElement).value).toBe("2026-11-10");
      expect((form(wrapper).find('input[name="end"]').element as HTMLInputElement).value).toBe("2026-11-19");
      expect((form(wrapper).find('input[name="goal"]').element as HTMLInputElement).value).toBe("Second");
      expect((form(wrapper).find('input[name="start-next"]').element as HTMLInputElement).checked).toBe(true);
    });

    it("closes and starts in one request, and opens the new sprint", async () => {
      const { wrapper, router } = await open();
      await form(wrapper).trigger("submit");
      await flushPromises();
      expect(post).toHaveBeenCalledWith("/api/sprints/run", {
        seen: [
          { number: 1, state: "active", start: "2026-11-02", end: "2026-11-15", goal: "First" },
          { number: 2, state: "planned", start: "2026-11-20", end: "2026-11-29", goal: "Second" },
        ],
        close: { number: 1, end: "2026-11-09" },
        next: { number: 2, planned: true, start: "2026-11-10", end: "2026-11-19", goal: "Second" },
        open_to: "2",
      });
      expect(router.currentRoute.value.path).toBe("/board/2");
      expect(form(wrapper).exists()).toBe(false);
    });

    it("sends what was changed in the dialog", async () => {
      const { wrapper } = await open();
      await form(wrapper).find('input[name="end"]').setValue("2026-11-30");
      await form(wrapper).find('input[name="goal"]').setValue("  Better  ");
      await form(wrapper).find('select[name="open-to"]').setValue("backlog");
      await form(wrapper).trigger("submit");
      await flushPromises();
      expect(lastBody()).toMatchObject({ next: { end: "2026-11-30", goal: "Better" }, open_to: "backlog" });
    });

    it("won't confirm an end before the start", async () => {
      const { wrapper } = await open();
      await form(wrapper).find('input[name="end"]').setValue("2026-11-01");
      expect(form(wrapper).find('button[type="submit"]').attributes("disabled")).toBeDefined();
      expect(form(wrapper).find(".banner.error").text()).toContain("can't be before");
    });

    it("sends a new sprint when none is planned", async () => {
      const { wrapper } = await open([active]);
      expect(form(wrapper).find("legend").text()).toBe("Sprint 2 (new)");
      await form(wrapper).trigger("submit");
      await flushPromises();
      expect(lastBody()).toMatchObject({ next: { number: 2, planned: false, start: "2026-11-10", end: "2026-11-23", goal: "" }, open_to: "2" });
    });

    it("sends only the close, with tickets to the first planned sprint by default", async () => {
      const { wrapper, router } = await open();
      await form(wrapper).find('input[name="start-next"]').setValue(false);
      expect(form(wrapper).find("fieldset").exists()).toBe(false);
      await form(wrapper).trigger("submit");
      await flushPromises();
      const body = lastBody();
      expect(body).toMatchObject({ close: { number: 1, end: "2026-11-09" }, open_to: "2" });
      expect(body.next).toBeUndefined();
      expect(router.currentRoute.value.path).toBe("/board/1");
    });

    it("can only send open tickets to the backlog when closing with none planned", async () => {
      const { wrapper } = await open([active]);
      await form(wrapper).find('input[name="start-next"]').setValue(false);
      expect(form(wrapper).find('select[name="open-to"]').findAll("option").map((o) => o.text())).toEqual(["Backlog"]);
    });

    it("doesn't ask where open tickets go when there are none", async () => {
      const { wrapper } = await open([active, planned], [ticket({ id: "SPD-2", status: "done" })]);
      expect(form(wrapper).find('select[name="open-to"]').exists()).toBe(false);
      await form(wrapper).trigger("submit");
      await flushPromises();
      expect(lastBody().open_to).toBeUndefined();
    });

    // The board reloads while the answer is handled, with no sprint active any more.
    it("finishes when closing only leaves no sprint active", async () => {
      const { wrapper } = await open();
      const after = sprintBoard([{ ...active, state: "closed", end: "2026-11-09" }, planned], cards);
      vi.mocked(api).mockImplementation(async () => answer(200, after, { ETag: '"closed"' }));
      await form(wrapper).find('input[name="start-next"]').setValue(false);
      await form(wrapper).trigger("submit");
      await flushPromises();
      expect(form(wrapper).exists()).toBe(false);
      expect(wrapper.find(".notices").text()).toContain("Sprint 1 closed.");
      expect(wrapper.find(".notices button.undo").exists()).toBe(true);
      expect(wrapper.find("button.start-sprint").exists()).toBe(true);
    });

    it("keeps the dialog open and says why when it's refused", async () => {
      vi.mocked(post).mockResolvedValue(answer(409, { error: "sprint 1 changed since the page read it, so nothing changed: look again" }));
      const { wrapper, router } = await open();
      await form(wrapper).trigger("submit");
      await flushPromises();
      expect(form(wrapper).find(".banner.error").text()).toContain("sprint 1 changed");
      expect(router.currentRoute.value.path).toBe("/board/1");
    });
  });

  describe("picking backlog tickets", () => {
    const backlog = [
      ticket({ id: "SPD-5", sprint: "backlog", points: 5, owner: "ana" }),
      ticket({ id: "SPD-6", sprint: "backlog", points: 1, depends_on: ["SPD-5"], rank: 1 }),
      ticket({ id: "SPD-7", sprint: "backlog", points: 1, depends_on: ["SPD-1"] }),
    ];
    async function open() {
      board.value = sprintBoard([active, planned], [...cards, ...backlog]);
      const { wrapper } = await show("/board/1");
      await wrapper.find("button.close-sprint").trigger("click");
      return wrapper;
    }
    const box = (w: VueWrapper, id: string) => w.find<HTMLInputElement>(`.picks input[value="${id}"]`);

    it("lists them in the board's order, none picked, saying what each waits on", async () => {
      const wrapper = await open();
      expect(wrapper.findAll(".pick-id").map((p) => p.text())).toEqual(["SPD-6", "SPD-5", "SPD-7"]);
      expect(wrapper.findAll<HTMLInputElement>(".picks input").every((i) => !i.element.checked)).toBe(true);
      expect(box(wrapper, "SPD-6").attributes("disabled")).toBeDefined();
      expect(wrapper.findAll(".waits").map((x) => x.text())).toEqual(["waits on SPD-5", "waits on SPD-1"]);
    });

    it("sends the picks in the order shown, and a ticket can come with what it waits on", async () => {
      const wrapper = await open();
      await box(wrapper, "SPD-5").trigger("change");
      expect(box(wrapper, "SPD-6").attributes("disabled")).toBeUndefined();
      await box(wrapper, "SPD-6").trigger("change");
      await form(wrapper).trigger("submit");
      await flushPromises();
      expect(lastBody().pick).toEqual(["SPD-6", "SPD-5"]);
    });

    it("drops a pick when what it waits on is unpicked", async () => {
      const wrapper = await open();
      await box(wrapper, "SPD-5").trigger("change");
      await box(wrapper, "SPD-6").trigger("change");
      await box(wrapper, "SPD-5").trigger("change");
      expect(box(wrapper, "SPD-6").element.checked).toBe(false);
    });

    it("totals the sprint against what the last finished sprint got done", async () => {
      const wrapper = await open();
      expect(wrapper.find(".planning").text()).toBe("3 points in the sprint, and the last finished sprint got 2 done.");
      await box(wrapper, "SPD-5").trigger("change");
      expect(wrapper.find(".planning").text()).toContain("8 points in the sprint");
    });

    it("offers none when only closing", async () => {
      const wrapper = await open();
      await form(wrapper).find('input[name="start-next"]').setValue(false);
      expect(wrapper.find(".picks").exists()).toBe(false);
    });
  });

  it("starts a sprint with none current", async () => {
    board.value = sprintBoard([sp(1, "closed", "2026-11-02", "2026-11-08"), planned]);
    const { wrapper, router } = await show("/board/2");
    await wrapper.find("button.start-sprint").trigger("click");
    await form(wrapper).trigger("submit");
    await flushPromises();
    const body = lastBody();
    expect(body.close).toBeUndefined();
    expect(body).toMatchObject({ next: { number: 2, planned: true, start: "2026-11-10", end: "2026-11-19" } });
    expect(router.currentRoute.value.path).toBe("/board/2");
  });

  it("reopens after a confirmation that names the sprint", async () => {
    vi.mocked(post).mockResolvedValue(answer(200, { pushed: true }));
    board.value = sprintBoard([sp(1, "closed", "2026-10-01", "2026-10-09", "Old")]);
    const { wrapper } = await show("/board/1");
    await wrapper.find("button.reopen-sprint").trigger("click");
    expect(wrapper.find(".reopen-dialog").text()).toContain("Reopen Sprint 1?");
    expect(post).not.toHaveBeenCalled();
    await wrapper.find(".reopen-dialog").trigger("submit");
    await flushPromises();
    expect(post).toHaveBeenCalledWith("/api/sprints/reopen", { number: 1, state: "closed", start: "2026-10-01", end: "2026-10-09", goal: "Old" });
    expect(wrapper.find(".reopen-dialog").exists()).toBe(false);
    expect(wrapper.find(".notices button.undo").exists()).toBe(false);
  });

  describe("undo", () => {
    async function closed() {
      board.value = sprintBoard([active, planned], cards);
      const { wrapper } = await show("/board/1");
      await wrapper.find("button.close-sprint").trigger("click");
      await form(wrapper).trigger("submit");
      await flushPromises();
      return wrapper;
    }

    it("is offered after the action, and sends back what its answer listed", async () => {
      const wrapper = await closed();
      expect(wrapper.find(".notices").text()).toContain("Sprint 2 started.");
      vi.mocked(post).mockResolvedValue(answer(200, { pushed: true }));
      await wrapper.find(".notices button.undo").trigger("click");
      await flushPromises();
      expect(post).toHaveBeenLastCalledWith("/api/undo", undo);
      expect(wrapper.find(".notices button.undo").exists()).toBe(false);
    });

    it("says why when something changed", async () => {
      const wrapper = await closed();
      vi.mocked(post).mockResolvedValue(answer(409, { error: "can't undo: SPD-1's sprint has changed since, so nothing changed" }));
      await wrapper.find(".notices button.undo").trigger("click");
      await flushPromises();
      expect(wrapper.find(".notices .banner.error").text()).toContain("SPD-1's sprint has changed");
    });

    it("goes away when dismissed", async () => {
      const wrapper = await closed();
      await wrapper.find('.notices button[aria-label^="Dismiss"]').trigger("click");
      expect(wrapper.find(".notices").exists()).toBe(false);
    });
  });
});

describe("new ticket", () => {
  async function fill(wrapper: VueWrapper, fields: Record<string, string>) {
    for (const [label, value] of Object.entries(fields)) {
      const box = wrapper.findAll(".new-ticket label").find((l) => l.text().startsWith(label))!.find("input, select, textarea");
      await box.setValue(value);
    }
  }

  it("sends the form, then opens the new ticket", async () => {
    vi.mocked(post).mockResolvedValue(answer(201, { pushed: true, ticket: { ...board.value!.tickets[1]!, id: "SPD-11" } }));
    vi.mocked(api).mockImplementation(async (path: string) => path === "/api/board" ? answer(304) : answer(200, ticketPage({ id: "SPD-11" })));
    const { wrapper, router } = await show("/new?sprint=2");
    await fill(wrapper, { Title: "Fix: the crash", Status: "in-progress", Owner: "ana", Points: "3", "Depends on": "SPD-1, SPD-2", Body: "Steps." });
    await wrapper.find(".new-ticket").trigger("submit");
    await flushPromises();
    expect(post).toHaveBeenCalledWith("/api/tickets", {
      title: "Fix: the crash", status: "in-progress", sprint: "2", owner: "ana", points: 3, epic: "",
      depends_on: ["SPD-1", "SPD-2"], body: "Steps.",
    });
    expect(router.currentRoute.value.fullPath).toBe("/ticket/SPD-11");
  });

  it("sends the files the body links to with the new ticket", async () => {
    vi.mocked(post).mockResolvedValue(answer(201, { pushed: true, ticket: { ...board.value!.tickets[1]!, id: "SPD-11" } }));
    vi.mocked(api).mockImplementation(async (path: string) => path === "/api/board" ? answer(304) : answer(200, ticketPage({ id: "SPD-11" })));
    const { wrapper } = await show("/new");
    await fill(wrapper, { Title: "With a screenshot", Body: "See: " });
    const area = wrapper.find(".new-ticket textarea");
    const el = area.element as HTMLTextAreaElement;
    el.setSelectionRange(5, 5);
    pasteFiles(area, new File([PNG], "", { type: "image/png" }));
    await vi.waitFor(() => expect(el.value).toMatch(/^See: !\[pasted\.png\]\(files\/[0-9a-f]{12}\/pasted\.png\)$/));
    await flushPromises();
    expect(wrapper.find(".new-ticket .attachments li .name").text()).toBe("pasted.png");
    await wrapper.find(".new-ticket").trigger("submit");
    await flushPromises();
    expect(post).toHaveBeenCalledWith("/api/tickets", expect.objectContaining({
      body: el.value, files: [{ path: linkAt(el.value, "pasted.png"), data: b64(PNG) }],
    }));
  });

  it("says when the ID it first got was taken on the remote", async () => {
    vi.mocked(post).mockResolvedValue(answer(201, { pushed: true, id_taken: "SPD-11", ticket: { ...board.value!.tickets[1]!, id: "SPD-12" } }));
    vi.mocked(api).mockImplementation(async (path: string) => path === "/api/board" ? answer(304) : answer(200, ticketPage({ id: "SPD-12" })));
    const { wrapper, router } = await show("/new");
    await fill(wrapper, { Title: "Mine" });
    await wrapper.find(".new-ticket").trigger("submit");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/ticket/SPD-12");
    expect(wrapper.find(".ticket .banner.warn span").text()).toBe("SPD-11 was taken on the remote meanwhile, so this ticket is SPD-12.");
  });

  it("opens a ticket made but not pushed yet, and says so", async () => {
    vi.mocked(post).mockResolvedValue(answer(502, {
      error: "committed in /cache/main but can't push: remote hung up", commit: "abc", pushed: false,
      ticket: { ...board.value!.tickets[1]!, id: "SPD-11" },
    }));
    vi.mocked(api).mockImplementation(async (path: string) => path === "/api/board" ? answer(304) : answer(200, ticketPage({ id: "SPD-11" })));
    const { wrapper, router } = await show("/new");
    await fill(wrapper, { Title: "Mine" });
    await wrapper.find(".new-ticket").trigger("submit");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/ticket/SPD-11");
    expect(wrapper.find(".ticket .banner.warn").text()).toContain("Created the ticket, but it isn't pushed yet");
  });

  it("shows the project's rules for new tickets, closed, when it has them", async () => {
    board.value = { ...testBoard(), instructions_html: "<p>End with a <strong>Done when:</strong> line.</p>" };
    const { wrapper } = await show("/new");
    const rules = wrapper.find("details.ticket-rules");
    expect(rules.exists()).toBe(true);
    expect(rules.attributes("open")).toBeUndefined();
    expect(rules.find("summary").text()).toBe("Rules for new tickets");
    expect(rules.find(".markdown").html()).toContain("<strong>Done when:</strong>");
    // A pull brings a change to the file with the board.
    board.value = { ...testBoard(), instructions_html: "<p>Points: 1, 2, 3, 5 or 8.</p>" };
    await flushPromises();
    expect(wrapper.find("details.ticket-rules .markdown").text()).toBe("Points: 1, 2, 3, 5 or 8.");
  });

  it("has no rules section when the project has no instructions", async () => {
    const { wrapper } = await show("/new");
    expect(wrapper.find("details.ticket-rules").exists()).toBe(false);
  });

  it("marks the fields required_fields lists", async () => {
    board.value = { ...testBoard(), required_fields: ["points", "epic", "team"] };
    const { wrapper } = await show("/new");
    const box = (label: string) => wrapper.findAll(".new-ticket label").find((l) => l.text().startsWith(label))!;
    for (const label of ["Points", "Epic"]) {
      expect(box(label).text(), label).toContain("(required)");
      expect(box(label).find("input").attributes("required"), label).toBeDefined();
    }
    for (const label of ["Owner", "Depends on"]) {
      expect(box(label).text(), label).not.toContain("(required)");
      expect(box(label).find("input").attributes("required"), label).toBeUndefined();
    }
    expect(wrapper.find(".new-ticket .field-hint").text()).toContain("This project needs team on every ticket, and this form can't set it");
  });

  it("keeps what was typed when a rule stops the create, and says which", async () => {
    vi.mocked(post).mockResolvedValue(answer(422, {
      error: "SPD-11: the ticket has problems",
      problems: [{ path: "tickets/SPD-11.md", line: 6, msg: "points 4 isn't in allowed_points: 1, 2, 3, 5, 8" }],
    }));
    vi.mocked(api).mockResolvedValue(answer(304));
    const { wrapper, router } = await show("/new");
    await fill(wrapper, { Title: "Loose", Points: "4" });
    await wrapper.find(".new-ticket").trigger("submit");
    await flushPromises();
    expect(router.currentRoute.value.path).toBe("/new");
    expect(wrapper.find(".new-ticket .banner.error").text()).toContain("points 4 isn't in allowed_points: 1, 2, 3, 5, 8");
    const points = wrapper.findAll(".new-ticket label").find((l) => l.text().startsWith("Points"))!.find("input");
    expect((points.element as HTMLInputElement).value).toBe("4");
  });

  it("stays on the form and says what the checker found", async () => {
    vi.mocked(post).mockResolvedValue(answer(422, {
      error: "SPD-11: the ticket has problems",
      problems: [{ path: "tickets/SPD-11.md", line: 8, msg: "depends_on: SPD-99 doesn't exist" }],
    }));
    vi.mocked(api).mockResolvedValue(answer(304));
    const { wrapper, router } = await show("/new");
    await fill(wrapper, { Title: "Bad", "Depends on": "SPD-99" });
    await wrapper.find(".new-ticket").trigger("submit");
    await flushPromises();
    expect(router.currentRoute.value.path).toBe("/new");
    expect(wrapper.find(".new-ticket .banner.error").text())
      .toBe("Couldn't create the ticket: SPD-11: the ticket has problems: depends_on: SPD-99 doesn't exist.");
  });

  it("starts in a sprint from the URL only when it's one to pick", async () => {
    let { wrapper } = await show("/new?sprint=nope");
    expect((wrapper.findAll(".new-ticket select")[1]!.element as HTMLSelectElement).value).toBe("1");
    ({ wrapper } = await show("/new?sprint=backlog"));
    expect((wrapper.findAll(".new-ticket select")[1]!.element as HTMLSelectElement).value).toBe("backlog");
  });

  it("starts in the current sprint, with the first status", async () => {
    const { wrapper } = await show("/new");
    const selects = wrapper.findAll(".new-ticket select").map((s) => (s.element as HTMLSelectElement).value);
    expect(selects).toEqual(["todo", "1"]);
    expect(wrapper.find('.new-ticket button[type="submit"]').attributes("disabled")).toBeDefined();
  });
});

// PNG is the start of a PNG file: enough for its first bytes to say so.
const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13]);

// pasteFiles pastes files in a textarea, as the clipboard holds them.
function pasteFiles(area: DOMWrapper<Element>, ...files: File[]): Event {
  const ev = new Event("paste", { bubbles: true, cancelable: true });
  Object.defineProperty(ev, "clipboardData", { value: { files } });
  area.element.dispatchEvent(ev);
  return ev;
}

// dropFiles drops files on a textarea.
function dropFiles(area: DOMWrapper<Element>, ...files: File[]): Event {
  const ev = new Event("drop", { bubbles: true, cancelable: true });
  Object.defineProperty(ev, "dataTransfer", { value: { files, types: ["Files"] } });
  area.element.dispatchEvent(ev);
  return ev;
}

// linkAt is the path a link to name in text points to, files/<hash>/<name>.
function linkAt(text: string, name: string): string {
  const m = text.match(new RegExp(`\\]\\((files/[0-9a-f]{12}/${name.replace(".", "\\.")})\\)`));
  if (!m) throw new Error(`no link to ${name} in ${JSON.stringify(text)}`);
  return m[1]!;
}

const b64 = (data: Uint8Array | string) =>
  btoa(Array.from(typeof data === "string" ? new TextEncoder().encode(data) : data, (c) => String.fromCharCode(c)).join(""));

describe("editing the body", () => {
  beforeEach(() => {
    board.value = boardWith("SPD-1", { body: "Old body.\n" }); // as the ticket page has it
    vi.mocked(api).mockImplementation(async (path: string) =>
      path === "/api/board" ? answer(304) : answer(200, ticketPage({ id: "SPD-1", body: "Old body.\n" })));
  });

  it("saves the body with the one the page saw, and previews it as the server renders it", async () => {
    vi.mocked(post).mockImplementation(async (path: string) => path === "/api/preview"
      ? answer(200, { html: "<p>New <em>body</em>.</p>" })
      : answer(200, { pushed: true }));
    const { wrapper } = await show("/ticket/SPD-1");
    await wrapper.find('button[aria-label="Edit body"]').trigger("click");
    await wrapper.find('textarea[aria-label="body"]').setValue("New *body*.");
    await wrapper.findAll(".body-tabs button")[1]!.trigger("click");
    await flushPromises();
    expect(post).toHaveBeenCalledWith("/api/preview", { body: "New *body*." });
    expect(wrapper.find(".preview").html()).toContain("<em>body</em>");
    await wrapper.findAll(".body-actions button")[0]!.trigger("click");
    await flushPromises();
    expect(post).toHaveBeenLastCalledWith("/api/tickets/SPD-1/edit", { field: "body", from: "Old body.\n", to: "New *body*." });
    expect(wrapper.find(".body-editor textarea").exists()).toBe(false);
  });

  it("scrolls a link to a part of the preview there, without leaving the edit", async () => {
    const html = '<h2 id="user-content-plan">Plan</h2><p>See <a href="#plan">the plan</a> and ' +
      '<a href="#/ticket/SPD-2#decision">SPD-2\'s decision</a>.</p>';
    vi.mocked(post).mockResolvedValue(answer(200, { html }));
    const scrolled: string[] = [];
    const scroll = vi.spyOn(Element.prototype, "scrollIntoView").mockImplementation(function (this: Element) { scrolled.push(this.id); });
    try {
      const { wrapper, router } = await show("/ticket/SPD-1");
      await wrapper.find('button[aria-label="Edit body"]').trigger("click");
      await wrapper.find('textarea[aria-label="body"]').setValue("## Plan\n\nSee [the plan](#plan) and [SPD-2's decision](SPD-2.md#decision).");
      await wrapper.findAll(".body-tabs button")[1]!.trigger("click");
      await flushPromises();
      // A link to another ticket leads there as the server rendered it.
      expect(wrapper.find('.preview a[href^="#/ticket/SPD-2"]').attributes("href")).toBe("#/ticket/SPD-2#decision");
      await wrapper.find('.preview p a[href*="plan"]').trigger("click");
      await flushPromises();
      expect(scrolled).toEqual(["user-content-plan"]);
      expect(router.currentRoute.value.fullPath).toBe("/ticket/SPD-1");
      expect(wrapper.find(".preview").exists()).toBe(true);
      // So does the part's own mark.
      await wrapper.find('.preview [id="user-content-plan"] + .part-link').trigger("click");
      await flushPromises();
      expect(scrolled).toEqual(["user-content-plan", "user-content-plan"]);
      expect(router.currentRoute.value.fullPath).toBe("/ticket/SPD-1");
    } finally {
      scroll.mockRestore();
    }
  });

  it("shows the images kept with the ticket in the body and in the preview", async () => {
    const shot = "files/3f9a1c2b7d4e/shot.png";
    const img = `<p><img src="" alt="shot" data-file="${shot}"></p>`;
    vi.mocked(api).mockImplementation(async (path: string) =>
      path === "/api/board" ? answer(304)
        : path === "/api/files/" + shot ? new Response("png", { headers: { "Content-Type": "image/png" } })
          : answer(200, ticketPage({ id: "SPD-1", body: "Old body.\n", body_html: img })));
    vi.mocked(post).mockResolvedValue(answer(200, { html: "<p>New</p>" + img }));
    const made = vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:shot");
    const freed = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    try {
      const { wrapper } = await show("/ticket/SPD-1");
      await flushPromises();
      expect(api).toHaveBeenCalledWith("/api/files/" + shot);
      expect(wrapper.find(".markdown img").attributes("src")).toBe("blob:shot");

      await wrapper.find('button[aria-label="Edit body"]').trigger("click");
      expect(freed).toHaveBeenCalledWith("blob:shot"); // the body's went with it
      await wrapper.find('textarea[aria-label="body"]').setValue("New\n\n![shot](" + shot + ")");
      await wrapper.findAll(".body-tabs button")[1]!.trigger("click");
      await flushPromises();
      expect(wrapper.find(".preview img").attributes("src")).toBe("blob:shot");
    } finally {
      made.mockRestore();
      freed.mockRestore();
    }
  });

  describe("with files", () => {
    let made: ReturnType<typeof vi.spyOn>;
    let freed: ReturnType<typeof vi.spyOn>;
    beforeEach(() => {
      made = vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:new");
      freed = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    });
    afterEach(() => {
      made.mockRestore();
      freed.mockRestore();
    });

    async function editing() {
      const { wrapper } = await show("/ticket/SPD-1");
      await wrapper.find('button[aria-label="Edit body"]').trigger("click");
      const area = wrapper.find('textarea[aria-label="body"]');
      return { wrapper, area, el: area.element as HTMLTextAreaElement };
    }

    it("puts a pasted image's link at the cursor, and a dropped file's as a plain link", async () => {
      const { area, el } = await editing();
      el.setSelectionRange(4, 4); // "Old |body."
      const ev = pasteFiles(area, new File([PNG], "my shot.png", { type: "image/png" }));
      expect(ev.defaultPrevented).toBe(true);
      await vi.waitFor(() => expect(el.value).toMatch(/^Old !\[my-shot\.png\]\(files\/[0-9a-f]{12}\/my-shot\.png\)body\.\n$/));
      expect(el.selectionStart).toBe(4 + `![my-shot.png](${linkAt(el.value, "my-shot.png")})`.length);

      el.setSelectionRange(el.value.length, el.value.length);
      expect(dropFiles(area, new File(["line 1\n"], "build.log")).defaultPrevented).toBe(true);
      await vi.waitFor(() => expect(el.value).toMatch(/\n\[build\.log\]\(files\/[0-9a-f]{12}\/build\.log\)$/));
    });

    it("leaves pasted text to the browser", async () => {
      const { area } = await editing();
      expect(pasteFiles(area).defaultPrevented).toBe(false);
    });

    it("doesn't add a file over 5 MB, and says so", async () => {
      const { wrapper, area, el } = await editing();
      pasteFiles(area, new File([new Uint8Array(5 * 1024 * 1024 + 1)], "huge.bin"));
      await vi.waitFor(() => expect(wrapper.find(".body-editor .banner.error").text())
        .toBe("huge.bin is over 5.0 MB, the most a file can be, as git keeps every version for good, so it isn't added."));
      expect(el.value).toBe("Old body.\n");
      expect(wrapper.find(".body-editor .attachments").exists()).toBe(false);
    });

    it("shows new files in the preview and the list from the page's copy, and saves only the linked ones", async () => {
      const { wrapper, area, el } = await editing();
      el.setSelectionRange(0, 0);
      pasteFiles(area, new File([PNG], "shot.png", { type: "image/png" }), new File(["line 1\n"], "build.log"), new File(["x"], "gone.log"));
      await vi.waitFor(() => expect(el.value).toContain("gone.log"));
      const shot = linkAt(el.value, "shot.png"), log = linkAt(el.value, "build.log"), gone = linkAt(el.value, "gone.log");
      await area.setValue(el.value.replace(`\n[gone.log](${gone})`, "")); // the link deleted: the file isn't sent
      await flushPromises();

      const list = wrapper.find(".body-editor .attachments");
      expect(list.find("h2").text()).toBe("New files");
      expect(list.findAll("li .name").map((n) => n.text())).toEqual(["shot.png", "build.log"]);
      expect(list.findAll("li .muted").map((n) => n.text())).toEqual(["12 B · not saved yet", "7 B · not saved yet"]);

      vi.mocked(post).mockImplementation(async (path: string) => path === "/api/preview"
        ? answer(200, { html: `<p><img src="" alt="shot" data-file="${shot}"> <a href="${log}" data-file="${log}">build.log</a></p>` })
        : answer(200, { pushed: true }));
      await wrapper.findAll(".body-tabs button")[1]!.trigger("click");
      await flushPromises();
      const img = wrapper.find(".preview img");
      expect(img.attributes("src")).toBe("blob:new");
      expect(img.classes()).toContain("unsaved-file");
      expect(wrapper.find(".preview a").classes()).toContain("unsaved-file");
      expect(vi.mocked(api).mock.calls.map(([p]) => p).filter((p) => p.startsWith("/api/files/"))).toEqual([]);

      await wrapper.findAll(".body-actions button")[0]!.trigger("click");
      await flushPromises();
      expect(post).toHaveBeenLastCalledWith("/api/tickets/SPD-1/edit", {
        field: "body", from: "Old body.\n", to: el.value,
        files: [{ path: shot, data: b64(PNG) }, { path: log, data: b64("line 1\n") }],
      });
      expect(wrapper.find(".body-editor textarea").exists()).toBe(false);
    });

    it("opens a new markdown file rendered from the page's copy, through the preview", async () => {
      const { wrapper, area, el } = await editing();
      pasteFiles(area, new File(["# Mine\n"], "notes.md"));
      await vi.waitFor(() => expect(el.value).toContain("notes.md"));
      vi.mocked(post).mockResolvedValue(answer(200, { html: "<h1>Mine</h1>" }));
      await wrapper.find(".body-editor .attachments a").trigger("click");
      await flushPromises();
      expect(post).toHaveBeenCalledWith("/api/preview", { body: "# Mine\n", file: true });
      expect(wrapper.find(".file-view .markdown").html()).toContain("<h1>Mine</h1>");
      expect(vi.mocked(api).mock.calls.map(([p]) => p).filter((p) => p.startsWith("/api/files/"))).toEqual([]);
    });

    it("keeps the new files when the body changed since, so saving again sends them", async () => {
      const { wrapper, area, el } = await editing();
      pasteFiles(area, new File(["line 1\n"], "build.log"));
      await vi.waitFor(() => expect(el.value).toContain("build.log"));
      const log = linkAt(el.value, "build.log");
      vi.mocked(post).mockResolvedValueOnce(answer(409, {
        error: "SPD-1 changed: its body was edited since the page read it",
        ticket: { ...board.value!.tickets[1]!, body: "Their body.\n" },
      })).mockResolvedValueOnce(answer(200, { pushed: true }));
      await wrapper.findAll(".body-actions button")[0]!.trigger("click");
      await flushPromises();
      expect(wrapper.find(".body-editor .attachments li .name").text()).toBe("build.log");
      await wrapper.findAll(".body-actions button")[0]!.trigger("click");
      await flushPromises();
      expect(post).toHaveBeenLastCalledWith("/api/tickets/SPD-1/edit", expect.objectContaining({
        from: "Their body.\n", files: [{ path: log, data: b64("line 1\n") }],
      }));
    });

    it("sends no files when there are none", async () => {
      vi.mocked(post).mockResolvedValue(answer(200, { pushed: true }));
      const { wrapper, area } = await editing();
      await area.setValue("Plain.");
      await wrapper.findAll(".body-actions button")[0]!.trigger("click");
      await flushPromises();
      expect(post).toHaveBeenLastCalledWith("/api/tickets/SPD-1/edit", { field: "body", from: "Old body.\n", to: "Plain." });
    });
  });

  it("shows both versions when the file's body changed since", async () => {
    vi.mocked(post).mockResolvedValueOnce(answer(409, {
      error: "SPD-1 changed: its body was edited since the page read it",
      ticket: { ...board.value!.tickets[1]!, body: "Their body.\n" },
    })).mockResolvedValueOnce(answer(200, { pushed: true }));
    const { wrapper } = await show("/ticket/SPD-1");
    await wrapper.find('button[aria-label="Edit body"]').trigger("click");
    await wrapper.find('textarea[aria-label="body"]').setValue("Mine.");
    await wrapper.findAll(".body-actions button")[0]!.trigger("click");
    await flushPromises();
    expect(wrapper.find(".theirs pre").text()).toBe("Their body.");
    expect((wrapper.find('textarea[aria-label="body"]').element as HTMLTextAreaElement).value).toBe("Mine.");
    expect(wrapper.find(".body-editor .banner.error").text()).toContain("its body was edited");
    await wrapper.findAll(".body-actions button")[0]!.trigger("click");
    await flushPromises();
    expect(post).toHaveBeenLastCalledWith("/api/tickets/SPD-1/edit", { field: "body", from: "Their body.\n", to: "Mine." });
  });
});

describe("editing the body, edge cases", () => {
  beforeEach(() => {
    board.value = boardWith("SPD-1", { body: "Old body.\n" });
    vi.mocked(api).mockImplementation(async (path: string) =>
      path === "/api/board" ? answer(304) : answer(200, ticketPage({ id: "SPD-1", body: "Old body.\n" })));
  });

  it("closes without saving when the body is the same, and Cancel clears the message", async () => {
    const { wrapper } = await show("/ticket/SPD-1");
    await wrapper.find('button[aria-label="Edit body"]').trigger("click");
    await wrapper.find('textarea[aria-label="body"]').setValue("Old body.\n\n");
    await wrapper.findAll(".body-actions button")[0]!.trigger("click");
    await flushPromises();
    expect(post).not.toHaveBeenCalled();
    expect(wrapper.find(".body-editor textarea").exists()).toBe(false);
  });

  it("shows an emptied body as the file's version on a conflict", async () => {
    vi.mocked(post).mockResolvedValueOnce(answer(409, { error: "SPD-1 changed: its body was edited", ticket: { ...board.value!.tickets[1]!, body: undefined } }));
    const { wrapper } = await show("/ticket/SPD-1");
    await wrapper.find('button[aria-label="Edit body"]').trigger("click");
    await wrapper.find('textarea[aria-label="body"]').setValue("Mine.");
    await wrapper.findAll(".body-actions button")[0]!.trigger("click");
    await flushPromises();
    expect(wrapper.find(".theirs pre").exists()).toBe(true);
    expect(wrapper.find(".theirs pre").text()).toBe("");
    await wrapper.findAll(".body-actions button")[1]!.trigger("click");
    expect(wrapper.find(".body-editor .banner").exists()).toBe(false);
  });
});

describe("problems from changes not pushed yet", () => {
  it("are marked on the board and on the ticket page", async () => {
    board.value = { ...testBoard(), problems: [
      { path: "tickets/SPD-10.md", line: 7, msg: "depends_on: SPD-99 doesn't exist" },
      { path: "tickets/SPD-1.md", line: 4, msg: 'status "doing" is not one of the configured statuses', local: true },
    ] };
    const { wrapper } = await show("/board/1");
    expect(wrapper.findAll("#banners details li").map((li) => li.find(".pill").exists())).toEqual([false, true]);
    vi.mocked(api).mockImplementation(async (path: string) => path === "/api/board" ? answer(304) : answer(200, ticketPage({ id: "SPD-1" })));
    const page = await show("/ticket/SPD-1");
    expect(page.wrapper.find(".ticket .banner.warn li").text()).toBe('status "doing" is not one of the configured statusesnot pushed');
  });
});

describe("the Sync button", () => {
  function syncBoard(local: Partial<NonNullable<ReturnType<typeof testBoard>["local"]>>) {
    const b = testBoard();
    b.local = { remote: "origin/main", branch: "main", other_branch: false, ...local };
    return b;
  }

  it("syncs from the commit the board showed", async () => {
    board.value = syncBoard({ sync_commit: "abc123", sync_in: 2, sync_out: 1 });
    vi.mocked(post).mockResolvedValue(answer(200, { pushed: true, commit: "def456" }));
    vi.mocked(api).mockResolvedValue(answer(304));
    const { wrapper } = await show("/board/1");
    const button = wrapper.find("#banners .sync button");
    expect(button.text()).toBe("Sync with origin/main: 2 in, 1 out");
    await button.trigger("click");
    await flushPromises();
    expect(post).toHaveBeenCalledWith("/api/sync", { commit: "abc123" });
    expect(wrapper.find("#banners .banner.error").exists()).toBe(false);
  });

  it("shows for a clone that's only behind, with no ticket changed in it", async () => {
    board.value = syncBoard({ sync_commit: "abc123", sync_in: 3 });
    const { wrapper } = await show("/board/1");
    expect(wrapper.find("#banners .sync button").text()).toBe("Sync with origin/main: 3 in, 0 out");
    expect(wrapper.find("#banners").text()).not.toContain("changed in your clone");
  });

  it("says what a sync goes through", async () => {
    board.value = syncBoard({ sync_commit: "abc123", sync_out: 1 });
    const { wrapper } = await show("/board/1");
    expect(wrapper.find("#banners .sync").text()).toContain("Only ticket changes go out");
    board.value = syncBoard({ sync_commit: "abc123", sync_in: 1, sync_out: 1 });
    await flushPromises();
    expect(wrapper.find("#banners .sync").text()).toContain("rebased onto origin/main");
    board.value = syncBoard({ sync_commit: "abc123", sync_in: 2 });
    await flushPromises();
    expect(wrapper.find("#banners .sync .muted").exists()).toBe(false);
  });

  it("says when files other than tickets come along", async () => {
    board.value = syncBoard({ sync_commit: "abc123", sync_in: 2, sync_other: 1 });
    const { wrapper } = await show("/board/1");
    expect(wrapper.find("#banners .sync").text()).toContain("1 file other than tickets comes along too.");
    board.value = syncBoard({ sync_commit: "abc123", sync_in: 2, sync_other: 3 });
    await flushPromises();
    expect(wrapper.find("#banners .sync").text()).toContain("3 files other than tickets come along too.");
  });

  it("says why there's no button, and what the server answered", async () => {
    board.value = syncBoard({ sync_blocked: "a commit not pushed yet also changes README.md, outside tickets" });
    const { wrapper } = await show("/board/1");
    expect(wrapper.find("#banners .sync button").exists()).toBe(false);
    expect(wrapper.find("#banners").text()).toContain("Can't sync from here: a commit not pushed yet also changes README.md, outside tickets.");
    board.value = syncBoard({ sync_commit: "abc123", sync_in: 1, sync_out: 1 });
    await flushPromises();
    vi.mocked(post).mockResolvedValue(answer(409, { error: "SPD-1 conflicts with origin/main, so nothing changed" }));
    vi.mocked(api).mockResolvedValue(answer(304));
    await wrapper.find("#banners .sync button").trigger("click");
    await flushPromises();
    expect(wrapper.find("#banners .banner.error").text()).toContain("Couldn't sync: SPD-1 conflicts with origin/main");
  });

  it("says why on another branch", async () => {
    board.value = syncBoard({ branch: "spike", other_branch: true, sync_blocked: "your clone is on spike, not main" });
    const { wrapper } = await show("/board/1");
    expect(wrapper.find("#banners .sync button").exists()).toBe(false);
    expect(wrapper.find("#banners").text()).toContain("Can't sync from here: your clone is on spike, not main.");
  });

  // Auto-pull isn't pulling for that reason, so a button that git would refuse
  // too would only contradict it (SPD-83).
  it("names the files in the way, with no button, when Auto-pull can't pull either", async () => {
    const why = "your uncommitted edits to tickets/SPD-2.md would be overwritten";
    board.value = syncBoard({ sync_in: 1, sync_blocked: why, auto_pull: true, auto_pull_why: why });
    const { wrapper } = await show("/board/1");
    expect(wrapper.find("#banners .sync button").exists()).toBe(false);
    expect(wrapper.find("#banners").text()).toContain("Can't sync from here: " + why + ".");
    expect(wrapper.find(".sync-reasons").text()).toContain("Not pulling: " + why + ".");
  });

  it("offers nothing when the clone is level", async () => {
    board.value = syncBoard({});
    const { wrapper } = await show("/board/1");
    expect(wrapper.find("#banners .sync").exists()).toBe(false);
  });
});

describe("the Settings page", () => {
  function syncBoard(local: Partial<NonNullable<ReturnType<typeof testBoard>["local"]>>) {
    const b = testBoard();
    b.local = { remote: "origin/main", branch: "main", other_branch: false, ...local };
    return b;
  }
  const settings: Settings = {
    settings_file: "/work/shop/sprintdown.yml", repo: "/work/shop", tickets_dir: "tickets", sprints_file: "tickets/sprints.yml",
    id_prefix: "SPD", id_pattern: "", statuses: ["todo", "done"], done_statuses: ["done"], cancelled_statuses: ["cancelled"],
    branch: "main", remote: "origin", avatar_url: "", people: null, modules: null, required_fields: null, required_text: null,
    allowed_points: null, rules_from: 0, port: 8801, no_push: false, pull_every: "5s",
  };
  // answers has the page's calls answered: the settings, and what's asked of boards.
  function answers(boards: () => Response, s: Partial<Settings> = {}) {
    vi.mocked(api).mockImplementation(async (path) =>
      path === "/api/settings" ? answer(200, { ...settings, ...s }) : boards());
  }
  const switchOf = (wrapper: VueWrapper, name: string) =>
    wrapper.findAll(".sync-switch-row").find((r) => r.find("button").text().startsWith(name))!;
  const row = (wrapper: VueWrapper, name: string) =>
    wrapper.findAll("table tr").find((r) => r.find("th").text() === name)?.find("td").text();

  beforeEach(() => {
    answers(() => answer(304));
  });

  it("has both switches, off until the server says they're on", async () => {
    board.value = syncBoard({ auto_pull: false, auto_push: false });
    const { wrapper } = await show("/settings");
    for (const name of ["Auto-pull", "Auto-push"]) {
      expect(switchOf(wrapper, name).find("button").text()).toBe(name + ": off");
      expect(switchOf(wrapper, name).find("button").attributes("aria-checked")).toBe("false");
    }
  });

  for (const [name, path, field] of [["Auto-pull", "/api/auto-pull", "auto_pull"], ["Auto-push", "/api/auto-push", "auto_push"]] as const) {
    it(`turns ${name} on and off, and shows what the server answers, as every tab does`, async () => {
      board.value = syncBoard({ [field]: false });
      vi.mocked(post).mockResolvedValue(answer(200, { pushed: false }));
      answers(() => answer(200, syncBoard({ [field]: true }), { ETag: '"on"' }));
      const { wrapper } = await show("/settings");
      await switchOf(wrapper, name).find("button").trigger("click");
      await flushPromises();
      expect(post).toHaveBeenCalledWith(path, { on: true });
      expect(switchOf(wrapper, name).find("button").text()).toBe(name + ": on");
      expect(switchOf(wrapper, name).find("button").attributes("aria-checked")).toBe("true");

      answers(() => answer(200, syncBoard({ [field]: false }), { ETag: '"off"' }));
      await switchOf(wrapper, name).find("button").trigger("click");
      await flushPromises();
      expect(post).toHaveBeenLastCalledWith(path, { on: false });
      expect(switchOf(wrapper, name).find("button").text()).toBe(name + ": off");
    });

    it(`says so when ${name} can't be changed, and stays as it was`, async () => {
      board.value = syncBoard({ [field]: false });
      vi.mocked(post).mockResolvedValue(answer(500, { error: "can't save the setting, so nothing changed: disk full" }));
      const { wrapper } = await show("/settings");
      await switchOf(wrapper, name).find("button").trigger("click");
      await flushPromises();
      expect(switchOf(wrapper, name).find(".banner.error").text()).toContain("can't save the setting");
      expect(switchOf(wrapper, name).find("button").text()).toBe(name + ": off");
    });
  }

  it("says that turning Auto-push on pushes at once, before it's on", async () => {
    board.value = syncBoard({ auto_push: false });
    const { wrapper } = await show("/settings");
    expect(switchOf(wrapper, "Auto-push").text()).toContain("Turning it on pushes at once");
  });

  it("says why each switch isn't working, next to it", async () => {
    board.value = syncBoard({ auto_pull: true, auto_pull_why: "your clone is on spike, not main", auto_push: true, auto_push_why: "a merge is in progress in your clone." });
    const { wrapper } = await show("/settings");
    expect(switchOf(wrapper, "Auto-pull").find(".why").text()).toBe("Not pulling: your clone is on spike, not main.");
    expect(switchOf(wrapper, "Auto-push").find(".why").text()).toBe("Not pushing: a merge is in progress in your clone.");
  });

  it("says nothing about a switch that's working, or off", async () => {
    board.value = syncBoard({ auto_pull: true, auto_push: false, auto_push_why: "left over" });
    const { wrapper } = await show("/settings");
    expect(wrapper.find(".why").exists()).toBe(false);
  });

  it("disables Auto-push on a board that doesn't push, and says why", async () => {
    board.value = syncBoard({ auto_push: false, no_push: true });
    answers(() => answer(304), { no_push: true });
    const { wrapper } = await show("/settings");
    const s = switchOf(wrapper, "Auto-push");
    expect(s.find("button").attributes("disabled")).toBeDefined();
    expect(s.text()).toContain("this board doesn't push");
    expect(switchOf(wrapper, "Auto-pull").find("button").attributes("disabled")).toBeUndefined();
    expect(row(wrapper, "no_push")).toBe("true");
  });

  it("offers neither switch on a read-only board, and says why", async () => {
    board.value = { ...testBoard(), read_only: "the sprintdown serve on port 8801 is using this repo's branch main." };
    const { wrapper } = await show("/settings");
    expect(wrapper.find(".sync-switch").exists()).toBe(false);
    expect(wrapper.find(".read-only").text()).toContain("the sprintdown serve on port 8801 is using this repo's branch main.");
  });

  it("shows the settings in effect, and where they change", async () => {
    board.value = syncBoard({});
    const { wrapper } = await show("/settings");
    expect(wrapper.findAll("table th").map((h) => h.text())).toEqual([
      "settings file", "repo", "tickets_dir", "sprints_file", "id_prefix", "statuses", "done_statuses", "cancelled_statuses",
      "branch", "remote", "avatar_url", "people", "modules", "required_fields", "required_text", "allowed_points", "rules_from",
      "port", "no_push", "pull_every",
    ]);
    expect(row(wrapper, "settings file")).toBe("/work/shop/sprintdown.yml");
    expect(row(wrapper, "statuses")).toBe("todo, done");
    expect(row(wrapper, "people")).toBe("none");
    expect(row(wrapper, "modules")).toBe("none");
    expect(row(wrapper, "required_fields")).toBe("none");
    expect(row(wrapper, "allowed_points")).toBe("any");
    expect(row(wrapper, "rules_from")).toBe("every ticket");
    expect(row(wrapper, "port")).toBe("8801");
    expect(wrapper.text()).toContain("They change in the settings file, or when starting serve.");
  });

  it("shows the people setting with its names, as the file writes them", async () => {
    board.value = syncBoard({});
    answers(() => answer(304), { people: [{ handle: "ana", name: "Ana Lee" }, { handle: "bo" }] });
    const { wrapper } = await show("/settings");
    expect(row(wrapper, "people")).toBe("ana: Ana Lee, bo");
  });

  it("shows the project's rules for tickets", async () => {
    board.value = syncBoard({});
    answers(() => answer(304), { required_fields: ["points", "epic"], required_text: ["**Done when:**"], allowed_points: [1, 2, 3, 5, 8], rules_from: 40 });
    const { wrapper } = await show("/settings");
    expect(row(wrapper, "required_fields")).toBe("points, epic");
    expect(row(wrapper, "required_text")).toBe("**Done when:**");
    expect(row(wrapper, "allowed_points")).toBe("1, 2, 3, 5, 8");
    expect(row(wrapper, "rules_from")).toBe("40");
  });

  it("shows id_pattern in place of id_prefix when it's set, and no settings file when there's none", async () => {
    board.value = syncBoard({});
    answers(() => answer(304), { id_pattern: "[A-Z]+-[0-9]+", settings_file: "" });
    const { wrapper } = await show("/settings");
    expect(row(wrapper, "id_pattern")).toBe("[A-Z]+-[0-9]+");
    expect(row(wrapper, "id_prefix")).toBeUndefined();
    expect(row(wrapper, "settings file")).toBe("none");
  });

  it("says so when the settings can't be read", async () => {
    board.value = syncBoard({});
    vi.mocked(api).mockImplementation(async () => answer(500));
    const { wrapper } = await show("/settings");
    expect(wrapper.find(".settings .banner.error").text()).toContain("Can't show the settings");
  });

  describe("the theme", () => {
    const radio = (wrapper: VueWrapper, value: string) => wrapper.find<HTMLInputElement>(`input[type=radio][value=${value}]`);
    afterEach(() => {
      vi.unstubAllGlobals();
      localStorage.clear();
      delete document.documentElement.dataset.theme;
    });

    it("starts on system", async () => {
      board.value = syncBoard({});
      const { wrapper } = await show("/settings");
      expect(radio(wrapper, "system").element.checked).toBe(true);
      expect(wrapper.find(".theme-not-kept").exists()).toBe(false);
    });

    it("applies a choice at once and keeps it, and system goes back to the machine's", async () => {
      board.value = syncBoard({});
      const { wrapper } = await show("/settings");
      await radio(wrapper, "dark").trigger("change");
      expect(document.documentElement.dataset.theme).toBe("dark");
      expect(radio(wrapper, "dark").element.checked).toBe(true);
      await radio(wrapper, "light").trigger("change");
      expect(document.documentElement.dataset.theme).toBe("light");
      await radio(wrapper, "system").trigger("change");
      expect(document.documentElement.dataset.theme).toBeUndefined();
    });

    it("shows the kept choice", async () => {
      localStorage.setItem("sprintdown.theme", "dark");
      board.value = syncBoard({});
      const { wrapper } = await show("/settings");
      expect(radio(wrapper, "dark").element.checked).toBe(true);
    });

    it("says the choice won't be kept when storage is off", async () => {
      vi.stubGlobal("localStorage", { getItem: () => null, setItem: () => { throw new Error("storage is off"); }, removeItem: () => {} });
      board.value = syncBoard({});
      const { wrapper } = await show("/settings");
      expect(wrapper.find(".theme-not-kept").text()).toContain("won't be kept");
    });
  });
});

describe("the board and the clone's switches", () => {
  function syncBoard(local: Partial<NonNullable<ReturnType<typeof testBoard>["local"]>>) {
    const b = testBoard();
    b.local = { remote: "origin/main", branch: "main", other_branch: false, ...local };
    return b;
  }

  it("has no switch of its own", async () => {
    board.value = syncBoard({ auto_pull: true, auto_push: true });
    const { wrapper } = await show("/board/1");
    expect(wrapper.find(".sync-switch").exists()).toBe(false);
    expect(wrapper.find(".sync-reasons").exists()).toBe(false);
  });

  it("still says why they aren't working", async () => {
    board.value = syncBoard({ auto_pull: true, auto_pull_why: "your clone is on spike, not main", auto_push: true, auto_push_why: "your clone is also behind origin/main" });
    const { wrapper } = await show("/board/1");
    expect(wrapper.find(".sync-reasons").text()).toContain("Not pulling: your clone is on spike, not main.");
    expect(wrapper.find(".sync-reasons").text()).toContain("Not pushing: your clone is also behind origin/main.");
  });

  it("hides the Sync button only while a switch is about to do the same", async () => {
    board.value = syncBoard({ auto_pull: true, sync_commit: "abc123", sync_in: 1 });
    const { wrapper } = await show("/board/1");
    expect(wrapper.find("#banners .sync").exists()).toBe(false);

    board.value = syncBoard({ auto_pull: true, auto_pull_why: "can't pull into your clone", sync_commit: "abc123", sync_in: 1 });
    await flushPromises();
    expect(wrapper.find("#banners .sync button").exists()).toBe(true);

    board.value = syncBoard({ auto_pull: true, auto_pull_why: "your clone has commits not pushed yet", sync_commit: "abc123", sync_in: 1, sync_out: 1 });
    await flushPromises();
    expect(wrapper.find("#banners .sync button").exists()).toBe(true);

    board.value = syncBoard({ auto_pull: true, sync_commit: "abc123", sync_out: 1 });
    await flushPromises();
    expect(wrapper.find("#banners .sync button").exists()).toBe(true);

    board.value = syncBoard({ auto_push: true, sync_commit: "abc123", sync_out: 1 });
    await flushPromises();
    expect(wrapper.find("#banners .sync").exists()).toBe(false);

    board.value = syncBoard({ auto_push: true, auto_push_why: "can't push: rejected", sync_commit: "abc123", sync_out: 1 });
    await flushPromises();
    expect(wrapper.find("#banners .sync button").exists()).toBe(true);

    board.value = syncBoard({ auto_push: true, sync_commit: "abc123", sync_in: 1, sync_out: 1 });
    await flushPromises();
    expect(wrapper.find("#banners .sync button").exists()).toBe(true);
  });
});

describe("selecting several cards", () => {
  // The board's sprint 1 has three cards to do and two done, sprint 2 is planned,
  // and the backlog has three.
  function cards() {
    const b = testBoard();
    b.sprints = [
      { number: 1, start: "2026-11-02", end: "2026-11-13", goal: "", state: "active" },
      { number: 3, start: "2026-12-01", end: "2026-12-13", goal: "", state: "planned" },
      { number: 2, start: "2026-11-16", end: "2026-11-27", goal: "", state: "planned" },
    ];
    b.tickets = [
      ticket({ id: "SPD-1", owner: "ana" }), ticket({ id: "SPD-2" }), ticket({ id: "SPD-3" }),
      ticket({ id: "SPD-4", status: "done" }), ticket({ id: "SPD-5", status: "done" }),
      ticket({ id: "SPD-6", sprint: "backlog" }), ticket({ id: "SPD-7", sprint: "backlog", status: "done" }), ticket({ id: "SPD-8", sprint: "backlog" }),
    ];
    b.problems = [];
    return b;
  }

  const picks = (w: VueWrapper) => w.findAll(".card.selected").map((c) => c.find(".card-id").text());
  const ctrl = (w: VueWrapper, id: string) => card(w, id).trigger("click", { ctrlKey: true });
  const shift = (w: VueWrapper, id: string) => card(w, id).trigger("click", { shiftKey: true });
  const menuItem = (w: VueWrapper, label: string) => w.findAll(".selection-menu button").find((x) => x.text().startsWith(label))!;
  const lastPost = () => vi.mocked(post).mock.lastCall!;

  async function showCards(path = "/board/1") {
    board.value = cards();
    vi.mocked(post).mockResolvedValue(answer(200, { commit: "abc", pushed: true }));
    vi.mocked(api).mockImplementation(async () => answer(200, board.value));
    return show(path, document.body); // in the document, so clicks get to it
  }

  it("Ctrl or Cmd and click adds or removes a card, and doesn't open it", async () => {
    const { wrapper, router } = await showCards();
    await ctrl(wrapper, "SPD-1");
    await card(wrapper, "SPD-4").trigger("click", { metaKey: true });
    expect(picks(wrapper)).toEqual(["SPD-1", "SPD-4"]);
    await ctrl(wrapper, "SPD-1");
    expect(picks(wrapper)).toEqual(["SPD-4"]);
    await flushPromises();
    expect(router.currentRoute.value.path).toBe("/board/1");
  });

  it("Ctrl and click doesn't open a new tab", async () => {
    const { wrapper } = await showCards();
    const click = new MouseEvent("click", { ctrlKey: true, bubbles: true, cancelable: true });
    card(wrapper, "SPD-1").element.dispatchEvent(click);
    expect(click.defaultPrevented).toBe(true);
  });

  it("Shift and click selects the range from the last card clicked, in that list", async () => {
    const { wrapper } = await showCards();
    await ctrl(wrapper, "SPD-3");
    await shift(wrapper, "SPD-1");
    expect(picks(wrapper)).toEqual(["SPD-1", "SPD-2", "SPD-3"]);
    await shift(wrapper, "SPD-5"); // the last click was in another list
    expect(picks(wrapper)).toEqual(["SPD-1", "SPD-2", "SPD-3", "SPD-5"]);
  });

  it("a plain click still opens the ticket", async () => {
    const { wrapper, router } = await showCards();
    vi.mocked(api).mockResolvedValue(answer(200, ticketPage({ id: "SPD-2" })));
    await ctrl(wrapper, "SPD-1");
    await card(wrapper, "SPD-2").trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.path).toBe("/ticket/SPD-2");
  });

  it("Esc clears the selection", async () => {
    const { wrapper } = await showCards();
    await ctrl(wrapper, "SPD-1");
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    await flushPromises();
    expect(picks(wrapper)).toEqual([]);
  });

  describe("a click outside the cards", () => {
    it("clears the selection", async () => {
      const { wrapper } = await showCards();
      await ctrl(wrapper, "SPD-1");
      await ctrl(wrapper, "SPD-4");
      await wrapper.find(".column h2").trigger("click");
      expect(picks(wrapper)).toEqual([]);
    });

    it("leaves it with Ctrl, Cmd or Shift held", async () => {
      const { wrapper } = await showCards();
      await ctrl(wrapper, "SPD-1");
      for (const key of ["ctrlKey", "metaKey", "shiftKey"]) await wrapper.find(".column h2").trigger("click", { [key]: true });
      expect(picks(wrapper)).toEqual(["SPD-1"]);
    });

    it("isn't a click on a card or in the menu", async () => {
      const { wrapper } = await showCards();
      await ctrl(wrapper, "SPD-1");
      await ctrl(wrapper, "SPD-2");
      await card(wrapper, "SPD-2").trigger("contextmenu");
      await menuItem(wrapper, "Move to the bottom").trigger("click");
      await flushPromises();
      expect(picks(wrapper)).toEqual(["SPD-1", "SPD-2"]);
    });

    it("clears it on the Backlog page, where a click on a row doesn't", async () => {
      const { wrapper } = await showCards("/backlog");
      const row = wrapper.findAll("tbody.rows tr:not(.no-tickets)").find((x) => x.find(".id").text() === "SPD-6")!;
      await row.trigger("click", { ctrlKey: true });
      await row.find("td:nth-child(2)").trigger("click");
      expect(wrapper.findAll("tbody.rows tr.selected").length).toBe(1);
      await wrapper.find(".summary").trigger("click");
      expect(wrapper.findAll("tbody.rows tr.selected").length).toBe(0);
    });
  });

  it("survives a poll, and a card a filter hides leaves it", async () => {
    const { wrapper, router } = await showCards();
    await ctrl(wrapper, "SPD-1");
    await ctrl(wrapper, "SPD-2");
    await poll();
    expect(picks(wrapper)).toEqual(["SPD-1", "SPD-2"]);
    await router.replace({ query: { owner: "ana" } });
    await flushPromises();
    await router.replace({ query: {} });
    await flushPromises();
    expect(picks(wrapper)).toEqual(["SPD-1"]);
  });

  it("is gone after leaving the page", async () => {
    const { wrapper, router } = await showCards();
    await ctrl(wrapper, "SPD-1");
    await router.push("/board/backlog");
    await flushPromises();
    expect(picks(wrapper)).toEqual([]);
  });

  describe("dragging", () => {
    it("drags them all, shows how many, and lands them together in board order", async () => {
      const { wrapper } = await showCards();
      await ctrl(wrapper, "SPD-3");
      await ctrl(wrapper, "SPD-1");
      const setDragImage = vi.fn();
      await card(wrapper, "SPD-3").trigger("dragstart", { dataTransfer: { setData: vi.fn(), setDragImage } });
      expect((setDragImage.mock.calls[0]![0] as HTMLElement).textContent).toBe("2 tickets");

      const done = wrapper.findAll(".column")[2]!;
      layOut(done, ".card");
      await done.trigger("dragover", { clientY: 120 });
      await done.trigger("drop", { clientY: 120 });
      await flushPromises();
      expect(post).toHaveBeenCalledTimes(1);
      expect(post).toHaveBeenCalledWith("/api/tickets/place", {
        list: "column", after: "SPD-4", before: "SPD-5",
        cards: [
          { id: "SPD-1", from: { status: "todo", sprint: "1", rank: null }, to: { status: "done", sprint: "1" } },
          { id: "SPD-3", from: { status: "todo", sprint: "1", rank: null }, to: { status: "done", sprint: "1" } },
        ],
      });
    });

    it("a card outside the selection drags alone", async () => {
      const { wrapper } = await showCards();
      await ctrl(wrapper, "SPD-1");
      await ctrl(wrapper, "SPD-2");
      await drag(wrapper, "SPD-3", wrapper.findAll(".column")[2]!);
      expect(lastPost()[0]).toBe("/api/tickets/SPD-3/place");
      expect(picks(wrapper)).toEqual(["SPD-1", "SPD-2"]);
    });

    it("one card selected drags as a card does", async () => {
      const { wrapper } = await showCards();
      await ctrl(wrapper, "SPD-1");
      await drag(wrapper, "SPD-1", wrapper.findAll(".column")[2]!);
      expect(lastPost()[0]).toBe("/api/tickets/SPD-1/place");
    });

    it("dropped on a sprint, they're sent there", async () => {
      const { wrapper } = await showCards();
      await ctrl(wrapper, "SPD-1");
      await ctrl(wrapper, "SPD-4");
      const target = wrapper.findAll(".sprint-target").find((x) => x.text() === "Backlog")!;
      await drag(wrapper, "SPD-1", target);
      expect(post).toHaveBeenCalledWith("/api/tickets/place", {
        list: "sprint", at: "bottom",
        cards: [
          { id: "SPD-1", from: { status: "todo", sprint: "1", rank: null }, to: { status: "todo", sprint: "backlog" } },
          { id: "SPD-4", from: { status: "done", sprint: "1", rank: null }, to: { status: "done", sprint: "backlog" } },
        ],
      });
    });

    it("a selected card changed in the clone stops the drag, and says why", async () => {
      const { wrapper } = await showCards();
      await poll((b) => { b.tickets.find((t) => t.id === "SPD-2")!.local = { remote: null, kinds: ["edited"] }; });
      await ctrl(wrapper, "SPD-1");
      await ctrl(wrapper, "SPD-2");
      await drag(wrapper, "SPD-1", wrapper.findAll(".column")[2]!);
      expect(post).not.toHaveBeenCalled();
      expect(notices.get("SPD-2")?.text).toContain("Can't move SPD-2");
    });
  });

  describe("the right-click menu", () => {
    it("on a selected card it's for the selection", async () => {
      const { wrapper } = await showCards();
      await ctrl(wrapper, "SPD-1");
      await ctrl(wrapper, "SPD-2");
      expect(rightClick(card(wrapper, "SPD-2"))).toBe(true);
      await flushPromises();
      expect(picks(wrapper)).toEqual(["SPD-1", "SPD-2"]);
      expect(wrapper.find(".selection-menu").exists()).toBe(true);
    });

    it("on a card that isn't selected, anywhere but its ID, makes that card the selection", async () => {
      const { wrapper } = await showCards();
      expect(rightClick(card(wrapper, "SPD-4").find(".card-title"))).toBe(true);
      await flushPromises();
      expect(picks(wrapper)).toEqual(["SPD-4"]);
      expect(wrapper.find(".selection-menu").exists()).toBe(true);
      await ctrl(wrapper, "SPD-1");
      expect(rightClick(card(wrapper, "SPD-2"))).toBe(true); // on the card's own blank space
      await flushPromises();
      expect(picks(wrapper)).toEqual(["SPD-2"]);
    });

    it("on a card's ID is the browser's, with the card's link, and the selection stays", async () => {
      const { wrapper } = await showCards();
      expect(rightClick(card(wrapper, "SPD-4").find(".card-id"))).toBe(false);
      await flushPromises();
      expect(picks(wrapper)).toEqual([]);
      expect(wrapper.find(".selection-menu").exists()).toBe(false);
      await ctrl(wrapper, "SPD-1");
      expect(rightClick(card(wrapper, "SPD-1").find(".card-id"))).toBe(false);
      await flushPromises();
      expect(picks(wrapper)).toEqual(["SPD-1"]);
      expect(wrapper.find(".selection-menu").exists()).toBe(false);
      expect(card(wrapper, "SPD-4").attributes("href")).toMatch(/\/ticket\/SPD-4$/);
    });

    it("with Shift held opens the menu as without it", async () => {
      const { wrapper } = await showCards();
      expect(rightClick(card(wrapper, "SPD-1"), { shiftKey: true })).toBe(true);
      await flushPromises();
      expect(picks(wrapper)).toEqual(["SPD-1"]);
      expect(wrapper.find(".selection-menu").exists()).toBe(true);
    });

    it("names the sprints, the next being the first planned by start", async () => {
      const { wrapper } = await showCards("/board/backlog");
      await card(wrapper, "SPD-6").trigger("contextmenu");
      expect(wrapper.findAll(".selection-menu button").map((x) => x.text())).toEqual([
        "Send to the current sprint: Sprint 1",
        "Send to the next sprint: Sprint 2",
        "Send to the backlogIt's already in the backlog",
        "Move to the topIt's already at the top",
        "Move to the bottom",
      ]);
    });

    it("sends a selection to a sprint, keeping each status, and closes", async () => {
      const { wrapper } = await showCards();
      await ctrl(wrapper, "SPD-1");
      await ctrl(wrapper, "SPD-4");
      await card(wrapper, "SPD-1").trigger("contextmenu");
      await menuItem(wrapper, "Send to the next sprint").trigger("click");
      await flushPromises();
      expect(post).toHaveBeenCalledWith("/api/tickets/place", {
        list: "column", at: "bottom",
        cards: [
          { id: "SPD-1", from: { status: "todo", sprint: "1", rank: null }, to: { status: "todo", sprint: "2" } },
          { id: "SPD-4", from: { status: "done", sprint: "1", rank: null }, to: { status: "done", sprint: "2" } },
        ],
      });
      expect(wrapper.find(".selection-menu").exists()).toBe(false);
    });

    it("sends a selection to the backlog, its one list", async () => {
      const { wrapper } = await showCards();
      await card(wrapper, "SPD-2").trigger("contextmenu");
      await menuItem(wrapper, "Send to the backlog").trigger("click");
      await flushPromises();
      expect(lastPost()).toEqual(["/api/tickets/place", {
        list: "sprint", at: "bottom",
        cards: [{ id: "SPD-2", from: { status: "todo", sprint: "1", rank: null }, to: { status: "todo", sprint: "backlog" } }],
      }]);
    });

    it("moves a selection from several columns to the top of each", async () => {
      const { wrapper } = await showCards();
      await ctrl(wrapper, "SPD-3");
      await ctrl(wrapper, "SPD-5");
      await card(wrapper, "SPD-3").trigger("contextmenu");
      await menuItem(wrapper, "Move to the top").trigger("click");
      await flushPromises();
      expect(lastPost()).toEqual(["/api/tickets/place", {
        list: "column", at: "top",
        cards: [
          { id: "SPD-3", from: { status: "todo", sprint: "1", rank: null }, to: { status: "todo", sprint: "1" } },
          { id: "SPD-5", from: { status: "done", sprint: "1", rank: null }, to: { status: "done", sprint: "1" } },
        ],
      }]);
    });

    it("moves a selection to the bottom", async () => {
      const { wrapper } = await showCards();
      await card(wrapper, "SPD-1").trigger("contextmenu");
      await menuItem(wrapper, "Move to the bottom").trigger("click");
      await flushPromises();
      expect(lastPost()).toEqual(["/api/tickets/place", {
        list: "column", at: "bottom",
        cards: [{ id: "SPD-1", from: { status: "todo", sprint: "1", rank: null }, to: { status: "todo", sprint: "1" } }],
      }]);
    });

    it("turns off what can't apply, and says why", async () => {
      const { wrapper } = await showCards();
      await poll((b) => { b.current_sprint = null; b.sprints = []; });
      await card(wrapper, "SPD-1").trigger("contextmenu");
      for (const [label, why] of [["Send to the current sprint", "There's no current sprint"], ["Send to the next sprint", "There's no planned sprint"]] as const) {
        const item = menuItem(wrapper, label);
        expect(item.attributes("disabled")).toBeDefined();
        expect(item.text()).toContain(why);
      }
    });

    it("skips cards already where an item sends them, and is off when that's all of them", async () => {
      const { wrapper } = await showCards();
      await ctrl(wrapper, "SPD-1");
      await ctrl(wrapper, "SPD-2");
      await card(wrapper, "SPD-2").trigger("contextmenu");
      const current = menuItem(wrapper, "Send to the current sprint");
      expect(current.attributes("disabled")).toBeDefined();
      expect(current.text()).toContain("They're already in Sprint 1");
      expect(menuItem(wrapper, "Move to the top").text()).toContain("They're already at the top");
      expect(menuItem(wrapper, "Move to the bottom").attributes("disabled")).toBeUndefined();
    });

    it("a selected card changed in the clone refuses, even if the item would skip it", async () => {
      const { wrapper } = await showCards();
      await poll((b) => {
        b.tickets.find((t) => t.id === "SPD-2")!.local = { remote: null, kinds: ["edited"] };
        b.tickets.find((t) => t.id === "SPD-6")!.sprint = "1";
      });
      await ctrl(wrapper, "SPD-2");
      await ctrl(wrapper, "SPD-6");
      await card(wrapper, "SPD-2").trigger("contextmenu");
      await menuItem(wrapper, "Send to the next sprint").trigger("click");
      await flushPromises();
      expect(post).not.toHaveBeenCalled();
      expect(notices.get("SPD-2")?.text).toContain("Can't move SPD-2");
    });

    it("Esc closes it first, and a press outside closes it", async () => {
      const { wrapper } = await showCards();
      await card(wrapper, "SPD-1").trigger("contextmenu");
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
      await flushPromises();
      expect(wrapper.find(".selection-menu").exists()).toBe(false);
      expect(picks(wrapper)).toEqual(["SPD-1"]);

      await card(wrapper, "SPD-1").trigger("contextmenu");
      await flushPromises();
      window.dispatchEvent(new MouseEvent("mousedown"));
      await flushPromises();
      expect(wrapper.find(".selection-menu").exists()).toBe(false);
    });
  });

  describe("on the List", () => {
    const row = (w: VueWrapper, id: string) => w.findAll("tbody.rows tr:not(.no-tickets)").find((x) => x.find(".id").text() === id)!;
    const rows = (w: VueWrapper) => w.findAll("tbody.rows tr.selected").map((x) => x.find(".id").text());

    it("leaves a right-click on a row's links to the browser, and opens the menu anywhere else in it", async () => {
      const { wrapper } = await showCards("/backlog");
      await poll((b) => { b.tickets.find((t) => t.id === "SPD-8")!.depends_on = ["SPD-6"]; });
      for (const link of row(wrapper, "SPD-8").findAll("a")) {
        expect(rightClick(link)).toBe(false);
      }
      expect(row(wrapper, "SPD-8").findAll("a").map((a) => a.text())).toEqual(["SPD-8", "SPD-6"]);
      await flushPromises();
      expect(rows(wrapper)).toEqual([]);
      expect(wrapper.find(".selection-menu").exists()).toBe(false);

      expect(rightClick(row(wrapper, "SPD-8").findAll("td")[1]!)).toBe(true); // its title
      await flushPromises();
      expect(rows(wrapper)).toEqual(["SPD-8"]);
      expect(wrapper.find(".selection-menu").exists()).toBe(true);
      expect(rightClick(row(wrapper, "SPD-8").find(".id a"))).toBe(false);
      await flushPromises();
      expect(rows(wrapper)).toEqual(["SPD-8"]);
    });

    it("acts on its own rows after coming from the board", async () => {
      const { wrapper, router } = await showCards();
      await ctrl(wrapper, "SPD-1");
      await router.push("/backlog");
      await flushPromises();
      expect(rows(wrapper)).toEqual([]);
      await row(wrapper, "SPD-6").trigger("contextmenu");
      await menuItem(wrapper, "Send to the current sprint").trigger("click");
      await flushPromises();
      expect(lastPost()).toEqual(["/api/tickets/place", {
        list: "column", at: "bottom",
        cards: [{ id: "SPD-6", from: { status: "todo", sprint: "backlog", rank: null }, to: { status: "todo", sprint: "1" } }],
      }]);
    });

    it("selects rows, as one list across statuses", async () => {
      const { wrapper } = await showCards("/backlog");
      await row(wrapper, "SPD-6").trigger("click", { ctrlKey: true });
      await row(wrapper, "SPD-8").trigger("click", { shiftKey: true });
      expect(rows(wrapper)).toEqual(["SPD-6", "SPD-7", "SPD-8"]);
    });

    it("drags them together to a place", async () => {
      const { wrapper } = await showCards("/backlog");
      await row(wrapper, "SPD-7").trigger("click", { ctrlKey: true });
      await row(wrapper, "SPD-8").trigger("click", { ctrlKey: true });
      const body = wrapper.find("tbody.rows");
      layOut(body, "tr");
      await row(wrapper, "SPD-7").trigger("dragstart");
      await body.trigger("dragover", { clientY: 10 });
      await body.trigger("drop", { clientY: 10 });
      await flushPromises();
      expect(post).toHaveBeenCalledWith("/api/tickets/place", {
        list: "sprint", after: null, before: "SPD-6",
        cards: [
          { id: "SPD-7", from: { status: "done", sprint: "backlog", rank: null }, to: { status: "done", sprint: "backlog" } },
          { id: "SPD-8", from: { status: "todo", sprint: "backlog", rank: null }, to: { status: "todo", sprint: "backlog" } },
        ],
      });
    });

    it("moves to an end of the whole backlog from the menu", async () => {
      const { wrapper } = await showCards("/backlog");
      await row(wrapper, "SPD-8").trigger("contextmenu");
      expect(menuItem(wrapper, "Move to the bottom").text()).toContain("It's already at the bottom");
      await menuItem(wrapper, "Move to the top").trigger("click");
      await flushPromises();
      expect(lastPost()).toEqual(["/api/tickets/place", {
        list: "sprint", at: "top",
        cards: [{ id: "SPD-8", from: { status: "todo", sprint: "backlog", rank: null }, to: { status: "todo", sprint: "backlog" } }],
      }]);
    });

    it("selects in any section that isn't closed", async () => {
      const { wrapper } = await showCards("/backlog?sprint=all");
      await row(wrapper, "SPD-1").trigger("click", { ctrlKey: true });
      expect(rows(wrapper)).toEqual(["SPD-1"]);
    });
  });
});

describe("a file's own page", () => {
  const notes = "files/5c0ffee12345/notes.md";
  const shot = "files/3f9a1c2b7d4e/shot.png";
  const log = "files/9b04e7c1aa52/build.log";

  // serve answers like the server: notes.md rendered, the image, the log as a
  // download, and a 404 for any other file.
  function serve() {
    vi.mocked(api).mockImplementation(async (path: string) =>
      path === "/api/board" ? answer(304)
        : path === "/api/files/" + notes + "/rendered" ? answer(200, { html: `<h1>Notes</h1><p><a href="other.md">next to it</a></p>` })
          : path === "/api/files/" + notes ? new Response("# Notes\n", { headers: { "Content-Type": "application/octet-stream" } })
            : path === "/api/files/" + shot ? new Response("png", { headers: { "Content-Type": "image/png" } })
              : path === "/api/files/" + log ? new Response("line 1\n", { headers: { "Content-Type": "application/octet-stream" } })
                : path.startsWith("/api/files/") ? answer(404, { error: "no file" })
                  : answer(200, ticketPage({
                    id: "SPD-1",
                    body_html: `<p><a href="${notes}" data-file="${notes}">notes.md</a></p>`,
                    attachments: [{ path: notes, name: "notes.md", size: 8, image: false, missing: false }],
                  })));
  }

  let made: ReturnType<typeof vi.spyOn>, freed: ReturnType<typeof vi.spyOn>;
  let saved: string[], click: ReturnType<typeof vi.spyOn>;
  beforeEach(() => {
    let n = 0;
    made = vi.spyOn(URL, "createObjectURL").mockImplementation(() => "blob:" + ++n);
    freed = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    saved = [];
    click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) { saved.push(this.download); });
    serve();
  });
  afterEach(() => {
    made.mockRestore();
    freed.mockRestore();
    click.mockRestore();
  });

  it("shows a markdown file rendered, named after it, and Download saves it", async () => {
    const { wrapper } = await show("/file/" + notes);
    await flushPromises();
    const page = wrapper.find(".file-page");
    expect(page.find("h1").text()).toBe("notes.md");
    expect(document.title).toBe("notes.md · sprintdown");
    expect(page.find(".markdown").html()).toContain("<h1>Notes</h1>");
    const ev = new MouseEvent("click", { bubbles: true, cancelable: true });
    page.find(".markdown a").element.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(true); // a relative link leads nowhere
    await page.find("button.download").trigger("click");
    await flushPromises();
    expect(saved).toEqual(["notes.md"]);
  });

  it("shows an image", async () => {
    const { wrapper } = await show("/file/" + shot);
    await flushPromises();
    expect(wrapper.find(".file-page img").attributes("src")).toMatch(/^blob:/);
  });

  it("offers any other file to download, without showing it", async () => {
    const { wrapper } = await show("/file/" + log);
    await flushPromises();
    const page = wrapper.find(".file-page");
    expect(page.text()).toContain("build.log isn't shown in the page");
    expect(api).toHaveBeenCalledWith("/api/files/" + log, { method: "HEAD" });
    expect(api).not.toHaveBeenCalledWith("/api/files/" + log);
    await page.find("button.download").trigger("click");
    await flushPromises();
    expect(saved).toEqual(["build.log"]);
  });

  it("says a file is missing, with nothing to download", async () => {
    const gone = "files/0123456789ab/gone.md";
    const { wrapper } = await show("/file/" + gone);
    await flushPromises();
    expect(wrapper.find(".file-page").text()).toContain(`Missing: ${gone} isn't in the repo.`);
    expect(wrapper.find(".file-page button.download").exists()).toBe(false);
  });

  it("asks for nothing at a path outside the pattern", async () => {
    const { wrapper } = await show("/file/files/0123456789ab/../../board");
    await flushPromises();
    expect(wrapper.find(".file-page").text()).toContain("Missing");
    expect(vi.mocked(api).mock.calls.map(([p]) => p).filter((p) => p.startsWith("/api/files/"))).toEqual([]);
  });

  it("is where the body's and the attachments' links point, and a Ctrl+click is the browser's", async () => {
    const { wrapper } = await show("/ticket/SPD-1");
    await flushPromises();
    const links = wrapper.findAll("a[data-file]");
    expect(links.map((a) => a.attributes("href"))).toEqual(["#/file/" + notes, "#/file/" + notes]);
    const ev = new MouseEvent("click", { bubbles: true, cancelable: true, ctrlKey: true });
    links[0]!.element.dispatchEvent(ev);
    await flushPromises();
    expect(ev.defaultPrevented).toBe(false);
    expect(wrapper.find(".file-view").exists()).toBe(false);
  });
});

describe("the ticket's attachments", () => {
  const shot = "files/3f9a1c2b7d4e/shot.png";
  const log = "files/9b04e7c1aa52/build.log";
  const gone = "files/0123456789ab/gone.txt";
  const attachments = [
    { path: log, name: "build.log", size: 1536, image: false, missing: false },
    { path: shot, name: "shot.png", size: 300, image: true, missing: false },
    { path: gone, name: "gone.txt", size: 0, image: false, missing: true },
  ];

  // serve answers the ticket page with these attachments, and the files.
  function serve(list = attachments) {
    vi.mocked(api).mockImplementation(async (path: string) =>
      path === "/api/board" ? answer(304)
        : path === "/api/files/" + shot ? new Response("png", { headers: { "Content-Type": "image/png" } })
          : path === "/api/files/" + log ? new Response("line 1\n", { headers: { "Content-Type": "application/octet-stream" } })
            : answer(200, ticketPage({ id: "SPD-1", attachments: list })));
  }

  let made: ReturnType<typeof vi.spyOn>, freed: ReturnType<typeof vi.spyOn>;
  beforeEach(() => {
    let n = 0;
    made = vi.spyOn(URL, "createObjectURL").mockImplementation(() => "blob:" + ++n);
    freed = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
  });
  afterEach(() => {
    made.mockRestore();
    freed.mockRestore();
  });

  it("lists each with its size, a thumbnail for an image and none for other files", async () => {
    serve();
    const { wrapper } = await show("/ticket/SPD-1");
    await flushPromises();
    const rows = wrapper.findAll(".attachments li");
    expect(rows.map((r) => r.find(".name").text())).toEqual(["build.log", "shot.png", "gone.txt"]);
    expect(rows[0]!.text()).toContain("1.5 KB");
    expect(rows[0]!.find("img").exists()).toBe(false);
    expect(rows[0]!.find("a").attributes("data-file")).toBe(log);
    expect(rows[1]!.text()).toContain("300 B");
    expect(rows[1]!.find(".thumb img").attributes("src")).toMatch(/^blob:/);
    expect(rows[2]!.find("img").exists()).toBe(false);
    expect(rows[2]!.find("a").exists()).toBe(false);
    expect(rows[2]!.text()).toContain("missing");
  });

  it("opens an image full size in the page, and closes it", async () => {
    serve();
    const { wrapper } = await show("/ticket/SPD-1", document.body);
    await flushPromises();
    const thumb = wrapper.find(".attachments .thumb");
    const src = thumb.find("img").attributes("src");
    await thumb.trigger("click");
    await flushPromises();
    const view = wrapper.find(".image-view");
    expect(view.find("img").attributes("src")).toBe(src);
    expect(view.find('[role="dialog"]').attributes("aria-label")).toBe("shot.png");
    expect(document.activeElement).toBe(view.find("button").element);

    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    await flushPromises();
    expect(wrapper.find(".image-view").exists()).toBe(false);
    expect(document.activeElement).toBe(thumb.element);

    await thumb.trigger("click");
    await flushPromises();
    await wrapper.find(".image-view button").trigger("click");
    expect(wrapper.find(".image-view").exists()).toBe(false);
  });

  it("downloads any other file when clicked, and doesn't open it", async () => {
    serve();
    const clicked: HTMLAnchorElement[] = [];
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) { clicked.push(this); });
    try {
      const { wrapper } = await show("/ticket/SPD-1");
      await flushPromises();
      await wrapper.find(".attachments a").trigger("click");
      await flushPromises();
      expect(api).toHaveBeenCalledWith("/api/files/" + log);
      expect(clicked.map((a) => a.download)).toEqual(["build.log"]);
      expect(wrapper.find(".image-view").exists()).toBe(false);
    } finally {
      click.mockRestore();
    }
  });

  it("shows no list when the body links no files", async () => {
    serve([]);
    const { wrapper } = await show("/ticket/SPD-1");
    await flushPromises();
    expect(wrapper.find(".attachments").exists()).toBe(false);
  });

  describe("a markdown file", () => {
    const notes = "files/5c0ffee12345/notes.md";
    const html = `<h1>Notes</h1><p><a href="https://example.com/a">elsewhere</a> <a href="other.md">next to it</a></p>`;

    // serveNotes answers the ticket page with a body that links notes.md and the
    // log, and the server's answers for them: notes.md rendered, unless it won't
    // render it.
    function serveNotes(renders = true) {
      vi.mocked(api).mockImplementation(async (path: string) =>
        path === "/api/board" ? answer(304)
          : path === "/api/files/" + notes + "/rendered" ? (renders ? answer(200, { html }) : answer(415, { error: "isn't UTF-8 text" }))
            : path === "/api/files/" + notes ? new Response("# Notes\n", { headers: { "Content-Type": "application/octet-stream" } })
              : path === "/api/files/" + log ? new Response("line 1\n", { headers: { "Content-Type": "application/octet-stream" } })
                : answer(200, ticketPage({
                  id: "SPD-1",
                  body_html: `<p><a href="${notes}" data-file="${notes}">notes.md</a> <a href="${log}" data-file="${log}">build.log</a></p>`,
                  attachments: [
                    { path: notes, name: "notes.md", size: 8, image: false, missing: false },
                    { path: log, name: "build.log", size: 7, image: false, missing: false },
                  ],
                })));
    }

    // saving spies on the links the page clicks to save a file.
    function saving() {
      const saved: string[] = [];
      const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) { saved.push(this.download); });
      return { saved, restore: () => click.mockRestore() };
    }

    const nameLink = (wrapper: VueWrapper, scope: string, name: string) =>
      wrapper.findAll(`${scope} a[data-file]`).find((a) => a.text() === name)!;

    it("opens rendered from the body's link, and Escape closes it", async () => {
      serveNotes();
      const { wrapper } = await show("/ticket/SPD-1", document.body);
      await flushPromises();
      const a = nameLink(wrapper, ".markdown", "notes.md");
      await a.trigger("click");
      await flushPromises();
      const view = wrapper.find(".file-view");
      expect(view.find('[role="dialog"]').attributes("aria-label")).toBe("notes.md");
      expect(view.find("h2").text()).toBe("notes.md");
      expect(view.find(".markdown").html()).toContain("<h1>Notes</h1>");
      expect(document.activeElement).toBe(view.find("button.close").element);

      document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
      await flushPromises();
      expect(wrapper.find(".file-view").exists()).toBe(false);
      expect(document.activeElement).toBe(a.element);
    });

    it("opens rendered from its entry under Attachments, saves it with Download, and closes with a click beside it", async () => {
      serveNotes();
      const { saved, restore } = saving();
      try {
        const { wrapper } = await show("/ticket/SPD-1", document.body);
        await flushPromises();
        await nameLink(wrapper, ".attachments", "notes.md").trigger("click");
        await flushPromises();
        expect(api).toHaveBeenCalledWith("/api/files/" + notes + "/rendered");
        expect(saved).toEqual([]);
        await wrapper.find(".file-view button.download").trigger("click");
        await flushPromises();
        expect(api).toHaveBeenCalledWith("/api/files/" + notes);
        expect(saved).toEqual(["notes.md"]);
        expect(wrapper.find(".file-view").exists()).toBe(true);

        await wrapper.find(".file-view").trigger("click");
        expect(wrapper.find(".file-view").exists()).toBe(false);
      } finally {
        restore();
      }
    });

    it("follows a link to another host inside it, and not a relative one", async () => {
      serveNotes();
      const { wrapper } = await show("/ticket/SPD-1", document.body);
      await flushPromises();
      await nameLink(wrapper, ".markdown", "notes.md").trigger("click");
      await flushPromises();
      const [elsewhere, relative] = wrapper.findAll(".file-view .markdown a").map((a) => {
        const ev = new MouseEvent("click", { bubbles: true, cancelable: true });
        a.element.dispatchEvent(ev);
        return ev.defaultPrevented;
      });
      expect([elsewhere, relative]).toEqual([false, true]);
    });

    it("downloads one the server won't render, and other files as before", async () => {
      serveNotes(false);
      const { saved, restore } = saving();
      try {
        const { wrapper } = await show("/ticket/SPD-1");
        await flushPromises();
        await nameLink(wrapper, ".markdown", "notes.md").trigger("click");
        await flushPromises();
        await nameLink(wrapper, ".attachments", "build.log").trigger("click");
        await flushPromises();
        expect(saved).toEqual(["notes.md", "build.log"]);
        expect(wrapper.find(".file-view").exists()).toBe(false);
        expect(api).not.toHaveBeenCalledWith("/api/files/" + log + "/rendered");
      } finally {
        restore();
      }
    });
  });
});

describe("files elsewhere in the repo", () => {
  const PNG_BYTES = "\x89PNG\r\n\x1a\n0000";
  const plan = '<h1 id="user-content-plan">Plan</h1><p>See <a href="#/repo/docs/next.md" data-repo-file="docs/next.md">the next one</a>, ' +
    '<a href="#/ticket/SPD-2">SPD-2</a> and <a href="#steps">the steps</a>.</p>' +
    '<p><img src="" alt="the flow" data-repo-file="docs/flow.png"></p><h2 id="user-content-steps">Steps</h2>';
  const next = '<h1 id="user-content-next">Next</h1><p><a href="#/repo/docs/plan.md" data-repo-file="docs/plan.md">back</a></p>';
  const body = '<p><a href="#/repo/docs/plan.md#steps" data-repo-file="docs/plan.md">the plan</a>, ' +
    '<a href="#/repo/docs/build.log" data-repo-file="docs/build.log">the log</a>, ' +
    '<a href="../../../etc/passwd" data-repo-file="../../etc/passwd">a secret</a> and ' +
    '<a href="#/repo/docs/gone.md" data-repo-file="docs/gone.md">a gone one</a>.</p>' +
    '<p><img src="" alt="the flow" data-repo-file="docs/flow.png"> <img src="" alt="outside" data-repo-file="../x.png"></p>';

  let scrolled: string[];
  let saved: string[];
  beforeEach(() => {
    scrolled = [];
    saved = [];
    vi.spyOn(Element.prototype, "scrollIntoView").mockImplementation(function (this: Element) { scrolled.push(this.id); });
    let n = 0;
    vi.spyOn(URL, "createObjectURL").mockImplementation(() => "blob:" + ++n);
    vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) { saved.push(this.download); });
    vi.mocked(api).mockImplementation(async (path: string) => {
      switch (path) {
        case "/api/board": return answer(304);
        case "/api/repo/docs/plan.md?rendered": return answer(200, { html: plan });
        case "/api/repo/docs/next.md?rendered": return answer(200, { html: next });
        case "/api/repo/docs/plan.md":
        case "/api/repo/docs/next.md":
        case "/api/repo/docs/build.log": return new Response("line 1\n", { headers: { "Content-Type": "application/octet-stream" } });
        case "/api/repo/docs/flow.png": return new Response(PNG_BYTES, { headers: { "Content-Type": "image/png" } });
        case "/api/tickets/SPD-1": return answer(200, ticketPage({ id: "SPD-1", body_html: body }));
      }
      return answer(404, { error: "no file" });
    });
  });
  afterEach(() => vi.restoreAllMocks());

  const asked = () => vi.mocked(api).mock.calls.map(([p]) => p);
  // prevented clicks el, and says whether the page kept the browser from
  // following it.
  const prevented = (el: { element: Element }) => {
    const e = new MouseEvent("click", { bubbles: true, cancelable: true });
    el.element.dispatchEvent(e);
    return e.defaultPrevented;
  };

  it("shows its images, and says which links lead nowhere, asking nothing for a path out of the repo", async () => {
    const { wrapper } = await show("/ticket/SPD-1");
    await flushPromises();
    const [flow, outside] = wrapper.findAll(".markdown img");
    expect(flow!.attributes("src")).toBe("blob:1");
    expect(outside!.classes()).toContain("missing-file");
    const link = (text: string) => wrapper.findAll(".markdown a").find((a) => a.text() === text)!;
    expect(link("the plan").attributes("href")).toBe("#/repo/docs/plan.md#steps");
    expect(link("a secret").attributes("href")).toBe("../../../etc/passwd"); // as written
    expect(link("a secret").classes()).toContain("missing-file");
    expect(link("a gone one").classes()).toContain("missing-file");
    expect(link("the log").classes()).not.toContain("missing-file");
    expect(asked().filter((p) => p.includes("etc") || p.includes("x.png"))).toEqual([]);
    expect(prevented(link("a secret"))).toBe(true); // it leads nowhere
  });

  it("opens a markdown file over the ticket at the link's part, and follows its links in its place", async () => {
    const { wrapper, router } = await show("/ticket/SPD-1", document.body);
    await flushPromises();
    await wrapper.findAll(".markdown a").find((a) => a.text() === "the plan")!.trigger("click");
    await flushPromises();
    const view = () => wrapper.find(".file-view");
    expect(view().find("h2").text()).toBe("plan.md");
    expect(scrolled).toEqual(["user-content-steps"]);
    expect(router.currentRoute.value.fullPath).toBe("/ticket/SPD-1");
    // Its images show, its parts have their marks, and a link to one of them
    // scrolls there.
    expect(view().find(".markdown img").attributes("src")).toMatch(/^blob:/);
    expect(view().find('[id="user-content-steps"] + .part-link').attributes("href")).toBe("#/repo/docs/plan.md#steps");
    await view().findAll(".markdown a").find((a) => a.text() === "the steps")!.trigger("click");
    expect(scrolled).toEqual(["user-content-steps", "user-content-steps"]);
    expect(router.currentRoute.value.fullPath).toBe("/ticket/SPD-1");
    // A ticket's link leads to the ticket.
    expect(view().findAll(".markdown a").find((a) => a.text() === "SPD-2")!.attributes("href")).toBe("#/ticket/SPD-2");
    // Its link to another markdown file opens that one in its place.
    await view().findAll(".markdown a").find((a) => a.text() === "the next one")!.trigger("click");
    await flushPromises();
    expect(view().find("h2").text()).toBe("next.md");
    expect(view().find(".markdown").html()).toContain("Next");
    // Download saves the one it shows.
    await view().find("button.download").trigger("click");
    await flushPromises();
    expect(saved).toEqual(["next.md"]);
    // Following a link to another page closes it.
    await router.push("/ticket/SPD-2");
    await flushPromises();
    expect(view().exists()).toBe(false);
    wrapper.unmount();
  });

  it("downloads any other file from its link", async () => {
    const { wrapper } = await show("/ticket/SPD-1");
    await flushPromises();
    await wrapper.findAll(".markdown a").find((a) => a.text() === "the log")!.trigger("click");
    await flushPromises();
    expect(saved).toEqual(["build.log"]);
    expect(asked()).toContain("/api/repo/docs/build.log");
  });

  it("shows a markdown file on its own page, at the link's part", async () => {
    const { wrapper, router } = await show("/repo/docs/plan.md#steps");
    await flushPromises();
    const page = wrapper.find(".file-page");
    expect(page.find("h1").text()).toBe("plan.md");
    expect(document.title).toBe("plan.md · sprintdown");
    expect(scrolled).toEqual(["user-content-steps"]);
    expect(page.find(".markdown img").attributes("src")).toMatch(/^blob:/);
    // A part's mark puts its link in the address bar.
    await page.find('[id="user-content-plan"] + .part-link').trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/repo/docs/plan.md#plan");
    expect(scrolled).toEqual(["user-content-steps", "user-content-plan"]);
    expect(document.title).toBe("plan.md · sprintdown"); // still the file's
    // A ticket's link isn't kept from leading there.
    expect(prevented(page.findAll(".markdown a").find((a) => a.text() === "SPD-2")!)).toBe(false);
    // Its link to another markdown file opens that one over the page.
    await page.findAll(".markdown a").find((a) => a.text() === "the next one")!.trigger("click");
    await flushPromises();
    expect(wrapper.find(".file-view h2").text()).toBe("next.md");
  });

  it("says when the link's part isn't in the file", async () => {
    const { wrapper } = await show("/repo/docs/plan.md#gone");
    await flushPromises();
    expect(wrapper.find(".missing-part").text()).toContain("#gone");
    expect(scrolled).toEqual([]);
  });

  it("says a file is missing, and asks nothing for a path out of the repo", async () => {
    let { wrapper } = await show("/repo/docs/gone.md");
    await flushPromises();
    expect(wrapper.find(".file-page").text()).toContain("Missing: docs/gone.md isn't in the repo.");
    expect(wrapper.find(".file-page button.download").exists()).toBe(false);
    wrapper.unmount();
    vi.mocked(api).mockClear();
    ({ wrapper } = await show("/repo/docs/%2E%2E/%2E%2E/secret"));
    await flushPromises();
    expect(wrapper.find(".file-page").text()).toContain("Missing");
    expect(asked().filter((p) => p.startsWith("/api/repo/"))).toEqual([]);
  });
});
