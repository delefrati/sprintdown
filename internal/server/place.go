package server

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"sprintdown/internal/tickets"
	"sprintdown/internal/worktree"
)

// placeRequest is the body of POST /api/tickets/{id}/place: drop a card at a
// place in a list, which may be in another column or sprint.
//
// From is the ticket as the page showed it, and To its status and sprint after
// the drop. List says which list the place is in: "column", the tickets of To's
// sprint and status, or "sprint", all of To's sprint's. After and Before are the
// cards the page showed above and below the drop, either of them "" for none.
// With neither, no place was chosen.
//
// The page sends neighbours rather than a rank, so the server works the rank
// out from the tickets as they are after the pull.
type placeRequest struct {
	From   placeFrom `json:"from"`
	To     placeTo   `json:"to"`
	List   string    `json:"list"`
	After  string    `json:"after"`
	Before string    `json:"before"`
}

// placeFrom is a ticket as the page showed it.
type placeFrom struct {
	Status string   `json:"status"`
	Sprint string   `json:"sprint"`
	Rank   *float64 `json:"rank"`
}

// placeTo is the status and sprint a ticket has after a drop.
type placeTo struct {
	Status string `json:"status"`
	Sprint string `json:"sprint"`
}

// checkList checks a request's list.
func checkList(list string) error {
	if list != "column" && list != "sprint" {
		return fmt.Errorf(`list must be "column" or "sprint", not %q`, list)
	}
	return nil
}

// checkCard reads a card's values as Ticket.Fields has them.
func checkCard(from *placeFrom, to *placeTo) error {
	if to.Status == "" || to.Sprint == "" {
		return fmt.Errorf("to must have a status and a sprint")
	}
	if strings.ContainsAny(to.Status, "\r\n") {
		return fmt.Errorf("status must be a single line, not %q", to.Status)
	}
	sprint, err := tickets.Normalize("sprint", to.Sprint)
	if err != nil {
		return err
	}
	to.Sprint = sprint.(string)
	from.Sprint = tickets.NormalizeSprint(from.Sprint)
	return nil
}

// check reads the request's values as Ticket.Fields has them.
func (req *placeRequest) check(id string) error {
	if err := checkList(req.List); err != nil {
		return err
	}
	if err := checkCard(&req.From, &req.To); err != nil {
		return err
	}
	if req.After == id || req.Before == id {
		return fmt.Errorf("%s can't be its own neighbour", id)
	}
	if req.After != "" && req.After == req.Before {
		return fmt.Errorf("%s can't be both above and below", req.After)
	}
	return nil
}

// handlePlace is POST /api/tickets/{id}/place.
func (s *Server) handlePlace(w http.ResponseWriter, r *http.Request) {
	wt := s.openWorktree(w, "moves are off")
	if wt == nil {
		return
	}
	id := r.PathValue("id")
	var req placeRequest
	err := decode(w, r, 1<<16, &req)
	if err == nil {
		err = req.check(id)
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, moveResponse{Error: "bad move: " + err.Error()})
		return
	}

	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	code, res := s.place(wt, id, req)
	writeJSON(w, code, res)
}

