package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"sprintdown/internal/tickets"
	"sprintdown/internal/worktree"
)

// OpenWorktree turns moves on. It opens sprintdown's worktree of the
// configured branch in cacheDir, or in worktree.CacheDir() when cacheDir is
// empty, and from then on reads the tickets from there, so the board shows
// what moves change.
//
// On error the server stays read-only on the user's clone, and moves answer
// with the error.
func (s *Server) OpenWorktree(cacheDir string) error {
	c := s.Config()
	var wt *worktree.Worktree
	var err error
	if cacheDir == "" {
		cacheDir, err = worktree.CacheDir()
	}
	if err == nil {
		wt, err = worktree.Open(c.Repo, c.Remote, c.Branch, cacheDir)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.movesErr = err
		return err
	}
	s.wt = wt
	s.flags = s.flags.WithRepo(wt.Repo)
	// Watch the worktree from now on, even if its settings don't load below.
	watch := *c
	watch.Repo = wt.Repo
	s.watch = &watch
	// A load error here is shown like any other: the branch is what moves
	// change, so it's what the board shows, even when it doesn't load.
	s.err = s.reload()
	return nil
}

// Worktree returns where moves are made, or nil while moves are off.
func (s *Server) Worktree() *worktree.Worktree {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wt
}

// moveRequest is the body of POST /api/tickets/{id}/move.
type moveRequest struct {
	Field string `json:"field"` // "status" or "sprint"
	From  string `json:"from"`  // the value the page showed
	To    string `json:"to"`
}

// moveResponse answers a move. Ticket is the ticket as it is now, after the
// move or, on a conflict, as someone else left it. Commit is set once the move
// is committed, even if the push then failed.
type moveResponse struct {
	Error    string            `json:"error,omitempty"`
	Ticket   *ticketJSON       `json:"ticket,omitempty"`
	Commit   string            `json:"commit,omitempty"`
	Pushed   bool              `json:"pushed"`
	Problems []tickets.Problem `json:"problems,omitempty"`
	// SetAside is the ref that keeps commits set aside because they no
	// longer apply on the remote.
	SetAside string `json:"set_aside,omitempty"`
}

// fail is a move answer with only an error.
func fail(code int, format string, args ...any) (int, moveResponse) {
	return code, moveResponse{Error: fmt.Sprintf(format, args...)}
}

func (s *Server) handleMove(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	wt, why := s.wt, s.movesErr
	s.mu.Unlock()
	if wt == nil {
		msg := "sprintdown's worktree isn't open"
		if why != nil {
			msg = why.Error()
		}
		writeJSON(w, http.StatusServiceUnavailable, moveResponse{Error: "moves are off: " + msg})
		return
	}

	var req moveRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	err := dec.Decode(&req)
	if err == nil {
		err = req.normalize()
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, moveResponse{Error: "bad move: " + err.Error()})
		return
	}

	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	code, res := s.move(wt, r.PathValue("id"), req)
	writeJSON(w, code, res)
}

// normalize checks the request and writes sprint numbers in one way, so
// "07" and "7" compare equal.
func (req *moveRequest) normalize() error {
	if req.To == "" || strings.ContainsAny(req.To, "\r\n") {
		return fmt.Errorf("to must be a single line, not %q", req.To)
	}
	switch req.Field {
	case "status":
	case "sprint":
		req.From = tickets.NormalizeSprint(req.From)
		req.To = tickets.NormalizeSprint(req.To)
		// The sprint is written as is, so it must be one YAML would read
		// back the same: a number or backlog.
		if _, err := strconv.Atoi(req.To); err != nil && req.To != tickets.Backlog {
			return fmt.Errorf("to must be a sprint number or %s, not %q", tickets.Backlog, req.To)
		}
	default:
		return fmt.Errorf("field must be status or sprint, not %q", req.Field)
	}
	if req.From == req.To {
		return fmt.Errorf("from and to are both %q", req.To)
	}
	return nil
}

