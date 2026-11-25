// Files kept with a ticket, in <tickets_dir>/files/<hash>/<name>, show in its
// body. The server marks the body's links and images that point to one with
// data-file, the file's path in the tickets dir, and leaves an image's src
// empty. An <img> or a link can't send the token, so the page fetches each file
// with it:
//
//   - an image that the server sends as an image shows from a blob: URL;
//   - any other link saves the file when clicked, through a link with
//     download, and never opens it: a blob: URL has the page's origin, so an
//     HTML or SVG file opened there could read the token;
//   - a link points to the file's own page, #/file/<path>, so opened on its own,
//     such as in a new tab, it shows the file there (see FilePage.vue); a
//     click with Ctrl, Shift or Cmd is left to the browser for that;
//   - a link to a markdown file opens it rendered, when showFiles is given
//     somewhere to open it: the server renders it, as it renders a body, and a
//     file it won't render, such as a binary named notes.md, is saved instead;
//   - a file that isn't there shows as a broken image with its alt text, or a
//     link that says it's missing.
import { api, post } from "./api";

export type Fetcher = (path: string, init?: { method?: string }) => Promise<Response>;

// BlobURLs makes and frees blob: URLs; URL in the browser.
export interface BlobURLs {
  createObjectURL(blob: Blob): string;
  revokeObjectURL(url: string): void;
}

// fileURL is the API path that serves the file at rel in the tickets dir.
export function fileURL(rel: string): string {
  return "/api/files/" + rel.split("/").map(encodeURIComponent).join("/");
}

// filePage is the page's address for the file at rel, which shows it on its own.
export function filePage(rel: string): string {
  return "#/file/" + rel;
}

// isTicketFile says whether rel is a path the server serves a file kept with a
// ticket at, files/<12 hex>/<name>, as the server checks it. Anything else isn't
// asked for: a path with .. in it would reach another API route.
export function isTicketFile(rel: string): boolean {
  return /^files\/[0-9a-f]{12}\/[A-Za-z0-9._-]{1,100}$/.test(rel) && !/^\.+$/.test(fileName(rel));
}

// stayOnPage keeps a click on a relative link in a rendered markdown file from
// leaving the page: the file's folder isn't the tickets dir, so it leads nowhere.
// Links with a scheme or a host of their own are followed.
export function stayOnPage(e: MouseEvent) {
  const a = (e.target as Element | null)?.closest?.("a[href]");
  const href = a?.getAttribute("href") ?? "";
  if (a && !href.startsWith("//") && !/^[a-z][a-z0-9+.-]*:/i.test(href)) e.preventDefault();
}

// renderedURL is the API path that answers the markdown file at rel rendered.
export function renderedURL(rel: string): string {
  return fileURL(rel) + "/rendered";
}

// isMarkdown says whether the page opens a file rendered, by its name: one ending
// in .md or .markdown, in any case.
export function isMarkdown(name: string): boolean {
  return /\.(md|markdown)$/i.test(name);
}

// Previewer renders a markdown file's text as the server renders a file kept
// with a ticket; POST /api/preview with "file".
export type Previewer = (text: string) => Promise<Response>;

const previewFile: Previewer = (text) => post("/api/preview", { body: text, file: true });

// renderFile is the HTML of the markdown file at rel, as the server renders it,
// or null when it isn't one the page shows, such as one that isn't UTF-8 or
// isn't there: that one is saved instead, as any other file is. A file the page
// has its own copy of, in local, is rendered from that copy.
export async function renderFile(rel: string, local?: LocalFile, fetcher: Fetcher = api,
  preview: Previewer = previewFile): Promise<string | null> {
  try {
    let res: Response;
    if (local) {
      const text = new TextDecoder("utf-8", { fatal: true }).decode(await local.blob.arrayBuffer());
      res = await preview(text);
    } else {
      res = await fetcher(renderedURL(rel));
    }
    if (!res.ok) return null;
    const ans = await res.json();
    return typeof ans.html === "string" ? ans.html : null;
  } catch {
    return null; // not UTF-8, or can't reach the server: saving it says so
  }
}

// fetchFile is the content of the file at rel, from the page's own copy in
// local when it has one. It throws when the file can't be fetched.
export async function fetchFile(rel: string, local?: LocalFile, fetcher: Fetcher = api): Promise<Blob> {
  if (local) return local.blob;
  const res = await fetcher(fileURL(rel));
  if (!res.ok) throw new Error(rel);
  return res.blob();
}

// fileName is the name of the file at rel, its path's last part.
export function fileName(rel: string): string {
  return rel.split("/").pop()!;
}

// OpenedFile is a markdown file opened rendered from a link: its path in the
// tickets dir, its name, its HTML, the page's own copy when it isn't saved yet,
// and the link it opened from, which has the focus back when it closes.
export interface OpenedFile {
  rel: string;
  name: string;
  html: string;
  local?: LocalFile;
  opener: HTMLElement;
}

