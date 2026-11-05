package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sprintdown/internal/testrepo"
)

// moveEnv is a git repo with two tickets in sprint 1, pushed to a bare
// remote, served with its worktree open.
type moveEnv struct {
	user *testrepo.Repo
	bare string
	s    *Server
	ts   *httptest.Server
}

// setupMove starts the server with env as its environment, on top of
// SPRINTDOWN_REPO.
func setupMove(t *testing.T, env map[string]string) *moveEnv {
	t.Helper()
	testrepo.IsolateGit(t)
	user := testrepo.New(t).Sprints(sprintsYAML)
	user.Ticket(ticket("SPD-1", "todo", "1"))
	user.Ticket(ticket("SPD-2", "todo", "1"))
	user.InitGit()
	bare := user.WithRemote()

	repoEnv := testrepo.RepoEnv(user.Dir)
	s, ts := startEnv(t, func(k string) string {
		if v, ok := env[k]; ok {
			return v
		}
		return repoEnv(k)
	}, "2026-11-10")
	if err := s.OpenWorktree(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	return &moveEnv{user: user, bare: bare, s: s, ts: ts}
}

// move posts a move and decodes the answer.
func (e *moveEnv) move(t *testing.T, id, body string) (int, moveResponse) {
	t.Helper()
	res, data := doBody(t, "POST", e.ts.URL+"/api/tickets/"+id+"/move", strings.NewReader(body))
	var out moveResponse
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return res.StatusCode, out
}

// remote returns the file at rel on the remote's main.
func (e *moveEnv) remote(t *testing.T, rel string) string {
	t.Helper()
	return testrepo.Git(t, e.bare, "show", "main:"+rel)
}

func (e *moveEnv) remoteLog(t *testing.T) string {
	t.Helper()
	return testrepo.Git(t, e.bare, "log", "--format=%s", "main")
}

// pushFromElsewhere pushes a ticket file from a second clone.
func (e *moveEnv) pushFromElsewhere(t *testing.T, tk testrepo.Ticket) {
	t.Helper()
	testrepo.PushFrom(t, e.bare, "tickets/"+tk.ID+".md", tk.Render(), "elsewhere: "+tk.ID+" "+tk.Status)
}

func TestMoveEditsOneLineCommitsAndPushes(t *testing.T) {
	e := setupMove(t, nil)
	before := e.remote(t, "tickets/SPD-1.md")
	userHead := e.user.Git("rev-parse", "HEAD")

	code, res := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"in-progress"}`)
	if code != 200 || !res.Pushed || res.Error != "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	if res.Ticket == nil || res.Ticket.Status != "in-progress" {
		t.Errorf("ticket %+v, want status in-progress", res.Ticket)
	}
	if want := strings.Replace(before, "status: todo", "status: in-progress", 1); e.remote(t, "tickets/SPD-1.md") != want {
		t.Errorf("remote file:\n%s\nwant:\n%s", e.remote(t, "tickets/SPD-1.md"), want)
	}
	if got := testrepo.Git(t, e.bare, "log", "-1", "--format=%s|%an|%H", "main"); got != "SPD-1: status todo → in-progress|"+testrepo.GitName+"|"+res.Commit {
		t.Errorf("remote commit %s", got)
	}
	if got := testrepo.Git(t, e.bare, "show", "--name-only", "--format=", "main"); got != "tickets/SPD-1.md" {
		t.Errorf("commit changed %q, want only the ticket", got)
	}
	if e.user.Git("rev-parse", "HEAD") != userHead || e.user.Git("status", "--porcelain") != "" {
		t.Error("the user's clone changed")
	}
	if b := board(t, e.ts); b.Tickets[0].Status != "in-progress" {
		t.Errorf("board shows %s, want in-progress", b.Tickets[0].Status)
	}
}

func TestMoveSprint(t *testing.T) {
	e := setupMove(t, nil)
	code, res := e.move(t, "SPD-1", `{"field":"sprint","from":"01","to":"backlog"}`)
	if code != 200 || res.Ticket.Sprint != "backlog" {
		t.Fatalf("status %d: %+v", code, res)
	}
	if !strings.Contains(e.remote(t, "tickets/SPD-1.md"), "\nsprint: backlog\n") {
		t.Errorf("remote file:\n%s", e.remote(t, "tickets/SPD-1.md"))
	}
	if code, _ := e.move(t, "SPD-1", `{"field":"sprint","from":"backlog","to":"2"}`); code != 200 {
		t.Fatalf("status %d", code)
	}
	if got := e.remoteLog(t); !strings.HasPrefix(got, "SPD-1: sprint backlog → 2\nSPD-1: sprint 1 → backlog\n") {
		t.Errorf("log:\n%s", got)
	}
}

func TestBoardReadsTheWorktreeNotTheClone(t *testing.T) {
	e := setupMove(t, nil)
	touch(t, e.user, "tickets/SPD-1.md", ticket("SPD-1", "done", "1").Render())
	if got := board(t, e.ts).Tickets[0].Status; got != "todo" {
		t.Errorf("board shows %s from the clone's uncommitted edit, want todo", got)
	}
	if b := board(t, e.ts); b.Name != filepath.Base(e.user.Dir) {
		t.Errorf("name %q, want the clone's folder %q", b.Name, filepath.Base(e.user.Dir))
	}
}

func TestMoveKeepsTheRestOfTheLine(t *testing.T) {
	e := setupMove(t, nil)
	file := "---\r\nid: SPD-3\r\ntitle: \"C\"\r\nstatus:   todo   # picked by hand\r\nsprint: 1\r\nlabels: [ux]\r\n---\r\n\r\nBody.\r\n"
	testrepo.PushFrom(t, e.bare, "tickets/SPD-3.md", file, "SPD-3")

	if code, res := e.move(t, "SPD-3", `{"field":"status","from":"todo","to":"done"}`); code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	want := strings.Replace(file, "status:   todo   #", "status:   done   #", 1)
	if got := e.remote(t, "tickets/SPD-3.md"); got != strings.TrimRight(want, "\r\n") {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// The stale-value conflict: someone else moved the ticket since the page loaded.
func TestMoveOfAChangedTicketIsAConflict(t *testing.T) {
	e := setupMove(t, nil)
	e.pushFromElsewhere(t, ticket("SPD-1", "review", "1"))
	log := e.remoteLog(t)

	code, res := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"in-progress"}`)
	if code != http.StatusConflict {
		t.Fatalf("status %d, want 409: %+v", code, res)
	}
	if res.Ticket == nil || res.Ticket.Status != "review" {
		t.Errorf("ticket %+v, want the fresh one with status review", res.Ticket)
	}
	if e.remoteLog(t) != log {
		t.Error("the remote changed")
	}
	if b := board(t, e.ts); b.Tickets[0].Status != "review" {
		t.Errorf("board shows %s, want review", b.Tickets[0].Status)
	}
}

