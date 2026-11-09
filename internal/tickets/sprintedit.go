package tickets

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// sprintLine matches a key: value line of a sprint, the first of which has the
// list's dash before the key.
var sprintLine = regexp.MustCompile(`^(\s*(?:-\s+)?([A-Za-z0-9_-]+)\s*:)([^\r\n]*)(\r?\n)?$`)

// sprintItems is the sprints file's list of entries.
func sprintItems(data []byte) ([]*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("the sprints file can't be read: %w", err)
	}
	if len(doc.Content) == 0 {
		return nil, nil
	}
	if doc.Content[0].Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("the sprints file isn't a list of sprints")
	}
	return doc.Content[0].Content, nil
}

// sprintItem is the entry for this sprint number.
func sprintItem(data []byte, number int) (*yaml.Node, error) {
	items, err := sprintItems(data)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		var n struct {
			Number *int `yaml:"number"`
		}
		if item.Decode(&n) == nil && n.Number != nil && *n.Number == number {
			return item, nil
		}
	}
	return nil, fmt.Errorf("sprint %d isn't in the sprints file", number)
}

// SprintField is a field of a sprint as the sprints file has it: start and end as
// dates, and "" for a state or goal that isn't there.
func SprintField(s Sprint, field string) string {
	switch field {
	case "start":
		return s.Start.Format("2006-01-02")
	case "end":
		return s.End.Format("2006-01-02")
	case "state":
		return s.State
	case "goal":
		return s.Goal
	}
	return ""
}

// readsBack checks that out reads as a list of sprints with want applied to what
// data had: nothing else about any sprint changed.
func readsBack(data, out []byte, want func(sprints []Sprint) []Sprint) error {
	before, was := parseSprints("", data)
	after, now := parseSprints("", out)
	if len(was) != len(now) {
		return fmt.Errorf("the sprints file would no longer read: %v", now)
	}
	expected := want(before)
	if len(after) != len(expected) {
		return fmt.Errorf("the sprints file would read back with %d sprints, not %d", len(after), len(expected))
	}
	for i := range after {
		for _, f := range []string{"start", "end", "state", "goal"} {
			if SprintField(after[i], f) != SprintField(expected[i], f) || after[i].Number != expected[i].Number {
				return fmt.Errorf("sprint %d's %s would read back as %q, not %q", expected[i].Number, f, SprintField(after[i], f), SprintField(expected[i], f))
			}
		}
	}
	return nil
}

// sprintValue writes value for a field of a sprint, keeping the quotes old has.
// Dates and states are written as they are, as the file has them.
func sprintValue(field, value, old string) (string, error) {
	if field == "start" || field == "end" || field == "state" {
		return value, nil
	}
	return yamlValue(field, value, old)
}

