package check

import (
	"strings"
	"testing"

	"sprintdown/internal/config"
	"sprintdown/internal/testrepo"
	"sprintdown/internal/tickets"
)

const sprintsYAML = `- number: 1
  start: 2026-11-04
  end: 2026-11-17
`

// ok is a ticket that passes every rule. Tests copy it and break one thing.
func ok(id string) testrepo.Ticket {
	return testrepo.Ticket{ID: id, Title: "A ticket", Status: "todo", Sprint: "1"}
}

func newRepo(t *testing.T) *testrepo.Repo {
	return testrepo.New(t).Sprints(sprintsYAML)
}

// run checks the tickets repo in dir.
func run(t *testing.T, dir string) []tickets.Problem {
	t.Helper()
	c, err := config.Load(nil, testrepo.RepoEnv(dir))
	if err != nil {
		t.Fatal(err)
	}
	b, err := tickets.Load(c.Repo, c.TicketsDir, c.SprintsFile, c.IDRegexp)
	if err != nil {
		t.Fatal(err)
	}
	return Run(c, b)
}

// want fails unless the problems are exactly these, as "path:line: text" strings
// where text only has to be contained in the message.
func want(t *testing.T, got []tickets.Problem, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d problems, want %d:\n%s", len(got), len(want), lines(got))
	}
	for i, w := range want {
		loc, text, _ := strings.Cut(w, ": ")
		p := got[i]
		gotLoc, _, _ := strings.Cut(p.String(), ": ")
		if gotLoc != loc || !strings.Contains(p.Msg, text) {
			t.Errorf("problem %d = %q, want %s containing %q", i, p, loc, text)
		}
	}
}

func lines(ps []tickets.Problem) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString("  " + p.String() + "\n")
	}
	return b.String()
}

func TestValidRepoHasNoProblems(t *testing.T) {
	r := newRepo(t)
	r.Ticket(ok("SPD-1"))
	dep := ok("SPD-2")
	dep.DependsOn = []string{"SPD-1"}
	dep.Sprint = "backlog"
	r.Ticket(dep)
	want(t, run(t, r.Dir))
}

func TestIDMustMatchFileName(t *testing.T) {
	r := newRepo(t)
	r.WriteFile("tickets/SPD-1.md", ok("SPD-7").Render())
	want(t, run(t, r.Dir), "tickets/SPD-1.md: id is SPD-7 but the file is named SPD-1.md")
}

func TestIDMustMatchPattern(t *testing.T) {
	r := newRepo(t)
	r.Ticket(ok("ABC-1"))
	want(t, run(t, r.Dir), `tickets/ABC-1.md: id "ABC-1" doesn't match the ID pattern ^SPD-\d+$`)
}

func TestIDPatternFromBoardFile(t *testing.T) {
	r := newRepo(t).Board("id_prefix: ABC\n")
	r.Ticket(ok("ABC-1"))
	r.Ticket(ok("SPD-1"))
	want(t, run(t, r.Dir), `tickets/SPD-1.md: id "SPD-1" doesn't match the ID pattern ^ABC-\d+$`)
}

func TestRequiredFields(t *testing.T) {
	for _, field := range []string{"title", "status", "sprint"} {
		t.Run(field, func(t *testing.T) {
			r := newRepo(t)
			tk := ok("SPD-1")
			switch field {
			case "title":
				tk.Title = ""
			case "status":
				tk.Status = ""
			case "sprint":
				tk.Sprint = ""
			}
			r.Ticket(tk)
			want(t, run(t, r.Dir), "tickets/SPD-1.md: "+field+" is missing")
		})
	}
}

func TestIDIsRequired(t *testing.T) {
	r := newRepo(t)
	r.WriteFile("tickets/SPD-1.md", "---\ntitle: x\nstatus: todo\nsprint: 1\n---\n")
	want(t, run(t, r.Dir), "tickets/SPD-1.md: id is missing")
}

func TestEmptyValueIsMissing(t *testing.T) {
	r := newRepo(t)
	r.WriteFile("tickets/SPD-1.md", "---\nid: SPD-1\ntitle: x\nstatus:\nsprint: 1\n---\n")
	want(t, run(t, r.Dir), "tickets/SPD-1.md:4: status is missing")
}

