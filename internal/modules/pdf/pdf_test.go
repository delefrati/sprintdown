package pdf

import (
	"bytes"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sprintdown/internal/config"
	"sprintdown/internal/module"
	"sprintdown/internal/testrepo"
	"sprintdown/internal/tickets"
)

// reader is module.Reader over a test repo's files, and a module.Host whose
// edits fail the test: the module never writes.
type reader struct {
	t     *testing.T
	cfg   *config.Config
	board *tickets.Board
}

func load(t *testing.T, r *testrepo.Repo) reader {
	t.Helper()
	cfg, err := config.Load(nil, testrepo.RepoEnv(r.Dir))
	if err != nil {
		t.Fatal(err)
	}
	b, err := tickets.Load(cfg.Repo, cfg.TicketsDir, cfg.SprintsFile, cfg.IDRegexp)
	if err != nil {
		t.Fatal(err)
	}
	return reader{t, cfg, b}
}

func (r reader) Board() module.Board {
	return module.Board{Name: "shop", Statuses: r.cfg.Statuses, Sprints: r.board.Sprints, Tickets: r.board.Tickets}
}

func (r reader) Ticket(id string) (tickets.Ticket, bool) {
	for _, t := range r.board.Tickets {
		if t.ID == id {
			return t, true
		}
	}
	return tickets.Ticket{}, false
}

func (r reader) Edit(id, field string, from, to any) module.EditResult {
	r.t.Errorf("the pdf module edited %s", id)
	return module.EditResult{}
}

const sprints = "- number: 1\n  start: 2026-11-04\n  end: 2026-11-17\n  goal: Checkout works\n- number: 2\n  start: 2026-11-18\n  end: 2026-12-01\n"

// body has every kind of markdown a ticket's body has, in Latin, Greek and
// Japanese.
const body = "A paragraph with **bold**, *italic*, `code` and a [link](https://example.com).\n\n" +
	"## Cases\n\n" +
	"- **Greek:** Καλημέρα κόσμε\n" +
	"- **Japanese:** 日本語のテキスト\n" +
	"- [x] a task that's done\n\n" +
	"1. First\n2. Second\n\n" +
	"> Quoted text\n\n" +
	"```\nfunc main() {}\n```\n\n" +
	"| Name | Count |\n|---|---:|\n| apples | 12 |\n\n" +
	"<div>raw html</div>\n\n" +
	"**Done when:** the PDF is right.\n"

func shop(t *testing.T) *testrepo.Repo {
	r := testrepo.New(t).Sprints(sprints)
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "Fix the login", Status: "todo", Sprint: "1", Points: "3", Epic: "shop", Owner: "alice", DependsOn: []string{"SPD-2"}, Extra: []string{"rank: 2"}, Body: body})
	r.Ticket(testrepo.Ticket{ID: "SPD-2", Title: "Add a cart", Status: "done", Sprint: "1", Points: "2", Epic: "shop", Extra: []string{"rank: 1"}, Body: "The cart.\n"})
	r.Ticket(testrepo.Ticket{ID: "SPD-3", Title: "shop", Status: "todo", Sprint: "1", Extra: []string{"type: epic"}, Body: "The shop epic.\n"})
	r.Ticket(testrepo.Ticket{ID: "SPD-4", Title: "Later", Status: "todo", Sprint: "backlog", Epic: "shop", Body: "Not now.\n"})
	r.Ticket(testrepo.Ticket{ID: "SPD-5", Title: "Search", Status: "todo", Sprint: "1", Epic: "search", Body: "Find things.\n"})
	return r
}

// contains fails the test for each of want that isn't a line of text, or
// part of one.
func contains(t *testing.T, what, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s has no %q:\n%s", what, w, text)
		}
	}
}

