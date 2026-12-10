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
	"net"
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
	"github.com/yuin/goldmark/parser"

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

// Listen is the listener for c's port. A port that's set is used as it is, and
// it's an error when it's taken. With none set, the port comes from the repo's
// path (config.PortFor), or is the next free one after it, wrapping around in the
// range. moved says that it isn't the usual one, which the page's stored token
// is for.
func Listen(c *config.Config) (ln net.Listener, moved bool, err error) {
	if c.Port != 0 {
		ln, err = net.Listen("tcp", Addr(c.Port))
		if err != nil {
			return nil, false, fmt.Errorf("port %d is taken, or can't be used: %w", c.Port, err)
		}
		return ln, false, nil
	}
	first := config.PortFor(c.Repo)
	size := config.LastPort - config.FirstPort + 1
	for i := range size {
		port := config.FirstPort + (first-config.FirstPort+i)%size
		if ln, err = net.Listen("tcp", Addr(port)); err == nil {
			return ln, i > 0, nil
		}
	}
	return nil, false, fmt.Errorf("no free port from %d to %d: %w", config.FirstPort, config.LastPort, err)
}

// Server holds the latest good load of a tickets repo.
type Server struct {
	flags  *config.Flags
	getenv func(string) string
	// Now returns the current time; the current sprint depends on it.
	Now func() time.Time
	// Token is the startup token every API call must carry. It's new on each
	// start, unless KeepToken reuses a saved one.
	Token string
	// Port is the port this server listens on, which the worktree's lock
	// names, so another serve can say where the board is. Set it before
	// OpenWorktree.
	Port int
	// OnStop is called when POST /api/stop asks this server to stop. It should
	// end the context given to Serve. Set it before Serve.
	OnStop func()
	// name is the user's clone's folder name, shown as the board's name.
	name string
	// repo and file are the paths of the user's clone and of the settings file
	// serve read. Once the worktree is open, the settings' are the worktree's.
	repo, file string
	// page is the page's files: the built page, or a fake one in tests.
	page fs.FS

	// moveMu makes moves one at a time.
	moveMu sync.Mutex
	// pullMu makes pulls one at a time (see Pull). Follows don't take it, so
	// a follow never makes a pull do nothing.
	pullMu sync.Mutex
	// followed is the remote-tracking commit the last pull or follow rebased
	// onto. Under mu.
	followed string
	// beforePush, when set, runs before each push. Tests use it to push from
	// another clone in between.
	beforePush func()
	// autoPullRefused is the last pull into the clone that git refused (see
	// autopull.go). Under moveMu.
	autoPullRefused autoPullRefusal
	// autoPushRefused is the last push of the clone's commits that failed (see
	// autopush.go). Under moveMu.
	autoPushRefused autoPullRefusal
	// committer is the module making the change in progress, so its commit
	// says so (see commitMessage), "" for the page's own. Under moveMu.
	committer string

	mu sync.Mutex
	// watch says which files to watch: the settings of the last load attempt
	// that got that far, even if the rest failed.
	watch *config.Config
	print string // fingerprint of the watched files at the last load attempt
	// changed is closed, and replaced, when the board may have changed, to
	// wake the requests waiting for that (see longpoll.go).
	changed chan struct{}
	state   *state
	err     error // the last reload error; state is then the last good load
	// wt is where moves are made, and where tickets are read from. nil
	// while moves are off; movesErr then says why, if OpenWorktree failed.
	wt       *worktree.Worktree
	movesErr error
	// lock is held for as long as wt is ours (see worktree.TakeLock).
	lock *worktree.Lock
	// pullErr is why the last pull failed, nil when it worked. The board
	// shows it, since the tickets are then as of an older pull.
	pullErr error
	// autoPull is the board's Auto-pull switch, and autoPullWhy why it isn't
	// pulling, "" when nothing's in the way (see autopull.go).
	autoPull    bool
	autoPullWhy string
	// autoPush is the Auto-push switch, and autoPushWhy why it isn't pushing
	// (see autopush.go).
	autoPush    bool
	autoPushWhy string
	// localMu guards lastLocal, the last read of the user's clone, whose
	// changes not pushed yet the board shows (see local.go).
	localMu   sync.Mutex
	lastLocal *localView

	// hist is the last history walked from git log.
	hist historyCache

	// gh is the command that asks GitHub about the repo: the user's own gh, or
	// a fake one in tests.
	gh string
	// collab is the last answer from gh.
	collab collabCache

	// polled is when the page last asked for the board, in Unix nanoseconds.
	// The server pulls in the background only while the page is open.
	polled atomic.Int64
}

