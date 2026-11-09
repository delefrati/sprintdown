package server

import (
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"time"

	"sprintdown/internal/tickets"
	"sprintdown/internal/worktree"
)

// sprintSeen is a sprint as the page showed it, with its state as of today. If
// it's not what the file says now, the action is a conflict.
type sprintSeen struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	Start  string `json:"start"`
	End    string `json:"end"`
	Goal   string `json:"goal"`
}

// sprintRunRequest is the body of POST /api/sprints/run: close a sprint, start the
// next one, or both. The dates are worked out on the page, which shows them.
type sprintRunRequest struct {
	Seen  []sprintSeen `json:"seen"`
	Close *struct {
		Number int    `json:"number"`
		End    string `json:"end"`
	} `json:"close"`
	Next *struct {
		Number  int    `json:"number"`
		Planned bool   `json:"planned"`
		Start   string `json:"start"`
		End     string `json:"end"`
		Goal    string `json:"goal"`
	} `json:"next"`
	// OpenTo is where the closing sprint's open tickets go.
	OpenTo string `json:"open_to"`
	// Pick is the backlog tickets to add to the sprint that starts, in order.
	Pick []string `json:"pick"`
}

// sprintFieldChange is one field of the sprints file an action changed. "" is a
// field that isn't there.
type sprintFieldChange struct {
	Number int    `json:"number"`
	Field  string `json:"field"`
	From   string `json:"from"`
	To     string `json:"to"`
}

// ticketFieldChange is one field of a ticket an action changed.
type ticketFieldChange struct {
	ID    string `json:"id"`
	Field string `json:"field"`
	From  any    `json:"from"`
	To    any    `json:"to"`
}

// sprintUndo is what an action changed, which its answer lists and the page sends
// back to undo it, so the server can check it all still holds what the action wrote.
type sprintUndo struct {
	Action string `json:"action"` // start or close
	Number int    `json:"number"`
	// Added is the sprint the action added, 0 for none.
	Added   int                 `json:"added,omitempty"`
	Sprints []sprintFieldChange `json:"sprints"`
	Tickets []ticketFieldChange `json:"tickets"`
}

// handleSprintRun is POST /api/sprints/run.
func (s *Server) handleSprintRun(w http.ResponseWriter, r *http.Request) {
	wt := s.openWorktree(w, "sprints can't change")
	if wt == nil {
		return
	}
	var req sprintRunRequest
	if err := decode(w, r, 1<<20, &req); err != nil || (req.Close == nil && req.Next == nil) {
		writeJSON(w, http.StatusBadRequest, moveResponse{Error: "bad sprint change: send a sprint to close or one to start"})
		return
	}
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	st, code, res := s.pullAndLoad(wt, "", wt.Pull)
	if st != nil {
		code, res = s.runSprints(wt, st, req)
	}
	writeJSON(w, code, res)
}

// sawSprints says how the sprints the page showed differ from the file, or "".
func (s *Server) sawSprints(st *state, seen []sprintSeen) string {
	today := s.Now()
	for _, want := range seen {
		sp := findSprint(st, want.Number)
		if sp == nil {
			return fmt.Sprintf("sprint %d isn't in the sprints file any more", want.Number)
		}
		got := sprintSeen{sp.Number, sp.StateOn(today), tickets.SprintField(*sp, "start"), tickets.SprintField(*sp, "end"), sp.Goal}
		if got != want {
			return fmt.Sprintf("sprint %d changed since the page read it", want.Number)
		}
	}
	return ""
}

func findSprint(st *state, number int) *tickets.Sprint {
	for i := range st.board.Sprints {
		if st.board.Sprints[i].Number == number {
			return &st.board.Sprints[i]
		}
	}
	return nil
}

// goalSuffix is what a sprint's commit message ends with.
func goalSuffix(goal string) string {
	if goal == "" {
		return ""
	}
	return " - " + goal
}

// isDate says whether s is a date as the sprints file has them.
func isDate(s string) bool {
	_, err := time.Parse(time.DateOnly, s)
	return err == nil
}

