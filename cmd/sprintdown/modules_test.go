package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	"sprintdown/internal/module"
	"sprintdown/internal/server"
	"sprintdown/internal/testrepo"
)

// These tests check this binary's modules: the ones its build tags link in,
// and no others, in the API and in the page it embeds. test.sh runs them with
// no modules and with every one, so each module is checked in and out of the
// build.

// moduleDirs is the modules in internal/modules, by name.
func moduleDirs(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir("../../internal/modules")
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

// builtIn is the modules linked into this binary, by name.
func builtIn() []string {
	var out []string
	for _, m := range module.All() {
		out = append(out, m.Name)
	}
	return out
}

// Each module has the file that links it in with its tag, and only it.
func TestEachModuleHasItsTagFile(t *testing.T) {
	for _, name := range moduleDirs(t) {
		tag := "mod_" + strings.ReplaceAll(name, "-", "_")
		data, err := os.ReadFile(tag + ".go")
		if err != nil {
			t.Errorf("module %s: no %s.go to link it in: %v", name, tag, err)
			continue
		}
		src := string(data)
		if !strings.HasPrefix(src, "//go:build "+tag+"\n") {
			t.Errorf("%s.go doesn't start with //go:build %s", tag, tag)
		}
		if !strings.Contains(src, `import _ "sprintdown/internal/modules/`+name+`"`) {
			t.Errorf("%s.go doesn't import the module's package", tag)
		}
	}
	for _, name := range builtIn() {
		if !slices.Contains(moduleDirs(t), name) {
			t.Errorf("module %s is built in but isn't in internal/modules", name)
		}
	}
}

// A module that isn't in the build has no trace in the API: the setting can
// name it, but the board doesn't list it, says it isn't in this build, and its
// routes answer 404 like any unknown path. One that is in the build works.
func TestTheAPIHasOnlyTheBuildsModules(t *testing.T) {
	all := moduleDirs(t)
	if len(all) == 0 {
		t.Skip("no modules in internal/modules")
	}
	built := builtIn()
	r := testrepo.New(t).Sprints("- number: 1\n  start: 2026-11-04\n  end: 2026-11-17\n")
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "A", Status: "todo", Sprint: "1"})
	r.WriteFile("sprintdown.yml", "modules: ["+strings.Join(all, ", ")+"]\n")
	s, err := server.New(nil, testrepo.RepoEnv(r.Dir))
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(nil)
	ts.Config.Handler = s.Handler(ts.Listener.Addr().String())
	ts.Start()
	defer ts.Close()
	get := func(path string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest("GET", ts.URL+path, nil)
		req.Header.Set(server.TokenHeader, s.Token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}

	_, body := get("/api/board")
	var b struct {
		Modules        []string `json:"modules"`
		ModulesMessage string   `json:"modules_message"`
	}
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(b.Modules, built) {
		t.Errorf("/api/board lists modules %v, want the built-in %v", b.Modules, built)
	}
	for _, name := range all {
		in := slices.Contains(built, name)
		if mentioned := strings.Contains(b.ModulesMessage, name); mentioned == in {
			t.Errorf("module %s, built in %v: message %q", name, in, b.ModulesMessage)
		}
	}
	if slices.Contains(all, "test-echo") {
		code, body := get("/api/mod/test-echo/ticket/SPD-1")
		want := http.StatusNotFound
		if slices.Contains(built, "test-echo") {
			want = http.StatusOK
		}
		if code != want {
			t.Errorf("test-echo's route: status %d, %s; want %d", code, body, want)
		}
	}
	if slices.Contains(all, "pdf") {
		code, body := get("/api/mod/pdf/ticket/SPD-1")
		want := http.StatusNotFound
		if slices.Contains(built, "pdf") {
			want = http.StatusOK
			if !strings.HasPrefix(body, "%PDF-") {
				t.Errorf("pdf's route doesn't answer a PDF: %.40q", body)
			}
		}
		if code != want {
			t.Errorf("pdf's route: status %d; want %d", code, want)
		}
	}
}

// A module's dependencies are linked in only with it: without the pdf module,
// the binary has neither its PDF library nor its fonts.
func TestThePDFModulesLibraryIsOnlyInItsBuild(t *testing.T) {
	if !slices.Contains(moduleDirs(t), "pdf") {
		t.Skip("no pdf module")
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		t.Skip("no build info")
	}
	in := slices.Contains(builtIn(), "pdf")
	for _, dep := range []string{"github.com/signintech/gopdf", "golang.org/x/image"} {
		linked := slices.ContainsFunc(info.Deps, func(m *debug.Module) bool { return m.Path == dep })
		if linked != in {
			t.Errorf("pdf built in %v, %s linked in %v", in, dep, linked)
		}
	}
}

