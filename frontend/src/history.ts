// Reading the tickets' history (/api/history): each ticket file's timeline,
// its frontmatter as of a time, and the time a sprint covers. The charts and
// the reports build on it. The only state kept is each history's timelines,
// built once per /api/history response.
//
// A ticket's state at a time is the fields of its last event that had landed
// by then, as history.Ticket.At has it on the server. Sprint dates are days in
// local time, the way the sprints file's author meant them.
import { isCancelled, isDone } from "./tickets";
import type { Board, History, Sprint } from "./types";

// Range is a span of time, in ms since the epoch, from ≤ t ≤ to.
export interface Range {
  from: number;
  to: number;
}

// localDay is local midnight at the start of date (YYYY-MM-DD) plus days, or
// NaN when date isn't one.
export function localDay(date: string, days = 0): number {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date);
  return m ? new Date(+m[1]!, +m[2]! - 1, +m[3]! + days).getTime() : NaN;
}

// startOfDay is local midnight at the start of t's day.
export function startOfDay(t: number): number {
  const d = new Date(t);
  d.setHours(0, 0, 0, 0);
  return d.getTime();
}

// sprintRange is the time a sprint's charts and report cover: from the start of its
// start day to the end of its end day, and no later than now. It goes by the
// sprint's state as of today, which the server sends. An active sprint takes
// in now even when its dates don't, since a sprint can start early or run
// late whatever its dates say: it starts by the start of today at the latest,
// and runs to now. A planned sprint hasn't started, so it has none.
export function sprintRange(s: Sprint, now: number): Range | null {
  if (s.state === "planned") return null;
  let from = localDay(s.start);
  let to = Math.min(localDay(s.end, 1) - 1, now);
  if (s.state === "active") {
    const today = startOfDay(now);
    from = isNaN(from) ? today : Math.min(from, today);
    to = now;
  }
  if (isNaN(from) || isNaN(to) || from > to) return null;
  return { from, to };
}

export type Fields = Record<string, unknown>;

// Timeline is one ticket file's events with their times as numbers, in
// branch order. A rebase can make times go backwards, so a time doesn't end
// a walk over them.
export interface Timeline {
  id: string;
  path: string;
  events: { time: number; author: string; fields: Fields | null }[];
}

// Each /api/history response is a new object, so its timelines are built
// once per response.
const timelineCache = new WeakMap<History, Timeline[]>();
export function timelines(h: History): Timeline[] {
  let tls = timelineCache.get(h);
  if (!tls) {
    tls = h.tickets.map((t) => ({
      id: t.id || t.path,
      path: t.path,
      events: t.events.map((e) => ({ time: Date.parse(e.time), author: e.author, fields: e.fields })),
    }));
    timelineCache.set(h, tls);
  }
  return tls;
}

// fieldsAt is the ticket's frontmatter as of time at: null before it was
// created and after it was deleted.
export function fieldsAt(tl: Timeline, at: number): Fields | null {
  return eventAt(tl, at)?.fields ?? null;
}

// latestFields is the ticket's frontmatter as last committed, null once
// deleted.
export function latestFields(tl: Timeline): Fields | null {
  return tl.events[tl.events.length - 1]?.fields ?? null;
}

// eventAt is the event that gives the ticket's state as of time at: the last
// one, in branch order, that had landed by then.
export function eventAt(tl: Timeline, at: number): Timeline["events"][number] | null {
  let found: Timeline["events"][number] | null = null;
  for (const e of tl.events) if (e.time <= at) found = e;
  return found;
}

// epicFields says the ticket is an epic then, which is never work in a sprint or
// in an epic, wherever it says it is.
export const epicFields = (f: Fields | null) => !!f && f.type === "epic";
export const inSprint = (f: Fields | null, sprint: string) => !!f && !epicFields(f) && String(f.sprint ?? "") === sprint;
// inEpic says the ticket then carried one of labels, an epic's titles over time.
export const inEpic = (f: Fields | null, labels: Set<string>) => !!f && !epicFields(f) && labels.has(String(f.epic ?? ""));
export const doneFields = (b: Board, f: Fields | null) => !!f && isDone(b, String(f.status ?? ""));
export const cancelledFields = (b: Board, f: Fields | null) => !!f && isCancelled(b, String(f.status ?? ""));
export const pointsOf = (f: Fields | null) => (f && typeof f.points === "number" ? f.points : 0);
