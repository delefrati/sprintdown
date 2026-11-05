package server

import (
	"encoding/json"
	"strings"
	"testing"
)

// pushClone posts the Push button's request.
func (e *moveEnv) pushClone(t *testing.T, commit string) (int, moveResponse) {
	t.Helper()
	res, data := doBody(t, "POST", e.ts.URL+"/api/push", strings.NewReader(`{"commit":"`+commit+`"}`))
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

func TestPushTheClonesTicketCommits(t *testing.T) {
	e := setupMove(t, nil)
	head := commitInClone(t, e)
	b := board(t, e.ts)
	if b.Local == nil || b.Local.PushCommit != head || b.Local.PushBlocked != "" {
		t.Fatalf("local %+v, want the clone's HEAD to push", b.Local)
	}
	if code, res := e.pushClone(t, head); code != 200 || !res.Pushed {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.remote(t, "tickets/SPD-1.md"); !strings.Contains(got, "status: done") {
		t.Errorf("the remote's SPD-1:\n%s", got)
	}
	if b := board(t, e.ts); marked(b) != 0 || b.Local.PushCommit != "" {
		t.Errorf("after the push: %d marked, local %+v", marked(b), b.Local)
	}
	if got := e.user.Git("status", "--porcelain"); got != "" {
		t.Errorf("the clone's working tree changed:\n%s", got)
	}
}

func TestNoPushButtonWhenItIsntSafe(t *testing.T) {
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
		{"edits not committed", func(t *testing.T, e *moveEnv) {
			commitInClone(t, e)
			touch(t, e.user, "tickets/SPD-1.md", ticket("SPD-1", "review", "1").Render())
		}, "tickets/SPD-1.md has edits that aren't committed"},
		{"the sprints file edited again", func(t *testing.T, e *moveEnv) {
			commitInClone(t, e)
			e.user.Sprints(sprintsYAML + "- number: 3\n  start: 2026-12-02\n  end: 2026-12-15\n")
			e.user.Git("commit", "-qam", "sprint 3")
			e.user.Sprints(sprintsYAML)
		}, "have edits that aren't committed"},
		{"behind the remote", func(t *testing.T, e *moveEnv) {
			e.pushFromElsewhere(t, ticket("SPD-2", "review", "1"))
			e.user.Git("fetch", "-q")
			commitInClone(t, e)
		}, "behind origin/main"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := setupMove(t, nil)
			tc.make(t, e)
			b := board(t, e.ts)
			if b.Local == nil || b.Local.PushCommit != "" || !strings.Contains(b.Local.PushBlocked, tc.why) {
				t.Fatalf("local %+v, want no push, because %q", b.Local, tc.why)
			}
			head := e.user.Git("rev-parse", "HEAD")
			if code, res := e.pushClone(t, head); code != 409 || !strings.Contains(res.Error, tc.why) {
				t.Errorf("push: status %d: %+v", code, res)
			}
		})
	}
	t.Run("another branch", func(t *testing.T) {
		e := setupMove(t, nil)
		e.user.Git("checkout", "-q", "-b", "spike")
		head := commitInClone(t, e)
		if b := board(t, e.ts); b.Local == nil || !b.Local.OtherBranch || b.Local.PushCommit != "" {
			t.Fatalf("local %+v, want another branch, no push", b.Local)
		}
		if code, res := e.pushClone(t, head); code != 409 || !strings.Contains(res.Error, "isn't on main") {
			t.Errorf("push: status %d: %+v", code, res)
		}
	})
}

func TestPushRefusedWhenTheCloneChangedSinceThePageReadIt(t *testing.T) {
	e := setupMove(t, nil)
	shown := commitInClone(t, e)
	if b := board(t, e.ts); b.Local.PushCommit != shown {
		t.Fatalf("local %+v", b.Local)
	}
	e.user.Ticket(ticket("SPD-2", "done", "1"))
	e.user.Git("commit", "-qam", "SPD-2: status todo → done")
	if code, res := e.pushClone(t, shown); code != 409 || !strings.Contains(res.Error, "changed since the page read it") {
		t.Errorf("status %d: %+v", code, res)
	}
	if got := e.remote(t, "tickets/SPD-1.md"); strings.Contains(got, "status: done") {
		t.Error("something was pushed")
	}
}
