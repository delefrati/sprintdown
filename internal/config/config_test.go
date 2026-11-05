package config

import (
	"flag"
	"io"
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
	if c.TicketsDir != "tickets" || c.Branch != "main" || c.Port != 8787 {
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
// defaults < .board.yml < env < flags.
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
		{"defaults", "", nil, nil, "main", 8787, false},
		{"file", board, nil, nil, "from-file", 8787, false},
		{"env over file", board,
			map[string]string{"SPRINTDOWN_BRANCH": "from-env", "SPRINTDOWN_PORT": "9000", "SPRINTDOWN_NO_PUSH": "true"},
			nil, "from-env", 9000, true},
		{"flags over env", board,
			map[string]string{"SPRINTDOWN_BRANCH": "from-env", "SPRINTDOWN_PORT": "9000", "SPRINTDOWN_NO_PUSH": "true"},
			[]string{"--branch", "from-flag", "--port", "9100", "--no-push=false"}, "from-flag", 9100, false},
		{"flags over file", board, nil,
			[]string{"--branch=from-flag", "--no-push"}, "from-flag", 8787, true},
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
		t.Errorf("didn't read .board.yml from the current dir")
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

func TestProjectSettingsIgnoreEnv(t *testing.T) {
	r := repoWith(t, "")
	c := mustLoad(t, flags(t, "--repo", r.Dir), map[string]string{"SPRINTDOWN_TICKETS_DIR": "other"})
	if c.TicketsDir != "tickets" {
		t.Errorf("tickets_dir is a project setting; env must not change it, got %q", c.TicketsDir)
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
		{"port not a number", "", map[string]string{"SPRINTDOWN_PORT": "eighty"}, "SPRINTDOWN_PORT"},
		{"port out of range", "", map[string]string{"SPRINTDOWN_PORT": "70000"}, "port 70000"},
		{"bad no-push", "", map[string]string{"SPRINTDOWN_NO_PUSH": "maybe"}, "SPRINTDOWN_NO_PUSH"},
		{"bad pull interval", "", map[string]string{"SPRINTDOWN_PULL_EVERY": "10"}, "SPRINTDOWN_PULL_EVERY"},
		{"pull interval too short", "", map[string]string{"SPRINTDOWN_PULL_EVERY": "10ms"}, "at least 1s"},
		{"avatar_url without {owner}", "avatar_url: https://github.com/me.png\n", nil, "avatar_url"},
		{"avatar_url that isn't a web URL", "avatar_url: 'javascript:{owner}'\n", nil, "avatar_url"},
		{"avatar_url without a host", "avatar_url: 'https:///{owner}.png'\n", nil, "avatar_url"},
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
	for _, args := range [][]string{{"--port", "abc"}, {"--no-push=maybe"}, {"--pull-every", "often"}} {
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
