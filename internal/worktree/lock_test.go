package worktree

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// Two projects in one git repo on one branch share a lock, so the lock says which
// one has it.
func TestHeldForSaysWhichProjectHasTheLock(t *testing.T) {
	r := lockRepo(t)
	cache := t.TempDir()
	a, b := filepath.Join(r.Dir, "a"), filepath.Join(r.Dir, "b")
	for _, dir := range []string{a, b} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	lock, err := TakeLock(a, "origin", "main", cache, 8801)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if port, same := HeldFor(a, "origin", "main", cache); port != 8801 || !same {
		t.Errorf("a: port %d, same %v", port, same)
	}
	if port, same := HeldFor(b, "origin", "main", cache); port != 8801 || same {
		t.Errorf("b: port %d, same %v", port, same)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(a, link); err != nil {
		t.Skip(err)
	}
	if port, same := HeldFor(link, "origin", "main", cache); port != 8801 || !same {
		t.Errorf("through a symlink: port %d, same %v", port, same)
	}
	if port, same := HeldFor(a, "origin", "other", cache); port != 0 || same {
		t.Errorf("another branch: port %d, same %v", port, same)
	}
}

func TestEachProjectAndBranchHasItsOwnLog(t *testing.T) {
	r := lockRepo(t)
	cache := t.TempDir()
	a, b := filepath.Join(r.Dir, "a"), filepath.Join(r.Dir, "b")
	for _, dir := range []string{a, b} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	paths := map[string]bool{}
	for _, p := range []string{
		LogFile(r.Dir, "origin", "main", cache),
		LogFile(r.Dir, "origin", "tickets", cache),
		LogFile(a, "origin", "main", cache),
		LogFile(b, "origin", "main", cache),
		LogFile(t.TempDir(), "origin", "main", cache),
		LogFile(t.TempDir(), "origin", "main", cache),
	} {
		if paths[p] {
			t.Errorf("%s is used twice", p)
		}
		if !strings.HasPrefix(p, cache) || !strings.HasSuffix(p, ".log") {
			t.Errorf("%s isn't a log in the cache folder", p)
		}
		paths[p] = true
	}
}

// holders is Holders, which must not fail.
func holders(t *testing.T, cache string) []Holder {
	t.Helper()
	hs, err := Holders(cache)
	if err != nil {
		t.Fatal(err)
	}
	return hs
}

func TestTheLockNamesItsHolder(t *testing.T) {
	a, b := lockRepo(t), lockRepo(t)
	cache := t.TempDir()
	before := time.Now().Add(-2 * time.Second)
	if hs := holders(t, cache); len(hs) != 0 {
		t.Errorf("before any lock: %+v", hs)
	}
	la, err := TakeLock(a.Dir, "origin", "main", cache, 8801)
	if err != nil {
		t.Fatal(err)
	}
	defer la.Release()
	lb, err := TakeLock(b.Dir, "origin", "feat/x", cache, 8802)
	if err != nil {
		t.Fatal(err)
	}

	h, ok := HolderOf(a.Dir, "origin", "main", cache)
	if !ok || h.Port != 8801 || h.Repo != a.Dir || h.PID != os.Getpid() || h.Branch != "main" || !h.StillHeld() || h.Started.Before(before) || h.Started.After(time.Now()) {
		t.Errorf("HolderOf: %+v, %v", h, ok)
	}
	if !h.Shows(a.Dir) || h.Shows(b.Dir) {
		t.Errorf("Shows: %+v", h)
	}
	hs := holders(t, cache)
	if len(hs) != 2 {
		t.Fatalf("Holders: %+v", hs)
	}
	got := map[string]Holder{hs[0].Repo: hs[0], hs[1].Repo: hs[1]}
	if g := got[b.Dir]; g.Port != 8802 || g.Branch != "feat/x" || g.PID != os.Getpid() {
		t.Errorf("b's holder: %+v", g)
	}

	held := got[b.Dir]
	lb.Release()
	if held.StillHeld() {
		t.Error("still held after the release")
	}
	if _, ok := HolderOf(b.Dir, "origin", "feat/x", cache); ok {
		t.Error("HolderOf after the release")
	}
	if hs := holders(t, cache); len(hs) != 1 || hs[0].Repo != a.Dir {
		t.Errorf("Holders after the release: %+v", hs)
	}
	// Another serve on the same lock is another holder.
	again, err := TakeLock(b.Dir, "origin", "feat/x", cache, 8803)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Release()
	if held.StillHeld() {
		t.Error("a new serve's lock counts as the old one's")
	}
}

// An older serve wrote no process ID, and one older still no repo.
func TestALockFromAnOlderServe(t *testing.T) {
	r := lockRepo(t)
	cache := t.TempDir()
	lock, err := TakeLock(r.Dir, "origin", "main", cache, 8801)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	path, err := filepath.Glob(filepath.Join(cache, "*", "main.lock"))
	if err != nil || len(path) != 1 {
		t.Fatalf("%v %v", path, err)
	}
	for content, want := range map[string]Holder{
		"8801\n" + r.Dir + "\n": {Port: 8801, Repo: r.Dir},
		"8801\n":                {Port: 8801},
	} {
		if err := os.WriteFile(path[0], []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		h, ok := HolderOf(r.Dir, "origin", "main", cache)
		if !ok || h.Port != want.Port || h.Repo != want.Repo || h.PID != 0 {
			t.Errorf("%q: %+v, %v", content, h, ok)
		}
		if port, same := HeldFor(r.Dir, "origin", "main", cache); port != 8801 || !same {
			t.Errorf("%q: HeldFor %d %v", content, port, same)
		}
	}
}

func TestHoldersOfACacheFolderThatIsMissingOrUnreadable(t *testing.T) {
	if hs, err := Holders(filepath.Join(t.TempDir(), "none yet")); err != nil || len(hs) != 0 {
		t.Errorf("missing: %+v, %v", hs, err)
	}
	file := filepath.Join(t.TempDir(), "a file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if hs, err := Holders(file); err == nil {
		t.Errorf("a file: %+v, no error", hs)
	}
}
