package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// notes is a markdown file kept with a ticket, with raw HTML, a link and an
// image on another host, and relative ones.
const notes = "# Notes\n\n<script>alert(1)</script>\n\n" +
	"[elsewhere](https://example.com/a) ![remote](https://example.com/a.png)\n\n" +
	"[next to it](other.md) ![diagram](diagram.png) ![kept](files/3f9a1c2b7d4e/x.png)\n"

// rendered gets the file at rel rendered, and its HTML when the answer is one.
func rendered(t *testing.T, url, rel string) (int, string) {
	t.Helper()
	res, body := get(t, url+"/api/files/"+rel+"/rendered")
	var ans struct {
		HTML string `json:"html"`
	}
	if res.StatusCode == 200 {
		if err := json.Unmarshal(body, &ans); err != nil {
			t.Fatalf("%s: %v: %s", rel, err, body)
		}
		return 200, ans.HTML
	}
	return res.StatusCode, string(body)
}

// checkRendered checks html is notes rendered as a markdown file kept with a
// ticket.
func checkRendered(t *testing.T, html string) {
	t.Helper()
	for _, want := range []string{
		"<h1>Notes</h1>",
		`<a href="https://example.com/a">elsewhere</a>`,
		`<img src="https://example.com/a.png" alt="remote">`,
		`<a href="other.md">next to it</a>`,
		`<img src="" alt="diagram">`,
		`<img src="" alt="kept">`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("lacks %s:\n%s", want, html)
		}
	}
	for _, not := range []string{"<script", "data-file"} {
		if strings.Contains(html, not) {
			t.Errorf("has %s:\n%s", not, html)
		}
	}
}

func TestRendersAMarkdownFileKeptWithATicket(t *testing.T) {
	md, long, upper := keptAt(notes, "notes.md"), keptAt(notes, "notes.markdown"), keptAt(notes, "NOTES.MD")
	binary := keptAt("\xff\xfe\x00binary", "notes.md")
	txt := keptAt("# not markdown\n", "notes.txt")
	_, url := filesRepo(t, map[string]string{
		md: notes, long: notes, upper: notes, binary: "\xff\xfe\x00binary", txt: "# not markdown\n",
	})

	for _, rel := range []string{md, long, upper} {
		code, html := rendered(t, url, rel)
		if code != 200 {
			t.Fatalf("%s: status %d: %s", rel, code, html)
		}
		checkRendered(t, html)
	}
	for name, c := range map[string]struct {
		rel  string
		code int
	}{
		"content that isn't UTF-8":     {binary, 415},
		"a name that isn't markdown's": {txt, 415},
		"a file that isn't there":      {keptAt("gone", "gone.md"), 404},
		"a path outside the pattern":   {"other/3f9a1c2b7d4e/notes.md", 404},
		"a ticket":                     {"SPD-1.md", 404},
		"a path that goes up":          {"files/3f9a1c2b7d4e/..%2F..%2FSPD-1.md", 404},
	} {
		if code, body := rendered(t, url, c.rel); code != c.code {
			t.Errorf("%s: status %d, want %d: %s", name, code, c.code, body)
		}
	}
	t.Run("the file still downloads", func(t *testing.T) {
		res, body := get(t, url+"/api/files/"+md)
		if res.StatusCode != 200 || string(body) != notes || res.Header.Get("Content-Disposition") == "" {
			t.Errorf("status %d, Content-Disposition %q: %q", res.StatusCode, res.Header.Get("Content-Disposition"), body)
		}
	})
	t.Run("too large to show", func(t *testing.T) {
		big := strings.Repeat("a", maxRendered+1)
		rel := keptAt(big, "big.md")
		_, url := filesRepo(t, map[string]string{rel: big})
		if code, _ := rendered(t, url, rel); code != 413 {
			t.Errorf("status %d", code)
		}
	})
	t.Run("only with the token", func(t *testing.T) {
		if res, _ := get(t, url+"/api/files/"+md+"/rendered", TokenHeader, "wrong"); res.StatusCode != 401 {
			t.Errorf("status %d", res.StatusCode)
		}
	})
}