// move runs the steps in the design's "How the server works": pull, check the
// value is still what the page showed, edit one line, run the checker, commit,
// push. Callers hold moveMu.
func (s *Server) move(wt *worktree.Worktree, id string, req moveRequest) (int, moveResponse) {
	// 1. Pull. Earlier commits that couldn't be pushed and now conflict are
	// set aside, and the page has to look again.
	err := wt.Pull()
	if errors.Is(err, worktree.ErrConflict) {
		s.notePull(nil) // setting them aside brings the worktree up to date
		return s.setAside(wt, id, http.StatusConflict, "moves that weren't pushed earlier conflict with the remote", nil)
	}
	s.notePull(err)
	if err != nil {
		return fail(http.StatusBadGateway, "can't pull: %v", err)
	}
	st, err := s.refresh()
	if err != nil {
		return fail(http.StatusInternalServerError, "can't load the tickets: %v", err)
	}
	if st.cfg.Repo != wt.Repo {
		// Never write anywhere but the worktree, such as the user's clone.
		return fail(http.StatusInternalServerError, "the tickets loaded from %s, not the worktree", st.cfg.Repo)
	}
	t, ok := st.byID[id]
	if !ok || !st.cfg.IDRegexp.MatchString(id) {
		return fail(http.StatusNotFound, "no ticket %s", id)
	}

	// A ticket the user's clone changed and hasn't pushed shows as the clone
	// has it, so a move would race with that edit.
	// The answer has no ticket: the board shows the clone's.
	if why := s.local(st.cfg).differs(t); why != "" {
		return fail(http.StatusConflict, "%s", why)
	}

	// 2. The value must still be what the page showed.
	now, line := value(t, req.Field), t.StatusLine
	if req.Field == "sprint" {
		line = t.SprintLine
	}
	if now != req.From {
		code, res := fail(http.StatusConflict, "%s changed: its %s is %q now, not %q", id, req.Field, now, req.From)
		res.Ticket = ticketPtr(t)
		return code, res
	}

	// 3. Change exactly one line.
	path := filepath.Join(st.cfg.Repo, filepath.FromSlash(t.Path))
	before, err := os.ReadFile(path)
	if err != nil {
		return fail(http.StatusInternalServerError, "%v", err)
	}
	after, err := tickets.SetField(before, line, req.Field, req.To)
	if err != nil {
		return fail(http.StatusUnprocessableEntity, "%s: %v", t.Path, err)
	}
	if err := replaceFile(path, after); err != nil {
		return fail(http.StatusInternalServerError, "%v", err)
	}
	undo := func() { _ = replaceFile(path, before) }

	// 4. Run the checker on the changed file. Only problems the move adds stop
	// it, so a ticket that already had one can still move.
	moved, err := loadState(st.cfg)
	if err != nil {
		undo()
		return fail(http.StatusInternalServerError, "can't check the move: %v", err)
	}
	if added := newProblems(st.problem, moved.problem, t.Path); len(added) > 0 {
		undo()
		code, res := fail(http.StatusUnprocessableEntity, "%s: the move would break the ticket", id)
		res.Problems = added
		return code, res
	}

	// 5. Commit as the user.
	if err := wt.Commit(path, fmt.Sprintf("%s: %s %s → %s", id, req.Field, req.From, req.To)); err != nil {
		undo()
		return fail(http.StatusBadGateway, "can't commit: %v", err)
	}

	// 6. Push.
	if st.cfg.NoPush {
		head, _ := wt.Head()
		return s.answer(id, http.StatusOK, moveResponse{Commit: head})
	}
	return s.publish(wt, st, t.Path, id, req)
}

