package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// pngData is the start of a PNG file: enough for its first bytes to say so.
const pngData = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"

// keptAt is where a file with content and name is kept with a ticket, relative
// to the tickets dir: files/<first 12 hex of its SHA-256>/<name>.
func keptAt(content, name string) string {
	sum := sha256.Sum256([]byte(content))
	return "files/" + hex.EncodeToString(sum[:])[:12] + "/" + name
}

// filesRepo is a repo with SPD-1, and files kept with it.
func filesRepo(t *testing.T, files map[string]string) (*testrepo.Repo, string) {
	t.Helper()
	r := testrepo.New(t).Sprints(sprintsYAML)
	r.Ticket(ticket("SPD-1", "todo", "1"))
	for rel, content := range files {
		r.WriteFile("tickets/"+rel, content)
	}
	_, ts := start(t, r.Dir, "2026-11-10")
	return r, ts.URL
}

func TestServesAFileKeptWithATicket(t *testing.T) {
	shot := keptAt(pngData, "empty-column.png")
	log := keptAt("line 1\n", "build.log")
	fakePNG := keptAt("not a png", "fake.png")
	svg := keptAt("<svg/>", "logo.svg")
	_, url := filesRepo(t, map[string]string{
		shot: pngData, log: "line 1\n", fakePNG: "not a png", svg: "<svg/>",
	})

	t.Run("a shown image", func(t *testing.T) {
		res, body := get(t, url+"/api/files/"+shot)
		if res.StatusCode != 200 || string(body) != pngData {
			t.Fatalf("status %d: %q", res.StatusCode, body)
		}
		if got := res.Header.Get("Content-Type"); got != "image/png" {
			t.Errorf("Content-Type %q", got)
		}
		if got := res.Header.Get("Content-Disposition"); got != "" {
			t.Errorf("Content-Disposition %q, want none", got)
		}
		if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("X-Content-Type-Options %q", got)
		}
	})
	for name, rel := range map[string]string{
		"any other file":                     log,
		"an image whose first bytes say not": fakePNG,
		"an SVG, since it can carry script":  svg,
	} {
		t.Run(name+" downloads", func(t *testing.T) {
			res, body := get(t, url+"/api/files/"+rel)
			if res.StatusCode != 200 {
				t.Fatalf("status %d: %s", res.StatusCode, body)
			}
			if got := res.Header.Get("Content-Type"); got != "application/octet-stream" {
				t.Errorf("Content-Type %q", got)
			}
			want := `attachment; filename="` + filepath.Base(rel) + `"`
			if got := res.Header.Get("Content-Disposition"); got != want {
				t.Errorf("Content-Disposition %q, want %q", got, want)
			}
			if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options %q", got)
			}
		})
	}
	t.Run("HEAD says it's there", func(t *testing.T) {
		if res, _ := do(t, "HEAD", url+"/api/files/"+log); res.StatusCode != 200 {
			t.Errorf("status %d", res.StatusCode)
		}
	})
	t.Run("only with the token", func(t *testing.T) {
		if res, _ := get(t, url+"/api/files/"+shot, TokenHeader, "wrong"); res.StatusCode != 401 {
			t.Errorf("status %d", res.StatusCode)
		}
	})
}

func TestServesOnlyFilesKeptWithATicket(t *testing.T) {
	hash := "3f9a1c2b7d4e"
	r, url := filesRepo(t, map[string]string{
		"files/" + hash + "/ok.log":                      "ok\n",
		"other/" + hash + "/ok.log":                      "other folder\n",
		"files/" + hash + "/sub/x":                       "too deep\n",
		"files/3F9A1C2B7D4E/ok.log":                      "upper case hash\n",
		"files/3f9a1c2b7d4/ok.log":                       "short hash\n",
		"files/" + hash + "/a b.log":                     "space\n",
		"files/" + hash + "/" + strings.Repeat("a", 101): "long name\n",
		"files/" + hash + "/dir/.keep":                   "",
	})
	r.WriteFile("secret.txt", "outside the tickets dir\n")
	if err := os.Symlink(filepath.Join(r.Dir, "secret.txt"), filepath.Join(r.Dir, "tickets/files", hash, "link.log")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(r.Dir), filepath.Join(r.Dir, "tickets/files/0123456789ab")); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{
		"files%2F..%2F..%2Fsecret.txt",
		"files/" + hash + "%2F..%2F..%2F..%2Fsecret.txt",
		"files/" + hash + "/..",
		"files/" + hash + "/%2E%2E",
		"other/" + hash + "/ok.log",
		"SPD-1.md",
		"sprints.yml",
		"files/" + hash + "/sub/x",
		"files/3F9A1C2B7D4E/ok.log",
		"files/3f9a1c2b7d4/ok.log",
		"files/" + hash + "/a%20b.log",
		"files/" + hash + "/" + strings.Repeat("a", 101),
		"files/" + hash + "/dir",
		"files/" + hash + "/link.log",
		"files/0123456789ab/secret.txt",
		"files/" + hash + "/missing.log",
	} {
		res, body := get(t, url+"/api/files/"+p)
		if res.StatusCode != 404 {
			// The mux sends a path with .. in it elsewhere; where it sends it
			// must be a 404 too.
			if loc := res.Header.Get("Location"); res.StatusCode == 301 && loc != "" {
				res, body = get(t, url+loc)
			}
		}
		if res.StatusCode != 404 {
			t.Errorf("%s: status %d: %q", p, res.StatusCode, body)
		}
	}
	if res, body := get(t, url+"/api/files/files/"+hash+"/ok.log"); res.StatusCode != 200 {
		t.Errorf("the file that's fine: status %d: %s", res.StatusCode, body)
	}
}

