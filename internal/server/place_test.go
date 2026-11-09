package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// place posts a drop and decodes the answer.
func (e *moveEnv) place(t *testing.T, id, body string) (int, moveResponse) {
	t.Helper()
	res, data := doBody(t, "POST", e.ts.URL+"/api/tickets/"+id+"/place", strings.NewReader(body))
	var out moveResponse
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return res.StatusCode, out
}

// rankedTicket is a ticket with a rank, as written in its file.
func rankedTicket(id, status, sprint, rank string) testrepo.Ticket {
	tk := ticket(id, status, sprint)
	tk.Extra = []string{"rank: " + rank}
	return tk
}

// setupList adds tickets to setupMove's, which are in the way otherwise: it
// moves those two to sprint 2.
func setupList(t *testing.T, list ...testrepo.Ticket) *moveEnv {
	t.Helper()
	e := setupMove(t, nil)
	e.pushFromElsewhere(t, ticket("SPD-1", "todo", "2"))
	e.pushFromElsewhere(t, ticket("SPD-2", "todo", "2"))
	for _, tk := range list {
		e.pushFromElsewhere(t, tk)
	}
	return e
}

// dropBody is a drop in the same column of sprint 1, for a ticket as it's shown.
func dropBody(rank, after, before string) string {
	return `{"from":{"status":"todo","sprint":"1","rank":` + rank + `},"to":{"status":"todo","sprint":"1"},` +
		`"list":"column","after":"` + after + `","before":"` + before + `"}`
}

// lastCommit is the last commit on the remote: its subject, then each file it
// changes with the lines added and removed, as git numstat lists them.
func (e *moveEnv) lastCommit(t *testing.T) (subject, files string) {
	t.Helper()
	subject = testrepo.Git(t, e.bare, "log", "-1", "--format=%s", "main")
	files = testrepo.Git(t, e.bare, "show", "--numstat", "--format=", "main")
	return subject, strings.ReplaceAll(files, "\t", " ")
}

func (e *moveEnv) wantRank(t *testing.T, id, want string) {
	t.Helper()
	file := e.remote(t, "tickets/"+id+".md")
	if got := strings.Contains(file, "\nrank: "+want+"\n"); !got {
		t.Errorf("%s has no rank %s:\n%s", id, want, file)
	}
}

// The ticket's Done when: one drop, one commit, one line. It holds on another
// clone, since it's in the file.
func TestPlaceBetweenRankedCardsChangesOneLine(t *testing.T) {
	e := setupList(t, rankedTicket("SPD-3", "todo", "1", "1"), rankedTicket("SPD-4", "todo", "1", "2"), rankedTicket("SPD-5", "todo", "1", "3"))
	before := e.remote(t, "tickets/SPD-5.md")
	head := testrepo.Git(t, e.bare, "rev-parse", "main")

	code, res := e.place(t, "SPD-5", dropBody("3", "SPD-3", "SPD-4"))
	if code != 200 || !res.Pushed || res.Error != "" || res.Commit == "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	if res.Ticket == nil || res.Ticket.Rank == nil || *res.Ticket.Rank != 1.5 {
		t.Errorf("ticket %+v, want rank 1.5", res.Ticket)
	}
	if want := strings.Replace(before, "rank: 3", "rank: 1.5", 1); e.remote(t, "tickets/SPD-5.md") != want {
		t.Errorf("remote file:\n%s\nwant:\n%s", e.remote(t, "tickets/SPD-5.md"), want)
	}
	subject, files := e.lastCommit(t)
	if subject != "SPD-5: rank 3 → 1.5" || files != "1 1 tickets/SPD-5.md" {
		t.Errorf("commit %q changes %q", subject, files)
	}
	if got := testrepo.Git(t, e.bare, "rev-list", "--count", head+"..main"); got != "1" {
		t.Errorf("%s commits, want 1", got)
	}
	got := map[string]float64{}
	for _, tk := range board(t, e.ts).Tickets {
		if tk.Rank != nil {
			got[tk.ID] = *tk.Rank
		}
	}
	if got["SPD-5"] != 1.5 {
		t.Errorf("board has ranks %v", got)
	}
}

