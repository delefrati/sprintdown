package importer

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"sprintdown/internal/config"
	"sprintdown/internal/testrepo"
	"sprintdown/internal/tickets"
)

const sprintsYAML = "- number: 1\n  start: 2026-11-04\n  end: 2026-11-17\n"

// trackerCSV is an export as a hosted tracker writes one: its own keys, column
// names and statuses, a list of keys in one cell, and a body over several
// lines.
const trackerCSV = "\ufeffKey,Summary,Status,Sprint,Story Points,Blocked by,Description,Reporter\n" +
	`ACME-7,"Sign in with a link",In Progress,,3,ACME-9,"Send a one-time link.` + "\n\n" + `**Done when:** it works.",alice` + "\n" +
	"ACME-9,Mail service,Open,Sprint 4,2,,Pick one.,bob\n" +
	`ACME-12,"Rate limits, per user",Done,,5,"ACME-7; ACME-9",,carol` + "\n"

var trackerMap = map[string]string{
	"Key": "id", "Summary": "title", "Story Points": "points", "Blocked by": "depends_on", "Description": "body",
}

func trackerOptions() Options {
	return Options{
		Map:      trackerMap,
		Statuses: map[string]string{"In Progress": "in-progress", "Open": "todo", "Done": "done"},
		Sprints:  map[string]string{"Sprint 4": "1"},
	}
}

func setup(t *testing.T, r *testrepo.Repo) (*config.Config, *tickets.Board) {
	t.Helper()
	c, err := config.Load(nil, testrepo.RepoEnv(r.Dir))
	if err != nil {
		t.Fatal(err)
	}
	b := &tickets.Board{}
	if _, err := os.Stat(filepath.Join(r.Dir, "tickets")); err == nil {
		if b, err = tickets.Load(c.Repo, c.TicketsDir, c.SprintsFile, c.IDRegexp); err != nil {
			t.Fatal(err)
		}
	}
	return c, b
}

func table(t *testing.T, format, data string) *Table {
	t.Helper()
	tb, err := Read(strings.NewReader(data), format)
	if err != nil {
		t.Fatal(err)
	}
	return tb
}

func plan(t *testing.T, r *testrepo.Repo, format, data string, o Options) (*Result, error) {
	t.Helper()
	c, b := setup(t, r)
	return Plan(c, b, table(t, format, data), o)
}

func file(res *Result, id string) string {
	for _, f := range res.Files {
		if f.ID == id {
			return string(f.Data)
		}
	}
	return "(no file for " + id + ")"
}

