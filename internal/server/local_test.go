package server

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// marked counts the tickets on the board that show as the clone has them.
func marked(b boardJSON) int {
	n := 0
	for _, tk := range b.Tickets {
		if tk.Local != nil {
			n++
		}
	}
	return n
}

// shownByID finds a ticket on the board by ID.
func shownByID(t *testing.T, b boardJSON, id string) ticketJSON {
	t.Helper()
	for _, tk := range b.Tickets {
		if tk.ID == id {
			return tk
		}
	}
	t.Fatalf("no %s on the board", id)
	return ticketJSON{}
}

func TestBoardShowsTheClonesUncommittedEdit(t *testing.T) {
	e := setupMove(t, nil)
	touch(t, e.user, "tickets/SPD-1.md", ticket("SPD-1", "done", "1").Render())

	b := board(t, e.ts)
	tk := shownByID(t, b, "SPD-1")
	if tk.Status != "done" || tk.Local == nil || tk.Local.Remote == nil || tk.Local.Remote.Status != "todo" {
		t.Fatalf("SPD-1 %+v, local %+v; want done here, todo on the remote", tk, tk.Local)
	}
	if tk.Local.Remote.Body != "" {
		t.Error("the remote's version carries its body")
	}
	if other := shownByID(t, b, "SPD-2"); other.Local != nil {
		t.Errorf("SPD-2 is marked %+v, but the clone didn't change it", other.Local)
	}
	if b.Local == nil || marked(b) != 1 || b.Local.Remote != "origin/main" || b.Local.OtherBranch || b.Local.Error != "" {
		t.Errorf("local %+v, want 1 changed against origin/main", b.Local)
	}
	if b.Name != filepath.Base(e.user.Dir) {
		t.Errorf("name %q, want the clone's folder %q", b.Name, filepath.Base(e.user.Dir))
	}
	// The worktree, which moves change, is untouched.
	data, err := os.ReadFile(filepath.Join(e.s.Worktree().Repo, "tickets", "SPD-1.md"))
	if err != nil || !strings.Contains(string(data), "status: todo") {
		t.Errorf("worktree's SPD-1: %s %v", data, err)
	}
}

func TestTheMarkStaysUntilThePush(t *testing.T) {
	e := setupMove(t, nil)
	e.user.Ticket(ticket("SPD-1", "done", "1"))
	e.user.Git("commit", "-qam", "SPD-1: done")
	if tk := shownByID(t, board(t, e.ts), "SPD-1"); tk.Status != "done" || tk.Local == nil {
		t.Fatalf("after a commit not pushed, SPD-1 %s, local %+v; want done, marked", tk.Status, tk.Local)
	}

	e.user.Git("push", "-q", "origin", "HEAD:main")
	if _, err := e.s.Follow(); err != nil {
		t.Fatal(err)
	}
	b := board(t, e.ts)
	if tk := shownByID(t, b, "SPD-1"); tk.Status != "done" || tk.Local != nil || marked(b) != 0 {
		t.Errorf("after the push, SPD-1 %s, local %+v, %d changed; want done, unmarked", tk.Status, tk.Local, marked(b))
	}
}

func TestTheETagFollowsTheClone(t *testing.T) {
	e := setupMove(t, nil)
	res, _ := get(t, e.ts.URL+"/api/board")
	etag := res.Header.Get("ETag")
	if res, _ := get(t, e.ts.URL+"/api/board", "If-None-Match", etag); res.StatusCode != 304 {
		t.Fatalf("unchanged board: status %d, want 304", res.StatusCode)
	}
	touch(t, e.user, "tickets/SPD-1.md", ticket("SPD-1", "done", "1").Render())
	if res, _ := get(t, e.ts.URL+"/api/board", "If-None-Match", etag); res.StatusCode != 200 {
		t.Errorf("after an edit in the clone: status %d, want 200", res.StatusCode)
	}
}

func TestRemoteChangesTheCloneHasntPulledArentMarked(t *testing.T) {
	e := setupMove(t, nil)
	e.pushFromElsewhere(t, ticket("SPD-1", "review", "1"))
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	b := board(t, e.ts)
	if tk := shownByID(t, b, "SPD-1"); tk.Status != "review" || tk.Local != nil || marked(b) != 0 {
		t.Errorf("SPD-1 %s, local %+v; want review from the remote, unmarked", tk.Status, tk.Local)
	}

	// An edit the remote already has isn't marked either.
	touch(t, e.user, "tickets/SPD-1.md", ticket("SPD-1", "review", "1").Render())
	if tk := shownByID(t, board(t, e.ts), "SPD-1"); tk.Local != nil {
		t.Errorf("SPD-1 is marked %+v, but the remote has the same", tk.Local)
	}
}

