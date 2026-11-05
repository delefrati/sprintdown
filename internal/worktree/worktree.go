// Package worktree keeps sprintdown's own git worktree of the tickets repo.
//
// The server pulls, edits, commits and pushes in a worktree in the cache
// directory, never in the user's checkout, so the user can be on any branch
// with uncommitted work.
//
// The worktree's HEAD is detached at the remote's copy of the branch instead of
// having the local branch checked out. git won't check out one branch in two
// worktrees, and the user's clone is often on it. A detached HEAD also means the
// user's own branches never move.
package worktree

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Worktree is sprintdown's worktree of one branch of a tickets repo.
type Worktree struct {
	// Dir is the root of the worktree.
	Dir string
	// Repo is where the tickets repo is inside the worktree. It is Dir unless
	// the tickets repo is a folder below the root of its git repo.
	Repo   string
	Remote string
	Branch string
}

// CacheDir is where worktrees go by default: sprintdown in the user's cache
// folder, e.g. ~/.cache/sprintdown on Linux.
func CacheDir() (string, error) {
	d, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("worktree: %w", err)
	}
	return filepath.Join(d, "sprintdown"), nil
}

// Open creates the worktree of remote's branch for the tickets repo at repo,
// or reuses the one an earlier run made, and brings it up to date. The
// worktree is at <cacheDir>/<repo-hash>/<branch>.
//
// The user's checkout is never changed. Open only fetches into the repo's
// remote-tracking ref for the branch and registers the worktree with git.
func Open(repo, remote, branch, cacheDir string) (*Worktree, error) {
	w, common, err := locate(repo, remote, branch, cacheDir)
	if err != nil {
		return nil, err
	}
	if w.belongsTo(common) {
		if err := w.recover(); err != nil {
			return nil, err
		}
		if err := w.Pull(); err != nil {
			return nil, err
		}
		return w, nil
	}

	// Anything else at Dir was left by a worktree git no longer knows, for
	// example after its entry was pruned. It's ours, and nothing in it is
	// reachable, so start over.
	if err := os.RemoveAll(w.Dir); err != nil {
		return nil, fmt.Errorf("worktree: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(w.Dir), 0o755); err != nil {
		return nil, fmt.Errorf("worktree: %w", err)
	}
	tracking := "refs/remotes/" + remote + "/" + branch
	if _, err := git(repo, "fetch", "-q", "--no-write-fetch-head", remote, "+refs/heads/"+branch+":"+tracking); err != nil {
		return nil, err
	}
	// -f: the cache folder may have been deleted while git still lists the
	// worktree. git then refuses to add it again without -f.
	if _, err := git(repo, "worktree", "add", "-q", "-f", "--detach", w.Dir, tracking); err != nil {
		return nil, err
	}
	return w, nil
}

// Pull brings the worktree up to date with git pull --rebase. Commits made
// here that aren't on the remote yet are replayed on top. If they don't apply,
// the rebase is aborted, the worktree is left as it was and Pull returns the
// error.
func (w *Worktree) Pull() error {
	if _, err := git(w.Dir, "pull", "-q", "--rebase", w.Remote, w.Branch); err != nil {
		if w.rebasing() {
			_, _ = git(w.Dir, "rebase", "--abort")
		}
		return err
	}
	return nil
}

// locate works out where the worktree for repo and branch goes, and returns
// it with the repo's absolute git common dir.
func locate(repo, remote, branch, cacheDir string) (w *Worktree, common string, err error) {
	if remote == "" || strings.HasPrefix(remote, "-") {
		return nil, "", fmt.Errorf("worktree: remote %q isn't a valid name", remote)
	}
	if strings.HasPrefix(branch, "-") {
		return nil, "", fmt.Errorf("worktree: branch %q isn't a valid name", branch)
	}
	if _, err := git(repo, "check-ref-format", "refs/heads/"+branch); err != nil {
		return nil, "", fmt.Errorf("worktree: branch %q isn't a valid name", branch)
	}

	common, err = gitPath(repo, "--git-common-dir")
	if err != nil {
		return nil, "", err
	}
	prefix, err := git(repo, "rev-parse", "--show-prefix")
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256([]byte(common))
	dir := filepath.Join(cacheDir, hex.EncodeToString(sum[:8]), url.PathEscape(branch))
	return &Worktree{
		Dir:    dir,
		Repo:   filepath.Join(dir, filepath.FromSlash(prefix)),
		Remote: remote,
		Branch: branch,
	}, common, nil
}

// belongsTo reports whether Dir is the root of a worktree of the repo whose
// git common dir is common.
func (w *Worktree) belongsTo(common string) bool {
	if _, err := os.Stat(w.Dir); err != nil {
		return false
	}
	got, err := gitPath(w.Dir, "--git-common-dir")
	if err != nil || got != common {
		return false
	}
	top, err := gitPath(w.Dir, "--show-toplevel")
	if err != nil {
		return false
	}
	dir, err := filepath.EvalSymlinks(w.Dir)
	return err == nil && top == dir
}

// recover undoes what a run that stopped mid-move may have left: a rebase in
// progress, or edits that weren't committed. Commits are kept.
func (w *Worktree) recover() error {
	if w.rebasing() {
		if _, err := git(w.Dir, "rebase", "--abort"); err != nil {
			return err
		}
	}
	_, err := git(w.Dir, "reset", "-q", "--hard")
	return err
}

// rebasing reports whether a rebase is in progress in the worktree.
func (w *Worktree) rebasing() bool {
	for _, name := range []string{"rebase-merge", "rebase-apply"} {
		p, err := gitPath(w.Dir, "--git-path", name)
		if err != nil {
			continue
		}
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

// gitPath runs git rev-parse for a path and returns it absolute, with symlinks
// resolved, so paths can be compared.
func gitPath(dir string, args ...string) (string, error) {
	out, err := git(dir, append([]string{"rev-parse", "--path-format=absolute"}, args...)...)
	if err != nil {
		return "", err
	}
	p, err := filepath.EvalSymlinks(out)
	if errors.Is(err, os.ErrNotExist) {
		return filepath.Clean(out), nil // e.g. a --git-path that doesn't exist yet
	}
	if err != nil {
		return "", fmt.Errorf("worktree: %w", err)
	}
	return p, nil
}

// git runs the user's own git in dir and returns its trimmed output.
func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		return "", fmt.Errorf("worktree: git %s in %s: %w: %s", strings.Join(args, " "), dir, err, msg)
	}
	return strings.TrimSpace(string(out)), nil
}
