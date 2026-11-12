package pdf

// Laying out tickets on A4 pages: each ticket's ID, title and fields, then its
// body's markdown, parsed as the ticket page parses it, with headings, lists,
// code, quotes, tables and links. Lines break at spaces, and between any two
// Chinese or Japanese characters, which have no spaces between words.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/signintech/gopdf"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"

	"sprintdown/internal/tickets"
)

// The page, in points.
const (
	pageW, pageH = 595.0, 842.0 // A4
	margin       = 56.0
	contentW     = pageW - 2*margin
	bodySize     = 10.5
	codeSize     = 9.0
	leading      = 1.4 // a line's height, as a multiple of its text's size
)

var (
	black = [3]uint8{0x1f, 0x23, 0x28}
	grey  = [3]uint8{0x65, 0x6d, 0x76}
	blue  = [3]uint8{0x09, 0x69, 0xda}
	paleA = [3]uint8{0xf3, 0xf4, 0xf6} // code's background, a table's header
	rule  = [3]uint8{0xd0, 0xd7, 0xde}
)

// markdown parses a ticket's body as the server does for the ticket page.
var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

// style is how a run of text is set.
type style struct {
	bold, italic, mono bool
	size               float64
	color              [3]uint8
	// link is the URL the text links to: only http, https and mailto ones,
	// as a link relative to a ticket's file leads nowhere in a PDF.
	link   string
	strike bool
	// keep keeps every space, as a gap between fields does. Otherwise a
	// run of spaces is one, as in a web page.
	keep bool
}

// face is the font file the style asks for.
func (s style) face() face {
	switch {
	case s.mono:
		return mono
	case s.bold && s.italic:
		return boldItalic
	case s.bold:
		return bold
	case s.italic:
		return italic
	}
	return regular
}

// span is text in one style.
type span struct {
	text string
	st   style
}

// piece is text in one style and one face, measured.
type piece struct {
	text string
	st   style
	face face
	w    float64
}

// atom is what a line can't break inside: a word, a space, or one Chinese or
// Japanese character. A newline is an atom that ends the line.
type atom struct {
	pieces  []piece
	w       float64
	space   bool
	newline bool
}

// line is what fits across the width.
type line struct {
	atoms []atom
	h     float64
}

// doc is a PDF being laid out.
type doc struct {
	pdf    *gopdf.GoPdf
	fonts  map[face]font
	cov    *coverage
	added  map[face]bool
	footer string
	pages  int
	y      float64
	// set is the font and size last set, so they're only set when they change.
	setFace face
	setSize float64
}

// newDoc starts a PDF, titled title, whose pages' footer says footer.
func newDoc(title, footer string) (*doc, error) {
	fonts, err := loadFonts()
	if err != nil {
		return nil, err
	}
	p := &gopdf.GoPdf{}
	p.Start(gopdf.Config{PageSize: gopdf.Rect{W: pageW, H: pageH}})
	p.SetInfo(gopdf.PdfInfo{Title: title, Creator: "sprintdown"})
	d := &doc{pdf: p, fonts: fonts, cov: newCoverage(fonts), added: map[face]bool{}, footer: footer}
	return d, nil
}

// bytes is the finished PDF, with its footers.
func (d *doc) bytes() ([]byte, error) {
	if d.pages == 0 {
		if err := d.newPage(); err != nil {
			return nil, err
		}
	}
	if err := d.footers(); err != nil {
		return nil, err
	}
	return d.pdf.GetBytesPdfReturnErr()
}

// font sets f at size, adding f to the PDF the first time it's used, so the
// PDF embeds only the fonts it uses, and of them only the glyphs it uses.
func (d *doc) font(f face, size float64) error {
	if !d.added[f] {
		if err := d.pdf.AddTTFFontData(string(f), d.fonts[f].data); err != nil {
			return fmt.Errorf("font %s: %w", f, err)
		}
		d.added[f] = true
		d.setFace = ""
	}
	if f == d.setFace && size == d.setSize {
		return nil
	}
	if err := d.pdf.SetFont(string(f), "", size); err != nil {
		return fmt.Errorf("font %s: %w", f, err)
	}
	d.setFace, d.setSize = f, size
	return nil
}

