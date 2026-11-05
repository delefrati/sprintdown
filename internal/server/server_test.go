package server

import (
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sprintdown/internal/config"
	"sprintdown/internal/testrepo"
	"sprintdown/internal/tickets"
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

// start returns a test server for r, on the given day.
func start(t *testing.T, r *testrepo.Repo, day string) (*Server, *httptest.Server) {
	t.Helper()
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	flags := config.AddFlags(fs)
	if err := fs.Parse([]string{"--repo", r.Dir}); err != nil {
		t.Fatal(err)
	}
	s, err := New(flags, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	now, _ := time.Parse(time.DateOnly, day)
	s.Now = func() time.Time { return now }
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, ts
}

func get(t *testing.T, url string, header ...string) (*http.Response, []byte) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, body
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
	_, ts := start(t, r, "2026-11-10")

	got := board(t, ts)
	if got.Name != filepath.Base(r.Dir) || got.Today != "2026-11-10" || got.CurrentSprint == nil || *got.CurrentSprint != 1 {
		t.Errorf("name %q, today %q, current %v", got.Name, got.Today, got.CurrentSprint)
	}
	if strings.Join(got.Statuses, ",") != "todo,in-progress,review,done" || strings.Join(got.DoneStatuses, ",") != "done" {
		t.Errorf("statuses %v, done %v", got.Statuses, got.DoneStatuses)
	}
	if len(got.Sprints) != 2 || got.Sprints[0] != (sprintJSON{1, "2026-11-04", "2026-11-17", "First"}) {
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
	if t2.Sprint != "backlog" || t2.Status != "todo" || t2.DependsOn[0] != "SPD-1" || t2.Body != "Some *text*.\n" || t2.BodyHTML != "" {
		t.Errorf("SPD-2 = %+v", t2)
	}
}

func TestBoardIncludesCheckProblems(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	r.Ticket(ticket("SPD-1", "doing", "1"))
	r.WriteFile("tickets/SPD-2.md", "no frontmatter\n")
	_, ts := start(t, r, "2026-11-10")
	got := board(t, ts)
	if len(got.Problems) != 2 || !strings.Contains(got.Problems[0].Msg, `status "doing"`) || got.Problems[1].Path != "tickets/SPD-2.md" {
		t.Errorf("problems %+v", got.Problems)
	}
	if len(got.Tickets) != 1 {
		t.Errorf("a ticket with a problem should still show: %+v", got.Tickets)
	}
}

func TestCurrentSprint(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse(time.DateOnly, s); return v }
	sprints := []tickets.Sprint{
		{Number: 1, Start: d("2026-11-04"), End: d("2026-11-17")},
		{Number: 2, Start: d("2026-11-18"), End: d("2026-12-01")},
		{Number: 3, Start: d("2026-12-10"), End: d("2026-12-20")},
	}
	for day, want := range map[string]int{
		"2026-11-04": 1, "2026-11-17": 1, "2026-11-18": 2, // inside, on both ends
		"2026-10-01": 1, "2026-12-05": 3, // between sprints: the next one
		"2027-01-01": 3, // after all: the last one
	} {
		// A late hour on that day still counts as that day.
		now := d(day).Add(23 * time.Hour)
		if got := CurrentSprint(sprints, now); got == nil || *got != want {
			t.Errorf("%s: got %v, want %d", day, got, want)
		}
	}
	if got := CurrentSprint(nil, time.Now()); got != nil {
		t.Errorf("no sprints: got %d", *got)
	}
}

func TestTicketPageRendersMarkdown(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	tk := ticket("SPD-1", "todo", "1")
	tk.Body = "# Plan\n\n- [x] one\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n<script>alert(1)</script>\n\n[x](javascript:alert(1))"
	r.Ticket(tk)
	_, ts := start(t, r, "2026-11-10")

	res, body := get(t, ts.URL+"/api/tickets/SPD-1")
	if res.StatusCode != 200 {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	var got ticketJSON
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<h1>Plan</h1>", `type="checkbox"`, "<table>"} {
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
	_, ts := start(t, r, "2026-11-10")
	for _, id := range []string{"SPD-2", "..%2F.board.yml", "spd-1"} {
		if res, _ := get(t, ts.URL+"/api/tickets/"+id); res.StatusCode != 404 {
			t.Errorf("%s: status %d, want 404", id, res.StatusCode)
		}
	}
}

func TestReloadsWhenFilesChange(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	r.Ticket(ticket("SPD-1", "todo", "1"))
	_, ts := start(t, r, "2026-11-10")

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

	touch(t, r, ".board.yml", "statuses: [todo, in-progress, done]\n")
	if got := board(t, ts); strings.Join(got.Statuses, ",") != "todo,in-progress,done" {
		t.Errorf("after .board.yml change: statuses %v", got.Statuses)
	}
}

func TestBadReloadKeepsLastGoodLoad(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	_, ts := start(t, r, "2026-11-10")
	res, _ := get(t, ts.URL+"/api/board")
	goodTag := res.Header.Get("ETag")

	touch(t, r, ".board.yml", "ticket_dir: x\n")
	got := board(t, ts)
	if !strings.Contains(got.Error, "ticket_dir") || len(got.Tickets) != 1 {
		t.Errorf("error %q, tickets %d", got.Error, len(got.Tickets))
	}
	if res, _ := get(t, ts.URL+"/api/board", "If-None-Match", goodTag); res.StatusCode != 200 {
		t.Errorf("an error must change the ETag, got status %d", res.StatusCode)
	}

	touch(t, r, ".board.yml", "")
	if got := board(t, ts); got.Error != "" {
		t.Errorf("after fix: error %q", got.Error)
	}
}

func TestNewFailsOnBadSettings(t *testing.T) {
	r := testrepo.New(t).Board("statuses: []\n")
	if _, err := New(nil, func(k string) string {
		if k == "SPRINTDOWN_REPO" {
			return r.Dir
		}
		return ""
	}); err == nil {
		t.Error("want an error")
	}
}

func TestServesThePage(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	_, ts := start(t, r, "2026-11-10")
	for path, ctype := range map[string]string{
		"/": "text/html", "/app.js": "javascript", "/style.css": "text/css",
	} {
		res, body := get(t, ts.URL+path)
		if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Type"), ctype) || len(body) == 0 {
			t.Errorf("%s: status %d, type %q", path, res.StatusCode, res.Header.Get("Content-Type"))
		}
		if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
			t.Errorf("%s: CSP %q", path, csp)
		}
		if cc := res.Header.Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("%s: Cache-Control %q", path, cc)
		}
	}
}

