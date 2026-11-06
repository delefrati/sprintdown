// Command sprintdown serves a sprint board for markdown tickets in a git repo.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"sprintdown/internal/check"
	"sprintdown/internal/config"
	"sprintdown/internal/server"
	"sprintdown/internal/tickets"
	"sprintdown/internal/worktree"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `sprintdown - a sprint board for markdown tickets in git

Usage:
  sprintdown <command> [flags]

Commands:
  serve     show the board in the browser, where dragging a card moves it
  check     validate every ticket and the sprints file
  token     print the saved token that serve uses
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
	case "serve":
		return runServe(args[1:], stdout, stderr, getenv)
	case "token":
		return runToken(args[1:], stdout, stderr)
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

// parseFlags parses the shared settings flags for a command, and any of its
// own that extra adds. extra may be nil. When flags is nil the command should
// exit with code.
func parseFlags(name, about string, args []string, stderr io.Writer, extra func(*flag.FlagSet)) (flags *config.Flags, code int) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintf(stderr, "Usage: sprintdown %s [flags]\n\n%s\n\nFlags:\n", name, about)
		fs.PrintDefaults()
	}
	flags = config.AddFlags(fs)
	if extra != nil {
		extra(fs)
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, 0
		}
		return nil, 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "%s: unexpected argument %q\n", name, fs.Arg(0))
		return nil, 2
	}
	return flags, 0
}

// warnIfNoPage says so when the binary was built without its page.
func warnIfNoPage(stderr io.Writer, built bool) {
	if !built {
		fmt.Fprintln(stderr, "serve: this binary was built without its page, so the browser shows only a message; build it with ./build.sh")
	}
}

// keepToken reuses the token saved by an earlier start, so open pages keep
// working, or saves a new one with renew. If it can't, the token is new for
// this start only, and it says why.
func keepToken(srv *server.Server, renew bool, stderr io.Writer) {
	path, err := server.TokenFile()
	if err == nil {
		err = srv.KeepToken(path, renew)
	}
	if err != nil {
		fmt.Fprintf(stderr, "serve: the token is new for this start only, so open pages need the URL below: %v\n", err)
	}
}

// pullReporter says what the background pulls did: commits set aside, and
// each time pulling stops or starts working again, not on every pull.
func pullReporter(stderr io.Writer, branch string) func(aside string, err error) {
	failing := ""
	return func(aside string, err error) {
		if aside != "" {
			fmt.Fprintf(stderr, "serve: moves not pushed yet conflict with %s; they are kept at %s\n", branch, aside)
		}
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		switch {
		case msg == failing:
		case msg != "":
			fmt.Fprintf(stderr, "serve: can't pull %s, so the board shows it as of the last pull: %s\n", branch, msg)
		default:
			fmt.Fprintf(stderr, "serve: pulling %s works again\n", branch)
		}
		failing = msg
	}
}

// runServe serves the board until interrupted.
func runServe(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	var newToken bool
	flags, code := parseFlags("serve", "Show the board, backlog and ticket pages in the browser.", args, stderr, func(fs *flag.FlagSet) {
		fs.BoolVar(&newToken, "new-token", false, "make a new startup token, so pages with the old one stop working")
	})
	if flags == nil {
		return code
	}
	srv, err := server.New(flags, getenv)
	if err != nil {
		fmt.Fprintf(stderr, "serve: %v\n", err)
		return 2
	}
	keepToken(srv, newToken, stderr)
	c := srv.Config()
	warnIfNoPage(stderr, srv.PageBuilt())
	// The port comes first: the worktree's lock names it.
	ln, moved, err := server.Listen(c)
	if err != nil {
		fmt.Fprintf(stderr, "serve: %v\n", err)
		return 2
	}
	addr := ln.Addr().String()
	srv.Port = ln.Addr().(*net.TCPAddr).Port
	if moved {
		fmt.Fprintf(stderr, "serve: the usual port %d is taken, so this is on %d, and the page needs the URL below once\n", config.PortFor(c.Repo), srv.Port)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fmt.Fprintf(stdout, "sprintdown: serving %s\n", c.Repo)
	opened := func(err error) {
		if err != nil {
			fmt.Fprintf(stderr, "serve: moves are off, showing %s read-only: %v\n", c.Repo, err)
			return
		}
		wt := srv.Worktree()
		fmt.Fprintf(stdout, "Moves are committed to %s/%s in %s\n", wt.Remote, wt.Branch, wt.Dir)
		if wt.Aside != "" {
			fmt.Fprintf(stderr, "serve: moves from an earlier run conflict with %s/%s; they are kept at %s\n", wt.Remote, wt.Branch, wt.Aside)
		}
	}
	err = srv.OpenWorktree("")
	opened(err)
	// Another serve has the worktree: moves come back when it stops.
	var held *worktree.HeldError
	if errors.As(err, &held) {
		go srv.RetryWhileHeld(ctx, "", time.Second, opened)
	}
	fmt.Fprintf(stdout, "Open %s (Ctrl+C to stop)\n", srv.URL(addr))

	branch := c.Remote + "/" + c.Branch
	// While moves are off, these do nothing.
	go srv.PullWhileWatched(ctx, c.PullEvery, pullReporter(stderr, branch))
	// Pushes from the user's clone show within a second, with no fetch.
	go srv.FollowWhileWatched(ctx, server.FollowEvery, c.PullEvery, pullReporter(stderr, branch))
	if err := srv.Serve(ctx, ln); err != nil {
		fmt.Fprintf(stderr, "serve: %v\n", err)
		return 1
	}
	return 0
}

// runToken prints the saved token, and nothing else, so scripts can use it.
// It takes no settings: every serve shares one token, whatever the repo.
func runToken(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("token", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, "Usage: sprintdown token\n\nPrint the saved token that serve uses.\n")
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "token: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	tok, err := server.SavedToken()
	if err != nil {
		fmt.Fprintf(stderr, "token: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, tok)
	return 0
}

// runCheck prints one line per problem and returns 1 if there are any.
// Exit code 2 means check couldn't run at all, e.g. a bad settings file.
func runCheck(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	flags, code := parseFlags("check", "Validate every ticket and the sprints file.", args, stderr, nil)
	if flags == nil {
		return code
	}

	c, err := config.Load(flags, getenv)
	if err != nil {
		fmt.Fprintf(stderr, "check: %v\n", err)
		return 2
	}
	b, err := tickets.Load(c.Repo, c.TicketsDir, c.SprintsFile, c.IDRegexp)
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
