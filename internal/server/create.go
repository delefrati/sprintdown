package server

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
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
	// Files are attached with the body (see attach.go).
	Files []attachFile `json:"files,omitempty"`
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
	err := tooBig(decode(w, r, withFilesLimit, &req))
	if err == nil {
		err = req.check()
	}
	if err == nil {
		err = checkFiles(req.Files)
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
// checker, commit, push. A label nothing has yet gets its epic ticket in the same
// commit (see land). Callers hold moveMu.
func (s *Server) create(wt *worktree.Worktree, req createRequest) (int, moveResponse) {
	return s.land(wt, "", wt.Pull, func(st *state, loc *localView) (*landing, int, moveResponse) {
		if st.cfg.IDPattern != "" {
			code, res := fail(http.StatusUnprocessableEntity, "id_pattern is set, so sprintdown can't tell which ID comes next")
			return nil, code, res
		}
		if loc != nil && loc.err != nil {
			code, res := fail(http.StatusConflict, "can't tell which IDs your clone uses, so no ticket can be created: %v", loc.err)
			return nil, code, res
		}
		ids := nextIDs(st, loc, 2)
		data, err := render(ids[0], req)
		if err != nil {
			code, res := fail(http.StatusUnprocessableEntity, "%v", err)
			return nil, code, res
		}
		// The files' paths don't depend on the ID, so a try with the next one
		// keeps them.
		raw, err := attaching(st, req.Body, req.Files)
		if err != nil {
			code, res := fail(http.StatusInternalServerError, "can't attach the files: %v", err)
			return nil, code, res
		}
		l := &landing{
			id: ids[0], files: []newFile{{ids[0], data}}, raw: raw, done: http.StatusCreated, trouble: "the ticket has problems",
			msg: fmt.Sprintf("%s: new ticket %s", ids[0], strconv.Quote(strings.TrimSpace(req.Title))) + attachedText(len(raw)),
		}
		if label := strings.TrimSpace(req.Epic); needsEpic(st, loc, label, "") {
			if err := l.addEpic(st, ids[1], label); err != nil {
				code, res := fail(http.StatusUnprocessableEntity, "%v", err)
				return nil, code, res
			}
		}
		return l, 0, moveResponse{}
	})
}

// newFile is a ticket file a change adds.
type newFile struct {
	id   string
	data []byte
}

// landing is what one try at a change makes, in one commit: new ticket files, and
// edits to files already there.
type landing struct {
	id    string // the ticket the answer is about
	files []newFile
	edits []fileEdit
	// raw are files written whole, such as those kept with the ticket.
	raw  []rawFile
	msg  string
	done int // the status when it works
	// trouble says what's wrong when the checker stops it.
	trouble string
	// epicID and epicTitle are set when it makes an epic ticket.
	epicID, epicTitle string
}

// addEpic adds the epic ticket for label, and says so in the commit message.
func (l *landing) addEpic(st *state, id, label string) error {
	data, err := renderEpic(id, label, st.cfg.Statuses[0])
	if err != nil {
		return err
	}
	l.files = append(l.files, newFile{id, data})
	l.epicID, l.epicTitle = id, label
	l.msg += ", new epic " + id
	return nil
}

// land takes a change that adds ticket files through a move's last steps: write,
// check, commit, push. If any step stops it, everything goes back as it was. plan
// works out what to make from each try's pull; with no landing it has answered
// itself. When the push is rejected because the remote took an ID meanwhile, or
// now has the epic ticket this would make, it drops its commit and plans again.
// The answer says which ID was taken. Callers hold moveMu.
func (s *Server) land(wt *worktree.Worktree, id string, pull func() error, plan func(*state, *localView) (*landing, int, moveResponse)) (int, moveResponse) {
	first := ""
	for try := 0; try < createTries; try++ {
		st, code, res := s.pullAndLoad(wt, id, pull)
		if st == nil {
			return code, res
		}
		// A try after a lost ID only rebases, since the rejected push's pull
		// has just fetched.
		pull = wt.Rebase
		l, code, res := plan(st, s.local(st.cfg))
		if l == nil {
			return code, res
		}
		if first == "" {
			first = l.id
		}
		taken := ""
		if l.id != first {
			taken = first
		}
		failed := func(code int, res moveResponse) (int, moveResponse) {
			res.IDTaken = taken
			return code, res
		}

		var news, rels []string
		for _, f := range l.files {
			rels = append(rels, path.Join(st.cfg.TicketsDir, f.id+".md"))
			news = append(news, filepath.Join(st.cfg.Repo, filepath.FromSlash(rels[len(rels)-1])))
		}
		removeNew := func() {
			for _, f := range news {
				_ = os.Remove(f)
			}
		}
		for i, f := range l.files {
			if _, err := os.Lstat(news[i]); err == nil {
				for _, g := range news[:i] {
					_ = os.Remove(g)
				}
				return fail(http.StatusConflict, "%s is there already, though no ticket has that ID", rels[i])
			}
			if err := os.WriteFile(news[i], f.data, 0o644); err != nil {
				removeNew()
				return fail(http.StatusInternalServerError, "%v", err)
			}
		}
		edited, editedRels, restore, code, res := editFiles(st, l.edits, l.raw...)
		undo := func() {
			removeNew()
			restore()
		}
		if code != 0 {
			removeNew()
			return code, res
		}
		rels = append(rels, editedRels...)

		added, err := problemsAdded(st, rels...)
		if err != nil {
			undo()
			return fail(http.StatusInternalServerError, "can't check the ticket: %v", err)
		}
		if len(added) > 0 {
			undo()
			code, res := fail(http.StatusUnprocessableEntity, "%s: %s", l.id, l.trouble)
			res.Problems = added
			return code, res
		}
		if err := wt.CommitNew(append(slices.Clone(news), edited...), s.commitMessage(l.msg)); err != nil {
			undo()
			return fail(http.StatusBadGateway, "can't commit: %v", err)
		}

		// drop takes back the commit, for the next try.
		drop := func() (int, moveResponse, bool) {
			if derr := wt.DropHead(); derr != nil {
				code, res := fail(http.StatusInternalServerError, "%s was taken on the remote, and the commit can't be dropped: %v", l.id, derr)
				return code, res, false
			}
			return 0, moveResponse{}, true
		}
		if st.cfg.NoPush {
			head, _ := wt.Head()
			return s.answer(l.id, l.done, moveResponse{Commit: head, IDTaken: taken, NewEpic: l.epicID})
		}
		if err := s.tryPush(wt); err != nil {
			perr := wt.Pull()
			switch {
			case errors.Is(perr, worktree.ErrConflict) && slices.ContainsFunc(news, wt.RemoteHas):
				// The remote has a file with one of these IDs now: try the next.
				if code, res, ok := drop(); !ok {
					return code, res
				}
				continue
			case errors.Is(perr, worktree.ErrConflict):
				// Something else conflicts, such as a move not pushed
				// earlier: keep it all, the new tickets too.
				return failed(s.setAside(wt, l.id, http.StatusConflict, "moves that weren't pushed earlier conflict with the remote", nil))
			case perr != nil:
				return failed(s.unpushed(wt, l.id, fmt.Errorf("%v\nthen can't pull: %v", err, perr)))
			}
			// The rebase was clean, but the remote's changes may still clash, as
			// a ticket with one of these IDs in another file, or the same epic.
			now, rerr := s.refresh()
			if rerr != nil {
				return failed(s.unpushed(wt, l.id, rerr))
			}
			if slices.ContainsFunc(l.files, func(f newFile) bool { return sameID(now, f.id) > 1 }) || epicsTitled(now, l.epicTitle) > 1 {
				if code, res, ok := drop(); !ok {
					return code, res
				}
				continue
			}
			if who := noLongerHolds(now, l.edits); who != "" {
				return failed(s.setAside(wt, l.id, http.StatusConflict, fmt.Sprintf("%s changed on the remote during the edit", who), nil))
			}
			if added := newProblems(st.problem, now.problem, rels...); len(added) > 0 {
				return failed(s.setAside(wt, l.id, http.StatusUnprocessableEntity,
					fmt.Sprintf("%s: with the remote's changes, %s", l.id, l.trouble), added))
			}
			if err := s.tryPush(wt); err != nil {
				return failed(s.unpushed(wt, l.id, err))
			}
		}
		head, _ := wt.Head()
		return s.answer(l.id, l.done, moveResponse{Pushed: true, Commit: head, IDTaken: taken, NewEpic: l.epicID})
	}
	return fail(http.StatusConflict, "others took %d IDs in a row on the remote; try again", createTries)
}

// needsEpic says whether setting a ticket's epic to label should make an epic
// ticket: no epic ticket has that title, and no ticket but except, the one being
// edited, carries it. A label already on other tickets stays a plain one. It goes
// by the tickets as the board shows them, with the clone's changes. With id_pattern
// set, sprintdown can't pick an ID, so the label is saved with no epic ticket.
func needsEpic(st *state, loc *localView, label, except string) bool {
	if label == "" || st.cfg.IDPattern != "" {
		return false
	}
	for _, x := range loc.shown(st.board.Tickets) {
		if x.IsEpic() {
			if x.Title == label {
				return false
			}
		} else if x.Epic == label && x.ID != except {
			return false
		}
	}
	return true
}

// epicsTitled counts the epic tickets with this title.
func epicsTitled(st *state, title string) int {
	n := 0
	for i := range st.board.Tickets {
		if t := &st.board.Tickets[i]; t.IsEpic() && t.Title == title {
			n++
		}
	}
	return n
}

// editWithNewEpic sets a ticket's epic to a label nothing has yet, and makes its
// epic ticket in the same commit. If the epic ticket turns up on the remote first,
// only the label is set. The caller has just pulled.
func (s *Server) editWithNewEpic(wt *worktree.Worktree, id string, c change) (int, moveResponse) {
	msg := fmt.Sprintf("%s: %s %s → %s", id, c.field, plain(c.from), plain(c.to))
	label, _ := c.to.(string)
	noPull := func() error { return nil }
	return s.land(wt, id, noPull, func(st *state, loc *localView) (*landing, int, moveResponse) {
		t, code, res := s.changeable(st, id, c)
		if t == nil {
			return nil, code, res
		}
		edits := []fileEdit{{t, []fieldChange{{c.field, c.to}}}}
		if !needsEpic(st, loc, label, id) {
			code, res := s.apply(wt, st, id, c.noun, msg, edits)
			return nil, code, res
		}
		l := &landing{id: id, edits: edits, msg: msg, done: http.StatusOK, trouble: "the edit would break the ticket"}
		if err := l.addEpic(st, nextIDs(st, loc, 1)[0], label); err != nil {
			code, res := fail(http.StatusUnprocessableEntity, "%v", err)
			return nil, code, res
		}
		return l, 0, moveResponse{}
	})
}

// renameEpic changes an epic ticket's title and the epic line of every ticket with
// the old label, done and cancelled ones too, all in one commit, or nothing. st is
// what the first steps loaded. Callers hold moveMu.
func (s *Server) renameEpic(wt *worktree.Worktree, st *state, epic *tickets.Ticket, c change) (int, moveResponse) {
	old, _ := c.from.(string)
	title, _ := c.to.(string)
	loc := s.local(st.cfg)

	own := []fieldChange{{"title", title}}
	var edits []fileEdit
	var lines []string
	for i := range st.board.Tickets {
		t := &st.board.Tickets[i]
		if t.Epic != old {
			continue
		}
		if t.Path == epic.Path {
			own = append(own, fieldChange{"epic", title})
			continue
		}
		if why := loc.differs(t); why != "" {
			return fail(http.StatusConflict, "can't rename the epic: %s", why)
		}
		edits = append(edits, fileEdit{t, []fieldChange{{"epic", title}}})
		lines = append(lines, fmt.Sprintf("%s: epic %s → %s", t.ID, plain(old), plain(title)))
	}
	edits = append([]fileEdit{{epic, own}}, edits...)

	// What the clone has counts too, as a ticket only there that has either label.
	titled := false
	var carrying []string
	for _, x := range loc.shown(st.board.Tickets) {
		switch {
		case x.Epic == old && x.marked() && x.Path != epic.Path:
			return fail(http.StatusConflict, "can't rename the epic: %s has the label and is changed in your clone, not pushed yet", x.ID)
		case x.IsEpic():
			titled = titled || (x.Title == title && x.Path != epic.Path)
		case x.Epic == title:
			carrying = append(carrying, x.ID)
		}
	}
	// With an epic ticket of that title, the checker stops it below.
	if !titled && len(carrying) > 0 {
		return fail(http.StatusConflict, "can't rename the epic: %s already carrying the label %s, so a rename would merge them in",
			strings.Join(carrying, ", ")+map[bool]string{true: " is", false: " are"}[len(carrying) == 1], strconv.Quote(title))
	}

	msg := fmt.Sprintf("%s: rename epic %s → %s", epic.ID, strconv.Quote(old), strconv.Quote(title))
	if len(lines) > 0 {
		msg += "\n\n" + strings.Join(lines, "\n")
	}
	return s.apply(wt, st, epic.ID, "rename", msg, edits)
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

// nextIDs are the next n free IDs: from the highest ticket number plus one, with
// the ID prefix: of the
// board's tickets, by ID, of every file in the tickets dir, by name, even
// one that isn't a ticket, and of the files the user's clone has that aren't
// pushed, so a ticket created here doesn't take an ID the user's own new
// ticket has.
func nextIDs(st *state, loc *localView, n int) []string {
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
	ids := make([]string, n)
	for i := range ids {
		ids[i] = prefix + strconv.Itoa(high+1+i)
	}
	return ids
}

// renderEpic writes a new epic ticket's file: no body, in the backlog, with the
// color the page already shows for the label, so its pill doesn't change.
func renderEpic(id, title, status string) ([]byte, error) {
	data := []byte("---\nid: " + id + "\ntitle: \"\"\n---\n")
	for _, f := range [][2]string{
		{"title", title}, {"status", status}, {"sprint", tickets.Backlog}, {"type", "epic"}, {"color", tickets.EpicColor(title)},
	} {
		var err error
		if data, err = tickets.EditField(data, f[0], f[1]); err != nil {
			return nil, err
		}
	}
	return data, nil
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
	return tickets.EditField(data, "body", req.Body)
}
