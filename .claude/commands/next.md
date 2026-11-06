---
description: Pick the next sprintdown ticket from the current sprint and start working on it
argument-hint: "[ticket ID, e.g. SPD-5]"
---

Pick the next ticket and start it. Arguments: $ARGUMENTS

This works with any project whose tickets are in sprintdown's format.

## 1. Find the repos

- **Tickets repo:** the folder with a `sprintdown.yml`. If that file sets `repo`, the tickets
  repo is there instead, counted from the file.
  1. Try the current folder first.
  2. Then look in its direct subfolders and in its sibling folders.
  3. If more than one has a `sprintdown.yml`, list them and ask which one.
  4. If none does, say so and stop.
- **Code repo:** the one named in the tickets repo's `CLAUDE.md` or `README.md`. If they
  don't name one and the tickets repo is called `<name>-docs`, use the sibling `<name>`
  folder. Otherwise ask. Tickets and code may also share one repo.
- **Rules:** read the `CLAUDE.md` of both repos and follow them for the rest of this command.

## 2. Load the board

Read `sprintdown.yml`, the sprints file, and the frontmatter of every ticket. Use only the
files. Never trust a ticket list from memory or from earlier in the conversation.

- **Sprint state:** a sprint's `state` in the sprints file: `planned`, `active` or
  `closed`. A sprint without one gets it from its dates: `closed` once its `end` is before
  today, `active` while today is between its `start` and `end`, `planned` before its `start`.
- **Current sprint:** the active sprint, and one the file marks `active` before one that's
  active by its dates. There may be none, as between sprints.
- **Planned sprints:** the planned ones, in order of `start`.

If there's no current sprint, say so, and ask the user to run `/next-sprint`: it starts the
first planned sprint, or creates one. Then stop.

## 3. Choose the ticket

If the arguments name a ticket ID, take that ticket. If its `depends_on` tickets aren't all
done or cancelled, say which ones aren't before starting.

Otherwise, pick in this order:
1. **In progress:** a ticket in the current sprint with status `in-progress` is resumed
   first. If there are several, list them and ask which one.
2. **Ready:** a `todo` ticket in the current sprint whose `depends_on` tickets all have a
   done or cancelled status (`done_statuses` and `cancelled_statuses` in `sprintdown.yml`).
   - Skip tickets owned by someone other than the user. Owners are git host handles. Get
     the user's handle from `gh api user -q .login` if that works, or ask.
   - Take tickets with a `rank` first, lowest rank first, with equal ranks by the lowest
     number. That's the order people set on the board.
   - Among those without a `rank`, prefer a ticket that other open tickets depend on. Break
     ties by the lowest number.
3. **Nothing ready:** say so.
   - If every ticket in the current sprint has a done or cancelled status (`cancelled_statuses`
     in `sprintdown.yml`, by default `cancelled`), say the sprint is complete.
   - Otherwise, list the blocked tickets and what each one waits on.

   Then ask the user which of these to do. Offer only the ones that apply:
   - **Add a ticket to this sprint:** list the ready backlog tickets, in the order above.
     When the user picks one, change only its `sprint:` line to the current sprint, then
     carry on from step 4 with it.
   - **Start the planned sprint:** when there's a planned sprint, ask the user to run
     `/next-sprint` to start it.
   - **Create a new sprint:** when there's no planned sprint, ask the user to run
     `/next-sprint` to plan one.

   Never move a ticket out of `backlog` unless the user picked it.

## 4. Present it

In a few lines, give:
- the ID and title;
- why this one was picked;
- its "Done when";
- which tickets it unblocks.

Then move it to `in-progress` by editing only its `status:` line. Don't change anything
else in the frontmatter.

**Commit the start on its own**, so the history shows when the work began and cycle times
count from there:
- Don't ask for a go-ahead. Commit only that ticket file in the tickets repo, with the
  message `<ID>: status todo → in-progress`, the same message a move on the board makes.
  Push it, then start the work.
- If the file has uncommitted changes this command didn't make, or the commit or push fails,
  say so and ask before going on.
- A ticket resumed because it was already `in-progress` gets no new commit.

## 5. Do the work

- **Read** the ticket body and the docs it links to.
- **Scope:** build only what the ticket asks for. Write anything else down as a proposed
  new ticket instead of building it.
- **Unclear tickets:** if the ticket is unclear or conflicts with the docs, stop and ask
  before writing code.
- **Where things go:** code goes in the code repo, with tests. Ticket files stay in the
  tickets repo.
- **Before calling it done:** run the checks the code repo's `CLAUDE.md` lists. If it lists
  none, ask which checks to run.

## 6. Finish

When the ticket's "Done when" is met:
1. Set its `status:` to `done`, again as a one-line edit.
2. Show what changed in both repos and propose commit messages: `<ID>: <what>` for the
   code, `<ID>: done` for the ticket.
3. **Wait for the user's go-ahead before these commits and pushes.** A go-ahead covers only
   the diff that was shown.
