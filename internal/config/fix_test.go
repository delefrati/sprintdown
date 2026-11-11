package config

import (
	"reflect"
	"strings"
	"testing"
)

// fixed runs FixPeople on file and fails on an error.
func fixed(t *testing.T, file string) PeopleFix {
	t.Helper()
	f, err := FixPeople([]byte(file))
	if err != nil {
		t.Fatalf("FixPeople: %v", err)
	}
	return f
}

// The rest of the file around people, which a fix must leave byte for byte.
const (
	fixHead = "# The team's board.\ntickets_dir: tickets   # where they are\nstatuses: [todo, doing, done]\n\n# Who can own a ticket.\n"
	fixTail = "\n# The rules.\nrequired_fields: [points]\n"
)

func TestFixPeople(t *testing.T) {
	for name, c := range map[string]struct{ people, want string }{
		"a handle listed twice": {
			"people:\n  - ana\n  - bo\n  - ana\n",
			"people:\n  - ana\n  - bo\n",
		},
		"a handle listed twice, the second with a name": {
			"people:\n  - ana   # lead\n  - bo\n  - ana: Ana Lee\n",
			"people:\n  - ana: Ana Lee # lead\n  - bo\n",
		},
		"the same name twice": {
			"people:\n  - ana: Ana Lee\n  - ana: Ana Lee\n",
			"people:\n  - ana: Ana Lee\n",
		},
		"an empty name": {
			"people:\n  - alice:\n  - bo\n",
			"people:\n  - alice\n  - bo\n",
		},
		"an empty name with an empty one listed again": {
			"people:\n  - alice:\n  - alice: ''\n",
			"people:\n  - alice\n",
		},
		"an empty handle": {
			"people:\n  - ana\n  - ''\n  - ~: Bob\n  - bo\n",
			"people:\n  - ana\n  - bo\n",
		},
		"a name that needs quotes": {
			"people:\n  - al\n  - al: 'Lee: Al #2'\n",
			"people:\n  - al: 'Lee: Al #2'\n",
		},
		"comments between entries stay": {
			"people:\n  # the team\n  - ana\n  # moved on\n  - ana\n  - bo\n",
			"people:\n  # the team\n  - ana\n  # moved on\n  - bo\n",
		},
		"a [ ] list": {
			"people: [ana, {bo: Bo Ng}, ana, bo, '']   # all of us\n",
			"people: [ana, {bo: Bo Ng}]   # all of us\n",
		},
		"a [ ] list with a name that needs quotes": {
			"people: [{al: 'Lee, Al'}, al]\n",
			`people: [{al: "Lee, Al"}]` + "\n",
		},
		"Windows line ends": {
			"people:\r\n  - ana\r\n  - ana: Ana Lee\r\n",
			"people:\r\n  - ana: Ana Lee\r\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			file := fixHead + c.people + fixTail
			f := fixed(t, file)
			if got, want := string(f.Data), fixHead+c.want+fixTail; got != want {
				t.Errorf("fixed:\n%s\nwant:\n%s", got, want)
			}
			if len(f.Changes) == 0 || len(f.Left) != 0 {
				t.Errorf("changes %+v, left %v", f.Changes, f.Left)
			}
			// What it made loads.
			r := repoWith(t, string(f.Data))
			mustLoad(t, flags(t, "--repo", r.Dir), nil)
		})
	}
}

func TestFixPeopleSaysWhatItChanged(t *testing.T) {
	f := fixed(t, "people:\n  - ana\n  - bo\n  - ana: Ana Lee\n  - ''\n")
	now := "  - ana: Ana Lee"
	want := []LineChange{
		{Line: 2, Old: "  - ana", New: &now},
		{Line: 4, Old: "  - ana: Ana Lee"},
		{Line: 5, Old: "  - ''"},
	}
	if !reflect.DeepEqual(f.Changes, want) {
		t.Errorf("changes %+v, want %+v", f.Changes, want)
	}
}

func TestFixPeopleLeavesWhatOnlyAPersonCanFix(t *testing.T) {
	for name, c := range map[string]struct{ file, want, left string }{
		"two names for one handle": {
			"people:\n  - ana: Ana Lee\n  - bo\n  - ana: Ana Li\n  - bo\n",
			"people:\n  - ana: Ana Lee\n  - bo\n  - ana: Ana Li\n",
			`people: "ana" is listed with 2 names, on lines 2 and 4: keep the one with the right name by hand`,
		},
		"two names for one handle, after a line taken out": {
			"people:\n  - bo\n  - bo\n  - ana: Ana Lee\n  - ana: Ana Li\n",
			"people:\n  - bo\n  - ana: Ana Lee\n  - ana: Ana Li\n",
			`people: "ana" is listed with 2 names, on lines 3 and 4: keep the one with the right name by hand`,
		},
		"two names for one handle in a [ ] list": {
			"people: [{ana: Ana Lee}, {ana: Ana Li}]\n",
			"people: [{ana: Ana Lee}, {ana: Ana Li}]\n",
			`people: "ana" is listed with 2 names, on line 1: keep the one with the right name by hand`,
		},
		"an entry it can't read": {
			"people:\n  - [ana, bo]\n  - cy\n  - cy\n",
			"people:\n  - [ana, bo]\n  - cy\n",
			"people, line 2: want a handle, or a handle with its name: left as it is",
		},
		"a list that isn't one": {
			"people: ana\n",
			"people: ana\n",
			"people, line 1: want a list of handles",
		},
		"an entry over two lines": {
			"people:\n  - ana\n  - ana:\n      Ana Lee\n",
			"people:\n  - ana\n  - ana:\n      Ana Lee\n",
			"people, line 3: an entry over more than one line",
		},
		"a [ ] list over two lines": {
			"people: [ana,\n  ana]\n",
			"people: [ana,\n  ana]\n",
			"people, line 1: a [ ] list over more than one line",
		},
		"a [ ] list with an entry it can't read": {
			"people: [ana, ana, [bo]]\n",
			"people: [ana, ana, [bo]]\n",
			"so it leaves the whole list",
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := fixed(t, c.file)
			if string(f.Data) != c.want {
				t.Errorf("fixed:\n%s\nwant:\n%s", f.Data, c.want)
			}
			if !strings.Contains(strings.Join(f.Left, "\n"), c.left) {
				t.Errorf("left %q, want one saying %q", f.Left, c.left)
			}
		})
	}
}

func TestFixPeopleWithNothingToFix(t *testing.T) {
	for _, file := range []string{
		"",
		"tickets_dir: tickets\n",
		"people:\n",
		"people: [ana, {bo: Bo Ng}]\n",
		"people:\n  - ana\n  - bo: Bo Ng\n",
	} {
		f := fixed(t, file)
		if string(f.Data) != file || f.Changes != nil || f.Left != nil {
			t.Errorf("%q: %+v", file, f)
		}
	}
	if _, err := FixPeople([]byte("people: [ana\n")); err == nil {
		t.Error("a file that doesn't parse: no error")
	}
}
