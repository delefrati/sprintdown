package server

import (
	"net/http"
	"os"

	"sprintdown/internal/config"
)

// settingsJSON is the settings in effect for this serve, after flags and
// environment variables. It's for the Settings page: the paths aren't for plugins,
// and the token is never in it.
type settingsJSON struct {
	// SettingsFile is empty when there's no settings file.
	SettingsFile      string          `json:"settings_file"`
	Repo              string          `json:"repo"`
	TicketsDir        string          `json:"tickets_dir"`
	SprintsFile       string          `json:"sprints_file"`
	IDPrefix          string          `json:"id_prefix"`
	IDPattern         string          `json:"id_pattern"`
	Statuses          []string        `json:"statuses"`
	DoneStatuses      []string        `json:"done_statuses"`
	CancelledStatuses []string        `json:"cancelled_statuses"`
	Branch            string          `json:"branch"`
	Remote            string          `json:"remote"`
	AvatarURL         string          `json:"avatar_url"`
	People            []config.Person `json:"people"`
	Modules           []string        `json:"modules"`
	RequiredFields    []string        `json:"required_fields"`
	RequiredText      []string        `json:"required_text"`
	AllowedPoints     []float64       `json:"allowed_points"`
	RulesFrom         int             `json:"rules_from"`
	Port              int             `json:"port"`
	NoPush            bool            `json:"no_push"`
	PullEvery         string          `json:"pull_every"`
}

// handleSettings is GET /api/settings.
func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	st, _, _ := s.current()
	c := st.cfg
	file := s.file
	if _, err := os.Stat(file); err != nil {
		file = ""
	}
	port := s.Port
	if port == 0 {
		port = c.Port
	}
	writeJSON(w, http.StatusOK, settingsJSON{
		SettingsFile: file, Repo: s.repo, TicketsDir: c.TicketsDir, SprintsFile: c.SprintsFile,
		IDPrefix: c.IDPrefix, IDPattern: c.IDPattern, Statuses: c.Statuses, DoneStatuses: c.DoneStatuses,
		CancelledStatuses: c.CancelledStatuses, Branch: c.Branch, Remote: c.Remote, AvatarURL: c.AvatarURL,
		People: c.People, Modules: c.Modules, RequiredFields: c.RequiredFields, RequiredText: c.RequiredText, AllowedPoints: c.AllowedPoints,
		RulesFrom: c.RulesFrom, Port: port, NoPush: c.NoPush, PullEvery: c.PullEvery.String(),
	})
}
