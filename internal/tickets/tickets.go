// Package tickets loads ticket files and the sprints file from a tickets repo.
//
// Loading only reports problems that stop a file from being read: no frontmatter,
// bad YAML, a field of the wrong type. Rules such as required fields or known
// statuses belong to the checker, so a ticket with a missing field still loads,
// with that field empty.
package tickets

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Backlog is the sprint value of a ticket that isn't in any sprint.
const Backlog = "backlog"

// Ticket is one ticket file.
type Ticket struct {
	// Path is the file path relative to the repo root, with forward slashes.
	Path string

	ID     string
	Title  string
	Status string
	// Sprint is a sprint number in decimal, or Backlog. It is kept as written
	// otherwise, so the checker can report it.
	Sprint    string
	Owner     string
	Points    *float64 // nil when not set
	Epic      string
	DependsOn []string
	// Rank is the ticket's place in its list, lowest first. nil when not set:
	// such a ticket goes below the ranked ones (see CompareRank).
	Rank *float64
	// Extra holds frontmatter fields sprintdown doesn't know, as decoded YAML,
	// in a form JSON can encode (see jsonable).
	Extra map[string]any
	// Invalid lists fields that are present but couldn't be loaded, such as a
	// list where a single value belongs. The problem is in Board.Problems, and
	// the field is left empty.
	Invalid map[string]bool

	// Lines maps each frontmatter key to its 1-based line in the file, for
	// one-line edits and the checker's problems. A key that's missing has no
	// line, so it reads as 0.
	Lines map[string]int
	// CloseLine is the line of the --- that closes the frontmatter, where a new
	// field goes.
	CloseLine int

	// Body is the markdown after the frontmatter.
	Body string
}

// Sprint is one entry of the sprints file.
type Sprint struct {
	Number int
	Start  time.Time
	End    time.Time
	Goal   string
	// State is planned, active or closed, or "" when the sprints file doesn't
	// say. The active sprint is the current one.
	State string
	// Line is where the sprint starts in the sprints file, and StateLine the
	// line of its state, for problems. StateLine is Line when it has none.
	Line      int
	StateLine int
}

// The states a sprint can be in. Exactly one sprint is active at a time.
const (
	SprintPlanned = "planned"
	SprintActive  = "active"
	SprintClosed  = "closed"
)

// SprintStates lists the states, in the order a sprint goes through them.
var SprintStates = []string{SprintPlanned, SprintActive, SprintClosed}

// StateOn is the sprint's state as of today: its State, or, when the sprints
// file gives it none or one that isn't known, one from its dates: closed once
// its end is past, active while today is between its start and end, planned
// before it starts. The checker reports a state that isn't known.
func (s Sprint) StateOn(today time.Time) string {
	if slices.Contains(SprintStates, s.State) {
		return s.State
	}
	day, _ := time.Parse(time.DateOnly, today.Format(time.DateOnly))
	switch {
	case s.End.Before(day):
		return SprintClosed
	case s.Start.After(day):
		return SprintPlanned
	default:
		return SprintActive
	}
}

// Problem is something that stopped a file, or part of it, from loading.
type Problem struct {
	Path string `json:"path"` // relative to the repo root
	Line int    `json:"line"` // 1-based, 0 when unknown
	Msg  string `json:"msg"`
}

func (p Problem) String() string {
	if p.Line > 0 {
		return fmt.Sprintf("%s:%d: %s", p.Path, p.Line, p.Msg)
	}
	return fmt.Sprintf("%s: %s", p.Path, p.Msg)
}

// Board is everything loaded from a tickets repo.
type Board struct {
	Tickets  []Ticket // sorted by Path
	Sprints  []Sprint // in file order
	Problems []Problem
}

// Load reads the tickets directly inside ticketsDir, and the sprints file.
// Both paths are relative to root. A missing sprints file means no sprints.
// Problems with single files are collected in Board.Problems; the error is only
// for failures that stop loading altogether, such as an unreadable tickets dir.
//
// Every *.md file is a ticket except one whose name doesn't match id and that
// has no frontmatter, such as a README.md: that's skipped. A misnamed file that
// has frontmatter is still loaded, so the checker reports it instead of it
// dropping off the board.
func Load(root, ticketsDir, sprintsFile string, id *regexp.Regexp) (*Board, error) {
	b := &Board{}

	dir := filepath.Join(root, filepath.FromSlash(ticketsDir))
	if _, err := os.Stat(dir); err != nil {
		return nil, fmt.Errorf("tickets dir: %w", err)
	}
	files, err := Files(dir)
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		rel := relPath(root, f)
		data, err := os.ReadFile(f)
		if err != nil {
			b.Problems = append(b.Problems, Problem{Path: rel, Msg: err.Error()})
			continue
		}
		t, problems := ParseFile(rel, data, id)
		b.Problems = append(b.Problems, problems...)
		if t != nil {
			b.Tickets = append(b.Tickets, *t)
		}
	}

	sprints, problems := LoadSprints(root, sprintsFile)
	b.Sprints = sprints
	b.Problems = append(b.Problems, problems...)
	return b, nil
}

