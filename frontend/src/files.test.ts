import { afterEach, describe, expect, it, vi } from "vitest";
import { filePage, fileSize, fileURL, isMarkdown, isServed, isTicketFile, linkPart, MISSING, renderedURL, showFiles, stayOnPage, type BlobURLs, type Fetcher, type OpenedFile } from "./files";

const SHOT = "files/3f9a1c2b7d4e/empty-column.png";
const LOG = "files/9b04e7c1aa52/build.log";

// body is a ticket body as the server renders it, with its links to files kept
// with the ticket marked.
function body(html: string): HTMLElement {
  const root = document.createElement("div");
  root.innerHTML = html;
  document.body.append(root);
  return root;
}

// files answers like GET /api/files/: each path's content and type, and a 404
// for any other.
function files(served: Record<string, { data: string; type: string }>): Fetcher & ReturnType<typeof vi.fn> {
  return vi.fn(async (path: string) => {
    const f = Object.entries(served).find(([rel]) => fileURL(rel) === path)?.[1];
    if (!f) return new Response(JSON.stringify({ error: "no file" }), { status: 404 });
    return new Response(f.data, { status: 200, headers: { "Content-Type": f.type } });
  }) as Fetcher & ReturnType<typeof vi.fn>;
}

// urls hands out blob:1, blob:2, ... and keeps which are freed.
function urls(): BlobURLs & { made: Blob[]; revoked: string[] } {
  const made: Blob[] = [];
  const revoked: string[] = [];
  return {
    made, revoked,
    createObjectURL: (b: Blob) => { made.push(b); return "blob:" + made.length; },
    revokeObjectURL: (u: string) => { revoked.push(u); },
  };
}

const settle = () => new Promise((r) => setTimeout(r, 0));

afterEach(() => { document.body.innerHTML = ""; });

describe("files kept with a ticket", () => {
  it("gives sizes for people to read", () => {
    expect([0, 512, 1024, 1536, 5 * 1024 * 1024].map(fileSize)).toEqual(["0 B", "512 B", "1.0 KB", "1.5 KB", "5.0 MB"]);
  });

  it("asks for each with the path in the tickets dir", () => {
    expect(fileURL(SHOT)).toBe("/api/files/files/3f9a1c2b7d4e/empty-column.png");
  });

  it("shows an image from a blob: URL", async () => {
    const root = body(`<p><img src="" alt="the empty column" data-file="${SHOT}"></p>`);
    const u = urls();
    const fetcher = files({ [SHOT]: { data: "png", type: "image/png" } });
    showFiles(root, fetcher, u);
    await settle();
    expect(fetcher).toHaveBeenCalledWith(fileURL(SHOT));
    const img = root.querySelector("img")!;
    expect(img.getAttribute("src")).toBe("blob:1");
    expect(await u.made[0]!.text()).toBe("png");
    expect(img.classList.contains(MISSING)).toBe(false);
  });

  it("shows a missing image as broken, with its alt text", async () => {
    const root = body(`<img src="" alt="the empty column" data-file="${SHOT}">`);
    showFiles(root, files({}), urls());
    await settle();
    const img = root.querySelector("img")!;
    expect(img.getAttribute("src")).toBe("data:,");
    expect(img.alt).toBe("the empty column");
    expect(img.classList.contains(MISSING)).toBe(true);
    expect(img.title).toContain(SHOT);
  });

  it("doesn't show a file the server sends as a download, such as an SVG", async () => {
    const svg = "files/3f9a1c2b7d4e/logo.svg";
    const root = body(`<img src="" alt="logo" data-file="${svg}">`);
    const u = urls();
    showFiles(root, files({ [svg]: { data: "<svg/>", type: "application/octet-stream" } }), u);
    await settle();
    expect(root.querySelector("img")!.getAttribute("src")).toBe("data:,");
    expect(u.made).toEqual([]);
  });

  it("saves a linked file when clicked, and doesn't open it", async () => {
    const root = body(`<p><a href="${LOG}" data-file="${LOG}">build.log</a></p>`);
    const u = urls();
    const fetcher = files({ [LOG]: { data: "line 1\n", type: "application/octet-stream" } });
    showFiles(root, fetcher, u);
    await settle();
    expect(fetcher).toHaveBeenCalledWith(fileURL(LOG), { method: "HEAD" });

    const saved: { href: string; download: string }[] = [];
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      saved.push({ href: this.getAttribute("href")!, download: this.download });
    });
    const link = root.querySelector("a")!;
    const ev = new MouseEvent("click", { bubbles: true, cancelable: true });
    link.dispatchEvent(ev);
    await settle();
    click.mockRestore();
    expect(ev.defaultPrevented).toBe(true);
    expect(saved).toEqual([{ href: "blob:1", download: "build.log" }]);
    expect(await u.made[0]!.text()).toBe("line 1\n");
    expect(document.querySelectorAll("a[download]")).toHaveLength(0); // the link that saved it is gone
    expect(link.classList.contains(MISSING)).toBe(false);
  });

  it("says a linked file is missing", async () => {
    const root = body(`<p><a href="${LOG}" data-file="${LOG}">build.log</a></p>`);
    showFiles(root, files({}), urls());
    await settle();
    const link = root.querySelector("a")!;
    expect(link.classList.contains(MISSING)).toBe(true);
    expect(root.textContent).toBe("build.log (missing)");

    // Clicking it still saves nothing, and says so once.
    link.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
    await settle();
    expect(root.textContent).toBe("build.log (missing)");
  });

  it("leaves other links and images alone", async () => {
    const root = body(`<a href="https://example.com/a.png">elsewhere</a><img src="../docs/diagram.png" alt="diagram">`);
    const fetcher = files({});
    showFiles(root, fetcher, urls());
    await settle();
    expect(fetcher).not.toHaveBeenCalled();
    const ev = new MouseEvent("click", { bubbles: true, cancelable: true });
    root.querySelector("a")!.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(false);
    expect(root.querySelector("img")!.getAttribute("src")).toBe("../docs/diagram.png");
  });

  it("frees its blob: URLs, stops handling clicks and drops late answers once undone", async () => {
    const other = "files/aaaaaaaaaaaa/later.png";
    const root = body(`<img src="" alt="now" data-file="${SHOT}"><img src="" alt="later" data-file="${other}"><a href="${LOG}" data-file="${LOG}">log</a>`);
    const u = urls();
    let late!: (r: Response) => void;
    const served = files({ [SHOT]: { data: "png", type: "image/png" }, [LOG]: { data: "x", type: "application/octet-stream" } });
    const fetcher = vi.fn((path: string, init?: { method?: string }) =>
      path === fileURL(other) ? new Promise<Response>((r) => { late = r; }) : served(path, init));
    const undo = showFiles(root, fetcher, u);
    await settle();
    undo();
    expect(u.revoked).toEqual(["blob:1"]);

    late(new Response("png", { headers: { "Content-Type": "image/png" } }));
    await settle();
    expect(root.querySelectorAll("img")[1]!.getAttribute("src")).toBe("");
    const ev = new MouseEvent("click", { bubbles: true, cancelable: true });
    root.querySelector("a")!.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(false);
  });
});

