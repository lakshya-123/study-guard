package server

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"studyguard/core"
)

var extOrigin = "chrome-extension://" + core.ExtensionID

func selfOf(s *Server) string { return "http://127.0.0.1:" + strconv.Itoa(s.Port) }

// serve starts a server around s (already configured) on a free port.
func serve(t *testing.T, s *Server) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.ListenOn(ln)
	go s.Serve()
	t.Cleanup(s.Close)
	return "http://127.0.0.1:" + strconv.Itoa(s.Port)
}

func jsonOf(t *testing.T, body string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatalf("not JSON: %v %q", err, body)
	}
	return m
}

func TestMarkOverHTTP(t *testing.T) {
	s, base := start(t)
	h := map[string]string{"X-SG": "1", "Content-Type": "application/json"}
	self := selfOf(s)

	c, out := do(t, "POST", base+"/api/mark", self, "", `{"host":"www.Example.org","study":true}`, h)
	if c != 200 {
		t.Fatalf("mark study: %d %s", c, out)
	}
	msg, _ := jsonOf(t, out)["message"].(string)
	if !strings.Contains(msg, "example.org") || !strings.Contains(msg, "from tomorrow (4\u00a0AM)") || !strings.Contains(msg, "2 marks left today") {
		t.Fatalf("message: %q", msg)
	}
	if sn := s.E.Snap(time.Second); sn.MarksLeft != 2 || len(sn.Marked) != 1 || sn.Marked[0] != "example.org" {
		t.Fatalf("engine: left %d marked %v", sn.MarksLeft, sn.Marked)
	}

	// Refusals come back as 400 with the engine's own words.
	for _, tc := range []struct{ body, want string }{
		{`{"host":"youtube.com","study":true}`, "off-task list"},
		{`{"host":"","study":true}`, core.ErrMarkWhat.Error()},
		{`{"host":"example.net"}`, "Say whether"},
		{`{"host":`, "couldn't be read"},
		{``, "Say whether"},
	} {
		c, out := do(t, "POST", base+"/api/mark", self, "", tc.body, h)
		if c != 400 || !strings.Contains(jsonOf(t, out)["error"].(string), tc.want) {
			t.Errorf("%q: %d %s", tc.body, c, out)
		}
	}

	c, out = do(t, "POST", base+"/api/mark", self, "", `{"host":"https://www.reddit.com/r/x","study":false}`, h)
	if c != 200 || jsonOf(t, out)["message"] != "reddit.com now counts as off-task." {
		t.Fatalf("not study: %d %s", c, out)
	}

	// The daily limit: two more study marks, then a refusal.
	for i, host := range []string{"a-site.org", "b-site.org"} {
		c, out := do(t, "POST", base+"/api/mark", self, "", `{"host":"`+host+`","study":true}`, h)
		if c != 200 {
			t.Fatalf("mark %d: %d %s", i, c, out)
		}
		if i == 1 && !strings.Contains(out, "No marks left today") {
			t.Fatalf("last mark message: %s", out)
		}
	}
	c, out = do(t, "POST", base+"/api/mark", self, "", `{"host":"c-site.org","study":true}`, h)
	if c != 400 || jsonOf(t, out)["error"] != core.ErrMarkLimit.Error() {
		t.Fatalf("fourth mark: %d %s", c, out)
	}
}

func TestMarkOnWatchOnlyDay(t *testing.T) {
	st := core.NewState("2026-12-15")
	e := core.NewEngine(st, time.UTC, nil, nil)
	e.Tick(core.Obs{Mono: time.Second, Wall: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC), Fg: core.Window{Exe: "explorer.exe"}})
	s := &Server{E: e}
	base := serve(t, s)
	if !e.Snap(0).WatchOnly {
		t.Skip("a new state is not watch-only in this core")
	}
	c, out := do(t, "POST", base+"/api/mark", selfOf(s), "", `{"host":"example.org","study":true}`, map[string]string{"X-SG": "1"})
	if c != 200 || jsonOf(t, out)["message"] != "example.org now counts as study." {
		t.Fatalf("watch-only mark: %d %s", c, out)
	}
}

