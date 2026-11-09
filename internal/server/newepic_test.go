package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
	"sprintdown/internal/tickets"
)

// epicFile is what a new epic ticket's file should be.
func epicFile(id, title string) string {
	return "---\nid: " + id + "\ntitle: \"" + title + "\"\nstatus: todo\nsprint: backlog\ntype: epic\ncolor: \"" + tickets.EpicColor(title) + "\"\n---"
}

// pushEpic has an epic ticket with this ID and title arrive from elsewhere.
func (e *moveEnv) pushEpic(t *testing.T, id, title string, status string) {
	t.Helper()
	testrepo.PushFrom(t, e.bare, "tickets/"+id+".md",
		"---\nid: "+id+"\ntitle: \""+title+"\"\nstatus: "+status+"\nsprint: backlog\ntype: epic\n---\n", "elsewhere: "+id)
}

func (e *moveEnv) wantNoFile(t *testing.T, rel string) {
	t.Helper()
	if out := testrepo.Git(t, e.bare, "ls-tree", "--name-only", "main", rel); out != "" {
		t.Errorf("the remote has %s", rel)
	}
}

// commitFiles is what the remote's last commit changes.
func (e *moveEnv) commitFiles(t *testing.T) string {
	t.Helper()
	return strings.Join(strings.Fields(testrepo.Git(t, e.bare, "show", "--name-only", "--format=", "main")), " ")
}

func (e *moveEnv) wantSubject(t *testing.T, want string) {
	t.Helper()
	if got, _, _ := strings.Cut(e.remoteLog(t), "\n"); got != want {
		t.Errorf("commit %q, want %q", got, want)
	}
}

func TestEditingInANewLabelMakesItsEpicInOneCommit(t *testing.T) {
	e := setupMove(t, nil)
	code, res := e.edit(t, "SPD-1", "epic", nil, "billing")
	if code != 200 || !res.Pushed || res.NewEpic != "SPD-3" || res.Ticket.ID != "SPD-1" {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantSubject(t, "SPD-1: epic none → billing, new epic SPD-3")
	if got := e.commitFiles(t); got != "tickets/SPD-1.md tickets/SPD-3.md" {
		t.Errorf("the commit changes %s", got)
	}
	if got := e.remote(t, "tickets/SPD-3.md"); got != epicFile("SPD-3", "billing") {
		t.Errorf("the epic:\n%s\nwant:\n%s", got, epicFile("SPD-3", "billing"))
	}
	if got := e.remote(t, "tickets/SPD-1.md"); !strings.Contains(got, "epic: billing") {
		t.Errorf("SPD-1:\n%s", got)
	}
	if b := board(t, e.ts); len(b.Tickets) != 3 {
		t.Errorf("the board has %d tickets", len(b.Tickets))
	}
}

func TestCreatingWithANewLabelMakesItsEpicInOneCommit(t *testing.T) {
	e := setupMove(t, nil)
	code, res := e.create(t, `{"title":"Mine","status":"todo","sprint":"1","epic":" billing "}`)
	if code != 201 || !res.Pushed || res.NewEpic != "SPD-4" || res.Ticket.ID != "SPD-3" {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantSubject(t, `SPD-3: new ticket "Mine", new epic SPD-4`)
	if got := e.commitFiles(t); got != "tickets/SPD-3.md tickets/SPD-4.md" {
		t.Errorf("the commit changes %s", got)
	}
	if got := e.remote(t, "tickets/SPD-4.md"); got != epicFile("SPD-4", "billing") {
		t.Errorf("the epic:\n%s", got)
	}
}

func TestANewEpicOnABoardThatDoesntPush(t *testing.T) {
	e := setupMove(t, map[string]string{"SPRINTDOWN_NO_PUSH": "true"})
	code, res := e.edit(t, "SPD-1", "epic", nil, "billing")
	if code != 200 || res.Pushed || res.NewEpic != "SPD-3" {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantNoFile(t, "tickets/SPD-3.md")
}

func TestNoEpicIsMadeWhen(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, e *moveEnv)
		label any
	}{
		{"another ticket carries the label", func(t *testing.T, e *moveEnv) {
			tk := ticket("SPD-2", "todo", "1")
			tk.Epic = "billing"
			e.pushFromElsewhere(t, tk)
		}, "billing"},
		{"only a cancelled ticket carries the label", func(t *testing.T, e *moveEnv) {
			tk := ticket("SPD-2", "cancelled", "1")
			tk.Epic = "billing"
			e.pushFromElsewhere(t, tk)
		}, "billing"},
		{"an open epic has that title", func(t *testing.T, e *moveEnv) { e.pushEpic(t, "SPD-7", "billing", "todo") }, "billing"},
		{"a closed epic has that title", func(t *testing.T, e *moveEnv) { e.pushEpic(t, "SPD-7", "billing", "done") }, "billing"},
		{"the label is cleared", func(t *testing.T, e *moveEnv) {
			tk := ticket("SPD-1", "todo", "1")
			tk.Epic = "old"
			e.pushFromElsewhere(t, tk)
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := setupMove(t, nil)
			tc.setup(t, e)
			from := any(nil)
			if tc.label == nil {
				from = "old"
			}
			if _, err := e.s.Pull(); err != nil {
				t.Fatal(err)
			}
			before := len(board(t, e.ts).Tickets)
			code, res := e.edit(t, "SPD-1", "epic", from, tc.label)
			if code != 200 || res.NewEpic != "" {
				t.Fatalf("status %d: %+v", code, res)
			}
			if got := e.commitFiles(t); got != "tickets/SPD-1.md" {
				t.Errorf("the commit changes %s", got)
			}
			if got := len(board(t, e.ts).Tickets); got != before {
				t.Errorf("%d tickets, was %d", got, before)
			}
		})
	}
}

func TestNoEpicIsMadeForAnEpicTicketsOwnField(t *testing.T) {
	e := setupEpic(t, "")
	code, res := e.edit(t, "SPD-4", "epic", nil, "billing")
	if code != 200 || res.NewEpic != "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.commitFiles(t); got != "tickets/SPD-4.md" {
		t.Errorf("the commit changes %s", got)
	}
}

