// Package history rebuilds every ticket's frontmatter over time from git log,
// as described in the design's "Charts from git history". Board moves, edits
// by hand and edits by agents all count the same: each is a commit that
// changes ticket files.
//
// It runs one git log over the tickets dir, following the branch's first
// parents, and one git cat-file --batch that reads each changed file at each
// commit, so its cost grows with the number of file changes, not with one git
// process per change.
package history

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os/exec"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"sprintdown/internal/tickets"
	"sprintdown/internal/worktree"
)

// What happened to a ticket file in a commit.
const (
	Created = "created"
	Changed = "changed"
	Deleted = "deleted"
)

// Change is one frontmatter field's value before and after a commit. A value
// is nil when the field isn't set.
type Change struct {
	Field string `json:"field"`
	From  any    `json:"from"`
	To    any    `json:"to"`
}

// Event is one commit that created, changed or deleted a ticket file. Time is
// when the commit landed on the branch: its committer date, which a rebase or
// a merge sets. Fields
// is the whole frontmatter after it, nil once deleted, so the ticket's state
// at any time is the last event's Fields. A created ticket's Changes are every
// field it was created with, from nil. Values are as tickets.Ticket.Fields has
// them: strings, a number for points, a list for depends_on.
type Event struct {
	Commit  string         `json:"commit"`
	Time    time.Time      `json:"time"`
	Author  string         `json:"author"`
	Kind    string         `json:"kind"`
	Changes []Change       `json:"changes,omitempty"`
	Fields  map[string]any `json:"fields"`
}

// Ticket is the history of one ticket file, oldest first. ID is the last ID
// the file had.
type Ticket struct {
	Path   string  `json:"path"`
	ID     string  `json:"id"`
	Events []Event `json:"events"`
}

// History is every ticket file's history as of the commit Head.
type History struct {
	Head    string   `json:"head"`
	Tickets []Ticket `json:"tickets"`

	// files is every file the walk has seen, ticket or not yet, for Update
	// to carry on from. It's never changed once the History is returned.
	files map[string]*file
	// walked is how many commits the walk that made it read.
	walked int
}

// file is where the walk is with one file.
type file struct {
	ticket Ticket
	fields map[string]any // nil while the file isn't a ticket
}

// Of returns the history of the ticket file at path, or nil.
func (h *History) Of(path string) *Ticket {
	for i := range h.Tickets {
		if h.Tickets[i].Path == path {
			return &h.Tickets[i]
		}
	}
	return nil
}

// Head returns the commit checked out in repo.
func Head(repo string) (string, error) {
	return worktree.Git(repo, "rev-parse", "HEAD")
}

// Load walks the history of the .md files directly in ticketsDir, relative to
// repo, up to the commit head. A file only counts once it's a ticket by the
// loader's rule (see tickets.IsTicket), and a version of it that can't be
// parsed changes nothing.
func Load(repo, ticketsDir, head string, id *regexp.Regexp) (*History, error) {
	return walk(nil, repo, ticketsDir, head, head, id)
}

// Update brings prev up to the commit head. prev is a history that Load or
// Update returned for the same repo, ticketsDir and id; it isn't changed.
// When prev.Head is on head's first-parent line, as after a move or a pull,
// only the commits after it are walked. Otherwise, such as after a force push
// or a reset, everything is walked again, as Load does. The history is the
// same either way.
func Update(prev *History, repo, ticketsDir, head string, id *regexp.Regexp) (*History, error) {
	switch {
	case prev == nil || prev.files == nil:
		return Load(repo, ticketsDir, head, id)
	case prev.Head == head:
		return prev, nil
	case !follows(repo, prev.Head, head):
		return Load(repo, ticketsDir, head, id)
	}
	return walk(prev, repo, ticketsDir, prev.Head+".."+head, head, id)
}

// follows says whether head descends from old along its first parents, so
// that walking old..head and adding it to the walk up to old is the walk up to
// head. A commit that only reaches old through a merge's other parent doesn't
// count: a full walk follows only the first parents.
func follows(repo, old, head string) bool {
	out, err := worktree.Git(repo, "rev-list", "--first-parent", "--parents", "--reverse", old+".."+head)
	if err != nil || out == "" {
		return false // such as old no longer there, or head behind it
	}
	oldest, _, _ := strings.Cut(out, "\n")
	parents := strings.Fields(oldest)
	return len(parents) >= 2 && parents[1] == old
}

