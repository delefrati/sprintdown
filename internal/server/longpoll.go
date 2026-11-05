package server

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The page hears about board changes at once: /api/board is a long-poll (see
// design.md, How the server works). A request that sends the ETag it has, and
// Prefer: wait=<seconds>, is held until the board changes, then answered at
// once. When the wait is up with no change, the answer is a 304. Without
// Prefer, a request is answered at once, as a plain conditional GET.

// MaxWait is the longest a request for the board is held, whatever it asks.
const MaxWait = 25 * time.Second

// recheck is how often a held request looks at the board again, for edits on
// disk that no request has read yet. Pulls, moves and reloads wake it at once.
const recheck = 500 * time.Millisecond

// boardView is the board as a request sees it, with changed, which is closed
// when it may have changed since.
type boardView struct {
	st      *state
	loc     *localView
	etag    string
	err     error
	changed <-chan struct{}
}

// boardNow returns the board as it is now. It notes that the page is open,
// so a held request keeps the background pulls going.
func (s *Server) boardNow() boardView {
	s.polled.Store(time.Now().UnixNano())
	s.mu.Lock()
	changed := s.changed // before reading, so a change while reading wakes the wait
	s.mu.Unlock()
	st, tag, err := s.current()
	loc := s.local(st.cfg)
	if loc != nil {
		tag += "\x00local: " + loc.print
	}
	return boardView{st: st, loc: loc, etag: etagOf(tag), err: err, changed: changed}
}

// waitForChange holds a request whose board is b until the board's ETag
// changes, for at most wait, and returns the board as it is then. It holds no
// lock while it waits, so moves and pulls go on. ctx ends it early, as when
// the page goes away or the server shuts down.
func (s *Server) waitForChange(ctx context.Context, b boardView, wait time.Duration) boardView {
	timeout := time.NewTimer(wait)
	defer timeout.Stop()
	tick := time.NewTicker(recheck)
	defer tick.Stop()
	for etag := b.etag; b.etag == etag; b = s.boardNow() {
		select {
		case <-b.changed:
		case <-tick.C:
		case <-timeout.C:
			return b
		case <-ctx.Done():
			return b
		}
	}
	return b
}

// wakeLocked wakes the requests waiting for the board to change, so they
// look again. Callers hold mu.
func (s *Server) wakeLocked() {
	close(s.changed)
	s.changed = make(chan struct{})
}

// preferWait is how long a request asks to be held, from its Prefer header,
// such as "wait=25" (RFC 7240), at most MaxWait. It's 0 when it doesn't ask.
func preferWait(prefer string) time.Duration {
	for _, p := range strings.Split(prefer, ",") {
		p, _, _ = strings.Cut(p, ";") // a preference's own parameters
		name, v, ok := strings.Cut(p, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(name), "wait") {
			continue
		}
		n, err := strconv.Atoi(strings.Trim(strings.TrimSpace(v), `"`))
		if err != nil || n <= 0 {
			return 0
		}
		return min(time.Duration(n)*time.Second, MaxWait)
	}
	return 0
}

// Serve answers requests on ln until ctx is done, then shuts down. Every
// request carries ctx, so the ones held for a change end at once and don't
// keep the server from stopping.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	hs := &http.Server{
		Handler:           s.Handler(ln.Addr().String()),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(shutdown)
		return nil
	}
}
