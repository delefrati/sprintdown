// Charts from the tickets' history (/api/history), as in the design's "Charts
// from git history": burndown and burn-up per sprint, velocity, cycle time.
// These functions take the history, the board for its settings and sprints,
// and the time now, so tests build all three in code. The only state kept is
// each history's timelines, built once per /api/history response.
//
// A ticket's state at a time is the fields of its last event that had landed
// by then, as history.Ticket.At has it on the server. Sprint dates are days in
// local time, the way the sprints file's author meant them.
import { isDone, points, roundPoints } from "./tickets";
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

function startOfDay(t: number): number {
  const d = new Date(t);
  d.setHours(0, 0, 0, 0);
  return d.getTime();
}

// sprintRange is the time a sprint's charts cover: from the start of its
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

type Fields = Record<string, unknown>;

// Timeline is one ticket file's events with their times as numbers, in
// branch order. A rebase can make times go backwards, so a time doesn't end
// a walk over them.
interface Timeline {
  id: string;
  path: string;
  events: { time: number; fields: Fields | null }[];
}

// Each /api/history response is a new object, so its timelines are built
// once per response.
const timelineCache = new WeakMap<History, Timeline[]>();
function timelines(h: History): Timeline[] {
  let tls = timelineCache.get(h);
  if (!tls) {
    tls = h.tickets.map((t) => ({
      id: t.id || t.path,
      path: t.path,
      events: t.events.map((e) => ({ time: Date.parse(e.time), fields: e.fields })),
    }));
    timelineCache.set(h, tls);
  }
  return tls;
}

// fieldsAt is the ticket's frontmatter as of time at: null before it was
// created and after it was deleted.
function fieldsAt(tl: Timeline, at: number): Fields | null {
  let fields: Fields | null = null;
  for (const e of tl.events) if (e.time <= at) fields = e.fields;
  return fields;
}

const inSprint = (f: Fields | null, sprint: string) => !!f && String(f.sprint ?? "") === sprint;
const doneFields = (b: Board, f: Fields | null) => !!f && isDone(b, String(f.status ?? ""));

// Part is what a ticket adds to a sprint: its points, 0 when it has none,
// and whether it's done.
interface Part {
  points: number;
  done: boolean;
}

function partOf(b: Board, f: Fields | null, sprint: string): Part | null {
  if (!inSprint(f, sprint)) return null;
  return { points: typeof f!.points === "number" ? f!.points : 0, done: doneFields(b, f) };
}

const samePart = (a: Part | null, b: Part | null) => a === b || (!!a && !!b && a.points === b.points && a.done === b.done);

// Totals are a sprint's points and tickets, and how many of them are done.
export interface Totals {
  scope: number; // points of the tickets in the sprint
  done: number; // points of those with a done status
  remaining: number;
  tickets: number;
  doneTickets: number;
}

function totals(parts: (Part | null)[]): Totals {
  const all = parts.filter((p): p is Part => !!p);
  const done = all.filter((p) => p.done);
  const scope = points(all), donePoints = points(done);
  return { scope, done: donePoints, remaining: roundPoints(scope - donePoints), tickets: all.length, doneTickets: done.length };
}

// Point is a sprint's totals from time on, until the next point.
export interface Point extends Totals {
  time: number;
  changed: string[]; // the tickets whose part changed at this time
}

