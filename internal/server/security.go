package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// TokenHeader carries the startup token on every API call. A custom header
// also means a page on another site can't send it without a CORS preflight,
// which this server never approves.
const TokenHeader = "X-Sprintdown-Token"

// tokenBytes is how many random bytes a token has.
const tokenBytes = 32

func newToken() (string, error) {
	b := make([]byte, tokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("startup token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// URL is the address to open in the browser: the page at addr, with the
// startup token for the page to pick up.
func (s *Server) URL(addr string) string {
	return "http://" + addr + "/?token=" + url.QueryEscape(s.Token)
}

// guard lets a request through only when it is for this server and comes
// from its own page, so other web pages can't drive it:
//
//   - Host must be this server's address, as 127.0.0.1 or localhost. This
//     blocks DNS rebinding, where another site's name points at 127.0.0.1.
//   - Origin, when the browser sends one, must be this server's page. This
//     blocks cross-site requests.
//   - API calls must carry the startup token in TokenHeader. The page itself
//     and its scripts hold no data, so they don't need it.
func guard(addr, token string, h http.Handler) http.Handler {
	_, port, _ := net.SplitHostPort(addr)
	hosts := map[string]bool{"127.0.0.1:" + port: true, "localhost:" + port: true}
	origins := map[string]bool{}
	for host := range hosts {
		origins["http://"+host] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hosts[strings.ToLower(r.Host)] {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": fmt.Sprintf("Host %q is not this server", r.Host)})
			return
		}
		if o := r.Header.Get("Origin"); o != "" && !origins[o] {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": fmt.Sprintf("requests from %q are not allowed", o)})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") &&
			subtle.ConstantTimeCompare([]byte(r.Header.Get(TokenHeader)), []byte(token)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing or wrong token: open the URL that sprintdown serve printed"})
			return
		}
		h.ServeHTTP(w, r)
	})
}