// SetSprintField sets a field of a sprint in the sprints file, changing one line:
// the field's, or a new one at the end of the entry when it doesn't have it. ""
// removes the line. Everything else stays as it was, comments included.
func SetSprintField(data []byte, number int, field, value string) ([]byte, error) {
	if strings.ContainsAny(value, "\r\n") {
		return nil, fmt.Errorf("%s must be a single line", field)
	}
	item, err := sprintItem(data, number)
	if err != nil {
		return nil, err
	}
	lines := bytes.SplitAfter(data, []byte("\n"))
	at := -1
	for i := 0; i+1 < len(item.Content); i += 2 {
		if item.Content[i].Value == field {
			at = item.Content[i].Line - 1
		}
	}
	switch {
	case at < 0 && value == "":
		return data, nil
	case at < 0:
		text, err := sprintValue(field, value, "")
		if err != nil {
			return nil, err
		}
		last := item.Content[len(item.Content)-1].Line - 1
		if !bytes.HasSuffix(lines[last], []byte("\n")) {
			lines[last] = append(bytes.Clone(lines[last]), '\n')
		}
		added := []byte(strings.Repeat(" ", item.Content[0].Column-1) + field + ": " + text + eolOf(lines[last]))
		lines = append(lines[:last+1:last+1], append([][]byte{added}, lines[last+1:]...)...)
	case value == "":
		if strings.HasPrefix(strings.TrimLeft(string(lines[at]), " \t"), "-") {
			return nil, fmt.Errorf("%s is the first line of sprint %d, so it can't be removed safely", field, number)
		}
		lines = append(lines[:at:at], lines[at+1:]...)
	default:
		m := sprintLine.FindSubmatch(lines[at])
		if m == nil || string(m[2]) != field {
			return nil, fmt.Errorf("line %d isn't a plain %s: line, so it can't be changed safely", at+1, field)
		}
		space, old, comment := splitRest(string(m[3]))
		text, err := sprintValue(field, value, old)
		if err != nil {
			return nil, err
		}
		lines[at] = []byte(string(m[1]) + space + text + comment + string(m[4]))
	}
	out := bytes.Join(lines, nil)
	err = readsBack(data, out, func(sprints []Sprint) []Sprint {
		for i := range sprints {
			if sprints[i].Number != number {
				continue
			}
			switch field {
			case "start", "end":
				d, derr := parseDate(value)
				if derr != nil {
					continue
				}
				if field == "start" {
					sprints[i].Start = d
				} else {
					sprints[i].End = d
				}
			case "state":
				sprints[i].State = value
			case "goal":
				sprints[i].Goal = value
			}
		}
		return sprints
	})
	if err != nil {
		return nil, fmt.Errorf("sprint %d's %s can't be changed safely: %w", number, field, err)
	}
	return out, nil
}

// AddSprint adds an entry at the end of the sprints file, in the format of the ones
// there: number, start, end, state, then the goal if there is one.
func AddSprint(data []byte, s Sprint) ([]byte, error) {
	items, err := sprintItems(data)
	if err != nil {
		return nil, err
	}
	if strings.ContainsAny(s.Goal, "\r\n") {
		return nil, fmt.Errorf("goal must be a single line")
	}
	indent := ""
	if len(items) > 0 {
		indent = strings.Repeat(" ", max(items[len(items)-1].Column-3, 0))
	} else if bytes.Equal(bytes.TrimSpace(data), []byte("[]")) {
		data = nil
	}
	eol := "\n"
	if bytes.Contains(data, []byte("\r\n")) {
		eol = "\r\n"
	}
	entry := fmt.Sprintf("%s- number: %d%s%s  start: %s%s%s  end: %s%s%s  state: %s%s",
		indent, s.Number, eol, indent, SprintField(s, "start"), eol, indent, SprintField(s, "end"), eol, indent, s.State, eol)
	if s.Goal != "" {
		text, err := yamlValue("goal", s.Goal, "")
		if err != nil {
			return nil, err
		}
		entry += indent + "  goal: " + text + eol
	}
	out := bytes.Clone(data)
	if len(out) > 0 && !bytes.HasSuffix(out, []byte("\n")) {
		out = append(out, eol...)
	}
	out = append(out, entry...)
	if err := readsBack(data, out, func(sprints []Sprint) []Sprint { return append(sprints, s) }); err != nil {
		return nil, fmt.Errorf("sprint %d can't be added safely: %w", s.Number, err)
	}
	return out, nil
}

// RemoveSprint takes a sprint's entry out of the sprints file.
func RemoveSprint(data []byte, number int) ([]byte, error) {
	item, err := sprintItem(data, number)
	if err != nil {
		return nil, err
	}
	lines := bytes.SplitAfter(data, []byte("\n"))
	first, last := item.Line-1, item.Content[len(item.Content)-1].Line-1
	out := bytes.Join(append(lines[:first:first], lines[last+1:]...), nil)
	err = readsBack(data, out, func(sprints []Sprint) []Sprint {
		var kept []Sprint
		for _, s := range sprints {
			if s.Number != number {
				kept = append(kept, s)
			}
		}
		return kept
	})
	if err != nil {
		return nil, fmt.Errorf("sprint %d can't be removed safely: %w", number, err)
	}
	return out, nil
}
