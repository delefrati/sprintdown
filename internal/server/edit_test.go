package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// rich is a ticket with a comment on a line, a comment line and an unknown
// field, which every edit must leave as they are.
const rich = "---\n" +
	"id: SPD-3\n" +
	"title: \"A ticket\"   # keep this comment\n" +
	"status: todo\n" +
	"sprint: 1\n" +
	"points: 2\n" +
	"depends_on: [SPD-1]\n" +
	"labels: [ux, api]\n" +
	"# a comment line\n" +
	"---\n" +
	"\n" +
	"Body.\n"

// setupEdit is setupMove with rich pushed as SPD-3 and pulled in.
func setupEdit(t *testing.T) *moveEnv {
	t.Helper()
	e := setupMove(t, nil)
	testrepo.PushFrom(t, e.bare, "tickets/SPD-3.md", rich, "elsewhere: SPD-3")
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	return e
}

// edit posts an edit and decodes the answer.
func (e *moveEnv) edit(t *testing.T, id, field string, from, to any) (int, moveResponse) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"field": field, "from": from, "to": to})
	if err != nil {
		t.Fatal(err)
	}
	res, data := doBody(t, "POST", e.ts.URL+"/api/tickets/"+id+"/edit", strings.NewReader(string(body)))
	var out moveResponse
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return res.StatusCode, out
}

func TestEditEachField(t *testing.T) {
	for _, tc := range []struct {
		name     string
		field    string
		from, to any
		// old is the line that changes, "" when one is added; new is what
		// it becomes, "" when it's removed.
		old, new string
		commit   string
	}{
		{"title, quoted as it was, keeping its comment", "title", "A ticket", "Fix: the crash",
			"title: \"A ticket\"   # keep this comment\n", "title: \"Fix: the crash\"   # keep this comment\n",
			`SPD-3: title "A ticket" → "Fix: the crash"`},
		{"add owner", "owner", nil, "alice", "", "owner: alice\n", "SPD-3: owner none → alice"},
		{"points", "points", 2, 3.5, "points: 2\n", "points: 3.5\n", "SPD-3: points 2 → 3.5"},
		{"remove points", "points", 2, nil, "points: 2\n", "", "SPD-3: points 2 → none"},
		{"add epic", "epic", nil, "filters", "", "epic: filters\n", "SPD-3: epic none → filters, new epic SPD-4"},
		{"depends_on", "depends_on", []string{"SPD-1"}, []string{"SPD-1", "SPD-2"},
			"depends_on: [SPD-1]\n", "depends_on: [SPD-1, SPD-2]\n", "SPD-3: depends_on [SPD-1] → [SPD-1, SPD-2]"},
		{"clear depends_on", "depends_on", []string{"SPD-1"}, []string{}, "depends_on: [SPD-1]\n", "", "SPD-3: depends_on [SPD-1] → none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := setupEdit(t)
			code, res := e.edit(t, "SPD-3", tc.field, tc.from, tc.to)
			if code != 200 || !res.Pushed || res.Error != "" {
				t.Fatalf("status %d: %+v", code, res)
			}
			want := strings.Replace(rich, tc.old, tc.new, 1)
			if tc.old == "" {
				want = strings.Replace(rich, "---\n\n", tc.new+"---\n\n", 1) // a new field ends the frontmatter
			}
			if got := e.remote(t, "tickets/SPD-3.md"); got+"\n" != want {
				t.Errorf("the remote has:\n%s\nwant:\n%s", got, want)
			}
			if got, _, _ := strings.Cut(e.remoteLog(t), "\n"); got != tc.commit {
				t.Errorf("commit %q, want %q", got, tc.commit)
			}
			if res.Ticket == nil {
				t.Fatal("the answer has no ticket")
			}
		})
	}
}