func TestRejectedPushIsRetriedAfterAPull(t *testing.T) {
	e := setupMove(t, nil)
	pushed := false
	e.s.beforePush = func() {
		if !pushed {
			pushed = true
			e.pushFromElsewhere(t, ticket("SPD-2", "done", "1"))
		}
	}

	code, res := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"done"}`)
	if code != 200 || !res.Pushed {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.remoteLog(t); !strings.HasPrefix(got, "SPD-1: status todo → done\nelsewhere: SPD-2 done\n") {
		t.Errorf("log:\n%s", got)
	}
	if got := testrepo.Git(t, e.bare, "rev-parse", "main"); got != res.Commit {
		t.Errorf("commit %s, want the rebased one %s", res.Commit, got)
	}
}

// The push race: a conflicting change is pushed between the pull and the push.
// The move is set aside, so it doesn't block later moves.
func TestConflictingPushSetsTheMoveAside(t *testing.T) {
	e := setupMove(t, nil)
	e.s.beforePush = func() {
		e.s.beforePush = nil
		e.pushFromElsewhere(t, ticket("SPD-1", "review", "1"))
	}

	code, res := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"done"}`)
	if code != http.StatusConflict || res.Pushed || res.SetAside == "" || res.Ticket.Status != "review" {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.user.Git("log", "-1", "--format=%s", res.SetAside); got != "SPD-1: status todo → done" {
		t.Errorf("%s keeps %q, want the move", res.SetAside, got)
	}
	wt := e.s.Worktree()
	if testrepo.Git(t, wt.Dir, "rev-parse", "HEAD") != testrepo.Git(t, e.bare, "rev-parse", "main") {
		t.Error("the worktree isn't back at the remote")
	}
	if got := e.remoteLog(t); !strings.HasPrefix(got, "elsewhere: SPD-1 review\n") {
		t.Errorf("remote log:\n%s", got)
	}
	// Moves work again.
	if code, res := e.move(t, "SPD-1", `{"field":"status","from":"review","to":"done"}`); code != 200 || !res.Pushed {
		t.Errorf("next move: status %d: %+v", code, res)
	}
}

