package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// sent is a file as the page sends it, kept at its content's path.
func sent(content, name string) attachFile {
	return attachFile{Path: keptAt(content, name), Data: []byte(content)}
}

// editWithFiles posts an edit of SPD-3's body, from rich's, with files.
func (e *moveEnv) editWithFiles(t *testing.T, to string, files ...attachFile) (int, moveResponse) {
	t.Helper()
	return e.post(t, "/api/tickets/SPD-3/edit", map[string]any{"field": "body", "from": "Body.\n", "to": to, "files": files})
}

// post posts v as JSON to path and decodes the answer.
func (e *moveEnv) post(t *testing.T, path string, v any) (int, moveResponse) {
	t.Helper()
	body, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	res, data := doBody(t, "POST", e.ts.URL+path, strings.NewReader(string(body)))
	var out moveResponse
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return res.StatusCode, out
}

// committed is the subject of the remote's last commit, and the files it changed.
func (e *moveEnv) committed(t *testing.T) (subject string, files []string) {
	t.Helper()
	out := testrepo.Git(t, e.bare, "show", "--name-only", "--format=%s", "main")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for _, l := range lines[1:] {
		if l != "" {
			files = append(files, l)
		}
	}
	slices.Sort(files)
	return lines[0], files
}

func TestEditTheBodyWithFiles(t *testing.T) {
	e := setupEdit(t)
	shot, log := sent(pngData, "shot.png"), sent("line 1\n", "build.log")
	to := "See ![shot](" + shot.Path + ") and [build.log](" + log.Path + ")."
	if code, res := e.editWithFiles(t, to, shot, log); code != 200 || !res.Pushed {
		t.Fatalf("status %d: %+v", code, res)
	}
	subject, files := e.committed(t)
	if subject != "SPD-3: edit the body, attach 2 files" {
		t.Errorf("commit %q", subject)
	}
	want := []string{"tickets/SPD-3.md", "tickets/" + log.Path, "tickets/" + shot.Path}
	slices.Sort(want)
	if !slices.Equal(files, want) {
		t.Errorf("the commit has %v, want %v", files, want)
	}
	if got := e.remote(t, "tickets/"+log.Path); got != "line 1" {
		t.Errorf("the remote's log: %q", got)
	}
	if got := e.remote(t, "tickets/SPD-3.md"); !strings.Contains(got, to) {
		t.Errorf("the remote's SPD-3:\n%s", got)
	}
	// The board serves them at once.
	if res, body := get(t, e.ts.URL+"/api/files/"+shot.Path); res.StatusCode != 200 || string(body) != pngData {
		t.Errorf("status %d: %q", res.StatusCode, body)
	}
}

func TestEditLeavesOutAFileTheBodyDoesntLinkTo(t *testing.T) {
	e := setupEdit(t)
	kept, dropped := sent("kept\n", "kept.log"), sent("dropped\n", "dropped.log")
	code, res := e.editWithFiles(t, "[kept.log]("+kept.Path+")", kept, dropped, kept)
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	subject, files := e.committed(t)
	if subject != "SPD-3: edit the body, attach 1 file" {
		t.Errorf("commit %q", subject)
	}
	if want := []string{"tickets/SPD-3.md", "tickets/" + kept.Path}; !slices.Equal(files, want) {
		t.Errorf("the commit has %v, want %v", files, want)
	}
	if _, err := os.Stat(filepath.Join(e.s.Worktree().Dir, "tickets", dropped.Path)); !os.IsNotExist(err) {
		t.Errorf("the file the body doesn't link to was written: %v", err)
	}
}

func TestEditDoesntWriteAFileThatsThereAlready(t *testing.T) {
	e := setupEdit(t)
	log := sent("line 1\n", "build.log")
	testrepo.PushFrom(t, e.bare, "tickets/"+log.Path, "line 1\n", "elsewhere: build.log")
	if code, res := e.editWithFiles(t, "[build.log]("+log.Path+")", log); code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	subject, files := e.committed(t)
	if subject != "SPD-3: edit the body" || !slices.Equal(files, []string{"tickets/SPD-3.md"}) {
		t.Errorf("commit %q with %v, want only the body", subject, files)
	}
}

func TestBadFilesAreRefused(t *testing.T) {
	big := strings.Repeat("x", maxFileSize+1)
	mismatched := sent("mine\n", "mine.log")
	mismatched.Data = []byte("not mine\n")
	for name, c := range map[string]struct {
		files []attachFile
		want  string
	}{
		"over 5 MB":                  {[]attachFile{sent(big, "big.log")}, "more than the 5.0 MB"},
		"a path that isn't its hash": {[]attachFile{mismatched}, "doesn't match its content"},
		"another folder":             {[]attachFile{{Path: "other/x.log", Data: []byte("x")}}, "isn't where"},
		"a name outside the pattern": {[]attachFile{{Path: keptAt("x", "a b.log"), Data: []byte("x")}}, "isn't where"},
		"too many in all": {func() (fs []attachFile) {
			for i := range 5 {
				fs = append(fs, sent(big[:maxFileSize-i], "f.log"))
			}
			return fs
		}(), "more than"},
	} {
		t.Run(name, func(t *testing.T) {
			e := setupEdit(t)
			before := e.remoteLog(t)
			to := "Files:"
			for _, f := range c.files {
				to += " [f](" + f.Path + ")"
			}
			code, res := e.editWithFiles(t, to, c.files...)
			if code != 400 || !strings.Contains(res.Error, c.want) {
				t.Errorf("status %d: %+v; want a 400 that says %q", code, res, c.want)
			}
			if after := e.remoteLog(t); after != before {
				t.Errorf("a commit went out:\n%s", after)
			}
		})
	}
	t.Run("with an edit that isn't of the body", func(t *testing.T) {
		e := setupEdit(t)
		code, res := e.post(t, "/api/tickets/SPD-3/edit", map[string]any{"field": "title", "from": "A ticket", "to": "B", "files": []attachFile{sent("x", "x.log")}})
		if code != 400 || !strings.Contains(res.Error, "files go with an edit of the body") {
			t.Errorf("status %d: %+v", code, res)
		}
	})
}

