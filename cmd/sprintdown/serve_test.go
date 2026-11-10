package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"sprintdown/internal/config"
	"sprintdown/internal/server"
	"sprintdown/internal/testrepo"
)

// runArgsEnv, when set, makes the test binary run sprintdown with these
// arguments instead of the tests, so a test can start a real serve and kill it.
const runArgsEnv = "SPRINTDOWN_TEST_ARGS"

func TestMain(m *testing.M) {
	// The test binary isn't sprintdown, so a serve --background it runs has to
	// start it the way startServe does.
	serveCommand = func(exe string, args []string) *exec.Cmd {
		cmd := exec.Command(exe)
		cmd.Env = append(os.Environ(), runArgsEnv+"="+strings.Join(args, "\x1f"))
		return cmd
	}
	if args := os.Getenv(runArgsEnv); args != "" {
		os.Exit(run(strings.Split(args, "\x1f"), os.Stdout, os.Stderr, os.Getenv))
	}
	if args := os.Getenv(hungEnv); args != "" {
		hang(strings.Split(args, "\x1f"))
	}
	os.Exit(m.Run())
}

// output is what a serve printed so far.
type output struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.Write(p)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.String()
}

// serveProc is a sprintdown serve in a process of its own.
type serveProc struct {
	cmd   *exec.Cmd
	out   *output
	port  int
	token string
}

var openLine = regexp.MustCompile(`Open http://127\.0\.0\.1:(\d+)/\?token=(\S+)`)

// sprintdownIn is a command that runs sprintdown with args in dir, with cache as
// its cache folder.
func sprintdownIn(dir, cache string, args ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0])
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		runArgsEnv+"="+strings.Join(args, "\x1f"),
		"XDG_CACHE_HOME="+cache, "HOME="+cache, "LOCALAPPDATA="+cache)
	return cmd
}