// The retry's rebase is clean, but the remote's change makes the move invalid.
func TestRetryChecksTheMoveAgain(t *testing.T) {
	e := setupMove(t, nil)
	e.s.beforePush = func() {
		e.s.beforePush = nil
		testrepo.PushFrom(t, e.bare, "tickets/sprints.yml", "- number: 1\n  start: 2026-11-04\n  end: 2026-11-17\n", "drop sprint 2")
	}

	code, res := e.move(t, "SPD-1", `{"field":"sprint","from":"1","to":"2"}`)
	if code != http.StatusUnprocessableEntity || res.Pushed || res.SetAside == "" || len(res.Problems) != 1 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.remoteLog(t); !strings.HasPrefix(got, "drop sprint 2\n") {
		t.Errorf("remote log:\n%s", got)
	}
}

// Someone else made the same move first: the rebase drops ours.
func TestRetryWhenTheRemoteAlreadyHasTheMove(t *testing.T) {
	e := setupMove(t, nil)
	e.s.beforePush = func() {
		e.s.beforePush = nil
		e.pushFromElsewhere(t, ticket("SPD-1", "done", "1"))
	}

	code, res := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"done"}`)
	if code != 200 || !res.Pushed || res.Commit != "" || res.Ticket.Status != "done" {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.remoteLog(t); !strings.HasPrefix(got, "elsewhere: SPD-1 done\n") || strings.Contains(got, "→") {
		t.Errorf("remote log:\n%s", got)
	}
}

// With --no-push, a later conflicting push from elsewhere sets the local
// commits aside at the next move, and the page has to look again.
func TestUnpushedMovesThatConflictAreSetAside(t *testing.T) {
	e := setupMove(t, map[string]string{"SPRINTDOWN_NO_PUSH": "true"})
	if code, _ := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"done"}`); code != 200 {
		t.Fatalf("status %d", code)
	}
	e.pushFromElsewhere(t, ticket("SPD-1", "review", "1"))

	code, res := e.move(t, "SPD-2", `{"field":"status","from":"todo","to":"done"}`)
	if code != http.StatusConflict || res.SetAside == "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	if b := board(t, e.ts); b.Tickets[0].Status != "review" {
		t.Errorf("board shows SPD-1 %s, want the remote's review", b.Tickets[0].Status)
	}
	if code, res := e.move(t, "SPD-2", `{"field":"status","from":"todo","to":"done"}`); code != 200 {
		t.Errorf("retry: status %d: %+v", code, res)
	}
}

func TestPushRejectedTwiceIsReported(t *testing.T) {
	e := setupMove(t, nil)
	n := 0
	e.s.beforePush = func() {
		n++
		status := []string{"review", "done"}[n-1]
		e.pushFromElsewhere(t, ticket("SPD-2", status, "1"))
	}
	code, res := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"done"}`)
	if code != http.StatusBadGateway || res.Pushed || n != 2 {
		t.Fatalf("status %d after %d tries: %+v", code, n, res)
	}
}

func TestNoPushCommitsLocally(t *testing.T) {
	e := setupMove(t, map[string]string{"SPRINTDOWN_NO_PUSH": "true"})
	log := e.remoteLog(t)
	code, res := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"done"}`)
	if code != 200 || res.Pushed || res.Commit == "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	if e.remoteLog(t) != log {
		t.Error("the remote changed")
	}
	if got := testrepo.Git(t, e.s.Worktree().Dir, "log", "-1", "--format=%s"); got != "SPD-1: status todo → done" {
		t.Errorf("worktree HEAD %q", got)
	}
}

func TestCheckerStopsABadMove(t *testing.T) {
	e := setupMove(t, nil)
	wt := e.s.Worktree()
	head := testrepo.Git(t, wt.Dir, "rev-parse", "HEAD")
	for _, body := range []string{
		`{"field":"status","from":"todo","to":"doing"}`,
		`{"field":"sprint","from":"1","to":"9"}`,
	} {
		code, res := e.move(t, "SPD-1", body)
		if code != http.StatusUnprocessableEntity || len(res.Problems) != 1 {
			t.Errorf("%s: status %d, %+v", body, code, res)
		}
	}
	if testrepo.Git(t, wt.Dir, "rev-parse", "HEAD") != head || testrepo.Git(t, wt.Dir, "status", "--porcelain") != "" {
		t.Error("a refused move left a commit or an edit")
	}
}