func TestWithIDPatternTheLabelIsSavedWithNoEpic(t *testing.T) {
	e := setupMove(t, map[string]string{"SPRINTDOWN_ID_PATTERN": "SPD-[0-9]+"})
	if !board(t, e.ts).IDsByHand {
		t.Error("the board doesn't say IDs are by hand")
	}
	code, res := e.edit(t, "SPD-1", "epic", nil, "billing")
	if code != 200 || res.NewEpic != "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantSubject(t, "SPD-1: epic none → billing")
}

func TestAHandEditMakesNoEpic(t *testing.T) {
	e := setupMove(t, nil)
	tk := ticket("SPD-1", "todo", "1")
	tk.Epic = "billing"
	e.pushFromElsewhere(t, tk)
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	if b := board(t, e.ts); len(b.Tickets) != 2 {
		t.Errorf("%d tickets", len(b.Tickets))
	}
}

func TestCheckerStopsACreateAndItsEpic(t *testing.T) {
	e := setupMove(t, nil)
	log := e.remoteLog(t)
	code, res := e.create(t, `{"title":"Mine","status":"todo","sprint":"1","epic":"billing","depends_on":["SPD-99"]}`)
	if code != 422 || len(res.Problems) == 0 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.remoteLog(t); got != log {
		t.Errorf("it committed: %s", got)
	}
	for _, f := range []string{"SPD-3.md", "SPD-4.md"} {
		if _, err := os.Stat(filepath.Join(e.s.Worktree().Repo, "tickets", f)); !os.IsNotExist(err) {
			t.Errorf("%s is left in the worktree: %v", f, err)
		}
	}
	if status := testrepo.Git(t, e.s.Worktree().Dir, "status", "--porcelain"); status != "" {
		t.Errorf("the worktree isn't clean:\n%s", status)
	}
}

