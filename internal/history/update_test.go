package history

import (
	"encoding/json"
	"testing"

	"sprintdown/internal/testrepo"
)

func update(t *testing.T, prev *History, r *testrepo.Repo) *History {
	t.Helper()
	h, err := Update(prev, r.Dir, "tickets", r.Git("rev-parse", "HEAD"), spdID)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func asJSON(t *testing.T, h *History) string {
	t.Helper()
	b, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// sameAsLoad checks that h is the history a full walk up to h.Head gives.
func sameAsLoad(t *testing.T, r *testrepo.Repo, h *History) {
	t.Helper()
	full, err := Load(r.Dir, "tickets", h.Head, spdID)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := asJSON(t, h), asJSON(t, full); got != want {
		t.Errorf("history at %s differs from a full walk:\ngot  %s\nwant %s", h.Head, got, want)
	}
}

// After a move, only the commits after the cached HEAD are walked, and the
// history is the one a full walk gives. Files carry on from where the cached
// walk left them: a misnamed ticket renamed, notes that become a ticket, a
// ticket deleted.
func TestUpdateWalksOnlyTheNewCommits(t *testing.T) {
	r := newRepo(t)
	r.WriteFile("tickets/spd-3.md", ticket("SPD-3", "todo", "1").Render())
	r.WriteFile("tickets/notes.md", "Just notes.\n")
	commitAll(r, "SPD-3, misnamed, and notes")
	r.Ticket(ticket("SPD-1", "in-progress", "1"))
	commitAll(r, "SPD-1: status todo → in-progress")
	cached := load(t, r)
	before := asJSON(t, cached)

	r.Ticket(ticket("SPD-1", "done", "1"))
	commitAll(r, "SPD-1: status in-progress → done")
	r.Git("mv", "tickets/spd-3.md", "tickets/SPD-3.md")
	r.WriteFile("tickets/notes.md", ticket("SPD-7", "todo", "backlog").Render())
	r.Git("rm", "-q", "tickets/SPD-2.md")
	commitAll(r, "rename SPD-3, notes become SPD-7, drop SPD-2")
	r.WriteFile("README.md", "# Not a ticket\n")
	commitAll(r, "readme")

	h := update(t, cached, r)
	if h.walked != 2 {
		t.Errorf("walked %d commits, want the 2 new ones that touched tickets", h.walked)
	}
	sameAsLoad(t, r, h)
	if asJSON(t, cached) != before {
		t.Error("Update changed the cached history")
	}
	if update(t, h, r) != h {
		t.Error("HEAD unchanged, but walked again")
	}
}

// Two updates from the same cached history, to two heads after it, each get
// their own history: neither sees the other's events.
func TestUpdatesFromOneCacheDontShareEvents(t *testing.T) {
	r := newRepo(t)
	cached := load(t, r)
	base := cached.Head

	r.Ticket(ticket("SPD-1", "review", "1"))
	commitAll(r, "SPD-1: status todo → review")
	a := update(t, cached, r)

	r.Git("checkout", "-q", "-b", "other", base)
	r.Ticket(ticket("SPD-1", "done", "1"))
	commitAll(r, "SPD-1: status todo → done")
	b := update(t, cached, r)

	if a.walked != 1 || b.walked != 1 {
		t.Errorf("walked %d and %d commits, want 1 each", a.walked, b.walked)
	}
	sameAsLoad(t, r, a)
	sameAsLoad(t, r, b)
}

// A HEAD that doesn't descend from the cached one along its first parents
// gets a full walk, and the same history a full walk gives.
func TestUpdateWalksEverythingWhenHeadDoesntFollowOn(t *testing.T) {
	setup := func(t *testing.T) (*testrepo.Repo, *History) {
		r := newRepo(t)
		r.Ticket(ticket("SPD-1", "review", "1"))
		commitAll(r, "SPD-1: status todo → review")
		r.Ticket(ticket("SPD-2", "todo", "1"))
		commitAll(r, "SPD-2: sprint backlog → 1")
		return r, load(t, r)
	}

	t.Run("force push", func(t *testing.T) {
		r, cached := setup(t)
		r.Git("reset", "-q", "--hard", "HEAD~1")
		r.Ticket(ticket("SPD-2", "done", "backlog"))
		commitAll(r, "SPD-2: status todo → done")
		h := update(t, cached, r)
		if h.walked != 3 {
			t.Errorf("walked %d commits, want all 3", h.walked)
		}
		sameAsLoad(t, r, h)
	})

	t.Run("reset back", func(t *testing.T) {
		r, cached := setup(t)
		r.Git("reset", "-q", "--hard", "HEAD~1")
		h := update(t, cached, r)
		if h.walked != 2 {
			t.Errorf("walked %d commits, want both", h.walked)
		}
		sameAsLoad(t, r, h)
	})

	t.Run("cached HEAD gone", func(t *testing.T) {
		r, cached := setup(t)
		gone := *cached
		gone.Head = "0123456789abcdef0123456789abcdef01234567"
		h := update(t, &gone, r)
		if h.walked != 3 {
			t.Errorf("walked %d commits, want all 3", h.walked)
		}
		sameAsLoad(t, r, h)
	})

	// The cached HEAD was a side branch, merged into the branch the board
	// follows: it's only the merge's second parent, so the full walk doesn't
	// go through it.
	t.Run("merged in as the second parent", func(t *testing.T) {
		r := newRepo(t)
		r.Git("checkout", "-q", "-b", "side")
		r.Ticket(ticket("SPD-1", "review", "1"))
		commitAll(r, "on the side")
		cached := load(t, r)
		r.Git("checkout", "-q", "main")
		r.Ticket(ticket("SPD-2", "todo", "1"))
		commitAll(r, "SPD-2: sprint backlog → 1")
		r.Git("merge", "-q", "--no-ff", "-m", "merge side", "side")
		h := update(t, cached, r)
		if h.walked != 3 {
			t.Errorf("walked %d commits, want all 3", h.walked)
		}
		sameAsLoad(t, r, h)
	})
}

// A merge into the branch the board follows, made on top of the cached HEAD,
// is walked as the one new commit it is.
func TestUpdateWalksAMergeOnTopAsOneCommit(t *testing.T) {
	r := newRepo(t)
	r.Git("checkout", "-q", "-b", "side")
	r.Ticket(ticket("SPD-1", "review", "1"))
	commitAll(r, "on the side")
	r.Ticket(ticket("SPD-1", "done", "1"))
	commitAll(r, "on the side again")
	r.Git("checkout", "-q", "main")
	cached := load(t, r)
	r.Git("merge", "-q", "--no-ff", "-m", "merge side", "side")
	h := update(t, cached, r)
	if h.walked != 1 {
		t.Errorf("walked %d commits, want the merge", h.walked)
	}
	sameAsLoad(t, r, h)
}
