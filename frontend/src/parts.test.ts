import { afterEach, describe, expect, it, vi } from "vitest";
import { findPart, keepInView, KEEP_MS, markParts, partName, partPath, showPart, SHOWN_MS } from "./parts";

// body is a ticket's body as the server renders it, with ids on its parts, and
// links: to a part, as a link to a heading on a git host is, with the address
// percent-encoded, to another ticket, and to another site.
function body(): HTMLElement {
  const root = document.createElement("div");
  root.innerHTML = '<h2 id="user-content-decision-plain-js">Decision: <code>plain JS</code></h2>' +
    "<p>Some text, <strong>bold</strong> in it.</p>" +
    '<p id="user-content-ana-lee-2026-05-29"><strong>Ana Lee, 2026-05-29</strong></p>' +
    '<h3 id="user-content-revisão">Revisão</h3>' +
    '<p>See <a href="#decision-plain-js">the decision</a>, <a href="#revis%C3%A3o">the review</a>, ' +
    '<a href="#/ticket/SPD-2">SPD-2</a> and <a href="https://example.com/#top">a site</a>.</p>';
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

// click clicks a as init says, and says whether the page kept it from the browser.
function click(a: Element, init: MouseEventInit = {}): boolean {
  const e = new MouseEvent("click", { bubbles: true, cancelable: true, ...init });
  a.dispatchEvent(e);
  return e.defaultPrevented;
}

describe("markParts", () => {
  it("puts a link to each part beside it, named for the part", () => {
    const root = body();
    markParts(root, "/ticket/SPD-24", () => {});
    const marks = [...root.querySelectorAll<HTMLAnchorElement>(".part-link")];
    expect(marks.map((a) => a.getAttribute("href"))).toEqual([
      "#/ticket/SPD-24#decision-plain-js",
      "#/ticket/SPD-24#ana-lee-2026-05-29",
      "#/ticket/SPD-24#revisão",
    ]);
    expect(marks.map((a) => a.getAttribute("aria-label"))).toEqual([
      "Link to Decision: plain JS", "Link to Ana Lee, 2026-05-29", "Link to Revisão",
    ]);
    // Beside the part, in a wrapper with it, so the part's text is still only
    // its own: a heading's name, and what's copied.
    expect(marks.map((a) => a.previousElementSibling!.id)).toEqual([
      "user-content-decision-plain-js", "user-content-ana-lee-2026-05-29", "user-content-revisão",
    ]);
    expect(marks.every((a) => a.parentElement!.className === "part" && a.parentElement!.children.length === 2)).toBe(true);
    expect(findPart(root, "decision-plain-js")!.textContent).toBe("Decision: plain JS");
    expect(findPart(root, "ana-lee-2026-05-29")!.querySelector(".part-link")).toBeNull();
    expect(root.querySelectorAll("p:not([id]) + .part-link")).toHaveLength(0);
  });

  it("opens a part on a plain click, and leaves the others to the browser", () => {
    const root = body();
    const open = vi.fn();
    markParts(root, "/ticket/SPD-24", open);
    const mark = root.querySelector<HTMLAnchorElement>("#user-content-ana-lee-2026-05-29 + .part-link")!;
    expect(click(mark)).toBe(true);
    expect(open).toHaveBeenCalledWith("ana-lee-2026-05-29");
    open.mockClear();
    for (const init of [{ ctrlKey: true }, { metaKey: true }, { shiftKey: true }, { altKey: true }, { button: 1 }]) {
      expect(click(mark, init), JSON.stringify(init)).toBe(false);
    }
    expect(open).not.toHaveBeenCalled();
  });

  it("points the body's own links to a part at its link, and opens it on a plain click", () => {
    const root = body();
    const open = vi.fn();
    markParts(root, "/ticket/SPD-24", open);
    const links = [...root.querySelectorAll<HTMLAnchorElement>("p:not([id]) a")];
    expect(links.map((a) => a.getAttribute("href"))).toEqual([
      "#/ticket/SPD-24#decision-plain-js", "#/ticket/SPD-24#revisão", "#/ticket/SPD-2", "https://example.com/#top",
    ]);
    expect(click(links[1]!)).toBe(true);
    expect(open).toHaveBeenCalledWith("revisão");
    open.mockClear();
    expect(click(links[0]!, { ctrlKey: true })).toBe(false);
    // A link to another page is left as it is.
    expect(click(links[2]!)).toBe(false);
    expect(click(links[3]!)).toBe(false);
    expect(open).not.toHaveBeenCalled();
  });

  it("puts the body back as it was", () => {
    const root = body();
    const before = root.innerHTML;
    const open = vi.fn();
    markParts(root, "/ticket/SPD-24", open)();
    expect(root.innerHTML).toBe(before);
    expect(click(root.querySelector('a[href="#decision-plain-js"]')!)).toBe(false);
    expect(open).not.toHaveBeenCalled();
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

describe("keepInView", () => {
  // page is a body with images above its Decision heading and one below it:
  // one the page fills in, with no src yet, one loading, and one loaded.
  function page() {
    const root = document.createElement("div");
    root.innerHTML = '<p><img data-file="files/abc/one.png" alt="one"></p>' +
      '<p><img src="two.png" alt="two"> <img src="three.png" alt="three"></p>' +
      '<h2 id="user-content-decision">Decision</h2><p><img src="below.png" alt="below"></p>';
    document.body.append(root);
    const img = (alt: string) => root.querySelector<HTMLImageElement>(`img[alt="${alt}"]`)!;
    for (const [alt, done] of [["one", true], ["two", false], ["three", true], ["below", false]] as const) {
      Object.defineProperty(img(alt), "complete", { value: done, configurable: true });
    }
    const part = findPart(root, "decision")!;
    const scroll = vi.spyOn(part, "scrollIntoView").mockImplementation(() => {});
    return { root, part, img, scroll };
  }
  const load = (img: HTMLImageElement, type = "load") => img.dispatchEvent(new Event(type));

  it("scrolls the part back to the top each time an image above it loads or fails", () => {
    const { root, part, img, scroll } = page();
    keepInView(part, root);
    load(img("three")); // loaded already
    load(img("below"));
    expect(scroll).not.toHaveBeenCalled();
    load(img("two"));
    expect(scroll).toHaveBeenCalledTimes(1);
    expect(scroll).toHaveBeenCalledWith({ block: "start" });
    load(img("one"), "error"); // filled in, then didn't load
    expect(scroll).toHaveBeenCalledTimes(2);
    // Once they all have, it's done.
    load(img("two"));
    expect(scroll).toHaveBeenCalledTimes(2);
  });

  it("stops as soon as the user scrolls, so it never takes the page from them", () => {
    for (const type of ["wheel", "touchstart", "keydown", "mousedown"]) {
      const { root, part, img, scroll } = page();
      keepInView(part, root);
      window.dispatchEvent(new Event(type));
      load(img("two"));
      expect(scroll, type).not.toHaveBeenCalled();
      root.remove();
    }
  });

  it("stops after a while, and when it's told to", () => {
    vi.useFakeTimers();
    let { root, part, img, scroll } = page();
    keepInView(part, root);
    vi.advanceTimersByTime(KEEP_MS);
    load(img("two"));
    expect(scroll).not.toHaveBeenCalled();
    root.remove();

    ({ root, part, img, scroll } = page());
    keepInView(part, root)();
    load(img("two"));
    expect(scroll).not.toHaveBeenCalled();
  });

  it("has nothing to do when the images above the part have loaded", () => {
    const { root, part, img, scroll } = page();
    img("one").remove();
    img("two").remove();
    const stop = keepInView(part, root);
    window.dispatchEvent(new Event("wheel"));
    load(img("three"));
    expect(scroll).not.toHaveBeenCalled();
    stop();
  });
});
