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
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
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

	// Aside is set when Open found commits from an earlier run that no
	// longer apply on the remote's branch, and set them aside: it's the ref
	// that keeps them (see SetAside).
	Aside string

	// prefix is where the tickets repo is in its git repo, such as board/,
	// or "" at its top.
	prefix string
	// clone is the user's clone. Fetches and pushes run there, so git reads
	// the remote as the user set it up, even as a relative path. The worktree
	// shares its objects and refs, so it sees what they fetch.
	clone string
	// ssh is git's arguments that make fetches and pushes share one SSH
	// connection, or none (see sharedSSH).
	ssh []string

	// fetching is the fetch in flight, if any (see Fetch).
	fetchMu  sync.Mutex
	fetching *fetchCall
}

type fetchCall struct {
	done chan struct{}
	err  error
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
		err := w.Pull()
		if errors.Is(err, ErrConflict) {
			w.Aside, err = w.SetAside()
		}
		if err != nil {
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
	if err := w.fetch(); err != nil {
		return nil, err
	}
	// -f: the cache folder may have been deleted while git still lists the
	// worktree. git then refuses to add it again without -f.
	if _, err := Git(repo, "worktree", "add", "-q", "-f", "--detach", w.Dir, w.tracking()); err != nil {
		return nil, err
	}
	return w, nil
}

// Mirror is where the file at path in the user's clone is in this worktree. ok
// is false when path isn't in the clone's git repo.
func (w *Worktree) Mirror(path string) (mirror string, ok bool) {
	top, err := gitPath(w.clone, "--show-toplevel")
	if err != nil {
		return "", false
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(top, filepath.Join(dir, filepath.Base(path)))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.Join(w.Dir, rel), true
}

// ErrConflict is returned by Pull when commits made here don't apply on top
// of the remote's branch.
var ErrConflict = errors.New("the commits not pushed yet conflict with the remote")

// Pull brings the worktree up to date, like git pull --rebase: it fetches the
// branch and rebases the worktree onto it (see Fetch and Rebase).
func (w *Worktree) Pull() error {
	if err := w.Fetch(); err != nil {
		return err
	}
	return w.Rebase()
}

// Fetch updates the remote-tracking ref of the branch, from the user's clone.
// It changes nothing in the worktree, so it needs no lock against moves. When
// a fetch is already running, such as a background pull's when a move starts,
// it waits for that one and returns its result instead of starting another:
// a second fetch of the same ref could fail on the first one's ref lock.
func (w *Worktree) Fetch() error {
	w.fetchMu.Lock()
	if c := w.fetching; c != nil {
		w.fetchMu.Unlock()
		<-c.done
		return c.err
	}
	c := &fetchCall{done: make(chan struct{})}
	w.fetching = c
	w.fetchMu.Unlock()

	c.err = w.fetch()
	w.fetchMu.Lock()
	w.fetching = nil
	w.fetchMu.Unlock()
	close(c.done)
	return c.err
}

// Rebase rebases the worktree onto the remote's branch as last fetched.
// Commits made here that aren't on the remote yet are replayed on top. If
// they don't apply, the rebase is aborted, the worktree is left as it was and
// Rebase returns ErrConflict.
func (w *Worktree) Rebase() error {
	if _, err := Git(w.Dir, "rebase", "-q", w.tracking()); err != nil {
		if w.rebasing() {
			_, _ = Git(w.Dir, "rebase", "--abort")
		}
		return fmt.Errorf("%w: %v", ErrConflict, err)
	}
	return nil
}

// SetAside keeps the commits not pushed yet under a ref of their own,
// refs/sprintdown/unpushed/<time>-<hash>, and resets the worktree to the
// remote's branch, so they no longer block pulls. It returns the ref.
func (w *Worktree) SetAside() (string, error) {
	head, err := w.Head()
	if err != nil {
		return "", err
	}
	ref := "refs/sprintdown/unpushed/" + time.Now().UTC().Format("20060102T150405Z") + "-" + head[:min(7, len(head))]
	if _, err := Git(w.Dir, "update-ref", ref, head); err != nil {
		return "", err
	}
	if _, err := Git(w.Dir, "reset", "-q", "--hard", w.tracking()); err != nil {
		return "", err
	}
	return ref, nil
}

// AsideRef is a ref that keeps commits set aside (see SetAside).
type AsideRef struct {
	Name   string
	Commit string
}

// AsideRefs lists the refs that keep commits set aside, newest first, as
// their names start with the time. It runs no command that takes git's locks.
func (w *Worktree) AsideRefs() ([]AsideRef, error) {
	out, err := Git(w.clone, "--no-optional-locks", "for-each-ref", "--sort=-refname", "--format=%(refname) %(objectname)", "refs/sprintdown/unpushed")
	if err != nil {
		return nil, err
	}
	var refs []AsideRef
	for line := range strings.Lines(out) {
		if name, commit, ok := strings.Cut(strings.TrimSpace(line), " "); ok {
			refs = append(refs, AsideRef{Name: name, Commit: commit})
		}
	}
	return refs, nil
}

// AsideCommits returns the subjects of the commits ref keeps that the
// remote's branch, as last fetched, doesn't have, oldest first.
func (w *Worktree) AsideCommits(ref string) ([]string, error) {
	out, err := Git(w.clone, "--no-optional-locks", "log", "--reverse", "--format=%s", w.tracking()+".."+ref)
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

// Unpushed returns how many commits the worktree has that the remote's
// branch, as last fetched, doesn't.
func (w *Worktree) Unpushed() (int, error) {
	out, err := Git(w.Dir, "rev-list", "--count", w.tracking()+"..HEAD")
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(out)
}

// Commit commits the file at path, an absolute path inside the worktree,
// with msg, as the user's own git identity. Only that file goes in the commit.
func (w *Worktree) Commit(path, msg string) error {
	return w.CommitFiles([]string{path}, msg)
}

// CommitFiles commits paths, and nothing else, in one commit.
func (w *Worktree) CommitFiles(paths []string, msg string) error {
	_, err := Git(w.Dir, append([]string{"commit", "-q", "-m", msg, "--"}, paths...)...)
	return err
}

// CommitNew commits paths, which may be files git doesn't track yet, and nothing
// else, in one commit. When the commit fails, they're unstaged again.
func (w *Worktree) CommitNew(paths []string, msg string) error {
	if _, err := Git(w.Dir, append([]string{"add", "--"}, paths...)...); err != nil {
		return err
	}
	if err := w.CommitFiles(paths, msg); err != nil {
		_, _ = Git(w.Dir, append([]string{"reset", "-q", "--"}, paths...)...)
		return err
	}
	return nil
}

// RemoteHas says whether the remote's branch, as last fetched, has the file
// at path in the worktree.
func (w *Worktree) RemoteHas(path string) bool {
	rel, err := filepath.Rel(w.Dir, path)
	if err != nil {
		return false
	}
	_, err = Git(w.Dir, "cat-file", "-e", w.tracking()+":"+filepath.ToSlash(rel))
	return err == nil
}

// DropHead throws away the worktree's last commit, such as a new ticket
// whose ID the remote took meanwhile. The commits before it stay.
func (w *Worktree) DropHead() error {
	_, err := Git(w.Dir, "reset", "-q", "--hard", "HEAD~1")
	return err
}

// Head returns the hash of the worktree's HEAD.
func (w *Worktree) Head() (string, error) {
	return Git(w.Dir, "rev-parse", "HEAD")
}

// Push pushes the worktree's HEAD to the branch on the remote.
func (w *Worktree) Push() error {
	head, err := w.Head()
	if err != nil {
		return err
	}
	return w.PushClone(head)
}

// Tracking returns the commit the remote-tracking ref of the branch is at.
// A push or a fetch from the user's clone moves it at once, and reading it
// needs no network.
func (w *Worktree) Tracking() (string, error) {
	return Git(w.Dir, "rev-parse", "-q", "--verify", w.tracking())
}

// tracking is the remote-tracking ref of the branch, which fetch updates.
func (w *Worktree) tracking() string {
	return "refs/remotes/" + w.Remote + "/" + w.Branch
}

// CloneDir is the user's tickets repo, in their own clone.
func (w *Worktree) CloneDir() string {
	return w.clone
}

// Clone is where the user's clone is, against the remote's branch.
type Clone struct {
	Head     string // the clone's HEAD commit
	Tracking string // the commit of the remote-tracking ref of the branch
	// Branch is the branch the clone has checked out, "" when its HEAD is
	// detached.
	Branch string
	// InProgress is "merge" or "rebase" when the clone is in the middle of
	// one, else "".
	InProgress string
}

// CloneState reads where the user's clone is, in one git command and with no
// network.
func (w *Worktree) CloneState() (Clone, error) {
	out, err := Git(w.clone, "rev-parse", "HEAD", w.tracking(), "--symbolic-full-name", "HEAD", "--path-format=absolute",
		"--git-path", "MERGE_HEAD", "--git-path", "rebase-merge", "--git-path", "rebase-apply")
	if err != nil {
		return Clone{}, err
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 6 {
		return Clone{}, fmt.Errorf("worktree: unexpected git rev-parse output in %s: %q", w.clone, out)
	}
	branch, _ := strings.CutPrefix(lines[2], "refs/heads/")
	if branch == "HEAD" {
		branch = ""
	}
	c := Clone{Head: lines[0], Tracking: lines[1], Branch: branch}
	switch {
	case exists(lines[4]) || exists(lines[5]):
		c.InProgress = "rebase"
	case exists(lines[3]):
		c.InProgress = "merge"
	}
	return c, nil
}

// exists says whether there's a file or folder at path.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// CloneChanges returns the files in dir, a folder of the user's tickets repo,
// that the user's clone changed against the remote's branch: changed in its
// working tree, staged or not, changed in commits not pushed yet, or new and
// not ignored. It compares with where the clone forked from the remote's
// branch, so changes on the remote the clone hasn't pulled aren't in it.
// Paths are relative to the tickets repo, with forward slashes. It reads only
// local files and runs no command that takes git's locks.
//
// Each file says how the clone has its change: in commits not pushed yet,
// edited and not committed (staged or not), or new and not tracked. A file
// can be both committed and edited.
func (w *Worktree) CloneChanges(c Clone, dir string) ([]CloneChange, error) {
	base, err := Git(w.clone, "merge-base", c.Head, c.Tracking)
	if err != nil {
		return nil, err
	}
	diff := func(args ...string) ([]string, error) {
		out, err := Git(w.clone, append([]string{"--no-optional-locks", "diff", "--name-only", "--no-renames", "-z", "--relative"}, append(args, "--", dir)...)...)
		return names(out), err
	}
	changed, err := diff(base) // since the fork, as the working tree has it
	if err != nil {
		return nil, err
	}
	committed, err := diff(base, c.Head)
	if err != nil {
		return nil, err
	}
	edited, err := diff(c.Head)
	if err != nil {
		return nil, err
	}
	added, err := Git(w.clone, "--no-optional-locks", "ls-files", "--others", "--exclude-standard", "-z", "--", dir)
	if err != nil {
		return nil, err
	}
	var out []CloneChange
	for _, p := range changed {
		out = append(out, CloneChange{Path: p, Committed: slices.Contains(committed, p), Edited: slices.Contains(edited, p)})
	}
	for _, p := range names(added) {
		out = append(out, CloneChange{Path: p, New: true})
	}
	return out, nil
}

// CloneCounts says how far the clone is from the remote's branch as last
// fetched: the commits it hasn't pulled yet, and the ones it hasn't pushed.
func (w *Worktree) CloneCounts(c Clone) (in, out int, err error) {
	counts, err := Git(w.clone, "--no-optional-locks", "rev-list", "--left-right", "--count", c.Tracking+"..."+c.Head)
	if err != nil {
		return 0, 0, err
	}
	if _, err := fmt.Sscan(counts, &in, &out); err != nil {
		return 0, 0, fmt.Errorf("worktree: unexpected git rev-list output in %s: %q", w.clone, counts)
	}
	return in, out, nil
}

// UnpushedFiles returns the files that the clone's commits not pushed yet
// change, in any of them (see commitFiles).
func (w *Worktree) UnpushedFiles(c Clone) ([]string, error) {
	return w.commitFiles(c.Tracking + ".." + c.Head)
}

// UnpulledFiles returns the files that the commits the clone hasn't pulled yet
// change, in any of them (see commitFiles).
func (w *Worktree) UnpulledFiles(c Clone) ([]string, error) {
	return w.commitFiles(c.Head + ".." + c.Tracking)
}

// commitFiles returns the files that the commits in a range change, relative
// to the tickets repo, with forward slashes. A file outside the tickets repo
// starts with ../.
func (w *Worktree) commitFiles(commits string) ([]string, error) {
	out, err := Git(w.clone, "--no-optional-locks", "log", "--format=", "--name-only", "--no-renames", "-z", commits)
	if err != nil {
		return nil, err
	}
	return w.fromTop(names(strings.ReplaceAll(out, "\n", "\x00"))), nil
}

// fromTop turns files named from the top of the git repo into sorted files
// relative to the tickets repo. A file outside the tickets repo starts with ../.
func (w *Worktree) fromTop(paths []string) []string {
	var files []string
	for _, p := range paths {
		rel, ok := strings.CutPrefix(p, w.prefix)
		if !ok {
			rel = "../" + p // outside the tickets repo
		}
		files = append(files, rel)
	}
	slices.Sort(files)
	return slices.Compact(files)
}

// InTheWayOfPull returns the files a pull would change that have uncommitted
// edits, staged or not, or that are new and not tracked. git refuses to pull over
// those. Paths are relative to the tickets repo, with forward slashes.
func (w *Worktree) InTheWayOfPull(c Clone) ([]string, error) {
	return w.inTheWay(c, false)
}

// InTheWayOfRebase returns what stops a rebase onto the remote's branch: every
// tracked file with uncommitted edits, staged or not, wherever it is in the
// clone, since git refuses to rebase over any, and the new files git doesn't
// track that the commits coming in would add. Paths are as InTheWayOfPull's.
func (w *Worktree) InTheWayOfRebase(c Clone) ([]string, error) {
	return w.inTheWay(c, true)
}

// inTheWay returns the files with uncommitted edits among those a pull would
// change, or wherever they are with anyEdit, and the new untracked files among
// those it would change.
func (w *Worktree) inTheWay(c Clone, anyEdit bool) ([]string, error) {
	pulling, err := w.UnpulledFiles(c)
	if err != nil || len(pulling) == 0 {
		return nil, err
	}
	// git runs args on the paths in among, or on the whole repo when among is
	// nil: then git diff covers the whole repo, not only the tickets repo it
	// runs in. Either way it names files from the top, as fromTop expects.
	git := func(among []string, args ...string) ([]string, error) {
		args = append([]string{"--no-optional-locks", "--literal-pathspecs"}, args...)
		if among != nil {
			args = append(append(args, "--"), among...)
		}
		out, err := Git(w.clone, args...)
		return names(out), err
	}
	editsAmong := pulling
	if anyEdit {
		editsAmong = nil
	}
	edited, err := git(editsAmong, "diff", "--name-only", "--no-renames", "-z", "HEAD")
	if err != nil {
		return nil, err
	}
	added, err := git(pulling, "ls-files", "--full-name", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	return w.fromTop(append(edited, added...)), nil
}

// PushClone pushes commit, from the user's clone, to the branch on the
// remote, with the user's own git: the worktree's HEAD for a move, or the
// clone's own commits for the Sync button. It moves no branch in the clone,
// and its working tree stays as it is.
func (w *Worktree) PushClone(commit string) error {
	_, err := w.remoteGit("push", "-q", w.Remote, commit+":refs/heads/"+w.Branch)
	return err
}

// FastForwardClone moves the user's clone up to the remote's branch as last
// fetched. It never stashes, whatever the user's git settings, so when
// uncommitted edits are in the way git refuses and nothing changes.
func (w *Worktree) FastForwardClone() error {
	_, err := Git(w.clone, "merge", "-q", "--ff-only", "--no-autostash", w.tracking())
	return err
}

// CloneStatus is git status of the whole clone, for telling whether anything in
// it changed. It runs no command that takes git's locks.
func (w *Worktree) CloneStatus() (string, error) {
	return Git(w.clone, "--no-optional-locks", "status", "--porcelain", "-z", "--untracked-files=normal")
}

// RebaseClone rebases the user's clone onto the remote's branch as last
// fetched, and returns its new HEAD. It never stashes, whatever the user's git
// settings, so git refuses when a tracked file has edits, and nothing changes.
// When a commit doesn't apply, it aborts, so the clone is back where it was,
// and conflicted names the files, relative to the tickets repo.
func (w *Worktree) RebaseClone() (head string, conflicted []string, err error) {
	if _, err = Git(w.clone, "rebase", "-q", "--no-autostash", w.tracking()); err == nil {
		head, err = Git(w.clone, "rev-parse", "HEAD")
		return head, nil, err
	}
	if !rebasingIn(w.clone) {
		return "", nil, err // refused, or a hook stopped it: nothing changed
	}
	out, _ := Git(w.clone, "--no-optional-locks", "diff", "--name-only", "--diff-filter=U", "-z", "--relative")
	if _, abortErr := Git(w.clone, "rebase", "--abort"); abortErr != nil {
		return "", nil, fmt.Errorf("the rebase stopped (%v), and can't be aborted: %w", err, abortErr)
	}
	return "", names(out), err
}

// CloneChange is a file the user's clone changed (see CloneChanges).
type CloneChange struct {
	Path      string
	Committed bool // in commits not pushed yet
	Edited    bool // in the working tree, staged or not, and not committed
	New       bool // a new file git doesn't track
}

// names splits git's -z output.
func names(out string) []string {
	var paths []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths
}

// fetch updates the remote-tracking ref of the branch, from the user's clone.
func (w *Worktree) fetch() error {
	_, err := w.remoteGit("fetch", "-q", "--no-write-fetch-head", w.Remote, "+refs/heads/"+w.Branch+":"+w.tracking())
	return err
}

// remoteGit runs a git command that talks to the remote, such as a fetch or a
// push, in the user's clone, sharing the SSH connection when it can.
func (w *Worktree) remoteGit(args ...string) (string, error) {
	return Git(w.clone, append(w.ssh[:len(w.ssh):len(w.ssh)], args...)...)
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
	if _, err := Git(repo, "check-ref-format", "refs/heads/"+branch); err != nil {
		return nil, "", fmt.Errorf("worktree: branch %q isn't a valid name", branch)
	}

	common, err = gitPath(repo, "--git-common-dir")
	if err != nil {
		return nil, "", err
	}
	prefix, err := Git(repo, "rev-parse", "--show-prefix")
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
		clone:  repo,
		prefix: prefix,
		ssh:    sharedSSH(repo, cacheDir),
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
		if _, err := Git(w.Dir, "rebase", "--abort"); err != nil {
			return err
		}
	}
	_, err := Git(w.Dir, "reset", "-q", "--hard")
	return err
}

// rebasing reports whether a rebase is in progress in the worktree.
func (w *Worktree) rebasing() bool {
	return rebasingIn(w.Dir)
}

// rebasingIn reports whether a rebase is in progress in the checkout at dir.
func rebasingIn(dir string) bool {
	for _, name := range []string{"rebase-merge", "rebase-apply"} {
		p, err := gitPath(dir, "--git-path", name)
		if err != nil {
			continue
		}
		if exists(p) {
			return true
		}
	}
	return false
}

// gitPath runs git rev-parse for a path and returns it absolute, with symlinks
// resolved, so paths can be compared.
func gitPath(dir string, args ...string) (string, error) {
	out, err := Git(dir, append([]string{"rev-parse", "--path-format=absolute"}, args...)...)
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

// Timeout bounds each git command, so a remote that hangs, or a password
// prompt nobody answers, fails the step instead of stalling every later move.
var Timeout = 2 * time.Minute

// Git runs the user's own git in dir and returns its trimmed output, with
// the time limit above. Other packages that read the repo, such as history,
// use it too.
func Git(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	// A child such as ssh can keep the output open after git is killed.
	cmd.WaitDelay = 5 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if ctx.Err() != nil {
			msg = fmt.Sprintf("timed out after %s. %s", Timeout, msg)
		}
		return "", fmt.Errorf("worktree: git %s in %s: %w: %s", strings.Join(args, " "), dir, err, msg)
	}
	return strings.TrimSpace(string(out)), nil
}
