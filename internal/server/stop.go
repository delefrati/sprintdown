package server

import (
	"net/http"
	"path/filepath"
)

// StopResponse answers POST /api/stop. Repo is the repo this server shows.
type StopResponse struct {
	Repo  string `json:"repo"`
	Error string `json:"error,omitempty"`
}

// handleStop stops this server the way Ctrl+C does, when the request names the
// repo it shows. Every serve shares one token, and a serve that moved can sit on
// another project's usual port, so the token alone could stop the wrong one.
func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Repo string `json:"repo"`
	}
	if err := decode(w, r, 64<<10, &req); err != nil || req.Repo == "" {
		writeJSON(w, http.StatusBadRequest, StopResponse{Error: "bad request: send repo, the path of the project to stop"})
		return
	}
	if realPath(req.Repo) != realPath(s.repo) {
		writeJSON(w, http.StatusConflict, StopResponse{Repo: s.repo, Error: "this serve is showing " + s.repo + ", not " + req.Repo})
		return
	}
	writeJSON(w, http.StatusOK, StopResponse{Repo: s.repo})
	// Shutting down waits for this handler, so the answer still goes out.
	s.OnStop()
}

// realPath is path with its symlinks followed, or path when it can't be.
func realPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}