type state struct {
	cfg     *config.Config
	board   *tickets.Board
	byID    map[string]*tickets.Ticket
	problem []tickets.Problem
	// instructions is the project's INSTRUCTIONS.md in the tickets dir, as
	// HTML, "" when there's none (see readInstructions).
	instructions string
}

// New loads the repo once. An error means sprintdown can't serve it at all,
// for example a bad settings file; problems in single tickets are not errors.
func New(flags *config.Flags, getenv func(string) string) (*Server, error) {
	token, err := newToken()
	if err != nil {
		return nil, err
	}
	s := &Server{flags: flags, getenv: getenv, Now: time.Now, Token: token, page: builtPage(), gh: "gh", changed: make(chan struct{})}
	if err := s.reload(); err != nil {
		return nil, err
	}
	s.repo, s.file = s.state.cfg.Repo, s.state.cfg.File
	s.name = filepath.Base(s.repo)
	return s, nil
}

// Config returns the settings of the current load.
func (s *Server) Config() *config.Config {
	st, _, _ := s.current()
	return st.cfg
}

// current reloads if any file changed since the last load attempt, then
// returns the latest good state, a tag that changes whenever what the API
// would answer does (see etagOf), and the reload error, if any.
func (s *Server) current() (*state, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fingerprint(s.watch) != s.print {
		s.err = s.reload()
	}
	// The day is part of it: a sprint without a state gets one from its
	// dates, so the board can change at midnight with no file changed.
	tag := s.print + "\x00" + s.Now().Format(time.DateOnly)
	if s.err != nil {
		tag += "\x00" + s.err.Error()
	}
	if s.pullErr != nil {
		tag += "\x00pull: " + s.pullErr.Error()
	}
	if s.autoPull {
		tag += "\x00auto-pull: " + s.autoPullWhy
	}
	if s.autoPush {
		tag += "\x00auto-push: " + s.autoPushWhy
	}
	if s.wt == nil && s.movesErr != nil {
		tag += "\x00read-only: " + s.movesErr.Error()
	}
	return s.state, tag, s.err
}

// etagOf is the ETag for a tag such as current's.
func etagOf(tag string) string {
	sum := sha256.Sum256([]byte(tag))
	return `"` + hex.EncodeToString(sum[:8]) + `"`
}

// reload loads everything, and wakes the requests waiting for the board to
// change. On failure the previous state is kept. Callers hold mu, except New.
func (s *Server) reload() error {
	defer s.wakeLocked()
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
	st := &state{cfg: cfg, board: b, byID: map[string]*tickets.Ticket{}, problem: check.Run(cfg, b), instructions: readInstructions(cfg)}
	for i := range b.Tickets {
		t := &b.Tickets[i]
		if _, dup := st.byID[t.ID]; t.ID != "" && !dup {
			st.byID[t.ID] = t
		}
	}
	return st, nil
}

// instructionsFile is the file in the tickets dir that says how the project
// writes a ticket. It has no frontmatter, so it isn't a ticket, and the
// fingerprint covers it with the ticket files, so a pull brings changes to it.
const instructionsFile = "INSTRUCTIONS.md"

// readInstructions renders the project's instructions as a ticket's body is, or
// returns "" when it has none, or they can't be read: the form then goes without.
func readInstructions(cfg *config.Config) string {
	data, err := os.ReadFile(filepath.Join(cfg.Repo, filepath.FromSlash(cfg.TicketsDir), instructionsFile))
	if err != nil {
		return ""
	}
	html, err := renderBody(cfg, string(data))
	if err != nil {
		return ""
	}
	return html
}

