# sprintdown

A sprint board for tickets that live as markdown files in a git repo.

Each ticket is one `.md` file with YAML frontmatter (`status`, `sprint`, `points`, ...).
sprintdown reads those files and shows a board, a backlog and ticket pages. Drag a card to
another column or sprint and it edits that one line in the file, commits and pushes, all
through your own git. Burndown and velocity come from git history.

The files stay the source of truth. People, scripts and AI agents read and edit them
directly. sprintdown is just a view onto them that can also move cards.

**Status:** early design, nothing usable yet.

The design, docs and backlog live in [sprintdown-docs](https://github.com/delefrati/sprintdown-docs), which is also the repo sprintdown is tested against.

## Build

You need Docker. You don't need Go.

```sh
./build.sh            # native binary for this machine -> bin/sprintdown
```

If you already have Go installed, `go build -o bin/sprintdown ./cmd/sprintdown` works too.

## License

Not chosen yet. See [LICENSE](LICENSE).
