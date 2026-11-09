package tickets

import (
	"bytes"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// keyLine matches a key: value line, splitting it into the key with its
// colon, the key, the rest of the line and the line ending.
var keyLine = regexp.MustCompile(`^(\s*([A-Za-z0-9_-]+)\s*:)([^\r\n]*)(\r?\n)?$`)

// splitRest splits the rest of a key: line, after the colon, into the
// spacing before the value, the value, and what follows it: a trailing
// comment with the spacing before it. As in YAML, a comment starts at a #
// after a space or a tab, outside quotes; and a quote starts a quoted string
// only where a value or a list item starts. A line with no value, only a
// comment, has the comment.
func splitRest(rest string) (space, value, comment string) {
	body := strings.TrimLeft(rest, " \t")
	space = rest[:len(rest)-len(body)]
	if space == "" {
		space = " " // "owner:" with no value yet
	}
	end := len(body)
	var quote byte
	last := byte(0) // the last character outside quotes that isn't a space
scan:
	for i := 0; i < len(body); i++ {
		c := body[i]
		switch {
		case quote == '"' && c == '\\':
			i++ // an escaped character
		case quote == '\'' && c == '\'' && i+1 < len(body) && body[i+1] == '\'':
			i++ // '' is a ' in a single-quoted string
		case quote != 0 && c == quote:
			quote, last = 0, c
		case quote != 0:
		case (c == '"' || c == '\'') && (last == 0 || last == '[' || last == ','):
			quote = c
		case c == '#' && (i == 0 || body[i-1] == ' ' || body[i-1] == '\t'):
			end = i
			break scan
		case c != ' ' && c != '\t':
			last = c
		}
	}
	value = strings.TrimRight(body[:end], " \t")
	if value == "" {
		return " ", "", rest
	}
	return space, value, body[len(value):]
}

// EditField sets the frontmatter field key of a ticket file to value, in the
// form Ticket.Fields has it: a string, a float64 for points, a []string for
// depends_on. nil, "" or an empty list removes the field.
//
// It changes one line: the key's, or a new one at the end of the frontmatter
// when the ticket doesn't have the field yet. Removing the field deletes its
// line. Everything else stays as it was: the other fields, unknown ones,
// comments, the line's own comment and the line endings. A string keeps the
// quotes its old value had, and is quoted when YAML would read it as
// something else. It refuses when the file doesn't read back with only that
// field changed, as for a value written over several lines.
func EditField(data []byte, key string, value any) ([]byte, error) {
	before, _ := Parse("", data)
	if before == nil {
		return nil, fmt.Errorf("the frontmatter can't be read")
	}
	value, err := Normalize(key, value)
	if err != nil {
		return nil, err
	}
	if key == "body" {
		return setBody(before, data, value.(string))
	}
	lines := bytes.SplitAfter(data, []byte("\n"))
	n := before.Lines[key]
	var m [][]byte
	if n > 0 {
		if m = keyLine.FindSubmatch(lines[n-1]); m == nil || string(m[2]) != key {
			return nil, fmt.Errorf("line %d isn't a plain %s: line, so it can't be changed safely", n, key)
		}
	}

	switch {
	case n == 0 && value == nil:
		return data, nil // not set, and it stays that way
	case n == 0:
		text, err := yamlValue(key, value, "")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		end := before.CloseLine
		added := []byte(key + ": " + text + eolOf(lines[end-1]))
		lines = append(lines[:end-1], append([][]byte{added}, lines[end-1:]...)...)
	case value == nil:
		lines = append(lines[:n-1], lines[n:]...)
	default:
		space, old, comment := splitRest(string(m[3]))
		text, err := yamlValue(key, value, old)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		lines[n-1] = []byte(string(m[1]) + space + text + comment + string(m[4]))
	}

	out := bytes.Join(lines, nil)
	if err := onlyChanged(before, out, key, value); err != nil {
		return nil, fmt.Errorf("%s can't be changed safely: %w", key, err)
	}
	return out, nil
}

// Normalize checks a value for the field key and returns it in the form
// Fields has it, which EditField takes: nil for a field that isn't set, as
// "" or an empty list is, and a sprint number written one way, so "07" and
// "7" compare equal. A sprint must be a number or backlog, which is how YAML
// reads it back when it's written as is. The body, key "body", is a string
// as Value has it (see NormalBody).
func Normalize(key string, value any) (any, error) {
	if key == "body" {
		s, _ := value.(string)
		return NormalBody(s), nil
	}
	switch v := value.(type) {
	case string:
		if v == "" {
			return nil, nil
		}
		if key == "sprint" {
			v = NormalizeSprint(v)
			if _, err := strconv.Atoi(v); err != nil && v != Backlog {
				return nil, fmt.Errorf("sprint must be a sprint number or %s, not %q", Backlog, v)
			}
			return v, nil
		}
	case []string:
		if len(v) == 0 {
			return nil, nil
		}
	}
	return value, nil
}

// yamlValue writes a normalized value for key as YAML on one line. old is
// the value the line has now, whose quotes a string keeps. A sprint is
// written as is: a number, or backlog.
func yamlValue(key string, value any, old string) (string, error) {
	var node yaml.Node
	switch v := value.(type) {
	case string:
		if key == "sprint" {
			return v, nil
		}
		node = yaml.Node{Kind: yaml.ScalarNode, Value: v}
		switch {
		case strings.HasPrefix(old, `"`), key == "color" && !strings.HasPrefix(old, "'"):
			node.Tag, node.Style = "!!str", yaml.DoubleQuotedStyle
		case strings.HasPrefix(old, "'"):
			node.Tag, node.Style = "!!str", yaml.SingleQuotedStyle
		default:
			if err := node.Encode(v); err != nil {
				return "", err
			}
		}
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	case []string:
		node = yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
		for _, s := range v {
			var item yaml.Node
			if err := item.Encode(s); err != nil {
				return "", err
			}
			node.Content = append(node.Content, &item)
		}
	default:
		return "", fmt.Errorf("can't be set to %v", value)
	}
	out, err := yaml.Marshal(&node)
	if err != nil {
		return "", err
	}
	text := strings.TrimSuffix(string(out), "\n")
	if strings.ContainsAny(text, "\r\n") {
		return "", fmt.Errorf("would take more than one line")
	}
	return text, nil
}

// Value is t's field key as EditField takes it: as Fields has it, or the
// body, for key "body", written as NormalBody writes it.
func (t *Ticket) Value(key string) any {
	if key == "body" {
		return NormalBody(t.Body)
	}
	return t.Fields()[key]
}

// onlyChanged checks that out reads back as before with only key changed, to
// value.
func onlyChanged(before *Ticket, out []byte, key string, value any) error {
	after, _ := Parse("", out)
	if after == nil {
		return fmt.Errorf("the file wouldn't read back")
	}
	if got := after.Value(key); !reflect.DeepEqual(got, value) {
		return fmt.Errorf("it would read back as %v, not %v", got, value)
	}
	was, now := before.Fields(), after.Fields()
	delete(was, key)
	delete(now, key)
	if !reflect.DeepEqual(was, now) || (key != "body" && after.Body != before.Body) {
		return fmt.Errorf("other fields would change too")
	}
	return nil
}

// eolOf is the line ending of line: \r\n or \n.
func eolOf(line []byte) string {
	if bytes.HasSuffix(line, []byte("\r\n")) {
		return "\r\n"
	}
	return "\n"
}

// setBody replaces the markdown body of before, read from data, after the
// frontmatter, with body, which NormalBody has written. The frontmatter stays
// as it was, byte for byte, and so do the file's line endings. EditField
// does this for key "body".
func setBody(before *Ticket, data []byte, body string) ([]byte, error) {
	lines := bytes.SplitAfter(data, []byte("\n"))
	end := before.CloseLine
	if end > len(lines) {
		return nil, fmt.Errorf("the frontmatter has no closing --- line")
	}
	eol := eolOf(lines[end-1])
	head := bytes.Join(lines[:end], nil)
	if !bytes.HasSuffix(head, []byte("\n")) {
		head = append(head, eol...) // a closing --- at the end of the file
	}
	out := head
	if body != "" {
		out = append(append(head, eol...), strings.ReplaceAll(body, "\n", eol)...)
	}
	if err := onlyChanged(before, out, "body", body); err != nil {
		return nil, fmt.Errorf("the body can't be changed safely: %w", err)
	}
	return out, nil
}

// NormalBody writes a body as a ticket file reads back: no blank lines at the
// start, one line ending at the end, and "" when there's nothing in it.
func NormalBody(body string) string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.Trim(body, "\n")
	if strings.TrimSpace(body) == "" {
		return ""
	}
	return body + "\n"
}