// Cancelling is an edit of the status, which takes a ticket off the board's
// columns but not out of the repo, and an edit brings it back.
func TestEditCancelsAndRestoresATicket(t *testing.T) {
	e := setupEdit(t)
	code, res := e.edit(t, "SPD-3", "status", "todo", "cancelled")
	if code != 200 || !res.Pushed || res.Error != "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.remote(t, "tickets/SPD-3.md") + "\n"; got != strings.Replace(rich, "status: todo\n", "status: cancelled\n", 1) {
		t.Errorf("the remote has:\n%s", got)
	}
	if got, _, _ := strings.Cut(e.remoteLog(t), "\n"); got != "SPD-3: status todo → cancelled" {
		t.Errorf("commit %q", got)
	}

	code, res = e.edit(t, "SPD-3", "status", "cancelled", "in-progress")
	if code != 200 || !res.Pushed || res.Ticket == nil || res.Ticket.Status != "in-progress" {
		t.Fatalf("status %d: %+v", code, res)
	}
}

// A status that's neither a column nor a cancelled one is still refused.
func TestEditRefusesAnUnknownStatus(t *testing.T) {
	e := setupEdit(t)
	if code, res := e.edit(t, "SPD-3", "status", "todo", "gone"); code != http.StatusUnprocessableEntity {
		t.Errorf("status %d: %+v", code, res)
	}
}

func TestEditsAddUpAndKeepTheRest(t *testing.T) {
	e := setupEdit(t)
	for _, step := range []struct {
		field    string
		from, to any
	}{
		{"owner", nil, "alice"},
		{"title", "A ticket", "yes"},
		{"owner", "alice", "bob"},
		{"epic", nil, "a: b"},
		{"points", 2, nil},
		{"owner", "bob", nil},
	} {
		if code, res := e.edit(t, "SPD-3", step.field, step.from, step.to); code != 200 {
			t.Fatalf("%s %v → %v: status %d: %+v", step.field, step.from, step.to, code, res)
		}
	}
	got := e.remote(t, "tickets/SPD-3.md") + "\n"
	want := strings.NewReplacer(
		`title: "A ticket"`, `title: "yes"`,
		"points: 2\n", "",
		"---\n\n", "epic: 'a: b'\n---\n\n",
	).Replace(rich)
	if got != want {
		t.Errorf("the remote has:\n%s\nwant:\n%s", got, want)
	}
	tk := board(t, e.ts).Tickets[2]
	if tk.ID != "SPD-3" || tk.Title != "yes" || tk.Epic != "a: b" || tk.Owner != "" || tk.Points != nil {
		t.Errorf("the board shows %+v", tk)
	}
}

func TestEditOfAChangedValueIsAConflict(t *testing.T) {
	e := setupEdit(t)
	code, res := e.edit(t, "SPD-3", "title", "An old title", "New")
	if code != 409 || !strings.Contains(res.Error, `its title is "A ticket" now, not "An old title"`) {
		t.Errorf("status %d: %+v", code, res)
	}
	if res.Ticket == nil || res.Ticket.Title != "A ticket" {
		t.Errorf("the answer's ticket is %+v, want it as it is now", res.Ticket)
	}
	code, res = e.edit(t, "SPD-3", "owner", "alice", "bob")
	if code != 409 || !strings.Contains(res.Error, "its owner is not set now") {
		t.Errorf("owner: status %d: %+v", code, res)
	}
	if got := e.remote(t, "tickets/SPD-3.md") + "\n"; got != rich {
		t.Errorf("the remote changed:\n%s", got)
	}
}

func TestCheckerStopsABadDependsOn(t *testing.T) {
	for _, deps := range [][]string{{"SPD-99"}, {"SPD-3"}} {
		e := setupEdit(t)
		code, res := e.edit(t, "SPD-3", "depends_on", []string{"SPD-1"}, deps)
		if code != 422 || len(res.Problems) == 0 || !strings.Contains(res.Error, "the edit would break the ticket") {
			t.Errorf("%v: status %d: %+v", deps, code, res)
		}
		if got := e.remote(t, "tickets/SPD-3.md") + "\n"; got != rich {
			t.Errorf("%v: the remote changed:\n%s", deps, got)
		}
		if got := board(t, e.ts).Tickets[2].DependsOn; len(got) != 1 || got[0] != "SPD-1" {
			t.Errorf("%v: the board shows depends_on %v, want the file put back", deps, got)
		}
	}
}

