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
//   - a file that isn't there shows as a broken image with its alt text, or a
//     link that says it's missing.
import { api } from "./api";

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
// own copy, and is marked as not saved yet.
export function showFiles(root: HTMLElement, fetcher: Fetcher = api, urls: BlobURLs = URL,
  local: ReadonlyMap<string, LocalFile> = new Map()): () => void {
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
      unsaved(a);
      continue;
    }
    fetcher(fileURL(rel), { method: "HEAD" })
      .then((res) => {
        if (!undone && !res.ok) missingLink(a, rel);
      })
      .catch(() => {}); // can't reach the server: the click says so
  }

  async function onClick(e: MouseEvent) {
    const a = (e.target as Element | null)?.closest?.("a[data-file]") as HTMLAnchorElement | null;
    if (!a || !root.contains(a)) return;
    e.preventDefault();
    const rel = a.dataset.file!;
    const mine = local.get(rel);
    if (mine) {
      save(root.ownerDocument, blobURL(mine.blob), rel.split("/").pop()!);
      return;
    }
    try {
      const res = await fetcher(fileURL(rel));
      if (!res.ok) throw new Error(rel);
      const blob = await res.blob();
      if (undone) return;
      save(root.ownerDocument, blobURL(blob), rel.split("/").pop()!);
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
function save(doc: Document, url: string, name: string) {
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
