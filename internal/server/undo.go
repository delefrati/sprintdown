package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"sprintdown/internal/tickets"
	"sprintdown/internal/worktree"
)

// undoFields are the ticket fields an undo puts back, for each kind of action:
// a sprint action moves tickets, and a change sets the fields a move, a placing
// or an edit sets. A body isn't one: an edit of it has no undo.
var undoFields = map[string][]string{
	"start":  {"sprint", "rank"},
	"close":  {"sprint", "rank"},
	"change": {"status", "sprint", "rank", "title", "owner", "points", "epic", "depends_on", "color"},
}

// maxSubject is the longest subject an undo takes back.
const maxSubject = 1000

// changeUndo is what a change to tickets wrote, for its answer to list: each
// field's value before and after. It's nil for a change that can't be undone
// this way: one to a body, or one that writes other files too.
func changeUndo(msg string, edits []fileEdit, raw []rawFile) *undoInfo {
	if len(raw) > 0 || len(edits) == 0 {
		return nil
	}
	subject, _, _ := strings.Cut(msg, "\n")
	u := &undoInfo{Action: "change", Subject: subject}
	for _, e := range edits {
		for _, c := range e.changes {
			if !slices.Contains(undoFields["change"], c.field) {
				return nil
			}
			u.Tickets = append(u.Tickets, ticketFieldChange{e.t.ID, c.field, e.t.Value(c.field), c.to})
		}
	}
	return u
}

// handleUndo is POST /api/undo, and POST /api/sprints/undo, with what an action's
// answer listed, or for a redo, what an undo's answer listed.
func (s *Server) handleUndo(w http.ResponseWriter, r *http.Request) {
	wt := s.openWorktree(w, "can't undo")
	if wt == nil {
		return
	}
	var u undoInfo
	if err := decode(w, r, 1<<20, &u); err != nil || undoFields[u.Action] == nil {
		writeJSON(w, http.StatusBadRequest, moveResponse{Error: "bad undo: send what the action's answer listed"})
		return
	}
	if err := u.check(); err != nil {
		writeJSON(w, http.StatusBadRequest, moveResponse{Error: "bad undo: " + err.Error()})
		return
	}
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	st, code, res := s.pullAndLoad(wt, "", wt.Pull)
	if st != nil {
		if u.Action == "change" {
			code, res = s.undoChange(wt, st, u.flipped())
		} else {
			code, res = s.undoSprints(wt, st, u.flipped())
		}
	}
	if u.Redo {
		res.Error = strings.Replace(res.Error, "can't undo:", "can't redo:", 1)
	}
	// Once it's committed, what it wrote is the same lines the other way: sent
	// back, an undo's redoes the change, and a redo's undoes it again.
	if res.Commit != "" || res.Pushed {
		again := u
		again.Redo = !u.Redo
		res.Undo = &again
	}
	writeJSON(w, code, res)
}

// flipped is u with each From and To swapped for a redo, so the steps that put
// back an undo's From make the change again. An undo comes back as it is.
func (u undoInfo) flipped() undoInfo {
	if !u.Redo {
		return u
	}
	f := u
	f.Tickets = make([]ticketFieldChange, len(u.Tickets))
	for i, c := range u.Tickets {
		c.From, c.To = c.To, c.From
		f.Tickets[i] = c
	}
	f.Sprints = make([]sprintFieldChange, len(u.Sprints))
	for i, c := range u.Sprints {
		c.From, c.To = c.To, c.From
		f.Sprints[i] = c
	}
	return f
}

// check checks an undo is one an action could have listed, and reads its ticket
// values as Ticket.Fields has them, as a change's are read.
func (u *undoInfo) check() error {
	for _, c := range u.Sprints {
		if u.Action == "change" || !slices.Contains([]string{"state", "start", "end", "goal"}, c.Field) {
			return fmt.Errorf("a sprint's %s isn't something an action changes", c.Field)
		}
	}
	if u.Action == "change" {
		if len(u.Tickets) == 0 {
			return fmt.Errorf("it changes no ticket")
		}
		if u.Subject == "" || len(u.Subject) > maxSubject || strings.ContainsAny(u.Subject, "\r\n") {
			return fmt.Errorf("the subject must be the change's, on one line")
		}
	}
	for i := range u.Tickets {
		c := &u.Tickets[i]
		if !slices.Contains(undoFields[u.Action], c.Field) {
			return fmt.Errorf("a ticket's %s isn't something an action changes", c.Field)
		}
		for _, v := range []*any{&c.From, &c.To} {
			val, err := fieldValue(c.Field, *v)
			if err != nil {
				return fmt.Errorf("%s's %s: %w", c.ID, c.Field, err)
			}
			*v = val
		}
	}
	return nil
}

// fieldValue reads v, decoded from JSON, as Ticket.Fields has field's value.
func fieldValue(field string, v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	read := editable[field]
	if field == "rank" {
		read = number
	}
	val, err := read(raw)
	if err == nil && val != nil {
		val, err = tickets.Normalize(field, val)
	}
	return val, err
}

// undoEdits is what puts back the ticket fields in changes, once each still holds
// what the action wrote. If one doesn't, or the user's clone changed its ticket and
// hasn't pushed it, nothing changes, and code and res are the answer.
func (s *Server) undoEdits(st *state, changes []ticketFieldChange) (edits []fileEdit, code int, res moveResponse) {
	loc := s.local(st.cfg)
	byID := map[string][]fieldChange{}
	var order []string
	for _, c := range changes {
		t, ok := st.byID[c.ID]
		if !ok {
			code, res = undoConflict("%s isn't there any more", c.ID)
			return nil, code, res
		}
		if now := t.Value(c.Field); !reflect.DeepEqual(now, c.To) {
			code, res = undoConflict("%s's %s has changed since: it's %s now, not %s", c.ID, c.Field, show(now), show(c.To))
			res.Ticket = ticketPtr(t)
			return nil, code, res
		}
		if why := loc.differs(t); why != "" {
			code, res = undoConflict("%s", why)
			return nil, code, res
		}
		if _, seen := byID[c.ID]; !seen {
			order = append(order, c.ID)
		}
		byID[c.ID] = append(byID[c.ID], fieldChange{c.Field, c.From})
	}
	for _, id := range order {
		edits = append(edits, fileEdit{st.byID[id], byID[id]})
	}
	return edits, 0, moveResponse{}
}

// undoConflict is the answer to an undo that no longer holds.
func undoConflict(format string, args ...any) (int, moveResponse) {
	return fail(http.StatusConflict, "can't undo: "+format+", so nothing changed", args...)
}

// undoChange puts back what a move, a placing or an edit wrote, or for a redo,
// flipped, writes it again, in one commit that names the change, with each line it
// writes.
func (s *Server) undoChange(wt *worktree.Worktree, st *state, u undoInfo) (int, moveResponse) {
	edits, code, res := s.undoEdits(st, u.Tickets)
	if code != 0 {
		return code, res
	}
	var lines []string
	for _, c := range u.Tickets {
		lines = append(lines, fmt.Sprintf("%s: %s %s → %s", c.ID, c.Field, plain(c.To), plain(c.From)))
	}
	verb := "Undo"
	if u.Redo {
		verb = "Redo"
	}
	msg := verb + " " + u.Subject + "\n\n" + strings.Join(lines, "\n")
	return s.apply(wt, st, u.Tickets[0].ID, "undo", msg, edits)
}