// width is how wide text is in f at size.
func (d *doc) width(f face, size float64, text string) (float64, error) {
	if err := d.font(f, size); err != nil {
		return 0, err
	}
	return d.pdf.MeasureTextWidth(text)
}

// newPage starts a page.
func (d *doc) newPage() error {
	d.pdf.AddPage()
	d.pages++
	d.y = margin
	return nil
}

// footers puts the footer at the foot of every page, once they're all laid
// out, so a PDF reader reads it after the page's text.
func (d *doc) footers() error {
	st := style{size: 8, color: grey}
	for n := 1; n <= d.pages; n++ {
		if err := d.pdf.SetPage(n); err != nil {
			return err
		}
		right := "page " + strconv.Itoa(n)
		rw, err := d.width(regular, 8, right)
		if err != nil {
			return err
		}
		y := pageH - margin + 18
		if d.footer != "" {
			lines, err := d.layout([]span{{d.footer, st}}, contentW-rw-24, false)
			if err != nil {
				return err
			}
			if err := d.drawLine(lines[0], margin, y); err != nil {
				return err
			}
		}
		page := line{atoms: []atom{{pieces: []piece{{text: right, st: st, face: regular, w: rw}}, w: rw}}, h: 8 * leading}
		if err := d.drawLine(page, margin+contentW-rw, y); err != nil {
			return err
		}
	}
	return nil
}

// room makes sure h more fits on the page, starting a new one if it doesn't.
func (d *doc) room(h float64) error {
	if d.pages == 0 || d.y+h > pageH-margin {
		return d.newPage()
	}
	return nil
}

// gap adds space, unless the page has just started.
func (d *doc) gap(h float64) {
	if d.y > margin {
		d.y += h
	}
}

// breaksAround says whether a line may break before and after r: Chinese and
// Japanese characters, and their punctuation, which have no spaces between them.
func breaksAround(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) ||
		(r >= 0x3000 && r <= 0x303f) || (r >= 0xff00 && r <= 0xffef)
}

