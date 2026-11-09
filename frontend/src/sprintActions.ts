// Closing and starting sprints from the board: the dates a dialog suggests, what
// happens to the tickets, and the backlog tickets it offers. The server edits the
// lines, checks, commits and pushes (POST /api/sprints/run, see design.md).
import { isCancelled, isDone, isEpic, points, waitingOn } from "./tickets";
import type { Board, Sprint, Ticket } from "./types";

// A day is a date as the sprints file has it, YYYY-MM-DD, worked out without time
// zones so a day never moves.
const toUTC = (day: string) => Date.parse(day + "T00:00:00Z");
const DAY_MS = 86_400_000;

export function addDays(day: string, n: number): string {
  return new Date(toUTC(day) + n * DAY_MS).toISOString().slice(0, 10);
}

// sprintDays is how many days a sprint runs, counting both ends.
export const sprintDays = (start: string, end: string) => Math.round((toUTC(end) - toUTC(start)) / DAY_MS) + 1;

// localDay is the date on this computer.
export function localDay(now: Date): string {
  const two = (n: number) => String(n).padStart(2, "0");
  return `${now.getFullYear()}-${two(now.getMonth() + 1)}-${two(now.getDate())}`;
}

export const activeSprint = (b: Board) => b.sprints.find((s) => s.state === "active");

// firstPlanned is the next sprint to start: the first planned one by start.
export function firstPlanned(b: Board): Sprint | undefined {
  return b.sprints.filter((s) => s.state === "planned").sort((x, y) => x.start.localeCompare(y.start))[0];
}

// lastClosed is the sprint that can be reopened: the highest-numbered closed one.
export function lastClosed(b: Board): Sprint | undefined {
  return b.sprints.filter((s) => s.state === "closed").sort((x, y) => y.number - x.number)[0];
}

// closingEnd is the end a sprint gets when it closes today: yesterday, so its dates
// say when it ran, but never before its start.
export function closingEnd(sp: Sprint, today: string): string {
  const yesterday = addDays(today, -1);
  return yesterday < sp.start ? sp.start : yesterday;
}

// NextSprint is the sprint that starts, as the dialog first shows it.
export interface NextSprint {
  number: number;
  planned: boolean;
  start: string;
  end: string;
  goal: string;
}

// NEW_SPRINT_DAYS is how long a new sprint runs when there's none to go by.
const NEW_SPRINT_DAYS = 14;

// nextSprint is what starts next: the first planned sprint, keeping its length and
// goal, or else a new one as long as the last. It starts the day after closing's end,
// or today with none closing.
export function nextSprint(b: Board, closing: Sprint | undefined, today: string): NextSprint {
  const start = closing ? addDays(closingEnd(closing, today), 1) : today;
  const planned = firstPlanned(b);
  if (planned) {
    return { number: planned.number, planned: true, start, end: addDays(start, sprintDays(planned.start, planned.end) - 1), goal: planned.goal };
  }
  const last = [...b.sprints].sort((x, y) => y.number - x.number)[0];
  const days = last ? sprintDays(last.start, last.end) : NEW_SPRINT_DAYS;
  return { number: last ? last.number + 1 : 1, planned: false, start, end: addDays(start, days - 1), goal: "" };
}

const isOpen = (b: Board, t: Ticket) => !isEpic(t) && !isDone(b, t.status) && !isCancelled(b, t.status);
const inSprint = (b: Board, sprint: string) => b.tickets.filter((t) => t.sprint === sprint && !isEpic(t) && !isCancelled(b, t.status));

// openTickets are a sprint's tickets that aren't finished: the ones a close moves.
export const openTickets = (b: Board, sprint: string) => b.tickets.filter((t) => t.sprint === sprint && isOpen(b, t));

// sprintCounts says how many of a sprint's tickets and points are done and open.
export function sprintCounts(b: Board, sprint: string) {
  const all = inSprint(b, sprint);
  const done = all.filter((t) => isDone(b, t.status));
  const open = all.filter((t) => !isDone(b, t.status));
  return { doneTickets: done.length, donePoints: points(done), openTickets: open.length, openPoints: points(open) };
}

// sprintPoints is the points already in a sprint, finished or not.
export const sprintPoints = (b: Board, sprint: string) => points(inSprint(b, sprint));

// lastFinishedPoints is what the last finished sprint got done, as a guide for how
// much to pick: closing, when one is closing, or else the last closed one. It's null
// with no finished sprint to go by.
export function lastFinishedPoints(b: Board, closing: Sprint | undefined): number | null {
  const sp = closing ?? lastClosed(b);
  return sp ? sprintCounts(b, String(sp.number)).donePoints : null;
}

// Candidate is a backlog ticket the dialog offers. waits is what it's waiting on
// besides the tickets picked, and it can only be picked with nothing there.
export interface Candidate {
  ticket: Ticket;
  waits: string[];
}

// candidates are the open backlog tickets, in the order given, the board's, each with
// what it waits on once the picked ones are counted as coming.
export function candidates(b: Board, backlog: Ticket[], picked: ReadonlySet<string>): Candidate[] {
  const statusOf = new Map(b.tickets.map((t) => [t.id, t.status]));
  return backlog.filter((t) => isOpen(b, t)).map((ticket) => ({
    ticket,
    waits: waitingOn(b, ticket.depends_on, (id) => statusOf.get(id)).filter((d) => !picked.has(d)),
  }));
}

// keepPickable drops picked tickets that can't stay, as when one they wait on was
// unpicked, until it settles.
export function keepPickable(b: Board, backlog: Ticket[], picked: ReadonlySet<string>): Set<string> {
  const kept = new Set(picked);
  for (let changed = true; changed;) {
    changed = false;
    for (const c of candidates(b, backlog, kept)) {
      if (kept.has(c.ticket.id) && c.waits.length) {
        kept.delete(c.ticket.id);
        changed = true;
      }
    }
  }
  return kept;
}