// fingerprint describes the settings file, the sprints file and the ticket files
// by name, size and modification time. cfg is nil when no settings have loaded yet.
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
	stat(cfg.File)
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
		mux.Handle("GET /", cacheAssets(s.page, http.FileServerFS(s.page)))
	} else {
		mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, pageNotBuilt, http.StatusServiceUnavailable)
		})
		mux.HandleFunc("GET /", http.NotFound)
	}
	mux.HandleFunc("GET /files/{path...}", handleFilePage)
	mux.HandleFunc("GET /api/board", s.handleBoard)
	mux.HandleFunc("GET /api/tickets/{id}", s.handleTicket)
	mux.HandleFunc("GET /api/history", s.handleHistory)
	mux.HandleFunc("GET /api/collaborators", s.handleCollaborators)
	mux.HandleFunc("GET /api/files/{path...}", s.handleFile)
	mux.HandleFunc("GET /api/repo/{path...}", s.handleRepoFile)
	mux.HandleFunc("POST /api/tickets/{id}/move", s.handleMove)
	mux.HandleFunc("POST /api/tickets/{id}/edit", s.handleEdit)
	mux.HandleFunc("POST /api/tickets/{id}/place", s.handlePlace)
	mux.HandleFunc("POST /api/tickets/place", s.handlePlaceAll)
	mux.HandleFunc("POST /api/tickets", s.handleCreate)
	mux.HandleFunc("POST /api/preview", s.handlePreview)
	mux.HandleFunc("POST /api/sync", s.handleSync)
	mux.HandleFunc("POST /api/auto-pull", s.handleAutoPull)
	mux.HandleFunc("POST /api/auto-push", s.handleAutoPush)
	mux.HandleFunc("GET /api/settings", s.handleSettings)
	mux.HandleFunc("POST /api/sprints/run", s.handleSprintRun)
	mux.HandleFunc("POST /api/sprints/reopen", s.handleSprintReopen)
	mux.HandleFunc("POST /api/sprints/undo", s.handleUndo)
	mux.HandleFunc("POST /api/undo", s.handleUndo)
	mux.HandleFunc("POST /api/pull", s.handlePull)
	mux.HandleFunc("POST /api/stop", s.handleStop)
	s.mountModules(mux)
	return headers(guard(addr, s.Token, mux))
}

// PageBuilt says whether the page is in the binary. Without it, the API
// still works.
func (s *Server) PageBuilt() bool {
	_, err := fs.Stat(s.page, "index.html")
	return err == nil
}

// cacheAssets lets the browser keep the page's files under /assets/ for good.
// Vite puts a hash of each one's content in its name, so a new build has new
// names, which index.html, sent with no-cache, points to. Only files that
// exist are kept: a missing one is a 404 the browser asks for again.
func cacheAssets(page fs.FS, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name, ok := strings.CutPrefix(r.URL.Path, "/assets/"); ok && name != "" {
			if fi, err := fs.Stat(page, "assets/"+name); err == nil && !fi.IsDir() {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
		}
		h.ServeHTTP(w, r)
	})
}

func headers(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src * data: blob:; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		// The embedded files have no dates to revalidate against, and a new
		// binary may serve new ones, so the browser always asks again, except
		// for the page's assets (see cacheAssets).
		w.Header().Set("Cache-Control", "no-cache")
		h.ServeHTTP(w, r)
	})
}

// JSON shapes of the API.

