package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"studyguard/core"
)

// Round 5: the tray's app window takes its caption colour from an unqualified theme-color and a small web
// app manifest, both served by this server from the embedded files.
func TestR5ThemeColorAndManifest(t *testing.T) {
	e := core.NewEngine(core.NewState("2026-12-15"), time.UTC, nil, nil)
	h := (&Server{E: e, Port: 47615}).Handler()
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", path, nil)
		req.Host = "127.0.0.1:47615"
		h.ServeHTTP(rec, req)
		return rec
	}

	rec := get("/")
	page := rec.Body.String()
	if !strings.Contains(page, `<meta name="theme-color" content="#FFFFFF">`) {
		t.Error("index.html has no unqualified theme-color")
	}
	if !strings.Contains(page, `<link rel="manifest" href="manifest.webmanifest">`) {
		t.Error("index.html doesn't link the manifest")
	}

	rec = get("/manifest.webmanifest")
	if rec.Code != 200 {
		t.Fatalf("manifest: %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/manifest+json" {
		t.Errorf("manifest content type %q", ct)
	}
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("manifest isn't JSON: %v", err)
	}
	if m["theme_color"] != "#FFFFFF" || m["name"] != "Study Guard" {
		t.Errorf("manifest: %v", m)
	}
	icons, _ := m["icons"].([]any)
	if len(icons) == 0 {
		t.Fatal("manifest has no icon")
	}
	src, _ := icons[0].(map[string]any)["src"].(string)
	rec = get("/" + src)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "image/svg+xml") {
		t.Errorf("manifest icon %s: %d %q", src, rec.Code, rec.Header().Get("Content-Type"))
	}
}
