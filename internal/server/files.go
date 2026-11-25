package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	gmtext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Files kept with a ticket are in <tickets_dir>/files/<hash>/<name>: the first 12
// hex characters of the content's SHA-256, then the file's own name. A body
// links to one relative to the ticket file, as files/<hash>/<name>.
const filesDir = "files"

// filePattern is the only path, relative to the tickets dir, that GET
// /api/files/ serves and that a body's link is marked as a ticket's file for.
var filePattern = regexp.MustCompile(`^files/[0-9a-f]{12}/[A-Za-z0-9._-]{1,100}$`)

// ticketFile returns the path, relative to the tickets dir, of the file a
// body's link points to, or "" when it isn't a ticket's file. A leading ./ is
// allowed. A name that's only dots is a folder, not a file.
func ticketFile(dest string) string {
	p := strings.TrimPrefix(dest, "./")
	if !filePattern.MatchString(p) || strings.Trim(path.Base(p), ".") == "" {
		return ""
	}
	return p
}

// shownImage is the image type of a file the page shows in a body, or "" for any
// other file, which is downloaded. Both its extension and its first bytes must
// say so. SVG isn't one, since it can carry script.
func shownImage(name string, head []byte) string {
	ext := strings.ToLower(path.Ext(name))
	switch {
	case ext == ".png" && bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case (ext == ".jpg" || ext == ".jpeg") && bytes.HasPrefix(head, []byte("\xff\xd8\xff")):
		return "image/jpeg"
	case ext == ".gif" && (bytes.HasPrefix(head, []byte("GIF87a")) || bytes.HasPrefix(head, []byte("GIF89a"))):
		return "image/gif"
	case ext == ".webp" && len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}

// handleFile is GET /api/files/{path...}: a file kept with a ticket, from the
// tickets the board reads (see openFile). Only files/<hash>/<name> in the
// tickets dir is served, and anything else is a 404, as a file that isn't there
// is. A shown
// image is sent as its type; any other file as a download, which the page saves
// and never opens, since a blob: URL has the page's origin and the token.
func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	p := r.PathValue("path")
	// No file is at files/<hash>/<name>/rendered, so the suffix can't be part of
	// a file's own path.
	if inner, ok := strings.CutSuffix(p, renderedSuffix); ok && ticketFile(inner) != "" {
		s.handleRendered(w, ticketFile(inner))
		return
	}
	rel := ticketFile(p)
	if rel == "" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not a ticket's file"})
		return
	}
	st, _, _ := s.current()
	f, err := s.openFile(st, rel)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no file " + rel})
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no file " + rel})
		return
	}
	head := make([]byte, 12)
	n, _ := io.ReadFull(f, head)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	name := path.Base(rel)
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	if typ := shownImage(name, head[:n]); typ != "" {
		h.Set("Content-Type", typ)
	} else {
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Content-Disposition", `attachment; filename="`+name+`"`)
	}
	http.ServeContent(w, r, name, fi.ModTime(), f)
}

// handleFilePage is GET /files/{path...}, the address a body's link to a ticket's
// file leads to when it's opened on its own, such as in a new tab: it redirects
// to the file's page, #/file/files/<hash>/<name>, which fetches it with the token
// the page keeps. It sends nothing of the file, so it needs no token. Any other
// path is a 404.
func handleFilePage(w http.ResponseWriter, r *http.Request) {
	rel := ticketFile("files/" + r.PathValue("path"))
	if rel == "" {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, "/#/file/"+rel, http.StatusFound)
}

// renderedSuffix, after a file's path in GET /api/files/, asks for the file
// rendered: GET /api/files/<path>/rendered.
const renderedSuffix = "/rendered"

// maxRendered is the largest markdown file the server renders, as large as a
// body POST /api/preview takes. A larger one downloads.
const maxRendered = 1 << 20

// markdownName says whether a file kept with a ticket is read as markdown, by its
// name: one ending in .md or .markdown, in any case.
func markdownName(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return ext == ".md" || ext == ".markdown"
}

// handleRendered is GET /api/files/<path>/rendered: a markdown file kept with a
// ticket, from where GET /api/files/ finds it, answered with {"html": ...},
// rendered as a body is but with no links marked (see renderFile). A path
// outside the pattern, or a file that isn't there, is a 404, as GET
// /api/files/ answers. A name that isn't markdown's, or content that isn't
// UTF-8, such as a binary named notes.md, is a 415, and one too large to show a
// 413: the page downloads those.
func (s *Server) handleRendered(w http.ResponseWriter, rel string) {
	st, _, _ := s.current()
	f, err := s.openFile(st, rel)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no file " + rel})
		return
	}
	defer f.Close()
	if !markdownName(path.Base(rel)) {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": rel + " isn't a markdown file"})
		return
	}
	content, err := io.ReadAll(io.LimitReader(f, maxRendered+1))
	switch {
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	case len(content) > maxRendered:
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": rel + " is too large to show"})
		return
	case !utf8.Valid(content):
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": rel + " isn't UTF-8 text"})
		return
	}
	html, err := renderFile(content)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"html": html})
}

