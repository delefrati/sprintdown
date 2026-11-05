package server

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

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
	// changed maps the path of each ticket file the clone changed to how
	// the clone has it.
	changed map[string]localFile
	err     error
}

// localFile is a ticket file as the user's clone has it.
type localFile struct {
	data []byte // nil when the clone deleted it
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

	v := &localView{remote: wt.Remote + "/" + wt.Branch, branch: wt.Branch, repo: wt.Repo}
	v.clone, v.err = wt.CloneState()
	cloneCfg := *cfg
	cloneCfg.Repo = wt.CloneDir()
	v.print = fmt.Sprintf("%+v %v\n%s", v.clone, v.err, fingerprint(&cloneCfg))
	if s.lastLocal != nil && s.lastLocal.print == v.print {
		return s.lastLocal
	}
	if v.onBranch() {
		v.changed, v.err = readChanged(wt, v.clone, cfg)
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

// readChanged reads the ticket files the clone changed, by path.
func readChanged(wt *worktree.Worktree, c worktree.Clone, cfg *config.Config) (map[string]localFile, error) {
	paths, err := wt.CloneChanges(c, cfg.TicketsDir)
	if err != nil {
		return nil, err
	}
	changed := map[string]localFile{}
	for _, rel := range paths {
		if !tickets.IsFile(rel, cfg.TicketsDir) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(wt.CloneDir(), filepath.FromSlash(rel)))
		switch {
		case errors.Is(err, os.ErrNotExist):
			changed[rel] = localFile{}
		case err != nil:
			return nil, err
		default:
			t, _ := tickets.ParseFile(rel, data, cfg.IDRegexp)
			changed[rel] = localFile{data: data, ticket: t}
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
}

// marked says it isn't as pushed in the user's clone.
func (t shownTicket) marked() bool {
	return t.mine || t.deleted || t.unparsed
}

// json is the ticket for the API, marked when it isn't as pushed.
func (t shownTicket) json() ticketJSON {
	j := toJSON(t.Ticket)
	switch {
	case t.deleted || t.unparsed:
		j.Local = &ticketLocalJSON{Deleted: t.deleted, Unparsed: t.unparsed}
	case t.mine:
		j.Local = &ticketLocalJSON{}
		if t.remote != nil {
			r := toJSON(*t.remote)
			r.Body = ""
			j.Local.Remote = &r
		}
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
		out = append(out, shownTicket{Ticket: *v.changed[p].ticket, mine: true})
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
		return shownTicket{Ticket: *t, deleted: true}
	case f.ticket == nil:
		return shownTicket{Ticket: *t, unparsed: true}
	}
	return shownTicket{Ticket: *f.ticket, mine: true, remote: t}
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
	out := &localJSON{Remote: v.remote, Branch: v.clone.Branch, OtherBranch: v.err == nil && !v.onBranch()}
	if v.err != nil {
		out.Error = strings.TrimSuffix(v.err.Error(), ".")
	}
	return out
}
