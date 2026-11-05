package testrepo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTicketRendersAllFields(t *testing.T) {
	got := Ticket{
		ID:        "SPD-1",
		Title:     `Parse "tickets"`,
		Status:    "todo",
		Sprint:    "1",
		Owner:     "sam",
		Points:    "2",
		Epic:      "read",
		DependsOn: []string{"SPD-2", "SPD-3"},
		Extra:     []string{"labels: [ux]"},
		Body:      "Some body.",
	}.Render()

	want := `---
id: SPD-1
title: "Parse \"tickets\""
status: todo
sprint: 1
owner: sam
points: 2
epic: read
depends_on: [SPD-2, SPD-3]
labels: [ux]
---

Some body.
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestTicketLeavesOutEmptyFields(t *testing.T) {
	got := Ticket{ID: "SPD-1", Status: "todo", Sprint: "backlog"}.Render()
	want := "---\nid: SPD-1\nstatus: todo\nsprint: backlog\n---\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestTicketEmptyDependsOnIsWritten(t *testing.T) {
	got := Ticket{ID: "SPD-1", DependsOn: []string{}}.Render()
	if !strings.Contains(got, "depends_on: []\n") {
		t.Errorf("want an empty depends_on list, got:\n%s", got)
	}
}

func TestWritesFilesWhereTheyBelong(t *testing.T) {
	r := New(t).
		Board("id_prefix: SPD\n").
		Sprints("- number: 1\n").
		Ticket(Ticket{ID: "SPD-1", Title: "One"}).
		WriteFile("tickets/SPD-2.md", "not frontmatter\n")

	for path, want := range map[string]string{
		".board.yml":          "id_prefix: SPD\n",
		"tickets/sprints.yml": "- number: 1\n",
		"tickets/SPD-2.md":    "not frontmatter\n",
	} {
		if got := read(t, filepath.Join(r.Dir, path)); got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
	if got := read(t, filepath.Join(r.Dir, "tickets", "SPD-1.md")); !strings.Contains(got, `title: "One"`) {
		t.Errorf("SPD-1.md missing title:\n%s", got)
	}
}

func TestTicketsDirIsConfigurable(t *testing.T) {
	r := New(t)
	r.TicketsDir = "work/items"
	r.Ticket(Ticket{ID: "SPD-1"})
	if _, err := os.Stat(filepath.Join(r.Dir, "work", "items", "SPD-1.md")); err != nil {
		t.Fatal(err)
	}
}

func TestInitGitCommitsEverything(t *testing.T) {
	r := New(t).Ticket(Ticket{ID: "SPD-1"}).InitGit()

	if got := r.Git("rev-parse", "--abbrev-ref", "HEAD"); got != "main" {
		t.Errorf("branch = %q, want main", got)
	}
	if got := r.Git("status", "--porcelain"); got != "" {
		t.Errorf("working tree not clean:\n%s", got)
	}
	if got := r.Git("log", "-1", "--format=%an <%ae>"); got != GitName+" <"+GitEmail+">" {
		t.Errorf("author = %q, want the test identity", got)
	}
}

func TestInitGitWorksOnAnEmptyRepo(t *testing.T) {
	r := New(t).InitGit()
	if got := r.Git("rev-list", "--count", "HEAD"); got != "1" {
		t.Errorf("commits = %s, want 1", got)
	}
}

func TestWithRemotePushesMain(t *testing.T) {
	r := New(t).Ticket(Ticket{ID: "SPD-1"}).InitGit()
	bare := r.WithRemote()

	if got := r.Git("remote", "get-url", "origin"); got != bare {
		t.Errorf("origin = %q, want %q", got, bare)
	}
	local := r.Git("rev-parse", "HEAD")
	remote := runGit(t, bare, "rev-parse", "main")
	if local != remote {
		t.Errorf("remote main = %s, local HEAD = %s", remote, local)
	}
	if got := r.Git("rev-parse", "--abbrev-ref", "main@{upstream}"); got != "origin/main" {
		t.Errorf("upstream = %q, want origin/main", got)
	}
}