// sprintSeries is the sprint's totals over r: one point at its start, one at
// each time a ticket joined or left the sprint, changed its points or
// reached or left a done status, and one at its end. Burndown is remaining,
// burn-up is scope and done. At each time, only the tickets with an event
// then are looked at again.
export function sprintSeries(b: Board, h: History, sprint: string, r: Range): Point[] {
  const tls = timelines(h).filter((tl) => tl.events.some((e) => inSprint(e.fields, sprint)));
  const at = new Map<number, Set<number>>(); // time → the tickets with an event then
  tls.forEach((tl, i) => {
    for (const e of tl.events) {
      if (e.time > r.from && e.time <= r.to) at.set(e.time, (at.get(e.time) ?? new Set()).add(i));
    }
  });

  const parts = tls.map((tl) => partOf(b, fieldsAt(tl, r.from), sprint));
  const series: Point[] = [{ time: r.from, changed: [], ...totals(parts) }];
  for (const time of [...at.keys()].sort((x, y) => x - y)) {
    const changed: string[] = [];
    for (const i of at.get(time)!) {
      const part = partOf(b, fieldsAt(tls[i]!, time), sprint);
      if (samePart(parts[i]!, part)) continue;
      parts[i] = part;
      changed.push(tls[i]!.id);
    }
    if (changed.length) series.push({ time, changed: changed.sort(), ...totals(parts) });
  }
  const last = series[series.length - 1]!;
  if (last.time < r.to) series.push({ ...last, time: r.to, changed: [] });
  return series;
}

// Flow is the tickets and points in each status from time on, until the
// next flow point.
export interface Flow {
  time: number;
  statuses: Record<string, { tickets: number; points: number }>;
}

// flowStatuses are the bands of a cumulative flow chart, bottom first: the
// done statuses, then the others from the last to the first, as in the
// configured order, then any status found that isn't configured.
export function flowStatuses(b: Board, flow: Flow[]): string[] {
  const known = [...b.statuses].reverse();
  const done = known.filter((s) => isDone(b, s));
  const others = new Set(flow.flatMap((f) => Object.keys(f.statuses)).filter((s) => !b.statuses.includes(s)));
  return [...done, ...known.filter((s) => !isDone(b, s)), ...[...others].sort()];
}

// cumulativeFlow is how many tickets, and points, of the sprint are in each
// status over r: at its start, at each time a ticket joined or left the
// sprint or changed status or points, and at its end.
export function cumulativeFlow(b: Board, h: History, sprint: string, r: Range): Flow[] {
  const tls = timelines(h).filter((tl) => tl.events.some((e) => inSprint(e.fields, sprint)));
  const times = [...new Set(tls.flatMap((tl) => tl.events.map((e) => e.time)))]
    .filter((t) => t > r.from && t <= r.to)
    .sort((x, y) => x - y);
  const at = (time: number): Flow => {
    const statuses: Flow["statuses"] = {};
    for (const tl of tls) {
      const f = fieldsAt(tl, time);
      if (!inSprint(f, sprint)) continue;
      const st = (statuses[String(f!.status ?? "")] ??= { tickets: 0, points: 0 });
      st.tickets++;
      st.points = roundPoints(st.points + (typeof f!.points === "number" ? f!.points : 0));
    }
    return { time, statuses };
  };
  const flow = [at(r.from)];
  for (const t of times) {
    const next = at(t);
    if (JSON.stringify(next.statuses) !== JSON.stringify(flow[flow.length - 1]!.statuses)) flow.push(next);
  }
  const last = flow[flow.length - 1]!;
  if (last.time < r.to) flow.push({ ...last, time: r.to });
  return flow;
}

// Velocity is the points, and tickets, in a sprint with a done status at the
// end of its range.
export interface Velocity {
  sprint: Sprint;
  points: number;
  tickets: number;
}

// velocity is every sprint that has started, in the sprints file's order.
export function velocity(b: Board, h: History, now: number): Velocity[] {
  const tls = timelines(h);
  return b.sprints.flatMap((s) => {
    const r = sprintRange(s, now);
    if (!r) return [];
    const t = totals(tls.map((tl) => partOf(b, fieldsAt(tl, r.to), String(s.number))));
    return [{ sprint: s, points: t.done, tickets: t.doneTickets }];
  });
}

// Cycle is one ticket's cycle time: from when it first left the first status,
// such as todo, to when it last reached a done status.
export interface Cycle {
  id: string;
  path: string;
  start: number;
  done: number;
}

