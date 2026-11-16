// Undo: Ctrl+Z, or Cmd+Z, undoes the last change the page made. Each change's
// answer lists what it wrote, and POST /api/undo sends that back, so the server
// checks it still holds and puts it back in one commit (see design.md).
import { ref, shallowRef, toRaw } from "vue";
import { notices, sendChange, type ChangeAnswer, type Notice } from "./moves";
import { board, pending } from "./store";

// UNDO_PATH is where an undo is sent, the sprint Undo button's too.
export const UNDO_PATH = "/api/undo";

// MAX_UNDO is how many changes the page keeps to undo.
export const MAX_UNDO = 20;

// Undone is a change the page made, newest last in history. undo is what its
// answer listed to send back; a change without one can't be undone this way.
export interface Undone {
  label: string;
  undo?: unknown;
}

// history is the changes the page made since it loaded, across every view.
export const history: Undone[] = [];

// saving counts the changes in flight. Ctrl+Z waits for them.
export const saving = ref(0);

// undoNotice says what the last Ctrl+Z did, shown on every page until dismissed.
export const undoNotice = shallowRef<Notice | null>(null);

// UndoInfo is the part of an answer's undo the page reads.
interface UndoInfo {
  action?: string;
  subject?: string;
  number?: number;
}

// label names a change in the undo's notice: its commit subject, or for a sprint
// action, the sprint and what was done to it.
function label(info: UndoInfo | undefined, done: string): string {
  if (info?.subject) return info.subject;
  if (info?.number) return `Sprint ${info.number}: ${info.action}`;
  return done;
}

// remember keeps a change the page made, once its answer is in. It's called for
// every change sendChange posts that was committed, except an undo.
export function remember(answer: ChangeAnswer | null, done: string): void {
  const info = answer?.undo as UndoInfo | undefined;
  history.push({ label: label(info, done), undo: answer?.undo });
  if (history.length > MAX_UNDO) history.splice(0, history.length - MAX_UNDO);
}

// forget takes an undo out of the history once it's been sent another way, such
// as the sprint notice's Undo button.
export function forget(undo: unknown): void {
  const i = history.findIndex((h) => same(h.undo, undo));
  if (i >= 0) history.splice(i, 1);
}

// same says whether a and b are one undo, one of them perhaps as notices, a
// reactive map, hands it out.
function same(a: unknown, b: unknown): boolean {
  return a !== undefined && toRaw(a) === toRaw(b);
}

// dropNotices removes the sprint notices whose Undo button sends undo.
function dropNotices(undo: unknown): void {
  for (const [key, n] of notices) if (same(n.undo, undo)) notices.delete(key);
}

// undoLast undoes the newest change in the history. Whatever happens, it leaves
// the history, unless the server couldn't be reached, and the notice says how it
// went.
export async function undoLast(): Promise<void> {
  const last = history.pop();
  if (!last) {
    undoNotice.value = { kind: "info", text: "Nothing to undo." };
    return;
  }
  if (!last.undo) {
    undoNotice.value = { kind: "warn", text: `Can't undo ${last.label}: Ctrl+Z doesn't undo that kind of change.` };
    return;
  }
  dropNotices(last.undo);
  const { notice, answer } = await sendChange(UNDO_PATH, last.undo,
    { failed: `Couldn't undo ${last.label}`, done: `Undid ${last.label}` });
  if (notice && !answer) history.push(last); // not reached: it can be tried again
  undoNotice.value = notice ?? { kind: "info", text: `Undid ${last.label}.` };
}

// typing says whether the key goes to a box the user types in, where Ctrl+Z is
// the browser's own undo of the typing.
function typing(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  return target.isContentEditable || target.matches("input, textarea, select");
}

// isUndoKey says whether e is Ctrl+Z or Cmd+Z, without Shift or Alt.
export function isUndoKey(e: KeyboardEvent): boolean {
  return (e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "z";
}

// onUndoKey is the page's keydown: Ctrl+Z undoes the last change, on a board that
// isn't read-only, and not while a dialog or the right-click menu is open or a
// change is being saved.
export function onUndoKey(e: KeyboardEvent): void {
  if (!isUndoKey(e) || typing(e.target) || !board.value || board.value.read_only) return;
  e.preventDefault();
  if (saving.value || pending.size || document.querySelector('[role="dialog"], .selection-menu')) return;
  void undoLast();
}
