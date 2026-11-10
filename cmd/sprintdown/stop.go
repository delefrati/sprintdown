package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"sprintdown/internal/config"
	"sprintdown/internal/server"
	"sprintdown/internal/worktree"
)

// stopWait is how long stop waits for a serve to go once it has agreed to, or
// has been killed.
var stopWait = 10 * time.Second

// askWait is how long stop waits for a serve to answer.
var askWait = 5 * time.Second

// runStop stops this project's serve and returns once it has gone. Nothing
// running is no failure, so a script can call it either way. With --force it
// kills one that hangs, and with --all it stops every serve that holds a lock.
func runStop(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	var force, all bool
	var fs *flag.FlagSet
	flags, code := parseFlags("stop", "Stop this project's serve, and wait until it has gone. With --force, kill one that hangs.", args, stderr, nil, func(f *flag.FlagSet) {
		fs = f
		f.BoolVar(&force, "force", false, "kill the serve when it doesn't answer, or is still running after "+stopWait.String())
		f.BoolVar(&all, "all", false, "stop every serve that holds a lock on this machine, whatever project it shows; takes no settings flags")
	})
	if flags == nil {
		return code
	}
	// With no token it still asks, since only a serve answering says whether
	// the token was needed: with nothing running, none is.
	token, tokenErr := server.SavedToken()
	if all {
		var settings []string
		fs.Visit(func(f *flag.Flag) {
			if f.Name != "all" && f.Name != "force" {
				settings = append(settings, "--"+f.Name)
			}
		})
		if len(settings) > 0 {
			fmt.Fprintf(stderr, "stop: --all stops every serve, so it takes no %s\n", strings.Join(settings, ", "))
			return 2
		}
		return stopAll(token, tokenErr, force, stdout, stderr)
	}
	c, err := config.Load(flags, getenv)
	if err != nil {
		fmt.Fprintf(stderr, "stop: %v\n", err)
		return 2
	}
	holder, held := lockHolder(c)
	var problems []string
	for _, port := range portsToTry(c, holder, held) {
		status, repo := askToStop(port, token, c.Repo)
		// The lock's holder, when it's on this port.
		h, onPort := holder, held && holder.Port == port
		mine := onPort && h.Shows(c.Repo)
		switch status {
		case http.StatusOK:
			if waitUntilGone(port, func() bool { return heldPort(c) == port }) {
				fmt.Fprintf(stdout, "Stopped the serve on port %d\n", port)
				return 0
			}
			why := fmt.Sprintf("is still running after %s", stopWait)
			if mine && force {
				return killed(h, why, stdout, stderr)
			}
			fmt.Fprintf(stderr, "stop: the serve on port %d %s; it was not killed%s\n", port, why, killHint(h, mine))
			return 1
		case http.StatusConflict:
			problems = append(problems, fmt.Sprintf("the serve on port %d is showing %s, not this project, so it keeps running", port, repo))
		case http.StatusUnauthorized:
			why := "it refused the saved token"
			if tokenErr != nil {
				why = tokenErr.Error()
			}
			problems = append(problems, fmt.Sprintf("can't stop the serve on port %d, so it can only be stopped by hand: %s", port, why))
		case 0:
			// Nothing answered. When the lock's held from this port, its
			// serve is there and hangs.
			switch {
			case !onPort:
			case !mine:
				problems = append(problems, fmt.Sprintf("the serve on port %d holds the lock on this branch for %s, not this project, and doesn't answer, so it keeps running", port, h.Repo))
			case force:
				return killed(h, "didn't answer", stdout, stderr)
			default:
				fmt.Fprintf(stderr, "stop: the serve on port %d holds this project's lock but doesn't answer%s\n", port, killHint(h, true))
				return 1
			}
		}
	}
	for _, p := range problems {
		fmt.Fprintf(stderr, "stop: %s\n", p)
	}
	if len(problems) > 0 {
		return 1
	}
	if c.Port != 0 {
		fmt.Fprintf(stdout, "Nothing is running on port %d\n", c.Port)
	} else {
		fmt.Fprintf(stdout, "No serve is running for this project on its usual port %d. One that moved to another port and holds no lock can't be found, so name its port with --port\n", config.PortFor(c.Repo))
	}
	return 0
}

// killed kills h, which why says hangs, and says how that went.
func killed(h worktree.Holder, why string, stdout, stderr io.Writer) int {
	if err := kill(h); err != nil {
		fmt.Fprintf(stderr, "stop: the serve on port %d %s, and %v\n", h.Port, why, err)
		return 1
	}
	fmt.Fprintf(stdout, "Killed the serve on port %d (PID %d), which %s\n", h.Port, h.PID, why)
	return 0
}

// killHint says how a serve that's still running can be ended. mine says h
// holds the lock for the project being stopped.
func killHint(h worktree.Holder, mine bool) string {
	switch {
	case !mine:
		return ". It holds no lock for this project, so its process can't be found: end it by hand"
	case h.PID == 0:
		return ". Its lock has no process ID, as it's from an older sprintdown, so it can only be killed by hand"
	}
	return fmt.Sprintf(". It's PID %d, and --force kills it", h.PID)
}

// errNoPID says a lock has no process ID to kill.
var errNoPID = errors.New("its lock has no process ID, as it's from an older sprintdown, so it can only be killed by hand")

