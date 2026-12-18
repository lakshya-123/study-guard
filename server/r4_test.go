package server

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"studyguard/core"
)

// Round 4, item 10: /api/away takes an optional subject with "Yes".
func TestR4AwaySubject(t *testing.T) {
	st := core.NewState("2026-12-15")
	st.EnforceEarly = true
	e := core.NewEngine(st, time.UTC, nil, nil)
	wall := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	mono := time.Second
	tick := func(idle time.Duration) core.Action {
		mono += time.Second
		wall = wall.Add(time.Second)
		return e.Tick(core.Obs{Mono: mono, Wall: wall, IdleFor: idle, Fg: core.Window{Exe: "notepad.exe", Title: "notes", Hwnd: 3}})
	}
	for i := 0; i < 60; i++ {
		tick(0)
	}
	for i := 1; i <= 600; i++ {
		tick(time.Duration(i) * time.Second)
	}
	tick(0)
	sn := e.Snap(mono)
	if sn.Prompt == nil {
		t.Fatal("no away question")
	}
	id := strconv.FormatInt(sn.Prompt.ID, 10)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{E: e, Mono: func() time.Duration { return mono }}
	s.ListenOn(ln)
	go s.Serve()
	t.Cleanup(s.Close)
	base := "http://127.0.0.1:" + strconv.Itoa(s.Port)
	self := base
	h := map[string]string{"X-SG": "1", "Content-Type": "application/json"}
	if c, out := do(t, "POST", base+"/api/away", self, "", `{"id":`+id+`,"yes":true,"subject":"`+strings.Repeat("x", 41)+`"}`, h); c != 400 || !strings.Contains(out, "40 characters") {
		t.Fatalf("41-character subject: %d %s", c, out)
	}
	if c, out := do(t, "POST", base+"/api/away", self, "", `{"id":`+id+`,"yes":true,"subject":"reasoning"}`, h); c != 200 {
		t.Fatalf("away with a subject: %d %s", c, out)
	}
	if ms := e.StateCopy().Day.SubjectMs["Reasoning"]; ms < 9*60000 {
		t.Fatalf("Reasoning got %d ms", ms)
	}
}
