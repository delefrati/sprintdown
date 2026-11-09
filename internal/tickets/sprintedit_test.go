package tickets

import (
	"strings"
	"testing"
	"time"
)

const sprintsFile = `# our sprints
- number: 1
  start: 2026-11-04  # a Wednesday
  end: 2026-11-17
  state: active
  goal: "First: the basics"
- number: 2
  start: 2026-11-18
  end: 2026-12-01
`

func TestSetSprintFieldChangesOneLine(t *testing.T) {
	for _, tc := range []struct {
		name         string
		number       int
		field, value string
		old, new     string
	}{
		{"a state", 1, "state", "closed", "  state: active\n", "  state: closed\n"},
		{"a date, keeping its comment", 1, "start", "2026-11-05", "  start: 2026-11-04  # a Wednesday\n", "  start: 2026-11-05  # a Wednesday\n"},
		{"a goal, keeping its quotes", 1, "goal", "Second: more", `  goal: "First: the basics"` + "\n", `  goal: "Second: more"` + "\n"},
		{"removing a goal", 1, "goal", "", `  goal: "First: the basics"` + "\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SetSprintField([]byte(sprintsFile), tc.number, tc.field, tc.value)
			if err != nil {
				t.Fatal(err)
			}
			if want := strings.Replace(sprintsFile, tc.old, tc.new, 1); string(got) != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

func TestSetSprintFieldAddsALineAtTheEndOfTheEntry(t *testing.T) {
	got, err := SetSprintField([]byte(sprintsFile), 2, "state", "planned")
	if err != nil {
		t.Fatal(err)
	}
	if want := sprintsFile + "  state: planned\n"; string(got) != want {
		t.Errorf("got:\n%s", got)
	}
	got, err = SetSprintField([]byte("- number: 1\n  start: 2026-11-04\n  end: 2026-11-05\n- number: 2\n  start: 2026-11-06\n  end: 2026-11-07"), 2, "state", "active")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(got), "end: 2026-11-07\n  state: active\n") {
		t.Errorf("no newline at the end of the file: %q", got)
	}
}

func TestSetSprintFieldInTheMiddleLeavesTheNextEntryAlone(t *testing.T) {
	got, err := SetSprintField([]byte("- number: 1\n  start: 2026-11-04\n  end: 2026-11-05\n- number: 2\n  start: 2026-11-06\n  end: 2026-11-07\n"), 1, "state", "closed")
	if err != nil {
		t.Fatal(err)
	}
	if want := "- number: 1\n  start: 2026-11-04\n  end: 2026-11-05\n  state: closed\n- number: 2\n  start: 2026-11-06\n  end: 2026-11-07\n"; string(got) != want {
		t.Errorf("got:\n%s", got)
	}
}

func TestSetSprintFieldKeepsCRLF(t *testing.T) {
	file := "- number: 1\r\n  start: 2026-11-04\r\n  end: 2026-11-05\r\n"
	got, err := SetSprintField([]byte(file), 1, "state", "closed")
	if err != nil {
		t.Fatal(err)
	}
	if want := file + "  state: closed\r\n"; string(got) != want {
		t.Errorf("got %q", got)
	}
}

func TestSetSprintFieldRefuses(t *testing.T) {
	for name, try := range map[string]func() ([]byte, error){
		"an unknown sprint": func() ([]byte, error) { return SetSprintField([]byte(sprintsFile), 9, "state", "closed") },
		"a bad date":        func() ([]byte, error) { return SetSprintField([]byte(sprintsFile), 1, "end", "soon") },
		"two lines":         func() ([]byte, error) { return SetSprintField([]byte(sprintsFile), 1, "goal", "a\nb") },
		"a goal over several lines": func() ([]byte, error) {
			return SetSprintField([]byte("- number: 1\n  start: 2026-11-04\n  end: 2026-11-05\n  goal: >-\n    one\n    two\n"), 1, "state", "closed")
		},
	} {
		if out, err := try(); err == nil {
			t.Errorf("%s: no error, got:\n%s", name, out)
		}
	}
}

func date(s string) time.Time {
	d, _ := time.Parse("2006-01-02", s)
	return d
}

func TestAddSprintInTheFormatOfTheOthers(t *testing.T) {
	got, err := AddSprint([]byte(sprintsFile), Sprint{Number: 3, Start: date("2026-12-02"), End: date("2026-12-15"), State: SprintActive, Goal: "Next: more"})
	if err != nil {
		t.Fatal(err)
	}
	want := sprintsFile + "- number: 3\n  start: 2026-12-02\n  end: 2026-12-15\n  state: active\n  goal: 'Next: more'\n"
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestAddSprintWithNoGoalAndToAnEmptyFile(t *testing.T) {
	for _, file := range []string{"", "[]\n"} {
		got, err := AddSprint([]byte(file), Sprint{Number: 1, Start: date("2026-12-02"), End: date("2026-12-15"), State: SprintActive})
		if err != nil {
			t.Fatal(err)
		}
		if want := "- number: 1\n  start: 2026-12-02\n  end: 2026-12-15\n  state: active\n"; string(got) != want {
			t.Errorf("%q: got:\n%s", file, got)
		}
	}
}

func TestRemoveSprintLeavesTheRest(t *testing.T) {
	added, err := AddSprint([]byte(sprintsFile), Sprint{Number: 3, Start: date("2026-12-02"), End: date("2026-12-15"), State: SprintActive, Goal: "x"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := RemoveSprint(added, 3)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != sprintsFile {
		t.Errorf("got:\n%s", got)
	}
	got, err = RemoveSprint([]byte(sprintsFile), 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := "# our sprints\n- number: 2\n  start: 2026-11-18\n  end: 2026-12-01\n"; string(got) != want {
		t.Errorf("got:\n%s", got)
	}
}
