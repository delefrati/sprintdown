package server

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"sprintdown/internal/testrepo"
)

const sprintsYAML = `- number: 1
  start: 2026-11-04
  end: 2026-11-17
  goal: First
- number: 2
  start: 2026-11-18
  end: 2026-12-01
`

func ticket(id, status, sprint string) testrepo.Ticket {
	return testrepo.Ticket{ID: id, Title: "Ticket " + id, Status: status, Sprint: sprint}
}

// start returns a test server for the tickets repo in dir, on the given day.
func start(t *testing.T, dir, day string) (*Server, *httptest.Server) {
	t.Helper()
	return startEnv(t, testrepo.RepoEnv(dir), day)
}

// testPage stands in for the built page, so the Go tests don't need the page
// built. TestBuiltPage checks the real one.
var testPage = fstest.MapFS{
	"index.html":       {Data: []byte(`<!DOCTYPE html><script type="module" src="/assets/app.js"></script>`)},
	"assets/app.js":    {Data: []byte("console.log(1)\n")},
	"assets/style.css": {Data: []byte("body{}\n")},
}

// startEnv is start with the settings from getenv.
func startEnv(t *testing.T, getenv func(string) string, day string) (*Server, *httptest.Server) {
	t.Helper()
	return startPage(t, getenv, day, testPage)
}

// startPage is startEnv with page as the page's files.
func startPage(t *testing.T, getenv func(string) string, day string, page fs.FS) (*Server, *httptest.Server) {
	t.Helper()
	s, err := New(nil, getenv)
	if err != nil {
		t.Fatal(err)
	}
	s.page = page
	now, _ := time.Parse(time.DateOnly, day)
	s.Now = func() time.Time { return now }
	return s, serve(t, s)
}

// serve serves s for the test, on a new port.
func serve(t *testing.T, s *Server) *httptest.Server {
	t.Helper()
	ts := httptest.NewUnstartedServer(nil) // listens now, so its address is known
	ts.Config.Handler = s.Handler(ts.Listener.Addr().String())
	ts.Start()
	tokens[ts.URL] = s.Token
	t.Cleanup(func() {
		ts.Close()
		delete(tokens, ts.URL)
	})
	return ts
}

// tokens maps each test server's URL to its startup token. Requests made with
// get and do carry it, unless the test sets the header itself.
var tokens = map[string]string{}

func get(t *testing.T, url string, header ...string) (*http.Response, []byte) {
	t.Helper()
	return do(t, "GET", url, header...)
}

// do makes a request with the given header names and values, and returns the
// response with its body read.
func do(t *testing.T, method, url string, header ...string) (*http.Response, []byte) {
	t.Helper()
	return doBody(t, method, url, nil, header...)
}