// A ticket's PDF has its ID, title and fields, then its body laid out, with
// none of the markdown's markup, in Greek and Japanese as well as Latin.
func TestATicketsPDF(t *testing.T) {
	f, err := ticketsPDF(load(t, shop(t)), []string{"SPD-1"})
	if err != nil {
		t.Fatal(err)
	}
	if f.name != "SPD-1.pdf" {
		t.Errorf("name %q", f.name)
	}
	pages := pdfText(t, f.data)
	if len(pages) != 1 {
		t.Fatalf("%d pages:\n%s", len(pages), strings.Join(pages, "\n----\n"))
	}
	p := pages[0]
	contains(t, "the page", p,
		"SPD-1  Fix the login\n",
		"\nStatus todo    In Sprint 1    Points 3    Epic shop    Owner alice    Depends on SPD-2\n",
		"\nA paragraph with bold, italic, code and a link.\n",
		"\nCases\n",
		"Greek: Καλημέρα κόσμε\n",
		"Japanese: 日本語のテキスト\n",
		"[x] a task that's done\n",
		"1.First\n", "2.Second\n",
		"\nQuoted text\n",
		"\nfunc main() {}\n",
		"NameCount\n", "apples12\n",
		"\nDone when: the PDF is right.\n",
		"shop · SPD-1 Fix the login",
		"page 1",
	)
	for _, markup := range []string{"**", "## ", "```", "](", "|", "<div>", "raw html"} {
		if strings.Contains(p, markup) {
			t.Errorf("the page has the markup %q:\n%s", markup, p)
		}
	}
	if !bytes.Contains(f.data, []byte("/URI (https://example.com)")) {
		t.Error("the link isn't one a PDF reader opens")
	}
}

// The PDF embeds the fonts it uses, and only those: one with only Latin text
// has no Chinese or Japanese font, and stays small.
func TestThePDFEmbedsOnlyTheFontsItUses(t *testing.T) {
	r := load(t, shop(t))
	jp, err := ticketsPDF(r, []string{"SPD-1"})
	if err != nil {
		t.Fatal(err)
	}
	latin, err := ticketsPDF(r, []string{"SPD-2"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(jp.data, []byte("/FontName /"+fallback)) {
		t.Error("the Japanese ticket's PDF doesn't embed the fallback font")
	}
	for _, f := range []file{jp, latin} {
		if n, m := bytes.Count(f.data, []byte("/FontFile2 ")), bytes.Count(f.data, []byte("/Type /FontDescriptor")); n == 0 || n != m {
			t.Errorf("%s: %d fonts, %d embedded", f.name, m, n)
		}
	}
	if bytes.Contains(latin.data, []byte("/FontName /"+fallback)) || bytes.Contains(latin.data, []byte("/FontName /"+korean)) ||
		bytes.Contains(latin.data, []byte("/FontName /"+mono)) {
		t.Error("the Latin-only PDF embeds fonts it doesn't use")
	}
	if len(latin.data) > 60_000 || len(jp.data) > 150_000 {
		t.Errorf("sizes %d and %d: the fonts aren't subset", len(latin.data), len(jp.data))
	}
}

// Korean comes out right, next to Japanese and Latin on one line, each in its
// own font, and a long Korean paragraph breaks between its words, at spaces.
func TestKorean(t *testing.T) {
	words := strings.TrimSpace(strings.Repeat("한국어 문장은 띄어쓰기로 단어를 나눕니다 ", 20))
	r := testrepo.New(t).Sprints(sprints)
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "로그인 고치기", Status: "todo", Sprint: "1",
		Body: "한국어와 日本語 and English\n\n" + words + "\n"})
	f, err := ticketsPDF(load(t, r), []string{"SPD-1"})
	if err != nil {
		t.Fatal(err)
	}
	page := pdfText(t, f.data)[0]
	contains(t, "the page", page, "SPD-1  로그인 고치기\n", "\n한국어와 日本語 and English\n")
	for _, fc := range []face{regular, bold, korean, fallback} {
		if !bytes.Contains(f.data, []byte("/FontName /"+fc+"\n")) {
			t.Errorf("the PDF doesn't embed %s", fc)
		}
	}
	var lines []string
	for _, l := range strings.Split(page, "\n") {
		if strings.HasPrefix(l, "한국어 ") || strings.HasPrefix(l, "문장은") || strings.HasPrefix(l, "띄어쓰기로") ||
			strings.HasPrefix(l, "단어를") || strings.HasPrefix(l, "나눕니다") {
			lines = append(lines, l)
		}
	}
	if len(lines) < 3 || strings.Join(lines, " ") != words {
		t.Errorf("the paragraph doesn't break at spaces, in %d lines:\n%s", len(lines), strings.Join(lines, "\n"))
	}
}