func TestNewAndDeletedTicketsInTheClone(t *testing.T) {
	e := setupMove(t, nil)
	touch(t, e.user, "tickets/SPD-3.md", ticket("SPD-3", "todo", "1").Render())
	touch(t, e.user, "tickets/README.md", "Not a ticket.\n")
	if err := os.Remove(filepath.Join(e.user.Dir, "tickets", "SPD-2.md")); err != nil {
		t.Fatal(err)
	}

	b := board(t, e.ts)
	if tk := shownByID(t, b, "SPD-3"); tk.Local == nil || tk.Local.Remote != nil || tk.Local.Deleted {
		t.Errorf("new SPD-3 local %+v, want only in the clone", tk.Local)
	}
	if tk := shownByID(t, b, "SPD-2"); tk.Local == nil || !tk.Local.Deleted || tk.Status != "todo" {
		t.Errorf("deleted SPD-2 %s, local %+v; want the remote's, marked deleted", tk.Status, tk.Local)
	}
	if len(b.Tickets) != 3 || marked(b) != 2 {
		t.Errorf("%d tickets, %d changed; want 3 and 2", len(b.Tickets), marked(b))
	}
}

func TestOtherBranchShowsOnlyTheRemote(t *testing.T) {
	e := setupMove(t, nil)
	e.user.Git("checkout", "-q", "-b", "spike")
	touch(t, e.user, "tickets/SPD-1.md", ticket("SPD-1", "done", "1").Render())

	b := board(t, e.ts)
	if tk := shownByID(t, b, "SPD-1"); tk.Status != "todo" || tk.Local != nil {
		t.Errorf("SPD-1 %s, local %+v; want todo from the remote, unmarked", tk.Status, tk.Local)
	}
	if b.Local == nil || !b.Local.OtherBranch || b.Local.Branch != "spike" || marked(b) != 0 {
		t.Errorf("local %+v, want on another branch, spike", b.Local)
	}
	if code, res := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"review"}`); code != 200 {
		t.Errorf("a move on the board's branch: status %d: %+v", code, res)
	}

	e.user.Git("checkout", "-q", "--detach")
	if b := board(t, e.ts); !b.Local.OtherBranch || b.Local.Branch != "" {
		t.Errorf("detached: local %+v, want on another branch, none", b.Local)
	}
}

func TestATicketChangedInTheCloneCantMove(t *testing.T) {
	e := setupMove(t, nil)
	touch(t, e.user, "tickets/SPD-1.md", ticket("SPD-1", "done", "1").Render())
	before := e.remoteLog(t)

	code, res := e.move(t, "SPD-1", `{"field":"status","from":"done","to":"review"}`)
	if code != 409 || !strings.Contains(res.Error, "changed in your clone") || !strings.Contains(res.Error, "push") || res.Ticket != nil {
		t.Errorf("status %d: %+v; want 409 saying to push or discard, with no ticket", code, res)
	}
	if e.remoteLog(t) != before {
		t.Error("the move was pushed")
	}
	if code, res := e.move(t, "SPD-2", `{"field":"status","from":"todo","to":"review"}`); code != 200 {
		t.Errorf("another ticket: status %d: %+v", code, res)
	}
}

func TestTicketPageShowsTheClonesVersion(t *testing.T) {
	e := setupMove(t, nil)
	tk := ticket("SPD-1", "done", "1")
	tk.Body = "Edited here.\n"
	touch(t, e.user, "tickets/SPD-1.md", tk.Render())

	res, body := get(t, e.ts.URL+"/api/tickets/SPD-1")
	var page ticketPageJSON
	if err := json.Unmarshal(body, &page); err != nil || res.StatusCode != 200 {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	if page.Status != "done" || !strings.Contains(page.BodyHTML, "Edited here.") || page.Local == nil || page.Local.Remote.Status != "todo" {
		t.Errorf("page %+v, local %+v; want the clone's version, marked", page.ticketJSON, page.Local)
	}
	if len(page.History) == 0 {
		t.Error("no history: it should be the remote's")
	}
}

func TestMovesOffShowNoLocalSummary(t *testing.T) {
	testrepo.IsolateGit(t)
	r := testrepo.New(t).Sprints(sprintsYAML)
	r.Ticket(ticket("SPD-1", "todo", "1"))
	_, ts := start(t, r.Dir, "2026-11-10")
	if b := board(t, ts); b.Local != nil || b.Tickets[0].Local != nil {
		t.Errorf("local %+v, want none while the board reads the clone itself", b.Local)
	}
}

func TestEditsThatDontShowInTheFieldsStillStopMoves(t *testing.T) {
	e := setupMove(t, nil)
	// A comment on the status line: a move would change that same line.
	data := strings.Replace(ticket("SPD-1", "todo", "1").Render(), "status: todo", "status: todo # blocked", 1)
	touch(t, e.user, "tickets/SPD-1.md", data)
	// Frontmatter that doesn't parse: the card shows as pushed, marked.
	touch(t, e.user, "tickets/SPD-2.md", "---\nid: SPD-2\nstatus: [todo\n---\n")

	b := board(t, e.ts)
	if tk := shownByID(t, b, "SPD-1"); tk.Local == nil || tk.Local.Remote == nil {
		t.Errorf("SPD-1 local %+v, want marked as edited", tk.Local)
	}
	if tk := shownByID(t, b, "SPD-2"); tk.Local == nil || !tk.Local.Unparsed || tk.Status != "todo" {
		t.Errorf("SPD-2 %s, local %+v; want the remote's, marked as not parsing", tk.Status, tk.Local)
	}
	for _, id := range []string{"SPD-1", "SPD-2"} {
		if code, res := e.move(t, id, `{"field":"status","from":"todo","to":"review"}`); code != 409 {
			t.Errorf("%s: status %d: %+v; want 409", id, code, res)
		}
	}
}

func TestMovesStopWhenTheCloneCantBeRead(t *testing.T) {
	e := setupMove(t, nil)
	// A main with no history in common with origin/main: there's no fork
	// point to compare with.
	e.user.Git("checkout", "-q", "--orphan", "fresh")
	e.user.Git("commit", "-qm", "unrelated")
	e.user.Git("branch", "-M", "main")

	b := board(t, e.ts)
	if b.Local == nil || !strings.Contains(b.Local.Error, "can't read the changes") || marked(b) != 0 {
		t.Fatalf("local %+v, %d marked; want the error and nothing marked", b.Local, marked(b))
	}
	code, res := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"review"}`)
	if code != 409 || !strings.Contains(res.Error, "can't tell whether SPD-1 is changed in your clone") {
		t.Errorf("status %d: %+v; want 409 saying it can't tell", code, res)
	}
}

