// Package config resolves sprintdown's settings.
//
// Settings apply in this order, later ones winning:
//
//  1. built-in defaults
//  2. the settings file, sprintdown.yml
//  3. SPRINTDOWN_* environment variables
//  4. command-line flags
//
// Only one settings file is read: --config, else sprintdown.yml in the folder
// that --repo names, else sprintdown.yml in the current folder.
package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// FileName is the settings file looked for in a folder.
const FileName = "sprintdown.yml"

// Config is the resolved settings.
type Config struct {
	// File is the absolute path of the settings file, or of where it was looked
	// for when there is none.
	File string
	// Repo is the absolute path of the tickets repo.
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
	// CancelledStatuses are valid statuses that aren't board columns. A ticket in
	// one is kept, but is left out of the board, the charts and the reports.
	CancelledStatuses []string
	Branch            string
	Remote            string
	// AvatarURL is a URL template with {owner} in it, such as
	// https://github.com/{owner}.png, for owners' pictures. Empty means
	// initials only, so no owner's handle leaves the machine.
	AvatarURL string
	// People are handles to suggest for a ticket's owner, for a team that wants
	// a fixed list, each with the name the page shows for it, if it has one.
	// Owners stay free text, so it doesn't limit who can be one.
	People []Person
	// Modules are the built-in modules to switch on, by name. Only a module
	// built into this binary can be switched on (see the design's modules.md).
	Modules []string

	// The rules for tickets that the checker enforces, all off unless set
	// (see the design's Checker). RequiredFields are frontmatter fields a ticket
	// must have, RequiredText exact text its body must contain, and AllowedPoints
	// the only values points can take. RulesFrom is the lowest ticket number held
	// to them, 0 when every ticket is. Epic tickets aren't held to them.
	RequiredFields []string
	RequiredText   []string
	AllowedPoints  []float64
	RulesFrom      int

	// Port is the local port, 0 when none is set: serve then uses PortFor.
	Port   int
	NoPush bool
	// PullEvery is how often serve pulls while the page is open.
	PullEvery time.Duration
}

// MinPullEvery is the shortest pull interval allowed, so a typo such as 10ms
// doesn't fetch from the git host all the time.
const MinPullEvery = time.Second

// The range of ports serve picks from when none is set.
const (
	FirstPort = 20000
	LastPort  = 29999
)

// PortFor is the port for the repo at repo, an absolute path, when none is set:
// from a hash of the path, so it stays the same on every start. That keeps
// bookmarks working, and the token, which the page stores for each port.
func PortFor(repo string) int {
	if real, err := filepath.EvalSymlinks(repo); err == nil {
		repo = real
	}
	sum := sha256.Sum256([]byte(repo))
	return FirstPort + int(binary.BigEndian.Uint64(sum[:8])%(LastPort-FirstPort+1))
}

// Defaults returns the built-in settings, before any file, env var or flag.
func Defaults() Config {
	return Config{
		Repo:              ".",
		TicketsDir:        "tickets",
		SprintsFile:       "tickets/sprints.yml",
		IDPrefix:          "SPD",
		Statuses:          []string{"todo", "in-progress", "review", "done"},
		DoneStatuses:      []string{"done"},
		CancelledStatuses: []string{"cancelled"},
		Branch:            "main",
		Remote:            "origin",
		PullEvery:         5 * time.Second,
	}
}

// settings is one layer of settings: the file, the environment or the flags.
// Pointers tell "not set" apart from "set to empty".
type settings struct {
	Repo              *string        `yaml:"repo"`
	TicketsDir        *string        `yaml:"tickets_dir"`
	SprintsFile       *string        `yaml:"sprints_file"`
	IDPrefix          *string        `yaml:"id_prefix"`
	IDPattern         *string        `yaml:"id_pattern"`
	Statuses          *[]string      `yaml:"statuses"`
	DoneStatuses      *[]string      `yaml:"done_statuses"`
	CancelledStatuses *[]string      `yaml:"cancelled_statuses"`
	Branch            *string        `yaml:"branch"`
	Remote            *string        `yaml:"remote"`
	AvatarURL         *string        `yaml:"avatar_url"`
	People            *[]Person      `yaml:"people"`
	Modules           *[]string      `yaml:"modules"`
	RequiredFields    *[]string      `yaml:"required_fields"`
	RequiredText      *[]string      `yaml:"required_text"`
	AllowedPoints     *[]float64     `yaml:"allowed_points"`
	RulesFrom         *int           `yaml:"rules_from"`
	Port              *int           `yaml:"port"`
	NoPush            *bool          `yaml:"no_push"`
	PullEvery         *time.Duration `yaml:"pull_every"`
}