func TestBadEdits(t *testing.T) {
	e := setupEdit(t)
	for _, tc := range []struct{ path, body, want string }{
		{"edit", `{"field":"id","from":"SPD-3","to":"SPD-4"}`, `id\" can't be edited`},
		{"edit", `{"field":"points","from":2,"to":"three"}`, "want a number"},
		{"edit", `{"field":"title","from":"A ticket","to":"two\nlines"}`, "single line"},
		{"edit", `{"field":"depends_on","from":["SPD-1"],"to":"SPD-2"}`, "want a list of ticket IDs"},
		{"edit", `{"field":"status","from":"todo","to":null}`, "every ticket has a status"},
		{"edit", `{"field":"owner","from":null,"to":""}`, "from and to are both not set"},
		{"move", `{"field":"title","from":"A ticket","to":"B"}`, "field must be status or sprint"},
	} {
		res, data := doBody(t, "POST", e.ts.URL+"/api/tickets/SPD-3/"+tc.path, strings.NewReader(tc.body))
		if res.StatusCode != 400 || !strings.Contains(string(data), tc.want) {
			t.Errorf("%s %s: status %d: %s; want 400 with %q", tc.path, tc.body, res.StatusCode, data, tc.want)
		}
	}
}

func TestEditCanMoveToo(t *testing.T) {
	e := setupEdit(t)
	if code, res := e.edit(t, "SPD-3", "sprint", "01", "backlog"); code != 200 || res.Ticket.Sprint != "backlog" {
		t.Errorf("status %d: %+v", code, res)
	}
	if got, _, _ := strings.Cut(e.remoteLog(t), "\n"); got != "SPD-3: sprint 1 → backlog" {
		t.Errorf("commit %q", got)
	}
}

func TestClearingARequiredFieldIsStopped(t *testing.T) {
	e := setupEdit(t)
	code, res := e.edit(t, "SPD-3", "title", "A ticket", nil)
	if code != 422 || len(res.Problems) == 0 {
		t.Errorf("status %d: %+v", code, res)
	}
	if got := e.remote(t, "tickets/SPD-3.md") + "\n"; got != rich {
		t.Errorf("the remote changed:\n%s", got)
	}
}

func TestEditNeedsFromAndTo(t *testing.T) {
	e := setupEdit(t)
	for _, body := range []string{`{"field":"points","from":2}`, `{"field":"points","to":3}`} {
		res, data := doBody(t, "POST", e.ts.URL+"/api/tickets/SPD-3/edit", strings.NewReader(body))
		if res.StatusCode != 400 || !strings.Contains(string(data), "is missing") {
			t.Errorf("%s: status %d: %s", body, res.StatusCode, data)
		}
	}
	if got := e.remote(t, "tickets/SPD-3.md") + "\n"; got != rich {
		t.Errorf("the remote changed:\n%s", got)
	}
}

// Removing a line moves the lines after it, and their problems: a problem the
// ticket had doesn't count as new.
func TestRemovingALineKeepsTheProblemsBelowIt(t *testing.T) {
	e := setupEdit(t)
	bad := strings.Replace(rich, "labels: [ux, api]\n", "owner: ana\npoints: three\nlabels: [ux, api]\n", 1)
	bad = strings.Replace(bad, "points: 2\n", "", 1)
	testrepo.PushFrom(t, e.bare, "tickets/SPD-3.md", bad, "elsewhere: SPD-3 bad points")
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	if code, res := e.edit(t, "SPD-3", "owner", "ana", nil); code != 200 {
		t.Errorf("status %d: %+v", code, res)
	}
}