// run runs a command the board shows, in the clone, as the user would.
func run(t *testing.T, dir, command string) {
	t.Helper()
	cmd := exec.Command("sh", "-c", command)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", command, err, out)
	}
}

func TestEachChangeSaysHowItsHeldAndTheCommandThatClearsIt(t *testing.T) {
	e := setupMove(t, nil)
	// SPD-1 is committed and not pushed, SPD-2 edited and not committed,
	// SPD-3 new.
	e.user.Ticket(ticket("SPD-1", "done", "1"))
	e.user.Git("commit", "-qam", "SPD-1: done")
	touch(t, e.user, "tickets/SPD-2.md", ticket("SPD-2", "review", "1").Render())
	touch(t, e.user, "tickets/SPD-3.md", ticket("SPD-3", "todo", "1").Render())

	b := board(t, e.ts)
	for _, want := range []struct {
		id, kinds, push, discard string
	}{
		{"SPD-1", "committed", "git push origin main", ""},
		{"SPD-2", "edited", "git commit -- tickets/SPD-2.md && git push origin main", "git restore --staged --worktree -- tickets/SPD-2.md"},
		{"SPD-3", "new", "git add -- tickets/SPD-3.md && git commit -- tickets/SPD-3.md && git push origin main", "rm -- tickets/SPD-3.md"},
	} {
		l := shownByID(t, b, want.id).Local
		if l == nil || strings.Join(l.Kinds, ",") != want.kinds || l.Push != want.push || l.Discard != want.discard {
			t.Errorf("%s local %+v, want %+v", want.id, l, want)
		}
	}

	// Running what the board shows clears each one.
	t.Setenv("GIT_EDITOR", `sh -c 'echo "SPD-2: review" > "$1"' -`)
	run(t, e.user.Dir, shownByID(t, b, "SPD-2").Local.Push)
	run(t, e.user.Dir, shownByID(t, b, "SPD-3").Local.Discard)
	if _, err := e.s.Follow(); err != nil {
		t.Fatal(err)
	}
	if b := board(t, e.ts); marked(b) != 0 {
		for _, tk := range b.Tickets {
			if tk.Local != nil {
				t.Errorf("%s is still marked: %+v", tk.ID, tk.Local)
			}
		}
	}
	if got := e.remote(t, "tickets/SPD-2.md"); !strings.Contains(got, "status: review") {
		t.Errorf("the remote's SPD-2:\n%s", got)
	}
}

