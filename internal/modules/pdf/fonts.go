package pdf

// The fonts a PDF is set in: the Go fonts for Latin, Greek and Cyrillic, and
// Droid Sans Fallback for Chinese and Japanese. Each character takes the
// first of them that has it, so text in any of those scripts comes out right,
// and the PDF embeds only the glyphs it uses. See fonts/README.md.

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"io"
	"sync"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"

	"github.com/signintech/gopdf/fontmaker/core"
)

//go:embed fonts/DroidSansFallbackFull.ttf.gz
var fallbackGz []byte

// face is one font file, by the family name the PDF gives it.
type face string

const (
	regular    face = "go"
	bold       face = "go-bold"
	italic     face = "go-italic"
	boldItalic face = "go-bold-italic"
	mono       face = "go-mono"
	// fallback is for what the Go fonts don't have, such as Chinese and
	// Japanese. It has one weight, so bold and italic text in it is upright.
	fallback face = "droid-sans-fallback"
)

// font is a parsed font file.
type font struct {
	data []byte
	ttf  *core.TTFParser
}

var (
	fontsOnce sync.Once
	fonts     map[face]font
	fontsErr  error
)

// loadFonts parses every font, once.
func loadFonts() (map[face]font, error) {
	fontsOnce.Do(func() {
		zr, err := gzip.NewReader(bytes.NewReader(fallbackGz))
		if err != nil {
			fontsErr = fmt.Errorf("the fallback font: %w", err)
			return
		}
		fb, err := io.ReadAll(zr)
		if err != nil {
			fontsErr = fmt.Errorf("the fallback font: %w", err)
			return
		}
		files := map[face][]byte{
			regular: goregular.TTF, bold: gobold.TTF, italic: goitalic.TTF,
			boldItalic: gobolditalic.TTF, mono: gomono.TTF, fallback: fb,
		}
		fonts = map[face]font{}
		for name, data := range files {
			var p core.TTFParser
			if err := p.ParseFontData(data); err != nil {
				fontsErr = fmt.Errorf("font %s: %w", name, err)
				return
			}
			fonts[name] = font{data, &p}
		}
	})
	return fonts, fontsErr
}

// coverage says which faces have which characters, remembering the answers.
type coverage struct {
	fonts map[face]font
	known map[face]map[rune]bool
}

func newCoverage(fonts map[face]font) *coverage {
	return &coverage{fonts: fonts, known: map[face]map[rune]bool{}}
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
	m[r] = hasGlyph(c.fonts[f].ttf, r)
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
// has r, else the fallback if that has it, else want, which shows the
// character as a missing glyph. Spaces and controls stay in want.
func (c *coverage) faceFor(want face, r rune) face {
	if r <= ' ' || c.has(want, r) || !c.has(fallback, r) {
		return want
	}
	return fallback
}
