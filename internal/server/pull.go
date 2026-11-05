package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"sprintdown/internal/worktree"
)

// Pull brings sprintdown's worktree up to date with the remote, the same way
// a move does first, and reloads the tickets if that moved HEAD. Commits not
// pushed yet that no longer apply on the remote are set aside, and aside
// names the ref that keeps them. The board shows the error, if any, until a
// pull works again.
//
// It fetches before taking the move lock, since only the rebase needs it, so
// a move doesn't wait for a background fetch on top of its own. One pull runs
// at a time: one asked for while another runs, such as when the page comes
// back into view during a background pull, does nothing. So does one while
// moves are off.
func (s *Server) Pull() (aside string, err error) {
	s.mu.Lock()
	wt := s.wt
	s.mu.Unlock()
	if wt == nil || !s.pullMu.TryLock() {
		return "", nil
	}
	defer s.pullMu.Unlock()
	if err = wt.Fetch(); err == nil {
		aside, err = s.rebase(wt)
	}
	s.notePull(err)
	return aside, err
}

// rebase is the rest of a pull, under the move lock: rebase onto what was
// fetched, set aside what no longer applies, and reload if HEAD moved.
func (s *Server) rebase(wt *worktree.Worktree) (aside string, err error) {
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	before, _ := wt.Head()
	err = wt.Rebase()
	if errors.Is(err, worktree.ErrConflict) {
		aside, err = wt.SetAside()
		if err != nil {
			err = fmt.Errorf("moves not pushed yet conflict with the remote, and can't be set aside: %w", err)
		}
	}
	if after, herr := wt.Head(); herr != nil || after != before {
		_, _ = s.refresh()
	}
	return aside, err
}

// handlePull is POST /api/pull: the page asks for a pull now, as when it
// comes back into view. It answers once the pull is done, or at once when
// one is already running or moves are off. The board shows what it brought,
// and any error.
func (s *Server) handlePull(w http.ResponseWriter, r *http.Request) {
	_, _ = s.Pull()
	w.WriteHeader(http.StatusNoContent)
}

// notePull keeps the result of the last pull, for the board.
func (s *Server) notePull(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pullErr = err
}

// PullWhileWatched pulls every interval while the page is open, which is
// while it has polled /api/board within the last interval, until ctx is done.
// A server nobody is looking at doesn't fetch. report, if set, gets each
// pull's result.
func (s *Server) PullWhileWatched(ctx context.Context, interval time.Duration, report func(aside string, err error)) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if time.Since(time.Unix(0, s.polled.Load())) > interval {
			continue
		}
		aside, err := s.Pull()
		if report != nil {
			report(aside, err)
		}
	}
}
