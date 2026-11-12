import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory } from "vue-router";
import { defineComponent, h } from "vue";
import modules from "virtual:sprintdown-modules";
import App from "./App.vue";
import { api } from "./api";
import { forgetModules, setupModules, type PageModule, type Report } from "./moduleHost";
import testEcho from "./modules/test-echo/index";
import { echoed } from "./modules/test-echo/echo";
import { createAppRouter } from "./router";
import { board } from "./store";
import { answer, historyTicket, localTime as at, testBoard, ticketPage } from "./testdata";

vi.mock("./api", () => ({ api: vi.fn(), post: vi.fn() }));

enableAutoUnmount(afterEach);

beforeEach(() => {
  forgetModules();
  echoed.value = null;
  board.value = testBoard();
  vi.mocked(api).mockReset();
  vi.mocked(api).mockImplementation(async (path) => {
    if (path.startsWith("/api/tickets/")) return answer(200, ticketPage({ id: "SPD-1", title: "Fix the login" }));
    if (path === "/api/mod/test-echo/ticket/SPD-1") return answer(200, { board: "shop", id: "SPD-1", title: "Fix the login" });
    return answer(304);
  });
});

// show mounts the whole page at path, with these modules set up, as main.ts
// does.
async function show(path: string, list: PageModule[] = [testEcho]) {
  const router = createAppRouter(createMemoryHistory());
  setupModules(router, list);
  router.push(path);
  await router.isReady();
  const wrapper = mount(App, { global: { plugins: [router] } });
  await flushPromises();
  return { wrapper, router };
}

// switchOn has the next poll say these modules are on.
async function switchOn(...names: string[]) {
  board.value = { ...testBoard(), modules: names };
  await flushPromises();
}

const navText = (w: ReturnType<typeof mount>) => w.findAll("nav a").map((a) => a.text());
const buttons = (w: ReturnType<typeof mount>) => w.findAll(".module-actions button").map((b) => b.text());

