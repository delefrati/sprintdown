package tickets

import (
	"encoding/json"
	"path"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"sprintdown/internal/testrepo"
)

const sprintsYAML = `- number: 1
  start: 2026-11-04
  end: 2026-11-17
  state: active
  goal: First
- number: 2
  start: 2026-11-18
  end: 2026-12-01
`

// spdID is the ID pattern for the SPD prefix, as config builds it.
var spdID = regexp.MustCompile(`^SPD-\d+$`)

func load(t *testing.T, r *testrepo.Repo) *Board {
	t.Helper()
	b, err := Load(r.Dir, "tickets", "tickets/sprints.yml", spdID)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func only(t *testing.T, b *Board) Ticket {
	t.Helper()
	if len(b.Tickets) != 1 {
		t.Fatalf("got %d tickets, want 1 (problems: %v)", len(b.Tickets), b.Problems)
	}
	return b.Tickets[0]
}

func noProblems(t *testing.T, b *Board) {
	t.Helper()
	for _, p := range b.Problems {
		t.Errorf("unexpected problem: %s", p)
	}
}

// wantProblem fails unless exactly one problem mentions path, line and text.
func wantProblem(t *testing.T, b *Board, path string, line int, text string) {
	t.Helper()
	if len(b.Problems) != 1 {
		t.Fatalf("got %d problems, want 1: %v", len(b.Problems), b.Problems)
	}
	p := b.Problems[0]
	if p.Path != path || p.Line != line || !strings.Contains(p.Msg, text) {
		t.Errorf("problem = %s, want %s:%d containing %q", p, path, line, text)
	}
}

func TestLoadsSprintdownDocs(t *testing.T) {
	root := testrepo.SprintdownDocs(t)
	b, err := Load(root, "tickets", "tickets/sprints.yml", spdID)
	if err != nil {
		t.Fatal(err)
	}
	noProblems(t, b)
	if len(b.Tickets) == 0 || len(b.Sprints) == 0 {
		t.Fatalf("got %d tickets and %d sprints, want some of each", len(b.Tickets), len(b.Sprints))
	}
	for _, tk := range b.Tickets {
		if want := strings.TrimSuffix(path.Base(tk.Path), ".md"); tk.ID != want {
			t.Errorf("%s: id %q", tk.Path, tk.ID)
		}
		if tk.Lines["status"] == 0 || tk.Lines["sprint"] == 0 {
			t.Errorf("%s: lines %v", tk.ID, tk.Lines)
		}
	}
}

func TestLoadsEveryField(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML).Ticket(testrepo.Ticket{
		ID: "SPD-1", Title: "Parse: the files", Status: "todo", Sprint: "1",
		Owner: "sam", Points: "0.5", Epic: "read", DependsOn: []string{"SPD-2", "SPD-3"},
		Body: "Some *markdown*.",
	})
	b := load(t, r)
	noProblems(t, b)
	got := only(t, b)

	half := 0.5
	want := Ticket{
		Path: "tickets/SPD-1.md", ID: "SPD-1", Title: "Parse: the files", Status: "todo",
		Sprint: "1", Owner: "sam", Points: &half, Epic: "read",
		DependsOn: []string{"SPD-2", "SPD-3"},
		// Render writes: --- / id / title / status / sprint / ...
		Lines:     map[string]int{"id": 2, "title": 3, "status": 4, "sprint": 5, "owner": 6, "points": 7, "epic": 8, "depends_on": 9},
		CloseLine: 10,
		Body:      "Some *markdown*.\n",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestMissingFieldsStillLoad(t *testing.T) {
	r := testrepo.New(t).Ticket(testrepo.Ticket{ID: "SPD-1"})
	b := load(t, r)
	noProblems(t, b)
	got := only(t, b)
	if got.Title != "" || got.Status != "" || got.Sprint != "" || got.Points != nil || got.DependsOn != nil {
		t.Errorf("missing fields should be empty: %+v", got)
	}
	if got.Lines["status"] != 0 || got.Lines["sprint"] != 0 || got.CloseLine != 3 {
		t.Errorf("missing keys should have line 0: %v, close line %d", got.Lines, got.CloseLine)
	}
}

func TestEmptyFrontmatterLoads(t *testing.T) {
	r := testrepo.New(t).WriteFile("tickets/SPD-1.md", "---\n---\n\nJust a body.\n")
	b := load(t, r)
	noProblems(t, b)
	if got := only(t, b); got.ID != "" || got.Body != "Just a body.\n" {
		t.Errorf("got %+v", got)
	}
}

func TestEmptyValuesCountAsNotSet(t *testing.T) {
	r := testrepo.New(t).WriteFile("tickets/SPD-1.md",
		"---\nid: SPD-1\nstatus:\nsprint:\nowner:\npoints:\ndepends_on:\n---\n")
	b := load(t, r)
	noProblems(t, b)
	got := only(t, b)
	if got.Status != "" || got.Owner != "" || got.Points != nil || got.DependsOn != nil {
		t.Errorf("empty values should be unset: %+v", got)
	}
	if got.Lines["status"] != 3 || got.Lines["sprint"] != 4 {
		t.Errorf("lines = %v; want status 3, sprint 4 so a move can fill them in", got.Lines)
	}
}

func TestUnknownFieldsAreKept(t *testing.T) {
	r := testrepo.New(t).Ticket(testrepo.Ticket{
		ID: "SPD-1", Status: "todo",
		Extra: []string{"labels: [ux, a11y]", "reviewer: kim", "estimate:", "  low: 1", "  high: 3"},
	})
	b := load(t, r)
	noProblems(t, b)
	want := map[string]any{
		"labels":   []any{"ux", "a11y"},
		"reviewer": "kim",
		"estimate": map[string]any{"low": 1, "high": 3},
	}
	if got := only(t, b).Extra; !reflect.DeepEqual(got, want) {
		t.Errorf("Extra = %#v\nwant    %#v", got, want)
	}
}

func TestBadYAMLSkipsOnlyThatFile(t *testing.T) {
	r := testrepo.New(t).
		WriteFile("tickets/SPD-1.md", "---\nid: SPD-1\ntitle: \"unclosed\n---\n").
		Ticket(testrepo.Ticket{ID: "SPD-2", Title: "Fine"})
	b := load(t, r)
	wantProblem(t, b, "tickets/SPD-1.md", 0, "bad YAML")
	if got := only(t, b); got.ID != "SPD-2" {
		t.Errorf("loaded %s, want SPD-2", got.ID)
	}
}

func TestNoFrontmatter(t *testing.T) {
	for name, content := range map[string]string{
		"no opening line": "id: SPD-1\n",
		"never closed":    "---\nid: SPD-1\n",
		"empty file":      "",
	} {
		t.Run(name, func(t *testing.T) {
			b := load(t, testrepo.New(t).WriteFile("tickets/SPD-1.md", content))
			wantProblem(t, b, "tickets/SPD-1.md", 1, "no frontmatter")
			if len(b.Tickets) != 0 {
				t.Errorf("got %d tickets, want 0", len(b.Tickets))
			}
		})
	}
}

func TestOtherMarkdownFilesAreSkipped(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "One", Status: "todo", Sprint: "1"})
	r.WriteFile("tickets/README.md", "# Tickets\n\nOne file per ticket.\n")
	r.WriteFile("tickets/TEMPLATE.md", "")
	b := load(t, r)
	noProblems(t, b)
	if tk := only(t, b); tk.ID != "SPD-1" {
		t.Errorf("loaded %s, want SPD-1", tk.Path)
	}
}

