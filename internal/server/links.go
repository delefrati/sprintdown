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

// A body links to another ticket as this repo's tickets do, [SPD-28](SPD-28.md),
// relative to the ticket's file, so the link works on a git host. On the board
// that would lead to /SPD-28.md, which isn't served, so the rendered link leads
// to the ticket's page instead, #/ticket/SPD-28, with the part after it when
// the link has one: SPD-24.md#decision is #/ticket/SPD-24#decision (see
// design.md, Ticket files). The markdown isn't changed.

// ticketLinks is what a body's links to tickets resolve against: the tickets
// dir, where every ticket's file is, so a body's links resolve from there
// whether its ticket has a file yet or not, and the pattern a ticket's ID has.
type ticketLinks struct {
	dir string
	id  *regexp.Regexp
}

var ticketLinksKey = parser.NewContextKey()

// linksFor is what the links in a body of cfg's tickets resolve against.
func linksFor(cfg *config.Config) ticketLinks {
	return ticketLinks{dir: path.Clean(filepath.ToSlash(cfg.TicketsDir)), id: cfg.IDRegexp}
}

// ticket is the board's address for the ticket a body's link leads to, such
// as #/ticket/SPD-28#decision, or "" when it doesn't lead to a ticket's file.
// It does when its path, relative to the tickets dir, resolves to a file
// directly in the tickets dir whose name is an ID and .md, whether that ticket
// is there or not: the ticket page says when it isn't. A link with a scheme or
// a host, one from the repo's root, one with a query, and one to a part of the
// same body don't. A part is kept as it's written.
func (l ticketLinks) ticket(dest string) string {
	if dest == "" || !relative(dest) || strings.HasPrefix(dest, "/") {
		return ""
	}
	p, part, hasPart := strings.Cut(dest, "#")
	if p == "" || strings.HasSuffix(p, "/") || strings.Contains(p, "?") {
		return ""
	}
	p, err := url.PathUnescape(p)
	if err != nil {
		return ""
	}
	file := path.Join(l.dir, p)
	if path.Dir(file) != l.dir {
		return ""
	}
	id, ok := strings.CutSuffix(path.Base(file), ".md")
	if !ok || !l.id.MatchString(id) {
		return ""
	}
	addr := "#/ticket/" + url.PathEscape(id)
	if hasPart && part != "" {
		addr += "#" + part
	}
	return addr
}

// markTicketLinks points a body's links to a ticket's file at the ticket's
// page, when the parser's context has the ticket links to resolve them with.
type markTicketLinks struct{}

func (markTicketLinks) Transform(doc *ast.Document, _ gmtext.Reader, pc parser.Context) {
	l, ok := pc.Get(ticketLinksKey).(ticketLinks)
	if !ok || l.id == nil {
		return
	}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if a, ok := n.(*ast.Link); ok && entering {
			if addr := l.ticket(string(a.Destination)); addr != "" {
				a.Destination = []byte(addr)
			}
		}
		return ast.WalkContinue, nil
	})
}

// linkTransformer runs after goldmark's own, so links are resolved.
var linkTransformer = util.Prioritized(markTicketLinks{}, 1000)
