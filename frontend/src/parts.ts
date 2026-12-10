// A ticket's parts are its body's headings and the paragraphs that are only
// bold text, such as a comment's **Ana Lee, 2026-05-29**. The server gives each
// an id, PART_PREFIX and a name made from its text as GitHub makes a heading's,
// so a heading called "app" can't take the place of one of the page's own ids
// (see design.md, Ticket files). A link to a part is the ticket's address with
// the name after a second #: #/ticket/SPD-24#decision. A markdown file in the
// repo has parts too, named the same way, and linked the same way from its
// page's address: #/repo/docs/plan.md#steps.
import { ticketPath } from "./tickets";

export const PART_PREFIX = "user-content-";

// partPath is the route to the part called name in the ticket with this ID.
export function partPath(id: string, name: string): string {
  return ticketPath(id) + "#" + name;
}

// partName is the name of the part a route's hash leads to, "" for none.
export function partName(hash: string): string {
  return hash.replace(/^#/, "");
}

function parts(root: ParentNode): HTMLElement[] {
  return [...root.querySelectorAll<HTMLElement>(`[id^="${PART_PREFIX}"]`)];
}

// findPart is the part called name in root, or null when it isn't there.
export function findPart(root: ParentNode, name: string): HTMLElement | null {
  return name ? parts(root).find((el) => el.id === PART_PREFIX + name) ?? null : null;
}

// markParts gives each part in root, the page at the route page shows, a mark
// that links to it, shown on hover
// and on keyboard focus. The mark is beside the part, not in it, as on GitHub:
// the two go in a wrapper, and the mark sits in the margin before the part. So
// it's no part of a heading's name for a screen reader, nor of its text when
// it's copied.
//
// It also points the body's own links to a part, such as [see Decision](#decision),
// which lead to that heading on a git host, at the part's link: the page's
// route is in its hash, so #decision alone would lead to no page.
//
// A plain click on either calls open with the part's name, for the page to put
// the link in the address bar and scroll there. A click with Ctrl, Shift or
// Cmd, a middle click and a right click are the browser's, so the link opens in
// a new tab or is copied as any link is. It returns a function that puts root
// back as it was.
export function markParts(root: ParentNode, page: string, open: (name: string) => void): () => void {
  // opens points link a at the part called name, and returns a function that
  // undoes that.
  const opens = (a: HTMLAnchorElement, name: string) => {
    const href = a.getAttribute("href");
    const click = (e: MouseEvent) => {
      if (e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
      e.preventDefault();
      open(name);
    };
    a.href = "#" + page + "#" + name;
    a.addEventListener("click", click);
    return () => {
      a.removeEventListener("click", click);
      if (href === null) a.removeAttribute("href");
      else a.setAttribute("href", href);
    };
  };
  const links = [...root.querySelectorAll<HTMLAnchorElement>('a[href^="#"]')].flatMap((a) => {
    const href = a.getAttribute("href")!;
    const name = href.startsWith("#/") ? "" : linkedName(href.slice(1));
    return name ? [opens(a, name)] : [];
  });
  const wraps = parts(root).map((part) => {
    const a = document.createElement("a");
    a.className = "part-link";
    a.textContent = "#";
    a.setAttribute("aria-label", "Link to " + (part.textContent ?? "").trim());
    opens(a, part.id.slice(PART_PREFIX.length));
    const wrap = document.createElement("div");
    wrap.className = "part";
    part.replaceWith(wrap);
    wrap.append(part, a);
    return () => wrap.replaceWith(part);
  });
  return () => [...wraps, ...links].forEach((undo) => undo());
}

// linkedName is the part's name in a link's #name: a link's address is
// percent-encoded, so #revis%C3%A3o leads to revisão.
function linkedName(s: string): string {
  try {
    return decodeURIComponent(s);
  } catch {
    return s;
  }
}

// SHOWN_MS is how long a part opened by a link stays marked.
export const SHOWN_MS = 2000;

const shownTimers = new WeakMap<HTMLElement, ReturnType<typeof setTimeout>>();

// showPart scrolls part to the top of the view and marks it for a moment, so
// it's easy to spot.
export function showPart(part: HTMLElement) {
  part.scrollIntoView?.({ block: "start" });
  clearTimeout(shownTimers.get(part));
  part.classList.remove("part-shown");
  void part.offsetWidth; // so the mark starts again when it's still on
  part.classList.add("part-shown");
  shownTimers.set(part, setTimeout(() => part.classList.remove("part-shown"), SHOWN_MS));
}

// KEEP_MS is the longest a part opened by a link is kept in view while the
// images above it load.
export const KEEP_MS = 10_000;

// The user's own scrolling, by wheel, touch, key or a drag of the scrollbar.
const USER_SCROLLS = ["wheel", "touchstart", "keydown", "mousedown"] as const;

// keepInView keeps part at the top of the view while the images above it in
// root load: each one that loads, or fails, scrolls it there again. An image
// that loads pushes what's below it down, and not every browser makes up for
// that. An image the page fills in has no src until it's fetched (see files.ts).
// It stops once they all have, after KEEP_MS, or as soon as the user scrolls,
// so it never takes the page from them. It returns a function that stops it.
export function keepInView(part: HTMLElement, root: ParentNode, ms = KEEP_MS): () => void {
  const waiting = new Set([...root.querySelectorAll("img")].filter((img) =>
    part.compareDocumentPosition(img) & Node.DOCUMENT_POSITION_PRECEDING && !(img.getAttribute("src") && img.complete)));
  if (!waiting.size) return () => {};
  const images = [...waiting];
  const settled = (e: Event) => {
    waiting.delete(e.currentTarget as HTMLImageElement);
    part.scrollIntoView?.({ block: "start" });
    if (!waiting.size) stop();
  };
  let stopped = false;
  const stop = () => {
    if (stopped) return;
    stopped = true;
    clearTimeout(timer);
    for (const img of images) {
      img.removeEventListener("load", settled);
      img.removeEventListener("error", settled);
    }
    for (const type of USER_SCROLLS) window.removeEventListener(type, stop, true);
  };
  for (const img of images) {
    img.addEventListener("load", settled);
    img.addEventListener("error", settled);
  }
  for (const type of USER_SCROLLS) window.addEventListener(type, stop, { capture: true, passive: true });
  const timer = setTimeout(stop, ms);
  return stop;
}