// publish pushes a committed move. If the push is rejected, it pulls, checks
// the move again on top of what came in, and tries once more. A move that no
// longer holds is set aside; a push that still fails keeps the commit, to go
// out with the next move.
func (s *Server) publish(wt *worktree.Worktree, before *state, path, id string, req moveRequest) (int, moveResponse) {
	if err := s.tryPush(wt); err != nil {
		changed := fmt.Sprintf("%s changed on the remote during the move", id)
		switch perr := wt.Pull(); {
		case errors.Is(perr, worktree.ErrConflict):
			return s.setAside(wt, id, http.StatusConflict, changed, nil)
		case perr != nil:
			return s.unpushed(wt, id, fmt.Errorf("%v\nthen can't pull: %v", err, perr))
		}
		st, err := s.refresh()
		if err != nil {
			return s.unpushed(wt, id, err)
		}
		if t, ok := st.byID[id]; !ok || value(t, req.Field) != req.To {
			return s.setAside(wt, id, http.StatusConflict, changed, nil)
		}
		if added := newProblems(before.problem, st.problem, path); len(added) > 0 {
			return s.setAside(wt, id, http.StatusUnprocessableEntity,
				fmt.Sprintf("%s: with the remote's changes, the move would break the ticket", id), added)
		}
		if n, err := wt.Unpushed(); err == nil && n == 0 {
			// The rebase dropped the commit: the remote already had the change.
			return s.answer(id, http.StatusOK, moveResponse{Pushed: true})
		}
		if err := s.tryPush(wt); err != nil {
			return s.unpushed(wt, id, err)
		}
	}
	head, _ := wt.Head()
	return s.answer(id, http.StatusOK, moveResponse{Pushed: true, Commit: head})
}

func (s *Server) tryPush(wt *worktree.Worktree) error {
	if s.beforePush != nil {
		s.beforePush()
	}
	return wt.Push()
}

// unpushed answers a move that is committed but couldn't be pushed.
func (s *Server) unpushed(wt *worktree.Worktree, id string, err error) (int, moveResponse) {
	head, _ := wt.Head()
	return s.answer(id, http.StatusBadGateway, moveResponse{
		Error:  fmt.Sprintf("committed in %s but can't push: %v", wt.Dir, err),
		Commit: head,
	})
}

// setAside answers a move that no longer holds: the commits not pushed yet
// are kept under a ref, and the worktree goes back to the remote's branch.
func (s *Server) setAside(wt *worktree.Worktree, id string, code int, msg string, problems []tickets.Problem) (int, moveResponse) {
	ref, err := wt.SetAside()
	if err != nil {
		return fail(http.StatusInternalServerError, "%s, and can't set the commits aside: %v", msg, err)
	}
	return s.answer(id, code, moveResponse{
		Error:    msg + ". The commits not pushed are kept at " + ref,
		SetAside: ref,
		Problems: problems,
	})
}

// answer adds the ticket as it is now to res.
func (s *Server) answer(id string, code int, res moveResponse) (int, moveResponse) {
	if st, err := s.refresh(); err == nil {
		if t, ok := st.byID[id]; ok {
			res.Ticket = ticketPtr(t)
		}
	}
	return code, res
}

// value is the ticket's status or sprint.
func value(t *tickets.Ticket, field string) string {
	if field == "sprint" {
		return t.Sprint
	}
	return t.Status
}

// replaceFile writes data to path through a temporary file and a rename, so
// a reload running at the same time reads the old file or the new one, never
// half of one. The temporary name doesn't end in .md, so it isn't read as a
// ticket.
func replaceFile(path string, data []byte) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(fi.Mode().Perm())
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

func ticketPtr(t *tickets.Ticket) *ticketJSON {
	j := toJSON(*t)
	return &j
}

// refresh reloads now, without waiting for file times to change.
func (s *Server) refresh() (*state, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = s.reload()
	return s.state, s.err
}

// newProblems returns the problems in path that are in after but not before.
func newProblems(before, after []tickets.Problem, path string) []tickets.Problem {
	var added []tickets.Problem
	for _, p := range after {
		if p.Path == path && !slices.Contains(before, p) {
			added = append(added, p)
		}
	}
	return added
}
