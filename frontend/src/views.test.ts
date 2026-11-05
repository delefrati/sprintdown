import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory } from "vue-router";
import App from "./App.vue";
import { api } from "./api";
import { createAppRouter } from "./router";
import { board, NO_TOKEN, offline } from "./store";
import { testBoard, ticketPage } from "./testdata";

vi.mock("./api", () => ({ api: vi.fn() }));

// The board is shared, so a page left mounted would react to the next test's polls.
enableAutoUnmount(afterEach);

function card(wrapper: VueWrapper, id: string) {
  return wrapper.findAll(".card").find((c) => c.find(".card-id").text() === id)!;
}

// show mounts the whole page at path, with the test board loaded.
async function show(path: string) {
  const router = createAppRouter(createMemoryHistory());
  router.push(path);
  await router.isReady();
  const wrapper = mount(App, { global: { plugins: [router] } });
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
  offline.value = "";
  vi.mocked(api).mockReset();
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
    expect(wrapper.find(".sprint-info").text()).toBe("2026-11-02 → 2026-11-13First goal4 tickets · 3 of 6 points done");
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

describe("backlog", () => {
  it("filters from the URL, falling back when a value no longer exists", async () => {
    const { wrapper } = await show("/backlog?sprint=all&owner=ana&epic=gone");
    expect(wrapper.findAll("tbody tr").map((r) => r.find("td").text())).toEqual(["SPD-1"]);
    expect(wrapper.find("tbody tr td:last-child").text()).toBe("SPD-2");
    expect((wrapper.find('select[name="epic"]').element as HTMLSelectElement).value).toBe("");
    expect(wrapper.find(".summary").text()).toBe("1 of 5 tickets · 2 points");
  });

  it("lists every dependency, comma-separated", async () => {
    board.value!.tickets[3]!.depends_on = ["SPD-1", "SPD-2"];
    const { wrapper } = await show("/backlog?sprint=all&status=blocked");
    expect(wrapper.find("tbody tr td:last-child").text()).toBe("SPD-1, SPD-2");
  });

  it("searches the body too, and keeps the filters in the URL", async () => {
    const { wrapper, router } = await show("/backlog?sprint=all");
    await wrapper.find('input[type="search"]').setValue("saved FILTERS");
    await flushPromises();
    expect(router.currentRoute.value.query).toEqual({ sprint: "all", q: "saved FILTERS" });
    expect(wrapper.findAll("tbody tr").map((r) => r.find("td").text())).toEqual(["SPD-1"]);

    await wrapper.find('select[name="sprint"]').setValue("backlog");
    await flushPromises();
    expect(router.currentRoute.value.query).toEqual({ q: "saved FILTERS" });
    expect(wrapper.find("tbody").text()).toBe("No tickets match these filters");

    await wrapper.find("button").trigger("click");
    await flushPromises();
    expect(router.currentRoute.value.fullPath).toBe("/backlog");
    expect(wrapper.findAll("tbody tr").map((r) => r.find("td").text())).toEqual(["SPD-4"]);
  });
});

describe("ticket page", () => {
  it("shows the ticket, what it depends on and what it blocks", async () => {
    vi.mocked(api).mockResolvedValue(new Response(JSON.stringify(ticketPage({
      id: "SPD-1", owner: "ana", points: 2, depends_on: ["SPD-2", "SPD-99"], extra: { team: "web", meta: { a: 1 } },
    }))));
    const { wrapper } = await show("/ticket/SPD-1");
    expect(api).toHaveBeenCalledWith("/api/tickets/SPD-1");
    expect(wrapper.find("h1").text()).toBe("Ticket SPD-1");
    expect(wrapper.find(".crumbs").text()).toBe("Sprint 1 / SPD-1");
    expect(wrapper.findAll(".fields dt").map((d) => d.text())).toEqual(["Status", "Sprint", "Owner", "Points", "Epic", "team", "meta", "File"]);
    expect(wrapper.findAll(".fields dd").map((d) => d.text())).toEqual(["todo", "Sprint 1", "@ana", "2", "—", "web", '{"a":1}', "tickets/SPD-1.md"]);
    const [deps, blocks] = wrapper.findAll(".deps");
    expect(deps!.text()).toBe("SPD-2 Ticket SPD-2 doneSPD-99doesn't exist");
    expect(blocks!.text()).toBe("SPD-4 Ticket SPD-4 todo");
    expect(wrapper.find(".markdown").html()).toContain("<p>Body</p>");
    expect(document.title).toBe("SPD-1 Ticket SPD-1 · sprintdown");
  });

  it("fetches the ticket again only when its own entry changes", async () => {
    vi.mocked(api).mockImplementation(async () => new Response(JSON.stringify(ticketPage({ id: "SPD-1" }))));
    await show("/ticket/SPD-1");
    expect(api).toHaveBeenCalledTimes(1);
    await poll((b) => { b.tickets[0]!.title = "Another ticket changed"; });
    expect(api).toHaveBeenCalledTimes(1);
    await poll((b) => { b.tickets[1]!.body = "This ticket changed"; });
    expect(api).toHaveBeenCalledTimes(2);
  });

  it("says why it couldn't load the ticket", async () => {
    vi.mocked(api).mockResolvedValue(new Response(JSON.stringify({ error: "no ticket SPD-77" }), { status: 404 }));
    const { wrapper } = await show("/ticket/SPD-77");
    expect(wrapper.find("main").text()).toBe("Couldn't load SPD-77: no ticket SPD-77Back to the backlog");
    expect(document.title).toBe("SPD-77 · sprintdown");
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

  it("shows Loading until the first board arrives", async () => {
    board.value = null;
    const { wrapper } = await show("/board");
    expect(wrapper.find("main").text()).toBe("Loading…");
  });
});
