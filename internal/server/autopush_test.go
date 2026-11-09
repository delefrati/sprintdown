package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"sprintdown/internal/testrepo"
	"sprintdown/internal/worktree"
)

// setAutoPush posts the switch.
func setAutoPush(t *testing.T, e *moveEnv, on bool) {
	t.Helper()
	res, data := doBody(t, "POST", e.ts.URL+"/api/auto-push", strings.NewReader(`{"on":`+strconv.FormatBool(on)+`}`))
	if res.StatusCode != 200 {
		t.Fatalf("status %d: %s", res.StatusCode, data)
	}
}

func remoteHead(t *testing.T, e *moveEnv) string {
	t.Helper()
	return testrepo.Git(t, e.bare, "rev-parse", "main")
}

func TestAutoPushIsOffUntilTurnedOn(t *testing.T) {
	e := setupMove(t, nil)
	remote := remoteHead(t, e)
	commitInClone(t, e)
	e.s.AutoPush()
	if got := remoteHead(t, e); got != remote {
		t.Errorf("the remote moved to %s", got)
	}
	if l := board(t, e.ts).Local; l.AutoPush || l.AutoPushWhy != "" {
		t.Errorf("local %+v", l)
	}
}

func TestTurningAutoPushOnPushesAtOnce(t *testing.T) {
	e := setupMove(t, nil)
	commitInClone(t, e)
	setAutoPush(t, e, true)
	wantLevelWithRemote(t, e)
	if l := board(t, e.ts).Local; !l.AutoPush || l.AutoPushWhy != "" || l.SyncOut != 0 {
		t.Errorf("local %+v", l)
	}
}

func TestAutoPushSendsACommitMadeInTheClone(t *testing.T) {
	e := setupMove(t, nil)
	setAutoPush(t, e, true)
	commitInClone(t, e)
	e.s.AutoPush()
	wantLevelWithRemote(t, e)
	if got := e.remote(t, "tickets/SPD-1.md"); !strings.Contains(got, "status: done") {
		t.Errorf("the remote's SPD-1:\n%s", got)
	}
}

func TestTurningAutoPushOffLeavesTheCommits(t *testing.T) {
	e := setupMove(t, nil)
	setAutoPush(t, e, true)
	setAutoPush(t, e, false)
	remote := remoteHead(t, e)
	commitInClone(t, e)
	e.s.AutoPush()
	if got := remoteHead(t, e); got != remote {
		t.Errorf("the remote moved to %s", got)
	}
}

// Uncommitted edits don't stop it, and stay as they are.
func TestAutoPushKeepsUncommittedEdits(t *testing.T) {
	e := setupMove(t, nil)
	setAutoPush(t, e, true)
	commitInClone(t, e)
	touch(t, e.user, "tickets/SPD-2.md", "edited, not committed\n")
	e.user.WriteFile("tickets/notes.txt", "new, not tracked\n")
	status := e.user.Git("status", "--porcelain")
	e.s.AutoPush()
	wantLevelWithRemote(t, e)
	if got := e.user.Git("status", "--porcelain"); got != status {
		t.Errorf("status %q, was %q", got, status)
	}
	if got := e.clone(t, "tickets/SPD-2.md"); got != "edited, not committed\n" {
		t.Errorf("the edit: %q", got)
	}
}

