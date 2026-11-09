package tickets

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// The page works out the same colors, so a label's pill doesn't change when it
// gets an epic ticket. epicColor.test.ts pins the same table.
func TestEpicColor(t *testing.T) {
	for label, want := range map[string]string{
		"filters": "#2f9e7a",
	} {
		if got := EpicColor(label); got != want {
			t.Errorf("%q: %s, want %s", label, got, want)
		}
	}
}

func TestEpicPaletteIsThePages(t *testing.T) {
	data, err := os.ReadFile("../../frontend/src/epicColor.ts")
	if err != nil {
		t.Skip(err)
	}
	block := regexp.MustCompile(`(?s)PALETTE = \[(.*?)\]`).FindSubmatch(data)
	if block == nil {
		t.Fatal("no PALETTE in epicColor.ts")
	}
	page := regexp.MustCompile(`#[0-9a-f]{6}`).FindAllString(string(block[1]), -1)
	if !slices.Equal(page, EpicPalette) {
		t.Errorf("the page has %v, the server %v", page, EpicPalette)
	}
}