// runSprints works out an action's lines, and makes them in one commit. Callers hold
// moveMu.
func (s *Server) runSprints(wt *worktree.Worktree, st *state, req sprintRunRequest) (int, moveResponse) {
	if why := s.sawSprints(st, req.Seen); why != "" {
		return fail(http.StatusConflict, "%s, so nothing changed: look again", why)
	}
	today := s.Now()
	var active, closing, next *tickets.Sprint
	var planned *tickets.Sprint
	last := 0
	for i := range st.board.Sprints {
		sp := &st.board.Sprints[i]
		last = max(last, sp.Number)
		switch sp.StateOn(today) {
		case tickets.SprintActive:
			active = sp
		case tickets.SprintPlanned:
			if planned == nil || sp.Start.Before(planned.Start) {
				planned = sp
			}
		}
	}

	if req.Close != nil {
		closing = findSprint(st, req.Close.Number)
		if closing == nil || closing.StateOn(today) != tickets.SprintActive {
			return fail(http.StatusConflict, "sprint %d isn't running, so it can't be closed", req.Close.Number)
		}
		if !isDate(req.Close.End) || req.Close.End < tickets.SprintField(*closing, "start") {
			return fail(http.StatusBadRequest, "bad sprint change: sprint %d can't end on %q", closing.Number, req.Close.End)
		}
	} else if active != nil {
		return fail(http.StatusConflict, "sprint %d is running: close it first", active.Number)
	}
	if n := req.Next; n != nil {
		if !isDate(n.Start) || !isDate(n.End) || n.End < n.Start {
			return fail(http.StatusBadRequest, "bad sprint change: sprint %d can't run from %q to %q", n.Number, n.Start, n.End)
		}
		if n.Planned {
			next = findSprint(st, n.Number)
			if next == nil || next.StateOn(today) != tickets.SprintPlanned {
				return fail(http.StatusConflict, "sprint %d isn't planned any more, so it can't be started", n.Number)
			}
		} else if n.Number != last+1 {
			return fail(http.StatusConflict, "the next new sprint is %d, not %d: look again", last+1, n.Number)
		}
	}

	// Who moves, and where.
	var moved []movedTicket
	if closing != nil {
		number := strconv.Itoa(closing.Number)
		allowed := []string{tickets.Backlog}
		if req.Next != nil {
			allowed = append(allowed, strconv.Itoa(req.Next.Number))
		} else if planned != nil {
			allowed = append(allowed, strconv.Itoa(planned.Number))
		}
		var open []*tickets.Ticket
		for i := range st.board.Tickets {
			t := &st.board.Tickets[i]
			if t.Sprint == number && !t.IsEpic() && !st.cfg.IsCancelled(t.Status) && !slices.Contains(st.cfg.DoneStatuses, t.Status) {
				open = append(open, t)
			}
		}
		if len(open) > 0 && !slices.Contains(allowed, req.OpenTo) {
			return fail(http.StatusBadRequest, "bad sprint change: sprint %d's open tickets can't go to %q", closing.Number, req.OpenTo)
		}
		slices.SortFunc(open, tickets.CompareRank)
		for _, t := range open {
			moved = append(moved, movedTicket{t, req.OpenTo})
		}
	}
	for _, id := range req.Pick {
		if req.Next == nil {
			return fail(http.StatusBadRequest, "bad sprint change: tickets are only picked for a sprint that starts")
		}
		t, ok := st.byID[id]
		if !ok || t.Sprint != tickets.Backlog || t.IsEpic() || st.cfg.IsCancelled(t.Status) {
			return fail(http.StatusConflict, "%s can't be picked: it isn't in the backlog any more", id)
		}
		moved = append(moved, movedTicket{t, strconv.Itoa(req.Next.Number)})
	}

	loc := s.local(st.cfg)
	for _, m := range moved {
		if why := loc.differs(m.t); why != "" {
			return fail(http.StatusConflict, "can't move %s: %s", m.t.ID, why)
		}
	}

	// The sprints file's lines.
	undo := &sprintUndo{Tickets: []ticketFieldChange{}, Sprints: []sprintFieldChange{}}
	file := filepath.Join(st.cfg.Repo, filepath.FromSlash(st.cfg.SprintsFile))
	data, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return fail(http.StatusInternalServerError, "%v", err)
	}
	set := func(sp *tickets.Sprint, field, to string) error {
		from := tickets.SprintField(*sp, field)
		if from == to {
			return nil
		}
		out, err := tickets.SetSprintField(data, sp.Number, field, to)
		if err != nil {
			return err
		}
		data = out
		undo.Sprints = append(undo.Sprints, sprintFieldChange{sp.Number, field, from, to})
		return nil
	}

	// A file with no states yet gets them all at once, by number, as /next-sprint
	// gives them.
	noStates := !slices.ContainsFunc(st.board.Sprints, func(sp tickets.Sprint) bool { return sp.State != "" })
	pivot := 0
	if req.Next != nil {
		pivot = req.Next.Number
	} else {
		pivot = closing.Number + 1 // everything up to the one closing is closed
	}
	for i := range st.board.Sprints {
		sp := &st.board.Sprints[i]
		var to string
		switch {
		case req.Next != nil && sp.Number == req.Next.Number:
			to = tickets.SprintActive
		case closing != nil && sp.Number == closing.Number:
			to = tickets.SprintClosed
		case !noStates:
			continue
		case sp.Number < pivot:
			to = tickets.SprintClosed
		default:
			to = tickets.SprintPlanned
		}
		if err := set(sp, "state", to); err != nil {
			return fail(http.StatusUnprocessableEntity, "%v", err)
		}
	}
	if closing != nil {
		if err := set(closing, "end", req.Close.End); err != nil {
			return fail(http.StatusUnprocessableEntity, "%v", err)
		}
	}
	if next != nil {
		for _, f := range [][2]string{{"start", req.Next.Start}, {"end", req.Next.End}, {"goal", req.Next.Goal}} {
			if err := set(next, f[0], f[1]); err != nil {
				return fail(http.StatusUnprocessableEntity, "%v", err)
			}
		}
	}
	if n := req.Next; n != nil && !n.Planned {
		start, _ := time.Parse(time.DateOnly, n.Start)
		end, _ := time.Parse(time.DateOnly, n.End)
		if data, err = tickets.AddSprint(data, tickets.Sprint{Number: n.Number, Start: start, End: end, State: tickets.SprintActive, Goal: n.Goal}); err != nil {
			return fail(http.StatusUnprocessableEntity, "%v", err)
		}
		undo.Added = n.Number
		for _, f := range [][2]string{{"start", n.Start}, {"end", n.End}, {"state", tickets.SprintActive}, {"goal", n.Goal}} {
			undo.Sprints = append(undo.Sprints, sprintFieldChange{n.Number, f[0], "", f[1]})
		}
	}

	// The tickets' lines.
	edits := moveTickets(st, moved, undo)

	// The message.
	var msg string
	if req.Next != nil {
		undo.Action, undo.Number = "start", req.Next.Number
		msg = fmt.Sprintf("Sprint %d: start%s", req.Next.Number, goalSuffix(req.Next.Goal))
	} else {
		undo.Action, undo.Number = "close", closing.Number
		msg = fmt.Sprintf("Sprint %d: close%s", closing.Number, goalSuffix(closing.Goal))
	}
	code, res := s.apply(wt, st, fmt.Sprintf("Sprint %d", undo.Number), "sprint change", msg, edits, rawFile{st.cfg.SprintsFile, data})
	if code == http.StatusOK || res.Commit != "" {
		res.Undo = undo
	}
	return code, res
}

