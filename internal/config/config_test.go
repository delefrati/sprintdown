package config

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"sprintdown/internal/testrepo"
)

// env returns a getenv that reads from m only, so tests never see the real environment.
func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// flags parses args into a fresh flag set, as a command would.
func flags(t *testing.T, args ...string) *Flags {
	t.Helper()
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	f := AddFlags(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatalf("parse %v: %v", args, err)
	}
	return f
}

func mustLoad(t *testing.T, f *Flags, e map[string]string) *Config {
	t.Helper()
	c, err := Load(f, env(e))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func repoWith(t *testing.T, board string) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	if board != "" {
		r.Board(board)
	}
	return r
}

func TestDefaultsWithoutFile(t *testing.T) {
	r := repoWith(t, "")
	c := mustLoad(t, flags(t, "--repo", r.Dir), nil)

	want := Defaults()
	want.Repo = r.Dir
	want.File = filepath.Join(r.Dir, FileName)
	want.IDRegexp = c.IDRegexp
	if !reflect.DeepEqual(*c, want) {
		t.Errorf("got  %+v\nwant %+v", *c, want)
	}
	if !c.IDRegexp.MatchString("SPD-12") || c.IDRegexp.MatchString("SPD-x") || c.IDRegexp.MatchString("XSPD-1") {
		t.Errorf("default ID pattern %q is wrong", c.IDRegexp)
	}
}

func TestEmptyFileMeansDefaults(t *testing.T) {
	r := repoWith(t, "# nothing set\n")
	c := mustLoad(t, flags(t, "--repo", r.Dir), nil)
	if c.TicketsDir != "tickets" || c.Branch != "main" || c.Port != 0 {
		t.Errorf("got %+v", c)
	}
}

func TestFileSetsProjectSettings(t *testing.T) {
	r := repoWith(t, `tickets_dir: work
sprints_file: work/sprints.yml
id_prefix: ACME
statuses: [open, doing, closed]
done_statuses: [closed]
branch: tickets
remote: upstream
`)
	c := mustLoad(t, flags(t, "--repo", r.Dir), nil)

	if c.TicketsDir != "work" || c.SprintsFile != "work/sprints.yml" || c.IDPrefix != "ACME" ||
		c.Branch != "tickets" || c.Remote != "upstream" {
		t.Errorf("got %+v", c)
	}
	if !reflect.DeepEqual(c.Statuses, []string{"open", "doing", "closed"}) ||
		!reflect.DeepEqual(c.DoneStatuses, []string{"closed"}) {
		t.Errorf("statuses %v, done %v", c.Statuses, c.DoneStatuses)
	}
	if !c.IDRegexp.MatchString("ACME-7") || c.IDRegexp.MatchString("SPD-7") {
		t.Errorf("ID pattern %q should follow id_prefix", c.IDRegexp)
	}
}

func TestPartialFileKeepsOtherDefaults(t *testing.T) {
	r := repoWith(t, "id_prefix: ACME\n")
	c := mustLoad(t, flags(t, "--repo", r.Dir), nil)
	if c.IDPrefix != "ACME" || c.TicketsDir != "tickets" || len(c.Statuses) != 4 {
		t.Errorf("got %+v", c)
	}
}

func TestIDPatternOverridesPrefix(t *testing.T) {
	r := repoWith(t, "id_prefix: ACME\nid_pattern: '^[A-Z]+-\\d+$'\n")
	c := mustLoad(t, flags(t, "--repo", r.Dir), nil)
	for id, want := range map[string]bool{"TASK-1": true, "ACME-2": true, "task-1": false, "TASK1": false} {
		if got := c.IDRegexp.MatchString(id); got != want {
			t.Errorf("%s: match = %v, want %v", id, got, want)
		}
	}
}

