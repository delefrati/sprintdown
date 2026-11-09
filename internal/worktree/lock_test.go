package worktree

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

func lockRepo(t *testing.T) *testrepo.Repo {
	t.Helper()
	testrepo.IsolateGit(t)
	r := testrepo.New(t).Sprints("")
	r.InitGit()
	r.WithRemote()
	return r
}

func TestTheLockIsHeldOncePerWorktree(t *testing.T) {
	r := lockRepo(t)
	cache := t.TempDir()
	lock, err := TakeLock(r.Dir, "origin", "main", cache, 8801)
	if err != nil {
		t.Fatal(err)
	}
	_, err = TakeLock(r.Dir, "origin", "main", cache, 8802)
	var held *HeldError
	if !errors.As(err, &held) || held.Port != 8801 {
		t.Fatalf("second lock: %v, want one held on port 8801", err)
	}
	if !strings.Contains(err.Error(), "port 8801") {
		t.Errorf("the message doesn't name the port: %v", err)
	}

	// Another branch is another worktree.
	other, err := TakeLock(r.Dir, "origin", "tickets", cache, 8803)
	if err != nil {
		t.Errorf("another branch: %v", err)
	} else {
		other.Release()
	}

	lock.Release()
	again, err := TakeLock(r.Dir, "origin", "main", cache, 8804)
	if err != nil {
		t.Fatalf("after the release: %v", err)
	}
	defer again.Release()
	if _, err := TakeLock(r.Dir, "origin", "main", cache, 1); !errors.As(err, &held) || held.Port != 8804 {
		t.Errorf("held by the new one: %v", err)
	}
}

func TestAnotherRepoIsAnotherLock(t *testing.T) {
	a, b := lockRepo(t), lockRepo(t)
	cache := t.TempDir()
	la, err := TakeLock(a.Dir, "origin", "main", cache, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer la.Release()
	lb, err := TakeLock(b.Dir, "origin", "main", cache, 2)
	if err != nil {
		t.Fatalf("another repo: %v", err)
	}
	lb.Release()
}

// The lock isn't in the worktree, so git doesn't see it, and opening the
// worktree, which can start it over, doesn't touch it.
func TestTheLockIsOutsideTheWorktree(t *testing.T) {
	r := lockRepo(t)
	cache := t.TempDir()
	lock, err := TakeLock(r.Dir, "origin", "main", cache, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	w, err := Open(r.Dir, "origin", "main", cache)
	if err != nil {
		t.Fatal(err)
	}
	if got := testrepo.Git(t, w.Dir, "status", "--porcelain"); got != "" {
		t.Errorf("the worktree isn't clean: %s", got)
	}
	var held *HeldError
	if _, err := TakeLock(r.Dir, "origin", "main", cache, 2); !errors.As(err, &held) {
		t.Errorf("after Open: %v, want it still held", err)
	}
}

func TestLockOutsideAGitRepo(t *testing.T) {
	if _, err := TakeLock(t.TempDir(), "origin", "main", t.TempDir(), 1); err == nil {
		t.Error("want an error")
	}
}

func TestMirror(t *testing.T) {
	testrepo.IsolateGit(t)
	r := testrepo.New(t)
	r.TicketsDir = "board/tickets"
	r.Sprints("")
	r.InitGit()
	r.WithRemote()
	w, err := Open(filepath.Join(r.Dir), "origin", "main", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got, ok := w.Mirror(filepath.Join(r.Dir, "conf", "a.yml"))
	if ok {
		t.Errorf("a folder that isn't there: %s", got)
	}
	if err := os.MkdirAll(filepath.Join(r.Dir, "conf"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, ok = w.Mirror(filepath.Join(r.Dir, "conf", "a.yml"))
	if want := filepath.Join(w.Dir, "conf", "a.yml"); !ok || got != want {
		t.Errorf("in the repo: %s, %v; want %s", got, ok, want)
	}
	if got, ok := w.Mirror(filepath.Join(t.TempDir(), "a.yml")); ok {
		t.Errorf("outside the repo: %s", got)
	}
}

// HeldPort reads the port only while a serve holds the lock, and looking
// doesn't take the lock from a serve about to start.
func TestHeldPort(t *testing.T) {
	r := lockRepo(t)
	cache := t.TempDir()
	if got := HeldPort(r.Dir, "origin", "main", cache); got != 0 {
		t.Errorf("no lock file yet: port %d", got)
	}
	lock, err := TakeLock(r.Dir, "origin", "main", cache, 8801)
	if err != nil {
		t.Fatal(err)
	}
	if got := HeldPort(r.Dir, "origin", "main", cache); got != 8801 {
		t.Errorf("held: port %d, want 8801", got)
	}
	if got := HeldPort(r.Dir, "origin", "tickets", cache); got != 0 {
		t.Errorf("another branch: port %d", got)
	}
	lock.Release()
	// The file is still there, with the old port in it.
	if got := HeldPort(r.Dir, "origin", "main", cache); got != 0 {
		t.Errorf("after the release: port %d", got)
	}
	again, err := TakeLock(r.Dir, "origin", "main", cache, 8802)
	if err != nil {
		t.Fatalf("looking kept the lock: %v", err)
	}
	again.Release()
}

func TestHeldPortOutsideGit(t *testing.T) {
	if got := HeldPort(t.TempDir(), "origin", "main", t.TempDir()); got != 0 {
		t.Errorf("port %d", got)
	}
}
