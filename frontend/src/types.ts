// JSON shapes of the server's API, as in internal/server/server.go.

export interface Sprint {
  number: number;
  start: string;
  end: string;
  goal: string;
  // state is planned, active or closed, when the sprints file gives one.
  state?: "planned" | "active" | "closed";
}

export interface Ticket {
  id: string;
  path: string;
  title: string;
  status: string;
  sprint: string;
  owner: string;
  points: number | null;
  epic: string;
  depends_on: string[];
  extra: Record<string, unknown>;
  body?: string; // on /api/board only, for search
}

// HistoryEvent is one commit that created, changed or deleted a ticket file
// (internal/history). A value is null when the field wasn't set.
export interface HistoryEvent {
  commit: string;
  time: string;
  author: string;
  kind: "created" | "changed" | "deleted";
  changes?: { field: string; from: unknown; to: unknown }[];
  // fields is the whole frontmatter after the event, null once deleted.
  fields: Record<string, unknown> | null;
}

// TicketPage is /api/tickets/{id}: the ticket with its body as HTML, and its
// history, oldest first.
export interface TicketPage extends Ticket {
  body_html: string;
  history: HistoryEvent[];
  history_error?: string;
}

export interface Problem {
  path: string;
  line: number; // 0 when unknown
  msg: string;
}

export interface Board {
  name: string;
  statuses: string[];
  done_statuses: string[];
  current_sprint: number | null;
  sprints: Sprint[];
  tickets: Ticket[];
  problems: Problem[];
  // Set when the files changed and couldn't be reloaded. The rest is then
  // the last good load.
  error?: string;
  // Set when the last pull from the remote failed. The tickets are then as
  // of the last pull that worked.
  pull_error?: string;
}

// A move changes a ticket's status or sprint (POST /api/tickets/{id}/move).
export type Field = "status" | "sprint";

export interface Move {
  field: Field;
  from: string;
  to: string;
}
