package main

// The modules' commands (see the design's modules.md): a module built into
// the binary may add "sprintdown <name>", which reads the tickets repo as its
// files are, without serve, and runs only while the modules setting switches
// the module on.

import (
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"sprintdown/internal/config"
	"sprintdown/internal/module"
	"sprintdown/internal/tickets"
)

// usage is the binary's usage: the built-in commands, then the commands of
// the modules this build has.
func usage() string {
	var b strings.Builder
	b.WriteString(usageHead)
	for _, m := range module.All() {
		if m.Command == nil {
			continue
		}
		about, _, _ := strings.Cut(m.Command.About, "\n")
		fmt.Fprintf(&b, "  %-9s %s\n", m.Name, about)
	}
	b.WriteString(usageTail)
	return b.String()
}

// moduleCommand is the module built in whose command is called name.
func moduleCommand(name string) (module.Module, bool) {
	for _, m := range module.All() {
		if m.Name == name && m.Command != nil {
			return m, true
		}
	}
	return module.Module{}, false
}

// runModule runs m's command with the settings flags check takes, and its own.
func runModule(m module.Module, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	var run module.Run
	flags, rest, code := parseFlagsAndArgs(m.Name, m.Command.Args, m.Command.About, args, stderr, serveOnlyFlags, func(fs *flag.FlagSet) {
		run = m.Command.New(fs)
	})
	if flags == nil {
		return code
	}
	c, err := config.Load(flags, getenv)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", m.Name, err)
		return 2
	}
	if on, _ := module.On(c.Modules); !slices.Contains(on, m.Name) {
		file := "sprintdown.yml"
		if path, _, err := config.FilePath(flags, getenv); err == nil {
			file = path
		}
		fmt.Fprintf(stderr, "%s: the %s module is off; switch it on with modules: [%s] in %s\n", m.Name, m.Name, m.Name, file)
		return 1
	}
	b, err := tickets.Load(c.Repo, c.TicketsDir, c.SprintsFile, c.IDRegexp)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", m.Name, err)
		return 2
	}
	return run(fileReader{cfg: c, board: b}, rest, stdout, stderr)
}

// fileReader is module.Reader over the tickets repo's files, for a module's
// command.
type fileReader struct {
	cfg   *config.Config
	board *tickets.Board
}

// Board names the board after the repo's folder, as serve does.
func (r fileReader) Board() module.Board {
	return module.Board{
		Name:     filepath.Base(r.cfg.Repo),
		Statuses: r.cfg.Statuses,
		Sprints:  r.board.Sprints,
		Tickets:  r.board.Tickets,
	}
}

func (r fileReader) Ticket(id string) (tickets.Ticket, bool) {
	if !r.cfg.IDRegexp.MatchString(id) {
		return tickets.Ticket{}, false
	}
	for _, t := range r.board.Tickets {
		if t.ID == id {
			return t, true
		}
	}
	return tickets.Ticket{}, false
}
