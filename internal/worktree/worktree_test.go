package worktree

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"sprintdown/internal/testrepo"
)

// setup returns a user's clone with one ticket on main, pushed to a bare
// remote, and a fresh cache dir.
func setup(t *testing.T) (user *testrepo.Repo, bare, cache string) {
	t.Helper()
	testrepo.IsolateGit(t)
	user = testrepo.New(t)
	user.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "A", Status: "todo", Sprint: "backlog"})
	user.InitGit()
	bare = user.WithRemote()
	return user, bare, t.TempDir()
}

// pushFromElsewhere commits content to tickets/<name> from a second clone
// of bare and pushes it to main.
func pushFromElsewhere(t *testing.T, bare, name, content string) {
	t.Helper()
	testrepo.PushFrom(t, bare, "tickets/"+name, content, "from elsewhere: "+name)
}

// commitInWorktree commits content to tickets/<name> in the worktree, as a
// move would, without pushing.
func commitInWorktree(t *testing.T, w *Worktree, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(w.Repo, "tickets", name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	testrepo.Git(t, w.Dir, "add", "-A")
	testrepo.Git(t, w.Dir, "commit", "-q", "-m", "local: "+name)
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func open(t *testing.T, repo, cache string) *Worktree {
	t.Helper()
	w, err := Open(repo, "origin", "main", cache)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// snapshot is everything about the user's clone that Open must not change.
func snapshot(t *testing.T, r *testrepo.Repo) string {
	t.Helper()
	return strings.Join([]string{
		r.Git("symbolic-ref", "HEAD"),
		r.Git("status", "--porcelain=v1", "--untracked-files=all"),
		r.Git("diff"),
		r.Git("diff", "--cached"),
		r.Git("for-each-ref", "refs/heads"),
		read(t, filepath.Join(r.Dir, "tickets", "SPD-1.md")),
	}, "\n--\n")
}

func TestWorksWhileTheUserIsOnAnotherBranchWithUncommittedWork(t *testing.T) {
	user, _, cache := setup(t)
	user.Git("switch", "-q", "-c", "feature")
	user.WriteFile("tickets/SPD-1.md", "edited by hand, not committed\n")
	user.WriteFile("notes.txt", "staged\n")
	user.Git("add", "notes.txt")
	user.WriteFile("scratch.txt", "untracked\n")
	before := snapshot(t, user)

	w := open(t, user.Dir, cache)

	if got := snapshot(t, user); got != before {
		t.Errorf("the user's clone changed.\nbefore:\n%s\nafter:\n%s", before, got)
	}
	if !strings.Contains(read(t, filepath.Join(w.Dir, "tickets", "SPD-1.md")), "status: todo") {
		t.Error("the worktree doesn't have main's version of the ticket")
	}
	if _, err := os.Stat(filepath.Join(w.Dir, "notes.txt")); err == nil {
		t.Error("the user's staged file leaked into the worktree")
	}
	if got, want := testrepo.Git(t, w.Dir, "rev-parse", "HEAD"), user.Git("rev-parse", "origin/main"); got != want {
		t.Errorf("worktree HEAD %s, want origin/main %s", got, want)
	}
}

func TestWorksWhileTheUserIsOnTheSameBranch(t *testing.T) {
	user, bare, cache := setup(t)
	user.WriteFile("tickets/SPD-1.md", "edited by hand, not committed\n")
	mainBefore := user.Git("rev-parse", "main")
	before := snapshot(t, user)

	w := open(t, user.Dir, cache)
	pushFromElsewhere(t, bare, "SPD-2.md", "new\n")
	if err := w.Pull(); err != nil {
		t.Fatal(err)
	}

	if got := snapshot(t, user); got != before {
		t.Errorf("the user's clone changed.\nbefore:\n%s\nafter:\n%s", before, got)
	}
	if got := user.Git("rev-parse", "main"); got != mainBefore {
		t.Error("the user's main branch moved")
	}
	if _, err := Git(w.Dir, "symbolic-ref", "-q", "HEAD"); err == nil {
		t.Error("the worktree has a branch checked out, want a detached HEAD")
	}
}

func TestWorktreeIsInTheCacheDirPerRepoAndBranch(t *testing.T) {
	user, _, cache := setup(t)
	w := open(t, user.Dir, cache)
	if filepath.Dir(filepath.Dir(w.Dir)) != cache || filepath.Base(w.Dir) != "main" {
		t.Errorf("Dir %s, want %s/<repo-hash>/main", w.Dir, cache)
	}
	if w.Repo != w.Dir {
		t.Errorf("Repo %s, want Dir %s", w.Repo, w.Dir)
	}
}

func TestPullGetsNewCommitsAndKeepsLocalOnesOnTop(t *testing.T) {
	user, bare, cache := setup(t)
	w := open(t, user.Dir, cache)
	commitInWorktree(t, w, "SPD-1.md", "moved locally\n")
	pushFromElsewhere(t, bare, "SPD-2.md", "pushed\n")

	if err := w.Pull(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(w.Dir, "tickets", "SPD-2.md")); got != "pushed\n" {
		t.Errorf("SPD-2.md is %q, want the pushed commit", got)
	}
	log := testrepo.Git(t, w.Dir, "log", "--format=%s")
	if want := "local: SPD-1.md\nfrom elsewhere: SPD-2.md\ninitial"; log != want {
		t.Errorf("log:\n%s\nwant:\n%s", log, want)
	}
}

func TestPullConflictLeavesTheWorktreeAsItWas(t *testing.T) {
	user, bare, cache := setup(t)
	w := open(t, user.Dir, cache)
	commitInWorktree(t, w, "SPD-1.md", "moved locally\n")
	head := testrepo.Git(t, w.Dir, "rev-parse", "HEAD")
	pushFromElsewhere(t, bare, "SPD-1.md", "moved elsewhere\n")

	if err := w.Pull(); !errors.Is(err, ErrConflict) {
		t.Fatalf("err %v, want ErrConflict", err)
	}
	if w.rebasing() {
		t.Error("a rebase is still in progress")
	}
	if got := testrepo.Git(t, w.Dir, "rev-parse", "HEAD"); got != head {
		t.Errorf("HEAD moved to %s, want %s", got, head)
	}
	if got := testrepo.Git(t, w.Dir, "status", "--porcelain"); got != "" {
		t.Errorf("worktree isn't clean:\n%s", got)
	}
}

func TestOpenReusesTheWorktreeAndPulls(t *testing.T) {
	user, bare, cache := setup(t)
	first := open(t, user.Dir, cache)
	commitInWorktree(t, first, "SPD-1.md", "moved locally\n")
	pushFromElsewhere(t, bare, "SPD-2.md", "pushed\n")

	second := open(t, user.Dir, cache)
	if second.Dir != first.Dir {
		t.Errorf("second Open made %s, want %s", second.Dir, first.Dir)
	}
	if got := read(t, filepath.Join(second.Dir, "tickets", "SPD-1.md")); got != "moved locally\n" {
		t.Error("the local commit was lost")
	}
	if _, err := os.Stat(filepath.Join(second.Dir, "tickets", "SPD-2.md")); err != nil {
		t.Error("the second Open didn't pull")
	}
}

func TestOpenRecoversFromAStoppedMove(t *testing.T) {
	user, _, cache := setup(t)
	w := open(t, user.Dir, cache)
	if err := os.WriteFile(filepath.Join(w.Dir, "tickets", "SPD-1.md"), []byte("half done\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	w = open(t, user.Dir, cache)
	if got := testrepo.Git(t, w.Dir, "status", "--porcelain"); got != "" {
		t.Errorf("worktree isn't clean:\n%s", got)
	}
}

func TestOpenRecreatesADeletedWorktree(t *testing.T) {
	user, _, cache := setup(t)
	w := open(t, user.Dir, cache)
	if err := os.RemoveAll(w.Dir); err != nil {
		t.Fatal(err)
	}

	w = open(t, user.Dir, cache)
	if _, err := os.Stat(filepath.Join(w.Dir, "tickets", "SPD-1.md")); err != nil {
		t.Errorf("worktree wasn't recreated: %v", err)
	}
}

func TestOpenReplacesAFolderThatIsNotItsWorktree(t *testing.T) {
	user, _, cache := setup(t)
	w := open(t, user.Dir, cache)
	if err := os.RemoveAll(w.Dir); err != nil {
		t.Fatal(err)
	}
	user.Git("worktree", "prune")
	if err := os.MkdirAll(w.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.Dir, "leftover"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	w = open(t, user.Dir, cache)
	if _, err := os.Stat(filepath.Join(w.Dir, "tickets", "SPD-1.md")); err != nil {
		t.Errorf("worktree wasn't made: %v", err)
	}
}

func TestTicketsRepoBelowTheGitRoot(t *testing.T) {
	testrepo.IsolateGit(t)
	root := testrepo.New(t)
	root.WriteFile("board/tickets/SPD-1.md", "---\nid: SPD-1\n---\n")
	root.InitGit()
	root.WithRemote()

	w := open(t, filepath.Join(root.Dir, "board"), t.TempDir())
	if want := filepath.Join(w.Dir, "board"); w.Repo != want {
		t.Errorf("Repo %s, want %s", w.Repo, want)
	}
	if _, err := os.Stat(filepath.Join(w.Repo, "tickets", "SPD-1.md")); err != nil {
		t.Error(err)
	}
}

func TestOpenErrors(t *testing.T) {
	user, _, cache := setup(t)
	plain := t.TempDir()

	for _, tc := range []struct {
		name, repo, remote, branch, want string
	}{
		{"not a git repo", plain, "origin", "main", "not a git repository"},
		{"bad branch", user.Dir, "origin", "a..b", `branch "a..b" isn't a valid name`},
		{"branch like a flag", user.Dir, "origin", "-x", `branch "-x" isn't a valid name`},
		{"empty branch", user.Dir, "origin", "", `branch "" isn't a valid name`},
		{"remote like a flag", user.Dir, "--upload-pack=x", "main", "isn't a valid name"},
		{"unknown remote", user.Dir, "upstream", "main", "upstream"},
		{"branch not on the remote", user.Dir, "origin", "nope", "nope"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Open(tc.repo, tc.remote, tc.branch, cache)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestCommitAndPush(t *testing.T) {
	user, bare, cache := setup(t)
	w := open(t, user.Dir, cache)
	user.WriteFile("other.txt", "not part of the commit\n")
	path := filepath.Join(w.Repo, "tickets", "SPD-1.md")
	if err := os.WriteFile(path, []byte("moved\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.Dir, "stray.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := w.Commit(path, "SPD-1: status todo → done"); err != nil {
		t.Fatal(err)
	}
	hash, err := w.Head()
	if err != nil {
		t.Fatal(err)
	}
	if got := testrepo.Git(t, w.Dir, "show", "--name-only", "--format=%s", hash); got != "SPD-1: status todo → done\n\ntickets/SPD-1.md" {
		t.Errorf("commit:\n%s", got)
	}
	if err := w.Push(); err != nil {
		t.Fatal(err)
	}
	if got := testrepo.Git(t, bare, "rev-parse", "main"); got != hash {
		t.Errorf("remote main %s, want %s", got, hash)
	}
}

func TestPushIsRejectedWhenTheRemoteMovedOn(t *testing.T) {
	user, bare, cache := setup(t)
	w := open(t, user.Dir, cache)
	commitInWorktree(t, w, "SPD-1.md", "moved\n")
	pushFromElsewhere(t, bare, "SPD-2.md", "new\n")

	if err := w.Push(); err == nil {
		t.Fatal("Push succeeded, want it rejected")
	}
	if err := w.Pull(); err != nil {
		t.Fatal(err)
	}
	if err := w.Push(); err != nil {
		t.Fatalf("Push after Pull: %v", err)
	}
}

func TestRemoteWithARelativePath(t *testing.T) {
	user, bare, cache := setup(t)
	rel, err := filepath.Rel(user.Dir, bare)
	if err != nil {
		t.Fatal(err)
	}
	user.Git("remote", "set-url", "origin", rel)
	w := open(t, user.Dir, cache)
	pushFromElsewhere(t, bare, "SPD-2.md", "new\n")

	if err := w.Pull(); err != nil {
		t.Fatal(err)
	}
	commitInWorktree(t, w, "SPD-1.md", "moved\n")
	if err := w.Push(); err != nil {
		t.Fatal(err)
	}
	if got := testrepo.Git(t, bare, "log", "-1", "--format=%s", "main"); got != "local: SPD-1.md" {
		t.Errorf("remote main is at %q", got)
	}
}

func TestHungRemoteTimesOut(t *testing.T) {
	user, _, cache := setup(t)
	w := open(t, user.Dir, cache)
	// The ext transport runs a command as the remote: one that never answers.
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "protocol.ext.allow")
	t.Setenv("GIT_CONFIG_VALUE_0", "always")
	user.Git("remote", "set-url", "origin", "ext::sleep 30")
	old := Timeout
	Timeout = 500 * time.Millisecond
	t.Cleanup(func() { Timeout = old })

	began := time.Now()
	err := w.Pull()
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Errorf("err %v, want a timeout", err)
	}
	if d := time.Since(began); d > 10*time.Second {
		t.Errorf("Pull took %s", d)
	}
}

func TestAsideRefsAreNewestFirstWithTheirCommitsOldestFirst(t *testing.T) {
	user, _, cache := setup(t)
	w := open(t, user.Dir, cache)
	if refs, err := w.AsideRefs(); err != nil || len(refs) != 0 {
		t.Fatalf("AsideRefs = %v, %v; want none", refs, err)
	}
	commitInWorktree(t, w, "SPD-1.md", "one\n")
	commitInWorktree(t, w, "SPD-2.md", "two\n")
	want := strings.Split(testrepo.Git(t, w.Dir, "log", "--reverse", "--format=%s", "origin/main..HEAD"), "\n")
	head := testrepo.Git(t, w.Dir, "rev-parse", "HEAD")
	older, newer := "refs/sprintdown/unpushed/20260101T000000Z-aaa", "refs/sprintdown/unpushed/20260102T000000Z-bbb"
	user.Git("update-ref", older, head)
	user.Git("update-ref", newer, head)

	refs, err := w.AsideRefs()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(refs, []AsideRef{{newer, head}, {older, head}}) {
		t.Errorf("AsideRefs = %v", refs)
	}
	got, err := w.AsideCommits(newer)
	if err != nil || !reflect.DeepEqual(got, want) || len(got) != 2 {
		t.Errorf("AsideCommits = %q, %v; want %q", got, err, want)
	}
}

func TestSetAsideKeepsTheCommitsAndResetsToTheRemote(t *testing.T) {
	user, bare, cache := setup(t)
	w := open(t, user.Dir, cache)
	commitInWorktree(t, w, "SPD-1.md", "moved locally\n")
	local := testrepo.Git(t, w.Dir, "rev-parse", "HEAD")
	pushFromElsewhere(t, bare, "SPD-1.md", "moved elsewhere\n")
	if err := w.Pull(); !errors.Is(err, ErrConflict) {
		t.Fatalf("err %v, want ErrConflict", err)
	}
	if n, err := w.Unpushed(); err != nil || n != 1 {
		t.Errorf("Unpushed %d, %v; want 1", n, err)
	}

	ref, err := w.SetAside()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ref, "refs/sprintdown/unpushed/") || user.Git("rev-parse", ref) != local {
		t.Errorf("ref %s doesn't keep %s", ref, local)
	}
	if got := read(t, filepath.Join(w.Dir, "tickets", "SPD-1.md")); got != "moved elsewhere\n" {
		t.Errorf("worktree has %q, want the remote's version", got)
	}
	if n, _ := w.Unpushed(); n != 0 {
		t.Errorf("Unpushed %d after SetAside, want 0", n)
	}
	if err := w.Pull(); err != nil {
		t.Errorf("Pull after SetAside: %v", err)
	}
}

func TestOpenSetsAsideCommitsThatNoLongerApply(t *testing.T) {
	user, bare, cache := setup(t)
	w := open(t, user.Dir, cache)
	commitInWorktree(t, w, "SPD-1.md", "moved locally\n")
	local := testrepo.Git(t, w.Dir, "rev-parse", "HEAD")
	pushFromElsewhere(t, bare, "SPD-1.md", "moved elsewhere\n")

	w = open(t, user.Dir, cache)
	if w.Aside == "" || user.Git("rev-parse", w.Aside) != local {
		t.Errorf("Aside %q, want a ref to %s", w.Aside, local)
	}
	if got := read(t, filepath.Join(w.Dir, "tickets", "SPD-1.md")); got != "moved elsewhere\n" {
		t.Errorf("worktree has %q, want the remote's version", got)
	}
}

func TestCloneChanges(t *testing.T) {
	testrepo.IsolateGit(t)
	root := testrepo.New(t)
	root.WriteFile("board/tickets/SPD-1.md", "---\nid: SPD-1\n---\n")
	root.WriteFile("board/tickets/SPD-2.md", "---\nid: SPD-2\n---\n")
	root.WriteFile("board/tickets/SPD-3.md", "---\nid: SPD-3\n---\n")
	root.InitGit()
	bare := root.WithRemote()
	w := open(t, filepath.Join(root.Dir, "board"), t.TempDir())

	changes := func() []CloneChange {
		t.Helper()
		c, err := w.CloneState()
		if err != nil {
			t.Fatal(err)
		}
		if c.Branch != "main" || c.Head == "" || c.Tracking == "" {
			t.Errorf("clone %+v, want on main", c)
		}
		got, err := w.CloneChanges(c, "tickets")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := changes(); len(got) != 0 {
		t.Errorf("a clean clone has changes %+v", got)
	}

	// A commit not pushed, an edit that isn't committed, a new file, and a
	// change outside the tickets dir, which doesn't count.
	root.WriteFile("board/tickets/SPD-1.md", "---\nid: SPD-1\nstatus: done\n---\n")
	root.Git("commit", "-qam", "SPD-1 done")
	root.WriteFile("board/tickets/SPD-2.md", "---\nid: SPD-2\nstatus: done\n---\n")
	root.WriteFile("board/tickets/SPD-4.md", "---\nid: SPD-4\n---\n")
	root.WriteFile("README.md", "outside\n")
	// A push from elsewhere the clone hasn't pulled doesn't count either.
	testrepo.PushFrom(t, bare, "board/tickets/SPD-3.md", "---\nid: SPD-3\nstatus: done\n---\n", "SPD-3 done")
	if err := w.Fetch(); err != nil {
		t.Fatal(err)
	}
	// SPD-5 is committed, then edited again.
	root.WriteFile("board/tickets/SPD-5.md", "---\nid: SPD-5\n---\n")
	root.Git("add", "board/tickets/SPD-5.md")
	root.Git("commit", "-qm", "SPD-5")
	root.WriteFile("board/tickets/SPD-5.md", "---\nid: SPD-5\nstatus: done\n---\n")
	want := []CloneChange{
		{Path: "tickets/SPD-1.md", Committed: true},
		{Path: "tickets/SPD-2.md", Edited: true},
		{Path: "tickets/SPD-5.md", Committed: true, Edited: true},
		{Path: "tickets/SPD-4.md", New: true},
	}
	if got := changes(); !reflect.DeepEqual(got, want) {
		t.Errorf("changes %+v, want %+v", got, want)
	}

	root.Git("checkout", "-q", "--detach")
	if c, err := w.CloneState(); err != nil || c.Branch != "" {
		t.Errorf("detached: %+v, %v; want no branch", c, err)
	}
}
