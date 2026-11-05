package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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

// pushFromElsewhere commits content to tickets/<name> in a second clone of
// bare and pushes it to main.
func pushFromElsewhere(t *testing.T, bare, name, content string) {
	t.Helper()
	other := t.TempDir()
	testrepo.Git(t, other, "clone", "-q", bare, ".")
	if err := os.WriteFile(filepath.Join(other, "tickets", name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	testrepo.Git(t, other, "add", "-A")
	testrepo.Git(t, other, "commit", "-q", "-m", "from elsewhere: "+name)
	testrepo.Git(t, other, "push", "-q", "origin", "main")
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
	if _, err := git(w.Dir, "symbolic-ref", "-q", "HEAD"); err == nil {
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

	if err := w.Pull(); err == nil {
		t.Fatal("Pull succeeded, want a conflict")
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
