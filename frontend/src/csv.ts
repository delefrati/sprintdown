// CSV export, built in the page: the List's tickets, and any table a page
// has, such as a report's, the same way. No endpoint is needed, and the
// download is a blob URL, which the CSP allows.
import type { Ticket } from "./types";

export type Cell = string | number | boolean | null | undefined;

// Table is what a CSV holds: a header row, then a row per item.
export interface Table {
  headers: string[];
  rows: Cell[][];
}

// A field is quoted when it has a comma, a quote, a line break, or space at
// either end, which some spreadsheets would drop.
const NEEDS_QUOTES = /[",\r\n]|^\s|\s$/;

// Text a spreadsheet would run as a formula starts with one of these. Such a
// cell gets a ' in front, so it opens as the text it is, with the ' showing,
// and never runs.
const FORMULA = /^[=+\-@\t\r]/;

function field(v: Cell): string {
  if (v === null || v === undefined) return "";
  let s = String(v);
  if (typeof v === "string" && FORMULA.test(s)) s = "'" + s;
  return NEEDS_QUOTES.test(s) ? `"${s.replaceAll('"', '""')}"` : s;
}

// toCSV writes t as RFC 4180 CSV: lines end in CRLF, and a quote inside a
// quoted field is doubled. It starts with a byte order mark, so spreadsheets
// read it as UTF-8 and accents come through.
export function toCSV(t: Table): string {
  return "\ufeff" + [t.headers, ...t.rows].map((r) => r.map(field).join(",") + "\r\n").join("");
}

// downloadCSV saves t as the file name, from the page.
export function downloadCSV(name: string, t: Table) {
  const url = URL.createObjectURL(new Blob([toCSV(t)], { type: "text/csv;charset=utf-8" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.append(a);
  a.click();
  a.remove();
  // The download has the blob by the time the click returns.
  setTimeout(() => URL.revokeObjectURL(url), 0);
}

// The known fields, in the design's order, as the ticket file has them.
const KNOWN = ["id", "title", "status", "sprint", "owner", "points", "epic", "depends_on", "rank"] as const;

// ticketsTable is one column per frontmatter field, named as the field, so
// sprintdown import reads it back: the known fields, then every other field
// any of the tickets has, by name. A list is its items joined with commas,
// and any other value that isn't text is written as JSON. With body, a last
// column, body, has each ticket's markdown.
export function ticketsTable(tickets: Ticket[], { body = false } = {}): Table {
  const others = [...new Set(tickets.flatMap((t) => Object.keys(t.extra)))].sort();
  const value = (v: unknown): Cell => {
    if (v === null || v === undefined) return "";
    if (Array.isArray(v) && v.every((x) => typeof x !== "object" || x === null)) return v.join(", ");
    if (typeof v === "object") return JSON.stringify(v);
    return v as Cell;
  };
  const fields = (t: Ticket) => [...KNOWN.map((k) => value(t[k])), ...others.map((k) => value(t.extra[k]))];
  if (!body) return { headers: [...KNOWN, ...others], rows: tickets.map(fields) };
  return {
    headers: [...KNOWN, ...others, "body"],
    rows: tickets.map((t) => [...fields(t), (t.body ?? "").replace(/\n+$/, "")]),
  };
}
