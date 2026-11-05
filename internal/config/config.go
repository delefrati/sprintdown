// Package config resolves sprintdown's settings.
//
// Settings apply in this order, later ones winning:
//
//  1. built-in defaults
//  2. .board.yml at the root of the tickets repo (project settings)
//  3. SPRINTDOWN_* environment variables (per-person settings only)
//  4. command-line flags (per-person settings only)
package config

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// FileName is the project settings file at the root of a tickets repo.
const FileName = ".board.yml"

// Config is the resolved settings.
type Config struct {
	// Repo is the absolute path of the tickets repo. Per-person.
	Repo string

	TicketsDir  string
	SprintsFile string
	IDPrefix    string
	// IDPattern is the id_pattern setting, empty unless set.
	IDPattern string
	// IDRegexp matches valid ticket IDs: IDPattern if set, else <IDPrefix>-<number>.
	IDRegexp     *regexp.Regexp
	Statuses     []string
	DoneStatuses []string
	Branch       string // per-person override allowed
	Remote       string
	// AvatarURL is a URL template with {owner} in it, such as
	// https://github.com/{owner}.png, for owners' pictures. Empty means
	// initials only, so no owner's handle leaves the machine.
	AvatarURL string

	Port   int  // per-person
	NoPush bool // per-person
	// PullEvery is how often serve pulls while the page is open. Per-person.
	PullEvery time.Duration
}

// MinPullEvery is the shortest pull interval allowed, so a typo such as 10ms
// doesn't fetch from the git host all the time.
const MinPullEvery = time.Second

// Defaults returns the built-in settings, before any file, env var or flag.
func Defaults() Config {
	return Config{
		Repo:         ".",
		TicketsDir:   "tickets",
		SprintsFile:  "tickets/sprints.yml",
		IDPrefix:     "SPD",
		Statuses:     []string{"todo", "in-progress", "review", "done"},
		DoneStatuses: []string{"done"},
		Branch:       "main",
		Remote:       "origin",
		Port:         8787,
		PullEvery:    5 * time.Second,
	}
}

// Flags holds the per-person command-line flags, and remembers which were set.
type Flags struct {
	repo, branch optString
	port         optInt
	noPush       optBool
	pullEvery    optDuration
}

// AddFlags registers --repo, --branch, --port, --no-push and --pull-every on fs.
func AddFlags(fs *flag.FlagSet) *Flags {
	f := &Flags{}
	fs.Var(&f.repo, "repo", "path to the local clone of the tickets repo (default: current dir)")
	fs.Var(&f.branch, "branch", "branch that moves are committed to (default: from "+FileName+")")
	fs.Var(&f.port, "port", "local port (default 8787)")
	fs.Var(&f.noPush, "no-push", "commit locally, don't push")
	fs.Var(&f.pullEvery, "pull-every", "how often to pull while the page is open, such as 5s or 1m (default 5s)")
	return f
}

// WithRepo returns a copy of f with --repo set to dir, so the same settings
// load from another checkout. f may be nil.
func (f *Flags) WithRepo(dir string) *Flags {
	c := Flags{}
	if f != nil {
		c = *f
	}
	c.repo = optString{v: dir, set: true}
	return &c
}

// Load resolves the settings. f may be nil when there are no flags; getenv is
// usually os.Getenv.
func Load(f *Flags, getenv func(string) string) (*Config, error) {
	if f == nil {
		f = &Flags{}
	}
	c := Defaults()

	// The repo is per-person and says where .board.yml is, so resolve it first.
	if v := getenv("SPRINTDOWN_REPO"); v != "" {
		c.Repo = v
	}
	if f.repo.set {
		c.Repo = f.repo.v
	}
	abs, err := filepath.Abs(c.Repo)
	if err != nil {
		return nil, fmt.Errorf("repo %q: %w", c.Repo, err)
	}
	c.Repo = abs

	if err := c.applyFile(filepath.Join(c.Repo, FileName)); err != nil {
		return nil, err
	}

	if v := getenv("SPRINTDOWN_BRANCH"); v != "" {
		c.Branch = v
	}
	if v := getenv("SPRINTDOWN_PORT"); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("SPRINTDOWN_PORT=%q: not a number", v)
		}
		c.Port = p
	}
	if v := getenv("SPRINTDOWN_NO_PUSH"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, fmt.Errorf("SPRINTDOWN_NO_PUSH=%q: want true or false", v)
		}
		c.NoPush = b
	}
	if v := getenv("SPRINTDOWN_PULL_EVERY"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return nil, fmt.Errorf("SPRINTDOWN_PULL_EVERY=%q: want a duration such as 10s", v)
		}
		c.PullEvery = d
	}

	if f.branch.set {
		c.Branch = f.branch.v
	}
	if f.port.set {
		c.Port = f.port.v
	}
	if f.noPush.set {
		c.NoPush = f.noPush.v
	}
	if f.pullEvery.set {
		c.PullEvery = f.pullEvery.v
	}
	if c.PullEvery < MinPullEvery {
		return nil, fmt.Errorf("pull interval %s: must be at least %s", c.PullEvery, MinPullEvery)
	}

	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// file mirrors .board.yml. Pointers tell "not set" apart from "set to empty".
