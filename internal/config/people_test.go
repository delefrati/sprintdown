package config

import (
	"reflect"
	"strings"
	"testing"
)

// people writes the people setting as the flag takes it, with spaces: "ana al=Al Lee".
func people(ps []Person) string {
	var out []string
	for _, p := range ps {
		if p.Name != "" {
			out = append(out, p.Handle+"="+p.Name)
		} else {
			out = append(out, p.Handle)
		}
	}
	return strings.Join(out, " ")
}

// An entry is a handle, or a handle with its name, and the file's order is kept.
func TestPeopleWithNames(t *testing.T) {
	r := repoWith(t, "people:\n  - zed\n  - alice: Alice Smith\n  - bo\n  - 42: \"  Forty Two \"\n")
	c := mustLoad(t, flags(t, "--repo", r.Dir), nil)
	want := []Person{{Handle: "zed"}, {Handle: "alice", Name: "Alice Smith"}, {Handle: "bo"}, {Handle: "42", Name: "Forty Two"}}
	if !reflect.DeepEqual(c.People, want) {
		t.Errorf("people %#v, want %#v", c.People, want)
	}
	if got := c.Handles(); !reflect.DeepEqual(got, []string{"zed", "alice", "bo", "42"}) {
		t.Errorf("handles %v", got)
	}
	if got := c.Names(); !reflect.DeepEqual(got, map[string]string{"alice": "Alice Smith", "42": "Forty Two"}) {
		t.Errorf("names %v", got)
	}
}

// The flag and the variable take handle=name, split at the first "=", with
// spaces around each part trimmed.
func TestPeopleWithNamesFromTheFlagAndTheVariable(t *testing.T) {
	r := repoWith(t, "")
	c := mustLoad(t, flags(t, "--repo", r.Dir, "--people", " bo , alice = Alice Smith ,cy=A=B"), nil)
	want := []Person{{Handle: "bo"}, {Handle: "alice", Name: "Alice Smith"}, {Handle: "cy", Name: "A=B"}}
	if !reflect.DeepEqual(c.People, want) {
		t.Errorf("flag: people %#v, want %#v", c.People, want)
	}
	c = mustLoad(t, flags(t, "--repo", r.Dir), map[string]string{"SPRINTDOWN_PEOPLE": "alice=Alice Smith,bo"})
	if want := want[1:2]; !reflect.DeepEqual(c.People[:1], want) || c.People[1] != (Person{Handle: "bo"}) {
		t.Errorf("variable: people %#v", c.People)
	}
}

// No names, no names map: the board leaves it out.
func TestPeopleWithoutNames(t *testing.T) {
	r := repoWith(t, "people: [ana, bo]\n")
	c := mustLoad(t, flags(t, "--repo", r.Dir), nil)
	if c.Names() != nil || !reflect.DeepEqual(c.Handles(), []string{"ana", "bo"}) {
		t.Errorf("names %v, handles %v", c.Names(), c.Handles())
	}
	if c := mustLoad(t, flags(t, "--repo", repoWith(t, "").Dir), nil); c.Handles() != nil || c.Names() != nil {
		t.Errorf("no setting: handles %v, names %v", c.Handles(), c.Names())
	}
}

