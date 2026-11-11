package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// cloneFile writes a file kept with a ticket in the user's clone only, and
// returns its path in the tickets dir.
func (e *moveEnv) cloneFile(t *testing.T, content, name string) string {
	t.Helper()
	rel := keptAt(content, name)
	e.user.WriteFile("tickets/"+rel, content)
	return rel
}

// file gets a file kept with a ticket from the board.
func (e *moveEnv) file(t *testing.T, rel string) (int, string) {
	t.Helper()
	res, body := get(t, e.ts.URL+"/api/files/"+rel)
	return res.StatusCode, string(body)
}

func TestServesAFileTheCloneHasntPushed(t *testing.T) {
	e := setupMove(t, nil)
	shot := e.cloneFile(t, pngData, "shot.png")
	if code, body := e.file(t, shot); code != 200 || body != pngData {
		t.Errorf("not committed: status %d: %q", code, body)
	}
	log := e.cloneFile(t, "line 1\n", "build.log")
	e.user.Git("add", "tickets/"+log)
	e.user.Git("commit", "-q", "-m", "SPD-1: attach build.log")
	if code, body := e.file(t, log); code != 200 || body != "line 1\n" {
		t.Errorf("committed, not pushed: status %d: %q", code, body)
	}
	// The ticket page lists it, as the clone has the ticket.
	e.user.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "SPD-1", Status: "todo", Sprint: "1", Body: "![shot](" + shot + ")\n"})
	res, body := get(t, e.ts.URL+"/api/tickets/SPD-1")
	if res.StatusCode != 200 || !strings.Contains(string(body), `"path":"`+shot+`","name":"shot.png","size":16,"image":true,"missing":false`) {
		t.Errorf("status %d: %s", res.StatusCode, body)
	}
}

func TestTheWorktreesCopyWinsOnceItsPushed(t *testing.T) {
	e := setupMove(t, nil)
	rel := e.cloneFile(t, "mine\n", "notes.txt")
	// The branch has its own copy at that path, which is the one served.
	testrepo.PushFrom(t, e.bare, "tickets/"+rel, "pushed\n", "elsewhere: notes.txt")
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	if code, body := e.file(t, rel); code != 200 || body != "pushed\n" {
		t.Errorf("status %d: %q, want the branch's copy", code, body)
	}
}

func TestTheClonesFilesThatArentServed(t *testing.T) {
	for name, setup := range map[string]func(t *testing.T, e *moveEnv) string{
		"content that doesn't match its hash": func(t *testing.T, e *moveEnv) string {
			rel := keptAt("mine\n", "notes.txt")
			e.user.WriteFile("tickets/"+rel, "changed since\n")
			return rel
		},
		"a clone on another branch": func(t *testing.T, e *moveEnv) string {
			e.user.Git("checkout", "-q", "-b", "spike")
			return e.cloneFile(t, "mine\n", "notes.txt")
		},
		"a symlink out of the tickets dir": func(t *testing.T, e *moveEnv) string {
			outside := filepath.Join(t.TempDir(), "secret")
			if err := os.WriteFile(outside, []byte("mine\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			rel := keptAt("mine\n", "notes.txt")
			link := filepath.Join(e.user.Dir, "tickets", filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, link); err != nil {
				t.Fatal(err)
			}
			return rel
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := setupMove(t, nil)
			rel := setup(t, e)
			if code, body := e.file(t, rel); code != 404 {
				t.Errorf("status %d: %q, want a 404", code, body)
			}
		})
	}
}