type boardJSON struct {
	Name              string        `json:"name"`
	Statuses          []string      `json:"statuses"`
	DoneStatuses      []string      `json:"done_statuses"`
	CancelledStatuses []string      `json:"cancelled_statuses"`
	CurrentSprint     *int          `json:"current_sprint"`
	Sprints           []sprintJSON  `json:"sprints"`
	Tickets           []ticketJSON  `json:"tickets"`
	Problems          []problemJSON `json:"problems"`
	// Error is set when the files changed and could not be reloaded. The rest
	// of the response is then the last good load.
	Error string `json:"error,omitempty"`
	// PullError is set when the last pull from the remote failed. The tickets
	// are then as of the last pull that worked.
	PullError string `json:"pull_error,omitempty"`
	// Local is what the user's clone has that isn't pushed yet. It's nil
	// while moves are off, since the board then reads the clone itself.
	Local *localJSON `json:"local,omitempty"`
	// IDsByHand says id_pattern is set, so sprintdown can't pick a new ticket's ID.
	IDsByHand bool `json:"ids_by_hand,omitempty"`
	// ReadOnly says why moves are off, when they are.
	ReadOnly string `json:"read_only,omitempty"`
	// AvatarURL is the avatar_url setting: a URL template for owners'
	// pictures, with {owner} in it. Empty for initials only.
	AvatarURL string `json:"avatar_url,omitempty"`
	// People is the people setting's handles, to suggest for a ticket's owner,
	// and Names the names it gives them, by handle, for the page to show.
	People []string          `json:"people,omitempty"`
	Names  map[string]string `json:"names,omitempty"`
	// InstructionsHTML is the project's INSTRUCTIONS.md, for the New ticket
	// form, and RequiredFields the required_fields setting, which the form marks.
	InstructionsHTML string   `json:"instructions_html,omitempty"`
	RequiredFields   []string `json:"required_fields,omitempty"`
	// Modules are the built-in modules the setting switches on, whose pages
	// and buttons show, and ModulesMessage names the ones it switches on that
	// this binary doesn't have.
	Modules        []string `json:"modules,omitempty"`
	ModulesMessage string   `json:"modules_message,omitempty"`
}

// localJSON sums up the user's clone against the board's branch.
type localJSON struct {
	Remote string `json:"remote"` // the branch the board shows, such as origin/main
	Branch string `json:"branch"` // the clone's branch, "" when its HEAD is detached
	// OtherBranch is set when the clone is on another branch than the
	// board's, so none of its changes show.
	OtherBranch bool `json:"other_branch"`
	// Error says why the clone's changes can't be read. The board then
	// shows only what's pushed.
	Error string `json:"error,omitempty"`
	// SyncCommit is the clone's HEAD when the page can bring it level with
	// the remote's branch (POST /api/sync), and SyncBlocked why it can't. Both
	// are missing when it's level already. SyncIn and SyncOut are the commits
	// it hasn't pulled and hasn't pushed, and SyncOther how many files outside
	// the tickets dir the commits coming in change.
	SyncCommit  string `json:"sync_commit,omitempty"`
	SyncIn      int    `json:"sync_in,omitempty"`
	SyncOut     int    `json:"sync_out,omitempty"`
	SyncOther   int    `json:"sync_other,omitempty"`
	SyncBlocked string `json:"sync_blocked,omitempty"`
	// AutoPull is the Auto-pull switch (POST /api/auto-pull), and AutoPullWhy
	// why it isn't pulling while it's on: what's in the way, or why a pull failed.
	AutoPull    bool   `json:"auto_pull"`
	AutoPullWhy string `json:"auto_pull_why,omitempty"`
	// AutoPush is the Auto-push switch (POST /api/auto-push), and AutoPushWhy why
	// it isn't pushing while it's on. NoPush says this board doesn't push, so
	// the switch is off and can't be turned on.
	AutoPush    bool   `json:"auto_push"`
	AutoPushWhy string `json:"auto_push_why,omitempty"`
	NoPush      bool   `json:"no_push,omitempty"`
	// SetAside is what's kept under refs/sprintdown/unpushed/, newest first,
	// and SetAsideError why those refs can't be read.
	SetAside      []setAsideJSON `json:"set_aside,omitempty"`
	SetAsideError string         `json:"set_aside_error,omitempty"`
}

// setAsideJSON is a ref that keeps commits set aside.
type setAsideJSON struct {
	Ref string `json:"ref"`
	// Commits are the subjects of the commits the remote's branch doesn't
	// have, oldest first, and Error why they can't be read.
	Commits []string `json:"commits,omitempty"`
	Error   string   `json:"error,omitempty"`
	// GetBack and Delete are commands, run in the clone, that apply the
	// commits to the board's branch and push them, and that delete the ref.
	GetBack string `json:"get_back"`
	Delete  string `json:"delete"`
}

type sprintJSON struct {
	Number int    `json:"number"`
	Start  string `json:"start"`
	End    string `json:"end"`
	Goal   string `json:"goal"`
	State  string `json:"state"` // as of today: see tickets.Sprint.StateOn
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
	Rank      *float64       `json:"rank"`
	Extra     map[string]any `json:"extra"`
	Body      string         `json:"body,omitempty"` // for search on /api/board
	// Local is set when the ticket shows as the user's clone has it, which
	// isn't pushed yet. Such a ticket can't move.
	Local *ticketLocalJSON `json:"local,omitempty"`
}