// place takes a move's steps, with the ranks worked out after the pull. See
// tickets.Place for what it changes.
func (s *Server) place(wt *worktree.Worktree, id string, req placeRequest) (int, moveResponse) {
	// 1. Pull.
	st, code, res := s.pullAndLoad(wt, id, wt.Pull)
	if st == nil {
		return code, res
	}
	t, ok := st.byID[id]
	if !ok || !st.cfg.IDRegexp.MatchString(id) {
		return fail(http.StatusNotFound, "no ticket %s", id)
	}
	loc := s.local(st.cfg)
	if why := loc.differs(t); why != "" {
		return fail(http.StatusConflict, "%s", why)
	}

	// 2. The ticket and the neighbours must still be what the page showed.
	conflict := func(format string, args ...any) (int, moveResponse) {
		code, res := fail(http.StatusConflict, format, args...)
		res.Ticket = ticketPtr(t)
		return code, res
	}
	if why := changedFrom(t, req.From); why != "" {
		return conflict("%s", why)
	}
	list := placeList(st, []*tickets.Ticket{t}, req.List, req.To)
	at, chosen, why := placeIndex(list, req.After, req.Before)
	if why != "" {
		return conflict("%s can't go there: %s. Look at the list again", id, why)
	}
	if !chosen {
		at = tickets.BelowRanked(list, t)
	}

	// What to change: the ticket's own lines, then any other ticket's rank.
	var own []fieldChange
	var words, others []string
	set := func(field string, from, to any) {
		own = append(own, fieldChange{field, to})
		words = append(words, fmt.Sprintf("%s %s → %s", field, plain(from), plain(to)))
	}
	if req.To.Status != t.Status {
		set("status", orNil(t.Status), req.To.Status)
	}
	if req.To.Sprint != t.Sprint {
		set("sprint", orNil(t.Sprint), req.To.Sprint)
	}
	var edits []fileEdit
	for _, r := range tickets.Place(list, t, at) {
		if r.Ticket == t {
			set("rank", rankValue(t.Rank), r.Rank)
			continue
		}
		// A rank written over the user's own edit would race with it, as a move
		// would.
		if why := loc.differs(r.Ticket); why != "" {
			return fail(http.StatusConflict, "%s can't go there without ranking the card above it: %s", id, why)
		}
		edits = append(edits, fileEdit{r.Ticket, []fieldChange{{"rank", r.Rank}}})
		others = append(others, r.Ticket.ID)
	}
	if len(own) > 0 {
		edits = append([]fileEdit{{t, own}}, edits...)
	}
	if len(edits) == 0 {
		return s.answer(id, http.StatusOK, moveResponse{Pushed: true}) // already there
	}
	if len(others) > 0 {
		words = append(words, "ranks "+strings.Join(others, ", "))
	}

	// Steps 3 to 6.
	return s.apply(wt, st, id, "move", id+": "+strings.Join(words, ", "), edits)
}

// changedFrom says how t isn't what the page showed, or "" when it is.
func changedFrom(t *tickets.Ticket, from placeFrom) string {
	for _, shown := range []fieldChange{
		{"status", orNil(from.Status)},
		{"sprint", orNil(from.Sprint)},
		{"rank", rankValue(from.Rank)},
	} {
		if now := t.Value(shown.field); !reflect.DeepEqual(now, shown.to) {
			return fmt.Sprintf("%s changed: its %s is %s now, not %s", t.ID, shown.field, show(now), show(shown.to))
		}
	}
	return ""
}

// orNil is a text field's value as Ticket.Fields has it.
func orNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// rankValue is a rank as Ticket.Fields has it.
func rankValue(r *float64) any {
	if r == nil {
		return nil
	}
	return *r
}

// placeList is the tickets of the list that to is in, without moved, in order:
// the tickets of that sprint and status for "column", or all of that sprint's for
// "sprint". Tickets with no ID, or with an ID another ticket has first, can't be
// written, so they aren't in it. Neither are cancelled ones: the page doesn't
// list them with the others, so a drop leaves them as they are.
func placeList(st *state, moved []*tickets.Ticket, kind string, to placeTo) []*tickets.Ticket {
	var list []*tickets.Ticket
	for _, x := range st.byID {
		if !slices.Contains(moved, x) && !st.cfg.IsCancelled(x.Status) && !x.IsEpic() && x.Sprint == to.Sprint && (kind == "sprint" || x.Status == to.Status) {
			list = append(list, x)
		}
	}
	slices.SortFunc(list, tickets.CompareRank)
	return list
}

// placeIndex is where a card goes in list, from the cards the page showed above
// and below it. It goes right below after when there is one, and else right
// above before: other cards may be between them, hidden by a filter. chosen is
// false with neither. why is set when they aren't as the page showed them.
func placeIndex(list []*tickets.Ticket, after, before string) (at int, chosen bool, why string) {
	index := func(id string) int {
		return slices.IndexFunc(list, func(x *tickets.Ticket) bool { return x.ID == id })
	}
	above, below := -1, -1
	if after != "" {
		if above = index(after); above < 0 {
			return 0, false, after + " isn't in that list any more"
		}
	}
	if before != "" {
		if below = index(before); below < 0 {
			return 0, false, before + " isn't in that list any more"
		}
	}
	switch {
	case above >= 0 && below >= 0 && above > below:
		return 0, false, after + " isn't above " + before + " any more"
	case above >= 0:
		return above + 1, true, ""
	case below >= 0:
		return below, true, ""
	}
	return 0, false, ""
}
