package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// repoFile gets the file at rel in the repo from the board, with method.
func repoFile(t *testing.T, url, method, rel string) (*http.Response, string) {
	t.Helper()
	res, body := do(t, method, url+"/api/repo/"+rel)
	return res, string(body)
}

// repoRendered gets the markdown file at rel in the repo rendered, and its HTML.
func repoRendered(t *testing.T, url, rel string) (int, string) {
	t.Helper()
	res, body := get(t, url+"/api/repo/"+rel+"?rendered")
	var ans struct {
		HTML string `json:"html"`
	}
	_ = json.Unmarshal(body, &ans)
	return res.StatusCode, ans.HTML
}

const rollout = "---\ntitle: Rollout\n---\n\n# Rollout\n\n## Steps\n\n" +
	"See [the next plan](next.md#steps), [SPD-1's plan](../../tickets/SPD-1.md#plan), " +
	"[the design](../design.md) and [the top](#rollout).\n\n![the flow](flow.png)\n"

// pushDocs commits files in the user's clone, pushes them and has the board pull.
func (e *moveEnv) pushDocs(t *testing.T, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		e.user.WriteFile(rel, content)
		e.user.Git("add", rel)
	}
	e.user.Git("commit", "-q", "-m", "docs")
	e.user.Git("push", "-q", "origin", "main")
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
}

func TestServesACommittedFileElsewhereInTheRepo(t *testing.T) {
	e := setupMove(t, nil)
	e.pushDocs(t, map[string]string{
		"docs/plans/rollout.md": rollout,
		"docs/plans/flow.png":   pngData,
		"docs/build.log":        "line 1\n",
		"docs/my plan.md":       "# Mine\n",
		"docs/bin/run.sh":       "#!/bin/sh\n",
	})
	e.user.Git("update-index", "--chmod=+x", "docs/bin/run.sh")
	e.user.Git("commit", "-q", "-m", "executable")
	e.user.Git("push", "-q", "origin", "main")
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}

	// A markdown file rendered, as a body is, with its links from its folder
	// and its parts named, and its frontmatter left out.
	code, html := repoRendered(t, e.ts.URL, "docs/plans/rollout.md")
	if code != 200 {
		t.Fatalf("rendered: status %d", code)
	}
	for _, want := range []string{
		`<h1 id="user-content-rollout">Rollout</h1>`,
		`<h2 id="user-content-steps">Steps</h2>`,
		`<a href="#/repo/docs/plans/next.md#steps" data-repo-file="docs/plans/next.md">the next plan</a>`,
		`<a href="#/ticket/SPD-1#plan">SPD-1's plan</a>`,
		`<a href="#/repo/docs/design.md" data-repo-file="docs/design.md">the design</a>`,
		`<a href="#rollout">the top</a>`,
		`<img src="" alt="the flow" data-repo-file="docs/plans/flow.png">`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("rendered lacks %s:\n%s", want, html)
		}
	}
	if strings.Contains(html, "title:") {
		t.Errorf("the frontmatter shows: %s", html)
	}
	if code, html := repoRendered(t, e.ts.URL, "docs/my%20plan.md"); code != 200 || !strings.Contains(html, "Mine") {
		t.Errorf("a name with a space: status %d: %s", code, html)
	}

	// As it is, a markdown file downloads, as any file that isn't a shown image.
	for rel, want := range map[string]string{"docs/plans/rollout.md": rollout, "docs/build.log": "line 1\n", "docs/bin/run.sh": "#!/bin/sh\n"} {
		res, body := repoFile(t, e.ts.URL, "GET", rel)
		if res.StatusCode != 200 || body != want {
			t.Errorf("%s: status %d: %q", rel, res.StatusCode, body)
		}
		name := filepath.Base(rel)
		if got := res.Header.Get("Content-Disposition"); got != `attachment; filename=`+name && got != `attachment; filename="`+name+`"` {
			t.Errorf("%s: Content-Disposition %q", rel, got)
		}
		if res.Header.Get("Content-Type") != "application/octet-stream" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: headers %v", rel, res.Header)
		}
	}
	res, body := repoFile(t, e.ts.URL, "GET", "docs/plans/flow.png")
	if res.StatusCode != 200 || body != pngData || res.Header.Get("Content-Type") != "image/png" || res.Header.Get("Content-Disposition") != "" {
		t.Errorf("an image: status %d, headers %v", res.StatusCode, res.Header)
	}
	// HEAD, as the page asks whether a link's file is there.
	res, body = repoFile(t, e.ts.URL, "HEAD", "docs/build.log")
	if res.StatusCode != 200 || body != "" || res.ContentLength != int64(len("line 1\n")) {
		t.Errorf("HEAD: status %d, length %d: %q", res.StatusCode, res.ContentLength, body)
	}
	// Only a markdown file is rendered.
	if code, _ := repoRendered(t, e.ts.URL, "docs/build.log"); code != http.StatusUnsupportedMediaType {
		t.Errorf("a log rendered: status %d", code)
	}
	// The token guards it, as the rest of the API.
	req, _ := http.NewRequest("GET", e.ts.URL+"/api/repo/docs/build.log", nil)
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Errorf("without the token: %v %v", res, err)
	}
}

