// The epic report, from the tickets' history (/api/history) like the sprint
// report and the charts, so it shows only what's pushed: every epic with its
// tickets and points, done and total, and the sprints it spans; and for one
// epic, its burn-up over time, its open tickets, and those blocked by
// something in depends_on that isn't done or cancelled. Tickets are in the epic their
// frontmatter says at each time, so one that moved to another epic counts in
// the old one until it moved, and in the new one after. A cancelled ticket is
// in no epic, and nothing waits on it. An epic ticket isn't one of an epic's
// tickets, or one of those without an epic: it's what backs its epic, by title.
// A ticket counts as in an epic under any title its epic ticket has had, so a
// rename doesn't start the epic's history over, or leave the old name as an epic.
import { series, type Point } from "./charts";
import { cancelledFields, doneFields, epicFields, inEpic, latestFields, pointsOf, timelines, type Range } from "./history";
import { byID, points, waitingOn } from "./tickets";
import type { Board, History } from "./types";

// EpicTicket is a ticket in an epic now.
export interface EpicTicket {
  id: string;
  path: string;
  title: string;
  status: string;
  sprint: string;
  points: number;
  done: boolean;
  // waitsOn is what it depends on that doesn't exist or isn't done or cancelled,
  // for a ticket that isn't done itself.
  waitsOn: string[];
}

// Epic is one epic's totals now. Its name is "" for the tickets without one.
export interface Epic {
  name: string;
  // ticket is the epic ticket with this title, if there is one, whose status says
  // whether the epic is closed.
  ticket?: { id: string; status: string; closed: boolean };
  tickets: EpicTicket[]; // by ID
  points: number;
  donePoints: number;
  doneTickets: number;
  // sprints are the sprints its tickets are in, in the sprints file's order,
  // then any others, and then the backlog.
  sprints: string[];
}

// epicAliases maps each title an epic ticket used to have to the one it has now,
// from its history. A title another epic ticket has now isn't an old name any more.
export function epicAliases(h: History): Map<string, string> {
  const current = new Set<string>();
  const was: [string, string][] = [];
  for (const tl of timelines(h)) {
    const now = latestFields(tl);
    if (!epicFields(now)) continue;
    const title = String(now!.title ?? "");
    current.add(title);
    for (const e of tl.events) {
      const old = epicFields(e.fields) ? String(e.fields!.title ?? "") : "";
      if (old && old !== title) was.push([old, title]);
    }
  }
  return new Map(was.filter(([old]) => !current.has(old)));
}

// epicLabels is every label that means this epic.
function epicLabels(h: History, epic: string): Set<string> {
  const labels = new Set([epic]);
  for (const [old, title] of epicAliases(h)) if (title === epic) labels.add(old);
  return labels;
}

// epics is every epic, by name, with the tickets without one last: each label a
// ticket carries, and each epic ticket even with no tickets yet. Tickets are as
// last committed, and deleted ones are left out.
export function epics(b: Board, h: History): Epic[] {
  const now = timelines(h).flatMap((tl) => {
    const f = latestFields(tl);
    return f ? [{ id: tl.id, path: tl.path, f }] : [];
  });
  // The status by ID is the first ticket's with it by path, as on the board,
  // whose tickets are in path order (see ticketsByID).
  const statusOf = new Map<string, string>();
  for (const t of [...now].sort((x, y) => (x.path < y.path ? -1 : x.path > y.path ? 1 : 0))) {
    if (!statusOf.has(t.id)) statusOf.set(t.id, String(t.f.status ?? ""));
  }

  const aliases = epicAliases(h);
  const groups = new Map<string, EpicTicket[]>();
  const backing = new Map<string, NonNullable<Epic["ticket"]>>();
  for (const { id, path, f } of now.sort(byID)) {
    if (epicFields(f)) {
      const title = String(f.title ?? "");
      if (title && !backing.has(title)) {
        backing.set(title, { id, status: String(f.status ?? ""), closed: doneFields(b, f) || cancelledFields(b, f) });
      }
      continue;
    }
    if (cancelledFields(b, f)) continue;
    const done = doneFields(b, f);
    const deps = Array.isArray(f.depends_on) ? f.depends_on.map(String) : [];
    const label = String(f.epic ?? "");
    const name = aliases.get(label) ?? label;
    if (!groups.has(name)) groups.set(name, []);
    groups.get(name)!.push({
      id, path, done,
      title: String(f.title ?? ""),
      status: String(f.status ?? ""),
      sprint: String(f.sprint ?? ""),
      points: pointsOf(f),
      waitsOn: done ? [] : waitingOn(b, deps, (d) => statusOf.get(d)),
    });
  }

  for (const name of backing.keys()) if (!groups.has(name)) groups.set(name, []);

  const order = new Map(b.sprints.map((s, i) => [String(s.number), i]));
  const rank = (s: string) => (s === "backlog" ? Infinity : order.get(s) ?? order.size);
  return [...groups].map(([name, tickets]): Epic => {
    const done = tickets.filter((t) => t.done);
    return {
      name, tickets,
      ...(backing.has(name) ? { ticket: backing.get(name)! } : {}),
      points: points(tickets),
      donePoints: points(done),
      doneTickets: done.length,
      sprints: [...new Set(tickets.map((t) => t.sprint))].filter((s) => s !== "")
        .sort((x, y) => rank(x) - rank(y) || x.localeCompare(y, undefined, { numeric: true })),
    };
  }).sort((x, y) => (x.name === "" ? 1 : y.name === "" ? -1 : x.name.localeCompare(y.name, undefined, { numeric: true })));
}

// epicRange is the time an epic's burn-up covers: from the first time a
// ticket was in it to now. It's null for an epic no ticket was ever in.
export function epicRange(h: History, epic: string, now: number): Range | null {
  let from = Infinity;
  const labels = epicLabels(h, epic);
  for (const tl of timelines(h)) {
    for (const e of tl.events) if (inEpic(e.fields, labels) && e.time < from) from = e.time;
  }
  return from === Infinity ? null : { from: Math.min(from, now), to: now };
}

// epicSeries is the epic's points and points done over r, for its burn-up.
export function epicSeries(b: Board, h: History, epic: string, r: Range): Point[] {
  const labels = epicLabels(h, epic);
  return series(b, h, (f) => inEpic(f, labels) && !cancelledFields(b, f), r);
}