func TestReadOnly(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	_, ts := start(t, r, "2026-11-10")
	for _, path := range []string{"/api/board", "/"} {
		res, err := http.Post(ts.URL+path, "text/plain", strings.NewReader("x"))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("POST %s: status %d, want 405", path, res.StatusCode)
		}
	}
}

func TestExtraFieldsWithOddKeysEncode(t *testing.T) {
	r := testrepo.New(t)
	tk := ticket("SPD-1", "todo", "backlog")
	tk.Extra = []string{"meta:", "  1: one", "  nested: {2: two}"}
	r.Ticket(tk)
	_, ts := start(t, r, "2026-11-10")
	got := board(t, ts)
	if got.Tickets[0].Extra["meta"] == nil {
		t.Errorf("extra %+v", got.Tickets[0].Extra)
	}
}

func TestAddrIsLocalOnly(t *testing.T) {
	if got := Addr(8787); got != "127.0.0.1:8787" {
		t.Errorf("Addr = %q", got)
	}
}

func TestServesSprintdownDocs(t *testing.T) {
	root := filepath.Join("..", "..", "..", "sprintdown-docs")
	if _, err := os.Stat(filepath.Join(root, ".board.yml")); err != nil {
		t.Skip("sprintdown-docs is not checked out next to sprintdown")
	}
	s, err := New(nil, func(k string) string {
		if k == "SPRINTDOWN_REPO" {
			return root
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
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
