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

// Board writes sprintdown.yml.
func (r *Repo) Board(yaml string) *Repo {
	r.t.Helper()
	return r.WriteFile("sprintdown.yml", yaml)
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

// RepoEnv is a getenv for config.Load that points SPRINTDOWN_REPO at dir and
// leaves every other variable unset.
func RepoEnv(dir string) func(string) string {
	return func(k string) string {
		if k == "SPRINTDOWN_REPO" {
			return dir
		}
		return ""
	}
}

// SprintdownDocs returns the path of a sprintdown-docs checkout, for tests
// that run against the real tickets.
//
// If $SPRINTDOWN_DOCS is set, that is the checkout: a relative path counts from
// the module root, and the test fails if no tickets repo is there, since the
// variable was set on purpose. Otherwise it is the folder next to the module
// root, and the test is skipped when that isn't a tickets repo.
func SprintdownDocs(t testing.TB) string {
	t.Helper()
	root := moduleRoot(t)
	dir, set := os.LookupEnv("SPRINTDOWN_DOCS")
	switch {
	case !set || dir == "":
		dir = filepath.Join(root, "..", "sprintdown-docs")
		if _, err := os.Stat(filepath.Join(dir, "sprintdown.yml")); err != nil {
			t.Skipf("sprintdown-docs is not checked out next to sprintdown, at %s", dir)
		}
	default:
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(root, dir)
		}
		if _, err := os.Stat(filepath.Join(dir, "sprintdown.yml")); err != nil {
			t.Fatalf("SPRINTDOWN_DOCS: no tickets repo at %s: %v", dir, err)
		}
	}
	return dir
}

// moduleRoot is the folder of the go.mod above the test's working folder.
func moduleRoot(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("testrepo: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("testrepo: no go.mod above the test's folder")
		}
		dir = parent
	}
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

// PushFrom acts as someone else pushing to bare: it clones bare into a new
// temporary folder, writes content to rel, commits it with msg and pushes it to
// main.
func PushFrom(t testing.TB, bare, rel, content, msg string) {
	t.Helper()
	other := New(t)
	other.Git("clone", "-q", bare, ".")
	other.WriteFile(rel, content)
	other.Git("add", "-A")
	other.Git("commit", "-q", "-m", msg)
	other.Git("push", "-q", "origin", "main")
}

// Git runs git in dir, isolated like Repo.Git, and returns its trimmed output.
// Use it for folders that aren't a Repo, such as a second clone.
func Git(t testing.TB, dir string, args ...string) string {
	t.Helper()
	return runGit(t, dir, args...)
}

// gitEnv isolates git from the user's own git config, so hooks, signing and
// templates on the developer's machine can't change test results.
var gitEnv = []string{
	"GIT_CONFIG_GLOBAL=" + os.DevNull,
	"GIT_CONFIG_NOSYSTEM=1",
	"GIT_AUTHOR_NAME=" + GitName,
	"GIT_AUTHOR_EMAIL=" + GitEmail,
	"GIT_COMMITTER_NAME=" + GitName,
	"GIT_COMMITTER_EMAIL=" + GitEmail,
}

// IsolateGit sets the same isolation in the test's environment, for code under
// test that runs git itself. It uses t.Setenv, so the test can't be parallel.
func IsolateGit(t testing.TB) {
	t.Helper()
	for _, kv := range gitEnv {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
}

func runGit(t testing.TB, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), gitEnv...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("testrepo: git %s in %s: %v\n%s", strings.Join(args, " "), dir, err, out)
	}
	return strings.TrimSpace(string(out))
}
