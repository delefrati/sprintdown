package server

import (
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	gmtext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"sprintdown/internal/config"
)

// A body's links are relative to the ticket's file, so they work on a git
// host: [SPD-28](SPD-28.md) to another ticket, [the plan](../docs/plan.md) to
// a file elsewhere in the repo. On the board the browser would resolve them
// against the board's own address, where nothing is served, so the rendered
// links lead to the board's pages instead (see design.md, Ticket files). The
// markdown isn't changed.
//
//   - A link to a ticket's file leads to the ticket, #/ticket/SPD-28, with the
//     part after it when it has one: SPD-24.md#decision is
//     #/ticket/SPD-24#decision.
//   - A link to any other file in the repo leads to the file's page,
//     #/repo/docs/plan.md, with its part, and is marked with data-repo-file, the
//     file's path in the repo, for the page to open it over the ticket. An
//     image is marked the same way and left with no src, for the page to fetch
//     it with the token, as one kept with a ticket is (see markFiles).
//   - A link or image that resolves outside the repo is marked with the path it
//     resolves to, which the page doesn't ask for, so it shows as missing, and a
//     link keeps its address as written.
//
// A markdown file elsewhere in the repo is rendered the same way, with its
// links resolved from its own folder (see renderRepoFile).

// linkBase is what a document's relative links resolve against: its own
// folder, in the repo, and the tickets dir and the pattern of an ID, which say
// which files are tickets.
type linkBase struct {
	dir        string
	ticketsDir string
	id         *regexp.Regexp
}

var linkBaseKey = parser.NewContextKey()

// bodyLinks is what the links in a body of cfg's tickets resolve against: the
// tickets dir, where every ticket's file is, so they resolve from there whether
// the ticket has a file yet or not.
func bodyLinks(cfg *config.Config) linkBase {
	dir := path.Clean(filepath.ToSlash(cfg.TicketsDir))
	return linkBase{dir: dir, ticketsDir: dir, id: cfg.IDRegexp}
}

// fileLinks is what the links in the file at rel in the repo resolve against:
// the file's own folder.
func fileLinks(cfg *config.Config, rel string) linkBase {
	l := bodyLinks(cfg)
	l.dir = path.Dir(rel)
	return l
}

// target is where a relative link leads: the file it resolves to, by its path
// in the repo, the ticket's ID when that file is a ticket's, and the part after
// a #, as it's written.
type target struct {
	file, ticket, part string
	hasPart            bool
}

// resolve is where a link to dest leads, and false when it isn't a link this
// resolves: one with a scheme or a host, one from the repo's root, one with a
// query, and one to a part of the same document. A ticket's file is one directly
// in the tickets dir named after an ID and .md, whether that ticket is there or
// not: the ticket page says when it isn't. A path that ends in /, a folder's, is
// kept with its /, and one that leads out of the repo starts with ../: neither
// is a path the page asks for.
func (l linkBase) resolve(dest string) (target, bool) {
	if dest == "" || !relative(dest) || strings.HasPrefix(dest, "/") {
		return target{}, false
	}
	p, part, hasPart := strings.Cut(dest, "#")
	if p == "" || strings.Contains(p, "?") {
		return target{}, false
	}
	p, err := url.PathUnescape(p)
	if err != nil {
		return target{}, false
	}
	t := target{file: path.Join(l.dir, p), part: part, hasPart: hasPart && part != ""}
	if strings.HasSuffix(p, "/") {
		t.file += "/"
		return t, true
	}
	if l.id != nil && path.Dir(t.file) == l.ticketsDir {
		if id, ok := strings.CutSuffix(path.Base(t.file), ".md"); ok && l.id.MatchString(id) {
			t.ticket = id
		}
	}
	return t, true
}

// address is the board's address a link to t leads to: the ticket's page or the
// file's, with the part when there's one.
func (t target) address() string {
	addr := "#/ticket/" + url.PathEscape(t.ticket)
	if t.ticket == "" {
		addr = "#" + repoPage(t.file)
	}
	if t.hasPart {
		addr += "#" + t.part
	}
	return addr
}

// repoPage is the route of the page of the file at rel in the repo,
// /repo/docs/plan.md, with each part of its path escaped.
func repoPage(rel string) string {
	parts := strings.Split(rel, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return "/repo/" + strings.Join(parts, "/")
}

// repoPath says whether rel is a path in the repo that the server reads a file
// at: relative, clean, with no .. and no NUL. A folder's path, which ends in /,
// isn't one.
func repoPath(rel string) bool {
	return rel != "" && rel != "." && path.Clean(rel) == rel && !path.IsAbs(rel) &&
		rel != ".." && !strings.HasPrefix(rel, "../") && !strings.ContainsRune(rel, 0)
}

// markLinks points a document's relative links at the board's pages and marks
// its links and images to files in the repo, as above, when the parser's
// context has the linkBase to resolve them with. Links and images already marked
// as files kept with a ticket are left as they are.
type markLinks struct{}

func (markLinks) Transform(doc *ast.Document, _ gmtext.Reader, pc parser.Context) {
	l, ok := pc.Get(linkBaseKey).(linkBase)
	if !ok {
		return
	}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if _, kept := n.AttributeString("data-file"); kept {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Link:
			t, ok := l.resolve(string(n.Destination))
			switch {
			case !ok:
			case t.ticket != "":
				n.Destination = []byte(t.address())
			default:
				n.SetAttributeString("data-repo-file", []byte(t.file))
				if repoPath(t.file) {
					n.Destination = []byte(t.address())
				}
			}
		case *ast.Image:
			if t, ok := l.resolve(string(n.Destination)); ok {
				n.SetAttributeString("data-repo-file", []byte(t.file))
				n.Destination = nil
			}
		}
		return ast.WalkContinue, nil
	})
}

// linkTransformer runs after fileTransformer, as goldmark runs the lowest
// priority first, so a link to a file kept with a ticket is marked as one
// before this sees it.
var linkTransformer = util.Prioritized(markLinks{}, 1100)
