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

## Checks

Run all of these before calling a change done:

```sh
gofmt -l .        # must print nothing
go vet ./...
go test ./...
```

## Commands

`.claude/commands/` holds Claude Code commands that work with any sprintdown tickets
repo, such as `/next`. Keep them generic: anything a project needs goes in that project's
own `CLAUDE.md`, not in the command.
