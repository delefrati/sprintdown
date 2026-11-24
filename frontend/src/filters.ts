// The filters the board and the List share: each picks several values, and they
// live in the URL's query, so a reload or a shared link keeps them (see
// design.md, The board's filters).
import type { LocationQuery, LocationQueryRaw, LocationQueryValueRaw } from "vue-router";
import { NO_EPIC } from "./tickets";
import type { Ticket } from "./types";

// PickKey is a filter that picks values: the ticket's field of that name.
export type PickKey = "status" | "owner" | "epic";

// Picks are the values checked in each filter. None checked is no filter.
export type Picks = Record<PickKey, string[]>;

// UNASSIGNED stands for tickets with no owner in an owner filter.
export const UNASSIGNED = "-";

// LABELS name the filters, for the panel and the chips.
export const LABELS: Record<PickKey, string> = { status: "Status", owner: "Owner", epic: "Epic" };

// readPicks reads the values of key from a query. An owner is a handle, which
// has no comma, so owners are one value joined with commas, ?owner=ana,-, as
// the board has always written them. A status or an epic is free text, so each
// one repeats the key, ?epic=a&epic=b. One value is as it always was.
export function readPicks(query: LocationQuery, key: PickKey): string[] {
  const raw = query[key];
  const values = (Array.isArray(raw) ? raw : [raw]).filter((v): v is string => typeof v === "string" && v !== "");
  const all = key === "owner" ? values.flatMap((v) => v.split(",")) : values;
  return [...new Set(all.filter(Boolean))];
}

// readAll reads every filter's values from a query.
export function readAll(query: LocationQuery): Picks {
  return { status: readPicks(query, "status"), owner: readPicks(query, "owner"), epic: readPicks(query, "epic") };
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

// passes says whether t has one of the values checked in each filter that has
// any. A status filter here is only the statuses checked: the List leaves
// cancelled tickets out when none is.
export function passes(t: Ticket, picks: Picks): boolean {
  const { status, owner, epic } = picks;
  if (status.length && !status.includes(t.status)) return false;
  if (owner.length && !owner.includes(t.owner || UNASSIGNED)) return false;
  return !epic.length || epic.includes(t.epic || NO_EPIC);
}

// pickCount is how many values are checked, for the Filter button.
export function pickCount(picks: Picks): number {
  return picks.status.length + picks.owner.length + picks.epic.length;
}

// sharedQuery is the part of a query a view passes on to the other one: the
// search, the owners and the epics. The status isn't: the board's columns are
// its statuses. It's a query string, such as "q=zoom&owner=ana%2C-".
export function sharedQuery(query: LocationQuery): string {
  const out = new URLSearchParams();
  const q = query.q;
  if (typeof q === "string" && q) out.set("q", q);
  const owners = readPicks(query, "owner");
  if (owners.length) out.set("owner", owners.join(","));
  for (const e of readPicks(query, "epic")) out.append("epic", e);
  return out.toString();
}

// withPicks is query with key's values replaced.
export function withPicks(query: LocationQuery | LocationQueryRaw, key: PickKey, values: string[]): LocationQueryRaw {
  return { ...query, [key]: writePicks(key, values) };
}
