package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// A settings file with a handle listed twice, the second time with its name,
// among other settings and comments.
const twiceFile = "# The board.\ntickets_dir: tickets\npeople:\n  - ana   # lead\n  - bo\n  - ana: Ana Lee\nid_prefix: SPD\n"

// fixRepo is a repo in git with settings as its sprintdown.yml, committed.
func fixRepo(t *testing.T, settings string) *testrepo.Repo {
	t.Helper()
	testrepo.IsolateGit(t)
	r := testrepo.New(t).Sprints("- number: 1\n  start: 2026-11-04\n  end: 2026-11-17\n").Board(settings)
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "A", Status: "todo", Sprint: "1"})
	return r.InitGit()
}

func settingsOf(t *testing.T, r *testrepo.Repo) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.Dir, "sprintdown.yml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestCheckFixFixesThePeopleSetting(t *testing.T) {
	r := fixRepo(t, twiceFile)
	head := r.Git("rev-parse", "HEAD")
	code, out, errOut := runArgs("check", "--fix", "--repo", r.Dir)
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	path := filepath.Join(r.Dir, "sprintdown.yml")
	want := "Fixed the people setting in " + path + ":\n" +
		"@@ line 4 @@\n-  - ana   # lead\n+  - ana: Ana Lee # lead\n" +
		"@@ line 6 @@\n-  - ana: Ana Lee\n" +
		"It isn't committed: look it over, then commit and push it.\n" +
		"ok: 1 tickets, 1 sprints\n"
	if out != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", out, want)
	}
	if got := settingsOf(t, r); got != "# The board.\ntickets_dir: tickets\npeople:\n  - ana: Ana Lee # lead\n  - bo\nid_prefix: SPD\n" {
		t.Errorf("the file:\n%s", got)
	}
	// Never committed, nor staged.
	if r.Git("rev-parse", "HEAD") != head {
		t.Error("it committed")
	}
	if staged, changed := r.Git("diff", "--cached", "--name-only"), r.Git("diff", "--name-only"); staged != "" || changed != "sprintdown.yml" {
		t.Errorf("staged %q, changed %q: want the file changed, not staged", staged, changed)
	}
	// Again, there's nothing left to fix.
	code, out, _ = runArgs("check", "--fix", "--repo", r.Dir)
	if code != 0 || !strings.HasPrefix(out, "Nothing --fix can fix in the people setting of "+path+".\n") {
		t.Errorf("again: exit %d, stdout %q", code, out)
	}
}

func TestCheckFixLeavesWhatOnlyAPersonCanFix(t *testing.T) {
	file := "people:\n  - ana: Ana Lee\n  - ana: Ana Li\n"
	r := fixRepo(t, file)
	code, out, errOut := runArgs("check", "--fix", "--repo", r.Dir)
	if code != 2 {
		t.Errorf("exit %d, want 2, as the settings still don't load", code)
	}
	if !strings.Contains(out, `Left as it is: people: "ana" is listed with 2 names, on lines 2 and 3: keep the one with the right name by hand`) {
		t.Errorf("stdout %q", out)
	}
	if !strings.Contains(errOut, `people: "ana" is listed twice, on lines 2 and 3`) {
		t.Errorf("stderr %q", errOut)
	}
	if settingsOf(t, r) != file {
		t.Error("the file changed")
	}
}

// A mistake in a flag or variable isn't in the file, so --fix leaves the file,
// and check says what's wrong where it is.
func TestCheckFixLeavesAMistakeInAFlagOrVariable(t *testing.T) {
	r := fixRepo(t, "people: [ana, bo]\n")
	code, out, errOut := runArgs("check", "--fix", "--repo", r.Dir, "--people", "cy,cy")
	if code != 2 || !strings.Contains(out, "Nothing --fix can fix") || !strings.Contains(errOut, `--people: "cy" is listed twice`) {
		t.Errorf("flag: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	var stdout, stderr bytes.Buffer
	code = run([]string{"check", "--fix", "--repo", r.Dir}, &stdout, &stderr, func(k string) string {
		return map[string]string{"SPRINTDOWN_PEOPLE": "cy,cy"}[k]
	})
	if code != 2 || !strings.Contains(stderr.String(), `SPRINTDOWN_PEOPLE: "cy" is listed twice`) {
		t.Errorf("variable: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	if settingsOf(t, r) != "people: [ana, bo]\n" {
		t.Error("the file changed")
	}
}

func TestCheckFixWithNoSettingsFile(t *testing.T) {
	testrepo.IsolateGit(t)
	r := testrepo.New(t).Sprints("- number: 1\n  start: 2026-11-04\n  end: 2026-11-17\n")
	code, out, _ := runArgs("check", "--fix", "--repo", r.Dir)
	if code != 0 || !strings.HasPrefix(out, "No settings file at "+filepath.Join(r.Dir, "sprintdown.yml")+", so nothing to fix.\n") {
		t.Errorf("exit %d, stdout %q", code, out)
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "sprintdown.yml")); !os.IsNotExist(err) {
		t.Errorf("it made a settings file: %v", err)
	}
}

// Only check --fix changes the file: check alone, and serve, say what's wrong
// and how to fix it, and leave it.
func TestOnlyFixChangesTheSettingsFile(t *testing.T) {
	r := fixRepo(t, twiceFile)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	for _, args := range [][]string{{"check"}, {"serve"}} {
		code, _, errOut := runArgs(append(args, "--repo", r.Dir)...)
		if code != 2 || !strings.Contains(errOut, `people: "ana" is listed twice, on lines 4 and 6: keep one, such as "- ana: Ana Lee", or run sprintdown check --fix`) {
			t.Errorf("%s: exit %d, stderr %q", args[0], code, errOut)
		}
		if settingsOf(t, r) != twiceFile {
			t.Errorf("%s changed the file", args[0])
		}
	}
}

func TestCheckHelpSaysWhatFixDoes(t *testing.T) {
	_, _, help := runArgs("check", "-h")
	if !strings.Contains(help, "-fix") || !strings.Contains(help, "never\ncommits") {
		t.Errorf("help:\n%s", help)
	}
}
