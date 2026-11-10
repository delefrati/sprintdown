// Package importer turns another tracker's export, CSV or JSON, into ticket
// files, as described in the design's "Importing tickets". Read reads the
// export, Plan works out every file and checks the result, and Write writes
// them and commits them in one commit. Nothing is written until the plan has
// no problems.
package importer

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"sprintdown/internal/check"
	"sprintdown/internal/config"
	"sprintdown/internal/tickets"
	"sprintdown/internal/worktree"
)

// Table is an export as rows of cells. A cell is a list of values: one for a
// CSV cell or a JSON string or number, several for a JSON list, none for an
// empty one.
type Table struct {
	Columns []string // in the file's order for CSV, by name for JSON
	Rows    []Row
}

// Row is one ticket in the export.
type Row struct {
	Where string // such as "line 4" or "item 2", for messages
	Cells map[string][]string
}

// Read reads an export in format, "csv" or "json". CSV has a header row
// naming the columns. JSON is a list of objects whose values are strings,
// numbers, true or false, null, or lists of those.
func Read(r io.Reader, format string) (*Table, error) {
	switch format {
	case "csv":
		return readCSV(r)
	case "json":
		return readJSON(r)
	}
	return nil, fmt.Errorf("unknown format %q: use csv or json", format)
}

// FormatOf is the format for a file name by its extension, or "".
func FormatOf(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".csv":
		return "csv"
	case ".json":
		return "json"
	}
	return ""
}

func readCSV(r io.Reader) (*Table, error) {
	cr := csv.NewReader(r)
	header, err := cr.Read()
	if err == io.EOF {
		return nil, fmt.Errorf("the export is empty")
	}
	if err != nil {
		return nil, err
	}
	t := &Table{}
	seen := map[string]bool{}
	for i, name := range header {
		if i == 0 {
			name = strings.TrimPrefix(name, "\ufeff") // a byte order mark, as spreadsheets write
		}
		name = strings.TrimSpace(name)
		switch {
		case name == "":
			return nil, fmt.Errorf("column %d has no name in the header row", i+1)
		case seen[name]:
			return nil, fmt.Errorf("two columns are named %q", name)
		}
		seen[name] = true
		t.Columns = append(t.Columns, name)
	}
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			return t, nil
		}
		if err != nil {
			return nil, err
		}
		line, _ := cr.FieldPos(0)
		row := Row{Where: fmt.Sprintf("line %d", line), Cells: map[string][]string{}}
		for i, v := range rec {
			if v = strings.TrimSpace(v); v != "" {
				row.Cells[t.Columns[i]] = []string{v}
			}
		}
		t.Rows = append(t.Rows, row)
	}
}

func readJSON(r io.Reader) (*Table, error) {
	dec := json.NewDecoder(r)
	dec.UseNumber()
	var items []map[string]any
	if err := dec.Decode(&items); err != nil {
		return nil, fmt.Errorf("the export must be a JSON list of objects: %w", err)
	}
	t := &Table{}
	seen := map[string]bool{}
	for i, item := range items {
		row := Row{Where: fmt.Sprintf("item %d", i+1), Cells: map[string][]string{}}
		for name, v := range item {
			if !seen[name] {
				seen[name] = true
				t.Columns = append(t.Columns, name)
			}
			vals, err := jsonValues(v)
			if err != nil {
				return nil, fmt.Errorf("%s: %s %w", row.Where, name, err)
			}
			if len(vals) > 0 {
				row.Cells[name] = vals
			}
		}
		t.Rows = append(t.Rows, row)
	}
	sort.Strings(t.Columns)
	return t, nil
}

// jsonValues is a JSON value as a cell.
func jsonValues(v any) ([]string, error) {
	switch v := v.(type) {
	case nil:
		return nil, nil
	case string:
		if v = strings.TrimSpace(v); v == "" {
			return nil, nil
		}
		return []string{v}, nil
	case json.Number:
		return []string{v.String()}, nil
	case bool:
		return []string{strconv.FormatBool(v)}, nil
	case []any:
		var out []string
		for _, x := range v {
			if _, ok := x.([]any); ok {
				return nil, fmt.Errorf("is a list of lists; flatten the export first")
			}
			vals, err := jsonValues(x)
			if err != nil {
				return nil, err
			}
			out = append(out, vals...)
		}
		return out, nil
	}
	return nil, fmt.Errorf("is an object; flatten the export first, so each field is a string, a number or a list")
}

// Options say how the export's columns and values become fields.
type Options struct {
	// Map takes a column to the field it fills, such as "Summary" to "title",
	// or to "-" to leave it out. A column it doesn't name fills the field of
	// the same name, case aside, when there's one: a known field or body.
	// Any other column is left out.
	Map map[string]string
	// Statuses and Sprints take a value in the export to a status, or to a
	// sprint number or backlog. A value that isn't mapped must be one already.
	Statuses map[string]string
	Sprints  map[string]string
}