func TestANewEpicLosesItsIDOnAnEdit(t *testing.T) {
	e := setupMove(t, nil)
	raced := false
	e.s.beforePush = func() {
		if !raced {
			raced = true
			testrepo.PushFrom(t, e.bare, "tickets/SPD-3.md", ticket("SPD-3", "todo", "1").Render(), "elsewhere: SPD-3")
		}
	}
	code, res := e.edit(t, "SPD-1", "epic", nil, "billing")
	if code != 200 || !res.Pushed || res.NewEpic != "SPD-4" {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantSubject(t, "SPD-1: epic none → billing, new epic SPD-4")
	if got := e.remote(t, "tickets/SPD-4.md"); got != epicFile("SPD-4", "billing") {
		t.Errorf("the epic:\n%s", got)
	}
	if n, err := e.s.Worktree().Unpushed(); err != nil || n != 0 {
		t.Errorf("%d commits not pushed, %v", n, err)
	}
}

func TestANewEpicLosesItsIDOnACreate(t *testing.T) {
	e := setupMove(t, nil)
	raced := false
	e.s.beforePush = func() {
		if !raced {
			raced = true
			testrepo.PushFrom(t, e.bare, "tickets/SPD-4.md", ticket("SPD-4", "todo", "1").Render(), "elsewhere: SPD-4")
		}
	}
	code, res := e.create(t, `{"title":"Mine","status":"todo","sprint":"1","epic":"billing"}`)
	if code != 201 || !res.Pushed || res.Ticket.ID != "SPD-5" || res.NewEpic != "SPD-6" || res.IDTaken != "SPD-3" {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantSubject(t, `SPD-5: new ticket "Mine", new epic SPD-6`)
}

func TestAnEpicArrivingFromTheRemoteIsUsedOnAnEdit(t *testing.T) {
	e := setupMove(t, nil)
	raced := false
	e.s.beforePush = func() {
		if !raced {
			raced = true
			e.pushEpic(t, "SPD-9", "billing", "todo")
		}
	}
	code, res := e.edit(t, "SPD-1", "epic", nil, "billing")
	if code != 200 || !res.Pushed || res.NewEpic != "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantSubject(t, "SPD-1: epic none → billing")
	e.wantNoFile(t, "tickets/SPD-3.md")
	if got := e.remote(t, "tickets/SPD-1.md"); !strings.Contains(got, "epic: billing") {
		t.Errorf("SPD-1:\n%s", got)
	}
}

func TestAnEpicArrivingFromTheRemoteIsUsedOnACreate(t *testing.T) {
	e := setupMove(t, nil)
	raced := false
	e.s.beforePush = func() {
		if !raced {
			raced = true
			e.pushEpic(t, "SPD-9", "billing", "todo")
		}
	}
	code, res := e.create(t, `{"title":"Mine","status":"todo","sprint":"1","epic":"billing"}`)
	if code != 201 || !res.Pushed || res.NewEpic != "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantSubject(t, `SPD-10: new ticket "Mine"`)
	if res.Ticket.Epic != "billing" {
		t.Errorf("ticket %+v", res.Ticket)
	}
}

func TestANewEpicSkipsAnIDTheClonesNewTicketHas(t *testing.T) {
	e := setupMove(t, nil)
	e.user.Ticket(ticket("SPD-3", "todo", "1"))
	e.user.Git("add", "tickets/SPD-3.md")
	e.user.Git("commit", "-qm", "SPD-3: not pushed")
	code, res := e.edit(t, "SPD-1", "epic", nil, "billing")
	if code != 200 || res.NewEpic != "SPD-4" {
		t.Fatalf("status %d: %+v", code, res)
	}
}

func TestALabelOnATicketChangedInTheCloneCounts(t *testing.T) {
	e := setupMove(t, nil)
	tk := ticket("SPD-2", "todo", "1")
	tk.Epic = "billing"
	e.user.Ticket(tk)
	e.user.Git("commit", "-qam", "SPD-2: not pushed")
	code, res := e.edit(t, "SPD-1", "epic", nil, "billing")
	if code != 200 || res.NewEpic != "" {
		t.Fatalf("status %d: %+v", code, res)
	}
}

func TestATicketChangedInTheCloneCantTakeANewEpic(t *testing.T) {
	e := setupMove(t, nil)
	tk := ticket("SPD-1", "review", "1")
	e.user.Ticket(tk)
	e.user.Git("commit", "-qam", "SPD-1: not pushed")
	log := e.remoteLog(t)
	code, res := e.edit(t, "SPD-1", "epic", nil, "billing")
	if code != 409 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.remoteLog(t); got != log {
		t.Errorf("it committed: %s", got)
	}
}

// renameBoard has the epic SPD-4, "billing", and a ticket with its label in each
// status, including done and cancelled.
func renameBoard(t *testing.T) *moveEnv {
	t.Helper()
	e := setupEpic(t, "")
	testrepo.PushFrom(t, e.bare, "tickets/SPD-4.md", "---\nid: SPD-4\ntitle: \"billing\"\nstatus: todo\nsprint: backlog\ntype: epic\n---\n", "elsewhere: the epic")
	for _, tk := range []testrepo.Ticket{
		carrier("SPD-5", "todo", "billing"), carrier("SPD-6", "review", "billing"), carrier("SPD-7", "done", "billing"),
		carrier("SPD-8", "cancelled", "billing"), carrier("SPD-9", "todo", "other"),
	} {
		e.pushFromElsewhere(t, tk)
	}
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	return e
}

func carrier(id, status, label string) testrepo.Ticket {
	tk := ticket(id, status, "1")
	tk.Epic = label
	return tk
}

// snapshot is every ticket file on the remote.
func (e *moveEnv) snapshot(t *testing.T) string {
	t.Helper()
	return testrepo.Git(t, e.bare, "rev-parse", "main:tickets")
}

func TestRenamingAnEpicRenamesItOnEveryTicket(t *testing.T) {
	e := renameBoard(t)
	code, res := e.edit(t, "SPD-4", "title", "billing", "payments")
	if code != 200 || !res.Pushed {
		t.Fatalf("status %d: %+v", code, res)
	}
	for _, id := range []string{"SPD-5", "SPD-6", "SPD-7", "SPD-8"} {
		if got := e.remote(t, "tickets/"+id+".md"); !strings.Contains(got, "epic: payments") || strings.Contains(got, "billing") {
			t.Errorf("%s:\n%s", id, got)
		}
	}
	if got := e.remote(t, "tickets/SPD-9.md"); !strings.Contains(got, "epic: other") {
		t.Errorf("SPD-9 changed:\n%s", got)
	}
	if got := e.remote(t, "tickets/SPD-4.md"); !strings.Contains(got, `title: "payments"`) {
		t.Errorf("the epic:\n%s", got)
	}
	want := `SPD-4: rename epic "billing" → "payments"` + "\n\nSPD-5: epic billing → payments\nSPD-6: epic billing → payments\nSPD-7: epic billing → payments\nSPD-8: epic billing → payments"
	if got := testrepo.Git(t, e.bare, "log", "-1", "--format=%B", "main"); strings.TrimSpace(got) != want {
		t.Errorf("commit:\n%s\nwant:\n%s", got, want)
	}
	if got := e.commitFiles(t); got != "tickets/SPD-4.md tickets/SPD-5.md tickets/SPD-6.md tickets/SPD-7.md tickets/SPD-8.md" {
		t.Errorf("the commit changes %s", got)
	}
}

func TestRenamingAnEpicWithNoTickets(t *testing.T) {
	e := setupEpic(t, "")
	code, res := e.edit(t, "SPD-4", "title", "Filters", "Search")
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := testrepo.Git(t, e.bare, "log", "-1", "--format=%B", "main"); strings.TrimSpace(got) != `SPD-4: rename epic "Filters" → "Search"` {
		t.Errorf("commit %q", got)
	}
}

func TestATitleOnAnotherTicketRenamesNothing(t *testing.T) {
	e := renameBoard(t)
	code, res := e.edit(t, "SPD-5", "title", "Ticket SPD-5", "billing")
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.commitFiles(t); got != "tickets/SPD-5.md" {
		t.Errorf("the commit changes %s", got)
	}
}

func TestARenameIsRefusedChangingNothing(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, e *moveEnv)
		code  int
		says  string
	}{
		{"a ticket with the label is changed in the clone", func(t *testing.T, e *moveEnv) {
			e.user.Git("pull", "-q", "origin", "main")
			e.user.Ticket(carrier("SPD-5", "review", "billing"))
			e.user.Git("commit", "-qam", "SPD-5: not pushed")
		}, 409, "SPD-5"},
		{"a ticket only in the clone has the label", func(t *testing.T, e *moveEnv) {
			e.user.Git("pull", "-q", "origin", "main")
			touch(t, e.user, "tickets/SPD-20.md", carrier("SPD-20", "todo", "billing").Render())
		}, 409, "SPD-20"},
		{"a ticket's epic line can't be edited safely", func(t *testing.T, e *moveEnv) {
			testrepo.PushFrom(t, e.bare, "tickets/SPD-5.md", "---\nid: SPD-5\ntitle: \"A\"\nstatus: todo\nsprint: 1\nepic: >-\n  billing\n---\n", "elsewhere: SPD-5")
			if _, err := e.s.Pull(); err != nil {
				t.Fatal(err)
			}
		}, 422, "tickets/SPD-5.md"},
		{"another epic ticket has the new title", func(t *testing.T, e *moveEnv) {
			e.pushEpic(t, "SPD-30", "payments", "todo")
			if _, err := e.s.Pull(); err != nil {
				t.Fatal(err)
			}
		}, 422, "SPD-4"},
		{"tickets with no epic ticket carry the new label", func(t *testing.T, e *moveEnv) {
			e.pushFromElsewhere(t, carrier("SPD-31", "todo", "payments"))
			if _, err := e.s.Pull(); err != nil {
				t.Fatal(err)
			}
		}, 409, "SPD-31"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := renameBoard(t)
			tc.setup(t, e)
			before := e.snapshot(t)
			code, res := e.edit(t, "SPD-4", "title", "billing", "payments")
			if code != tc.code || !strings.Contains(res.Error, tc.says) {
				t.Errorf("status %d: %+v; want %d naming %s", code, res, tc.code, tc.says)
			}
			if got := e.snapshot(t); got != before {
				t.Error("the remote changed")
			}
			if status := testrepo.Git(t, e.s.Worktree().Dir, "status", "--porcelain"); status != "" {
				t.Errorf("the worktree isn't clean:\n%s", status)
			}
		})
	}
}