describe("a markdown file kept with a ticket", () => {
  const NOTES = "files/5c0ffee12345/notes.md";

  // served answers like GET /api/files/ and its rendered route: the file, and
  // its HTML when the server renders it.
  function served(html: string | null): Fetcher & ReturnType<typeof vi.fn> {
    return vi.fn(async (path: string) => {
      if (path === renderedURL(NOTES)) {
        return html === null ? new Response(JSON.stringify({ error: "isn't UTF-8 text" }), { status: 415 })
          : new Response(JSON.stringify({ html }), { status: 200 });
      }
      if (path === fileURL(NOTES)) return new Response("# Notes\n", { status: 200, headers: { "Content-Type": "application/octet-stream" } });
      return new Response(JSON.stringify({ error: "no file" }), { status: 404 });
    }) as Fetcher & ReturnType<typeof vi.fn>;
  }

  // clicking clicks the root's first link, and gives the files it saved.
  async function clicking(root: HTMLElement): Promise<{ saved: string[]; ev: MouseEvent }> {
    const saved: string[] = [];
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      saved.push(this.download);
    });
    try {
      const ev = new MouseEvent("click", { bubbles: true, cancelable: true });
      root.querySelector("a")!.dispatchEvent(ev);
      await settle();
      return { saved, ev };
    } finally {
      click.mockRestore();
    }
  }

  const link = () => body(`<p><a href="${NOTES}" data-file="${NOTES}">notes.md</a></p>`);

  it("is one by its name, in any case", () => {
    expect(["notes.md", "NOTES.MD", "spec.markdown", "a.Markdown"].every(isMarkdown)).toBe(true);
    expect(["notes.txt", "notes.md.txt", "md", "notes.mdx"].some(isMarkdown)).toBe(false);
    expect(renderedURL(NOTES)).toBe("/api/files/files/5c0ffee12345/notes.md/rendered");
  });

  it("opens rendered, and isn't saved", async () => {
    const root = link();
    const fetcher = served("<h1>Notes</h1>");
    const opened: OpenedFile[] = [];
    showFiles(root, fetcher, urls(), new Map(), (f) => opened.push(f));
    const { saved, ev } = await clicking(root);
    expect(ev.defaultPrevented).toBe(true);
    expect(fetcher).toHaveBeenCalledWith(renderedURL(NOTES));
    expect(opened).toEqual([{ rel: NOTES, name: "notes.md", html: "<h1>Notes</h1>", local: undefined, opener: root.querySelector("a") }]);
    expect(saved).toEqual([]);
  });

  it("is saved when the server won't render it, such as a binary named notes.md", async () => {
    const root = link();
    const opened: OpenedFile[] = [];
    showFiles(root, served(null), urls(), new Map(), (f) => opened.push(f));
    const { saved } = await clicking(root);
    expect(opened).toEqual([]);
    expect(saved).toEqual(["notes.md"]);
  });

  it("is saved where there's nowhere to open it", async () => {
    const root = link();
    const fetcher = served("<h1>Notes</h1>");
    showFiles(root, fetcher, urls());
    const { saved } = await clicking(root);
    expect(saved).toEqual(["notes.md"]);
    expect(fetcher).not.toHaveBeenCalledWith(renderedURL(NOTES));
  });

  it("opens from the page's own copy, rendered through the preview, when it isn't saved yet", async () => {
    const root = link();
    const fetcher = served(null);
    const preview = vi.fn(async () => new Response(JSON.stringify({ html: "<h1>Mine</h1>" }), { status: 200 }));
    const mine = { blob: new Blob(["# Mine\n"]), image: false };
    const opened: OpenedFile[] = [];
    showFiles(root, fetcher, urls(), new Map([[NOTES, mine]]), (f) => opened.push(f), preview);
    await clicking(root);
    expect(preview).toHaveBeenCalledWith("# Mine\n");
    expect(opened.map((f) => [f.html, f.local])).toEqual([["<h1>Mine</h1>", mine]]);
    expect(fetcher).not.toHaveBeenCalledWith(renderedURL(NOTES));
  });

  it("saves the page's own copy that isn't UTF-8, without rendering it", async () => {
    const root = link();
    const preview = vi.fn();
    const opened: OpenedFile[] = [];
    showFiles(root, served(null), urls(), new Map([[NOTES, { blob: new Blob([new Uint8Array([0xff, 0xfe, 0])]), image: false }]]),
      (f) => opened.push(f), preview);
    const { saved } = await clicking(root);
    expect(preview).not.toHaveBeenCalled();
    expect(opened).toEqual([]);
    expect(saved).toEqual(["notes.md"]);
  });

  it("isn't opened when it's missing, and says so", async () => {
    const root = body(`<p><a href="files/0123456789ab/gone.md" data-file="files/0123456789ab/gone.md">gone.md</a></p>`);
    const opened: OpenedFile[] = [];
    showFiles(root, served("<h1>Notes</h1>"), urls(), new Map(), (f) => opened.push(f));
    await settle();
    expect(root.textContent).toContain("(missing)");
    await clicking(root);
    expect(opened).toEqual([]);
  });
});

