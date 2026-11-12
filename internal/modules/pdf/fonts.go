package pdf

// The fonts a PDF is set in: the Go fonts for Latin, Greek and Cyrillic,
// Nanum Gothic for Korean, and Droid Sans Fallback for Chinese and Japanese.
// Each character takes the first of them that has it, so text in any of those
// scripts comes out right, and the PDF embeds only the fonts it uses, and of
// them only the glyphs it uses. The fallback fonts are loaded the first time
// a PDF needs them, so a PDF without such characters doesn't unzip or parse
// them. See fonts/README.md.

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"io"
	"sync"
	"unicode"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"

	"github.com/signintech/gopdf/fontmaker/core"
)

var (
	//go:embed fonts/DroidSansFallbackFull.ttf.gz
	droidGz []byte
	//go:embed fonts/NanumGothic-Regular.ttf.gz
	nanumGz []byte
)

// face is one font file, by the family name the PDF gives it.
type face string

const (
	regular    face = "go"
	bold       face = "go-bold"
	italic     face = "go-italic"
	boldItalic face = "go-bold-italic"
	mono       face = "go-mono"
	// korean and fallback are for what the Go fonts don't have: Korean, and
	// Chinese, Japanese and the rest. Each has one weight, so bold and italic
	// text in them is upright.
	korean   face = "nanum-gothic"
	fallback face = "droid-sans-fallback"
)

// fallbacks are the faces for what the Go fonts don't have, in the order
// they're tried.
var fallbacks = []face{korean, fallback}

// font is a parsed font file.
type font struct {
	data []byte
	ttf  *core.TTFParser
}

// fontFile is a font, loaded the first time a PDF needs it, once.
type fontFile struct {
	load func() ([]byte, error)
	// may says which characters a fallback may have, so it's loaded only for
	// those. nil for any.
	may func(r rune) bool

	once sync.Once
	font font
	err  error
}

// files are the fonts, by face.
var files = map[face]*fontFile{
	regular:    {load: raw(goregular.TTF)},
	bold:       {load: raw(gobold.TTF)},
	italic:     {load: raw(goitalic.TTF)},
	boldItalic: {load: raw(gobolditalic.TTF)},
	mono:       {load: raw(gomono.TTF)},
	korean:     {load: gunzip(nanumGz), may: isHangul},
	fallback:   {load: gunzip(droidGz)},
}

func raw(data []byte) func() ([]byte, error) {
	return func() ([]byte, error) { return data, nil }
}

func gunzip(gz []byte) func() ([]byte, error) {
	return func() ([]byte, error) {
		zr, err := gzip.NewReader(bytes.NewReader(gz))
		if err != nil {
			return nil, err
		}
		return io.ReadAll(zr)
	}
}

// isHangul says whether r is Korean: syllables and jamo.
func isHangul(r rune) bool {
	return unicode.Is(unicode.Hangul, r)
}

// loadFont is f's font, loaded and parsed the first time it's asked for.
func loadFont(f face) (font, error) {
	ff := files[f]
	ff.once.Do(func() {
		data, err := ff.load()
		if err != nil {
			ff.err = fmt.Errorf("font %s: %w", f, err)
			return
		}
		var p core.TTFParser
		if err := p.ParseFontData(data); err != nil {
			ff.err = fmt.Errorf("font %s: %w", f, err)
			return
		}
		ff.font = font{data, &p}
	})
	return ff.font, ff.err
}

// coverage says which faces have which characters, remembering the answers,
// and the first error loading a font.
type coverage struct {
	known map[face]map[rune]bool
	err   error
}

func newCoverage() *coverage {
	return &coverage{known: map[face]map[rune]bool{}}
}

// has says whether f has a glyph for r.
func (c *coverage) has(f face, r rune) bool {
	m := c.known[f]
	if m == nil {
		m = map[rune]bool{}
		c.known[f] = m
	}
	if v, ok := m[r]; ok {
		return v
	}
	fnt, err := loadFont(f)
	if err != nil && c.err == nil {
		c.err = err
	}
	m[r] = err == nil && hasGlyph(fnt.ttf, r)
	return m[r]
}

// hasGlyph says whether the font has a glyph for r, looked up as gopdf looks
// it up: in the cmap's format 4 table for the Basic Multilingual Plane, and
// its format 12 one above it.
func hasGlyph(p *core.TTFParser, r rune) bool {
	if r <= 0xffff {
		return p.Chars()[int(r)] != 0
	}
	for _, g := range p.GroupingTables() {
		if uint(r) >= g.StartCharCode && uint(r) <= g.EndCharCode {
			return g.GlyphID+uint(r)-g.StartCharCode != 0
		}
	}
	return false
}

// faceFor is the face r is set in when the text asks for want: want if it
// has r, else the first fallback that may have it and does, else want, which
// shows the character as a missing glyph. Spaces and controls stay in want.
func (c *coverage) faceFor(want face, r rune) face {
	if r <= ' ' || c.has(want, r) {
		return want
	}
	for _, f := range fallbacks {
		if may := files[f].may; (may == nil || may(r)) && c.has(f, r) {
			return f
		}
	}
	return want
}
