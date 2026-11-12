package pdf

// pdfText reads back the text of the PDFs this module makes, so tests check
// what a PDF reader shows: each page's lines, each line's text in the order
// it's drawn, decoded through each font's ToUnicode map. It reads only what
// gopdf writes, not any PDF.

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
)

// pdfObject is one object's dictionary, and its stream decoded.
type pdfObject struct {
	dict   string
	stream []byte
}

var (
	objStart   = regexp.MustCompile(`(?m)^(\d+) 0 obj\b`)
	lengthKey  = regexp.MustCompile(`/Length (\d+)`)
	refAfter   = func(key string) *regexp.Regexp { return regexp.MustCompile(key + `\s+(\d+) 0 R`) }
	fontRefs   = regexp.MustCompile(`/(F\d+) (\d+) 0 R`)
	kidsRefs   = regexp.MustCompile(`/Kids \[([^\]]*)\]`)
	anyRef     = regexp.MustCompile(`(\d+) 0 R`)
	bfrange    = regexp.MustCompile(`<([0-9A-Fa-f]+)><([0-9A-Fa-f]+)><([0-9A-Fa-f]+)>`)
	textTokens = regexp.MustCompile(`/(F\d+) [\d.]+ Tf|([\d.-]+) ([\d.-]+) TD|<([0-9A-Fa-f]*)>|\bET\b`)
)

// pdfObjects is every object in data, by number.
func pdfObjects(t *testing.T, data []byte) map[string]pdfObject {
	t.Helper()
	objs := map[string]pdfObject{}
	for _, m := range objStart.FindAllSubmatchIndex(data, -1) {
		num := string(data[m[2]:m[3]])
		rest := data[m[1]:]
		end := bytes.Index(rest, []byte("endobj"))
		s := bytes.Index(rest, []byte("stream"))
		if s < 0 || (end >= 0 && end < s) {
			objs[num] = pdfObject{dict: string(rest[:end])}
			continue
		}
		dict := string(rest[:s])
		lm := lengthKey.FindStringSubmatch(dict)
		if lm == nil {
			t.Fatalf("object %s: a stream with no /Length", num)
		}
		n, _ := strconv.Atoi(lm[1])
		body := rest[s+len("stream"):]
		body = bytes.TrimPrefix(bytes.TrimPrefix(body, []byte("\r")), []byte("\n"))[:n]
		if strings.Contains(dict, "/FlateDecode") {
			zr, err := zlib.NewReader(bytes.NewReader(body))
			if err != nil {
				t.Fatalf("object %s: %v", num, err)
			}
			if body, err = io.ReadAll(zr); err != nil {
				t.Fatalf("object %s: %v", num, err)
			}
		}
		objs[num] = pdfObject{dict: dict, stream: body}
	}
	return objs
}

// toUnicode is a font's map from its codes to text.
func toUnicode(cmap []byte) map[string]string {
	m := map[string]string{}
	for _, r := range bfrange.FindAllSubmatch(cmap, -1) {
		lo, _ := strconv.ParseUint(string(r[1]), 16, 32)
		hi, _ := strconv.ParseUint(string(r[2]), 16, 32)
		dst, _ := hex.DecodeString(string(r[3]))
		var units []uint16
		for i := 0; i+1 < len(dst); i += 2 {
			units = append(units, uint16(dst[i])<<8|uint16(dst[i+1]))
		}
		for c := lo; c <= hi; c++ {
			u := append([]uint16(nil), units...)
			u[len(u)-1] += uint16(c - lo)
			m[strings.ToUpper(strconv.FormatUint(c, 16))] = string(utf16.Decode(u))
		}
	}
	return m
}

// pdfText is the text of each page of data, a line per line on the page.
func pdfText(t *testing.T, data []byte) []string {
	t.Helper()
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		t.Fatalf("not a PDF: %.20q", data)
	}
	objs := pdfObjects(t, data)
	// gopdf puts every font in one resources object.
	fonts := map[string]map[string]string{}
	for _, o := range objs {
		if !strings.Contains(o.dict, "/Font <<") {
			continue
		}
		for _, f := range fontRefs.FindAllStringSubmatch(o.dict, -1) {
			tu := refAfter("/ToUnicode").FindStringSubmatch(objs[f[2]].dict)
			if tu == nil {
				t.Fatalf("font %s has no ToUnicode map", f[1])
			}
			fonts[f[1]] = toUnicode(objs[tu[1]].stream)
		}
	}
	var pages []string
	for _, o := range objs {
		if !strings.Contains(o.dict, "/Type /Pages") {
			continue
		}
		kids := kidsRefs.FindStringSubmatch(o.dict)
		for _, ref := range anyRef.FindAllStringSubmatch(kids[1], -1) {
			c := refAfter("/Contents").FindStringSubmatch(objs[ref[1]].dict)
			pages = append(pages, pageText(t, objs[c[1]].stream, fonts))
		}
	}
	return pages
}

// pageText is a page's text: what's drawn at the same height is one line.
func pageText(t *testing.T, content []byte, fonts map[string]map[string]string) string {
	t.Helper()
	var lines []string
	var font map[string]string
	y, lastY := 0.0, math.NaN()
	for _, m := range textTokens.FindAllSubmatch(content, -1) {
		switch {
		case m[1] != nil:
			font = fonts[string(m[1])]
		case m[3] != nil:
			y, _ = strconv.ParseFloat(string(m[3]), 64)
		case m[4] != nil:
			var b strings.Builder
			code := strings.ToUpper(string(m[4]))
			for i := 0; i+4 <= len(code); i += 4 {
				c, _ := strconv.ParseUint(code[i:i+4], 16, 16)
				s, ok := font[strings.ToUpper(strconv.FormatUint(c, 16))]
				if !ok {
					s = "�"
				}
				b.WriteString(s)
			}
			if math.Abs(y-lastY) < 2 {
				lines[len(lines)-1] += b.String()
			} else {
				lines = append(lines, b.String())
			}
			lastY = y
		}
	}
	return strings.Join(lines, "\n")
}
