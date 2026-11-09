package server

import (
	"encoding/json"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// create posts a new ticket and decodes the answer.
func (e *moveEnv) create(t *testing.T, body string) (int, moveResponse) {
	t.Helper()
	res, data := doBody(t, "POST", e.ts.URL+"/api/tickets", strings.NewReader(body))
	var out moveResponse
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return res.StatusCode, out
}

func TestCreateATicket(t *testing.T) {
	e := setupMove(t, nil)
	code, res := e.create(t, `{"title":"Fix: the crash","status":"todo","sprint":"backlog","owner":"ana","points":2,`+
		`"epic":"read","depends_on":["SPD-1"],"body":"Steps:\n\n1. Open it."}`)
	if code != 201 || !res.Pushed || res.Ticket == nil || res.Ticket.ID != "SPD-3" || res.IDTaken != "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	want := "---\nid: SPD-3\ntitle: \"Fix: the crash\"\nstatus: todo\nsprint: backlog\nowner: ana\npoints: 2\nepic: read\n" +
		"depends_on: [SPD-1]\n---\n\nSteps:\n\n1. Open it."
	if got := e.remote(t, "tickets/SPD-3.md"); got != want {
		t.Errorf("the remote has:\n%s\nwant:\n%s", got, want)
	}
	if got, _, _ := strings.Cut(e.remoteLog(t), "\n"); got != `SPD-3: new ticket "Fix: the crash", new epic SPD-4` {
		t.Errorf("commit %q", got)
	}
	if b := board(t, e.ts); len(b.Tickets) != 4 {
		t.Errorf("the board has %d tickets, want 4, with the new epic", len(b.Tickets))
	}
}

func TestCreateWithOnlyTheRequiredFields(t *testing.T) {
	e := setupMove(t, nil)
	if code, res := e.create(t, `{"title":"Plain","status":"todo","sprint":"1"}`); code != 201 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.remote(t, "tickets/SPD-3.md"); got != "---\nid: SPD-3\ntitle: \"Plain\"\nstatus: todo\nsprint: 1\n---" {
		t.Errorf("the remote has:\n%s", got)
	}
}

func TestCreateThatLosesTheRaceForItsID(t *testing.T) {
	e := setupMove(t, nil)
	raced := false
	e.s.beforePush = func() {
		if !raced {
			raced = true
			testrepo.PushFrom(t, e.bare, "tickets/SPD-3.md", ticket("SPD-3", "todo", "1").Render(), "elsewhere: SPD-3")
		}
	}
	code, res := e.create(t, `{"title":"Mine","status":"todo","sprint":"1"}`)
	if code != 201 || !res.Pushed || res.Ticket == nil || res.Ticket.ID != "SPD-4" || res.IDTaken != "SPD-3" {
		t.Fatalf("status %d: %+v; want SPD-4, with SPD-3 taken", code, res)
	}
	if got := e.remote(t, "tickets/SPD-3.md"); !strings.Contains(got, `title: "Ticket SPD-3"`) {
		t.Errorf("the other SPD-3 changed:\n%s", got)
	}
	if got := e.remote(t, "tickets/SPD-4.md"); !strings.Contains(got, "id: SPD-4\ntitle: \"Mine\"") {
		t.Errorf("the remote's SPD-4:\n%s", got)
	}
	if n, err := e.s.Worktree().Unpushed(); err != nil || n != 0 {
		t.Errorf("%d commits not pushed, %v", n, err)
	}
}

func TestCheckerStopsACreate(t *testing.T) {
	e := setupMove(t, nil)
	code, res := e.create(t, `{"title":"Bad","status":"doing","sprint":"1","depends_on":["SPD-99"]}`)
	if code != 422 || len(res.Problems) != 2 {
		t.Fatalf("status %d: %+v; want the bad status and the missing SPD-99", code, res)
	}
	if got := e.remoteLog(t); strings.Contains(got, "new ticket") {
		t.Errorf("a commit went out:\n%s", got)
	}
	if b := board(t, e.ts); len(b.Tickets) != 2 {
		t.Errorf("the board has %d tickets, want the file removed", len(b.Tickets))
	}
}

func TestCreateSkipsAnIDTheClonesNewTicketHas(t *testing.T) {
	e := setupMove(t, nil)
	touch(t, e.user, "tickets/SPD-3.md", ticket("SPD-3", "todo", "1").Render())
	if code, res := e.create(t, `{"title":"Mine","status":"todo","sprint":"1"}`); code != 201 || res.Ticket.ID != "SPD-4" {
		t.Errorf("status %d: %+v; want SPD-4", code, res)
	}
}

func TestBadCreates(t *testing.T) {
	e := setupMove(t, nil)
	for _, tc := range []struct{ body, want string }{
		{`{"status":"todo","sprint":"1"}`, "title must be set"},
		{`{"title":"A","sprint":"1"}`, "status must be set"},
		{`{"title":"A","status":"todo","sprint":"next"}`, "sprint must be a sprint number"},
		{`{"title":"two\nlines","status":"todo","sprint":"1"}`, "single line"},
		{`{"title":"A","status":"todo","sprint":"1","id":"SPD-9"}`, "unknown field"},
	} {
		res, data := doBody(t, "POST", e.ts.URL+"/api/tickets", strings.NewReader(tc.body))
		if res.StatusCode != 400 || !strings.Contains(string(data), tc.want) {
			t.Errorf("%s: status %d: %s; want 400 with %q", tc.body, res.StatusCode, data, tc.want)
		}
	}
}

func TestCreateDoesntTakeTheNameOfAFileThatIsntATicket(t *testing.T) {
	e := setupMove(t, nil)
	testrepo.PushFrom(t, e.bare, "tickets/SPD-3.md", "no frontmatter yet\n", "elsewhere: SPD-3 draft")
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	if code, res := e.create(t, `{"title":"Mine","status":"todo","sprint":"1"}`); code != 201 || res.Ticket.ID != "SPD-4" {
		t.Fatalf("status %d: %+v; want SPD-4", code, res)
	}
	if got := e.remote(t, "tickets/SPD-3.md"); got != "no frontmatter yet" {
		t.Errorf("SPD-3.md changed: %q", got)
	}
}

func TestCreateLosesItsIDToATicketInAnotherFile(t *testing.T) {
	e := setupMove(t, nil)
	raced := false
	e.s.beforePush = func() {
		if !raced {
			raced = true
			testrepo.PushFrom(t, e.bare, "tickets/SPD-3-draft.md", ticket("SPD-3", "todo", "1").Render(), "elsewhere: SPD-3")
		}
	}
	code, res := e.create(t, `{"title":"Mine","status":"todo","sprint":"1"}`)
	if code != 201 || res.Ticket == nil || res.Ticket.ID != "SPD-4" || res.IDTaken != "SPD-3" {
		t.Fatalf("status %d: %+v; want SPD-4, with SPD-3 taken", code, res)
	}
	if got := e.remoteLog(t); strings.Contains(got, `SPD-3: new ticket "Mine"`) {
		t.Errorf("the SPD-3 commit went out:\n%s", got)
	}
}
