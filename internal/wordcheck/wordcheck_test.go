// Package wordcheck tests scripts/check-words.sh, which CI runs on every push.
package wordcheck

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// word is on the list in these tests. It's made up, so it isn't on a real list.
const word = "zorblatt"

// check runs the script in dir and returns its exit code and output. list is
// FORBIDDEN_WORDS, left unset when empty.
func check(t *testing.T, dir, list string, env ...string) (int, string) {
	t.Helper()
	script, err := filepath.Abs("../../scripts/check-words.sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(script)
	cmd.Dir = dir
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "FORBIDDEN_WORDS=") && !strings.HasPrefix(kv, "GITHUB_ACTIONS=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	if list != "" {
		cmd.Env = append(cmd.Env, "FORBIDDEN_WORDS="+list)
	}
	cmd.Env = append(cmd.Env, env...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, out.String()
	case errors.As(err, &exit):
		return exit.ExitCode(), out.String()
	}
	t.Fatal(err)
	return 0, ""
}

// wantFound checks that the script found a word and said where, without saying
// the word.
func wantFound(t *testing.T, dir, list, where string) {
	t.Helper()
	code, out := check(t, dir, list)
	if code != 1 {
		t.Errorf("exit %d, want 1:\n%s", code, out)
	}
	if !strings.Contains(out, where) {
		t.Errorf("the output doesn't say %q:\n%s", where, out)
	}
	if strings.Contains(strings.ToLower(out), word) {
		t.Errorf("the output has the word in it:\n%s", out)
	}
}

func commitAll(r *testrepo.Repo, msg string, args ...string) string {
	r.Git("add", "-A")
	r.Git(append([]string{"commit", "-q", "--allow-empty", "-m", msg}, args...)...)
	return r.Git("rev-parse", "HEAD")
}

func TestCleanRepoPasses(t *testing.T) {
	r := testrepo.New(t).WriteFile("a.md", "Nothing to see.\n").InitGit()
	code, out := check(t, r.Dir, word)
	if code != 0 || !strings.Contains(out, "ok: 1 files and 1 commits") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

func TestFindsAWordInAFile(t *testing.T) {
	for name, text := range map[string]string{
		"exact":            "about " + word + " here\n",
		"another case":     "about ZorBlatt here\n",
		"in a longer word": "about " + word + "ian ways\n",
	} {
		t.Run(name, func(t *testing.T) {
			r := testrepo.New(t).WriteFile("docs/a.md", text).InitGit()
			wantFound(t, r.Dir, word, "docs/a.md")
		})
	}
}

func TestFindsAPhraseAndCaseBeyondASCII(t *testing.T) {
	r := testrepo.New(t).WriteFile("a.md", "Die Blaue Gruppe über alles\n").InitGit()
	for _, list := range []string{"blaue gruppe", "ÜBER"} {
		if code, out := check(t, r.Dir, list); code != 1 {
			t.Errorf("%s: exit %d, want 1:\n%s", list, code, out)
		}
	}
}

func TestFindsAWordInAFileName(t *testing.T) {
	r := testrepo.New(t).WriteFile("docs/"+word+".md", "Nothing to see.\n").InitGit()
	wantFound(t, r.Dir, word, "in the name of file 1")
}

func TestAFileNamedAfterAWordWithTheWordInsideIsNotNamed(t *testing.T) {
	r := testrepo.New(t).WriteFile(word+".md", "about "+word+"\n").InitGit()
	wantFound(t, r.Dir, word, "file 1 in `git ls-files`")
}

func TestFindsAWordRemovedFromTheFiles(t *testing.T) {
	r := testrepo.New(t).WriteFile("a.md", "about "+word+"\n").InitGit()
	added := r.Git("rev-parse", "HEAD")
	r.WriteFile("a.md", "Nothing to see.\n")
	removed := commitAll(r, "clean up")
	code, out := check(t, r.Dir, word)
	if code != 1 {
		t.Errorf("exit %d, want 1:\n%s", code, out)
	}
	for _, c := range []string{added, removed} {
		if !strings.Contains(out, "in commit "+c) {
			t.Errorf("the output doesn't name commit %s:\n%s", c, out)
		}
	}
}

func TestFindsAWordInACommit(t *testing.T) {
	for name, args := range map[string][]string{
		"message": {"-m", "more about " + word},
		"author":  {"--author", "Someone <someone@" + word + ".example>"},
	} {
		t.Run(name, func(t *testing.T) {
			r := testrepo.New(t).WriteFile("a.md", "Nothing to see.\n").InitGit()
			c := commitAll(r, "a change", args...)
			wantFound(t, r.Dir, word, "in commit "+c)
		})
	}
}

func TestFindsAWordInAMerge(t *testing.T) {
	r := testrepo.New(t).WriteFile("a.md", "Nothing to see.\n").InitGit()
	r.Git("checkout", "-q", "-b", "side")
	r.WriteFile("side.md", "side\n")
	commitAll(r, "side")
	r.Git("checkout", "-q", "main")
	r.WriteFile("main.md", "main\n")
	commitAll(r, "main")
	r.Git("merge", "-q", "--no-commit", "side")
	r.WriteFile("b.md", "added in the merge, about "+word+"\n")
	c := commitAll(r, "merge")
	r.WriteFile("b.md", "Nothing to see.\n")
	commitAll(r, "clean up")
	wantFound(t, r.Dir, word, "in commit "+c)
}

func TestAShortWordDoesntMatchAHash(t *testing.T) {
	r := testrepo.New(t).WriteFile("a.md", "one\n").InitGit()
	r.WriteFile("a.md", "two\n")
	c := commitAll(r, "a change")
	blob := r.Git("rev-parse", "HEAD:a.md")
	for _, hash := range []string{c, blob} {
		if code, out := check(t, r.Dir, hash[:7]); code != 0 {
			t.Errorf("%s: exit %d, want 0:\n%s", hash[:7], code, out)
		}
	}
}

func TestChecksUntrackedFilesButNotIgnoredOnes(t *testing.T) {
	r := testrepo.New(t).WriteFile(".gitignore", "ignored.md\n").InitGit()
	r.WriteFile("ignored.md", "about "+word+"\n")
	if code, out := check(t, r.Dir, word); code != 0 {
		t.Errorf("an ignored file: exit %d, want 0:\n%s", code, out)
	}
	r.WriteFile("new.md", "about "+word+"\n")
	wantFound(t, r.Dir, word, "new.md")
}

func TestTheListComesFromTheFileWhenTheVariableIsntSet(t *testing.T) {
	r := testrepo.New(t).WriteFile(".gitignore", "/.forbidden-words\n").
		WriteFile("a.md", "about "+word+"\n").InitGit()
	r.WriteFile(".forbidden-words", "# our words\n\n  "+word+"  \r\n")
	if code, out := check(t, r.Dir, ""); code != 1 {
		t.Errorf("from the file: exit %d, want 1:\n%s", code, out)
	}
	if code, out := check(t, r.Dir, "somethingelse"); code != 0 {
		t.Errorf("the variable should win over the file: exit %d, want 0:\n%s", code, out)
	}
}

func TestNoListFailsRatherThanPasses(t *testing.T) {
	r := testrepo.New(t).WriteFile("a.md", "Nothing to see.\n").InitGit()
	for name, list := range map[string]string{"none": "", "only comments": "# nothing yet\n\n"} {
		t.Run(name, func(t *testing.T) {
			if code, out := check(t, r.Dir, list); code != 2 || !strings.Contains(out, "nothing was checked") {
				t.Errorf("exit %d, want 2:\n%s", code, out)
			}
		})
	}
}

func TestAnEmptyRepoIsChecked(t *testing.T) {
	r := testrepo.New(t).WriteFile("a.md", "about "+word+"\n")
	r.Git("init", "-q", "-b", "main")
	wantFound(t, r.Dir, word, "a.md")
}

func TestOnGitHubEachFormOfAWordIsMasked(t *testing.T) {
	r := testrepo.New(t).WriteFile("a.md", "Nothing to see.\n").InitGit()
	code, out := check(t, r.Dir, "ZorBlatt", "GITHUB_ACTIONS=true")
	if code != 0 {
		t.Errorf("exit %d, want 0:\n%s", code, out)
	}
	for _, form := range []string{"ZorBlatt", word, "ZORBLATT"} {
		if !strings.Contains(out, "::add-mask::"+form+"\n") {
			t.Errorf("%s isn't masked:\n%s", form, out)
		}
	}
}

func TestTheDocsRepoHasTheSameScript(t *testing.T) {
	docs := testrepo.SprintdownDocs(t)
	here, err := os.ReadFile("../../scripts/check-words.sh")
	if err != nil {
		t.Fatal(err)
	}
	there, err := os.ReadFile(filepath.Join(docs, "scripts", "check-words.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(here, there) {
		t.Error("scripts/check-words.sh differs from the copy in sprintdown-docs")
	}
}
