// Package check validates a loaded tickets repo against the rules in the design:
//
//   - the ID matches the file name and the ID pattern;
//   - required fields (id, title, status, sprint) are present;
//   - status is one of the configured or cancelled statuses and sprint exists;
//   - each sprint's state is planned, active or closed, and one at most is active;
//   - every depends_on target exists;
//   - no ticket depends on itself, directly or in a loop;
//   - no ID is used twice.
package check

import (
	"cmp"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"sprintdown/internal/config"
	"sprintdown/internal/tickets"
)

// hexColor is what an epic ticket's color field must be.
var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Run returns every problem in b: the ones found while loading, then the rule
// violations, sorted by file and line. The result is never nil, and empty means
// the repo is valid.
func Run(c *config.Config, b *tickets.Board) []tickets.Problem {
	problems := append([]tickets.Problem{}, b.Problems...)

	sprints := map[int]bool{}
	for _, s := range b.Sprints {
		sprints[s.Number] = true
	}
	statuses := map[string]bool{}
	for _, s := range c.KnownStatuses() {
		statuses[s] = true
	}
	byID := map[string][]string{} // ID -> paths
	for _, t := range b.Tickets {
		if t.ID != "" {
			byID[t.ID] = append(byID[t.ID], t.Path)
		}
	}
	// A label couldn't say which of two epics with one title it means.
	epics := map[string][]string{} // title -> paths
	for _, t := range b.Tickets {
		if t.IsEpic() && t.Title != "" {
			epics[t.Title] = append(epics[t.Title], t.Path)
		}
	}
	loops := dependencyLoops(b.Tickets)

	for _, t := range b.Tickets {
		bad := func(line int, format string, args ...any) {
			problems = append(problems, tickets.Problem{Path: t.Path, Line: line, Msg: fmt.Sprintf(format, args...)})
		}
		// A field of the wrong type is already reported by the loader and loads
		// as empty. Don't also call it missing.
		missing := func(field string, line int) {
			if !t.Invalid[field] {
				bad(line, "%s is missing", field)
			}
		}

		// An epic's title is its label, so it's unique among the epics.
		if t.IsEpic() {
			if paths := epics[t.Title]; len(paths) > 1 {
				var others []string
				for _, p := range paths {
					if p != t.Path {
						others = append(others, p)
					}
				}
				bad(t.Lines["title"], "epic title %q is also used by %s", t.Title, strings.Join(others, ", "))
			}
			// By its line, as without quotes the # starts a comment, so there's no value.
			if line := t.Lines["color"]; line > 0 {
				if s, isText := t.Extra["color"].(string); !isText || !hexColor.MatchString(s) {
					bad(line, `color must be # and six hex digits in quotes, such as "#5ec59f"`)
				}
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
			missing("status", t.Lines["status"])
		case !statuses[t.Status]:
			bad(t.Lines["status"], "status %q is not one of the configured statuses: %s", t.Status, strings.Join(c.KnownStatuses(), ", "))
		}

		switch {
		case t.Sprint == "":
			missing("sprint", t.Lines["sprint"])
		case t.Sprint == tickets.Backlog:
		default:
			n, err := strconv.Atoi(t.Sprint)
			if err != nil {
				bad(t.Lines["sprint"], "sprint %q must be a sprint number or %s", t.Sprint, tickets.Backlog)
			} else if !sprints[n] {
				bad(t.Lines["sprint"], "sprint %d is not in %s", n, c.SprintsFile)
			}
		}

		for _, d := range t.DependsOn {
			if len(byID[d]) == 0 {
				bad(0, "depends_on: %s doesn't exist", d)
			}
		}
	}

	for _, t := range b.Tickets {
		if l, ok := loops[t.ID]; ok {
			problems = append(problems, tickets.Problem{Path: t.Path, Msg: "depends_on: loop " + strings.Join(l, " → ")})
		}
	}

	// Sprint states: one of the known ones, and one active sprint at most.
	var active []string
	for _, sp := range b.Sprints {
		if sp.State != "" && !slices.Contains(tickets.SprintStates, sp.State) {
			problems = append(problems, tickets.Problem{Path: c.SprintsFile, Line: sp.StateLine,
				Msg: fmt.Sprintf("sprint %d state %q is not one of %s", sp.Number, sp.State, strings.Join(tickets.SprintStates, ", "))})
		}
		if sp.State == tickets.SprintActive {
			active = append(active, strconv.Itoa(sp.Number))
			if len(active) > 1 {
				problems = append(problems, tickets.Problem{Path: c.SprintsFile, Line: sp.StateLine,
					Msg: fmt.Sprintf("sprint %d is active, and so is sprint %s; only one sprint can be active", sp.Number, active[0])})
			}
		}
	}

	slices.SortStableFunc(problems, func(a, b tickets.Problem) int {
		return cmp.Or(strings.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line))
	})
	return problems
}

