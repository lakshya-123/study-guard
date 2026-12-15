package server

import (
	"strconv"
	"strings"
	"testing"

	"studyguard/core"
)

func TestQA_ExtReportMalformed(t *testing.T) {
	_, base := start(t)
	ext := "chrome-extension://" + core.ExtensionID
	h := map[string]string{"Content-Type": "application/json"}
	cases := []struct {
		name, body string
		want       int
	}{
		{"not json", "{tabs:", 400},
		{"wrong types", `{"focusedWindow":"x","tabs":"y"}`, 400},
		{"null tabs", `{"focusedWindow":1,"tabs":null}`, 200},
		{"array", `[1,2,3]`, 400},
		{"deep nesting", strings.Repeat("[", 100000) + strings.Repeat("]", 100000), 400},
	}
	for _, c := range cases {
		if code, out := do(t, "POST", base+"/ext/report", ext, "", c.body, h); code != c.want {
			t.Errorf("%s: got %d %s", c.name, code, out)
		}
	}
	// No Origin at all (a local script) and a web page's Origin.
	if code, _ := do(t, "POST", base+"/ext/report", "", "", `{}`, h); code != 403 {
		t.Errorf("no origin: %d", code)
	}
	if code, _ := do(t, "POST", base+"/ext/report", "https://evil.example", "", `{}`, h); code != 403 {
		t.Errorf("web origin: %d", code)
	}
	if code, _ := do(t, "GET", base+"/ext/report", ext, "", "", nil); code != 405 {
		t.Errorf("GET: %d", code)
	}
}

// A real tab can carry a very long URL (Chrome allows 2 MB). Changed by PLAN (QA 10): the extension 1.1 cuts
// url and title to 4 KB before posting, so a report with a 1.1 MB URL can only come from something else and
// is refused as too large (413), while a report at the extension's own maximum size is accepted.
func TestQA_ExtReportHugeURL(t *testing.T) {
	_, base := start(t)
	ext := "chrome-extension://" + core.ExtensionID
	long := "https://claude.ai/artifact/x#" + strings.Repeat("a", 1100000)
	body := `{"focusedWindow":1,"tabs":[{"id":1,"windowId":1,"url":"` + long + `","title":"Notes","active":true}]}`
	code, out := do(t, "POST", base+"/ext/report", ext, "", body, map[string]string{"Content-Type": "application/json"})
	if code != 413 {
		t.Errorf("report with a 1.1 MB URL: got %d %.120s, want 413", code, out)
	}
	cut := "https://claude.ai/artifact/x#" + strings.Repeat("a", 4096-29)
	body = `{"focusedWindow":1,"tabs":[{"id":1,"windowId":1,"url":"` + cut + `","title":"` + strings.Repeat("t", 4096) + `","active":true}]}`
	if code, out := do(t, "POST", base+"/ext/report", ext, "", body, map[string]string{"Content-Type": "application/json"}); code != 200 {
		t.Errorf("report cut to 4 KB refused: %d %.120s", code, out)
	}
}

// An empty body is taken as a real report with no tabs (resets what Chrome shows).
func TestQA_ExtReportEmptyBody(t *testing.T) {
	_, base := start(t)
	ext := "chrome-extension://" + core.ExtensionID
	code, _ := do(t, "POST", base+"/ext/report", ext, "", "", map[string]string{"Content-Type": "application/json"})
	if code == 200 {
		t.Errorf("empty body accepted as a report (should be 400)")
	}
}

// Settings with absurd values over HTTP: clamped, never crash.
func TestQA_SettingsGarbage(t *testing.T) {
	s, base := start(t)
	self := "http://127.0.0.1:" + itoa(s.Port)
	h := map[string]string{"X-SG": "1", "Content-Type": "application/json"}
	body := `{"limitMin":-99999999999,"passesPerDay":1e9,"idleMin":0,"dayStartHour":99,"rules":[{"kind":"site","pattern":"*","cat":"study","enabled":true},{"kind":"weird","pattern":"x"}]}`
	code, out := do(t, "POST", base+"/api/settings", self, "", body, h)
	if code != 200 && code != 400 {
		t.Fatalf("garbage settings: %d %s", code, out)
	}
	if v := s.E.Snap(0); v.Settings.LimitMin < 0 || v.Settings.DayStartHour > 12 {
		t.Errorf("not clamped: %+v", v.Settings)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }
