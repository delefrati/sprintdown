package server

import (
	"context"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"sprintdown/internal/config"
	"sprintdown/internal/worktree"
)

// ghTimeout is how long gh gets to answer. The page shows its other suggestions
// in the meantime, so this only limits how long a stuck gh is left running.
const ghTimeout = 15 * time.Second

// collabCache is the last answer about a repo's collaborators, which is kept for
// as long as serve runs. A failure isn't an answer, so it's asked again next time.
type collabCache struct {
	mu     sync.Mutex // held while asking, so one answer serves requests that overlap
	repo   string     // owner/repo the answer is for, "" before there's one
	logins []string
}

// handleCollaborators is GET /api/collaborators: the handles that can push to the
// repo, for the owner box's suggestions. It's a call of its own, not part of
// /api/board, as it can take a while. They're an optional extra, so it answers 200
// with none when they can't be had, and the board shows no error.
func (s *Server) handleCollaborators(w http.ResponseWriter, r *http.Request) {
	st, _, _ := s.current()
	logins := s.collaborators(st.cfg)
	if logins == nil {
		logins = []string{}
	}
	writeJSON(w, http.StatusOK, map[string][]string{"collaborators": logins})
}

// collaborators asks the user's own gh about c's remote, or returns the answer it
// already has. It's nil when the remote isn't on GitHub or gh can't answer.
func (s *Server) collaborators(c *config.Config) []string {
	url, err := worktree.Git(c.Repo, "remote", "get-url", c.Remote)
	if err != nil {
		return nil
	}
	repo := githubRepo(url)
	if repo == "" {
		return nil
	}
	s.collab.mu.Lock()
	defer s.collab.mu.Unlock()
	if s.collab.repo == repo {
		return s.collab.logins
	}
	logins, err := askGH(s.gh, repo)
	if err != nil {
		return nil
	}
	s.collab.repo, s.collab.logins = repo, logins
	return logins
}

// askGH runs gh, which uses the user's own login, for the logins of repo's
// collaborators. GitHub answers only users who can push.
func askGH(gh, repo string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, gh, "api", "--hostname", "github.com", "--paginate",
		"repos/"+repo+"/collaborators", "--jq", ".[].login")
	// A child can keep the output open after gh is killed.
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}

// remoteOnGitHub matches the ways to write a remote on github.com: a URL, with a
// user or a port if it has them, or the scp form, git@github.com:owner/repo.
var remoteOnGitHub = regexp.MustCompile(`(?i)^(?:(?:https?|ssh|git)://(?:[^/@]+@)?github\.com(?::\d+)?/|(?:[^/@:]+@)?github\.com:)` +
	`([a-z0-9-]+)/([a-z0-9._-]+?)(?:\.git)?/?$`)

// githubRepo is owner/repo for a remote's URL on github.com, or "" for any other.
// It goes into a path of GitHub's API, so "." and ".." don't count as a repo.
func githubRepo(url string) string {
	m := remoteOnGitHub.FindStringSubmatch(strings.TrimSpace(url))
	if m == nil || m[2] == "." || m[2] == ".." {
		return ""
	}
	return m[1] + "/" + m[2]
}
