package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"sprintdown/internal/config"
	"sprintdown/internal/tickets"
	"sprintdown/internal/worktree"
)

// OpenWorktree turns moves on. It takes the lock on sprintdown's worktree of the
// configured branch in cacheDir, or in worktree.CacheDir() when cacheDir is
// empty, opens the worktree, and from then on reads the tickets from there, so
// the board shows what moves change.
//
// On error the server stays read-only on the user's clone, and moves answer
// with the error. A worktree.HeldError means another serve has the worktree (see
// RetryWhileHeld).
func (s *Server) OpenWorktree(cacheDir string) error {
	c := s.Config()
	var wt *worktree.Worktree
	var lock *worktree.Lock
	var err error
	if cacheDir == "" {
		cacheDir, err = worktree.CacheDir()
	}
	if err == nil {
		lock, err = worktree.TakeLock(c.Repo, c.Remote, c.Branch, cacheDir, s.Port)
	}
	if err == nil {
		if wt, err = worktree.Open(c.Repo, c.Remote, c.Branch, cacheDir); err != nil {
			lock.Release()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.movesErr = err
		return err
	}
	s.wt, s.movesErr = wt, nil
	s.lock = lock
	s.autoPull = switchSaved(autoPullFile(wt))
	s.autoPush = switchSaved(autoPushFile(wt))
	// Watch the worktree from now on, even if its settings don't load below.
	watch := *c
	watch.Repo = wt.Repo
	s.flags, watch.File = settingsIn(wt, c, s.flags)
	s.watch = &watch
	// A load error here is shown like any other: the branch is what moves
	// change, so it's what the board shows, even when it doesn't load.
	s.err = s.reload()
	return nil
}

// settingsIn is the flags that load c's settings once the tickets are read from
// wt, and the settings file they read. A file in the clone's git repo is read
// from the worktree, so it's the branch's, as the tickets are. One the branch
// doesn't have, as it's not committed, or one outside the repo stays where it is.
func settingsIn(wt *worktree.Worktree, c *config.Config, flags *config.Flags) (*config.Flags, string) {
	f := flags.WithRepo(wt.Repo)
	if _, err := os.Stat(c.File); err != nil {
		// No file: one that comes with a pull is read from the worktree.
		return f, filepath.Join(wt.Repo, config.FileName)
	}
	file := c.File
	if mirror, ok := wt.Mirror(c.File); ok {
		if _, err := os.Stat(mirror); err == nil {
			file = mirror
		}
	}
	return f.WithConfig(file), file
}

// RetryWhileHeld tries to open the worktree every interval until the other serve
// that holds its lock has stopped, so moves come back without a restart, or
// until ctx is done. done, if set, gets the result of the try that ended it.
func (s *Server) RetryWhileHeld(ctx context.Context, cacheDir string, every time.Duration, done func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		err := s.OpenWorktree(cacheDir)
		var held *worktree.HeldError
		if errors.As(err, &held) {
			continue
		}
		if done != nil {
			done(err)
		}
		return
	}
}

// ReleaseWorktree lets go of the worktree's lock, for another serve to take. A
// process's locks go when it stops, so only tests call this.
func (s *Server) ReleaseWorktree() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lock != nil {
		s.lock.Release()
		s.lock = nil
	}
}

// Worktree returns where moves are made, or nil while moves are off.
func (s *Server) Worktree() *worktree.Worktree {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wt
}

// editRequest is the body of POST /api/tickets/{id}/move, for status and
// sprint, and of POST /api/tickets/{id}/edit, for any field the page edits:
// the field, the value the page showed, and the new one. A value is a JSON
// string, a number for points, a list of IDs for depends_on, or null for a
// field that isn't set.
type editRequest struct {
	Field string          `json:"field"`
	From  json.RawMessage `json:"from"`
	To    json.RawMessage `json:"to"`
	// Files are attached with an edit of the body (see attach.go).
	Files []attachFile `json:"files,omitempty"`
}

// change is a checked editRequest, with its values as Ticket.Fields has
// them: nil for a field that isn't set. noun is what it's called in its
// answers: "move" for one sent to /move, "edit" for one sent to /edit.
type change struct {
	field    string
	from, to any
	noun     string
	// files are attached with an edit of the body, checked by checkFiles.
	files []attachFile
}

// moves are the fields a move changes. The other editable fields are changed
// by an edit.
var moves = map[string]bool{"status": true, "sprint": true}