func TestEditsAValueWithSpacesAround(t *testing.T) {
	e := setupEdit(t)
	testrepo.PushFrom(t, e.bare, "tickets/SPD-3.md", strings.Replace(rich, `"A ticket"`, `" padded "`, 1), "elsewhere: SPD-3 padded")
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	if code, res := e.edit(t, "SPD-3", "title", " padded ", "Tidy"); code != 200 {
		t.Errorf("status %d: %+v", code, res)
	}
}

func TestEditTheBody(t *testing.T) {
	e := setupEdit(t)
	code, res := e.edit(t, "SPD-3", "body", "Body.\n", "New *body*.\n\nWith two paragraphs.")
	if code != 200 || !res.Pushed {
		t.Fatalf("status %d: %+v", code, res)
	}
	want := strings.Replace(rich, "Body.\n", "New *body*.\n\nWith two paragraphs.\n", 1)
	if got := e.remote(t, "tickets/SPD-3.md") + "\n"; got != want {
		t.Errorf("the remote has:\n%s\nwant:\n%s", got, want)
	}
	if got, _, _ := strings.Cut(e.remoteLog(t), "\n"); got != "SPD-3: edit the body" {
		t.Errorf("commit %q", got)
	}
}

func TestBodyEditedElsewhereIsAConflict(t *testing.T) {
	e := setupEdit(t)
	theirs := strings.Replace(rich, "Body.\n", "Their body.\n", 1)
	testrepo.PushFrom(t, e.bare, "tickets/SPD-3.md", theirs, "elsewhere: SPD-3 body")
	code, res := e.edit(t, "SPD-3", "body", "Body.\n", "Mine.")
	if code != 409 || !strings.Contains(res.Error, "its body was edited") {
		t.Fatalf("status %d: %+v", code, res)
	}
	if res.Ticket == nil || res.Ticket.Body != "Their body.\n" {
		t.Errorf("the answer's ticket %+v, want their body to show", res.Ticket)
	}
	if got := e.remote(t, "tickets/SPD-3.md") + "\n"; got != theirs {
		t.Errorf("their body was overwritten:\n%s", got)
	}
}

func TestTicketPageHasTheBodyToEdit(t *testing.T) {
	e := setupEdit(t)
	_, data := get(t, e.ts.URL+"/api/tickets/SPD-3")
	var page ticketPageJSON
	if err := json.Unmarshal(data, &page); err != nil {
		t.Fatal(err)
	}
	if page.Body != "Body.\n" || !strings.Contains(page.BodyHTML, "<p>Body.</p>") {
		t.Errorf("body %q, html %q", page.Body, page.BodyHTML)
	}
}

func TestPreviewLeavesOutRawHTML(t *testing.T) {
	e := setupEdit(t)
	res, data := doBody(t, "POST", e.ts.URL+"/api/preview",
		strings.NewReader(`{"body":"# Title\n\n<script>alert(1)</script>\n\n<b>bold</b> and **bold**\n\n[x](javascript:alert(1))"}`))
	var out struct{ HTML string }
	if err := json.Unmarshal(data, &out); err != nil || res.StatusCode != 200 {
		t.Fatalf("status %d: %s", res.StatusCode, data)
	}
	if !strings.Contains(out.HTML, `<h1 id="user-content-title">Title</h1>`) || !strings.Contains(out.HTML, "<strong>bold</strong>") {
		t.Errorf("html %q", out.HTML)
	}
	for _, bad := range []string{"<script", "<b>", "javascript:"} {
		if strings.Contains(out.HTML, bad) {
			t.Errorf("html has %s: %q", bad, out.HTML)
		}
	}
}

