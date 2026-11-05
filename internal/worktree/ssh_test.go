package worktree

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// fakeSSH puts an ssh first on PATH that writes each run's arguments as a line
// to the log it returns, then runs the git command it was given on this
// machine, as the git host would. It also clears the user's own
// GIT_SSH_COMMAND and GIT_SSH for the test.
func fakeSSH(t *testing.T) (program, log string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("no shared SSH connection on Windows")
	}
	for _, v := range []string{"GIT_SSH_COMMAND", "GIT_SSH"} {
		if old, set := os.LookupEnv(v); set {
			os.Unsetenv(v)
			t.Cleanup(func() { os.Setenv(v, old) })
		}
	}
	dir := t.TempDir()
	log = filepath.Join(dir, "log")
	program = filepath.Join(dir, "ssh")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >>" + shellQuote(log) + "\n" +
		"for last; do :; done\n" + // the last argument is the command, such as git-upload-pack '/path'
		"exec sh -c \"git ${last#git-}\"\n"
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return program, log
}

// runs returns each run of the fake ssh, as its arguments.
func runs(t *testing.T, log string) []string {
	t.Helper()
	b, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// shortCache returns a cache dir short enough for the SSH socket's path.
func shortCache(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "sd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if len(dir)+len("/cm-")+socketGrowth > maxSocketPath {
		t.Skipf("the temp dir %s is too long for an SSH socket", dir)
	}
	return dir
}

// sshSetup is setup with the remote reached over SSH, through the fake ssh,
// as host:path.
func sshSetup(t *testing.T) (user *testrepo.Repo, bare, log string) {
	t.Helper()
	_, log = fakeSSH(t)
	user, bare, _ = setup(t)
	user.Git("remote", "set-url", "origin", "githost:"+bare)
	return user, bare, log
}

// pullAndPush fetches something new, then pushes a move, so both kinds of
// git command that talk to the remote run.
func pullAndPush(t *testing.T, w *Worktree, bare string) {
	t.Helper()
	pushFromElsewhere(t, bare, "SPD-2.md", "new\n")
	if err := w.Pull(); err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.Repo, "tickets", "SPD-2.md")); err != nil {
		t.Errorf("the pull didn't bring SPD-2: %v", err)
	}
	commitInWorktree(t, w, "SPD-1.md", "moved\n")
	if err := w.Push(); err != nil {
		t.Fatalf("Push: %v", err)
	}
	if got := testrepo.Git(t, bare, "log", "-1", "--format=%s", "main"); got != "local: SPD-1.md" {
		t.Errorf("remote main is at %q", got)
	}
}

func TestFetchesAndPushesShareOneSSHConnection(t *testing.T) {
	user, bare, log := sshSetup(t)
	cache := shortCache(t)
	w := open(t, user.Dir, cache)
	pullAndPush(t, w, bare)

	got := runs(t, log)
	if len(got) < 3 { // Open's fetch, the pull's, the push
		t.Fatalf("ssh ran %d times, want at least 3:\n%s", len(got), strings.Join(got, "\n"))
	}
	for _, run := range got {
		for _, opt := range []string{
			"-o ControlMaster=auto",
			"-o ControlPath=" + cache + "/cm-%C",
			"-o ControlPersist=" + controlPersist,
		} {
			if !strings.Contains(run, opt) {
				t.Errorf("ssh ran without %q: %s", opt, run)
			}
		}
	}
	if own := user.Git("config", "--default", "none", "--get", "core.sshCommand"); own != "none" {
		t.Errorf("the user's config has core.sshCommand %q", own)
	}
}

func TestTheUsersOwnSSHIsLeftAlone(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(t *testing.T, user *testrepo.Repo, program string)
	}{
		{"GIT_SSH_COMMAND", func(t *testing.T, _ *testrepo.Repo, program string) {
			t.Setenv("GIT_SSH_COMMAND", shellQuote(program)+" -o User=me")
		}},
		{"GIT_SSH", func(t *testing.T, _ *testrepo.Repo, program string) {
			t.Setenv("GIT_SSH", program)
		}},
		{"core.sshCommand", func(t *testing.T, user *testrepo.Repo, program string) {
			user.Git("config", "core.sshCommand", shellQuote(program)+" -o User=me")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user, bare, log := sshSetup(t)
			tc.set(t, user, filepath.Join(filepath.Dir(log), "ssh"))
			w := open(t, user.Dir, shortCache(t))
			pullAndPush(t, w, bare)

			got := runs(t, log)
			if len(got) == 0 {
				t.Fatal("the user's ssh never ran")
			}
			for _, run := range got {
				if strings.Contains(run, "Control") {
					t.Errorf("ssh ran with sharing: %s", run)
				}
				if tc.name != "GIT_SSH" && !strings.Contains(run, "-o User=me") {
					t.Errorf("ssh ran without the user's own options: %s", run)
				}
			}
		})
	}
}

func TestNoSharingWhenTheSocketsPathIsTooLong(t *testing.T) {
	user, bare, log := sshSetup(t)
	cache := filepath.Join(shortCache(t), strings.Repeat("d", maxSocketPath))
	w := open(t, user.Dir, cache)
	pullAndPush(t, w, bare)

	for _, run := range runs(t, log) {
		if strings.Contains(run, "Control") {
			t.Errorf("ssh ran with sharing, which would fail: %s", run)
		}
	}
}

func TestLocalRemotesWorkWithSharingOn(t *testing.T) {
	_, log := fakeSSH(t)
	for _, url := range []func(bare string) string{
		func(bare string) string { return bare },
		func(bare string) string { return "file://" + bare },
	} {
		user, bare, _ := setup(t)
		user.Git("remote", "set-url", "origin", url(bare))
		w := open(t, user.Dir, shortCache(t))
		if w.ssh == nil {
			t.Fatal("sharing is off, so this tests nothing")
		}
		pullAndPush(t, w, bare)
	}
	if got := runs(t, log); len(got) != 0 {
		t.Errorf("ssh ran for a local remote:\n%s", strings.Join(got, "\n"))
	}
}

func TestSharedSSHQuotesTheSocketsPath(t *testing.T) {
	fakeSSH(t)
	user, _, _ := setup(t)
	cache := filepath.Join(shortCache(t), "it's 100%")

	got := sharedSSH(user.Dir, cache)
	want := []string{"-c", "core.sshCommand=ssh" +
		" -o ControlMaster=auto -o 'ControlPath=" + strings.ReplaceAll(cache, "'", `'\''`) + "%/cm-%C'" +
		" -o ControlPersist=" + controlPersist}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("sharedSSH:\n got %q\nwant %q", got, want)
	}
	if fi, err := os.Stat(cache); err != nil || !fi.IsDir() {
		t.Errorf("the socket's dir wasn't made: %v", err)
	}
}
