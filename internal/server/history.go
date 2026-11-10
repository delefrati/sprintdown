package server

import (
	"net/http"
	"sync"

	"sprintdown/internal/history"
)

// historyCache keeps the last history walked. It stays right until HEAD moves,
// after a move or a pull, or the settings it was walked with change. When
// HEAD moves on from it, only the new commits are walked: a full walk takes
// about 66 µs a commit, 0.2 s at 3000 commits and 6.6 s at 100k, while
// checking HEAD takes a few milliseconds.
type historyCache struct {
	mu   sync.Mutex // one walk at a time
	key  string     // repo, tickets dir and ID pattern
	last *history.History
}

// history returns the tickets' history on the branch the board shows, in st.
func (s *Server) history(st *state) (*history.History, error) {
	repo, dir := st.cfg.Repo, st.cfg.TicketsDir
	key := repo + "\x00" + dir + "\x00" + st.cfg.IDRegexp.String()
	c := &s.hist
	c.mu.Lock()
	defer c.mu.Unlock()
	head, err := history.Head(repo)
	if err != nil {
		return nil, err
	}
	prev := c.last
	if c.key != key {
		prev = nil // walked with other settings: start again
	}
	h, err := history.Update(prev, repo, dir, head, st.cfg.IDRegexp)
	if err != nil {
		return nil, err
	}
	c.key, c.last = key, h
	return h, nil
}

// handleHistory is GET /api/history: every ticket's history. Its ETag is the
// commit it's as of.
func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	st, _, _ := s.current()
	h, err := s.history(st)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "no history: " + err.Error()})
		return
	}
	etag := `"` + h.Head + `"`
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// ticketHistory is the events of the ticket file at path, for its page, or
// why there are none.
func (s *Server) ticketHistory(st *state, path string) (events []history.Event, why string) {
	events = []history.Event{}
	h, err := s.history(st)
	if err != nil {
		return events, err.Error()
	}
	if t := h.Of(path); t != nil {
		events = t.Events
	}
	return events, ""
}