// atoms splits spans into atoms, each split into pieces by face. With pre,
// as in code, every space is kept; without, a run of spaces is one, unless
// its style keeps them.
func (d *doc) atoms(spans []span, pre bool) ([]atom, error) {
	var out []atom
	var cur *atom
	flush := func() {
		if cur != nil {
			out = append(out, *cur)
			cur = nil
		}
	}
	add := func(a *atom, r rune, st style) {
		f := d.cov.faceFor(st.face(), r)
		n := len(a.pieces)
		if n > 0 && a.pieces[n-1].st == st && a.pieces[n-1].face == f {
			a.pieces[n-1].text += string(r)
		} else {
			a.pieces = append(a.pieces, piece{text: string(r), st: st, face: f})
		}
	}
	for _, s := range spans {
		for _, r := range s.text {
			switch {
			case r == '\n':
				flush()
				out = append(out, atom{newline: true})
			case r == ' ' || r == '\t' || r == '\r':
				flush()
				if r == '\r' {
					continue
				}
				if !pre && !s.st.keep && len(out) > 0 && out[len(out)-1].space {
					continue
				}
				n := 1
				if r == '\t' && pre {
					n = 4
				}
				out = append(out, atom{space: true, pieces: []piece{{text: strings.Repeat(" ", n), st: s.st, face: s.st.face()}}})
			case breaksAround(r):
				flush()
				a := atom{}
				add(&a, r, s.st)
				out = append(out, a)
			default:
				if cur == nil {
					cur = &atom{}
				}
				add(cur, r, s.st)
			}
		}
	}
	flush()
	for i := range out {
		if err := d.measure(&out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// measure sets the widths of a's pieces and of a.
func (d *doc) measure(a *atom) error {
	a.w = 0
	for i := range a.pieces {
		p := &a.pieces[i]
		w, err := d.width(p.face, p.st.size, p.text)
		if err != nil {
			return err
		}
		p.w = w
		a.w += w
	}
	return nil
}

// split breaks an atom wider than width into atoms that fit, by character.
func (d *doc) split(a atom, width float64) ([]atom, error) {
	var out []atom
	cur := atom{}
	for _, p := range a.pieces {
		for _, r := range p.text {
			one := piece{text: string(r), st: p.st, face: p.face}
			w, err := d.width(one.face, one.st.size, one.text)
			if err != nil {
				return nil, err
			}
			if cur.w+w > width && len(cur.pieces) > 0 {
				out = append(out, cur)
				cur = atom{}
			}
			n := len(cur.pieces)
			if n > 0 && cur.pieces[n-1].st == one.st && cur.pieces[n-1].face == one.face {
				cur.pieces[n-1].text += one.text
				cur.pieces[n-1].w += w
			} else {
				one.w = w
				cur.pieces = append(cur.pieces, one)
			}
			cur.w += w
		}
	}
	if len(cur.pieces) > 0 {
		out = append(out, cur)
	}
	return out, nil
}

// layout breaks spans into lines no wider than width.
func (d *doc) layout(spans []span, width float64, pre bool) ([]line, error) {
	atoms, err := d.atoms(spans, pre)
	if err != nil {
		return nil, err
	}
	size := bodySize
	if len(spans) > 0 {
		size = spans[0].st.size
	}
	var lines []line
	cur := line{}
	var w float64
	end := func() {
		// A line doesn't end in spaces.
		for len(cur.atoms) > 0 && cur.atoms[len(cur.atoms)-1].space {
			cur.atoms = cur.atoms[:len(cur.atoms)-1]
		}
		cur.h = size * leading
		for _, a := range cur.atoms {
			for _, p := range a.pieces {
				cur.h = max(cur.h, p.st.size*leading)
			}
		}
		lines = append(lines, cur)
		cur, w = line{}, 0
	}
	for i := 0; i < len(atoms); i++ {
		a := atoms[i]
		switch {
		case a.newline:
			end()
		case a.space && len(cur.atoms) == 0 && !pre:
			// A line doesn't start with a space.
		case w+a.w <= width || (a.space && !pre):
			cur.atoms = append(cur.atoms, a)
			w += a.w
		case a.w > width:
			// A word wider than a line starts its own, and breaks where it
			// reaches the edge.
			if len(cur.atoms) > 0 {
				end()
			}
			parts, err := d.split(a, width)
			if err != nil {
				return nil, err
			}
			for j, p := range parts {
				if j > 0 {
					end()
				}
				cur.atoms = append(cur.atoms, p)
				w += p.w
			}
		default:
			end()
			cur.atoms = append(cur.atoms, a)
			w += a.w
		}
	}
	if len(cur.atoms) > 0 || len(lines) == 0 {
		end()
	}
	return lines, nil
}

// drawLine draws l with its top left at x, y. Pieces next to each other in
// the same style and face are drawn as one, so a PDF reader reads the line's
// words with their spaces.
func (d *doc) drawLine(l line, x, y float64) error {
	var runs []piece
	for _, a := range l.atoms {
		for _, p := range a.pieces {
			n := len(runs)
			if n > 0 && runs[n-1].st == p.st && runs[n-1].face == p.face {
				runs[n-1].text += p.text
				runs[n-1].w += p.w
			} else {
				runs = append(runs, p)
			}
		}
	}
	for _, p := range runs {
		if err := d.font(p.face, p.st.size); err != nil {
			return err
		}
		top := y + (l.h-p.st.size*leading)/2 + p.st.size*0.2
		d.pdf.SetTextColor(p.st.color[0], p.st.color[1], p.st.color[2])
		d.pdf.SetXY(x, top)
		if err := d.pdf.Cell(nil, p.text); err != nil {
			return err
		}
		if p.st.link != "" {
			d.pdf.AddExternalLink(p.st.link, x, top, p.w, p.st.size)
			d.stroke(p.st.color, 0.5)
			d.pdf.Line(x, top+p.st.size*1.02, x+p.w, top+p.st.size*1.02)
		}
		if p.st.strike {
			d.stroke(p.st.color, 0.6)
			d.pdf.Line(x, top+p.st.size*0.6, x+p.w, top+p.st.size*0.6)
		}
		x += p.w
	}
	return nil
}

// stroke sets the color and width of lines.
func (d *doc) stroke(c [3]uint8, w float64) {
	d.pdf.SetStrokeColor(c[0], c[1], c[2])
	d.pdf.SetLineWidth(w)
}

// text lays out spans across width at x, below what's on the page,
// starting new pages as it needs.
func (d *doc) text(spans []span, x, width float64, pre bool) error {
	lines, err := d.layout(spans, width, pre)
	if err != nil {
		return err
	}
	for _, l := range lines {
		if err := d.room(l.h); err != nil {
			return err
		}
		if err := d.drawLine(l, x, d.y); err != nil {
			return err
		}
		d.y += l.h
	}
	return nil
}

// hrule draws a line across width at x.
func (d *doc) hrule(x, width float64) error {
	if err := d.room(8); err != nil {
		return err
	}
	d.stroke(rule, 0.75)
	d.pdf.Line(x, d.y+4, x+width, d.y+4)
	d.y += 8
	return nil
}

// ticket lays out one ticket from the top of a new page: its ID and title,
// its fields, then its body.
func (d *doc) ticket(t tickets.Ticket) error {
	if err := d.newPage(); err != nil {
		return err
	}
	head := style{bold: true, size: 18, color: black}
	id := head
	id.color, id.keep = grey, true
	if err := d.text([]span{{t.ID + "  ", id}, {t.Title, head}}, margin, contentW, false); err != nil {
		return err
	}
	d.y += 4
	if err := d.text(fieldSpans(t), margin, contentW, false); err != nil {
		return err
	}
	d.y += 4
	if err := d.hrule(margin, contentW); err != nil {
		return err
	}
	d.y += 6
	return d.body(t.Body)
}

// fieldSpans is a ticket's fields as a line: each one's name, then its value.
func fieldSpans(t tickets.Ticket) []span {
	label := style{size: 9.5, color: grey}
	value := style{size: 9.5, color: black, bold: true}
	var out []span
	add := func(name, v string) {
		if v == "" {
			return
		}
		if len(out) > 0 {
			gap := label
			gap.keep = true
			out = append(out, span{"    ", gap})
		}
		out = append(out, span{name + " ", label}, span{v, value})
	}
	if t.IsEpic() {
		add("Type", "epic")
	}
	add("Status", t.Status)
	sprint := t.Sprint
	if sprint != tickets.Backlog && sprint != "" {
		sprint = "Sprint " + sprint
	}
	add("In", sprint)
	if t.Points != nil {
		add("Points", strconv.FormatFloat(*t.Points, 'f', -1, 64))
	}
	add("Epic", t.Epic)
	add("Owner", t.Owner)
	add("Depends on", strings.Join(t.DependsOn, ", "))
	return out
}

// body lays out a ticket's markdown.
func (d *doc) body(md string) error {
	src := []byte(md)
	root := markdown.Parser().Parse(text.NewReader(src))
	return d.blocks(root, src, margin, contentW)
}

// blocks lays out n's block children across width at x.
func (d *doc) blocks(n ast.Node, src []byte, x, width float64) error {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if err := d.block(c, src, x, width); err != nil {
			return err
		}
	}
	return nil
}

// headingSizes are the text sizes of headings by level, from 1.
var headingSizes = []float64{16, 14, 12.5, 11.5, 11, 10.5}

func (d *doc) block(n ast.Node, src []byte, x, width float64) error {
	base := style{size: bodySize, color: black}
	switch n := n.(type) {
	case *ast.Heading:
		st := base
		st.bold, st.size = true, headingSizes[min(n.Level, 6)-1]
		d.gap(st.size * 0.6)
		// A heading stays with the line after it.
		if err := d.room(st.size*leading + bodySize*leading); err != nil {
			return err
		}
		if err := d.text(inlines(n, src, st), x, width, false); err != nil {
			return err
		}
		d.y += 3
	case *ast.Paragraph:
		if err := d.text(inlines(n, src, base), x, width, false); err != nil {
			return err
		}
		d.y += 6
	case *ast.TextBlock:
		if err := d.text(inlines(n, src, base), x, width, false); err != nil {
			return err
		}
		if n.NextSibling() != nil {
			d.y += 3
		}
	case *ast.List:
		return d.list(n, src, x, width)
	case *ast.FencedCodeBlock, *ast.CodeBlock:
		return d.code(n, src, x, width)
	case *ast.Blockquote:
		page, top := d.pages, d.y
		if err := d.blocks(n, src, x+12, width-12); err != nil {
			return err
		}
		if d.pages == page {
			d.stroke(rule, 2.5)
			d.pdf.Line(x+3, top, x+3, d.y-6)
		}
	case *ast.ThematicBreak:
		d.y += 2
		if err := d.hrule(x, width); err != nil {
			return err
		}
		d.y += 4
	case *extast.Table:
		return d.table(n, src, x, width)
	case *ast.HTMLBlock:
		// Left out, as the ticket page leaves it out.
	default:
		return d.blocks(n, src, x, width)
	}
	return nil
}

// list lays out a list, each item with its bullet or number.
func (d *doc) list(l *ast.List, src []byte, x, width float64) error {
	const indent = 18.0
	n := l.Start
	for item := l.FirstChild(); item != nil; item = item.NextSibling() {
		marker := "•"
		if l.IsOrdered() {
			marker = strconv.Itoa(n) + "."
			n++
		}
		if err := d.room(bodySize * leading); err != nil {
			return err
		}
		st := style{size: bodySize, color: grey}
		w, err := d.width(regular, bodySize, marker)
		if err != nil {
			return err
		}
		if err := d.drawLine(line{atoms: []atom{{pieces: []piece{{text: marker, st: st, face: regular, w: w}}, w: w}}, h: bodySize * leading}, x+indent-w-5, d.y); err != nil {
			return err
		}
		if err := d.blocks(item, src, x+indent, width-indent); err != nil {
			return err
		}
		if l.IsTight {
			d.y += 2
		}
	}
	d.y += 4
	return nil
}

// code lays out a code block on a pale background, every space kept, its long
// lines broken where they reach the edge.
func (d *doc) code(n ast.Node, src []byte, x, width float64) error {
	st := style{mono: true, size: codeSize, color: black}
	var spans []span
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		spans = append(spans, span{strings.TrimRight(string(seg.Value(src)), "\r\n") + "\n", st})
	}
	laid, err := d.layout(spans, width-12, true)
	if err != nil {
		return err
	}
	if len(laid) > 0 && len(laid[len(laid)-1].atoms) == 0 {
		laid = laid[:len(laid)-1]
	}
	d.y += 2
	for i, l := range laid {
		pad := 0.0
		if i == 0 || i == len(laid)-1 {
			pad = 4
		}
		if err := d.room(l.h + pad); err != nil {
			return err
		}
		d.pdf.SetFillColor(paleA[0], paleA[1], paleA[2])
		d.pdf.RectFromUpperLeftWithStyle(x, d.y, width, l.h+pad, "F")
		top := d.y
		if i == 0 {
			top += pad
		}
		if err := d.drawLine(l, x+6, top); err != nil {
			return err
		}
		d.y += l.h + pad
	}
	d.y += 8
	return nil
}

// table lays out a table: its columns share the width, and each row is as
// tall as its tallest cell.
func (d *doc) table(t *extast.Table, src []byte, x, width float64) error {
	cols := len(t.Alignments)
	if cols == 0 {
		return nil
	}
	colW := width / float64(cols)
	const pad = 4.0
	for row := t.FirstChild(); row != nil; row = row.NextSibling() {
		_, header := row.(*extast.TableHeader)
		st := style{size: 9.5, color: black, bold: header}
		var cells [][]line
		h := 0.0
		for c := row.FirstChild(); c != nil && len(cells) < cols; c = c.NextSibling() {
			lines, err := d.layout(inlines(c, src, st), colW-2*pad, false)
			if err != nil {
				return err
			}
			ch := 0.0
			for _, l := range lines {
				ch += l.h
			}
			cells = append(cells, lines)
			h = max(h, ch)
		}
		h += 2 * pad
		if err := d.room(h); err != nil {
			return err
		}
		for i, lines := range cells {
			cx := x + float64(i)*colW
			if header {
				d.pdf.SetFillColor(paleA[0], paleA[1], paleA[2])
				d.pdf.RectFromUpperLeftWithStyle(cx, d.y, colW, h, "F")
			}
			d.stroke(rule, 0.5)
			d.pdf.RectFromUpperLeftWithStyle(cx, d.y, colW, h, "D")
			y := d.y + pad
			for _, l := range lines {
				lx := cx + pad
				switch t.Alignments[i] {
				case extast.AlignRight:
					lx = cx + colW - pad - lineWidth(l)
				case extast.AlignCenter:
					lx = cx + (colW-lineWidth(l))/2
				}
				if err := d.drawLine(l, lx, y); err != nil {
					return err
				}
				y += l.h
			}
		}
		d.y += h
	}
	d.y += 8
	return nil
}

// lineWidth is how wide l's text is.
func lineWidth(l line) float64 {
	w := 0.0
	for _, a := range l.atoms {
		w += a.w
	}
	return w
}

// absoluteLink is a link a PDF reader can open.
var absoluteLink = regexp.MustCompile(`^(?i)(https?:|mailto:)`)

// inlines is n's inline children as spans, starting in st.
func inlines(n ast.Node, src []byte, st style) []span {
	var out []span
	var walk func(n ast.Node, st style)
	walk = func(n ast.Node, st style) {
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			switch c := c.(type) {
			case *ast.Text:
				out = append(out, span{string(c.Segment.Value(src)), st})
				switch {
				case c.HardLineBreak():
					out = append(out, span{"\n", st})
				case c.SoftLineBreak():
					out = append(out, span{" ", st})
				}
			case *ast.String:
				out = append(out, span{string(c.Value), st})
			case *ast.CodeSpan:
				code := st
				code.mono = true
				var b strings.Builder
				for t := c.FirstChild(); t != nil; t = t.NextSibling() {
					if s, ok := t.(*ast.Text); ok {
						b.Write(s.Segment.Value(src))
					}
				}
				out = append(out, span{b.String(), code})
			case *ast.Emphasis:
				em := st
				if c.Level >= 2 {
					em.bold = true
				} else {
					em.italic = true
				}
				walk(c, em)
			case *ast.Link:
				l := st
				l.color = blue
				if absoluteLink.Match(c.Destination) {
					l.link = string(c.Destination)
				}
				walk(c, l)
			case *ast.AutoLink:
				l := st
				l.color = blue
				url := string(c.URL(src))
				if c.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(url, "mailto:") {
					l.link = "mailto:" + url
				} else if absoluteLink.MatchString(url) {
					l.link = url
				}
				out = append(out, span{string(c.Label(src)), l})
			case *ast.Image:
				alt := st
				alt.color = grey
				out = append(out, span{"[image: " + plain(c, src) + "]", alt})
			case *ast.RawHTML:
				// Left out, as the ticket page leaves it out.
			case *extast.Strikethrough:
				s := st
				s.strike = true
				walk(c, s)
			case *extast.TaskCheckBox:
				box := st
				box.mono = true
				mark := "[ ] "
				if c.IsChecked {
					mark = "[x] "
				}
				out = append(out, span{mark, box})
			default:
				walk(c, st)
			}
		}
	}
	walk(n, st)
	return out
}

// plain is n's text without its markup, such as an image's alt text.
func plain(n ast.Node, src []byte) string {
	var b strings.Builder
	for _, s := range inlines(n, src, style{}) {
		b.WriteString(s.text)
	}
	return b.String()
}
