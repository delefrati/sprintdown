// Package server serves the read-only board: a JSON API over the loaded
// tickets and an embedded page that shows the board, the backlog and ticket pages.
//
// It reloads the settings, tickets and sprints whenever their files change, so
// edits made by hand or by agents show up without a restart.
package server

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"

	"sprintdown/internal/check"
	"sprintdown/internal/config"
	"sprintdown/internal/tickets"
)

//go:embed web
var webFS embed.FS

// Addr is the listen address for a port. The server is local only.
func Addr(port int) string {
	return "127.0.0.1:" + strconv.Itoa(port)
}

// Server holds the latest good load of a tickets repo.
type Server struct {
	flags  *config.Flags
	getenv func(string) string
	// Now returns the current time; the current sprint depends on it.
	Now func() time.Time

	mu sync.Mutex
	// watch says which files to watch: the settings of the last load attempt
	// that got that far, even if the rest failed.
	watch *config.Config
	print string // fingerprint of the watched files at the last load attempt
	state *state
	err   error // the last reload error; state is then the last good load
}

type state struct {
	cfg     *config.Config
	board   *tickets.Board
	byID    map[string]*tickets.Ticket
	problem []tickets.Problem
}

// New loads the repo once. An error means sprintdown can't serve it at all,
// for example a bad .board.yml; problems in single tickets are not errors.
func New(flags *config.Flags, getenv func(string) string) (*Server, error) {
	s := &Server{flags: flags, getenv: getenv, Now: time.Now}
	if err := s.reload(); err != nil {
		return nil, err
	}
	return s, nil
}

// Config returns the settings of the current load.
func (s *Server) Config() *config.Config {
	st, _, _ := s.current()
	return st.cfg
}

// current reloads if any file changed since the last load attempt, then
// returns the latest good state, an ETag for what the API would answer, and the
// reload error, if any.
func (s *Server) current() (*state, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fingerprint(s.watch) != s.print {
		s.err = s.reload()
	}
	tag := s.print
	if s.err != nil {
		tag += "\x00" + s.err.Error()
	}
	sum := sha256.Sum256([]byte(tag))
	return s.state, `"` + hex.EncodeToString(sum[:8]) + `"`, s.err
}

// reload loads everything. On failure the previous state is kept. Callers hold mu,
// except New.
func (s *Server) reload() error {
	cfg, err := config.Load(s.flags, s.getenv)
	if err != nil {
		s.print = fingerprint(s.watch)
		return err
	}
	// Fingerprint before reading the tickets, so an edit made while they load
	// is picked up by the next request.
	s.watch = cfg
	s.print = fingerprint(cfg)
	b, err := tickets.Load(cfg.Repo, cfg.TicketsDir, cfg.SprintsFile)
	if err != nil {
		return err
	}
	st := &state{cfg: cfg, board: b, byID: map[string]*tickets.Ticket{}, problem: check.Run(cfg, b)}
	for i := range b.Tickets {
		t := &b.Tickets[i]
		if _, dup := st.byID[t.ID]; t.ID != "" && !dup {
			st.byID[t.ID] = t
		}
	}
	s.state = st
	return nil
}

// fingerprint describes .board.yml, the sprints file and the ticket files by
// name, size and modification time. cfg is nil when no settings have loaded yet.
func fingerprint(cfg *config.Config) string {
	var b strings.Builder
	stat := func(path string) {
		fi, err := os.Stat(path)
		if err != nil {
			fmt.Fprintf(&b, "%s missing\n", path)
			return
		}
		fmt.Fprintf(&b, "%s %d %d\n", path, fi.Size(), fi.ModTime().UnixNano())
	}
	if cfg == nil {
		return ""
	}
	stat(filepath.Join(cfg.Repo, config.FileName))
	stat(filepath.Join(cfg.Repo, filepath.FromSlash(cfg.SprintsFile)))
	dir := filepath.Join(cfg.Repo, filepath.FromSlash(cfg.TicketsDir))
	stat(dir)
	files, _ := filepath.Glob(filepath.Join(dir, "*.md"))
	sort.Strings(files)
	for _, f := range files {
		stat(f)
	}
	return b.String()
}

// Handler returns the HTTP handler. Everything is read-only, so only GET and
// HEAD are routed.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(webFS, "web")
	mux.Handle("GET /", http.FileServerFS(static))
	mux.HandleFunc("GET /api/board", s.handleBoard)
	mux.HandleFunc("GET /api/tickets/{id}", s.handleTicket)
	return headers(mux)
}

func headers(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src * data:; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		// The embedded files have no dates to revalidate against, and a new
		// binary may serve new ones, so the browser always asks again.
		w.Header().Set("Cache-Control", "no-cache")
		h.ServeHTTP(w, r)
	})
}