// No ticket has a rank yet: the first drop ranks the cards above it, in the one
// commit, so the card lands where it was dropped.
func TestPlaceBelowUnrankedCardsRanksThemToo(t *testing.T) {
	e := setupList(t, ticket("SPD-3", "todo", "1"), ticket("SPD-4", "todo", "1"), ticket("SPD-5", "todo", "1"), ticket("SPD-6", "todo", "1"))
	head := testrepo.Git(t, e.bare, "rev-parse", "main")

	if code, res := e.place(t, "SPD-6", dropBody("null", "SPD-4", "SPD-5")); code != 200 || !res.Pushed {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantRank(t, "SPD-3", "1")
	e.wantRank(t, "SPD-4", "2")
	e.wantRank(t, "SPD-6", "3")
	if strings.Contains(e.remote(t, "tickets/SPD-5.md"), "rank:") {
		t.Error("SPD-5, below the drop, got a rank")
	}
	subject, files := e.lastCommit(t)
	if subject != "SPD-6: rank none → 3, ranks SPD-3, SPD-4" {
		t.Errorf("commit %q", subject)
	}
	if want := "1 0 tickets/SPD-3.md\n1 0 tickets/SPD-4.md\n1 0 tickets/SPD-6.md"; files != want {
		t.Errorf("commit changes:\n%s\nwant:\n%s", files, want)
	}
	if got := testrepo.Git(t, e.bare, "rev-list", "--count", head+"..main"); got != "1" {
		t.Errorf("%s commits, want 1", got)
	}

	// Now that the order exists, the next drop takes one line.
	if code, res := e.place(t, "SPD-5", dropBody("null", "", "SPD-3")); code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	subject, files = e.lastCommit(t)
	if subject != "SPD-5: rank none → 0" || files != "1 0 tickets/SPD-5.md" {
		t.Errorf("commit %q changes %q", subject, files)
	}
}

func TestPlaceOnTopOfUnrankedCardsChangesOneLine(t *testing.T) {
	e := setupList(t, ticket("SPD-3", "todo", "1"), ticket("SPD-4", "todo", "1"))
	if code, res := e.place(t, "SPD-4", dropBody("null", "", "SPD-3")); code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if subject, files := e.lastCommit(t); subject != "SPD-4: rank none → 1" || files != "1 0 tickets/SPD-4.md" {
		t.Errorf("commit %q changes %q", subject, files)
	}
}

// Another column at a chosen place: its status and its rank, in one commit.
func TestPlaceInAnotherColumn(t *testing.T) {
	e := setupList(t, ticket("SPD-3", "todo", "1"), rankedTicket("SPD-4", "done", "1", "1"), rankedTicket("SPD-5", "done", "1", "2"))
	code, res := e.place(t, "SPD-3", `{"from":{"status":"todo","sprint":"1","rank":null},"to":{"status":"done","sprint":"1"},"list":"column","after":"SPD-4","before":"SPD-5"}`)
	if code != 200 || res.Ticket.Status != "done" {
		t.Fatalf("status %d: %+v", code, res)
	}
	if subject, files := e.lastCommit(t); subject != "SPD-3: status todo → done, rank none → 1.5" || files != "2 1 tickets/SPD-3.md" {
		t.Errorf("commit %q changes %q", subject, files)
	}
}

// A move to a column where the card's ID already puts it is the plain move it
// always was, with no rank on any card.
func TestPlaceWhereItsIDPutsItTakesNoRank(t *testing.T) {
	e := setupList(t, ticket("SPD-3", "todo", "1"), ticket("SPD-4", "done", "1"), ticket("SPD-5", "done", "1"), ticket("SPD-9", "todo", "1"))
	code, res := e.place(t, "SPD-9", `{"from":{"status":"todo","sprint":"1","rank":null},"to":{"status":"done","sprint":"1"},"list":"column","after":"SPD-5","before":""}`)
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if subject, files := e.lastCommit(t); subject != "SPD-9: status todo → done" || files != "1 1 tickets/SPD-9.md" {
		t.Errorf("commit %q changes %q", subject, files)
	}
}

// Dropped on a sprint, no place is chosen: a ranked card goes below the ranked
// ones there, and an unranked one needs no rank.
func TestPlaceInAnotherSprint(t *testing.T) {
	e := setupList(t, rankedTicket("SPD-3", "todo", "1", "1"), ticket("SPD-4", "todo", "1"), rankedTicket("SPD-5", "todo", "2", "7"))
	body := func(rank string) string {
		return `{"from":{"status":"todo","sprint":"1","rank":` + rank + `},"to":{"status":"todo","sprint":"2"},"list":"column","after":"","before":""}`
	}
	if code, res := e.place(t, "SPD-3", body("1")); code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if subject, files := e.lastCommit(t); subject != "SPD-3: sprint 1 → 2, rank 1 → 8" || files != "2 2 tickets/SPD-3.md" {
		t.Errorf("commit %q changes %q", subject, files)
	}
	if code, res := e.place(t, "SPD-4", body("null")); code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if subject, files := e.lastCommit(t); subject != "SPD-4: sprint 1 → 2" || files != "1 1 tickets/SPD-4.md" {
		t.Errorf("commit %q changes %q", subject, files)
	}
}

// The Backlog page's list is the whole sprint, across statuses.
func TestPlaceInASprintsWholeList(t *testing.T) {
	e := setupList(t, rankedTicket("SPD-3", "todo", "backlog", "1"), rankedTicket("SPD-4", "done", "backlog", "2"), ticket("SPD-5", "todo", "backlog"))
	code, res := e.place(t, "SPD-5", `{"from":{"status":"todo","sprint":"backlog","rank":null},"to":{"status":"todo","sprint":"backlog"},"list":"sprint","after":"SPD-3","before":"SPD-4"}`)
	if code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantRank(t, "SPD-5", "1.5")
}

// Two cards with the same rank have no room between them, as after two people
// dropped cards in one gap. The list is numbered again, in one commit.
// A cancelled ticket isn't in any list, so a drop doesn't write a rank on it.
func TestPlaceLeavesCancelledTicketsOut(t *testing.T) {
	e := setupList(t, ticket("SPD-3", "todo", "backlog"), ticket("SPD-4", "cancelled", "backlog"), ticket("SPD-5", "todo", "backlog"))
	cancelled := e.remote(t, "tickets/SPD-4.md")

	code, res := e.place(t, "SPD-3", `{"from":{"status":"todo","sprint":"backlog","rank":null},"to":{"status":"todo","sprint":"backlog"},"list":"sprint","after":"SPD-5","before":""}`)
	if code != 200 || !res.Pushed {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantRank(t, "SPD-5", "1")
	e.wantRank(t, "SPD-3", "2")
	if got := e.remote(t, "tickets/SPD-4.md"); got != cancelled {
		t.Errorf("the cancelled ticket changed:\n%s", got)
	}

	// The page doesn't list one, so it can't be a neighbour.
	code, res = e.place(t, "SPD-5", `{"from":{"status":"todo","sprint":"backlog","rank":1},"to":{"status":"todo","sprint":"backlog"},"list":"sprint","after":"SPD-4","before":""}`)
	if code != http.StatusConflict || !strings.Contains(res.Error, "SPD-4 isn't in that list") {
		t.Errorf("status %d: %+v", code, res)
	}
}

// An epic ticket has no place in a list, as a cancelled one hasn't, wherever it
// says it is: a drop next to it leaves it without a rank.
func TestPlaceLeavesEpicTicketsOut(t *testing.T) {
	epic := func(id, sprint string) testrepo.Ticket {
		tk := ticket(id, "todo", sprint)
		tk.Extra = []string{"type: epic"}
		return tk
	}
	for _, sprint := range []string{"backlog", "1"} {
		t.Run(sprint, func(t *testing.T) {
			e := setupList(t, ticket("SPD-3", "todo", sprint), epic("SPD-4", sprint), ticket("SPD-5", "todo", sprint))
			before := e.remote(t, "tickets/SPD-4.md")
			from := `{"from":{"status":"todo","sprint":"` + sprint + `","rank":null},"to":{"status":"todo","sprint":"` + sprint + `"},"list":"sprint",`

			// Below SPD-5, which has no rank, so the cards above it get one.
			code, res := e.place(t, "SPD-3", from+`"after":"SPD-5","before":""}`)
			if code != 200 || !res.Pushed {
				t.Fatalf("status %d: %+v", code, res)
			}
			e.wantRank(t, "SPD-5", "1")
			e.wantRank(t, "SPD-3", "2")
			if got := e.remote(t, "tickets/SPD-4.md"); got != before {
				t.Errorf("the epic changed:\n%s", got)
			}

			// The page doesn't list one, so it can't be a neighbour.
			code, res = e.place(t, "SPD-5", `{"from":{"status":"todo","sprint":"`+sprint+`","rank":1},"to":{"status":"todo","sprint":"`+sprint+`"},"list":"sprint","after":"SPD-4","before":""}`)
			if code != http.StatusConflict || !strings.Contains(res.Error, "SPD-4 isn't in that list") {
				t.Errorf("status %d: %+v", code, res)
			}
		})
	}
}

func TestPlaceWithNoRoomNumbersTheListAgain(t *testing.T) {
	e := setupList(t, rankedTicket("SPD-3", "todo", "1", "1"), rankedTicket("SPD-4", "todo", "1", "1"), rankedTicket("SPD-5", "todo", "1", "1"), ticket("SPD-6", "todo", "1"))
	head := testrepo.Git(t, e.bare, "rev-parse", "main")
	code, res := e.place(t, "SPD-6", dropBody("null", "SPD-3", "SPD-4"))
	if code != 200 || !res.Pushed {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantRank(t, "SPD-3", "1")
	e.wantRank(t, "SPD-6", "2")
	e.wantRank(t, "SPD-4", "3")
	e.wantRank(t, "SPD-5", "4")
	if subject, files := e.lastCommit(t); subject != "SPD-6: rank none → 2, ranks SPD-4, SPD-5" ||
		files != "1 1 tickets/SPD-4.md\n1 1 tickets/SPD-5.md\n1 0 tickets/SPD-6.md" {
		t.Errorf("commit %q changes:\n%s", subject, files)
	}
	if got := testrepo.Git(t, e.bare, "rev-list", "--count", head+"..main"); got != "1" {
		t.Errorf("%s commits, want 1", got)
	}
}

// Two people reorder at once. The second page's rank is out of date.
func TestPlaceOfAReorderedCardIsAConflict(t *testing.T) {
	e := setupList(t, rankedTicket("SPD-3", "todo", "1", "1"), rankedTicket("SPD-4", "todo", "1", "2"), rankedTicket("SPD-5", "todo", "1", "3"))
	e.pushFromElsewhere(t, rankedTicket("SPD-5", "todo", "1", "0"))
	log := e.remoteLog(t)

	code, res := e.place(t, "SPD-5", dropBody("3", "SPD-3", "SPD-4"))
	if code != http.StatusConflict || !strings.Contains(res.Error, "its rank is 0 now, not 3") {
		t.Fatalf("status %d: %+v", code, res)
	}
	if res.Ticket == nil || res.Ticket.Rank == nil || *res.Ticket.Rank != 0 {
		t.Errorf("ticket %+v, want the fresh one with rank 0", res.Ticket)
	}
	if e.remoteLog(t) != log {
		t.Error("the remote changed")
	}
}

// Two people reorder at once, and the other's push lands between this one's
// pull and push: as a move, it's set aside.
func TestPlaceThatLosesThePushRaceIsSetAside(t *testing.T) {
	e := setupList(t, rankedTicket("SPD-3", "todo", "1", "1"), rankedTicket("SPD-4", "todo", "1", "2"), rankedTicket("SPD-5", "todo", "1", "3"))
	e.s.beforePush = func() {
		e.s.beforePush = nil
		e.pushFromElsewhere(t, rankedTicket("SPD-5", "todo", "1", "0"))
	}
	code, res := e.place(t, "SPD-5", dropBody("3", "SPD-3", "SPD-4"))
	if code != http.StatusConflict || res.Pushed || res.SetAside == "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantRank(t, "SPD-5", "0")
	if got := e.user.Git("log", "-1", "--format=%s", res.SetAside); got != "SPD-5: rank 3 → 1.5" {
		t.Errorf("%s keeps %q", res.SetAside, got)
	}
	// Reorders work again.
	if code, res := e.place(t, "SPD-5", dropBody("0", "SPD-3", "SPD-4")); code != 200 || !res.Pushed {
		t.Errorf("next: status %d: %+v", code, res)
	}
}

// A push race that changes several files is all or nothing too.
func TestPlaceOfSeveralFilesThatLosesThePushRaceIsSetAside(t *testing.T) {
	e := setupList(t, ticket("SPD-3", "todo", "1"), ticket("SPD-4", "todo", "1"), ticket("SPD-5", "todo", "1"))
	e.s.beforePush = func() {
		e.s.beforePush = nil
		e.pushFromElsewhere(t, rankedTicket("SPD-3", "todo", "1", "9"))
	}
	code, res := e.place(t, "SPD-5", dropBody("null", "SPD-3", "SPD-4"))
	if code != http.StatusConflict || res.SetAside == "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantRank(t, "SPD-3", "9")
	if strings.Contains(e.remote(t, "tickets/SPD-5.md"), "rank:") {
		t.Error("SPD-5 got a rank, though the commit was set aside")
	}
}

// Two people drop different cards in one gap: no file conflicts. The second's
// rank comes from the tickets after its pull, so it isn't the same rank.
func TestPlaceWorksOutTheRankAfterThePull(t *testing.T) {
	e := setupList(t, rankedTicket("SPD-3", "todo", "1", "1"), rankedTicket("SPD-4", "todo", "1", "2"), rankedTicket("SPD-5", "todo", "1", "3"), rankedTicket("SPD-6", "todo", "1", "4"))
	if code, res := e.place(t, "SPD-5", dropBody("3", "SPD-3", "SPD-4")); code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if code, res := e.place(t, "SPD-6", dropBody("4", "SPD-3", "SPD-4")); code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantRank(t, "SPD-5", "1.5")
	e.wantRank(t, "SPD-6", "1.2")
}

func TestPlaceWithNeighboursThatMovedIsAConflict(t *testing.T) {
	e := setupList(t, rankedTicket("SPD-3", "todo", "1", "1"), rankedTicket("SPD-4", "done", "1", "2"), rankedTicket("SPD-5", "todo", "1", "3"), rankedTicket("SPD-6", "todo", "1", "4"))
	log := e.remoteLog(t)
	for _, c := range []struct{ body, why string }{
		{dropBody("3", "SPD-4", ""), "SPD-4 isn't in that list any more"},
		{dropBody("3", "", "SPD-4"), "SPD-4 isn't in that list any more"},
		{dropBody("3", "SPD-6", "SPD-3"), "SPD-6 isn't above SPD-3 any more"},
	} {
		code, res := e.place(t, "SPD-5", c.body)
		if code != http.StatusConflict || !strings.Contains(res.Error, c.why) || res.Ticket == nil {
			t.Errorf("%s: status %d: %+v", c.body, code, res)
		}
	}
	if e.remoteLog(t) != log {
		t.Error("the remote changed")
	}
}

// A hidden card between the neighbours stays where it is: the card goes right
// below the one the page showed above it.
func TestPlaceWithAHiddenCardBetweenTheNeighbours(t *testing.T) {
	e := setupList(t, rankedTicket("SPD-3", "todo", "1", "1"), rankedTicket("SPD-4", "todo", "1", "2"), rankedTicket("SPD-5", "todo", "1", "3"), rankedTicket("SPD-6", "todo", "1", "4"))
	if code, res := e.place(t, "SPD-6", dropBody("4", "SPD-3", "SPD-5")); code != 200 {
		t.Fatalf("status %d: %+v", code, res)
	}
	e.wantRank(t, "SPD-6", "1.5")
}

func TestPlaceWhereItAlreadyIsMakesNoCommit(t *testing.T) {
	e := setupList(t, rankedTicket("SPD-3", "todo", "1", "1"), rankedTicket("SPD-4", "todo", "1", "2"), rankedTicket("SPD-5", "todo", "1", "3"))
	log := e.remoteLog(t)
	code, res := e.place(t, "SPD-4", dropBody("2", "SPD-3", "SPD-5"))
	if code != 200 || res.Commit != "" || res.Ticket == nil || res.Error != "" {
		t.Fatalf("status %d: %+v", code, res)
	}
	if e.remoteLog(t) != log {
		t.Error("the remote changed")
	}
}

// The checker stops the drop, and every file goes back.
func TestCheckerStopsABadPlace(t *testing.T) {
	e := setupList(t, ticket("SPD-3", "todo", "1"), ticket("SPD-4", "doing", "1"))
	log := e.remoteLog(t)
	code, res := e.place(t, "SPD-3", `{"from":{"status":"todo","sprint":"1","rank":null},"to":{"status":"doing","sprint":"1"},"list":"column","after":"SPD-4","before":""}`)
	if code != http.StatusUnprocessableEntity || len(res.Problems) == 0 {
		t.Fatalf("status %d: %+v", code, res)
	}
	if got := testrepo.Git(t, e.s.Worktree().Dir, "status", "--porcelain"); got != "" {
		t.Errorf("the worktree changed: %s", got)
	}
	if e.remoteLog(t) != log {
		t.Error("the remote changed")
	}
}

// Ranking a card above the drop would race with the clone's edit of that card,
// just as moving it would.
func TestPlaceThatWouldRankACardChangedInTheClone(t *testing.T) {
	e := setupMove(t, nil)
	e.user.Ticket(ticket("SPD-2", "done", "1"))
	log := e.remoteLog(t)
	code, res := e.place(t, "SPD-1", dropBody("null", "SPD-2", ""))
	if code != http.StatusConflict || !strings.Contains(res.Error, "SPD-2 is changed in your clone") {
		t.Fatalf("status %d: %+v", code, res)
	}
	if e.remoteLog(t) != log {
		t.Error("the remote changed")
	}
	if got := testrepo.Git(t, e.s.Worktree().Dir, "status", "--porcelain"); got != "" {
		t.Errorf("the worktree changed: %s", got)
	}
}

func TestPlaceOfACardChangedInTheClone(t *testing.T) {
	e := setupMove(t, nil)
	e.user.Ticket(ticket("SPD-1", "done", "1"))
	code, res := e.place(t, "SPD-1", dropBody("null", "SPD-2", ""))
	if code != http.StatusConflict || !strings.Contains(res.Error, "SPD-1 is changed in your clone") {
		t.Fatalf("status %d: %+v", code, res)
	}
}

func TestBadPlaces(t *testing.T) {
	e := setupMove(t, nil)
	for _, body := range []string{
		`{}`,
		`{"from":{"status":"todo","sprint":"1"},"to":{"status":"todo","sprint":"1"},"list":"row"}`,
		`{"from":{"status":"todo","sprint":"1"},"to":{"status":"","sprint":"1"},"list":"column"}`,
		`{"from":{"status":"todo","sprint":"1"},"to":{"status":"todo","sprint":"soon"},"list":"column"}`,
		`{"from":{"status":"todo","sprint":"1"},"to":{"status":"a\nb","sprint":"1"},"list":"column"}`,
		`{"from":{"status":"todo","sprint":"1"},"to":{"status":"todo","sprint":"1"},"list":"column","after":"SPD-1"}`,
		`{"from":{"status":"todo","sprint":"1"},"to":{"status":"todo","sprint":"1"},"list":"column","after":"SPD-2","before":"SPD-2"}`,
		`{"from":{"status":"todo","sprint":"1"},"to":{"status":"todo","sprint":"1"},"list":"column","rank":3}`,
	} {
		if code, res := e.place(t, "SPD-1", body); code != http.StatusBadRequest {
			t.Errorf("%s: status %d: %+v", body, code, res)
		}
	}
	if code, _ := e.place(t, "SPD-99", dropBody("null", "", "")); code != http.StatusNotFound {
		t.Errorf("no such ticket: status %d", code)
	}
}

// Each ticket's history shows its own part of the one commit.
func TestHistoryShowsAPlace(t *testing.T) {
	e := setupList(t, ticket("SPD-3", "done", "1"), ticket("SPD-4", "todo", "1"), ticket("SPD-5", "todo", "1"))
	code, res := e.place(t, "SPD-3", `{"from":{"status":"done","sprint":"1","rank":null},"to":{"status":"todo","sprint":"1"},"list":"column","after":"SPD-5","before":""}`)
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
				} `json:"changes"`
			} `json:"events"`
		} `json:"tickets"`
	}
	if err := json.Unmarshal([]byte(data), &h); err != nil {
		t.Fatal(err)
	}
	last := map[string]string{}
	for _, tk := range h.Tickets {
		ev := tk.Events[len(tk.Events)-1]
		if ev.Commit != res.Commit {
			continue
		}
		for _, c := range ev.Changes {
			last[tk.ID] += c.Field + " "
		}
	}
	for id, want := range map[string]string{"SPD-3": "status rank ", "SPD-4": "rank ", "SPD-5": "rank "} {
		if last[id] != want {
			t.Errorf("%s changed %q in the commit, want %q (all: %v)", id, last[id], want, last)
		}
	}
}
