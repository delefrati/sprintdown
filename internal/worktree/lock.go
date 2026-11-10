package worktree

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Lock is held by the serve that uses a worktree. Two serves on one worktree
// would run into each other's moves. It's a lock from the operating system, so
// it goes away by itself when its serve stops, even if it's killed.
type Lock struct {
	f *os.File
}

// HeldError says another serve holds a worktree's lock.
type HeldError struct {
	Branch string
	// Port is the other serve's, 0 when it hasn't written it yet.
	Port int
}

func (e *HeldError) Error() string {
	where := "another sprintdown serve"
	if e.Port != 0 {
		where = fmt.Sprintf("the sprintdown serve on port %d", e.Port)
	}
	return where + " is using this repo's branch " + e.Branch + ". Two on one branch would run into each other's moves, so use that one, or stop it"
}

// TakeLock takes the lock on the worktree Open would open, and writes port, repo
// and this process's ID in it for others to read. When another serve has it, the
// error is a *HeldError.
func TakeLock(repo, remote, branch, cacheDir string, port int) (*Lock, error) {
	w, _, err := locate(repo, remote, branch, cacheDir)
	if err != nil {
		return nil, err
	}
	// Next to the worktree, not in it, so it's no part of what git sees and it
	// outlives a worktree that's made again.
	path := w.Dir + ".lock"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("worktree: %w", err)
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("worktree: %w", err)
	}
	held, err := lockFile(f)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("worktree: can't lock %s: %w", path, err)
	}
	if held {
		f.Close()
		return nil, &HeldError{Branch: branch, Port: readLock(path, branch).Port}
	}
	if err := f.Truncate(0); err == nil {
		_, err = f.WriteAt([]byte(strconv.Itoa(port)+"\n"+repo+"\n"+strconv.Itoa(os.Getpid())+"\n"), 0)
		if err == nil {
			return &Lock{f}, nil
		}
	}
	f.Close()
	return nil, fmt.Errorf("worktree: can't write %s", path)
}

// Holder is the serve that holds a worktree's lock, as its lock file says.
type Holder struct {
	// Port is 0 when the serve hasn't written it yet.
	Port int
	// Repo is the repo it shows, "" from an older serve.
	Repo string
	// PID is its process's ID, 0 from an older serve. While the lock is held,
	// that process is alive, so the ID can't be another program's.
	PID int
	// Branch is the branch of its worktree.
	Branch string
	// Started is when its lock was written, which is when it started.
	Started time.Time
	path    string
}

// StillHeld says whether the lock is held still, by the same serve.
func (h Holder) StillHeld() bool {
	now, ok := holderAt(h.path, h.Branch)
	return ok && now.PID == h.PID && now.Port == h.Port
}

// HeldPort is the port of the serve that holds the lock on the worktree Open
// would open. It's 0 when no serve holds it, or that one hasn't written its port
// yet.
func HeldPort(repo, remote, branch, cacheDir string) int {
	port, _ := HeldFor(repo, remote, branch, cacheDir)
	return port
}

// HeldFor is HeldPort, and says whether the serve holding the lock is showing
// repo. Two projects in one git repo on one branch share a lock. A lock with no
// repo in it, from an older serve, counts as showing it.
func HeldFor(repo, remote, branch, cacheDir string) (port int, sameRepo bool) {
	h, ok := HolderOf(repo, remote, branch, cacheDir)
	if !ok {
		return 0, false
	}
	return h.Port, h.Shows(repo)
}

// Shows says whether the holder is showing repo. A lock with no repo in it, from
// an older serve, counts as showing it.
func (h Holder) Shows(repo string) bool {
	return h.Repo == "" || RealPath(h.Repo) == RealPath(repo)
}

// HolderOf is the serve that holds the lock on the worktree Open would open,
// whichever repo it shows. ok is false when no serve holds it.
func HolderOf(repo, remote, branch, cacheDir string) (h Holder, ok bool) {
	w, _, err := locate(repo, remote, branch, cacheDir)
	if err != nil {
		return Holder{}, false
	}
	return holderAt(w.Dir+".lock", branch)
}

// Holders is every serve that holds a worktree's lock in cacheDir, whatever
// project it shows, by repo and then branch. A cacheDir that doesn't exist yet
// has none; one that can't be read is an error.
func Holders(cacheDir string) ([]Holder, error) {
	if _, err := os.ReadDir(cacheDir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("worktree: can't read the cache folder: %w", err)
	}
	paths, _ := filepath.Glob(filepath.Join(cacheDir, "*", "*.lock"))
	var hs []Holder
	for _, path := range paths {
		branch, err := url.PathUnescape(strings.TrimSuffix(filepath.Base(path), ".lock"))
		if err != nil {
			continue
		}
		if h, ok := holderAt(path, branch); ok {
			hs = append(hs, h)
		}
	}
	sort.Slice(hs, func(i, j int) bool {
		if hs[i].Repo != hs[j].Repo {
			return hs[i].Repo < hs[j].Repo
		}
		return hs[i].Branch < hs[j].Branch
	})
	return hs, nil
}

// holderAt is the serve that holds the lock file at path, for branch.
func holderAt(path, branch string) (h Holder, ok bool) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return Holder{}, false
	}
	// When no serve holds it, this takes it for a moment and closing lets go.
	defer f.Close()
	if held, err := lockFile(f); err != nil || !held {
		return Holder{}, false
	}
	return readLock(path, branch), true
}

// readLock is what's written in the lock file at path, one line each: the port,
// the repo and the process ID. An older serve wrote no ID, and one older still
// no repo.
func readLock(path, branch string) Holder {
	data, _ := os.ReadFile(path)
	lines := strings.Split(string(data), "\n")
	field := func(i int) string {
		if i < len(lines) {
			return strings.TrimSpace(lines[i])
		}
		return ""
	}
	port, _ := strconv.Atoi(field(0))
	pid, _ := strconv.Atoi(field(2))
	h := Holder{Port: port, Repo: field(1), PID: pid, Branch: branch, path: path}
	if info, err := os.Stat(path); err == nil {
		h.Started = info.ModTime()
	}
	return h
}

// RealPath is path with its symlinks followed, or path when it can't be.
func RealPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

// LogFile is where serve --background writes its output: next to the lock, one
// for each project and branch. A folder that's no git repo has neither lock nor
// worktree, so it gets one of its own.
func LogFile(repo, remote, branch, cacheDir string) string {
	w, _, err := locate(repo, remote, branch, cacheDir)
	if err != nil {
		sum := sha256.Sum256([]byte(RealPath(repo)))
		return filepath.Join(cacheDir, hex.EncodeToString(sum[:8])+".log")
	}
	name := w.Dir
	if w.prefix != "" {
		name += "." + url.PathEscape(strings.TrimSuffix(w.prefix, "/"))
	}
	return name + ".log"
}

// Release lets go of the lock.
func (l *Lock) Release() {
	l.f.Close()
}
