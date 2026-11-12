// Package module is how optional features built into sprintdown plug into the
// server (see the design's modules.md). A module is a package under
// internal/modules/<name> that calls Register from its init. It's linked into a
// binary only when a file with its build tag imports it, as
// cmd/sprintdown/mod_<name>.go does, and it runs only while the modules
// setting switches it on.
//
// A module gets its routes under /api/mod/<name>/, behind the server's token,
// Host and Origin checks, and a Host to read the board and to write through
// the same path as the page's edits. It may also add a command of its own,
// "sprintdown <name>", which reads the tickets repo without serve. It imports this package, and may use the
// types in internal/tickets and internal/config, but never internal/server,
// internal/worktree or another module (imports_test.go checks).
package module

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"sort"

	"sprintdown/internal/tickets"
)

// Module is one optional feature.
type Module struct {
	// Name is lowercase letters, digits and dashes, starting with a letter.
	// It's the routes' prefix, the setting's value, the build tag (mod_<name>,
	// with dashes as underscores) and the page code's folder. A name starting
	// with "test-" is a module for sprintdown's own tests, which builds leave
	// out unless they ask for it.
	Name string
	// Routes adds the module's API to mux, with paths relative to
	// /api/mod/<name>, such as "GET /ticket/{id}". The server serves them for
	// GET and POST. nil for a module with only page code.
	Routes func(h Host, mux *http.ServeMux)
	// Command is the module's own command, "sprintdown <name>", or nil for
	// none.
	Command *Command
}

// Command is a module's command of the sprintdown binary, named after the
// module, for what it does without serve, such as for an agent. It has the
// settings flags every command has, and reads the tickets repo as its files
// are, through a Reader. It runs only while the modules setting switches the
// module on, as its routes do.
type Command struct {
	// Args names its arguments in its usage, such as "ID...". "" for none.
	Args string
	// About is its help. Its first line is the one the binary's usage lists.
	About string
	// New adds the command's own flags to fs, and returns what runs it once
	// they're parsed.
	New func(fs *flag.FlagSet) Run
}

// Run is a command's run: r reads the board, args are the arguments after
// the flags. It returns the exit code: 0 when it worked, 1 when it failed,
// 2 for a bad argument.
type Run func(r Reader, args []string, stdout, stderr io.Writer) int

// Reader is what reads the board, for a module's routes and its command.
type Reader interface {
	// Board is the project's name and statuses, and the sprints and tickets
	// as the board shows them: for routes, the latest good load; for a
	// command, the files in the tickets repo.
	Board() Board
	// Ticket is one ticket with its body, as the ticket page shows it, and
	// false when there's no such ticket.
	Ticket(id string) (tickets.Ticket, bool)
}

// Host is what a module's routes get from sprintdown: the reads, and writes
// through the page's path.
type Host interface {
	Reader
	// Edit changes one field of a ticket, as the page's edit does: from is
	// the value the module saw and to the new one, as JSON would decode them,
	// such as a string, a number for points, a list of IDs for depends_on, or
	// nil for a field that isn't set. It pulls, checks the value is still
	// from, changes one line, runs the checker, commits as the user, with a
	// Sprintdown-Module trailer naming the module, and pushes.
	Edit(id, field string, from, to any) EditResult
}

// Board is a read of the board, for a module.
type Board struct {
	Name     string
	Statuses []string
	Sprints  []tickets.Sprint
	Tickets  []tickets.Ticket
}

// EditResult is how an edit went: the HTTP status the page's own edit would
// answer with, the commit once there is one, even if the push then failed,
// and the error.
type EditResult struct {
	Code   int    `json:"code"`
	Commit string `json:"commit,omitempty"`
	Pushed bool   `json:"pushed"`
	Error  string `json:"error,omitempty"`
}

// Trailer is the commit trailer that says which module made a commit.
const Trailer = "Sprintdown-Module"

var (
	validName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	registry  = map[string]Module{}
)

// ValidName says whether name can be a module's name.
func ValidName(name string) bool {
	return validName.MatchString(name)
}

// Register adds a module. It's called from the module's init, so a bad or
// repeated name stops the binary at start, and every test of it too.
func Register(m Module) {
	if !ValidName(m.Name) {
		panic(fmt.Sprintf("module: bad name %q: want lowercase letters, digits and dashes, starting with a letter", m.Name))
	}
	if _, dup := registry[m.Name]; dup {
		panic(fmt.Sprintf("module: %q registered twice", m.Name))
	}
	registry[m.Name] = m
}

// All is every module built into this binary, by name.
func All() []Module {
	out := make([]Module, 0, len(registry))
	for _, m := range registry {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// On splits a modules setting into the modules it names that are built in,
// in the setting's order, and the ones that aren't. A name named twice counts
// once.
func On(setting []string) (on, missing []string) {
	for _, name := range setting {
		if slices.Contains(on, name) || slices.Contains(missing, name) {
			continue
		}
		if _, ok := registry[name]; ok {
			on = append(on, name)
		} else {
			missing = append(missing, name)
		}
	}
	return on, missing
}
