package module

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// repoPkg is the import path of the repo's own packages.
const repoPkg = "sprintdown/"

// forbidden says why a module may not import pkg, a package of this repo, or
// "" when it may. self is the module's own package.
func forbidden(pkg, self string) string {
	switch {
	case pkg == repoPkg+"internal/server", strings.HasPrefix(pkg, repoPkg+"internal/server/"):
		return "the server's internals"
	case pkg == repoPkg+"internal/worktree":
		return "the worktree, which only the server writes through"
	case strings.HasPrefix(pkg, repoPkg+"internal/modules/") && pkg != self && !strings.HasPrefix(pkg, self+"/"):
		return "another module"
	}
	return ""
}

// imports is the packages of this repo that the Go files in dir import, test
// files too, whatever their build tags.
func imports(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range parsed.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if strings.HasPrefix(path, repoPkg) {
				out = append(out, path)
			}
		}
	}
	return out
}

// reaches is every package of this repo that pkg imports, directly or
// through others, each with the chain that reaches it.
func reaches(t *testing.T, root, pkg string) map[string]string {
	t.Helper()
	seen := map[string]string{}
	var walk func(p, chain string)
	walk = func(p, chain string) {
		for _, dep := range imports(t, filepath.Join(root, strings.TrimPrefix(p, repoPkg))) {
			if _, ok := seen[dep]; ok {
				continue
			}
			seen[dep] = chain + " → " + dep
			walk(dep, seen[dep])
		}
	}
	walk(pkg, pkg)
	return seen
}

// A module may use the host's packages, but never reach into the server or
// the worktree, or into another module, not even through a package between.
func TestModulesDontReachIn(t *testing.T) {
	root, _ := filepath.Abs("../..")
	for _, p := range reachingIn(t, root) {
		t.Error(p)
	}
}

// reachingIn is what the modules in root's internal/modules import that they
// may not, with the chain of imports to it.
func reachingIn(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	entries, err := os.ReadDir(filepath.Join(root, "internal/modules"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		self := repoPkg + "internal/modules/" + e.Name()
		var dirs []string
		_ = filepath.WalkDir(filepath.Join(root, "internal/modules", e.Name()), func(path string, d os.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				dirs = append(dirs, path)
			}
			return err
		})
		for _, dir := range dirs {
			rel, _ := filepath.Rel(root, dir)
			pkg := repoPkg + filepath.ToSlash(rel)
			for dep, chain := range reaches(t, root, pkg) {
				if why := forbidden(dep, self); why != "" {
					out = append(out, fmt.Sprintf("module %s imports %s, %s: %s", e.Name(), dep, why, chain))
				}
			}
		}
	}
	return out
}

// The check finds a module that reaches in, directly or not, and lets one
// that doesn't be.
func TestTheImportCheckWorks(t *testing.T) {
	root := t.TempDir()
	write := func(rel, src string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("internal/tickets/t.go", "package tickets\n")
	write("internal/helper/h.go", "package helper\nimport _ \"sprintdown/internal/worktree\"\n")
	write("internal/worktree/w.go", "package worktree\n")
	write("internal/server/s.go", "package server\n")
	write("internal/modules/good/g.go", "package good\nimport (\n_ \"sprintdown/internal/tickets\"\n_ \"sprintdown/internal/modules/good/part\"\n)\n")
	write("internal/modules/good/part/p.go", "package part\n")
	write("internal/modules/direct/d_test.go", "package direct\nimport _ \"sprintdown/internal/server\"\n")
	write("internal/modules/through/t.go", "package through\nimport _ \"sprintdown/internal/helper\"\n")
	write("internal/modules/other/o.go", "//go:build mod_x\n\npackage other\nimport _ \"sprintdown/internal/modules/good\"\n")

	got := strings.Join(reachingIn(t, root), "\n")
	for _, want := range []string{
		"module direct imports sprintdown/internal/server, the server's internals",
		"module through imports sprintdown/internal/worktree, the worktree, which only the server writes through: sprintdown/internal/modules/through → sprintdown/internal/helper → sprintdown/internal/worktree",
		"module other imports sprintdown/internal/modules/good, another module",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "module good ") {
		t.Errorf("good was refused:\n%s", got)
	}
}