func TestWrongTypeIsNotAlsoMissing(t *testing.T) {
	for name, tc := range map[string]struct{ file, want string }{
		"flow list":  {"---\nid: SPD-1\ntitle: x\nstatus: [todo]\nsprint: 1\n---\n", "tickets/SPD-1.md:4: status must be a single value"},
		"block list": {"---\nid: SPD-1\ntitle: x\nstatus:\n  - todo\nsprint: 1\n---\n", "tickets/SPD-1.md:5: status must be a single value"},
		"title":      {"---\nid: SPD-1\ntitle: [x]\nstatus: todo\nsprint: 1\n---\n", "tickets/SPD-1.md:3: title must be a single value"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRepo(t)
			r.WriteFile("tickets/SPD-1.md", tc.file)
			want(t, run(t, r.Dir), tc.want)
		})
	}
}

func TestStatusMustBeKnown(t *testing.T) {
	r := newRepo(t)
	tk := ok("SPD-1")
	tk.Status = "doing"
	r.Ticket(tk)
	want(t, run(t, r.Dir), `tickets/SPD-1.md:4: status "doing" is not one of the configured statuses: todo, in-progress, review, done, cancelled`)
}

func TestCancelledStatusIsKnown(t *testing.T) {
	r := newRepo(t)
	tk := ok("SPD-1")
	tk.Status = "cancelled"
	r.Ticket(tk)
	want(t, run(t, r.Dir))
}

func TestCancelledStatusesFromBoardFile(t *testing.T) {
	r := newRepo(t).Board("cancelled_statuses: [wontfix]\n")
	tk := ok("SPD-1")
	tk.Status = "wontfix"
	r.Ticket(tk)
	tk = ok("SPD-2")
	tk.Status = "cancelled"
	r.Ticket(tk)
	want(t, run(t, r.Dir), `tickets/SPD-2.md:4: status "cancelled" is not one of the configured statuses: todo, in-progress, review, done, wontfix`)
}

func TestStatusesFromBoardFile(t *testing.T) {
	r := newRepo(t).Board("statuses: [open, closed]\ndone_statuses: [closed]\n")
	r.Ticket(ok("SPD-1"))
	want(t, run(t, r.Dir), `tickets/SPD-1.md:4: status "todo" is not one of the configured statuses: open, closed, cancelled`)
}

func TestSprintMustExist(t *testing.T) {
	r := newRepo(t)
	tk := ok("SPD-1")
	tk.Sprint = "9"
	r.Ticket(tk)
	want(t, run(t, r.Dir), "tickets/SPD-1.md:5: sprint 9 is not in tickets/sprints.yml")
}

func TestSprintMustBeNumberOrBacklog(t *testing.T) {
	r := newRepo(t)
	tk := ok("SPD-1")
	tk.Sprint = "next"
	r.Ticket(tk)
	want(t, run(t, r.Dir), `tickets/SPD-1.md:5: sprint "next" must be a sprint number or backlog`)
}

func TestNoSprintsFileMeansOnlyBacklog(t *testing.T) {
	r := testrepo.New(t)
	b := ok("SPD-1")
	b.Sprint = "backlog"
	r.Ticket(b)
	r.Ticket(ok("SPD-2"))
	want(t, run(t, r.Dir), "tickets/SPD-2.md:5: sprint 1 is not in tickets/sprints.yml")
}

func TestDependsOnMustExist(t *testing.T) {
	r := newRepo(t)
	r.Ticket(ok("SPD-1"))
	tk := ok("SPD-2")
	tk.DependsOn = []string{"SPD-1", "SPD-99"}
	r.Ticket(tk)
	want(t, run(t, r.Dir), "tickets/SPD-2.md: depends_on: SPD-99 doesn't exist")
}

// dependsOn is ok(id) with these dependencies.
func dependsOn(id string, deps ...string) testrepo.Ticket {
	tk := ok(id)
	tk.DependsOn = deps
	return tk
}

func TestDependsOnItself(t *testing.T) {
	r := newRepo(t)
	r.Ticket(dependsOn("SPD-1", "SPD-1"))
	want(t, run(t, r.Dir), "tickets/SPD-1.md: depends_on: loop SPD-1 → SPD-1")
}