func TestExtensionOriginRules(t *testing.T) {
	s, base := start(t)
	h := map[string]string{"X-SG": "1", "Content-Type": "application/json"}

	// The extension may call /api/mark (with the header) and /api/block.
	c, out := do(t, "POST", base+"/api/mark", extOrigin, "", `{"host":"example.org","study":false}`, h)
	if c != 200 {
		t.Fatalf("ext mark: %d %s", c, out)
	}
	if c, _ := do(t, "POST", base+"/api/mark", extOrigin, "", `{"host":"example.org","study":false}`, map[string]string{"Content-Type": "application/json"}); c != 403 {
		t.Fatalf("ext mark without X-SG: %d", c)
	}
	req, _ := http.NewRequest("GET", base+"/api/block", nil)
	req.Header.Set("Origin", extOrigin)
	req.Header.Set("X-SG", "1")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Access-Control-Allow-Origin") != extOrigin {
		t.Fatalf("ext block: %d %q", res.StatusCode, res.Header.Get("Access-Control-Allow-Origin"))
	}
	if c, _ := do(t, "OPTIONS", base+"/api/mark", extOrigin, "", "", nil); c != 204 {
		t.Fatalf("ext preflight on mark: %d", c)
	}

	// Nowhere else.
	for _, p := range []string{"/api/snap", "/api/review", "/api/info", "/api/day", "/api/week"} {
		if c, _ := do(t, "GET", base+p, extOrigin, "", "", nil); c != 403 {
			t.Errorf("ext GET %s: %d", p, c)
		}
	}
	for _, p := range []string{"/api/settings", "/api/enforce-now", "/api/pass/request", "/api/away"} {
		if c, _ := do(t, "POST", base+p, extOrigin, "", "{}", h); c != 403 {
			t.Errorf("ext POST %s: %d", p, c)
		}
	}
	if c, _ := do(t, "OPTIONS", base+"/api/settings", extOrigin, "", "", nil); c != 403 {
		t.Errorf("ext preflight on settings answered")
	}

	// Other origins stay refused on the new paths too.
	for _, o := range []string{"https://evil.example", "chrome-extension://otherextensionid", "null"} {
		if c, _ := do(t, "POST", base+"/api/mark", o, "", `{"host":"example.org","study":true}`, h); c != 403 {
			t.Errorf("%s mark: %d", o, c)
		}
		if c, _ := do(t, "GET", base+"/api/block", o, "", "", nil); c != 403 {
			t.Errorf("%s block: %d", o, c)
		}
		if c, _ := do(t, "GET", base+"/api/review", o, "", "", nil); c != 403 {
			t.Errorf("%s review: %d", o, c)
		}
		if c, _ := do(t, "OPTIONS", base+"/api/mark", o, "", "", nil); c != 403 {
			t.Errorf("%s preflight: %d", o, c)
		}
	}
	// A POST with no Origin at all (a local script) is refused as before.
	if c, _ := do(t, "POST", base+"/api/mark", "", "", `{"host":"example.org","study":true}`, h); c != 403 {
		t.Errorf("no-origin mark: %d", c)
	}
	// Our own page can read /api/block without the header.
	if c, _ := do(t, "GET", base+"/api/block", selfOf(s), "", "", nil); c != 200 {
		t.Errorf("own page block: %d", c)
	}
}

func TestBlockEndpoint(t *testing.T) {
	s, base := start(t)
	c, out := do(t, "GET", base+"/api/block", "", "", "", nil)
	if c != 200 {
		t.Fatal(c, out)
	}
	m := jsonOf(t, out)
	if m["reason"] != "other" || m["endsText"] != "" {
		t.Fatalf("no block: %s", out)
	}
	if _, ok := m["backURL"]; !ok {
		t.Fatalf("backURL missing: %s", out)
	}
	if _, err := s.E.StartFocus(30); err != nil {
		t.Fatal(err)
	}
	_, out = do(t, "GET", base+"/api/block", extOrigin, "", "", nil)
	m = jsonOf(t, out)
	if m["reason"] != "focus" || !strings.Contains(m["endsText"].(string), "focus block ends at 10:30\u00a0AM") {
		t.Fatalf("focus block: %s", out)
	}
}

