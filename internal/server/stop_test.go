package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// stoppable is a server that counts the times it was asked to stop.
func stoppable(t *testing.T) (s *Server, base string, stops *atomic.Int32) {
	t.Helper()
	s, _, base = secured(t)
	stops = &atomic.Int32{}
	s.OnStop = func() { stops.Add(1) }
	return s, base, stops
}

func stopBody(t *testing.T, repo string) *strings.Reader {
	t.Helper()
	b, err := json.Marshal(map[string]string{"repo": repo})
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReader(string(b))
}

func TestStopNamingThisRepoStopsIt(t *testing.T) {
	s, base, stops := stoppable(t)
	res, body := doBody(t, "POST", base+"/api/stop", stopBody(t, s.Config().Repo), TokenHeader, s.Token)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	if stops.Load() != 1 {
		t.Errorf("stopped %d times", stops.Load())
	}
}

// A path to the same folder through a symlink is the same project, as it is for
// the usual port.
func TestStopFollowsSymlinks(t *testing.T) {
	s, base, stops := stoppable(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(s.Config().Repo, link); err != nil {
		t.Skip(err)
	}
	if res, body := doBody(t, "POST", base+"/api/stop", stopBody(t, link), TokenHeader, s.Token); res.StatusCode != http.StatusOK || stops.Load() != 1 {
		t.Fatalf("status %d, %d stops: %s", res.StatusCode, stops.Load(), body)
	}
}

func TestStopNamingAnotherRepoIsRefused(t *testing.T) {
	s, base, stops := stoppable(t)
	res, body := doBody(t, "POST", base+"/api/stop", stopBody(t, t.TempDir()), TokenHeader, s.Token)
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	var got StopResponse
	if err := json.Unmarshal(body, &got); err != nil || got.Repo != s.Config().Repo {
		t.Errorf("%v: %s, want it to name %s", err, body, s.Config().Repo)
	}
	if stops.Load() != 0 {
		t.Error("it stopped")
	}
}

func TestStopIsRefusedWithoutWhatItNeeds(t *testing.T) {
	s, base, stops := stoppable(t)
	repo := s.Config().Repo
	cases := []struct {
		name   string
		method string
		body   *strings.Reader
		header []string
		want   int
	}{
		{"no token", "POST", stopBody(t, repo), []string{TokenHeader, ""}, http.StatusUnauthorized},
		{"wrong token", "POST", stopBody(t, repo), []string{TokenHeader, s.Token + "x"}, http.StatusUnauthorized},
		{"another site", "POST", stopBody(t, repo), []string{TokenHeader, s.Token, "Origin", "http://example.com"}, http.StatusForbidden},
		{"a GET", "GET", strings.NewReader(""), []string{TokenHeader, s.Token}, http.StatusNotFound},
		{"no repo", "POST", strings.NewReader(`{}`), []string{TokenHeader, s.Token}, http.StatusBadRequest},
		{"not JSON", "POST", strings.NewReader(`x`), []string{TokenHeader, s.Token}, http.StatusBadRequest},
	}
	for _, c := range cases {
		res, body := doBody(t, c.method, base+"/api/stop", c.body, c.header...)
		if res.StatusCode != c.want {
			t.Errorf("%s: status %d, want %d: %s", c.name, res.StatusCode, c.want, body)
		}
	}
	if stops.Load() != 0 {
		t.Errorf("stopped %d times", stops.Load())
	}
}