// Each mistake fails to load, with a message that names the entry.
func TestPeopleErrors(t *testing.T) {
	tests := []struct {
		name, board string
		env         map[string]string
		want        string
	}{
		{"an empty name", "people:\n  - ana\n  - alice:\n", nil,
			`people, line 3: "alice" has an empty name: give it one, as in "- alice: Full Name", or write the handle alone, "- alice", which sprintdown check --fix does`},
		{"a name of spaces", "people:\n  - alice: '  '\n", nil, `"alice" has an empty name`},
		{"an empty handle with a name", "people:\n  - '': Bob\n", nil,
			`people, line 2: an entry with no handle: give it one, as in "- bo", or take it out, which sprintdown check --fix does`},
		{"a null handle with a name", "people:\n  - ~: Bob\n", nil, "people, line 2: an entry with no handle"},
		{"an empty handle with an empty name", "people:\n  - '':\n", nil, "people, line 2: an entry with no handle"},
		{"a handle listed twice", "people:\n  - ana\n  - bo\n  - ana\n", nil,
			`people: "ana" is listed twice, on lines 2 and 4: keep one, such as "- ana", or run sprintdown check --fix`},
		{"a handle listed twice, once with a name", "people:\n  - ana\n  - ana: Ana Lee\n", nil,
			`people: "ana" is listed twice, on lines 2 and 3: keep one, such as "- ana: Ana Lee", or run sprintdown check --fix`},
		{"a handle listed 3 times", "people: [ana, ana, {ana: Ana Lee}]\n", nil,
			`people: "ana" is listed 3 times, on line 1: keep one, such as "- ana: Ana Lee", or run sprintdown check --fix`},
		{"a handle listed twice with two names", "people:\n  - ana: Ana Lee\n  - ana: Ana Li\n", nil,
			`people: "ana" is listed twice, on lines 2 and 3: keep one, such as "- ana: Ana Lee", the one with the right name`},
		{"two handles in one entry", "people:\n  - {ana: Ana, bo: Bo}\n", nil,
			`people, line 2: want a handle, as in "- bo", or a handle with its name, as in "- alice: Alice Smith"`},
		{"a list for a name", "people:\n  - ana: [Ana, Lee]\n", nil, "people, line 2: want a handle"},
		{"a list in an entry", "people:\n  - [ana, bo]\n", nil, "people, line 2: want a handle"},
		{"an empty name in the variable", "", map[string]string{"SPRINTDOWN_PEOPLE": "ana,bo="}, `SPRINTDOWN_PEOPLE="ana,bo=": "bo" has an empty name: give it one, as in bo=Full Name, or leave out the =`},
		{"an empty handle in the variable", "", map[string]string{"SPRINTDOWN_PEOPLE": "ana,=Bo"}, "SPRINTDOWN_PEOPLE: an entry with no handle: write them as alice=Alice Smith,bo"},
		{"a handle twice in the variable", "", map[string]string{"SPRINTDOWN_PEOPLE": "ana,ana=Ana"}, `SPRINTDOWN_PEOPLE: "ana" is listed twice: give each handle once, as in alice=Alice Smith,bo`},
		// The variable replaces the file's list, so it's the variable's mistake.
		{"a handle twice in the variable over a good file", "people: [ana, bo]\n", map[string]string{"SPRINTDOWN_PEOPLE": "bo,bo"}, `SPRINTDOWN_PEOPLE: "bo" is listed twice`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := repoWith(t, tc.board)
			_, err := Load(flags(t, "--repo", r.Dir), env(tc.env))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want one mentioning %q", err, tc.want)
			}
		})
	}
}

// The flag's mistakes say how the flag takes it, and a good flag over a file
// with a handle listed twice loads, as the flag replaces the file's list.
func TestPeopleErrorsFromTheFlag(t *testing.T) {
	for args, want := range map[string]string{
		"ana,ana":  `--people: "ana" is listed twice: give each handle once, as in alice=Alice Smith,bo`,
		"ana,=Bob": "--people: an entry with no handle: write them as alice=Alice Smith,bo",
	} {
		r := repoWith(t, "")
		if _, err := Load(flags(t, "--repo", r.Dir, "--people", args), env(nil)); err == nil || err.Error() != want {
			t.Errorf("--people %s: err = %v, want %q", args, err, want)
		}
	}
	r := repoWith(t, "people: [ana, ana]\n")
	c := mustLoad(t, flags(t, "--repo", r.Dir, "--people", "ana"), nil)
	if !reflect.DeepEqual(c.People, []Person{{Handle: "ana"}}) {
		t.Errorf("people %#v", c.People)
	}
}
