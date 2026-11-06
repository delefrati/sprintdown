// Charts from the tickets' history, as in the design's "Charts from git
// history": burndown and burn-up per sprint, cumulative flow, velocity, cycle
// time. These functions take the history, the board for its settings and
// sprints, and the time now, so tests build all three in code.
import { cancelledFields, doneFields, fieldsAt, inSprint, localDay, pointsOf, sprintRange, startOfDay, timelines, type Fields, type Range } from "./history";
import { isDone, points, roundPoints } from "./tickets";
import type { Board, History, Sprint } from "./types";

// Part is what a ticket adds to a sprint: its points, 0 when it has none,
// and whether it's done.
interface Part {
  points: number;
  done: boolean;
}

// Member says whether a ticket, as of some time, counts in a series, such as
// one sprint's.
export type Member = (f: Fields | null) => boolean;

// A cancelled ticket counts in no series, so cancelling one takes it out of its
// sprint's scope, as moving it out would.
const sprintMember = (b: Board, sprint: string): Member => (f) => inSprint(f, sprint) && !cancelledFields(b, f);

function partOf(b: Board, f: Fields | null, member: Member): Part | null {
  if (!member(f)) return null;
  return { points: pointsOf(f), done: doneFields(b, f) };
}

const samePart = (a: Part | null, b: Part | null) => a === b || (!!a && !!b && a.points === b.points && a.done === b.done);

// Totals are the points and tickets in a sprint, or another series, and how
// many of them are done.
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

// changeTimes are the times something changed in a sprint: in its series, as
// a burndown counts changes, and in its cumulative flow over the same range,
// which also counts a ticket moving between statuses that aren't done.
export function changeTimes(series: Point[], flow: Flow[]): number[] {
  const r = { from: flow[0]?.time ?? 0, to: flow[flow.length - 1]?.time ?? 0 };
  return [...new Set([
    ...series.filter((p) => p.changed.length).map((p) => p.time),
    ...flow.map((f) => f.time).filter((t) => t > r.from && t < r.to),
  ])];
}

// sprintSeries is the sprint's totals over r: one point at its start, one at
// each time a ticket joined or left the sprint, changed its points or
// reached or left a done status, and one at its end. Burndown is remaining,
// burn-up is scope and done. At each time, only the tickets with an event
// then are looked at again.
export function sprintSeries(b: Board, h: History, sprint: string, r: Range): Point[] {
  return series(b, h, sprintMember(b, sprint), r);
}

// workRange is the part of r when the sprint had work: from its first change
// to its last, of times, the times something changed, with a little room on
// each side so the first and last steps show. It's null with fewer than two
// changes, as there's nothing to zoom to.
export function workRange(times: number[], r: Range): Range | null {
  if (times.length < 2) return null;
  const first = Math.min(...times), last = Math.max(...times);
  if (last <= first) return null;
  const room = Math.max((last - first) * 0.03, 60 * 1000);
  return { from: Math.max(r.from, first - room), to: Math.min(r.to, last + room) };
}

// series is sprintSeries for the tickets member picks at each time, such as
// an epic's.
export function series(b: Board, h: History, member: Member, r: Range): Point[] {
  const tls = timelines(h).filter((tl) => tl.events.some((e) => member(e.fields)));
  const at = new Map<number, Set<number>>(); // time → the tickets with an event then
  tls.forEach((tl, i) => {
    for (const e of tl.events) {
      if (e.time > r.from && e.time <= r.to) at.set(e.time, (at.get(e.time) ?? new Set()).add(i));
    }
  });

  const parts = tls.map((tl) => partOf(b, fieldsAt(tl, r.from), member));
  const series: Point[] = [{ time: r.from, changed: [], ...totals(parts) }];
  for (const time of [...at.keys()].sort((x, y) => x - y)) {
    const changed: string[] = [];
    for (const i of at.get(time)!) {
      const part = partOf(b, fieldsAt(tls[i]!, time), member);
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

// burnupLines are a burn-up chart's lines over a series: its points, and
// points done.
export function burnupLines(series: Point[]) {
  return [
    { name: "Scope", cls: "scope", points: series.map((p) => ({ time: p.time, value: p.scope })) },
    { name: "Done", cls: "done", points: series.map((p) => ({ time: p.time, value: p.done })) },
  ];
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
  return flowOf(h, sprintMember(b, sprint), r);
}

// rangeFlow is the cumulative flow of every ticket that isn't cancelled,
// whatever its sprint, over r, such as a range of days.
export function rangeFlow(b: Board, h: History, r: Range): Flow[] {
  return flowOf(h, (f) => f != null && !cancelledFields(b, f), r);
}

// dayRange is the range from the start of the day from to the end of the day
// to, both YYYY-MM-DD, up to now. It's null when they aren't days in order.
export function dayRange(from: string, to: string, now: number): Range | null {
  const r = { from: localDay(from), to: Math.min(localDay(to, 1) - 1, now) };
  return isNaN(r.from) || isNaN(r.to) || r.from >= r.to ? null : r;
}

// flowOf is the cumulative flow of the tickets member counts.
function flowOf(h: History, member: Member, r: Range): Flow[] {
  const tls = timelines(h).filter((tl) => tl.events.some((e) => member(e.fields)));
  const times = [...new Set(tls.flatMap((tl) => tl.events.map((e) => e.time)))]
    .filter((t) => t > r.from && t <= r.to)
    .sort((x, y) => x - y);
  const at = (time: number): Flow => {
    const statuses: Flow["statuses"] = {};
    for (const tl of tls) {
      const f = fieldsAt(tl, time);
      if (!member(f)) continue;
      const st = (statuses[String(f!.status ?? "")] ??= { tickets: 0, points: 0 });
      st.tickets++;
      st.points = roundPoints(st.points + pointsOf(f));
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
    const member = sprintMember(b, String(s.number));
    const t = totals(tls.map((tl) => partOf(b, fieldsAt(tl, r.to), member)));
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
  const member = sprintMember(b, sprint);
  const cycles: Cycle[] = [];
  const createdDone: string[] = [];
  for (const tl of timelines(h)) {
    if (!partOf(b, fieldsAt(tl, r.to), member)?.done) continue;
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
  // A span of an hour or so, as when a chart zooms to the work, gets minutes.
  const minutes = [5, 10, 15, 30].find((n) => span / (n * 60 * 1000) <= MAX_TICKS);
  if (minutes !== undefined) {
    const d = new Date(r.from);
    d.setSeconds(0, 0);
    while (d.getTime() < r.from || d.getMinutes() % minutes) d.setMinutes(d.getMinutes() + 1);
    for (; d.getTime() <= r.to; d.setMinutes(d.getMinutes() + minutes)) {
      ticks.push({ time: d.getTime(), label: String(d.getHours()).padStart(2, "0") + ":" + String(d.getMinutes()).padStart(2, "0") });
    }
    return ticks;
  }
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
