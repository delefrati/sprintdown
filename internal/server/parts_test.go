package server

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"

	"github.com/yuin/goldmark/ast"
	gmtext "github.com/yuin/goldmark/text"
)

// partIDs are the ids of the parts in body rendered, in order, with no prefix.
func partIDs(t *testing.T, body string) []string {
	t.Helper()
	html, err := renderBody(spdConfig(), body)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range regexp.MustCompile(` id="([^"]*)"`).FindAllStringSubmatch(html, -1) {
		if !strings.HasPrefix(m[1], partPrefix) {
			t.Errorf("id %q lacks the prefix %q", m[1], partPrefix)
		}
		got = append(got, strings.TrimPrefix(m[1], partPrefix))
	}
	return got
}

func TestHeadingsAndBoldOnlyParagraphsGetIDs(t *testing.T) {
	body := "# Plan\n\nSome text.\n\n## Decision\n\n**Ana Lee, 2026-05-29**\n\nI agree.\n\n" +
		"Setext heading\n---\n\n> ### Quoted\n>\n> **Bo, 2026-06-01**\n\n- item\n\n  #### In a list\n"
	want := []string{"plan", "decision", "ana-lee-2026-05-29", "setext-heading", "quoted", "bo-2026-06-01", "in-a-list"}
	if got := partIDs(t, body); !slices.Equal(got, want) {
		t.Errorf("ids %q, want %q", got, want)
	}
	html, _ := renderBody(spdConfig(), body)
	for _, want := range []string{
		`<h1 id="user-content-plan">Plan</h1>`,
		`<p id="user-content-ana-lee-2026-05-29"><strong>Ana Lee, 2026-05-29</strong></p>`,
		"<p>Some text.</p>",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("lacks %s:\n%s", want, html)
		}
	}
}

func TestBoldTextInASentenceGetsNoID(t *testing.T) {
	for _, body := range []string{
		"**Done when:** the tests pass.",
		"It's **bold** here.",
		"**Ana Lee**, 2026-05-29",
		"**Ana Lee**\nI agree.",
		"*Ana Lee, in italics*",
		"**One** **Two**",
		"- **A bullet in bold**",
		"- **A bullet in a loose list**\n\n- **Another**",
		"1. **A numbered one**\n\n2. **And its next**",
		"Plain text.",
		"| **a** |\n|---|\n| **b** |",
	} {
		if got := partIDs(t, body); len(got) != 0 {
			t.Errorf("%q: ids %q, want none", body, got)
		}
	}
}

func TestPartNamesAreMadeAsGitHubMakesThem(t *testing.T) {
	for _, c := range []struct{ body, want string }{
		{"## Decision: plain JS", "decision-plain-js"},
		{"## Revisão do código, ç e ñ", "revisão-do-código-ç-e-ñ"},
		{"## Ünïcödé ÀÉ", "ünïcödé-àé"},
		{"## What's new? (v2.0)", "whats-new-v20"},
		{"## snake_case and kebab-case", "snake_case-and-kebab-case"},
		{"## Two  spaces", "two--spaces"},
		{"##  Trimmed  ", "trimmed"},
		{"## `go test ./...` passes", "go-test--passes"},
		{"## Tom &amp; Jerry &eacute;t&#233;", "tom--jerry-été"},
		// An escaped & shows as is, so what follows it isn't an entity.
		{`## Tom \&amp; Jerry`, "tom-amp-jerry"},
		{"## &amp;#233;t&amp;#233;", "233t233"},
		{`## \*Not\* emphasis`, "not-emphasis"},
		{"## [A link](https://example.com) and *emphasis*", "a-link-and-emphasis"},
		{"## ![logo](x.png) Logo", "-logo"},
		{"## Rocket 🚀 launch", "rocket--launch"},
		{"## Price: 5€ — or ½", "price-5--or-"},
		{"## 日本語の見出し", "日本語の見出し"},
		{"## See https://example.com/a", "see-httpsexamplecoma"},
		{"## <b>Raw</b> HTML", "raw-html"},
		{"**Ana Lee, 2026-05-29**", "ana-lee-2026-05-29"},
		{"**Bo `code` _it_**", "bo-code-it"},
		// A line break inside a bold line shows as a space, and its name has
		// one. In a heading, GitHub leaves it out of the name.
		{"**Ana\nLee, 2026-05-29**", "ana-lee-2026-05-29"},
		{"**Ana  \nLee**", "ana-lee"},
		{"**Ana\\\nLee**", "ana-lee"},
		{"Two\nlines\n---", "twolines"},
		{"Two  \nlines\n---", "twolines"},
	} {
		if got := partIDs(t, c.body); !slices.Equal(got, []string{c.want}) {
			t.Errorf("%q: ids %q, want %q", c.body, got, c.want)
		}
	}
}