// Field names a column can fill, other than any field of its own: the known
// fields, then the body.
var knownFields = append(slices.Clone(tickets.FieldOrder), "type", "color", "body")

var fieldName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// File is one ticket file to write.
type File struct {
	Path string // relative to the repo, with forward slashes
	ID   string
	From string // the export's key, or "" when it had none
	Data []byte
}

// Result is what an import would write.
type Result struct {
	Files []File
	// Left out are the export's columns that fill no field.
	LeftOut []string
	// Renumbered says the export's keys didn't match the ID pattern, so the
	// tickets got new IDs.
	Renumbered bool
}

// Value is an export value that isn't a status or a sprint the project has,
// with how many tickets have it.
type Value struct {
	Value string
	Count int
}

// UnmappedError lists the statuses and sprints of the export that the
// project doesn't have, for the user to map. Nothing is guessed.
type UnmappedError struct {
	Statuses []Value
	Sprints  []Value
}

func (e *UnmappedError) Error() string {
	return fmt.Sprintf("%d status(es) and %d sprint(s) of the export aren't in this project", len(e.Statuses), len(e.Sprints))
}

// ProblemsError is the problems the import would add to the tickets repo, as
// sprintdown check would report them, on the files it would write.
type ProblemsError struct {
	Problems []tickets.Problem
}

func (e *ProblemsError) Error() string {
	return fmt.Sprintf("the import would add %d problem(s)", len(e.Problems))
}

// Plan works out the ticket files for every row of t, for the tickets repo
// that c describes and b holds now. It writes nothing. It fails with an
// *UnmappedError when there are statuses or sprints to map, and with a
// *ProblemsError when the result would add problems to what check finds now.
func Plan(c *config.Config, b *tickets.Board, t *Table, o Options) (*Result, error) {
	if len(t.Rows) == 0 {
		return nil, fmt.Errorf("the export has no tickets")
	}
	fields, leftOut, err := columns(t.Columns, o.Map)
	if err != nil {
		return nil, err
	}
	res := &Result{LeftOut: leftOut}

	// Each row's values by field.
	rows := make([]map[string][]string, len(t.Rows))
	for i, r := range t.Rows {
		rows[i] = map[string][]string{}
		for col, vals := range r.Cells {
			if f := fields[col]; f != "" {
				rows[i][f] = vals
			}
		}
	}
	if err := mapValues(c, b, t, rows, o); err != nil {
		return nil, err
	}

	ids, err := newIDs(c, b, t, rows, res)
	if err != nil {
		return nil, err
	}

	dir := path.Clean(strings.Trim(filepath.ToSlash(c.TicketsDir), "/"))
	taken := map[string]bool{}
	for _, x := range b.Tickets {
		taken[x.ID] = true
	}
	for i, r := range t.Rows {
		id := ids[i]
		p := path.Join(dir, id+".md")
		if taken[id] {
			return nil, fmt.Errorf("%s: %s is already a ticket in %s", r.Where, id, dir)
		}
		if _, err := os.Stat(filepath.Join(c.Repo, filepath.FromSlash(p))); err == nil {
			return nil, fmt.Errorf("%s: %s is already there", r.Where, p)
		}
		data, err := render(id, rows[i])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", r.Where, err)
		}
		res.Files = append(res.Files, File{Path: p, ID: id, From: one(rows[i]["id"]), Data: data})
	}

	if problems := added(c, b, res.Files); len(problems) > 0 {
		return nil, &ProblemsError{Problems: problems}
	}
	return res, nil
}

// columns works out the field each column fills, and the columns left out.
func columns(cols []string, m map[string]string) (fields map[string]string, leftOut []string, err error) {
	for col := range m {
		if !slices.Contains(cols, col) {
			return nil, nil, fmt.Errorf("--map names %q, but the export has no such column; its columns are %s", col, strings.Join(cols, ", "))
		}
	}
	fields = map[string]string{}
	filled := map[string]string{} // field -> column
	for _, col := range cols {
		f, ok := m[col]
		if !ok {
			if i := slices.Index(knownFields, strings.ToLower(col)); i >= 0 {
				f = knownFields[i]
			}
		}
		if f == "" || f == "-" {
			leftOut = append(leftOut, col)
			continue
		}
		if !fieldName.MatchString(f) {
			return nil, nil, fmt.Errorf("--map %s=%s: a field name is letters, digits, - and _", col, f)
		}
		if other, ok := filled[f]; ok {
			return nil, nil, fmt.Errorf("columns %q and %q both fill %s", other, col, f)
		}
		filled[f] = col
		fields[col] = f
	}
	return fields, leftOut, nil
}

