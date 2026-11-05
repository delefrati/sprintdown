package history

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"sprintdown/internal/testrepo"
)

var spdID = regexp.MustCompile(`^SPD-\d+$`)

func ticket(id, status, sprint string) testrepo.Ticket {
	return testrepo.Ticket{ID: id, Title: "Ticket " + id, Status: status, Sprint: sprint}
}

// newRepo is a git repo with SPD-1 and SPD-2 in its first commit.
func newRepo(t *testing.T) *testrepo.Repo {
	t.Helper()
	testrepo.IsolateGit(t)
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "1"))
	r.Ticket(ticket("SPD-2", "todo", "backlog"))
	return r.InitGit()
}

func commitAll(r *testrepo.Repo, msg string) string {
	r.Git("add", "-A")
	r.Git("commit", "-q", "-m", msg)
	return r.Git("rev-parse", "HEAD")
}

func load(t *testing.T, r *testrepo.Repo) *History {
	t.Helper()
	h, err := Load(r.Dir, "tickets", r.Git("rev-parse", "HEAD"), spdID)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// summary describes a ticket's events, one per line, such as
// "changed: status todo → done", to compare in tests.
func summary(tk *Ticket) string {
	if tk == nil {
		return "(no history)"
	}
	var lines []string
	for _, e := range tk.Events {
		var cs []string
		for _, c := range e.Changes {
			cs = append(cs, fmt.Sprintf("%s %s → %s", c.Field, show(c.From), show(c.To)))
		}
		lines = append(lines, e.Kind+": "+strings.Join(cs, ", "))
	}
	return strings.Join(lines, "\n")
}

func show(v any) string {
	if v == nil {
		return "-"
	}
	b, _ := json.Marshal(v)
	return strings.Trim(string(b), `"`)
}

func want(t *testing.T, h *History, path, want string) {
	t.Helper()
	if got := summary(h.Of(path)); got != want {
		t.Errorf("%s:\ngot\n%s\nwant\n%s", path, got, want)
	}
}

func TestMovesAndEditsByHand(t *testing.T) {
	r := newRepo(t)
	first := r.Git("rev-parse", "HEAD")

	// A board move: one line.
	r.Ticket(ticket("SPD-1", "in-progress", "1"))
	move := commitAll(r, "SPD-1: status todo → in-progress")

	// An edit by hand that changes several fields at once.
	tk := ticket("SPD-1", "in-progress", "1")
	tk.Title, tk.Owner, tk.Points, tk.DependsOn = "A better title", "ana", "3", []string{"SPD-2"}
	r.Ticket(tk)
	edit := commitAll(r, "SPD-1: more detail")

	// Only the body: not a change to the frontmatter.
	tk.Body = "Some more words.\n"
	r.Ticket(tk)
	commitAll(r, "SPD-1: body")

	h := load(t, r)
	if h.Head != r.Git("rev-parse", "HEAD") {
		t.Errorf("Head = %s, want the repo's HEAD", h.Head)
	}
	want(t, h, "tickets/SPD-1.md", strings.Join([]string{
		"created: id - → SPD-1, title - → Ticket SPD-1, status - → todo, sprint - → 1",
		"changed: status todo → in-progress",
		"changed: title Ticket SPD-1 → A better title, owner - → ana, points - → 3, depends_on - → [\"SPD-2\"]",
	}, "\n"))
	events := h.Of("tickets/SPD-1.md").Events
	if events[0].Commit != first || events[1].Commit != move || events[2].Commit != edit {
		t.Errorf("commits %s %s %s, want %s %s %s", events[0].Commit, events[1].Commit, events[2].Commit, first, move, edit)
	}
	if e := events[1]; e.Author != "sprintdown test" || e.Time.IsZero() {
		t.Errorf("author %q, time %v", e.Author, e.Time)
	}
}

// commitAt commits everything as landing on the branch at date, as a rebase
// or a merge would set it.
func commitAt(t *testing.T, r *testrepo.Repo, date, msg string) {
	t.Helper()
	t.Setenv("GIT_COMMITTER_DATE", date)
	r.Git("add", "-A")
	r.Git("commit", "-q", "--allow-empty", "-m", msg)
}

// Each event has the whole frontmatter after it, so the page can say what a
// ticket looked like at any time. Times are when commits landed, so a commit
// written earlier and rebased later counts from when it landed.
func TestEventsHaveTheFieldsAndWhenTheyLanded(t *testing.T) {
	testrepo.IsolateGit(t)
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "1"))
	r.Git("init", "-q", "-b", "main")
	commitAt(t, r, "2026-11-02T10:00:00Z", "first")
	r.Ticket(ticket("SPD-1", "done", "1"))
	// Written on Oct 1, landed on Nov 4.
	r.Git("add", "-A")
	t.Setenv("GIT_COMMITTER_DATE", "2026-11-04T10:00:00Z")
	r.Git("commit", "-q", "-m", "SPD-1: status todo → done", "--date=2026-10-01T10:00:00Z")
	r.Git("rm", "-q", "tickets/SPD-1.md")
	commitAt(t, r, "2026-11-06T10:00:00Z", "SPD-1: drop")

	tk := load(t, r).Of("tickets/SPD-1.md")
	var got []string
	for _, e := range tk.Events {
		got = append(got, fmt.Sprintf("%s %s %v %v %v", e.Kind, e.Time.UTC().Format(time.DateOnly), e.Fields["status"], e.Fields["sprint"], e.Fields["title"]))
	}
	want := []string{
		"created 2026-11-02 todo 1 Ticket SPD-1",
		"changed 2026-11-04 done 1 Ticket SPD-1", // when it landed, not when it was written
		"deleted 2026-11-06 <nil> <nil> <nil>",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("events:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A tickets repo can be a folder below the top of its git repo.
func TestTicketsRepoBelowTheGitRoot(t *testing.T) {
	testrepo.IsolateGit(t)
	r := testrepo.New(t)
	r.WriteFile("board/tickets/SPD-1.md", ticket("SPD-1", "todo", "1").Render())
	r.WriteFile("other/tickets/SPD-9.md", ticket("SPD-9", "todo", "1").Render())
	r.InitGit()
	r.WriteFile("board/tickets/SPD-1.md", ticket("SPD-1", "done", "1").Render())
	commitAll(r, "SPD-1: status todo → done")
	sub := r.Dir + "/board"
	h, err := Load(sub, "tickets", r.Git("rev-parse", "HEAD"), spdID)
	if err != nil {
		t.Fatal(err)
	}
	want(t, h, "tickets/SPD-1.md", strings.Join([]string{
		"created: id - → SPD-1, title - → Ticket SPD-1, status - → todo, sprint - → 1",
		"changed: status todo → done",
	}, "\n"))
	if len(h.Tickets) != 1 {
		t.Errorf("%d tickets, want only the board's", len(h.Tickets))
	}
}

// A renamed file keeps its history under its new name.
func TestRenamedFileKeepsItsHistory(t *testing.T) {
	r := newRepo(t)
	r.WriteFile("tickets/spd-3.md", ticket("SPD-3", "todo", "1").Render())
	commitAll(r, "SPD-3, misnamed")
	r.WriteFile("tickets/spd-3.md", ticket("SPD-3", "review", "1").Render())
	commitAll(r, "SPD-3: status todo → review")
	r.Git("mv", "tickets/spd-3.md", "tickets/SPD-3.md")
	commitAll(r, "SPD-3: rename the file")
	h := load(t, r)
	want(t, h, "tickets/SPD-3.md", strings.Join([]string{
		"created: id - → SPD-3, title - → Ticket SPD-3, status - → todo, sprint - → 1",
		"changed: status todo → review",
	}, "\n"))
	if h.Of("tickets/spd-3.md") != nil {
		t.Error("the old name still has a history")
	}
}

// A file that stops being a ticket, such as one whose frontmatter is removed
// and whose name isn't an ID, counts as deleted then.
func TestFileThatStopsBeingATicket(t *testing.T) {
	r := newRepo(t)
	r.WriteFile("tickets/notes.md", ticket("SPD-7", "todo", "1").Render())
	commitAll(r, "notes as a ticket")
	r.WriteFile("tickets/notes.md", "Just notes now.\n")
	commitAll(r, "notes are notes")
	tk := load(t, r).Of("tickets/notes.md")
	if got := summary(tk); !strings.HasSuffix(got, "\ndeleted: ") {
		t.Errorf("notes.md:\n%s\nwant it to end deleted", got)
	}
	if last := tk.Events[len(tk.Events)-1]; last.Fields != nil {
		t.Errorf("the deleted event still has fields %v", last.Fields)
	}
}

func TestTicketDeletedAndCreatedAgain(t *testing.T) {
	r := newRepo(t)
	r.Git("rm", "-q", "tickets/SPD-2.md")
	commitAll(r, "SPD-2: drop")
	r.Ticket(ticket("SPD-2", "done", "1"))
	commitAll(r, "SPD-2: back")
	want(t, load(t, r), "tickets/SPD-2.md", strings.Join([]string{
		"created: id - → SPD-2, title - → Ticket SPD-2, status - → todo, sprint - → backlog",
		"deleted: ",
		"created: id - → SPD-2, title - → Ticket SPD-2, status - → done, sprint - → 1",
	}, "\n"))
}

// A version that can't be parsed changes nothing; the next good one is
// compared with the last good one.
func TestBadVersionIsSkipped(t *testing.T) {
	r := newRepo(t)
	r.WriteFile("tickets/SPD-1.md", "---\nid: SPD-1\nstatus: [todo\n---\n")
	commitAll(r, "broken")
	r.Ticket(ticket("SPD-1", "review", "1"))
	commitAll(r, "fixed")
	want(t, load(t, r), "tickets/SPD-1.md", strings.Join([]string{
		"created: id - → SPD-1, title - → Ticket SPD-1, status - → todo, sprint - → 1",
		"changed: status todo → review",
	}, "\n"))
}

func TestOnlyTicketsCount(t *testing.T) {
	r := newRepo(t)
	r.WriteFile("tickets/README.md", "# Tickets\n")
	r.WriteFile("tickets/sprints.yml", "- number: 1\n  start: 2026-11-04\n  end: 2026-11-17\n")
	r.WriteFile("tickets/old/SPD-9.md", ticket("SPD-9", "todo", "1").Render())
	r.WriteFile("SPD-8.md", ticket("SPD-8", "todo", "1").Render())
	commitAll(r, "other files")
	h := load(t, r)
	var paths []string
	for _, tk := range h.Tickets {
		paths = append(paths, tk.Path)
	}
	if got := strings.Join(paths, " "); got != "tickets/SPD-1.md tickets/SPD-2.md" {
		t.Errorf("tickets with history: %s", got)
	}
}

// A merge counts once, as a commit on the branch, with the changes it
// brought in.
func TestMergeCountsAsOneCommit(t *testing.T) {
	r := newRepo(t)
	r.Git("checkout", "-q", "-b", "side")
	r.Ticket(ticket("SPD-1", "review", "1"))
	commitAll(r, "on the side")
	r.Ticket(ticket("SPD-1", "done", "1"))
	commitAll(r, "on the side again")
	r.Git("checkout", "-q", "main")
	r.Git("merge", "-q", "--no-ff", "-m", "merge side", "side")
	merge := r.Git("rev-parse", "HEAD")

	h := load(t, r)
	want(t, h, "tickets/SPD-1.md", strings.Join([]string{
		"created: id - → SPD-1, title - → Ticket SPD-1, status - → todo, sprint - → 1",
		"changed: status todo → done",
	}, "\n"))
	if got := h.Of("tickets/SPD-1.md").Events[1].Commit; got != merge {
		t.Errorf("change at %s, want the merge %s", got, merge)
	}
}

func TestNotAGitRepo(t *testing.T) {
	testrepo.IsolateGit(t)
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "1"))
	if _, err := Head(r.Dir); err == nil || !strings.Contains(err.Error(), "not a git repository") {
		t.Errorf("err = %v, want git's reason", err)
	}
}

