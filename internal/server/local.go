package server

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"sprintdown/internal/check"
	"sprintdown/internal/config"
	"sprintdown/internal/tickets"
	"sprintdown/internal/worktree"
)

// The board shows the remote's branch, which is what the team sees and what
// moves are made against. Over it, it shows the user's own changes that
// aren't pushed yet, read from their clone, so it never contradicts their
// files: ticket files changed in the clone's working tree, staged or not, and
// in commits not pushed yet. Cards that differ show the clone's version,
// marked, and can't be moved. When the clone is on another branch, none of
// its changes show. Charts and history use only what's pushed.

// localView is what the user's clone has that the remote's branch doesn't.
type localView struct {
	// print says what it was read from: where the clone is and its ticket
	// files' sizes and times. It is read again when that changes.
	print string
	clone worktree.Clone
	// remote names the board's branch, such as origin/main, and branch the
	// one moves are made to, such as main. repo is where the board reads
	// it: the tickets repo in sprintdown's worktree.
	remote, branch, repo string
	// remoteName is the remote alone, such as origin, for the commands that
	// push a change.
	remoteName string
	// sync is what the Sync button can do (see syncable).
	sync cloneSync
	// changed maps the path of each ticket file the clone changed to how
	// the clone has it.
	changed map[string]localFile
	err     error
	// aside is what the refs that keep commits set aside hold, and asideErr
	// why they can't be listed. They're read from git each time, so they
	// cover every way commits get set aside, and last across restarts.
	aside    []setAsideJSON
	asideErr error
}

// localFile is a ticket file as the user's clone has it, and how the clone
// holds the change: committed, edited or new.
type localFile struct {
	how worktree.CloneChange
	// problems are what loading the clone's file found, such as bad YAML.
	problems []tickets.Problem
	data     []byte // nil when the clone deleted it
	// ticket is nil when it's deleted, isn't a ticket, or doesn't parse.
	ticket *tickets.Ticket
}

// onBranch says whether the clone is on the board's branch. Only then do its
// changes show.
func (v *localView) onBranch() bool {
	return v != nil && v.err == nil && v.clone.Branch == v.branch
}

// local reads the user's clone, or returns the last read when nothing in it
// changed since. It's nil while moves are off: the board then reads the clone
// itself.
func (s *Server) local(cfg *config.Config) *localView {
	s.mu.Lock()
	wt := s.wt
	s.mu.Unlock()
	if wt == nil {
		return nil
	}
	s.localMu.Lock()
	defer s.localMu.Unlock()

	v := &localView{remote: wt.Remote + "/" + wt.Branch, branch: wt.Branch, repo: wt.Repo, remoteName: wt.Remote}
	v.clone, v.err = wt.CloneState()
	cloneCfg := *cfg
	cloneCfg.Repo = wt.CloneDir()
	refs, asideErr := wt.AsideRefs()
	// While the clone is behind or ahead, what Sync can do also depends on its
	// uncommitted edits, anywhere in it (see syncable), so they're read too.
	var status string
	var statusErr error
	if v.err == nil && v.clone.Head != v.clone.Tracking {
		status, statusErr = wt.CloneStatus()
	}
	v.print = fmt.Sprintf("%+v %v\n%+v %v\n%s%q %v\n", v.clone, v.err, refs, asideErr, fingerprint(&cloneCfg), status, statusErr)
	if s.lastLocal != nil && s.lastLocal.print == v.print {
		return s.lastLocal
	}
	v.aside, v.asideErr = v.readAside(wt, refs), asideErr
	if v.err == nil {
		v.sync.blocked = v.notSyncable()
	}
	if v.onBranch() {
		v.changed, v.err = readChanged(wt, v.clone, cfg)
		if v.err == nil && v.sync.blocked == "" {
			// Only the Sync button depends on this, so an error only stops it.
			var err error
			if v.sync, err = syncable(wt, v.clone, cfg); err != nil {
				v.sync = cloneSync{blocked: "can't tell what the commits change: " + err.Error()}
			}
		}
		if v.err != nil {
			// Not kept, so the next call tries again: the error may not last,
			// and nothing in print would change when it's gone.
			v.err = fmt.Errorf("can't read the changes in %s: %w", wt.CloneDir(), v.err)
			return v
		}
	}
	if v.err != nil {
		v.err = fmt.Errorf("can't read where %s is: %w", wt.CloneDir(), v.err)
	}
	s.lastLocal = v
	return v
}

