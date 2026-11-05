// Package testrepo builds throwaway ticket repos for tests.
//
// The sprintdown repo holds no ticket files, so every test writes the files it
// needs into a temporary folder with this package. It can also turn that folder
// into a git repo with a local bare repo as its origin.
package testrepo

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Identity used for every commit made through this package.
const (
	GitName  = "sprintdown test"
	GitEmail = "test@example.invalid"
)

// Repo is a ticket repo in a temporary folder that is removed when the test ends.
type Repo struct {
	t testing.TB

	// Dir is the repo root.
	Dir string
	// TicketsDir is where Ticket writes, relative to Dir. Defaults to "tickets".
	TicketsDir string
}

// New returns an empty repo in a fresh temporary folder.
func New(t testing.TB) *Repo {
	t.Helper()
	return &Repo{t: t, Dir: t.TempDir(), TicketsDir: "tickets"}
}

// WriteFile writes content to a path relative to Dir, creating parent folders.
// Use it directly for files that must be malformed.
func (r *Repo) WriteFile(rel, content string) *Repo {
	r.t.Helper()
	path := filepath.Join(r.Dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		r.t.Fatalf("testrepo: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		r.t.Fatalf("testrepo: %v", err)
	}
	return r
}

// Board writes .board.yml.
func (r *Repo) Board(yaml string) *Repo {
	r.t.Helper()
	return r.WriteFile(".board.yml", yaml)
}

// Sprints writes the sprints file at its default path, tickets/sprints.yml.
func (r *Repo) Sprints(yaml string) *Repo {
	r.t.Helper()
	return r.WriteFile("tickets/sprints.yml", yaml)
}

// Ticket describes a ticket file. Empty fields are left out of the frontmatter,
// so a test can build a ticket that is missing a required field.
type Ticket struct {
	ID        string
	Title     string
	Status    string
	Sprint    string // a sprint number or "backlog"
	Owner     string
	Points    string
	Epic      string
	DependsOn []string
	// Extra lines are added to the frontmatter as written, e.g. "labels: [ux]".
	Extra []string
	Body  string
}

// Ticket writes t to <TicketsDir>/<t.ID>.md.
func (r *Repo) Ticket(t Ticket) *Repo {
	r.t.Helper()
	if t.ID == "" {
		r.t.Fatalf("testrepo: Ticket needs an ID to name the file; use WriteFile for other cases")
	}
	return r.WriteFile(r.TicketsDir+"/"+t.ID+".md", t.Render())
}

// Render returns the ticket file content.
func (t Ticket) Render() string {
	var b strings.Builder
	b.WriteString("---\n")
	field := func(key, value string) {
		if value != "" {
			fmt.Fprintf(&b, "%s: %s\n", key, value)
		}
	}
	field("id", t.ID)
	if t.Title != "" {
		field("title", fmt.Sprintf("%q", t.Title))
	}
	field("status", t.Status)
	field("sprint", t.Sprint)
	field("owner", t.Owner)
	field("points", t.Points)
	field("epic", t.Epic)
	if t.DependsOn != nil {
		field("depends_on", "["+strings.Join(t.DependsOn, ", ")+"]")
	}
	for _, line := range t.Extra {
		b.WriteString(line + "\n")
	}
	b.WriteString("---\n")
	if t.Body != "" {
		b.WriteString("\n" + t.Body + "\n")
	}
	return b.String()
}

// Git runs git in Dir and returns its trimmed output. The test fails if git fails.
func (r *Repo) Git(args ...string) string {
	r.t.Helper()
	return runGit(r.t, r.Dir, args...)
}

// InitGit turns Dir into a git repo on branch main and commits everything in it.
func (r *Repo) InitGit() *Repo {
	r.t.Helper()
	r.Git("init", "-q", "-b", "main")
	r.Git("add", "-A")
	r.Git("commit", "-q", "--allow-empty", "-m", "initial")
	return r
}

// WithRemote creates a local bare repo, adds it as origin and pushes main to it.
// It returns the bare repo's path. Call InitGit first.
func (r *Repo) WithRemote() string {
	r.t.Helper()
	bare := r.t.TempDir()
	runGit(r.t, bare, "init", "-q", "--bare", "-b", "main")
	r.Git("remote", "add", "origin", bare)
	r.Git("push", "-q", "-u", "origin", "main")
	return bare
}

// runGit runs git isolated from the user's own git config, so hooks, signing and
// templates on the developer's machine can't change test results.
func runGit(t testing.TB, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME="+GitName,
		"GIT_AUTHOR_EMAIL="+GitEmail,
		"GIT_COMMITTER_NAME="+GitName,
		"GIT_COMMITTER_EMAIL="+GitEmail,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("testrepo: git %s in %s: %v\n%s", strings.Join(args, " "), dir, err, out)
	}
	return strings.TrimSpace(string(out))
}
