// The filters the board and the List share: each picks several values, and they
// live in the URL's query, so a reload or a shared link keeps them (see
// design.md, Filters on the board and the List).
import type { LocationQuery, LocationQueryRaw, LocationQueryValueRaw } from "vue-router";
import type { Ticket } from "./types";

// BUILT_IN are sprintdown's own filters. Each is a ticket's field of that name,
// but waiting, which says whether it waits on another ticket.
export const BUILT_IN = ["status", "owner", "epic", "points", "waiting"] as const;

// PickKey is a filter that picks values: one of BUILT_IN, or a field a team
// added to its tickets, by its name.
export type PickKey = string;

// Picks are the values checked in each filter. None checked, or no entry, is
// no filter.
export type Picks = Record<PickKey, string[]>;

// NONE stands for a ticket without the field, in a filter: no owner, no epic,
// no points, or no value of a team's field.
export const NONE = "-";
export const UNASSIGNED = NONE;

// WAITING and READY are the waiting filter's values.
export const WAITING = "waiting";
export const READY = "ready";
export const WAITING_CHOICES: [string, string][] = [[WAITING, "Waiting"], [READY, "Ready"]];

// RESERVED are names a team's field can't filter by, since the views' query
// uses them already.
const RESERVED = new Set<string>([...BUILT_IN, "q", "scope", "sprint"]);

const LABELS: Record<string, string> = { status: "Status", owner: "Owner", epic: "Epic", points: "Points", waiting: "Waiting" };

// label names a filter, for the panel and the chips. A team's field goes by
// its name.
export function label(key: PickKey): string {
  return LABELS[key] ?? key;
}

// picksOf is the values checked in key's filter.
export function picksOf(picks: Picks, key: PickKey): string[] {
  return picks[key] ?? [];
}

// readPicks reads the values of key from a query. An owner is a handle, which
// has no comma, so owners are one value joined with commas, ?owner=ana,-, as
// the board has always written them. Any other value can be free text, so each
// one repeats the key, ?epic=a&epic=b. One value is as it always was.
export function readPicks(query: LocationQuery, key: PickKey): string[] {
  const raw = query[key];
  const values = (Array.isArray(raw) ? raw : [raw]).filter((v): v is string => typeof v === "string" && v !== "");
  const all = key === "owner" ? values.flatMap((v) => v.split(",")) : values;
  return [...new Set(all.filter(Boolean))];
}

// readAll reads the values of each of keys from a query.
export function readAll(query: LocationQuery, keys: readonly PickKey[] = BUILT_IN): Picks {
  return Object.fromEntries(keys.map((k) => [k, readPicks(query, k)]));
}

// writePicks is how values of key go in a query, as readPicks reads them, or
// undefined to leave the key out.
export function writePicks(key: PickKey, values: string[]): LocationQueryValueRaw | LocationQueryValueRaw[] | undefined {
  if (!values.length) return undefined;
  if (key === "owner") return values.join(",");
  return values.length === 1 ? values[0] : values;
}

// toggled is values with v added, or taken out when it's there.
export function toggled(values: string[], v: string): string[] {
  return values.includes(v) ? values.filter((x) => x !== v) : [...values, v];
}

// isPlain says a frontmatter value can be filtered by: text, a number or
// true/false, or nothing.
function isPlain(v: unknown): boolean {
  return v == null || ["string", "number", "boolean"].includes(typeof v);
}

// plainText is a plain value as a filter's value, NONE for nothing.
function plainText(v: unknown): string {
  return v == null || v === "" ? NONE : String(v);
}

// teamFields are the fields a team added to tickets that can be filtered by,
// sorted: those with a plain value on every ticket that has them. A field with
// a list or other structure on any ticket isn't one, nor one named like a
// filter sprintdown has.
export function teamFields(tickets: Ticket[]): string[] {
  const plain = new Map<string, boolean>();
  for (const t of tickets) {
    for (const [k, v] of Object.entries(t.extra ?? {})) plain.set(k, (plain.get(k) ?? true) && isPlain(v));
  }
  return [...plain].filter(([k, ok]) => ok && !RESERVED.has(k)).map(([k]) => k).sort();
}

// ValueOf gives a ticket's value for a filter.
export type ValueOf = (t: Ticket, key: PickKey) => string;

// valueOf gives a ticket's value for a filter. waits says whether a ticket
// waits on another, for the waiting filter.
export function valueOf(waits: (t: Ticket) => boolean = () => false): ValueOf {
  return (t, key) => {
    switch (key) {
      case "status": return t.status;
      case "owner": return t.owner || NONE;
      case "epic": return t.epic || NONE;
      case "points": return plainText(t.points);
      case "waiting": return waits(t) ? WAITING : READY;
      default: return plainText(t.extra?.[key]);
    }
  };
}

// passes says whether t has one of the values checked in each filter that has
// any. A status filter here is only the statuses checked: the List leaves
// cancelled tickets out when none is.
export function passes(t: Ticket, picks: Picks, value: ValueOf = valueOf()): boolean {
  return Object.entries(picks).every(([k, vs]) => !vs.length || vs.includes(value(t, k)));
}

// pickCount is how many values are checked, for the Filter button.
export function pickCount(picks: Picks): number {
  return Object.values(picks).reduce((n, vs) => n + vs.length, 0);
}

// sorted is values in order, numbers by size, then NONE.
function sorted(values: string[]): string[] {
  return [...new Set(values)].filter((v) => v !== NONE)
    .sort((a, b) => a.localeCompare(b, undefined, { numeric: true })).concat(NONE);
}

// choices are key's filter choices, as [value, label]: each value tickets have,
// then none, labelled noneLabel.
export function choices(tickets: Ticket[], key: PickKey, noneLabel = "None"): [string, string][] {
  const value = valueOf();
  return sorted(tickets.map((t) => value(t, key))).map((v): [string, string] => [v, v === NONE ? noneLabel : v]);
}

// sharedQuery is the part of a query a view passes on to the other one: the
// search and every filter but the status, since the board's columns are its
// statuses. fields are the team's fields filtered by. It's a query string,
// such as "q=zoom&owner=ana%2C-".
export function sharedQuery(query: LocationQuery, fields: string[] = []): string {
  const out = new URLSearchParams();
  const q = query.q;
  if (typeof q === "string" && q) out.set("q", q);
  const owners = readPicks(query, "owner");
  if (owners.length) out.set("owner", owners.join(","));
  for (const k of ["epic", "points", "waiting", ...fields]) for (const v of readPicks(query, k)) out.append(k, v);
  return out.toString();
}

// withPicks is query with key's values replaced.
export function withPicks(query: LocationQuery | LocationQueryRaw, key: PickKey, values: string[]): LocationQueryRaw {
  return { ...query, [key]: writePicks(key, values) };
}