// editable maps each field the page can change to how its JSON value reads.
var editable = map[string]func(json.RawMessage) (any, error){
	"status": text, "sprint": text, "title": text, "owner": text, "epic": text, "color": text,
	"points": number, "depends_on": ids, "body": markdownText,
}

// markdownText reads a body: markdown on any number of lines, written the
// way a ticket file reads it back (see tickets.NormalBody). null is no body.
func markdownText(raw json.RawMessage) (any, error) {
	if isNull(raw) {
		return "", nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("want a string, not %s", raw)
	}
	return s, nil // tickets.Normalize writes it one way
}

// isNull says whether raw is JSON null.
func isNull(raw json.RawMessage) bool {
	return string(raw) == "null"
}

// text reads a one-line string.
func text(raw json.RawMessage) (any, error) {
	if isNull(raw) {
		return nil, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("want a string, not %s", raw)
	}
	if strings.ContainsAny(s, "\r\n") {
		return nil, fmt.Errorf("must be a single line, not %q", s)
	}
	return s, nil
}

// number reads points.
func number(raw json.RawMessage) (any, error) {
	if isNull(raw) {
		return nil, nil
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("want a number, not %s", raw)
	}
	return f, nil
}

// ids reads depends_on.
func ids(raw json.RawMessage) (any, error) {
	if isNull(raw) {
		return nil, nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("want a list of ticket IDs, not %s", raw)
	}
	for _, id := range list {
		if id == "" || strings.ContainsAny(id, "\r\n") {
			return nil, fmt.Errorf("ticket IDs must be single lines, not %q", id)
		}
	}
	return list, nil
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
	// IDTaken is set when a new ticket's first ID was taken on the remote
	// meanwhile, so it got the next free one.
	IDTaken string `json:"id_taken,omitempty"`
	// NewEpic is the epic ticket the change made, if it made one.
	NewEpic string `json:"new_epic,omitempty"`
	// Undo is what the change wrote, for the page to send back to undo it.
	Undo *undoInfo `json:"undo,omitempty"`
}

// fail is a move answer with only an error.
func fail(code int, format string, args ...any) (int, moveResponse) {
	return code, moveResponse{Error: fmt.Sprintf(format, args...)}
}

// handleMove is POST /api/tickets/{id}/move: a change of status or sprint.
func (s *Server) handleMove(w http.ResponseWriter, r *http.Request) {
	s.handleChange(w, r, "move")
}

// handleEdit is POST /api/tickets/{id}/edit: a change of any field the page
// edits.
func (s *Server) handleEdit(w http.ResponseWriter, r *http.Request) {
	s.handleChange(w, r, "edit")
}

// handleChange decodes and checks a change, a move or an edit as noun says,
// then makes it.
func (s *Server) handleChange(w http.ResponseWriter, r *http.Request, noun string) {
	wt := s.openWorktree(w, "moves are off")
	if wt == nil {
		return
	}
	var req editRequest
	// A body can be long, and comes twice, and an edit of it can carry files.
	err := tooBig(decode(w, r, withFilesLimit, &req))
	var c change
	if err == nil {
		c, err = req.check(noun)
	}
	if err == nil {
		err = noFilesUnless(c, req.Files)
	}
	if err == nil {
		err = checkFiles(req.Files)
		c.files = req.Files
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, moveResponse{Error: "bad " + noun + ": " + err.Error()})
		return
	}

	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	code, res := s.move(wt, r.PathValue("id"), c)
	writeJSON(w, code, res)
}

// openWorktree returns the worktree changes are made in. While moves are
// off, it answers why, after off, such as "moves are off", and returns nil.
func (s *Server) openWorktree(w http.ResponseWriter, off string) *worktree.Worktree {
	s.mu.Lock()
	wt, why := s.wt, s.movesErr
	s.mu.Unlock()
	if wt == nil {
		msg := "sprintdown's worktree isn't open"
		if why != nil {
			msg = why.Error()
		}
		writeJSON(w, http.StatusServiceUnavailable, moveResponse{Error: off + ": " + msg})
	}
	return wt
}

