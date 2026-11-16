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
// answer listed.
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
			code, res = s.undoChange(wt, st, u)
		} else {
			code, res = s.undoSprints(wt, st, u)
		}
	}
	writeJSON(w, code, res)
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

// undoChange puts back what a move, a placing or an edit wrote, in one commit
// that names it, with each line it puts back.
func (s *Server) undoChange(wt *worktree.Worktree, st *state, u undoInfo) (int, moveResponse) {
	edits, code, res := s.undoEdits(st, u.Tickets)
	if code != 0 {
		return code, res
	}
	var lines []string
	for _, c := range u.Tickets {
		lines = append(lines, fmt.Sprintf("%s: %s %s → %s", c.ID, c.Field, plain(c.To), plain(c.From)))
	}
	msg := "Undo " + u.Subject + "\n\n" + strings.Join(lines, "\n")
	return s.apply(wt, st, u.Tickets[0].ID, "undo", msg, edits)
}
