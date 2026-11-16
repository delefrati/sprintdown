package server

import (
	"encoding/json"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// undo posts what a change's answer listed back to POST /api/undo.
func (e *moveEnv) undo(t *testing.T, res moveResponse) (int, moveResponse) {
	t.Helper()
	if res.Undo == nil {
		t.Fatalf("the answer lists nothing to undo: %+v", res)
	}
	return e.undoRaw(t, undoBody(t, res))
}

func (e *moveEnv) undoRaw(t *testing.T, body string) (int, moveResponse) {
	t.Helper()
	res, data := doBody(t, "POST", e.ts.URL+"/api/undo", strings.NewReader(body))
	var out moveResponse
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return res.StatusCode, out
}

// wantUndone checks the undo made one commit, named after the change, and put the
// tickets back as they were at before.
func (e *moveEnv) wantUndone(t *testing.T, before, since, subject string) {
	t.Helper()
	if got := e.commitCount(t, since); got != "1" {
		t.Errorf("the undo made %s commits, want 1", got)
	}
	e.wantSubject(t, subject)
	if got := e.snapshot(t); got != before {
		t.Errorf("the tickets aren't back:\n%s", testrepo.Git(t, e.bare, "diff", before, got))
	}
}

func (e *moveEnv) head(t *testing.T) string {
	t.Helper()
	return testrepo.Git(t, e.bare, "rev-parse", "main")
}

func TestUndoAMove(t *testing.T) {
	e := setupMove(t, nil)
	before := e.snapshot(t)
	code, res := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"in-progress"}`)
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if u := res.Undo; u == nil || u.Action != "change" || u.Subject != "SPD-1: status todo → in-progress" || len(u.Tickets) != 1 {
		t.Fatalf("undo %+v", res.Undo)
	}
	head := e.head(t)
	code, undone := e.undo(t, res)
	if code != 200 || !undone.Pushed || undone.Ticket == nil || undone.Ticket.Status != "todo" {
		t.Fatalf("undo: status %d: %+v", code, undone)
	}
	e.wantUndone(t, before, head, "Undo SPD-1: status todo → in-progress")
	body := testrepo.Git(t, e.bare, "log", "-1", "--format=%b", "main")
	if !strings.Contains(body, "SPD-1: status in-progress → todo") {
		t.Errorf("the commit's body doesn't say what it put back:\n%s", body)
	}
	// An undo has nothing to undo itself: that would be a redo.
	if undone.Undo != nil {
		t.Errorf("the undo's answer lists %+v to undo", undone.Undo)
	}
}

// A drop that ranked the cards above it puts back every rank, taking off the lines
// it added.
func TestUndoAPlacingThatRankedTheCardsAbove(t *testing.T) {
	e := setupList(t, ticket("SPD-3", "todo", "1"), ticket("SPD-4", "todo", "1"), ticket("SPD-5", "todo", "1"), ticket("SPD-6", "todo", "1"))
	before := e.snapshot(t)
	code, res := e.place(t, "SPD-6", dropBody("null", "SPD-4", "SPD-5"))
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	head := e.head(t)
	if code, undone := e.undo(t, res); code != 200 {
		t.Fatalf("undo: status %d: %+v", code, undone)
	}
	e.wantUndone(t, before, head, "Undo SPD-6: rank none → 3, ranks SPD-3, SPD-4")
	for _, id := range []string{"SPD-3", "SPD-4", "SPD-6"} {
		if strings.Contains(e.remote(t, "tickets/"+id+".md"), "rank:") {
			t.Errorf("%s still has a rank", id)
		}
	}
}

func TestUndoAnActionOnSeveralCards(t *testing.T) {
	e := setupList(t, rankedTicket("SPD-3", "todo", "1", "1"), rankedTicket("SPD-4", "todo", "1", "2"), ticket("SPD-5", "done", "1"))
	before := e.snapshot(t)
	code, res := e.placeAll(t, allBody(`"list":"column","after":"SPD-5","before":null`,
		card("SPD-3", "todo", "1", "1", "done", "1"), card("SPD-4", "todo", "1", "2", "done", "1")))
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	head := e.head(t)
	if code, undone := e.undo(t, res); code != 200 {
		t.Fatalf("undo: status %d: %+v", code, undone)
	}
	e.wantUndone(t, before, head, "Undo SPD-3, SPD-4: move together")
}

func TestUndoAFieldEdit(t *testing.T) {
	for _, tc := range []struct {
		field    string
		from, to any
	}{
		{"owner", nil, "alice"},
		{"points", 2, 3},
		{"depends_on", []string{"SPD-1"}, []string{"SPD-1", "SPD-2"}},
		{"title", "A ticket", "Another one"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			e := setupEdit(t)
			before := e.snapshot(t)
			code, res := e.edit(t, "SPD-3", tc.field, tc.from, tc.to)
			if code != 200 {
				t.Fatalf("status %d: %+v", code, res)
			}
			head := e.head(t)
			if code, undone := e.undo(t, res); code != 200 {
				t.Fatalf("undo: status %d: %+v", code, undone)
			}
			subject, _, _ := strings.Cut(e.remoteLog(t), "\n")
			if !strings.HasPrefix(subject, "Undo SPD-3: "+tc.field+" ") {
				t.Errorf("commit %q", subject)
			}
			if got := e.remote(t, "tickets/SPD-3.md") + "\n"; got != rich {
				t.Errorf("the file isn't back:\n%s", got)
			}
			if got := e.commitCount(t, head); got != "1" || e.snapshot(t) != before {
				t.Errorf("%s commits, or the tree isn't back", got)
			}
		})
	}
}

// The sprint Undo goes through the same endpoint.
func TestUndoASprintStartThroughTheOneEndpoint(t *testing.T) {
	e := sprintEnv(t, twoSprints, ticket("SPD-3", "todo", "1"))
	before := e.snapshot(t)
	code, res := e.sprintPost(t, "run", startPlanned("2"))
	if code != 200 || res.Undo == nil || res.Undo.Action != "start" {
		t.Fatalf("status %d: %+v", code, res)
	}
	head := e.head(t)
	if code, undone := e.undo(t, res); code != 200 {
		t.Fatalf("undo: status %d: %+v", code, undone)
	}
	e.wantUndone(t, before, head, "Sprint 2: undo start - Second")
}

func TestUndoStopsAndChangesNothing(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, e *moveEnv)
		code   int
		says   string
	}{
		{"someone moved it since", func(t *testing.T, e *moveEnv) {
			e.pushFromElsewhere(t, ticket("SPD-1", "done", "1"))
		}, 409, "SPD-1's status has changed since"},
		{"the checker", func(t *testing.T, e *moveEnv) {
			// SPD-2 now waits on SPD-1, so SPD-1 waiting on SPD-2 again is a loop.
			tk := ticket("SPD-2", "todo", "1")
			tk.Extra = []string{"depends_on: [SPD-1]"}
			e.pushFromElsewhere(t, tk)
		}, 422, "would break the ticket"},
		{"a change in the clone not pushed", func(t *testing.T, e *moveEnv) {
			if _, err := e.s.Pull(); err != nil {
				t.Fatal(err)
			}
			e.user.Git("pull", "-q")
			e.user.Ticket(ticket("SPD-1", "review", "1"))
		}, 409, "not pushed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := setupMove(t, nil)
			tk := ticket("SPD-1", "todo", "1")
			tk.Extra = []string{"depends_on: [SPD-2]"}
			e.pushFromElsewhere(t, tk)
			code, res := e.edit(t, "SPD-1", "depends_on", []string{"SPD-2"}, nil)
			if code == 200 && tc.name == "someone moved it since" {
				code, res = e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"in-progress"}`)
			}
			if code != 200 {
				t.Fatalf("status %d: %+v", code, res)
			}
			tc.change(t, e)
			if _, err := e.s.Pull(); err != nil {
				t.Fatal(err)
			}
			before := e.snapshot(t)
			code, undone := e.undo(t, res)
			if code != tc.code || !strings.Contains(undone.Error, tc.says) {
				t.Errorf("status %d: %+v; want %d saying %q", code, undone, tc.code, tc.says)
			}
			e.wantTree(t, before)
		})
	}
}

