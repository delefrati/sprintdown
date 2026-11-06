package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
	"sprintdown/internal/tickets"
)

// placeAll posts an action on several cards and decodes the answer.
func (e *moveEnv) placeAll(t *testing.T, body string) (int, moveResponse) {
	t.Helper()
	res, data := doBody(t, "POST", e.ts.URL+"/api/tickets/place", strings.NewReader(body))
	var out moveResponse
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return res.StatusCode, out
}

// card is one card of a placeAll body, as the page shows it.
func card(id, status, sprint, rank, toStatus, toSprint string) string {
	return `{"id":"` + id + `","from":{"status":"` + status + `","sprint":"` + sprint + `","rank":` + rank + `},` +
		`"to":{"status":"` + toStatus + `","sprint":"` + toSprint + `"}}`
}

// allBody is a placeAll body: the cards, then the rest of it.
func allBody(rest string, cards ...string) string {
	return `{"cards":[` + strings.Join(cards, ",") + `],` + rest + `}`
}

// order is the board's IDs of this status in this sprint, in the list's order.
func (e *moveEnv) order(t *testing.T, sprint, status string) []string {
	t.Helper()
	var list []*tickets.Ticket
	for _, tk := range board(t, e.ts).Tickets {
		if tk.Sprint == sprint && (status == "" || tk.Status == status) {
			list = append(list, &tickets.Ticket{ID: tk.ID, Path: tk.Path, Rank: tk.Rank})
		}
	}
	slices.SortFunc(list, tickets.CompareRank)
	ids := make([]string, len(list))
	for i, tk := range list {
		ids[i] = tk.ID
	}
	return ids
}

func wantIDs(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

func (e *moveEnv) commitCount(t *testing.T, since string) string {
	t.Helper()
	return testrepo.Git(t, e.bare, "rev-list", "--count", since+"..main")
}

// The ticket's Done when: three cards dragged to another column make one commit
// that moves all three, and they stay together in that order, as files, so on
// another clone too. The order they came in wins over the order they sorted in.
func TestPlaceAllInAnotherColumn(t *testing.T) {
	e := setupList(t,
		rankedTicket("SPD-3", "todo", "1", "1"), rankedTicket("SPD-4", "todo", "1", "2"), rankedTicket("SPD-5", "todo", "1", "3"),
		rankedTicket("SPD-6", "done", "1", "1"), rankedTicket("SPD-7", "done", "1", "2"))
	head := testrepo.Git(t, e.bare, "rev-parse", "main")

	code, res := e.placeAll(t, allBody(`"list":"column","after":"SPD-6","before":"SPD-7"`,
		card("SPD-5", "todo", "1", "3", "done", "1"),
		card("SPD-3", "todo", "1", "1", "done", "1"),
		card("SPD-4", "todo", "1", "2", "done", "1")))
	if code != 200 || !res.Pushed || res.Error != "" || res.Commit == "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := e.commitCount(t, head); got != "1" {
		t.Errorf("%s commits, want 1", got)
	}
	wantIDs(t, "done", e.order(t, "1", "done"), "SPD-6", "SPD-5", "SPD-3", "SPD-4", "SPD-7")
	wantIDs(t, "todo", e.order(t, "1", "todo"))

	subject, files := e.lastCommit(t)
	if subject != "SPD-5, SPD-3, SPD-4: move together" {
		t.Errorf("subject %q", subject)
	}
	if want := "2 2 tickets/SPD-3.md\n2 2 tickets/SPD-4.md\n2 2 tickets/SPD-5.md"; files != want {
		t.Errorf("commit changes:\n%s\nwant:\n%s", files, want)
	}
	body := testrepo.Git(t, e.bare, "log", "-1", "--format=%b", "main")
	if !strings.Contains(body, "SPD-5: status todo → done, rank 3 → 1.2") || !strings.Contains(body, "SPD-4: status todo → done, rank 2 → 1.8") {
		t.Errorf("message body:\n%s", body)
	}

	// Another clone reads the same order from the files.
	other := testrepo.Git(t, e.bare, "show", "main:tickets/SPD-3.md")
	if !strings.Contains(other, "status: done") || !strings.Contains(other, "rank: 1.5") {
		t.Errorf("SPD-3 on the remote:\n%s", other)
	}
}

