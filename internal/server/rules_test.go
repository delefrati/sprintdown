package server

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// The rules a project can set for its tickets, as in the design's example.
const rulesYAML = `required_fields: [points, epic]
required_text: ["**Done when:**"]
allowed_points: [1, 2, 3, 5, 8]
`

// withRules pushes rules from elsewhere, and has the board pull them, as a
// project turning them on would. SPD-1 and SPD-2 are older, and break them.
func withRules(t *testing.T, e *moveEnv, rules string) {
	t.Helper()
	testrepo.PushFrom(t, e.bare, "sprintdown.yml", rules, "settings: rules for tickets")
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
}

func TestRulesStopACreateAndSayWhy(t *testing.T) {
	e := setupMove(t, nil)
	withRules(t, e, rulesYAML)
	code, res := e.create(t, `{"title":"Loose","status":"todo","sprint":"1","points":4,"body":"No line to check."}`)
	if code != 422 {
		t.Fatalf("status %d: %+v", code, res)
	}
	var msgs []string
	for _, p := range res.Problems {
		msgs = append(msgs, p.Msg)
	}
	want := []string{
		"epic is missing, and required_fields lists it",
		`the body doesn't contain "**Done when:**", and required_text lists it`,
		"points 4 isn't in allowed_points: 1, 2, 3, 5, 8",
	}
	if !reflect.DeepEqual(msgs, want) {
		t.Errorf("problems %q, want %q", msgs, want)
	}
	if got := e.remoteLog(t); strings.Contains(got, "new ticket") {
		t.Errorf("a commit went out:\n%s", got)
	}

	code, res = e.create(t, `{"title":"Tight","status":"todo","sprint":"1","points":3,"epic":"read","body":"**Done when:** it's checked."}`)
	if code != 201 || res.Ticket == nil {
		t.Fatalf("a ticket that meets the rules: status %d: %+v", code, res)
	}
}

// Only problems a change adds stop it, so turning the rules on doesn't freeze
// the tickets that were there before.
func TestAnOldTicketThatBreaksTheRulesStillMoves(t *testing.T) {
	e := setupMove(t, nil)
	withRules(t, e, rulesYAML)
	if b := board(t, e.ts); len(b.Problems) == 0 {
		t.Fatal("want SPD-1 and SPD-2 reported, as they have no points, epic or Done when line")
	}
	if code, res := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"in-progress"}`); code != 200 || !res.Pushed {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.remote(t, "tickets/SPD-1.md"); !strings.Contains(got, "status: in-progress") {
		t.Errorf("the remote's SPD-1:\n%s", got)
	}
}

// rules_from leaves the older tickets out, so they aren't reported at all.
func TestRulesFromLeavesOlderTicketsOut(t *testing.T) {
	e := setupMove(t, nil)
	withRules(t, e, rulesYAML+"rules_from: 3\n")
	if b := board(t, e.ts); len(b.Problems) != 0 {
		t.Errorf("problems %+v, want none below rules_from", b.Problems)
	}
	if code, res := e.create(t, `{"title":"Loose","status":"todo","sprint":"1"}`); code != 422 || len(res.Problems) != 3 {
		t.Errorf("SPD-3 is held to them: status %d: %+v", code, res)
	}
}

// The form shows the project's instructions from the branch, and a pull brings
// a change to them.
func TestInstructionsOnTheBoard(t *testing.T) {
	e := setupMove(t, nil)
	if b := board(t, e.ts); b.InstructionsHTML != "" || b.RequiredFields != nil {
		t.Errorf("with no file and no rules: %q, %v", b.InstructionsHTML, b.RequiredFields)
	}
	testrepo.PushFrom(t, e.bare, "tickets/INSTRUCTIONS.md", "# Writing a ticket\n\nEnd with a **Done when:** line.\n", "instructions")
	withRules(t, e, rulesYAML)
	b := board(t, e.ts)
	if want := `<h1 id="user-content-writing-a-ticket">Writing a ticket</h1>` + "\n<p>End with a <strong>Done when:</strong> line.</p>\n"; b.InstructionsHTML != want {
		t.Errorf("instructions %q, want %q", b.InstructionsHTML, want)
	}
	if !reflect.DeepEqual(b.RequiredFields, []string{"points", "epic"}) {
		t.Errorf("required fields %v", b.RequiredFields)
	}
	for _, p := range b.Problems {
		if strings.Contains(p.Path, "INSTRUCTIONS") {
			t.Errorf("the file is reported: %+v", p)
		}
	}

	testrepo.PushFrom(t, e.bare, "tickets/INSTRUCTIONS.md", "Points: 1, 2, 3, 5 or 8.\n", "instructions: points")
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	if got := board(t, e.ts).InstructionsHTML; got != "<p>Points: 1, 2, 3, 5 or 8.</p>\n" {
		t.Errorf("after a pull: %q", got)
	}
}

// Raw HTML in the file is left out, as in a ticket's body.
func TestInstructionsHaveNoRawHTML(t *testing.T) {
	e := setupMove(t, nil)
	testrepo.PushFrom(t, e.bare, "tickets/INSTRUCTIONS.md", "Hi <script>alert(1)</script>\n", "instructions")
	if _, err := e.s.Pull(); err != nil {
		t.Fatal(err)
	}
	if got := board(t, e.ts).InstructionsHTML; strings.Contains(got, "<script") {
		t.Errorf("instructions %q", got)
	}
}

func TestSettingsHaveTheRules(t *testing.T) {
	e := setupMove(t, nil)
	withRules(t, e, rulesYAML+"rules_from: 40\n")
	res, data := get(t, e.ts.URL+"/api/settings")
	if res.StatusCode != 200 {
		t.Fatalf("status %d: %s", res.StatusCode, data)
	}
	var got settingsJSON
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.RequiredFields, []string{"points", "epic"}) || !reflect.DeepEqual(got.RequiredText, []string{"**Done when:**"}) ||
		!reflect.DeepEqual(got.AllowedPoints, []float64{1, 2, 3, 5, 8}) || got.RulesFrom != 40 {
		t.Errorf("settings %+v", got)
	}
}
