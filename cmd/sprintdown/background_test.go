package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"sprintdown/internal/server"
	"sprintdown/internal/testrepo"
	"sprintdown/internal/worktree"
)

// background runs serve --background in dir. When it starts one, the test stops
// it at the end, and the returned serveProc reaches it. It has no process to
// wait for, since the one that started it has ended.
func background(t *testing.T, dir, cache, repo string, args ...string) (p *serveProc, code int, stdout, stderr string) {
	t.Helper()
	code, stdout, stderr = runIn(t, dir, cache, append([]string{"serve", "--background"}, args...)...)
	m := openLine.FindStringSubmatch(stdout)
	if m == nil {
		return nil, code, stdout, stderr
	}
	p = &serveProc{out: &output{}, token: m[2]}
	fmt.Sscan(m[1], &p.port)
	t.Cleanup(func() { stopIn(t, dir, cache, "--repo", repo, "--port", strconv.Itoa(p.port)) })
	return p, code, stdout, stderr
}

// logOf is the path of the repo's log on main.
func logOf(t *testing.T, repo string) string {
	t.Helper()
	cache, err := worktree.CacheDir()
	if err != nil {
		t.Fatal(err)
	}
	return worktree.LogFile(repo, "origin", "main", cache)
}

func TestBackgroundReturnsWithTheBoardAnswering(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	r, _ := project(t)

	p, code, out, errOut := background(t, r.Dir, cache, r.Dir)
	if code != 0 || p == nil || errOut != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	// The command has ended, and the board is still there.
	if got := p.statusOf(t, "SPD-1"); got != "todo" {
		t.Errorf("board: %s", got)
	}
	for _, want := range []string{"sprintdown: serving " + r.Dir, "Moves are committed", "sprintdown stop", logOf(t, r.Dir)} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout doesn't say %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Ctrl+C") {
		t.Errorf("it says Ctrl+C:\n%s", out)
	}

	if code, out, errOut := stopIn(t, r.Dir, cache); code != 0 || !strings.Contains(out, "Stopped") {
		t.Fatalf("stop: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if ln, err := net.Listen("tcp", server.Addr(p.port)); err != nil {
		t.Errorf("the port isn't free: %v", err)
	} else {
		ln.Close()
	}
}

func TestBackgroundPassesOnItsFlags(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	r, bare := project(t)
	want := freePort(t)

	p, code, out, errOut := background(t, t.TempDir(), cache, r.Dir, "--repo", r.Dir, "--port", strconv.Itoa(want), "--no-push")
	if code != 0 || p == nil {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if p.port != want {
		t.Errorf("port %d, want %d", p.port, want)
	}
	log := testrepo.Git(t, bare, "log", "--format=%H", "main")
	if code, body := p.api(t, "POST", "/api/tickets/SPD-1/move", moveToDone); code != http.StatusOK {
		t.Fatalf("move: %d: %s", code, body)
	}
	if got := testrepo.Git(t, bare, "log", "--format=%H", "main"); got != log {
		t.Error("--no-push wasn't passed on: the move was pushed")
	}
}

func TestBackgroundStartsNothingWhenThisProjectsServeIsRunning(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	r, _ := project(t)
	first, code, out, errOut := background(t, r.Dir, cache, r.Dir)
	if code != 0 || first == nil {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	logBefore, err := os.ReadFile(logOf(t, r.Dir))
	if err != nil {
		t.Fatal(err)
	}

	code, out, errOut = runIn(t, r.Dir, cache, "serve", "--background", "--no-push")
	if code != 0 || errOut != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	for _, want := range []string{"already running", fmt.Sprintf("port %d", first.port), first.token, "stop it first"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout doesn't say %q:\n%s", want, out)
		}
	}
	if m := openLine.FindStringSubmatch(out); m == nil || m[1] != strconv.Itoa(first.port) {
		t.Errorf("no URL for port %d:\n%s", first.port, out)
	}
	if got, err := os.ReadFile(logOf(t, r.Dir)); err != nil || string(got) != string(logBefore) {
		t.Errorf("the running serve's log changed: %v\n%s", err, got)
	}
	if got := first.statusOf(t, "SPD-1"); got != "todo" {
		t.Errorf("board: %s", got)
	}
}

// With no git repo there are no moves, and it counts as started, as in the
// foreground.
func TestBackgroundOfAReadOnlyBoardStillStarts(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	r := testrepo.New(t).Sprints("- number: 1\n  start: 2026-11-04\n  end: 2026-11-17\n")
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "A", Status: "todo", Sprint: "1"})

	p, code, out, errOut := background(t, r.Dir, cache, r.Dir)
	if code != 0 || p == nil || !strings.Contains(out, "read-only") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if got := p.statusOf(t, "SPD-1"); got != "todo" {
		t.Errorf("board: %s", got)
	}
}

func TestBackgroundSaysWhenTheServerExitsEarly(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	r, _ := project(t)
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	port := taken.Addr().(*net.TCPAddr).Port

	p, code, out, errOut := background(t, r.Dir, cache, r.Dir, "--port", strconv.Itoa(port))
	if code != 1 || p != nil || out != "" || !strings.Contains(errOut, "stopped before") || !strings.Contains(errOut, "is taken") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestBackgroundBadSettingsStartNothing(t *testing.T) {
	useTempCache(t)
	code, out, errOut := runArgs("serve", "--background", "--config", filepath.Join(t.TempDir(), "none.yml"))
	if code != 2 || out != "" || !strings.Contains(errOut, "serve:") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestBackgroundStopsAServerThatNeverPrintsItsURL(t *testing.T) {
	useTempCache(t)
	r := testrepo.New(t).Sprints("")
	pidFile := filepath.Join(t.TempDir(), "pid")
	oldCommand, oldWait := serveCommand, backgroundWait
	serveCommand = func(string, []string) *exec.Cmd {
		return exec.Command("sh", "-c", `echo $$ >"$0"; exec sleep 60`, pidFile)
	}
	backgroundWait = 500 * time.Millisecond
	t.Cleanup(func() { serveCommand, backgroundWait = oldCommand, oldWait })

	code, out, errOut := runArgs("serve", "--background", "--repo", r.Dir)
	if code != 1 || out != "" || !strings.Contains(errOut, "no URL after") || !strings.Contains(errOut, "was stopped") || !strings.Contains(errOut, ".log") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.Signal(syscall.Signal(0)); err == nil {
		_ = proc.Kill()
		t.Error("the server is still running")
	}
}

func TestBackgroundLogIsTheUsersAloneAndStartsOver(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	r, _ := project(t)
	path := logOf(t, r.Dir)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("from the last start\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	p, code, out, errOut := background(t, r.Dir, cache, r.Dir)
	if code != 0 || p == nil {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Errorf("the log's mode is %o, want 600", got)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "from the last start") {
		t.Errorf("the log didn't start over:\n%s", data)
	}
	if !strings.Contains(string(data), p.token) {
		t.Errorf("the log has no URL:\n%s", data)
	}
}

func TestBackgroundIsInTheHelp(t *testing.T) {
	if _, _, errOut := runArgs("serve", "-h"); !strings.Contains(errOut, "  -background") {
		t.Errorf("serve -h doesn't list --background:\n%s", errOut)
	}
}
