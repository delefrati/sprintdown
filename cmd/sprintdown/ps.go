package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"sprintdown/internal/config"
	"sprintdown/internal/server"
	"sprintdown/internal/worktree"
)

// psWait is how long ps waits for each serve to answer.
var psWait = 2 * time.Second

// psAbout is what ps does, for its help.
const psAbout = "List every serve running on the machine, whatever project it shows, and whether it answers. It never stops one."

// noLockNote is ps's last line: what it can't find.
const noLockNote = "A serve that holds no lock, such as a second, read-only one, can't be found this way, so it isn't listed"

// psServe is one serve as ps --json gives it. A Repo of "" and a PID or Port
// of 0 are unknown, from an older serve's lock. URL is "" with no saved token.
type psServe struct {
	Repo    string    `json:"repo"`
	Branch  string    `json:"branch"`
	Port    int       `json:"port"`
	PID     int       `json:"pid"`
	Started time.Time `json:"started"`
	URL     string    `json:"url"`
	Answers bool      `json:"answers"`
}

// runPs lists every serve that holds a worktree's lock in sprintdown's cache
// folder, and asks each whether it's there. It never stops or kills one. list
// runs it too, under its own name.
func runPs(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ps", flag.ContinueOnError)
	fs.SetOutput(stderr)
	// The settings flags are known, so they're refused with the reason, not
	// as unknown ones.
	config.AddFlags(fs)
	var settings []string
	fs.VisitAll(func(f *flag.Flag) { settings = append(settings, f.Name) })
	asJSON := fs.Bool("json", false, "print a JSON array, one object for each serve, for scripts")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "Usage: sprintdown ps [flags]\n       sprintdown list [flags]\n\n%s\n\nFlags:\n", psAbout)
		printFlags(fs, stderr, settings)
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "ps: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	var given []string
	fs.Visit(func(f *flag.Flag) {
		if f.Name != "json" {
			given = append(given, "--"+f.Name)
		}
	})
	if len(given) > 0 {
		fmt.Fprintf(stderr, "ps: ps lists every serve, so it takes no %s\n", strings.Join(given, ", "))
		return 2
	}

	cache, err := worktree.CacheDir()
	var holders []worktree.Holder
	if err == nil {
		holders, err = worktree.Holders(cache)
	}
	if err != nil {
		fmt.Fprintf(stderr, "ps: %v\n", err)
		return 1
	}
	token, tokenErr := server.SavedToken()
	serves := make([]psServe, len(holders))
	var wg sync.WaitGroup
	for i, h := range holders {
		s := psServe{Repo: h.Repo, Branch: h.Branch, Port: h.Port, PID: h.PID, Started: h.Started}
		if tokenErr == nil && h.Port != 0 {
			s.URL = (&server.Server{Token: token}).URL(server.Addr(h.Port))
		}
		serves[i] = s
		if h.Port != 0 {
			wg.Go(func() { serves[i].Answers = answersHTTP(h.Port) })
		}
	}
	wg.Wait()

	if *asJSON {
		if serves == nil {
			serves = []psServe{}
		}
		out, err := json.MarshalIndent(serves, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "ps: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "%s\n", out)
		return 0
	}
	if len(serves) == 0 {
		fmt.Fprintln(stdout, "No serve is running.")
	}
	for _, s := range serves {
		fmt.Fprintln(stdout, psLine(s, tokenErr))
	}
	fmt.Fprintln(stdout, noLockNote)
	return 0
}

// psLine is the line ps prints for s. tokenErr says why there's no URL.
func psLine(s psServe, tokenErr error) string {
	repo, port, pid := s.Repo, "port unknown", "PID unknown"
	if repo == "" {
		repo = "unknown repo"
	}
	if s.Port != 0 {
		port = fmt.Sprintf("port %d", s.Port)
	}
	if s.PID != 0 {
		pid = fmt.Sprintf("PID %d", s.PID)
	}
	line := fmt.Sprintf("%s, branch %s, %s, %s, started %s", repo, s.Branch, port, pid, s.Started.Local().Format("2006-01-02 15:04"))
	switch {
	case s.Port == 0:
		line += ": it hasn't written its port yet, so it can't be asked"
	case !s.Answers:
		line += ": not answering" + psKillHint(s)
	}
	switch {
	case s.URL != "":
		line += ", " + s.URL
	case s.Port != 0 && tokenErr != nil:
		line += ", no URL, as " + tokenErr.Error()
	}
	return line
}

// psKillHint says how a serve that doesn't answer can be ended.
func psKillHint(s psServe) string {
	if s.PID == 0 || s.Repo == "" {
		return ". Its lock is from an older sprintdown, so it can only be killed by hand"
	}
	return fmt.Sprintf(". sprintdown stop --force --repo %s kills it", s.Repo)
}

// answersHTTP says whether a server answers HTTP on port within psWait, with
// any status: a serve refusing the request is still there.
func answersHTTP(port int) bool {
	req, err := http.NewRequest("HEAD", "http://"+server.Addr(port)+"/", nil)
	if err != nil {
		return false
	}
	client := http.Client{Timeout: psWait}
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return true
}