func TestARepeatedNameIsNumbered(t *testing.T) {
	// The headings are numbered among themselves, as GitHub numbers them, and
	// the bold line after them: notes, notes-1, notes-1-1, notes-2, then notes-3.
	body := "## Notes\n\n## Notes\n\n**Notes**\n\n## Notes-1\n\n## Notes\n\n" +
		"**Ana, 2026-05-29**\n\nOne.\n\n**Ana, 2026-05-29**\n\nTwo.\n"
	want := []string{"notes", "notes-1", "notes-3", "notes-1-1", "notes-2", "ana-2026-05-29", "ana-2026-05-29-1"}
	if got := partIDs(t, body); !slices.Equal(got, want) {
		t.Errorf("ids %q, want %q", got, want)
	}
}

func TestABoldLineDoesntTakeAHeadingsName(t *testing.T) {
	// GitHub gives the bold line no link, so SPD-24.md#decision is the heading.
	html, err := renderBody(spdConfig(), "**Decision**\n\n## Decision\n\n**Decision**\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<p id="user-content-decision-1"><strong>Decision</strong></p>`,
		`<h2 id="user-content-decision">Decision</h2>`,
		`<p id="user-content-decision-2"><strong>Decision</strong></p>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("lacks %s:\n%s", want, html)
		}
	}
}

func TestAPartWithNoNameGetsNoID(t *testing.T) {
	for _, body := range []string{"## ?!", "**...**", "## ![only an image](x.png)", "##"} {
		if got := partIDs(t, body); len(got) != 0 {
			t.Errorf("%q: ids %q, want none", body, got)
		}
	}
}

func TestRawHTMLCantSetAnID(t *testing.T) {
	html, err := renderBody(spdConfig(), "<h2 id=\"app\">App</h2>\n\n## main\n\n<a id=\"main\">x</a>\n")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, `id="app"`) || strings.Contains(html, `id="main"`) {
		t.Errorf("an id without the prefix:\n%s", html)
	}
	if !strings.Contains(html, `<h2 id="user-content-main">main</h2>`) {
		t.Errorf("lacks the heading's id:\n%s", html)
	}
}

func TestAMarkdownFileKeptWithATicketHasNoPartIDs(t *testing.T) {
	html, err := renderFile([]byte("# Notes\n\n**Ana, 2026-05-29**\n"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, " id=") {
		t.Errorf("has ids:\n%s", html)
	}
}

func TestPlainTextSkipsImagesAndRawHTML(t *testing.T) {
	src := []byte("# a ![alt](x.png) <i>b</i> `c` d")
	h := markdown.Parser().Parse(gmtext.NewReader(src)).FirstChild().(*ast.Heading)
	var b bytes.Buffer
	plainText(h, src, &b)
	if got, want := b.String(), "a  b c d"; got != want {
		t.Errorf("text %q, want %q", got, want)
	}
}

func TestTicketPageHasPartIDs(t *testing.T) {
	r := testrepo.New(t).Sprints(sprintsYAML)
	tk := ticket("SPD-1", "todo", "1")
	tk.Body = "## Decision: plain JS\n\n**Ana Lee, 2026-05-29**\n\nI agree, **mostly**.\n"
	r.Ticket(tk)
	_, ts := start(t, r.Dir, "2026-11-10")

	res, body := get(t, ts.URL+"/api/tickets/SPD-1")
	if res.StatusCode != 200 {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	var got ticketPageJSON
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<h2 id="user-content-decision-plain-js">Decision: plain JS</h2>`,
		`<p id="user-content-ana-lee-2026-05-29"><strong>Ana Lee, 2026-05-29</strong></p>`,
		"<p>I agree, <strong>mostly</strong>.</p>",
	} {
		if !strings.Contains(got.BodyHTML, want) {
			t.Errorf("body_html lacks %s:\n%s", want, got.BodyHTML)
		}
	}

	// The body's editor previews it as the page shows it.
	req, _ := json.Marshal(map[string]any{"body": "## Decision"})
	res, prev := doBody(t, "POST", ts.URL+"/api/preview", strings.NewReader(string(req)))
	var ans struct {
		HTML string `json:"html"`
	}
	if res.StatusCode != 200 || json.Unmarshal(prev, &ans) != nil {
		t.Fatalf("preview %d: %s", res.StatusCode, prev)
	}
	if !strings.Contains(ans.HTML, `<h2 id="user-content-decision">Decision</h2>`) {
		t.Errorf("preview lacks the heading's id: %s", ans.HTML)
	}
}
