package config

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// PeopleFix is what FixPeople makes of a settings file's people setting.
type PeopleFix struct {
	// Data is the file with the fixes, the same bytes as given when there are none.
	Data []byte
	// Changes are the lines it changed, in the file's order.
	Changes []LineChange
	// Left are the mistakes it leaves as they are, each saying why.
	Left []string
}

// LineChange is a line of the file that FixPeople changed: Old is its text, and
// New its text now, nil when it's taken out. Line counts from 1.
type LineChange struct {
	Line int
	Old  string
	New  *string
}

// peopleEntry is an entry of the people setting, as FixPeople reads it.
type peopleEntry struct {
	node         *yaml.Node
	handle, name string
	// readable says it's a handle, or a handle with its name.
	readable bool
	// emptyName says it's a handle with an empty name, as in "- alice:".
	emptyName bool
	// oneLine says it's on one line of its own in a block list, so its line can be
	// changed or taken out with nothing else on it.
	oneLine bool
}

// FixPeople fixes what it safely can in the people setting of a settings file,
// data, and leaves the rest of the file as it is, byte for byte, its comments
// included:
//   - a handle listed more than once becomes one entry, where the first one
//     was, with the name if only one of them has one;
//   - an empty name, as in "- alice:", becomes the handle alone;
//   - an entry with no handle is taken out.
//
// It never adds a name. A handle listed with two different names, and an entry
// it can't read, are left as they are, in Left, since only a person can say
// what's right. It writes nothing: the caller saves Data.
func FixPeople(data []byte) (PeopleFix, error) {
	out := PeopleFix{Data: data}
	// left are the mistakes it leaves, each said with at, which gives an entry's
	// line in the file as it ends up, after the lines taken out.
	var left []func(at func(int) int) string
	leave := func(f func(at func(int) int) string) { left = append(left, f) }
	done := func(at func(int) int) PeopleFix {
		for _, f := range left {
			out.Left = append(out.Left, f(at))
		}
		return out
	}
	same := func(l int) int { return l }
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return out, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return out, nil
	}
	var seq *yaml.Node
	for m, i := doc.Content[0], 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == "people" {
			seq = m.Content[i+1]
		}
	}
	if seq == nil || seq.Tag == "!!null" {
		return out, nil
	}
	if seq.Kind != yaml.SequenceNode {
		out.Left = append(out.Left, fmt.Sprintf("people, line %d: want a list of handles, which --fix can't make of it", seq.Line))
		return out, nil
	}

	lines := strings.Split(string(data), "\n")
	flow := seq.Style&yaml.FlowStyle != 0
	entries := make([]peopleEntry, len(seq.Content))
	for i, n := range seq.Content {
		entries[i] = readEntry(n, lines, flow)
		if !entries[i].readable {
			leave(func(at func(int) int) string {
				return fmt.Sprintf("people, line %d: want a handle, or a handle with its name: left as it is", at(n.Line))
			})
		}
	}

	// What becomes of each entry: kept as it is, taken out, or written as to.
	type plan struct {
		remove bool
		to     *Person
	}
	plans := make([]plan, len(entries))
	changed := false
	var handles []string
	byHandle := map[string][]int{}
	for i, e := range entries {
		switch {
		case !e.readable:
		case e.handle == "":
			plans[i].remove, changed = true, true
		default:
			if byHandle[e.handle] == nil {
				handles = append(handles, e.handle)
			}
			byHandle[e.handle] = append(byHandle[e.handle], i)
		}
	}
	for _, h := range handles {
		same := byHandle[h]
		var names []string
		for _, i := range same {
			if n := entries[i].name; n != "" && !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
		if len(names) > 1 {
			leave(func(at func(int) int) string {
				lines := make([]int, len(same))
				for k, i := range same {
					lines[k] = at(entries[i].node.Line)
				}
				return fmt.Sprintf("people: %q is listed with %d names, %s: keep the one with the right name by hand", h, len(names), onLines(lines))
			})
			continue
		}
		first := entries[same[0]]
		want := Person{Handle: h}
		if len(names) == 1 {
			want.Name = names[0]
		}
		if first.emptyName || first.name != want.Name {
			plans[same[0]].to, changed = &want, true
		}
		for _, i := range same[1:] {
			plans[i].remove, changed = true, true
		}
	}
	if !changed {
		return done(same), nil
	}

	// removed are the lines taken out, from 0, and at an entry's line once they are.
	removed := map[int]bool{}
	at := func(l int) int {
		n := l
		for r := range removed {
			if r < l-1 {
				n--
			}
		}
		return n
	}
	if flow {
		// The list is written again, as one, on its line.
		if slices.ContainsFunc(entries, func(e peopleEntry) bool { return !e.readable }) {
			leave(func(func(int) int) string {
				return fmt.Sprintf("people, line %d: a [ ] list with an entry --fix can't read, so it leaves the whole list: fix it by hand", seq.Line)
			})
			return done(same), nil
		}
		line := lines[seq.Line-1]
		start, end, ok := flowSpan(line, seq.Column)
		if !ok {
			leave(func(func(int) int) string {
				return fmt.Sprintf("people, line %d: a [ ] list over more than one line, which --fix leaves: fix it by hand", seq.Line)
			})
			return done(same), nil
		}
		var items []string
		for i, e := range entries {
			switch p := plans[i]; {
			case p.remove:
			case p.to != nil:
				items = append(items, personText(*p.to, true))
			default:
				items = append(items, personText(Person{Handle: e.handle, Name: e.name}, true))
			}
		}
		r := []rune(line)
		now := string(r[:start]) + "[" + strings.Join(items, ", ") + "]" + string(r[end:])
		out.Changes = append(out.Changes, LineChange{Line: seq.Line, Old: line, New: &now})
		lines[seq.Line-1] = now
	} else {
		// Each entry it changes must be on a line of its own, or nothing in a
		// group changes, so a name is never lost.
		for i, e := range entries {
			if (plans[i].remove || plans[i].to != nil) && !e.oneLine {
				leave(func(at func(int) int) string {
					return fmt.Sprintf("people, line %d: an entry over more than one line, or not on a line of its own, which --fix leaves: fix it by hand", at(e.node.Line))
				})
				group := []int{i}
				if e.handle != "" {
					group = byHandle[e.handle]
				}
				for _, j := range group {
					plans[j] = plan{}
				}
			}
		}
		for i, e := range entries {
			n := e.node.Line - 1
			switch p := plans[i]; {
			case p.remove:
				out.Changes = append(out.Changes, LineChange{Line: n + 1, Old: lines[n]})
				removed[n] = true
			case p.to != nil:
				now := blockLine(lines[n], e, *p.to)
				out.Changes = append(out.Changes, LineChange{Line: n + 1, Old: lines[n], New: &now})
				lines[n] = now
			}
		}
		kept := lines[:0:0]
		for n, l := range lines {
			if !removed[n] {
				kept = append(kept, l)
			}
		}
		lines = kept
	}
	if len(out.Changes) == 0 {
		return done(same), nil
	}
	slices.SortFunc(out.Changes, func(a, b LineChange) int { return a.Line - b.Line })
	fixed := []byte(strings.Join(lines, "\n"))
	// A fix that broke the file would be worse than the mistake.
	var check yaml.Node
	if err := yaml.Unmarshal(fixed, &check); err != nil {
		out.Changes = nil
		return done(same), fmt.Errorf("--fix would leave the file broken, so it changed nothing: %w", err)
	}
	out.Data = fixed
	return done(at), nil
}

