# sprintdown: rules for agents

This repo is the sprintdown code. Its design, docs and tickets live in the separate
`sprintdown-docs` repo, next to this one. Read `../sprintdown-docs/CLAUDE.md` and
`../sprintdown-docs/docs/design.md` before changing behaviour.

## Repo rules

- **Code only.** No ticket files in this repo, not even copies for tests. Tests build their
  data in temp dirs with `internal/testrepo`.
- **Keep it shareable.** No names of employers, customers or internal systems, and no
  internal URLs or text copied from other projects. Examples use made-up names and the
  `SPD` prefix.
- **Stay generic.** Nothing specific to one team goes in the code. It goes in that team's
  `.board.yml`.

## Definition of done

A change, and the ticket it's for, is done only when all of these hold:

1. **Tests are made.** New or changed behaviour has tests, built with `internal/testrepo`.
2. **Tests pass,** with every check below clean:

   ```sh
   gofmt -l cmd internal   # must print nothing; not ".", which walks the module cache in .cache/
   go vet ./...
   ./test.sh         # in frontend/: npm run typecheck, npm test, the build; then go test ./...
   ```

   Page changes have tests in `frontend/src/*.test.ts`, with the data they need built in code.

3. **Review, scaled to the ticket's `points`:**
   - **3 points or more:** run `/simplify` and put its fixes in, then run `/code-review`
     and fix or answer each finding.
   - **Less than 3 points:** run `/code-review low` only, and fix or answer each finding.
   - **No ticket or no points:** count it as less than 3, unless the diff is over about
     300 lines.

After step 3 changes any code, run the checks in step 2 again.

When a change touches the server or the page, run `./serve.sh` once it's done, so the board
the user has open runs what was just built. The token is kept across restarts, so the page
they have open keeps working; give them the URL it prints only if it says the token is new.

## Commands

`.claude/commands/` holds Claude Code commands that work with any sprintdown tickets
repo, such as `/next`. Keep them generic: anything a project needs goes in that project's
own `CLAUDE.md`, not in the command.
