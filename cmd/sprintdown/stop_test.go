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
	"regexp"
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

// hungEnv, when set, makes the test binary act as a serve that hangs instead of
// running the tests: see hang.
const hungEnv = "SPRINTDOWN_TEST_HUNG"

// hang is a serve that hangs, for stop to deal with. args are its mode, the repo
// whose lock it takes, and the repo its lock says it shows. It listens on a port
// of its own, and its mode says what it does with requests: "silent" never
// answers, and "stays" answers 200 to all, /api/stop too, and keeps running.
func hang(args []string) {
	mode, repo, shown := args[0], args[1], args[2]
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	cache, err := worktree.CacheDir()
	if err == nil {
		_, err = worktree.TakeLock(repo, "origin", "main", cache, port)
	}
	if err == nil && shown != repo {
		err = rewriteLock(cache, fmt.Sprintf("%d\n%s\n%d\n", port, shown, os.Getpid()))
	}
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	if mode == "stays" {
		go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `{}`)
		}))
	} else {
		go func() {
			var held []net.Conn
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				held = append(held, conn)
			}
		}()
	}
	fmt.Printf("hung on %d\n", port)
	select {}
}

// rewriteLock writes content in the one lock on main in cache, as an older or
// another project's serve would have.
func rewriteLock(cache, content string) error {
	paths, err := filepath.Glob(filepath.Join(cache, "*", "main.lock"))
	if err != nil || len(paths) != 1 {
		return fmt.Errorf("want one lock, have %v: %v", paths, err)
	}
	return os.WriteFile(paths[0], []byte(content), 0o600)
}

var hungLine = regexp.MustCompile(`hung on (\d+)`)

// startHung starts a serve that hangs, as hang says, with cache as its cache
// folder. It's killed when the test ends.
func startHung(t *testing.T, cache, mode, repo, shown string) *serveProc {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), hungEnv+"="+strings.Join([]string{mode, repo, shown}, "\x1f"),
		"XDG_CACHE_HOME="+cache, "HOME="+cache, "LOCALAPPDATA="+cache)
	out := &output{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &serveProc{cmd: cmd, out: out}
	t.Cleanup(p.kill)
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if m := hungLine.FindStringSubmatch(out.String()); m != nil {
			fmt.Sscan(m[1], &p.port)
			return p
		}
	}
	t.Fatalf("it never hung:\n%s", out.String())
	return nil
}

// wantKilled checks that a hung serve was killed, with its port and its lock
// free.
func wantKilled(t *testing.T, p *serveProc, repo string) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- p.cmd.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("it ended by itself, not killed")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it's still running")
	}
	if answers(p.port) {
		t.Error("its port still answers")
	}
	cache, err := worktree.CacheDir()
	if err != nil {
		t.Fatal(err)
	}
	if h, held := worktree.HolderOf(repo, "origin", "main", cache); held {
		t.Errorf("its lock is still held: %+v", h)
	}
}

// wantRunning checks that p hasn't been killed.
func wantRunning(t *testing.T, p *serveProc) {
	t.Helper()
	if !answers(p.port) {
		t.Errorf("its port doesn't answer:\n%s", p.out.String())
	}
}

// quickStop makes stop wait less, for a serve that never answers or never goes.
func quickStop(t *testing.T) {
	oldAsk, oldStop := askWait, stopWait
	askWait, stopWait = 300*time.Millisecond, 500*time.Millisecond
	t.Cleanup(func() { askWait, stopWait = oldAsk, oldStop })
}