// dependencyLoops finds the tickets that can never be ready because they
// depend on themselves, directly or through others. It maps each such ID to
// the shortest loop from it back to itself, such as [SPD-1 SPD-2 SPD-1], so
// each ticket is reported once even when it's in several loops. Targets that
// don't exist are left out; another rule reports them.
func dependencyLoops(ts []tickets.Ticket) map[string][]string {
	// The graph, from each ID to the IDs it depends on, in the order written.
	deps := map[string][]string{}
	var ids []string
	for _, t := range ts {
		if t.ID == "" {
			continue
		}
		if _, seen := deps[t.ID]; !seen {
			ids = append(ids, t.ID)
			deps[t.ID] = nil
		}
	}
	for _, t := range ts {
		for _, d := range t.DependsOn {
			if _, exists := deps[d]; exists && t.ID != "" && !slices.Contains(deps[t.ID], d) {
				deps[t.ID] = append(deps[t.ID], d)
			}
		}
	}

	// Tarjan's algorithm: group the IDs into strongly connected components.
	// Every ID in a component of two or more, or one that depends on itself,
	// is in a loop.
	index := map[string]int{}
	low := map[string]int{}
	onStack := map[string]bool{}
	var stack []string
	component := map[string]int{} // ID -> its component, for IDs in a loop
	var visit func(id string)
	visit = func(id string) {
		index[id] = len(index)
		low[id] = index[id]
		stack = append(stack, id)
		onStack[id] = true
		for _, d := range deps[id] {
			if _, seen := index[d]; !seen {
				visit(d)
				low[id] = min(low[id], low[d])
			} else if onStack[d] {
				low[id] = min(low[id], index[d])
			}
		}
		if low[id] != index[id] {
			return
		}
		i := slices.Index(stack, id)
		members := stack[i:]
		stack = stack[:i]
		for _, m := range members {
			onStack[m] = false
		}
		if len(members) > 1 || slices.Contains(deps[id], id) {
			for _, m := range members {
				component[m] = index[id]
			}
		}
	}
	for _, id := range ids {
		if _, seen := index[id]; !seen {
			visit(id)
		}
	}

	loops := map[string][]string{}
	for id, c := range component {
		loops[id] = shortestLoop(id, deps, func(d string) bool { c2, ok := component[d]; return ok && c2 == c })
	}
	return loops
}

// shortestLoop is the shortest path from id back to itself, following deps
// through IDs inside, breadth first, so ties go to the order deps are written.
func shortestLoop(id string, deps map[string][]string, inside func(string) bool) []string {
	from := map[string]string{} // ID -> the ID before it on the way from id
	queue := []string{id}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, d := range deps[cur] {
			if !inside(d) {
				continue
			}
			if d == id {
				path := []string{id}
				for at := cur; at != id; at = from[at] {
					path = append(path, at)
				}
				path = append(path, id)
				slices.Reverse(path)
				return path
			}
			if _, seen := from[d]; !seen {
				from[d] = cur
				queue = append(queue, d)
			}
		}
	}
	return nil // not reached: every ID in a component has a way back
}
