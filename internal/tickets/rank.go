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
	if !(a < b) {
		return 0, false
	}
	mid := a + (b-a)/2
	for decimals := 0; decimals <= 17; decimals++ {
		r, err := strconv.ParseFloat(strconv.FormatFloat(mid, 'f', decimals, 64), 64)
		if err == nil && a < r && r < b {
			return r, true
		}
	}
	return mid, a < mid && mid < b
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
	if sortsAt(list, moved) == at {
		return nil
	}
	ranked := rankedCount(list)
	if at >= ranked {
		last := 0.0
		if ranked > 0 {
			last = *list[ranked-1].Rank
		}
		var out []RankChange
		for _, t := range append(slices.Clone(list[ranked:at]), moved) {
			next := math.Floor(last) + 1
			if next <= last { // too big for a float64 to count on from
				return renumber(list[:at], moved, at)
			}
			out = append(out, RankChange{t, next})
			last = next
		}
		return out
	}
	var rank float64
	var ok bool
	if at == 0 {
		first := *list[0].Rank
		rank = math.Ceil(first) - 1
		ok = rank < first
	} else {
		rank, ok = Between(*list[at-1].Rank, *list[at].Rank)
	}
	if ok {
		return []RankChange{{moved, rank}}
	}
	return renumber(list[:ranked], moved, at)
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

// renumber numbers list from 1, with moved at index at, and returns the ranks
// that change.
func renumber(list []*Ticket, moved *Ticket, at int) []RankChange {
	var out []RankChange
	for i, t := range slices.Insert(slices.Clone(list), at, moved) {
		if rank := float64(i + 1); t.Rank == nil || *t.Rank != rank {
			out = append(out, RankChange{t, rank})
		}
	}
	return out
}
