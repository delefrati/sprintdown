package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sprintdown/internal/testrepo"
	"sprintdown/internal/worktree"
)

// quickPs makes ps wait less for a serve that never answers.
func quickPs(t *testing.T) {
	old := psWait
	psWait = 300 * time.Millisecond
	t.Cleanup(func() { psWait = old })
}

// psJSON runs ps --json and parses what it prints.
func psJSON(t *testing.T) []psServe {
	t.Helper()
	code, out, errOut := runArgs("ps", "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("--json: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	var serves []psServe
	if err := json.Unmarshal([]byte(out), &serves); err != nil {
		t.Fatalf("--json: %v: %q", err, out)
	}
	return serves
}

func TestPsListsEveryServe(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	a, _ := project(t)
	b, _ := project(t)
	pa := startServe(t, a.Dir, cache)
	pb := startServe(t, b.Dir, cache)

	code, out, errOut := runArgs("ps")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	for _, x := range []struct {
		repo string
		p    *serveProc
	}{{a.Dir, pa}, {b.Dir, pb}} {
		want := fmt.Sprintf("%s, branch main, port %d, PID %d, started ", x.repo, x.p.port, x.p.cmd.Process.Pid)
		url := fmt.Sprintf("http://127.0.0.1:%d/?token=%s", x.p.port, x.p.token)
		if !strings.Contains(out, want) || !strings.Contains(out, url) {
			t.Errorf("stdout %q, want %q and %q", out, want, url)
		}
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[2], "A serve that holds no lock") {
		t.Errorf("want a line for each and the note last: %q", out)
	}
	if strings.Contains(out, "not answering") {
		t.Errorf("both answer: %q", out)
	}

	listCode, listOut, listErr := runArgs("list")
	if listCode != code || listOut != out || listErr != errOut {
		t.Errorf("list: exit %d, stdout %q, stderr %q; ps gave exit %d, stdout %q", listCode, listOut, listErr, code, out)
	}

	serves := psJSON(t)
	if len(serves) != 2 {
		t.Fatalf("--json: %+v", serves)
	}
	for _, s := range serves {
		p := map[string]*serveProc{a.Dir: pa, b.Dir: pb}[s.Repo]
		if p == nil || s.Branch != "main" || s.Port != p.port || s.PID != p.cmd.Process.Pid || !s.Answers ||
			s.URL != fmt.Sprintf("http://127.0.0.1:%d/?token=%s", p.port, p.token) || time.Since(s.Started) > time.Minute {
			t.Errorf("--json: %+v", s)
		}
	}
	wantRunning(t, pa)
	wantRunning(t, pb)
}

func TestPsMarksAServeThatDoesNotAnswer(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	quickPs(t)
	r, _ := project(t)
	p := startHung(t, cache, "silent", r.Dir, r.Dir)

	code, out, errOut := runArgs("ps")
	want := fmt.Sprintf("%s, branch main, port %d, PID %d", r.Dir, p.port, p.cmd.Process.Pid)
	hint := "not answering. sprintdown stop --force --repo " + r.Dir + " kills it"
	if code != 0 || errOut != "" || !strings.Contains(out, want) || !strings.Contains(out, hint) {
		t.Errorf("exit %d, stdout %q, stderr %q; want %q and %q", code, out, errOut, want, hint)
	}
	// The hung one saved no token, so there's no URL, and the line says why.
	if strings.Contains(out, "token=") || !strings.Contains(out, "no URL, as no usable token") {
		t.Errorf("no saved token: %q", out)
	}
	if s := psJSON(t); len(s) != 1 || s[0].Answers || s[0].URL != "" {
		t.Errorf("--json: %+v", s)
	}
	wantRunning(t, p)
}

// A lock from an older serve has no PID in it, or not even a repo.
func TestPsListsALockFromAnOlderServe(t *testing.T) {
	testrepo.IsolateGit(t)
	cache := useTempCache(t)
	quickPs(t)
	r, _ := project(t)
	p := startHung(t, cache, "stays", r.Dir, r.Dir)
	locks, err := worktree.CacheDir()
	if err != nil {
		t.Fatal(err)
	}

	if err := rewriteLock(locks, fmt.Sprintf("%d\n%s\n", p.port, r.Dir)); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runArgs("ps")
	if want := fmt.Sprintf("%s, branch main, port %d, PID unknown, started ", r.Dir, p.port); code != 0 || errOut != "" || !strings.Contains(out, want) {
		t.Errorf("no PID: exit %d, stdout %q, stderr %q; want %q", code, out, errOut, want)
	}

	if err := rewriteLock(locks, fmt.Sprintf("%d\n", p.port)); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = runArgs("ps")
	if want := fmt.Sprintf("unknown repo, branch main, port %d, PID unknown, started ", p.port); code != 0 || errOut != "" || !strings.Contains(out, want) {
		t.Errorf("no repo: exit %d, stdout %q, stderr %q; want %q", code, out, errOut, want)
	}
	if s := psJSON(t); len(s) != 1 || s[0].Repo != "" || s[0].PID != 0 || s[0].Port != p.port || !s[0].Answers {
		t.Errorf("--json: %+v", s)
	}
	wantRunning(t, p)
}

func TestPsWithNothingRunning(t *testing.T) {
	useTempCache(t)
	code, out, errOut := runArgs("ps")
	if code != 0 || errOut != "" || out != "No serve is running.\n"+noLockNote+"\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	code, out, errOut = runArgs("ps", "--json")
	if code != 0 || errOut != "" || out != "[]\n" {
		t.Errorf("--json: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestPsWhenTheCacheFolderCantBeRead(t *testing.T) {
	dir := useTempCache(t)
	cache, err := worktree.CacheDir()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cache, dir) {
		t.Skipf("the cache folder %s isn't in %s", cache, dir)
	}
	if err := os.MkdirAll(filepath.Dir(cache), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cache, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"ps"}, {"ps", "--json"}} {
		if code, out, errOut := runArgs(args...); code != 1 || out != "" || !strings.Contains(errOut, "can't read the cache folder") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

func TestPsTakesNoSettingsFlags(t *testing.T) {
	for _, name := range []string{"ps", "list"} {
		if code, out, errOut := runArgs(name, "--json", "--repo", t.TempDir(), "--port", "1"); code != 2 || out != "" || !strings.Contains(errOut, "takes no --port, --repo") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, out, errOut)
		}
		if code, _, _ := runArgs(name, "extra"); code != 2 {
			t.Errorf("%s with an argument: exit %d", name, code)
		}
	}
}

func TestPsHelp(t *testing.T) {
	_, usage, _ := runArgs("help")
	if !strings.Contains(usage, "\n  ps, list  list every serve") {
		t.Errorf("usage: %q", usage)
	}
	code, ps, _ := runArgs("help", "ps")
	if code != 0 || !strings.Contains(ps, "Usage: sprintdown ps") || !strings.Contains(ps, "-json") || strings.Contains(ps, "-repo") {
		t.Errorf("help ps: exit %d, %q", code, ps)
	}
	if code, list, _ := runArgs("help", "list"); code != 0 || list != ps {
		t.Errorf("help list: exit %d, %q; want help ps's %q", code, list, ps)
	}
}