// TestPrecedence walks one setting of each kind through every layer:
// defaults < sprintdown.yml < env < flags.
func TestPrecedence(t *testing.T) {
	board := "branch: from-file\n"
	tests := []struct {
		name   string
		board  string
		env    map[string]string
		args   []string
		branch string
		port   int
		noPush bool
	}{
		{"defaults", "", nil, nil, "main", 0, false},
		{"file", board, nil, nil, "from-file", 0, false},
		{"env over file", board,
			map[string]string{"SPRINTDOWN_BRANCH": "from-env", "SPRINTDOWN_PORT": "9000", "SPRINTDOWN_NO_PUSH": "true"},
			nil, "from-env", 9000, true},
		{"flags over env", board,
			map[string]string{"SPRINTDOWN_BRANCH": "from-env", "SPRINTDOWN_PORT": "9000", "SPRINTDOWN_NO_PUSH": "true"},
			[]string{"--branch", "from-flag", "--port", "9100", "--no-push=false"}, "from-flag", 9100, false},
		{"flags over file", board, nil,
			[]string{"--branch=from-flag", "--no-push"}, "from-flag", 0, true},
		{"unset flags leave env alone", board,
			map[string]string{"SPRINTDOWN_BRANCH": "from-env"},
			[]string{"--port", "9100"}, "from-env", 9100, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := repoWith(t, tc.board)
			c := mustLoad(t, flags(t, append([]string{"--repo", r.Dir}, tc.args...)...), tc.env)
			if c.Branch != tc.branch || c.Port != tc.port || c.NoPush != tc.noPush {
				t.Errorf("branch %q port %d no-push %v; want %q %d %v",
					c.Branch, c.Port, c.NoPush, tc.branch, tc.port, tc.noPush)
			}
		})
	}
}

func TestRepoFlagOverridesRepoEnvAndPicksTheFile(t *testing.T) {
	a := repoWith(t, "id_prefix: AAA\n")
	b := repoWith(t, "id_prefix: BBB\n")

	c := mustLoad(t, nil, map[string]string{"SPRINTDOWN_REPO": a.Dir})
	if c.Repo != a.Dir || c.IDPrefix != "AAA" {
		t.Errorf("env repo: got %s %s", c.Repo, c.IDPrefix)
	}
	c = mustLoad(t, flags(t, "--repo", b.Dir), map[string]string{"SPRINTDOWN_REPO": a.Dir})
	if c.Repo != b.Dir || c.IDPrefix != "BBB" {
		t.Errorf("flag repo: got %s %s", c.Repo, c.IDPrefix)
	}
}

func TestRepoDefaultsToCurrentDir(t *testing.T) {
	r := repoWith(t, "id_prefix: CWD\n")
	t.Chdir(r.Dir)
	c := mustLoad(t, nil, nil)
	if want, _ := filepath.EvalSymlinks(r.Dir); c.Repo != r.Dir && c.Repo != want {
		t.Errorf("repo = %s, want %s", c.Repo, r.Dir)
	}
	if c.IDPrefix != "CWD" {
		t.Errorf("didn't read %s from the current dir", FileName)
	}
}

func TestRelativeRepoBecomesAbsolute(t *testing.T) {
	r := repoWith(t, "")
	t.Chdir(filepath.Dir(r.Dir))
	c := mustLoad(t, flags(t, "--repo", filepath.Base(r.Dir)), nil)
	if !filepath.IsAbs(c.Repo) || filepath.Base(c.Repo) != filepath.Base(r.Dir) {
		t.Errorf("repo = %s", c.Repo)
	}
}