// Each ticket's history shows its own change from the one commit, which is what
// the charts are drawn from.
func TestHistoryShowsEachTicketOfOneCommit(t *testing.T) {
	e := setupList(t, ticket("SPD-3", "todo", "1"), ticket("SPD-4", "todo", "1"), ticket("SPD-5", "todo", "1"))
	code, res := e.placeAll(t, allBody(`"list":"column"`,
		card("SPD-3", "todo", "1", "null", "done", "1"),
		card("SPD-4", "todo", "1", "null", "done", "1"),
		card("SPD-5", "todo", "1", "null", "done", "1")))
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	_, data := do(t, "GET", e.ts.URL+"/api/history")
	var h struct {
		Tickets []struct {
			ID     string `json:"id"`
			Events []struct {
				Commit  string `json:"commit"`
				Changes []struct {
					Field string `json:"field"`
					From  any    `json:"from"`
					To    any    `json:"to"`
				} `json:"changes"`
			} `json:"events"`
		} `json:"tickets"`
	}
	if err := json.Unmarshal([]byte(data), &h); err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, tk := range h.Tickets {
		ev := tk.Events[len(tk.Events)-1]
		if ev.Commit != res.Commit {
			continue
		}
		if len(ev.Changes) != 1 || ev.Changes[0].Field != "status" || ev.Changes[0].From != "todo" || ev.Changes[0].To != "done" {
			t.Errorf("%s changes %+v", tk.ID, ev.Changes)
		}
		found[tk.ID] = true
	}
	if len(found) != 3 {
		t.Errorf("the commit is in the history of %v, want all three", found)
	}
}

// Sent to a sprint, cards keep their status and go to the bottom of their column
// there, each column on its own. The cards above that need one get a rank.
func TestPlaceAllToASprintGoesToTheBottomOfEachColumn(t *testing.T) {
	e := setupList(t,
		rankedTicket("SPD-3", "todo", "1", "1"), ticket("SPD-4", "todo", "1"), ticket("SPD-5", "done", "1"),
		rankedTicket("SPD-6", "todo", "2", "1"), ticket("SPD-9", "todo", "2"), ticket("SPD-7", "done", "2"))
	code, res := e.placeAll(t, allBody(`"list":"column","at":"bottom"`,
		card("SPD-3", "todo", "1", "1", "todo", "2"),
		card("SPD-4", "todo", "1", "null", "todo", "2"),
		card("SPD-5", "done", "1", "null", "done", "2")))
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	wantIDs(t, "todo", e.order(t, "2", "todo"), "SPD-6", "SPD-1", "SPD-2", "SPD-9", "SPD-3", "SPD-4")
	wantIDs(t, "done", e.order(t, "2", "done"), "SPD-7", "SPD-5")
}

// The backlog is one list across its statuses.
func TestPlaceAllToTheBacklogIsOneList(t *testing.T) {
	e := setupList(t,
		ticket("SPD-3", "todo", "1"), ticket("SPD-4", "done", "1"),
		rankedTicket("SPD-5", "done", "backlog", "1"), rankedTicket("SPD-6", "todo", "backlog", "2"))
	code, res := e.placeAll(t, allBody(`"list":"sprint","at":"bottom"`,
		card("SPD-4", "done", "1", "null", "done", "backlog"),
		card("SPD-3", "todo", "1", "null", "todo", "backlog")))
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	wantIDs(t, "backlog", e.order(t, "backlog", ""), "SPD-5", "SPD-6", "SPD-4", "SPD-3")
	if !strings.Contains(e.remote(t, "tickets/SPD-4.md"), "status: done") {
		t.Error("SPD-4 lost its status")
	}
}