// apply sets what the layer sets. Repo is resolved by Load, since what it's
// relative to depends on the layer.
func (c *Config) apply(l settings) error {
	set := func(dst *string, src *string) {
		if src != nil {
			*dst = *src
		}
	}
	set(&c.TicketsDir, l.TicketsDir)
	set(&c.SprintsFile, l.SprintsFile)
	set(&c.IDPrefix, l.IDPrefix)
	set(&c.IDPattern, l.IDPattern)
	set(&c.Branch, l.Branch)
	set(&c.Remote, l.Remote)
	set(&c.AvatarURL, l.AvatarURL)
	if l.People != nil {
		c.People = slices.Clone(*l.People)
		for i := range c.People {
			c.People[i].line = 0 // kept by the layer, for its messages
		}
	}
	if l.Statuses != nil {
		c.Statuses = *l.Statuses
	}
	if l.DoneStatuses != nil {
		c.DoneStatuses = *l.DoneStatuses
	}
	if l.CancelledStatuses != nil {
		c.CancelledStatuses = *l.CancelledStatuses
	}
	if l.Modules != nil {
		c.Modules = slices.Clone(*l.Modules)
	}
	if l.RequiredFields != nil {
		c.RequiredFields = *l.RequiredFields
	}
	if l.RequiredText != nil {
		c.RequiredText = *l.RequiredText
	}
	if l.AllowedPoints != nil {
		c.AllowedPoints = *l.AllowedPoints
	}
	if l.RulesFrom != nil {
		if *l.RulesFrom < 1 {
			return fmt.Errorf("rules_from %d: want a ticket number, 1 or more", *l.RulesFrom)
		}
		c.RulesFrom = *l.RulesFrom
	}
	if l.Port != nil {
		if *l.Port < 1 || *l.Port > 65535 {
			return fmt.Errorf("port %d: want 1 to 65535", *l.Port)
		}
		c.Port = *l.Port
	}
	if l.NoPush != nil {
		c.NoPush = *l.NoPush
	}
	if l.PullEvery != nil {
		c.PullEvery = *l.PullEvery
	}
	return nil
}

// Flags holds the command-line flags, and remembers which were set.
type Flags struct {
	config, repo, ticketsDir, sprintsFile, idPrefix, idPattern,
	branch, remote, avatarURL optString
	statuses, doneStatuses, cancelledStatuses optList
	requiredFields, requiredText              optList
	people                                    optPeople
	allowedPoints                             optPoints
	port, rulesFrom                           optInt
	noPush                                    optBool
	pullEvery                                 optDuration
}