// dashBefore is what a block list's entry has before it on its line: its
// indent and the dash.
var dashBefore = regexp.MustCompile(`^(\s*)-\s+$`)

// readEntry reads an entry of the people list, n, from the file's lines.
func readEntry(n *yaml.Node, lines []string, flow bool) peopleEntry {
	e := peopleEntry{node: n}
	var parts []*yaml.Node
	switch {
	case n.Kind == yaml.ScalarNode:
		if n.Tag != "!!null" {
			e.handle = n.Value
		}
		e.readable, parts = true, []*yaml.Node{n}
	case n.Kind == yaml.MappingNode && len(n.Content) == 2 &&
		n.Content[0].Kind == yaml.ScalarNode && n.Content[1].Kind == yaml.ScalarNode:
		key, val := n.Content[0], n.Content[1]
		if key.Tag != "!!null" {
			e.handle = key.Value
		}
		if val.Tag != "!!null" {
			e.name = strings.TrimSpace(val.Value)
		}
		e.emptyName = e.name == ""
		e.readable, parts = true, []*yaml.Node{key, val}
	}
	if !e.readable || flow || n.Line > len(lines) {
		return e
	}
	// One line of its own: the dash and the entry start it, every part of the
	// entry is on it, as a plain or quoted scalar, and the next line doesn't go
	// on with it.
	line := []rune(lines[n.Line-1])
	if n.Column-1 > len(line) || !dashBefore.MatchString(string(line[:n.Column-1])) {
		return e
	}
	for _, p := range parts {
		if p.Line != n.Line || p.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 || strings.Contains(p.Value, "\n") {
			return e
		}
	}
	indent := len(dashBefore.FindStringSubmatch(string(line[:n.Column-1]))[1])
	if n.Line < len(lines) {
		next := strings.TrimRight(lines[n.Line], "\r")
		trimmed := strings.TrimLeft(next, " \t")
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") && len(next)-len(trimmed) > indent {
			return e
		}
	}
	e.oneLine = true
	return e
}