func TestReviewEndpoint(t *testing.T) {
	s, base := start(t)
	c, out := do(t, "GET", base+"/api/review", "", "", "", nil)
	if c != 200 || strings.TrimSpace(out) != "[]" {
		t.Fatalf("empty review should be []: %d %s", c, out)
	}
	w := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	for i := 2; i <= 20; i++ {
		s.E.Tick(core.Obs{Mono: time.Duration(i) * time.Second, Wall: w.Add(time.Duration(i-1) * time.Second), Fg: core.Window{Exe: "notepad.exe", Title: "notes - Notepad"}})
	}
	_, out = do(t, "GET", base+"/api/review", "", "", "", nil)
	var rows []core.ReviewRow
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) == 0 || rows[0].Name != "notepad.exe" || rows[0].Kind != "app" || rows[0].Seconds < 10 {
		t.Fatalf("review: %v %s", err, out)
	}
}

func TestInfoFields(t *testing.T) {
	s, base := start(t)
	s.Hooks.Info = func() map[string]any {
		return map[string]any{"version": "1.1.0", "day": "forged", "serviceRunning": true}
	}
	// The watchdog sends no Origin.
	c, out := do(t, "GET", base+"/api/info", "", "", "", nil)
	if c != 200 {
		t.Fatal(c, out)
	}
	m := jsonOf(t, out)
	want := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC).Unix()
	if m["day"] != "2026-12-15" || m["offSec"] != float64(0) || m["tick"] != float64(want) || m["version"] != "1.1.0" || m["serviceRunning"] != true {
		t.Fatalf("info: %s", out)
	}
	// The watchdog's parse: pointers, as in cmd/sgsvc.
	var ai struct {
		Day    *string `json:"day"`
		OffSec *int    `json:"offSec"`
		Tick   *int64  `json:"tick"`
	}
	if err := json.Unmarshal([]byte(out), &ai); err != nil || ai.Tick == nil || *ai.Tick != want || ai.OffSec == nil || ai.Day == nil {
		t.Fatalf("watchdog parse: %v %+v", err, ai)
	}
}

func TestInfoWithoutEngine(t *testing.T) {
	var hits atomic.Int32
	s := &Server{Get: func() *core.Engine { return nil }}
	s.Hooks.Info = func() map[string]any { hits.Add(1); return map[string]any{"session": 1} }
	base := serve(t, s)
	c, out := do(t, "GET", base+"/api/info", "", "", "", nil)
	if c != 200 {
		t.Fatal(c, out)
	}
	m := jsonOf(t, out)
	if m["day"] != "" || m["offSec"] != float64(-1) || m["tick"] != float64(0) || m["session"] != float64(1) || hits.Load() != 1 {
		t.Fatalf("paused info: %s", out)
	}
	// Everything else says paused (503), the extension's paths included.
	h := map[string]string{"X-SG": "1"}
	for _, tc := range []struct{ method, path, origin string }{
		{"GET", "/api/snap", ""}, {"GET", "/api/review", ""}, {"GET", "/api/block", extOrigin},
		{"POST", "/api/mark", extOrigin}, {"POST", "/api/mark", selfOf(s)},
	} {
		if c, _ := do(t, tc.method, base+tc.path, tc.origin, "", `{"host":"a.org","study":true}`, h); c != 503 {
			t.Errorf("%s %s: %d", tc.method, tc.path, c)
		}
	}
	if c, _ := do(t, "POST", base+"/ext/report", extOrigin, "", `{}`, nil); c != 503 {
		t.Errorf("report while paused: %d", c)
	}
}

func TestInfoBeforeFirstTick(t *testing.T) {
	e := core.NewEngine(core.NewState("2026-12-15"), time.UTC, nil, nil)
	s := &Server{E: e}
	base := serve(t, s)
	_, out := do(t, "GET", base+"/api/info", "", "", "", nil)
	if m := jsonOf(t, out); m["tick"] != float64(0) || m["day"] != "2026-12-15" {
		t.Fatalf("before the first tick: %s", out)
	}
}

// Many watchdog polls at once while the engine is busy: always answered, never racing.
func TestInfoConcurrent(t *testing.T) {
	s, base := start(t)
	var wg sync.WaitGroup
	stop := make(chan struct{})
	go func() {
		w := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
		for i := 2; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			s.E.Tick(core.Obs{Mono: time.Duration(i) * time.Second, Wall: w.Add(time.Duration(i-1) * time.Second), Fg: core.Window{Exe: "explorer.exe"}})
		}
	}()
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, out := do(t, "GET", base+"/api/info", "", "", "", nil)
			if c != 200 || jsonOf(t, out)["day"] == nil {
				t.Errorf("info: %d %s", c, out)
			}
		}()
	}
	wg.Wait()
	close(stop)
}