// AddFlags registers a flag for every setting on fs, and --config.
func AddFlags(fs *flag.FlagSet) *Flags {
	f := &Flags{}
	fs.Var(&f.config, "config", "settings file to read (default: "+FileName+" in --repo, or in the current dir)")
	fs.Var(&f.repo, "repo", "path to the local clone of the tickets repo (default: the settings file's folder)")
	fs.Var(&f.ticketsDir, "tickets-dir", "folder of the ticket files, from the repo (default tickets)")
	fs.Var(&f.sprintsFile, "sprints-file", "the sprints file, from the repo (default tickets/sprints.yml)")
	fs.Var(&f.idPrefix, "id-prefix", "ticket IDs are <prefix>-<number> (default SPD)")
	fs.Var(&f.idPattern, "id-pattern", "a regex for ticket IDs, which overrides --id-prefix")
	fs.Var(&f.statuses, "statuses", "board columns, in order, comma-separated (default todo,in-progress,review,done)")
	fs.Var(&f.doneStatuses, "done-statuses", "statuses that count as finished, comma-separated (default done)")
	fs.Var(&f.cancelledStatuses, "cancelled-statuses", "statuses that aren't board columns, for tickets called off, comma-separated (default cancelled)")
	fs.Var(&f.branch, "branch", "branch that moves are committed to (default main)")
	fs.Var(&f.remote, "remote", "the git remote (default origin)")
	fs.Var(&f.avatarURL, "avatar-url", "URL template with {owner} in it for owners' pictures (default: initials only)")
	fs.Var(&f.people, "people", "handles to suggest for a ticket's owner, comma-separated, each with =name if it has one, such as alice=Alice Smith,bo (default: none)")
	fs.Var(&f.requiredFields, "required-fields", "frontmatter fields every ticket must have, comma-separated (default: none)")
	fs.Var(&f.requiredText, "required-text", "text every ticket's body must contain, comma-separated (default: none)")
	fs.Var(&f.allowedPoints, "allowed-points", "the only values points can take, comma-separated, such as 1,2,3,5,8 (default: any)")
	fs.Var(&f.rulesFrom, "rules-from", "the lowest ticket number held to the rules above (default: every ticket)")
	fs.Var(&f.port, "port", "local port (default: worked out from the repo's path)")
	fs.Var(&f.noPush, "no-push", "commit locally, don't push")
	fs.Var(&f.pullEvery, "pull-every", "how often to pull while the page is open, such as 5s or 1m (default 5s)")
	return f
}

// layer is the flags that were set, as settings.
func (f *Flags) layer() settings {
	str := func(o optString) *string {
		if o.set {
			return &o.v
		}
		return nil
	}
	list := func(o optList) *[]string {
		if o.set {
			return &o.v
		}
		return nil
	}
	l := settings{
		Repo: str(f.repo), TicketsDir: str(f.ticketsDir), SprintsFile: str(f.sprintsFile),
		IDPrefix: str(f.idPrefix), IDPattern: str(f.idPattern),
		Statuses: list(f.statuses), DoneStatuses: list(f.doneStatuses), CancelledStatuses: list(f.cancelledStatuses),
		Branch: str(f.branch), Remote: str(f.remote), AvatarURL: str(f.avatarURL),
		RequiredFields: list(f.requiredFields), RequiredText: list(f.requiredText),
	}
	if f.allowedPoints.set {
		l.AllowedPoints = &f.allowedPoints.v
	}
	if f.people.set {
		l.People = &f.people.v
	}
	if f.port.set {
		l.Port = &f.port.v
	}
	if f.rulesFrom.set {
		l.RulesFrom = &f.rulesFrom.v
	}
	if f.noPush.set {
		l.NoPush = &f.noPush.v
	}
	if f.pullEvery.set {
		l.PullEvery = &f.pullEvery.v
	}
	return l
}