// The fallback fonts are loaded only for a PDF with a character only they
// have, and once: the Korean one for Korean, the other for Japanese.
func TestFallbackFontsLoadOnlyWhenNeeded(t *testing.T) {
	loads := map[face]int{}
	for _, fc := range fallbacks {
		was := files[fc]
		files[fc] = &fontFile{may: was.may, load: func() ([]byte, error) {
			loads[fc]++
			return was.load()
		}}
		t.Cleanup(func() { files[fc] = was })
	}
	pdfOf := func(body string) []byte {
		t.Helper()
		r := testrepo.New(t).Sprints(sprints)
		r.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "A", Status: "todo", Sprint: "1", Body: body})
		f, err := ticketsPDF(load(t, r), []string{"SPD-1"})
		if err != nil {
			t.Fatal(err)
		}
		return f.data
	}
	pdfOf("Latin, Ελληνικά and кириллица.\n")
	if loads[korean]+loads[fallback] != 0 {
		t.Errorf("a PDF the Go fonts cover loaded %v", loads)
	}
	pdfOf("日本語\n")
	if loads[korean] != 0 || loads[fallback] != 1 {
		t.Errorf("a Japanese PDF loaded %v", loads)
	}
	data := pdfOf("한국어\n")
	pdfOf("한국어\n")
	if loads[korean] != 1 || loads[fallback] != 1 {
		t.Errorf("two Korean PDFs loaded %v", loads)
	}
	if bytes.Contains(data, []byte("/FontName /"+fallback)) {
		t.Error("the Korean PDF embeds the Japanese font")
	}
}

// Long text breaks into lines that fit, at spaces, between Chinese or
// Japanese characters, and inside a word or a line of code too long for one.
func TestLongTextBreaks(t *testing.T) {
	words := strings.Repeat("checkout ", 120)
	japanese := strings.Repeat("日本語の文章", 40)
	long := strings.Repeat("x", 200)
	code := strings.Repeat("y", 200)
	r := testrepo.New(t).Sprints(sprints)
	r.Ticket(testrepo.Ticket{ID: "SPD-1", Title: "Long", Status: "todo", Sprint: "1",
		Body: words + "\n\n" + japanese + "\n\n" + long + "\n\n```\n" + code + "\n```\n"})
	f, err := ticketsPDF(load(t, r), []string{"SPD-1"})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(pdfText(t, f.data)[0], "\n")
	// The lines made only of chars, joined with sep.
	joined := func(chars, sep string) (string, int) {
		var parts []string
		for _, l := range lines {
			if strings.Trim(l, chars) == "" {
				parts = append(parts, l)
			}
		}
		return strings.Join(parts, sep), len(parts)
	}
	if s, n := joined("checkout ", " "); n < 3 || s != strings.TrimSpace(words) {
		t.Errorf("the words: %d lines, %q", n, s)
	}
	if s, n := joined("日本語の文章", ""); n < 3 || s != japanese {
		t.Errorf("the Japanese: %d lines, %q", n, s)
	}
	if s, n := joined("x", ""); n < 2 || s != long {
		t.Errorf("the long word: %d lines, %q", n, s)
	}
	if s, n := joined("y", ""); n < 2 || s != code {
		t.Errorf("the code: %d lines, %q", n, s)
	}
}

