package server

import (
	"bytes"
	"strconv"
	"strings"
	"unicode"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	gmtext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// A ticket's parts are its body's headings and its paragraphs that are only
// bold text, such as **Ana Lee, 2026-05-29**, since that's how a comment is
// often headed. Each gets an id, so a link can lead to it: #/ticket/SPD-24#decision
// opens SPD-24 at its Decision heading, and the page adds the mark that links
// to it (see design.md, Ticket files).
//
// The name is made from the text as GitHub makes a heading's, so SPD-24.md#decision
// leads to the same heading on a git host. The id has a prefix, as GitHub's
// has, so a heading called "app" or "main" can't take the place of one of the
// page's own ids.
const partPrefix = "user-content-"

var partTransformer = util.Prioritized(markParts{}, 1000)

type markParts struct{}

func (markParts) Transform(doc *ast.Document, reader gmtext.Reader, _ parser.Context) {
	src := reader.Source()
	seen := map[string]int{}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		var text ast.Node
		switch n := n.(type) {
		case *ast.Heading:
			text = n
		case *ast.Paragraph:
			text = onlyBold(n, src)
		default:
			return ast.WalkContinue, nil
		}
		if text != nil {
			var b bytes.Buffer
			plainText(text, src, &b)
			if name := partName(b.String()); name != "" {
				n.SetAttributeString("id", []byte(partPrefix+uniqueName(seen, name)))
			}
		}
		// Parts aren't nested: a paragraph or heading holds only text.
		return ast.WalkSkipChildren, nil
	})
}

// onlyBold is the bold text that's all of paragraph p, or nil when p has
// anything else, such as bold text inside a sentence.
func onlyBold(p *ast.Paragraph, src []byte) ast.Node {
	var bold ast.Node
	for c := p.FirstChild(); c != nil; c = c.NextSibling() {
		if t, ok := c.(*ast.Text); ok && len(bytes.TrimSpace(t.Segment.Value(src))) == 0 {
			continue
		}
		if e, ok := c.(*ast.Emphasis); ok && e.Level == 2 && bold == nil {
			bold = e
			continue
		}
		return nil
	}
	return bold
}

// plainText writes the text of n's inline content to b, as the page shows it:
// escapes and entities resolved, code as it's written, and no image's alt text
// or raw HTML, which isn't shown.
func plainText(n ast.Node, src []byte, b *bytes.Buffer) {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *ast.Text:
			b.Write(util.UnescapePunctuations(util.ResolveNumericReferences(util.ResolveEntityNames(c.Segment.Value(src)))))
		case *ast.String:
			b.Write(c.Value)
		case *ast.CodeSpan:
			for t := c.FirstChild(); t != nil; t = t.NextSibling() {
				if t, ok := t.(*ast.Text); ok {
					b.Write(t.Segment.Value(src))
				}
			}
		case *ast.AutoLink:
			b.Write(c.Label(src))
		case *ast.Image, *ast.RawHTML:
		default:
			plainText(c, src, b)
		}
	}
}

// partName makes a name from a part's text as GitHub makes one from a
// heading's: lower case, each space a -, and only letters, marks, digits, _
// and - kept. So "Decision: plain JS" is decision-plain-js, and "Revisão"
// keeps its ã.
func partName(text string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case r == ' ':
			b.WriteByte('-')
		case r == '-' || unicode.In(r, unicode.L, unicode.M, unicode.Nd, unicode.Nl, unicode.Pc):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// uniqueName numbers a name already used, in the order the parts come, as
// GitHub does: the second "notes" is notes-1 and the third notes-2, and a
// number already taken by a part's own name is skipped.
func uniqueName(seen map[string]int, name string) string {
	unique := name
	for {
		if _, taken := seen[unique]; !taken {
			break
		}
		seen[name]++
		unique = name + "-" + strconv.Itoa(seen[name])
	}
	seen[unique] = 0
	return unique
}
