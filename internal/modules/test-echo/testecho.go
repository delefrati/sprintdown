// Package testecho is a module for sprintdown's own tests, and the smallest
// example of one (see the design's modules.md). It echoes a ticket's title
// back, and edits it through the Host. Its command, "sprintdown test-echo ID",
// prints a ticket's title from the files. Its name starts with "test-", so
// build.sh leaves it out unless SPRINTDOWN_BUILD_MODULES names it, and
// test.sh's run with every module has it.
package testecho

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"

	"sprintdown/internal/module"
)

// Name is the module's name.
const Name = "test-echo"

func init() {
	module.Register(module.Module{Name: Name, Routes: routes, Command: &module.Command{
		Args:  "ID",
		About: "print a ticket's title, for sprintdown's own tests",
		New:   command,
	}})
}

// command prints the title of the ticket its one argument names, with the
// board's name when --board is set.
func command(fs *flag.FlagSet) module.Run {
	board := fs.Bool("board", false, "print the board's name before the title")
	return func(r module.Reader, args []string, stdout, stderr io.Writer) int {
		if len(args) != 1 {
			fmt.Fprintln(stderr, "test-echo: name one ticket")
			return 2
		}
		t, ok := r.Ticket(args[0])
		if !ok {
			fmt.Fprintf(stderr, "test-echo: no ticket %s\n", args[0])
			return 1
		}
		if *board {
			fmt.Fprint(stdout, r.Board().Name+": ")
		}
		fmt.Fprintln(stdout, t.Title)
		return 0
	}
}

// echo is what GET /ticket/{id} answers.
type echo struct {
	Board string `json:"board"`
	ID    string `json:"id"`
	Title string `json:"title"`
}

// titleEdit is the body of POST /ticket/{id}/title.
type titleEdit struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func routes(h module.Host, mux *http.ServeMux) {
	mux.HandleFunc("GET /ticket/{id}", func(w http.ResponseWriter, r *http.Request) {
		t, ok := h.Ticket(r.PathValue("id"))
		if !ok {
			answer(w, http.StatusNotFound, map[string]string{"error": "no ticket " + r.PathValue("id")})
			return
		}
		answer(w, http.StatusOK, echo{Board: h.Board().Name, ID: t.ID, Title: t.Title})
	})
	mux.HandleFunc("POST /ticket/{id}/title", func(w http.ResponseWriter, r *http.Request) {
		var e titleEdit
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&e); err != nil {
			answer(w, http.StatusBadRequest, map[string]string{"error": "bad edit: " + err.Error()})
			return
		}
		res := h.Edit(r.PathValue("id"), "title", e.From, e.To)
		answer(w, res.Code, res)
	})
}

// answer writes v as JSON.
func answer(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
