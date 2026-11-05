package server

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// answer is what a held request for the board got, and when.
type answer struct {
	status int
	etag   string
	at     time.Time
}

// holdBoard asks for the board with the ETag it has and Prefer: wait=<wait>,
// in the background, and sends the answer on the channel it returns. It gives
// the request a moment to arrive and start waiting.
func holdBoard(t *testing.T, url, etag string, wait int) <-chan answer {
	t.Helper()
	got := make(chan answer, 1)
	go func() {
		req, _ := http.NewRequest("GET", url+"/api/board", nil)
		for base, token := range tokens {
			if strings.HasPrefix(url, base) {
				req.Header.Set(TokenHeader, token)
			}
		}
		req.Header.Set("If-None-Match", etag)
		req.Header.Set("Prefer", "wait="+strconv.Itoa(wait))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			got <- answer{status: -1, at: time.Now()}
			return
		}
		res.Body.Close()
		got <- answer{status: res.StatusCode, etag: res.Header.Get("ETag"), at: time.Now()}
	}()
	time.Sleep(200 * time.Millisecond)
	return got
}

// etagNow is the board's ETag as the page has it now.
func etagNow(t *testing.T, e *moveEnv) string {
	t.Helper()
	res, _ := get(t, e.ts.URL+"/api/board")
	return res.Header.Get("ETag")
}

// await returns the held request's answer, failing if it takes past by.
func await(t *testing.T, got <-chan answer, by time.Time) answer {
	t.Helper()
	select {
	case a := <-got:
		if a.at.After(by) {
			t.Errorf("answered %s late", a.at.Sub(by).Round(time.Millisecond))
		}
		return a
	case <-time.After(time.Until(by) + 5*time.Second):
		t.Fatal("the held request never answered")
		return answer{}
	}
}

func TestAHeldRequestWakesWhenTheBoardChanges(t *testing.T) {
	for _, tc := range []struct {
		name string
		// change changes the board. A pull or a move wakes the request at once;
		// an edit on disk is seen at the next recheck.
		change func(t *testing.T, e *moveEnv)
		within time.Duration
	}{
		{"move", func(t *testing.T, e *moveEnv) {
			if code, res := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"done"}`); code != 200 {
				t.Fatalf("move: %d %+v", code, res)
			}
		}, 200 * time.Millisecond},
		{"pull", func(t *testing.T, e *moveEnv) {
			e.pushFromElsewhere(t, ticket("SPD-2", "review", "1"))
			if _, err := e.s.Pull(); err != nil {
				t.Fatal(err)
			}
		}, 200 * time.Millisecond},
		{"failed pull", func(t *testing.T, e *moveEnv) {
			if err := os.Rename(e.bare, e.bare+".gone"); err != nil {
				t.Fatal(err)
			}
			if _, err := e.s.Pull(); err == nil {
				t.Fatal("Pull worked with the remote gone")
			}
		}, 200 * time.Millisecond},
		{"edit on disk", func(t *testing.T, e *moveEnv) {
			path := filepath.Join(e.s.Worktree().Repo, "tickets", "SPD-2.md")
			if err := os.WriteFile(path, []byte(ticket("SPD-2", "review", "1").Render()), 0o644); err != nil {
				t.Fatal(err)
			}
			later := time.Now().Add(time.Hour)
			if err := os.Chtimes(path, later, later); err != nil {
				t.Fatal(err)
			}
		}, recheck + 200*time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := setupMove(t, nil)
			etag := etagNow(t, e)
			got := holdBoard(t, e.ts.URL, etag, 9)
			select {
			case a := <-got:
				t.Fatalf("answered before any change: %+v", a)
			default:
			}

			tc.change(t, e)
			a := await(t, got, time.Now().Add(tc.within))
			if a.status != 200 || a.etag == etag {
				t.Errorf("answer %+v, want 200 with a new ETag", a)
			}
		})
	}
}

func TestAHeldRequestIsA304WhenTheWaitIsUp(t *testing.T) {
	e := setupMove(t, nil)
	began := time.Now()
	got := holdBoard(t, e.ts.URL, etagNow(t, e), 1)
	a := await(t, got, began.Add(time.Second+recheck+500*time.Millisecond))
	if a.status != 304 {
		t.Errorf("status %d, want 304", a.status)
	}
	if d := a.at.Sub(began); d < time.Second {
		t.Errorf("answered after %s, want after the 1s wait", d)
	}
}

func TestWithoutPreferTheBoardIsAnsweredAtOnce(t *testing.T) {
	e := setupMove(t, nil)
	began := time.Now()
	res, _ := get(t, e.ts.URL+"/api/board", "If-None-Match", etagNow(t, e))
	if res.StatusCode != 304 {
		t.Errorf("status %d, want 304", res.StatusCode)
	}
	if d := time.Since(began); d > recheck {
		t.Errorf("answered after %s, want at once", d)
	}
}

func TestAHeldRequestKeepsThePullsGoing(t *testing.T) {
	e := setupMove(t, nil)
	got := holdBoard(t, e.ts.URL, etagNow(t, e), 3)
	time.Sleep(2 * time.Second)
	// The background pulls run while the page has asked within the interval.
	if d := time.Since(time.Unix(0, e.s.polled.Load())); d > recheck+100*time.Millisecond {
		t.Errorf("the page last counted as open %s ago, with a request held", d.Round(time.Millisecond))
	}
	<-got
}

func TestServeStopsPromptlyWithARequestHeld(t *testing.T) {
	e := setupMove(t, nil)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + ln.Addr().String()
	tokens[url] = e.s.Token
	t.Cleanup(func() { delete(tokens, url) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	served := make(chan error, 1)
	go func() { served <- e.s.Serve(ctx, ln) }()

	res, _ := get(t, url+"/api/board")
	got := holdBoard(t, url, res.Header.Get("ETag"), 25)
	cancel()
	by := time.Now().Add(time.Second)
	select {
	case err := <-served:
		if err != nil {
			t.Errorf("Serve: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve didn't stop with a request held")
	}
	if time.Now().After(by) {
		t.Error("Serve took over a second to stop")
	}
	if a := await(t, got, by); a.status != 304 {
		t.Errorf("the held request got %d, want 304", a.status)
	}
}

func TestPreferWait(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"":                      0,
		"wait=5":                5 * time.Second,
		"Wait = 5":              5 * time.Second,
		`wait="5"`:              5 * time.Second,
		"respond-async, wait=3": 3 * time.Second,
		"wait=3; x=y":           3 * time.Second,
		"wait=600":              MaxWait,
		"wait=0":                0,
		"wait=-1":               0,
		"wait=soon":             0,
		"return=minimal":        0,
	} {
		if got := preferWait(in); got != want {
			t.Errorf("preferWait(%q) = %s, want %s", in, got, want)
		}
	}
}