// A file named like a ticket is one, so broken frontmatter is reported; and
// any file with frontmatter is one, so a misnamed ticket still loads.
func TestFilesThatLookLikeTicketsLoad(t *testing.T) {
	r := testrepo.New(t)
	r.WriteFile("tickets/SPD-2.md", "id: SPD-2\n")
	r.WriteFile("tickets/spd-3.md", "---\nid: SPD-3\n---\n")
	b := load(t, r)
	wantProblem(t, b, "tickets/SPD-2.md", 1, "no frontmatter")
	if tk := only(t, b); tk.Path != "tickets/spd-3.md" {
		t.Errorf("loaded %s, want tickets/spd-3.md", tk.Path)
	}
}

func TestFrontmatterThatIsNotFields(t *testing.T) {
	b := load(t, testrepo.New(t).WriteFile("tickets/SPD-1.md", "---\n- a\n- b\n---\n"))
	wantProblem(t, b, "tickets/SPD-1.md", 2, "key: value")
}

func TestWrongTypesAreReportedAndTheRestLoads(t *testing.T) {
	r := testrepo.New(t).WriteFile("tickets/SPD-1.md", `---
id: SPD-1
title: [not, a, title]
status: todo
points: lots
depends_on: SPD-2
---
`)
	b := load(t, r)
	got := only(t, b)
	if got.ID != "SPD-1" || got.Status != "todo" {
		t.Errorf("good fields should still load: %+v", got)
	}
	var lines []int
	for _, p := range b.Problems {
		lines = append(lines, p.Line)
	}
	if want := []int{3, 5, 6}; !reflect.DeepEqual(lines, want) {
		t.Errorf("problem lines = %v, want %v: %v", lines, want, b.Problems)
	}
}