func TestAutoPushLeavesEverythingWhenItCant(t *testing.T) {
	for _, tc := range []struct {
		name string
		make func(t *testing.T, e *moveEnv)
		why  string
	}{
		{"another branch", func(t *testing.T, e *moveEnv) {
			e.user.Git("checkout", "-q", "-b", "spike")
			commitInClone(t, e)
		}, "your clone is on spike, not main"},
		{"a detached HEAD", func(t *testing.T, e *moveEnv) {
			e.user.Git("checkout", "-q", "--detach")
			commitInClone(t, e)
		}, "your clone's HEAD is detached, not on main"},
		{"a merge in progress", func(t *testing.T, e *moveEnv) {
			e.user.Git("checkout", "-q", "-b", "topic")
			commitInClone(t, e)
			e.user.Git("checkout", "-q", "main")
			e.user.Ticket(ticket("SPD-2", "review", "1"))
			e.user.Git("commit", "-qam", "SPD-2: on main")
			e.user.Git("merge", "-q", "--no-ff", "--no-commit", "topic")
		}, "a merge is in progress in your clone"},
		{"a rebase in progress", func(t *testing.T, e *moveEnv) {
			commitInClone(t, e)
			if _, err := worktree.Git(e.user.Dir, "rebase", "-q", "--exec", "false", "HEAD~1"); err == nil {
				t.Fatal("the rebase didn't stop")
			}
		}, "a rebase is in progress in your clone"},
		{"a commit outside the tickets dir", func(t *testing.T, e *moveEnv) {
			e.user.WriteFile("README.md", "code\n")
			e.user.Git("add", "README.md")
			e.user.Git("commit", "-qm", "not a ticket")
		}, "also changes README.md, outside tickets"},
		{"also behind the remote", func(t *testing.T, e *moveEnv) {
			commitInClone(t, e)
			behind(t, e)
		}, "your clone is also behind origin/main"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := setupMove(t, nil)
			tc.make(t, e)
			before, remote := cloneState(t, e), remoteHead(t, e)

			setAutoPush(t, e, true) // tries at once
			if l := board(t, e.ts).Local; !l.AutoPush || !strings.Contains(l.AutoPushWhy, tc.why) {
				t.Errorf("after turning it on: local %+v, want why %q", l, tc.why)
			}
			e.s.AutoPush() // and from the loop
			if l := board(t, e.ts).Local; !l.AutoPush || !strings.Contains(l.AutoPushWhy, tc.why) {
				t.Errorf("after the loop: local %+v, want why %q", l, tc.why)
			}
			if got := cloneState(t, e); got != before {
				t.Errorf("the clone changed:\n%s\nfrom\n%s", got, before)
			}
			if got := remoteHead(t, e); got != remote {
				t.Errorf("the remote moved to %s", got)
			}
		})
	}
}

func TestAutoPushSaysNothingWhenThereIsNothingToPush(t *testing.T) {
	e := setupMove(t, nil)
	setAutoPush(t, e, true)
	e.s.AutoPush()
	if l := board(t, e.ts).Local; !l.AutoPush || l.AutoPushWhy != "" {
		t.Errorf("local %+v", l)
	}
}

// rejectPushes has the remote refuse every push, counting them in the returned file.
func rejectPushes(t *testing.T, e *moveEnv) (hook, count string) {
	t.Helper()
	count = filepath.Join(t.TempDir(), "count")
	hook = filepath.Join(e.bare, "hooks", "pre-receive")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, fmt.Appendf(nil, "#!/bin/sh\necho x >>%q\nexit 1\n", count), 0o755); err != nil {
		t.Fatal(err)
	}
	return hook, count
}

func pushes(t *testing.T, count string) int {
	t.Helper()
	data, err := os.ReadFile(count)
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatal(err)
	}
	return strings.Count(string(data), "x")
}

func TestARejectedAutoPushIsReportedAndWaitsForTheCloneToChange(t *testing.T) {
	e := setupMove(t, nil)
	hook, count := rejectPushes(t, e)
	head := commitInClone(t, e)
	remote := remoteHead(t, e)

	setAutoPush(t, e, true)
	why := board(t, e.ts).Local.AutoPushWhy
	if !strings.HasPrefix(why, "can't push:") {
		t.Fatalf("why %q", why)
	}
	if got := pushes(t, count); got != 1 {
		t.Fatalf("%d pushes, want 1", got)
	}

	etag := etagNow(t, e)
	for range 3 {
		e.s.AutoPush()
	}
	if got := pushes(t, count); got != 1 {
		t.Errorf("%d pushes with nothing changed, want 1", got)
	}
	if got := etagNow(t, e); got != etag {
		t.Errorf("the board changed with nothing changed in the clone: %s, then %s", etag, got)
	}
	if got := e.user.Git("rev-parse", "HEAD"); got != head {
		t.Errorf("the clone moved to %s", got)
	}
	if got := remoteHead(t, e); got != remote {
		t.Errorf("the remote moved to %s", got)
	}

	// An edit isn't a change a push cares about.
	touch(t, e.user, "tickets/SPD-2.md", "edited, not committed\n")
	e.s.AutoPush()
	if got := pushes(t, count); got != 1 {
		t.Errorf("%d pushes after an edit, want 1", got)
	}

	// A new commit is.
	e.user.Git("checkout", "--", "tickets/SPD-2.md")
	e.user.Ticket(ticket("SPD-1", "review", "1"))
	e.user.Git("commit", "-qam", "SPD-1: status done → review")
	e.s.AutoPush()
	if got := pushes(t, count); got != 2 {
		t.Errorf("%d pushes after a new commit, want 2", got)
	}

	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	e.user.Ticket(ticket("SPD-1", "done", "1"))
	e.user.Git("commit", "-qam", "SPD-1: status review → done")
	e.s.AutoPush()
	wantLevelWithRemote(t, e)
	if got := board(t, e.ts).Local.AutoPushWhy; got != "" {
		t.Errorf("why %q after it pushed", got)
	}
}

