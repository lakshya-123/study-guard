// Package server serves the Study Guard screens and the extension's API on 127.0.0.1.
package server

import (
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"studyguard/core"
)

//go:embed ui
var uiFiles embed.FS

// Ports tried in order.
var Ports = []int{47615, 47616, 47617}

// Hooks lets the agent react to button presses (show an overlay, open a window, uninstall check).
type Hooks struct {
	OnChange  func()                  // anything changed: save and re-tick soon
	OnProblem func(text string) error // problem report: saved to a file
	Info      func() map[string]any   // version, data folder, service state
	Problems  func() ([]map[string]any, error)
	CheckPeer func(remoteAddr string) bool // /ext/report only from chrome.exe; nil = allow (wired by the server lane)
}

// Server is the HTTP side.
type Server struct {
	E     *core.Engine        // used when Get is nil (tests)
	Get   func() *core.Engine // the engine in use; nil while another account's Study Guard is counting
	Mono  func() time.Duration
	Hooks Hooks
	Port  int
	ln    net.Listener
	srv   *http.Server
}

// Listen takes the first free port.
func (s *Server) Listen() error {
	var last error
	for _, p := range Ports {
		ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
		if err == nil {
			s.ln, s.Port = ln, p
			return nil
		}
		last = err
	}
	return last
}

// ListenOn uses a given listener (tests).
func (s *Server) ListenOn(ln net.Listener) {
	s.ln = ln
	s.Port = ln.Addr().(*net.TCPAddr).Port
}

// Serve blocks.
func (s *Server) Serve() error {
	s.srv = &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second}
	return s.srv.Serve(s.ln)
}

// Close stops the server.
func (s *Server) Close() {
	if s.srv != nil {
		s.srv.Close()
	}
}

// URL of a page.
func (s *Server) URL(page string) string {
	return "http://127.0.0.1:" + strconv.Itoa(s.Port) + "/" + strings.TrimPrefix(page, "/")
}

func (s *Server) engine() *core.Engine {
	if s.Get != nil {
		return s.Get()
	}
	return s.E
}

var errPaused = map[string]string{"error": "Another account on this laptop is using Study Guard right now. Switch back to it, or wait a few seconds."}

func (s *Server) extOrigin() string { return "chrome-extension://" + core.ExtensionID }

// allowedHost: the Host header must be our own address, so other sites can't reach us through DNS tricks.
func (s *Server) allowedHost(h string) bool {
	p := strconv.Itoa(s.Port)
	return h == "127.0.0.1:"+p || h == "localhost:"+p
}

func (s *Server) selfOrigin(o string) bool {
	p := strconv.Itoa(s.Port)
	return o == "http://127.0.0.1:"+p || o == "http://localhost:"+p
}

