// Package server serves the board: a JSON API over the loaded tickets, an
// embedded page that shows the board, the backlog and ticket pages, and moves
// that edit, commit and push one line (see move.go).
//
// Once OpenWorktree succeeds, the tickets are read from sprintdown's own
// worktree of the configured branch, where moves are made. Until then, or when
// it fails, they are read from the user's clone and moves are off.
//
// It reloads the settings, tickets and sprints whenever their files change, so
// changes show up without a restart.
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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"

	"sprintdown/internal/check"
	"sprintdown/internal/config"
	"sprintdown/internal/history"
	"sprintdown/internal/tickets"
	"sprintdown/internal/worktree"
)

// webFS holds the page, built from frontend/ into web/dist by build.sh. The
// pattern is web, not web/dist, so a clone where the page isn't built yet
// still compiles: web/README.md is always there. all: keeps files whose names
// start with _ or ., such as the chunks Vite names after _plugin-vue helpers.
//
//go:embed all:web
var webFS embed.FS

// builtPage is the page in web/dist. It has no index.html until it's built.
func builtPage() fs.FS {
	page, err := fs.Sub(webFS, "web/dist")
	if err != nil {
		panic(err) // only for an invalid path, which "web/dist" isn't
	}
	return page
}

// pageNotBuilt is what / answers when the binary was built without the page.
const pageNotBuilt = "sprintdown: this binary was built without its page. Build it with ./build.sh, which builds the page first. The API still works."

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
	// Token is the startup token every API call must carry, new on each start.
	Token string
	// name is the user's clone's folder name, shown as the board's name.
	name string
	// page is the page's files: the built page, or a fake one in tests.
	page fs.FS

	// moveMu makes moves one at a time.
	moveMu sync.Mutex
	// beforePush, when set, runs before each push. Tests use it to push from
	// another clone in between.
	beforePush func()

	mu sync.Mutex
	// watch says which files to watch: the settings of the last load attempt
	// that got that far, even if the rest failed.
	watch *config.Config
	print string // fingerprint of the watched files at the last load attempt
	state *state
	err   error // the last reload error; state is then the last good load
	// wt is where moves are made, and where tickets are read from. nil
	// while moves are off; movesErr then says why, if OpenWorktree failed.
	wt       *worktree.Worktree
	movesErr error
	// pullErr is why the last pull failed, nil when it worked. The board
	// shows it, since the tickets are then as of an older pull.
	pullErr error

	// hist is the last history walked from git log.
	hist historyCache

	// polled is when the page last asked for the board, in Unix nanoseconds.
	// The server pulls in the background only while the page is open.
	polled atomic.Int64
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
	token, err := newToken()
	if err != nil {
		return nil, err
	}
	s := &Server{flags: flags, getenv: getenv, Now: time.Now, Token: token, page: builtPage()}
	if err := s.reload(); err != nil {
		return nil, err
	}
	s.name = filepath.Base(s.state.cfg.Repo)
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
	if s.pullErr != nil {
		tag += "\x00pull: " + s.pullErr.Error()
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
	st, err := loadState(cfg)
	if err != nil {
		return err
	}
	s.state = st
	return nil
}

// loadState reads the tickets and sprints for cfg and runs the checker.
func loadState(cfg *config.Config) (*state, error) {
	b, err := tickets.Load(cfg.Repo, cfg.TicketsDir, cfg.SprintsFile, cfg.IDRegexp)
	if err != nil {
		return nil, err
	}
	st := &state{cfg: cfg, board: b, byID: map[string]*tickets.Ticket{}, problem: check.Run(cfg, b)}
	for i := range b.Tickets {
		t := &b.Tickets[i]
		if _, dup := st.byID[t.ID]; t.ID != "" && !dup {
			st.byID[t.ID] = t
		}
	}
	return st, nil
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
	files, _ := tickets.Files(dir)
	for _, f := range files {
		stat(f)
	}
	return b.String()
}