// walk reads the commits of revs that touched ticket files and adds them to
// prev's walk, or to an empty one when prev is nil. revs is head or a range
// ending at head.
func walk(prev *History, repo, ticketsDir, revs, head string, id *regexp.Regexp) (*History, error) {
	commits, err := log(repo, ticketsDir, revs)
	if err != nil {
		return nil, err
	}
	blobs, err := newBlobReader(repo)
	if err != nil {
		return nil, err
	}
	defer blobs.close()

	files := map[string]*file{}
	if prev != nil {
		// Copies, so prev stays as it was for whoever still reads it. A clipped
		// list of events gets a new array on the next append.
		for p, f := range prev.files {
			c := *f
			c.ticket.Events = slices.Clip(c.ticket.Events)
			files[p] = &c
		}
	}
	for _, c := range commits {
		for _, fc := range c.files {
			if fc.status == 'R' {
				// A renamed file keeps its history, under its new path.
				if f := files[fc.from]; f != nil {
					delete(files, fc.from)
					f.ticket.Path = fc.path
					files[fc.path] = f
				}
			}
			f := files[fc.path]
			if f == nil {
				f = &file{ticket: Ticket{Path: fc.path, Events: []Event{}}}
				files[fc.path] = f
			}
			at := Event{Commit: c.hash, Time: c.time, Author: c.author}
			deleted := func() {
				if f.fields != nil {
					at.Kind = Deleted
					f.ticket.Events = append(f.ticket.Events, at)
					f.fields = nil
				}
			}

			if fc.status == 'D' {
				deleted()
				continue
			}
			// ./ reads the path from the repo's folder, which may be below
			// the top of the git repo.
			data, err := blobs.read(c.hash + ":./" + fc.path)
			if err != nil {
				return nil, err
			}
			if !tickets.IsTicket(fc.path, data, id) {
				deleted() // it stopped being a ticket, such as notes without frontmatter
				continue
			}
			t, _ := tickets.Parse(fc.path, data)
			if t == nil {
				continue // can't be read; the next good version counts
			}
			if t.ID != "" {
				f.ticket.ID = t.ID
			}
			at.Kind = Changed
			if f.fields == nil {
				at.Kind = Created
			}
			at.Fields = t.Fields()
			at.Changes = diff(f.fields, at.Fields)
			f.fields = at.Fields
			if at.Kind == Changed && len(at.Changes) == 0 {
				continue // only the body or the formatting changed
			}
			f.ticket.Events = append(f.ticket.Events, at)
		}
	}

	h := &History{Head: head, Tickets: []Ticket{}, files: files, walked: len(commits)}
	for _, f := range files {
		if len(f.ticket.Events) > 0 {
			h.Tickets = append(h.Tickets, f.ticket)
		}
	}
	slices.SortFunc(h.Tickets, func(a, b Ticket) int { return strings.Compare(a.Path, b.Path) })
	return h, nil
}

// diff lists the fields whose values differ between before and after, known
// fields first, in the design's order, then the others by name.
func diff(before, after map[string]any) []Change {
	var names []string
	for k := range before {
		names = append(names, k)
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			names = append(names, k)
		}
	}
	rank := func(name string) int {
		if i := slices.Index(tickets.FieldOrder, name); i >= 0 {
			return i
		}
		return len(tickets.FieldOrder)
	}
	slices.SortFunc(names, func(a, b string) int {
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra - rb
		}
		return strings.Compare(a, b)
	})
	var out []Change
	for _, k := range names {
		b, a := before[k], after[k]
		if same(b, a) {
			continue
		}
		out = append(out, Change{Field: k, From: b, To: a})
	}
	return out
}

// same compares two field values, which may be lists or decoded YAML.
func same(a, b any) bool {
	return reflect.DeepEqual(a, b)
}

// commit is one entry of git log: the ticket files it added, modified or
// deleted.
type commit struct {
	hash   string
	time   time.Time
	author string
	files  []fileChange
}

type fileChange struct {
	status byte   // A, M, D, or R for a rename
	path   string // the path after the commit
	from   string // for a rename, the path before
}