// Handler builds the routes with the checks around them.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(uiFiles, "ui")
	static := http.FileServer(http.FS(sub))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'")
		w.Header().Set("X-Frame-Options", "DENY")
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			b, err := uiFiles.ReadFile("ui/index.html")
			if err != nil {
				http.Error(w, "missing", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(b)
			return
		}
		static.ServeHTTP(w, r)
	}))
	api := func(path string, method string, h func(r *http.Request) (any, error)) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if r.Method != method {
				http.Error(w, "method", http.StatusMethodNotAllowed)
				return
			}
			o := r.Header.Get("Origin")
			if method == http.MethodPost {
				// Only our own pages may change things, and they send a custom header no other site can send without asking first.
				if !s.selfOrigin(o) || r.Header.Get("X-SG") != "1" {
					http.Error(w, "forbidden", http.StatusForbidden)
					return
				}
			} else if o != "" && !s.selfOrigin(o) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			if s.engine() == nil && path != "/api/info" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				json.NewEncoder(w).Encode(errPaused)
				return
			}
			out, err := h(r)
			writeJSON(w, out, err)
			if err == nil && method == http.MethodPost && s.Hooks.OnChange != nil {
				s.Hooks.OnChange()
			}
		})
	}
	mono := func() time.Duration {
		if s.Mono != nil {
			return s.Mono()
		}
		return 0
	}

	api("/api/snap", http.MethodGet, func(r *http.Request) (any, error) { return s.engine().Snap(mono()), nil })
	api("/api/week", http.MethodGet, func(r *http.Request) (any, error) {
		n, _ := strconv.Atoi(r.URL.Query().Get("n"))
		if n <= 0 || n > 60 {
			n = 7
		}
		return s.engine().Week(n), nil
	})
	api("/api/day", http.MethodGet, func(r *http.Request) (any, error) { return s.engine().PastDay(r.URL.Query().Get("d")) })
	api("/api/info", http.MethodGet, func(r *http.Request) (any, error) {
		m := map[string]any{"port": s.Port, "extensionId": core.ExtensionID}
		if s.Hooks.Info != nil {
			for k, v := range s.Hooks.Info() {
				m[k] = v
			}
		}
		return m, nil
	})
	api("/api/defaults", http.MethodGet, func(r *http.Request) (any, error) { return core.DefaultSettings(), nil })
	api("/api/problems", http.MethodGet, func(r *http.Request) (any, error) {
		if s.Hooks.Problems == nil {
			return []any{}, nil
		}
		return s.Hooks.Problems()
	})

	api("/api/settings", http.MethodPost, func(r *http.Request) (any, error) {
		var n core.Settings
		if err := readBody(r, &n); err != nil {
			return nil, err
		}
		return s.engine().EditSettings(n), nil
	})
	api("/api/settings/cancel", http.MethodPost, func(r *http.Request) (any, error) { s.engine().CancelPending(); return okMsg, nil })
	api("/api/pass/request", http.MethodPost, func(r *http.Request) (any, error) {
		t, err := s.engine().RequestPass()
		return map[string]any{"readyAt": t}, err
	})
	api("/api/pass/confirm", http.MethodPost, func(r *http.Request) (any, error) {
		var b struct{ Sentence string }
		if err := readBody(r, &b); err != nil {
			return nil, err
		}
		t, err := s.engine().ConfirmPass(b.Sentence)
		return map[string]any{"until": t}, err
	})
	api("/api/focus", http.MethodPost, func(r *http.Request) (any, error) {
		var b struct{ Min int }
		_ = readBody(r, &b)
		t, err := s.engine().StartFocus(b.Min)
		return map[string]any{"until": t}, err
	})
	api("/api/offline/start", http.MethodPost, func(r *http.Request) (any, error) {
		var b struct{ Subject string }
		_ = readBody(r, &b)
		return okMsg, s.engine().StartOffline(b.Subject)
	})
	api("/api/offline/confirm", http.MethodPost, func(r *http.Request) (any, error) { return okMsg, s.engine().ConfirmOffline() })
	api("/api/offline/pause", http.MethodPost, func(r *http.Request) (any, error) {
		var b struct{ Pause bool }
		_ = readBody(r, &b)
		return okMsg, s.engine().PauseOffline(b.Pause)
	})
	api("/api/offline/stop", http.MethodPost, func(r *http.Request) (any, error) { return okMsg, s.engine().StopOffline() })
	api("/api/away", http.MethodPost, func(r *http.Request) (any, error) {
		var b struct {
			ID  int64
			Yes bool
		}
		if err := readBody(r, &b); err != nil {
			return nil, err
		}
		return okMsg, s.engine().AnswerAway(b.ID, b.Yes)
	})
	api("/api/enforce-now", http.MethodPost, func(r *http.Request) (any, error) { s.engine().EnforceNow(); return okMsg, nil })
	api("/api/problem", http.MethodPost, func(r *http.Request) (any, error) {
		var b struct{ Text string }
		if err := readBody(r, &b); err != nil {
			return nil, err
		}
		b.Text = strings.TrimSpace(b.Text)
		if b.Text == "" {
			return nil, errors.New("Write what went wrong first.")
		}
		if len(b.Text) > 4000 {
			b.Text = b.Text[:4000]
		}
		if s.Hooks.OnProblem == nil {
			return okMsg, nil
		}
		return okMsg, s.Hooks.OnProblem(b.Text)
	})

	// The extension's report. Only our extension may call it.
	mux.HandleFunc("/ext/report", func(w http.ResponseWriter, r *http.Request) {
		o := r.Header.Get("Origin")
		if o != s.extOrigin() {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", o)
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "POST")
		w.Header().Set("Access-Control-Max-Age", "600")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		e := s.engine()
		if e == nil {
			http.Error(w, "paused", http.StatusServiceUnavailable)
			return
		}
		var rep core.BrowserReport
		if err := readBody(r, &rep); err != nil {
			writeJSON(w, nil, err)
			return
		}
		if len(rep.Tabs) > 500 {
			rep.Tabs = rep.Tabs[:500]
		}
		dec := e.Browser(rep, mono())
		sn := e.Snap(mono())
		writeJSON(w, map[string]any{
			"tabs": dec, "uiPort": s.Port, "blocking": sn.Blocking, "blockReason": sn.BlockReason,
			"offUsedMs": sn.OffUsedMs, "limitMin": sn.LimitMin, "studyMs": sn.Ms[core.BStudy], "watchOnly": sn.WatchOnly,
		}, nil)
	})
	return s.guard(mux)
}

var okMsg = map[string]bool{"ok": true}

func (s *Server) guard(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.allowedHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		h.ServeHTTP(w, r)
	})
}

func readBody(r *http.Request, v any) error {
	b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return err
	}
	if len(b) == 0 {
		return nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return errors.New("That request couldn't be read.")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(v)
}
