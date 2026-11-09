package main

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"sprintdown/internal/config"
	"sprintdown/internal/server"
	"sprintdown/internal/testrepo"
	"sprintdown/internal/worktree"
)

// stopIn runs sprintdown stop in a process of its own, in dir.
func stopIn(t *testing.T, dir, cache string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return runIn(t, dir, cache, append([]string{"stop"}, args...)...)
}

// runIn runs sprintdown with args in a process of its own, in dir.
func runIn(t *testing.T, dir, cache string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	cmd := sprintdownIn(dir, cache, args...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), out.String(), errOut.String()
}

// wantGone checks that a stopped serve has ended cleanly, with its port free and
// its worktree's lock free to take.
func wantGone(t *testing.T, p *serveProc, repo string) {
	t.Helper()
	ln, err := net.Listen("tcp", server.Addr(p.port))
	if err != nil {
		t.Errorf("the port isn't free: %v", err)
	} else {
		ln.Close()
	}
	cache, err := worktree.CacheDir()
	if err != nil {
		t.Fatal(err)
	}
	lock, err := worktree.TakeLock(repo, "origin", "main", cache, 1)
	if err != nil {
		t.Errorf("the lock isn't free: %v", err)
	} else {
		lock.Release()
	}
	p.wantEnded(t)
}

// wantEnded checks that a stopped serve's process ends with code 0.
func (p *serveProc) wantEnded(t *testing.T) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- p.cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serve ended with %v:\n%s", err, p.out.String())
		}
	case <-time.After(15 * time.Second):
		_ = p.cmd.Process.Kill()
		<-done
		t.Errorf("serve is still running:\n%s", p.out.String())
	}
}

// freePort is a port nothing listens on.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestStopStopsThisProjectsServe(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	r, _ := project(t)
	p := startServe(t, r.Dir, cache)

	code, out, errOut := stopIn(t, r.Dir, cache)
	if code != 0 || !strings.Contains(out, fmt.Sprintf("Stopped the serve on port %d", p.port)) || errOut != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	wantGone(t, p, r.Dir)
}

func TestStopTakesTheSettingsFlags(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	r, _ := project(t)

	p := startServe(t, r.Dir, cache, "--port", strconv.Itoa(freePort(t)))
	if code, out, errOut := stopIn(t, t.TempDir(), cache, "--repo", r.Dir, "--port", strconv.Itoa(p.port)); code != 0 {
		t.Fatalf("--repo and --port: exit %d\n%s%s", code, out, errOut)
	}
	wantGone(t, p, r.Dir)

	p = startServe(t, r.Dir, cache, "--port", strconv.Itoa(freePort(t)))
	file := filepath.Join(t.TempDir(), "any.yml")
	if err := os.WriteFile(file, fmt.Appendf(nil, "repo: %s\nport: %d\n", r.Dir, p.port), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := stopIn(t, t.TempDir(), cache, "--config", file); code != 0 {
		t.Fatalf("--config: exit %d\n%s%s", code, out, errOut)
	}
	wantGone(t, p, r.Dir)
}

func TestStopFindsAServeThatMovedFromItsLock(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	r, _ := project(t)
	usual, err := net.Listen("tcp", server.Addr(config.PortFor(r.Dir)))
	if err != nil {
		t.Skip(err)
	}
	p := startServe(t, r.Dir, cache)
	usual.Close()
	if p.port == config.PortFor(r.Dir) {
		t.Fatalf("it didn't move:\n%s", p.out.String())
	}

	code, out, errOut := stopIn(t, r.Dir, cache)
	if code != 0 || !strings.Contains(out, fmt.Sprintf("port %d", p.port)) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	wantGone(t, p, r.Dir)
}

// A second serve on the repo moved and holds no lock, so --port reaches it, and
// it's gone without waiting for the first's lock.
func TestStopReachesAServeWithNoLockByItsPort(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	r, _ := project(t)
	first := startServe(t, r.Dir, cache)
	second := startServe(t, r.Dir, cache)

	if code, out, errOut := stopIn(t, r.Dir, cache, "--port", strconv.Itoa(second.port)); code != 0 || !strings.Contains(out, "Stopped") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	second.wantEnded(t)
	if got := first.statusOf(t, "SPD-1"); got != "todo" {
		t.Errorf("first: %s", got)
	}
}

func TestStopLeavesAnotherReposServeRunning(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	other, _ := project(t)
	mine, _ := project(t)
	p := startServe(t, other.Dir, cache)

	code, out, errOut := stopIn(t, mine.Dir, cache, "--port", strconv.Itoa(p.port))
	if code != 1 || out != "" || !strings.Contains(errOut, other.Dir) {
		t.Errorf("exit %d, stdout %q, stderr %q; want it to name %s", code, out, errOut, other.Dir)
	}
	if got := p.statusOf(t, "SPD-1"); got != "todo" {
		t.Errorf("board: %s", got)
	}
}

// The lock can name another project's serve, when two projects share a git repo
// and a branch. That one is left alone, and the usual port is tried next.
func TestStopTriesTheUsualPortAfterTheLock(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	r, _ := project(t)
	asked := 0
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		w.WriteHeader(http.StatusConflict)
		fmt.Fprint(w, `{"repo":"/somewhere/else"}`)
	}))
	defer other.Close()
	wtCache, err := worktree.CacheDir()
	if err != nil {
		t.Fatal(err)
	}
	lock, err := worktree.TakeLock(r.Dir, "origin", "main", wtCache, other.Listener.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	p := startServe(t, r.Dir, cache)

	code, out, errOut := stopIn(t, r.Dir, cache)
	if code != 0 || !strings.Contains(out, fmt.Sprintf("Stopped the serve on port %d", p.port)) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if asked != 1 {
		t.Errorf("the lock's port was asked %d times", asked)
	}
	p.wantEnded(t)
}

