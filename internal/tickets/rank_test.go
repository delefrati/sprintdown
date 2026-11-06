package tickets

import (
	"math"
	"reflect"
	"slices"
	"strconv"
	"testing"
)

func rank(r float64) *float64 { return &r }

func rt(id string, r *float64) *Ticket {
	return &Ticket{ID: id, Path: "tickets/" + id + ".md", Rank: r}
}

func TestCompareRank(t *testing.T) {
	list := []*Ticket{
		rt("SPD-10", nil), rt("SPD-2", nil), rt("SPD-9", rank(2)), rt("SPD-3", rank(0.5)),
		rt("SPD-8", rank(1)), rt("SPD-4", rank(1)), rt("SPD-7", rank(-1)),
	}
	slices.SortFunc(list, CompareRank)
	var got []string
	for _, x := range list {
		got = append(got, x.ID)
	}
	want := []string{"SPD-7", "SPD-3", "SPD-4", "SPD-8", "SPD-9", "SPD-2", "SPD-10"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v: ranked first, ties and unranked by ID", got, want)
	}
}

func TestBetween(t *testing.T) {
	for _, c := range []struct{ a, b, want float64 }{
		{1, 3, 2},
		{1, 2, 1.5},
		{1, 1.5, 1.2}, // rounds to as few decimals as fit
		{-1, 1, 0},
		{0.1, 0.2, 0.2 - 0.05},
	} {
		got, ok := Between(c.a, c.b)
		if !ok || strconv.FormatFloat(got, 'f', -1, 64) != strconv.FormatFloat(c.want, 'f', 2, 64) && got != c.want {
			t.Errorf("Between(%v, %v) = %v, %v, want %v", c.a, c.b, got, ok, c.want)
		}
	}
}

func TestBetweenWithNoRoom(t *testing.T) {
	for _, c := range [][2]float64{
		{1, 1},
		{2, 1},
		{1, math.Nextafter(1, 2)},
	} {
		if got, ok := Between(c[0], c[1]); ok {
			t.Errorf("Between(%v, %v) = %v, want no room", c[0], c[1], got)
		}
	}
}

// Halving one gap keeps finding room until the float64s run out, then says so.
func TestBetweenRunsOutOfRoom(t *testing.T) {
	a, b := 1.0, 2.0
	for i := 0; ; i++ {
		r, ok := Between(a, b)
		if !ok {
			if i < 40 {
				t.Errorf("no room after only %d splits", i)
			}
			return
		}
		if !(a < r && r < b) {
			t.Fatalf("Between(%v, %v) = %v", a, b, r)
		}
		if i > 2000 {
			t.Fatal("never ran out of room")
		}
		b = r
	}
}

