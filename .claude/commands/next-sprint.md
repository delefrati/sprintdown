---
description: Start the next sprintdown sprint - a planned one, or a new one with dates, goal and tickets
argument-hint: "[goal]"
disable-model-invocation: true
---

Start the next sprint. Arguments: $ARGUMENTS

This works with any project whose tickets are in sprintdown's format. If the arguments are
given, they're the goal of the sprint.

## 1. Find the repos

- **Tickets repo:** the folder with a `sprintdown.yml`. If that file sets `repo`, the tickets
  repo is there instead, counted from the file.
  1. Try the current folder first.
  2. Then look in its direct subfolders and in its sibling folders.
  3. If more than one has a `sprintdown.yml`, list them and ask which one.
  4. If none does, say so and stop.
- **Code repos:** the ones named in the tickets repo's `CLAUDE.md` or `README.md`, usually
  one, or several with what each one holds. If they don't name any and the tickets repo is
  called `<name>-docs`, use the sibling `<name>` folder. Tickets and code may also share one
  repo.
- **Rules:** read the `CLAUDE.md` of the tickets repo and of each code repo, and follow them
  for the rest of this command. When the tickets dir has an `INSTRUCTIONS.md`, the
  project's rules for writing a ticket, read it too, and follow it for any ticket this
  command writes or proposes.

## 2. Load the board

Read `sprintdown.yml`, the sprints file, and the frontmatter of every ticket. Use only the
files. Never trust a ticket list from memory or from earlier in the conversation.

- **Sprint state:** a sprint's `state` in the sprints file: `planned`, `active` or
  `closed`. A sprint without one gets it from its dates: `closed` once its `end` is before
  today, `active` while today is between its `start` and `end`, `planned` before its `start`.
- **Current sprint:** the active sprint, and one the file marks `active` before one that's
  active by its dates. There may be none, as between sprints.
- **Planned sprints:** the planned ones, in order of `start`.
- **Planned sprint:** the first planned sprint.
- **Last sprint:** the one with the highest number.
- **Epic ticket:** one with `type: epic` in its frontmatter, wherever it says it is. It isn't work:
  leave it out of every list and count here, and never pick it.
- **Open ticket:** one whose status isn't in `done_statuses` or `cancelled_statuses` (by
  default `cancelled`). A cancelled ticket stays where it is, and isn't counted or carried over.

## 3. Start or create

- **There's a planned sprint:** start it rather than adding another. Its dates come from
  step 4, and its tickets are reviewed in step 5.
- **There's none:** create the next one, numbered after the last sprint.

If the current sprint still has open tickets, say which ones. Ask whether to go ahead,
with the next sprint starting when this one ends, or to stop.

## 4. Dates

- **The current sprint has no open tickets:** ask whether to close it early. Recommend yes:
  - Set its `end` to yesterday, and the next sprint starts today.
  - If the current sprint started today, its `end` can't go earlier. Set it to today, and
    the next sprint starts tomorrow.

  If the user says no, the next sprint starts the day after the current one's `end`.
  Either way, it's the active sprint from now on (step 7), so the board and `/next` move on
  to it at once, whatever the dates say.
- **No sprint is running:** the next sprint starts today.
- **Starting a planned sprint:**
  - Move its `start` to that day only if the day comes before its planned start.
  - Keep its length by moving its `end` by the same number of days.
  - Keep its dates as they are if the user prefers.
- **Creating a sprint:**
  - Its length is the same number of days as the last sprint, counting both its `start`
    and `end`.
  - With no sprints yet, ask, and suggest two weeks.

## 5. Pick the tickets

1. **Capacity:** use the points that reached a done status in the last finished sprint as a
   guide, not a hard limit. With no finished sprint, don't set one.
2. **Already in the sprint:** when starting a planned sprint, its tickets stay in unless the
   user takes them out.
3. **Carry over:** open tickets from the sprint that's ending come next. Ask about each one,
   or about all of them together if there are many.