func TestConflictingBodyEditWritesNoFiles(t *testing.T) {
	e := setupEdit(t)
	testrepo.PushFrom(t, e.bare, "tickets/SPD-3.md", strings.Replace(rich, "Body.\n", "Theirs.\n", 1), "elsewhere: SPD-3 body")
	log := sent("line 1\n", "build.log")
	if code, res := e.editWithFiles(t, "[build.log]("+log.Path+")", log); code != 409 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if _, err := os.Stat(filepath.Join(e.s.Worktree().Dir, "tickets", log.Path)); !os.IsNotExist(err) {
		t.Errorf("the file was written: %v", err)
	}
}

func TestCheckerStoppingAnEditTakesItsFilesBack(t *testing.T) {
	e := setupMove(t, map[string]string{"SPRINTDOWN_REQUIRED_TEXT": "**Done when:**"})
	done := strings.Replace(rich, "Body.\n", "**Done when:** it works.\n", 1)
	testrepo.PushFrom(t, e.bare, "tickets/SPD-3.md", done, "elsewhere: SPD-3")
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	log := sent("line 1\n", "build.log")
	code, res := e.post(t, "/api/tickets/SPD-3/edit", map[string]any{
		"field": "body", "from": "**Done when:** it works.\n", "to": "[build.log](" + log.Path + ")", "files": []attachFile{log},
	})
	if code != 422 {
		t.Fatalf("status %d: %+v; want the checker to stop it", code, res)
	}
	dir := filepath.Join(e.s.Worktree().Dir, "tickets", filepath.Dir(log.Path))
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the file's folder is left: %v", err)
	}
}

func TestCreateWithFiles(t *testing.T) {
	e := setupMove(t, nil)
	shot, unlinked := sent(pngData, "pasted.png"), sent("x\n", "x.log")
	code, res := e.post(t, "/api/tickets", map[string]any{
		"title": "With a screenshot", "status": "todo", "sprint": "1",
		"body": "![pasted](" + shot.Path + ")", "files": []attachFile{shot, unlinked},
	})
	if code != 201 || !res.Pushed || res.Ticket == nil || res.Ticket.ID != "SPD-3" {
		t.Fatalf("status %d: %+v", code, res)
	}
	subject, files := e.committed(t)
	if subject != `SPD-3: new ticket "With a screenshot", attach 1 file` {
		t.Errorf("commit %q", subject)
	}
	if want := []string{"tickets/SPD-3.md", "tickets/" + shot.Path}; !slices.Equal(files, want) {
		t.Errorf("the commit has %v, want %v", files, want)
	}
}

func TestCreateThatLosesItsIDKeepsItsFiles(t *testing.T) {
	e := setupMove(t, nil)
	raced := false
	e.s.beforePush = func() {
		if !raced {
			raced = true
			testrepo.PushFrom(t, e.bare, "tickets/SPD-3.md", ticket("SPD-3", "todo", "1").Render(), "elsewhere: SPD-3")
		}
	}
	log := sent("line 1\n", "build.log")
	code, res := e.post(t, "/api/tickets", map[string]any{
		"title": "Mine", "status": "todo", "sprint": "1", "body": "[build.log](" + log.Path + ")", "files": []attachFile{log},
	})
	if code != 201 || res.Ticket == nil || res.Ticket.ID != "SPD-4" || res.IDTaken != "SPD-3" {
		t.Fatalf("status %d: %+v; want SPD-4, with SPD-3 taken", code, res)
	}
	subject, files := e.committed(t)
	if subject != `SPD-4: new ticket "Mine", attach 1 file` {
		t.Errorf("commit %q", subject)
	}
	if want := []string{"tickets/SPD-4.md", "tickets/" + log.Path}; !slices.Equal(files, want) {
		t.Errorf("the commit has %v, want %v", files, want)
	}
}

func TestCreateRefusesBadFiles(t *testing.T) {
	e := setupMove(t, nil)
	f := sent("mine\n", "mine.log")
	f.Data = []byte("other\n")
	code, res := e.post(t, "/api/tickets", map[string]any{
		"title": "Mine", "status": "todo", "sprint": "1", "body": "[x](" + f.Path + ")", "files": []attachFile{f},
	})
	if code != 400 || !strings.Contains(res.Error, "doesn't match its content") {
		t.Errorf("status %d: %+v", code, res)
	}
}