// decode reads a request's JSON body, of at most limit bytes, into v. A field
// v doesn't have is an error.
func decode(w http.ResponseWriter, r *http.Request, limit int64, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// check reads the request's values for its field, in the form
// Ticket.Fields has them (see tickets.Normalize). A move, unlike an edit,
// can only change status or sprint.
func (req editRequest) check(noun string) (change, error) {
	read, ok := editable[req.Field]
	if noun == "move" && !moves[req.Field] {
		return change{}, fmt.Errorf("field must be status or sprint, not %q", req.Field)
	}
	if !ok {
		return change{}, fmt.Errorf("field %q can't be edited", req.Field)
	}
	c := change{field: req.Field, noun: noun}
	for _, v := range []struct {
		name string
		raw  json.RawMessage
		to   *any
	}{{"from", req.From, &c.from}, {"to", req.To, &c.to}} {
		if len(v.raw) == 0 {
			return change{}, fmt.Errorf("%s is missing: send null for a field that isn't set", v.name)
		}
		val, err := read(v.raw)
		if err == nil && val != nil {
			val, err = tickets.Normalize(c.field, val)
		}
		if err != nil {
			return change{}, fmt.Errorf("%s: %w", v.name, err)
		}
		*v.to = val
	}
	if moves[c.field] && c.to == nil {
		return change{}, fmt.Errorf("to must be set: every ticket has a %s", c.field)
	}
	if reflect.DeepEqual(c.from, c.to) {
		if c.field == "body" {
			return change{}, fmt.Errorf("the body is the same")
		}
		return change{}, fmt.Errorf("from and to are both %s", show(c.to))
	}
	return c, nil
}

// move runs the steps in the design's "How the server works": pull, check the
// value is still what the page showed, edit one line, run the checker, commit,
// push. Callers hold moveMu.
func (s *Server) move(wt *worktree.Worktree, id string, c change) (int, moveResponse) {
	// 1. Pull.
	st, code, res := s.pullAndLoad(wt, id, wt.Pull)
	if st == nil {
		return code, res
	}
	t, code, res := s.changeable(st, id, c)
	if t == nil {
		return code, res
	}
	// Tickets match an epic by its title, so a rename takes them along.
	if c.noun == "edit" && c.field == "title" && t.IsEpic() && c.from != nil && c.to != nil {
		return s.renameEpic(wt, st, t, c)
	}
	// Typing a label nothing has yet makes its epic ticket too.
	if label, _ := c.to.(string); c.noun == "edit" && c.field == "epic" && !t.IsEpic() && needsEpic(st, s.local(st.cfg), label, id) {
		return s.editWithNewEpic(wt, id, c)
	}

	// Steps 3 to 6.
	msg := fmt.Sprintf("%s: %s %s → %s", id, c.field, plain(c.from), plain(c.to))
	var raw []rawFile
	if c.field == "body" {
		body, _ := c.to.(string)
		var err error
		if raw, err = attaching(st, body, c.files); err != nil {
			return fail(http.StatusInternalServerError, "can't attach the files: %v", err)
		}
		msg = id + ": edit the body" + attachedText(len(raw))
	}
	return s.apply(wt, st, id, c.noun, msg, []fileEdit{{t, []fieldChange{{c.field, c.to}}}}, raw...)
}

// changeable finds the ticket a change is for, and checks the change can go ahead
// on it: step 2 of a move. With no ticket, it has answered, with code and res.
func (s *Server) changeable(st *state, id string, c change) (t *tickets.Ticket, code int, res moveResponse) {
	t, ok := st.byID[id]
	if !ok || !st.cfg.IDRegexp.MatchString(id) {
		code, res = fail(http.StatusNotFound, "no ticket %s", id)
		return nil, code, res
	}
	if c.field == "color" && !t.IsEpic() {
		code, res = fail(http.StatusBadRequest, "%s isn't an epic, so it has no color", id)
		return nil, code, res
	}

	// A ticket the user's clone changed and hasn't pushed shows as the clone
	// has it, so a move would race with that edit.
	// The answer has no ticket: the board shows the clone's.
	if why := s.local(st.cfg).differs(t); why != "" {
		code, res = fail(http.StatusConflict, "%s", why)
		return nil, code, res
	}

	// The value must still be what the page showed.
	if now := t.Value(c.field); !reflect.DeepEqual(now, c.from) {
		code, res = fail(http.StatusConflict, "%s changed: its %s is %s now, not %s", id, c.field, show(now), show(c.from))
		if c.field == "body" {
			code, res = fail(http.StatusConflict, "%s changed: its body was edited since the page read it", id)
		}
		res.Ticket = ticketPtr(t)
		return nil, code, res
	}
	return t, 0, moveResponse{}
}

// fieldChange is a field's new value, as EditField takes it.
type fieldChange struct {
	field string
	to    any
}

// fileEdit is the changes to one ticket's file.
type fileEdit struct {
	t       *tickets.Ticket
	changes []fieldChange
}

// apply runs a change's last steps, for one file or more, all in one commit:
// change the lines, run the checker, commit, push. If any step stops it,
// every file goes back as it was. st is what the first steps loaded.
func (s *Server) apply(wt *worktree.Worktree, st *state, id, noun, msg string, edits []fileEdit, raw ...rawFile) (int, moveResponse) {
	// What it writes, for its answer to list so the page can undo it: worked out
	// first, from the values the tickets have before.
	wrote := changeUndo(msg, edits, raw)

	// 3. Change exactly the lines asked for: each field's, or a new one.
	paths, rels, undo, code, res := editFiles(st, edits, raw...)
	if code != 0 {
		return code, res
	}

	// 4. Run the checker on the changed files. Only problems the change adds
	// stop it, so a ticket that already had one can still move.
	added, err := problemsAdded(st, rels...)
	if err != nil {
		undo()
		return fail(http.StatusInternalServerError, "can't check the %s: %v", noun, err)
	}
	if len(added) > 0 {
		undo()
		who := brokenBy(edits, added)
		if who == "" {
			who = id // a file that isn't a ticket's, such as the sprints file
		}
		code, res := fail(http.StatusUnprocessableEntity, "%s: the %s would break the ticket", who, noun)
		res.Problems = added
		return code, res
	}

	// 5. Commit as the user.
	if err := wt.CommitNew(paths, s.commitMessage(msg)); err != nil {
		undo()
		return fail(http.StatusBadGateway, "can't commit: %v", err)
	}

	// 6. Push.
	if st.cfg.NoPush {
		head, _ := wt.Head()
		code, res = s.answer(id, http.StatusOK, moveResponse{Commit: head})
	} else {
		code, res = s.publish(wt, st, rels, id, noun, edits)
	}
	// What it wrote, to undo it, once it's committed. A rename of an epic and an
	// undo aren't undone this way, nor is a change set aside.
	if (res.Commit != "" || res.Pushed) && noun != "rename" && noun != "undo" {
		res.Undo = wrote
	}
	return code, res
}

// rawFile is a file a change writes whole, such as the sprints file. rel is relative
// to the repo.
type rawFile struct {
	rel   string
	after []byte
}

// editFiles changes the lines edits asks for, in each ticket's file, and writes raw.
// It returns the files, by path and relative to the repo, and how to put them back.
// If one fails, all go back, and code and res are the answer.
func editFiles(st *state, edits []fileEdit, raw ...rawFile) (paths, rels []string, undo func(), code int, res moveResponse) {
	var saved [][]byte
	undo = func() {
		for i, before := range saved {
			if before == nil {
				_ = os.Remove(paths[i])               // it wasn't there
				_ = os.Remove(filepath.Dir(paths[i])) // nor its folder, if it's empty now
			} else {
				_ = replaceFile(paths[i], before)
			}
		}
	}
	for _, f := range raw {
		path := filepath.Join(st.cfg.Repo, filepath.FromSlash(f.rel))
		before, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			undo()
			code, res = fail(http.StatusInternalServerError, "%v", err)
			return nil, nil, nil, code, res
		}
		write := replaceFile
		if before == nil {
			// A new file, such as one kept with a ticket, in a folder of its own.
			write = func(p string, b []byte) error {
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					return err
				}
				return os.WriteFile(p, b, 0o644)
			}
		}
		if err := write(path, f.after); err != nil {
			undo()
			code, res = fail(http.StatusInternalServerError, "%v", err)
			return nil, nil, nil, code, res
		}
		paths, rels, saved = append(paths, path), append(rels, f.rel), append(saved, before)
	}
	for _, e := range edits {
		path := filepath.Join(st.cfg.Repo, filepath.FromSlash(e.t.Path))
		before, err := os.ReadFile(path)
		if err != nil {
			undo()
			code, res = fail(http.StatusInternalServerError, "%v", err)
			return nil, nil, nil, code, res
		}
		after := before
		for _, c := range e.changes {
			if after, err = tickets.EditField(after, c.field, c.to); err != nil {
				undo()
				code, res = fail(http.StatusUnprocessableEntity, "%s: %v", e.t.Path, err)
				return nil, nil, nil, code, res
			}
		}
		if err := replaceFile(path, after); err != nil {
			undo()
			code, res = fail(http.StatusInternalServerError, "%v", err)
			return nil, nil, nil, code, res
		}
		paths, rels, saved = append(paths, path), append(rels, e.t.Path), append(saved, before)
	}
	return paths, rels, undo, 0, moveResponse{}
}