// LoadSprints reads the sprints file at sprintsFile, relative to root, as Load
// does. A missing file means no sprints.
func LoadSprints(root, sprintsFile string) ([]Sprint, []Problem) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(sprintsFile)))
	switch {
	case os.IsNotExist(err):
		return nil, nil
	case err != nil:
		return nil, []Problem{{Path: sprintsFile, Msg: err.Error()}}
	}
	return parseSprints(sprintsFile, data)
}

// ParseFile parses the file at rel, a path relative to the repo root, as Load
// does each of Files: as a ticket, if it is one (see IsTicket). t is nil when
// it isn't one, or doesn't parse.
func ParseFile(rel string, data []byte, id *regexp.Regexp) (t *Ticket, problems []Problem) {
	if !IsTicket(rel, data, id) {
		return nil, nil
	}
	return Parse(rel, data)
}

// IsFile says whether rel, a path relative to the repo root with forward
// slashes, is one that Files lists for ticketsDir: a *.md file directly in it.
func IsFile(rel, ticketsDir string) bool {
	return path.Dir(rel) == path.Clean(ticketsDir) && path.Ext(rel) == ".md"
}

// Files returns the files in dir that may be tickets: every *.md file directly
// inside it, sorted. The server watches the same list that Load reads.
func Files(dir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

// jsonable turns decoded YAML into values JSON can encode: maps with
// non-string keys, such as "1: one", get string keys, and the floats .inf,
// -.inf and .nan become the strings "+Inf", "-Inf" and "NaN". It fails when two
// keys of one map become the same string, such as 1 and "1".
func jsonable(v any) (any, error) {
	switch v := v.(type) {
	case float64:
		if math.IsInf(v, 0) || math.IsNaN(v) {
			return fmt.Sprint(v), nil
		}
	case map[string]any:
		for k, x := range v {
			y, err := jsonable(x)
			if err != nil {
				return nil, err
			}
			v[k] = y
		}
	case map[any]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			ks := fmt.Sprint(k)
			if _, dup := out[ks]; dup {
				return nil, fmt.Errorf("two keys read as %q", ks)
			}
			y, err := jsonable(x)
			if err != nil {
				return nil, err
			}
			out[ks] = y
		}
		return out, nil
	case []any:
		for i, x := range v {
			y, err := jsonable(x)
			if err != nil {
				return nil, err
			}
			v[i] = y
		}
	}
	return v, nil
}

func relPath(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}

// splitFrontmatter returns the YAML between the opening and closing --- lines,
// and the body after them. ok is false when the file has no frontmatter.
func splitFrontmatter(data []byte) (fm, body []byte, ok bool) {
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	if !bytes.HasPrefix(data, []byte("---\n")) {
		return nil, nil, false
	}
	rest := data[len("---\n"):]
	if bytes.HasPrefix(rest, []byte("---\n")) || bytes.Equal(rest, []byte("---")) {
		return nil, bytes.TrimPrefix(bytes.TrimPrefix(rest, []byte("---")), []byte("\n")), true
	}
	end := bytes.Index(rest, []byte("\n---\n"))
	if end < 0 {
		if bytes.HasSuffix(rest, []byte("\n---")) {
			return rest[:len(rest)-len("\n---")], nil, true
		}
		return nil, nil, false
	}
	return rest[:end+1], rest[end+len("\n---\n"):], true
}

// WithoutFrontmatter is a markdown file's content with its frontmatter left
// out, found as a ticket's is: what follows the closing --- line, with CRLF read
// as LF. Content with no frontmatter, such as one with no closing line, is
// returned as it is.
func WithoutFrontmatter(data []byte) []byte {
	if _, body, ok := splitFrontmatter(data); ok {
		return body
	}
	return data
}

// IsEpic says whether the ticket is an epic: type: epic in its frontmatter. Any
// other type stays an unknown field, since a team may already use one. Its title
// is the label other tickets carry in epic. It isn't work in a sprint.
func (t *Ticket) IsEpic() bool {
	return t.Extra["type"] == "epic"
}