// movedTicket is a ticket an action sends to another sprint or the backlog.
type movedTicket struct {
	t  *tickets.Ticket
	to string
}

// moveTickets is the lines each moved ticket changes: its sprint, and when it has a
// rank that wouldn't put it at the bottom of its new list, its rank too, as a drop
// on a sprint does. A ticket with no rank already sorts below the ranked ones. Each
// goes into undo.
func moveTickets(st *state, moved []movedTicket, undo *sprintUndo) []fileEdit {
	cards := make([]*tickets.Ticket, len(moved))
	for i, m := range moved {
		cards[i] = m.t
	}
	highest := map[string]*float64{}
	var edits []fileEdit
	for _, m := range moved {
		kind, key := "column", m.to+"\x00"+m.t.Status
		if m.to == tickets.Backlog {
			kind, key = "sprint", m.to
		}
		high, seen := highest[key]
		if !seen {
			for _, x := range placeList(st, cards, kind, placeTo{Status: m.t.Status, Sprint: m.to}) {
				if x.Rank != nil && (high == nil || *x.Rank > *high) {
					high = x.Rank
				}
			}
		}
		changes := []fieldChange{{"sprint", m.to}}
		undo.Tickets = append(undo.Tickets, ticketFieldChange{m.t.ID, "sprint", m.t.Sprint, m.to})
		if m.t.Rank != nil {
			rank := *m.t.Rank
			if high != nil && rank <= *high {
				rank = math.Floor(*high) + 1
				changes = append(changes, fieldChange{"rank", rank})
				undo.Tickets = append(undo.Tickets, ticketFieldChange{m.t.ID, "rank", *m.t.Rank, rank})
			}
			high = &rank
		}
		highest[key] = high
		edits = append(edits, fileEdit{m.t, changes})
	}
	return edits
}