describe("a file's own page", () => {
  it("is at #/file/<path>, for paths the server serves only", () => {
    expect(filePage(LOG)).toBe("#/file/files/9b04e7c1aa52/build.log");
    expect(isTicketFile(LOG)).toBe(true);
    for (const p of ["files/9b04e7c1aa52/../../board", "files/9b04e7c1aa52/..", "files/9B04E7C1AA52/a.log",
      "files/9b04e7c1aa5/a.log", "other/9b04e7c1aa52/a.log", "files/9b04e7c1aa52/a b.log", "files/9b04e7c1aa52/a/b"]) {
      expect(isTicketFile(p), p).toBe(false);
    }
  });

  it("is where a link to a file points, except one not saved yet, which has none", async () => {
    const root = body(`<p><a href="${LOG}" data-file="${LOG}">build.log</a> <a href="${SHOT}" data-file="${SHOT}">new</a></p>`);
    showFiles(root, files({ [LOG]: { data: "line 1\n", type: "application/octet-stream" } }), urls(),
      new Map([[SHOT, { blob: new Blob(["png"]), image: true }]]));
    const [saved, mine] = root.querySelectorAll("a");
    expect(saved!.getAttribute("href")).toBe("#/file/" + LOG);
    expect(mine!.getAttribute("href")).toBe(SHOT);
  });

  it("is opened by the browser on a click with Ctrl, Shift or Cmd", async () => {
    const root = body(`<p><a href="${LOG}" data-file="${LOG}">build.log</a></p>`);
    const fetcher = files({ [LOG]: { data: "line 1\n", type: "application/octet-stream" } });
    showFiles(root, fetcher, urls());
    await settle();
    fetcher.mockClear();
    for (const mod of [{ ctrlKey: true }, { shiftKey: true }, { metaKey: true }]) {
      const ev = new MouseEvent("click", { bubbles: true, cancelable: true, ...mod });
      root.querySelector("a")!.dispatchEvent(ev);
      expect(ev.defaultPrevented, JSON.stringify(mod)).toBe(false);
    }
    await settle();
    expect(fetcher).not.toHaveBeenCalled();
  });
});

