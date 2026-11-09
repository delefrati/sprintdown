package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"sprintdown/internal/config"
	"sprintdown/internal/server"
	"sprintdown/internal/worktree"
)

// stopWait is how long stop waits for a serve to go once it has agreed to.
var stopWait = 10 * time.Second

// runStop stops this project's serve and returns once it has gone. Nothing
// running is no failure, so a script can call it either way.
func runStop(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	flags, code := parseFlags("stop", "Stop this project's serve, and wait until it has gone.", args, stderr, nil, nil)
	if flags == nil {
		return code
	}
	c, err := config.Load(flags, getenv)
	if err != nil {
		fmt.Fprintf(stderr, "stop: %v\n", err)
		return 2
	}
	// With no token it still asks, since only a serve answering says whether
	// the token was needed: with nothing running, none is.
	token, tokenErr := server.SavedToken()
	var problems []string
	for _, port := range portsToTry(c) {
		status, repo := askToStop(port, token, c.Repo)
		switch status {
		case http.StatusOK:
			if !waitUntilGone(c, port) {
				fmt.Fprintf(stderr, "stop: the serve on port %d is still running after %s; it was not killed\n", port, stopWait)
				return 1
			}
			fmt.Fprintf(stdout, "Stopped the serve on port %d\n", port)
			return 0
		case http.StatusConflict:
			problems = append(problems, fmt.Sprintf("the serve on port %d is showing %s, not this project, so it keeps running", port, repo))
		case http.StatusUnauthorized:
			why := "it refused the saved token"
			if tokenErr != nil {
				why = tokenErr.Error()
			}
			problems = append(problems, fmt.Sprintf("can't stop the serve on port %d, so it can only be stopped by hand: %s", port, why))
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

// portsToTry is where this project's serve may be: the port that's set, or the
// one in the worktree's lock and then the usual one.
func portsToTry(c *config.Config) []int {
	if c.Port != 0 {
		return []int{c.Port}
	}
	usual := config.PortFor(c.Repo)
	if held := heldPort(c); held != 0 && held != usual {
		return []int{held, usual}
	}
	return []int{usual}
}

// heldPort is the port in the worktree's lock, 0 if no serve holds it.
func heldPort(c *config.Config) int {
	cache, err := worktree.CacheDir()
	if err != nil {
		return 0
	}
	return worktree.HeldPort(c.Repo, c.Remote, c.Branch, cache)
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
	client := http.Client{Timeout: 5 * time.Second}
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
// gone also means the worktree's lock is no longer that serve's.
func waitUntilGone(c *config.Config, port int) bool {
	deadline := time.Now().Add(stopWait)
	for {
		if !answers(port) && heldPort(c) != port {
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
