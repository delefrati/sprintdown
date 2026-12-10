package server

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"sprintdown/internal/config"
	"sprintdown/internal/testrepo"
)

// spdConfig is the built-in settings: SPD- tickets in tickets/.
func spdConfig() *config.Config {
	c := config.Defaults()
	c.IDRegexp = regexp.MustCompile(`^SPD-\d+$`)
	return &c
}

// leads is where a link to dest leads, from l: the board's address, "missing"
// and the path when it's to a path the page doesn't ask for, or "" when it isn't
// resolved.
func leads(l linkBase, dest string) string {
	t, ok := l.resolve(dest)
	switch {
	case !ok:
		return ""
	case t.ticket == "" && !repoPath(t.file):
		return "missing " + t.file
	}
	return t.address()
}

func TestLinksInABodyLeadToTicketsAndRepoFiles(t *testing.T) {
	l := bodyLinks(spdConfig())
	for dest, want := range map[string]string{
		"SPD-28.md":                   "#/ticket/SPD-28",
		"./SPD-28.md":                 "#/ticket/SPD-28",
		"../tickets/SPD-28.md":        "#/ticket/SPD-28",
		"./../tickets/./SPD-28.md":    "#/ticket/SPD-28",
		"SPD%2D28.md":                 "#/ticket/SPD-28",
		"SPD-24.md#decision":          "#/ticket/SPD-24#decision",
		"../tickets/SPD-24.md#x-1":    "#/ticket/SPD-24#x-1",
		"SPD-24.md#revisão":           "#/ticket/SPD-24#revisão",
		"SPD-24.md#revis%C3%A3o":      "#/ticket/SPD-24#revis%C3%A3o",
		"SPD-24.md#":                  "#/ticket/SPD-24",
		"SPD-999.md":                  "#/ticket/SPD-999", // not there: the ticket page says so
		"SPD-999.md#decision":         "#/ticket/SPD-999#decision",
		"../docs/design.md":           "#/repo/docs/design.md",
		"../docs/design.md#tickets":   "#/repo/docs/design.md#tickets",
		"../docs/my plan.md":          "#/repo/docs/my%20plan.md",
		"../docs/my%20plan.md#a-b":    "#/repo/docs/my%20plan.md#a-b",
		"../README.md":                "#/repo/README.md",
		"INSTRUCTIONS.md":             "#/repo/tickets/INSTRUCTIONS.md",
		"sprints.yml":                 "#/repo/tickets/sprints.yml",
		"files/3f9a1c2b7d4e/SPD-1.md": "#/repo/tickets/files/3f9a1c2b7d4e/SPD-1.md", // markFiles has these first
		"notes/SPD-28.md":             "#/repo/tickets/notes/SPD-28.md",
		"../SPD-28.md":                "#/repo/SPD-28.md",
		"../other/SPD-28.md":          "#/repo/other/SPD-28.md",
		"SPD-28.markdown":             "#/repo/tickets/SPD-28.markdown",
		"SPD-28.MD":                   "#/repo/tickets/SPD-28.MD",
		"spd-28.md":                   "#/repo/tickets/spd-28.md",
		"SPD-28":                      "#/repo/tickets/SPD-28",
		"SPD-x.md":                    "#/repo/tickets/SPD-x.md",
		".":                           "#/repo/tickets",               // a folder: the server has no file there
		"../../tickets/SPD-28.md":     "missing ../tickets/SPD-28.md", // out of the repo
		"../../../etc/passwd":         "missing ../../etc/passwd",
		"..":                          "missing .",
		"../..":                       "missing ..",
		"SPD-28.md/":                  "missing tickets/SPD-28.md/",
		"../docs/":                    "missing docs/",
		"#decision":                   "", // the same body's part: the page leads it there
		"":                            "",
		"SPD-28.md?plain=1":           "",
		"/tickets/SPD-28.md":          "",
		"//host/tickets/SPD-28.md":    "",
		"https://host/SPD-28.md":      "",
		"mailto:SPD-28.md":            "",
		"SPD-28.md%":                  "", // not a valid escape
	} {
		if got := leads(l, dest); got != want {
			t.Errorf("%q leads to %q, want %q", dest, got, want)
		}
	}
}

