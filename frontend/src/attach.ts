// Attaching files in the body's editor, on the ticket page and the New ticket
// form: a file pasted, dropped on the body or picked with the Attach button gets
// its path, files/<hash>/<name>, at once in the page, and its link goes in at
// the cursor. The page keeps its own copy until the body is saved, when the files
// the body links to go with it and land in the same commit (see design.md).
import { computed, nextTick, ref, shallowRef, type Ref } from "vue";
import { fileSize, type LocalFile } from "./files";
import type { Attachment } from "./types";

// MAX_FILE is the most a file can be, as git keeps every version for good, and
// MAX_FILES what the files of one save can come to. The server holds to both.
export const MAX_FILE = 5 * 1024 * 1024;
export const MAX_FILES = 20 * 1024 * 1024;

// NewFile is a file attached in the page and not saved yet.
export interface NewFile extends LocalFile {
  path: string; // in the tickets dir: files/<hash>/<name>
  name: string;
  size: number;
}

// The extension of each image type the page shows, for a pasted one with no name.
const IMAGE_TYPES: Record<string, string> = { "image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/webp": "webp" };

// cleanName is the name a file is kept under: as given, with anything but
// letters, digits, ., - and _ made -, and cut to 100 characters, its extension
// kept. A name that's empty, or only dots, is "file". A pasted image with no name
// is pasted.png, by its type.
export function cleanName(name: string, type = ""): string {
  if (!name && IMAGE_TYPES[type]) return "pasted." + IMAGE_TYPES[type];
  let n = name.replace(/[^A-Za-z0-9._-]/g, "-");
  if (n.length > 100) {
    const dot = n.lastIndexOf(".");
    const ext = dot > 0 && n.length - dot < 100 ? n.slice(dot) : "";
    n = n.slice(0, 100 - ext.length) + ext;
  }
  return /^\.*$/.test(n) ? "file" : n;
}

// shownImage says whether the page shows a file as an image: PNG, JPEG, GIF or
// WebP, by its extension and its first bytes alike, as the server checks. SVG
// isn't one, since it can carry script.
export function shownImage(name: string, head: Uint8Array): boolean {
  const ext = name.slice(name.lastIndexOf(".") + 1).toLowerCase();
  const starts = (sig: number[], at = 0) => sig.every((b, i) => head[at + i] === b);
  const text = (s: string) => [...s].map((c) => c.charCodeAt(0));
  switch (ext) {
    case "png": return starts([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
    case "jpg": case "jpeg": return starts([0xff, 0xd8, 0xff]);
    case "gif": return starts(text("GIF87a")) || starts(text("GIF89a"));
    case "webp": return starts(text("RIFF")) && starts(text("WEBP"), 8);
  }
  return false;
}

// keep is a file as the page keeps it until it's saved, at the path its content
// and cleaned name give it.
export async function keep(file: Blob & { name?: string }): Promise<NewFile> {
  const name = cleanName(file.name ?? "", file.type);
  const bytes = new Uint8Array(await file.arrayBuffer());
  const sum = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes));
  const hash = [...sum.slice(0, 6)].map((b) => b.toString(16).padStart(2, "0")).join("");
  return { path: `files/${hash}/${name}`, name, blob: file, size: bytes.length, image: shownImage(name, bytes.subarray(0, 12)) };
}

// linkFor is the markdown that links a file: an image link for an image the page
// shows, a plain link for anything else, with the file's name as the text.
export function linkFor(f: NewFile): string {
  return `${f.image ? "!" : ""}[${f.name}](${f.path})`;
}

// insertLinks puts links in text in place of start to end, one a line, and
// returns the new text and where the cursor goes, after them.
export function insertLinks(text: string, start: number, end: number, links: string[]): { text: string; cursor: number } {
  const put = links.join("\n");
  return { text: text.slice(0, start) + put + text.slice(end), cursor: start + put.length };
}

// toBase64 is bytes in base64, as the server reads a file in JSON.
export function toBase64(bytes: Uint8Array): string {
  let s = "";
  for (let i = 0; i < bytes.length; i += 0x8000) s += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(s);
}

// SentFile is a file in an edit or create request.
export interface SentFile {
  path: string;
  data: string; // base64
}

// useAttach is the attaching of files to the markdown in text, edited in the
// textarea area: the files not saved yet, by path, and the handlers for paste,
// drop and the Attach button's file input.
export function useAttach(text: Ref<string>, area: Ref<HTMLTextAreaElement | null>) {
  const files = shallowRef<ReadonlyMap<string, NewFile>>(new Map());
  // problem says why a file wasn't added, or a save can't carry the files.
  const problem = ref("");

  async function add(list: Iterable<File>) {
    // Where the cursor is now, as hashing takes a moment.
    const el = area.value;
    const start = el?.selectionStart ?? text.value.length;
    const end = el?.selectionEnd ?? start;
    const all = [...list];
    const big = all.filter((f) => f.size > MAX_FILE);
    const one = big.length === 1;
    problem.value = big.length
      ? `${big.map((f) => f.name || "the pasted file").join(", ")} ${one ? "is" : "are"} over ${fileSize(MAX_FILE)}, the most a file can be, as git keeps every version for good, so ${one ? "it isn't" : "they aren't"} added.`
      : "";
    const kept = await Promise.all(all.filter((f) => f.size <= MAX_FILE).map((f) => keep(f)));
    if (!kept.length) return;
    const next = new Map(files.value);
    for (const f of kept) next.set(f.path, f);
    files.value = next;
    const put = insertLinks(text.value, start, end, kept.map(linkFor));
    text.value = put.text;
    await nextTick();
    if (el && !el.disabled) {
      el.focus();
      el.setSelectionRange(put.cursor, put.cursor);
    }
  }

  // Files pasted, or dropped, go in; text pasted or dropped is left to the browser.
  function onPaste(e: ClipboardEvent) {
    const list = e.clipboardData?.files;
    if (!list?.length) return;
    e.preventDefault();
    void add(list);
  }
  function onDragOver(e: DragEvent) {
    if (e.dataTransfer?.types.includes("Files")) e.preventDefault();
  }
  function onDrop(e: DragEvent) {
    const list = e.dataTransfer?.files;
    if (!list?.length) return;
    e.preventDefault();
    void add(list);
  }
  function onPick(e: Event) {
    const input = e.target as HTMLInputElement;
    if (input.files?.length) void add([...input.files]);
    input.value = ""; // picking the same file again still adds it
  }

  // linked are the files not saved yet that the text links to: the ones a save
  // sends. A file whose link was deleted isn't sent.
  const linked = computed(() => [...files.value.values()].filter((f) => text.value.includes(`(${f.path})`)));
  // listed is linked as the attachment list shows it.
  const listed = computed<Attachment[]>(() => linked.value.map((f) => ({ path: f.path, name: f.name, size: f.size, image: f.image, missing: false })));

  // sending is the files a save sends, or throws when they come to too much.
  async function sending(): Promise<SentFile[]> {
    const total = linked.value.reduce((n, f) => n + f.size, 0);
    if (total > MAX_FILES) {
      throw new Error(`the new files come to ${fileSize(total)}, and one save can carry ${fileSize(MAX_FILES)} at most: save fewer at a time`);
    }
    return Promise.all(linked.value.map(async (f) => ({ path: f.path, data: toBase64(new Uint8Array(await f.blob.arrayBuffer())) })));
  }

  function clear() {
    files.value = new Map();
    problem.value = "";
  }

  return { files, problem, linked, listed, add, onPaste, onDragOver, onDrop, onPick, sending, clear };
}
