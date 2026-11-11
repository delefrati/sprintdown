package server

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"sprintdown/internal/module"
	testecho "sprintdown/internal/modules/test-echo"
	"sprintdown/internal/testrepo"
)

// The server's tests always have the test-echo module, whatever the build's
// tags, so they test the host. cmd/sprintdown's tests check that a build
// without a module has no trace of it.

func TestModuleRoutesOnlyWhileSwitchedOn(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	r.Ticket(ticket("SPD-1", "todo", "1"))
	_, ts := startEnv(t, testrepo.RepoEnv(r.Dir), "2026-11-10")
	url := ts.URL + "/api/mod/test-echo/ticket/SPD-1"

	if res, body := get(t, url); res.StatusCode != http.StatusNotFound || !strings.Contains(string(body), "module test-echo is off") {
		t.Errorf("off: status %d, %s; want 404", res.StatusCode, body)
	}
	if b := board(t, ts); b.Modules != nil || b.ModulesMessage != "" {
		t.Errorf("off: modules %v, message %q", b.Modules, b.ModulesMessage)
	}

	touch(t, r, "sprintdown.yml", "modules: [test-echo]\n")
	res, body := get(t, url)
	var got struct{ ID, Title string }
	if res.StatusCode != 200 || json.Unmarshal(body, &got) != nil || got.ID != "SPD-1" || got.Title == "" {
		t.Errorf("on: status %d, %s", res.StatusCode, body)
	}
	if b := board(t, ts); !reflect.DeepEqual(b.Modules, []string{"test-echo"}) || b.ModulesMessage != "" {
		t.Errorf("on: modules %v, message %q", b.Modules, b.ModulesMessage)
	}
	// A path the module doesn't have, and a module there isn't.
	if res, _ := get(t, ts.URL+"/api/mod/test-echo/nothing"); res.StatusCode != http.StatusNotFound {
		t.Errorf("unknown path: status %d, want 404", res.StatusCode)
	}
	if res, _ := get(t, ts.URL+"/api/mod/nothing/ticket/SPD-1"); res.StatusCode != http.StatusNotFound {
		t.Errorf("unknown module: status %d, want 404", res.StatusCode)
	}

	// Behind the token, and the Host and Origin checks, like the rest of the API.
	req, _ := http.NewRequest("GET", url, nil)
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Errorf("no token: %v, %v; want 401", res.StatusCode, err)
	}
	if res, _ := get(t, url, "Origin", "https://elsewhere.example"); res.StatusCode != http.StatusForbidden {
		t.Errorf("another Origin: status %d, want 403", res.StatusCode)
	}
	if res, _ := get(t, url, "Host", "elsewhere.example"); res.StatusCode != http.StatusForbidden {
		t.Errorf("another Host: status %d, want 403", res.StatusCode)
	}

	// Switched off again, at once.
	touch(t, r, "sprintdown.yml", "modules: []\n")
	if res, _ := get(t, url); res.StatusCode != http.StatusNotFound {
		t.Errorf("off again: status %d, want 404", res.StatusCode)
	}
}

func TestAModuleNotInTheBuildIsNamed(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	r.Ticket(ticket("SPD-1", "todo", "1"))
	r.WriteFile("sprintdown.yml", "modules: [test-echo, pdf]\n")
	_, ts := startEnv(t, testrepo.RepoEnv(r.Dir), "2026-11-10")

	b := board(t, ts)
	if !reflect.DeepEqual(b.Modules, []string{"test-echo"}) {
		t.Errorf("modules %v, want only the built-in one", b.Modules)
	}
	if want := "module pdf isn't in this build of sprintdown, so it's off"; b.ModulesMessage != want {
		t.Errorf("message %q, want %q", b.ModulesMessage, want)
	}
	if len(b.Tickets) != 1 || b.Error != "" {
		t.Errorf("the board doesn't work without it: %d tickets, error %q", len(b.Tickets), b.Error)
	}
}

func TestModulesMessage(t *testing.T) {
	for _, tc := range []struct {
		setting []string
		want    string
	}{
		{nil, ""},
		{[]string{"test-echo"}, ""},
		{[]string{"a", "test-echo", "a"}, "module a isn't in this build of sprintdown, so it's off"},
		{[]string{"a", "b"}, "modules a and b aren't in this build of sprintdown, so they're off"},
		{[]string{"a", "b", "c"}, "modules a, b and c aren't in this build of sprintdown, so they're off"},
	} {
		if got := modulesMessage(tc.setting); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.setting, got, tc.want)
		}
	}
}

// setupModuleEdit is setupMove with test-echo switched on in the pushed
// settings.
func setupModuleEdit(t *testing.T) *moveEnv {
	t.Helper()
	e := setupMove(t, nil)
	testrepo.PushFrom(t, e.bare, "sprintdown.yml", "modules: [test-echo]\n", "elsewhere: switch on test-echo")
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	return e
}

// echoTitle posts a title edit to test-echo, which makes it with Host.Edit.
func (e *moveEnv) echoTitle(t *testing.T, id string, from, to string) (int, module.EditResult) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"from": from, "to": to})
	res, data := doBody(t, "POST", e.ts.URL+"/api/mod/test-echo/ticket/"+id+"/title", strings.NewReader(string(body)))
	var out module.EditResult
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return res.StatusCode, out
}

