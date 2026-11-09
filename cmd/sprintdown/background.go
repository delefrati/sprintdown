package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"sprintdown/internal/config"
	"sprintdown/internal/server"
	"sprintdown/internal/worktree"
)

// backgroundChildEnv is set on the server serve --background starts. It gets the
// same arguments, flags in any spelling included, and this tells it to serve.
const backgroundChildEnv = "SPRINTDOWN_BACKGROUND_CHILD"

// backgroundWait is how long serve --background waits for the server's URL.
var backgroundWait = 30 * time.Second

// serveCommand is the command that runs this binary with args.
var serveCommand = func(exe string, args []string) *exec.Cmd {
	return exec.Command(exe, args...)
}

// runBackground starts this project's serve detached, with its output in a log,
// and returns once it has printed its URL.
func runBackground(flags *config.Flags, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	c, err := config.Load(flags, getenv)
	if err != nil {
		fmt.Fprintf(stderr, "serve: %v\n", err)
		return 2
	}
	cache, err := worktree.CacheDir()
	if err != nil {
		fmt.Fprintf(stderr, "serve: %v\n", err)
		return 1
	}
	if port, same := worktree.HeldFor(c.Repo, c.Remote, c.Branch, cache); port != 0 && same {
		printAlreadyRunning(stdout, port)
		return 0
	}

	path := worktree.LogFile(c.Repo, c.Remote, c.Branch, cache)
	log, err := startLog(path)
	if err != nil {
		fmt.Fprintf(stderr, "serve: can't make the log: %v\n", err)
		return 1
	}
	defer log.Close()
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(stderr, "serve: %v\n", err)
		return 1
	}
	cmd := serveCommand(exe, append([]string{"serve"}, args...))
	cmd.Env = append(cmd.Environ(), backgroundChildEnv+"=1")
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = detached()
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(stderr, "serve: can't start the server: %v\n", err)
		return 1
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()

	deadline := time.After(backgroundWait)
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for exited := false; ; {
		if text, ok := upToURL(path); ok {
			fmt.Fprint(stdout, text)
			fmt.Fprintf(stdout, "The log is in %s\n", path)
			return 0
		}
		if exited {
			data, _ := os.ReadFile(path)
			fmt.Fprintf(stderr, "serve: the server stopped before it printed its URL:\n%s", data)
			return 1
		}
		select {
		case <-ended:
			exited = true
		case <-deadline:
			// With no URL there's no board yet and no move to finish.
			_ = cmd.Process.Kill()
			<-ended
			fmt.Fprintf(stderr, "serve: no URL after %s, so the server was stopped; its log is in %s\n", backgroundWait, path)
			return 1
		case <-tick.C:
		}
	}
}

// printAlreadyRunning says that this project's serve on port is running.
func printAlreadyRunning(stdout io.Writer, port int) {
	url := "http://" + server.Addr(port) + "/"
	if token, err := server.SavedToken(); err == nil {
		url = (&server.Server{Token: token}).URL(server.Addr(port))
	}
	fmt.Fprintf(stdout, "This project's serve is already running on port %d, so nothing was started. It keeps its flags: to change them, stop it first with sprintdown stop\n", port)
	fmt.Fprintf(stdout, "Open %s\n", url)
}

// startLog starts the log at path over, readable only by the user, since it has
// the URL with the token. It's a new file when it can be, so a server still
// writing to the old one doesn't write into this one.
func startLog(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	_ = os.Remove(path)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// upToURL is the log at path up to and including the line with the URL, once
// that's been written.
func upToURL(path string) (string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	var text strings.Builder
	for line := range strings.Lines(string(data)) {
		text.WriteString(line)
		if strings.HasPrefix(line, "Open http") && strings.HasSuffix(line, "\n") {
			return text.String(), true
		}
	}
	return "", false
}