// The page this binary embeds was built with the same modules: each module's
// page code registers it by name, so a module's name as a string, in any of
// the quotes the minifier picks, is in the page's scripts only when it's in
// the build.
func TestThePageHasOnlyTheBuildsModules(t *testing.T) {
	scripts, _ := filepath.Glob("../../internal/server/web/dist/assets/*.js")
	if len(scripts) == 0 {
		t.Skip("the page isn't built; ./test.sh builds it")
	}
	var page strings.Builder
	for _, f := range scripts {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		page.Write(data)
	}
	built := builtIn()
	for _, name := range moduleDirs(t) {
		in := slices.Contains(built, name)
		found := regexp.MustCompile("[\"'`]" + regexp.QuoteMeta(name) + "[\"'`]").MatchString(page.String())
		if found != in {
			t.Errorf("module %s: built into the binary %v, in the page %v; build the page and the binary with the same SPRINTDOWN_BUILD_MODULES", name, in, found)
		}
	}
	// test-echo's text is only in a page with it.
	if slices.Contains(moduleDirs(t), "test-echo") {
		if found := strings.Contains(page.String(), "Echo the title"); found != slices.Contains(built, "test-echo") {
			t.Errorf("test-echo's button label in the page: %v", found)
		}
	}
	// So is the pdf module's.
	if slices.Contains(moduleDirs(t), "pdf") {
		if found := strings.Contains(page.String(), "Download PDF"); found != slices.Contains(built, "pdf") {
			t.Errorf("pdf's button label in the page: %v", found)
		}
	}
}

// builtInCommands is the commands the binary has of its own, which no module
// may take.
var builtInCommands = []string{"serve", "stop", "ps", "list", "check", "import", "token", "version", "help"}

// No module is named like a command the binary has, so each module can have
// its own.
func TestNoModuleTakesACommandsName(t *testing.T) {
	for _, name := range moduleDirs(t) {
		if slices.Contains(builtInCommands, name) {
			t.Errorf("module %s has the name of one of sprintdown's commands", name)
		}
	}
}

// A module's command is there only in a build with the module: in the usage,
// in help and as a command. It reads the tickets repo's files, takes its own
// flags and the settings ones, and runs only while the setting switches the
// module on.
func TestAModulesCommandIsOnlyInItsBuild(t *testing.T) {
	if !slices.Contains(moduleDirs(t), "test-echo") {
		t.Skip("no test-echo module")
	}
	in := slices.Contains(builtIn(), "test-echo")
	r := testrepo.New(t).Sprints("- number: 1\n  start: 2026-11-04\n  end: 2026-11-17\n")
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "Fix the login", Status: "todo", Sprint: "1"})
	r.WriteFile("sprintdown.yml", "modules: [test-echo]\n")

	_, out, _ := runArgs("help")
	if listed := strings.Contains(out, "\n  test-echo print a ticket's title"); listed != in {
		t.Errorf("built in %v, in the usage %v:\n%s", in, listed, out)
	}
	code, out, errOut := runArgs("test-echo", "--repo", r.Dir, "SPD-1", "--board")
	if !in {
		if code != 2 || !strings.Contains(errOut, `unknown command "test-echo"`) {
			t.Errorf("without the module: exit %d, stdout %q, stderr %q", code, out, errOut)
		}
		return
	}
	if want := filepath.Base(r.Dir) + ": Fix the login\n"; code != 0 || out != want || errOut != "" {
		t.Errorf("exit %d, stdout %q, stderr %q; want %q", code, out, errOut, want)
	}
	if code, _, errOut := runArgs("test-echo", "--repo", r.Dir, "SPD-9"); code != 1 || !strings.Contains(errOut, "no ticket SPD-9") {
		t.Errorf("a missing ticket: exit %d, stderr %q", code, errOut)
	}
	if code, _, errOut := runArgs("test-echo", "--repo", r.Dir); code != 2 || !strings.Contains(errOut, "name one ticket") {
		t.Errorf("no argument: exit %d, stderr %q", code, errOut)
	}
	_, help, _ := runArgs("help", "test-echo")
	for _, want := range []string{"Usage: sprintdown test-echo [flags] ID", "-board", "-repo"} {
		if !strings.Contains(help, want) {
			t.Errorf("help has no %q:\n%s", want, help)
		}
	}

	r.WriteFile("sprintdown.yml", "statuses: [todo, done]\n")
	code, out, errOut = runArgs("test-echo", "--repo", r.Dir, "SPD-1")
	if code != 1 || out != "" || !strings.Contains(errOut, "the test-echo module is off; switch it on with modules: [test-echo] in "+filepath.Join(r.Dir, "sprintdown.yml")) {
		t.Errorf("switched off: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}