// ticketLocalJSON says how a ticket in the user's clone differs from the
// remote's branch.
type ticketLocalJSON struct {
	// Remote is the ticket as on the remote's branch, without its body. It's
	// nil when the ticket is only in the clone, or shows as the remote has it.
	Remote *ticketJSON `json:"remote"`
	// Deleted is set when the clone deleted the file, and Unparsed when the
	// clone's file doesn't parse as a ticket. The ticket shown is then the
	// remote's.
	Deleted  bool `json:"deleted,omitempty"`
	Unparsed bool `json:"unparsed,omitempty"`
	// Kinds say how the clone holds the change: "committed" (in commits not
	// pushed yet), "edited" (not committed) or "new" (not tracked). Push and
	// Discard are commands, run in the clone, that push the change or throw
	// away what isn't committed. Discard is "" for a commit not pushed.
	Kinds   []string `json:"kinds,omitempty"`
	Push    string   `json:"push,omitempty"`
	Discard string   `json:"discard,omitempty"`
}

// ticketPageJSON is /api/tickets/{id}: the ticket with its body as HTML, in
// place of the markdown.
type ticketPageJSON struct {
	ticketJSON
	BodyHTML string `json:"body_html"`
	// Attachments are the files kept with the ticket that its body links to.
	Attachments []attachmentJSON `json:"attachments"`
	// History is the ticket's events from git log, oldest first.
	// HistoryError says why there are none, such as a clone that isn't a git
	// repo.
	History      []history.Event `json:"history"`
	HistoryError string          `json:"history_error,omitempty"`
}

// handleBoard is GET /api/board. With the ETag the page has and Prefer:
// wait=<seconds>, it's held until the board changes (see longpoll.go).
func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	b := s.boardNow()
	has := r.Header.Get("If-None-Match")
	if wait := preferWait(r.Header.Get("Prefer")); has == b.etag && wait > 0 {
		b = s.waitForChange(r.Context(), b, wait)
	}
	st, loc, err := b.st, b.loc, b.err
	w.Header().Set("ETag", b.etag)
	if has == b.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	today := s.Now()
	out := boardJSON{
		Name:              s.name,
		Statuses:          st.cfg.Statuses,
		DoneStatuses:      st.cfg.DoneStatuses,
		CancelledStatuses: st.cfg.CancelledStatuses,
		AvatarURL:         st.cfg.AvatarURL,
		People:            st.cfg.Handles(),
		Names:             st.cfg.Names(),
		IDsByHand:         st.cfg.IDPattern != "",
		InstructionsHTML:  st.instructions,
		RequiredFields:    st.cfg.RequiredFields,
		Modules:           modulesIn(st.cfg.Modules),
		ModulesMessage:    modulesMessage(st.cfg.Modules),
		CurrentSprint:     tickets.CurrentSprint(st.board.Sprints, today),
		Sprints:           []sprintJSON{},
		Tickets:           []ticketJSON{},
	}
	if err != nil {
		out.Error = err.Error()
	}
	s.mu.Lock()
	if s.pullErr != nil {
		out.PullError = s.pullErr.Error()
	}
	autoPull, autoPullWhy, autoPush, autoPushWhy := s.autoPull, s.autoPullWhy, s.autoPush, s.autoPushWhy
	if s.wt == nil && s.movesErr != nil {
		out.ReadOnly = s.movesErr.Error()
	}
	s.mu.Unlock()
	for _, sp := range st.board.Sprints {
		out.Sprints = append(out.Sprints, sprintJSON{
			Number: sp.Number, Goal: sp.Goal, State: sp.StateOn(today),
			Start: sp.Start.Format(time.DateOnly), End: sp.End.Format(time.DateOnly),
		})
	}
	shown := loc.shown(st.board.Tickets)
	for _, t := range shown {
		out.Tickets = append(out.Tickets, t.json())
	}
	out.Problems = loc.problems(st, shown)
	out.Local = loc.json()
	if out.Local != nil {
		out.Local.AutoPull, out.Local.AutoPullWhy = autoPull, autoPullWhy
		out.Local.NoPush = st.cfg.NoPush
		if !st.cfg.NoPush {
			out.Local.AutoPush, out.Local.AutoPushWhy = autoPush, autoPushWhy
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleTicket(w http.ResponseWriter, r *http.Request) {
	st, _, _ := s.current()
	id := r.PathValue("id")
	// The ticket as the board shows it: the first with the ID, as the clone
	// has it if it changed it.
	var t *shownTicket
	if st.cfg.IDRegexp.MatchString(id) {
		for _, x := range s.local(st.cfg).shown(st.board.Tickets) {
			if x.ID == id {
				t = &x
				break
			}
		}
	}
	if t == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no ticket " + id})
		return
	}
	html, err := renderBody(st.cfg, t.Body)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	// The body comes too, as markdown, for the page to edit.
	out := ticketPageJSON{ticketJSON: t.json(), BodyHTML: html}
	out.Attachments = attachments(func(rel string) (*os.File, error) { return s.openFile(st, rel) }, t.Body)
	out.History, out.HistoryError = s.ticketHistory(st, t.Path)
	writeJSON(w, http.StatusOK, out)
}

// handlePreview is POST /api/preview: {"body": markdown} is answered with
// {"html": ...}, rendered as the ticket page renders a body, for the body's
// editor. With "file": true it's rendered as a markdown file kept with a
// ticket is (see renderFile), for one attached in the editor and not saved yet.
func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Body string `json:"body"`
		File bool   `json:"file"`
	}
	if err := decode(w, r, maxRendered, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad preview: " + err.Error()})
		return
	}
	st, _, _ := s.current()
	render := func(body string) (string, error) { return renderBody(st.cfg, body) }
	if req.File {
		render = func(body string) (string, error) { return renderFile([]byte(body)) }
	}
	html, err := render(req.Body)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"html": html})
}