// A sprint's PDF lists its tickets on its first page, then has each on a page
// of its own, in the board's order. Epic tickets and other sprints' tickets
// aren't in it.
func TestASprintsPDF(t *testing.T) {
	f, err := sprintPDF(load(t, shop(t)), "1")
	if err != nil {
		t.Fatal(err)
	}
	if f.name != "sprint-1.pdf" {
		t.Errorf("name %q", f.name)
	}
	pages := pdfText(t, f.data)
	if len(pages) != 4 {
		t.Fatalf("%d pages, want the cover and 3 tickets:\n%s", len(pages), strings.Join(pages, "\n----\n"))
	}
	contains(t, "the cover", pages[0], "Sprint 1\n", "2026-11-04 to 2026-11-17\n", "Checkout works\n", "3 tickets, 5 points\n",
		"SPD-2  Add a cart  done, 2 pt\nSPD-1  Fix the login  todo, 3 pt\nSPD-5  Search  todo\n")
	for i, id := range []string{"SPD-2", "SPD-1", "SPD-5"} {
		if !strings.HasPrefix(pages[i+1], id+"  ") {
			t.Errorf("page %d doesn't start with %s:\n%s", i+2, id, pages[i+1])
		}
	}
	all := strings.Join(pages, "\n")
	for _, not := range []string{"SPD-3", "SPD-4"} {
		if strings.Contains(all, not) {
			t.Errorf("%s is in the sprint's PDF", not)
		}
	}
	if _, err := sprintPDF(load(t, shop(t)), "2"); err != nil {
		t.Errorf("a sprint with no tickets: %v", err)
	}
	for _, n := range []string{"7", "x", ""} {
		if _, err := sprintPDF(load(t, shop(t)), n); err == nil || !strings.HasPrefix(err.Error(), "no sprint") {
			t.Errorf("sprint %q: %v", n, err)
		}
	}
}

