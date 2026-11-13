---
description: Plan the next sprintdown sprint or sprints - dates, goals and backlog tickets, without starting any
argument-hint: "[how many sprints, default 1] [goal or theme]"
disable-model-invocation: true
---

Plan the next sprints. Arguments: $ARGUMENTS

This works with any project whose tickets are in sprintdown's format. It plans sprints that
come after the current one: it never starts a sprint, closes one early, or changes the
current sprint or its tickets. Starting a sprint is `/next-sprint`'s job.

**Arguments:**
- **A leading number:** how many sprints to plan. Without one, plan 1.
- **Any other text:** with one sprint, it's that sprint's goal. With several, it's a theme:
  tickets that fit it come first, and each sprint still gets its own goal.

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
- **Last sprint:** the one with the highest number.
- **Epic ticket:** one with `type: epic` in its frontmatter, wherever it says it is. It isn't work:
  leave it out of every list and count here, and never pick it.
- **Cancelled ticket:** one whose status is in `cancelled_statuses`, by default `cancelled`.
  It's neither done nor open, so it's left out of every list and count here. A ticket that
  depends on one doesn't wait on it: for `depends_on`, cancelled counts as done.
- **Done ticket:** one whose status is in `done_statuses`. Every other ticket that isn't
  cancelled is **open**.
- **Backlog ticket:** an open ticket with `sprint: backlog`.
- **Unblocks:** how many open tickets depend on a ticket, directly or through others.

## 3. Which sprints

Plan the first N sprints after the current one, or after today if there's no current sprint,
where N comes from the arguments.

- **Planned sprints already there** count toward N. Review them rather than adding more:
  their tickets stay in unless the user takes them out, and they're filled up to capacity.
- **Missing ones** are created after the last sprint, numbered on from it.
- **No current sprint and none is planned:** say that `/next-sprint` starts one today,
  and ask whether to run that instead or to plan sprints that start tomorrow.

## 4. Dates

- **First new sprint:** starts the day after the last sprint's `end`. If that's today or
  earlier, it starts tomorrow, so it stays planned rather than current.
- **Each one after it:** starts the day after the one before it ends.
- **Length:** the same number of days as the last sprint, counting both its `start` and
  `end`. With no sprints yet, ask, and suggest two weeks.
- **Planned sprints already there** keep their dates, unless the user changes them. If they
  overlap each other or the current sprint, or leave a gap, say so and propose dates that
  fix it.

## 5. Capacity

- **From history:** the average of the points that reached a done status in each of the
  last three finished sprints, or in as many as there are.
- **No finished sprint:** ask the user for points per sprint. Suggest the open points in the
  backlog divided by N, rounded up.
- Treat it as a guide, not a hard limit. Say which number you used and where it came from.

## 6. Place the tickets

Candidates are the open tickets in the planned sprints from step 3 and the backlog tickets.
Open tickets in the current sprint stay where they are: whether they carry over is decided
by `/next-sprint` when the current sprint ends. Count them as done when placing tickets that
depend on them, and say which placed tickets wait on them.

Fill the sprints one at a time, in order:

1. **Kept tickets:** the tickets already in a planned sprint come first.
2. **Ready rule:** a ticket can go in a sprint only if every one of its `depends_on` tickets
   is done, cancelled, in the current sprint, or placed in that sprint or an earlier one. Prefer an
   earlier one when a sprint would otherwise hold a long chain.
3. **Order:** tickets that fit the theme come first, if there is one. Then tickets with a
   `rank`, lowest rank first, with equal ranks by the lowest number. That's the order people
   set on the board. Then those that unblock the most, then those that help one goal, such as
   the rest of an epic already in the sprint. Break ties by the lowest number.
4. **Capacity:** stop adding when the next ticket would take the sprint well past capacity,
   and try a smaller ticket that fits. A ticket bigger than the capacity goes in a sprint on
   its own, flagged so the user can split it.
5. **No points:** a ticket without `points` counts as 0. Flag it so the user can size it.
6. **Owners:** include tickets owned by anyone, and show the owner. Flag a sprint where one
   owner has most of the points.

Tickets that don't fit in the N sprints stay in the backlog.

## 7. Propose it

For each sprint, show:
- its number, whether it's planned already or new, and its start and end dates;
- a goal:
  - the arguments, when planning one sprint;
  - otherwise, for a planned sprint, the goal it already has;
  - otherwise a one-line suggestion drawn from its tickets;
- a table of its tickets: ID, title, points, owner, and why it's in this sprint;
- its total points against the capacity.

Then show:
- **Left in the backlog:** the tickets that could have gone in, and the blocked ones with
  what each waits on;
- **Waiting on the current sprint:** placed tickets that need an open ticket in the current
  sprint to finish first;
- **Flags:** tickets without points, tickets bigger than the capacity, and any date fixes.

Ask the user to confirm or change the number of sprints, the dates, the goals and the
tickets. Redo the plan with their changes and show it again. Change nothing until they agree.

## 8. Apply it

- **New sprints:** add an entry for each one to the sprints file with `number`, `start`,
  `end`, `goal` and, when the file uses states, `state: planned`, in the same format as
  the entries already there. Don't reformat the others. Starting one, which makes it
  `active`, is `/next-sprint`'s job.
- **Planned sprints already there:** change only the lines that changed: `start:`, `end:`
  or `goal:`.
- **Tickets:** change only the `sprint:` line of each ticket moved in or out. A ticket taken
  out of a planned sprint goes back to `backlog`. Leave `status:` and the rest of the
  frontmatter alone.
- **Never** change the current sprint's entry or the `sprint:` of its tickets.
- **Check:** if a `sprintdown` binary is available, run `sprintdown check --config <its
  sprintdown.yml>` and fix what it reports.

## 9. Finish

1. Show the diff and propose a commit message: `Sprint <n>: plan` followed by the goal for
   one sprint, or `Sprints <first>–<last>: plan` followed by one line per sprint's goal.
2. **Wait for the user's go-ahead before every commit and push.** A go-ahead covers only
   the diff that was shown.
3. Then say that `/next-sprint` starts the first planned sprint when the current one ends,
   and `/whats-next` shows where things stand.