func TestACommittedTicketEditedAgainIsBoth(t *testing.T) {
	e := setupMove(t, nil)
	e.user.Ticket(ticket("SPD-1", "done", "1"))
	e.user.Git("commit", "-qam", "SPD-1: done")
	touch(t, e.user, "tickets/SPD-1.md", ticket("SPD-1", "review", "1").Render())
	if l := shownByID(t, board(t, e.ts), "SPD-1").Local; l == nil || strings.Join(l.Kinds, ",") != "committed,edited" {
		t.Errorf("local %+v, want committed and edited", l)
	}
}

func TestShellArg(t *testing.T) {
	for in, want := range map[string]string{
		"tickets/SPD-1.md": "tickets/SPD-1.md",
		"my tickets/a.md":  "'my tickets/a.md'",
		"it's.md":          `'it'\''s.md'`,
		"":                 "''",
	} {
		if got := shellArg(in); got != want {
			t.Errorf("shellArg(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestBoardChecksTheTicketsAsItShowsThem(t *testing.T) {
	e := setupMove(t, nil)
	// A new file in the clone that takes SPD-1's ID.
	touch(t, e.user, "tickets/SPD-9.md", ticket("SPD-1", "todo", "1").Render())
	dups := 0
	b := board(t, e.ts)
	for _, p := range b.Problems {
		if strings.Contains(p.Msg, "id SPD-1 is also used by") {
			dups++
			if !p.Local {
				t.Errorf("%+v isn't marked as not pushed", p)
			}
		}
	}
	if dups == 0 {
		t.Fatalf("problems %+v, want SPD-1's ID used twice", b.Problems)
	}

	// Fixing it in the clone clears it.
	if err := os.Remove(filepath.Join(e.user.Dir, "tickets", "SPD-9.md")); err != nil {
		t.Fatal(err)
	}
	if b := board(t, e.ts); len(b.Problems) != 0 {
		t.Errorf("problems %+v after the fix, want none", b.Problems)
	}
}

func TestBoardListsTheClonesProblemNotThePushedOne(t *testing.T) {
	e := setupMove(t, nil)
	touch(t, e.user, "tickets/SPD-1.md", ticket("SPD-1", "doing", "1").Render())
	b := board(t, e.ts)
	if len(b.Problems) != 1 || !strings.Contains(b.Problems[0].Msg, `"doing"`) || !b.Problems[0].Local {
		t.Errorf("problems %+v, want the clone's bad status, marked not pushed", b.Problems)
	}
	touch(t, e.user, "tickets/SPD-2.md", "---\nid: [SPD-2\n---\n")
	found := false
	for _, p := range board(t, e.ts).Problems {
		found = found || (p.Path == "tickets/SPD-2.md" && p.Local)
	}
	if !found {
		t.Error("the clone's file that doesn't parse has no problem on the board")
	}
}

func TestPushedProblemsArentMarked(t *testing.T) {
	e := setupMove(t, nil)
	e.pushFromElsewhere(t, ticket("SPD-2", "doing", "1"))
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	touch(t, e.user, "tickets/SPD-1.md", ticket("SPD-1", "done", "1").Render()) // a change, but a good one
	b := board(t, e.ts)
	if len(b.Problems) != 1 || b.Problems[0].Local {
		t.Errorf("problems %+v, want SPD-2's pushed one, not marked", b.Problems)
	}
}