// An epic's PDF has the epic ticket first, then the tickets with its label,
// in any sprint.
func TestAnEpicsPDF(t *testing.T) {
	r := load(t, shop(t))
	f, err := epicPDF(r, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if f.name != "epic-shop.pdf" {
		t.Errorf("name %q", f.name)
	}
	pages := pdfText(t, f.data)
	if len(pages) != 5 {
		t.Fatalf("%d pages:\n%s", len(pages), strings.Join(pages, "\n----\n"))
	}
	contains(t, "the cover", pages[0], "Epic shop\n", "4 tickets, 5 points\n")
	for i, id := range []string{"SPD-3", "SPD-2", "SPD-1", "SPD-4"} {
		if !strings.HasPrefix(pages[i+1], id+"  ") {
			t.Errorf("page %d doesn't start with %s:\n%s", i+2, id, pages[i+1])
		}
	}
	contains(t, "the epic ticket", pages[1], "Type epic    Status todo")
	if _, err := epicPDF(r, "nothing"); err == nil || err.Error() != "no epic nothing" {
		t.Errorf("an unknown epic: %v", err)
	}
	if got := fileName("Über / épico"); got != "ber-pico" {
		t.Errorf("fileName: %q", got)
	}
}

// The routes answer a PDF to download, or 404 with the error for what the
// board doesn't have.
func TestTheRoutes(t *testing.T) {
	mux := http.NewServeMux()
	routes(load(t, shop(t)), mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()
	for _, c := range []struct {
		path, name string
		code       int
		err        string
	}{
		{"/ticket/SPD-1", "SPD-1.pdf", 200, ""},
		{"/sprint/1", "sprint-1.pdf", 200, ""},
		{"/epic/shop", "epic-shop.pdf", 200, ""},
		{"/ticket/SPD-99", "", 404, "no ticket SPD-99"},
		{"/sprint/9", "", 404, "no sprint 9"},
		{"/epic/none", "", 404, "no epic none"},
	} {
		res, err := http.Get(ts.URL + c.path)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != c.code {
			t.Errorf("%s: status %d, %s", c.path, res.StatusCode, data)
			continue
		}
		if c.code != 200 {
			var e struct{ Error string }
			if json.Unmarshal(data, &e); e.Error != c.err {
				t.Errorf("%s: %s", c.path, data)
			}
			continue
		}
		if ct := res.Header.Get("Content-Type"); ct != "application/pdf" {
			t.Errorf("%s: Content-Type %q", c.path, ct)
		}
		if cd := res.Header.Get("Content-Disposition"); cd != "attachment; filename="+c.name {
			t.Errorf("%s: Content-Disposition %q", c.path, cd)
		}
		pdfText(t, data)
	}
}

// runCommand runs "sprintdown pdf" with args over r.
func runCommand(r module.Reader, args ...string) (code int, stdout, stderr string) {
	fs := flag.NewFlagSet("pdf", flag.ContinueOnError)
	run := command(fs)
	if err := fs.Parse(args); err != nil {
		return 2, "", err.Error()
	}
	var out, errOut bytes.Buffer
	code = run(r, fs.Args(), &out, &errOut)
	return code, out.String(), errOut.String()
}

// The command writes the PDF to a file named after what's in it, to the file
// -o names, or to stdout.
func TestTheCommand(t *testing.T) {
	r := load(t, shop(t))
	dir := t.TempDir()
	t.Chdir(dir)

	if code, out, errOut := runCommand(r, "SPD-1", "SPD-2"); code != 0 || out != "wrote SPD-1-and-1-more.pdf\n" || errOut != "" {
		t.Errorf("tickets: exit %d, %q, %q", code, out, errOut)
	}
	data, err := os.ReadFile(filepath.Join(dir, "SPD-1-and-1-more.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if pages := pdfText(t, data); len(pages) != 2 || !strings.HasPrefix(pages[1], "SPD-2  Add a cart") {
		t.Errorf("two tickets: %q", pages)
	}

	if code, out, _ := runCommand(r, "--sprint", "1"); code != 0 || out != "wrote sprint-1.pdf\n" {
		t.Errorf("--sprint: exit %d, %q", code, out)
	}
	path := filepath.Join(dir, "sub", "e.pdf")
	_ = os.Mkdir(filepath.Dir(path), 0o755)
	if code, out, _ := runCommand(r, "--epic", "shop", "-o", path); code != 0 || out != "wrote "+path+"\n" {
		t.Errorf("--epic -o: exit %d, %q", code, out)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
	code, out, _ := runCommand(r, "-o", "-", "SPD-2")
	if code != 0 {
		t.Errorf("-o -: exit %d", code)
	}
	if pages := pdfText(t, []byte(out)); !strings.HasPrefix(pages[0], "SPD-2  Add a cart") {
		t.Errorf("-o -: %q", pages)
	}

	for _, c := range []struct {
		args []string
		code int
		err  string
	}{
		{nil, 2, "name tickets, or one --sprint or --epic"},
		{[]string{"--sprint", "1", "SPD-1"}, 2, "name tickets, or one --sprint or --epic"},
		{[]string{"--sprint", "1", "--epic", "shop"}, 2, "name tickets, or one --sprint or --epic"},
		{[]string{"SPD-1", "SPD-99"}, 1, "pdf: no ticket SPD-99"},
		{[]string{"--sprint", "8"}, 1, "pdf: no sprint 8"},
		{[]string{"-o", filepath.Join(dir, "missing", "x.pdf"), "SPD-1"}, 1, "no such file or directory"},
	} {
		code, out, errOut := runCommand(r, c.args...)
		if code != c.code || out != "" || !strings.Contains(errOut, c.err) {
			t.Errorf("%q: exit %d, stdout %q, stderr %q", c.args, code, out, errOut)
		}
	}
}
