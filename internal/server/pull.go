package server

import (
	"context"
	"errors"
	"fmt"
	"time"

	"sprintdown/internal/worktree"
)

// PullEvery is how often the server pulls while the page is open, so changes
// pushed elsewhere, by people or agents, show on the board without a move.
const PullEvery = 30 * time.Second

// Pull brings sprintdown's worktree up to date with the remote, the same way
// a move does first, then reloads the tickets. Commits not pushed yet that no
// longer apply on the remote are set aside, and aside names the ref that keeps
// them. It does nothing while moves are off. The board shows the error, if
// any, until a pull works again.
func (s *Server) Pull() (aside string, err error) {
	s.mu.Lock()
	wt := s.wt
	s.mu.Unlock()
	if wt == nil {
		return "", nil
	}
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	err = wt.Pull()
	if errors.Is(err, worktree.ErrConflict) {
		aside, err = wt.SetAside()
		if err != nil {
			err = fmt.Errorf("moves not pushed yet conflict with the remote, and can't be set aside: %w", err)
		}
	}
	s.notePull(err)
	_, _ = s.refresh()
	return aside, err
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
