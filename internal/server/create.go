package server

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"sprintdown/internal/tickets"
	"sprintdown/internal/worktree"
)

// createRequest is the body of POST /api/tickets: a new ticket's fields and
// body. title, status and sprint are required.
type createRequest struct {
	Title     string   `json:"title"`
	Status    string   `json:"status"`
	Sprint    string   `json:"sprint"`
	Owner     string   `json:"owner"`
	Points    *float64 `json:"points"`
	Epic      string   `json:"epic"`
	DependsOn []string `json:"depends_on"`
	Body      string   `json:"body"`
}

// createTries is how many IDs a create tries when others take them on the
// remote meanwhile.
const createTries = 3

// handleCreate is POST /api/tickets: a new ticket, as a move makes a change
// (see create).
func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	wt := s.openWorktree(w, "new tickets are off")
	if wt == nil {
		return
	}
	var req createRequest
	err := decode(w, r, 1<<20, &req)
	if err == nil {
		err = req.check()
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, moveResponse{Error: "bad ticket: " + err.Error()})
		return
	}
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	code, res := s.create(wt, req)
	writeJSON(w, code, res)
}

// check checks the one-line fields, and that the required ones are set.
func (req *createRequest) check() error {
	for _, f := range []struct {
		name, v  string
		required bool
	}{
		{"title", req.Title, true}, {"status", req.Status, true}, {"sprint", req.Sprint, true},
		{"owner", req.Owner, false}, {"epic", req.Epic, false},
	} {
		if strings.ContainsAny(f.v, "\r\n") {
			return fmt.Errorf("%s must be a single line, not %q", f.name, f.v)
		}
		if f.required && strings.TrimSpace(f.v) == "" {
			return fmt.Errorf("%s must be set", f.name)
		}
	}
	for _, id := range req.DependsOn {
		if id == "" || strings.ContainsAny(id, "\r\n") {
			return fmt.Errorf("depends_on: ticket IDs must be single lines, not %q", id)
		}
	}
	req.Sprint = strings.TrimSpace(req.Sprint)
	if _, err := tickets.Normalize("sprint", req.Sprint); err != nil {
		return err
	}
	return nil
}

// create runs a move's steps for a new ticket (see the design's "How the
// server works"): pull, take the highest ID plus one, write the file, run the
// checker, commit, push. When the push is rejected because the remote took
// that ID meanwhile, it drops its commit and tries the next free ID. The
// answer then says which ID was taken. Callers hold moveMu.
func (s *Server) create(wt *worktree.Worktree, req createRequest) (int, moveResponse) {
	first := ""
	// The first try pulls. A try after a lost ID only rebases, since the
	// rejected push's pull has just fetched.
	pull := wt.Pull
	for try := 0; try < createTries; try++ {
		st, code, res := s.pullAndLoad(wt, "", pull)
		if st == nil {
			return code, res
		}
		pull = wt.Rebase
		if st.cfg.IDPattern != "" {
			return fail(http.StatusUnprocessableEntity, "id_pattern is set, so sprintdown can't tell which ID comes next")
		}
		loc := s.local(st.cfg)
		if loc != nil && loc.err != nil {
			return fail(http.StatusConflict, "can't tell which IDs your clone uses, so no ticket can be created: %v", loc.err)
		}
		id := nextID(st, loc)
		if first == "" {
			first = id
		}
		rel := path.Join(st.cfg.TicketsDir, id+".md")
		file := filepath.Join(st.cfg.Repo, filepath.FromSlash(rel))
		data, err := render(id, req)
		if err != nil {
			return fail(http.StatusUnprocessableEntity, "%v", err)
		}
		if _, err := os.Lstat(file); err == nil {
			return fail(http.StatusConflict, "%s is there already, though no ticket has that ID", rel)
		}
		if err := os.WriteFile(file, data, 0o644); err != nil {
			return fail(http.StatusInternalServerError, "%v", err)
		}
		undo := func() { _ = os.Remove(file) }

		added, err := problemsAdded(st, rel)
		if err != nil {
			undo()
			return fail(http.StatusInternalServerError, "can't check the ticket: %v", err)
		}
		if len(added) > 0 {
			undo()
			code, res := fail(http.StatusUnprocessableEntity, "%s: the ticket has problems", id)
			res.Problems = added
			return code, res
		}
		if err := wt.CommitNew(file, fmt.Sprintf("%s: new ticket %s", id, strconv.Quote(strings.TrimSpace(req.Title)))); err != nil {
			undo()
			return fail(http.StatusBadGateway, "can't commit: %v", err)
		}
		taken := ""
		if id != first {
			taken = first
		}
		if st.cfg.NoPush {
			head, _ := wt.Head()
			return s.answer(id, http.StatusCreated, moveResponse{Commit: head, IDTaken: taken})
		}
		err = s.tryPush(wt)
		if err != nil {
			perr := wt.Pull()
			switch {
			case errors.Is(perr, worktree.ErrConflict) && wt.RemoteHas(file):
				// The remote has a file with this ID now: drop the commit
				// and try the next ID.
				if derr := wt.DropHead(); derr != nil {
					return fail(http.StatusInternalServerError, "%s was taken on the remote, and the commit can't be dropped: %v", id, derr)
				}
				continue
			case errors.Is(perr, worktree.ErrConflict):
				// Something else conflicts, such as a move not pushed
				// earlier: keep it all, the new ticket too.
				code, res := s.setAside(wt, id, http.StatusConflict, "moves that weren't pushed earlier conflict with the remote", nil)
				res.IDTaken = taken
				return code, res
			case perr != nil:
				code, res := s.unpushed(wt, id, fmt.Errorf("%v\nthen can't pull: %v", err, perr))
				res.IDTaken = taken
				return code, res
			}
			// The rebase was clean, but the remote's changes may still clash
			// with the ticket, as a ticket with this ID in another file.
			now, rerr := s.refresh()
			if rerr != nil {
				code, res := s.unpushed(wt, id, rerr)
				res.IDTaken = taken
				return code, res
			}
			if sameID(now, id) > 1 {
				if derr := wt.DropHead(); derr != nil {
					return fail(http.StatusInternalServerError, "%s was taken on the remote, and the commit can't be dropped: %v", id, derr)
				}
				continue
			}
			if added := newProblems(st.problem, now.problem, rel); len(added) > 0 {
				code, res := s.setAside(wt, id, http.StatusUnprocessableEntity,
					fmt.Sprintf("%s: with the remote's changes, the ticket has problems", id), added)
				res.IDTaken = taken
				return code, res
			}
			if err := s.tryPush(wt); err != nil {
				code, res := s.unpushed(wt, id, err)
				res.IDTaken = taken
				return code, res
			}
		}
		head, _ := wt.Head()
		return s.answer(id, http.StatusCreated, moveResponse{Pushed: true, Commit: head, IDTaken: taken})
	}
	return fail(http.StatusConflict, "others took %d IDs in a row on the remote; try again", createTries)
}

