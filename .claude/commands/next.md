---
description: Pick the next sprintdown ticket from the current sprint and start working on it
argument-hint: "[ticket ID, e.g. SPD-5]"
disable-model-invocation: true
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
- **Code repos:** the ones named in the tickets repo's `CLAUDE.md` or `README.md`, usually
  one, or several with what each one holds. If they don't name any and the tickets repo is
  called `<name>-docs`, use the sibling `<name>` folder. Otherwise ask. Tickets and code may
  also share one repo.
- **Rules:** read the `CLAUDE.md` of the tickets repo and follow it for the rest of this
  command. Do the same for the code repo when there's one. With several, step 4 says which.
  When the tickets dir has an `INSTRUCTIONS.md`, the project's rules for writing a ticket,
  read it too, and follow it for any ticket this command writes or proposes.

## 2. Load the board

Read `sprintdown.yml`, the sprints file, and the frontmatter of every ticket. Use only the
files. Never trust a ticket list from memory or from earlier in the conversation.

- **Sprint state:** a sprint's `state` in the sprints file: `planned`, `active` or
  `closed`. A sprint without one gets it from its dates: `closed` once its `end` is before
  today, `active` while today is between its `start` and `end`, `planned` before its `start`.
- **Current sprint:** the active sprint, and one the file marks `active` before one that's
  active by its dates. There may be none, as between sprints.
- **Planned sprints:** the planned ones, in order of `start`.
- **Epic ticket:** one with `type: epic` in its frontmatter, wherever it says it is. It isn't work:
  leave it out of every count here, and never pick it.

If there's no current sprint, say so, and ask the user to run `/next-sprint`: it starts the
first planned sprint, or creates one. Then stop.

## 3. Choose the ticket

If the arguments name a ticket ID, take that ticket. If its `depends_on` tickets aren't all
done or cancelled, say which ones aren't before starting.

**A landing to finish:** when the named ticket's file has an uncommitted change to a done
status in the tickets repo, and its last committed status isn't a done one, an earlier finish
stopped partway. Go to step 7 instead of step 4: it makes no start commit and doesn't redo the
work.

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

**Which code repos:** a ticket's optional `repos` field, such as `repos: [shop-api, shop-web]`,
names the code repos it works in, using the names from step 1.
- With one code repo and no `repos` field, it works in that one.
- With several code repos and no `repos` field, or with a name that isn't listed, ask which
  ones before starting. Don't add the field to the ticket.
- With several code repos, read the `CLAUDE.md` of the ones it works in and follow them for
  the rest of this command.

In a few lines, give:
- the ID and title;
- why this one was picked;
- its "Done when";
- which tickets it unblocks;
- the code repos it works in, when the project has several.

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
- **Where things go:** code goes in the code repos from step 4, with tests. Ticket files stay
  in the tickets repo. If the work needs another code repo, say so and ask before changing it,
  and follow its `CLAUDE.md` too.
- **Branches:** when a code repo's `CLAUDE.md` says to work on a branch, and the repo is on
  its default branch, create the branch it names before changing anything, or one named after
  the ticket in lower case, such as `spd-12`. A resumed ticket goes back to its branch when
  there's one.
- **Before calling it done:** run the checks listed in the `CLAUDE.md` of each code repo you
  changed. With just one code repo, run its checks whatever you changed. The ticket is done
  only when all of them pass. If one lists none, ask which checks to run.

## 6. Finish

When the ticket's "Done when" is met:
1. Set its `status:` to `done`, again as a one-line edit.
2. **Commit on the ticket's branch without asking:** in each code repo where the work is on
   a branch other than the default branch, commit it there now, with the message
   `<ID>: <what>`. Don't push it or merge it yet. Commit only the files this ticket's work
   changed, naming each one, never with `git add -A`, `git add .` or `git commit -a`. If a
   commit fails, say so and stop.
3. Show what changed in the tickets repo and in each code repo you changed, and propose commit
   messages: `<ID>: <what>` for each code repo still to commit, `<ID>: done` for the ticket.
   For a code repo committed on its branch in step 2, show that commit, and that landing it
   merges the branch into the default branch, pushes that, and deletes the branch, unless
   its `CLAUDE.md` says to land a branch another way. In each of these repos, also show what
   landing would take along that isn't this ticket's work:
   - **Other uncommitted files:** list the changed or untracked files this ticket's work
     didn't touch. They stay out of the commit.
   - **Unpushed commits:** list the commits the push would send that are already there, the
     ones ahead of the upstream of the branch being pushed, or not on the remote when it has
     none, with their diff. The push sends them too.
   With none of either, say nothing about them.

   **Landing order:** with more than one code repo to land, give the order they'll land in,
   with the diff. It's the order a rule in the tickets repo's `CLAUDE.md` sets, such as a
   server before the page that calls it, and without one, the order of the list of code repos
   from step 1. The ticket's `<ID>: done` comes last, whatever the order.
4. **Wait for the user's go-ahead before landing:** the merges, the pushes, and every commit
   on a default branch. Ask once, for all of it. A go-ahead covers only the diff that was
   shown, and the unpushed commits only when they were listed with it. When there are some,
   ask about them by name: push them along, or leave that repo unpushed. The user can change
   the landing order in their go-ahead.
5. **Land the code first:** commits in different repos can't land together, so land each
   code repo in turn, in the landing order, and the ticket's `<ID>: done` last.
   - **On the default branch:** commit, with the same rules as in step 2, and push.
   - **On a branch:** merge it into the default branch, fast-forward when it can, push the
     default branch, then delete the branch locally and on the remote. If the merge has
     conflicts, abort it.

   A repo has landed once its push succeeds. If a commit, merge or push fails, or the user
   leaves a repo unpushed, stop there, say which repos have landed and which haven't, and
   leave the ticket's `done` uncommitted. Say that `/next <ID>` picks up from there.

## 7. Pick up a stopped landing

For a ticket step 3 found with a landing to finish. Its code repos are the ones from step 4,
without presenting the ticket or committing a start.

1. **Where each repo stands:** fetch each code repo, then sort it by the ticket's commits,
   the ones whose message starts with `<ID>:` and that came after the ticket's start commit:
   - **Landed:** the upstream of its default branch has the ticket's commit, and none of the
     ticket's changes are left uncommitted. Skip it.
   - **Committed on its branch:** the ticket's commit is on a branch, not on the default
     branch. It needs the merge, the push and the branch deleted, as in step 6.
   - **Committed, not pushed:** the ticket's commit is on the default branch but not on its
     upstream. It only needs its push.
   - **Not committed:** the ticket's changes are still uncommitted. It needs its commit,
     `<ID>: <what>`, and the rest of its landing. Its uncommitted files are the ones to propose
     for the commit; the user's go-ahead confirms which are the ticket's. On a branch, commit
     them there without asking, as in step 6.
2. **Show it:** where each repo stands and what's left to do in it, and the ticket's
   `<ID>: done` last. Show what step 6 shows for the repos with something left: the diff
   still to commit, other uncommitted files, unpushed commits, and the landing order.
3. **Wait for the go-ahead,** as in step 6.
4. **Land the rest** as in step 6: the code repos that aren't landed first, in the landing
   order, and the ticket's `<ID>: done` last. The same rules hold when a commit or push
   fails again.
