# sprintdown

A sprint board for tickets that live as markdown files in a git repo.

Each ticket is one `.md` file with YAML frontmatter (`status`, `sprint`, `points`, ...).
sprintdown reads those files and shows a board, a backlog and ticket pages. Drag a card to
another column or sprint and it edits that one line in the file, commits and pushes, all
through your own git. Burndown and velocity come from git history.

The files stay the source of truth. People, scripts and AI agents read and edit them
directly. sprintdown is just a view onto them that can also move cards.

**Status:** read side works: `check`, and a board with `serve`. The server can move a
ticket (edit one line, commit, push) through its API; drag and drop on the board comes next.

The design, docs and backlog live in [sprintdown-docs](https://github.com/delefrati/sprintdown-docs), which is also the repo sprintdown is tested against.

## Build

You need Docker. You don't need Go.

```sh
./build.sh            # native binary for this machine -> bin/sprintdown
./test.sh             # run all the tests
./test.sh -run TestX -v ./internal/...   # arguments go to go test; name the packages too
```

Both run in the same `golang` Docker image and share its settings, in
[scripts/go-docker.sh](scripts/go-docker.sh). If `sprintdown-docs` is checked out next to this
repo, `test.sh` mounts it read-only, so the tests that run against it don't skip.

If you already have Go installed, `go build -o bin/sprintdown ./cmd/sprintdown` and
`go test ./...` work too.

## Show the board

```sh
./bin/sprintdown serve --repo ../sprintdown-docs     # then open the URL it prints
```

It shows the sprint board, a backlog with filters and search, and ticket pages. It picks up
edits to the files without a restart. `--port` changes the port.

It listens on 127.0.0.1 only and rejects requests from other sites. The URL it prints
carries a token that's new on each start, and the API answers only requests that carry it.

## Check tickets

```sh
./bin/sprintdown check --repo ../sprintdown-docs
```

Prints one line per problem (file, line when known, and the reason) and exits 1 if there are
any. It exits 2 if it can't run, for example with a bad `.board.yml`. CI in a tickets repo can
run it on every push.

## Claude Code commands

[.claude/commands/](.claude/commands/) has commands for working on any project whose
tickets are in sprintdown's format:

- `/next`: pick the next ready ticket of the current sprint, start it, and set it to done
  when it's finished. `/next SPD-5` takes a specific ticket. When the sprint has nothing
  ready, it asks whether to add a backlog ticket to the sprint, or to start or create a
  sprint with `/next-sprint`.
- `/next-sprint`: start the next sprint. It either starts one already planned in the sprints
  file or creates one. It proposes dates, a goal and tickets, and changes nothing until you
  agree. `/next-sprint <goal>` sets the goal.

They work in sessions opened in this repo. To have them in every project, link them into
your user commands folder:

```sh
ln -s "$PWD/.claude/commands/next.md" ~/.claude/commands/next.md
ln -s "$PWD/.claude/commands/next-sprint.md" ~/.claude/commands/next-sprint.md
```

## License

Not chosen yet. See [LICENSE](LICENSE).
