package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"sprintdown/internal/config"
	"sprintdown/internal/worktree"
)

// Auto-pull is the board's switch that keeps the user's clone up to date by
// itself: while it's on and the page is open, a fast-forward brings the clone
// up to the remote-tracking ref whenever that moved past it. It's off until the
// user turns it on, as it touches their clone. It only ever fast-forwards, so
// when that isn't safe it leaves the clone as it is, and the board says why.

// autoPullFile is where the setting is kept: it's on when the file is there. It's
// one person's setting for one clone, so it isn't in the settings file. It's next
// to the worktree, not in it, like the lock, and a branch's name can't have two
// dots in a row, so no other branch's worktree can have this name.
func autoPullFile(wt *worktree.Worktree) string {
	return wt.Dir + "..auto-pull"
}

// saveSwitch keeps a switch for the next serve, in file.
func saveSwitch(file string, on bool) error {
	if on {
		return os.WriteFile(file, []byte("on\n"), 0o600)
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// switchSaved reads a switch. One that can't be read is off, as that leaves the
// clone alone.
func switchSaved(file string) bool {
	_, err := os.Stat(file)
	return err == nil
}

// autoPullRetry is how long a pull that git refused waits before it's tried
// again with nothing changed, for a cause git status can't show, such as another
// git command's index.lock.
const autoPullRetry = time.Minute

// autoPullRefusal is a pull that git refused or that failed: the clone as it was
// then, what the board says about it, and when.
type autoPullRefusal struct {
	state, why string
	at         time.Time
}

// AutoPull does what the switch asks for now, and notes on the board why it
// didn't pull, if so. It takes turns with moves. It does nothing while the switch
// is off or moves are off.
func (s *Server) AutoPull() {
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	s.mu.Lock()
	on, wt := s.autoPull, s.wt
	s.mu.Unlock()
	if on && wt != nil {
		s.pullClone(wt)
	}
}

// pullClone brings the clone up to the remote-tracking ref if it can, and notes
// why not on the board. Callers hold moveMu.
func (s *Server) pullClone(wt *worktree.Worktree) {
	st, _, _ := s.current()
	why := s.fastForward(wt, st.cfg)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.autoPull && s.autoPullWhy != why {
		s.autoPullWhy = why
		s.wakeLocked()
	}
}

// fastForward is the pull itself, and says why it didn't pull. A pull that git
// refused isn't tried again until the clone changes, so the board keeps one
// message and git's locks aren't taken every second. What git refuses over can be
// any file, so what counts as a change is all of git status, not just the tickets.
// After autoPullRetry it's tried again anyway. Callers hold moveMu.
func (s *Server) fastForward(wt *worktree.Worktree, cfg *config.Config) string {
	v := s.local(cfg)
	behind, why := cloneBehind(wt, v)
	if !behind {
		s.autoPullRefused = autoPullRefusal{}
		return why
	}
	status, err := wt.CloneStatus()
	state := fmt.Sprintf("%+v\n%s\n%v", v.clone, status, err)
	if state == s.autoPullRefused.state && time.Since(s.autoPullRefused.at) < autoPullRetry {
		return s.autoPullRefused.why
	}
	s.autoPullRefused = autoPullRefusal{}
	if err := wt.FastForwardClone(); err != nil {
		s.autoPullRefused = autoPullRefusal{state, refusedWhy(wt, v, err), time.Now()}
		return s.autoPullRefused.why
	}
	return ""
}

// refusedWhy says why a pull failed: the files in its way, as that's the usual
// case and git's own words are about a command the user didn't run, or else git's
// error.
func refusedWhy(wt *worktree.Worktree, v *localView, err error) string {
	if files, ferr := wt.InTheWayOfPull(v.clone); ferr == nil && len(files) > 0 {
		return "your uncommitted edits to " + strings.Join(files, ", ") + " would be overwritten"
	}
	return "can't pull into your clone: " + strings.TrimSuffix(err.Error(), ".")
}

// cloneBehind says whether a pull can go ahead, and why not when there's
// something in its way. There's nothing to say about a clone on the board's branch
// with nothing to pull, even with commits not pushed yet.
func cloneBehind(wt *worktree.Worktree, v *localView) (behind bool, why string) {
	switch {
	case v == nil:
		return false, ""
	case v.err != nil:
		return false, strings.TrimSuffix(v.err.Error(), ".")
	}
	if why := v.notSyncable(); why != "" {
		return false, why
	}
	if v.clone.Head == v.clone.Tracking {
		return false, ""
	}
	in, out, err := wt.CloneCounts(v.clone)
	switch {
	case err != nil:
		return false, "can't tell how far your clone is from " + v.remote + ": " + err.Error()
	case in == 0:
		return false, ""
	case out > 0:
		return false, "your clone has commits not pushed yet"
	}
	return true, ""
}

// AutoPullWhileWatched does what the switch asks for every interval while the
// page has polled /api/board within watched, until ctx is done. A server nobody
// is looking at doesn't fetch, so there's nothing new to pull.
func (s *Server) AutoPullWhileWatched(ctx context.Context, interval, watched time.Duration) {
	s.whileWatched(ctx, interval, watched, func() (string, error) {
		s.AutoPull()
		return "", nil
	}, nil)
}

// handleAutoPull is POST /api/auto-pull with {"on": true or false}, the board's
// switch. Turning it on pulls at once, from what was last fetched, and always
// tries, even when the last pull was refused. What the pull did shows on the
// board, so a refused one isn't an error here.
func (s *Server) handleAutoPull(w http.ResponseWriter, r *http.Request) {
	wt := s.openWorktree(w, "Auto-pull is off")
	if wt == nil {
		return
	}
	on, ok := decodeSwitch(w, r)
	if !ok {
		return
	}
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	if err := saveSwitch(autoPullFile(wt), on); err != nil {
		writeJSON(w, http.StatusInternalServerError, moveResponse{Error: "can't save the setting, so nothing changed: " + err.Error()})
		return
	}
	s.autoPullRefused = autoPullRefusal{}
	s.mu.Lock()
	s.autoPull, s.autoPullWhy = on, ""
	s.wakeLocked()
	s.mu.Unlock()
	if on {
		s.pullClone(wt)
	}
	writeJSON(w, http.StatusOK, moveResponse{})
}

// decodeSwitch reads {"on": true or false}, and answers when it isn't that.
func decodeSwitch(w http.ResponseWriter, r *http.Request) (on, ok bool) {
	var req struct {
		On *bool `json:"on"`
	}
	if err := decode(w, r, 4<<10, &req); err != nil || req.On == nil {
		writeJSON(w, http.StatusBadRequest, moveResponse{Error: "bad request: send on as true or false"})
		return false, false
	}
	return *req.On, true
}