// kill ends the process that holds h's lock, and waits until it has gone. It
// only kills while that lock is still held by the same serve, so the ID is that
// serve's.
func kill(h worktree.Holder) error {
	if h.PID == 0 {
		return errNoPID
	}
	if h.PID == os.Getpid() {
		return errors.New("its lock names this process, so it isn't killed")
	}
	if !h.StillHeld() {
		return nil // it went by itself
	}
	p, err := os.FindProcess(h.PID)
	if err == nil {
		err = p.Kill()
	}
	if err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("can't kill PID %d: %w", h.PID, err)
	}
	if !waitUntilGone(h.Port, h.StillHeld) {
		return fmt.Errorf("PID %d is still running %s after it was killed", h.PID, stopWait)
	}
	return nil
}

// stopAll stops every serve that holds a worktree's lock in sprintdown's cache
// folder, with a line for each, and kills those that hang with force.
func stopAll(token string, tokenErr error, force bool, stdout, stderr io.Writer) int {
	cache, err := worktree.CacheDir()
	if err != nil {
		fmt.Fprintf(stderr, "stop: %v\n", err)
		return 1
	}
	holders, err := worktree.Holders(cache)
	if err != nil {
		fmt.Fprintf(stderr, "stop: %v\n", err)
		return 1
	}
	if len(holders) == 0 {
		fmt.Fprintln(stdout, "No serve is running. One that holds no lock, such as a second, read-only one, can't be found, so stop it with --port")
		return 0
	}
	code := 0
	for _, h := range holders {
		what, gone := stopHolder(h, token, tokenErr, force)
		repo := h.Repo
		if repo == "" {
			repo = "a repo its lock doesn't name"
		}
		line := fmt.Sprintf("%s, branch %s, port %d: %s\n", repo, h.Branch, h.Port, what)
		if gone {
			fmt.Fprint(stdout, line)
		} else {
			fmt.Fprint(stderr, "stop: "+line)
			code = 1
		}
	}
	return code
}

// stopHolder stops the serve h, and says how it went and whether it has gone.
func stopHolder(h worktree.Holder, token string, tokenErr error, force bool) (what string, gone bool) {
	if h.Repo == "" {
		// A request names the repo, so one with none can't be asked.
		return "still running: its lock is from an older sprintdown, so stop it with --repo, or by hand", false
	}
	status, showing := askToStop(h.Port, token, h.Repo)
	var why string
	switch status {
	case http.StatusOK:
		if waitUntilGone(h.Port, h.StillHeld) {
			return "stopped", true
		}
		why = fmt.Sprintf("it was still running after %s", stopWait)
	case 0:
		why = "it didn't answer"
	case http.StatusUnauthorized:
		why = "it refused the saved token"
		if tokenErr != nil {
			why = tokenErr.Error()
		}
		return "still running, and can only be stopped by hand: " + why, false
	case http.StatusConflict:
		return fmt.Sprintf("still running: the serve on its port is showing %s", showing), false
	default:
		return fmt.Sprintf("still running: it answered %d", status), false
	}
	if !force {
		return "not stopped, as " + why + killHint(h, true), false
	}
	if err := kill(h); err != nil {
		return fmt.Sprintf("not stopped, as %s, and %v", why, err), false
	}
	return fmt.Sprintf("killed (PID %d), as %s", h.PID, why), true
}

// lockHolder is the serve that holds the lock on this project's worktree,
// whichever repo it shows.
func lockHolder(c *config.Config) (worktree.Holder, bool) {
	cache, err := worktree.CacheDir()
	if err != nil {
		return worktree.Holder{}, false
	}
	return worktree.HolderOf(c.Repo, c.Remote, c.Branch, cache)
}

// portsToTry is where this project's serve may be: the port that's set, or the
// one in the worktree's lock and then the usual one.
func portsToTry(c *config.Config, holder worktree.Holder, held bool) []int {
	if c.Port != 0 {
		return []int{c.Port}
	}
	usual := config.PortFor(c.Repo)
	if held && holder.Port != 0 && holder.Port != usual {
		return []int{holder.Port, usual}
	}
	return []int{usual}
}

// heldPort is the port in the worktree's lock, 0 if no serve holds it.
func heldPort(c *config.Config) int {
	h, _ := lockHolder(c)
	return h.Port
}

// askToStop asks the serve on port to stop if it's showing repo. It returns the
// HTTP status, 0 when nothing answered, and the repo that serve is showing.
func askToStop(port int, token, repo string) (status int, showing string) {
	body, err := json.Marshal(map[string]string{"repo": repo})
	if err != nil {
		return 0, ""
	}
	req, err := http.NewRequest("POST", "http://"+server.Addr(port)+"/api/stop", strings.NewReader(string(body)))
	if err != nil {
		return 0, ""
	}
	req.Header.Set(server.TokenHeader, token)
	client := http.Client{Timeout: askWait}
	res, err := client.Do(req)
	if err != nil {
		return 0, ""
	}
	defer res.Body.Close()
	var answer server.StopResponse
	_ = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&answer)
	return res.StatusCode, answer.Repo
}

// waitUntilGone waits for the serve on port to end, up to stopWait. Its port
// closes as soon as it starts to stop, while a move in progress finishes, so
// gone also means held, whether its lock is still that serve's, says no.
func waitUntilGone(port int, held func() bool) bool {
	deadline := time.Now().Add(stopWait)
	for {
		if !answers(port) && !held() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// answers says whether something is listening on port.
func answers(port int) bool {
	conn, err := net.DialTimeout("tcp", server.Addr(port), time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}