// sameID counts the tickets with this ID.
func sameID(st *state, id string) int {
	n := 0
	for _, t := range st.board.Tickets {
		if t.ID == id {
			n++
		}
	}
	return n
}

// nextID is the highest ticket number plus one, with the ID prefix: of the
// board's tickets, by ID, of every file in the tickets dir, by name, even
// one that isn't a ticket, and of the files the user's clone has that aren't
// pushed, so a ticket created here doesn't take an ID the user's own new
// ticket has.
func nextID(st *state, loc *localView) string {
	prefix := st.cfg.IDPrefix + "-"
	high := 0
	see := func(id string) {
		if n, err := strconv.Atoi(strings.TrimPrefix(id, prefix)); err == nil && strings.HasPrefix(id, prefix) && n > high {
			high = n
		}
	}
	for _, t := range st.board.Tickets {
		see(t.ID)
	}
	files, _ := tickets.Files(filepath.Join(st.cfg.Repo, filepath.FromSlash(st.cfg.TicketsDir)))
	for _, f := range files {
		see(strings.TrimSuffix(filepath.Base(f), ".md"))
	}
	if loc != nil {
		for p, f := range loc.changed {
			see(strings.TrimSuffix(path.Base(p), ".md"))
			if f.ticket != nil {
				see(f.ticket.ID)
			}
		}
	}
	return prefix + strconv.Itoa(high+1)
}

// render writes a new ticket file in the design's format: the fields in their
// order, the title quoted, then the body. It builds it one field at a time
// with EditField, so it's written as an edit would write it.
func render(id string, req createRequest) ([]byte, error) {
	data := []byte("---\nid: " + id + "\ntitle: \"\"\n---\n")
	var points any
	if req.Points != nil {
		points = *req.Points
	}
	for _, f := range []struct {
		key   string
		value any
	}{
		{"title", strings.TrimSpace(req.Title)},
		{"status", strings.TrimSpace(req.Status)},
		{"sprint", strings.TrimSpace(req.Sprint)},
		{"owner", strings.TrimSpace(req.Owner)},
		{"points", points},
		{"epic", strings.TrimSpace(req.Epic)},
		{"depends_on", req.DependsOn},
	} {
		var err error
		if data, err = tickets.EditField(data, f.key, f.value); err != nil {
			return nil, err
		}
	}
	if body := strings.TrimSpace(req.Body); body != "" {
		data = append(data, []byte("\n"+body+"\n")...)
	}
	return data, nil
}
