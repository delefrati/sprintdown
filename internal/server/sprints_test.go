package server

import (
	"encoding/json"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// The test day is 2026-11-10.
const twoSprints = `- number: 1
  start: 2026-11-04
  end: 2026-11-17
  state: active
  goal: First
- number: 2
  start: 2026-11-18
  end: 2026-12-01
  state: planned
  goal: Second
`

const seenOne = `{"number":1,"state":"active","start":"2026-11-04","end":"2026-11-17","goal":"First"}`
const seenTwo = `{"number":2,"state":"planned","start":"2026-11-18","end":"2026-12-01","goal":"Second"}`

// startPlanned closes sprint 1 and starts the planned sprint 2.
func startPlanned(openTo string) string {
	return `{"seen":[` + seenOne + `,` + seenTwo + `],"close":{"number":1,"end":"2026-11-09"},` +
		`"next":{"number":2,"planned":true,"start":"2026-11-10","end":"2026-11-23","goal":"Second"},"open_to":"` + openTo + `"}`
}

func cancelled(id, sprint string) testrepo.Ticket { return ticket(id, "cancelled", sprint) }

// sprintEnv has this sprints file and these tickets on the remote, after the two
// every setupMove has, which go to sprint 1 as done ones so they stay out of the way.
func sprintEnv(t *testing.T, sprints string, list ...testrepo.Ticket) *moveEnv {
	t.Helper()
	e := setupMove(t, nil)
	testrepo.PushFrom(t, e.bare, "tickets/sprints.yml", sprints, "elsewhere: sprints")
	e.pushFromElsewhere(t, ticket("SPD-1", "done", "1"))
	e.pushFromElsewhere(t, ticket("SPD-2", "done", "1"))
	for _, tk := range list {
		e.pushFromElsewhere(t, tk)
	}
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *moveEnv) sprintPost(t *testing.T, route, body string) (int, moveResponse) {
	t.Helper()
	res, data := doBody(t, "POST", e.ts.URL+"/api/sprints/"+route, strings.NewReader(body))
	var out moveResponse
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return res.StatusCode, out
}

func (e *moveEnv) wantTree(t *testing.T, before string) {
	t.Helper()
	if got := e.snapshot(t); got != before {
		t.Error("the remote changed")
	}
	if status := testrepo.Git(t, e.s.Worktree().Dir, "status", "--porcelain"); status != "" {
		t.Errorf("the worktree isn't clean:\n%s", status)
	}
}

func (e *moveEnv) sprintsFile(t *testing.T) string {
	t.Helper()
	return e.remote(t, "tickets/sprints.yml")
}

func TestClosingAndStartingThePlannedSprintIsOneCommit(t *testing.T) {
	e := sprintEnv(t, twoSprints, ticket("SPD-3", "todo", "1"), ticket("SPD-4", "in-progress", "1"), ticket("SPD-5", "done", "1"), cancelled("SPD-6", "1"))
	log := strings.Count(e.remoteLog(t), "\n")
	code, res := e.sprintPost(t, "run", startPlanned("2"))
	if code != 200 || !res.Pushed {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := strings.Count(e.remoteLog(t), "\n"); got != log+1 {
		t.Errorf("%d commits, want one more than %d", got, log)
	}
	e.wantSubject(t, "Sprint 2: start - Second")
	want := "- number: 1\n  start: 2026-11-04\n  end: 2026-11-09\n  state: closed\n  goal: First\n- number: 2\n  start: 2026-11-10\n  end: 2026-11-23\n  state: active\n  goal: Second"
	if got := e.sprintsFile(t); got != want {
		t.Errorf("sprints:\n%s\nwant:\n%s", got, want)
	}
	for id, sprint := range map[string]string{"SPD-3": "2", "SPD-4": "2", "SPD-5": "1", "SPD-6": "1"} {
		if got := e.remote(t, "tickets/"+id+".md"); !strings.Contains(got, "sprint: "+sprint) {
			t.Errorf("%s:\n%s", id, got)
		}
	}
	if got := e.commitFiles(t); got != "tickets/SPD-3.md tickets/SPD-4.md tickets/sprints.yml" {
		t.Errorf("the commit changes %s", got)
	}
	if b := board(t, e.ts); b.CurrentSprint == nil || *b.CurrentSprint != 2 {
		t.Errorf("current %v", b.CurrentSprint)
	}
}

func TestStartingANewSprintAddsItsEntry(t *testing.T) {
	one := "- number: 1\n  start: 2026-11-04\n  end: 2026-11-17\n  state: active\n"
	e := sprintEnv(t, one, ticket("SPD-3", "todo", "1"))
	code, res := e.sprintPost(t, "run", `{"close":{"number":1,"end":"2026-11-09"},"next":{"number":2,"planned":false,"start":"2026-11-10","end":"2026-11-23","goal":"New one"},"open_to":"backlog"}`)
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantSubject(t, "Sprint 2: start - New one")
	want := "- number: 1\n  start: 2026-11-04\n  end: 2026-11-09\n  state: closed\n- number: 2\n  start: 2026-11-10\n  end: 2026-11-23\n  state: active\n  goal: New one"
	if got := e.sprintsFile(t); got != want {
		t.Errorf("sprints:\n%s", got)
	}
	if got := e.remote(t, "tickets/SPD-3.md"); !strings.Contains(got, "sprint: backlog") {
		t.Errorf("SPD-3:\n%s", got)
	}
}

func TestClosingOnly(t *testing.T) {
	for _, to := range []string{"2", "backlog"} {
		t.Run(to, func(t *testing.T) {
			e := sprintEnv(t, twoSprints, ticket("SPD-3", "todo", "1"))
			code, res := e.sprintPost(t, "run", `{"seen":[`+seenOne+`],"close":{"number":1,"end":"2026-11-09"},"open_to":"`+to+`"}`)
			if code != 200 {
				t.Fatalf("status %d: %+v", code, res)
			}
			e.wantSubject(t, "Sprint 1: close - First")
			if got := e.remote(t, "tickets/SPD-3.md"); !strings.Contains(got, "sprint: "+to) {
				t.Errorf("SPD-3:\n%s", got)
			}
			b := board(t, e.ts)
			for _, sp := range b.Sprints {
				if sp.State == "active" {
					t.Errorf("sprint %d is active", sp.Number)
				}
			}
			if !strings.Contains(e.sprintsFile(t), "state: planned") {
				t.Errorf("sprint 2 isn't planned any more:\n%s", e.sprintsFile(t))
			}
		})
	}
}

func TestStartingWithNoCurrentSprint(t *testing.T) {
	file := strings.Replace(twoSprints, "state: active", "state: closed", 1)
	e := sprintEnv(t, file)
	code, res := e.sprintPost(t, "run", `{"next":{"number":2,"planned":true,"start":"2026-11-10","end":"2026-11-23","goal":"Second"}}`)
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantSubject(t, "Sprint 2: start - Second")
	if !strings.Contains(e.sprintsFile(t), "start: 2026-11-10\n  end: 2026-11-23\n  state: active") {
		t.Errorf("sprints:\n%s", e.sprintsFile(t))
	}
}

func TestStartingIsRefusedWhileOneIsRunning(t *testing.T) {
	e := sprintEnv(t, twoSprints)
	before := e.snapshot(t)
	code, res := e.sprintPost(t, "run", `{"next":{"number":2,"planned":true,"start":"2026-11-10","end":"2026-11-23"}}`)
	if code != 409 || !strings.Contains(res.Error, "sprint 1 is running") {
		t.Errorf("status %d: %+v", code, res)
	}
	e.wantTree(t, before)
}

func TestAFileWithNoStatesGetsThemAll(t *testing.T) {
	e := setupMove(t, nil) // sprintsYAML has no states
	e.pushFromElsewhere(t, ticket("SPD-3", "todo", "2"))
	three := sprintsYAML + "- number: 3\n  start: 2026-12-02\n  end: 2026-12-15\n"
	testrepo.PushFrom(t, e.bare, "tickets/sprints.yml", three, "elsewhere")
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	code, res := e.sprintPost(t, "run", `{"close":{"number":1,"end":"2026-11-09"},"next":{"number":2,"planned":true,"start":"2026-11-10","end":"2026-11-23"},"open_to":"2"}`)
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	got := e.sprintsFile(t)
	for _, want := range []string{"end: 2026-11-09\n  goal: First\n  state: closed", "end: 2026-11-23\n  state: active", "end: 2026-12-15\n  state: planned"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}

func TestMovedTicketsGoToTheBottomOfTheirNewList(t *testing.T) {
	ranked := func(id, status, sprint, rank string) testrepo.Ticket {
		tk := ticket(id, status, sprint)
		tk.Extra = []string{"rank: " + rank}
		return tk
	}
	e := sprintEnv(t, twoSprints,
		ranked("SPD-3", "todo", "1", "1"), ranked("SPD-4", "todo", "1", "2"), ticket("SPD-5", "todo", "1"),
		ranked("SPD-6", "todo", "2", "7"), ranked("SPD-7", "review", "1", "9"))
	code, res := e.sprintPost(t, "run", startPlanned("2"))
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantRank(t, "SPD-3", "8")
	e.wantRank(t, "SPD-4", "9")
	e.wantRank(t, "SPD-6", "7")
	e.wantRank(t, "SPD-7", "9") // alone in its column there, so it stays
	if got := e.remote(t, "tickets/SPD-5.md"); strings.Contains(got, "rank") || !strings.Contains(got, "sprint: 2") {
		t.Errorf("SPD-5:\n%s", got)
	}
}

func TestPickedBacklogTicketsLandInTheSameCommit(t *testing.T) {
	e := sprintEnv(t, twoSprints, ticket("SPD-3", "todo", "backlog"), ticket("SPD-4", "todo", "backlog"), ticket("SPD-5", "todo", "backlog"))
	body := strings.Replace(startPlanned("2"), `"open_to":"2"`, `"open_to":"2","pick":["SPD-4","SPD-3"]`, 1)
	code, res := e.sprintPost(t, "run", body)
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.commitFiles(t); got != "tickets/SPD-3.md tickets/SPD-4.md tickets/sprints.yml" {
		t.Errorf("the commit changes %s", got)
	}
	if got := e.remote(t, "tickets/SPD-5.md"); !strings.Contains(got, "sprint: backlog") {
		t.Errorf("SPD-5:\n%s", got)
	}
}

func TestSprintChangesAreRefusedChangingNothing(t *testing.T) {
	for _, tc := range []struct {
		name  string
		extra []testrepo.Ticket
		setup func(t *testing.T, e *moveEnv)
		body  string
		code  int
		says  string
	}{
		{name: "the page saw another sprint", body: strings.Replace(startPlanned("2"), `"goal":"First"`, `"goal":"Old"`, 1), code: 409, says: "sprint 1 changed"},
		{name: "a moved ticket is changed in the clone", extra: []testrepo.Ticket{ticket("SPD-3", "todo", "1")}, setup: func(t *testing.T, e *moveEnv) {
			e.user.Git("pull", "-q", "origin", "main")
			e.user.Ticket(ticket("SPD-3", "review", "1"))
			e.user.Git("commit", "-qam", "SPD-3: not pushed")
		}, body: startPlanned("2"), code: 409, says: "SPD-3"},
		{name: "a picked ticket isn't in the backlog", extra: []testrepo.Ticket{ticket("SPD-3", "todo", "2")}, body: strings.Replace(startPlanned("2"), `"open_to":"2"`, `"open_to":"2","pick":["SPD-3"]`, 1), code: 409, says: "SPD-3"},
		{name: "open tickets with nowhere to go", extra: []testrepo.Ticket{ticket("SPD-3", "todo", "1")}, body: strings.Replace(startPlanned("2"), `"open_to":"2"`, `"open_to":"9"`, 1), code: 400, says: "open tickets"},
		{name: "ending before it started", body: strings.Replace(startPlanned("2"), `"end":"2026-11-09"`, `"end":"2026-11-01"`, 1), code: 400, says: "can't end"},
		{name: "starting a sprint that isn't planned", body: `{"close":{"number":1,"end":"2026-11-09"},"next":{"number":9,"planned":true,"start":"2026-11-10","end":"2026-11-23"}}`, code: 409, says: "isn't planned"},
		{name: "a new sprint with the wrong number", body: `{"close":{"number":1,"end":"2026-11-09"},"next":{"number":9,"planned":false,"start":"2026-11-10","end":"2026-11-23"}}`, code: 409, says: "next new sprint is 3"},
		{name: "closing a sprint that isn't running", body: `{"close":{"number":2,"end":"2026-11-19"}}`, code: 409, says: "isn't running"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := sprintEnv(t, twoSprints, tc.extra...)
			if tc.setup != nil {
				tc.setup(t, e)
			}
			before := e.snapshot(t)
			code, res := e.sprintPost(t, "run", tc.body)
			if code != tc.code || !strings.Contains(res.Error, tc.says) {
				t.Errorf("status %d: %+v; want %d saying %q", code, res, tc.code, tc.says)
			}
			e.wantTree(t, before)
		})
	}
}

func TestCheckerStopsASprintChange(t *testing.T) {
	// Two marked active already, so making another active adds a problem.
	three := twoSprints + "- number: 3\n  start: 2026-12-02\n  end: 2026-12-15\n  state: active\n"
	e := sprintEnv(t, three, ticket("SPD-3", "todo", "1"))
	before := e.snapshot(t)
	code, res := e.sprintPost(t, "run", strings.Replace(startPlanned("2"), seenOne+",", "", 1))
	if code != 422 || len(res.Problems) == 0 {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantTree(t, before)
}

func TestBadSprintRequests(t *testing.T) {
	e := sprintEnv(t, twoSprints)
	for route, body := range map[string]string{"run": `{}`, "reopen": `{}`, "undo": `{"action":"nope"}`} {
		if code, res := e.sprintPost(t, route, body); code != 400 {
			t.Errorf("%s: status %d: %+v", route, code, res)
		}
	}
	if code, res := e.sprintPost(t, "undo", `{"action":"start","number":1,"sprints":[{"number":1,"field":"number","from":"1","to":"2"}]}`); code != 400 {
		t.Errorf("a field an action doesn't change: status %d: %+v", code, res)
	}
	if code, res := e.sprintPost(t, "undo", `{"action":"start","number":1,"tickets":[{"id":"SPD-1","field":"title","from":"a","to":"b"}]}`); code != 400 {
		t.Errorf("a ticket field an action doesn't change: status %d: %+v", code, res)
	}
}

func TestSprintActionsAreOffOnAReadOnlyBoard(t *testing.T) {
	r, _ := remoteRepo(t)
	_, ts := startEnv(t, testrepo.RepoEnv(r.Dir), "2026-11-10")
	res, data := doBody(t, "POST", ts.URL+"/api/sprints/run", strings.NewReader(startPlanned("2")))
	if res.StatusCode != 503 {
		t.Errorf("status %d: %s", res.StatusCode, data)
	}
}

const closedOne = `- number: 1
  start: 2026-11-04
  end: 2026-11-09
  state: closed
  goal: First
- number: 2
  start: 2026-11-18
  end: 2026-12-01
  state: planned
`

const seenClosed = `{"number":1,"state":"closed","start":"2026-11-04","end":"2026-11-09","goal":"First"}`

func TestReopeningChangesOnlyTheState(t *testing.T) {
	e := sprintEnv(t, closedOne)
	code, res := e.sprintPost(t, "reopen", seenClosed)
	if code != 200 || res.Undo != nil {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantSubject(t, "Sprint 1: reopen - First")
	if got, want := e.sprintsFile(t), strings.TrimSuffix(strings.Replace(closedOne, "state: closed", "state: active", 1), "\n"); got != want {
		t.Errorf("sprints:\n%s", got)
	}
}

func TestReopeningIsRefused(t *testing.T) {
	for _, tc := range []struct {
		name, file, body, says string
	}{
		{"another sprint is active", strings.Replace(closedOne, "state: planned", "state: active", 1), seenClosed, "sprint 2 is active"},
		{"it isn't the last closed", strings.Replace(closedOne, "state: planned", "state: closed", 1), seenClosed, "last closed"},
		{"it isn't closed", twoSprints, seenOne, "sprint 1 is active"},
		{"the page saw something else", closedOne, strings.Replace(seenClosed, "First", "Old", 1), "changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := sprintEnv(t, tc.file)
			before := e.snapshot(t)
			code, res := e.sprintPost(t, "reopen", tc.body)
			if code != 409 || !strings.Contains(res.Error, tc.says) {
				t.Errorf("status %d: %+v; want it to say %q", code, res, tc.says)
			}
			e.wantTree(t, before)
		})
	}
}

// undoBody is what the page sends back.
func undoBody(t *testing.T, res moveResponse) string {
	t.Helper()
	data, err := json.Marshal(res.Undo)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestUndoPutsEveryLineBack(t *testing.T) {
	ranked := ticket("SPD-3", "todo", "1")
	ranked.Extra = []string{"rank: 1"}
	target := ticket("SPD-4", "todo", "2")
	target.Extra = []string{"rank: 5"}
	e := sprintEnv(t, twoSprints, ranked, target, ticket("SPD-5", "todo", "backlog"))
	before := e.snapshot(t)
	body := strings.Replace(startPlanned("2"), `"open_to":"2"`, `"open_to":"2","pick":["SPD-5"]`, 1)
	code, res := e.sprintPost(t, "run", body)
	if code != 200 || res.Undo == nil {
		t.Fatalf("status %d: %+v", code, res)
	}
	log := strings.Count(e.remoteLog(t), "\n")
	code, undone := e.sprintPost(t, "undo", undoBody(t, res))
	if code != 200 {
		t.Fatalf("undo: status %d: %+v", code, undone)
	}
	if got := strings.Count(e.remoteLog(t), "\n"); got != log+1 {
		t.Errorf("%d commits, want one more than %d", got, log)
	}
	e.wantSubject(t, "Sprint 2: undo start - Second")
	if got := e.snapshot(t); got != before {
		t.Errorf("the tickets aren't back:\n%s", testrepo.Git(t, e.bare, "diff", "--stat", before, got))
	}
}

func TestUndoRemovesASprintItAdded(t *testing.T) {
	e := sprintEnv(t, strings.Replace(twoSprints, "state: planned", "state: closed", 1))
	before := e.snapshot(t)
	code, res := e.sprintPost(t, "run", `{"close":{"number":1,"end":"2026-11-09"},"next":{"number":3,"planned":false,"start":"2026-11-10","end":"2026-11-23"}}`)
	if code != 200 || res.Undo.Added != 3 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if code, undone := e.sprintPost(t, "undo", undoBody(t, res)); code != 200 {
		t.Fatalf("undo: status %d: %+v", code, undone)
	}
	if got := e.snapshot(t); got != before {
		t.Error("the sprints file isn't back")
	}
}

func TestUndoAfterACloseOnly(t *testing.T) {
	e := sprintEnv(t, twoSprints, ticket("SPD-3", "todo", "1"))
	before := e.snapshot(t)
	code, res := e.sprintPost(t, "run", `{"seen":[`+seenOne+`],"close":{"number":1,"end":"2026-11-09"},"open_to":"backlog"}`)
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if code, undone := e.sprintPost(t, "undo", undoBody(t, res)); code != 200 {
		t.Fatalf("undo: status %d: %+v", code, undone)
	}
	e.wantSubject(t, "Sprint 1: undo close - First")
	if got := e.snapshot(t); got != before {
		t.Error("not everything is back")
	}
}

func TestUndoIsAConflictWhenSomethingChanged(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, e *moveEnv)
		says   string
	}{
		{"a sprint line", func(t *testing.T, e *moveEnv) {
			file := strings.Replace(e.sprintsFile(t)+"\n", "goal: New", "goal: Changed", 1)
			file = strings.Replace(file, "end: 2026-11-09", "end: 2026-11-08", 1)
			testrepo.PushFrom(t, e.bare, "tickets/sprints.yml", file, "elsewhere")
		}, "sprint 1's end"},
		{"a moved ticket", func(t *testing.T, e *moveEnv) {
			e.pushFromElsewhere(t, ticket("SPD-3", "todo", "backlog"))
		}, "SPD-3's sprint"},
		{"a ticket added to the new sprint", func(t *testing.T, e *moveEnv) {
			e.pushFromElsewhere(t, ticket("SPD-9", "todo", "3"))
		}, "SPD-9 has been added to sprint 3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := sprintEnv(t, strings.Replace(twoSprints, "state: planned", "state: closed", 1), ticket("SPD-3", "todo", "1"))
			code, res := e.sprintPost(t, "run", `{"close":{"number":1,"end":"2026-11-09"},"next":{"number":3,"planned":false,"start":"2026-11-10","end":"2026-11-23","goal":"New"},"open_to":"3"}`)
			if code != 200 {
				t.Fatalf("status %d: %+v", code, res)
			}
			tc.change(t, e)
			if _, err := e.s.Pull(); err != nil {
				t.Fatal(err)
			}
			before := e.snapshot(t)
			code, undone := e.sprintPost(t, "undo", undoBody(t, res))
			if code != 409 || !strings.Contains(undone.Error, tc.says) {
				t.Errorf("status %d: %+v; want it to say %q", code, undone, tc.says)
			}
			e.wantTree(t, before)
		})
	}
}
