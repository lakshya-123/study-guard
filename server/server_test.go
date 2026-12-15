package server

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"studyguard/core"
)

func start(t *testing.T) (*Server, string) {
	t.Helper()
	st := core.NewState("2026-12-15")
	st.EnforceEarly = true
	e := core.NewEngine(st, time.UTC, nil, nil)
	e.Tick(core.Obs{Mono: time.Second, Wall: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC), Fg: core.Window{Exe: "explorer.exe"}})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{E: e, Mono: func() time.Duration { return time.Second }}
	s.ListenOn(ln)
	go s.Serve()
	t.Cleanup(s.Close)
	return s, "http://127.0.0.1:" + strconv.Itoa(s.Port)
}

func do(t *testing.T, method, url, origin, host, body string, hdr map[string]string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if host != "" {
		req.Host = host
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestPagesAndSnap(t *testing.T) {
	_, base := start(t)
	for _, p := range []string{"/", "/app.js", "/style.css"} {
		if c, b := do(t, "GET", base+p, "", "", "", nil); c != 200 || len(b) < 100 {
			t.Fatalf("%s: %d", p, c)
		}
	}
	c, b := do(t, "GET", base+"/api/snap", "", "", "", nil)
	if c != 200 {
		t.Fatal(c, b)
	}
	var sn core.Snapshot
	if err := json.Unmarshal([]byte(b), &sn); err != nil || sn.Day != "2026-12-15" || sn.LimitMin != 30 {
		t.Fatalf("snap: %v %+v", err, sn)
	}
}

func TestOtherSitesCantReachIt(t *testing.T) {
	s, base := start(t)
	self := "http://127.0.0.1:" + strconv.Itoa(s.Port)
	// DNS rebinding: wrong Host header.
	if c, _ := do(t, "GET", base+"/api/snap", "", "evil.example:"+strconv.Itoa(s.Port), "", nil); c != 403 {
		t.Fatalf("wrong host allowed: %d", c)
	}
	// Another site reading data.
	if c, _ := do(t, "GET", base+"/api/snap", "https://evil.example", "", "", nil); c != 403 {
		t.Fatalf("foreign origin read: %d", c)
	}
	// Another site changing settings, with and without the header.
	body := `{"limitMin":240}`
	if c, _ := do(t, "POST", base+"/api/settings", "https://evil.example", "", body, map[string]string{"X-SG": "1"}); c != 403 {
		t.Fatalf("foreign post: %d", c)
	}
	if c, _ := do(t, "POST", base+"/api/settings", "", "", body, nil); c != 403 {
		t.Fatalf("post without origin: %d", c)
	}
	if c, _ := do(t, "POST", base+"/api/settings", self, "", body, nil); c != 403 {
		t.Fatalf("post without header: %d", c)
	}
	if c, _ := do(t, "OPTIONS", base+"/api/settings", "https://evil.example", "", "", nil); c != 403 {
		t.Fatalf("preflight answered: %d", c)
	}
	// Our page can.
	if c, b := do(t, "POST", base+"/api/enforce-now", self, "", "{}", map[string]string{"X-SG": "1"}); c != 200 {
		t.Fatalf("own page refused: %d %s", c, b)
	}
}

func TestSettingsStricterNowLooserLater(t *testing.T) {
	s, base := start(t)
	self := "http://127.0.0.1:" + strconv.Itoa(s.Port)
	n := core.DefaultSettings()
	n.LimitMin = 120
	n.PassesPerDay = 1
	b, _ := json.Marshal(n)
	c, out := do(t, "POST", base+"/api/settings", self, "", string(b), map[string]string{"X-SG": "1", "Content-Type": "application/json"})
	if c != 200 {
		t.Fatal(c, out)
	}
	var st core.SettingsState
	json.Unmarshal([]byte(out), &st)
	if st.Active.LimitMin != 30 || st.Active.PassesPerDay != 1 || st.Pending == nil || st.Pending.LimitMin != 120 {
		t.Fatalf("got %+v", st)
	}
	if c, out := do(t, "POST", base+"/api/settings", self, "", "{bad json", map[string]string{"X-SG": "1"}); c != 400 || !strings.Contains(out, "error") {
		t.Fatalf("bad json: %d %s", c, out)
	}
}

func TestExtensionReport(t *testing.T) {
	_, base := start(t)
	ext := "chrome-extension://" + core.ExtensionID
	rep := `{"focusedWindow":1,"tabs":[{"id":1,"windowId":1,"url":"https://www.youtube.com/","title":"YouTube","active":true},{"id":2,"windowId":1,"url":"https://claude.ai/artifact/x","title":"Notes"}]}`
	if c, _ := do(t, "POST", base+"/ext/report", "chrome-extension://otherextensionid", "", rep, nil); c != 403 {
		t.Fatalf("other extension allowed: %d", c)
	}
	if c, _ := do(t, "OPTIONS", base+"/ext/report", ext, "", "", nil); c != 204 {
		t.Fatalf("preflight: %d", c)
	}
	c, out := do(t, "POST", base+"/ext/report", ext, "", rep, map[string]string{"Content-Type": "application/json"})
	if c != 200 {
		t.Fatal(c, out)
	}
	var r struct {
		Tabs []core.TabDecision
	}
	json.Unmarshal([]byte(out), &r)
	if len(r.Tabs) != 2 || r.Tabs[0].Do != "strip" || r.Tabs[1].Do != "ok" {
		t.Fatalf("decisions: %s", out)
	}
}

func TestPassFlowOverHTTP(t *testing.T) {
	s, base := start(t)
	self := "http://127.0.0.1:" + strconv.Itoa(s.Port)
	h := map[string]string{"X-SG": "1"}
	c, out := do(t, "POST", base+"/api/pass/request", self, "", "{}", h)
	if c != 400 || !strings.Contains(out, "don't need a pass") {
		t.Fatalf("pass when not blocked: %d %s", c, out)
	}
	c, out = do(t, "POST", base+"/api/problem", self, "", `{"text":""}`, h)
	if c != 400 {
		t.Fatalf("empty problem: %d %s", c, out)
	}
}