// readAside reads what refs keep, with the commands to get it back. The
// commands start by switching branch, as the clone may be on another one.
func (v *localView) readAside(wt *worktree.Worktree, refs []worktree.AsideRef) []setAsideJSON {
	var out []setAsideJSON
	remote, branch := shellArg(v.remoteName), shellArg(v.branch)
	for _, r := range refs {
		a := setAsideJSON{
			Ref: r.Name,
			GetBack: "git switch " + branch + " && git pull --ff-only " + remote + " " + branch +
				" && git cherry-pick " + shellArg(v.remote+".."+r.Name) + " && git push " + remote + " " + branch,
			Delete: "git update-ref -d " + shellArg(r.Name),
		}
		var err error
		if a.Commits, err = wt.AsideCommits(r.Name); err != nil {
			a.Error = strings.TrimSuffix(err.Error(), ".")
		}
		out = append(out, a)
	}
	return out
}

// readChanged reads the ticket files the clone changed, by path.
func readChanged(wt *worktree.Worktree, c worktree.Clone, cfg *config.Config) (map[string]localFile, error) {
	changes, err := wt.CloneChanges(c, cfg.TicketsDir)
	if err != nil {
		return nil, err
	}
	changed := map[string]localFile{}
	for _, how := range changes {
		rel := how.Path
		if !tickets.IsFile(rel, cfg.TicketsDir) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(wt.CloneDir(), filepath.FromSlash(rel)))
		switch {
		case errors.Is(err, os.ErrNotExist):
			changed[rel] = localFile{how: how}
		case err != nil:
			return nil, err
		default:
			t, problems := tickets.ParseFile(rel, data, cfg.IDRegexp)
			changed[rel] = localFile{how: how, data: data, ticket: t, problems: problems}
		}
	}
	return changed, nil
}

// shownTicket is a ticket as the board shows it.
type shownTicket struct {
	tickets.Ticket
	// mine says it shows as the clone has it. remote is then the remote's,
	// nil when it's only in the clone.
	mine   bool
	remote *tickets.Ticket
	// deleted says the clone deleted it, and unparsed that the clone's file
	// isn't a ticket that parses. It then shows as the remote has it.
	deleted, unparsed bool
	// held says how the clone holds the change, when it's marked.
	held held
}

// held is how the user's clone holds a ticket's change, and the commands, run
// in the clone, that push it or throw it away.
type held struct {
	kinds         []string // committed, edited or new
	push, discard string
}

// marked says it isn't as pushed in the user's clone.
func (t shownTicket) marked() bool {
	return t.mine || t.deleted || t.unparsed
}

// json is the ticket for the API, marked when it isn't as pushed.
func (t shownTicket) json() ticketJSON {
	j := toJSON(t.Ticket)
	if !t.marked() {
		return j
	}
	j.Local = &ticketLocalJSON{Deleted: t.deleted, Unparsed: t.unparsed, Kinds: t.held.kinds, Push: t.held.push, Discard: t.held.discard}
	if t.mine && t.remote != nil {
		r := toJSON(*t.remote)
		r.Body = ""
		j.Local.Remote = &r
	}
	return j
}

// shown is the board's tickets with the clone's changes over them: those the
// clone changed as the clone has them, in place, then those only in the
// clone.
func (v *localView) shown(remote []tickets.Ticket) []shownTicket {
	out := make([]shownTicket, 0, len(remote))
	if !v.onBranch() {
		for _, t := range remote {
			out = append(out, shownTicket{Ticket: t})
		}
		return out
	}
	seen := map[string]bool{}
	for i := range remote {
		seen[remote[i].Path] = true
		out = append(out, v.over(&remote[i]))
	}
	var added []string
	for p, f := range v.changed {
		if f.ticket != nil && !seen[p] {
			added = append(added, p)
		}
	}
	slices.Sort(added)
	for _, p := range added {
		out = append(out, shownTicket{Ticket: *v.changed[p].ticket, mine: true, held: v.held(v.changed[p])})
	}
	return out
}

