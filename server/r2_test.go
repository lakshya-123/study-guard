package server

import (
	"testing"
)

// #11: /api/block?site= says whether "This is study" may be offered for the blocked site.
func TestBlockCanMarkStudy(t *testing.T) {
	_, base := start(t)
	for site, want := range map[string]bool{"www.youtube.com": false, "example.com": true, "": false} {
		u := base + "/api/block"
		if site != "" {
			u += "?site=" + site
		}
		c, out := do(t, "GET", u, extOrigin, "", "", nil)
		if c != 200 {
			t.Fatal(c, out)
		}
		m := jsonOf(t, out)
		if got, ok := m["canMarkStudy"].(bool); !ok || got != want {
			t.Errorf("site %q: canMarkStudy %v (present %v), want %v: %s", site, m["canMarkStudy"], ok, want, out)
		}
	}
}

// The extension's report answer carries the app's own floored numbers and canMarkStudy per tab.
func TestExtReportFlooredNumbers(t *testing.T) {
	_, base := start(t)
	h := map[string]string{"Content-Type": "application/json"}
	c, out := do(t, "POST", base+"/ext/report", extOrigin, "", `{"focusedWindow":1,"tabs":[{"id":1,"windowId":1,"url":"https://www.youtube.com/","title":"YouTube","active":true}]}`, h)
	if c != 200 {
		t.Fatal(c, out)
	}
	m := jsonOf(t, out)
	for _, k := range []string{"studyMin", "offUsedMin", "offLeftMin", "passLeftSec"} {
		if _, ok := m[k].(float64); !ok {
			t.Errorf("%s missing: %s", k, out)
		}
	}
	if m["offLeftMin"].(float64) != 30 {
		t.Errorf("offLeftMin: %s", out)
	}
	tabs, _ := m["tabs"].([]any)
	if len(tabs) != 1 || tabs[0].(map[string]any)["canMarkStudy"] != false {
		t.Errorf("youtube tab canMarkStudy: %s", out)
	}
}
