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
	"slices"
	"strings"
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

// usageHead is the usage up to the built-in commands. usage adds the modules'
// commands after them.
const usageHead = `sprintdown - a sprint board for markdown tickets in git

Usage:
  sprintdown <command> [flags]

Commands:
  serve     show the board in the browser, to move, create and edit tickets
  stop      stop this project's serve, or every one with --all; --force kills one that hangs
  ps, list  list every serve running on the machine, and whether it answers
  check     validate every ticket and the sprints file
  import    turn another tracker's export, CSV or JSON, into tickets, in one commit
  token     print the saved token that serve uses
  version   print the version
  help      show this help
`

// usageTail is the usage after the commands.
const usageTail = `
Run "sprintdown help <command>" for a command's flags.

` + settingsHelp

// settingsHelp says where the commands' settings come from.
const settingsHelp = `serve, stop, check and import read settings from sprintdown.yml and from SPRINTDOWN_*
environment variables too, such as SPRINTDOWN_TICKETS_DIR for --tickets-dir. Flags
win over the environment, and both over the file.
`

// serveOnlyFlags are the settings flags that change nothing in what check
// finds. check still takes them, as every setting loads the same way
// everywhere, but its help leaves them out.
var serveOnlyFlags = []string{"avatar-url", "branch", "no-push", "people", "port", "pull-every", "remote"}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}

// run is main without the process: it returns the exit code.
func run(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) < 1 {
		fmt.Fprint(stderr, usage())
		return 2
	}

	switch args[0] {
	case "check":
		return runCheck(args[1:], stdout, stderr, getenv)
	case "import":
		return runImport(args[1:], stdout, stderr, getenv)
	case "serve":
		return runServe(args[1:], stdout, stderr, getenv)
	case "stop":
		return runStop(args[1:], stdout, stderr, getenv)
	case "ps", "list":
		return runPs(args[1:], stdout, stderr)
	case "token":
		return runToken(args[1:], stdout, stderr)
	case "version":
		fmt.Fprintln(stdout, version)
	case "help", "-h", "--help":
		return runHelp(args[1:], stdout, stderr, getenv)
	default:
		if m, ok := moduleCommand(args[0]); ok {
			return runModule(m, args[1:], stdout, stderr, getenv)
		}
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usage())
		return 2
	}
	return 0
}

// runHelp prints the general help, or a command's own on stdout, since it was
// asked for.
func runHelp(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage())
		return 0
	}
	switch args[0] {
	case "serve", "stop", "ps", "list", "check", "import", "token":
		return run([]string{args[0], "-h"}, stdout, stdout, getenv)
	case "version", "help":
		fmt.Fprint(stdout, usage())
		return 0
	}
	if _, ok := moduleCommand(args[0]); ok {
		return run([]string{args[0], "-h"}, stdout, stdout, getenv)
	}
	fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usage())
	return 2
}

// printFlags lists fs's flags, other than those in hide.
func printFlags(fs *flag.FlagSet, w io.Writer, hide []string) {
	shown := flag.NewFlagSet(fs.Name(), flag.ContinueOnError)
	shown.SetOutput(w)
	fs.VisitAll(func(f *flag.Flag) {
		if !slices.Contains(hide, f.Name) {
			shown.Var(f.Value, f.Name, f.Usage)
		}
	})
	shown.PrintDefaults()
}

// parseFlags parses the shared settings flags for a command, and any of its
// own that extra adds. extra may be nil. Its help leaves out the flags in hide.
// When flags is nil the command should exit with code.
func parseFlags(name, about string, args []string, stderr io.Writer, hide []string, extra func(*flag.FlagSet)) (flags *config.Flags, code int) {
	flags, rest, code := parseFlagsAndArgs(name, "", about, args, stderr, hide, extra)
	if flags != nil && len(rest) > 0 {
		fmt.Fprintf(stderr, "%s: unexpected argument %q\n", name, rest[0])
		return nil, 2
	}
	return flags, code
}

