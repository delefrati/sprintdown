---
description: Show the next candidate sprintdown tickets and next steps, without changing anything
argument-hint: "[how many candidates, default 5]"
model: sonnet
effort: medium
---

Show what's next on the board. Arguments: $ARGUMENTS

This works with any project whose tickets are in sprintdown's format. It only reads and
reports: it never edits a file, commits or pushes. If the arguments are a number, show that
many candidates in each list instead of 5.

## 1. Find the repos

- **Tickets repo:** the folder with a `sprintdown.yml`. If that file sets `repo`, the tickets
  repo is there instead, counted from the file.
  1. Try the current folder first.
  2. Then look in its direct subfolders and in its sibling folders.
  3. If more than one has a `sprintdown.yml`, list them and ask which one.
  4. If none does, say so and stop.
- **Code repos:** the ones named in the tickets repo's `CLAUDE.md` or `README.md`, usually
  one, or several with what each one holds. If they don't name any and the tickets repo is
  called `<name>-docs`, use the sibling `<name>` folder. If there's still none, skip the code
  repo checks in steps 4 and 5. Tickets and code may also share one repo.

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
- **Epic ticket:** one with `type: epic` in its frontmatter, wherever it says it is. It isn't work:
  leave it out of every list and count here, and never pick it.
- **Cancelled ticket:** one whose status is in `cancelled_statuses`, by default `cancelled`.
  It's neither done nor open, so it's left out of every list and count here. A ticket that
  depends on one doesn't wait on it: for `depends_on`, cancelled counts as done.
- **Done ticket:** one whose status is in `done_statuses`. Every other ticket that isn't
  cancelled is **open**.
- **Ready ticket:** a `todo` ticket whose `depends_on` tickets are all done or cancelled.
- **Blocked ticket:** a `todo` ticket with a `depends_on` ticket that isn't done or cancelled.
- **Order:** tickets with a `rank` first, lowest rank first, with equal ranks by the lowest
  number. That's the order people set on the board. Then the others, by how many open tickets
  depend on them, directly or through others, most first. Break ties by the lowest number.
- **The user's handle:** owners are git host handles. Get the user's from
  `gh api user -q .login` if that works. If it doesn't, don't ask: show owners as they are.

If the sprints file has no sprints, report that and skip to step 5.

## 3. Sprint and tickets

**Sprint.** Show the sprint number, dates, goal and days left, counting today. Show the
points done against the sprint's total, and the tickets done against its count. If no sprint
is current, say so, and show the planned sprint instead if there is one.

**Tickets.** List these groups for the current sprint, in this order. Leave out an empty
group.

1. **In progress:** tickets with status `in-progress`. Each one is a candidate to resume.
2. **Waiting on another step:** tickets in any other open status that isn't `todo`, such as
   `review`. Say what each one waits on.
3. **Ready:** in the order above. Mark tickets owned by someone other than the user, and
   say how many open tickets each one unblocks.
4. **Blocked:** with each one, the tickets it waits on and their status.

**Backlog.** When the current sprint has no ready tickets, or is close to its end, also
list the ready backlog tickets in the same order, with their points.

**Planned sprint.** If there's a planned sprint, give its number, start date and goal, and
how many tickets are in it.

For each ticket, show its ID, title, points, status and owner, in a table.

## 4. Loose ends

Check the tickets repo and every code repo with read-only git commands, such as `git status
--short` and `git log @{upstream}..HEAD --oneline`. With several code repos, name the repo in
what you report. Report:
- uncommitted changes, and which ticket they look like they're for;
- commits that haven't been pushed;
- tickets set to a done status that haven't been committed;
- open tickets whose optional `repos` field has a name that isn't one of the code repos from
  step 1, with the name. This holds with one code repo too, and with none every name counts.
  It only reads the tickets, so it's checked even when step 1 skips the code repo checks;
- tickets set to `in-progress` with no related change in the code repos named in their
  `repos` field, or in any code repo when they have no such field. One with an unlisted name
  is reported as above instead, since that repo can't be checked.

If a `sprintdown` binary is available, run `sprintdown check --config <its sprintdown.yml>`
and report what it finds.

Leave out anything that's clean.

## 5. Release

Say whether a release is due. Never create or push a tag: whether a version is worth keeping
is the user's call. Do this for each code repo with a **release workflow**, a file in
`.github/workflows/` that runs on a pushed tag (`on: push: tags`). For a repo without one,
say nothing about releases. With several code repos, name the repo.

1. **Last release:** the newest tag starting with `v` on the remote's default branch, such
   as `git describe --tags --abbrev=0 --match 'v*' origin/main`. With none yet, every commit
   counts as new.
2. **Changes users would notice:** the commits since then that change the program or the
   page. A commit that only touches tests or docs doesn't count. The tickets repo's
   `CLAUDE.md` may have a **Releases** section that says which paths count. If no commit
   counts, say nothing about releases.
3. **Not now:** if the latest run of a workflow on the default branch failed (`gh run list
   --branch <branch>`), or the repo has commits not pushed or changes not committed (step 4),
   say that instead of suggesting a tag.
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

## 6. Recommend

End with the single next step that fits best, and the command to run for it:

1. **Loose ends first:** finish, commit or push the work that's already there.
2. **Resume:** `/next <ID>` for a ticket in progress.
3. **Start:** `/next` for the top ready ticket in the current sprint, or `/next <ID>` when
   another one is a better fit, with why.
4. **Fill the sprint:** `/next` again, which offers to add a ready backlog ticket, when the
   current sprint has nothing ready but isn't done.
5. **New sprint:** `/next-sprint` when the current sprint is done, no sprint is current,
   or there are no sprints yet.

Add up to two other steps that would also make sense, each in one line. When no sprint is
planned and the backlog has ready tickets, one of them is `/plan-sprints` to plan ahead. When
a release is due (step 5), one of them is its tag commands. Keep the whole
report short enough to read at a glance. Don't start any of the work.