// fileSize is a file's size for people to read, such as 512 B, 1.5 KB or 2.3 MB.
export function fileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

// MISSING is the class of an image or link whose file isn't there.
export const MISSING = "missing-file";

// UNSAVED is the class of an image or link to a file the page has and hasn't
// saved yet, such as one just pasted in the body's editor.
export const UNSAVED = "unsaved-file";

// LocalFile is the page's own copy of a file not saved yet: its content, and
// whether it shows as an image.
export interface LocalFile {
  blob: Blob;
  image: boolean;
}

// showFiles fills in the files root's body links to, and returns what undoes
// it: it frees the blob: URLs and stops handling clicks. Answers that come
// after that are dropped. A file in local, by its path, comes from the page's
// own copy, and is marked as not saved yet. With open, a link to a markdown file
// opens it rendered there instead of saving it.
export function showFiles(root: HTMLElement, fetcher: Fetcher = api, urls: BlobURLs = URL,
  local: ReadonlyMap<string, LocalFile> = new Map(), open?: (f: OpenedFile) => void,
  preview: Previewer = previewFile): () => void {
  let undone = false;
  const made: string[] = [];
  const blobURL = (blob: Blob) => {
    const u = urls.createObjectURL(blob);
    made.push(u);
    return u;
  };

  for (const img of root.querySelectorAll<HTMLImageElement>("img[data-file]")) {
    const rel = img.dataset.file!;
    const mine = local.get(rel);
    if (mine) {
      unsaved(img);
      if (mine.image) img.src = blobURL(mine.blob);
      else brokenImage(img, rel, "it isn't an image the page shows");
      continue;
    }
    fetcher(fileURL(rel))
      .then(async (res) => {
        if (!res.ok || !(res.headers.get("Content-Type") ?? "").startsWith("image/")) throw new Error(rel);
        const blob = await res.blob();
        if (!undone) img.src = blobURL(blob);
      })
      .catch(() => {
        if (!undone) brokenImage(img, rel);
      });
  }

  const links = [...root.querySelectorAll<HTMLAnchorElement>("a[data-file]")];
  for (const a of links) {
    const rel = a.dataset.file!;
    if (local.has(rel)) {
      unsaved(a); // not on the server yet, so it has no page
      continue;
    }
    a.setAttribute("href", filePage(rel));
    fetcher(fileURL(rel), { method: "HEAD" })
      .then((res) => {
        if (!undone && !res.ok) missingLink(a, rel);
      })
      .catch(() => {}); // can't reach the server: the click says so
  }

  async function onClick(e: MouseEvent) {
    const a = (e.target as Element | null)?.closest?.("a[data-file]") as HTMLAnchorElement | null;
    if (!a || !root.contains(a)) return;
    const rel = a.dataset.file!;
    const mine = local.get(rel);
    // Opening the file's page in a new tab or window is the browser's.
    if (!mine && (e.ctrlKey || e.metaKey || e.shiftKey || e.button !== 0)) return;
    e.preventDefault();
    const name = fileName(rel);
    if (open && isMarkdown(name) && !a.classList.contains(MISSING)) {
      const html = await renderFile(rel, mine, fetcher, preview);
      if (undone) return;
      if (html !== null) {
        open({ rel, name, html, local: mine, opener: a });
        return;
      }
    }
    try {
      const blob = await fetchFile(rel, mine, fetcher);
      if (undone) return;
      save(root.ownerDocument, blobURL(blob), name);
    } catch {
      if (!undone) missingLink(a, rel);
    }
  }
  root.addEventListener("click", onClick);

  return () => {
    undone = true;
    root.removeEventListener("click", onClick);
    for (const u of made) urls.revokeObjectURL(u);
  };
}

// save downloads the file at a blob: URL as name, through a link with download,
// which saves it and doesn't open it.
export function save(doc: Document, url: string, name: string) {
  const a = doc.createElement("a");
  a.href = url;
  a.download = name;
  a.hidden = true;
  doc.body.append(a);
  a.click();
  a.remove();
}

// brokenImage shows img as an image that didn't load, with its alt text: an
// empty data: URL is one the CSP allows and that never loads.
function brokenImage(img: HTMLImageElement, rel: string, why = "") {
  img.classList.add(MISSING);
  img.title = why ? `Not shown: ${why}` : `Missing: ${rel} isn't in the repo`;
  img.src = "data:,";
}

// missingLink says on the link that its file isn't there.
function missingLink(a: HTMLAnchorElement, rel: string) {
  if (a.classList.contains(MISSING)) return;
  a.classList.add(MISSING);
  a.title = `Missing: ${rel} isn't in the repo`;
  const note = a.ownerDocument.createElement("span");
  note.className = "muted";
  note.textContent = " (missing)";
  a.after(note);
}

// unsaved marks an image or link to a file the page hasn't saved yet.
function unsaved(el: HTMLElement) {
  el.classList.add(UNSAVED);
  el.title = "Not saved yet: it's committed with the body";
}
