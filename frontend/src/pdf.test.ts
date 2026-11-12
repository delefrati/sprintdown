// The pdf module's page code: its button on the ticket page downloads the
// ticket's PDF from the module's route.
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMemoryHistory } from "vue-router";
import App from "./App.vue";
import { api } from "./api";
import { forgetModules, setupModules } from "./moduleHost";
import pdf from "./modules/pdf/index";
import { createAppRouter } from "./router";
import { board } from "./store";
import { answer, testBoard, ticketPage } from "./testdata";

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

async function showTicket() {
  const router = createAppRouter(createMemoryHistory());
  setupModules(router, [pdf]);
  router.push("/ticket/SPD-1");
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
});