func TestDependsOnLoop(t *testing.T) {
	r := newRepo(t)
	r.Ticket(dependsOn("SPD-1", "SPD-2"))
	r.Ticket(dependsOn("SPD-2", "SPD-3"))
	r.Ticket(dependsOn("SPD-3", "SPD-1"))
	// SPD-4 waits on the loop but isn't in it, so it's fine.
	r.Ticket(dependsOn("SPD-4", "SPD-1"))
	want(t, run(t, r.Dir),
		"tickets/SPD-1.md: depends_on: loop SPD-1 → SPD-2 → SPD-3 → SPD-1",
		"tickets/SPD-2.md: depends_on: loop SPD-2 → SPD-3 → SPD-1 → SPD-2",
		"tickets/SPD-3.md: depends_on: loop SPD-3 → SPD-1 → SPD-2 → SPD-3",
	)
}

// A ticket in two loops is reported once, with the shortest one.
func TestTicketInTwoLoopsIsReportedOnce(t *testing.T) {
	r := newRepo(t)
	r.Ticket(dependsOn("SPD-1", "SPD-2", "SPD-3"))
	r.Ticket(dependsOn("SPD-2", "SPD-4"))
	r.Ticket(dependsOn("SPD-4", "SPD-1"))
	r.Ticket(dependsOn("SPD-3", "SPD-1"))
	want(t, run(t, r.Dir),
		"tickets/SPD-1.md: depends_on: loop SPD-1 → SPD-3 → SPD-1",
		"tickets/SPD-2.md: depends_on: loop SPD-2 → SPD-4 → SPD-1 → SPD-2",
		"tickets/SPD-3.md: depends_on: loop SPD-3 → SPD-1 → SPD-3",
		"tickets/SPD-4.md: depends_on: loop SPD-4 → SPD-1 → SPD-2 → SPD-4",
	)
}

// A chain that ends on a ticket that doesn't exist isn't a loop.
func TestChainIsNotALoop(t *testing.T) {
	r := newRepo(t)
	r.Ticket(dependsOn("SPD-1", "SPD-2"))
	r.Ticket(dependsOn("SPD-2", "SPD-3", "SPD-99"))
	r.Ticket(ok("SPD-3"))
	want(t, run(t, r.Dir), "tickets/SPD-2.md: depends_on: SPD-99 doesn't exist")
}

func TestReadmeInTicketsDirPasses(t *testing.T) {
	r := newRepo(t)
	r.Ticket(ok("SPD-1"))
	r.WriteFile("tickets/README.md", "# Tickets\n\nOne file per ticket, named after its ID.\n")
	want(t, run(t, r.Dir))
}

func TestMisnamedTicketStillFails(t *testing.T) {
	r := newRepo(t)
	r.WriteFile("tickets/spd-3.md", ok("SPD-3").Render())
	want(t, run(t, r.Dir), "tickets/spd-3.md: id is SPD-3 but the file is named spd-3.md")
}

func TestSprintStatesMustBeKnown(t *testing.T) {
	r := testrepo.New(t).Sprints(`- number: 1
  start: 2026-11-04
  end: 2026-11-04
  state: done
- number: 2
  start: 2026-11-05
  end: 2026-11-05
  state: active
`)
	r.Ticket(ok("SPD-1"))
	want(t, run(t, r.Dir), `tickets/sprints.yml:4: sprint 1 state "done" is not one of planned, active, closed`)
}

func TestOnlyOneSprintIsActive(t *testing.T) {
	r := testrepo.New(t).Sprints(`- number: 1
  start: 2026-11-04
  end: 2026-11-04
  state: active
- number: 2
  start: 2026-11-05
  end: 2026-11-05
  state: active
- number: 3
  start: 2026-11-06
  end: 2026-11-06
  state: planned
`)
	r.Ticket(ok("SPD-1"))
	want(t, run(t, r.Dir), "tickets/sprints.yml:8: sprint 2 is active, and so is sprint 1; only one sprint can be active")
}

func TestIDUsedTwice(t *testing.T) {
	r := newRepo(t)
	r.Ticket(ok("SPD-1"))
	r.WriteFile("tickets/SPD-2.md", ok("SPD-1").Render())
	want(t, run(t, r.Dir),
		"tickets/SPD-1.md: id SPD-1 is also used by tickets/SPD-2.md",
		"tickets/SPD-2.md: id is SPD-1 but the file is named SPD-2.md",
		"tickets/SPD-2.md: id SPD-1 is also used by tickets/SPD-1.md",
	)
}