// startServe starts serve with args in dir, with cache as its cache folder, and
// waits until it prints its URL. It's killed when the test ends.
func startServe(t *testing.T, dir, cache string, args ...string) *serveProc {
	t.Helper()
	cmd := sprintdownIn(dir, cache, append([]string{"serve"}, args...)...)
	out := &output{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &serveProc{cmd: cmd, out: out}
	t.Cleanup(p.kill)
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if m := openLine.FindStringSubmatch(out.String()); m != nil {
			fmt.Sscan(m[1], &p.port)
			p.token = m[2]
			return p
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("serve printed no URL:\n%s", out.String())
	return nil
}

// kill stops the process at once, with no chance to clean up.
func (p *serveProc) kill() {
	if p.cmd.ProcessState == nil {
		_ = p.cmd.Process.Kill()
		_ = p.cmd.Wait()
	}
}

// api calls the serve's API, and returns the status and the body.
func (p *serveProc) api(t *testing.T, method, path, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", p.port, path), strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(server.TokenHeader, p.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(data)
}

// statusOf is a ticket's status as the serve's board shows it.
func (p *serveProc) statusOf(t *testing.T, id string) string {
	t.Helper()
	code, body := p.api(t, "GET", "/api/board", "")
	var b struct {
		Name    string `json:"name"`
		Tickets []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"tickets"`
	}
	if err := json.Unmarshal([]byte(body), &b); err != nil || code != 200 {
		t.Fatalf("board: %d %v: %s", code, err, body)
	}
	for _, x := range b.Tickets {
		if x.ID == id {
			return x.Status
		}
	}
	t.Fatalf("no %s on the board: %s", id, body)
	return ""
}

const moveToDone = `{"field":"status","from":"todo","to":"done"}`

// project is a tickets repo with one ticket, pushed to a bare remote.
func project(t *testing.T) (r *testrepo.Repo, bare string) {
	t.Helper()
	r = testrepo.New(t).Sprints("- number: 1\n  start: 2026-11-04\n  end: 2026-11-17\n")
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "A", Status: "todo", Sprint: "1"})
	r.InitGit()
	return r, r.WithRemote()
}

func TestTwoServesSideBySide(t *testing.T) {
	testrepo.IsolateGit(t)
	a, bareA := project(t)
	b, bareB := project(t)
	cache := t.TempDir()
	first := startServe(t, a.Dir, cache)
	second := startServe(t, b.Dir, cache)
	if first.port == second.port {
		t.Fatalf("both on port %d", first.port)
	}
	logB := testrepo.Git(t, bareB, "log", "--format=%H", "main")

	if code, body := first.api(t, "POST", "/api/tickets/SPD-1/move", moveToDone); code != 200 {
		t.Fatalf("move: %d: %s", code, body)
	}
	if got := first.statusOf(t, "SPD-1"); got != "done" {
		t.Errorf("first board: %s, want done", got)
	}
	if got := second.statusOf(t, "SPD-1"); got != "todo" {
		t.Errorf("second board: %s, want todo: the move touched the other project", got)
	}
	if got := testrepo.Git(t, bareA, "log", "-1", "--format=%s", "main"); got != "SPD-1: status todo → done" {
		t.Errorf("first remote: %s", got)
	}
	if got := testrepo.Git(t, bareB, "log", "--format=%H", "main"); got != logB {
		t.Error("the second remote changed")
	}
	if got := b.Git("status", "--porcelain"); got != "" {
		t.Errorf("the second clone changed: %s", got)
	}
}

func TestTheSameRepoKeepsItsPort(t *testing.T) {
	testrepo.IsolateGit(t)
	r, _ := project(t)
	cache := t.TempDir()
	first := startServe(t, r.Dir, cache)
	want := config.PortFor(r.Dir)
	if first.port != want && !strings.Contains(first.out.String(), "is taken") {
		t.Errorf("port %d, want %d", first.port, want)
	}
	if first.port < config.FirstPort || first.port > config.LastPort {
		t.Errorf("port %d is out of range", first.port)
	}
	first.kill()
	if again := startServe(t, r.Dir, cache); again.port != first.port {
		t.Errorf("port %d after a restart, want %d", again.port, first.port)
	}
}

func TestTheNextFreePortWhenItsOwnIsTaken(t *testing.T) {
	testrepo.IsolateGit(t)
	r, _ := project(t)
	taken, err := net.Listen("tcp", server.Addr(config.PortFor(r.Dir)))
	if err != nil {
		t.Skipf("the repo's port is in use here: %v", err)
	}
	defer taken.Close()
	p := startServe(t, r.Dir, t.TempDir())
	if p.port == config.PortFor(r.Dir) {
		t.Errorf("still on the taken port %d", p.port)
	}
	if !strings.Contains(p.out.String(), fmt.Sprintf("port %d is taken, so this is on %d", config.PortFor(r.Dir), p.port)) {
		t.Errorf("it doesn't say so:\n%s", p.out.String())
	}
	if got := p.statusOf(t, "SPD-1"); got != "todo" {
		t.Errorf("board: %s", got)
	}
}

// A port that's set is used as it is, so when it's taken serve stops.
func TestAPortThatIsSetAndTakenStopsServe(t *testing.T) {
	testrepo.IsolateGit(t)
	r, _ := project(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	port := taken.Addr().(*net.TCPAddr).Port
	code, _, errOut := runArgs("serve", "--repo", r.Dir, "--port", fmt.Sprint(port))
	if code != 2 || !strings.Contains(errOut, fmt.Sprintf("port %d is taken", port)) {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

// The port can come from the file, from any folder.
func TestConfigFromAnotherFolderSetsThePort(t *testing.T) {
	testrepo.IsolateGit(t)
	r, _ := project(t)
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := free.Addr().(*net.TCPAddr).Port
	free.Close()
	root := t.TempDir()
	rel, err := filepath.Rel(filepath.Join(root, "boards"), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	r2 := filepath.Join(root, "boards", "shop.yml")
	if err := os.MkdirAll(filepath.Dir(r2), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r2, fmt.Appendf(nil, "repo: %s\nport: %d\n", rel, port), 0o644); err != nil {
		t.Fatal(err)
	}
	p := startServe(t, root, t.TempDir(), "--config", "boards/shop.yml")
	if p.port != port {
		t.Errorf("port %d, want the file's %d", p.port, port)
	}
	if got := p.statusOf(t, "SPD-1"); got != "todo" {
		t.Errorf("board: %s", got)
	}
}

// A second serve on the same repo and branch stays read-only and names the
// first's port. When the first is killed, the lock goes by itself, and the
// second takes over with no restart.
func TestASecondServeIsReadOnlyUntilTheFirstIsKilled(t *testing.T) {
	testrepo.IsolateGit(t)
	r, bare := project(t)
	cache := t.TempDir()
	first := startServe(t, r.Dir, cache)
	second := startServe(t, r.Dir, cache)
	named := fmt.Sprintf("port %d", first.port)

	if out := second.out.String(); !strings.Contains(out, "read-only") || !strings.Contains(out, named) {
		t.Errorf("it doesn't say it's read-only on %s:\n%s", named, out)
	}
	if got := second.statusOf(t, "SPD-1"); got != "todo" {
		t.Errorf("board: %s", got)
	}
	log := testrepo.Git(t, bare, "log", "--format=%H", "main")
	code, body := second.api(t, "POST", "/api/tickets/SPD-1/move", moveToDone)
	if code != http.StatusServiceUnavailable || !strings.Contains(body, named) {
		t.Errorf("move on the second: %d: %s; want it refused, naming %s", code, body, named)
	}
	if testrepo.Git(t, bare, "log", "--format=%H", "main") != log {
		t.Error("the second serve moved a ticket")
	}
	// The first keeps working.
	if code, body := first.api(t, "POST", "/api/tickets/SPD-1/move", `{"field":"status","from":"todo","to":"review"}`); code != 200 {
		t.Fatalf("move on the first: %d: %s", code, body)
	}

	first.kill()
	deadline := time.Now().Add(20 * time.Second)
	for {
		code, body = second.api(t, "POST", "/api/tickets/SPD-1/move", `{"field":"status","from":"review","to":"done"}`)
		if code == 200 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no moves after the first was killed: %d: %s\n%s", code, body, second.out.String())
		}
		time.Sleep(100 * time.Millisecond)
	}
	if got := testrepo.Git(t, bare, "log", "-1", "--format=%s", "main"); got != "SPD-1: status review → done" {
		t.Errorf("remote: %s", got)
	}
}

func TestCheckTakesTheSettings(t *testing.T) {
	r := testrepo.New(t).Sprints("- number: 1\n  start: 2026-11-04\n  end: 2026-11-17\n")
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "A", Status: "doing", Sprint: "1"})
	if code, _, _ := runArgs("check", "--repo", r.Dir); code != 1 {
		t.Errorf("no overrides: exit %d, want 1", code)
	}
	if code, out, errOut := runArgs("check", "--repo", r.Dir, "--statuses", "todo,doing,done"); code != 0 {
		t.Errorf("--statuses: exit %d\n%s%s", code, out, errOut)
	}
	file := filepath.Join(t.TempDir(), "any.yml")
	if err := os.WriteFile(file, []byte("repo: "+r.Dir+"\nstatuses: [doing, done]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := runArgs("check", "--config", file); code != 0 {
		t.Errorf("--config: exit %d\n%s%s", code, out, errOut)
	}
}

// The settings in effect have what the flags set, and a board that doesn't push
// can't have Auto-push on.
func TestSettingsShowTheFlagsThisServeWasGiven(t *testing.T) {
	testrepo.IsolateGit(t)
	r, _ := project(t)
	p := startServe(t, r.Dir, t.TempDir(), "--pull-every", "7s", "--no-push", "--people", "ana,bo=Bo Ng")

	code, body := p.api(t, "GET", "/api/settings", "")
	if code != http.StatusOK {
		t.Fatalf("settings: %d: %s", code, body)
	}
	var got struct {
		Repo      string `json:"repo"`
		Port      int    `json:"port"`
		NoPush    bool   `json:"no_push"`
		PullEvery string `json:"pull_every"`
		People    []struct {
			Handle string `json:"handle"`
			Name   string `json:"name"`
		} `json:"people"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if got.PullEvery != "7s" || !got.NoPush || got.Port != p.port || got.Repo != r.Dir || fmt.Sprint(got.People) != "[{ana } {bo Bo Ng}]" {
		t.Errorf("settings: %+v, port %d, repo %s", got, p.port, r.Dir)
	}
	if strings.Contains(body, p.token) {
		t.Errorf("the settings have the token: %s", body)
	}
	if code, body := p.api(t, "POST", "/api/auto-push", `{"on":true}`); code != http.StatusConflict || !strings.Contains(body, "doesn't push") {
		t.Errorf("auto-push on: %d: %s", code, body)
	}
}
