package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"sprintdown/internal/testrepo"
)

// secured starts a server with one ticket and returns it, its address
// (127.0.0.1:<port>) and its base URL.
func secured(t *testing.T) (*Server, string, string) {
	t.Helper()
	r := testrepo.New(t)
	r.Ticket(ticket("SPD-1", "todo", "backlog"))
	s, ts := start(t, r.Dir, "2026-11-10")
	u, _ := url.Parse(ts.URL)
	return s, u.Host, ts.URL
}

func TestAPINeedsTheToken(t *testing.T) {
	s, _, base := secured(t)
	for _, path := range []string{"/api/board", "/api/tickets/SPD-1"} {
		for name, token := range map[string]string{"no token": "", "wrong token": s.Token + "x", "another server's token": "AAAA"} {
			res, body := get(t, base+path, TokenHeader, token)
			if res.StatusCode != http.StatusUnauthorized || !strings.Contains(string(body), "token") {
				t.Errorf("%s with %s: status %d, body %s; want 401", path, name, res.StatusCode, body)
			}
		}
		if res, body := get(t, base+path, TokenHeader, s.Token); res.StatusCode != http.StatusOK {
			t.Errorf("%s with the token: status %d, body %s", path, res.StatusCode, body)
		}
	}
}

func TestPageLoadsWithoutTheToken(t *testing.T) {
	_, _, base := secured(t)
	for _, path := range []string{"/", "/assets/app.js", "/assets/style.css"} {
		if res, _ := get(t, base+path, TokenHeader, ""); res.StatusCode != http.StatusOK {
			t.Errorf("%s: status %d, want 200", path, res.StatusCode)
		}
	}
}

func TestOtherHostsAreRejected(t *testing.T) {
	_, addr, base := secured(t)
	_, port, _ := strings.Cut(addr, ":")
	// DNS rebinding: another site's name that resolves to 127.0.0.1.
	for _, host := range []string{"evil.example:" + port, "evil.example", "127.0.0.1:1", "127.0.0.1"} {
		for _, path := range []string{"/", "/api/board"} {
			if res, _ := get(t, base+path, "Host", host); res.StatusCode != http.StatusForbidden {
				t.Errorf("Host %s, %s: status %d, want 403", host, path, res.StatusCode)
			}
		}
	}
	for _, host := range []string{addr, "localhost:" + port, "LOCALHOST:" + port} {
		if res, _ := get(t, base+"/api/board", "Host", host); res.StatusCode != http.StatusOK {
			t.Errorf("Host %s: status %d, want 200", host, res.StatusCode)
		}
	}
}

func TestOtherOriginsAreRejected(t *testing.T) {
	_, addr, base := secured(t)
	_, port, _ := strings.Cut(addr, ":")
	for _, origin := range []string{"http://evil.example", "https://127.0.0.1:" + port, "http://127.0.0.1:1", "null"} {
		for _, path := range []string{"/", "/api/board"} {
			res, body := get(t, base+path, "Origin", origin)
			if res.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "not allowed") {
				t.Errorf("Origin %s, %s: status %d, body %s; want 403", origin, path, res.StatusCode, body)
			}
		}
	}
	for _, origin := range []string{"http://" + addr, "http://localhost:" + port} {
		if res, _ := get(t, base+"/api/board", "Origin", origin); res.StatusCode != http.StatusOK {
			t.Errorf("Origin %s: status %d, want 200", origin, res.StatusCode)
		}
	}
}

func TestEachStartHasItsOwnToken(t *testing.T) {
	a, _, _ := secured(t)
	b, _, _ := secured(t)
	if a.Token == "" || a.Token == b.Token || len(a.Token) < 40 {
		t.Errorf("tokens %q and %q: want two different long random tokens", a.Token, b.Token)
	}
}

func TestURLCarriesTheToken(t *testing.T) {
	s, addr, _ := secured(t)
	u, err := url.Parse(s.URL(addr))
	if err != nil || u.Host != addr || u.Query().Get("token") != s.Token {
		t.Errorf("URL %q: host %q, token %q", s.URL(addr), u.Host, u.Query().Get("token"))
	}
}

func TestGuardRunsBeforeRouting(t *testing.T) {
	// A request for an unknown path from another origin is rejected by the
	// guard, not answered with a 404 that would tell the page what exists.
	s, addr, _ := secured(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "http://"+addr+"/api/nope", nil)
	req.Header.Set("Origin", "http://evil.example")
	s.Handler(addr).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("status %d, want 403", rec.Code)
	}
}