func TestServesAFileCommittedInTheCloneNotPushed(t *testing.T) {
	e := setupMove(t, nil)
	e.user.WriteFile("docs/draft.md", "# Draft\n")
	e.user.Git("add", "docs/draft.md")
	e.user.Git("commit", "-q", "-m", "draft")
	if code, html := repoRendered(t, e.ts.URL, "docs/draft.md"); code != 200 || !strings.Contains(html, "Draft") {
		t.Errorf("status %d: %s", code, html)
	}
	// Not once the clone is on another branch, where none of its changes show.
	e.user.Git("checkout", "-q", "-b", "spike")
	if code, _ := repoRendered(t, e.ts.URL, "docs/draft.md"); code != 404 {
		t.Errorf("on another branch: status %d", code)
	}
}

func TestServesTheCommittedCopyNotAnEdit(t *testing.T) {
	e := setupMove(t, nil)
	e.pushDocs(t, map[string]string{"docs/notes.md": "# Committed\n"})
	e.user.WriteFile("docs/notes.md", "# Edited\n")
	res, body := repoFile(t, e.ts.URL, "GET", "docs/notes.md")
	if res.StatusCode != 200 || body != "# Committed\n" {
		t.Errorf("status %d: %q", res.StatusCode, body)
	}
}

func TestRepoFilesThatArentServed(t *testing.T) {
	e := setupMove(t, nil)
	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(e.user.Dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	for link, to := range map[string]string{"docs/out.md": outside, "docs/in.md": "plan.md"} {
		if err := os.Symlink(to, filepath.Join(e.user.Dir, filepath.FromSlash(link))); err != nil {
			t.Fatal(err)
		}
		e.user.Git("add", link)
	}
	e.pushDocs(t, map[string]string{".gitignore": ".env\n", "docs/plan.md": "# Plan\n", "docs/sub/a.md": "# A\n"})
	e.user.WriteFile(".env", "TOKEN=secret\n")
	e.user.WriteFile("docs/untracked.md", "# Untracked\n")

	for _, rel := range []string{
		".env",              // ignored
		"docs/untracked.md", // never added
		"docs/out.md",       // a symlink out of the repo
		"docs/in.md",        // a symlink, even to a file in it
		"docs",              // folders
		"docs/sub",
		"docs/sub/",
		"docs/nothing.md",
		"docs/%2E%2E/docs/plan.md", // not a clean path
		"%2E%2E%2Fsecret",          // out of the repo
		"%2Fetc%2Fpasswd",
		"docs/plan.md%00",
		"docs/*.md", // a path, not a pattern
		"docs/[p]lan.md",
	} {
		for _, method := range []string{"GET", "HEAD"} {
			if res, body := repoFile(t, e.ts.URL, method, rel); res.StatusCode != 404 || strings.Contains(body, "mine\n") || strings.Contains(body, "TOKEN=") {
				t.Errorf("%s %s: status %d: %q", method, rel, res.StatusCode, body)
			}
		}
		if code, _ := repoRendered(t, e.ts.URL, rel); code != 404 {
			t.Errorf("%s rendered: status %d", rel, code)
		}
	}
	// The file the symlink points to is served, as itself.
	if code, _ := repoRendered(t, e.ts.URL, "docs/plan.md"); code != 200 {
		t.Errorf("docs/plan.md: status %d", code)
	}
}

func TestAReadOnlyBoardServesTheClonesCommittedFiles(t *testing.T) {
	testrepo.IsolateGit(t)
	r := testrepo.New(t).Sprints(sprintsYAML)
	r.Ticket(ticket("SPD-1", "todo", "1"))
	r.WriteFile("docs/plan.md", "# Plan\n")
	r.InitGit()
	r.WriteFile("docs/plan.md", "# Edited\n")
	r.WriteFile("docs/new.md", "# New\n")
	_, ts := start(t, r.Dir, "2026-11-10")
	if code, html := repoRendered(t, ts.URL, "docs/plan.md"); code != 200 || !strings.Contains(html, ">Plan<") {
		t.Errorf("committed: status %d: %s", code, html)
	}
	if code, _ := repoRendered(t, ts.URL, "docs/new.md"); code != 404 {
		t.Errorf("not committed: status %d", code)
	}
}

func TestRepoFilesWithTheTicketsRepoBelowTheGitRoot(t *testing.T) {
	e := setupBelowTheGitRoot(t)
	e.pushDocs(t, map[string]string{"board/docs/plan.md": "# Plan\n", "README.md": "# Top\n"})
	// Paths are in the tickets repo, board/, as its tickets' links are.
	if code, html := repoRendered(t, e.ts.URL, "docs/plan.md"); code != 200 || !strings.Contains(html, ">Plan<") {
		t.Errorf("docs/plan.md: status %d: %s", code, html)
	}
	for _, rel := range []string{"board/docs/plan.md", "README.md", "%2E%2E%2FREADME.md"} {
		if code, _ := repoRendered(t, e.ts.URL, rel); code != 404 {
			t.Errorf("%s: status %d", rel, code)
		}
	}
	// A clone's commit not pushed yet, too.
	e.user.WriteFile("board/docs/draft.md", "# Draft\n")
	e.user.Git("add", "board/docs/draft.md")
	e.user.Git("commit", "-q", "-m", "draft")
	if code, _ := repoRendered(t, e.ts.URL, "docs/draft.md"); code != 200 {
		t.Errorf("docs/draft.md, not pushed: status %d", code)
	}
}
