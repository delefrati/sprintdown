package tickets

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// keyLine matches a status: or sprint: line, splitting it into the key with
// its spacing, the value, a trailing comment and the line ending.
var keyLine = regexp.MustCompile(`^(\s*(status|sprint)\s*:[ \t]*)(.*?)([ \t]+#.*)?(\r?\n)?$`)

// SetField sets the value of key, status or sprint, on line n (1-based) of a
// ticket file, which must be that key's line: Ticket.StatusLine or
// Ticket.SprintLine. Everything else in the file stays as it was, including
// a comment on the line and its line ending.
func SetField(data []byte, n int, key, value string) ([]byte, error) {
	if n < 1 {
		return nil, fmt.Errorf("no %s: line to change", key)
	}
	lines := bytes.SplitAfter(data, []byte("\n"))
	if n > len(lines) {
		return nil, fmt.Errorf("line %d isn't in the file", n)
	}
	m := keyLine.FindSubmatch(lines[n-1])
	if m == nil || string(m[2]) != key {
		return nil, fmt.Errorf("line %d isn't a plain %s: line, so it can't be changed safely", n, key)
	}

	prefix := string(m[1])
	if strings.HasSuffix(prefix, ":") {
		prefix += " " // "status:" with no value yet
	}
	v := value
	if key == "status" {
		// Quote the status if YAML would otherwise read it as something
		// else, such as "yes" or "null".
		out, err := yaml.Marshal(value)
		if err != nil {
			return nil, err
		}
		v = strings.TrimSuffix(string(out), "\n")
	}
	lines[n-1] = []byte(prefix + v + string(m[4]) + string(m[5]))
	return bytes.Join(lines, nil), nil
}
