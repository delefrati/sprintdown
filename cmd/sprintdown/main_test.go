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

func TestHelp(t *testing.T) {
	for _, args := range [][]string{{"help"}, {"-h"}, {"--help"}, {"help", "version"}} {
		code, out, errOut := runArgs(args...)
		if code != 0 || errOut != "" || !strings.Contains(out, "Commands:") || !strings.Contains(out, "SPRINTDOWN_*") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

func TestHelpForACommandIsOnStdout(t *testing.T) {
	for _, name := range []string{"serve", "stop", "check", "import", "token"} {
		code, out, errOut := runArgs("help", name)
		if code != 0 || errOut != "" || !strings.Contains(out, "Usage: sprintdown "+name) {
			t.Errorf("help %s: exit %d, stdout %q, stderr %q", name, code, out, errOut)
		}
	}
	if code, out, errOut := runArgs("help", "nope"); code != 2 || out != "" || !strings.Contains(errOut, `unknown command "nope"`) {
		t.Errorf("help nope: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestCommandHelpSaysWhereSettingsComeFrom(t *testing.T) {
	for _, name := range []string{"serve", "stop", "check", "import"} {
		if _, _, errOut := runArgs(name, "-h"); !strings.Contains(errOut, "sprintdown.yml and from SPRINTDOWN_*") {
			t.Errorf("%s -h: stderr %q", name, errOut)
		}
	}
}

func TestCheckHelpLeavesOutServeOnlyFlags(t *testing.T) {
	_, _, serveHelp := runArgs("serve", "-h")
	_, _, checkHelp := runArgs("check", "-h")
	for _, name := range serveOnlyFlags {
		if !strings.Contains(serveHelp, "  -"+name) {
			t.Errorf("serve -h doesn't list --%s", name)
		}
		if strings.Contains(checkHelp, "  -"+name) {
			t.Errorf("check -h lists --%s", name)
		}
	}
	for _, name := range []string{"config", "repo", "tickets-dir", "sprints-file", "id-prefix", "id-pattern", "statuses", "done-statuses", "cancelled-statuses"} {
		if !strings.Contains(checkHelp, "  -"+name) {
			t.Errorf("check -h doesn't list --%s", name)
		}
	}
}

// check takes every setting, listed in its help or not, and the ones its help
// leaves out don't change what it finds.
func TestCheckTakesServeOnlyFlags(t *testing.T) {
	r := testrepo.New(t).Sprints("- number: 1\n  start: 2026-11-04\n  end: 2026-11-17\n")
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "A", Status: "todo", Sprint: "1"})
	code, out, errOut := runArgs("check", "--repo", r.Dir, "--avatar-url", "https://example.com/{owner}.png", "--branch", "other",
		"--no-push", "--people", "alice", "--port", "8801", "--pull-every", "10s", "--remote", "upstream")
	if code != 0 || out != "ok: 1 tickets, 1 sprints\n" || errOut != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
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
func useTempCache(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("LOCALAPPDATA", dir)
	return dir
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
