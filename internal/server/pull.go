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

// FollowEvery is how often the server looks at the remote-tracking ref while
// the page is open (see Follow). Reading it takes a few milliseconds.
const FollowEvery = time.Second

// Follow rebases sprintdown's worktree onto the remote-tracking ref when it
// moved since the last pull or follow, as it does at once after a push or a
// fetch from the user's clone. It's a pull without the fetch, so it needs no
// network, and like a pull it sets aside what no longer applies. It does
// nothing while moves are off. It leaves the last pull's error on the board,
// since it didn't fetch, unless its own rebase fails.
//
// It doesn't take pullMu. The follow loop ticks with the pull loop, and a
// follow holding it would make the pull on the same tick do nothing, so a
// push from elsewhere could wait several intervals. A follow and a pull may
// run together: their rebases take turns under the move lock, and the second
// one finds nothing to do.
func (s *Server) Follow() (aside string, err error) {
	s.mu.Lock()
	wt, followed := s.wt, s.followed
	s.mu.Unlock()
	if wt == nil {
		return "", nil
	}
	tracked, err := wt.Tracking()
	if err != nil || tracked == followed {
		return "", nil // a pull will report a missing ref
	}
	aside, err = s.rebase(wt)
	if err != nil {
		s.notePull(err)
	}
	return aside, err
}

// rebase is the rest of a pull, under the move lock: rebase onto what was
// fetched, set aside what no longer applies, and reload if HEAD moved.
// It notes the remote-tracking commit it rebased onto, so Follow only acts
// when that moves again.
func (s *Server) rebase(wt *worktree.Worktree) (aside string, err error) {
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	tracked, _ := wt.Tracking()
	s.mu.Lock()
	s.followed = tracked
	s.mu.Unlock()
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

// notePull keeps the result of the last pull, for the board, and wakes the
// requests waiting for the board to change, since the pull may have changed it.
func (s *Server) notePull(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pullErr = err
	s.wakeLocked()
}

// PullWhileWatched pulls every interval while the page is open, which is
// while it has polled /api/board within the last interval, until ctx is done.
// A server nobody is looking at doesn't fetch. report, if set, gets each
// pull's result.
func (s *Server) PullWhileWatched(ctx context.Context, interval time.Duration, report func(aside string, err error)) {
	s.whileWatched(ctx, interval, interval, s.Pull, report)
}

// FollowWhileWatched follows the remote-tracking ref every interval while the
// page has polled /api/board within watched (see Follow), until ctx is done.
func (s *Server) FollowWhileWatched(ctx context.Context, interval, watched time.Duration, report func(aside string, err error)) {
	s.whileWatched(ctx, interval, watched, s.Follow, report)
}

// whileWatched runs do every interval while the page has polled within
// watched, and gives report what each run did.
func (s *Server) whileWatched(ctx context.Context, interval, watched time.Duration, do func() (string, error), report func(aside string, err error)) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if time.Since(time.Unix(0, s.polled.Load())) > watched {
			continue
		}
		aside, err := do()
		if report != nil {
			report(aside, err)
		}
	}
}