describe("a file elsewhere in the repo", () => {
  it("is named by its path in the repo with a / before it, and asked for at /api/repo/", () => {
    expect(fileURL("/docs/my plan.md")).toBe("/api/repo/docs/my%20plan.md");
    expect(renderedURL("/docs/plan.md")).toBe("/api/repo/docs/plan.md?rendered");
    expect(filePage("/docs/my plan.md")).toBe("#/repo/docs/my%20plan.md");
    expect(renderedURL(SHOT)).toBe("/api/files/" + SHOT + "/rendered"); // a ticket's, as before
  });

  it("is asked for only at a path in the repo", () => {
    for (const ok of ["/docs/plan.md", "/README.md", "/a/.hidden", "/docs/my plan.md"]) expect(isServed(ok), ok).toBe(true);
    for (const no of ["/", "/../x", "/docs/../x", "/./x", "/docs/", "/docs//x", "/x\0"]) expect(isServed(no), no).toBe(false);
  });

  it("shows its images and checks its links, and asks nothing for a path out of the repo", async () => {
    const root = body('<p><img src="" alt="flow" data-repo-file="docs/flow.png"> <img src="" alt="out" data-repo-file="../x.png"></p>' +
      '<p><a href="#/repo/docs/plan.md#steps" data-repo-file="docs/plan.md">plan</a> <a href="#/repo/docs/gone.md" data-repo-file="docs/gone.md">gone</a> ' +
      '<a href="../../x.md" data-repo-file="../x.md">out</a></p>');
    const fetcher = files({ "/docs/flow.png": { data: "png", type: "image/png" }, "/docs/plan.md": { data: "# Plan", type: "application/octet-stream" } });
    showFiles(root, fetcher, urls());
    await settle();
    const [flow, out] = root.querySelectorAll("img");
    expect(flow!.src).toBe("blob:1");
    expect(out!.classList.contains(MISSING)).toBe(true);
    const [plan, gone, outLink] = root.querySelectorAll("a");
    expect(plan!.getAttribute("href")).toBe("#/repo/docs/plan.md#steps"); // the server's, with its part
    expect(plan!.classList.contains(MISSING)).toBe(false);
    expect(gone!.classList.contains(MISSING)).toBe(true);
    expect(outLink!.getAttribute("href")).toBe("../../x.md");
    expect(outLink!.classList.contains(MISSING)).toBe(true);
    expect(outLink!.title).toBe("Missing: ../x.md isn't in the repo");
    expect(fetcher.mock.calls.map(([p]) => p).filter((p: string) => p.includes("x."))).toEqual([]);
  });

  it("opens a markdown file at its link's part", async () => {
    const root = body('<a href="#/repo/docs/plan.md#revis%C3%A3o" data-repo-file="docs/plan.md">plan</a>');
    const fetcher = vi.fn(async (path: string) => path === "/api/repo/docs/plan.md?rendered"
      ? new Response(JSON.stringify({ html: "<h1>Plan</h1>" })) : new Response("", { status: 200 })) as unknown as Fetcher;
    const opened: OpenedFile[] = [];
    showFiles(root, fetcher, urls(), new Map(), (f) => opened.push(f));
    await settle();
    root.querySelector("a")!.click();
    await settle();
    expect(opened.map(({ rel, name, html, part }) => ({ rel, name, html, part })))
      .toEqual([{ rel: "/docs/plan.md", name: "plan.md", html: "<h1>Plan</h1>", part: "revisão" }]);
    expect(linkPart(root.querySelector("a")!)).toBe("revisão");
  });

  it("follows the board's links from a rendered file, and keeps others from leading nowhere", () => {
    const root = body('<a href="#/ticket/SPD-2">ticket</a><a href="#/repo/docs/x.md">doc</a><a href="x.md">as written</a>');
    root.addEventListener("click", stayOnPage);
    const prevented = (a: Element) => {
      const e = new MouseEvent("click", { bubbles: true, cancelable: true });
      a.dispatchEvent(e);
      return e.defaultPrevented;
    };
    expect([...root.querySelectorAll("a")].map(prevented)).toEqual([false, false, true]);
  });
});