func TestStopForceKillsAServeThatDoesNotAnswer(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	quickStop(t)
	r, _ := project(t)
	p := startHung(t, cache, "silent", r.Dir, r.Dir)
	pid := strconv.Itoa(p.cmd.Process.Pid)

	code, out, errOut := runArgs("stop", "--repo", r.Dir)
	if code != 1 || out != "" || !strings.Contains(errOut, "doesn't answer") || !strings.Contains(errOut, "PID "+pid) || !strings.Contains(errOut, "--force") {
		t.Errorf("no --force: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	wantRunning(t, p)

	code, out, errOut = runArgs("stop", "--repo", r.Dir, "--force")
	if want := fmt.Sprintf("Killed the serve on port %d (PID %s), which didn't answer", p.port, pid); code != 0 || !strings.Contains(out, want) || errOut != "" {
		t.Errorf("--force: exit %d, stdout %q, stderr %q; want %q", code, out, errOut, want)
	}
	wantKilled(t, p, r.Dir)
}

func TestStopForceKillsAServeThatStaysUp(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	quickStop(t)
	r, _ := project(t)
	p := startHung(t, cache, "stays", r.Dir, r.Dir)
	pid := strconv.Itoa(p.cmd.Process.Pid)

	code, out, errOut := runArgs("stop", "--repo", r.Dir)
	if code != 1 || out != "" || !strings.Contains(errOut, "still running") || !strings.Contains(errOut, "PID "+pid) || !strings.Contains(errOut, "--force") {
		t.Errorf("no --force: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	wantRunning(t, p)

	code, out, errOut = runArgs("stop", "--repo", r.Dir, "--force")
	if code != 0 || !strings.Contains(out, "Killed the serve on port "+strconv.Itoa(p.port)) || !strings.Contains(out, "still running after") {
		t.Errorf("--force: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	wantKilled(t, p, r.Dir)
}

// The lock on a branch is shared by two projects in one git repo, so it can name
// another project's serve. That one isn't killed.
func TestStopForceLeavesAnotherProjectsServe(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	quickStop(t)
	r, _ := project(t)
	p := startHung(t, cache, "silent", r.Dir, "/somewhere/else")

	code, out, errOut := runArgs("stop", "--repo", r.Dir, "--force")
	if code != 1 || out != "" || !strings.Contains(errOut, "/somewhere/else") || !strings.Contains(errOut, "keeps running") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	wantRunning(t, p)
}

// A lock with no process ID, from an older serve, or one naming stop's own
// process, is never acted on.
func TestStopForceNeedsAProcessIDThatIsntItsOwn(t *testing.T) {
	testrepo.IsolateGit(t)
	useTempCache(t)
	quickStop(t)
	r, _ := project(t)
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	port := silent.Addr().(*net.TCPAddr).Port
	cache, err := worktree.CacheDir()
	if err != nil {
		t.Fatal(err)
	}
	lock, err := worktree.TakeLock(r.Dir, "origin", "main", cache, port)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()

	code, out, errOut := runArgs("stop", "--repo", r.Dir, "--force")
	if code != 1 || out != "" || !strings.Contains(errOut, "names this process") {
		t.Errorf("its own PID: exit %d, stdout %q, stderr %q", code, out, errOut)
	}

	if err := rewriteLock(cache, fmt.Sprintf("%d\n%s\n", port, r.Dir)); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = runArgs("stop", "--repo", r.Dir, "--force")
	if code != 1 || out != "" || !strings.Contains(errOut, "older sprintdown") || !strings.Contains(errOut, "by hand") {
		t.Errorf("no PID: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	code, _, errOut = runArgs("stop", "--repo", r.Dir)
	if code != 1 || !strings.Contains(errOut, "doesn't answer") || !strings.Contains(errOut, "by hand") || strings.Contains(errOut, "--force") {
		t.Errorf("no PID, no --force: exit %d, stderr %q", code, errOut)
	}
}

func TestStopAllStopsEveryServe(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	a, _ := project(t)
	b, _ := project(t)
	pa := startServe(t, a.Dir, cache)
	pb := startServe(t, b.Dir, cache)

	code, out, errOut := stopIn(t, t.TempDir(), cache, "--all")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	for _, p := range []*serveProc{pa, pb} {
		if want := fmt.Sprintf("branch main, port %d: stopped", p.port); !strings.Contains(out, want) {
			t.Errorf("stdout %q, want %q", out, want)
		}
	}
	wantGone(t, pa, a.Dir)
	wantGone(t, pb, b.Dir)

	code, out, errOut = stopIn(t, t.TempDir(), cache, "--all")
	if code != 0 || !strings.Contains(out, "No serve is running") || errOut != "" {
		t.Errorf("nothing left: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestStopAllWithAServeThatHangs(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	quickStop(t)
	a, _ := project(t)
	b, _ := project(t)
	fine := startServe(t, a.Dir, cache)
	hung := startHung(t, cache, "silent", b.Dir, b.Dir)
	pid := strconv.Itoa(hung.cmd.Process.Pid)

	code, out, errOut := runArgs("stop", "--all")
	if code != 1 || !strings.Contains(out, fmt.Sprintf("port %d: stopped", fine.port)) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if want := fmt.Sprintf("port %d: not stopped, as it didn't answer. It's PID %s, and --force kills it", hung.port, pid); !strings.Contains(errOut, want) {
		t.Errorf("stderr %q, want %q", errOut, want)
	}
	wantGone(t, fine, a.Dir)
	wantRunning(t, hung)

	code, out, errOut = runArgs("stop", "--all", "--force")
	if want := fmt.Sprintf("port %d: killed (PID %s), as it didn't answer", hung.port, pid); code != 0 || !strings.Contains(out, want) || errOut != "" {
		t.Errorf("--force: exit %d, stdout %q, stderr %q; want %q", code, out, errOut, want)
	}
	wantKilled(t, hung, b.Dir)
}

func TestStopAllTakesNoSettingsFlags(t *testing.T) {
	if code, _, errOut := runArgs("stop", "--all", "--force", "--repo", t.TempDir(), "--port", "1"); code != 2 || !strings.Contains(errOut, "takes no --port, --repo") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}