func TestCheckPeer(t *testing.T) {
	s, base := start(t)
	var allow atomic.Bool
	var seen atomic.Value
	s.Hooks.CheckPeer = func(addr string) bool { seen.Store(addr); return allow.Load() }
	rep := `{"focusedWindow":1,"tabs":[{"id":1,"windowId":1,"url":"https://claude.ai/artifact/x","title":"Notes","active":true}]}`
	h := map[string]string{"X-SG": "1", "Content-Type": "application/json"}
	calls := []struct{ method, path, body string }{
		{"POST", "/ext/report", rep},
		{"POST", "/api/mark", `{"host":"example.org","study":false}`},
		{"GET", "/api/block", ""},
	}
	for _, c := range calls {
		if code, _ := do(t, c.method, base+c.path, extOrigin, "", c.body, h); code != 403 {
			t.Errorf("not Chrome, %s: %d", c.path, code)
		}
	}
	if a, _ := seen.Load().(string); !strings.HasPrefix(a, "127.0.0.1:") {
		t.Errorf("CheckPeer got %q", a)
	}
	// Our own page isn't asked about (it isn't the extension).
	seen.Store("")
	if code, _ := do(t, "POST", base+"/api/mark", selfOf(s), "", `{"host":"example.org","study":false}`, h); code != 200 {
		t.Errorf("own page with CheckPeer false: %d", code)
	}
	if a, _ := seen.Load().(string); a != "" {
		t.Errorf("CheckPeer asked for our own page")
	}
	allow.Store(true)
	for _, c := range calls {
		if code, out := do(t, c.method, base+c.path, extOrigin, "", c.body, h); code != 200 {
			t.Errorf("Chrome, %s: %d %s", c.path, code, out)
		}
	}
}

func TestReportBodySize(t *testing.T) {
	_, base := start(t)
	h := map[string]string{"Content-Type": "application/json"}
	for _, b := range []string{"", "   \n"} {
		if c, out := do(t, "POST", base+"/ext/report", extOrigin, "", b, h); c != 400 || !strings.Contains(out, "empty") {
			t.Errorf("empty body %q: %d %s", b, c, out)
		}
	}
	// A normal report at the extension's maximum: 20 tabs with a 4 KB url and a 4 KB title each (~165 KB).
	var tabs []string
	for i := 0; i < 20; i++ {
		u := "https://claude.ai/artifact/" + strconv.Itoa(i) + "#" + strings.Repeat("u", 4000)
		tabs = append(tabs, `{"id":`+strconv.Itoa(i+1)+`,"windowId":1,"url":"`+u+`","title":"`+strings.Repeat("é", 2048)+`","active":`+strconv.FormatBool(i == 0)+`}`)
	}
	if c, out := do(t, "POST", base+"/ext/report", extOrigin, "", `{"focusedWindow":1,"tabs":[`+strings.Join(tabs, ",")+`]}`, h); c != 200 {
		t.Errorf("full-size report: %d %.200s", c, out)
	}
	big := `{"focusedWindow":1,"tabs":[{"id":1,"windowId":1,"url":"https://x.org/` + strings.Repeat("a", maxReportBody) + `","title":"x","active":true}]}`
	if c, out := do(t, "POST", base+"/ext/report", extOrigin, "", big, h); c != 413 || !strings.Contains(out, "too large") {
		t.Errorf("oversize: %d %.200s", c, out)
	}
	// Other API bodies keep their 1 MB limit.
	s2, base2 := start(t)
	huge := `{"text":"` + strings.Repeat("a", maxAPIBody) + `"}`
	if c, _ := do(t, "POST", base2+"/api/problem", selfOf(s2), "", huge, map[string]string{"X-SG": "1"}); c != 413 {
		t.Errorf("oversize problem: %d", c)
	}
}

// The screens must work offline: nothing loaded from another address.
func TestUIHasNoExternalResources(t *testing.T) {
	ext := regexp.MustCompile(`(?i)(src|href)\s*=\s*["']?(https?:)?//|url\(\s*["']?(https?:)?//|@import|fetch\(\s*["'\x60]https?:`)
	for _, f := range []string{"ui/index.html", "ui/app.js", "ui/style.css"} {
		b, err := uiFiles.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := ext.Find(b); m != nil {
			t.Errorf("%s loads something from outside: %q", f, m)
		}
	}
	js, _ := uiFiles.ReadFile("ui/app.js")
	if strings.Contains(string(js), "info.service ") || strings.Contains(string(js), "info.service)") {
		t.Errorf("Help still reads info.service (the server sends serviceRunning)")
	}
}

