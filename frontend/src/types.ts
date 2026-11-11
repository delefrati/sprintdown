// JSON shapes of the server's API, as in internal/server/server.go.

export interface Sprint {
  number: number;
  start: string;
  end: string;
  goal: string;
  // state is planned, active or closed as of today. The server works it out
  // from the dates when the sprints file doesn't give one.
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
  rank?: number | null; // its place in its list, lowest first; none go below
  extra: Record<string, unknown>;
  body?: string; // on /api/board, for search, and the ticket page, to edit
  // local is set when the ticket shows as the user's clone has it, which
  // isn't pushed yet. Such a ticket can't move.
  local?: TicketLocal;
}

// TicketLocal says how a ticket in the user's clone differs from the
// remote's branch. remote is the ticket as pushed, without its body, null
// when it's only in the clone, or when the ticket shows as pushed because
// the clone deleted it or its file there doesn't parse.
export interface TicketLocal {
  remote: Ticket | null;
  deleted?: boolean;
  unparsed?: boolean;
  // kinds say how the clone holds the change: committed (not pushed yet),
  // edited (not committed) or new (not tracked). push and discard are
  // commands, run in the clone, that push it or throw away what isn't
  // committed; discard is missing for a commit not pushed.
  kinds?: HeldKind[];
  push?: string;
  discard?: string;
}

export type HeldKind = "committed" | "edited" | "new";

// Local sums up the user's clone against the board's branch, remote, such
// as origin/main.
export interface Local {
  remote: string;
  branch: string; // "" when the clone's HEAD is detached
  // other_branch is set when the clone is on another branch, so none of its
  // changes show.
  other_branch: boolean;
  error?: string; // why the clone can't be read
  // sync_commit is the clone's HEAD when the page can bring it level with the
  // remote's branch (POST /api/sync), and sync_blocked why it can't. Both are
  // missing when it's level already. sync_in and sync_out are the commits it
  // hasn't pulled and hasn't pushed, and sync_other how many files outside the
  // tickets dir the commits coming in change.
  sync_commit?: string;
  sync_in?: number;
  sync_out?: number;
  sync_other?: number;
  sync_blocked?: string;
  // auto_pull is the Auto-pull switch (POST /api/auto-pull), and auto_pull_why
  // why it isn't pulling while it's on.
  auto_pull?: boolean;
  auto_pull_why?: string;
  // auto_push is the Auto-push switch (POST /api/auto-push), auto_push_why why
  // it isn't pushing while it's on, and no_push that this board doesn't push.
  auto_push?: boolean;
  auto_push_why?: string;
  no_push?: boolean;
  // set_aside is what's kept under refs/sprintdown/unpushed/, newest first,
  // and set_aside_error why those refs can't be read.
  set_aside?: SetAside[];
  set_aside_error?: string;
}

// SetAside is a ref that keeps commits that no longer applied on the remote.
export interface SetAside {
  ref: string;
  // commits are the subjects of the commits the remote's branch doesn't
  // have, oldest first, and error why they can't be read.
  commits?: string[];
  error?: string;
  // get_back and delete are commands, run in the clone, that apply the
  // commits to the board's branch and push them, and that delete the ref.
  get_back: string;
  delete: string;
}

// Settings is what GET /api/settings answers: the settings in effect for this
// serve. settings_file is empty when there's no settings file.
// Person is an entry of the people setting: a handle, with a name if it has one.
export interface Person {
  handle: string;
  name?: string;
}

export interface Settings {
  settings_file: string;
  repo: string;
  tickets_dir: string;
  sprints_file: string;
  id_prefix: string;
  id_pattern: string;
  statuses: string[];
  done_statuses: string[];
  cancelled_statuses: string[];
  branch: string;
  remote: string;
  avatar_url: string;
  people: Person[] | null;
  modules: string[] | null;
  required_fields: string[] | null;
  required_text: string[] | null;
  allowed_points: number[] | null;
  rules_from: number;
  port: number;
  no_push: boolean;
  pull_every: string;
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

// HistoryTicket is one ticket file's events, oldest first. id is the last ID
// the file had.
export interface HistoryTicket {
  path: string;
  id: string;
  events: HistoryEvent[];
}

// History is /api/history: every ticket file's history as of the commit head.
export interface History {
  head: string;
  tickets: HistoryTicket[];
}

// Attachment is a file kept with a ticket that its body links to.
export interface Attachment {
  path: string; // in the tickets dir: files/<hash>/<name>
  name: string;
  size: number; // bytes, 0 when missing
  image: boolean; // shown as an image, by its type and first bytes
  missing: boolean; // linked, but not in the repo
}

// TicketPage is /api/tickets/{id}: the ticket with its body as HTML, and its
// history, oldest first.
export interface TicketPage extends Ticket {
  body_html: string;
  attachments: Attachment[];
  history: HistoryEvent[];
  history_error?: string;
}

export interface Problem {
  path: string;
  line: number; // 0 when unknown
  msg: string;
  local?: boolean; // from a change in the user's clone not pushed yet
}

export interface Board {
  name: string;
  statuses: string[];
  done_statuses: string[];
  cancelled_statuses: string[];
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
  // What the user's clone has that isn't pushed yet. Missing while moves
  // are off, since the board then reads the clone itself.
  local?: Local;
  // ids_by_hand says id_pattern is set, so sprintdown can't pick a new ticket's ID.
  ids_by_hand?: boolean;
  // read_only says why moves are off, when they are.
  read_only?: string;
  // The avatar_url setting: a URL template for owners' pictures, with
  // {owner} in it. Missing for initials only.
  avatar_url?: string;
  // The people setting: handles to suggest for a ticket's owner, and the
  // names it gives them, by handle. Missing when it gives none.
  people?: string[];
  names?: Record<string, string>;
  // instructions_html is the project's INSTRUCTIONS.md in the tickets dir, as
  // HTML, for the New ticket form; missing when there's none. required_fields
  // is the setting, the frontmatter fields every ticket must have.
  instructions_html?: string;
  required_fields?: string[];
  // modules are the built-in modules the modules setting switches on, whose
  // pages and buttons show, and modules_message names the ones it switches on
  // that this build doesn't have.
  modules?: string[];
  modules_message?: string;
}

// A drop can change a ticket's status or sprint, on the board's targets.
export type Field = "status" | "sprint";

// Place is where a card is dropped (POST /api/tickets/{id}/place): the status
// and sprint it has there, and the cards shown above and below it. list says
// which list those are in: the sprint's status column, or the whole sprint.
export interface Place {
  to: { status: string; sprint: string };
  list: "column" | "sprint";
  after: string | null;
  before: string | null;
}

// PlaceAll says where several cards go together (POST /api/tickets/place): the
// top or the bottom of each one's list, or between the cards shown above and
// below a drop. list is as in Place.
export interface PlaceAll {
  list: "column" | "sprint";
  at?: "top" | "bottom";
  after?: string | null;
  before?: string | null;
}
