package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"sprintdown/internal/server"
	"sprintdown/internal/testrepo"
)

func runArgs(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = run(args, &out, &errOut, func(string) string { return "" })
	return code, out.String(), errOut.String()
}

func TestCheckPasses(t *testing.T) {
	r := testrepo.New(t).Sprints("- number: 1\n  start: 2026-11-04\n  end: 2026-11-17\n")
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "A", Status: "todo", Sprint: "1"})
	code, out, errOut := runArgs("check", "--repo", r.Dir)
	if code != 0 || out != "ok: 1 tickets, 1 sprints\n" || errOut != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestCheckPrintsOneLinePerProblemAndFails(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "A", Status: "doing", Sprint: "backlog", DependsOn: []string{"SPD-9"}})
	code, out, errOut := runArgs("check", "--repo", r.Dir)
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	want := "tickets/SPD-1.md: depends_on: SPD-9 doesn't exist\n" +
		`tickets/SPD-1.md:4: status "doing" is not one of the configured statuses: todo, in-progress, review, done, cancelled` + "\n"
	if out != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", out, want)
	}
	if !strings.Contains(errOut, "2 problem(s)") {
		t.Errorf("stderr %q, want a count", errOut)
	}
}

func TestCheckCantRun(t *testing.T) {
	r := testrepo.New(t).Board("ticket_dir: x\n")
	if code, _, errOut := runArgs("check", "--repo", r.Dir); code != 2 || !strings.Contains(errOut, "ticket_dir") {
		t.Errorf("bad sprintdown.yml: exit %d, stderr %q", code, errOut)
	}
	if code, _, errOut := runArgs("check", "--repo", t.TempDir()); code != 2 || !strings.Contains(errOut, "tickets dir") {
		t.Errorf("no tickets dir: exit %d, stderr %q", code, errOut)
	}
	if code, _, _ := runArgs("check", "extra"); code != 2 {
		t.Errorf("extra argument: exit %d, want 2", code)
	}
}

func TestCheckSprintdownDocs(t *testing.T) {
	root := testrepo.SprintdownDocs(t)
	if code, out, errOut := runArgs("check", "--repo", root); code != 0 {
		t.Errorf("exit %d\n%s%s", code, out, errOut)
	}
}

func TestUnknownCommand(t *testing.T) {
	if code, _, _ := runArgs("nope"); code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
}

func TestWarnIfNoPage(t *testing.T) {
	var out strings.Builder
	warnIfNoPage(&out, true)
	if out.Len() != 0 {
		t.Errorf("with the page: %q, want nothing", out.String())
	}
	warnIfNoPage(&out, false)
	if !strings.Contains(out.String(), "built without its page") || !strings.Contains(out.String(), "./build.sh") {
		t.Errorf("without the page: %q", out.String())
	}
}

func TestPullReporterSaysOnlyWhatChanged(t *testing.T) {
	var out strings.Builder
	report := pullReporter(&out, "origin/main")
	report("", nil)
	report("", errors.New("fetch: could not read from remote"))
	report("", errors.New("fetch: could not read from remote"))
	report("", nil)
	report("refs/sprintdown/unpushed/1-abc", nil)
	want := "serve: can't pull origin/main, so the board shows it as of the last pull: fetch: could not read from remote\n" +
		"serve: pulling origin/main works again\n" +
		"serve: moves not pushed yet conflict with origin/main; they are kept at refs/sprintdown/unpushed/1-abc\n"
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}

// useTempCache points the user's cache folder, which holds the token, at a
// temp dir.
func useTempCache(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("LOCALAPPDATA", dir)
}

func TestTokenPrintsTheSavedToken(t *testing.T) {
	useTempCache(t)
	tok := strings.Repeat("A", 43)
	path, err := server.TokenFile()
	if err != nil {
		t.Fatal(err)
	}
	if err := (&server.Server{Token: tok}).KeepToken(path, true); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := runArgs("token"); code != 0 || out != tok+"\n" || errOut != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestTokenWithNoneSaved(t *testing.T) {
	useTempCache(t)
	code, out, errOut := runArgs("token")
	if code != 1 || out != "" || !strings.Contains(errOut, "sprintdown serve") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestTokenTakesNoArguments(t *testing.T) {
	useTempCache(t)
	if code, out, _ := runArgs("token", "extra"); code != 2 || out != "" {
		t.Errorf("extra argument: exit %d, stdout %q", code, out)
	}
	if code, out, _ := runArgs("token", "--repo", "x"); code != 2 || out != "" {
		t.Errorf("--repo: exit %d, stdout %q", code, out)
	}
	if code, out, errOut := runArgs("token", "-h"); code != 0 || out != "" || !strings.Contains(errOut, "Usage: sprintdown token") {
		t.Errorf("-h: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestNewTokenIsAServeFlagOnly(t *testing.T) {
	if code, _, errOut := runArgs("serve", "-h"); code != 0 || !strings.Contains(errOut, "-new-token") {
		t.Errorf("serve -h: exit %d, stderr %q; want --new-token listed", code, errOut)
	}
	if code, _, errOut := runArgs("check", "--new-token"); code != 2 || !strings.Contains(errOut, "new-token") {
		t.Errorf("check --new-token: exit %d, stderr %q; want it rejected", code, errOut)
	}
}
