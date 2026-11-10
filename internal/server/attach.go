package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
)

// Files are attached in the body's edit or create request, and land in the same
// commit as the ticket (see the design's "How the server works").

const (
	// maxFileSize is the most one attached file can be, as git keeps every
	// version for good.
	maxFileSize = 5 << 20
	// maxFilesSize is the most the files of one request can come to.
	maxFilesSize = 20 << 20
	// withFilesLimit is the most a request that can carry files can be: the
	// body, twice for an edit, then the files in base64, a third bigger.
	withFilesLimit = 1<<20 + maxFilesSize/3*4 + 64<<10
)

// attachFile is a file sent to be kept with a ticket: its path in the tickets
// dir, files/<hash>/<name>, and its content, in base64 in the JSON.
type attachFile struct {
	Path string `json:"path"`
	Data []byte `json:"data"`
}

// checkFiles checks files as sent, before anything is read from the repo: each
// path is a ticket file's, whose hash is its content's, and no file is too big.
func checkFiles(files []attachFile) error {
	total := 0
	for _, f := range files {
		if ticketFile(f.Path) != f.Path {
			return fmt.Errorf("%q isn't where a file kept with a ticket goes: files/<12 hex>/<name>, with only letters, digits, ., - and _ in the name", f.Path)
		}
		if len(f.Data) > maxFileSize {
			return fmt.Errorf("%s is %s, more than the %s a file can be", path.Base(f.Path), sizeText(len(f.Data)), sizeText(maxFileSize))
		}
		if want := keptAs(f.Data, path.Base(f.Path)); want != f.Path {
			return fmt.Errorf("%s doesn't match its content, which goes in %s", f.Path, want)
		}
		total += len(f.Data)
	}
	if total > maxFilesSize {
		return fmt.Errorf("the files come to %s, more than the %s one save can carry: save fewer at a time", sizeText(total), sizeText(maxFilesSize))
	}
	return nil
}

// keptAs is where a file with data and name is kept, in the tickets dir.
func keptAs(data []byte, name string) string {
	sum := sha256.Sum256(data)
	return filesDir + "/" + hex.EncodeToString(sum[:])[:12] + "/" + name
}

// sizeText is a size in bytes for people to read, as the page shows it.
func sizeText(n int) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

// attaching is which of files, checked by checkFiles, a change with body writes,
// as files to write whole: only those body links to, once each, and not one the
// tickets dir has at that path already, which has the same content, as its path
// says.
func attaching(st *state, body string, files []attachFile) ([]rawFile, error) {
	dir := filepath.Join(st.cfg.Repo, filepath.FromSlash(st.cfg.TicketsDir))
	linked := map[string]bool{}
	for _, rel := range linkedFiles(body) {
		linked[rel] = true
	}
	var out []rawFile
	for _, f := range files {
		if !linked[f.Path] {
			continue
		}
		linked[f.Path] = false // sent twice is written once
		_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(f.Path)))
		if err == nil {
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		out = append(out, rawFile{rel: path.Join(st.cfg.TicketsDir, f.Path), after: f.Data})
	}
	return out, nil
}

// attachedText is what a commit's subject says of n files attached, after the rest
// of it: ", attach 2 files", or "" for none.
func attachedText(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return ", attach 1 file"
	}
	return fmt.Sprintf(", attach %d files", n)
}

// tooBig says why decode refused a request that can carry files, when it was too
// big, or returns err as it is.
func tooBig(err error) error {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return fmt.Errorf("the request is more than %s: the files of one save can come to %s at most", sizeText(withFilesLimit), sizeText(maxFilesSize))
	}
	return err
}

// noFilesUnless refuses files with a change that isn't to the body.
func noFilesUnless(c change, files []attachFile) error {
	if len(files) > 0 && c.field != "body" {
		return fmt.Errorf("files go with an edit of the body, not of %s", c.field)
	}
	return nil
}