func TestLinksInARepoFileResolveFromItsFolder(t *testing.T) {
	for _, c := range []struct {
		file  string
		leads map[string]string
	}{
		{"docs/plans/rollout.md", map[string]string{
			"next.md":                     "#/repo/docs/plans/next.md",
			"./next.md#steps":             "#/repo/docs/plans/next.md#steps",
			"../design.md#ticket-files":   "#/repo/docs/design.md#ticket-files",
			"../../tickets/SPD-3.md#plan": "#/ticket/SPD-3#plan",
			"../../tickets/notes.md":      "#/repo/tickets/notes.md",
			"../../README.md":             "#/repo/README.md",
			"../../../README.md":          "missing ../README.md",
			"#steps":                      "",
		}},
		{"README.md", map[string]string{
			"docs/design.md":   "#/repo/docs/design.md",
			"tickets/SPD-1.md": "#/ticket/SPD-1",
			"SPD-1.md":         "#/repo/SPD-1.md",
			"../README.md":     "missing ../README.md",
		}},
	} {
		l := fileLinks(spdConfig(), c.file)
		for dest, want := range c.leads {
			if got := leads(l, dest); got != want {
				t.Errorf("in %s: %q leads to %q, want %q", c.file, dest, got, want)
			}
		}
	}
}

func TestTicketLinksResolveFromTheTicketsDir(t *testing.T) {
	cases := []struct {
		dir, pattern string
		leads        map[string]string
	}{
		{"work/tickets", `^SPD-\d+$`, map[string]string{
			"SPD-2.md":                    "#/ticket/SPD-2",
			"../tickets/SPD-2.md":         "#/ticket/SPD-2",
			"../../work/tickets/SPD-2.md": "#/ticket/SPD-2",
			"../../tickets/SPD-2.md":      "#/repo/tickets/SPD-2.md",
		}},
		{"./work/tickets/", `^SPD-\d+$`, map[string]string{"SPD-2.md": "#/ticket/SPD-2"}},
		{".", `^SPD-\d+$`, map[string]string{
			"SPD-2.md":         "#/ticket/SPD-2",
			"./SPD-2.md":       "#/ticket/SPD-2",
			"../SPD-2.md":      "missing ../SPD-2.md",
			"tickets/SPD-2.md": "#/repo/tickets/SPD-2.md",
		}},
		{"tickets", `^[A-Z]+-\d+$`, map[string]string{
			"WEB-5.md#plan": "#/ticket/WEB-5#plan",
			"SPD-2.md":      "#/ticket/SPD-2",
			"web-5.md":      "#/repo/tickets/web-5.md",
		}},
	}
	for _, c := range cases {
		cfg := spdConfig()
		cfg.TicketsDir, cfg.IDRegexp = c.dir, regexp.MustCompile(c.pattern)
		l := bodyLinks(cfg)
		for dest, want := range c.leads {
			if got := leads(l, dest); got != want {
				t.Errorf("tickets_dir %q: %q leads to %q, want %q", c.dir, dest, got, want)
			}
		}
	}
}