// What isn't undone this way has no undo in its answer.
func TestNoUndoForABodyEditOrAnEpicRename(t *testing.T) {
	e := setupEdit(t)
	code, res := e.edit(t, "SPD-3", "body", "Body.\n", "New body.\n")
	if code != 200 || res.Undo != nil {
		t.Errorf("body: status %d, undo %+v", code, res.Undo)
	}
	r := renameBoard(t)
	code, res = r.edit(t, "SPD-4", "title", "billing", "payments")
	if code != 200 || res.Undo != nil {
		t.Errorf("rename: status %d, undo %+v", code, res.Undo)
	}
}

func TestBadUndos(t *testing.T) {
	e := setupMove(t, nil)
	for _, tc := range []struct{ body, want string }{
		{`{"action":"nope"}`, "send what the action's answer listed"},
		{`{"action":"change","subject":"x"}`, "changes no ticket"},
		{`{"action":"change","tickets":[{"id":"SPD-1","field":"status","from":"todo","to":"done"}]}`, "subject"},
		{`{"action":"change","subject":"a\nb","tickets":[{"id":"SPD-1","field":"status","from":"todo","to":"done"}]}`, "subject"},
		{`{"action":"change","subject":"x","tickets":[{"id":"SPD-1","field":"body","from":"a","to":"b"}]}`, "body isn't something"},
		{`{"action":"change","subject":"x","tickets":[{"id":"SPD-1","field":"points","from":1,"to":"two"}]}`, "want a number"},
		{`{"action":"change","subject":"x","sprints":[{"number":1,"field":"goal","from":"a","to":"b"}],"tickets":[{"id":"SPD-1","field":"status","from":"todo","to":"done"}]}`, "sprint's goal"},
	} {
		if code, res := e.undoRaw(t, tc.body); code != 400 || !strings.Contains(res.Error, tc.want) {
			t.Errorf("%s: status %d: %+v; want 400 saying %q", tc.body, code, res, tc.want)
		}
	}
}
