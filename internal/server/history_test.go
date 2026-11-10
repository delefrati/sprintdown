package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"sprintdown/internal/history"
	"sprintdown/internal/testrepo"
)

func TestHistoryShowsAMove(t *testing.T) {
	e := setupMove(t, nil)
	if code, res := e.move(t, "SPD-1", `{"field":"status","from":"todo","to":"done"}`); code != 200 {
		t.Fatalf("move: %d %+v", code, res)
	}
	head := testrepo.Git(t, e.bare, "rev-parse", "main")

	res, body := get(t, e.ts.URL+"/api/history")
	var h history.History
	if err := json.Unmarshal(body, &h); err != nil || res.StatusCode != 200 {
		t.Fatalf("status %d: %v: %s", res.StatusCode, err, body)
	}
	tk := h.Of("tickets/SPD-1.md")
	if tk == nil || len(tk.Events) != 2 {
		t.Fatalf("SPD-1's history: %+v", tk)
	}
	last := tk.Events[1]
	if last.Commit != head || last.Kind != history.Changed || len(last.Changes) != 1 ||
		last.Changes[0] != (history.Change{Field: "status", From: "todo", To: "done"}) {
		t.Errorf("last event %+v, want status todo → done at %s", last, head)
	}

	// The ETag is the commit, so an unchanged history is a 304.
	if res, _ := get(t, e.ts.URL+"/api/history", "If-None-Match", res.Header.Get("ETag")); res.StatusCode != http.StatusNotModified {
		t.Errorf("same ETag: status %d, want 304", res.StatusCode)
	}

	// The ticket page has the ticket's own history.
	_, body = get(t, e.ts.URL+"/api/tickets/SPD-1")
	var page struct {
		History      []history.Event `json:"history"`
		HistoryError string          `json:"history_error"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatal(err)
	}
	if len(page.History) != 2 || page.History[1].Commit != head || page.HistoryError != "" {
		t.Errorf("ticket page history %+v, error %q", page.History, page.HistoryError)
	}
}

func TestHistoryIsWalkedAgainOnlyWhenHeadMoves(t *testing.T) {
	e := setupMove(t, nil)
	st, _, _ := e.s.current()
	first, err := e.s.history(st)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := e.s.history(st); again != first {
		t.Error("walked again with HEAD unchanged")
	}
	if code, _ := e.move(t, "SPD-2", `{"field":"sprint","from":"1","to":"backlog"}`); code != 200 {
		t.Fatalf("move: %d", code)
	}
	st, _, _ = e.s.current()
	moved, err := e.s.history(st)
	if err != nil || moved == first || moved.Head == first.Head {
		t.Fatalf("after a move: %v, same history: %v", err, moved == first)
	}

	// Brought up to date from the cached one, it's what a full walk gives.
	full, err := history.Load(st.cfg.Repo, st.cfg.TicketsDir, moved.Head, st.cfg.IDRegexp)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(moved)
	want, _ := json.Marshal(full)
	if string(got) != string(want) {
		t.Errorf("after a move:\ngot  %s\nwant %s", got, want)
	}
}

func TestNoHistoryWithoutGit(t *testing.T) {
	testrepo.IsolateGit(t)
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	_, ts := start(t, r.Dir, "2026-11-10")
	if res, body := get(t, ts.URL+"/api/history"); res.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(body), "no history") {
		t.Errorf("/api/history: status %d, body %s", res.StatusCode, body)
	}
	res, body := get(t, ts.URL+"/api/tickets/SPD-1")
	if res.StatusCode != 200 || !strings.Contains(string(body), `"history":[]`) || !strings.Contains(string(body), `"history_error":"worktree: git rev-parse HEAD`) {
		t.Errorf("ticket page: status %d, body %s", res.StatusCode, body)
	}
}