// one is a cell as one value, with a list's values joined.
func one(vals []string) string {
	return strings.Join(vals, ", ")
}

// mapValues maps the rows' statuses and sprints, in place, and fails with an
// *UnmappedError for those the project doesn't have. An empty sprint is the
// backlog. An empty status is a value to map too, as "".
func mapValues(c *config.Config, b *tickets.Board, t *Table, rows []map[string][]string, o Options) error {
	known := c.KnownStatuses()
	isSprint := func(s string) bool {
		if s == tickets.Backlog {
			return true
		}
		n, err := strconv.Atoi(s)
		return err == nil && slices.ContainsFunc(b.Sprints, func(sp tickets.Sprint) bool { return sp.Number == n })
	}
	for from, to := range o.Statuses {
		if !slices.Contains(known, to) {
			return fmt.Errorf("--status %s=%s: %s isn't a status here; the statuses are %s", from, to, to, strings.Join(known, ", "))
		}
	}
	for from, to := range o.Sprints {
		if !isSprint(tickets.NormalizeSprint(to)) {
			return fmt.Errorf("--sprint %s=%s: %s isn't a sprint number in %s, or %s", from, to, to, c.SprintsFile, tickets.Backlog)
		}
	}

	var statuses, sprints []Value
	count := func(list []Value, v string) []Value {
		if i := slices.IndexFunc(list, func(x Value) bool { return x.Value == v }); i >= 0 {
			list[i].Count++
			return list
		}
		return append(list, Value{Value: v, Count: 1})
	}
	for i := range t.Rows {
		r := rows[i]
		status := one(r["status"])
		if to, ok := o.Statuses[status]; ok {
			status = to
		}
		if !slices.Contains(known, status) {
			statuses = count(statuses, status)
		}
		r["status"] = []string{status}

		sprint := one(r["sprint"])
		if to, ok := o.Sprints[sprint]; ok {
			sprint = to
		} else if sprint == "" {
			sprint = tickets.Backlog
		}
		sprint = tickets.NormalizeSprint(sprint)
		if !isSprint(sprint) {
			sprints = count(sprints, sprint)
		}
		r["sprint"] = []string{sprint}
	}
	if len(statuses) > 0 || len(sprints) > 0 {
		return &UnmappedError{Statuses: statuses, Sprints: sprints}
	}
	return nil
}

// newIDs gives each row its ID. When every row's key matches the ID pattern,
// the keys are kept. Otherwise every ticket gets a new one, in the export's
// order, from the highest number in the tickets dir plus one, and the rows'
// depends_on are renumbered to match, in place.
func newIDs(c *config.Config, b *tickets.Board, t *Table, rows []map[string][]string, res *Result) ([]string, error) {
	keys := make([]string, len(rows))
	keep := true
	where := map[string]string{}
	for i, r := range rows {
		k := one(r["id"])
		keys[i] = k
		keep = keep && c.IDRegexp.MatchString(k)
		if k == "" {
			continue
		}
		if w, ok := where[k]; ok {
			return nil, fmt.Errorf("%s and %s both have the key %s", w, t.Rows[i].Where, k)
		}
		where[k] = t.Rows[i].Where
	}
	if keep {
		return keys, nil
	}

	res.Renumbered = true
	prefix := c.IDPrefix + "-"
	high := 0
	see := func(id string) {
		if n, err := strconv.Atoi(strings.TrimPrefix(id, prefix)); err == nil && strings.HasPrefix(id, prefix) && n > high {
			high = n
		}
	}
	for _, x := range b.Tickets {
		see(x.ID)
	}
	files, _ := tickets.Files(filepath.Join(c.Repo, filepath.FromSlash(c.TicketsDir)))
	for _, f := range files {
		see(strings.TrimSuffix(filepath.Base(f), ".md"))
	}
	ids := make([]string, len(rows))
	renamed := map[string]string{}
	for i := range rows {
		ids[i] = prefix + strconv.Itoa(high+1+i)
		if keys[i] != "" {
			renamed[keys[i]] = ids[i]
		}
	}
	for _, r := range rows {
		deps := dependsOn(r["depends_on"])
		for j, d := range deps {
			if to, ok := renamed[d]; ok {
				deps[j] = to
			}
		}
		r["depends_on"] = deps
	}
	return ids, nil
}

var listSep = regexp.MustCompile(`[,;\s]+`)

// dependsOn is a depends_on cell as IDs: a list, or IDs in one value
// separated by commas, semicolons or spaces.
func dependsOn(vals []string) []string {
	var out []string
	for _, v := range vals {
		for _, id := range listSep.Split(v, -1) {
			if id != "" {
				out = append(out, id)
			}
		}
	}
	return out
}