// over is t, the remote's ticket, as the board shows it. A file the remote
// has the same, as when the change is pushed from elsewhere too, isn't
// marked. It compares the bytes, not the fields, since a move would change
// a line the clone may have changed in other ways, such as its comment.
func (v *localView) over(t *tickets.Ticket) shownTicket {
	if !v.onBranch() {
		return shownTicket{Ticket: *t}
	}
	f, ok := v.changed[t.Path]
	if !ok {
		return shownTicket{Ticket: *t}
	}
	if f.data != nil {
		pushed, err := os.ReadFile(filepath.Join(v.repo, filepath.FromSlash(t.Path)))
		if err == nil && bytes.Equal(f.data, pushed) {
			return shownTicket{Ticket: *t}
		}
	}
	switch {
	case f.data == nil:
		return shownTicket{Ticket: *t, deleted: true, held: v.held(f)}
	case f.ticket == nil:
		return shownTicket{Ticket: *t, unparsed: true, held: v.held(f)}
	}
	return shownTicket{Ticket: *f.ticket, mine: true, remote: t, held: v.held(f)}
}

// held says how the clone holds f's change, with the commands that push it,
// or throw away what isn't committed. They're run in the clone's tickets
// repo, where the file's path is f's. A commit not pushed has no discard
// command: undoing it is a reset, which the user picks themselves.
func (v *localView) held(f localFile) held {
	p := shellArg(f.how.Path)
	push := "git push " + shellArg(v.remoteName) + " " + shellArg(v.branch)
	var h held
	switch {
	case f.how.New:
		h.kinds = []string{"new"}
		h.push = "git add -- " + p + " && git commit -- " + p + " && " + push
		h.discard = "rm -- " + p
	case f.how.Edited:
		if f.how.Committed {
			h.kinds = append(h.kinds, "committed")
		}
		h.kinds = append(h.kinds, "edited")
		h.push = "git commit -- " + p + " && " + push
		h.discard = "git restore --staged --worktree -- " + p
	default:
		h.kinds = []string{"committed"}
		h.push = push
	}
	return h
}