func read(t *testing.T, r *testrepo.Repo, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.Dir, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// An export into an empty tickets repo: the keys don't match SPD-<n>, so
// every ticket is renumbered, its dependencies too, and the files pass check
// and land in one commit, with only them in it.
func TestImportIntoAnEmptyRepo(t *testing.T) {
	testrepo.IsolateGit(t)
	r := testrepo.New(t).Sprints(sprintsYAML).InitGit()
	r.WriteFile("notes.txt", "not part of it\n")
	c, b := setup(t, r)
	res, err := Plan(c, b, table(t, "csv", trackerCSV), trackerOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Renumbered || strings.Join(res.LeftOut, ",") != "Reporter" {
		t.Errorf("renumbered %v, left out %v", res.Renumbered, res.LeftOut)
	}
	want := map[string]string{
		"SPD-1": "---\nid: SPD-1\ntitle: \"Sign in with a link\"\nstatus: in-progress\nsprint: backlog\npoints: 3\ndepends_on: [SPD-2]\n---\n\nSend a one-time link.\n\n**Done when:** it works.\n",
		"SPD-2": "---\nid: SPD-2\ntitle: \"Mail service\"\nstatus: todo\nsprint: 1\npoints: 2\n---\n\nPick one.\n",
		"SPD-3": "---\nid: SPD-3\ntitle: \"Rate limits, per user\"\nstatus: done\nsprint: backlog\npoints: 5\ndepends_on: [SPD-1, SPD-2]\n---\n",
	}
	for id, w := range want {
		if got := file(res, id); got != w {
			t.Errorf("%s:\n%s\nwant\n%s", id, got, w)
		}
	}

	commit, err := Write(c, res, "export.csv")
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Git("log", "-1", "--format=%H%n%B"); got != commit+"\nImport 3 tickets from export.csv\n\nSPD-1: was ACME-7\nSPD-2: was ACME-9\nSPD-3: was ACME-12" {
		t.Errorf("commit:\n%s", got)
	}
	if got := r.Git("show", "--name-only", "--format=", "HEAD"); got != "tickets/SPD-1.md\ntickets/SPD-2.md\ntickets/SPD-3.md" {
		t.Errorf("files in the commit: %q", got)
	}
	if got := r.Git("status", "--short"); got != "?? notes.txt" {
		t.Errorf("status after: %q", got)
	}
	if read(t, r, "tickets/SPD-1.md") != want["SPD-1"] {
		t.Error("the file written isn't the one planned")
	}
}

// A repo with no tickets dir yet, as a new one, gets one.
func TestImportMakesTheTicketsDir(t *testing.T) {
	testrepo.IsolateGit(t)
	r := testrepo.New(t).InitGit()
	c, b := setup(t, r)
	res, err := Plan(c, b, table(t, "csv", "title,status\nFirst,todo\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Write(c, res, "x.csv"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, r, "tickets/SPD-1.md"); got != "---\nid: SPD-1\ntitle: \"First\"\nstatus: todo\nsprint: backlog\n---\n" {
		t.Errorf("SPD-1.md:\n%s", got)
	}
}

// Keys that match the ID pattern are kept. JSON gives lists and numbers as
// they are, and a column of a field's own name, case aside, fills it.
func TestKeysThatMatchAreKept(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "Already here", Status: "todo", Sprint: "1"})
	res, err := plan(t, r, "json", `[
		{"ID": "SPD-20", "Title": "Twenty", "Status": "todo", "Sprint": 1, "Points": 2, "Depends_On": ["SPD-1", "SPD-21"], "Labels": null},
		{"ID": "SPD-21", "Title": "Twenty-one", "Status": "done", "Sprint": null, "Points": 1.5, "Epic": "login", "Owner": "alice"}
	]`, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Renumbered || len(res.Files) != 2 || res.Files[0].Path != "tickets/SPD-20.md" {
		t.Fatalf("renumbered %v, files %+v", res.Renumbered, res.Files)
	}
	if got, want := file(res, "SPD-20"), "---\nid: SPD-20\ntitle: \"Twenty\"\nstatus: todo\nsprint: 1\npoints: 2\ndepends_on: [SPD-1, SPD-21]\n---\n"; got != want {
		t.Errorf("SPD-20:\n%s\nwant\n%s", got, want)
	}
	if got, want := file(res, "SPD-21"), "---\nid: SPD-21\ntitle: \"Twenty-one\"\nstatus: done\nsprint: backlog\nowner: alice\npoints: 1.5\nepic: login\n---\n"; got != want {
		t.Errorf("SPD-21:\n%s\nwant\n%s", got, want)
	}
	if strings.Join(res.LeftOut, ",") != "Labels" {
		t.Errorf("left out %v", res.LeftOut)
	}
}

// One key that doesn't match renumbers them all, after the highest number in
// the tickets dir, files that aren't tickets included.
func TestRenumberedAfterTheHighest(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	r.Ticket(testrepo.Ticket{ID: "SPD-4", Title: "Here", Status: "todo", Sprint: "1"})
	r.WriteFile("tickets/SPD-9.md", "")
	res, err := plan(t, r, "csv", "id,title,status,depends_on\nSPD-1,A,todo,SPD-4\nX,B,todo,SPD-1\n", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Files[0].ID + " " + res.Files[1].ID; got != "SPD-10 SPD-11" {
		t.Errorf("IDs %s", got)
	}
	// SPD-4 is a ticket here, not in the export, so it stays.
	if !strings.Contains(file(res, "SPD-10"), "depends_on: [SPD-4]") || !strings.Contains(file(res, "SPD-11"), "depends_on: [SPD-10]") {
		t.Errorf("depends_on:\n%s\n%s", file(res, "SPD-10"), file(res, "SPD-11"))
	}
}

// Statuses and sprints the project doesn't have are listed, with how many
// tickets have each, and none is guessed, not even one that differs only in
// case. An empty status is one to map too; an empty sprint is the backlog.
func TestUnknownStatusesAndSprintsAreListed(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	_, err := plan(t, r, "csv", "title,status,sprint\nA,Open,Sprint 4\nB,Open,\nC,,1\nD,Done,Sprint 4\nE,todo,07\n",
		Options{Sprints: map[string]string{"07": "1"}})
	var u *UnmappedError
	if !errors.As(err, &u) {
		t.Fatalf("err = %v, want the values to map", err)
	}
	if got := values(u.Statuses); got != "Open×2 ×1 Done×1" {
		t.Errorf("statuses %s", got)
	}
	if got := values(u.Sprints); got != "Sprint 4×2" {
		t.Errorf("sprints %s", got)
	}
}

func values(vs []Value) string {
	var out []string
	for _, v := range vs {
		out = append(out, v.Value+"×"+strconv.Itoa(v.Count))
	}
	return strings.Join(out, " ")
}

func TestMappingsMustNameRealThings(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	csv := "Summary,Name,status\nA,a,todo\n"
	for _, tc := range []struct {
		o    Options
		want string
	}{
		{Options{Map: map[string]string{"Nope": "title"}}, `no such column`},
		{Options{Map: map[string]string{"Summary": "title", "Name": "title"}}, `both fill title`},
		{Options{Map: map[string]string{"Summary": "a title"}}, `a field name is`},
		{Options{Statuses: map[string]string{"Open": "doing"}}, `doing isn't a status here`},
		{Options{Sprints: map[string]string{"Sprint 4": "2"}}, `2 isn't a sprint number`},
	} {
		if _, err := plan(t, r, "csv", csv, tc.o); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: err = %v, want %q", tc.o, err, tc.want)
		}
	}
}

// A column mapped to a field sprintdown doesn't know keeps it, as an unknown
// field, and - leaves out a column that would fill a field of its own name.
func TestOwnFieldsAndLeavingOut(t *testing.T) {
	r := testrepo.New(t)
	res, err := plan(t, r, "csv", "title,status,Reporter,epic\nA,todo,alice,old\n",
		Options{Map: map[string]string{"Reporter": "reporter", "epic": "-"}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := file(res, "SPD-1"), "---\nid: SPD-1\ntitle: \"A\"\nstatus: todo\nsprint: backlog\nreporter: alice\n---\n"; got != want {
		t.Errorf("SPD-1:\n%s\nwant\n%s", got, want)
	}
	if strings.Join(res.LeftOut, ",") != "epic" {
		t.Errorf("left out %v", res.LeftOut)
	}
}

// Nothing is planned when the result would add a problem check finds, such
// as a dependency on a ticket that isn't there or a rule of the project's.
// Problems the repo has already don't stop it.
func TestProblemsTheImportWouldAdd(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML).Board("required_text: [\"**Done when:**\"]\n")
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "Old", Status: "doing", Sprint: "1", Body: "**Done when:** x"})
	_, err := plan(t, r, "csv", "title,status,depends_on,body\nA,todo,SPD-7,**Done when:** a\nB,todo,,no line\n", Options{})
	var p *ProblemsError
	if !errors.As(err, &p) {
		t.Fatalf("err = %v, want problems", err)
	}
	var got []string
	for _, x := range p.Problems {
		got = append(got, x.String())
	}
	want := "tickets/SPD-2.md: depends_on: SPD-7 doesn't exist\n" +
		`tickets/SPD-3.md: the body doesn't contain "**Done when:**", and required_text lists it`
	if strings.Join(got, "\n") != want {
		t.Errorf("problems:\n%s\nwant\n%s", strings.Join(got, "\n"), want)
	}

	// Fixed, it goes through, though SPD-1 still has a status that isn't known.
	if _, err := plan(t, r, "csv", "title,status,body\nA,todo,**Done when:** a\n", Options{}); err != nil {
		t.Errorf("an import that adds no problem: %v", err)
	}
}

func TestKeptKeyThatsTaken(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "Here", Status: "todo", Sprint: "backlog"})
	if _, err := plan(t, r, "csv", "id,title,status\nSPD-1,A,todo\n", Options{}); err == nil || !strings.Contains(err.Error(), "SPD-1 is already a ticket") {
		t.Errorf("err = %v", err)
	}
	if _, err := plan(t, r, "csv", "id,title,status\nX-1,A,todo\nX-1,B,todo\n", Options{}); err == nil || !strings.Contains(err.Error(), "both have the key X-1") {
		t.Errorf("same key twice: err = %v", err)
	}
}

