package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"sprintdown/internal/testrepo"
	"sprintdown/internal/worktree"
)

// getenvWith is RepoEnv for dir, with env on top.
func getenvWith(dir string, env map[string]string) func(string) string {
	repo := testrepo.RepoEnv(dir)
	return func(k string) string {
		if v, ok := env[k]; ok {
			return v
		}
		return repo(k)
	}
}

// remoteRepo is a clone with two tickets, pushed to a bare remote.
func remoteRepo(t *testing.T) (*testrepo.Repo, string) {
	t.Helper()
	testrepo.IsolateGit(t)
	r := testrepo.New(t).Sprints(sprintsYAML)
	r.Ticket(ticket("SPD-1", "todo", "1"))
	r.InitGit()
	return r, r.WithRemote()
}

// A committed file is read from the worktree, so it's the branch's, as today.
func TestCommittedSettingsComeFromTheBranch(t *testing.T) {
	r, bare := remoteRepo(t)
	testrepo.PushFrom(t, bare, "sprintdown.yml", "statuses: [todo, from-branch, done]\n", "settings")
	s, ts := startEnv(t, testrepo.RepoEnv(r.Dir), "2026-11-10")
	if err := s.OpenWorktree(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if got := board(t, ts).Statuses; !reflect.DeepEqual(got, []string{"todo", "from-branch", "done"}) {
		t.Errorf("statuses %v", got)
	}
	testrepo.PushFrom(t, bare, "sprintdown.yml", "statuses: [todo, later, done]\n", "more settings")
	if _, err := s.Pull(); err != nil {
		t.Fatal(err)
	}
	if got := board(t, ts).Statuses; !reflect.DeepEqual(got, []string{"todo", "later", "done"}) {
		t.Errorf("after a pull: statuses %v", got)
	}
}

// The design leaves committing the file up to the team. One that isn't committed
// isn't on the branch, so it's read from the clone.
func TestSettingsNotCommittedComeFromTheClone(t *testing.T) {
	r, _ := remoteRepo(t)
	r.Board("statuses: [todo, from-clone, done]\n")
	s, ts := startEnv(t, testrepo.RepoEnv(r.Dir), "2026-11-10")
	if err := s.OpenWorktree(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if got := board(t, ts).Statuses; !reflect.DeepEqual(got, []string{"todo", "from-clone", "done"}) {
		t.Errorf("statuses %v", got)
	}
	if got := s.Config().Repo; got != s.Worktree().Repo {
		t.Errorf("repo %s, want the worktree", got)
	}
	// It's watched there.
	r.Board("statuses: [todo, changed, done]\n")
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(r.Dir, "sprintdown.yml"), future, future); err != nil {
		t.Fatal(err)
	}
	if got := board(t, ts).Statuses; !reflect.DeepEqual(got, []string{"todo", "changed", "done"}) {
		t.Errorf("after an edit: statuses %v", got)
	}
}

// A file outside the repo stays where it is, with its repo counted from it.
func TestSettingsOutsideTheRepo(t *testing.T) {
	r, _ := remoteRepo(t)
	file := filepath.Join(t.TempDir(), "shop.yml")
	if err := os.WriteFile(file, []byte("repo: "+r.Dir+"\nstatuses: [todo, from-elsewhere, done]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, ts := startEnv(t, func(k string) string {
		if k == "SPRINTDOWN_CONFIG" {
			return file
		}
		return ""
	}, "2026-11-10")
	if err := s.OpenWorktree(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if got := board(t, ts).Statuses; !reflect.DeepEqual(got, []string{"todo", "from-elsewhere", "done"}) {
		t.Errorf("statuses %v", got)
	}
	if got := s.Config().Repo; got != s.Worktree().Repo {
		t.Errorf("repo %s, want the worktree", got)
	}
}

// A second server on one worktree is read-only, says whose it is, and takes over
// when the first lets go.
func TestSecondServerWaitsForTheLock(t *testing.T) {
	r, _ := remoteRepo(t)
	cache := t.TempDir()
	first, _ := startEnv(t, testrepo.RepoEnv(r.Dir), "2026-11-10")
	first.Port = 8801
	if err := first.OpenWorktree(cache); err != nil {
		t.Fatal(err)
	}
	second, ts := startEnv(t, testrepo.RepoEnv(r.Dir), "2026-11-10")
	err := second.OpenWorktree(cache)
	var held *worktree.HeldError
	if !errors.As(err, &held) || held.Port != 8801 {
		t.Fatalf("second: %v", err)
	}
	if second.Worktree() != nil {
		t.Error("the second has a worktree")
	}
	res, body := doBody(t, "POST", ts.URL+"/api/tickets/SPD-1/move", strings.NewReader(`{"field":"status","from":"todo","to":"done"}`))
	if res.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(body), "port 8801") {
		t.Errorf("move: %d: %s", res.StatusCode, body)
	}
	if got := len(board(t, ts).Tickets); got != 1 {
		t.Errorf("read-only board has %d tickets", got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go second.RetryWhileHeld(ctx, cache, 10*time.Millisecond, func(err error) { done <- err })
	select {
	case err := <-done:
		t.Fatalf("it stopped trying while the lock was held: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	first.ReleaseWorktree()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it didn't take over")
	}
	res, body = doBody(t, "POST", ts.URL+"/api/tickets/SPD-1/move", strings.NewReader(`{"field":"status","from":"todo","to":"done"}`))
	if res.StatusCode != 200 {
		t.Errorf("move after taking over: %d: %s", res.StatusCode, body)
	}
}

// RetryWhileHeld stops when the server stops.
func TestRetryEndsWithTheServer(t *testing.T) {
	r, _ := remoteRepo(t)
	cache := t.TempDir()
	first, _ := startEnv(t, testrepo.RepoEnv(r.Dir), "2026-11-10")
	if err := first.OpenWorktree(cache); err != nil {
		t.Fatal(err)
	}
	second, _ := startEnv(t, testrepo.RepoEnv(r.Dir), "2026-11-10")
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		second.RetryWhileHeld(ctx, cache, 10*time.Millisecond, nil)
		close(stopped)
	}()
	cancel()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("it kept trying")
	}
}