// handleSprintReopen is POST /api/sprints/reopen with the sprint as the page saw it.
func (s *Server) handleSprintReopen(w http.ResponseWriter, r *http.Request) {
	wt := s.openWorktree(w, "sprints can't change")
	if wt == nil {
		return
	}
	var seen sprintSeen
	if err := decode(w, r, 4<<10, &seen); err != nil || seen.Number == 0 {
		writeJSON(w, http.StatusBadRequest, moveResponse{Error: "bad sprint change: send the sprint to reopen"})
		return
	}
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	st, code, res := s.pullAndLoad(wt, "", wt.Pull)
	if st != nil {
		code, res = s.reopenSprint(wt, st, seen)
	}
	writeJSON(w, code, res)
}

// reopenSprint makes the last closed sprint active again, changing only its state.
func (s *Server) reopenSprint(wt *worktree.Worktree, st *state, seen sprintSeen) (int, moveResponse) {
	if why := s.sawSprints(st, []sprintSeen{seen}); why != "" {
		return fail(http.StatusConflict, "%s, so nothing changed: look again", why)
	}
	today := s.Now()
	sp := findSprint(st, seen.Number)
	for i := range st.board.Sprints {
		x := &st.board.Sprints[i]
		switch x.StateOn(today) {
		case tickets.SprintActive:
			return fail(http.StatusConflict, "sprint %d is active, so sprint %d can't be reopened: close it first", x.Number, sp.Number)
		case tickets.SprintClosed:
			if x.Number > sp.Number {
				return fail(http.StatusConflict, "only the last closed sprint can be reopened, which is sprint %d or later", x.Number)
			}
		}
	}
	if sp.StateOn(today) != tickets.SprintClosed {
		return fail(http.StatusConflict, "sprint %d isn't closed, so it can't be reopened", sp.Number)
	}
	file := filepath.Join(st.cfg.Repo, filepath.FromSlash(st.cfg.SprintsFile))
	data, err := os.ReadFile(file)
	if err != nil {
		return fail(http.StatusInternalServerError, "%v", err)
	}
	if data, err = tickets.SetSprintField(data, sp.Number, "state", tickets.SprintActive); err != nil {
		return fail(http.StatusUnprocessableEntity, "%v", err)
	}
	return s.apply(wt, st, fmt.Sprintf("Sprint %d", sp.Number), "sprint change",
		fmt.Sprintf("Sprint %d: reopen%s", sp.Number, goalSuffix(sp.Goal)), nil, rawFile{st.cfg.SprintsFile, data})
}