func TestRenderedLinksInABody(t *testing.T) {
	html, err := renderBody(spdConfig(), "See [SPD-28](SPD-28.md), [its decision](SPD-28.md#decision-plain-js),\n"+
		"[a review](../tickets/SPD-24.md#revisão), [below](#decision), [the design](../docs/design.md#ticket-files),\n"+
		"[the log](files/9b04e7c1aa52/build.log) and [a site](https://example.com/SPD-28.md).\n\n"+
		"[By reference][ref].\n\n[ref]: ./SPD-3.md\n\n"+
		"![the flow](../docs/flow.png) ![a shot](files/3f9a1c2b7d4e/shot.png) ![a logo](https://example.com/logo.png)\n\n"+
		"[a secret](../../../etc/passwd), ![outside](../../x.png) and [the docs](../docs/).\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<a href="#/ticket/SPD-28">SPD-28</a>`,
		`<a href="#/ticket/SPD-28#decision-plain-js">its decision</a>`,
		`<a href="#/ticket/SPD-24#revis%C3%A3o">a review</a>`,
		`<a href="#decision">below</a>`,
		`<a href="#/repo/docs/design.md#ticket-files" data-repo-file="docs/design.md">the design</a>`,
		`<a href="files/9b04e7c1aa52/build.log" data-file="files/9b04e7c1aa52/build.log">the log</a>`,
		`<a href="https://example.com/SPD-28.md">a site</a>`,
		`<a href="#/ticket/SPD-3">By reference</a>`,
		`<img src="" alt="the flow" data-repo-file="docs/flow.png">`,
		`<img src="" alt="a shot" data-file="files/3f9a1c2b7d4e/shot.png">`,
		`<img src="https://example.com/logo.png" alt="a logo">`,
		// Out of the repo, and a folder: marked with paths the page doesn't
		// ask for, and the links as written.
		`<a href="../../../etc/passwd" data-repo-file="../../etc/passwd">a secret</a>`,
		`<img src="" alt="outside" data-repo-file="../x.png">`,
		`<a href="../docs/" data-repo-file="docs/">the docs</a>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("lacks %s:\n%s", want, html)
		}
	}

	// A markdown file kept with a ticket isn't in the tickets dir, so its links
	// stay as they are.
	file, err := renderFile([]byte("[SPD-28](SPD-28.md)\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(file, `<a href="SPD-28.md">SPD-28</a>`) {
		t.Errorf("a file's link changed: %s", file)
	}
}

func TestTicketPageAndPreviewLinkToTickets(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML).Board("tickets_dir: work/tickets\n")
	r.TicketsDir = "work/tickets"
	body := "[SPD-2](SPD-2.md), [its decision](../tickets/SPD-2.md#decision), [gone](SPD-999.md),\n" +
		"[below](#decision) and [the plan](../../docs/plan.md#rollout).\n"
	tk := ticket("SPD-1", "todo", "1")
	tk.Body = body
	r.Ticket(tk).Ticket(ticket("SPD-2", "todo", "1"))
	_, ts := start(t, r.Dir, "2026-11-10")
	want := []string{
		`<a href="#/ticket/SPD-2">SPD-2</a>`,
		`<a href="#/ticket/SPD-2#decision">its decision</a>`,
		`<a href="#/ticket/SPD-999">gone</a>`,
		`<a href="#decision">below</a>`,
		`<a href="#/repo/docs/plan.md#rollout" data-repo-file="docs/plan.md">the plan</a>`,
	}

	res, data := get(t, ts.URL+"/api/tickets/SPD-1")
	var page ticketPageJSON
	if res.StatusCode != 200 || json.Unmarshal(data, &page) != nil {
		t.Fatalf("status %d: %s", res.StatusCode, data)
	}
	for _, w := range want {
		if !strings.Contains(page.BodyHTML, w) {
			t.Errorf("body_html lacks %s:\n%s", w, page.BodyHTML)
		}
	}
	if strings.TrimSpace(page.Body) != strings.TrimSpace(body) {
		t.Errorf("the markdown changed: %q", page.Body)
	}

	// The editor's preview, of a ticket's body or a new one's, resolves them
	// from the tickets dir too, where the ticket's file is or will be.
	req, _ := json.Marshal(map[string]any{"body": body})
	res, data = doBody(t, "POST", ts.URL+"/api/preview", strings.NewReader(string(req)))
	var prev struct {
		HTML string `json:"html"`
	}
	if res.StatusCode != 200 || json.Unmarshal(data, &prev) != nil {
		t.Fatalf("preview %d: %s", res.StatusCode, data)
	}
	for _, w := range want {
		if !strings.Contains(prev.HTML, w) {
			t.Errorf("preview lacks %s:\n%s", w, prev.HTML)
		}
	}

	// A markdown file attached in the editor, not saved yet, leaves them be.
	req, _ = json.Marshal(map[string]any{"body": body, "file": true})
	res, data = doBody(t, "POST", ts.URL+"/api/preview", strings.NewReader(string(req)))
	if res.StatusCode != 200 || json.Unmarshal(data, &prev) != nil {
		t.Fatalf("file preview %d: %s", res.StatusCode, data)
	}
	if !strings.Contains(prev.HTML, `<a href="SPD-2.md">SPD-2</a>`) {
		t.Errorf("a file's preview changed its link: %s", prev.HTML)
	}
}
