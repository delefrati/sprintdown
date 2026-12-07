// A ticket's parts are its body's headings and the paragraphs that are only
// bold text, such as a comment's **Ana Lee, 2026-05-29**. The server gives each
// an id, PART_PREFIX and a name made from its text as GitHub makes a heading's,
// so a heading called "app" can't take the place of one of the page's own ids
// (see design.md, Ticket files). A link to a part is the ticket's address with
// the name after a second #: #/ticket/SPD-24#decision.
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

// markParts ends each part in root with a mark that links to it, shown on hover
// and on keyboard focus. A plain click calls open with the part's name, for the
// page to put the link in the address bar and scroll there. A click with Ctrl,
// Shift or Cmd, a middle click and a right click are the browser's, so the link
// opens in a new tab or is copied as any link is. It returns a function that
// takes the marks away.
export function markParts(root: ParentNode, id: string, open: (name: string) => void): () => void {
  const marks = parts(root).map((part) => {
    const name = part.id.slice(PART_PREFIX.length);
    const a = document.createElement("a");
    a.className = "part-link";
    a.href = "#" + partPath(id, name);
    a.textContent = "#";
    a.setAttribute("aria-label", "Link to " + (part.textContent ?? "").trim());
    a.addEventListener("click", (e) => {
      if (e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
      e.preventDefault();
      open(name);
    });
    part.append(a);
    return a;
  });
  return () => marks.forEach((a) => a.remove());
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