// openFile opens the file kept with a ticket at rel, in the tickets dir, from the
// tickets the board reads: serve's worktree first, so a file that's pushed is the
// branch's copy, then the user's clone while it's on the board's branch, for a
// file it has and hasn't pushed. A board that's read-only reads the clone itself.
// The clone's file is opened only when its content matches its path's hash, as
// nothing has checked it yet; one that doesn't is missing, as are the clone's
// files while it's on another branch, where none of its changes show.
func (s *Server) openFile(st *state, rel string) (*os.File, error) {
	f, err := openTicketFile(filepath.Join(st.cfg.Repo, filepath.FromSlash(st.cfg.TicketsDir)), rel)
	if !errors.Is(err, os.ErrNotExist) {
		return f, err
	}
	s.mu.Lock()
	wt := s.wt
	s.mu.Unlock()
	if wt == nil || !s.local(st.cfg).onBranch() {
		return nil, err
	}
	f, err = openTicketFile(filepath.Join(wt.CloneDir(), filepath.FromSlash(st.cfg.TicketsDir)), rel)
	if err != nil {
		return nil, err
	}
	if ok, err := matchesPath(f, rel); !ok || err != nil {
		f.Close()
		if err == nil {
			err = os.ErrNotExist
		}
		return nil, err
	}
	return f, nil
}

// matchesPath says whether f's content is the one its path, files/<hash>/<name>,
// says, and leaves f at its start.
func matchesPath(f *os.File, rel string) (bool, error) {
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	return path.Base(path.Dir(rel)) == hex.EncodeToString(h.Sum(nil))[:12], nil
}

// openTicketFile opens rel inside the tickets dir, where no symlink can lead it
// out: a file kept with a ticket is only ever one in the repo.
func openTicketFile(dir, rel string) (*os.File, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	fi, err := root.Lstat(rel)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, os.ErrNotExist
	}
	return root.Open(rel)
}

// markFiles marks the links and images in a body that point to a ticket's file
// with data-file, the path in the tickets dir, for the page to fetch with the
// token. An image's src is left empty, so the browser doesn't ask for it at the
// page's own address first.
type markFiles struct{}

func (markFiles) Transform(doc *ast.Document, _ gmtext.Reader, _ parser.Context) {
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Image:
			if rel := ticketFile(string(n.Destination)); rel != "" {
				n.SetAttributeString("data-file", []byte(rel))
				n.Destination = nil
			}
		case *ast.Link:
			if rel := ticketFile(string(n.Destination)); rel != "" {
				n.SetAttributeString("data-file", []byte(rel))
			}
		}
		return ast.WalkContinue, nil
	})
}

// scheme is the start of a URL with a scheme, such as https: or mailto:.
var scheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// relative says whether a link's target is relative to the page it's in, with no
// scheme or host of its own.
func relative(dest string) bool {
	return !strings.HasPrefix(dest, "//") && !scheme.MatchString(dest)
}

// unlinkImages leaves the relative images in a markdown file kept with a ticket
// with no src: the file's folder isn't the tickets dir, so nothing is served for
// them, and the browser doesn't ask the page's own address for them. They show
// as broken images with their alt text. Images on other hosts are kept.
type unlinkImages struct{}

func (unlinkImages) Transform(doc *ast.Document, _ gmtext.Reader, _ parser.Context) {
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if img, ok := n.(*ast.Image); ok && entering && relative(string(img.Destination)) {
			img.Destination = nil
		}
		return ast.WalkContinue, nil
	})
}

// attachmentJSON is a file a ticket's body links to, in GET /api/tickets/<ID>'s
// attachments.
type attachmentJSON struct {
	// Path is the file's path in the tickets dir, files/<hash>/<name>.
	Path string `json:"path"`
	Name string `json:"name"`
	// Size is in bytes, 0 when it's missing.
	Size int64 `json:"size"`
	// Image says the page shows it as one, by its extension and first bytes.
	Image bool `json:"image"`
	// Missing says it's linked but not in the tickets dir.
	Missing bool `json:"missing"`
}

// attachments are the files kept with a ticket that body links to, as
// linkedFiles lists them, each as open finds it, as GET /api/files/ serves it.
func attachments(open func(rel string) (*os.File, error), body string) []attachmentJSON {
	out := []attachmentJSON{}
	for _, rel := range linkedFiles(body) {
		out = append(out, attachment(open, rel))
	}
	return out
}

// linkedFiles are the paths, in the tickets dir, of the files kept with a ticket
// that body links to, from its images and links alike, once each, in the order it
// first links them. Links elsewhere aren't listed.
func linkedFiles(body string) []string {
	doc := markdown.Parser().Parse(gmtext.NewReader([]byte(body)))
	var out []string
	seen := map[string]bool{}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		// markFiles has marked each link and image to a ticket's file.
		v, ok := n.AttributeString("data-file")
		rel, _ := v.([]byte)
		if !ok || seen[string(rel)] {
			return ast.WalkContinue, nil
		}
		seen[string(rel)] = true
		out = append(out, string(rel))
		return ast.WalkContinue, nil
	})
	return out
}

// attachment is the file at rel in the tickets dir, as attachments lists it.
func attachment(open func(rel string) (*os.File, error), rel string) attachmentJSON {
	a := attachmentJSON{Path: rel, Name: path.Base(rel), Missing: true}
	f, err := open(rel)
	if err != nil {
		return a
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return a
	}
	head := make([]byte, 12)
	n, _ := io.ReadFull(f, head)
	a.Size, a.Missing, a.Image = fi.Size(), false, shownImage(a.Name, head[:n]) != ""
	return a
}

// fileTransformer and imageTransformer run after goldmark's own, so links are
// resolved.
var (
	fileTransformer  = util.Prioritized(markFiles{}, 1000)
	imageTransformer = util.Prioritized(unlinkImages{}, 1000)
)
