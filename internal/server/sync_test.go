package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
	"sprintdown/internal/worktree"
)

// syncClone posts the Sync button's request.
func (e *moveEnv) syncClone(t *testing.T, commit string) (int, moveResponse) {
	t.Helper()
	res, data := doBody(t, "POST", e.ts.URL+"/api/sync", strings.NewReader(`{"commit":"`+commit+`"}`))
	var out moveResponse
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return res.StatusCode, out
}

// commitInClone commits SPD-1 done in the user's clone, not pushed.
func commitInClone(t *testing.T, e *moveEnv) string {
	t.Helper()
	e.user.Ticket(ticket("SPD-1", "done", "1"))
	e.user.Git("commit", "-qam", "SPD-1: status todo → done")
	return e.user.Git("rev-parse", "HEAD")
}

// behind pushes SPD-2 review from elsewhere, and has the board fetch it, so
// the user's clone is behind.
func behind(t *testing.T, e *moveEnv) {
	t.Helper()
	e.pushFromElsewhere(t, ticket("SPD-2", "review", "1"))
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
}

// clone is a ticket file as the user's clone has it.
func (e *moveEnv) clone(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(e.user.Dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// wantLevel checks that the clone's HEAD is what the remote's branch has, and
// that the board offers nothing more.
func (e *moveEnv) wantLevel(t *testing.T) {
	t.Helper()
	if head, remote := e.user.Git("rev-parse", "HEAD"), testrepo.Git(t, e.bare, "rev-parse", "main"); head != remote {
		t.Errorf("the clone is at %s, the remote at %s", head, remote)
	}
	if b := board(t, e.ts); b.Local.SyncCommit != "" || b.Local.SyncBlocked != "" || marked(b) != 0 {
		t.Errorf("after the sync: %d marked, local %+v", marked(b), b.Local)
	}
}

// wantUntouched checks that a refused sync left the clone at head, the remote
// without the clone's change, and no merge or rebase behind.
func (e *moveEnv) wantUntouched(t *testing.T, head string) {
	t.Helper()
	if got := e.user.Git("rev-parse", "HEAD"); got != head {
		t.Errorf("the clone moved to %s, from %s", got, head)
	}
	if got := e.user.Git("rev-parse", "--abbrev-ref", "HEAD"); got != "main" {
		t.Errorf("the clone is on %s", got)
	}
	if got := e.remote(t, "tickets/SPD-1.md"); strings.Contains(got, "status: done") {
		t.Error("the clone's commit was pushed")
	}
	if b := board(t, e.ts); b.Local.SyncBlocked != "" && strings.Contains(b.Local.SyncBlocked, "in progress") {
		t.Errorf("left something in progress: %+v", b.Local)
	}
}

func TestSyncAClone(t *testing.T) {
	t.Run("only behind: a fast-forward", func(t *testing.T) {
		e := setupMove(t, nil)
		head := e.user.Git("rev-parse", "HEAD")
		behind(t, e)
		b := board(t, e.ts)
		if l := b.Local; l == nil || l.SyncCommit != head || l.SyncIn != 1 || l.SyncOut != 0 || l.SyncBlocked != "" {
			t.Fatalf("local %+v, want 1 in, 0 out from the clone's HEAD", b.Local)
		}
		if code, res := e.syncClone(t, head); code != 200 || res.Pushed {
			t.Fatalf("status %d: %+v", code, res)
		}
		if got := e.clone(t, "tickets/SPD-2.md"); !strings.Contains(got, "status: review") {
			t.Errorf("the clone's SPD-2:\n%s", got)
		}
		e.wantLevel(t)
	})
	t.Run("only behind, as seen by the click's own fetch", func(t *testing.T) {
		e := setupMove(t, nil)
		head := commitInClone(t, e)
		e.user.Git("push", "-q", "origin", "HEAD:main")
		if _, err := e.s.Pull(); err != nil {
			t.Fatal(err)
		}
		behind(t, e)
		e.pushFromElsewhere(t, ticket("SPD-2", "done", "1")) // not fetched yet
		if code, res := e.syncClone(t, head); code != 200 {
			t.Fatalf("status %d: %+v", code, res)
		}
		if got := e.clone(t, "tickets/SPD-2.md"); !strings.Contains(got, "status: done") {
			t.Errorf("the clone's SPD-2:\n%s", got)
		}
		e.wantLevel(t)
	})
	t.Run("only ahead: a push", func(t *testing.T) {
		e := setupMove(t, nil)
		head := commitInClone(t, e)
		b := board(t, e.ts)
		if l := b.Local; l == nil || l.SyncCommit != head || l.SyncIn != 0 || l.SyncOut != 1 {
			t.Fatalf("local %+v, want 0 in, 1 out from the clone's HEAD", b.Local)
		}
		if code, res := e.syncClone(t, head); code != 200 || !res.Pushed {
			t.Fatalf("status %d: %+v", code, res)
		}
		if got := e.remote(t, "tickets/SPD-1.md"); !strings.Contains(got, "status: done") {
			t.Errorf("the remote's SPD-1:\n%s", got)
		}
		e.wantLevel(t)
	})
	t.Run("diverged: a rebase, then a push", func(t *testing.T) {
		e := setupMove(t, nil)
		behind(t, e)
		head := commitInClone(t, e)
		b := board(t, e.ts)
		if l := b.Local; l == nil || l.SyncCommit != head || l.SyncIn != 1 || l.SyncOut != 1 {
			t.Fatalf("local %+v, want 1 in, 1 out from the clone's HEAD", b.Local)
		}
		code, res := e.syncClone(t, head)
		if code != 200 || !res.Pushed {
			t.Fatalf("status %d: %+v", code, res)
		}
		for _, f := range []struct{ rel, want string }{{"tickets/SPD-1.md", "status: done"}, {"tickets/SPD-2.md", "status: review"}} {
			if got := e.remote(t, f.rel); !strings.Contains(got, f.want) {
				t.Errorf("the remote's %s:\n%s", f.rel, got)
			}
			if got := e.clone(t, f.rel); !strings.Contains(got, f.want) {
				t.Errorf("the clone's %s:\n%s", f.rel, got)
			}
		}
		if got := testrepo.Git(t, e.bare, "rev-list", "--merges", "main"); got != "" {
			t.Errorf("the history has merges, so it isn't straight: %s", got)
		}
		e.wantLevel(t)
	})
}

// The label says when a pull brings more than tickets.
func TestSyncCountsTheFilesOutsideTheTicketsDir(t *testing.T) {
	e := setupMove(t, nil)
	head := e.user.Git("rev-parse", "HEAD")
	testrepo.PushFrom(t, e.bare, "README.md", "code\n", "code")
	testrepo.PushFrom(t, e.bare, "cmd/main.go", "package main\n", "more code")
	behind(t, e)
	if l := board(t, e.ts).Local; l.SyncIn != 3 || l.SyncOther != 2 || l.SyncCommit != head {
		t.Fatalf("local %+v, want 3 in, 2 files other than tickets", l)
	}
	if code, res := e.syncClone(t, head); code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.clone(t, "README.md"); got != "code\n" {
		t.Errorf("the clone's README: %q", got)
	}
}

func TestSyncKeepsEditsThatArentInTheWay(t *testing.T) {
	const edit = "edited, not committed\n"
	t.Run("a fast-forward", func(t *testing.T) {
		e := setupMove(t, nil)
		head := e.user.Git("rev-parse", "HEAD")
		behind(t, e)
		touch(t, e.user, "tickets/SPD-1.md", edit)
		if code, res := e.syncClone(t, head); code != 200 {
			t.Fatalf("status %d: %+v", code, res)
		}
		if got := e.clone(t, "tickets/SPD-1.md"); got != edit {
			t.Errorf("the edit changed: %q", got)
		}
	})
	t.Run("a push, of what's committed", func(t *testing.T) {
		e := setupMove(t, nil)
		head := commitInClone(t, e)
		touch(t, e.user, "tickets/SPD-1.md", edit)
		if code, res := e.syncClone(t, head); code != 200 || !res.Pushed {
			t.Fatalf("status %d: %+v", code, res)
		}
		if got := e.remote(t, "tickets/SPD-1.md"); !strings.Contains(got, "status: done") {
			t.Errorf("the remote's SPD-1:\n%s", got)
		}
		if got := e.clone(t, "tickets/SPD-1.md"); got != edit {
			t.Errorf("the edit changed: %q", got)
		}
	})
}

// readme puts a README.md outside the tickets dir in the user's clone, pushed
// from elsewhere and pulled, so it's tracked and no commit to come changes it.
func readme(t *testing.T, e *moveEnv) {
	t.Helper()
	testrepo.PushFrom(t, e.bare, "README.md", "about\n", "elsewhere: README")
	e.user.Git("pull", "-q", "--ff-only")
}

// The board leaves out the button while uncommitted edits are in the way, and
// says which files, as git would refuse. It offers it again once they're gone.
func TestNoSyncButtonOverEditsInTheWay(t *testing.T) {
	const pull = "your uncommitted edits to "
	const rebase = "git won't rebase over your uncommitted edits to "
	for _, tc := range []struct {
		name string
		// make makes the clone behind, or behind and ahead, and returns the
		// file to edit and how to undo the edit.
		make func(t *testing.T, e *moveEnv) (rel string, undo []string)
		why  string
	}{
		{"a fast-forward over an edited file", func(t *testing.T, e *moveEnv) (string, []string) {
			behind(t, e)
			return "tickets/SPD-2.md", []string{"restore", "--", "tickets/SPD-2.md"}
		}, pull + "tickets/SPD-2.md would be overwritten"},
		{"a fast-forward over a staged edit", func(t *testing.T, e *moveEnv) (string, []string) {
			behind(t, e)
			return "tickets/SPD-2.md", []string{"restore", "--staged", "--worktree", "--", "tickets/SPD-2.md"}
		}, pull + "tickets/SPD-2.md would be overwritten"},
		{"a fast-forward over a new file", func(t *testing.T, e *moveEnv) (string, []string) {
			testrepo.PushFrom(t, e.bare, "tickets/SPD-3.md", ticket("SPD-3", "todo", "1").Render(), "elsewhere: SPD-3")
			if _, err := e.s.Pull(); err != nil {
				t.Fatal(err)
			}
			return "tickets/SPD-3.md", []string{"clean", "-qf", "--", "tickets/SPD-3.md"}
		}, pull + "tickets/SPD-3.md would be overwritten"},
		{"a rebase over an edit the pull doesn't touch", func(t *testing.T, e *moveEnv) (string, []string) {
			behind(t, e)
			commitInClone(t, e)
			return "tickets/sprints.yml", []string{"restore", "--", "tickets/sprints.yml"}
		}, rebase + "tickets/sprints.yml"},
		{"a rebase over an edit outside the tickets dir", func(t *testing.T, e *moveEnv) (string, []string) {
			readme(t, e)
			behind(t, e)
			commitInClone(t, e)
			return "README.md", []string{"restore", "--", "README.md"}
		}, rebase + "README.md"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := setupMove(t, nil)
			rel, undo := tc.make(t, e)
			head := e.user.Git("rev-parse", "HEAD")
			if l := board(t, e.ts).Local; l.SyncCommit != head || l.SyncBlocked != "" {
				t.Fatalf("local %+v, want the button before the edit", l)
			}
			touch(t, e.user, rel, "edited, not committed\n")
			if strings.Contains(tc.name, "staged") {
				e.user.Git("add", "--", rel)
			}
			l := board(t, e.ts).Local
			if l.SyncCommit != "" || !strings.Contains(l.SyncBlocked, tc.why) {
				t.Fatalf("local %+v, want no button, because %q", l, tc.why)
			}
			if strings.Contains(tc.name, "rebase") && !strings.HasPrefix(l.SyncBlocked, "syncing rebases your clone") {
				t.Errorf("doesn't say it's a rebase: %q", l.SyncBlocked)
			}
			e.user.Git(undo...)
			if l := board(t, e.ts).Local; l.SyncCommit != head || l.SyncBlocked != "" {
				t.Errorf("local %+v, want the button back once the edit is gone", l)
			}
		})
	}
}

func TestSyncButtonOverEditsThatArentInTheWay(t *testing.T) {
	e := setupMove(t, nil)
	readme(t, e)
	behind(t, e)
	touch(t, e.user, "tickets/SPD-1.md", "edited, not committed\n")
	touch(t, e.user, "README.md", "edited, not committed\n")
	touch(t, e.user, "notes.txt", "new, not tracked\n")
	head := e.user.Git("rev-parse", "HEAD")
	if l := board(t, e.ts).Local; l.SyncCommit != head || l.SyncBlocked != "" {
		t.Errorf("local %+v, want the button: a fast-forward only minds the files it changes", l)
	}
}

// A page that read the clone before the edits still sends the commit it saw.
// The server checks again, refuses, and must not stash, even when the user's
// settings say to.
func TestSyncFromAnOlderPageOverEditsChangesNothing(t *testing.T) {
	for _, tc := range []struct {
		name string
		make func(t *testing.T, e *moveEnv) (rel string)
		why  string
	}{
		{"a fast-forward over an edited file", func(t *testing.T, e *moveEnv) string {
			behind(t, e)
			return "tickets/SPD-2.md"
		}, "can't sync from here: your uncommitted edits to tickets/SPD-2.md would be overwritten"},
		{"a rebase with any tracked file edited", func(t *testing.T, e *moveEnv) string {
			behind(t, e)
			commitInClone(t, e)
			return "tickets/sprints.yml"
		}, "can't sync from here: syncing rebases your clone"},
	} {
		for _, setting := range []string{"", "true"} {
			name := tc.name
			if setting != "" {
				name += ", with autoStash set"
			}
			t.Run(name, func(t *testing.T) {
				e := setupMove(t, nil)
				if setting != "" {
					e.user.Git("config", "rebase.autoStash", setting)
					e.user.Git("config", "merge.autoStash", setting)
				}
				rel := tc.make(t, e)
				head := e.user.Git("rev-parse", "HEAD")
				if l := board(t, e.ts).Local; l.SyncCommit != head {
					t.Fatalf("local %+v, want the page to have the button", l)
				}
				const edit = "edited, not committed\n"
				touch(t, e.user, rel, edit)
				code, res := e.syncClone(t, head)
				if code != 409 || !strings.Contains(res.Error, tc.why) {
					t.Errorf("status %d: %+v", code, res)
				}
				e.wantUntouched(t, head)
				if got := e.clone(t, rel); got != edit {
					t.Errorf("the edit changed: %q", got)
				}
				if got := e.user.Git("stash", "list"); got != "" {
					t.Errorf("it stashed: %s", got)
				}
				if got := e.user.Git("status", "--porcelain"); !strings.Contains(got, filepath.Base(rel)) || strings.Count(got, "\n") != 0 {
					t.Errorf("the working tree changed:\n%s", got)
				}
			})
		}
	}
}

func TestSyncConflictLeavesNothingBehind(t *testing.T) {
	e := setupMove(t, nil)
	e.pushFromElsewhere(t, ticket("SPD-1", "review", "1"))
	head := commitInClone(t, e)
	code, res := e.syncClone(t, head)
	if code != 409 {
		t.Fatalf("status %d: %+v", code, res)
	}
	for _, want := range []string{"SPD-1 conflicts with origin/main", "git rebase origin/main", "git rebase --continue", "git push origin main"} {
		if !strings.Contains(res.Error, want) {
			t.Errorf("error %q, want %q", res.Error, want)
		}
	}
	e.wantUntouched(t, head)
	if got := e.user.Git("status", "--porcelain"); got != "" {
		t.Errorf("the working tree changed:\n%s", got)
	}
	if got := e.clone(t, "tickets/SPD-1.md"); !strings.Contains(got, "status: done") {
		t.Errorf("the clone's SPD-1:\n%s", got)
	}
	if l := board(t, e.ts).Local; l.SyncIn != 1 || l.SyncOut != 1 || l.SyncCommit != head {
		t.Errorf("local %+v, want the same sync still on offer", l)
	}
}

func TestSyncRejectedPushKeepsTheRebase(t *testing.T) {
	e := setupMove(t, nil)
	behind(t, e)
	head := commitInClone(t, e)
	hook := filepath.Join(e.bare, "hooks", "pre-receive")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, res := e.syncClone(t, head)
	if code != 502 || !strings.Contains(res.Error, "keeps that, but can't push") {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.remote(t, "tickets/SPD-1.md"); strings.Contains(got, "status: done") {
		t.Error("the rejected push landed")
	}
	rebased := e.user.Git("rev-parse", "HEAD")
	if rebased == head {
		t.Fatal("the clone wasn't rebased")
	}
	if got := e.clone(t, "tickets/SPD-2.md"); !strings.Contains(got, "status: review") {
		t.Errorf("the clone's SPD-2:\n%s", got)
	}
	l := board(t, e.ts).Local
	if l.SyncCommit != rebased || l.SyncIn != 0 || l.SyncOut != 1 {
		t.Fatalf("local %+v, want the rebased commit still to push", l)
	}

	// Another click pushes it.
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	if code, res := e.syncClone(t, rebased); code != 200 || !res.Pushed {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantLevel(t)
}

func TestSyncRejectedPushWhenOnlyAhead(t *testing.T) {
	e := setupMove(t, nil)
	head := commitInClone(t, e)
	hook := filepath.Join(e.bare, "hooks", "pre-receive")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, res := e.syncClone(t, head); code != 502 || !strings.Contains(res.Error, "can't push") {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantUntouched(t, head)
}

func TestNoSyncButtonWhenItIsntSafe(t *testing.T) {
	for _, tc := range []struct {
		name string
		make func(t *testing.T, e *moveEnv)
		why  string
	}{
		{"a commit outside the tickets dir", func(t *testing.T, e *moveEnv) {
			commitInClone(t, e)
			e.user.WriteFile("README.md", "code\n")
			e.user.Git("add", "README.md")
			e.user.Git("commit", "-qm", "code")
		}, "also changes README.md, outside tickets"},
		{"a commit outside the tickets dir, when behind too", func(t *testing.T, e *moveEnv) {
			behind(t, e)
			e.user.WriteFile("README.md", "code\n")
			e.user.Git("add", "README.md")
			e.user.Git("commit", "-qm", "code")
		}, "also changes README.md, outside tickets"},
		{"another branch", func(t *testing.T, e *moveEnv) {
			e.user.Git("checkout", "-q", "-b", "spike")
			commitInClone(t, e)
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
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := setupMove(t, nil)
			tc.make(t, e)
			b := board(t, e.ts)
			if b.Local == nil || b.Local.SyncCommit != "" || !strings.Contains(b.Local.SyncBlocked, tc.why) {
				t.Fatalf("local %+v, want no sync, because %q", b.Local, tc.why)
			}
			head := e.user.Git("rev-parse", "HEAD")
			if code, res := e.syncClone(t, head); code != 409 || !strings.Contains(res.Error, tc.why) {
				t.Errorf("sync: status %d: %+v", code, res)
			}
			if got := e.user.Git("rev-parse", "HEAD"); got != head {
				t.Errorf("the clone moved to %s, from %s", got, head)
			}
			if got := e.remote(t, "tickets/SPD-1.md"); strings.Contains(got, "status: done") {
				t.Error("something was pushed")
			}
		})
	}
}

// A merge starts with HEAD where it was, and no ticket file need change, so the
// board has to notice it from the clone's state.
func TestABoardAlreadyReadNoticesAMerge(t *testing.T) {
	e := setupMove(t, nil)
	e.user.Git("checkout", "-q", "-b", "topic")
	e.user.WriteFile("README.md", "code\n")
	e.user.Git("add", "README.md")
	e.user.Git("commit", "-qm", "code")
	e.user.Git("checkout", "-q", "main")
	behind(t, e)
	head := e.user.Git("rev-parse", "HEAD")
	if l := board(t, e.ts).Local; l.SyncCommit != head {
		t.Fatalf("local %+v, want the button first", l)
	}
	e.user.Git("merge", "-q", "--no-ff", "--no-commit", "topic")
	if code, res := e.syncClone(t, head); code != 409 || !strings.Contains(res.Error, "merge is in progress") {
		t.Errorf("status %d: %+v", code, res)
	}
	if got := e.user.Git("rev-parse", "HEAD"); got != head {
		t.Errorf("the clone moved to %s", got)
	}
}

func TestNoSyncWhenLevel(t *testing.T) {
	e := setupMove(t, nil)
	head := e.user.Git("rev-parse", "HEAD")
	if l := board(t, e.ts).Local; l.SyncCommit != "" || l.SyncBlocked != "" || l.SyncIn != 0 || l.SyncOut != 0 {
		t.Fatalf("local %+v, want nothing to sync", l)
	}
	if code, res := e.syncClone(t, head); code != 409 || !strings.Contains(res.Error, "nothing to sync") {
		t.Errorf("status %d: %+v", code, res)
	}
}

func TestSyncWithNoFetchChangesNothing(t *testing.T) {
	e := setupMove(t, nil)
	head := commitInClone(t, e)
	if err := os.Rename(e.bare, e.bare+".gone"); err != nil {
		t.Fatal(err)
	}
	if code, res := e.syncClone(t, head); code != 502 || !strings.Contains(res.Error, "can't fetch, so nothing changed") {
		t.Errorf("status %d: %+v", code, res)
	}
	if got := e.user.Git("rev-parse", "HEAD"); got != head {
		t.Errorf("the clone moved to %s", got)
	}
}

func TestSyncBadRequest(t *testing.T) {
	e := setupMove(t, nil)
	res, _ := doBody(t, "POST", e.ts.URL+"/api/sync", strings.NewReader(`{}`))
	if res.StatusCode != 400 {
		t.Errorf("status %d", res.StatusCode)
	}
}

// setupBelowTheGitRoot is setupMove with the tickets repo in board/, a
// subfolder of its git repo.
func setupBelowTheGitRoot(t *testing.T) *moveEnv {
	t.Helper()
	testrepo.IsolateGit(t)
	user := testrepo.New(t)
	user.TicketsDir = "board/tickets"
	user.WriteFile("board/tickets/sprints.yml", sprintsYAML)
	user.Ticket(ticket("SPD-1", "todo", "1"))
	user.InitGit()
	bare := user.WithRemote()

	s, ts := start(t, filepath.Join(user.Dir, "board"), "2026-11-10")
	if err := s.OpenWorktree(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	return &moveEnv{user: user, bare: bare, s: s, ts: ts}
}

func TestSyncWithTheTicketsRepoBelowTheGitRoot(t *testing.T) {
	pushBoardFile := func(t *testing.T, e *moveEnv) {
		t.Helper()
		testrepo.PushFrom(t, e.bare, "board/tickets/SPD-2.md", ticket("SPD-2", "review", "1").Render(), "elsewhere: SPD-2")
		testrepo.PushFrom(t, e.bare, "README.md", "code\n", "elsewhere: code")
		if _, err := e.s.Pull(); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("a commit only in the tickets dir", func(t *testing.T) {
		e := setupBelowTheGitRoot(t)
		head := commitInClone(t, e)
		b := board(t, e.ts)
		if b.Local == nil || b.Local.SyncCommit != head || b.Local.SyncBlocked != "" {
			t.Fatalf("local %+v, want the clone's HEAD to sync", b.Local)
		}
		if code, res := e.syncClone(t, head); code != 200 || !res.Pushed {
			t.Fatalf("status %d: %+v", code, res)
		}
		if got := e.remote(t, "board/tickets/SPD-1.md"); !strings.Contains(got, "status: done") {
			t.Errorf("the remote's SPD-1:\n%s", got)
		}
		e.wantLevel(t)
	})
	t.Run("only behind", func(t *testing.T) {
		e := setupBelowTheGitRoot(t)
		head := e.user.Git("rev-parse", "HEAD")
		pushBoardFile(t, e)
		if l := board(t, e.ts).Local; l.SyncCommit != head || l.SyncIn != 2 || l.SyncOther != 1 {
			t.Fatalf("local %+v, want 2 in, 1 file other than tickets", l)
		}
		if code, res := e.syncClone(t, head); code != 200 {
			t.Fatalf("status %d: %+v", code, res)
		}
		if got := e.clone(t, "README.md"); got != "code\n" {
			t.Errorf("the clone's README: %q", got)
		}
		e.wantLevel(t)
	})
	t.Run("diverged", func(t *testing.T) {
		e := setupBelowTheGitRoot(t)
		pushBoardFile(t, e)
		head := commitInClone(t, e)
		if code, res := e.syncClone(t, head); code != 200 || !res.Pushed {
			t.Fatalf("status %d: %+v", code, res)
		}
		for _, rel := range []string{"board/tickets/SPD-1.md", "board/tickets/SPD-2.md"} {
			if got := e.remote(t, rel); !strings.Contains(got, "status:") {
				t.Errorf("the remote's %s:\n%s", rel, got)
			}
		}
		e.wantLevel(t)
	})
	t.Run("a conflict names the ticket", func(t *testing.T) {
		e := setupBelowTheGitRoot(t)
		testrepo.PushFrom(t, e.bare, "board/tickets/SPD-1.md", ticket("SPD-1", "review", "1").Render(), "elsewhere: SPD-1")
		head := commitInClone(t, e)
		if code, res := e.syncClone(t, head); code != 409 || !strings.Contains(res.Error, "SPD-1 conflicts") {
			t.Fatalf("status %d: %+v", code, res)
		}
		if got := e.user.Git("rev-parse", "HEAD"); got != head {
			t.Errorf("the clone moved to %s", got)
		}
	})
	t.Run("a commit that also changes a file elsewhere in the git repo", func(t *testing.T) {
		e := setupBelowTheGitRoot(t)
		commitInClone(t, e)
		e.user.WriteFile("README.md", "code\n")
		e.user.Git("add", "README.md")
		e.user.Git("commit", "-qm", "code")
		const why = "also changes ../README.md, outside tickets"
		b := board(t, e.ts)
		if b.Local == nil || b.Local.SyncCommit != "" || !strings.Contains(b.Local.SyncBlocked, why) {
			t.Fatalf("local %+v, want no sync, because %q", b.Local, why)
		}
		head := e.user.Git("rev-parse", "HEAD")
		if code, res := e.syncClone(t, head); code != 409 || !strings.Contains(res.Error, why) {
			t.Errorf("sync: status %d: %+v", code, res)
		}
		if got := e.remote(t, "board/tickets/SPD-1.md"); strings.Contains(got, "status: done") {
			t.Error("something was pushed")
		}
	})
}

func TestSyncRefusedWhenTheCloneChangedSinceThePageReadIt(t *testing.T) {
	e := setupMove(t, nil)
	shown := commitInClone(t, e)
	if b := board(t, e.ts); b.Local.SyncCommit != shown {
		t.Fatalf("local %+v", b.Local)
	}
	e.user.Ticket(ticket("SPD-2", "done", "1"))
	e.user.Git("commit", "-qam", "SPD-2: status todo → done")
	if code, res := e.syncClone(t, shown); code != 409 || !strings.Contains(res.Error, "changed since the page read it") {
		t.Errorf("status %d: %+v", code, res)
	}
	if got := e.remote(t, "tickets/SPD-1.md"); strings.Contains(got, "status: done") {
		t.Error("something was pushed")
	}
}
