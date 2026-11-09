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

// untilTestEnds runs loop in the background. When the test ends, it cancels the
// loop and waits for it, before the temp dirs made earlier in the test are
// removed, so a loop still rebasing can't leave files appearing in a folder
// that's being removed.
func untilTestEnds(t *testing.T, loop func(ctx context.Context)) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		loop(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

func TestPullsOnlyWhileThePageIsOpen(t *testing.T) {
	e := setupMove(t, nil)
	e.pushFromElsewhere(t, ticket("SPD-1", "review", "1"))
	var pulls atomic.Int32
	untilTestEnds(t, func(ctx context.Context) {
		e.s.PullWhileWatched(ctx, 20*time.Millisecond, func(string, error) { pulls.Add(1) })
	})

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

func TestPullWithNothingNewDoesntReload(t *testing.T) {
	e := setupMove(t, nil)
	e.s.mu.Lock()
	before := e.s.state
	e.s.mu.Unlock()
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	e.s.mu.Lock()
	after := e.s.state
	e.s.mu.Unlock()
	if after != before {
		t.Error("a pull with nothing new read the tickets again")
	}
}

func TestPullFetchesWithoutTheMoveLock(t *testing.T) {
	e := setupMove(t, nil)
	e.pushFromElsewhere(t, ticket("SPD-1", "review", "1"))
	want := testrepo.Git(t, e.bare, "rev-parse", "main")
	tracking := func() string { return testrepo.Git(t, e.user.Dir, "rev-parse", "refs/remotes/origin/main") }

	// While a move holds the lock, the pull still fetches; only its rebase waits.
	e.s.moveMu.Lock()
	done := make(chan error, 1)
	go func() { _, err := e.s.Pull(); done <- err }()
	deadline := time.Now().Add(5 * time.Second)
	for tracking() != want {
		if time.Now().After(deadline) {
			e.s.moveMu.Unlock()
			t.Fatal("the pull didn't fetch while a move held the lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if b := board(t, e.ts); b.Tickets[0].Status != "todo" {
		t.Errorf("the board shows SPD-1 %s before the rebase, want todo", b.Tickets[0].Status)
	}
	e.s.moveMu.Unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if b := board(t, e.ts); b.Tickets[0].Status != "review" {
		t.Errorf("after the pull the board shows SPD-1 %s, want review", b.Tickets[0].Status)
	}
}

func TestPullWhileOneRunsDoesNothing(t *testing.T) {
	e := setupMove(t, nil)
	e.pushFromElsewhere(t, ticket("SPD-1", "review", "1"))
	e.s.pullMu.Lock() // a pull is running
	aside, err := e.s.Pull()
	e.s.pullMu.Unlock()
	if aside != "" || err != nil {
		t.Fatalf("Pull = %q, %v; want nothing", aside, err)
	}
	if b := board(t, e.ts); b.Tickets[0].Status != "todo" {
		t.Errorf("the board shows SPD-1 %s, want todo: the second pull shouldn't fetch", b.Tickets[0].Status)
	}
}

// The follow loop ticks with the pull loop, so a follow runs as often as not
// when a pull starts. That pull must still fetch, or a push from elsewhere
// waits for a later tick (SPD-84).
func TestPullWhileAFollowRunsStillFetches(t *testing.T) {
	e := setupMove(t, nil)
	e.pushFromClone(t, ticket("SPD-2", "review", "1"))
	// A move holds the lock, so the follow, with a ref to follow, waits in its
	// rebase: it's running when the pull starts.
	e.s.moveMu.Lock()
	followed := make(chan error, 1)
	go func() { _, err := e.s.Follow(); followed <- err }()
	time.Sleep(100 * time.Millisecond)

	e.pushFromElsewhere(t, ticket("SPD-1", "review", "1"))
	want := testrepo.Git(t, e.bare, "rev-parse", "main")
	pulled := make(chan error, 1)
	go func() { _, err := e.s.Pull(); pulled <- err }()
	deadline := time.Now().Add(5 * time.Second)
	for testrepo.Git(t, e.user.Dir, "rev-parse", "refs/remotes/origin/main") != want {
		if time.Now().After(deadline) {
			e.s.moveMu.Unlock()
			t.Fatal("the pull didn't fetch while a follow ran")
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.s.moveMu.Unlock()
	if err := <-followed; err != nil {
		t.Fatal(err)
	}
	if err := <-pulled; err != nil {
		t.Fatal(err)
	}
	b := board(t, e.ts)
	if b.Tickets[0].Status != "review" || b.Tickets[1].Status != "review" {
		t.Errorf("the board shows SPD-1 %s, SPD-2 %s; want both review", b.Tickets[0].Status, b.Tickets[1].Status)
	}
}

func TestPullEndpointPullsNow(t *testing.T) {
	e := setupMove(t, nil)
	e.pushFromElsewhere(t, ticket("SPD-1", "review", "1"))
	res, data := doBody(t, "POST", e.ts.URL+"/api/pull", strings.NewReader("{}"))
	if res.StatusCode != 204 {
		t.Fatalf("status %d: %s", res.StatusCode, data)
	}
	if b := board(t, e.ts); b.Tickets[0].Status != "review" {
		t.Errorf("after POST /api/pull the board shows SPD-1 %s, want review", b.Tickets[0].Status)
	}
}

// pushFromClone commits tk in the user's own clone and pushes it, as a
// person or an agent there would. That moves the clone's remote-tracking ref.
func (e *moveEnv) pushFromClone(t *testing.T, tk testrepo.Ticket) {
	t.Helper()
	e.user.Ticket(tk)
	e.user.Git("commit", "-qam", "clone: "+tk.ID+" "+tk.Status)
	e.user.Git("push", "-q", "origin", "HEAD:main")
}

func TestFollowShowsPushesFromTheCloneWithoutAFetch(t *testing.T) {
	e := setupMove(t, nil)
	e.pushFromClone(t, ticket("SPD-1", "review", "1"))
	// With the remote gone, a fetch would fail, so this shows none ran.
	if err := os.Rename(e.bare, e.bare+".gone"); err != nil {
		t.Fatal(err)
	}
	if aside, err := e.s.Follow(); aside != "" || err != nil {
		t.Fatalf("Follow = %q, %v", aside, err)
	}
	if b := board(t, e.ts); b.Tickets[0].Status != "review" || b.PullError != "" {
		t.Errorf("board shows SPD-1 %s, pull error %q; want review and none", b.Tickets[0].Status, b.PullError)
	}
}

func TestFollowDoesNothingUntilTheRefMoves(t *testing.T) {
	e := setupMove(t, nil)
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	e.s.mu.Lock()
	before := e.s.state
	e.s.mu.Unlock()
	// A change only in another clone needs a fetch: following doesn't see it.
	e.pushFromElsewhere(t, ticket("SPD-1", "review", "1"))
	if _, err := e.s.Follow(); err != nil {
		t.Fatal(err)
	}
	e.s.mu.Lock()
	after := e.s.state
	e.s.mu.Unlock()
	if after != before {
		t.Error("Follow reloaded with the ref where the last pull left it")
	}
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	if b := board(t, e.ts); b.Tickets[0].Status != "review" {
		t.Errorf("after the next pull the board shows SPD-1 %s, want review", b.Tickets[0].Status)
	}
}

func TestFollowKeepsTheLastPullsError(t *testing.T) {
	e := setupMove(t, nil)
	e.pushFromClone(t, ticket("SPD-1", "review", "1"))
	if err := os.Rename(e.bare, e.bare+".gone"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Pull(); err == nil {
		t.Fatal("Pull worked with the remote gone")
	}
	if _, err := e.s.Follow(); err != nil {
		t.Fatal(err)
	}
	if b := board(t, e.ts); b.Tickets[0].Status != "review" || !strings.Contains(b.PullError, "fetch") {
		t.Errorf("board shows SPD-1 %s, pull error %q; want review and the failed fetch", b.Tickets[0].Status, b.PullError)
	}
}

func TestFollowsWhileThePageIsOpen(t *testing.T) {
	e := setupMove(t, nil)
	untilTestEnds(t, func(ctx context.Context) {
		e.s.FollowWhileWatched(ctx, 20*time.Millisecond, time.Minute, nil)
	})
	e.pushFromClone(t, ticket("SPD-1", "review", "1"))
	deadline := time.Now().Add(5 * time.Second)
	for board(t, e.ts).Tickets[0].Status != "review" {
		if time.Now().After(deadline) {
			t.Fatal("the board never showed the push from the clone")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
