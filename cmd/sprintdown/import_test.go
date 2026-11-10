package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

const exportCSV = "Key,Summary,Status,Blocked by,Reporter\n" +
	"ACME-7,Sign in with a link,In Progress,ACME-9,alice\n" +
	"ACME-9,Mail service,Open,,bob\n"

func writeExport(t *testing.T, name, data string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// The whole flow: the statuses to map are listed and nothing is written, then
// with them mapped the tickets land in one commit and pass check.
func TestImportListsWhatToMapThenImports(t *testing.T) {
	testrepo.IsolateGit(t)
	r := testrepo.New(t).InitGit()
	export := writeExport(t, "export.csv", exportCSV)
	mapping := "Key=id,Summary=title,Blocked by=depends_on"

	code, out, errOut := runArgs("import", "--repo", r.Dir, "--map", mapping, export)
	if code != 1 || out != "" {
		t.Errorf("exit %d, stdout %q", code, out)
	}
	for _, want := range []string{
		`status "In Progress": 1 ticket(s)`,
		`status "Open": 1 ticket(s)`,
		"to one of: todo, in-progress, review, done, cancelled",
		"For example: --status 'In Progress=todo'",
	} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut)
		}
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "tickets")); !os.IsNotExist(err) {
		t.Errorf("tickets dir after: %v", err)
	}

	// Flags can come after the file too.
	code, out, errOut = runArgs("import", "--repo", r.Dir, export, "--map", mapping, "--status", "In Progress=in-progress", "--status", "Open=todo")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	commit := r.Git("rev-parse", "--short=7", "HEAD")
	for _, want := range []string{
		"imported 2 ticket(s) into tickets, SPD-1 to SPD-2, in commit " + commit,
		"renumbered: the export's keys don't all match",
		"left out: Reporter",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	if code, out, _ := runArgs("check", "--repo", r.Dir); code != 0 || out != "ok: 2 tickets, 0 sprints\n" {
		t.Errorf("check after: exit %d, %s", code, out)
	}
	if got := r.Git("log", "-1", "--format=%s"); got != "Import 2 tickets from export.csv" {
		t.Errorf("commit %q", got)
	}
}

func TestImportPrintsTheProblemsItWouldAdd(t *testing.T) {
	testrepo.IsolateGit(t)
	r := testrepo.New(t).InitGit()
	export := writeExport(t, "export.json", `[{"title": "A", "status": "todo", "depends_on": ["SPD-9"]}]`)
	code, out, errOut := runArgs("import", "--repo", r.Dir, export)
	if code != 1 || out != "tickets/SPD-1.md: depends_on: SPD-9 doesn't exist\n" || !strings.Contains(errOut, "nothing was written") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestImportCantRun(t *testing.T) {
	r := testrepo.New(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"import", "--repo", r.Dir}, "give one export"},
		{[]string{"import", "--repo", r.Dir, "a.csv", "b.csv"}, "give one export"},
		{[]string{"import", "--repo", r.Dir, "export.txt"}, "--format csv"},
		{[]string{"import", "--repo", r.Dir, "--map", "Summary", "a.csv"}, "want from=to"},
		{[]string{"import", "--repo", r.Dir, filepath.Join(r.Dir, "missing.csv")}, "no such file"},
	} {
		if code, _, errOut := runArgs(tc.args...); code != 2 || !strings.Contains(errOut, tc.want) {
			t.Errorf("%v: exit %d, stderr %q, want %q", tc.args, code, errOut, tc.want)
		}
	}
}

func TestImportHelp(t *testing.T) {
	code, out, _ := runArgs("help", "import")
	if code != 0 || !strings.Contains(out, "Usage: sprintdown import [flags] FILE") || !strings.Contains(out, "-map") || strings.Contains(out, "-port") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	if _, out, _ := runArgs("help"); !strings.Contains(out, "import    turn another tracker's export") {
		t.Errorf("help doesn't list import:\n%s", out)
	}
}
