package tickets

import "unicode/utf16"

// EpicPalette is the colors a label can get from its text. The page has the same
// list in frontend/src/epicColor.ts, and a test checks they agree.
var EpicPalette = []string{
	"#2f9e7a", "#c8603f", "#4a86c5", "#a569c9", "#ab8019", "#5f9a3f",
	"#cf5a8c", "#2a9aa8", "#8f8a2c", "#a9744a", "#7373d6", "#d06f22",
}

// EpicColor is the palette's color for a label, the one the page shows for a label
// with no color of its own, so its pill doesn't change when it gets an epic ticket.
// It's FNV-1a over the text's UTF-16 code units, as the page reads them.
func EpicColor(label string) string {
	h := uint32(0x811c9dc5)
	for _, u := range utf16.Encode([]rune(label)) {
		h = (h ^ uint32(u)) * 0x01000193
	}
	return EpicPalette[h%uint32(len(EpicPalette))]
}
