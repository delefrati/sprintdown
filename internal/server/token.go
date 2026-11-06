package server

import (
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"sprintdown/internal/worktree"
)

// TokenFile is where serve keeps the startup token: token in sprintdown's
// cache folder, next to the worktrees.
func TokenFile() (string, error) {
	d, err := worktree.CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "token"), nil
}

// SavedToken returns the token kept in TokenFile, the one every serve reads
// when it starts.
func SavedToken() (string, error) {
	path, err := TokenFile()
	if err != nil {
		return "", err
	}
	tok, ok := readToken(path)
	if !ok {
		return "", fmt.Errorf("no usable token in %s; sprintdown serve saves one when it starts", path)
	}
	return tok, nil
}

// KeepToken makes the server's token the one saved at path, so a restart
// doesn't break a page that has it. With renew, or when path holds no token
// or one others can read, it saves the server's own new token there instead.
// On an error the server keeps its new token, for this start only. Call it
// before Handler.
func (s *Server) KeepToken(path string, renew bool) error {
	if !renew {
		if tok, ok := readToken(path); ok {
			s.Token = tok
			return nil
		}
	}
	if err := saveToken(path, s.Token); err != nil {
		return fmt.Errorf("keep the token: %w", err)
	}
	return nil
}

// readToken returns the token saved at path, if it's a token and only the
// user can read it.
func readToken(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	fi, err := f.Stat()
	// Windows has no such mode bits; there the folder's own access applies.
	if err != nil || !fi.Mode().IsRegular() || (runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0) {
		return "", false
	}
	b, err := io.ReadAll(io.LimitReader(f, 256))
	if err != nil {
		return "", false
	}
	tok := strings.TrimSpace(string(b))
	if raw, err := base64.RawURLEncoding.DecodeString(tok); err != nil || len(raw) != tokenBytes {
		return "", false
	}
	return tok, true
}

// saveToken writes tok to path, readable only by the user. It writes a new
// file and renames it over path, so a reader never sees half a token and an
// old file's mode doesn't carry over.
func saveToken(path, tok string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".token-*") // mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // fails harmlessly once renamed
	if _, err := f.WriteString(tok + "\n"); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