type file struct {
	TicketsDir   *string   `yaml:"tickets_dir"`
	SprintsFile  *string   `yaml:"sprints_file"`
	IDPrefix     *string   `yaml:"id_prefix"`
	IDPattern    *string   `yaml:"id_pattern"`
	Statuses     *[]string `yaml:"statuses"`
	DoneStatuses *[]string `yaml:"done_statuses"`
	Branch       *string   `yaml:"branch"`
	Remote       *string   `yaml:"remote"`
	AvatarURL    *string   `yaml:"avatar_url"`
}

// applyFile applies .board.yml if it exists. A missing file means all defaults.
func (c *Config) applyFile(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}

	var fc file
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true) // a typo like "ticket_dir" is an error, not a silent default
	if err := dec.Decode(&fc); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("%s: %w", FileName, err)
	}

	set := func(dst *string, src *string) {
		if src != nil {
			*dst = *src
		}
	}
	set(&c.TicketsDir, fc.TicketsDir)
	set(&c.SprintsFile, fc.SprintsFile)
	set(&c.IDPrefix, fc.IDPrefix)
	set(&c.IDPattern, fc.IDPattern)
	set(&c.Branch, fc.Branch)
	set(&c.Remote, fc.Remote)
	set(&c.AvatarURL, fc.AvatarURL)
	if fc.Statuses != nil {
		c.Statuses = *fc.Statuses
	}
	if fc.DoneStatuses != nil {
		c.DoneStatuses = *fc.DoneStatuses
	}
	return nil
}

func (c *Config) validate() error {
	for name, v := range map[string]string{
		"tickets_dir": c.TicketsDir, "sprints_file": c.SprintsFile,
		"branch": c.Branch, "remote": c.Remote,
	} {
		if v == "" {
			return fmt.Errorf("%s can't be empty", name)
		}
	}

	if c.AvatarURL != "" {
		u, err := url.Parse(strings.ReplaceAll(c.AvatarURL, "{owner}", "x"))
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || !strings.Contains(c.AvatarURL, "{owner}") {
			return fmt.Errorf("avatar_url %q: want an http or https URL with {owner} in it, such as https://github.com/{owner}.png", c.AvatarURL)
		}
	}

	if c.IDPattern != "" {
		re, err := regexp.Compile(c.IDPattern)
		if err != nil {
			return fmt.Errorf("id_pattern %q: %w", c.IDPattern, err)
		}
		c.IDRegexp = re
	} else {
		if !regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`).MatchString(c.IDPrefix) {
			return fmt.Errorf("id_prefix %q: use letters and digits, starting with a letter", c.IDPrefix)
		}
		c.IDRegexp = regexp.MustCompile(`^` + regexp.QuoteMeta(c.IDPrefix) + `-\d+$`)
	}

	if len(c.Statuses) == 0 {
		return fmt.Errorf("statuses can't be empty")
	}
	known := map[string]bool{}
	for _, s := range c.Statuses {
		if s == "" {
			return fmt.Errorf("statuses: empty status")
		}
		if known[s] {
			return fmt.Errorf("statuses: %q is listed twice", s)
		}
		known[s] = true
	}
	for _, s := range c.DoneStatuses {
		if !known[s] {
			return fmt.Errorf("done_statuses: %q is not in statuses", s)
		}
	}

	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("port %d: want 1 to 65535", c.Port)
	}
	return nil
}

// optString, optInt and optBool are flag values that remember whether they were set.

type optString struct {
	v   string
	set bool
}

func (o *optString) String() string     { return o.v }
func (o *optString) Set(s string) error { o.v, o.set = s, true; return nil }

type optInt struct {
	v   int
	set bool
}

func (o *optInt) String() string { return strconv.Itoa(o.v) }
func (o *optInt) Set(s string) error {
	n, err := strconv.Atoi(s)
	if err != nil {
		return fmt.Errorf("not a number")
	}
	o.v, o.set = n, true
	return nil
}

type optDuration struct {
	v   time.Duration
	set bool
}

func (o *optDuration) String() string { return o.v.String() }
func (o *optDuration) Set(s string) error {
	d, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("want a duration such as 10s")
	}
	o.v, o.set = d, true
	return nil
}

type optBool struct {
	v   bool
	set bool
}

func (o *optBool) String() string   { return strconv.FormatBool(o.v) }
func (o *optBool) IsBoolFlag() bool { return true }
func (o *optBool) Set(s string) error {
	b, err := strconv.ParseBool(s)
	if err != nil {
		return fmt.Errorf("want true or false")
	}
	o.v, o.set = b, true
	return nil
}