func TestPlaceAllAtTheEndsOfEachCardsOwnList(t *testing.T) {
	e := setupList(t,
		rankedTicket("SPD-3", "todo", "1", "1"), rankedTicket("SPD-4", "todo", "1", "2"), rankedTicket("SPD-5", "todo", "1", "3"),
		rankedTicket("SPD-6", "done", "1", "1"), rankedTicket("SPD-7", "done", "1", "2"))
	stay := func(id, status, rank string) string { return card(id, status, "1", rank, status, "1") }

	if code, res := e.placeAll(t, allBody(`"list":"column","at":"top"`, stay("SPD-5", "todo", "3"), stay("SPD-7", "done", "2"))); code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	wantIDs(t, "todo", e.order(t, "1", "todo"), "SPD-5", "SPD-3", "SPD-4")
	wantIDs(t, "done", e.order(t, "1", "done"), "SPD-7", "SPD-6")

	if code, res := e.placeAll(t, allBody(`"list":"column","at":"bottom"`, stay("SPD-5", "todo", "0"), stay("SPD-3", "todo", "1"))); code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	wantIDs(t, "todo", e.order(t, "1", "todo"), "SPD-4", "SPD-5", "SPD-3")
}

func TestPlaceAllWhereTheyAlreadyAreMakesNoCommit(t *testing.T) {
	e := setupList(t, rankedTicket("SPD-3", "todo", "1", "1"), rankedTicket("SPD-4", "todo", "1", "2"), rankedTicket("SPD-5", "todo", "1", "3"))
	log := e.remoteLog(t)
	code, res := e.placeAll(t, allBody(`"list":"column","at":"top"`, card("SPD-3", "todo", "1", "1", "todo", "1"), card("SPD-4", "todo", "1", "2", "todo", "1")))
	if code != 200 || res.Commit != "" || res.Error != "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	if e.remoteLog(t) != log {
		t.Error("the remote changed")
	}
}

func TestPlaceAllChangingOneTicketReadsAsOneMove(t *testing.T) {
	e := setupList(t, rankedTicket("SPD-3", "todo", "1", "1"), rankedTicket("SPD-4", "todo", "1", "2"))
	code, res := e.placeAll(t, allBody(`"list":"column","at":"top"`, card("SPD-3", "todo", "1", "1", "todo", "1"), card("SPD-4", "todo", "1", "2", "todo", "1")))
	if code != 200 || res.Commit != "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	code, res = e.placeAll(t, allBody(`"list":"column","at":"bottom"`, card("SPD-3", "todo", "1", "1", "todo", "1")))
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if subject, files := e.lastCommit(t); subject != "SPD-3: rank 1 → 3" || files != "1 1 tickets/SPD-3.md" {
		t.Errorf("commit %q changes %q", subject, files)
	}
}

// The ticket's Done when: a conflict on one card leaves all of them unchanged,
// and the answer names that card.
func TestPlaceAllConflictOnOneCardChangesNothing(t *testing.T) {
	e := setupList(t, ticket("SPD-3", "todo", "1"), ticket("SPD-4", "todo", "1"), ticket("SPD-5", "todo", "1"))
	e.pushFromElsewhere(t, ticket("SPD-4", "in-progress", "1"))
	log := e.remoteLog(t)
	code, res := e.placeAll(t, allBody(`"list":"column"`,
		card("SPD-3", "todo", "1", "null", "done", "1"),
		card("SPD-4", "todo", "1", "null", "done", "1"),
		card("SPD-5", "todo", "1", "null", "done", "1")))
	if code != http.StatusConflict || !strings.Contains(res.Error, "SPD-4 changed") || res.Ticket == nil || res.Ticket.ID != "SPD-4" {
		t.Fatalf("status %d: %+v", code, res)
	}
	if e.remoteLog(t) != log {
		t.Error("the remote changed")
	}
	if got := testrepo.Git(t, e.s.Worktree().Dir, "status", "--porcelain"); got != "" {
		t.Errorf("the worktree changed: %s", got)
	}
}

