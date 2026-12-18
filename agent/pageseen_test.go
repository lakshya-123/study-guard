package agent

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"studyguard/server"
)

// PageSeen notes a page load (the page asking for /app.js) through the real server's routes, and nothing else.
func TestPageSeenMarksScriptLoads(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no local port:", err)
	}
	srv := &server.Server{}
	srv.ListenOn(ln)
	now := time.Date(2026, 12, 18, 20, 46, 0, 0, time.Local)
	ps := &PageSeen{Now: func() time.Time { return now }}
	h := ps.Wrap(srv.Handler())
	host := ln.Addr().String()
	ln.Close()
	get := func(path, hostHdr string) int {
		r := httptest.NewRequest(http.MethodGet, "http://"+hostHdr+path, nil)
		r.Host = hostHdr
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	launch := now
	if ps.Since(launch) {
		t.Fatal("nothing loaded yet")
	}
	for _, p := range []string{"/", "/style.css", "/api/info"} {
		get(p, host)
	}
	if ps.Since(launch) {
		t.Fatal("only the script counts as the page loading")
	}
	if c := get("/app.js", "evil.example:80"); c == http.StatusOK || ps.Since(launch) {
		t.Fatalf("a refused request (code %d) must not count", c)
	}
	now = now.Add(700 * time.Millisecond)
	if c := get("/app.js", host); c != http.StatusOK {
		t.Fatalf("app.js: %d", c)
	}
	if !ps.Since(launch) {
		t.Fatal("the script load after the launch should count")
	}
	if ps.Since(now.Add(time.Second)) {
		t.Fatal("a load before the next launch is no sign for it")
	}
}