// doBody is do with a request body.
func doBody(t *testing.T, method, url string, body io.Reader, header ...string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	for base, token := range tokens {
		if strings.HasPrefix(url, base+"/") {
			req.Header.Set(TokenHeader, token)
		}
	}
	for i := 0; i+1 < len(header); i += 2 {
		if header[i] == "Host" {
			req.Host = header[i+1] // the client ignores a Host header field
			continue
		}
		req.Header.Set(header[i], header[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, data
}

func board(t *testing.T, ts *httptest.Server) boardJSON {
	t.Helper()
	res, body := get(t, ts.URL+"/api/board")
	if res.StatusCode != 200 {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	var b boardJSON
	if err := json.Unmarshal(body, &b); err != nil {
		t.Fatal(err)
	}
	return b
}

// touch writes a file and moves its time forward, so a change is seen even on
// file systems with coarse timestamps.
func touch(t *testing.T, r *testrepo.Repo, rel, content string) {
	t.Helper()
	r.WriteFile(rel, content)
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(r.Dir, rel), later, later); err != nil {
		t.Fatal(err)
	}
}

func TestBoardJSON(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	a := ticket("SPD-1", "done", "1")
	a.Owner, a.Points, a.Epic = "dana", "2", "setup"
	a.Extra = []string{"labels: [ux]"}
	b := ticket("SPD-2", "todo", "backlog")
	b.DependsOn = []string{"SPD-1"}
	b.Body = "Some *text*."
	r.Ticket(a).Ticket(b)
	_, ts := start(t, r.Dir, "2026-11-10")

	got := board(t, ts)
	if got.Name != filepath.Base(r.Dir) || got.CurrentSprint == nil || *got.CurrentSprint != 1 {
		t.Errorf("name %q, current %v", got.Name, got.CurrentSprint)
	}
	if strings.Join(got.Statuses, ",") != "todo,in-progress,review,done" || strings.Join(got.DoneStatuses, ",") != "done" {
		t.Errorf("statuses %v, done %v", got.Statuses, got.DoneStatuses)
	}
	if strings.Join(got.CancelledStatuses, ",") != "cancelled" {
		t.Errorf("cancelled statuses %v", got.CancelledStatuses)
	}
	if len(got.Sprints) != 2 || got.Sprints[0] != (sprintJSON{Number: 1, Start: "2026-11-04", End: "2026-11-17", Goal: "First", State: "active"}) {
		t.Errorf("sprints %+v", got.Sprints)
	}
	if len(got.Tickets) != 2 || len(got.Problems) != 0 {
		t.Fatalf("tickets %+v, problems %+v", got.Tickets, got.Problems)
	}
	t1, t2 := got.Tickets[0], got.Tickets[1]
	if t1.ID != "SPD-1" || t1.Path != "tickets/SPD-1.md" || t1.Owner != "dana" || t1.Points == nil || *t1.Points != 2 ||
		t1.Epic != "setup" || len(t1.DependsOn) != 0 || len(t1.Extra["labels"].([]any)) != 1 {
		t.Errorf("SPD-1 = %+v", t1)
	}
	if t2.Sprint != "backlog" || t2.Status != "todo" || t2.DependsOn[0] != "SPD-1" || t2.Body != "Some *text*.\n" {
		t.Errorf("SPD-2 = %+v", t2)
	}
}

func TestBoardIncludesCheckProblems(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	r.Ticket(ticket("SPD-1", "doing", "1"))
	r.WriteFile("tickets/SPD-2.md", "no frontmatter\n")
	_, ts := start(t, r.Dir, "2026-11-10")
	got := board(t, ts)
	if len(got.Problems) != 2 || !strings.Contains(got.Problems[0].Msg, `status "doing"`) || got.Problems[1].Path != "tickets/SPD-2.md" {
		t.Errorf("problems %+v", got.Problems)
	}
	if len(got.Tickets) != 1 {
		t.Errorf("a ticket with a problem should still show: %+v", got.Tickets)
	}
}

// The board opens on the active sprint, from the sprints file, whatever the
// dates say: here today is in sprint 2's dates, but sprint 3 has started.
func TestBoardOpensOnTheActiveSprint(t *testing.T) {
	r := testrepo.New(t).Sprints(`- number: 1
  start: 2026-11-04
  end: 2026-11-04
  state: closed
- number: 2
  start: 2026-11-05
  end: 2026-11-05
  state: closed
- number: 3
  start: 2026-11-06
  end: 2026-11-06
  state: active
- number: 4
  start: 2026-11-07
  end: 2026-11-07
`)
	r.Ticket(ticket("SPD-1", "todo", "3"))
	_, ts := start(t, r.Dir, "2026-11-05")
	b := board(t, ts)
	if b.CurrentSprint == nil || *b.CurrentSprint != 3 {
		t.Errorf("current sprint %v, want 3", b.CurrentSprint)
	}
	var states []string
	for _, sp := range b.Sprints {
		states = append(states, fmt.Sprintf("%d:%s", sp.Number, sp.State))
	}
	if got := strings.Join(states, " "); got != "1:closed 2:closed 3:active 4:planned" {
		t.Errorf("states %s", got)
	}
}

// A sprint without a state gets one from its dates, so the board can change at
// midnight with no file changed: the ETag has the day in it.
func TestBoardChangesWithTheDay(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	r.Ticket(ticket("SPD-1", "todo", "1"))
	s, ts := start(t, r.Dir, "2026-11-17")
	before, _ := get(t, ts.URL+"/api/board")
	next, _ := time.Parse(time.DateOnly, "2026-11-18")
	s.Now = func() time.Time { return next }
	res, _ := get(t, ts.URL+"/api/board", "If-None-Match", before.Header.Get("ETag"))
	if res.StatusCode != 200 {
		t.Fatalf("next day, same ETag: status %d, want 200", res.StatusCode)
	}
	if b := board(t, ts); b.CurrentSprint == nil || *b.CurrentSprint != 2 || b.Sprints[0].State != "closed" {
		t.Errorf("next day: current %v, sprint 1 %s", b.CurrentSprint, b.Sprints[0].State)
	}
}

func TestTicketPageRendersMarkdown(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	tk := ticket("SPD-1", "todo", "1")
	tk.Body = "# Plan\n\n- [x] one\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n<script>alert(1)</script>\n\n[x](javascript:alert(1))"
	r.Ticket(tk)
	_, ts := start(t, r.Dir, "2026-11-10")

	res, body := get(t, ts.URL+"/api/tickets/SPD-1")
	if res.StatusCode != 200 {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	var got ticketPageJSON
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<h1 id="user-content-plan">Plan</h1>`, `type="checkbox"`, "<table>"} {
		if !strings.Contains(got.BodyHTML, want) {
			t.Errorf("body_html lacks %q:\n%s", want, got.BodyHTML)
		}
	}
	for _, bad := range []string{"<script", "javascript:"} {
		if strings.Contains(got.BodyHTML, bad) {
			t.Errorf("body_html contains %q:\n%s", bad, got.BodyHTML)
		}
	}
}

func TestUnknownTicketIs404(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	_, ts := start(t, r.Dir, "2026-11-10")
	for _, id := range []string{"SPD-2", "..%2Fsprintdown.yml", "spd-1"} {
		if res, _ := get(t, ts.URL+"/api/tickets/"+id); res.StatusCode != 404 {
			t.Errorf("%s: status %d, want 404", id, res.StatusCode)
		}
	}
}

func TestReloadsWhenFilesChange(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	r.Ticket(ticket("SPD-1", "todo", "1"))
	_, ts := start(t, r.Dir, "2026-11-10")

	res, _ := get(t, ts.URL+"/api/board")
	etag := res.Header.Get("ETag")
	if etag == "" {
		t.Fatal("no ETag")
	}
	if res, _ := get(t, ts.URL+"/api/board", "If-None-Match", etag); res.StatusCode != 304 {
		t.Errorf("unchanged: status %d, want 304", res.StatusCode)
	}

	touch(t, r, "tickets/SPD-1.md", ticket("SPD-1", "in-progress", "1").Render())
	touch(t, r, "tickets/SPD-2.md", ticket("SPD-2", "todo", "backlog").Render())
	res, _ = get(t, ts.URL+"/api/board", "If-None-Match", etag)
	if res.StatusCode != 200 || res.Header.Get("ETag") == etag {
		t.Fatalf("changed: status %d, ETag %s", res.StatusCode, res.Header.Get("ETag"))
	}
	got := board(t, ts)
	if len(got.Tickets) != 2 || got.Tickets[0].Status != "in-progress" {
		t.Errorf("tickets %+v", got.Tickets)
	}

	if err := os.Remove(filepath.Join(r.Dir, "tickets", "SPD-2.md")); err != nil {
		t.Fatal(err)
	}
	if got := board(t, ts); len(got.Tickets) != 1 {
		t.Errorf("after delete: %d tickets", len(got.Tickets))
	}

	touch(t, r, "sprintdown.yml", "statuses: [todo, in-progress, done]\n")
	if got := board(t, ts); strings.Join(got.Statuses, ",") != "todo,in-progress,done" {
		t.Errorf("after sprintdown.yml change: statuses %v", got.Statuses)
	}
}

func TestBadReloadKeepsLastGoodLoad(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	_, ts := start(t, r.Dir, "2026-11-10")
	res, _ := get(t, ts.URL+"/api/board")
	goodTag := res.Header.Get("ETag")

	touch(t, r, "sprintdown.yml", "ticket_dir: x\n")
	got := board(t, ts)
	if !strings.Contains(got.Error, "ticket_dir") || len(got.Tickets) != 1 {
		t.Errorf("error %q, tickets %d", got.Error, len(got.Tickets))
	}
	if res, _ := get(t, ts.URL+"/api/board", "If-None-Match", goodTag); res.StatusCode != 200 {
		t.Errorf("an error must change the ETag, got status %d", res.StatusCode)
	}

	touch(t, r, "sprintdown.yml", "")
	if got := board(t, ts); got.Error != "" {
		t.Errorf("after fix: error %q", got.Error)
	}
}

func TestNewFailsOnBadSettings(t *testing.T) {
	r := testrepo.New(t).Board("statuses: []\n")
	if _, err := New(nil, testrepo.RepoEnv(r.Dir)); err == nil {
		t.Error("want an error")
	}
}

func TestServesThePage(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	_, ts := start(t, r.Dir, "2026-11-10")
	immutable := "public, max-age=31536000, immutable"
	for path, ctype := range map[string]string{
		"/": "text/html", "/assets/app.js": "javascript", "/assets/style.css": "text/css",
	} {
		res, body := get(t, ts.URL+path)
		if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Type"), ctype) || len(body) == 0 {
			t.Errorf("%s: status %d, type %q", path, res.StatusCode, res.Header.Get("Content-Type"))
		}
		if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
			t.Errorf("%s: CSP %q", path, csp)
		}
		want := "no-cache"
		if strings.HasPrefix(path, "/assets/") {
			want = immutable // its name has a hash of its content
		}
		if cc := res.Header.Get("Cache-Control"); cc != want {
			t.Errorf("%s: Cache-Control %q, want %q", path, cc, want)
		}
	}
	// The API is asked for again. An asset that doesn't exist isn't kept:
	// the file server's error answer has no Cache-Control.
	if res, _ := get(t, ts.URL+"/api/board"); res.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("/api/board: Cache-Control %q, want no-cache", res.Header.Get("Cache-Control"))
	}
	for _, path := range []string{"/assets/gone.js", "/assets/"} {
		if res, _ := get(t, ts.URL+path); res.Header.Get("Cache-Control") == immutable {
			t.Errorf("%s: status %d, kept for good", path, res.StatusCode)
		}
	}
}

func TestPageNotBuilt(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	s, ts := startPage(t, testrepo.RepoEnv(r.Dir), "2026-11-10", fstest.MapFS{})
	if s.PageBuilt() {
		t.Error("PageBuilt with no index.html")
	}
	res, body := get(t, ts.URL+"/")
	if res.StatusCode != http.StatusServiceUnavailable || string(body) != pageNotBuilt+"\n" {
		t.Errorf("/: status %d, body %q", res.StatusCode, body)
	}
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("/: CSP %q", csp)
	}
	for _, path := range []string{"/assets/app.js", "/api/nothing"} {
		if res, _ := get(t, ts.URL+path); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", path, res.StatusCode)
		}
	}
	if res, body := get(t, ts.URL+"/api/board"); res.StatusCode != http.StatusOK {
		t.Errorf("/api/board: status %d, body %s", res.StatusCode, body)
	}
}

// TestBuiltPage checks that the page build.sh builds is where the server
// embeds it, that all of it is embedded, and that every file it links to is
// there. The page build itself
// fails on anything inline, which the CSP would block. It skips when the page
// isn't built.
func TestBuiltPage(t *testing.T) {
	page := builtPage()
	html, err := fs.ReadFile(page, "index.html")
	if err != nil {
		t.Skip("the page isn't built; ./test.sh builds it")
	}
	links := regexp.MustCompile(`\s(?:src|href)="(/[^/"][^"]*)"`).FindAllStringSubmatch(string(html), -1)
	scripts := 0
	for _, l := range links {
		if _, err := fs.Stat(page, l[1][1:]); err != nil {
			t.Errorf("index.html links to %s, which isn't in the build: %v", l[1], err)
		}
		if strings.HasSuffix(l[1], ".js") {
			scripts++
		}
	}
	if scripts == 0 {
		t.Errorf("index.html loads no script from this server:\n%s", html)
	}
	// Every file the build wrote is embedded, including ones whose names
	// start with _ or ., which a plain embed pattern leaves out.
	err = fs.WalkDir(os.DirFS("web/dist"), ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if _, err := fs.Stat(page, path); err != nil {
				t.Errorf("%s is in web/dist but not embedded", path)
			}
		}
		return err
	})
	if err != nil {
		t.Error(err)
	}
}

func TestOnlyMovesTakePOST(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	_, ts := start(t, r.Dir, "2026-11-10")
	for _, path := range []string{"/api/board", "/api/collaborators", "/"} {
		if res, _ := do(t, "POST", ts.URL+path); res.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("POST %s: status %d, want 405", path, res.StatusCode)
		}
	}
}

func TestExtraFieldsWithOddKeysEncode(t *testing.T) {
	r := testrepo.New(t)
	tk := ticket("SPD-1", "todo", "backlog")
	tk.Extra = []string{"meta:", "  1: one", "  nested: {2: two}"}
	r.Ticket(tk)
	_, ts := start(t, r.Dir, "2026-11-10")
	got := board(t, ts)
	if got.Tickets[0].Extra["meta"] == nil {
		t.Errorf("extra %+v", got.Tickets[0].Extra)
	}
}

func TestNonFiniteExtraStillServesTheBoard(t *testing.T) {
	r := testrepo.New(t)
	tk := ticket("SPD-1", "todo", "backlog")
	tk.Extra = []string{"estimate: .inf"}
	r.Ticket(tk)
	_, ts := start(t, r.Dir, "2026-11-10")
	if got := board(t, ts); got.Tickets[0].Extra["estimate"] != "+Inf" {
		t.Errorf("extra %+v", got.Tickets[0].Extra)
	}
}

func TestUnencodableResponseIs500(t *testing.T) {
	rec := httptest.NewRecorder()
	writeJSON(rec, http.StatusOK, map[string]any{"x": math.Inf(1)})
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), "can't encode") {
		t.Errorf("status %d, body %q", rec.Code, rec.Body)
	}
}

func TestTicketWithoutBodyHasEmptyBodyHTML(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	_, ts := start(t, r.Dir, "2026-11-10")
	_, body := get(t, ts.URL+"/api/tickets/SPD-1")
	var got map[string]any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if v, ok := got["body_html"]; !ok || v != "" {
		t.Errorf("body_html = %#v, present %v; want an empty string", v, ok)
	}
	if _, ok := got["body"]; ok {
		t.Errorf("the ticket page shouldn't carry the markdown body: %s", body)
	}
}

func TestAddrIsLocalOnly(t *testing.T) {
	if got := Addr(8787); got != "127.0.0.1:8787" {
		t.Errorf("Addr = %q", got)
	}
}

func TestServesSprintdownDocs(t *testing.T) {
	_, ts := start(t, testrepo.SprintdownDocs(t), time.Now().Format(time.DateOnly))
	got := board(t, ts)
	if len(got.Tickets) == 0 || len(got.Problems) != 0 {
		t.Errorf("%d tickets, problems %+v", len(got.Tickets), got.Problems)
	}
	for _, tk := range got.Tickets {
		if res, _ := get(t, ts.URL+"/api/tickets/"+tk.ID); res.StatusCode != 200 {
			t.Errorf("%s: status %d", tk.ID, res.StatusCode)
		}
	}
}

func TestBoardHasTheAvatarURL(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML).Board("avatar_url: https://github.com/{owner}.png\n")
	r.Ticket(ticket("SPD-1", "todo", "1"))
	_, ts := start(t, r.Dir, "2026-11-10")
	if got := board(t, ts).AvatarURL; got != "https://github.com/{owner}.png" {
		t.Errorf("avatar_url %q", got)
	}
}