// Fields is the ticket's frontmatter as values, one per field that's set:
// strings, a number for points, a list for depends_on, and the decoded YAML
// of the fields sprintdown doesn't know.
func (t *Ticket) Fields() map[string]any {
	m := map[string]any{}
	str := func(name, v string) {
		if v != "" {
			m[name] = v
		}
	}
	str("id", t.ID)
	str("title", t.Title)
	str("status", t.Status)
	str("sprint", t.Sprint)
	str("owner", t.Owner)
	if t.Points != nil {
		m["points"] = *t.Points
	}
	str("epic", t.Epic)
	if len(t.DependsOn) > 0 {
		m["depends_on"] = t.DependsOn
	}
	if t.Rank != nil {
		m["rank"] = *t.Rank
	}
	for k, v := range t.Extra {
		m[k] = v
	}
	return m
}

// FieldOrder is the known fields, in the order the design's table has them.
var FieldOrder = []string{"id", "title", "status", "sprint", "owner", "points", "epic", "depends_on", "rank"}

// IsTicket says whether the .md file at rel, with data in it, is a ticket:
// every one is, except one whose name doesn't match id and that has no
// frontmatter, such as a README.md.
func IsTicket(rel string, data []byte, id *regexp.Regexp) bool {
	_, _, ok := splitFrontmatter(data)
	return ok || id.MatchString(strings.TrimSuffix(path.Base(rel), ".md"))
}