// handleSprintUndo is POST /api/sprints/undo with what the action's answer listed.
func (s *Server) handleSprintUndo(w http.ResponseWriter, r *http.Request) {
	wt := s.openWorktree(w, "sprints can't change")
	if wt == nil {
		return
	}
	var u sprintUndo
	if err := decode(w, r, 1<<20, &u); err != nil || (u.Action != "start" && u.Action != "close") {
		writeJSON(w, http.StatusBadRequest, moveResponse{Error: "bad undo: send what the action's answer listed"})
		return
	}
	for _, c := range u.Sprints {
		if !slices.Contains([]string{"state", "start", "end", "goal"}, c.Field) {
			writeJSON(w, http.StatusBadRequest, moveResponse{Error: "bad undo: a sprint's " + c.Field + " isn't something an action changes"})
			return
		}
	}
	for _, c := range u.Tickets {
		if c.Field != "sprint" && c.Field != "rank" {
			writeJSON(w, http.StatusBadRequest, moveResponse{Error: "bad undo: a ticket's " + c.Field + " isn't something an action changes"})
			return
		}
	}
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	st, code, res := s.pullAndLoad(wt, "", wt.Pull)
	if st != nil {
		code, res = s.undoSprints(wt, st, u)
	}
	writeJSON(w, code, res)
}

// undoSprints puts back the lines an action changed, if they still hold what it wrote.
func (s *Server) undoSprints(wt *worktree.Worktree, st *state, u sprintUndo) (int, moveResponse) {
	conflict := func(format string, args ...any) (int, moveResponse) {
		return fail(http.StatusConflict, "can't undo: "+format+", so nothing changed", args...)
	}
	sp := findSprint(st, u.Number)
	if sp == nil {
		return conflict("sprint %d isn't in the sprints file any more", u.Number)
	}
	goal := sp.Goal
	for _, c := range u.Sprints {
		x := findSprint(st, c.Number)
		if x == nil {
			return conflict("sprint %d isn't in the sprints file any more", c.Number)
		}
		if tickets.SprintField(*x, c.Field) != c.To {
			return conflict("sprint %d's %s has changed since", c.Number, c.Field)
		}
	}
	loc := s.local(st.cfg)
	moved := map[string]bool{}
	changes := map[string][]fieldChange{}
	var order []string
	for _, c := range u.Tickets {
		t, ok := st.byID[c.ID]
		if !ok {
			return conflict("%s isn't there any more", c.ID)
		}
		if !reflect.DeepEqual(t.Value(c.Field), c.To) {
			return conflict("%s's %s has changed since", c.ID, c.Field)
		}
		if why := loc.differs(t); why != "" {
			return conflict("%s", why)
		}
		if c.Field == "sprint" {
			moved[c.ID] = true
		}
		if _, seen := changes[c.ID]; !seen {
			order = append(order, c.ID)
		}
		changes[c.ID] = append(changes[c.ID], fieldChange{c.Field, c.From})
	}
	if u.Added != 0 {
		number := strconv.Itoa(u.Added)
		for i := range st.board.Tickets {
			if t := &st.board.Tickets[i]; t.Sprint == number && !moved[t.ID] {
				return conflict("%s has been added to sprint %d, which this would remove", t.ID, u.Added)
			}
		}
	}

	file := filepath.Join(st.cfg.Repo, filepath.FromSlash(st.cfg.SprintsFile))
	data, err := os.ReadFile(file)
	if err != nil {
		return fail(http.StatusInternalServerError, "%v", err)
	}
	for _, c := range u.Sprints {
		if c.Number == u.Added {
			continue
		}
		if data, err = tickets.SetSprintField(data, c.Number, c.Field, c.From); err != nil {
			return fail(http.StatusUnprocessableEntity, "%v", err)
		}
	}
	if u.Added != 0 {
		if data, err = tickets.RemoveSprint(data, u.Added); err != nil {
			return fail(http.StatusUnprocessableEntity, "%v", err)
		}
	}
	var edits []fileEdit
	for _, id := range order {
		edits = append(edits, fileEdit{st.byID[id], changes[id]})
	}
	return s.apply(wt, st, fmt.Sprintf("Sprint %d", u.Number), "undo",
		fmt.Sprintf("Sprint %d: undo %s%s", u.Number, u.Action, goalSuffix(goal)), edits, rawFile{st.cfg.SprintsFile, data})
}