func TestAModuleEditsLikeThePage(t *testing.T) {
	e := setupModuleEdit(t)
	title := ticket("SPD-1", "todo", "1").Title

	code, res := e.echoTitle(t, "SPD-1", title, "Echoed")
	if code != 200 || res.Code != 200 || !res.Pushed || res.Commit == "" || res.Error != "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.remote(t, "tickets/SPD-1.md"); !strings.Contains(got, "title: \"Echoed\"\n") && !strings.Contains(got, "title: Echoed\n") {
		t.Errorf("the remote has:\n%s", got)
	}
	// The commit is the same as the page's, with a trailer naming the module.
	msg := testrepo.Git(t, e.bare, "log", "-1", "--format=%B", "main")
	want := "SPD-1: title \"" + title + "\" → Echoed\n\nSprintdown-Module: test-echo"
	if strings.TrimSpace(msg) != want {
		t.Errorf("commit message %q, want %q", msg, want)
	}
	if got := testrepo.Git(t, e.bare, "log", "-1", "--format=%(trailers:key=Sprintdown-Module,valueonly)", "main"); strings.TrimSpace(got) != testecho.Name {
		t.Errorf("git reads the trailer as %q", got)
	}

	// The same checks as the page's: a value that changed meanwhile is a
	// conflict, and nothing is committed.
	before := e.remoteLog(t)
	if code, res := e.echoTitle(t, "SPD-1", title, "Again"); code != http.StatusConflict || res.Code != http.StatusConflict || res.Commit != "" {
		t.Errorf("stale from: status %d, %+v; want 409", code, res)
	}
	if code, res := e.echoTitle(t, "SPD-9", "x", "y"); code != http.StatusNotFound || res.Error == "" {
		t.Errorf("no such ticket: status %d, %+v; want 404", code, res)
	}
	if code, _ := e.echoTitle(t, "SPD-1", "Echoed", "two\nlines"); code != http.StatusBadRequest {
		t.Errorf("two lines: status %d, want 400", code)
	}
	if after := e.remoteLog(t); after != before {
		t.Errorf("refused edits committed:\n%s", after)
	}

	// The page's own edits name no module.
	if code, res := e.edit(t, "SPD-1", "title", "Echoed", "By hand"); code != 200 {
		t.Fatalf("page's edit: status %d, %+v", code, res)
	}
	if msg := testrepo.Git(t, e.bare, "log", "-1", "--format=%B", "main"); strings.Contains(msg, module.Trailer) {
		t.Errorf("the page's commit names a module: %q", msg)
	}
}

// A module's edit that makes an epic ticket says which module made it too,
// as that change commits by another path.
func TestAModuleEditThatMakesAnEpicNamesTheModule(t *testing.T) {
	e := setupModuleEdit(t)
	res := moduleHost{e.s, testecho.Name}.Edit("SPD-1", "epic", nil, "filters")
	if res.Code != 200 || res.Error != "" {
		t.Fatalf("%+v", res)
	}
	msg := testrepo.Git(t, e.bare, "log", "-1", "--format=%B", "main")
	if !strings.HasSuffix(strings.TrimSpace(msg), "\n\nSprintdown-Module: test-echo") {
		t.Errorf("commit message %q", msg)
	}
}

func TestAModuleReadsTheBoard(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	r.Ticket(ticket("SPD-1", "todo", "1"))
	r.Ticket(ticket("SPD-2", "done", "1"))
	s, _ := startEnv(t, testrepo.RepoEnv(r.Dir), "2026-11-10")
	h := moduleHost{s, testecho.Name}

	b := h.Board()
	if b.Name == "" || len(b.Statuses) == 0 || len(b.Sprints) != 2 || len(b.Tickets) != 2 {
		t.Errorf("board %+v", b)
	}
	if tk, ok := h.Ticket("SPD-2"); !ok || tk.Status != "done" {
		t.Errorf("SPD-2: %+v, %v", tk, ok)
	}
	for _, id := range []string{"SPD-9", "../SPD-1", ""} {
		if _, ok := h.Ticket(id); ok {
			t.Errorf("%q: found", id)
		}
	}
	// While moves are off, an edit says why, and changes nothing.
	if res := h.Edit("SPD-1", "title", "x", "y"); res.Code != http.StatusServiceUnavailable || !strings.HasPrefix(res.Error, "edits are off") {
		t.Errorf("edit with moves off: %+v", res)
	}
}

// The Settings page shows the modules setting.
func TestSettingsHaveModules(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	r.WriteFile("sprintdown.yml", "modules: [test-echo, pdf]\n")
	_, ts := startEnv(t, testrepo.RepoEnv(r.Dir), "2026-11-10")
	_, body := get(t, ts.URL+"/api/settings")
	var got settingsJSON
	if err := json.Unmarshal(body, &got); err != nil || !reflect.DeepEqual(got.Modules, []string{"test-echo", "pdf"}) {
		t.Errorf("settings %s, %v", body, err)
	}
}
