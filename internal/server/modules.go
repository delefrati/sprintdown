package server

// The module host (see the design's modules.md): each module built into the
// binary gets its routes under /api/mod/<name>/, which answer 404 while the
// modules setting doesn't switch it on, and a Host over this server.

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"sprintdown/internal/module"
	"sprintdown/internal/tickets"
)

// mountModules adds every built-in module's routes to mux. They're under
// /api/, so guard's token, Host and Origin checks cover them like any API call.
func (s *Server) mountModules(mux *http.ServeMux) {
	for _, m := range module.All() {
		if m.Routes == nil {
			continue
		}
		sub := http.NewServeMux()
		m.Routes(moduleHost{s, m.Name}, sub)
		prefix := "/api/mod/" + m.Name
		name := m.Name
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Read on each request, so a change to the setting applies at
			// once, as every other setting does.
			if !slices.Contains(s.modulesOn(), name) {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "module " + name + " is off"})
				return
			}
			http.StripPrefix(prefix, sub).ServeHTTP(w, r)
		})
		// With methods, since a pattern with none would clash with "GET /".
		mux.Handle("GET "+prefix+"/", h)
		mux.Handle("POST "+prefix+"/", h)
	}
}

// modulesOn is the built-in modules the setting switches on.
func (s *Server) modulesOn() []string {
	st, _, _ := s.current()
	return modulesIn(st.cfg.Modules)
}

// modulesIn is the built-in modules a modules setting switches on.
func modulesIn(setting []string) []string {
	on, _ := module.On(setting)
	return on
}

// modulesMessage is the server-wide message for the modules the setting
// names that this binary doesn't have, "" when it has them all.
func modulesMessage(setting []string) string {
	_, missing := module.On(setting)
	switch len(missing) {
	case 0:
		return ""
	case 1:
		return "module " + missing[0] + " isn't in this build of sprintdown, so it's off"
	}
	return "modules " + listText(missing) + " aren't in this build of sprintdown, so they're off"
}

// listText joins names as a sentence does: "a", "a and b", "a, b and c".
func listText(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// moduleHost is module.Host over a Server, for the module called name.
type moduleHost struct {
	s    *Server
	name string
}

func (h moduleHost) Board() module.Board {
	st, _, _ := h.s.current()
	b := module.Board{Name: h.s.name, Statuses: st.cfg.Statuses, Sprints: st.board.Sprints}
	for _, t := range h.s.local(st.cfg).shown(st.board.Tickets) {
		b.Tickets = append(b.Tickets, t.Ticket)
	}
	return b
}

func (h moduleHost) Ticket(id string) (tickets.Ticket, bool) {
	st, _, _ := h.s.current()
	if !st.cfg.IDRegexp.MatchString(id) {
		return tickets.Ticket{}, false
	}
	for _, t := range h.s.local(st.cfg).shown(st.board.Tickets) {
		if t.ID == id {
			return t.Ticket, true
		}
	}
	return tickets.Ticket{}, false
}

// Edit goes through the same code as the page's POST /api/tickets/{id}/edit,
// by building the request the page would send, under the same lock.
func (h moduleHost) Edit(id, field string, from, to any) module.EditResult {
	s := h.s
	s.mu.Lock()
	wt, why := s.wt, s.movesErr
	s.mu.Unlock()
	if wt == nil {
		msg := "edits are off: sprintdown's worktree isn't open"
		if why != nil {
			msg = "edits are off: " + why.Error()
		}
		return module.EditResult{Code: http.StatusServiceUnavailable, Error: msg}
	}
	fromJSON, err1 := json.Marshal(from)
	toJSON, err2 := json.Marshal(to)
	if err1 != nil || err2 != nil {
		return module.EditResult{Code: http.StatusBadRequest, Error: "bad edit: the values must encode as JSON"}
	}
	c, err := editRequest{Field: field, From: fromJSON, To: toJSON}.check("edit")
	if err != nil {
		return module.EditResult{Code: http.StatusBadRequest, Error: "bad edit: " + err.Error()}
	}
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	s.committer = h.name
	defer func() { s.committer = "" }()
	code, res := s.move(wt, id, c)
	return module.EditResult{Code: code, Commit: res.Commit, Pushed: res.Pushed, Error: res.Error}
}

// commitMessage is msg as a commit of the change in progress has it: with a
// trailer naming the module that makes it, if one does. Callers hold moveMu.
func (s *Server) commitMessage(msg string) string {
	if s.committer == "" {
		return msg
	}
	return msg + "\n\n" + module.Trailer + ": " + s.committer
}
