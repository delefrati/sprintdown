package tickets

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
)

// CompareIDs orders IDs by prefix, then by number, so SPD-2 comes before
// SPD-10. An ID that doesn't end in a number goes after those that do.
func CompareIDs(a, b string) int {
	pa, pb := strings.TrimRight(a, "0123456789"), strings.TrimRight(b, "0123456789")
	return cmp.Or(strings.Compare(pa, pb), cmp.Compare(idNumber(a[len(pa):]), idNumber(b[len(pb):])))
}

func idNumber(digits string) int64 {
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return math.MaxInt64
	}
	return n
}

// CompareRank is the order of a list of tickets: by rank, lowest first, then
// the tickets without a rank, in ID order. Tickets with the same rank are in ID
// order too. The page sorts the same way (byRank in tickets.ts).
func CompareRank(a, b *Ticket) int {
	switch {
	case a.Rank != nil && b.Rank == nil:
		return -1
	case a.Rank == nil && b.Rank != nil:
		return 1
	case a.Rank != nil && *a.Rank != *b.Rank:
		return cmp.Compare(*a.Rank, *b.Rank)
	}
	return cmp.Or(CompareIDs(a.ID, b.ID), strings.Compare(a.Path, b.Path))
}

// Between returns a rank strictly between a and b, with as few decimals as
// that takes, so ticket files stay readable. ok is false when there's no room:
// when a and b are the same, or next to each other as float64s.
func Between(a, b float64) (rank float64, ok bool) {
	ranks, ok := spread(a, b, 1)
	if !ok {
		return 0, false
	}
	return ranks[0], true
}

// spread returns n ranks in rising order, evenly apart and strictly between a
// and b, with as few decimals as that takes. ok is false when there's no room.
func spread(a, b float64, n int) (ranks []float64, ok bool) {
	if !(a < b) {
		return nil, false
	}
	step := (b - a) / float64(n+1)
	at := func(i int) float64 { return a + step*float64(i+1) }
	rising := func(value func(i int) float64) ([]float64, bool) {
		out, last := make([]float64, n), a
		for i := range out {
			out[i] = value(i)
			if !(last < out[i]) {
				return nil, false
			}
			last = out[i]
		}
		return out, last < b
	}
	for decimals := 0; decimals <= 17; decimals++ {
		out, ok := rising(func(i int) float64 {
			r, err := strconv.ParseFloat(strconv.FormatFloat(at(i), 'f', decimals, 64), 64)
			if err != nil {
				return math.NaN()
			}
			return r
		})
		if ok {
			return out, true
		}
	}
	return rising(at)
}

// RankChange is a rank that placing a ticket has to write.
type RankChange struct {
	Ticket *Ticket
	Rank   float64
}

// Place works out the ranks that put moved at index at of list, which is in
// CompareRank's order and doesn't hold moved. It changes as few as it can:
//
//   - nothing, when moved already sorts there as it is;
//   - moved's rank alone, when at is among the ranked tickets or just below them;
//   - below tickets without a rank, those above at get ranks too, since a
//     ticket without one can't sort above any other;
//   - with no room between two neighbours, the tickets down to at are numbered
//     again from 1.
func Place(list []*Ticket, moved *Ticket, at int) []RankChange {
	return PlaceAll(list, []*Ticket{moved}, at)
}

// PlaceAll is Place for several tickets, which land together at index at of
// list, in the order moved has them. list holds none of them.
func PlaceAll(list, moved []*Ticket, at int) []RankChange {
	if sortTogetherAt(list, moved, at) {
		return nil
	}
	ranked := rankedCount(list)
	if at >= ranked {
		last := 0.0
		if ranked > 0 {
			last = *list[ranked-1].Rank
		}
		var out []RankChange
		for _, t := range append(slices.Clone(list[ranked:at]), moved...) {
			next := math.Floor(last) + 1
			if next <= last { // too big for a float64 to count on from
				return renumber(list[:at], moved, at)
			}
			out = append(out, RankChange{t, next})
			last = next
		}
		return out
	}
	ranks, ok := ranksAbove(list, at, len(moved))
	if !ok {
		return renumber(list[:ranked], moved, at)
	}
	var out []RankChange
	for i, t := range moved {
		if t.Rank == nil || *t.Rank != ranks[i] {
			out = append(out, RankChange{t, ranks[i]})
		}
	}
	return out
}