// TestEverySettingLayers checks each setting: its flag beats its environment
// variable, which beats the file, which beats the default.
func TestEverySettingLayers(t *testing.T) {
	str := func(s string) string { return s }
	list := func(l []string) string { return strings.Join(l, " ") }
	tests := []struct {
		key, flag, env        string
		file, envVal, flagVal string
		want                  [3]string // from the file, the env, the flag
		get                   func(*Config) string
		def                   string
	}{
		{"tickets_dir", "--tickets-dir", "SPRINTDOWN_TICKETS_DIR", "a", "b", "c", [3]string{"a", "b", "c"},
			func(c *Config) string { return str(c.TicketsDir) }, "tickets"},
		{"sprints_file", "--sprints-file", "SPRINTDOWN_SPRINTS_FILE", "a.yml", "b.yml", "c.yml", [3]string{"a.yml", "b.yml", "c.yml"},
			func(c *Config) string { return str(c.SprintsFile) }, "tickets/sprints.yml"},
		{"id_prefix", "--id-prefix", "SPRINTDOWN_ID_PREFIX", "AA", "BB", "CC", [3]string{"AA", "BB", "CC"},
			func(c *Config) string { return str(c.IDPrefix) }, "SPD"},
		{"id_pattern", "--id-pattern", "SPRINTDOWN_ID_PATTERN", "^a$", "^b$", "^c$", [3]string{"^a$", "^b$", "^c$"},
			func(c *Config) string { return c.IDRegexp.String() }, `^SPD-\d+$`},
		{"statuses", "--statuses", "SPRINTDOWN_STATUSES", "[done, a]", "done,b", "done, c", [3]string{"done a", "done b", "done c"},
			func(c *Config) string { return list(c.Statuses) }, "todo in-progress review done"},
		{"done_statuses", "--done-statuses", "SPRINTDOWN_DONE_STATUSES", "[todo]", "review", "todo,review", [3]string{"todo", "review", "todo review"},
			func(c *Config) string { return list(c.DoneStatuses) }, "done"},
		{"cancelled_statuses", "--cancelled-statuses", "SPRINTDOWN_CANCELLED_STATUSES", "[a]", "b", "c,d", [3]string{"a", "b", "c d"},
			func(c *Config) string { return list(c.CancelledStatuses) }, "cancelled"},
		{"branch", "--branch", "SPRINTDOWN_BRANCH", "a", "b", "c", [3]string{"a", "b", "c"},
			func(c *Config) string { return str(c.Branch) }, "main"},
		{"remote", "--remote", "SPRINTDOWN_REMOTE", "a", "b", "c", [3]string{"a", "b", "c"},
			func(c *Config) string { return str(c.Remote) }, "origin"},
		{"avatar_url", "--avatar-url", "SPRINTDOWN_AVATAR_URL", "https://a/{owner}", "https://b/{owner}", "https://c/{owner}",
			[3]string{"https://a/{owner}", "https://b/{owner}", "https://c/{owner}"},
			func(c *Config) string { return str(c.AvatarURL) }, ""},
		{"people", "--people", "SPRINTDOWN_PEOPLE", "[ana, {al: Al Lee}]", "bo=Bo Ng", "cy,di=Di", [3]string{"ana al=Al Lee", "bo=Bo Ng", "cy di=Di"},
			func(c *Config) string { return people(c.People) }, ""},
		{"required_fields", "--required-fields", "SPRINTDOWN_REQUIRED_FIELDS", "[points]", "epic", "points, team", [3]string{"points", "epic", "points team"},
			func(c *Config) string { return list(c.RequiredFields) }, ""},
		{"required_text", "--required-text", "SPRINTDOWN_REQUIRED_TEXT", `["**Done when:**"]`, "Why:", "Why:,How:", [3]string{"**Done when:**", "Why:", "Why: How:"},
			func(c *Config) string { return list(c.RequiredText) }, ""},
		{"allowed_points", "--allowed-points", "SPRINTDOWN_ALLOWED_POINTS", "[1, 2, 3]", "0.5,1", "1, 2", [3]string{"[1 2 3]", "[0.5 1]", "[1 2]"},
			func(c *Config) string { return fmt.Sprint(c.AllowedPoints) }, "[]"},
		{"rules_from", "--rules-from", "SPRINTDOWN_RULES_FROM", "40", "50", "60", [3]string{"40", "50", "60"},
			func(c *Config) string { return fmt.Sprint(c.RulesFrom) }, "0"},
		{"port", "--port", "SPRINTDOWN_PORT", "8801", "8802", "8803", [3]string{"8801", "8802", "8803"},
			func(c *Config) string { return fmt.Sprint(c.Port) }, "0"},
		{"no_push", "--no-push", "SPRINTDOWN_NO_PUSH", "true", "false", "true", [3]string{"true", "false", "true"},
			func(c *Config) string { return fmt.Sprint(c.NoPush) }, "false"},
		{"pull_every", "--pull-every", "SPRINTDOWN_PULL_EVERY", "10s", "20s", "30s", [3]string{"10s", "20s", "30s"},
			func(c *Config) string { return c.PullEvery.String() }, "5s"},
	}
	for _, tc := range tests {
		t.Run(tc.key, func(t *testing.T) {
			r := repoWith(t, tc.key+": "+tc.file+"\n")
			repo := []string{"--repo", r.Dir}
			if got := tc.get(mustLoad(t, flags(t, "--repo", repoWith(t, "").Dir), nil)); got != tc.def {
				t.Errorf("default: %q, want %q", got, tc.def)
			}
			if got := tc.get(mustLoad(t, flags(t, repo...), nil)); got != tc.want[0] {
				t.Errorf("file: %q, want %q", got, tc.want[0])
			}
			e := map[string]string{tc.env: tc.envVal}
			if got := tc.get(mustLoad(t, flags(t, repo...), e)); got != tc.want[1] {
				t.Errorf("env over file: %q, want %q", got, tc.want[1])
			}
			args := append(repo, tc.flag+"="+tc.flagVal)
			if got := tc.get(mustLoad(t, flags(t, args...), e)); got != tc.want[2] {
				t.Errorf("flag over env: %q, want %q", got, tc.want[2])
			}
		})
	}
}