// node --check on each UI script, and the small DOM-free UI checks in testdata/ui_check.cjs, when node is here.
func TestUIScripts(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	files, _ := filepath.Glob("ui/*.js")
	for _, f := range files {
		if out, err := exec.Command(node, "--check", f).CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", f, err, out)
		}
	}
	// Real snapshots: the watch-only first day, and a blocking day with a focus block, a mark and a
	// looser change waiting for tomorrow.
	dir := t.TempDir()
	w := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	watch := core.NewEngine(core.NewState("2026-12-15"), time.UTC, nil, nil)
	busy := core.NewEngine(func() *core.State { st := core.NewState("2026-12-15"); st.EnforceEarly = true; return st }(), time.UTC, nil, nil)
	for i := 1; i <= 1200; i++ {
		o := core.Obs{Mono: time.Duration(i) * time.Second, Wall: w.Add(time.Duration(i) * time.Second), Fg: core.Window{Exe: "notepad.exe", Title: "notes - Notepad"}}
		if i > 600 {
			o.Fg = core.Window{Exe: "wordpad.exe", Title: "Document - WordPad"}
		}
		watch.Tick(o)
		busy.Tick(o)
	}
	if _, err := busy.StartFocus(30); err != nil {
		t.Fatal(err)
	}
	if err := busy.MarkSite("example.org", true, w); err != nil {
		t.Fatal(err)
	}
	loose := busy.Snap(0).Settings
	loose.LimitMin = 90
	busy.EditSettings(loose)
	args := []string{"testdata/ui_check.cjs", "ui/app.js"}
	for i, e := range []*core.Engine{watch, busy} {
		b, _ := json.Marshal(e.Snap(1200 * time.Second))
		f := filepath.Join(dir, "snap"+strconv.Itoa(i)+".json")
		if err := os.WriteFile(f, b, 0o600); err != nil {
			t.Fatal(err)
		}
		args = append(args, f)
	}
	// The busy day's record and week, so the checks also run on the engine's own day and week answers.
	day, err := busy.PastDay(busy.Snap(0).Day)
	if err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]any{"day": day, "week": busy.Week(7)} {
		b, _ := json.Marshal(v)
		f := filepath.Join(dir, name+".json")
		if err := os.WriteFile(f, b, 0o600); err != nil {
			t.Fatal(err)
		}
		args = append(args, name+"="+f)
	}
	if !watch.Snap(0).WatchOnly || busy.Snap(0).Pending == nil {
		t.Fatalf("test snapshots aren't what they should be")
	}
	out, err := exec.Command(node, args...).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "ui_check ok") {
		t.Errorf("ui_check.cjs: %v\n%s", err, out)
	}
	if d := os.Getenv("SG_UI_SNAPS"); d != "" {
		for i := 0; i < 2; i++ {
			b, _ := os.ReadFile(filepath.Join(dir, "snap"+strconv.Itoa(i)+".json"))
			os.WriteFile(filepath.Join(d, "snap"+strconv.Itoa(i)+".json"), b, 0o600)
		}
	}
}

// A step stuck inside the engine lock must not stop /api/info from answering: it answers at once with the
// last values, so the old tick shows the watchdog that counting stopped.
func TestInfoWhileEngineStuck(t *testing.T) {
	s, base := start(t)
	_, out := do(t, "GET", base+"/api/info", "", "", "", nil)
	first := jsonOf(t, out)
	release := make(chan struct{})
	var calls atomic.Int32
	s.infoFn = func(e *core.Engine) core.Info {
		calls.Add(1)
		<-release
		return e.Info()
	}
	defer close(release)
	for i := 0; i < 5; i++ {
		t0 := time.Now()
		c, out := do(t, "GET", base+"/api/info", "", "", "", nil)
		if d := time.Since(t0); c != 200 || d > 2*time.Second {
			t.Fatalf("info while stuck: %d after %v", c, d)
		}
		m := jsonOf(t, out)
		if m["tick"] != first["tick"] || m["day"] != "2026-12-15" {
			t.Fatalf("info while stuck: %s, want the last values %v", out, first)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("%d calls waiting on the engine, want 1 (no pile-up)", n)
	}
}