// Every board move in sprintdown-docs is a commit "SPD-n: status a → b" or
// "SPD-n: sprint a → b". Its history must have that change at that commit.
func TestSprintdownDocsMatchesItsMoves(t *testing.T) {
	root := testrepo.SprintdownDocs(t)
	head, err := Head(root)
	if err != nil {
		t.Fatal(err)
	}
	h, err := Load(root, "tickets", head, spdID)
	if err != nil {
		t.Fatal(err)
	}
	moveRE := regexp.MustCompile(`^(SPD-\d+): (status|sprint) (\S+) → (\S+)$`)
	moves := 0
	for _, line := range strings.Split(testrepo.Git(t, root, "log", "--first-parent", "--format=%H %s"), "\n") {
		hash, subject, _ := strings.Cut(line, " ")
		m := moveRE.FindStringSubmatch(subject)
		if m == nil {
			continue
		}
		moves++
		tk := h.Of("tickets/" + m[1] + ".md")
		found := false
		for _, e := range tk.Events {
			for _, c := range e.Changes {
				if e.Commit == hash && c.Field == m[2] && show(c.From) == m[3] && show(c.To) == m[4] {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("%s %s: not in the history:\n%s", hash[:7], subject, summary(tk))
		}
	}
	if moves == 0 {
		t.Error("found no board moves in sprintdown-docs' log")
	}
}
