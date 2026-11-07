package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"sprintdown/internal/testrepo"
	"sprintdown/internal/worktree"
)

// setAutoPull posts the board's switch.
func setAutoPull(t *testing.T, e *moveEnv, on bool) {
	t.Helper()
	res, data := doBody(t, "POST", e.ts.URL+"/api/auto-pull", strings.NewReader(`{"on":`+strconv.FormatBool(on)+`}`))
	if res.StatusCode != 200 {
		t.Fatalf("status %d: %s", res.StatusCode, data)
	}
}

// cloneState is the clone's HEAD, its branch, and its working tree as git sees it,
// with the contents of the files it says are changed.
func cloneState(t *testing.T, e *moveEnv) string {
	t.Helper()
	status := e.user.Git("status", "--porcelain=v1", "--branch")
	state := e.user.Git("rev-parse", "HEAD") + "\n" + status + "\n" + e.user.Git("stash", "list")
	for _, line := range strings.Split(status, "\n") {
		if strings.HasPrefix(line, "##") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(e.user.Dir, line[3:]))
		if err == nil {
			state += "\n" + line + ": " + string(data)
		}
	}
	return state
}

func wantLevelWithRemote(t *testing.T, e *moveEnv) {
	t.Helper()
	if head, remote := e.user.Git("rev-parse", "HEAD"), testrepo.Git(t, e.bare, "rev-parse", "main"); head != remote {
		t.Errorf("the clone is at %s, the remote at %s", head, remote)
	}
}

func TestAutoPullIsOffUntilTurnedOn(t *testing.T) {
	e := setupMove(t, nil)
	behind(t, e)
	before := cloneState(t, e)
	e.s.AutoPull()
	if got := cloneState(t, e); got != before {
		t.Errorf("the clone changed:\n%s\nfrom\n%s", got, before)
	}
	if l := board(t, e.ts).Local; l.AutoPull || l.AutoPullWhy != "" {
		t.Errorf("local %+v", l)
	}
}

func TestTurningAutoPullOnPullsAtOnce(t *testing.T) {
	e := setupMove(t, nil)
	behind(t, e)
	setAutoPull(t, e, true)
	if got := e.clone(t, "tickets/SPD-2.md"); !strings.Contains(got, "status: review") {
		t.Errorf("the clone's SPD-2:\n%s", got)
	}
	wantLevelWithRemote(t, e)
	if l := board(t, e.ts).Local; !l.AutoPull || l.AutoPullWhy != "" {
		t.Errorf("local %+v", l)
	}
}

