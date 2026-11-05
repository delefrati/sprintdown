package server

import (
	"context"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"sprintdown/internal/testrepo"
)

func TestPullShowsChangesPushedElsewhere(t *testing.T) {
	e := setupMove(t, nil)
	e.pushFromElsewhere(t, ticket("SPD-1", "review", "1"))
	if b := board(t, e.ts); b.Tickets[0].Status != "todo" {
		t.Fatalf("before the pull the board shows SPD-1 %s, want todo", b.Tickets[0].Status)
	}
	if aside, err := e.s.Pull(); aside != "" || err != nil {
		t.Fatalf("Pull = %q, %v", aside, err)
	}
	if b := board(t, e.ts); b.Tickets[0].Status != "review" || b.PullError != "" {
		t.Errorf("after the pull the board shows SPD-1 %s, pull error %q; want review and none", b.Tickets[0].Status, b.PullError)
	}
}

func TestPullsOnlyWhileThePageIsOpen(t *testing.T) {
	e := setupMove(t, nil)
	e.pushFromElsewhere(t, ticket("SPD-1", "review", "1"))
	var pulls atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go e.s.PullWhileWatched(ctx, 20*time.Millisecond, func(string, error) { pulls.Add(1) })

	time.Sleep(100 * time.Millisecond)
	if n := pulls.Load(); n != 0 {
		t.Fatalf("pulled %d times with no page open", n)
	}
	// The page polls, as it does every 2s while it's open.
	deadline := time.Now().Add(5 * time.Second)
	for board(t, e.ts).Tickets[0].Status != "review" {
		if time.Now().After(deadline) {
			t.Fatalf("the board never showed the pushed change; %d pulls", pulls.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPullErrorShowsOnTheBoardUntilAPullWorks(t *testing.T) {
	e := setupMove(t, nil)
	before, _ := get(t, e.ts.URL+"/api/board")
	gone := e.bare + ".gone"
	if err := os.Rename(e.bare, gone); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Pull(); err == nil {
		t.Fatal("Pull worked with the remote gone")
	}
	// The page sends the ETag it has, so it only sees the error if that changed.
	res, _ := get(t, e.ts.URL+"/api/board", "If-None-Match", before.Header.Get("ETag"))
	if res.StatusCode != 200 {
		t.Errorf("status %d with the old ETag, want 200", res.StatusCode)
	}
	if b := board(t, e.ts); !strings.Contains(b.PullError, "fetch") {
		t.Errorf("pull error %q, want the failed fetch", b.PullError)
	}

	if err := os.Rename(gone, e.bare); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	if b := board(t, e.ts); b.PullError != "" {
		t.Errorf("pull error %q after a pull that worked", b.PullError)
	}
}

func TestPullSetsAsideMovesThatConflict(t *testing.T) {
	e := setupMove(t, map[string]string{"SPRINTDOWN_NO_PUSH": "true"})
	if code, _ := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"done"}`); code != 200 {
		t.Fatalf("status %d", code)
	}
	e.pushFromElsewhere(t, ticket("SPD-1", "review", "1"))
	aside, err := e.s.Pull()
	if aside == "" || err != nil {
		t.Fatalf("Pull = %q, %v; want the commits set aside", aside, err)
	}
	if got := testrepo.Git(t, e.user.Dir, "log", "--format=%s", "-1", aside); !strings.Contains(got, "SPD-1: status todo → done") {
		t.Errorf("%s has %q, want the move", aside, got)
	}
	if b := board(t, e.ts); b.Tickets[0].Status != "review" || b.PullError != "" {
		t.Errorf("board shows SPD-1 %s, pull error %q; want the remote's review and none", b.Tickets[0].Status, b.PullError)
	}
}

func TestPullDoesNothingWhileMovesAreOff(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	s, _ := start(t, r.Dir, "2026-11-10")
	if aside, err := s.Pull(); aside != "" || err != nil {
		t.Errorf("Pull = %q, %v; want nothing", aside, err)
	}
}