func TestSprintValues(t *testing.T) {
	for in, want := range map[string]string{"1": "1", "07": "7", "backlog": "backlog", "next": "next"} {
		r := testrepo.New(t).Ticket(testrepo.Ticket{ID: "SPD-1", Sprint: in})
		if got := only(t, load(t, r)).Sprint; got != want {
			t.Errorf("sprint %q loaded as %q, want %q", in, got, want)
		}
	}
}

func TestWindowsLineEndings(t *testing.T) {
	r := testrepo.New(t).WriteFile("tickets/SPD-1.md",
		"---\r\nid: SPD-1\r\nstatus: todo\r\nsprint: 1\r\n---\r\n\r\nBody\r\n")
	b := load(t, r)
	noProblems(t, b)
	got := only(t, b)
	if got.Status != "todo" || got.Lines["status"] != 3 || got.Lines["sprint"] != 4 || got.CloseLine != 5 || got.Body != "Body\n" {
		t.Errorf("got %+v", got)
	}
}

func TestOnlyMarkdownDirectlyInTicketsDir(t *testing.T) {
	r := testrepo.New(t).
		Sprints(sprintsYAML).
		Ticket(testrepo.Ticket{ID: "SPD-1"}).
		WriteFile("tickets/notes.txt", "not a ticket").
		WriteFile("tickets/old/SPD-9.md", "---\nid: SPD-9\n---\n")
	b := load(t, r)
	noProblems(t, b)
	if got := only(t, b); got.ID != "SPD-1" {
		t.Errorf("loaded %s", got.ID)
	}
}

func TestTicketsAreSortedByPath(t *testing.T) {
	r := testrepo.New(t)
	for _, id := range []string{"SPD-3", "SPD-1", "SPD-2"} {
		r.Ticket(testrepo.Ticket{ID: id})
	}
	var ids []string
	for _, tk := range load(t, r).Tickets {
		ids = append(ids, tk.ID)
	}
	if want := []string{"SPD-1", "SPD-2", "SPD-3"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("order = %v, want %v", ids, want)
	}
}

func TestMissingTicketsDirIsAnError(t *testing.T) {
	if _, err := Load(testrepo.New(t).Dir, "tickets", "tickets/sprints.yml", spdID); err == nil {
		t.Error("want an error for a missing tickets dir")
	}
}