func TestAutoPullBringsMovesAndPushesToTheClone(t *testing.T) {
	e := setupMove(t, nil)
	setAutoPull(t, e, true)

	if code, res := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"review"}`); code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.s.AutoPull()
	if got := e.clone(t, "tickets/SPD-1.md"); !strings.Contains(got, "status: review") {
		t.Errorf("after a move, the clone's SPD-1:\n%s", got)
	}
	wantLevelWithRemote(t, e)

	behind(t, e)
	e.s.AutoPull()
	if got := e.clone(t, "tickets/SPD-2.md"); !strings.Contains(got, "status: review") {
		t.Errorf("after a push from elsewhere, the clone's SPD-2:\n%s", got)
	}
	wantLevelWithRemote(t, e)
}

// With the switch off again, nothing reaches the clone.
func TestTurningAutoPullOffLeavesTheCloneAlone(t *testing.T) {
	e := setupMove(t, nil)
	setAutoPull(t, e, true)
	setAutoPull(t, e, false)
	behind(t, e)
	before := cloneState(t, e)
	e.s.AutoPull()
	if got := cloneState(t, e); got != before {
		t.Errorf("the clone changed:\n%s\nfrom\n%s", got, before)
	}
}

// The loop pulls only while the page is open.
func TestAutoPullOnlyWhileThePageIsOpen(t *testing.T) {
	e := setupMove(t, nil)
	setAutoPull(t, e, true)
	behind(t, e)
	head := e.user.Git("rev-parse", "HEAD")
	e.s.polled.Store(0) // the page closed

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		e.s.AutoPullWhileWatched(ctx, 10*time.Millisecond, 5*time.Second)
	}()
	defer func() {
		cancel()
		wg.Wait()
	}()

	time.Sleep(100 * time.Millisecond)
	if got := e.user.Git("rev-parse", "HEAD"); got != head {
		t.Fatalf("it pulled with no page open, to %s", got)
	}
	board(t, e.ts) // the page opens
	deadline := time.Now().Add(5 * time.Second)
	for e.user.Git("rev-parse", "HEAD") == head {
		if time.Now().After(deadline) {
			t.Fatal("it never pulled with the page open")
		}
		time.Sleep(10 * time.Millisecond)
	}
	wantLevelWithRemote(t, e)
}

// Whatever's in the way, the clone stays exactly as it was, and the board says
// why.
func TestAutoPullLeavesTheCloneWhenItCant(t *testing.T) {
	for _, tc := range []struct {
		name string
		make func(t *testing.T, e *moveEnv)
		why  string
	}{
		{"another branch", func(t *testing.T, e *moveEnv) {
			e.user.Git("checkout", "-q", "-b", "spike")
		}, "your clone is on spike, not main"},
		{"a detached HEAD", func(t *testing.T, e *moveEnv) {
			e.user.Git("checkout", "-q", "--detach")
		}, "your clone's HEAD is detached, not on main"},
		{"a merge in progress", func(t *testing.T, e *moveEnv) {
			e.user.Git("checkout", "-q", "-b", "topic")
			commitInClone(t, e)
			e.user.Git("checkout", "-q", "main")
			e.user.Git("merge", "-q", "--no-ff", "--no-commit", "topic")
		}, "a merge is in progress in your clone"},
		{"a rebase in progress", func(t *testing.T, e *moveEnv) {
			commitInClone(t, e)
			// It stops at the exec that fails, with the rebase still going.
			if _, err := worktree.Git(e.user.Dir, "rebase", "-q", "--exec", "false", "HEAD~1"); err == nil {
				t.Fatal("the rebase didn't stop")
			}
		}, "a rebase is in progress in your clone"},
		{"commits not pushed yet", func(t *testing.T, e *moveEnv) {
			commitInClone(t, e)
		}, "your clone has commits not pushed yet"},
		{"uncommitted edits to a file the pull changes", func(t *testing.T, e *moveEnv) {
			touch(t, e.user, "tickets/SPD-2.md", "edited, not committed\n")
		}, "your uncommitted edits to tickets/SPD-2.md would be overwritten"},
		{"a staged edit to a file the pull changes", func(t *testing.T, e *moveEnv) {
			touch(t, e.user, "tickets/SPD-2.md", "edited, staged\n")
			e.user.Git("add", "tickets/SPD-2.md")
		}, "your uncommitted edits to tickets/SPD-2.md would be overwritten"},
		{"a new file where the pull adds one", func(t *testing.T, e *moveEnv) {
			e.pushFromElsewhere(t, ticket("SPD-3", "todo", "1"))
			touch(t, e.user, "tickets/SPD-3.md", "new, not tracked\n")
		}, "your uncommitted edits to tickets/SPD-3.md would be overwritten"},
		{"another git command's lock", func(t *testing.T, e *moveEnv) {
			e.user.WriteFile(".git/index.lock", "")
		}, "can't pull into your clone"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := setupMove(t, nil)
			e.user.Git("config", "merge.autoStash", "true") // must not count
			tc.make(t, e)
			behind(t, e)
			before := cloneState(t, e)

			setAutoPull(t, e, true) // tries at once
			if l := board(t, e.ts).Local; !l.AutoPull || !strings.Contains(l.AutoPullWhy, tc.why) {
				t.Errorf("after turning it on: local %+v, want why %q", l, tc.why)
			}
			e.s.AutoPull() // and from the loop
			if l := board(t, e.ts).Local; !l.AutoPull || !strings.Contains(l.AutoPullWhy, tc.why) {
				t.Errorf("after the loop: local %+v, want why %q", l, tc.why)
			}
			if got := cloneState(t, e); got != before {
				t.Errorf("the clone changed:\n%s\nfrom\n%s", got, before)
			}
		})
	}
}

// Edits to files the pull doesn't change stay as they are, and don't stop it.
func TestAutoPullKeepsEditsThatArentInTheWay(t *testing.T) {
	e := setupMove(t, nil)
	const edit = "edited, not committed\n"
	touch(t, e.user, "tickets/SPD-1.md", edit)
	e.user.WriteFile("notes.txt", "not tracked\n")
	behind(t, e) // changes SPD-2
	setAutoPull(t, e, true)
	wantLevelWithRemote(t, e)
	if got := e.clone(t, "tickets/SPD-1.md"); got != edit {
		t.Errorf("the edit changed: %q", got)
	}
	if got := e.clone(t, "notes.txt"); got != "not tracked\n" {
		t.Errorf("the new file changed: %q", got)
	}
	if got := e.user.Git("stash", "list"); got != "" {
		t.Errorf("it stashed: %s", got)
	}
	if l := board(t, e.ts).Local; l.AutoPullWhy != "" {
		t.Errorf("local %+v", l)
	}
}

// A clone that's only ahead has nothing to pull, so there's nothing to say.
func TestAutoPullSaysNothingWhenThereIsNothingToPull(t *testing.T) {
	e := setupMove(t, nil)
	commitInClone(t, e)
	setAutoPull(t, e, true)
	if l := board(t, e.ts).Local; l.AutoPullWhy != "" {
		t.Errorf("local %+v", l)
	}
}

// A refused pull isn't tried again, so the message stays, until the clone changes,
// even in a file that isn't a ticket. It then pulls by itself, and the message goes.
func TestARefusedAutoPullWaitsForTheCloneToChange(t *testing.T) {
	for _, rel := range []string{"tickets/SPD-2.md", "README.md"} {
		t.Run(rel, func(t *testing.T) {
			e := setupMove(t, nil)
			e.user.WriteFile("README.md", "first\n")
			e.user.Git("add", "README.md")
			e.user.Git("commit", "-qm", "readme")
			e.user.Git("push", "-q", "origin", "HEAD:main")
			if _, err := e.s.Pull(); err != nil {
				t.Fatal(err)
			}
			if rel == "README.md" {
				testrepo.PushFrom(t, e.bare, rel, "second\n", "elsewhere: readme")
				if _, err := e.s.Pull(); err != nil {
					t.Fatal(err)
				}
			} else {
				behind(t, e)
			}
			touch(t, e.user, rel, "edited, not committed\n")
			setAutoPull(t, e, true)
			why := board(t, e.ts).Local.AutoPullWhy
			if !strings.Contains(why, "your uncommitted edits to "+rel) {
				t.Fatalf("why %q", why)
			}

			// A try would put back git's message, in place of this one.
			e.s.moveMu.Lock()
			e.s.autoPullRefused.why = "not tried again"
			e.s.moveMu.Unlock()
			e.s.AutoPull()
			if got := board(t, e.ts).Local.AutoPullWhy; got != "not tried again" {
				t.Errorf("why %q: it tried again with nothing changed", got)
			}
			etag := etagNow(t, e)
			e.s.AutoPull()
			if got := etagNow(t, e); got != etag {
				t.Errorf("the board changed with nothing changed in the clone: %s, then %s", etag, got)
			}

			e.user.Git("checkout", "--", rel)
			e.s.AutoPull()
			wantLevelWithRemote(t, e)
			if got := board(t, e.ts).Local.AutoPullWhy; got != "" {
				t.Errorf("why %q after it pulled", got)
			}
		})
	}
}

// A failure git status can't show, such as a lock that's gone again, doesn't last
// for good: it's tried again after a while, with nothing else changed.
func TestARefusedAutoPullTriesAgainAfterAWhile(t *testing.T) {
	e := setupMove(t, nil)
	behind(t, e)
	lock := filepath.Join(e.user.Dir, ".git", "index.lock")
	e.user.WriteFile(".git/index.lock", "")
	setAutoPull(t, e, true)
	if why := board(t, e.ts).Local.AutoPullWhy; !strings.Contains(why, "can't pull into your clone") {
		t.Fatalf("why %q", why)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	e.s.AutoPull()
	if why := board(t, e.ts).Local.AutoPullWhy; !strings.Contains(why, "can't pull into your clone") {
		t.Errorf("why %q: it tried again too soon", why)
	}
	e.s.moveMu.Lock()
	e.s.autoPullRefused.at = time.Now().Add(-autoPullRetry)
	e.s.moveMu.Unlock()
	e.s.AutoPull()
	wantLevelWithRemote(t, e)
	if why := board(t, e.ts).Local.AutoPullWhy; why != "" {
		t.Errorf("why %q after it pulled", why)
	}
}

// Going elsewhere and coming back counts as a change, so it tries again.
func TestARefusedAutoPullTriesAgainAfterItWasElsewhere(t *testing.T) {
	const inTheWay = "your uncommitted edits to tickets/SPD-2.md would be overwritten"
	e := setupMove(t, nil)
	behind(t, e)
	touch(t, e.user, "tickets/SPD-2.md", "edited, not committed\n")
	setAutoPull(t, e, true)
	if why := board(t, e.ts).Local.AutoPullWhy; why != inTheWay {
		t.Fatalf("why %q", why)
	}
	e.user.Git("checkout", "-q", "-b", "spike")
	e.s.AutoPull()
	if why := board(t, e.ts).Local.AutoPullWhy; !strings.Contains(why, "on spike") {
		t.Errorf("on the other branch, why %q", why)
	}
	e.user.Git("checkout", "-q", "main")
	e.s.AutoPull()
	if why := board(t, e.ts).Local.AutoPullWhy; why != inTheWay {
		t.Errorf("back again, why %q", why)
	}
}

// Turning it off forgets why, and turning it on tries again, even with nothing
// changed.
func TestTurningAutoPullOnTriesAgain(t *testing.T) {
	e := setupMove(t, nil)
	behind(t, e)
	touch(t, e.user, "tickets/SPD-2.md", "edited, not committed\n")
	setAutoPull(t, e, true)
	setAutoPull(t, e, false)
	if l := board(t, e.ts).Local; l.AutoPull || l.AutoPullWhy != "" {
		t.Errorf("off: local %+v", l)
	}
	e.s.moveMu.Lock()
	e.s.autoPullRefused.why = "not tried again"
	e.s.moveMu.Unlock()
	setAutoPull(t, e, true)
	if why := board(t, e.ts).Local.AutoPullWhy; !strings.Contains(why, "your uncommitted edits") {
		t.Errorf("why %q", why)
	}
}

// The switch is the server's, so every tab sees it: each one holds its request
// for the board until the ETag changes.
func TestAutoPullChangesTheBoardsETag(t *testing.T) {
	e := setupMove(t, nil)
	off := etagNow(t, e)
	setAutoPull(t, e, true)
	on := etagNow(t, e)
	if on == off {
		t.Error("turning it on didn't change the ETag")
	}
	e.user.Git("checkout", "-q", "--detach")
	e.s.AutoPull()
	if why := etagNow(t, e); why == on {
		t.Error("a new reason didn't change the ETag")
	}
}

func TestAutoPullSurvivesARestart(t *testing.T) {
	e := setupMove(t, nil)
	wt := e.s.Worktree()
	cache := filepath.Dir(filepath.Dir(wt.Dir))
	restart := func() *moveEnv {
		t.Helper()
		e.s.ReleaseWorktree()
		s, ts := startEnv(t, testrepo.RepoEnv(e.user.Dir), "2026-11-10")
		if err := s.OpenWorktree(cache); err != nil {
			t.Fatal(err)
		}
		return &moveEnv{user: e.user, bare: e.bare, s: s, ts: ts}
	}
	setAutoPull(t, e, true)
	e = restart()
	if l := board(t, e.ts).Local; !l.AutoPull {
		t.Fatalf("after a restart, local %+v", l)
	}
	// It goes on pulling.
	behind(t, e)
	e.s.AutoPull()
	wantLevelWithRemote(t, e)

	setAutoPull(t, e, false)
	e = restart()
	if l := board(t, e.ts).Local; l.AutoPull {
		t.Errorf("turned off, after a restart, local %+v", l)
	}
	setAutoPull(t, e, false) // off when it's off is fine
}

// The setting is kept outside the repo, so no file in the clone says it's on.
func TestAutoPullKeepsNothingInTheClone(t *testing.T) {
	e := setupMove(t, nil)
	before := cloneState(t, e)
	setAutoPull(t, e, true)
	if got := cloneState(t, e); got != before {
		t.Errorf("the clone changed:\n%s\nfrom\n%s", got, before)
	}
}

// When the setting can't be saved, the switch doesn't change.
func TestAutoPullThatCantBeSavedChangesNothing(t *testing.T) {
	e := setupMove(t, nil)
	// A folder where the file goes can't be written.
	if err := os.Mkdir(autoPullFile(e.s.Worktree()), 0o755); err != nil {
		t.Fatal(err)
	}
	behind(t, e)
	head := e.user.Git("rev-parse", "HEAD")
	res, data := doBody(t, "POST", e.ts.URL+"/api/auto-pull", strings.NewReader(`{"on":true}`))
	var out moveResponse
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	if res.StatusCode != 500 || !strings.Contains(out.Error, "can't save the setting") {
		t.Errorf("status %d: %+v", res.StatusCode, out)
	}
	if l := board(t, e.ts).Local; l.AutoPull {
		t.Errorf("local %+v", l)
	}
	if got := e.user.Git("rev-parse", "HEAD"); got != head {
		t.Errorf("the clone moved to %s", got)
	}
}

func TestAutoPullBadRequest(t *testing.T) {
	e := setupMove(t, nil)
	for _, body := range []string{`{}`, `{"on":"yes"}`, `not json`} {
		res, _ := doBody(t, "POST", e.ts.URL+"/api/auto-pull", strings.NewReader(body))
		if res.StatusCode != 400 {
			t.Errorf("%s: status %d", body, res.StatusCode)
		}
	}
}

// A read-only board offers no switch, and refuses it.
func TestAutoPullIsntOfferedOnAReadOnlyBoard(t *testing.T) {
	r, _ := remoteRepo(t)
	s, ts := startEnv(t, testrepo.RepoEnv(r.Dir), "2026-11-10")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	if err := s.OpenWorktree(""); err == nil {
		t.Fatal("OpenWorktree succeeded without a cache dir")
	}
	if b := board(t, ts); b.Local != nil {
		t.Errorf("local %+v", b.Local)
	}
	res, data := doBody(t, "POST", ts.URL+"/api/auto-pull", strings.NewReader(`{"on":true}`))
	if res.StatusCode != 503 || !strings.Contains(string(data), "Auto-pull is off") {
		t.Errorf("status %d: %s", res.StatusCode, data)
	}
}

func TestAutoPullWithTheTicketsRepoBelowTheGitRoot(t *testing.T) {
	e := setupBelowTheGitRoot(t)
	testrepo.PushFrom(t, e.bare, "README.md", "from elsewhere\n", "elsewhere: readme")
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	setAutoPull(t, e, true)
	wantLevelWithRemote(t, e)
	if got := e.clone(t, "README.md"); got != "from elsewhere\n" {
		t.Errorf("README.md: %q", got)
	}

	// The files in its way are named from the tickets repo, as the rest are.
	testrepo.PushFrom(t, e.bare, "README.md", "again\n", "elsewhere: readme")
	testrepo.PushFrom(t, e.bare, "board/tickets/SPD-1.md", ticket("SPD-1", "review", "1").Render(), "elsewhere: SPD-1")
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	touch(t, e.user, "README.md", "edited\n")
	touch(t, e.user, "board/tickets/SPD-1.md", "edited\n")
	e.s.AutoPull()
	if why := board(t, e.ts).Local.AutoPullWhy; !strings.Contains(why, "../README.md, tickets/SPD-1.md would be overwritten") {
		t.Errorf("why %q", why)
	}
}
