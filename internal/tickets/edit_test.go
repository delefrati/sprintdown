package tickets

import (
	"strings"
	"testing"
)

// file is a ticket with a comment on a line, a comment line, an unknown field
// and a quoted title, which every edit must leave as they are.
const file = "---\n" +
	"id: SPD-1\n" +
	"title: \"A ticket\"\n" +
	"status: todo  # mine\n" +
	"sprint: 07\n" +
	"points: 2\n" +
	"depends_on: [SPD-2]\n" +
	"labels: [ux]  # ours\n" +
	"# kept\n" +
	"---\n" +
	"\n" +
	"Body.\n"

func TestEditField(t *testing.T) {
	for _, tc := range []struct {
		name  string
		key   string
		value any
		// old is the line that changes, "" when one is added; new is what
		// it becomes, "" when it's removed.
		old, new string
	}{
		{"status", "status", "done", "status: todo  # mine\n", "status: done  # mine\n"},
		{"status YAML would misread", "status", "yes", "status: todo  # mine\n", "status: \"yes\"  # mine\n"},
		{"sprint", "sprint", "8", "sprint: 07\n", "sprint: 8\n"},
		{"sprint to the backlog", "sprint", Backlog, "sprint: 07\n", "sprint: backlog\n"},
		{"title keeps its quotes", "title", `Fix "the crash"`, "title: \"A ticket\"\n", "title: \"Fix \\\"the crash\\\"\"\n"},
		{"add owner", "owner", "alice", "", "owner: alice\n"},
		{"points", "points", 0.5, "points: 2\n", "points: 0.5\n"},
		{"remove points", "points", nil, "points: 2\n", ""},
		{"add epic", "epic", "filters", "", "epic: filters\n"},
		{"depends_on", "depends_on", []string{"SPD-2", "SPD-3"}, "depends_on: [SPD-2]\n", "depends_on: [SPD-2, SPD-3]\n"},
		{"clear depends_on", "depends_on", []string{}, "depends_on: [SPD-2]\n", ""},
		{"remove a field that isn't set", "owner", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := EditField([]byte(file), tc.key, tc.value)
			if err != nil {
				t.Fatal(err)
			}
			want := file
			switch {
			case tc.old == "" && tc.new != "":
				want = strings.Replace(file, "---\n\n", tc.new+"---\n\n", 1) // added at the end of the frontmatter
			case tc.old != "":
				want = strings.Replace(file, tc.old, tc.new, 1)
			}
			if string(got) != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

func TestEditFieldQuotesWhatYAMLWouldMisread(t *testing.T) {
	for _, title := range []string{"Fix: the crash", "yes", "42", "#1 bug", "[draft] notes", "- a list?", "ünïcödé"} {
		in := "---\ntitle: plain\n---\n"
		out, err := EditField([]byte(in), "title", title)
		if err != nil {
			t.Errorf("%q: %v", title, err)
			continue
		}
		tk, problems := Parse("", out)
		if tk == nil || len(problems) > 0 || tk.Title != title {
			t.Errorf("%q: reads back as %+v, %v:\n%s", title, tk, problems, out)
		}
		if strings.Count(string(out), "\n") != strings.Count(in, "\n") {
			t.Errorf("%q: took more than one line:\n%s", title, out)
		}
	}
}

func TestEditFieldDependsOnQuotesIDsThatNeedIt(t *testing.T) {
	out, err := EditField([]byte(file), "depends_on", []string{"SPD-2", "a, b"})
	if err != nil {
		t.Fatal(err)
	}
	tk, _ := Parse("", out)
	if strings.Join(tk.DependsOn, "|") != "SPD-2|a, b" {
		t.Errorf("reads back as %q:\n%s", tk.DependsOn, out)
	}
}

func TestEditFieldKeepsSingleQuotes(t *testing.T) {
	out, err := EditField([]byte("---\nowner: 'al'\n---\n"), "owner", "bo")
	if err != nil || string(out) != "---\nowner: 'bo'\n---\n" {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestEditFieldKeepsCRLF(t *testing.T) {
	in := strings.ReplaceAll(file, "\n", "\r\n")
	out, err := EditField([]byte(in), "owner", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(in, "---\r\n\r\n", "owner: alice\r\n---\r\n\r\n", 1); string(out) != want {
		t.Errorf("got %q, want %q", out, want)
	}
	out, err = EditField([]byte(in), "status", "done")
	if err != nil || !strings.Contains(string(out), "status: done  # mine\r\n") {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestEditFieldFillsAnEmptyKey(t *testing.T) {
	out, err := EditField([]byte("---\nstatus:\nowner:   # later\n---\n"), "owner", "alice")
	if err != nil || string(out) != "---\nstatus:\nowner: alice   # later\n---\n" {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestEditFieldRefusesWhatItCantChangeSafely(t *testing.T) {
	for _, tc := range []struct {
		name, in, key string
		value         any
	}{
		{"a block list", "---\ndepends_on:\n  - SPD-2\n---\n", "depends_on", []string{"SPD-3"}},
		{"removing a block list", "---\ndepends_on:\n  - SPD-2\n---\n", "depends_on", nil},
		{"a title over two lines", "---\ntitle: a long\n  title\n---\n", "title", "short"},
		{"a block scalar", "---\ntitle: >\n  folded\n---\n", "title", "short"},
		{"a quoted key", "---\n\"owner\": al\n---\n", "owner", "bo"},
		{"a sprint that isn't one", "---\nsprint: 1\n---\n", "sprint", "next"},
		{"no frontmatter", "Just text.\n", "owner", "al"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if out, err := EditField([]byte(tc.in), tc.key, tc.value); err == nil {
				t.Errorf("no error; got:\n%s", out)
			}
		})
	}
}

func TestEditFieldKeepsOnlyTheRealComment(t *testing.T) {
	for _, tc := range []struct {
		in, key string
		value   any
		want    string
	}{
		{`title: "Fix #1 bug"`, "title", "New", `title: "New"`},
		{`title: "Fix #1 bug"  # mine`, "title", "New", `title: "New"  # mine`},
		{`title: 'it''s #1'  # mine`, "title", "New", `title: 'New'  # mine`},
		{`title: it's done  # mine`, "title", "New", `title: New  # mine`},
		{`title: C# tips`, "title", "New", `title: New`},
		{`depends_on: ["a #b", SPD-2]  # mine`, "depends_on", []string{"SPD-3"}, `depends_on: [SPD-3]  # mine`},
		{`owner: al   `, "owner", "bo", `owner: bo   `},
	} {
		out, err := EditField([]byte("---\n"+tc.in+"\n---\n"), tc.key, tc.value)
		if want := "---\n" + tc.want + "\n---\n"; err != nil || string(out) != want {
			t.Errorf("%s: got %q, %v; want %q", tc.in, out, err, want)
		}
	}
}

func TestEditFieldSetsTheBody(t *testing.T) {
	for _, tc := range []struct{ name, in, body, want string }{
		{"replace", "---\nid: SPD-1  # mine\n---\n\nOld.\n", "New *body*.", "---\nid: SPD-1  # mine\n---\n\nNew *body*.\n"},
		{"add", "---\nid: SPD-1\n---\n", "First.\n\nSecond.\n\n\n", "---\nid: SPD-1\n---\n\nFirst.\n\nSecond.\n"},
		{"remove", "---\nid: SPD-1\n---\n\nOld.\n", "  \n", "---\nid: SPD-1\n---\n"},
		{"no newline after ---", "---\nid: SPD-1\n---", "New.", "---\nid: SPD-1\n---\n\nNew.\n"},
		{"CRLF", "---\r\nid: SPD-1\r\n---\r\n\r\nOld.\r\n", "a\nb", "---\r\nid: SPD-1\r\n---\r\n\r\na\r\nb\r\n"},
		{"a body with ---", "---\nid: SPD-1\n---\n", "a\n---\nb", "---\nid: SPD-1\n---\n\na\n---\nb\n"},
	} {
		got, err := EditField([]byte(tc.in), "body", tc.body)
		if err != nil || string(got) != tc.want {
			t.Errorf("%s: got %q, %v; want %q", tc.name, got, err, tc.want)
		}
	}
}