func TestARejectedAutoPushTriesAgainAfterAWhile(t *testing.T) {
	e := setupMove(t, nil)
	_, count := rejectPushes(t, e)
	commitInClone(t, e)
	setAutoPush(t, e, true)
	e.s.moveMu.Lock()
	e.s.autoPushRefused.at = time.Now().Add(-autoPushRetry - time.Second)
	e.s.moveMu.Unlock()
	e.s.AutoPush()
	if got := pushes(t, count); got != 2 {
		t.Errorf("%d pushes, want 2", got)
	}
}

func TestTurningAutoPushOnTriesAgain(t *testing.T) {
	e := setupMove(t, nil)
	_, count := rejectPushes(t, e)
	commitInClone(t, e)
	setAutoPush(t, e, true)
	setAutoPush(t, e, false)
	setAutoPush(t, e, true)
	if got := pushes(t, count); got != 2 {
		t.Errorf("%d pushes, want 2", got)
	}
}

func TestAutoPushChangesTheBoardsETag(t *testing.T) {
	e := setupMove(t, nil)
	off := etagNow(t, e)
	setAutoPush(t, e, true)
	on := etagNow(t, e)
	if on == off {
		t.Error("turning it on didn't change the ETag")
	}
	e.user.Git("checkout", "-q", "-b", "spike")
	e.s.AutoPush()
	if got := etagNow(t, e); got == on {
		t.Error("a reason didn't change the ETag")
	}
}

func TestAutoPushSurvivesARestart(t *testing.T) {
	e := setupMove(t, nil)
	wt := e.s.Worktree()
	cache := filepath.Dir(filepath.Dir(wt.Dir))
	restart := func(env map[string]string) *moveEnv {
		t.Helper()
		e.s.ReleaseWorktree()
		s, ts := startEnv(t, getenvWith(e.user.Dir, env), "2026-11-10")
		if err := s.OpenWorktree(cache); err != nil {
			t.Fatal(err)
		}
		return &moveEnv{user: e.user, bare: e.bare, s: s, ts: ts}
	}
	setAutoPush(t, e, true)
	e = restart(nil)
	if l := board(t, e.ts).Local; !l.AutoPush {
		t.Fatalf("after a restart, local %+v", l)
	}
	commitInClone(t, e)
	e.s.AutoPush()
	wantLevelWithRemote(t, e)

	// A board started with no_push leaves the switch alone, and doesn't push.
	e = restart(map[string]string{"SPRINTDOWN_NO_PUSH": "true"})
	remote := remoteHead(t, e)
	e.user.Ticket(ticket("SPD-1", "review", "1"))
	e.user.Git("commit", "-qam", "SPD-1: status done → review")
	e.s.AutoPush()
	if got := remoteHead(t, e); got != remote {
		t.Errorf("a no_push board pushed: %s", got)
	}
	if l := board(t, e.ts).Local; l.AutoPush || !l.NoPush {
		t.Errorf("no_push: local %+v", l)
	}

	e = restart(nil)
	if l := board(t, e.ts).Local; !l.AutoPush {
		t.Errorf("back without no_push, local %+v", l)
	}
	setAutoPush(t, e, false)
	e = restart(nil)
	if l := board(t, e.ts).Local; l.AutoPush {
		t.Errorf("turned off, after a restart, local %+v", l)
	}
}