func TestBadValues(t *testing.T) {
	r := testrepo.New(t)
	if _, err := plan(t, r, "csv", "title,status,points\nA,todo,lots\n", Options{}); err == nil || !strings.Contains(err.Error(), `line 2: points "lots" isn't a number`) {
		t.Errorf("points: err = %v", err)
	}
	for _, data := range []string{`{"a": 1}`, `[{"title": {"text": "A"}}]`, `[{"title": [["A"]]}]`} {
		if _, err := Read(strings.NewReader(data), "json"); err == nil {
			t.Errorf("%s: read with no error", data)
		}
	}
	for _, data := range []string{"", "title,\nA,b\n", "title,title\nA,B\n"} {
		if _, err := Read(strings.NewReader(data), "csv"); err == nil {
			t.Errorf("%q: read with no error", data)
		}
	}
	if _, err := plan(t, r, "csv", "title,status\n", Options{}); err == nil || !strings.Contains(err.Error(), "no tickets") {
		t.Errorf("no rows: err = %v", err)
	}
}

// Without git there's nothing to commit to, so nothing is written.
func TestWriteNeedsGit(t *testing.T) {
	testrepo.IsolateGit(t)
	r := testrepo.New(t)
	c, b := setup(t, r)
	res, err := Plan(c, b, table(t, "csv", "title,status\nA,todo\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Write(c, res, "x.csv"); err == nil || !strings.Contains(err.Error(), "must be a git repo") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "tickets")); !os.IsNotExist(err) {
		t.Errorf("tickets dir after: %v", err)
	}
}

// A commit that fails, as with no name for git, takes the files away again.
func TestFailedCommitWritesNothing(t *testing.T) {
	testrepo.IsolateGit(t)
	r := testrepo.New(t).InitGit()
	c, b := setup(t, r)
	res, err := Plan(c, b, table(t, "csv", "title,status\nA,todo\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	r.Git("config", "core.hooksPath", ".hooks")
	r.WriteFile(".hooks/pre-commit", "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(filepath.Join(r.Dir, ".hooks/pre-commit"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(c, res, "x.csv"); err == nil {
		t.Fatal("the commit went through")
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "tickets/SPD-1.md")); !os.IsNotExist(err) {
		t.Errorf("SPD-1.md after: %v", err)
	}
	if got := r.Git("status", "--short", "--", "tickets"); got != "" {
		t.Errorf("status after: %q", got)
	}
}