// pullAndLoad is a change's first step: pull, with pull, then load the
// tickets from the worktree. Earlier commits that couldn't be pushed and now
// conflict are set aside, and the page has to look again. st is nil when it
// has answered instead, with code and res.
func (s *Server) pullAndLoad(wt *worktree.Worktree, id string, pull func() error) (st *state, code int, res moveResponse) {
	err := pull()
	if errors.Is(err, worktree.ErrConflict) {
		s.notePull(nil) // setting them aside brings the worktree up to date
		code, res = s.setAside(wt, id, http.StatusConflict, "moves that weren't pushed earlier conflict with the remote", nil)
		return nil, code, res
	}
	s.notePull(err)
	if err != nil {
		code, res = fail(http.StatusBadGateway, "can't pull: %v", err)
		return nil, code, res
	}
	if st, err = s.refresh(); err != nil {
		code, res = fail(http.StatusInternalServerError, "can't load the tickets: %v", err)
		return nil, code, res
	}
	if st.cfg.Repo != wt.Repo {
		// Never write anywhere but the worktree, such as the user's clone.
		code, res = fail(http.StatusInternalServerError, "the tickets loaded from %s, not the worktree", st.cfg.Repo)
		return nil, code, res
	}
	return st, 0, moveResponse{}
}

// problemsAdded runs the checker after a change to the files at rels, and
// returns the problems the change adds there.
func problemsAdded(before *state, rels ...string) ([]tickets.Problem, error) {
	after, err := loadState(before.cfg)
	if err != nil {
		return nil, err
	}
	return newProblems(before.problem, after.problem, rels...), nil
}

