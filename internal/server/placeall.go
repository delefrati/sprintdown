package server

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"sprintdown/internal/tickets"
	"sprintdown/internal/worktree"
)

// placeAllRequest is the body of POST /api/tickets/place: put several cards in
// their lists together, in one commit.
//
// Cards are in the order the page shows them, which they keep. Each list is
// worked out on its own, from List and each card's To, as a drop's list is.
//
// At is "top" or "bottom" of each card's list. Without it, the cards land between
// After and Before, the cards the page showed above and below the drop, which
// takes one list. With neither, they go to the bottom.
type placeAllRequest struct {
	Cards  []placeCard `json:"cards"`
	List   string      `json:"list"`
	At     string      `json:"at"`
	After  string      `json:"after"`
	Before string      `json:"before"`
}

// placeCard is one card of a placeAllRequest.
type placeCard struct {
	ID   string    `json:"id"`
	From placeFrom `json:"from"`
	To   placeTo   `json:"to"`
}

// listKey is the list a card goes in.
func (req *placeAllRequest) listKey(c placeCard) placeTo {
	if req.List == "sprint" {
		return placeTo{Sprint: c.To.Sprint}
	}
	return c.To
}

// check reads the request's values as Ticket.Fields has them.
func (req *placeAllRequest) check() error {
	if len(req.Cards) == 0 {
		return fmt.Errorf("cards must have a card")
	}
	if err := checkList(req.List); err != nil {
		return err
	}
	if req.At != "" && req.At != "top" && req.At != "bottom" {
		return fmt.Errorf(`at must be "top" or "bottom", not %q`, req.At)
	}
	neighbours := req.After != "" || req.Before != ""
	if req.At != "" && neighbours {
		return fmt.Errorf("at can't go with after or before")
	}
	if req.After != "" && req.After == req.Before {
		return fmt.Errorf("%s can't be both above and below", req.After)
	}
	seen := map[string]bool{}
	for i := range req.Cards {
		c := &req.Cards[i]
		if c.ID == "" {
			return fmt.Errorf("every card must have an id")
		}
		if seen[c.ID] {
			return fmt.Errorf("%s is there twice", c.ID)
		}
		seen[c.ID] = true
		if err := checkCard(&c.From, &c.To); err != nil {
			return fmt.Errorf("%s: %w", c.ID, err)
		}
		if neighbours && req.listKey(*c) != req.listKey(req.Cards[0]) {
			return fmt.Errorf("after and before are in one list, but the cards go in several")
		}
	}
	if seen[req.After] || seen[req.Before] {
		return fmt.Errorf("a card can't be its own neighbour")
	}
	return nil
}

// handlePlaceAll is POST /api/tickets/place.
func (s *Server) handlePlaceAll(w http.ResponseWriter, r *http.Request) {
	wt := s.openWorktree(w, "moves are off")
	if wt == nil {
		return
	}
	var req placeAllRequest
	err := decode(w, r, 1<<20, &req) // a whole list of cards can be selected
	if err == nil {
		err = req.check()
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, moveResponse{Error: "bad move: " + err.Error()})
		return
	}

	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	code, res := s.placeAll(wt, req)
	writeJSON(w, code, res)
}