// render writes a ticket file in the design's format, as the board's create
// does: the known fields in their order, then type and color, then the
// others by name, then the body. Each is set with EditField, so it's written
// as an edit would write it.
func render(id string, r map[string][]string) ([]byte, error) {
	data := []byte("---\nid: " + id + "\ntitle: \"\"\n---\n")
	var others []string
	for f := range r {
		if !slices.Contains(knownFields, f) {
			others = append(others, f)
		}
	}
	sort.Strings(others)
	for _, f := range slices.Concat(knownFields[1:len(knownFields)-1], others) {
		vals, ok := r[f]
		if !ok {
			continue
		}
		var value any = one(vals)
		switch f {
		case "points", "rank":
			if one(vals) == "" {
				continue
			}
			n, err := strconv.ParseFloat(one(vals), 64)
			if err != nil {
				return nil, fmt.Errorf("%s %q isn't a number", f, one(vals))
			}
			value = n
		case "depends_on":
			value = dependsOn(vals)
		}
		var err error
		if data, err = tickets.EditField(data, f, value); err != nil {
			return nil, err
		}
	}
	if body, ok := r["body"]; ok {
		// A list's values are paragraphs.
		return tickets.EditField(data, "body", strings.Join(body, "\n\n"))
	}
	return data, nil
}

// added is the problems check finds with files written into b that it
// doesn't find in b now, so a repo with problems of its own can still take
// an import that adds none.
func added(c *config.Config, b *tickets.Board, files []File) []tickets.Problem {
	before := map[string]bool{}
	for _, p := range check.Run(c, b) {
		before[p.String()] = true
	}
	after := &tickets.Board{Tickets: slices.Clone(b.Tickets), Sprints: b.Sprints, Problems: slices.Clone(b.Problems)}
	for _, f := range files {
		t, problems := tickets.ParseFile(f.Path, f.Data, c.IDRegexp)
		after.Problems = append(after.Problems, problems...)
		if t != nil {
			after.Tickets = append(after.Tickets, *t)
		}
	}
	slices.SortFunc(after.Tickets, func(a, b tickets.Ticket) int { return strings.Compare(a.Path, b.Path) })
	var out []tickets.Problem
	for _, p := range check.Run(c, after) {
		if !before[p.String()] {
			out = append(out, p)
		}
	}
	return out
}

// Write writes the files of res into the tickets repo and commits them, and
// only them, in one commit. It returns the commit. When the commit fails, the
// files are taken away again.
func Write(c *config.Config, res *Result, source string) (string, error) {
	if _, err := worktree.Git(c.Repo, "rev-parse", "--show-toplevel"); err != nil {
		return "", fmt.Errorf("the tickets repo must be a git repo, to commit the import: %w", err)
	}
	var paths []string
	undo := func() {
		if len(paths) > 0 {
			_, _ = worktree.Git(c.Repo, append([]string{"rm", "-q", "--cached", "--ignore-unmatch", "--"}, paths...)...)
		}
		for _, p := range paths {
			_ = os.Remove(filepath.Join(c.Repo, filepath.FromSlash(p)))
		}
	}
	if err := os.MkdirAll(filepath.Join(c.Repo, filepath.FromSlash(c.TicketsDir)), 0o755); err != nil {
		return "", err
	}
	for _, f := range res.Files {
		full := filepath.Join(c.Repo, filepath.FromSlash(f.Path))
		w, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			undo()
			return "", err
		}
		paths = append(paths, f.Path)
		_, err = w.Write(f.Data)
		if cerr := w.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			undo()
			return "", err
		}
	}
	if _, err := worktree.Git(c.Repo, append([]string{"add", "--"}, paths...)...); err != nil {
		undo()
		return "", err
	}
	args := []string{"commit", "-q", "-m", message(res, source), "--"}
	if _, err := worktree.Git(c.Repo, append(args, paths...)...); err != nil {
		undo()
		return "", err
	}
	return worktree.Git(c.Repo, "rev-parse", "HEAD")
}

// message is the import's commit message: how many tickets and from where,
// then each new ID with the key it had, when they were renumbered.
func message(res *Result, source string) string {
	var b bytes.Buffer
	fmt.Fprintf(&b, "Import %d ticket%s", len(res.Files), map[bool]string{true: "", false: "s"}[len(res.Files) == 1])
	if source != "" {
		fmt.Fprintf(&b, " from %s", source)
	}
	if res.Renumbered {
		b.WriteString("\n\n")
		for _, f := range res.Files {
			if f.From != "" {
				fmt.Fprintf(&b, "%s: was %s\n", f.ID, f.From)
			}
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
