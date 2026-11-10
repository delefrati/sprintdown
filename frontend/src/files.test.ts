import { afterEach, describe, expect, it, vi } from "vitest";
import { fileSize, fileURL, MISSING, showFiles, type BlobURLs, type Fetcher } from "./files";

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
