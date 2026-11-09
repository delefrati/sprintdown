package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"sprintdown/internal/config"
	"sprintdown/internal/worktree"
)

// Auto-push is the switch that sends the commits the user made in their clone
// without a click on Sync: while it's on and the page is open, whenever the clone
// has commits not pushed yet and isn't behind. Moves on the board already push, so
// it's only about those. It's off until the user turns it on, and it only ever
// pushes, so when that isn't safe it leaves everything as it is and says why.

// autoPushFile is where the setting is kept, as autoPullFile is.
func autoPushFile(wt *worktree.Worktree) string {
	return wt.Dir + "..auto-push"
}

// autoPushRetry is how long a push that failed waits before it's tried again with
// nothing changed in the clone, for a cause that's gone by itself.
const autoPushRetry = time.Minute

// AutoPush does what the switch asks for now, and notes on the board why it didn't
// push, if so. It takes turns with moves. It does nothing while the switch is off
// or moves are off.
func (s *Server) AutoPush() {
	s.mu.Lock()
	on, wt := s.autoPush, s.wt
	s.mu.Unlock()
	if !on || wt == nil {
		return
	}
	s.moveMu.Lock()
	pushed := s.pushClone(wt)
	s.moveMu.Unlock()
	if pushed {
		_, _ = s.Follow() // the push moved the remote-tracking ref: show it now
	}
}

// pushClone pushes the clone's commits if it can, and notes why not on the board.
// Callers hold moveMu.
func (s *Server) pushClone(wt *worktree.Worktree) (pushed bool) {
	st, _, _ := s.current()
	why, pushed := s.pushAhead(wt, st.cfg)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.autoPush && s.autoPushWhy != why {
		s.autoPushWhy = why
		s.wakeLocked()
	}
	return pushed
}

// pushAhead is the push itself, and says why it didn't push. One that failed isn't
// tried again until the clone is somewhere else, or after autoPushRetry, so the
// board keeps one message and the remote isn't asked every second. Callers hold
// moveMu.
func (s *Server) pushAhead(wt *worktree.Worktree, cfg *config.Config) (why string, pushed bool) {
	if cfg.NoPush {
		return "", false
	}
	v := s.local(cfg)
	ahead, why := cloneAhead(v)
	if !ahead {
		s.autoPushRefused = autoPullRefusal{}
		return why, false
	}
	state := fmt.Sprintf("%+v", v.clone)
	if state == s.autoPushRefused.state && time.Since(s.autoPushRefused.at) < autoPushRetry {
		return s.autoPushRefused.why, false
	}
	s.autoPushRefused = autoPullRefusal{}
	if err := wt.PushClone(v.clone.Head); err != nil {
		s.autoPushRefused = autoPullRefusal{state, "can't push: " + strings.TrimSuffix(err.Error(), "."), time.Now()}
		return s.autoPushRefused.why, false
	}
	return "", true
}

// cloneAhead says whether a push can go ahead, and why not when there's something
// in its way. A clone that's level has nothing to say. Uncommitted edits don't
// count, since a push doesn't touch them.
func cloneAhead(v *localView) (ahead bool, why string) {
	switch {
	case v == nil:
		return false, ""
	case v.err != nil:
		return false, strings.TrimSuffix(v.err.Error(), ".")
	case v.sync.blocked != "":
		return false, v.sync.blocked
	case v.sync.out == 0:
		return false, ""
	case v.sync.in > 0:
		return false, "your clone is also behind " + v.remote + ", which is the Sync button's to settle"
	}
	return true, ""
}

// AutoPushWhileWatched does what the switch asks for every interval while the page
// has polled /api/board within watched, until ctx is done.
func (s *Server) AutoPushWhileWatched(ctx context.Context, interval, watched time.Duration) {
	s.whileWatched(ctx, interval, watched, func() (string, error) {
		s.AutoPush()
		return "", nil
	}, nil)
}

// handleAutoPush is POST /api/auto-push with {"on": true or false}. Turning it on
// pushes at once, and always tries, even when the last push failed. What the push
// did shows on the board, so a failed one isn't an error here.
func (s *Server) handleAutoPush(w http.ResponseWriter, r *http.Request) {
	wt := s.openWorktree(w, "Auto-push is off")
	if wt == nil {
		return
	}
	on, ok := decodeSwitch(w, r)
	if !ok {
		return
	}
	if st, _, _ := s.current(); on && st.cfg.NoPush {
		writeJSON(w, http.StatusConflict, moveResponse{Error: "Auto-push is off: this board doesn't push"})
		return
	}
	code, res, pushed := s.setAutoPush(wt, on)
	if pushed {
		_, _ = s.Follow() // takes moveMu itself, so only once that's been let go
	}
	writeJSON(w, code, res)
}

// setAutoPush saves the switch and, when it's on, pushes.
func (s *Server) setAutoPush(wt *worktree.Worktree, on bool) (code int, res moveResponse, pushed bool) {
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	if err := saveSwitch(autoPushFile(wt), on); err != nil {
		return http.StatusInternalServerError, moveResponse{Error: "can't save the setting, so nothing changed: " + err.Error()}, false
	}
	s.autoPushRefused = autoPullRefusal{}
	s.mu.Lock()
	s.autoPush, s.autoPushWhy = on, ""
	s.wakeLocked()
	s.mu.Unlock()
	if on {
		pushed = s.pushClone(wt)
	}
	return http.StatusOK, moveResponse{}, pushed
}