// envLayer is the environment variables that are set, as settings. An empty
// variable counts as not set.
func envLayer(getenv func(string) string) (settings, error) {
	var l settings
	for name, dst := range map[string]**string{
		"SPRINTDOWN_REPO": &l.Repo, "SPRINTDOWN_TICKETS_DIR": &l.TicketsDir, "SPRINTDOWN_SPRINTS_FILE": &l.SprintsFile,
		"SPRINTDOWN_ID_PREFIX": &l.IDPrefix, "SPRINTDOWN_ID_PATTERN": &l.IDPattern,
		"SPRINTDOWN_BRANCH": &l.Branch, "SPRINTDOWN_REMOTE": &l.Remote, "SPRINTDOWN_AVATAR_URL": &l.AvatarURL,
	} {
		if v := getenv(name); v != "" {
			*dst = &v
		}
	}
	for name, dst := range map[string]**[]string{
		"SPRINTDOWN_STATUSES": &l.Statuses, "SPRINTDOWN_DONE_STATUSES": &l.DoneStatuses,
		"SPRINTDOWN_CANCELLED_STATUSES": &l.CancelledStatuses,
		"SPRINTDOWN_REQUIRED_FIELDS":    &l.RequiredFields, "SPRINTDOWN_REQUIRED_TEXT": &l.RequiredText,
	} {
		if v := getenv(name); v != "" {
			list := splitList(v)
			*dst = &list
		}
	}
	if v := getenv("SPRINTDOWN_PORT"); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil {
			return l, fmt.Errorf("SPRINTDOWN_PORT=%q: not a number", v)
		}
		l.Port = &p
	}
	if v := getenv("SPRINTDOWN_PEOPLE"); v != "" {
		var o optPeople
		if err := o.Set(v); err != nil {
			return l, fmt.Errorf("SPRINTDOWN_PEOPLE=%q: %v", v, err)
		}
		l.People = &o.v
	}
	if v := getenv("SPRINTDOWN_ALLOWED_POINTS"); v != "" {
		var o optPoints
		if err := o.Set(v); err != nil {
			return l, fmt.Errorf("SPRINTDOWN_ALLOWED_POINTS=%q: %v", v, err)
		}
		l.AllowedPoints = &o.v
	}
	if v := getenv("SPRINTDOWN_RULES_FROM"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return l, fmt.Errorf("SPRINTDOWN_RULES_FROM=%q: not a number", v)
		}
		l.RulesFrom = &n
	}
	if v := getenv("SPRINTDOWN_NO_PUSH"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return l, fmt.Errorf("SPRINTDOWN_NO_PUSH=%q: want true or false", v)
		}
		l.NoPush = &b
	}
	if v := getenv("SPRINTDOWN_PULL_EVERY"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return l, fmt.Errorf("SPRINTDOWN_PULL_EVERY=%q: want a duration such as 10s", v)
		}
		l.PullEvery = &d
	}
	return l, nil
}

// splitList reads a comma-separated list.
func splitList(s string) []string {
	list := []string{}
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			list = append(list, v)
		}
	}
	return list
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

// WithConfig returns a copy of f with --config set to path.
func (f *Flags) WithConfig(path string) *Flags {
	c := *f
	c.config = optString{v: path, set: true}
	return &c
}