func TestSprints(t *testing.T) {
	b := load(t, testrepo.New(t).Sprints(sprintsYAML).Ticket(testrepo.Ticket{ID: "SPD-1"}))
	noProblems(t, b)
	day := func(s string) time.Time { d, _ := time.Parse(time.DateOnly, s); return d }
	want := []Sprint{
		{Number: 1, Start: day("2026-11-04"), End: day("2026-11-17"), Goal: "First", State: SprintActive, Line: 1, StateLine: 4},
		{Number: 2, Start: day("2026-11-18"), End: day("2026-12-01"), Line: 6, StateLine: 6},
	}
	if !reflect.DeepEqual(b.Sprints, want) {
		t.Errorf("got  %+v\nwant %+v", b.Sprints, want)
	}
}

func TestSprintStateOn(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse(time.DateOnly, s); return d }
	sp := Sprint{Number: 2, Start: day("2026-11-05"), End: day("2026-11-07")}
	for d, want := range map[string]string{
		"2026-11-04": SprintPlanned, "2026-11-05": SprintActive, "2026-11-07": SprintActive, "2026-11-08": SprintClosed,
	} {
		// A late hour on that day still counts as that day.
		if got := sp.StateOn(day(d).Add(23 * time.Hour)); got != want {
			t.Errorf("%s: %s, want %s", d, got, want)
		}
	}
	sp.State = SprintClosed
	if got := sp.StateOn(day("2026-11-06")); got != SprintClosed {
		t.Errorf("with state closed, during its dates: %s", got)
	}
}

func TestMissingSprintsFileMeansNoSprints(t *testing.T) {
	b := load(t, testrepo.New(t).Ticket(testrepo.Ticket{ID: "SPD-1", Sprint: "backlog"}))
	noProblems(t, b)
	if len(b.Sprints) != 0 {
		t.Errorf("got %d sprints", len(b.Sprints))
	}
}

func TestBadSprints(t *testing.T) {
	for name, tc := range map[string]struct {
		yaml, text string
		line       int
	}{
		"bad YAML":     {"- number: [1\n", "bad YAML", 0},
		"not a list":   {"number: 1\n", "must be a list", 1},
		"no number":    {"- start: 2026-11-04\n  end: 2026-11-17\n", "without a number", 1},
		"bad number":   {"- number: one\n  start: 2026-11-04\n  end: 2026-11-17\n", "bad sprint", 1},
		"bad start":    {"- number: 1\n  start: soon\n  end: 2026-11-17\n", "sprint 1 start", 1},
		"missing end":  {"- number: 1\n  start: 2026-11-04\n", "sprint 1 end: missing", 1},
		"second entry": {"- number: 1\n  start: 2026-11-04\n  end: 2026-11-17\n- number: 2\n  start: x\n  end: y\n", "sprint 2 start", 4},
	} {
		t.Run(name, func(t *testing.T) {
			b := load(t, testrepo.New(t).Sprints(tc.yaml).Ticket(testrepo.Ticket{ID: "SPD-1"}))
			wantProblem(t, b, "tickets/sprints.yml", tc.line, tc.text)
		})
	}
}

func TestProblemString(t *testing.T) {
	if got := (Problem{Path: "tickets/SPD-1.md", Line: 3, Msg: "bad"}).String(); got != "tickets/SPD-1.md:3: bad" {
		t.Errorf("got %q", got)
	}
	if got := (Problem{Path: "tickets/SPD-1.md", Msg: "bad"}).String(); got != "tickets/SPD-1.md: bad" {
		t.Errorf("got %q", got)
	}
}

func TestExtraIsJSONable(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Extra: []string{"estimate: .inf", "risk: .nan", "meta: {1: one, nested: [{2: two}]}"}})
	b := load(t, r)
	noProblems(t, b)
	tk := only(t, b)
	if _, err := json.Marshal(tk.Extra); err != nil {
		t.Fatalf("Extra doesn't encode: %v (%#v)", err, tk.Extra)
	}
	if tk.Extra["estimate"] != "+Inf" || tk.Extra["risk"] != "NaN" {
		t.Errorf("non-finite floats: %#v", tk.Extra)
	}
	if tk.Extra["meta"].(map[string]any)["1"] != "one" {
		t.Errorf("meta = %#v", tk.Extra["meta"])
	}
}

