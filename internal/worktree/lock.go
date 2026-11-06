package worktree

import (
	"fmt"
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

// TakeLock takes the lock on the worktree Open would open, and writes port in it
// for another serve to name. When another serve has it, the error is a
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
		data, _ := os.ReadFile(path)
		other, _ := strconv.Atoi(strings.TrimSpace(string(data)))
		return nil, &HeldError{Branch: branch, Port: other}
	}
	if err := f.Truncate(0); err == nil {
		_, err = f.WriteAt([]byte(strconv.Itoa(port)+"\n"), 0)
		if err == nil {
			return &Lock{f}, nil
		}
	}
	f.Close()
	return nil, fmt.Errorf("worktree: can't write %s", path)
}

// Release lets go of the lock.
func (l *Lock) Release() {
	l.f.Close()
}