// The repo has the same layers, each counting from its own place.
func TestRepoLayers(t *testing.T) {
	root := t.TempDir()
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	write(t, filepath.Join(root, "conf", "a.yml"), "repo: ../from-file\n")
	t.Chdir(root)
	c := mustLoad(t, flags(t, "--config", "conf/a.yml"), nil)
	if want := filepath.Join(root, "from-file"); c.Repo != want {
		t.Errorf("file: %s, want %s", c.Repo, want)
	}
	e := map[string]string{"SPRINTDOWN_REPO": "from-env"}
	c = mustLoad(t, flags(t, "--config", "conf/a.yml"), e)
	if want := filepath.Join(root, "from-env"); c.Repo != want {
		t.Errorf("env over file: %s, want %s, from the current folder", c.Repo, want)
	}
	c = mustLoad(t, flags(t, "--config", "conf/a.yml", "--repo", "from-flag"), e)
	if want := filepath.Join(root, "from-flag"); c.Repo != want {
		t.Errorf("flag over env: %s, want %s, from the current folder", c.Repo, want)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// --config with a relative repo, from another folder: the repo counts from the
// file, wherever the command runs.
func TestConfigWithARelativeRepoFromAnotherFolder(t *testing.T) {
	root := t.TempDir()
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	file := filepath.Join(root, "team-boards", "shop.yml")
	write(t, file, "repo: ../shop\nid_prefix: SHOP\n")
	elsewhere := filepath.Join(root, "some", "where")
	if err := os.MkdirAll(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(elsewhere)

	for name, c := range map[string]*Config{
		"relative flag": mustLoad(t, flags(t, "--config", "../../team-boards/shop.yml"), nil),
		"absolute flag": mustLoad(t, flags(t, "--config", file), nil),
		"environment":   mustLoad(t, nil, map[string]string{"SPRINTDOWN_CONFIG": file}),
	} {
		if want := filepath.Join(root, "shop"); c.Repo != want || c.IDPrefix != "SHOP" || c.File != file {
			t.Errorf("%s: repo %s, prefix %s, file %s; want %s, SHOP, %s", name, c.Repo, c.IDPrefix, c.File, want, file)
		}
	}
}

func TestConfigWithoutARepoIsItsFolder(t *testing.T) {
	root := t.TempDir()
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	file := filepath.Join(root, "board", "any-name.yml")
	write(t, file, "id_prefix: ANY\n")
	c := mustLoad(t, flags(t, "--config", file), nil)
	if c.Repo != filepath.Dir(file) || c.IDPrefix != "ANY" {
		t.Errorf("repo %s, prefix %s", c.Repo, c.IDPrefix)
	}
}

func TestConfigMustExist(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.yml")
	if _, err := Load(flags(t, "--config", missing), env(nil)); err == nil || !strings.Contains(err.Error(), "nope.yml") {
		t.Errorf("flag: err = %v", err)
	}
	if _, err := Load(nil, env(map[string]string{"SPRINTDOWN_CONFIG": missing})); err == nil {
		t.Error("env: want an error")
	}
}

// Only one file is read: --config over the one in --repo, and the one in --repo
// over the current folder's. Settings don't merge.
func TestOnlyOneFileIsRead(t *testing.T) {
	cwd := repoWith(t, "id_prefix: CWD\nbranch: cwd\n")
	repo := repoWith(t, "id_prefix: REPO\n")
	other := filepath.Join(t.TempDir(), "other.yml")
	write(t, other, "remote: other\n")
	t.Chdir(cwd.Dir)

	c := mustLoad(t, flags(t, "--repo", repo.Dir), nil)
	if c.IDPrefix != "REPO" || c.Branch != "main" {
		t.Errorf("--repo: prefix %s, branch %s; want its file alone", c.IDPrefix, c.Branch)
	}
	c = mustLoad(t, flags(t, "--config", other, "--repo", repo.Dir), nil)
	if c.IDPrefix != "SPD" || c.Branch != "main" || c.Remote != "other" || c.Repo != repo.Dir {
		t.Errorf("--config: %+v; want that file alone, on that repo", c)
	}
}

func TestPortFor(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	if PortFor(a) != PortFor(a) {
		t.Error("the same path got two ports")
	}
	if PortFor(a) == PortFor(b) && PortFor(a+"x") == PortFor(b+"x") {
		t.Error("different paths keep getting the same port")
	}
	for i := range 2000 {
		if p := PortFor(fmt.Sprintf("/repos/%d", i)); p < FirstPort || p > LastPort {
			t.Fatalf("port %d is out of range", p)
		}
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(a, link); err == nil && PortFor(link) != PortFor(a) {
		t.Error("a symlink to a repo got another port")
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		name, board string
		env         map[string]string
		want        string
	}{
		{"unknown key", "ticket_dir: work\n", nil, "ticket_dir"},
		{"bad YAML", "statuses: [todo\n", nil, FileName},
		{"wrong type", "statuses: todo\n", nil, FileName},
		{"empty tickets_dir", "tickets_dir: ''\n", nil, "tickets_dir can't be empty"},
		{"bad id_pattern", "id_pattern: '['\n", nil, "id_pattern"},
		{"bad id_prefix", "id_prefix: 'SP D'\n", nil, "id_prefix"},
		{"empty statuses", "statuses: []\n", nil, "statuses can't be empty"},
		{"duplicate status", "statuses: [todo, todo]\n", nil, "listed twice"},
		{"done status not a status", "done_statuses: [shipped]\n", nil, `"shipped" is not in statuses`},
		{"cancelled status also a column", "statuses: [todo, cancelled]\ndone_statuses: []\n", nil, `"cancelled" is also in statuses`},
		{"empty cancelled status", "cancelled_statuses: ['']\n", nil, "cancelled_statuses: empty status"},
		{"port not a number", "", map[string]string{"SPRINTDOWN_PORT": "eighty"}, "SPRINTDOWN_PORT"},
		{"port out of range", "", map[string]string{"SPRINTDOWN_PORT": "70000"}, "port 70000"},
		{"bad no-push", "", map[string]string{"SPRINTDOWN_NO_PUSH": "maybe"}, "SPRINTDOWN_NO_PUSH"},
		{"bad pull interval", "", map[string]string{"SPRINTDOWN_PULL_EVERY": "10"}, "SPRINTDOWN_PULL_EVERY"},
		{"pull interval too short", "", map[string]string{"SPRINTDOWN_PULL_EVERY": "10ms"}, "at least 1s"},
		{"port out of range in the file", "port: 70000\n", nil, "port 70000"},
		{"bad pull_every in the file", "pull_every: often\n", nil, "often"},
		{"an empty handle in people", "people: [ana, '']\n", nil, "people, line 1: an entry with no handle"},
		{"avatar_url without {owner}", "avatar_url: https://github.com/me.png\n", nil, "avatar_url"},
		{"avatar_url that isn't a web URL", "avatar_url: 'javascript:{owner}'\n", nil, "avatar_url"},
		{"avatar_url without a host", "avatar_url: 'https:///{owner}.png'\n", nil, "avatar_url"},
		{"an empty required field", "required_fields: [points, '']\n", nil, "required_fields: empty field name"},
		{"an empty required text", "required_text: ['']\n", nil, "required_text: empty text"},
		{"allowed_points that aren't numbers", "allowed_points: [S, M, L]\n", nil, FileName},
		{"allowed_points that aren't numbers in the env", "", map[string]string{"SPRINTDOWN_ALLOWED_POINTS": "1,two"}, `"two" isn't a number`},
		{"rules_from below 1", "rules_from: 0\n", nil, "rules_from 0: want a ticket number"},
		{"rules_from not a number", "", map[string]string{"SPRINTDOWN_RULES_FROM": "forty"}, "SPRINTDOWN_RULES_FROM"},
		{"rules_from with id_pattern", "rules_from: 40\nid_pattern: '^[A-Z]+-[0-9]+$'\n", nil, "id_pattern is set, so sprintdown can't tell which tickets are numbered lower"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := repoWith(t, tc.board)
			_, err := Load(flags(t, "--repo", r.Dir), env(tc.env))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want one mentioning %q", err, tc.want)
			}
		})
	}
}

func TestPullEvery(t *testing.T) {
	r := repoWith(t, "")
	tests := []struct {
		name string
		env  map[string]string
		args []string
		want time.Duration
	}{
		{"default", nil, nil, 5 * time.Second},
		{"env", map[string]string{"SPRINTDOWN_PULL_EVERY": "1m"}, nil, time.Minute},
		{"flag over env", map[string]string{"SPRINTDOWN_PULL_EVERY": "1m"}, []string{"--pull-every", "5s"}, 5 * time.Second},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := mustLoad(t, flags(t, append([]string{"--repo", r.Dir}, tc.args...)...), tc.env)
			if c.PullEvery != tc.want {
				t.Errorf("PullEvery = %s, want %s", c.PullEvery, tc.want)
			}
		})
	}
}

