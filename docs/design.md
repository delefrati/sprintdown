---
status: draft
date: 2026-11-04
---

# sprintdown: design

## Goal

Teams that keep tickets as markdown files in git (often so AI agents can read them) also
want a board with sprints, filters and charts. Today that means a second tool, such as a hosted
tracker, and keeping both in sync by hand.

sprintdown removes the second copy. The markdown files are the only source of truth.
sprintdown reads them to draw a board. When you move a card, it edits the file and commits
through git.

**In scope:** move tickets between status columns and between sprints. Browse, filter and
search. Show burndown, velocity and cycle time from git history.

**Out of scope for now:** creating or editing ticket text in the UI, comments, mentions,
notifications, ordering cards inside a column, and a hosted multi-user server. Ticket text is
edited in the files, by people or agents.

## Ticket files

One file per ticket: `<tickets_dir>/<ID>.md`. The ID is `<id_prefix>-<number>`, for example
`NOVA-42`.

```markdown
---
id: NOVA-42
title: "Spike: storage shape for saved filters"
status: in-progress
sprint: 7
owner: alex
points: 2
epic: filters
depends_on: [NOVA-40]
---

Free markdown body: background, questions, deliverables...
```

| Field | Required | Notes |
|---|---|---|
| `id` | yes | Must match the file name and the ID pattern |
| `title` | yes | |
| `status` | yes | One of the configured `statuses` |
| `sprint` | yes | A sprint number from the sprints file, or `backlog` |
| `owner` | no | Free text |
| `points` | no | Number |
| `epic` | no | Free text, used for filters |
| `depends_on` | no | List of ticket IDs. Must point to existing tickets |

Unknown fields are kept and ignored, so teams can add their own.

## Sprints file

```yaml
# sprints.yml
- number: 7
  start: 2026-11-02
  end: 2026-11-13
  goal: Saved filters usable end to end
```

Sprints with no tickets still show as drop targets. The dates bound the burndown.

## Configuration

**Project settings** live in `.board.yml` at the root of the tickets repo. They travel with the
tickets they describe, and every setting has a default.

```yaml
tickets_dir: tickets
sprints_file: tickets/sprints.yml
id_prefix: NOVA                  # IDs are NOVA-<n>
# id_pattern: "^[A-Z]+-\\d+$"    # advanced: a regex that overrides id_prefix
statuses: [backlog, todo, in-progress, review, done]   # board columns, in order
done_statuses: [done]            # count as finished for charts
branch: main
remote: origin
```

**Per-person settings** are flags or environment variables. They override the project file:

| Flag | Env | Default | Meaning |
|---|---|---|---|
| `--repo` | `SPRINTDOWN_REPO` | current dir | Path to the local clone of the tickets repo |
| `--branch` | `SPRINTDOWN_BRANCH` | from `.board.yml` | Branch that moves are committed to |
| `--port` | `SPRINTDOWN_PORT` | `8787` | Local port |
| `--no-push` | `SPRINTDOWN_NO_PUSH` | off | Commit locally, don't push |

## How the server works

`sprintdown serve` runs on the user's machine, against their own clone.

**Its own worktree.** On startup it creates or reuses a git worktree of the configured branch
in a cache directory, for example `~/.cache/sprintdown/<repo-hash>/<branch>`. Every pull,
edit, commit and push happens there. The user's own checkout is never touched, so
they can be on any branch with uncommitted work.

**Reading.** It parses every ticket file and the sprints file and serves them as JSON to the
page. It refreshes after a pull and after each move.

**A move** (drag to another column or sprint):

1. `git pull --rebase` in the worktree.
2. Check the ticket's current value still equals what the page showed. If not, report a
   conflict and send the fresh ticket to the page.
3. Change exactly one line, `status:` or `sprint:`. The frontmatter is never rewritten as a
   whole, so formatting and unknown fields survive.
4. Run the checker on the changed file.
5. Commit as the user (their git identity), with a message like `NOVA-42: status todo → in-progress`
   or `NOVA-42: sprint 7 → 8`.
6. Push, unless `--no-push`. If the push is rejected, pull with rebase and retry once. After
   that, report the failure and keep the local commit.

Undo is just another move back.

## Checker

`sprintdown check` validates the whole tickets dir:
- the ID matches the file name and the ID pattern;
- required fields are present;
- `status` is known and `sprint` exists;
- every `depends_on` target exists;
- no ID is used twice.

The server runs the same checks on each move. CI in the tickets repo can run it too.

## Charts from git history

Every move is a commit that changes one frontmatter line. Walking `git log` over the tickets
dir gives the status and sprint of every ticket at any point in time. From that:

- **Burndown / burn-up:** points remaining in a sprint per day, between its start and end dates.
- **Velocity:** points that reached a done status in each sprint.
- **Cycle time:** time from first leaving `todo` to reaching done.

Edits made by hand or by agents count the same as board moves.

## Security

The server can commit and push, so a web page must not be able to drive it.

- **Localhost only:** listen on `127.0.0.1`.
- **Host and Origin checks:** reject requests whose `Host` or `Origin` isn't the local
  address, which blocks DNS rebinding and cross-site requests.
- **Startup token:** generate a random token at startup and print the URL with it. Every API
  call must carry it.
- **Edits stay inside `tickets_dir`:** IDs are validated against the pattern before any path
  is built.
- **Git through the user's own `git` command,** with their credentials. sprintdown never
  stores or asks for credentials.

## Tech

- **Go**, single binary, standard library `net/http`. The page is built in with `embed`.
- **Frontend:** plain HTML, CSS and JS with no build step, and drag and drop. Charts are
  hand-drawn SVG unless that gets painful.
- **Git:** run the `git` command rather than a library, so it works with any host
  (GitHub, GitLab, self-hosted) and with the user's own setup.
- **Build:** `build.sh` compiles in a `golang` Docker image for the host OS and CPU, so Go
  doesn't need to be installed. Later, CI attaches prebuilt binaries to releases.

## Repo rules

- **Demo data only.** Examples, tests and screenshots use the fake demo project in
  `examples/demo/` (`NOVA-1`...). No real tickets, names or internal URLs.
- **Stay generic.** Nothing specific to one team goes in the code. It goes in that team's
  `.board.yml`.

## Phases

1. **Base:** repo, build, this doc.
2. **Read side:** parse tickets and sprints, `sprintdown check`, the demo project. `serve`
   shows the board, backlog and ticket pages, read-only.
3. **Moves:** the worktree, drag and drop, commit and push, conflict handling, the security
   checks. Tested against the demo project pushed to a local bare repo.
4. **Charts:** burndown, velocity and cycle time from git history.
5. **Later:** release binaries, then maybe a hosted mode that commits through a git host's API.

## Open questions

- **Before sharing outside:** who owns the code, which license, and the final name.
- **Ordering inside a column:** if it's ever needed, add a `rank` field, accepting noisier commits.
- **Very large repos:** whether walking `git log` for charts needs a cache.