func TestTicketWithAProblemCanStillMove(t *testing.T) {
	e := setupMove(t, nil)
	tk := ticket("SPD-2", "doing", "1")
	e.pushFromElsewhere(t, tk)
	if code, res := e.move(t, "SPD-2", `{"field":"status","from":"doing","to":"todo"}`); code != 200 {
		t.Errorf("status %d: %+v", code, res)
	}
}

func TestBadMoves(t *testing.T) {
	e := setupMove(t, nil)
	for _, tc := range []struct {
		id, body string
		code     int
	}{
		{"SPD-1", `not json`, 400},
		{"SPD-1", `{"field":"title","from":"a","to":"b"}`, 400},
		{"SPD-1", `{"field":"status","from":"todo","to":"todo"}`, 400},
		{"SPD-1", `{"field":"status","from":"todo","to":""}`, 400},
		{"SPD-1", `{"field":"status","from":"todo","to":"a\nb"}`, 400},
		{"SPD-1", `{"field":"sprint","from":"1","to":"next"}`, 400},
		{"SPD-1", `{"field":"status","from":"todo","to":"done","extra":1}`, 400},
		{"SPD-9", `{"field":"status","from":"todo","to":"done"}`, 404},
		{"spd-1", `{"field":"status","from":"todo","to":"done"}`, 404},
	} {
		if code, res := e.move(t, tc.id, tc.body); code != tc.code || res.Error == "" {
			t.Errorf("%s %s: status %d, want %d: %+v", tc.id, tc.body, code, tc.code, res)
		}
	}
	if got := e.remoteLog(t); got != "initial" {
		t.Errorf("remote log:\n%s", got)
	}
}

func TestMovesAreOffWithoutGit(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	s, ts := start(t, r.Dir, "2026-11-10")
	if err := s.OpenWorktree(t.TempDir()); err == nil {
		t.Fatal("OpenWorktree succeeded on a folder that isn't a git repo")
	}
	res, body := do(t, "POST", ts.URL+"/api/tickets/SPD-1/move")
	if res.StatusCode != http.StatusServiceUnavailable || !bytes.Contains(body, []byte("moves are off: ")) ||
		!bytes.Contains(body, []byte("not a git repository")) {
		t.Errorf("status %d: %s", res.StatusCode, body)
	}
	if b := board(t, ts); len(b.Tickets) != 1 {
		t.Errorf("board %+v, want it still served read-only", b)
	}
}

// When the branch's settings don't load, the board shows the error and keeps
// watching the worktree, so a fix there shows up.
func TestBadSettingsOnTheBranchStillWatchTheWorktree(t *testing.T) {
	testrepo.IsolateGit(t)
	user := testrepo.New(t)
	user.Ticket(ticket("SPD-1", "todo", "backlog"))
	user.InitGit()
	bare := user.WithRemote()
	testrepo.PushFrom(t, bare, ".board.yml", "ticket_dir: typo\n", "bad settings")

	s, ts := start(t, user.Dir, "2026-11-10")
	if err := s.OpenWorktree(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if b := board(t, ts); !strings.Contains(b.Error, "ticket_dir") {
		t.Fatalf("board error %q, want the bad setting", b.Error)
	}
	fixed := filepath.Join(s.Worktree().Dir, ".board.yml")
	later := time.Now().Add(time.Hour)
	if err := os.WriteFile(fixed, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(fixed, later, later); err != nil {
		t.Fatal(err)
	}
	if b := board(t, ts); b.Error != "" {
		t.Errorf("board error %q after the worktree's settings were fixed", b.Error)
	}
}

func TestMoveKeepsTheFileModeAndLeavesNoTempFile(t *testing.T) {
	e := setupMove(t, nil)
	dir := filepath.Join(e.s.Worktree().Repo, "tickets")
	path := filepath.Join(dir, "SPD-1.md")
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, res := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"done"}`); code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v; want 0600", fi.Mode().Perm(), err)
	}
	entries, _ := os.ReadDir(dir)
	for _, en := range entries {
		if strings.HasPrefix(en.Name(), ".") {
			t.Errorf("left %s behind", en.Name())
		}
	}
}

func TestMovesSayWhyTheCacheDirIsMissing(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	s, ts := start(t, r.Dir, "2026-11-10")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	if err := s.OpenWorktree(""); err == nil {
		t.Fatal("OpenWorktree succeeded without a cache dir")
	}
	res, body := do(t, "POST", ts.URL+"/api/tickets/SPD-1/move")
	if res.StatusCode != http.StatusServiceUnavailable || !bytes.Contains(body, []byte("$HOME")) {
		t.Errorf("status %d: %s", res.StatusCode, body)
	}
}