func TestAutoPushCantBeTurnedOnWhenTheBoardDoesntPush(t *testing.T) {
	e := setupMove(t, map[string]string{"SPRINTDOWN_NO_PUSH": "true"})
	commitInClone(t, e)
	remote := remoteHead(t, e)
	res, data := doBody(t, "POST", e.ts.URL+"/api/auto-push", strings.NewReader(`{"on":true}`))
	if res.StatusCode != 409 || !strings.Contains(string(data), "doesn't push") {
		t.Errorf("status %d: %s", res.StatusCode, data)
	}
	if l := board(t, e.ts).Local; l.AutoPush || !l.NoPush {
		t.Errorf("local %+v", l)
	}
	if got := remoteHead(t, e); got != remote {
		t.Errorf("the remote moved to %s", got)
	}
	setAutoPush(t, e, false) // off is always fine
}

func TestAutoPushKeepsNothingInTheClone(t *testing.T) {
	e := setupMove(t, nil)
	before := cloneState(t, e)
	setAutoPush(t, e, true)
	if got := cloneState(t, e); got != before {
		t.Errorf("the clone changed:\n%s\nfrom\n%s", got, before)
	}
}

func TestAutoPushThatCantBeSavedChangesNothing(t *testing.T) {
	e := setupMove(t, nil)
	if err := os.Mkdir(autoPushFile(e.s.Worktree()), 0o755); err != nil {
		t.Fatal(err)
	}
	commitInClone(t, e)
	remote := remoteHead(t, e)
	res, data := doBody(t, "POST", e.ts.URL+"/api/auto-push", strings.NewReader(`{"on":true}`))
	var out moveResponse
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	if res.StatusCode != 500 || !strings.Contains(out.Error, "can't save the setting") {
		t.Errorf("status %d: %+v", res.StatusCode, out)
	}
	if l := board(t, e.ts).Local; l.AutoPush {
		t.Errorf("local %+v", l)
	}
	if got := remoteHead(t, e); got != remote {
		t.Errorf("the remote moved to %s", got)
	}
}

func TestAutoPushBadRequest(t *testing.T) {
	e := setupMove(t, nil)
	for _, body := range []string{`{}`, `{"on":"yes"}`, `not json`} {
		res, _ := doBody(t, "POST", e.ts.URL+"/api/auto-push", strings.NewReader(body))
		if res.StatusCode != 400 {
			t.Errorf("%s: status %d", body, res.StatusCode)
		}
	}
}

func TestAutoPushIsntOfferedOnAReadOnlyBoard(t *testing.T) {
	r, _ := remoteRepo(t)
	s, ts := startEnv(t, testrepo.RepoEnv(r.Dir), "2026-11-10")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	if err := s.OpenWorktree(""); err == nil {
		t.Fatal("OpenWorktree succeeded without a cache dir")
	}
	b := board(t, ts)
	if b.Local != nil || b.ReadOnly == "" {
		t.Errorf("local %+v, read_only %q", b.Local, b.ReadOnly)
	}
	res, data := doBody(t, "POST", ts.URL+"/api/auto-push", strings.NewReader(`{"on":true}`))
	if res.StatusCode != 503 || !strings.Contains(string(data), "Auto-push is off") {
		t.Errorf("status %d: %s", res.StatusCode, data)
	}
}

func TestAutoPushWithTheTicketsRepoBelowTheGitRoot(t *testing.T) {
	e := setupBelowTheGitRoot(t)
	setAutoPush(t, e, true)
	e.user.WriteFile("board/tickets/SPD-1.md", ticket("SPD-1", "done", "1").Render())
	e.user.Git("commit", "-qam", "SPD-1: status todo → done")
	e.s.AutoPush()
	wantLevelWithRemote(t, e)
}

func TestSettingsLeaveOutTheToken(t *testing.T) {
	e := setupMove(t, nil)
	res, data := get(t, e.ts.URL+"/api/settings")
	if res.StatusCode != 200 {
		t.Fatalf("status %d: %s", res.StatusCode, data)
	}
	if strings.Contains(string(data), e.s.Token) || strings.Contains(string(data), `"token"`) {
		t.Errorf("the settings have the token: %s", data)
	}
	var got settingsJSON
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if worktree.RealPath(got.Repo) != worktree.RealPath(e.user.Dir) {
		t.Errorf("repo %q, want the user's clone %q", got.Repo, e.user.Dir)
	}
	if got.Branch != "main" || got.Remote != "origin" || got.TicketsDir != "tickets" {
		t.Errorf("settings %+v", got)
	}
	if res, _ := get(t, e.ts.URL+"/api/settings", TokenHeader, ""); res.StatusCode != 401 {
		t.Errorf("with no token: status %d", res.StatusCode)
	}
}
