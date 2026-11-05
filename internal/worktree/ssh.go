package worktree

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// The server's fetches and pushes share one SSH connection to the git host, as
// most of a fetch's time is SSH setting one up (see design.md, How the server
// works). It's set only for the git commands serve runs, with core.sshCommand
// given on their command line, so the user's own SSH and git config stay as
// they are. git uses core.sshCommand only for a remote it reaches over SSH, so
// HTTPS and local remotes go on as before.

// controlPersist is how long the shared connection stays open after the last
// git command that used it: far longer than the pull interval, so while the
// page is open the connection stays up.
const controlPersist = "60s"

// maxSocketPath is the longest path a Unix socket can have on every system
// ssh runs on: sun_path is 104 bytes on macOS and the BSDs (108 on Linux),
// with the final NUL. Over it, ssh fails without saying much.
const maxSocketPath = 103

// socketGrowth is how much longer than ControlPath's directory and "cm-" the
// socket's path gets: %C becomes 40 hex digits, and while ssh sets up the
// connection it binds a temporary socket at the path plus a dot and 16
// random characters.
const socketGrowth = 40 + 1 + 16

// sharedSSH returns git's arguments that make a command share the SSH
// connection, with its socket in dir, or none when it should leave SSH alone:
//   - the user set GIT_SSH_COMMAND or GIT_SSH, or core.sshCommand in their git
//     config, as of when serve started;
//   - on Windows, whose ssh can't share a connection;
//   - when the socket's path would be too long, or dir can't be made.
func sharedSSH(clone, dir string) []string {
	if runtime.GOOS == "windows" {
		return nil
	}
	for _, v := range []string{"GIT_SSH_COMMAND", "GIT_SSH"} {
		if _, set := os.LookupEnv(v); set {
			return nil
		}
	}
	if own, err := Git(clone, "config", "--default", "", "--get", "core.sshCommand"); err != nil || own != "" {
		return nil
	}
	dir, err := filepath.Abs(dir)
	if err != nil || len(dir)+len("/cm-")+socketGrowth > maxSocketPath {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil
	}
	// ssh expands % in ControlPath, so a % in dir is written %%.
	path := strings.ReplaceAll(dir, "%", "%%") + "/cm-%C"
	cmd := strings.Join([]string{
		"ssh",
		"-o", "ControlMaster=auto",
		"-o", shellQuote("ControlPath=" + path),
		"-o", "ControlPersist=" + controlPersist,
	}, " ")
	return []string{"-c", "core.sshCommand=" + cmd}
}

// shellQuote quotes s for the shell git runs core.sshCommand with.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
