package agent

import (
	"net/http"
	"sync"
	"time"
)

// PageSeen notices when one of Study Guard's pages really loaded in a browser: every load of the page asks
// for its script (/app.js, served with Cache-Control: no-store, so never from a cache), which a window that
// stays blank never does. The launcher of the app window waits for this sign (N1).
type PageSeen struct {
	Now  func() time.Time
	mu   sync.Mutex
	last time.Time
}

// Wrap passes every request to h and notes a successful GET of the page's script.
func (p *PageSeen) Wrap(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/app.js" {
			h.ServeHTTP(w, r)
			return
		}
		sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
		h.ServeHTTP(sw, r)
		if sw.code == http.StatusOK {
			p.mark()
		}
	})
}

func (p *PageSeen) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *PageSeen) mark() {
	t := p.now()
	p.mu.Lock()
	if t.After(p.last) {
		p.last = t
	}
	p.mu.Unlock()
}

// Since: did a page load at or after t?
func (p *PageSeen) Since(t time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.last.IsZero() && !p.last.Before(t)
}

type statusWriter struct {
	http.ResponseWriter
	code  int
	wrote bool
}

func (s *statusWriter) WriteHeader(c int) {
	if !s.wrote {
		s.code, s.wrote = c, true
	}
	s.ResponseWriter.WriteHeader(c)
}

func (s *statusWriter) Write(b []byte) (int, error) {
	s.wrote = true
	return s.ResponseWriter.Write(b)
}