// JSON shapes of the API.

type boardJSON struct {
	Name          string        `json:"name"`
	Statuses      []string      `json:"statuses"`
	DoneStatuses  []string      `json:"done_statuses"`
	Today         string        `json:"today"`
	CurrentSprint *int          `json:"current_sprint"`
	Sprints       []sprintJSON  `json:"sprints"`
	Tickets       []ticketJSON  `json:"tickets"`
	Problems      []problemJSON `json:"problems"`
	// Error is set when the files changed and could not be reloaded. The rest
	// of the response is then the last good load.
	Error string `json:"error,omitempty"`
}

type sprintJSON struct {
	Number int    `json:"number"`
	Start  string `json:"start"`
	End    string `json:"end"`
	Goal   string `json:"goal"`
}

type ticketJSON struct {
	ID        string         `json:"id"`
	Path      string         `json:"path"`
	Title     string         `json:"title"`
	Status    string         `json:"status"`
	Sprint    string         `json:"sprint"`
	Owner     string         `json:"owner"`
	Points    *float64       `json:"points"`
	Epic      string         `json:"epic"`
	DependsOn []string       `json:"depends_on"`
	Extra     map[string]any `json:"extra"`
	Body      string         `json:"body"`
	BodyHTML  string         `json:"body_html,omitempty"`
}

type problemJSON struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Msg  string `json:"msg"`
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	st, etag, err := s.current()
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	today := s.Now()
	out := boardJSON{
		Name:          filepath.Base(st.cfg.Repo),
		Statuses:      st.cfg.Statuses,
		DoneStatuses:  st.cfg.DoneStatuses,
		Today:         today.Format(time.DateOnly),
		CurrentSprint: CurrentSprint(st.board.Sprints, today),
		Sprints:       []sprintJSON{},
		Tickets:       []ticketJSON{},
		Problems:      []problemJSON{},
	}
	if err != nil {
		out.Error = err.Error()
	}
	for _, sp := range st.board.Sprints {
		out.Sprints = append(out.Sprints, sprintJSON{
			Number: sp.Number, Goal: sp.Goal,
			Start: sp.Start.Format(time.DateOnly), End: sp.End.Format(time.DateOnly),
		})
	}
	for _, t := range st.board.Tickets {
		out.Tickets = append(out.Tickets, toJSON(t))
	}
	for _, p := range st.problem {
		out.Problems = append(out.Problems, problemJSON{Path: p.Path, Line: p.Line, Msg: p.Msg})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleTicket(w http.ResponseWriter, r *http.Request) {
	st, _, _ := s.current()
	id := r.PathValue("id")
	t, ok := st.byID[id]
	if !ok || !st.cfg.IDRegexp.MatchString(id) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no ticket " + id})
		return
	}
	out := toJSON(*t)
	var html bytes.Buffer
	if err := markdown.Convert([]byte(t.Body), &html); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	out.BodyHTML = html.String()
	writeJSON(w, http.StatusOK, out)
}

// markdown renders ticket bodies. Raw HTML in a body is left out and unsafe
// link targets such as javascript: are dropped, goldmark's defaults.
var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

func toJSON(t tickets.Ticket) ticketJSON {
	deps := t.DependsOn
	if deps == nil {
		deps = []string{}
	}
	extra := map[string]any{}
	for k, v := range t.Extra {
		extra[k] = jsonSafe(v)
	}
	return ticketJSON{
		ID: t.ID, Path: t.Path, Title: t.Title, Status: t.Status, Sprint: t.Sprint,
		Owner: t.Owner, Points: t.Points, Epic: t.Epic, DependsOn: deps,
		Extra: extra, Body: t.Body,
	}
}

// jsonSafe turns YAML maps with non-string keys into maps JSON can encode.
func jsonSafe(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[k] = jsonSafe(x)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[fmt.Sprint(k)] = jsonSafe(x)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = jsonSafe(x)
		}
		return out
	}
	return v
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(v)
}

// CurrentSprint is the sprint whose dates include today. If none does, it is
// the next sprint to start, else the one that ended last. nil when there are
// no sprints.
func CurrentSprint(sprints []tickets.Sprint, now time.Time) *int {
	today, _ := time.Parse(time.DateOnly, now.Format(time.DateOnly))
	var next, last *tickets.Sprint
	for i := range sprints {
		sp := &sprints[i]
		if !today.Before(sp.Start) && !today.After(sp.End) {
			return &sp.Number
		}
		if sp.Start.After(today) && (next == nil || sp.Start.Before(next.Start)) {
			next = sp
		}
		if sp.End.Before(today) && (last == nil || sp.End.After(last.End)) {
			last = sp
		}
	}
	if next != nil {
		return &next.Number
	}
	if last != nil {
		return &last.Number
	}
	return nil
}
