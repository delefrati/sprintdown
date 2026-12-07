import { afterEach, describe, expect, it, vi } from "vitest";
import { findPart, markParts, partName, partPath, showPart, SHOWN_MS } from "./parts";

// body is a ticket's body as the server renders it, with ids on its parts.
function body(): HTMLElement {
  const root = document.createElement("div");
  root.innerHTML = '<h2 id="user-content-decision-plain-js">Decision: <code>plain JS</code></h2>' +
    "<p>Some text, <strong>bold</strong> in it.</p>" +
    '<p id="user-content-ana-lee-2026-05-29"><strong>Ana Lee, 2026-05-29</strong></p>' +
    '<h3 id="user-content-revisão">Revisão</h3>';
  document.body.append(root);
  return root;
}

afterEach(() => {
  document.body.replaceChildren();
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("partPath and partName", () => {
  it("put the part's name after the ticket's address", () => {
    expect(partPath("SPD-24", "decision")).toBe("/ticket/SPD-24#decision");
    expect(partPath("SPD-24", "revisão")).toBe("/ticket/SPD-24#revisão");
  });

  it("take the name from a route's hash", () => {
    expect(partName("#decision")).toBe("decision");
    expect(partName("")).toBe("");
  });
});

describe("findPart", () => {
  it("finds a part by its name, and nothing else", () => {
    const root = body();
    expect(findPart(root, "decision-plain-js")?.tagName).toBe("H2");
    expect(findPart(root, "ana-lee-2026-05-29")?.tagName).toBe("P");
    expect(findPart(root, "revisão")?.textContent).toBe("Revisão");
    expect(findPart(root, "decision")).toBeNull();
    expect(findPart(root, "")).toBeNull();
  });

  it("finds only parts in the body, not the page's own ids", () => {
    const root = body();
    const page = document.createElement("div");
    page.id = "app";
    document.body.append(page);
    expect(findPart(root, "app")).toBeNull();
  });
});

describe("markParts", () => {
  it("ends each part with a link to it, named for the part", () => {
    const root = body();
    markParts(root, "SPD-24", () => {});
    const marks = [...root.querySelectorAll<HTMLAnchorElement>(".part-link")];
    expect(marks.map((a) => a.getAttribute("href"))).toEqual([
      "#/ticket/SPD-24#decision-plain-js",
      "#/ticket/SPD-24#ana-lee-2026-05-29",
      "#/ticket/SPD-24#revisão",
    ]);
    expect(marks.map((a) => a.getAttribute("aria-label"))).toEqual([
      "Link to Decision: plain JS", "Link to Ana Lee, 2026-05-29", "Link to Revisão",
    ]);
    expect(marks.map((a) => a.parentElement!.id)).toEqual([
      "user-content-decision-plain-js", "user-content-ana-lee-2026-05-29", "user-content-revisão",
    ]);
    expect(marks.every((a) => a.parentElement!.lastChild === a)).toBe(true);
    expect(root.querySelectorAll("p:not([id]) .part-link")).toHaveLength(0);
  });

  it("opens a part on a plain click, and leaves the others to the browser", () => {
    const root = body();
    const open = vi.fn();
    markParts(root, "SPD-24", open);
    const mark = root.querySelector<HTMLAnchorElement>("#user-content-ana-lee-2026-05-29 .part-link")!;
    const click = (init: MouseEventInit) => {
      const e = new MouseEvent("click", { bubbles: true, cancelable: true, ...init });
      mark.dispatchEvent(e);
      return e.defaultPrevented;
    };
    expect(click({})).toBe(true);
    expect(open).toHaveBeenCalledWith("ana-lee-2026-05-29");
    open.mockClear();
    for (const init of [{ ctrlKey: true }, { metaKey: true }, { shiftKey: true }, { altKey: true }, { button: 1 }]) {
      expect(click(init), JSON.stringify(init)).toBe(false);
    }
    expect(open).not.toHaveBeenCalled();
  });

  it("takes the marks away again", () => {
    const root = body();
    const before = root.innerHTML;
    markParts(root, "SPD-24", () => {})();
    expect(root.innerHTML).toBe(before);
  });
});

describe("showPart", () => {
  it("scrolls the part to the top of the view and marks it for a moment", () => {
    vi.useFakeTimers();
    const part = findPart(body(), "decision-plain-js")!;
    const scroll = vi.spyOn(part, "scrollIntoView");
    showPart(part);
    expect(scroll).toHaveBeenCalledWith({ block: "start" });
    expect(part.classList.contains("part-shown")).toBe(true);
    vi.advanceTimersByTime(SHOWN_MS - 1);
    showPart(part); // shown again: marked for a whole moment from now
    vi.advanceTimersByTime(SHOWN_MS - 1);
    expect(part.classList.contains("part-shown")).toBe(true);
    vi.advanceTimersByTime(1);
    expect(part.classList.contains("part-shown")).toBe(false);
  });
});