// log lists the commits of revs, head or a range ending at it, on head's
// first-parent line that touched ticketsDir, oldest first. A merge counts as
// one commit with the changes it brought in. Paths are relative to repo,
// which may be below the top of the git repo.
func log(repo, ticketsDir, revs string) ([]commit, error) {
	dir := path.Clean(strings.Trim(ticketsDir, "/"))
	out, err := worktree.Git(repo, "log", "--first-parent", "--diff-merges=first-parent", "--reverse",
		"-M", "--relative", "-z", "--format=%x1e%H%x1f%ct%x1f%an", "--name-status", revs, "--", dir)
	if err != nil {
		return nil, fmt.Errorf("history: %w", err)
	}
	var commits []commit
	for _, rec := range strings.Split(out, "\x1e") {
		if rec == "" {
			continue
		}
		header, rest, _ := strings.Cut(rec, "\x00")
		parts := strings.Split(header, "\x1f")
		if len(parts) != 3 {
			return nil, fmt.Errorf("history: unexpected git log line %q", header)
		}
		secs, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("history: unexpected time in git log: %q", parts[1])
		}
		c := commit{hash: parts[0], time: time.Unix(secs, 0).UTC(), author: parts[2]}
		// Only .md files directly in the tickets dir count, as the loader
		// reads them.
		ticketFile := func(p string) bool { return path.Dir(p) == dir && path.Ext(p) == ".md" }
		fields := strings.Split(strings.TrimLeft(rest, "\n"), "\x00")
		for i := 0; i+1 < len(fields); {
			status, p := fields[i], fields[i+1]
			i += 2
			if status == "" {
				continue
			}
			switch status[0] {
			case 'R', 'C': // a rename or copy has two paths: before and after
				if i >= len(fields) {
					return nil, fmt.Errorf("history: unexpected git log entry %q", status)
				}
				to := fields[i]
				i++
				switch {
				case status[0] == 'R' && ticketFile(p) && ticketFile(to):
					c.files = append(c.files, fileChange{status: 'R', path: to, from: p})
				case ticketFile(to):
					c.files = append(c.files, fileChange{status: 'A', path: to})
				}
				if status[0] == 'R' && ticketFile(p) && !ticketFile(to) {
					c.files = append(c.files, fileChange{status: 'D', path: p})
				}
			case 'A', 'M', 'D':
				if ticketFile(p) {
					c.files = append(c.files, fileChange{status: status[0], path: p})
				}
			case 'T': // a file that became a symlink or back: read it again
				if ticketFile(p) {
					c.files = append(c.files, fileChange{status: 'M', path: p})
				}
			}
		}
		if len(c.files) > 0 {
			commits = append(commits, c)
		}
	}
	return commits, nil
}

// blobReader reads files at commits through one git cat-file --batch, with
// the same time limit as other git commands, for the whole walk.
type blobReader struct {
	ctx    context.Context
	cancel context.CancelFunc
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
}

func newBlobReader(repo string) (*blobReader, error) {
	ctx, cancel := context.WithTimeout(context.Background(), worktree.Timeout)
	cmd := exec.CommandContext(ctx, "git", "cat-file", "--batch")
	cmd.Dir = repo
	cmd.WaitDelay = 5 * time.Second
	in, err := cmd.StdinPipe()
	if err == nil {
		var out io.ReadCloser
		if out, err = cmd.StdoutPipe(); err == nil {
			if err = cmd.Start(); err == nil {
				return &blobReader{ctx: ctx, cancel: cancel, cmd: cmd, in: in, out: bufio.NewReader(out)}, nil
			}
		}
	}
	cancel()
	return nil, fmt.Errorf("history: git cat-file --batch in %s: %w", repo, err)
}

// read returns the content of rev, such as <commit>:<path>.
func (b *blobReader) read(rev string) ([]byte, error) {
	data, err := b.readBlob(rev)
	if err != nil && b.ctx.Err() != nil {
		return nil, fmt.Errorf("history: git cat-file timed out after %s, reading %s", worktree.Timeout, rev)
	}
	return data, err
}

func (b *blobReader) readBlob(rev string) ([]byte, error) {
	if _, err := io.WriteString(b.in, rev+"\n"); err != nil {
		return nil, fmt.Errorf("history: git cat-file: %w", err)
	}
	header, err := b.out.ReadString('\n')
	if err != nil {
		return nil, fmt.Errorf("history: git cat-file: %w", err)
	}
	f := strings.Fields(header)
	if len(f) != 3 || f[1] != "blob" {
		return nil, fmt.Errorf("history: git cat-file %s: %s", rev, strings.TrimSpace(header))
	}
	size, err := strconv.Atoi(f[2])
	if err != nil {
		return nil, fmt.Errorf("history: git cat-file %s: bad size %q", rev, f[2])
	}
	data := make([]byte, size+1) // and the newline after it
	if _, err := io.ReadFull(b.out, data); err != nil {
		return nil, fmt.Errorf("history: git cat-file %s: %w", rev, err)
	}
	return data[:size], nil
}

func (b *blobReader) close() {
	_ = b.in.Close()
	_ = b.cmd.Wait()
	b.cancel()
}
