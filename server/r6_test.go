package server

import (
	"encoding/json"
	"testing"

	"studyguard/core"
)

// B16: Rules sends pdfNameStudy; a page from before the setting doesn't, and then the choice stays as it is
// (it never flips back on by being left out).
func TestR6SettingsKeepPdfNameWhenAbsent(t *testing.T) {
	s, base := start(t)
	self := "http://127.0.0.1:" + itoa(s.Port)
	h := map[string]string{"X-SG": "1", "Content-Type": "application/json"}
	post := func(n map[string]any) {
		t.Helper()
		b, _ := json.Marshal(n)
		if code, out := do(t, "POST", base+"/api/settings", self, "", string(b), h); code != 200 {
			t.Fatalf("settings: %d %s", code, out)
		}
	}
	cur := func() map[string]any {
		b, _ := json.Marshal(s.E.ChosenSettings())
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return m
	}
	if s.E.ChosenSettings().PdfNameStudy != true {
		t.Fatal("not on by default")
	}
	m := cur()
	m["pdfNameStudy"] = false
	post(m)
	if s.E.ChosenSettings().PdfNameStudy || s.E.Snap(0).Settings.PdfNameStudy {
		t.Fatal("switching off didn't apply")
	}
	m = cur()
	delete(m, "pdfNameStudy")
	post(m)
	if s.E.ChosenSettings().PdfNameStudy {
		t.Fatal("an older page's save switched the PDF-name rule back on")
	}
	var snap map[string]any
	_, out := do(t, "GET", base+"/api/snap", self, "", "", h)
	if err := json.Unmarshal([]byte(out), &snap); err != nil {
		t.Fatalf("/api/snap: %v", err)
	}
	st, _ := snap["settings"].(map[string]any)
	if v, ok := st["pdfNameStudy"]; !ok || v != false {
		t.Errorf("/api/snap settings.pdfNameStudy = %v (present %v)", v, ok)
	}
	var d map[string]any
	_, out = do(t, "GET", base+"/api/defaults", self, "", "", h)
	if json.Unmarshal([]byte(out), &d) != nil || d["pdfNameStudy"] != true {
		t.Errorf("/api/defaults pdfNameStudy = %v", d["pdfNameStudy"])
	}
	_ = core.DefaultSettings
}