func TestBadFlagValues(t *testing.T) {
	for _, args := range [][]string{{"--port", "abc"}, {"--no-push=maybe"}, {"--pull-every", "often"}, {"--allowed-points", "S,M"}, {"--rules-from", "x"}, {"--people", "ana,bo="}} {
		fs := flag.NewFlagSet("test", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		AddFlags(fs)
		if err := fs.Parse(args); err == nil {
			t.Errorf("%v: want a parse error", args)
		}
	}
}

func TestLoadsSprintdownDocs(t *testing.T) {
	root := testrepo.SprintdownDocs(t)
	c := mustLoad(t, flags(t, "--repo", root), nil)
	if c.IDPrefix != "SPD" || !c.IDRegexp.MatchString("SPD-5") {
		t.Errorf("got %+v", c)
	}
}

func TestWithRepoKeepsTheOtherFlags(t *testing.T) {
	a, b := repoWith(t, "branch: main\n"), repoWith(t, "")
	f := flags(t, "--repo", a.Dir, "--branch", "dev", "--no-push")
	c := mustLoad(t, f.WithRepo(b.Dir), map[string]string{"SPRINTDOWN_REPO": a.Dir})
	if c.Repo != b.Dir || c.Branch != "dev" || !c.NoPush {
		t.Errorf("repo %s, branch %s, no-push %v; want %s, dev, true", c.Repo, c.Branch, c.NoPush, b.Dir)
	}
	if f.repo.v != a.Dir {
		t.Error("WithRepo changed the original flags")
	}
	if c := mustLoad(t, (*Flags)(nil).WithRepo(b.Dir), nil); c.Repo != b.Dir {
		t.Errorf("nil flags: repo %s, want %s", c.Repo, b.Dir)
	}
}

func TestAvatarURL(t *testing.T) {
	r := repoWith(t, "")
	if c := mustLoad(t, flags(t, "--repo", r.Dir), nil); c.AvatarURL != "" {
		t.Errorf("default avatar_url %q, want none, so no handle leaves the machine", c.AvatarURL)
	}
	r = repoWith(t, "avatar_url: https://github.com/{owner}.png?size=64\n")
	if c := mustLoad(t, flags(t, "--repo", r.Dir), nil); c.AvatarURL != "https://github.com/{owner}.png?size=64" {
		t.Errorf("avatar_url %q", c.AvatarURL)
	}
}
