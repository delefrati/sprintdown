package server

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// fakeGH is a script in gh's place that logs its arguments, one run per line, and
// runs body.
func fakeGH(t *testing.T, body string) (path, log string) {
	t.Helper()
	dir := t.TempDir()
	path, log = filepath.Join(dir, "gh"), filepath.Join(dir, "log")
	script := "#!/bin/sh\necho \"$*\" >> '" + log + "'\n" + body + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, log
}

// runs is what fakeGH logged, one entry per run.
func runs(t *testing.T, log string) []string {
	t.Helper()
	data, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

// repoOnRemote is a git repo with one ticket whose remote has this URL.
func repoOnRemote(t *testing.T, url string) *testrepo.Repo {
	t.Helper()
	testrepo.IsolateGit(t)
	r := testrepo.New(t).Sprints(sprintsYAML)
	r.Ticket(ticket("SPD-1", "todo", "1"))
	r.InitGit()
	r.Git("remote", "add", "origin", url)
	return r
}

// collaboratorsOf is /api/collaborators, which always answers 200.
func collaboratorsOf(t *testing.T, ts *httptest.Server) []string {
	t.Helper()
	res, body := get(t, ts.URL+"/api/collaborators")
	if res.StatusCode != 200 {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	var out struct {
		Collaborators []string `json:"collaborators"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if out.Collaborators == nil {
		t.Fatalf("collaborators isn't a list: %s", body)
	}
	return out.Collaborators
}

func TestCollaboratorsAsksGHAboutTheRemote(t *testing.T) {
	r := repoOnRemote(t, "git@github.com:acme/shop.git")
	s, ts := start(t, r.Dir, "2026-11-10")
	var log string
	s.gh, log = fakeGH(t, "printf 'ana\\nbo\\n'")
	if got := collaboratorsOf(t, ts); !reflect.DeepEqual(got, []string{"ana", "bo"}) {
		t.Errorf("collaborators %v", got)
	}
	want := []string{"api --hostname github.com --paginate repos/acme/shop/collaborators --jq .[].login"}
	if got := runs(t, log); !reflect.DeepEqual(got, want) {
		t.Errorf("gh ran as %q, want %q", got, want)
	}
}

// Once moves are on, the tickets are read from the worktree, which has the clone's
// remotes.
func TestCollaboratorsFromTheWorktree(t *testing.T) {
	r, _ := remoteRepo(t)
	s, ts := start(t, r.Dir, "2026-11-10")
	if err := s.OpenWorktree(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	r.Git("remote", "set-url", "origin", "https://github.com/acme/shop.git")
	s.gh, _ = fakeGH(t, "echo ana")
	if got := collaboratorsOf(t, ts); !reflect.DeepEqual(got, []string{"ana"}) {
		t.Errorf("collaborators %v", got)
	}
}

func TestCollaboratorsAreKeptForTheSession(t *testing.T) {
	r := repoOnRemote(t, "git@github.com:acme/shop.git")
	s, ts := start(t, r.Dir, "2026-11-10")
	var log string
	s.gh, log = fakeGH(t, "echo ana")
	collaboratorsOf(t, ts)
	if got := collaboratorsOf(t, ts); !reflect.DeepEqual(got, []string{"ana"}) {
		t.Errorf("second answer %v", got)
	}
	if got := runs(t, log); len(got) != 1 {
		t.Errorf("gh ran %d times, want once: %q", len(got), got)
	}

	// Another remote isn't the repo that answer was for.
	r.Git("remote", "set-url", "origin", "git@github.com:acme/other.git")
	collaboratorsOf(t, ts)
	if got := runs(t, log); len(got) != 2 || !strings.Contains(got[1], "repos/acme/other/") {
		t.Errorf("after the remote changed, gh ran as %q", got)
	}
}

// With gh missing, logged out or answering an error, there are just none, and the
// board has nothing to say about it.
func TestCollaboratorsLeftOutWhenGHCantAnswer(t *testing.T) {
	failing, _ := fakeGH(t, "echo 'HTTP 403: Must have push access' >&2; exit 1")
	tests := map[string]string{
		"missing": filepath.Join(t.TempDir(), "no-such-gh"),
		"failing": failing,
	}
	for name, gh := range tests {
		t.Run(name, func(t *testing.T) {
			r := repoOnRemote(t, "git@github.com:acme/shop.git")
			s, ts := start(t, r.Dir, "2026-11-10")
			s.gh = gh
			if got := collaboratorsOf(t, ts); len(got) != 0 {
				t.Errorf("collaborators %v, want none", got)
			}
			if b := board(t, ts); b.Error != "" || b.PullError != "" || len(b.Problems) != 0 {
				t.Errorf("the board shows something: %+v", b)
			}
		})
	}
}

// A failure isn't an answer: logging in to gh works with no restart.
func TestCollaboratorsAskedAgainAfterAFailure(t *testing.T) {
	r := repoOnRemote(t, "git@github.com:acme/shop.git")
	s, ts := start(t, r.Dir, "2026-11-10")
	s.gh, _ = fakeGH(t, "exit 1")
	collaboratorsOf(t, ts)
	s.gh, _ = fakeGH(t, "echo ana")
	if got := collaboratorsOf(t, ts); !reflect.DeepEqual(got, []string{"ana"}) {
		t.Errorf("collaborators %v", got)
	}
}

func TestCollaboratorsNeverAskGHAboutAnotherHost(t *testing.T) {
	r := repoOnRemote(t, "git@git.example.test:acme/shop.git")
	s, ts := start(t, r.Dir, "2026-11-10")
	var log string
	s.gh, log = fakeGH(t, "echo ana")
	if got := collaboratorsOf(t, ts); len(got) != 0 {
		t.Errorf("collaborators %v, want none", got)
	}
	if got := runs(t, log); got != nil {
		t.Errorf("gh ran as %q", got)
	}
}

func TestCollaboratorsWithoutARemote(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	r.Ticket(ticket("SPD-1", "todo", "1"))
	s, ts := start(t, r.Dir, "2026-11-10")
	var log string
	s.gh, log = fakeGH(t, "echo ana")
	if got := collaboratorsOf(t, ts); len(got) != 0 {
		t.Errorf("collaborators %v, want none", got)
	}
	if got := runs(t, log); got != nil {
		t.Errorf("gh ran as %q", got)
	}
}

func TestCollaboratorsNeedTheToken(t *testing.T) {
	r := repoOnRemote(t, "git@github.com:acme/shop.git")
	_, ts := start(t, r.Dir, "2026-11-10")
	res, err := ts.Client().Get(ts.URL + "/api/collaborators")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Errorf("status %d, want 401", res.StatusCode)
	}
}

func TestGithubRepo(t *testing.T) {
	for url, want := range map[string]string{
		"git@github.com:acme/shop.git":              "acme/shop",
		"git@github.com:acme/shop":                  "acme/shop",
		"github.com:acme/shop.git":                  "acme/shop",
		"https://github.com/acme/shop.git":          "acme/shop",
		"https://github.com/acme/shop":              "acme/shop",
		"https://github.com/acme/shop/":             "acme/shop",
		"https://me:secret@github.com/acme/shop":    "acme/shop",
		"ssh://git@github.com/acme/shop.git":        "acme/shop",
		"ssh://git@github.com:22/acme/shop.git":     "acme/shop",
		"https://GitHub.com/Acme/shop.js.git":       "Acme/shop.js",
		"https://git.example.test/acme/shop.git":    "",
		"https://github.com.example.test/acme/shop": "",
		"https://example.test/github.com/acme/shop": "",
		"git@github.example.test:acme/shop.git":     "",
		"/srv/git/shop.git":                         "",
		"https://github.com/acme":                   "",
		"https://github.com/acme/shop/more":         "",
		"https://github.com/acme/..":                "",
		"https://github.com/acme/.":                 "",
		"https://github.com/acme/a?b":               "",
		"":                                          "",
	} {
		if got := githubRepo(url); got != want {
			t.Errorf("githubRepo(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestBoardHasThePeople(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML).Board("people: [ana, bo]\n")
	r.Ticket(ticket("SPD-1", "todo", "1"))
	_, ts := start(t, r.Dir, "2026-11-10")
	b := board(t, ts)
	if !reflect.DeepEqual(b.People, []string{"ana", "bo"}) || b.Names != nil {
		t.Errorf("people %v, names %v", b.People, b.Names)
	}
}

// The people setting's names come with the board, by handle, and its handles
// keep their order.
func TestBoardHasThePeoplesNames(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML).Board("people:\n  - zed\n  - ana: Ana Lee\n  - bo\n")
	r.Ticket(ticket("SPD-1", "todo", "1"))
	_, ts := start(t, r.Dir, "2026-11-10")
	b := board(t, ts)
	if !reflect.DeepEqual(b.People, []string{"zed", "ana", "bo"}) || !reflect.DeepEqual(b.Names, map[string]string{"ana": "Ana Lee"}) {
		t.Errorf("people %v, names %v", b.People, b.Names)
	}
}
