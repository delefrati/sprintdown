// Package check validates a loaded tickets repo against the rules in the design:
//
//   - the ID matches the file name and the ID pattern;
//   - required fields (id, title, status, sprint) are present;
//   - status is one of the configured statuses and sprint exists;
//   - every depends_on target exists;
//   - no ID is used twice.
package check

import (
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"

	"sprintdown/internal/config"
	"sprintdown/internal/tickets"
)

// Run returns every problem in b: the ones found while loading, then the rule
// violations, sorted by file and line. An empty result means the repo is valid.
func Run(c *config.Config, b *tickets.Board) []tickets.Problem {
	problems := append([]tickets.Problem(nil), b.Problems...)

	// A field of the wrong type is already reported by the loader and loads as
	// empty. Don't also call it missing.
	loadProblemAt := map[string]bool{}
	for _, p := range b.Problems {
		loadProblemAt[fmt.Sprintf("%s:%d", p.Path, p.Line)] = true
	}

	sprints := map[int]bool{}
	for _, s := range b.Sprints {
		sprints[s.Number] = true
	}
	statuses := map[string]bool{}
	for _, s := range c.Statuses {
		statuses[s] = true
	}
	byID := map[string][]string{} // ID -> paths
	for _, t := range b.Tickets {
		if t.ID != "" {
			byID[t.ID] = append(byID[t.ID], t.Path)
		}
	}

	for _, t := range b.Tickets {
		bad := func(line int, format string, args ...any) {
			problems = append(problems, tickets.Problem{Path: t.Path, Line: line, Msg: fmt.Sprintf(format, args...)})
		}
		missing := func(field string, line int) {
			if line == 0 || !loadProblemAt[fmt.Sprintf("%s:%d", t.Path, line)] {
				bad(line, "%s is missing", field)
			}
		}

		// id
		if t.ID == "" {
			missing("id", 0)
		} else {
			if want := strings.TrimSuffix(path.Base(t.Path), ".md"); t.ID != want {
				bad(0, "id is %s but the file is named %s.md; they must match", t.ID, want)
			}
			if !c.IDRegexp.MatchString(t.ID) {
				bad(0, "id %q doesn't match the ID pattern %s", t.ID, c.IDRegexp)
			}
			if paths := byID[t.ID]; len(paths) > 1 {
				var others []string
				for _, p := range paths {
					if p != t.Path {
						others = append(others, p)
					}
				}
				bad(0, "id %s is also used by %s", t.ID, strings.Join(others, ", "))
			}
		}

		if t.Title == "" {
			missing("title", 0)
		}

		switch {
		case t.Status == "":
			missing("status", t.StatusLine)
		case !statuses[t.Status]:
			bad(t.StatusLine, "status %q is not one of the configured statuses: %s", t.Status, strings.Join(c.Statuses, ", "))
		}

		switch {
		case t.Sprint == "":
			missing("sprint", t.SprintLine)
		case t.Sprint == tickets.Backlog:
		default:
			n, err := strconv.Atoi(t.Sprint)
			if err != nil {
				bad(t.SprintLine, "sprint %q must be a sprint number or %s", t.Sprint, tickets.Backlog)
			} else if !sprints[n] {
				bad(t.SprintLine, "sprint %d is not in %s", n, c.SprintsFile)
			}
		}

		for _, d := range t.DependsOn {
			if len(byID[d]) == 0 {
				bad(0, "depends_on: %s doesn't exist", d)
			}
		}
	}

	sort.SliceStable(problems, func(i, j int) bool {
		if problems[i].Path != problems[j].Path {
			return problems[i].Path < problems[j].Path
		}
		return problems[i].Line < problems[j].Line
	})
	return problems
}