describe("modules", () => {
  it("show a module's link, page and ticket button only while the server says it's on", async () => {
    const { wrapper, router } = await show("/ticket/SPD-1");
    expect(navText(wrapper)).not.toContain("Echo");
    expect(buttons(wrapper)).toEqual([]);

    await switchOn("test-echo");
    expect(navText(wrapper)).toContain("Echo");
    expect(buttons(wrapper)).toEqual(["Echo the title"]);
    await router.push("/mod/test-echo");
    await flushPromises();
    expect(wrapper.find(".test-echo h1").text()).toBe("Echo");

    // Off again, with no reload: the link goes, and the page says it's off.
    await switchOn();
    expect(navText(wrapper)).not.toContain("Echo");
    expect(wrapper.find(".test-echo").exists()).toBe(false);
    expect(wrapper.text()).toContain("The test-echo module is off.");
    await router.push("/ticket/SPD-1");
    await flushPromises();
    expect(buttons(wrapper)).toEqual([]);
  });

  it("put a module's links with the plugins' pages", async () => {
    board.value = { ...testBoard(), modules: ["test-echo"] };
    const { wrapper } = await show("/board");
    expect(wrapper.findAll(".nav-group.plugins a").map((a) => a.text())).toEqual(["Echo"]);
  });

  it("call the module's own routes from its button, and open its page", async () => {
    board.value = { ...testBoard(), modules: ["test-echo"] };
    const { wrapper, router } = await show("/ticket/SPD-1");
    await wrapper.find(".module-actions button").trigger("click");
    await flushPromises();
    expect(api).toHaveBeenCalledWith("/api/mod/test-echo/ticket/SPD-1", undefined);
    expect(router.currentRoute.value.path).toBe("/mod/test-echo");
    expect(wrapper.find(".echoed").text()).toBe("SPD-1 on shop: Fix the login");
  });

  it("say when a module's button fails", async () => {
    const failing: PageModule = {
      name: "failing",
      setup: (ctx) => ctx.addTicketAction({ label: "Break", run: () => Promise.reject(new Error("no route")) }),
    };
    board.value = { ...testBoard(), modules: ["failing"] };
    const { wrapper } = await show("/ticket/SPD-1", [failing]);
    await wrapper.find(".module-actions button").trigger("click");
    await flushPromises();
    expect(wrapper.find(".ticket .banner.error").text()).toBe("Break failed: no route");
  });

  it("show a module's report buttons on the sprint and epic reports only while it's on, and say when one fails", async () => {
    vi.useFakeTimers({ toFake: ["Date", "setInterval", "clearInterval"] });
    vi.setSystemTime(at(15));
    try {
      const history = {
        head: "h1",
        tickets: [historyTicket("SPD-1", [at(2, 9), { title: "One", status: "todo", sprint: "1", points: 2, epic: "filters" }])],
      };
      vi.mocked(api).mockImplementation(async (path) => (path === "/api/history" ? answer(200, history, { ETag: '"h1"' }) : answer(304)));
      const asked: Report[] = [];
      let fail = false;
      const reporting: PageModule = {
        name: "reporting",
        setup: (ctx) => ctx.addReportAction({
          label: "Report it",
          run: async (r) => {
            asked.push(r);
            if (fail) throw new Error("nope");
          },
        }),
      };
      const reportButtons = (w: ReturnType<typeof mount>) => w.findAll(".toolbar .module-actions button").map((b) => b.text());

      const { wrapper, router } = await show("/reports/sprint/1", [reporting]);
      expect(wrapper.find(".toolbar .print-button").exists()).toBe(true);
      expect(reportButtons(wrapper)).toEqual([]);
      await switchOn("reporting");
      expect(reportButtons(wrapper)).toEqual(["Report it"]);
      await wrapper.find(".toolbar .module-actions button").trigger("click");
      await flushPromises();
      expect(asked).toEqual([{ kind: "sprint", sprint: "1" }]);

      fail = true;
      await wrapper.find(".toolbar .module-actions button").trigger("click");
      await flushPromises();
      expect(wrapper.find("main .banner.error").text()).toBe("Report it failed: nope");

      // On the list of every epic, there's no epic to give it.
      await router.push("/reports/epic");
      await flushPromises();
      expect(wrapper.find(".toolbar .print-button").exists()).toBe(true);
      expect(reportButtons(wrapper)).toEqual([]);
      fail = false;
      await router.push("/reports/epic/filters");
      await flushPromises();
      await wrapper.find(".toolbar .module-actions button").trigger("click");
      await flushPromises();
      expect(asked.at(-1)).toEqual({ kind: "epic", epic: "filters" });
      expect(wrapper.find("main .banner.error").exists()).toBe(false);

      await switchOn();
      expect(reportButtons(wrapper)).toEqual([]);
    } finally {
      vi.useRealTimers();
    }
  });

  it("refuse a page whose path isn't under the module's", () => {
    const page = defineComponent({ render: () => h("p") });
    const bad = (path: string, nav?: { label: string }): PageModule => ({ name: "bad", setup: (ctx) => ctx.addPage({ path, component: page, nav }) });
    const router = createAppRouter(createMemoryHistory());
    expect(() => setupModules(router, [bad("x")])).toThrow("a page's path starts with /");
    expect(() => setupModules(router, [bad("/:id", { label: "X" })])).toThrow("can't have a parameter");
    setupModules(router, [bad("/:id")]);
    expect(router.resolve("/mod/bad/7").name).toBe("mod:bad:0");
  });

  it("show the server's message about a module this build doesn't have", async () => {
    board.value = { ...testBoard(), modules_message: "module pdf isn't in this build of sprintdown, so it's off" };
    const { wrapper } = await show("/board");
    expect(wrapper.find("#banners").text()).toContain("Module pdf isn't in this build of sprintdown, so it's off.");
  });

  it("are in the build only when it asks for them", () => {
    const env = (globalThis as { process?: { env: Record<string, string | undefined> } }).process?.env;
    const want = (env?.SPRINTDOWN_BUILD_MODULES ?? "").split(",").map((s) => s.trim()).filter(Boolean);
    expect(modules.map((m) => m.name)).toEqual(want);
  });
});
