package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"sprintdown/internal/config"
	"sprintdown/internal/importer"
	"sprintdown/internal/tickets"
)

// pairs is a flag of from=to pairs, such as --map 'Summary=title,Key=id'. It
// can be given more than once. A from or to with a comma or an = in it can't
// be given.
type pairs map[string]string

func (p pairs) String() string { return "" }

func (p pairs) Set(s string) error {
	for _, part := range strings.Split(s, ",") {
		from, to, ok := strings.Cut(part, "=")
		if !ok {
			return fmt.Errorf("%q: want from=to", part)
		}
		p[strings.TrimSpace(from)] = strings.TrimSpace(to)
	}
	return nil
}

const importAbout = `Turn another tracker's export, CSV or JSON, into ticket files, and commit them in
one commit. Nothing is written until sprintdown check passes on the result.

A column named like a field, such as title or depends_on, fills it; --map names
the others. Keys that match the ID pattern are kept; otherwise every ticket is
renumbered, depends_on too. Statuses and sprints this project doesn't have are
listed, to map with --status and --sprint.`

// runImport imports the export FILE. It exits 1 when there's something to map
// or a problem to fix first, and 2 when it can't run.
func runImport(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	maps, statuses, sprints := pairs{}, pairs{}, pairs{}
	var format string
	flags, files, code := parseFlagsAndArgs("import", "FILE", importAbout, args, stderr, serveOnlyFlags, func(fs *flag.FlagSet) {
		fs.Var(maps, "map", "columns to fields, as `Column=field,...`, such as 'Summary=title,Key=id'; field - leaves a column out")
		fs.Var(statuses, "status", "the export's statuses to this project's, as `Value=status,...`")
		fs.Var(sprints, "sprint", "the export's sprints to this project's, as `Value=sprint,...`: a sprint number or backlog")
		fs.StringVar(&format, "format", "", "csv or json; by default from FILE's extension")
	})
	if flags == nil {
		return code
	}
	if len(files) != 1 {
		fmt.Fprintln(stderr, "import: give one export to import, such as sprintdown import export.csv")
		return 2
	}
	file := files[0]
	if format == "" {
		if format = importer.FormatOf(file); format == "" {
			fmt.Fprintf(stderr, "import: can't tell the format of %s: give --format csv or --format json\n", file)
			return 2
		}
	}

	c, err := config.Load(flags, getenv)
	if err != nil {
		fmt.Fprintf(stderr, "import: %v\n", err)
		return 2
	}
	b, err := loadForImport(c)
	if err != nil {
		fmt.Fprintf(stderr, "import: %v\n", err)
		return 2
	}
	f, err := os.Open(file)
	if err != nil {
		fmt.Fprintf(stderr, "import: %v\n", err)
		return 2
	}
	t, err := importer.Read(f, format)
	f.Close()
	if err != nil {
		fmt.Fprintf(stderr, "import: %s: %v\n", file, err)
		return 2
	}

	res, err := importer.Plan(c, b, t, importer.Options{Map: maps, Statuses: statuses, Sprints: sprints})
	var unmapped *importer.UnmappedError
	var problems *importer.ProblemsError
	switch {
	case errors.As(err, &unmapped):
		printUnmapped(stderr, c, b, unmapped)
		return 1
	case errors.As(err, &problems):
		for _, p := range problems.Problems {
			fmt.Fprintln(stdout, p)
		}
		fmt.Fprintf(stderr, "import: nothing was written: the tickets would have %d problem(s), listed above, that they don't have now\n", len(problems.Problems))
		return 1
	case err != nil:
		fmt.Fprintf(stderr, "import: %s: %v\n", file, err)
		return 1
	}

	commit, err := importer.Write(c, res, filepath.Base(file))
	if err != nil {
		fmt.Fprintf(stderr, "import: nothing was written: %v\n", err)
		return 2
	}
	first, last := res.Files[0].ID, res.Files[len(res.Files)-1].ID
	ids := first
	if len(res.Files) > 1 {
		ids += " to " + last
	}
	fmt.Fprintf(stdout, "imported %d ticket(s) into %s, %s, in commit %.7s\n", len(res.Files), c.TicketsDir, ids, commit)
	if res.Renumbered {
		fmt.Fprintf(stdout, "renumbered: the export's keys don't all match %s, so the commit message lists each ticket's old key\n", c.IDRegexp)
	}
	if len(res.LeftOut) > 0 {
		fmt.Fprintf(stdout, "left out: %s; --map one to a field to import it\n", strings.Join(res.LeftOut, ", "))
	}
	return 0
}

// loadForImport loads the tickets repo. A tickets dir that isn't there yet,
// as in a new repo, has no tickets.
func loadForImport(c *config.Config) (*tickets.Board, error) {
	if _, err := os.Stat(filepath.Join(c.Repo, filepath.FromSlash(c.TicketsDir))); errors.Is(err, os.ErrNotExist) {
		sprints, problems := tickets.LoadSprints(c.Repo, c.SprintsFile)
		return &tickets.Board{Sprints: sprints, Problems: problems}, nil
	}
	return tickets.Load(c.Repo, c.TicketsDir, c.SprintsFile, c.IDRegexp)
}

// printUnmapped lists the statuses and sprints to map, what they can map to,
// and an example.
func printUnmapped(w io.Writer, c *config.Config, b *tickets.Board, u *importer.UnmappedError) {
	fmt.Fprintln(w, "import: nothing was written: these statuses and sprints of the export aren't in this project, so map each one:")
	show := func(v string) string {
		if v == "" {
			return "(empty)"
		}
		return strconv.Quote(v)
	}
	var example []string
	for _, v := range u.Statuses {
		fmt.Fprintf(w, "  status %s: %d ticket(s)\n", show(v.Value), v.Count)
	}
	if len(u.Statuses) > 0 {
		fmt.Fprintf(w, "    with --status, to one of: %s\n", strings.Join(c.KnownStatuses(), ", "))
		v, to := u.Statuses[0].Value, c.Statuses[0]
		for _, s := range c.KnownStatuses() {
			if strings.EqualFold(s, v) {
				to = s
			}
		}
		example = append(example, fmt.Sprintf("--status '%s=%s'", v, to))
	}
	for _, v := range u.Sprints {
		fmt.Fprintf(w, "  sprint %s: %d ticket(s)\n", show(v.Value), v.Count)
	}
	if len(u.Sprints) > 0 {
		var to []string
		for _, s := range b.Sprints {
			to = append(to, strconv.Itoa(s.Number))
		}
		to = append(to, tickets.Backlog)
		fmt.Fprintf(w, "    with --sprint, to one of: %s\n", strings.Join(to, ", "))
		example = append(example, fmt.Sprintf("--sprint '%s=%s'", u.Sprints[0].Value, tickets.Backlog))
	}
	fmt.Fprintf(w, "For example: %s\n", strings.Join(example, " "))
}