// parseFlagsAndArgs is parseFlags for a command that takes arguments too, named
// in its usage by argsUsage, such as "FILE". Flags can come before or after
// them. It returns the arguments.
func parseFlagsAndArgs(name, argsUsage, about string, args []string, stderr io.Writer, hide []string, extra func(*flag.FlagSet)) (flags *config.Flags, rest []string, code int) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintf(stderr, "Usage: sprintdown %s [flags]%s\n\n%s\n\nFlags:\n", name, map[bool]string{true: "", false: " " + argsUsage}[argsUsage == ""], about)
		printFlags(fs, stderr, hide)
		fmt.Fprintf(stderr, "\n%s", settingsHelp)
	}
	flags = config.AddFlags(fs)
	if extra != nil {
		extra(fs)
	}
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, nil, 0
			}
			return nil, nil, 2
		}
		if fs.NArg() == 0 {
			return flags, rest, 0
		}
		rest = append(rest, fs.Arg(0))
		args = fs.Args()[1:]
	}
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
	var newToken, background bool
	flags, code := parseFlags("serve", "Show the board, backlog, charts, reports and ticket pages in the browser.", args, stderr, nil, func(fs *flag.FlagSet) {
		fs.BoolVar(&newToken, "new-token", false, "make a new startup token, so pages with the old one stop working")
		fs.BoolVar(&background, "background", false, "start in the background and return once the board is up; sprintdown stop stops it")
	})
	if flags == nil {
		return code
	}
	if background && getenv(backgroundChildEnv) == "" {
		return runBackground(flags, args, stdout, stderr, getenv)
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
	srv.OnStop = stop // sprintdown stop ends it as Ctrl+C does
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
	hint := "Ctrl+C to stop"
	if background {
		hint = "to stop it: sprintdown stop, with the same --repo, --config or --port"
	}
	fmt.Fprintf(stdout, "Open %s (%s)\n", srv.URL(addr), hint)

	branch := c.Remote + "/" + c.Branch
	// While moves are off, these do nothing.
	go srv.PullWhileWatched(ctx, c.PullEvery, pullReporter(stderr, branch))
	// Pushes from the user's clone show within a second, with no fetch.
	go srv.FollowWhileWatched(ctx, server.FollowEvery, c.PullEvery, pullReporter(stderr, branch))
	// The Auto-pull switch keeps the user's clone up to date, while it's on.
	go srv.AutoPullWhileWatched(ctx, server.FollowEvery, c.PullEvery)
	// The Auto-push switch sends the clone's own commits, while it's on.
	go srv.AutoPushWhileWatched(ctx, server.FollowEvery, c.PullEvery)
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
	var fix bool
	flags, code := parseFlags("check", checkAbout, args, stderr, serveOnlyFlags, func(fs *flag.FlagSet) {
		fs.BoolVar(&fix, "fix", false, "first fix what can be fixed in the settings file's people, and leave it for you to commit")
	})
	if flags == nil {
		return code
	}
	if fix {
		if code := fixSettings(flags, stdout, stderr, getenv); code != 0 {
			return code
		}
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

const checkAbout = `Validate every ticket and the sprints file.

With --fix, it first fixes what it safely can in the people setting of the
settings file: a handle listed twice becomes one entry, keeping its name, an
empty name becomes the handle alone, and an entry with no handle is taken out.
The rest of the file stays as it is. It shows what it changed, and never
commits: look it over, then commit and push it. Only --fix changes the file.`

// fixSettings is check's --fix: it fixes the settings file's people with
// config.FixPeople, saves it, and says what changed and what it left. It
// returns 2 when it couldn't, else 0 and check goes on.
func fixSettings(flags *config.Flags, stdout, stderr io.Writer, getenv func(string) string) int {
	path, _, err := config.FilePath(flags, getenv)
	if err != nil {
		fmt.Fprintf(stderr, "check --fix: %v\n", err)
		return 2
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		fmt.Fprintf(stdout, "No settings file at %s, so nothing to fix.\n", path)
		return 0
	}
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(stderr, "check --fix: %v\n", err)
		return 2
	}
	f, err := config.FixPeople(data)
	if err != nil {
		fmt.Fprintf(stderr, "check --fix: %s: %v\n", path, err)
		return 2
	}
	if len(f.Changes) == 0 {
		fmt.Fprintf(stdout, "Nothing --fix can fix in the people setting of %s.\n", path)
	} else {
		if err := os.WriteFile(path, f.Data, info.Mode().Perm()); err != nil {
			fmt.Fprintf(stderr, "check --fix: %v\n", err)
			return 2
		}
		fmt.Fprintf(stdout, "Fixed the people setting in %s:\n", path)
		for _, c := range f.Changes {
			fmt.Fprintf(stdout, "@@ line %d @@\n-%s\n", c.Line, strings.TrimSuffix(c.Old, "\r"))
			if c.New != nil {
				fmt.Fprintf(stdout, "+%s\n", strings.TrimSuffix(*c.New, "\r"))
			}
		}
		fmt.Fprintln(stdout, "It isn't committed: look it over, then commit and push it.")
	}
	for _, l := range f.Left {
		fmt.Fprintf(stdout, "Left as it is: %s\n", l)
	}
	return 0
}