// blockLine is old, an entry's line in a block list, with the entry written as
// p: its indent and dash, and its comment, are kept.
func blockLine(old string, e peopleEntry, p Person) string {
	cr := ""
	if strings.HasSuffix(old, "\r") {
		cr = "\r"
	}
	before := string([]rune(old)[:e.node.Column-1])
	comment := e.node.LineComment
	for _, c := range e.node.Content {
		if comment == "" {
			comment = c.LineComment
		}
	}
	if comment != "" {
		comment = " " + comment
	}
	return before + personText(p, false) + comment + cr
}

// personText is p as an entry of the people list: the handle alone, or the
// handle with its name, in a [ ] list with braces.
func personText(p Person, flow bool) string {
	if p.Name == "" {
		return yamlText(p.Handle, flow)
	}
	t := yamlText(p.Handle, flow) + ": " + yamlText(p.Name, flow)
	if flow {
		return "{" + t + "}"
	}
	return t
}

// yamlText is s as a YAML scalar, quoted when it has to be: in a [ ] list, also
// when it has a comma, bracket or brace.
func yamlText(s string, flow bool) string {
	b, err := yaml.Marshal(s)
	t := strings.TrimSuffix(string(b), "\n")
	quoted := strings.HasPrefix(t, `"`) || strings.HasPrefix(t, `'`)
	if err != nil || strings.Contains(t, "\n") || (flow && !quoted && strings.ContainsAny(t, ",[]{}")) {
		j, _ := json.Marshal(s) // a JSON string is a YAML double-quoted one
		return string(j)
	}
	return t
}

// flowSpan is where the [ ] list that starts at column col of line, counted
// from 1, is: its [ and the rune after its ]. It isn't ok when the list goes on
// past the line.
func flowSpan(line string, col int) (start, end int, ok bool) {
	r := []rune(line)
	start = col - 1
	if start < 0 || start >= len(r) || r[start] != '[' {
		return 0, 0, false
	}
	depth := 0
	for i := start; i < len(r); i++ {
		switch r[i] {
		case '\'':
			for i++; i < len(r); i++ {
				if r[i] == '\'' {
					if i+1 < len(r) && r[i+1] == '\'' {
						i++
						continue
					}
					break
				}
			}
		case '"':
			for i++; i < len(r) && r[i] != '"'; i++ {
				if r[i] == '\\' {
					i++
				}
			}
		case '[', '{':
			depth++
		case ']', '}':
			depth--
			if depth == 0 {
				return start, i + 1, true
			}
		}
	}
	return 0, 0, false
}