func TestStopWithNothingRunning(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t) // and no token saved
	r, _ := project(t)

	code, out, errOut := stopIn(t, r.Dir, cache)
	if code != 0 || !strings.Contains(out, "No serve is running") || !strings.Contains(out, "--port") || errOut != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}

	port := freePort(t)
	code, out, errOut = stopIn(t, r.Dir, cache, "--port", strconv.Itoa(port))
	if code != 0 || !strings.Contains(out, fmt.Sprintf("Nothing is running on port %d", port)) || errOut != "" {
		t.Errorf("--port: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestStopWithNoUsableToken(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	r, _ := project(t)
	p := startServe(t, r.Dir, cache)
	path, err := server.TokenFile()
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := stopIn(t, r.Dir, cache)
	if code != 1 || out != "" || !strings.Contains(errOut, "no usable token") || !strings.Contains(errOut, "by hand") {
		t.Errorf("no token: exit %d, stdout %q, stderr %q", code, out, errOut)
	}

	if err := (&server.Server{Token: strings.Repeat("A", 43)}).KeepToken(path, true); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = stopIn(t, r.Dir, cache)
	if code != 1 || out != "" || !strings.Contains(errOut, "refused the saved token") {
		t.Errorf("another token: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if got := p.statusOf(t, "SPD-1"); got != "todo" {
		t.Errorf("board: %s", got)
	}
}

// The port closes as the server starts to stop, so stop has to wait for the move
// as well as the port.
func TestStopWaitsForAMoveInProgress(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	r, bare := project(t)
	p := startServe(t, r.Dir, cache)
	pushing := filepath.Join(t.TempDir(), "pushing")
	hook := filepath.Join(bare, "hooks", "pre-receive")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, fmt.Appendf(nil, "#!/bin/sh\ntouch %q\nsleep 2\n", pushing), 0o755); err != nil {
		t.Fatal(err)
	}

	type answer struct {
		code int
		body string
	}
	moved := make(chan answer, 1)
	go func() {
		code, body := p.api(t, "POST", "/api/tickets/SPD-1/move", moveToDone)
		moved <- answer{code, body}
	}()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(pushing); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the move never pushed:\n%s", p.out.String())
		}
	}

	if code, out, errOut := stopIn(t, r.Dir, cache); code != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	// Once stop has returned, the move has landed.
	if got := testrepo.Git(t, bare, "log", "-1", "--format=%s", "main"); got != "SPD-1: status todo → done" {
		t.Errorf("remote: %s", got)
	}
	select {
	case a := <-moved:
		if a.code != 200 {
			t.Errorf("move: %d: %s", a.code, a.body)
		}
	case <-time.After(5 * time.Second):
		t.Error("the move got no answer")
	}
	wantGone(t, p, r.Dir)
}

func TestStopSaysWhenAServeStaysUp(t *testing.T) {
	useTempCache(t)
	old := stopWait
	stopWait = 200 * time.Millisecond
	t.Cleanup(func() { stopWait = old })
	r := testrepo.New(t).Sprints("")
	stays := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{}`)
	}))
	defer stays.Close()
	port := stays.Listener.Addr().(*net.TCPAddr).Port

	code, out, errOut := runArgs("stop", "--repo", r.Dir, "--port", strconv.Itoa(port))
	if code != 1 || out != "" || !strings.Contains(errOut, "still running") || !strings.Contains(errOut, strconv.Itoa(port)) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestStopFlagsAndArguments(t *testing.T) {
	if code, _, errOut := runArgs("stop", "extra"); code != 2 || !strings.Contains(errOut, "extra") {
		t.Errorf("extra argument: exit %d, stderr %q", code, errOut)
	}
	if code, _, errOut := runArgs("stop", "--repo", filepath.Join(t.TempDir(), "none", "x"), "--config", filepath.Join(t.TempDir(), "none.yml")); code != 2 || !strings.Contains(errOut, "stop:") {
		t.Errorf("bad settings: exit %d, stderr %q", code, errOut)
	}
	if code, out, _ := runArgs("help"); code != 0 || !strings.Contains(out, "stop ") {
		t.Errorf("help doesn't list stop: %q", out)
	}
}
