package server

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// wantSetAside checks that the board shows one ref, holding just the move.
func wantSetAside(t *testing.T, e *moveEnv, ref, subject string) setAsideJSON {
	t.Helper()
	got := board(t, e.ts).Local.SetAside
	if len(got) != 1 || !slices.Equal(got[0].Commits, []string{subject}) || got[0].Error != "" {
		t.Fatalf("set aside %+v, want one ref with %q", got, subject)
	}
	if ref != "" && got[0].Ref != ref {
		t.Errorf("ref %s, want %s", got[0].Ref, ref)
	}
	return got[0]
}

func TestBoardShowsCommitsSetAsideDuringAMove(t *testing.T) {
	e := setupMove(t, nil)
	e.s.beforePush = func() {
		e.s.beforePush = nil
		e.pushFromElsewhere(t, ticket("SPD-1", "review", "1"))
	}
	code, res := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"done"}`)
	if code != 409 || res.SetAside == "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	wantSetAside(t, e, res.SetAside, "SPD-1: status todo → done")
}

func TestBoardShowsCommitsSetAsideInABackgroundPull(t *testing.T) {
	e := setupMove(t, map[string]string{"SPRINTDOWN_NO_PUSH": "true"})
	if code, _ := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"done"}`); code != 200 {
		t.Fatalf("status %d", code)
	}
	before := etagNow(t, e)
	e.pushFromElsewhere(t, ticket("SPD-1", "review", "1"))
	aside, err := e.s.Pull()
	if aside == "" || err != nil {
		t.Fatalf("Pull = %q, %v", aside, err)
	}
	if etagNow(t, e) == before {
		t.Error("the ETag didn't change, so an open page wouldn't hear of it")
	}
	wantSetAside(t, e, aside, "SPD-1: status todo → done")
}

// The message comes from the refs, so a set-aside on startup shows, and so
// does any set-aside after a restart.
func TestBoardShowsCommitsSetAsideOnStartupAndAfterARestart(t *testing.T) {
	e := setupMove(t, map[string]string{"SPRINTDOWN_NO_PUSH": "true"})
	cache := filepath.Dir(filepath.Dir(e.s.Worktree().Dir))
	restart := func() {
		t.Helper()
		e.s.ReleaseWorktree()
		s, ts := startEnv(t, testrepo.RepoEnv(e.user.Dir), "2026-11-10")
		if err := s.OpenWorktree(cache); err != nil {
			t.Fatal(err)
		}
		e = &moveEnv{user: e.user, bare: e.bare, s: s, ts: ts}
	}
	if code, _ := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"done"}`); code != 200 {
		t.Fatalf("status %d", code)
	}
	e.pushFromElsewhere(t, ticket("SPD-1", "review", "1"))

	restart()
	if e.s.Worktree().Aside == "" {
		t.Fatal("nothing was set aside on startup")
	}
	first := wantSetAside(t, e, e.s.Worktree().Aside, "SPD-1: status todo → done")

	restart()
	if e.s.Worktree().Aside != "" {
		t.Fatalf("set aside %s again", e.s.Worktree().Aside)
	}
	wantSetAside(t, e, first.Ref, "SPD-1: status todo → done")
}

func TestSetAsideMessageGoesAwayWhenTheRefDoes(t *testing.T) {
	e := setupMove(t, nil)
	ref := "refs/sprintdown/unpushed/20261110T000000Z-abc1234"
	e.user.Git("update-ref", ref, "HEAD")
	if got := board(t, e.ts).Local.SetAside; len(got) != 1 {
		t.Fatalf("set aside %+v, want the ref", got)
	}
	before := etagNow(t, e)

	got := holdBoard(t, e.ts.URL, before, 5)
	e.user.Git("update-ref", "-d", ref)
	if a := <-got; a.status != 200 || a.etag == before {
		t.Errorf("held request got %+v, want the new board", a)
	}
	if got := board(t, e.ts).Local.SetAside; len(got) != 0 {
		t.Errorf("set aside %+v after deleting the ref", got)
	}
}

func TestSetAsideRefTheRemoteHasShowsNoCommits(t *testing.T) {
	e := setupMove(t, nil)
	ref := "refs/sprintdown/unpushed/20261110T000000Z-abc1234"
	e.user.Git("update-ref", ref, "origin/main")
	got := board(t, e.ts).Local.SetAside
	if len(got) != 1 || len(got[0].Commits) != 0 || got[0].Error != "" {
		t.Errorf("set aside %+v, want the ref with no commits", got)
	}
}

// What the board says to run has to work, in the user's clone.
func TestSetAsideCommandsGetTheCommitsBackAndDeleteTheRef(t *testing.T) {
	e := setupMove(t, map[string]string{"SPRINTDOWN_NO_PUSH": "true"})
	if code, _ := e.move(t, "SPD-2", `{"field":"status","from":"todo","to":"done"}`); code != 200 {
		t.Fatalf("status %d", code)
	}
	ref, err := e.s.Worktree().SetAside()
	if err != nil {
		t.Fatal(err)
	}
	a := wantSetAside(t, e, ref, "SPD-2: status todo → done")

	e.user.Git("switch", "-q", "-c", "elsewhere")
	run := func(command string) {
		t.Helper()
		cmd := exec.Command("sh", "-c", command)
		cmd.Dir = e.user.Dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", command, err, out)
		}
	}
	run(a.GetBack)
	if got := e.remote(t, "tickets/SPD-2.md"); !strings.Contains(got, "status: done") {
		t.Errorf("the remote has\n%s\nwant the move", got)
	}
	run(a.Delete)
	if got := board(t, e.ts).Local.SetAside; len(got) != 0 {
		t.Errorf("set aside %+v after running the delete command", got)
	}
}
