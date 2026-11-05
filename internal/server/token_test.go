package server

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"sprintdown/internal/testrepo"
)

// restart starts a new server for dir that keeps its token at path.
func restart(t *testing.T, dir, path string, renew bool) *Server {
	t.Helper()
	s, err := New(nil, testrepo.RepoEnv(dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.KeepToken(path, renew); err != nil {
		t.Fatal(err)
	}
	return s
}

func savedToken(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTheTokenIsKeptAcrossRestarts(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	path := filepath.Join(t.TempDir(), "cache", "sprintdown", "token")

	first := restart(t, r.Dir, path, false)
	if got := savedToken(t, path); got != first.Token+"\n" {
		t.Fatalf("saved %q, want the server's token %q", got, first.Token)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if m := fi.Mode().Perm(); m != 0o600 {
			t.Errorf("token file mode %o, want 600", m)
		}
	}

	second := restart(t, r.Dir, path, false)
	if second.Token != first.Token {
		t.Fatalf("after a restart the token is %q, want the saved %q", second.Token, first.Token)
	}
	// A page with the token from before the restart still works.
	ts := serve(t, second)
	if res, body := get(t, ts.URL+"/api/board", TokenHeader, first.Token); res.StatusCode != http.StatusOK {
		t.Errorf("old page after a restart: status %d, body %s", res.StatusCode, body)
	}
}

func TestNewTokenReplacesTheSavedOne(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	path := filepath.Join(t.TempDir(), "token")
	old := restart(t, r.Dir, path, false).Token

	s := restart(t, r.Dir, path, true)
	if s.Token == old {
		t.Fatal("--new-token kept the old token")
	}
	if got := savedToken(t, path); got != s.Token+"\n" {
		t.Errorf("saved %q, want the new token %q", got, s.Token)
	}
	ts := serve(t, s)
	if res, _ := get(t, ts.URL+"/api/board", TokenHeader, old); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("old token after --new-token: status %d, want 401", res.StatusCode)
	}
	if again := restart(t, r.Dir, path, false); again.Token != s.Token {
		t.Errorf("the restart after --new-token has %q, want %q", again.Token, s.Token)
	}
}

func TestABadTokenFileIsReplaced(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	good := restart(t, r.Dir, filepath.Join(t.TempDir(), "token"), false).Token

	cases := map[string]struct {
		content string
		mode    os.FileMode
	}{
		"empty":        {"", 0o600},
		"not a token":  {"hello\n", 0o600},
		"too short":    {"AAAA\n", 0o600},
		"others' read": {good + "\n", 0o644},
		"group's read": {good + "\n", 0o640},
	}
	for name, c := range cases {
		if runtime.GOOS == "windows" && c.mode != 0o600 {
			continue // no such mode bits
		}
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "token")
			if err := os.WriteFile(path, []byte(c.content), c.mode); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, c.mode); err != nil { // past the umask
				t.Fatal(err)
			}
			s := restart(t, r.Dir, path, false)
			if s.Token == good || s.Token == "" {
				t.Fatalf("used the bad file's token %q", s.Token)
			}
			if got := savedToken(t, path); got != s.Token+"\n" {
				t.Errorf("saved %q, want the new token %q", got, s.Token)
			}
			if fi, err := os.Stat(path); err != nil {
				t.Fatal(err)
			} else if m := fi.Mode().Perm(); runtime.GOOS != "windows" && m != 0o600 {
				t.Errorf("replaced file mode %o, want 600", m)
			}
		})
	}
}

func TestATokenThatCantBeSavedIsForThisStartOnly(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	// The folder for the token is a file, so the token can't be saved.
	blocker := filepath.Join(t.TempDir(), "sprintdown")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := New(nil, testrepo.RepoEnv(r.Dir))
	if err != nil {
		t.Fatal(err)
	}
	fresh := s.Token
	if err := s.KeepToken(filepath.Join(blocker, "token"), false); err == nil {
		t.Fatal("no error, want one saying the token can't be kept")
	}
	if s.Token != fresh {
		t.Errorf("token changed to %q, want the server's own %q", s.Token, fresh)
	}
	ts := serve(t, s)
	if res, body := get(t, ts.URL+"/api/board", TokenHeader, fresh); res.StatusCode != http.StatusOK {
		t.Errorf("with this start's token: status %d, body %s", res.StatusCode, body)
	}
}
