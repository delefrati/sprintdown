// Undo: Ctrl+Z, or Cmd+Z, undoes the last change the page made, and Ctrl+Shift+Z,
// Cmd+Shift+Z or Ctrl+Y redoes the last one undone. Each change's answer lists what
// it wrote, and POST /api/undo sends that back, so the server checks it still holds
// and puts it back in one commit; an undo's answer lists the same the other way, to
// redo it (see design.md).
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

// redos is the changes undone, newest last, which a redo makes again. A new change
// clears it.
export const redos: Undone[] = [];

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
  keep({ label: label(info, done), undo: answer?.undo });
  redos.length = 0;
}

// keep puts a change on the history, the oldest falling off past MAX_UNDO.
function keep(h: Undone): void {
  history.push(h);
  if (history.length > MAX_UNDO) history.splice(0, history.length - MAX_UNDO);
}

// undid puts a change just undone on the redo list, with what the undo's answer
// lists to make it again. The sprint notice's Undo button calls it too.
export function undid(label: string, answer: ChangeAnswer | null): void {
  if (answer?.undo) redos.push({ label, undo: answer.undo });
}

// labelOf names the change an undo is for, as the history does.
export function labelOf(undo: unknown): string {
  return label(undo as UndoInfo, "it");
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
// went. Once undone, it can be redone.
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
  undid(last.label, answer);
  undoNotice.value = notice ?? { kind: "info", text: `Undid ${last.label}.` };
}

// redoLast makes the last change undone again, as undoLast undoes one, and puts
// it back on the history, to undo again.
export async function redoLast(): Promise<void> {
  const last = redos.pop();
  if (!last) {
    undoNotice.value = { kind: "info", text: "Nothing to redo." };
    return;
  }
  const { notice, answer } = await sendChange(UNDO_PATH, last.undo,
    { failed: `Couldn't redo ${last.label}`, done: `Redid ${last.label}` });
  if (notice && !answer) redos.push(last);
  if (answer?.undo) keep({ label: last.label, undo: answer.undo });
  undoNotice.value = notice ?? { kind: "info", text: `Redid ${last.label}.` };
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

// isRedoKey says whether e is Ctrl+Shift+Z, Cmd+Shift+Z or Ctrl+Y.
export function isRedoKey(e: KeyboardEvent): boolean {
  if (e.altKey || !(e.ctrlKey || e.metaKey)) return false;
  const key = e.key.toLowerCase();
  return (e.shiftKey && key === "z") || (e.ctrlKey && !e.shiftKey && key === "y");
}

// onUndoKey is the page's keydown: Ctrl+Z undoes the last change, and the redo
// keys redo the last one undone, on a board that isn't read-only, and not while a
// dialog or the right-click menu is open or a change is being saved.
export function onUndoKey(e: KeyboardEvent): void {
  const redo = isRedoKey(e);
  if (!(redo || isUndoKey(e)) || typing(e.target) || !board.value || board.value.read_only) return;
  e.preventDefault();
  if (saving.value || pending.size || document.querySelector('[role="dialog"], .selection-menu')) return;
  void (redo ? redoLast() : undoLast());
}
