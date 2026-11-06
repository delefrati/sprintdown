// The sprint report, from the tickets' history (/api/history) like the
// charts: what a sprint committed to and completed, how its scope changed,
// what it didn't finish, and who completed what. The sprint's time is its
// chart range (see sprintRange): committed means in the sprint at its start,
// completed means done at its end.
import { cancelledFields, doneFields, eventAt, fieldsAt, inSprint, latestFields, pointsOf, timelines, type Fields, type Range, type Timeline } from "./history";
import { byID, roundPoints } from "./tickets";
import type { Board, History } from "./types";

// ReportTicket is a ticket as of a time in the report.
export interface ReportTicket {
  id: string;
  path: string;
  title: string;
  owner: string;
  points: number;
}

// ScopeChange is a ticket added to the sprint or taken out of it after its
// start, which cancelling it counts as. to is where a ticket taken out went: a
// sprint, the backlog, or null when its file was deleted.
export interface ScopeChange {
  time: number;
  author: string;
  kind: "added" | "removed";
  ticket: ReportTicket;
  to?: string | null;
  cancelled?: boolean;
}

// Unfinished is a ticket in the sprint at its end without a done status, and
// the sprint it's in now, its status when it was cancelled since, or null when
// it was deleted since.
export interface Unfinished {
  ticket: ReportTicket;
  status: string;
  now: string | null;
}

export interface OwnerTotal {
  owner: string; // "" for unassigned
  points: number;
  tickets: number;
}

export interface SprintReport {
  committed: ReportTicket[];
  committedDone: ReportTicket[]; // of the committed, those done in the sprint at its end
  completed: ReportTicket[]; // every ticket done in the sprint at its end
  changes: ScopeChange[]; // by time
  unfinished: Unfinished[];
  byOwner: OwnerTotal[]; // most points first
}

function ticketOf(tl: Timeline, f: Fields): ReportTicket {
  return { id: tl.id, path: tl.path, title: String(f.title ?? ""), owner: String(f.owner ?? ""), points: pointsOf(f) };
}

// sprintReport is the report for the sprint over r.
export function sprintReport(b: Board, h: History, sprint: string, r: Range): SprintReport {
  const report: SprintReport = { committed: [], committedDone: [], completed: [], changes: [], unfinished: [], byOwner: [] };
  // A cancelled ticket counts as out of the sprint.
  const counted = (f: Fields | null) => inSprint(f, sprint) && !cancelledFields(b, f);
  for (const tl of timelines(h)) {
    const start = fieldsAt(tl, r.from);
    const end = fieldsAt(tl, r.to);
    if (counted(start)) report.committed.push(ticketOf(tl, start!));
    if (counted(end)) {
      const t = ticketOf(tl, end!);
      if (doneFields(b, end)) report.completed.push(t);
      else {
        const latest = latestFields(tl);
        const now = !latest ? null : String((cancelledFields(b, latest) ? latest.status : latest.sprint) ?? "");
        report.unfinished.push({ ticket: t, status: String(end!.status ?? ""), now });
      }
    }

    // Each time it joined or left the sprint during it. The state at each of
    // its event times is read the same way as at the start and the end, so
    // the changes agree with them even when a rebase made times go backwards.
    const times = [...new Set(tl.events.map((e) => e.time))].filter((t) => t > r.from && t <= r.to).sort((x, y) => x - y);
    let before = start;
    for (const t of times) {
      const e = eventAt(tl, t)!;
      const was = counted(before), is = counted(e.fields);
      if (is && !was) report.changes.push({ time: t, author: e.author, kind: "added", ticket: ticketOf(tl, e.fields!) });
      if (was && !is) {
        report.changes.push({
          time: t, author: e.author, kind: "removed", ticket: ticketOf(tl, before!),
          to: e.fields ? String(e.fields.sprint ?? "") : null,
          ...(cancelledFields(b, e.fields) ? { cancelled: true } : {}),
        });
      }
      before = e.fields;
    }
  }

  report.committed.sort(byID);
  report.completed.sort(byID);
  const committed = new Set(report.committed.map((t) => t.path));
  report.committedDone = report.completed.filter((t) => committed.has(t.path));
  report.unfinished.sort((x, y) => byID(x.ticket, y.ticket));
  report.changes.sort((x, y) => x.time - y.time || byID(x.ticket, y.ticket));

  const owners = new Map<string, OwnerTotal>();
  for (const t of report.completed) {
    const o = owners.get(t.owner) ?? owners.set(t.owner, { owner: t.owner, points: 0, tickets: 0 }).get(t.owner)!;
    o.points = roundPoints(o.points + t.points);
    o.tickets++;
  }
  report.byOwner = [...owners.values()]
    .sort((x, y) => y.points - x.points || (x.owner === "" ? 1 : y.owner === "" ? -1 : x.owner.localeCompare(y.owner)));
  return report;
}