// Load resolves the settings. f may be nil when there are no flags; getenv is
// usually os.Getenv.
func Load(f *Flags, getenv func(string) string) (*Config, error) {
	if f == nil {
		f = &Flags{}
	}
	env, err := envLayer(getenv)
	if err != nil {
		return nil, err
	}
	flags := f.layer()
	// A --repo counts from the current folder, in the flag or the environment.
	given := flags.Repo
	if given == nil {
		given = env.Repo
	}

	c := Defaults()
	var required bool
	if c.File, required, err = FilePath(f, getenv); err != nil {
		return nil, err
	}
	file, err := readFile(c.File, required)
	if err != nil {
		return nil, err
	}

	// The repo is given, else the file says where it is, from the file, else it's
	// the file's folder.
	c.Repo = filepath.Dir(c.File)
	if file.Repo != nil && *file.Repo != "" {
		c.Repo = *file.Repo
		if !filepath.IsAbs(c.Repo) {
			c.Repo = filepath.Join(filepath.Dir(c.File), c.Repo)
		}
	}
	if given != nil {
		c.Repo = *given
	}
	if c.Repo, err = filepath.Abs(c.Repo); err != nil {
		return nil, fmt.Errorf("repo %q: %w", c.Repo, err)
	}

	layers := []struct {
		settings
		from string
	}{{file, ""}, {env, "SPRINTDOWN_PEOPLE"}, {flags, "--people"}}
	for _, l := range layers {
		if err := c.apply(l.settings); err != nil {
			return nil, err
		}
	}
	// The last layer that sets people sets all of it, so its mistakes are that
	// layer's to fix.
	for _, l := range slices.Backward(layers) {
		if l.People != nil {
			if err := checkPeople(*l.People, l.from); err != nil {
				return nil, err
			}
			break
		}
	}
	if c.PullEvery < MinPullEvery {
		return nil, fmt.Errorf("pull interval %s: must be at least %s", c.PullEvery, MinPullEvery)
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// FilePath is the absolute path of the settings file that Load reads for f and
// getenv, and whether it must be there: one asked for by name must, while the
// one Load looks for in the repo may be missing.
func FilePath(f *Flags, getenv func(string) string) (path string, required bool, err error) {
	if f == nil {
		f = &Flags{}
	}
	path, required = getenv("SPRINTDOWN_CONFIG"), true
	if f.config.set {
		path = f.config.v
	}
	if path == "" {
		folder := "."
		if f.repo.set {
			folder = f.repo.v
		} else if v := getenv("SPRINTDOWN_REPO"); v != "" {
			folder = v
		}
		path, required = filepath.Join(folder, FileName), false
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false, fmt.Errorf("settings file %q: %w", path, err)
	}
	return abs, required, nil
}

// readFile reads the settings file at path. A missing file is all defaults,
// unless it's required: one that was asked for by name must be there.
func readFile(path string, required bool) (settings, error) {
	var l settings
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) && !required {
		return l, nil
	}
	if err != nil {
		return l, fmt.Errorf("settings file: %w", err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true) // a typo like "ticket_dir" is an error, not a silent default
	if err := dec.Decode(&l); err != nil && !errors.Is(err, io.EOF) {
		return l, fmt.Errorf("%s: %w", path, err)
	}
	return l, nil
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

	for _, f := range c.RequiredFields {
		if f == "" {
			return fmt.Errorf("required_fields: empty field name")
		}
	}
	for _, t := range c.RequiredText {
		if t == "" {
			return fmt.Errorf("required_text: empty text")
		}
	}
	if c.RulesFrom != 0 && c.IDPattern != "" {
		return fmt.Errorf("rules_from %d: id_pattern is set, so sprintdown can't tell which tickets are numbered lower; take one of them out", c.RulesFrom)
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
	for _, s := range c.CancelledStatuses {
		if s == "" {
			return fmt.Errorf("cancelled_statuses: empty status")
		}
		if known[s] {
			return fmt.Errorf("cancelled_statuses: %q is also in statuses, which are the board's columns: take it out of one", s)
		}
	}
	return nil
}

// KnownStatuses is every status a ticket can have: the board's columns, then the
// cancelled ones.
func (c *Config) KnownStatuses() []string {
	return slices.Concat(c.Statuses, c.CancelledStatuses)
}

// IsCancelled says whether status is a cancelled one.
func (c *Config) IsCancelled(status string) bool {
	return slices.Contains(c.CancelledStatuses, status)
}

// optString, optList, optInt, optDuration and optBool are flag values that
// remember whether they were set.

type optString struct {
	v   string
	set bool
}

func (o *optString) String() string     { return o.v }
func (o *optString) Set(s string) error { o.v, o.set = s, true; return nil }

type optList struct {
	v   []string
	set bool
}

func (o *optList) String() string     { return strings.Join(o.v, ",") }
func (o *optList) Set(s string) error { o.v, o.set = splitList(s), true; return nil }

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

// optPoints is a comma-separated list of numbers, for allowed_points.
type optPeople struct {
	v   []Person
	set bool
}

func (o *optPeople) String() string {
	var out []string
	for _, p := range o.v {
		if p.Name != "" {
			out = append(out, p.Handle+"="+p.Name)
		} else {
			out = append(out, p.Handle)
		}
	}
	return strings.Join(out, ",")
}

// Set reads alice=Alice Smith,bo: handles, each with =name if it has one.
func (o *optPeople) Set(s string) error {
	v := []Person{}
	for _, item := range splitList(s) {
		handle, name, named := strings.Cut(item, "=")
		p := Person{Handle: strings.TrimSpace(handle), Name: strings.TrimSpace(name)}
		if named && p.Name == "" && p.Handle != "" {
			return fmt.Errorf("%q has an empty name: give it one, as in %s=Full Name, or leave out the =", p.Handle, p.Handle)
		}
		v = append(v, p)
	}
	o.v, o.set = v, true
	return nil
}

type optPoints struct {
	v   []float64
	set bool
}

func (o *optPoints) String() string {
	var out []string
	for _, p := range o.v {
		out = append(out, strconv.FormatFloat(p, 'f', -1, 64))
	}
	return strings.Join(out, ",")
}
func (o *optPoints) Set(s string) error {
	v := []float64{}
	for _, p := range splitList(s) {
		n, err := strconv.ParseFloat(p, 64)
		if err != nil {
			return fmt.Errorf("%q isn't a number", p)
		}
		v = append(v, n)
	}
	o.v, o.set = v, true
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