func TestLoadProblemsAreIncluded(t *testing.T) {
	r := newRepo(t)
	r.Ticket(ok("SPD-1"))
	r.WriteFile("tickets/SPD-2.md", "no frontmatter\n")
	r.WriteFile("tickets/sprints.yml", "- number: 1\n  start: soon\n  end: 2026-11-17\n")
	want(t, run(t, r.Dir),
		"tickets/SPD-1.md:5: sprint 1 is not in tickets/sprints.yml",
		"tickets/SPD-2.md:1: no frontmatter",
		"tickets/sprints.yml:1: sprint 1 start",
	)
}

func TestProblemsAreSortedByFileAndLine(t *testing.T) {
	r := newRepo(t)
	bad := ok("SPD-1")
	bad.Status, bad.Sprint, bad.DependsOn = "doing", "9", []string{"SPD-99"}
	r.Ticket(bad)
	want(t, run(t, r.Dir),
		"tickets/SPD-1.md: depends_on: SPD-99",
		"tickets/SPD-1.md:4: status",
		"tickets/SPD-1.md:5: sprint 9",
	)
}

func TestSprintdownDocsPasses(t *testing.T) {
	if ps := run(t, testrepo.SprintdownDocs(t)); len(ps) > 0 {
		t.Errorf("sprintdown-docs has problems:\n%s", lines(ps))
	}
}

func TestRankMustBeANumber(t *testing.T) {
	r := newRepo(t)
	good, bad := ok("SPD-1"), ok("SPD-2")
	good.Extra = []string{"rank: 1.5"}
	bad.Extra = []string{"rank: soon"}
	r.Ticket(good).Ticket(bad).Ticket(ok("SPD-3"))
	problems := run(t, r.Dir)
	if len(problems) != 1 || problems[0].Path != "tickets/SPD-2.md" || !strings.Contains(problems[0].Msg, `rank must be a number, got "soon"`) {
		t.Errorf("problems: %v", problems)
	}
}

func TestTwoEpicsWithOneTitle(t *testing.T) {
	r := newRepo(t)
	for _, id := range []string{"SPD-1", "SPD-2"} {
		tk := ok(id)
		tk.Title, tk.Sprint, tk.Extra = "Filters", "backlog", []string{"type: epic"}
		r.Ticket(tk)
	}
	want(t, run(t, r.Dir),
		"tickets/SPD-1.md:3: epic title \"Filters\" is also used by tickets/SPD-2.md",
		"tickets/SPD-2.md:3: epic title \"Filters\" is also used by tickets/SPD-1.md")
}

func TestOneTitleIsOnlyAProblemBetweenEpics(t *testing.T) {
	r := newRepo(t)
	epic := ok("SPD-1")
	epic.Title, epic.Extra = "Filters", []string{"type: epic"}
	r.Ticket(epic)
	plain := ok("SPD-2")
	plain.Title = "Filters"
	r.Ticket(plain)
	story := ok("SPD-3")
	story.Title, story.Extra = "Filters", []string{"type: story"}
	r.Ticket(story)
	other := ok("SPD-4")
	other.Title, other.Extra = "Search", []string{"type: epic"}
	r.Ticket(other)
	want(t, run(t, r.Dir))
}

func TestAnEpicsColor(t *testing.T) {
	for _, tc := range []struct {
		line string
		bad  bool
	}{
		{`color: "#5ec59f"`, false}, {`color: "#ABCDEF"`, false}, {`color: '#000000'`, false},
		{`color: red`, true}, {`color: "#abc"`, true}, {`color: "#12345g"`, true}, {`color: "5ec59f"`, true},
		{`color: "#5ec59f0"`, true}, {`color: 123456`, true}, {`color: #5ec59f`, true},
	} {
		t.Run(tc.line, func(t *testing.T) {
			r := newRepo(t)
			epic := ok("SPD-1")
			epic.Extra = []string{"type: epic", tc.line}
			r.Ticket(epic)
			if !tc.bad {
				want(t, run(t, r.Dir))
				return
			}
			problems := run(t, r.Dir)
			if len(problems) != 1 || !strings.Contains(problems[0].Msg, "six hex digits") || problems[0].Line == 0 {
				t.Errorf("problems: %+v", problems)
			}
		})
	}
}

func TestColorIsAnUnknownFieldOnOtherTickets(t *testing.T) {
	r := newRepo(t)
	story := ok("SPD-1")
	story.Extra = []string{"color: red"}
	r.Ticket(story)
	want(t, run(t, r.Dir))
}

// rulesYAML turns on every rule a project can set for its tickets.
const rulesYAML = `required_fields: [points, epic, team]
required_text: ["**Done when:**"]
allowed_points: [1, 2, 3, 5, 8]
`