func TestBodyMarksLinksToFilesKeptWithATicket(t *testing.T) {
	shot, log := keptAt(pngData, "empty-column.png"), keptAt("line 1\n", "build.log")
	r := testrepo.New(t).Sprints(sprintsYAML)
	tk := ticket("SPD-1", "todo", "1")
	tk.Body = "![the empty column](" + shot + ")\n\n[build.log](./" + log + ")\n\n" +
		"![diagram](../docs/diagram.png) [elsewhere](https://example.com/a.png) [other](other/3f9a1c2b7d4e/x.log)\n"
	r.Ticket(tk)
	_, ts := start(t, r.Dir, "2026-11-10")

	res, body := get(t, ts.URL+"/api/tickets/SPD-1")
	if res.StatusCode != 200 {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	var page ticketPageJSON
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<img src="" alt="the empty column" data-file="` + shot + `">`,
		`<a href="./` + log + `" data-file="` + log + `">build.log</a>`,
		// Files elsewhere in the repo are marked as such, not as a ticket's.
		`<img src="" alt="diagram" data-repo-file="docs/diagram.png">`,
		`<a href="https://example.com/a.png">elsewhere</a>`,
		`<a href="#/repo/tickets/other/3f9a1c2b7d4e/x.log" data-repo-file="tickets/other/3f9a1c2b7d4e/x.log">other</a>`,
	} {
		if !strings.Contains(page.BodyHTML, want) {
			t.Errorf("body_html lacks %s:\n%s", want, page.BodyHTML)
		}
	}

	// The editor's preview renders it the same way.
	res, body = doBody(t, "POST", ts.URL+"/api/preview", strings.NewReader(`{"body":"![shot](`+shot+`)"}`))
	if res.StatusCode != 200 || !strings.Contains(string(body), `data-file=\"`+shot+`\"`) {
		t.Errorf("preview: status %d: %s", res.StatusCode, body)
	}
}

func TestCSPLetsThePageShowFetchedImages(t *testing.T) {
	_, url := filesRepo(t, nil)
	res, _ := get(t, url+"/api/board")
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "img-src * data: blob:;") {
		t.Errorf("CSP %q", csp)
	}
}

// Sync pushes a commit the user made that adds a file kept with a ticket, and
// the board then serves it.
func TestSyncPushesAFileKeptWithATicket(t *testing.T) {
	e := setupMove(t, nil)
	rel := keptAt("line 1\n", "build.log")
	e.user.WriteFile("tickets/"+rel, "line 1\n")
	tk := ticket("SPD-1", "todo", "1")
	tk.Body = "[build.log](" + rel + ")\n"
	e.user.Ticket(tk)
	e.user.Git("add", "tickets")
	e.user.Git("commit", "-qm", "SPD-1: attach build.log")
	head := e.user.Git("rev-parse", "HEAD")

	if l := board(t, e.ts).Local; l == nil || l.SyncCommit != head || l.SyncBlocked != "" {
		t.Fatalf("local %+v, want a sync of the clone's HEAD", l)
	}
	if code, res := e.syncClone(t, head); code != 200 || !res.Pushed {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.remote(t, "tickets/"+rel); got != "line 1" {
		t.Errorf("the remote's %s: %q", rel, got)
	}
	e.wantLevel(t)
	res, body := get(t, e.ts.URL+"/api/files/"+rel)
	if res.StatusCode != 200 || string(body) != "line 1\n" {
		t.Errorf("status %d: %q", res.StatusCode, body)
	}
}

func TestTheTicketListsItsAttachments(t *testing.T) {
	shot, log := keptAt(pngData, "empty-column.png"), keptAt("line 1\n", "build.log")
	fake, gone := keptAt("not a png", "fake.png"), keptAt("gone", "gone.txt")
	r := testrepo.New(t).Sprints(sprintsYAML)
	tk := ticket("SPD-1", "todo", "1")
	// The log first, then the screenshot, the log again, and a file that isn't
	// there, among links elsewhere that aren't attachments.
	tk.Body = "See [the log](./" + log + ").\n\n![the empty column](" + shot + ")\n\n" +
		"[again](" + log + ") ![fake](" + fake + ") [gone](" + gone + ")\n\n" +
		"![diagram](../docs/diagram.png) [elsewhere](https://example.com/a.png) [other](other/3f9a1c2b7d4e/x.log)\n"
	r.Ticket(tk)
	r.WriteFile("tickets/"+shot, pngData)
	r.WriteFile("tickets/"+log, "line 1\n")
	r.WriteFile("tickets/"+fake, "not a png")
	r.Ticket(ticket("SPD-2", "todo", "1"))
	_, ts := start(t, r.Dir, "2026-11-10")

	page := func(id string) ticketPageJSON {
		t.Helper()
		res, body := get(t, ts.URL+"/api/tickets/"+id)
		var p ticketPageJSON
		if err := json.Unmarshal(body, &p); err != nil || res.StatusCode != 200 {
			t.Fatalf("%s: status %d, %v: %s", id, res.StatusCode, err, body)
		}
		return p
	}
	want := []attachmentJSON{
		{Path: log, Name: "build.log", Size: 7},
		{Path: shot, Name: "empty-column.png", Size: int64(len(pngData)), Image: true},
		{Path: fake, Name: "fake.png", Size: 9},
		{Path: gone, Name: "gone.txt", Missing: true},
	}
	got := page("SPD-1").Attachments
	if len(got) != len(want) {
		t.Fatalf("attachments %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("attachment %d: %+v, want %+v", i, got[i], want[i])
		}
	}

	// None is an empty list, not null.
	res, body := get(t, ts.URL+"/api/tickets/SPD-2")
	if res.StatusCode != 200 || !strings.Contains(string(body), `"attachments":[]`) {
		t.Errorf("no attachments: status %d: %s", res.StatusCode, body)
	}
}
