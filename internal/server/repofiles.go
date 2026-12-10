package server

import (
	"bufio"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"sprintdown/internal/worktree"
)

// Files elsewhere in the repo, such as the plan or the spec a ticket follows,
// open from a body's link to them (see markLinks). Only what's committed is
// served, read from git, never from the folder: an untracked or ignored file,
// such as a .env, and an edit not committed are never sent. A symlink, a
// submodule and a folder aren't files here, and a path is in the tickets repo,
// never above it (see repoPath).

// committedFile is a file committed in the repo: the folder whose git has it,
// its object and its size in bytes.
type committedFile struct {
	dir, object string
	size        int64
}

// committed finds the file at rel in the repo as it's committed, where the
// board reads its tickets: the branch, in serve's worktree, then the user's
// clone's HEAD while it's on the board's branch, for a file committed there and
// not pushed yet. A board that's read-only reads the clone's HEAD.
func (s *Server) committed(st *state, rel string) (committedFile, error) {
	dirs := []string{st.cfg.Repo}
	s.mu.Lock()
	wt := s.wt
	s.mu.Unlock()
	if wt != nil && s.local(st.cfg).onBranch() {
		dirs = append(dirs, wt.CloneDir())
	}
	for _, dir := range dirs {
		if f, ok := lsTree(dir, rel); ok {
			return f, nil
		}
	}
	return committedFile{}, os.ErrNotExist
}

// lsTree finds the regular file at rel, relative to dir, in the commit dir's git
// has checked out. rel is a path, not a pattern.
func lsTree(dir, rel string) (committedFile, bool) {
	out, err := worktree.Git(dir, "--literal-pathspecs", "ls-tree", "-l", "-z", "HEAD", "--", rel)
	if err != nil {
		return committedFile{}, false
	}
	// <mode> <type> <object> <size>\t<path>\0, with the path relative to dir.
	entry, _, _ := strings.Cut(out, "\x00")
	meta, name, ok := strings.Cut(entry, "\t")
	fields := strings.Fields(meta)
	if !ok || name != rel || len(fields) != 4 || fields[1] != "blob" || (fields[0] != "100644" && fields[0] != "100755") {
		return committedFile{}, false
	}
	size, err := strconv.ParseInt(fields[3], 10, 64)
	if err != nil {
		return committedFile{}, false
	}
	return committedFile{dir: dir, object: fields[2], size: size}, true
}

// open streams f's content from git. Closing it stops git, whether all of it
// was read or not.
func (f committedFile) open(ctx context.Context) (*blobReader, error) {
	ctx, cancel := context.WithTimeout(ctx, worktree.Timeout)
	cmd := exec.CommandContext(ctx, "git", "cat-file", "blob", f.object)
	cmd.Dir = f.dir
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	return &blobReader{Reader: bufio.NewReader(out), cmd: cmd, cancel: cancel}, nil
}

type blobReader struct {
	*bufio.Reader
	cmd    *exec.Cmd
	cancel context.CancelFunc
}

func (b *blobReader) Close() error {
	b.cancel()
	_ = b.cmd.Wait() // killed, when not all of it was read
	return nil
}

// handleRepoFile is GET /api/repo/{path...}: the file at path in the repo, as
// it's committed (see committed), under the rules a file kept with a ticket is
// sent by (see handleFile): a shown image as its type, any other file as a
// download. With ?rendered, a markdown file is answered rendered instead (see
// handleRenderedRepoFile). A path that isn't served is a 404, as a file that
// isn't there is.
func (s *Server) handleRepoFile(w http.ResponseWriter, r *http.Request) {
	rel := r.PathValue("path")
	st, _, _ := s.current()
	var f committedFile
	err := os.ErrNotExist
	if repoPath(rel) {
		f, err = s.committed(st, rel)
	}
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no file " + rel + " committed in the repo"})
		return
	}
	if r.URL.Query().Has("rendered") {
		s.handleRenderedRepoFile(w, r, st, rel, f)
		return
	}
	blob, err := f.open(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer blob.Close()
	head, _ := blob.Peek(12)
	name := path.Base(rel)
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Length", strconv.FormatInt(f.size, 10))
	if typ := shownImage(name, head); typ != "" {
		h.Set("Content-Type", typ)
	} else {
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, blob)
	}
}

// handleRenderedRepoFile answers a markdown file in the repo rendered, as
// {"html": ...} (see renderRepoFile), under the rules a markdown file kept with
// a ticket is rendered by (see handleRendered): a name that isn't markdown's, or
// content that isn't UTF-8, is a 415, and a file too large to show a 413. The
// page downloads those.
func (s *Server) handleRenderedRepoFile(w http.ResponseWriter, r *http.Request, st *state, rel string, f committedFile) {
	switch {
	case !markdownName(path.Base(rel)):
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": rel + " isn't a markdown file"})
		return
	case f.size > maxRendered:
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": rel + " is too large to show"})
		return
	}
	blob, err := f.open(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	content, err := io.ReadAll(io.LimitReader(blob, maxRendered+1))
	blob.Close()
	if err == nil && int64(len(content)) != f.size {
		err = errors.New("git sent " + strconv.Itoa(len(content)) + " bytes of " + rel + ", not " + strconv.FormatInt(f.size, 10))
	}
	switch {
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	case !utf8.Valid(content):
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": rel + " isn't UTF-8 text"})
		return
	}
	html, err := renderRepoFile(st.cfg, rel, content)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"html": html})
}