func TestExtraKeysThatClash(t *testing.T) {
	r := testrepo.New(t)
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Extra: []string{`meta: {~: a, "<nil>": b}`}})
	b := load(t, r)
	wantProblem(t, b, "tickets/SPD-1.md", 3, `meta: two keys read as "<nil>"`)
	if tk := only(t, b); tk.Extra["meta"] != nil || !tk.Invalid["meta"] {
		t.Errorf("Extra %#v, Invalid %v", tk.Extra, tk.Invalid)
	}
}

func TestCurrentSprint(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse(time.DateOnly, s); return v }
	sprints := []Sprint{
		{Number: 1, Start: d("2026-11-04"), End: d("2026-11-17")},
		{Number: 2, Start: d("2026-11-18"), End: d("2026-12-01")},
		{Number: 3, Start: d("2026-12-10"), End: d("2026-12-20")},
	}
	for day, want := range map[string]int{
		"2026-11-04": 1, "2026-11-17": 1, "2026-11-18": 2, // inside, on both ends
		"2026-10-01": 1, "2026-12-05": 3, // between sprints: the next one
		"2027-01-01": 3, // after all: the last one
	} {
		// A late hour on that day still counts as that day.
		now := d(day).Add(23 * time.Hour)
		if got := CurrentSprint(sprints, now); got == nil || *got != want {
			t.Errorf("%s: got %v, want %d", day, got, want)
		}
	}
	if got := CurrentSprint(nil, time.Now()); got != nil {
		t.Errorf("no sprints: got %d", *got)
	}
}

// The active sprint is current, whatever the dates say; a sprint without a
// state gets one from its dates.
func TestCurrentSprintIsTheActiveOne(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse(time.DateOnly, s); return v }
	sprint := func(n int, state string) Sprint {
		day := d("2026-11-04").AddDate(0, 0, n)
		return Sprint{Number: n, Start: day, End: day, State: state}
	}
	// Sprint 2's dates cover the day; sprint 3 has been started.
	now := d("2026-11-06").Add(10 * time.Hour)
	for name, tc := range map[string]struct {
		sprints []Sprint
		want    int
	}{
		"active, though another's dates cover today": {[]Sprint{sprint(1, "closed"), sprint(2, "closed"), sprint(3, "active"), sprint(4, "planned")}, 3},
		"none active: the first planned":             {[]Sprint{sprint(1, "closed"), sprint(2, "closed"), sprint(4, "planned"), sprint(3, "planned")}, 3},
		"all closed: the last":                       {[]Sprint{sprint(1, "closed"), sprint(3, "closed"), sprint(2, "closed")}, 3},
		"active in the file, before active by dates": {[]Sprint{sprint(1, ""), sprint(2, ""), sprint(5, "active")}, 5},
		"no states: by dates":                        {[]Sprint{sprint(1, ""), sprint(2, ""), sprint(5, "")}, 2},
	} {
		if got := CurrentSprint(tc.sprints, now); got == nil || *got != tc.want {
			t.Errorf("%s: got %v, want %d", name, got, tc.want)
		}
	}
}

// A state that isn't known counts as none: the checker reports it.
func TestUnknownStateGoesByTheDates(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse(time.DateOnly, s); return v }
	sp := Sprint{Number: 7, Start: d("2026-11-05"), End: d("2026-11-07"), State: "Active"}
	if got := sp.StateOn(d("2026-11-06")); got != SprintActive {
		t.Errorf("state %q during its dates: %s, want active", sp.State, got)
	}
	if got := CurrentSprint([]Sprint{sp, {Number: 8, Start: d("2026-11-08"), End: d("2026-11-09"), State: "planned"}}, d("2026-11-06")); got == nil || *got != 7 {
		t.Errorf("current %v, want 7", got)
	}
}