// One card's status can't be written: the checker's stop, or an edit that fails,
// puts every file back.
func TestCheckerStopsPlaceAllAndNamesTheCard(t *testing.T) {
	e := setupList(t, ticket("SPD-3", "todo", "1"), ticket("SPD-4", "todo", "1"))
	log := e.remoteLog(t)
	code, res := e.placeAll(t, allBody(`"list":"column"`,
		card("SPD-3", "todo", "1", "null", "todo", "2"),
		card("SPD-4", "todo", "1", "null", "doing", "1")))
	if code != http.StatusUnprocessableEntity || len(res.Problems) == 0 || !strings.HasPrefix(res.Error, "SPD-4: the move would break") {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := testrepo.Git(t, e.s.Worktree().Dir, "status", "--porcelain"); got != "" {
		t.Errorf("the worktree changed: %s", got)
	}
	if e.remoteLog(t) != log {
		t.Error("the remote changed")
	}
}

func TestPlaceAllOfACardChangedInTheClone(t *testing.T) {
	e := setupMove(t, nil)
	e.user.Ticket(ticket("SPD-2", "done", "1"))
	log := e.remoteLog(t)
	code, res := e.placeAll(t, allBody(`"list":"column","at":"bottom"`, card("SPD-1", "todo", "1", "null", "todo", "2"), card("SPD-2", "todo", "1", "null", "todo", "2")))
	if code != http.StatusConflict || !strings.Contains(res.Error, "SPD-2 is changed in your clone") {
		t.Fatalf("status %d: %+v", code, res)
	}
	if e.remoteLog(t) != log {
		t.Error("the remote changed")
	}
}

func TestPlaceAllThatWouldRankACardChangedInTheClone(t *testing.T) {
	e := setupList(t, ticket("SPD-3", "todo", "1"), ticket("SPD-4", "todo", "1"), ticket("SPD-5", "todo", "1"))
	e.user.Git("pull", "-q")
	e.user.Ticket(ticket("SPD-4", "done", "1"))
	code, res := e.placeAll(t, allBody(`"list":"column","at":"bottom"`, card("SPD-3", "todo", "1", "null", "todo", "1")))
	if code != http.StatusConflict || !strings.Contains(res.Error, "SPD-4 is changed in your clone") {
		t.Fatalf("status %d: %+v", code, res)
	}
}

func TestPlaceAllWithNeighboursThatMovedIsAConflict(t *testing.T) {
	e := setupList(t, ticket("SPD-3", "todo", "1"), ticket("SPD-4", "done", "1"))
	code, res := e.placeAll(t, allBody(`"list":"column","after":"SPD-4"`, card("SPD-3", "todo", "1", "null", "todo", "1")))
	if code != http.StatusConflict || !strings.Contains(res.Error, "SPD-4 isn't in that list any more") {
		t.Fatalf("status %d: %+v", code, res)
	}
}

func TestBadPlaceAlls(t *testing.T) {
	e := setupMove(t, nil)
	one := card("SPD-1", "todo", "1", "null", "todo", "1")
	two := card("SPD-2", "todo", "1", "null", "done", "1")
	for _, body := range []string{
		`{}`,
		`{"cards":[],"list":"column"}`,
		allBody(`"list":"row"`, one),
		allBody(`"list":"column","at":"middle"`, one),
		allBody(`"list":"column","at":"top","after":"SPD-2"`, one),
		allBody(`"list":"column","after":"SPD-2","before":"SPD-2"`, one),
		allBody(`"list":"column","after":"SPD-1"`, one),
		allBody(`"list":"column"`, one, one),
		allBody(`"list":"column","after":"SPD-9"`, one, two),
		allBody(`"list":"column"`, card("", "todo", "1", "null", "todo", "1")),
		allBody(`"list":"column"`, card("SPD-1", "todo", "1", "null", "", "1")),
		allBody(`"list":"column"`, card("SPD-1", "todo", "1", "null", "todo", "soon")),
		allBody(`"list":"column","rank":3`, one),
	} {
		if code, res := e.placeAll(t, body); code != http.StatusBadRequest {
			t.Errorf("%s: status %d: %+v", body, code, res)
		}
	}
	if code, res := e.placeAll(t, allBody(`"list":"column"`, one, card("SPD-99", "todo", "1", "null", "todo", "1"))); code != http.StatusNotFound || !strings.Contains(res.Error, "SPD-99") {
		t.Errorf("no such ticket: status %d: %+v", code, res)
	}
}