// shellArg quotes s for a shell when it has anything but letters, digits
// and ./_-.
func shellArg(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789./_-") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// differs says why t, the remote's ticket, can't move: the clone changed it
// and hasn't pushed the change, or the clone can't be read, so that can't be
// told. It's "" when it can move.
func (v *localView) differs(t *tickets.Ticket) string {
	if v != nil && v.err != nil {
		return fmt.Sprintf("can't tell whether %s is changed in your clone, so it can't move: %v", t.ID, v.err)
	}
	if !v.over(t).marked() {
		return ""
	}
	return fmt.Sprintf("%s is changed in your clone and not pushed to %s. Commit and push the change, or discard it, then move it", t.ID, v.remote)
}

// json is the board's summary of the clone.
func (v *localView) json() *localJSON {
	if v == nil {
		return nil
	}
	out := &localJSON{Remote: v.remote, Branch: v.clone.Branch, OtherBranch: v.err == nil && !v.onBranch(), SetAside: v.aside}
	if v.asideErr != nil {
		out.SetAsideError = strings.TrimSuffix(v.asideErr.Error(), ".")
	}
	if v.err != nil {
		out.Error = strings.TrimSuffix(v.err.Error(), ".")
		return out
	}
	out.SyncCommit, out.SyncIn, out.SyncOut, out.SyncOther = v.sync.commit, v.sync.in, v.sync.out, v.sync.other
	out.SyncBlocked = v.sync.blocked
	return out
}

// problemJSON is a problem on the board. Local is set when it comes from a
// change in the user's clone that isn't pushed yet.
type problemJSON struct {
	tickets.Problem
	Local bool `json:"local,omitempty"`
}

// problems are the checker's problems for the tickets as the board shows
// them, shown: the remote's, with the clone's changes over them. For a file
// the clone changed, what loading it found is the clone's. A problem the
// remote's branch doesn't have comes from a change not pushed yet, and is
// marked so. Moves still check against the remote's branch.
func (v *localView) problems(st *state, shown []shownTicket) []problemJSON {
	mark := func(ps []tickets.Problem, local func(tickets.Problem) bool) []problemJSON {
		out := []problemJSON{}
		for _, p := range ps {
			out = append(out, problemJSON{Problem: p, Local: local(p)})
		}
		return out
	}
	if !v.onBranch() || len(v.changed) == 0 {
		return mark(st.problem, func(tickets.Problem) bool { return false })
	}
	b := tickets.Board{Sprints: st.board.Sprints}
	for _, t := range shown {
		b.Tickets = append(b.Tickets, t.Ticket)
	}
	for _, p := range st.board.Problems {
		if f, ok := v.changed[p.Path]; !ok || f.data == nil {
			b.Problems = append(b.Problems, p)
		}
	}
	for _, f := range v.changed {
		b.Problems = append(b.Problems, f.problems...)
	}
	return mark(check.Run(st.cfg, &b), func(p tickets.Problem) bool {
		return !slices.ContainsFunc(st.problem, func(q tickets.Problem) bool { return q.Path == p.Path && q.Msg == p.Msg })
	})
}

// cloneSync is what the Sync button can do with the user's clone, as of when
// the board read it.
type cloneSync struct {
	// commit is the clone's HEAD when the button can sync, and blocked why it
	// can't. Both are "" when the clone is level with the remote's branch.
	commit, blocked string
	// in and out are the commits the clone hasn't pulled and hasn't pushed.
	// other is how many files outside the tickets dir the commits coming in
	// change, as a pull moves the whole branch.
	in, out, other int
}

// notSyncable says what stops the button whatever the clone's commits are, or
// "" when nothing does. A rebase comes first, since HEAD is detached during one.
func (v *localView) notSyncable() string {
	switch {
	case v.clone.InProgress != "":
		return "a " + v.clone.InProgress + " is in progress in your clone"
	case v.clone.Branch == "":
		return "your clone's HEAD is detached, not on " + v.branch
	case v.clone.Branch != v.branch:
		return "your clone is on " + v.clone.Branch + ", not " + v.branch
	}
	return ""
}

// syncable says what the button can do for a clone that's on the board's
// branch, with no merge or rebase in progress. It can when every commit not
// pushed yet changes only files in the tickets dir, so what goes out is nothing
// but ticket changes.
func syncable(wt *worktree.Worktree, c worktree.Clone, cfg *config.Config) (cloneSync, error) {
	in, out, err := wt.CloneCounts(c)
	if err != nil || (in == 0 && out == 0) {
		return cloneSync{}, err
	}
	dir := path.Clean(cfg.TicketsDir)
	pushing, err := wt.UnpushedFiles(c)
	if err != nil {
		return cloneSync{}, err
	}
	for _, p := range pushing {
		if outsideDir(p, dir) {
			return cloneSync{blocked: fmt.Sprintf("a commit not pushed yet also changes %s, outside %s", p, dir)}, nil
		}
	}
	if in > 0 {
		if why, err := inTheWay(wt, c, out > 0); err != nil || why != "" {
			return cloneSync{blocked: why}, err
		}
	}
	pulling, err := wt.UnpulledFiles(c)
	if err != nil {
		return cloneSync{}, err
	}
	other := 0
	for _, p := range pulling {
		if outsideDir(p, dir) {
			other++
		}
	}
	return cloneSync{commit: c.Head, in: in, out: out, other: other}, nil
}

// inTheWay says what uncommitted edits stop the sync of a clone that's behind:
// those to files the pull would change, or, when it rebases, since the clone
// is ahead too, those to any tracked file. It's "" when nothing's in the way.
func inTheWay(wt *worktree.Worktree, c worktree.Clone, rebase bool) (string, error) {
	if !rebase {
		files, err := wt.InTheWayOfPull(c)
		if err != nil || len(files) == 0 {
			return "", err
		}
		return editsOverwritten(files), nil
	}
	files, err := wt.InTheWayOfRebase(c)
	if err != nil || len(files) == 0 {
		return "", err
	}
	return "syncing rebases your clone, as it has commits not pushed yet, and git won't rebase over your uncommitted edits to " +
		strings.Join(files, ", "), nil
}

// editsOverwritten says that a pull would overwrite the uncommitted edits to
// files, which git refuses to do.
func editsOverwritten(files []string) string {
	return "your uncommitted edits to " + strings.Join(files, ", ") + " would be overwritten"
}

// outsideDir says whether p, relative to the tickets repo, is outside dir, a
// folder of it.
func outsideDir(p, dir string) bool {
	return strings.HasPrefix(p, "../") || (dir != "." && !strings.HasPrefix(p, dir+"/"))
}

// handleSync is POST /api/sync with {"commit": ...}: bring the user's clone
// level with the remote's branch, the page's Sync button. It fetches, reads
// the clone again, and acts only when the board still could, and the clone's
// HEAD is still the commit the page showed. Nothing is retried.
func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	wt := s.openWorktree(w, "syncing your clone is off")
	if wt == nil {
		return
	}
	var req struct {
		Commit string `json:"commit"`
	}
	if err := decode(w, r, 4<<10, &req); err != nil || req.Commit == "" {
		writeJSON(w, http.StatusBadRequest, moveResponse{Error: "bad sync: send the commit the page showed"})
		return
	}
	if err := wt.Fetch(); err != nil {
		writeJSON(w, http.StatusBadGateway, moveResponse{Error: fmt.Sprintf("can't fetch, so nothing changed: %v", err)})
		return
	}
	code, res := s.syncClone(wt, req.Commit)
	_, _ = s.Follow() // the fetch or the push moved the remote-tracking ref: show it now
	writeJSON(w, code, res)
}