func TestPlace(t *testing.T) {
	one, two := rank(1), rank(2)
	moved := rt("SPD-50", nil)
	low := rt("SPD-0", nil) // sorts above the unranked cards until it's ranked
	movedRanked := rt("SPD-50", rank(9))
	a, b, c := rt("SPD-1", nil), rt("SPD-2", nil), rt("SPD-3", nil)
	ra, rb := rt("SPD-11", one), rt("SPD-12", two)
	tiedA, tiedB := rt("SPD-21", one), rt("SPD-22", one)
	closeA, closeB := rt("SPD-31", one), rt("SPD-32", rank(math.Nextafter(1, 2)))

	for _, tc := range []struct {
		name  string
		list  []*Ticket
		moved *Ticket
		at    int
		want  []RankChange
	}{
		{"between ranked cards", []*Ticket{ra, rb}, moved, 1, []RankChange{{moved, 1.5}}},
		{"above the ranked cards", []*Ticket{ra, rb}, moved, 0, []RankChange{{moved, 0}}},
		{"just below the ranked cards", []*Ticket{ra, rb, a}, moved, 2, []RankChange{{moved, 3}}},
		{"on top of unranked cards takes one line", []*Ticket{a, b}, moved, 0, []RankChange{{moved, 1}}},
		{"below an unranked card ranks it too", []*Ticket{a, b, c}, moved, 1, []RankChange{{a, 1}, {moved, 2}}},
		{"below unranked cards ranks each of them", []*Ticket{a, b, c}, low, 3, []RankChange{{a, 1}, {b, 2}, {c, 3}, {low, 4}}},
		{"below unranked cards counts on from the ranked", []*Ticket{ra, rb, a, b}, moved, 3, []RankChange{{a, 3}, {moved, 4}}},
		{"counts on from a whole number", []*Ticket{rt("SPD-41", rank(1.5)), a}, low, 2, []RankChange{{a, 2}, {low, 3}}},
		{"no room between tied cards numbers them again", []*Ticket{tiedA, tiedB, a}, moved, 1, []RankChange{{moved, 2}, {tiedB, 3}}},
		{"no room between close cards numbers them again", []*Ticket{closeA, closeB}, moved, 1, []RankChange{{moved, 2}, {closeB, 3}}},
		{"an unranked card where its ID puts it needs no rank", []*Ticket{a, b}, moved, 2, nil},
		{"a ranked card already there needs no change", []*Ticket{ra, rb}, movedRanked, 2, nil},
		{"into an empty list needs no rank", nil, moved, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Place(tc.list, tc.moved, tc.at); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %s, want %s", changes(got), changes(tc.want))
			}
		})
	}
}

func changes(cs []RankChange) (out []string) {
	for _, c := range cs {
		out = append(out, c.Ticket.ID+"="+strconv.FormatFloat(c.Rank, 'f', -1, 64))
	}
	return out
}

func TestBelowRanked(t *testing.T) {
	list := []*Ticket{rt("SPD-11", rank(1)), rt("SPD-1", nil), rt("SPD-3", nil)}
	if got := BelowRanked(list, rt("SPD-2", nil)); got != 2 {
		t.Errorf("unranked: %d, want where its ID puts it, 2", got)
	}
	if got := BelowRanked(list, rt("SPD-2", rank(5))); got != 1 {
		t.Errorf("ranked: %d, want just below the ranked, 1", got)
	}
}

func TestParseRank(t *testing.T) {
	for _, c := range []struct {
		value string
		want  *float64
		bad   bool
	}{
		{"1", rank(1), false},
		{"1.5", rank(1.5), false},
		{"-2", rank(-2), false},
		{"soon", nil, true},
		{"[1]", nil, true},
		{".nan", nil, true},
		{"NaN", nil, true},
		{"Inf", nil, true},
		{".inf", nil, true},
	} {
		tk, problems := Parse("tickets/SPD-1.md", []byte("---\nid: SPD-1\nrank: "+c.value+"\n---\n"))
		if tk == nil {
			t.Fatalf("%s: didn't parse: %v", c.value, problems)
		}
		if c.bad != (len(problems) == 1) || !reflect.DeepEqual(tk.Rank, c.want) {
			t.Errorf("rank: %s: rank %v, problems %v", c.value, tk.Rank, problems)
		}
		if _, set := tk.Extra["rank"]; set {
			t.Errorf("rank: %s is in Extra", c.value)
		}
	}
}

func TestEditRankChangesOneLine(t *testing.T) {
	file := "---\nid: SPD-1\nrank: 1 # first\nlabels: [ux]\n---\n\nBody\n"
	got, err := EditField([]byte(file), "rank", 1.5)
	if err != nil {
		t.Fatal(err)
	}
	if want := "---\nid: SPD-1\nrank: 1.5 # first\nlabels: [ux]\n---\n\nBody\n"; string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
	got, err = EditField([]byte("---\nid: SPD-1\n---\n"), "rank", 2.0)
	if err != nil {
		t.Fatal(err)
	}
	if want := "---\nid: SPD-1\nrank: 2\n---\n"; string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
