// Package server serves the Study Guard screens and the extension's API on 127.0.0.1.
package server

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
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
	// CheckPeer says whether the TCP peer (r.RemoteAddr) of a request with the extension's Origin is really
	// Chrome. It is asked for /ext/report, /api/mark and /api/block from the extension; false = 403.
	// nil allows everything. It should fail open (return true) when it can't tell.
	CheckPeer func(remoteAddr string) bool
}

// Body size limits. An extension report carries only the active, audible or playing tabs, each with its url
// and title cut to 4 KB by the extension, so 256 KB is room for about 30 tabs at the maximum size.
const (
	maxReportBody = 256 << 10
	maxAPIBody    = 1 << 20
)

// errTooBig is returned by readBody when the body is over its limit (sent as 413).
var errTooBig = errors.New("That request is too large.")

// errEmpty is returned when a body that must carry data is empty.
var errEmpty = errors.New("That request was empty.")

// Server is the HTTP side.
type Server struct {
	E     *core.Engine        // used when Get is nil (tests)
	Get   func() *core.Engine // the engine in use; nil while another account's Study Guard is counting
	Mono  func() time.Duration
	Hooks Hooks
	Port  int
	ln    net.Listener
	srv   *http.Server

	infoMu   sync.Mutex
	infoBusy bool         // an Engine.Info call is in flight
	infoEng  *core.Engine // the engine infoLast came from
	infoLast core.Info
	infoFn   func(*core.Engine) core.Info // tests: stands in for Engine.Info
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

// extPaths are the API paths the Chrome extension may call besides /ext/report (from its block page and strip).
var extPaths = map[string]bool{"/api/mark": true, "/api/block": true}

// peerOK asks CheckPeer (if set) whether the connection really comes from Chrome.
func (s *Server) peerOK(r *http.Request) bool {
	return s.Hooks.CheckPeer == nil || s.Hooks.CheckPeer(r.RemoteAddr)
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
		if r.URL.Path == "/manifest.webmanifest" {
			// The web app manifest gives the tray's app window its caption colour.
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		static.ServeHTTP(w, r)
	}))
	api := func(path string, method string, h func(r *http.Request) (any, error)) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			o := r.Header.Get("Origin")
			fromExt := extPaths[path] && o == s.extOrigin()
			if fromExt {
				if !s.peerOK(r) {
					http.Error(w, "forbidden", http.StatusForbidden)
					return
				}
				w.Header().Set("Access-Control-Allow-Origin", o)
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-SG")
				w.Header().Set("Access-Control-Allow-Methods", method)
				w.Header().Set("Vary", "Origin")
			}
			if r.Method == http.MethodOptions {
				if fromExt {
					// The extension's background script needs no preflight, but answer one if Chrome sends it.
					w.WriteHeader(http.StatusNoContent)
					return
				}
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if r.Method != method {
				http.Error(w, "method", http.StatusMethodNotAllowed)
				return
			}
			if method == http.MethodPost {
				// Only our own pages (and our extension, on its two paths) may change things, and they send a
				// custom header no other site can send without asking first.
				if !(s.selfOrigin(o) || fromExt) || r.Header.Get("X-SG") != "1" {
					http.Error(w, "forbidden", http.StatusForbidden)
					return
				}
			} else if o != "" && !s.selfOrigin(o) && !fromExt {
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
		// The watchdog's fields come last so the hook can't overwrite them.
		inf, ok := s.engineInfo()
		m["day"], m["offSec"], m["tick"] = "", -1, int64(0)
		if ok {
			m["day"], m["offSec"] = inf.Day, inf.OffSec
			if !inf.Tick.IsZero() {
				m["tick"] = inf.Tick.Unix()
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
	api("/api/block", http.MethodGet, func(r *http.Request) (any, error) {
		// ?site= names the blocked site (a host or URL), so the page knows whether to offer "This is study".
		bi := s.engine().BlockInfoFor(time.Now(), r.URL.Query().Get("site"))
		sn := s.engine().Snap(mono())
		return map[string]any{"reason": bi.Reason, "endsText": bi.EndsText, "backURL": bi.BackURL, "canMarkStudy": bi.CanMarkStudy,
			"passesLeft": max(0, sn.PassesPerDay-sn.PassesUsed), "passMin": sn.Settings.PassMin, "studyMin": sn.StudyMin,
			"backTitle": bi.BackTitle, "focusLeftSec": focusLeftSec(sn)}, nil
	})
	api("/api/review", http.MethodGet, func(r *http.Request) (any, error) {
		rows := s.engine().DayReview()
		if rows == nil {
			rows = []core.ReviewRow{}
		}
		return rows, nil
	})

	api("/api/mark", http.MethodPost, func(r *http.Request) (any, error) {
		var b struct {
			Host  string `json:"host"`
			Study *bool  `json:"study"`
		}
		if err := readBody(r, &b, maxAPIBody); err != nil {
			return nil, err
		}
		if b.Study == nil {
			return nil, errors.New("Say whether it is study or not.")
		}
		e := s.engine()
		before := e.Snap(mono())
		if err := e.MarkSite(b.Host, *b.Study, time.Now()); err != nil {
			return nil, err
		}
		return map[string]string{"message": markMessage(b.Host, *b.Study, before, e.Snap(mono()))}, nil
	})
	api("/api/settings", http.MethodPost, func(r *http.Request) (any, error) {
		var raw json.RawMessage
		if err := readBody(r, &raw, maxAPIBody); err != nil {
			return nil, err
		}
		var n core.Settings
		var has struct {
			PdfNameStudy *bool `json:"pdfNameStudy"`
		}
		if err := json.Unmarshal(raw, &n); err != nil || json.Unmarshal(raw, &has) != nil {
			return nil, errors.New("That request couldn't be read.")
		}
		if has.PdfNameStudy == nil {
			// A page from before the setting doesn't send it: keep the choice as it is.
			n.PdfNameStudy = s.engine().ChosenSettings().PdfNameStudy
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
		if err := readBody(r, &b, maxAPIBody); err != nil {
			return nil, err
		}
		t, err := s.engine().ConfirmPass(b.Sentence)
		return map[string]any{"until": t}, err
	})
	api("/api/focus", http.MethodPost, func(r *http.Request) (any, error) {
		var b struct{ Min int }
		_ = readBody(r, &b, maxAPIBody)
		t, err := s.engine().StartFocus(b.Min)
		return map[string]any{"until": t}, err
	})
	api("/api/offline/start", http.MethodPost, func(r *http.Request) (any, error) {
		var b struct{ Subject string }
		_ = readBody(r, &b, maxAPIBody)
		return okMsg, s.engine().StartOffline(b.Subject)
	})
	api("/api/offline/confirm", http.MethodPost, func(r *http.Request) (any, error) { return okMsg, s.engine().ConfirmOffline() })
	api("/api/offline/pause", http.MethodPost, func(r *http.Request) (any, error) {
		var b struct{ Pause bool }
		_ = readBody(r, &b, maxAPIBody)
		return okMsg, s.engine().PauseOffline(b.Pause)
	})
	api("/api/offline/stop", http.MethodPost, func(r *http.Request) (any, error) { return okMsg, s.engine().StopOffline() })
	api("/api/away", http.MethodPost, func(r *http.Request) (any, error) {
		// subject (optional, with yes): one of the subjects the screens offer, or free text of up to 40
		// characters; recorded as offline study's subject is.
		var b struct {
			ID      int64
			Yes     bool
			Subject string
		}
		if err := readBody(r, &b, maxAPIBody); err != nil {
			return nil, err
		}
		return okMsg, s.engine().AnswerAwaySubject(b.ID, b.Yes, b.Subject)
	})
	api("/api/enforce-now", http.MethodPost, func(r *http.Request) (any, error) { s.engine().EnforceNow(); return okMsg, nil })
	api("/api/problem", http.MethodPost, func(r *http.Request) (any, error) {
		var b struct{ Text string }
		if err := readBody(r, &b, maxAPIBody); err != nil {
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

	// The extension's report. Only our extension may call it, from Chrome.
	mux.HandleFunc("/ext/report", func(w http.ResponseWriter, r *http.Request) {
		o := r.Header.Get("Origin")
		if o != s.extOrigin() || !s.peerOK(r) {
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
		if err := readJSON(r, &rep, maxReportBody, true); err != nil {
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
			// The same floored numbers the app shows (core.FloorMin), so the popup and pill match it.
			"studyMin": sn.StudyMin, "offUsedMin": sn.OffUsedMin, "offLeftMin": sn.OffLeftMin, "passLeftSec": sn.PassLeftSec,
			"goalMin": sn.GoalMin, "passesUsed": sn.PassesUsed, "passesPerDay": sn.PassesPerDay, "passMin": sn.Settings.PassMin,
			"noStudyMark": sn.NoStudyMark, "focusLeftSec": focusLeftSec(sn), "mode": sn.Mode, "dayStartHour": sn.Settings.DayStartHour,
		}, nil)
	})
	s.testRoutes(mux)
	return s.guard(mux)
}

// engineInfo returns the engine's day, off-task seconds and last tick without ever waiting on the engine
// lock for long: the watchdog must get an answer even while a step is stuck. A stuck engine shows as an old
// tick (the watchdog then reports it "hung"). ok is false when there is no engine (another account counts).
func (s *Server) engineInfo() (core.Info, bool) {
	e := s.engine()
	if e == nil {
		return core.Info{}, false
	}
	s.infoMu.Lock()
	if s.infoBusy {
		// The last call is still waiting for the lock: answer from the cache, don't pile up goroutines.
		last, same := s.infoLast, s.infoEng == e
		s.infoMu.Unlock()
		return last, same
	}
	s.infoBusy = true
	s.infoMu.Unlock()
	done := make(chan core.Info, 1)
	get := (*core.Engine).Info
	if s.infoFn != nil {
		get = s.infoFn
	}
	go func() {
		inf := get(e)
		s.infoMu.Lock()
		s.infoBusy, s.infoEng, s.infoLast = false, e, inf
		s.infoMu.Unlock()
		done <- inf
	}()
	select {
	case inf := <-done:
		return inf, true
	case <-time.After(300 * time.Millisecond):
		s.infoMu.Lock()
		defer s.infoMu.Unlock()
		return s.infoLast, s.infoEng == e
	}
}

// markName is what the person marked, as the screens show it: "example.com" or "vlc.exe".
func markName(raw string) string {
	x := strings.ToLower(strings.TrimSpace(raw))
	if i := strings.Index(x, "://"); i >= 0 {
		x = x[i+3:]
	}
	if i := strings.IndexAny(x, "/?#:"); i >= 0 {
		x = x[:i]
	}
	return strings.TrimSuffix(strings.TrimPrefix(x, "www."), ".")
}

// markMessage says in plain words what a mark did.
func markMessage(host string, study bool, before, after core.Snapshot) string {
	name := markName(host)
	if !study {
		return name + " now counts as off-task."
	}
	if before.WatchOnly {
		return name + " now counts as study."
	}
	start := after.Settings.DayStartHour
	h := start % 12
	if h == 0 {
		h = 12
	}
	ampm := "AM"
	if start >= 12 {
		ampm = "PM"
	}
	left := "No marks left today."
	switch after.MarksLeft {
	case 0:
	case 1:
		left = "1 mark left today."
	default:
		left = strconv.Itoa(after.MarksLeft) + " marks left today."
	}
	return name + " won't count against you for the rest of today, and counts as study from tomorrow (" +
		strconv.Itoa(h) + " " + ampm + "). " + left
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

// readBody reads a JSON body of at most max bytes (errTooBig above it). An empty body leaves v as it is.
func readBody(r *http.Request, v any, max int64) error { return readJSON(r, v, max, false) }

// readJSON is readBody; with required, an empty body is an error (errEmpty).
func readJSON(r *http.Request, v any, max int64, required bool) error {
	b, err := io.ReadAll(io.LimitReader(r.Body, max+1))
	if err != nil {
		return errors.New("That request couldn't be read.")
	}
	if int64(len(b)) > max {
		return errTooBig
	}
	if len(bytes.TrimSpace(b)) == 0 {
		if required {
			return errEmpty
		}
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
		code := http.StatusBadRequest
		if errors.Is(err, errTooBig) {
			code = http.StatusRequestEntityTooLarge
		}
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(v)
}

// focusLeftSec: whole seconds left in the focus block (0 when none), so countdowns elsewhere match the app's.
func focusLeftSec(sn core.Snapshot) int {
	if sn.FocusUntil == nil {
		return 0
	}
	return max(0, int(sn.FocusUntil.Sub(sn.Now)/time.Second))
}