func TestEditABodyWithoutANewlineAtTheEnd(t *testing.T) {
	e := setupEdit(t)
	testrepo.PushFrom(t, e.bare, "tickets/SPD-3.md", strings.TrimSuffix(rich, "\n"), "elsewhere: SPD-3 no newline")
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	if code, res := e.edit(t, "SPD-3", "body", "Body.", "New."); code != 200 {
		t.Errorf("status %d: %+v", code, res)
	}
}

// setupEpic has SPD-4, an epic ticket, with this color line, if any.
func setupEpic(t *testing.T, colorLine string) *moveEnv {
	t.Helper()
	e := setupMove(t, nil)
	file := "---\nid: SPD-4\ntitle: \"Filters\"\nstatus: todo\nsprint: backlog\ntype: epic\n" + colorLine + "---\n\nAbout filters.\n"
	testrepo.PushFrom(t, e.bare, "tickets/SPD-4.md", file, "elsewhere: SPD-4")
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestEditAnEpicsColor(t *testing.T) {
	for _, tc := range []struct {
		name, line, want string
		from, to         any
		commit           string
	}{
		{"set", "", "color: \"#d9775f\"\n", nil, "#d9775f", `SPD-4: color none → "#d9775f"`},
		{"change", "color: \"#5ec59f\"\n", "color: \"#d9775f\"\n", "#5ec59f", "#d9775f", `SPD-4: color "#5ec59f" → "#d9775f"`},
		{"clear", "color: \"#5ec59f\"\n", "", "#5ec59f", nil, `SPD-4: color "#5ec59f" → none`},
		{"fix a bad one", "color: red\n", "color: \"#d9775f\"\n", "red", "#d9775f", `SPD-4: color red → "#d9775f"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := setupEpic(t, tc.line)
			code, res := e.edit(t, "SPD-4", "color", tc.from, tc.to)
			if code != 200 || !res.Pushed {
				t.Fatalf("status %d: %+v", code, res)
			}
			want := "---\nid: SPD-4\ntitle: \"Filters\"\nstatus: todo\nsprint: backlog\ntype: epic\n" + tc.want + "---\n\nAbout filters."
			if got := e.remote(t, "tickets/SPD-4.md"); got != want {
				t.Errorf("the remote has:\n%s\nwant:\n%s", got, want)
			}
			if got, _, _ := strings.Cut(e.remoteLog(t), "\n"); got != tc.commit {
				t.Errorf("commit %q, want %q", got, tc.commit)
			}
			if tc.to != nil && res.Ticket.Extra["color"] != tc.to {
				t.Errorf("the answer's ticket: %+v", res.Ticket.Extra)
			}
		})
	}
}

func TestColorIsRefusedOnATicketThatIsntAnEpic(t *testing.T) {
	e := setupEdit(t)
	log := e.remoteLog(t)
	code, res := e.edit(t, "SPD-3", "color", nil, "#d9775f")
	if code != 400 || !strings.Contains(res.Error, "isn't an epic") {
		t.Errorf("status %d: %+v", code, res)
	}
	if got := e.remoteLog(t); got != log {
		t.Errorf("it committed: %s", got)
	}
}

func TestCheckerStopsABadColor(t *testing.T) {
	e := setupEpic(t, "")
	log := e.remoteLog(t)
	code, res := e.edit(t, "SPD-4", "color", nil, "red")
	if code != 422 || len(res.Problems) != 1 || !strings.Contains(res.Problems[0].Msg, "six hex digits") {
		t.Errorf("status %d: %+v", code, res)
	}
	if got := e.remoteLog(t); got != log {
		t.Errorf("it committed: %s", got)
	}
}

func TestEditOfAColorThatChangedIsAConflict(t *testing.T) {
	e := setupEpic(t, "color: \"#5ec59f\"\n")
	code, res := e.edit(t, "SPD-4", "color", "#111111", "#d9775f")
	if code != 409 || !strings.Contains(res.Error, "changed") {
		t.Errorf("status %d: %+v", code, res)
	}
}