// PlaceAtTop works out the ranks that put moved at the top of list, in the order
// moved has them. Those already there, from the first down, change nothing.
func PlaceAtTop(list, moved []*Ticket) []RankChange {
	all := merged(list, moved)
	kept := 0
	for kept < len(moved) && all[kept] == moved[kept] {
		kept++
	}
	if kept == len(moved) {
		return nil
	}
	return PlaceAll(without(all, moved[kept:]), moved[kept:], kept)
}

// PlaceAtBottom works out the ranks that put moved at the bottom of list, in the
// order moved has them. Those already there, from the last up, change nothing.
func PlaceAtBottom(list, moved []*Ticket) []RankChange {
	all := merged(list, moved)
	kept := 0
	for kept < len(moved) && all[len(all)-1-kept] == moved[len(moved)-1-kept] {
		kept++
	}
	if kept == len(moved) {
		return nil
	}
	rest := moved[:len(moved)-kept]
	others := without(all, rest)
	return PlaceAll(others, rest, len(others)-kept)
}

// merged is list and moved together, in CompareRank's order.
func merged(list, moved []*Ticket) []*Ticket {
	all := slices.Concat(list, moved)
	slices.SortFunc(all, CompareRank)
	return all
}

// without is list without the tickets in gone.
func without(list, gone []*Ticket) []*Ticket {
	return slices.DeleteFunc(slices.Clone(list), func(t *Ticket) bool { return slices.Contains(gone, t) })
}

// ranksAbove is n rising ranks that sort just above the ticket at index at of
// list, which has a rank, and below the one before it: whole numbers on top of
// the list, and else between the two. ok is false when there's no room.
func ranksAbove(list []*Ticket, at, n int) (ranks []float64, ok bool) {
	if at > 0 {
		return spread(*list[at-1].Rank, *list[at].Rank, n)
	}
	first := *list[0].Rank
	top := math.Ceil(first) - 1
	ranks = make([]float64, n)
	for i := range ranks {
		ranks[i] = top - float64(n-1-i)
		if ranks[i] >= first || (i > 0 && ranks[i] <= ranks[i-1]) {
			return nil, false
		}
	}
	return ranks, true
}

// BelowRanked is where a ticket dropped with no place chosen goes in list: a
// ranked one just below the ranked tickets, and one without a rank where its
// ID puts it, so it needs no rank.
func BelowRanked(list []*Ticket, moved *Ticket) int {
	if moved.Rank == nil {
		return sortsAt(list, moved)
	}
	return rankedCount(list)
}

// sortsAt is the index moved sorts at in list, as it is.
func sortsAt(list []*Ticket, moved *Ticket) int {
	if i := slices.IndexFunc(list, func(t *Ticket) bool { return CompareRank(moved, t) < 0 }); i >= 0 {
		return i
	}
	return len(list)
}

// rankedCount is how many tickets in list have a rank. They come first.
func rankedCount(list []*Ticket) int {
	if i := slices.IndexFunc(list, func(t *Ticket) bool { return t.Rank == nil }); i >= 0 {
		return i
	}
	return len(list)
}

// sortTogetherAt says whether moved, as they are, already sort at index at of
// list, in that order.
func sortTogetherAt(list, moved []*Ticket, at int) bool {
	if at > 0 && CompareRank(list[at-1], moved[0]) > 0 {
		return false
	}
	for i := 1; i < len(moved); i++ {
		if CompareRank(moved[i-1], moved[i]) > 0 {
			return false
		}
	}
	return at >= len(list) || CompareRank(moved[len(moved)-1], list[at]) < 0
}

// renumber numbers list from 1, with moved at index at, and returns the ranks
// that change.
func renumber(list, moved []*Ticket, at int) []RankChange {
	var out []RankChange
	for i, t := range slices.Insert(slices.Clone(list), at, moved...) {
		if rank := float64(i + 1); t.Rank == nil || *t.Rank != rank {
			out = append(out, RankChange{t, rank})
		}
	}
	return out
}