// Handler returns the HTTP handler for a server listening on addr, such as
// 127.0.0.1:8787. Requests go through the checks in guard. Only moves change
// anything; every other route is GET (and HEAD).
func (s *Server) Handler(addr string) http.Handler {
	mux := http.NewServeMux()
	if s.PageBuilt() {
		mux.Handle("GET /", http.FileServerFS(s.page))
	} else {
		mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, pageNotBuilt, http.StatusServiceUnavailable)
		})
		mux.HandleFunc("GET /", http.NotFound)
	}
	mux.HandleFunc("GET /api/board", s.handleBoard)
	mux.HandleFunc("GET /api/tickets/{id}", s.handleTicket)
	mux.HandleFunc("GET /api/history", s.handleHistory)
	mux.HandleFunc("POST /api/tickets/{id}/move", s.handleMove)
	return headers(guard(addr, s.Token, mux))
}

// PageBuilt says whether the page is in the binary. Without it, the API
// still works.
func (s *Server) PageBuilt() bool {
	_, err := fs.Stat(s.page, "index.html")
	return err == nil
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
	Name          string            `json:"name"`
	Statuses      []string          `json:"statuses"`
	DoneStatuses  []string          `json:"done_statuses"`
	CurrentSprint *int              `json:"current_sprint"`
	Sprints       []sprintJSON      `json:"sprints"`
	Tickets       []ticketJSON      `json:"tickets"`
	Problems      []tickets.Problem `json:"problems"`
	// Error is set when the files changed and could not be reloaded. The rest
	// of the response is then the last good load.
	Error string `json:"error,omitempty"`
	// PullError is set when the last pull from the remote failed. The tickets
	// are then as of the last pull that worked.
	PullError string `json:"pull_error,omitempty"`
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
	Body      string         `json:"body,omitempty"` // for search on /api/board
}

// ticketPageJSON is /api/tickets/{id}: the ticket with its body as HTML, in
// place of the markdown.
type ticketPageJSON struct {
	ticketJSON
	BodyHTML string `json:"body_html"`
	// History is the ticket's events from git log, oldest first.
	// HistoryError says why there are none, such as a clone that isn't a git
	// repo.
	History      []history.Event `json:"history"`
	HistoryError string          `json:"history_error,omitempty"`
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	s.polled.Store(time.Now().UnixNano())
	st, etag, err := s.current()
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	today := s.Now()
	out := boardJSON{
		Name:          s.name,
		Statuses:      st.cfg.Statuses,
		DoneStatuses:  st.cfg.DoneStatuses,
		CurrentSprint: CurrentSprint(st.board.Sprints, today),
		Sprints:       []sprintJSON{},
		Tickets:       []ticketJSON{},
		Problems:      st.problem,
	}
	if err != nil {
		out.Error = err.Error()
	}
	s.mu.Lock()
	if s.pullErr != nil {
		out.PullError = s.pullErr.Error()
	}
	s.mu.Unlock()
	for _, sp := range st.board.Sprints {
		out.Sprints = append(out.Sprints, sprintJSON{
			Number: sp.Number, Goal: sp.Goal,
			Start: sp.Start.Format(time.DateOnly), End: sp.End.Format(time.DateOnly),
		})
	}
	for _, t := range st.board.Tickets {
		out.Tickets = append(out.Tickets, toJSON(t))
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
	var html bytes.Buffer
	if err := markdown.Convert([]byte(t.Body), &html); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	out := ticketPageJSON{ticketJSON: toJSON(*t), BodyHTML: html.String()}
	out.Body = ""
	out.History, out.HistoryError = s.ticketHistory(st, t.Path)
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
	extra := t.Extra
	if extra == nil {
		extra = map[string]any{}
	}
	return ticketJSON{
		ID: t.ID, Path: t.Path, Title: t.Title, Status: t.Status, Sprint: t.Sprint,
		Owner: t.Owner, Points: t.Points, Epic: t.Epic, DependsOn: deps,
		Extra: extra, Body: t.Body,
	}
}

// writeJSON encodes v before sending anything, so a value that can't be
// encoded becomes a 500 with the reason, not a 200 with an empty body.
func writeJSON(w http.ResponseWriter, code int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		code = http.StatusInternalServerError
		body, _ = json.Marshal(map[string]string{"error": "can't encode the response: " + err.Error()})
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_, _ = w.Write(append(body, '\n'))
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