// A file named "rendered" is a file like any other.
func TestAFileNamedRenderedDownloads(t *testing.T) {
	rel := keptAt("plain\n", "rendered")
	_, url := filesRepo(t, map[string]string{rel: "plain\n"})
	if res, body := get(t, url+"/api/files/"+rel); res.StatusCode != 200 || string(body) != "plain\n" {
		t.Errorf("status %d: %q", res.StatusCode, body)
	}
}

func TestPreviewRendersAFileNotSavedYet(t *testing.T) {
	_, url := filesRepo(t, nil)
	req, _ := json.Marshal(map[string]any{"body": notes, "file": true})
	res, body := doBody(t, "POST", url+"/api/preview", strings.NewReader(string(req)))
	var ans struct {
		HTML string `json:"html"`
	}
	if res.StatusCode != 200 || json.Unmarshal(body, &ans) != nil {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	checkRendered(t, ans.HTML)
}

func TestRendersAMarkdownFileTheCloneHasntPushed(t *testing.T) {
	e := setupMove(t, nil)
	rel := e.cloneFile(t, notes, "notes.md")
	code, html := rendered(t, e.ts.URL, rel)
	if code != 200 {
		t.Fatalf("status %d: %s", code, html)
	}
	checkRendered(t, html)

	// One whose content doesn't match its hash isn't served.
	changed := keptAt("mine\n", "changed.md")
	e.user.WriteFile("tickets/"+changed, "changed since\n")
	if code, body := rendered(t, e.ts.URL, changed); code != 404 {
		t.Errorf("status %d, want a 404: %s", code, body)
	}
}

// unfollowed gets url without following a redirect, and with no token, as a
// browser opening it on its own would.
func unfollowed(t *testing.T, url string) (*http.Response, []byte) {
	t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, body
}

func TestAFilesOwnAddressLeadsToItsPage(t *testing.T) {
	rel := keptAt(notes, "notes.md")
	_, url := filesRepo(t, map[string]string{rel: notes})
	res, body := unfollowed(t, url+"/"+rel)
	if res.StatusCode != 302 || res.Header.Get("Location") != "/#/file/"+rel {
		t.Errorf("status %d, Location %q: %s", res.StatusCode, res.Header.Get("Location"), body)
	}
	if strings.Contains(string(body), "Notes") {
		t.Errorf("the redirect sends the file: %s", body)
	}
	// A file that isn't there has a page too, which says so.
	gone := keptAt("gone", "gone.md")
	if res, _ := unfollowed(t, url+"/"+gone); res.StatusCode != 302 || res.Header.Get("Location") != "/#/file/"+gone {
		t.Errorf("a missing file: status %d, Location %q", res.StatusCode, res.Header.Get("Location"))
	}
	for _, p := range []string{"files/3f9a1c2b7d4e", "files/3f9a1c2b7d4e/a/b.md", "files/nothex000000/x.md", "files/3f9a1c2b7d4e/%2E%2E", "other/3f9a1c2b7d4e/x.md"} {
		if res, body := unfollowed(t, url+"/"+p); res.StatusCode != 404 {
			t.Errorf("%s: status %d, Location %q: %s", p, res.StatusCode, res.Header.Get("Location"), body)
		}
	}
}

// A markdown file's frontmatter is left out when it's rendered, as a ticket's
// is, wherever it's rendered: kept with a ticket, and in the editor's preview.
func TestAFilesFrontmatterIsntRendered(t *testing.T) {
	const fm = "---\nstatus: draft\ndate: 2026-03-02\n---\n"
	cases := map[string]struct {
		content string
		has     []string // what the HTML starts with, then what it contains
		lacks   []string
	}{
		"frontmatter":         {fm + notes, []string{"<h1>Notes</h1>"}, []string{"status: draft", "<hr"}},
		"CRLF line endings":   {strings.ReplaceAll(fm+"# Notes\n\nText.\n", "\n", "\r\n"), []string{"<h1>Notes</h1>", "<p>Text.</p>"}, []string{"status: draft", "<hr"}},
		"empty frontmatter":   {"---\n---\n# Notes\n", []string{"<h1>Notes</h1>"}, []string{"<hr"}},
		"only frontmatter":    {fm, []string{""}, []string{"status: draft", "<hr", "<h"}},
		"no closing line":     {"---\nstatus: draft\n\n# Notes\n", []string{"<hr", "status: draft", "<h1>Notes</h1>"}, nil},
		"no frontmatter":      {"# Notes\n\nstatus: draft\n", []string{"<h1>Notes</h1>", "<p>status: draft</p>"}, []string{"<hr"}},
		"a rule further down": {"# Notes\n\n---\nstatus: draft\n---\n", []string{"<h1>Notes</h1>", "<hr", "<h2>status: draft</h2>"}, nil},
	}
	check := func(t *testing.T, where, html string, has, lacks []string) {
		t.Helper()
		if !strings.HasPrefix(html, has[0]) {
			t.Errorf("%s: doesn't start with %q:\n%s", where, has[0], html)
		}
		for _, want := range has[1:] {
			if !strings.Contains(html, want) {
				t.Errorf("%s: lacks %s:\n%s", where, want, html)
			}
		}
		for _, not := range lacks {
			if strings.Contains(html, not) {
				t.Errorf("%s: has %s:\n%s", where, not, html)
			}
		}
	}

	files := map[string]string{}
	for _, c := range cases {
		files[keptAt(c.content, "notes.md")] = c.content
	}
	_, url := filesRepo(t, files)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			rel := keptAt(c.content, "notes.md")
			code, html := rendered(t, url, rel)
			if code != 200 {
				t.Fatalf("status %d: %s", code, html)
			}
			check(t, "kept with a ticket", html, c.has, c.lacks)
			if c.content == fm {
				if html != "" {
					t.Errorf("only frontmatter: %q, want it empty", html)
				}
			}

			req, _ := json.Marshal(map[string]any{"body": c.content, "file": true})
			res, body := doBody(t, "POST", url+"/api/preview", strings.NewReader(string(req)))
			var ans struct {
				HTML string `json:"html"`
			}
			if res.StatusCode != 200 || json.Unmarshal(body, &ans) != nil {
				t.Fatalf("preview: status %d: %s", res.StatusCode, body)
			}
			if ans.HTML != html {
				t.Errorf("the preview differs:\n%s\nfrom the file's:\n%s", ans.HTML, html)
			}
		})
	}

	t.Run("the file still downloads whole", func(t *testing.T) {
		rel := keptAt(fm+notes, "notes.md")
		if res, body := get(t, url+"/api/files/"+rel); res.StatusCode != 200 || string(body) != fm+notes {
			t.Errorf("status %d: %q", res.StatusCode, body)
		}
	})
	t.Run("a ticket body's preview is unchanged", func(t *testing.T) {
		req, _ := json.Marshal(map[string]any{"body": fm + "# Notes\n"})
		res, body := doBody(t, "POST", url+"/api/preview", strings.NewReader(string(req)))
		var ans struct {
			HTML string `json:"html"`
		}
		if res.StatusCode != 200 || json.Unmarshal(body, &ans) != nil {
			t.Fatalf("status %d: %s", res.StatusCode, body)
		}
		if !strings.Contains(ans.HTML, "<hr") || !strings.Contains(ans.HTML, `<h2 id="user-content-status-draftdate-2026-03-02">status: draft`) {
			t.Errorf("not rendered as before:\n%s", ans.HTML)
		}
	})
	t.Run("the limit counts the whole file", func(t *testing.T) {
		big := "---\n" + strings.Repeat("a", maxRendered) + "\n---\n# Notes\n"
		rel := keptAt(big, "big.md")
		_, url := filesRepo(t, map[string]string{rel: big})
		if code, _ := rendered(t, url, rel); code != 413 {
			t.Errorf("status %d", code)
		}
	})
}