// publish pushes a committed move. If the push is rejected, it pulls, checks
// the move again on top of what came in, and tries once more. A move that no
// longer holds is set aside; a push that still fails keeps the commit, to go
// out with the next move.
func (s *Server) publish(wt *worktree.Worktree, before *state, rels []string, id, noun string, edits []fileEdit) (int, moveResponse) {
	if err := s.tryPush(wt); err != nil {
		changed := fmt.Sprintf("%s changed on the remote during the %s", id, noun)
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
		if who := noLongerHolds(st, edits); who != "" {
			return s.setAside(wt, id, http.StatusConflict, fmt.Sprintf("%s changed on the remote during the %s", who, noun), nil)
		}
		if added := newProblems(before.problem, st.problem, rels...); len(added) > 0 {
			return s.setAside(wt, id, http.StatusUnprocessableEntity,
				fmt.Sprintf("%s: with the remote's changes, the %s would break the ticket", id, noun), added)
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

// noLongerHolds is the first ticket in edits that doesn't have the values they
// set any more, or "" when all of them do.
func noLongerHolds(st *state, edits []fileEdit) string {
	for _, e := range edits {
		t, ok := st.byID[e.t.ID]
		if !ok {
			return e.t.ID
		}
		for _, c := range e.changes {
			if !reflect.DeepEqual(t.Value(c.field), c.to) {
				return e.t.ID
			}
		}
	}
	return ""
}

// brokenBy names the tickets in edits that have the problems in added.
func brokenBy(edits []fileEdit, added []tickets.Problem) string {
	var ids []string
	for _, e := range edits {
		if slices.ContainsFunc(added, func(p tickets.Problem) bool { return p.Path == e.t.Path }) {
			ids = append(ids, e.t.ID)
		}
	}
	return strings.Join(ids, ", ")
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

// show writes a field's value for an answer: quoted, or "not set".
func show(v any) string {
	switch v := v.(type) {
	case nil:
		return "not set"
	case string:
		return strconv.Quote(v)
	}
	return plain(v)
}

// plain writes a field's value for a commit message, such as "todo",
// "[SPD-1, SPD-2]" or "none". A string with spaces is quoted, so the arrow
// between two values stays clear, and so is a color, as a file has it.
func plain(v any) string {
	switch v := v.(type) {
	case nil:
		return "none"
	case string:
		if strings.ContainsAny(v, " \t#") {
			return strconv.Quote(v)
		}
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case []string:
		return "[" + strings.Join(v, ", ") + "]"
	}
	return fmt.Sprint(v)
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

// newProblems returns the problems in paths that are in after but not before.
// A problem's line isn't compared: removing a field's line moves the lines
// after it, but not their problems.
func newProblems(before, after []tickets.Problem, paths ...string) []tickets.Problem {
	var added []tickets.Problem
	for _, p := range after {
		had := slices.ContainsFunc(before, func(b tickets.Problem) bool { return b.Path == p.Path && b.Msg == p.Msg })
		if slices.Contains(paths, p.Path) && !had {
			added = append(added, p)
		}
	}
	return added
}
