# sprintdown

A sprint board for tickets that live as markdown files in a git repo.

Each ticket is one `.md` file with YAML frontmatter (`status`, `sprint`, `points`, ...).
sprintdown reads those files and shows a board, a list, charts and ticket pages. Drag a card
to another column or sprint and it edits the file, commits and pushes, all through your own
git. Charts such as burndown and velocity come from git history.

The files stay the source of truth. People, scripts and AI agents read and edit them
directly. sprintdown is just a view onto them that can also change them.

![Two cards dragged to new columns, the clone synced with the two commits, then the velocity chart](.github/demo.gif)

**Status:** `check` validates the tickets. `serve` shows the board, list, charts and reports,
and moves, creates and edits tickets, with each change a commit that it pushes.

The design docs and the backlog live in a separate repo, `sprintdown-docs`, which isn't public.
It's also the repo sprintdown is tested against.

## Try it

Download the binary for your platform from the
[latest release](https://github.com/delefrati/sprintdown/releases/latest) and put it on your
`PATH` as `sprintdown`. On Linux and macOS, run `chmod +x` on it. There's nothing else to install.
[Download a release](#download-a-release) has the details for macOS.

Then make a repo to try it on, with a sprint and three tickets, in a shell such as bash (Git Bash
on Windows). Its remote is a folder next to it, so nothing leaves your machine:

```sh
mkdir -p sprintdown-try/tickets && cd sprintdown-try
cat > tickets/sprints.yml <<'EOF'
- number: 1
  start: 2026-12-07
  end: 2026-12-18
  state: active
  goal: Try sprintdown
EOF
for n in 1 2 3; do
  printf '%s\n' --- "id: SPD-$n" "title: Ticket $n" "status: todo" "sprint: 1" "points: $n" --- "" "Drag me to another column." > tickets/SPD-$n.md
done
git init -q -b main && git add . && git commit -qm "Three tickets"
git init -q --bare -b main ../sprintdown-try.git
git remote add origin ../sprintdown-try.git && git push -q -u origin main
sprintdown serve
```

Open the URL it prints and drag a card. The move is a commit, pushed to the remote, and the Sync
button at the top of the page brings it into your clone.

**Your own tickets.** A tickets repo needs a remote, as that one has: without one, the board opens
read-only. Each ticket is one file in `tickets/`, named for its ID:

```markdown
---
id: SPD-1
title: Write the first ticket
status: todo
sprint: backlog
---

Anything in markdown.
```

`sprint` is a number from `tickets/sprints.yml`, or `backlog`. Every setting has a default: the
columns are `todo`, `in-progress`, `review` and `done`, and IDs are `SPD-<number>`. Other
settings go in `sprintdown.yml`, and `sprintdown help serve` lists them as flags.
`sprintdown check` validates the tickets.

## Build

You need Docker. You don't need Node or Go.

```sh
./build.sh            # native binary for this machine -> bin/sprintdown
./test.sh             # all the checks: the page's type check and tests, then the Go tests
./serve.sh            # build, then restart the board in the background (see below)
./dev.sh              # serve.sh without the page build, then the page's dev server with hot reload (see below)
./test.sh -run TestX -v ./internal/...   # only the page build, then go test with these; name the packages too
```

The page is a Vue app in [frontend/](frontend). Both scripts build it first, in a `node`
Docker image, into `internal/server/web/dist`, and the binary embeds it. The build isn't
committed. The Node settings are in [scripts/node-docker.sh](scripts/node-docker.sh), and the
Go ones in [scripts/go-docker.sh](scripts/go-docker.sh). Docker's npm packages live in
`.cache/node-modules`, apart from any you install in `frontend/` yourself. The build fails
if the page has an inline script or style, which the server's CSP would block.

If `sprintdown-docs` is checked out next to this repo, `test.sh` mounts it read-only, so the
tests that run against it don't skip.

**Modules** are optional features built into sprintdown: a Go package in `internal/modules/`,
linked in by its `mod_<name>` build tag, and page code in `frontend/src/modules/`. A team
switches one on with `modules: [<name>]` in `sprintdown.yml`. The scripts build every module
but the ones for tests, named `test-<name>`. `SPRINTDOWN_BUILD_MODULES` names the ones to build
instead, comma-separated, or none when it's empty, such as
`SPRINTDOWN_BUILD_MODULES=test-echo ./serve.sh`. `./test.sh` runs the tests with every module
and with none. How to add one is in `docs/modules.md` in sprintdown-docs.

If you already have Node and Go installed, build the page with `npm ci && npm run build` in
`frontend/`, then `go build -o bin/sprintdown ./cmd/sprintdown` and `go test ./...` work too.
A binary built without the page still serves the API, and its page says to build it.

## Download a release

Each release has a binary for Linux, macOS and Windows, on amd64 and arm64, named
`sprintdown-<version>-<os>-<arch>`, and a `SHA256SUMS` file to check them with. There's nothing
else to install. Put it on your `PATH` as `sprintdown`, and on Linux and macOS run `chmod +x` on
it. The macOS binaries aren't notarized, so one downloaded in a browser needs
`xattr -d com.apple.quarantine sprintdown` first.

To make a release, push a tag starting with `v`, such as `v0.1.0`. CI runs `./test.sh`, builds
every binary with `./release.sh`, runs each one on its own platform with
`scripts/smoke-test.sh`, and only then publishes the release. A tag with a dash in it, such as
`v0.1.0-rc.1`, makes a prerelease.

## Show the board

```sh
./serve.sh                       # build, (re)start in the background, print the URL
./serve.sh --no-push --port 8790 # any flags go to sprintdown serve
./serve.sh stop
```

`serve.sh` builds with `build.sh`, stops the server it started last time, and starts the new
binary in the background, so the board always runs what was just built. With no `--repo`,
it serves `../sprintdown-docs` when that's checked out next to this repo. It only stops a
server it started itself, and its output is in `.cache/serve.log`. To run it in the
foreground instead: `./bin/sprintdown serve --repo ../sprintdown-docs`, then open the URL it
prints.

With a release binary, `sprintdown serve --background` does the starting part on every platform,
with no shell or Docker. It takes every other `serve` flag, returns once the board is up, prints
the URL and names the log. The log is in sprintdown's cache folder, one for each project and
branch, readable only by you, and starts over on each start. If this project's `serve` is already
running, it starts nothing and prints that one's URL. Stop it with `sprintdown stop`.

The List, at `#/list`, groups the tickets by sprint, with a section for each sprint in the scope and
one for the backlog, each with its tickets and points. It opens on Open, the active and planned sprints
and the backlog. All adds the closed sprints, or you can pick one sprint. Drag a row to reorder its
section, onto another section's rows to move it to that place, or onto a header or the strip above the
list to move it to that sprint. Selected rows move together. Click a header to fold it. Old `#/backlog`
links still work. Export CSV… saves the tickets the filters show, in the List's order, with a column for
each frontmatter field, and the body too when the dialog's checkbox is ticked, so a spreadsheet opens it
and `sprintdown import` reads it back.

The board's toolbar can close the current sprint, start the next one, and reopen the last closed one.
A dialog shows the dates and goal, where open tickets go, and backlog tickets to pick, and nothing
changes until you confirm. It's one commit, and the notice afterwards has an Undo button.

The board's picker lists every sprint with its state, then Backlog, and opens on the current sprint.
A closed sprint can be looked at but not rearranged: its cards can't be dragged or selected, and it
takes no drops. Its tickets can still be edited on their own pages.

It shows the sprint board, a list with filters and search, ticket pages, charts (burndown,
burn-up, cumulative flow, velocity and cycle time), a report for each sprint and epic, and a
page for new tickets. The board shows the branch as it is on the remote: while the page is
open, `serve` pulls every 5 seconds (`--pull-every`), so changes pushed by anyone, including
agents, show up on their own. Over SSH, its fetches and pushes share one connection, which
makes each one about a second faster, unless you set `GIT_SSH_COMMAND`, `GIT_SSH` or
`core.sshCommand` yourself.

Over that, the board shows the ticket changes in your clone that aren't pushed yet, committed
or not. Those cards show as your clone has them, are marked, and can't be moved, and the board
gives the commands to push or discard the change. Charts use only what's pushed. When your
clone is on another branch, none of its changes show.

The Sync button brings your clone level with the remote's branch, and its label says how, such as
"Sync with origin/main: 2 in, 1 out". This and the Auto-pull and Auto-push switches below are the
only things that touch your clone or send its commits: the button only when you click. If the clone is only behind it fast-forwards, if only ahead it pushes, and if both it
rebases and then pushes. A pull moves the whole branch, so the page says how many files other than
tickets come along. It never commits, stashes or resets. If a rebase hits a conflict, the clone
stays as it was and the board says why. There's no button when the clone is on another branch,
when a merge or rebase is in progress, when a commit not pushed yet changes files outside the
tickets folder, or when your uncommitted edits are in the way, as git would refuse: edits to files
the pull would change, or, when it rebases, edits to any tracked file. The board says which it is,
naming the files in the way, and the button comes back once they're committed or discarded.

The Auto-pull switch on the Settings page keeps your clone up to date without a click. It's off until you
turn it on, and it stays as you left it across restarts. While it's on and the page is open, your
clone fast-forwards whenever the remote's branch moves past it, so a drag or a push from elsewhere
reaches your files by itself. It moves the whole branch, not just the tickets, and it never commits,
rebases, resets or stashes. It leaves the clone as it is, and says why next to the switch and on the board, when the
clone is on another branch or a detached HEAD, when a merge or rebase is in progress, when you have
commits not pushed yet, or when git refuses because your uncommitted edits touch files the pull would
change. It tries again when something in the clone changes. Edits to other files stay as they are.

The Auto-push switch next to it sends the ticket commits you made in your clone without a click on
Sync. Moves on the board already push, so it's only about those. It's off until you turn it on, turning
it on pushes at once, and it stays as you left it across restarts. It only pushes: it never commits,
pulls, rebases, resets or stashes, and your uncommitted edits stay as they are. It leaves everything
as it is, and says why, when the clone is on another branch or a detached HEAD, when a merge or rebase
is in progress, when a commit not pushed yet changes a file outside the tickets folder, or when the
clone is also behind the remote's branch, which is for Sync to settle. With `no_push` set, it can't be
turned on.

The Settings page, at `#/settings`, also has the theme, which is system, light or dark and kept in
this browser, and shows the settings this `serve` is using. It doesn't write `sprintdown.yml`, and
those settings change there or when starting `serve`.

**Settings and the address.** `serve` and `check` read one settings file: `--config <path>`, of
any name, else `sprintdown.yml` in the folder `--repo` names, else in the current folder. Every
setting also has a flag and an environment variable, such as `--port` and `SPRINTDOWN_PORT`;
flags win over the environment, and both over the file. `sprintdown help serve` lists the flags,
and `sprintdown help check` those that matter to it, though it takes them all. The design's
Configuration section, in sprintdown-docs, has the rest.

Each project is a `serve` of its own, on its own port, so two boards are two tabs. With no port
set, it comes from a hash of the repo's path, in 20000 to 29999, and stays the same on every
start. If it's taken, `serve` uses the next free one and says so. A `port` that's set is used as
it is, and `serve` stops if it's taken. **`8787` is no longer the default**, so a board moves to
a new address unless its settings set a port. Open the URL `serve` prints once at the new address,
since a page keeps its token for each port.

A second `serve` on the same repo and branch shows the board read-only, and says which port the
first is on. It takes over by itself when the first stops, even if it's killed.

The owner box on a ticket's page lists every handle when it opens, and narrows them as you type:
those on the tickets, a `people` list from `sprintdown.yml` if it has one, and the repo's
collaborators when the remote is on GitHub and your `gh` is logged in. Down, Up and Enter, or a
click, pick one. Any other handle still works, and the page says it's new.

`people` can give a handle the name the board shows for it, as `Alice Smith (@alice)`, and the
owner box finds a handle by its name too. The ticket's `owner` stays the handle:

```yaml
people:
  - alice: Alice Smith
  - bo
```

Names need v0.3.0 or later: an older `sprintdown` fails to load a settings file that has them. Have
everyone upgrade before adding names to a shared `sprintdown.yml`.

The owners' avatars above the columns filter the board: pick one or more to show only their
tickets, or Unassigned for those with no owner. The counts follow, and the pick stays in the
URL, so a reload or a shared link keeps it.

Drag a card to another column to change its status, or onto a sprint above the columns,
including Backlog, to move it there. Each move is one commit, as you, pushed to the branch.
If the ticket changed meanwhile, or the push fails, the board says so and shows the ticket as
it is now (see [When there's a conflict](#when-theres-a-conflict)). `--no-push` keeps the commits
local.

Drag a card to a place in its column or its section of the List to put it in order. The place is kept in the
ticket's `rank` field, which agents can edit too.

On the board and the List, Ctrl or Cmd and click selects several cards, and Shift and click
selects a range. Esc or a plain click outside the cards clears the selection. Dragging a selected
card drags them all. A right-click on a card opens a menu for the selection, to send cards
to the current sprint, the next sprint or the backlog, or to move them to the top or bottom of their
list. A card that isn't selected becomes the selection first. On a card's ID, or a link in a row of
the List, it's the browser's own menu, to copy the link or open it in a new tab. Each of these is
one commit, and if one card can't move, none do.

Ctrl+Z, or Cmd+Z, undoes the last change the page made: a move, an action on several cards, a field
edit or a sprint close or start, one at a time, newest first, until the page reloads. Each undo is a
new commit that puts back the lines the change wrote, and if any of them changed since, nothing does.
Ctrl+Shift+Z, Cmd+Shift+Z or Ctrl+Y redoes what Ctrl+Z undid, until you make
another change. In a text box, these keys only undo or redo the typing.

New ticket creates a ticket, and a ticket's page edits its fields and its body, with a preview.
An epic is a ticket with `type: epic` in its frontmatter, and its title is the label other tickets
carry in `epic`. It isn't work in a sprint, so it stays off the board, the List, the charts and the
points, wherever it says it is. The epic report lists every epic ticket with its status, even with no
tickets yet, and links to it. An epic with a done or cancelled status is closed. Labels with no epic
ticket keep working as they do. `sprintdown check` reports two epic tickets with the same title.

Typing a label nothing has yet in the Epic box, on a ticket's page or the New ticket form, makes its
epic ticket in the same commit. The box says so first, and a link to it shows afterwards. A label
already on other tickets stays as it is, and a hand edit creates nothing.

Renaming an epic on its ticket page changes the label on all its tickets in one commit, and says how
many first. Its report carries on across the rename. Changing the title in the file changes only the
title.

Epic labels are colored. An epic ticket's ticket page has a color input, kept in its `color` field as
`"#5ec59f"`. A label with no color gets one from its text, the same on every page.

To cancel a ticket, set its Status there to a cancelled one, which keeps its file and history. It
leaves the board, charts and reports, and the List shows it only when its Status filter picks
that status. Tickets that depend on it stop waiting for it. Choosing another status brings it back.

It listens on 127.0.0.1 only and rejects requests from other sites. The URL it prints
carries a token, and the API answers only requests that carry it. The token is kept across
restarts, readable only by you, so an open page keeps working; `--new-token` makes a new one.
`sprintdown token` prints it.

`sprintdown stop` stops a project's `serve`, wherever it was started, and returns once it has
gone. It takes the same settings flags as `serve`, so run it from the project's folder or with
`--repo` or `--config`. It finds the `serve` from its port setting, the worktree's lock or the
project's usual port. A `serve` that moved to another port and holds no lock needs `--port`. It
exits with 0 when nothing is running, and with 1 if it can't stop that `serve`, or if another
project's `serve` answered on the port.

A `serve` that hangs, not answering or still running 10 seconds after it agreed, isn't killed:
`stop` names its PID and exits with 1. `sprintdown stop --force` kills it, but only the process
the worktree's lock names for this project, never another project's, and never one from an older
sprintdown, whose lock has no PID. `sprintdown stop --all` stops every `serve` on the machine
that holds a lock, whatever its project, with a line for each, and takes no settings flags. Add
`--force` to kill the ones that hang.

`sprintdown ps`, or `sprintdown list`, lists every `serve` on the machine that holds a lock, and
never stops one. Each line has its repo, branch, port, PID, when it started and its URL with the
token, so you can open it from there. One that doesn't answer is marked, with the
`stop --force` that kills it. `--json` prints the same as a JSON array, for scripts. Like
`stop --all`, it takes no settings flags, and a `serve` that holds no lock, such as a second,
read-only one, isn't listed.

## When there's a conflict

sprintdown never merges a conflict for you. It stops, says why, and leaves your clone as it was.
What happens depends on where the conflict shows up:

- **The ticket changed since the page loaded it.** Nothing is committed, and the board says what
  changed and shows the ticket as it is now. For a body edit, the page shows both versions, and
  saving again replaces the newer one. When you move several cards and one conflicts, none move.
- **The ticket has changes in your clone that aren't pushed.** It can't be moved or edited until
  you push or discard them.
- **Someone pushed during your move.** sprintdown pulls, checks the move again on top of what came
  in, and pushes once more. If the remote already has the same change, the move is done. If the
  move no longer holds, its commits are set aside (see below). If the pull or the second push
  fails, for example offline, the commit stays and goes out with the next move.
- **Commits not pushed earlier no longer apply.** They're set aside, on startup, on a background
  pull, or at the start of a move. A move that finds this doesn't go ahead, so look at the board
  and make it again.
- **Sync hits a conflict in your clone.** The rebase is aborted, so the clone is back where it was.
  The board names the ticket and gives the commands to do it by hand.

### Commits set aside

Setting aside keeps every commit sprintdown hasn't pushed, not only the one that conflicts, under
a ref named `refs/sprintdown/unpushed/<time>-<hash>`. sprintdown's worktree then goes back to the
remote's branch, so later pulls and moves work. Your own checkout isn't touched. The ref is in your
clone's repo, it isn't pushed, and sprintdown never deletes it.

However it happened, on startup, in a background pull or during a move, every page shows a message
for as long as the ref exists, including after a restart of `serve`. It gives the ref, the subjects
of the commits the remote's branch doesn't have, and the commands to get them back. Delete the ref
and the message goes away.

There's no button to bring the commits back. To do it by hand in your clone, with your own remote,
branch and ref in place of these:

```sh
git for-each-ref refs/sprintdown/unpushed   # list the refs
git log origin/main..<ref>                  # see the commits it keeps
git pull --ff-only                          # your branch has to be level with the remote first
git cherry-pick origin/main..<ref>          # apply them, oldest first
```

If a commit conflicts, fix the file and run `git add <file>`, then `git cherry-pick --continue`.
If the remote's version is the right one, run `git cherry-pick --skip`. Then run `git push`. Once
you have what you need, or if you don't want the commits, delete the ref with
`git update-ref -d <ref>`.

## Work on the page

```sh
./dev.sh                         # serve.sh, then the page's dev server, in the foreground
./dev.sh --repo X --no-push      # any arguments go to serve.sh
SPRINTDOWN_DEV_PORT=5174 ./dev.sh
./dev.sh stop                    # stop serve, as ./serve.sh stop does
```

`dev.sh` runs `serve.sh`, then Vite's dev server in the `node` image, and prints a URL on
port 5173 with the token. Open that one: an edit to a `.vue` or `.css` file in
`frontend/src` shows in the browser at once, without a reload. An edit to a `.ts` module
that no component holds, such as `store.ts`, reloads the page. The dev server forwards
`/api` to `serve`, so the board, moves and charts work as on the real page. Ctrl-C stops the
dev server; `serve` keeps running, as after `serve.sh`. After a change to the Go code, run
`./serve.sh` in another terminal, with the arguments you gave `dev.sh`: the dev page keeps
working, since the port and the token stay.

`dev.sh` starts without running `vite build`: the dev page is Vite's own, so the binary skips
the page's production build and embeds the last one, or no page. `serve`'s API works either
way. `npm ci` still runs only when the lockfile changed. To skip the page build elsewhere, set
`SPRINTDOWN_NO_PAGE_BUILD=1` for `build.sh` or `serve.sh`.

The dev page runs without `serve`'s CSP, since hot reload adds `<style>` tags. So something
the CSP blocks, such as a style added at runtime, works there but not on the real page:
check a change on the URL `serve.sh` prints before calling it done. Run `./serve.sh` for
that, since after `dev.sh` that URL shows the last page build, not your change.

`serve` checks every request's Host and Origin (see above). The dev server makes a request
from its own page look like one from `serve`'s page, and passes any other through as it
came, so `serve` still turns it away. It approves no CORS preflight, so other pages, even
ones on localhost, can't send the token header through it. The dev server's container
shares this machine's network, so on macOS and Windows, Docker Desktop needs host
networking turned on.

## Check tickets

```sh
./bin/sprintdown check --repo ../sprintdown-docs
```

Prints one line per problem (file, line when known, and the reason) and exits 1 if there are
any. It exits 2 if it can't run, for example with a bad `sprintdown.yml`. CI in a tickets repo can
run it on every push.

A mistake in `people`, such as a handle listed twice, says on which lines and how to fix it.
`check --fix` fixes what it safely can there first: a handle listed twice becomes one entry,
keeping its name, an empty name, as in `- alice:`, becomes the handle alone, and an entry with no
handle is taken out. It shows the lines it changed and leaves the rest of the file as it is. A
handle with two different names is left for you to choose. It never commits: look it over, then
commit and push it. Nothing else changes `sprintdown.yml`, `serve` included.

### A project's rules for tickets

A project says how to write a ticket in `INSTRUCTIONS.md` in its tickets folder. It's free
markdown, for people and agents. The New ticket form shows it in a "Rules for new tickets" section,
and `/next`, `/next-sprint` and `/plan-sprints` follow it. sprintdown doesn't enforce what it says,
and a project without one works as before. For a made-up shop:

```markdown
# Writing a ticket for the shop

- **New tickets** go in the backlog: `sprint: backlog`.
- **Points:** 1 for a fix, 2 for one change, 3 for a feature, 5 across the API and the app.
- **Epic:** one of `checkout`, `catalog` or `accounts`.
- **The body** says what the ticket delivers, and ends with a **Done when:** line someone can check.
```

The rules a project wants checked go in `sprintdown.yml`. They're all off until set, and
`sprintdown check`, CI and the board then apply them to every ticket, moves and creates too:

```yaml
required_fields: [points, epic]     # fields a ticket must have
required_text: ["**Done when:**"]   # text its body must contain
allowed_points: [1, 2, 3, 5]        # the only values points can take
rules_from: 120                     # SHOP-119 and older aren't held to them
```

Each problem names its setting, such as `points 8 isn't in allowed_points: 1, 2, 3, 5`. A create
that breaks one is stopped. A ticket that already broke one before the rules came in can still
move. Epic tickets aren't held to them.

## Import tickets from another tracker

Export the tickets as CSV or JSON, then, in the tickets repo:

```sh
./bin/sprintdown import export.csv --map 'Key=id,Summary=title,Story Points=points,Blocked by=depends_on,Description=body'
```

A column named like a field, such as `title` or `depends_on`, fills it, and `--map` names the
others. The other columns are left out, and listed. Statuses and sprints the project doesn't have
are listed with what they can map to, and nothing is written until each is mapped:

```sh
./bin/sprintdown import export.csv --map '...' --status 'Open=todo,In Progress=in-progress,Done=done' --sprint 'Sprint 12=backlog'
```

Keys that match the ID pattern, such as `SPD-12`, are kept. Otherwise every ticket gets the next
free ID, in the export's order, `depends_on` too, and the commit message lists the old keys. The
result must pass `sprintdown check` before anything is written. The tickets then land in one
commit, with nothing else in it, and aren't pushed. The details are in the design's Importing
tickets section, in sprintdown-docs.

## Make PDFs

With the `pdf` module switched on, `modules: [pdf]` in `sprintdown.yml`, in the tickets repo:

```sh
./bin/sprintdown pdf SPD-1               # SPD-1.pdf
./bin/sprintdown pdf --sprint 9          # sprint-9.pdf: the sprint's tickets, after a page that lists them
./bin/sprintdown pdf --epic checkout     # epic-checkout.pdf
./bin/sprintdown pdf SPD-1 SPD-2 -o two.pdf
```

It needs no `serve` and no browser, and reads the files as they are. The ticket page and the
sprint and epic reports have a "Download PDF" button too. The fonts are in the PDF, so Greek,
Cyrillic, Korean, Chinese and Japanese come out right. For one ticket in the browser, the page's
"Print or save as PDF" does the same with no module. The details are in `docs/modules.md` in
sprintdown-docs.

## Check for forbidden words

Both repos are meant to be shareable, so on every push CI fails if a word on a forbidden list
shows up: in a file, a file's name or anywhere in the history, as a change, a commit message or
an author. Words match in any case, inside longer words too.

The list itself is never committed:

- **In CI:** it's the `FORBIDDEN_WORDS` secret, one word or phrase on a line, set in each repo
  with `gh secret set FORBIDDEN_WORDS < .forbidden-words`. Without it, the check fails.
- **On your machine:** put the same list in `.forbidden-words`, which git ignores, and run
  `scripts/check-words.sh` before pushing. CI only catches a word after it's pushed.

It prints where it found a word, never the word. A word in an older commit stays there until
the history is rewritten, so the check keeps failing until then.

## Claude Code commands

[.claude/commands/](.claude/commands/) has commands for working on any project whose
tickets are in sprintdown's format:

- `/next`: pick the next ready ticket of the current sprint, start it, and set it to done
  when it's finished. The move to `in-progress` is a commit of its own, so the history shows
  when the work began and the charts count cycle times from there. `/next SPD-5` takes a specific ticket. When the sprint has nothing
  ready, it asks whether to add a backlog ticket to the sprint, or to start or create a
  sprint with `/next-sprint`. At the end it commits only the files the ticket's work changed,
  lists the other uncommitted files it left out, and asks before pushing commits that were
  already waiting to go out. When a commit or push fails partway, `/next SPD-5` picks up the
  landing: it skips the repos that landed and lands the rest, with the ticket's `done` last.
- `/next-sprint`: start the next sprint. It either starts one already planned in the sprints
  file or creates one. It proposes dates, a goal and tickets, and changes nothing until you
  agree. `/next-sprint <goal>` sets the goal.
- `/plan-sprints`: plan the sprints after the current one without starting any. It adds
  them to the sprints file, or reviews the ones already planned, and fills them with
  backlog tickets in dependency order, up to the points recent sprints finished.
  `/plan-sprints 3` plans three. Text after the number is the goal of a single sprint, or a
  theme for several. It changes nothing until you agree.
- `/whats-next`: show the current sprint, the ticket candidates in order (in progress, ready,
  blocked, and ready backlog tickets), and loose ends like uncommitted or unpushed work. It
  ends with the next step and the command to run for it, and changes nothing.
  `/whats-next 10` shows up to 10 candidates in each list.

They all follow the order you set by dragging cards on the board: ready tickets with a `rank`
come first, lowest rank first, and those without one follow, the ones others depend on first.
A rank doesn't make a blocked ticket ready.

One tickets repo can hold the work for several code repos. Name them in its `CLAUDE.md` or
`README.md`, with what each one holds, and give a ticket `repos: [shop-api, shop-web]` to say
where its work goes. `/next` works in those repos and follows their `CLAUDE.md` files, runs each
one's checks, and proposes a commit for each, with the ticket's `done` commit landing last. The
code repos land in the order of the list, unless a rule in the tickets repo's `CLAUDE.md` sets
another, such as a server before the page that calls it, and `/next` shows the order before any
commit. It asks when a ticket has no `repos` field or names a repo that isn't listed. `/whats-next` checks
every repo for loose ends, and reports open tickets whose `repos` field names a repo that isn't listed.
A project with one code repo needs none of this.

They work in sessions opened in this repo. To have them in every project, link them into
your user commands folder:

```sh
ln -s "$PWD/.claude/commands/next.md" ~/.claude/commands/next.md
ln -s "$PWD/.claude/commands/next-sprint.md" ~/.claude/commands/next-sprint.md
ln -s "$PWD/.claude/commands/plan-sprints.md" ~/.claude/commands/plan-sprints.md
ln -s "$PWD/.claude/commands/whats-next.md" ~/.claude/commands/whats-next.md
```

## License

MIT. See [LICENSE](LICENSE).

The `pdf` module embeds fonts under their own licenses: the Go fonts, from `golang.org/x/image`,
Nanum Gothic, under the SIL Open Font License 1.1, and Droid Sans Fallback, under the Apache
License 2.0 ([internal/modules/pdf/fonts](internal/modules/pdf/fonts/README.md)).