// meets is a ticket that meets every rule in rulesYAML.
func meets(id string) testrepo.Ticket {
	tk := ok(id)
	tk.Points, tk.Epic, tk.Extra, tk.Body = "3", "setup", []string{"team: web"}, "It works.\n\n**Done when:** it's checked.\n"
	return tk
}

func TestRulesThatAreMet(t *testing.T) {
	r := newRepo(t).Board(rulesYAML)
	r.Ticket(meets("SPD-1"))
	want(t, run(t, r.Dir))
}

// Points can be any number, so the allowed ones can be too.
func TestAllowedPointsThatArentWhole(t *testing.T) {
	r := newRepo(t).Board("allowed_points: [0.5, 1]\n")
	half := ok("SPD-1")
	half.Points = "0.5"
	r.Ticket(half)
	three := ok("SPD-2")
	three.Points = "3"
	r.Ticket(three)
	want(t, run(t, r.Dir), "tickets/SPD-2.md:6: points 3 isn't in allowed_points: 0.5, 1")
}

func TestEachRuleThatIsBroken(t *testing.T) {
	for _, tc := range []struct {
		name   string
		breaks func(tk *testrepo.Ticket)
		want   string
	}{
		{"a known field", func(tk *testrepo.Ticket) { tk.Epic = "" }, "tickets/SPD-1.md: epic is missing, and required_fields lists it"},
		{"points", func(tk *testrepo.Ticket) { tk.Points = "" }, "tickets/SPD-1.md: points is missing, and required_fields lists it"},
		{"a field sprintdown doesn't know", func(tk *testrepo.Ticket) { tk.Extra = nil }, "tickets/SPD-1.md: team is missing, and required_fields lists it"},
		{"an empty field", func(tk *testrepo.Ticket) { tk.Extra = []string{`team: ""`} }, "tickets/SPD-1.md:8: team is missing, and required_fields lists it"},
		{"the text", func(tk *testrepo.Ticket) { tk.Body = "Done when it's checked.\n" }, `tickets/SPD-1.md: the body doesn't contain "**Done when:**", and required_text lists it`},
		{"the points", func(tk *testrepo.Ticket) { tk.Points = "4" }, "tickets/SPD-1.md:6: points 4 isn't in allowed_points: 1, 2, 3, 5, 8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRepo(t).Board(rulesYAML)
			tk := meets("SPD-1")
			tc.breaks(&tk)
			r.Ticket(tk)
			want(t, run(t, r.Dir), tc.want)
		})
	}
}

// With none of the settings, the checker reports what it always has.
func TestNoRulesWithoutTheSettings(t *testing.T) {
	r := newRepo(t)
	tk := ok("SPD-1")
	tk.Points = "4"
	r.Ticket(tk)
	want(t, run(t, r.Dir))
}

// required_fields doesn't report again the fields every ticket must have.
func TestRequiredFieldsDontRepeatTheBuiltInOnes(t *testing.T) {
	r := newRepo(t).Board("required_fields: [title, epic]\n")
	tk := ok("SPD-1")
	tk.Title, tk.Epic = "", "setup"
	r.Ticket(tk)
	want(t, run(t, r.Dir), "tickets/SPD-1.md: title is missing")
}

func TestRulesFrom(t *testing.T) {
	r := newRepo(t).Board(rulesYAML + "rules_from: 10\n")
	r.Ticket(ok("SPD-9"))
	r.Ticket(meets("SPD-10"))
	tk := meets("SPD-11")
	tk.Points = "4"
	r.Ticket(tk)
	want(t, run(t, r.Dir), "tickets/SPD-11.md:6: points 4 isn't in allowed_points")
}

func TestEpicTicketsArentHeldToTheRules(t *testing.T) {
	r := newRepo(t).Board(rulesYAML)
	epic := ok("SPD-1")
	epic.Extra = []string{"type: epic"}
	r.Ticket(epic)
	want(t, run(t, r.Dir))
}

// The project's instructions are prose next to the tickets, not a ticket.
func TestInstructionsInTicketsDirPasses(t *testing.T) {
	r := newRepo(t).Board(rulesYAML)
	r.Ticket(meets("SPD-1"))
	r.WriteFile("tickets/INSTRUCTIONS.md", "# How to write a ticket here\n\nEnd with a **Done when:** line.\n")
	want(t, run(t, r.Dir))
}