4. **Candidates:** backlog tickets that are ready, meaning all their `depends_on` tickets are
   done or cancelled. Also include tickets that will be ready once other picked tickets are done.
5. **Order:** put tickets with a `rank` first, lowest rank first, with equal ranks by the
   lowest number. That's the order people set on the board. Then put tickets that more open
   tickets depend on first, then the lowest number.
6. **Owners:** include tickets owned by anyone, and show the owner.

## 6. Propose it

Show:
- the sprint number, whether it's planned or new, its start and end dates, and whether the
  current sprint closes early;
- a goal:
  - the arguments, if given;
  - otherwise, for a planned sprint, the goal it already has;
  - otherwise a one-line suggestion drawn from the picked tickets;
- a table of the picked tickets: ID, title, points, owner, and why each one is in;
- the total points against the capacity;
- the ready tickets left out, and the blocked ones with what each waits on.

Ask the user to confirm or change the dates, the goal and the tickets. Change nothing until
they agree.

## 7. Apply it

- **New sprint:** add an entry to the sprints file with `number`, `start`, `end`, `state`
  and `goal`, in the same format as the entries already there, with `state: active`. Don't
  reformat the others.
- **Planned sprint:** change only the lines that changed: `start:`, `end:` or `goal:`, and
  set its `state:` to `active`.
- **The sprint that ends:** set the current sprint's `state:` to `closed`. When it closes
  early, also change its `end:` line.
- **States for the first time:** when no sprint has a `state` yet, add one to every sprint,
  by number: `closed` for those with a lower number than the one starting, `active` for
  it, `planned` for those with a higher number. Say that this is when the sprints file
  starts using states.
- **Tickets:** change only the `sprint:` line of each ticket moved in or out. Leave
  `status:` and the rest of the frontmatter alone.
- **Check:** if a `sprintdown` binary is available, run `sprintdown check --config <its
  sprintdown.yml>` and fix what it reports.

## 8. Finish

1. Show the diff and propose the commit message `Sprint <n>: start` followed by the goal.
2. **Wait for the user's go-ahead before every commit and push.** A go-ahead covers only
   the diff that was shown.
3. When a sprint ended, say whether a release is due (step 9).
4. Then suggest running `/next` to start the first ticket.

## 9. Release

Never create or push a tag: whether a version is worth keeping is the user's call. Do this
for each code repo with a **release workflow**, a file in `.github/workflows/` that runs on a
pushed tag (`on: push: tags`). For a repo without one, say nothing about releases. With
several code repos, name the repo.

1. **Last release:** the newest tag starting with `v` on the remote's default branch, such
   as `git describe --tags --abbrev=0 --match 'v*' origin/main`. With none yet, every commit
   counts as new.
2. **Changes users would notice:** the commits since then that change the program or the
   page. A commit that only touches tests or docs doesn't count. The tickets repo's
   `CLAUDE.md` may have a **Releases** section that says which paths count. If no commit
   counts, say nothing about releases.
3. **Not now:** if the latest run of a workflow on the default branch failed (`gh run list
   --branch <branch>`), or the repo has commits not pushed or changes not committed, say
   that instead of suggesting a tag.
4. **The project's conditions:** the Releases section may say what a version waits on. While
   one of those conditions holds, say what the version waits on instead of suggesting a tag.
5. **Tickets:** take the ticket IDs at the start of the commit subjects since the last release,
   such as `SPD-12: ...`. Count them, and how many of them have a commit that counts in 2.
6. **Version:** read the tickets that change the program. Before `1.0`, a new feature or a
   breaking change makes the next `0.x`, and fixes alone make the next `0.x.y`. From `1.0`
   on, a breaking change makes the next major version. With no release yet, it's the version
   the Releases section names, else `v0.1.0`.
7. **Say it:** in one line, the tickets done since the last release, how many change the
   program, and the version, with why. Then the commands to tag the default branch and push
   the tag, such as `git tag v0.2.0 origin/main && git push origin v0.2.0`, run in the code
   repo.