// Parse reads one ticket file, at rel in the repo. It returns nil when the
// file can't be read as a ticket at all.
func Parse(rel string, data []byte) (*Ticket, []Problem) {
	fm, body, ok := splitFrontmatter(data)
	if !ok {
		return nil, []Problem{{Path: rel, Line: 1, Msg: "no frontmatter: the file must start with a --- line and the frontmatter must end with one"}}
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(fm, &doc); err != nil {
		return nil, []Problem{{Path: rel, Msg: "bad YAML in frontmatter: " + err.Error()}}
	}
	t := &Ticket{Path: rel, Body: string(bytes.TrimLeft(body, "\n")), Lines: map[string]int{}}
	// The frontmatter starts on line 2, after the opening ---, and the closing
	// --- follows its last line.
	t.CloseLine = 2 + bytes.Count(fm, []byte("\n"))
	if len(fm) > 0 && !bytes.HasSuffix(fm, []byte("\n")) {
		t.CloseLine++
	}
	if len(doc.Content) == 0 {
		return t, nil // empty frontmatter: every field missing
	}
	m := doc.Content[0]
	if m.Kind != yaml.MappingNode {
		return nil, []Problem{{Path: rel, Line: m.Line + 1, Msg: "frontmatter must be a list of key: value fields"}}
	}

	var problems []Problem
	invalid := func(key *yaml.Node) {
		if t.Invalid == nil {
			t.Invalid = map[string]bool{}
		}
		t.Invalid[key.Value] = true
	}
	bad := func(n *yaml.Node, format string, args ...any) {
		problems = append(problems, Problem{Path: rel, Line: n.Line + 1, Msg: fmt.Sprintf(format, args...)})
	}
	scalar := func(key, val *yaml.Node) (string, bool) {
		if val.Kind != yaml.ScalarNode {
			bad(val, "%s must be a single value", key.Value)
			invalid(key)
			return "", false
		}
		return val.Value, true
	}

	for i := 0; i+1 < len(m.Content); i += 2 {
		key, val := m.Content[i], m.Content[i+1]
		t.Lines[key.Value] = key.Line + 1
		if val.Kind == yaml.ScalarNode && val.Tag == "!!null" {
			continue // "owner:" with no value counts as not set
		}
		switch key.Value {
		case "id":
			t.ID, _ = scalar(key, val)
		case "title":
			t.Title, _ = scalar(key, val)
		case "status":
			t.Status, _ = scalar(key, val)
		case "sprint":
			if s, ok := scalar(key, val); ok {
				t.Sprint = NormalizeSprint(s)
			}
		case "owner":
			t.Owner, _ = scalar(key, val)
		case "epic":
			t.Epic, _ = scalar(key, val)
		case "points":
			if s, ok := scalar(key, val); ok {
				p, err := strconv.ParseFloat(s, 64)
				if err != nil {
					bad(val, "points must be a number, got %q", s)
					invalid(key)
				} else {
					t.Points = &p
				}
			}
		case "depends_on":
			if val.Kind != yaml.SequenceNode {
				bad(val, "depends_on must be a list, e.g. [SPD-1, SPD-2]")
				invalid(key)
				continue
			}
			t.DependsOn = []string{}
			for _, d := range val.Content {
				if d.Kind != yaml.ScalarNode {
					bad(d, "depends_on entries must be ticket IDs")
					continue
				}
				t.DependsOn = append(t.DependsOn, d.Value)
			}
		case "rank":
			if s, ok := scalar(key, val); ok {
				r, err := strconv.ParseFloat(s, 64)
				if err != nil || math.IsNaN(r) || math.IsInf(r, 0) {
					bad(val, "rank must be a number, got %q", s)
					invalid(key)
				} else {
					t.Rank = &r
				}
			}
		default:
			var v any
			err := val.Decode(&v)
			if err == nil {
				v, err = jsonable(v)
			}
			if err != nil {
				bad(val, "%s: %v", key.Value, err)
				invalid(key)
				continue
			}
			if t.Extra == nil {
				t.Extra = map[string]any{}
			}
			t.Extra[key.Value] = v
		}
	}
	return t, problems
}

// NormalizeSprint turns "07" into "7" so sprint numbers compare as numbers.
// Anything that isn't a whole number is returned as written.
func NormalizeSprint(s string) string {
	if n, err := strconv.Atoi(s); err == nil {
		return strconv.Itoa(n)
	}
	return s
}

func parseSprints(rel string, data []byte) ([]Sprint, []Problem) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, []Problem{{Path: rel, Msg: "bad YAML: " + err.Error()}}
	}
	if len(doc.Content) == 0 {
		return nil, nil
	}
	list := doc.Content[0]
	if list.Kind != yaml.SequenceNode {
		return nil, []Problem{{Path: rel, Line: list.Line, Msg: "the sprints file must be a list of sprints"}}
	}

	var sprints []Sprint
	var problems []Problem
	for _, item := range list.Content {
		var raw struct {
			Number *int   `yaml:"number"`
			Start  string `yaml:"start"`
			End    string `yaml:"end"`
			Goal   string `yaml:"goal"`
			State  string `yaml:"state"`
		}
		if err := item.Decode(&raw); err != nil {
			problems = append(problems, Problem{Path: rel, Line: item.Line, Msg: "bad sprint: " + err.Error()})
			continue
		}
		if raw.Number == nil {
			problems = append(problems, Problem{Path: rel, Line: item.Line, Msg: "sprint without a number"})
			continue
		}
		s := Sprint{Number: *raw.Number, Goal: raw.Goal, State: raw.State, Line: item.Line, StateLine: item.Line}
		for i := 0; i+1 < len(item.Content); i += 2 {
			if item.Content[i].Value == "state" {
				s.StateLine = item.Content[i].Line
			}
		}
		var err error
		if s.Start, err = parseDate(raw.Start); err != nil {
			problems = append(problems, Problem{Path: rel, Line: item.Line, Msg: fmt.Sprintf("sprint %d start: %v", s.Number, err)})
			continue
		}
		if s.End, err = parseDate(raw.End); err != nil {
			problems = append(problems, Problem{Path: rel, Line: item.Line, Msg: fmt.Sprintf("sprint %d end: %v", s.Number, err)})
			continue
		}
		sprints = append(sprints, s)
	}
	return sprints, problems
}

func parseDate(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, fmt.Errorf("missing, want a date like 2026-11-04")
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a date like 2026-11-04", s)
	}
	return t, nil
}

// CurrentSprint is the current sprint's number: the active one (see StateOn),
// with one marked active in the sprints file before one that's active by its
// dates. When none is active, as between sprints, it's the first planned
// sprint by start, else the last sprint, which is where the board opens. nil
// when there are no sprints.
func CurrentSprint(sprints []Sprint, now time.Time) *int {
	var active, planned, last *Sprint
	for i := range sprints {
		sp := &sprints[i]
		switch sp.StateOn(now) {
		case SprintActive:
			if active == nil || (sp.State == SprintActive && active.State != SprintActive) {
				active = sp
			}
		case SprintPlanned:
			if planned == nil || sp.Start.Before(planned.Start) {
				planned = sp
			}
		}
		if last == nil || sp.Number > last.Number {
			last = sp
		}
	}
	for _, sp := range []*Sprint{active, planned, last} {
		if sp != nil {
			return &sp.Number
		}
	}
	return nil
}