// placeAll takes a move's steps on all the cards together: if any of them can't
// go, nothing changes, and the answer names that card.
func (s *Server) placeAll(wt *worktree.Worktree, req placeAllRequest) (int, moveResponse) {
	ids := make([]string, len(req.Cards))
	for i, c := range req.Cards {
		ids[i] = c.ID
	}
	label := strings.Join(ids, ", ")

	// 1. Pull.
	st, code, res := s.pullAndLoad(wt, label, wt.Pull)
	if st == nil {
		return code, res
	}
	loc := s.local(st.cfg)

	// 2. Each ticket must still be what the page showed.
	cards := make([]*tickets.Ticket, len(req.Cards))
	for i, c := range req.Cards {
		t, ok := st.byID[c.ID]
		if !ok || !st.cfg.IDRegexp.MatchString(c.ID) {
			return fail(http.StatusNotFound, "no ticket %s", c.ID)
		}
		if why := loc.differs(t); why != "" {
			return fail(http.StatusConflict, "%s", why)
		}
		if why := changedFrom(t, c.From); why != "" {
			code, res := fail(http.StatusConflict, "%s", why)
			res.Ticket = ticketPtr(t)
			return code, res
		}
		cards[i] = t
	}

	// Each list's ranks, with the cards going there in the order they came.
	var keys []placeTo
	byList := map[placeTo][]*tickets.Ticket{}
	for i, c := range req.Cards {
		k := req.listKey(c)
		if _, ok := byList[k]; !ok {
			keys = append(keys, k)
		}
		byList[k] = append(byList[k], cards[i])
	}
	ranks := map[*tickets.Ticket]float64{}
	var others []*tickets.Ticket
	for _, k := range keys {
		list := placeList(st, cards, req.List, k)
		changes, why := placeRanks(list, byList[k], req)
		if why != "" {
			code, res := fail(http.StatusConflict, "%s can't go there: %s. Look at the list again", label, why)
			res.Ticket = ticketPtr(cards[0])
			return code, res
		}
		for _, r := range changes {
			ranks[r.Ticket] = r.Rank
			if !slices.Contains(cards, r.Ticket) {
				others = append(others, r.Ticket)
			}
		}
	}

	// What to change: each card's lines, then any other ticket's rank.
	var edits []fileEdit
	var lines []string
	add := func(t *tickets.Ticket, changes []fieldChange, words []string) {
		if rank, ok := ranks[t]; ok {
			changes = append(changes, fieldChange{"rank", rank})
			words = append(words, fmt.Sprintf("rank %s → %s", plain(rankValue(t.Rank)), plain(rank)))
		}
		if len(changes) > 0 {
			edits = append(edits, fileEdit{t, changes})
			lines = append(lines, t.ID+": "+strings.Join(words, ", "))
		}
	}
	for i, c := range req.Cards {
		t := cards[i]
		var changes []fieldChange
		var words []string
		if c.To.Status != t.Status {
			changes = append(changes, fieldChange{"status", c.To.Status})
			words = append(words, fmt.Sprintf("status %s → %s", plain(orNil(t.Status)), plain(c.To.Status)))
		}
		if c.To.Sprint != t.Sprint {
			changes = append(changes, fieldChange{"sprint", c.To.Sprint})
			words = append(words, fmt.Sprintf("sprint %s → %s", plain(orNil(t.Sprint)), plain(c.To.Sprint)))
		}
		add(t, changes, words)
	}
	for _, t := range others {
		// A rank written over the user's own edit would race with it, as a move
		// would.
		if why := loc.differs(t); why != "" {
			return fail(http.StatusConflict, "%s can't go there without ranking the card above: %s", label, why)
		}
		add(t, nil, nil)
	}
	if len(edits) == 0 {
		return s.answer(ids[0], http.StatusOK, moveResponse{Pushed: true}) // already there
	}

	// Steps 3 to 6.
	return s.apply(wt, st, label, "move", placeAllMessage(label, lines), edits)
}

// placeAllMessage is the commit's message: the tickets, then what each one's
// lines changed. A change to one ticket reads as a single move does.
func placeAllMessage(label string, lines []string) string {
	if len(lines) == 1 {
		return lines[0]
	}
	return label + ": move together\n\n" + strings.Join(lines, "\n")
}

// placeRanks works out the ranks that put cards where req says in list. why is
// set when the neighbours aren't as the page showed them.
func placeRanks(list, cards []*tickets.Ticket, req placeAllRequest) (changes []tickets.RankChange, why string) {
	switch req.At {
	case "top":
		return tickets.PlaceAtTop(list, cards), ""
	case "bottom":
		return tickets.PlaceAtBottom(list, cards), ""
	}
	at, chosen, why := placeIndex(list, req.After, req.Before)
	if why != "" {
		return nil, why
	}
	if !chosen {
		return tickets.PlaceAtBottom(list, cards), ""
	}
	return tickets.PlaceAll(list, cards, at), ""
}
