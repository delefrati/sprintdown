// Command sprintdown serves a sprint board for markdown tickets in a git repo.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"sprintdown/internal/check"
	"sprintdown/internal/config"
	"sprintdown/internal/tickets"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `sprintdown - a sprint board for markdown tickets in git

Usage:
  sprintdown <command> [flags]

Commands:
  check     validate every ticket and the sprints file
  version   print the version
  help      show this help

Run "sprintdown <command> -h" for a command's flags.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}

// run is main without the process: it returns the exit code.
func run(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) < 1 {
		fmt.Fprint(stderr, usage)
		return 2
	}

	switch args[0] {
	case "check":
		return runCheck(args[1:], stdout, stderr, getenv)
	case "version":
		fmt.Fprintln(stdout, version)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usage)
		return 2
	}
	return 0
}

// runCheck prints one line per problem and returns 1 if there are any.
// Exit code 2 means check couldn't run at all, e.g. a bad .board.yml.
func runCheck(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, "Usage: sprintdown check [flags]\n\nValidate every ticket and the sprints file.\n\nFlags:\n")
		fs.PrintDefaults()
	}
	flags := config.AddFlags(fs)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "check: unexpected argument %q\n", fs.Arg(0))
		return 2
	}

	c, err := config.Load(flags, getenv)
	if err != nil {
		fmt.Fprintf(stderr, "check: %v\n", err)
		return 2
	}
	b, err := tickets.Load(c.Repo, c.TicketsDir, c.SprintsFile)
	if err != nil {
		fmt.Fprintf(stderr, "check: %v\n", err)
		return 2
	}

	problems := check.Run(c, b)
	for _, p := range problems {
		fmt.Fprintln(stdout, p)
	}
	if len(problems) > 0 {
		fmt.Fprintf(stderr, "%d problem(s) in %d ticket(s)\n", len(problems), len(b.Tickets))
		return 1
	}
	fmt.Fprintf(stdout, "ok: %d tickets, %d sprints\n", len(b.Tickets), len(b.Sprints))
	return 0
}
