package worktree

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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

// TakeLock takes the lock on the worktree Open would open, and writes port and
// repo in it for others to read. When another serve has it, the error is a
// *HeldError.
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
		other, _ := readLock(path)
		return nil, &HeldError{Branch: branch, Port: other}
	}
	if err := f.Truncate(0); err == nil {
		_, err = f.WriteAt([]byte(strconv.Itoa(port)+"\n"+repo+"\n"), 0)
		if err == nil {
			return &Lock{f}, nil
		}
	}
	f.Close()
	return nil, fmt.Errorf("worktree: can't write %s", path)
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
	w, _, err := locate(repo, remote, branch, cacheDir)
	if err != nil {
		return 0, false
	}
	path := w.Dir + ".lock"
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return 0, false
	}
	// When no serve holds it, this takes it for a moment and closing lets go.
	defer f.Close()
	if held, err := lockFile(f); err != nil || !held {
		return 0, false
	}
	port, holder := readLock(path)
	return port, holder == "" || RealPath(holder) == RealPath(repo)
}

// readLock is what's written in the lock file at path: the port, 0 if there's
// none, and the repo.
func readLock(path string) (port int, repo string) {
	data, _ := os.ReadFile(path)
	first, rest, _ := strings.Cut(string(data), "\n")
	port, _ = strconv.Atoi(strings.TrimSpace(first))
	return port, strings.TrimSpace(rest)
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
