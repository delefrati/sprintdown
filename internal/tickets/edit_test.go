package tickets

import (
	"strings"
	"testing"
)

func TestSetField(t *testing.T) {
	for _, tc := range []struct{ in, key, value, want, err string }{
		{"status: todo\n", "status", "done", "status: done\n", ""},
		{"status: \"todo\" # c\n", "status", "done", "status: done # c\n", ""},
		{"status:\n", "status", "done", "status: done\n", ""},
		{"status: todo", "status", "yes", "status: \"yes\"", ""},
		{"sprint: 7\r\n", "sprint", "8", "sprint: 8\r\n", ""},
		{"title: x\n", "status", "done", "", "isn't a plain status: line"},
		{"\"status\": todo\n", "status", "done", "", "isn't a plain status: line"},
	} {
		got, err := SetField([]byte(tc.in), 1, tc.key, tc.value)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%q: err %v, want %q", tc.in, err, tc.err)
			}
			continue
		}
		if err != nil || string(got) != tc.want {
			t.Errorf("%q: got %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	if _, err := SetField([]byte("a\n"), 0, "status", "x"); err == nil {
		t.Error("line 0: no error")
	}
	if _, err := SetField([]byte("a\n"), 5, "status", "x"); err == nil {
		t.Error("line past the end: no error")
	}
}

// An edit at the lines the parser records reads back as the new value, and
// leaves every other line alone.
func TestSetFieldAtParsedLines(t *testing.T) {
	file := "---\nid: SPD-1\ntitle: \"A\"\nstatus: todo  # mine\nsprint: 07\nlabels: [ux]\n---\n\nBody.\n"
	tk, problems := parseTicket("tickets/SPD-1.md", []byte(file))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	out, err := SetField([]byte(file), tk.StatusLine, "status", "yes")
	if err == nil {
		out, err = SetField(out, tk.SprintLine, "sprint", "backlog")
	}
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer("status: todo ", `status: "yes" `, "sprint: 07", "sprint: backlog").Replace(file)
	if string(out) != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
	tk, _ = parseTicket("tickets/SPD-1.md", out)
	if tk.Status != "yes" || tk.Sprint != Backlog || tk.Extra["labels"] == nil {
		t.Errorf("reads back as %+v", tk)
	}
}
