package config

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Person is an entry of the people setting: a handle, and the name the page
// shows for it, "" when it has none. A name is only shown, never saved in a
// ticket, whose owner stays the handle.
type Person struct {
	Handle string `json:"handle"`
	Name   string `json:"name,omitempty"`
	// line is the entry's line in the settings file, for its messages, 0 when
	// it came from a flag or variable. A Config's People have none.
	line int
}

// UnmarshalYAML reads an entry of people from the settings file: a handle, as
// in "- bo", or a handle with its name, as in "- alice: Alice Smith".
func (p *Person) UnmarshalYAML(n *yaml.Node) error {
	p.line = n.Line
	switch {
	case n.Kind == yaml.ScalarNode:
		if n.Tag != "!!null" {
			p.Handle = n.Value
		}
		return nil
	case n.Kind == yaml.MappingNode && len(n.Content) == 2 &&
		n.Content[0].Kind == yaml.ScalarNode && n.Content[1].Kind == yaml.ScalarNode:
		key, val := n.Content[0], n.Content[1]
		if key.Tag != "!!null" {
			p.Handle = key.Value
		}
		if val.Tag != "!!null" {
			p.Name = strings.TrimSpace(val.Value)
		}
		if p.Name == "" && p.Handle != "" {
			return fmt.Errorf("people, line %d: %q has an empty name: give it one, as in \"- %s: Full Name\", or write the handle alone, \"- %s\", which sprintdown check --fix does", n.Line, p.Handle, p.Handle, p.Handle)
		}
		return nil
	}
	return fmt.Errorf("people, line %d: want a handle, as in \"- bo\", or a handle with its name, as in \"- alice: Alice Smith\"", n.Line)
}

// checkPeople checks a people setting as one layer gives it: from is "" for
// the settings file, else the flag or variable it came from. Each handle must be
// there, and be listed once. A message says how to fix the mistake where it is.
func checkPeople(ps []Person, from string) error {
	inFile := from == ""
	byHandle := map[string][]Person{}
	for _, p := range ps {
		if p.Handle == "" {
			if inFile {
				return fmt.Errorf("people, line %d: an entry with no handle: give it one, as in \"- bo\", or take it out, which sprintdown check --fix does", p.line)
			}
			return fmt.Errorf("%s: an entry with no handle: write them as alice=Alice Smith,bo", from)
		}
		byHandle[p.Handle] = append(byHandle[p.Handle], p)
	}
	for _, p := range ps {
		same := byHandle[p.Handle]
		if len(same) < 2 {
			continue
		}
		var names []string
		for _, q := range same {
			if q.Name != "" && !slices.Contains(names, q.Name) {
				names = append(names, q.Name)
			}
		}
		if !inFile {
			return fmt.Errorf("%s: %q is listed twice: give each handle once, as in alice=Alice Smith,bo", from, p.Handle)
		}
		lines := make([]int, len(same))
		for i, q := range same {
			lines[i] = q.line
		}
		keep := "- " + p.Handle
		if len(names) > 0 {
			keep += ": " + names[0]
		}
		fix := ", or run sprintdown check --fix"
		if len(names) > 1 {
			fix = ", the one with the right name"
		}
		return fmt.Errorf("people: %q is listed %s, %s: keep one, such as %q%s", p.Handle, times(len(same)), onLines(lines), keep, fix)
	}
	return nil
}

// times is how many times something is listed: twice, or 3 times.
func times(n int) string {
	if n == 2 {
		return "twice"
	}
	return strconv.Itoa(n) + " times"
}

// onLines says where entries are, each line once: "on line 2", or "on lines 2
// and 4", or "on lines 2, 4 and 6".
func onLines(lines []int) string {
	var items []string
	for _, l := range lines {
		if s := strconv.Itoa(l); !slices.Contains(items, s) {
			items = append(items, s)
		}
	}
	if len(items) == 1 {
		return "on line " + items[0]
	}
	return "on lines " + strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// Handles are the people setting's handles, in its order.
func (c *Config) Handles() []string {
	if c.People == nil {
		return nil
	}
	out := make([]string, len(c.People))
	for i, p := range c.People {
		out[i] = p.Handle
	}
	return out
}

// Names are the names the people setting gives, by handle. It's nil when it
// gives none.
func (c *Config) Names() map[string]string {
	var out map[string]string
	for _, p := range c.People {
		if p.Name != "" {
			if out == nil {
				out = map[string]string{}
			}
			out[p.Handle] = p.Name
		}
	}
	return out
}