// renderBody renders a ticket's markdown body as the ticket page shows it, with
// its links resolved from cfg's tickets dir (see markLinks).
func renderBody(cfg *config.Config, body string) (string, error) {
	var html bytes.Buffer
	pc := parser.NewContext()
	pc.Set(linkBaseKey, bodyLinks(cfg))
	err := markdown.Convert([]byte(body), &html, parser.WithContext(pc))
	return html.String(), err
}

// markdown renders ticket bodies. Raw HTML in a body is left out and unsafe
// link targets such as javascript: are dropped, goldmark's defaults. Links to
// files kept with a ticket are marked for the page (see markFiles), other
// relative links lead to the board's pages for tickets and files in the repo
// (see markLinks), and its headings and bold-only paragraphs get ids, for links
// to them (see markParts).
var markdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithASTTransformers(fileTransformer, linkTransformer, partTransformer)),
)

// renderFile renders a markdown file kept with a ticket as a body is, with raw
// HTML left out, but with no links marked as a ticket's files: the file's folder
// isn't the tickets dir, so its relative links lead nowhere, and its relative
// images have no src (see unlinkImages). Its frontmatter, if it has some, is
// left out, as a ticket's is, so it doesn't come out as a rule and a heading.
func renderFile(content []byte) (string, error) {
	var html bytes.Buffer
	err := fileMarkdown.Convert(tickets.WithoutFrontmatter(content), &html)
	return html.String(), err
}

var fileMarkdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithASTTransformers(imageTransformer)),
)

// renderRepoFile renders the markdown file at rel in the repo as a body is, with
// raw HTML and its frontmatter left out, its links and images resolved from its
// own folder (see markLinks), and ids on its parts, for links to them.
func renderRepoFile(cfg *config.Config, rel string, content []byte) (string, error) {
	var html bytes.Buffer
	pc := parser.NewContext()
	pc.Set(linkBaseKey, fileLinks(cfg, rel))
	err := repoMarkdown.Convert(tickets.WithoutFrontmatter(content), &html, parser.WithContext(pc))
	return html.String(), err
}

var repoMarkdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithASTTransformers(linkTransformer, partTransformer)),
)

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
		Rank: t.Rank, Extra: extra, Body: t.Body,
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