// cycleTimes is the cycle time of each ticket in the sprint with a done
// status at the end of r, by when it got done. A ticket created with a done
// status, with nothing tracked before, has none: it's in createdDone.
export function cycleTimes(b: Board, h: History, sprint: string, r: Range): { cycles: Cycle[]; createdDone: string[] } {
  const first = b.statuses[0] ?? "";
  const cycles: Cycle[] = [];
  const createdDone: string[] = [];
  for (const tl of timelines(h)) {
    if (!partOf(b, fieldsAt(tl, r.to), sprint)?.done) continue;
    let start: number | null = null;
    let done = 0;
    let before: Fields | null = null;
    let doneSinceCreated = false; // created done, and done ever since
    for (const e of tl.events) {
      if (e.time > r.to) continue; // not break: see Timeline
      const nowDone = doneFields(b, e.fields);
      doneSinceCreated = nowDone && (!before || doneSinceCreated);
      if (start === null && e.fields && String(e.fields.status ?? "") !== first && !doneSinceCreated) start = e.time;
      if (nowDone && !doneFields(b, before)) done = e.time;
      before = e.fields;
    }
    if (start === null) createdDone.push(tl.id);
    else cycles.push({ id: tl.id, path: tl.path, start, done });
  }
  cycles.sort((x, y) => x.done - y.done || (x.id < y.id ? -1 : 1));
  return { cycles, createdDone: createdDone.sort() };
}

export function median(ns: number[]): number | null {
  if (!ns.length) return null;
  const s = [...ns].sort((x, y) => x - y);
  const mid = s.length >> 1;
  return s.length % 2 ? s[mid]! : (s[mid - 1]! + s[mid]!) / 2;
}

// formatDuration says how long ms is, to the minute: "0 min", "2 h 5 min",
// "3 d 4 h".
export function formatDuration(ms: number): string {
  const mins = Math.round(ms / 60000);
  if (mins < 60) return mins + " min";
  const h = Math.floor(mins / 60), m = mins % 60;
  if (h < 24) return h + " h" + (m ? " " + m + " min" : "");
  const d = Math.floor(h / 24), hh = h % 24;
  return d + " d" + (hh ? " " + hh + " h" : "");
}

// Tick is a mark on a time axis, at local hours or days.
export interface Tick {
  time: number;
  label: string;
}

const HOUR = 3600 * 1000;
const MAX_TICKS = 8;

// timeTicks marks r at whole local hours, for a range of up to two days, or
// at local midnights, with at most MAX_TICKS of them.
export function timeTicks(r: Range): Tick[] {
  const span = r.to - r.from;
  const ticks: Tick[] = [];
  const hours = [1, 2, 3, 6, 12].find((n) => span / (n * HOUR) <= MAX_TICKS);
  if (hours !== undefined) {
    const d = new Date(r.from);
    d.setMinutes(0, 0, 0);
    while (d.getTime() < r.from || d.getHours() % hours) d.setHours(d.getHours() + 1);
    for (; d.getTime() <= r.to; d.setHours(d.getHours() + hours)) {
      ticks.push({ time: d.getTime(), label: String(d.getHours()).padStart(2, "0") + ":00" });
    }
    return ticks;
  }
  const days = Math.max(1, Math.ceil(span / (24 * HOUR) / MAX_TICKS));
  const d = new Date(startOfDay(r.from));
  if (d.getTime() < r.from) d.setDate(d.getDate() + 1);
  for (; d.getTime() <= r.to; d.setDate(d.getDate() + days)) {
    ticks.push({ time: d.getTime(), label: d.toLocaleDateString(undefined, { month: "short", day: "numeric" }) });
  }
  return ticks;
}

// valueTicks is 0 up to at least max in round steps, at most 5 of them, and
// at least up to 1.
export function valueTicks(max: number): number[] {
  const top = Math.max(max, 1);
  const step = [1, 2, 5, 10, 20, 25, 50, 100, 200, 500, 1000].find((s) => top / s <= 5) ?? Math.ceil(top / 5);
  return Array.from({ length: Math.ceil(top / step) + 1 }, (_, i) => i * step);
}