// syncClone checks again that the board can sync the clone from commit, and
// does it: a fast-forward when it's only behind, a push when it's only ahead,
// and a rebase, then a push, when it's both. It takes turns with moves. Follow,
// after it, takes that turn itself, so it's called once this has let go.
func (s *Server) syncClone(wt *worktree.Worktree, commit string) (int, moveResponse) {
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	st, _, _ := s.current()
	v := s.local(st.cfg)
	switch {
	case v == nil || v.err != nil:
		return fail(http.StatusConflict, "can't read your clone, so nothing changed")
	case v.sync.blocked != "":
		return fail(http.StatusConflict, "can't sync from here: %s", v.sync.blocked)
	case v.clone.Head != commit:
		return fail(http.StatusConflict, "your clone changed since the page read it, so nothing changed: look again")
	case v.sync.commit == "":
		return fail(http.StatusConflict, "your clone is level with %s, so there's nothing to sync", v.remote)
	}
	if v.sync.out == 0 {
		if err := wt.FastForwardClone(); err != nil {
			return fail(http.StatusConflict, "can't pull into your clone, so nothing changed: %v", err)
		}
		return http.StatusOK, moveResponse{Commit: v.clone.Tracking}
	}
	if v.sync.in > 0 {
		head, conflicted, err := wt.RebaseClone()
		switch {
		case len(conflicted) > 0:
			return fail(http.StatusConflict, "%s conflicts with %s, so nothing changed. To do it by hand: %s", v.names(conflicted), v.remote, v.byHand())
		case err != nil:
			return fail(http.StatusConflict, "can't rebase your clone, so nothing changed: %v", err)
		}
		commit = head
	}
	if err := wt.PushClone(commit); err != nil {
		_ = wt.Fetch() // most likely the remote moved on: show how far
		if v.sync.in > 0 {
			return fail(http.StatusBadGateway, "your clone is rebased onto %s, and keeps that, but can't push: %v. Sync again to push it", v.remote, err)
		}
		return fail(http.StatusBadGateway, "can't push: %v", err)
	}
	return http.StatusOK, moveResponse{Pushed: true, Commit: commit}
}

// names says which tickets paths are, by ID where the clone's file has one.
func (v *localView) names(paths []string) string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if f, ok := v.changed[p]; ok && f.ticket != nil && f.ticket.ID != "" {
			out = append(out, f.ticket.ID)
		} else {
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}

// byHand is the commands that do by hand a rebase the button gave up on.
func (v *localView) byHand() string {
	return "git rebase " + shellArg(v.remote) + ", fix the conflict, git rebase --continue, then git push " + shellArg(v.remoteName) + " " + shellArg(v.branch)
}
