// The pdf module's page code: its buttons on the ticket page and on the
// sprint and epic reports download the PDF from the module's routes.
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory } from "vue-router";
import App from "./App.vue";
import { api } from "./api";
import { forgetModules, setupModules } from "./moduleHost";
import pdf from "./modules/pdf/index";
import { savedName } from "./modules/pdf/download";
import { createAppRouter } from "./router";
import { board } from "./store";
import { answer, historyTicket, localTime as at, testBoard, ticketPage } from "./testdata";

vi.mock("./api", () => ({ api: vi.fn(), post: vi.fn() }));

enableAutoUnmount(afterEach);

let saved: { href: string; download: string }[];

beforeEach(() => {
  forgetModules();
  board.value = { ...testBoard(), modules: ["pdf"] };
  saved = [];
  URL.createObjectURL = vi.fn(() => "blob:pdf");
  URL.revokeObjectURL = vi.fn();
  vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
    saved.push({ href: this.getAttribute("href") ?? "", download: this.download });
  });
  vi.mocked(api).mockReset();
  vi.mocked(api).mockImplementation(async (path) => {
    if (path.startsWith("/api/tickets/")) return answer(200, ticketPage({ id: "SPD-1", title: "Fix the login" }));
    if (path === "/api/mod/pdf/ticket/SPD-1") return new Response("%PDF-1.4", { status: 200, headers: { "Content-Type": "application/pdf" } });
    return answer(304);
  });
});

afterEach(() => vi.restoreAllMocks());

async function showTicket(path = "/ticket/SPD-1") {
  const router = createAppRouter(createMemoryHistory());
  setupModules(router, [pdf]);
  router.push(path);
  await router.isReady();
  const wrapper = mount(App, { global: { plugins: [router] } });
  await flushPromises();
  return wrapper;
}

describe("the pdf module", () => {
  it("downloads the ticket's PDF from its button", async () => {
    const wrapper = await showTicket();
    const button = wrapper.findAll(".module-actions button").find((b) => b.text() === "Download PDF");
    expect(button).toBeDefined();
    await button!.trigger("click");
    await flushPromises();
    expect(api).toHaveBeenCalledWith("/api/mod/pdf/ticket/SPD-1", undefined);
    expect(saved).toEqual([{ href: "blob:pdf", download: "SPD-1.pdf" }]);
    expect(document.querySelector("a[download]")).toBeNull();
  });

  it("says why when the route fails", async () => {
    vi.mocked(api).mockImplementation(async (path) => {
      if (path.startsWith("/api/tickets/")) return answer(200, ticketPage({ id: "SPD-1", title: "Fix the login" }));
      if (path.startsWith("/api/mod/pdf/")) return answer(404, { error: "no ticket SPD-1" });
      return answer(304);
    });
    const wrapper = await showTicket();
    await wrapper.find(".module-actions button").trigger("click");
    await flushPromises();
    expect(saved).toEqual([]);
    expect(wrapper.find(".ticket .banner.error").text()).toBe("Download PDF failed: no ticket SPD-1");
  });

  describe("on the reports", () => {
    const history = {
      head: "h1",
      tickets: [historyTicket("SPD-1", [at(2, 9), { title: "One", status: "todo", sprint: "1", points: 2, epic: "My filters" }])],
    };
    const pdfAnswer = (name: string) =>
      new Response("%PDF-1.4", { status: 200, headers: { "Content-Type": "application/pdf", "Content-Disposition": `attachment; filename=${name}` } });

    beforeEach(() => {
      vi.useFakeTimers({ toFake: ["Date", "setInterval", "clearInterval"] });
      vi.setSystemTime(at(15));
      vi.mocked(api).mockImplementation(async (path) => {
        if (path === "/api/history") return answer(200, history, { ETag: '"h1"' });
        if (path === "/api/mod/pdf/sprint/1") return pdfAnswer("sprint-1.pdf");
        if (path === "/api/mod/pdf/epic/My%20filters") return pdfAnswer("epic-My-filters.pdf");
        return answer(304);
      });
    });
    afterEach(() => vi.useRealTimers());

    it("downloads the sprint's PDF from the sprint report", async () => {
      const wrapper = await showTicket("/reports/sprint/1");
      const button = wrapper.find(".toolbar .module-actions button");
      expect(button.text()).toBe("Download PDF");
      await button.trigger("click");
      await flushPromises();
      expect(api).toHaveBeenCalledWith("/api/mod/pdf/sprint/1", undefined);
      expect(saved).toEqual([{ href: "blob:pdf", download: "sprint-1.pdf" }]);
    });

    it("downloads the epic's PDF from the epic report, named as the route names it", async () => {
      const wrapper = await showTicket("/reports/epic/My%20filters");
      await wrapper.find(".toolbar .module-actions button").trigger("click");
      await flushPromises();
      expect(api).toHaveBeenCalledWith("/api/mod/pdf/epic/My%20filters", undefined);
      expect(saved).toEqual([{ href: "blob:pdf", download: "epic-My-filters.pdf" }]);
    });

    it("says why when the route fails", async () => {
      vi.mocked(api).mockImplementation(async (path) =>
        path === "/api/history" ? answer(200, history, { ETag: '"h1"' }) : path.startsWith("/api/mod/pdf/") ? answer(404, { error: "no sprint 1" }) : answer(304));
      const wrapper = await showTicket("/reports/sprint/1");
      await wrapper.find(".toolbar .module-actions button").trigger("click");
      await flushPromises();
      expect(saved).toEqual([]);
      expect(wrapper.find("main .banner.error").text()).toBe("Download PDF failed: no sprint 1");
    });
  });

  it("reads the file's name from the route's Content-Disposition", () => {
    expect(savedName("attachment; filename=sprint-1.pdf")).toBe("sprint-1.pdf");
    expect(savedName('attachment; filename="epic-x.pdf"')).toBe("epic-x.pdf");
    expect(savedName("attachment")).toBe("");
    expect(savedName(null)).toBe("");
  });
});
