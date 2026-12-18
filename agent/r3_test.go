package agent

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"studyguard/core"
)

// N2: while the offline check waits, the time so far stands still in the engine and in the window, and
// "No, I stopped" ends the timer keeping the time counted up to the check.
func TestR3OfflineCheckFreezesAndStopKeeps(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	run(a, f, time.Second)
	if err := a.Engine().StartOffline("Quant"); err != nil {
		t.Fatal(err)
	}
	f.fg = core.Window{Exe: "studyguard.exe", Title: "Offline study", Hwnd: 5}
	f.idle = 30 * time.Minute
	nc := a.Engine().Snap(f.mono).Offline.NextCheck
	run(a, f, nc.Sub(f.wall)+2*time.Second)
	sn1 := a.Engine().Snap(f.mono)
	w1, ok := f.shown[WinOfflineCheck]
	if !ok || sn1.OfflineAnswerBy == nil {
		t.Fatalf("no check: %+v", f.shown)
	}
	run(a, f, 4*time.Minute)
	sn2 := a.Engine().Snap(f.mono)
	w2 := f.shown[WinOfflineCheck]
	if sn2.OfflineElapsedSec != sn1.OfflineElapsedSec {
		t.Fatalf("the engine's time so far moved while the check waited: %d -> %d", sn1.OfflineElapsedSec, sn2.OfflineElapsedSec)
	}
	if w2.Stats[0].Value != w1.Stats[0].Value || w2.Stats[0].Value != clockDur(time.Duration(sn2.OfflineElapsedSec)*time.Second) {
		t.Fatalf("the window's clock moved or disagrees: %q -> %q (engine %d s)", w1.Stats[0].Value, w2.Stats[0].Value, sn2.OfflineElapsedSec)
	}
	if w2.Stats[0].Tone != "warn" || !strings.Contains(w2.Body, "stays") {
		t.Fatalf("check window %+v", w2)
	}
	studyBefore := sn2.Ms[core.BStudy]
	a.OnButton(WinOfflineCheck, 1, "") // No, I stopped
	run(a, f, time.Second)
	sn3 := a.Engine().Snap(f.mono)
	if sn3.Offline != nil {
		t.Fatal("the timer is still on after 'No, I stopped'")
	}
	if sn3.Ms[core.BStudy] < studyBefore || core.FloorMin(sn3.Ms[core.BStudy]) < core.FloorMin(int64(sn2.OfflineElapsedSec)*1000) {
		t.Fatalf("stopping lost counted time: study %d ms, counted %d s", sn3.Ms[core.BStudy], sn2.OfflineElapsedSec)
	}
	for _, n := range []string{WinOffline, WinOfflineCheck, WinOfflinePaused} {
		if _, ok := f.shown[n]; ok {
			t.Fatalf("%s still shown", n)
		}
	}
}

// "Yes, still studying" goes back to the running timer, which counts on from the frozen time.
func TestR3OfflineCheckYes(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	run(a, f, time.Second)
	if err := a.Engine().StartOffline("Quant"); err != nil {
		t.Fatal(err)
	}
	f.fg = core.Window{Exe: "studyguard.exe", Title: "Offline study", Hwnd: 5}
	f.idle = 30 * time.Minute
	nc := a.Engine().Snap(f.mono).Offline.NextCheck
	run(a, f, nc.Sub(f.wall)+3*time.Minute)
	frozen := a.Engine().Snap(f.mono).OfflineElapsedSec
	a.OnButton(WinOfflineCheck, 0, "")
	run(a, f, 2*time.Minute)
	sn := a.Engine().Snap(f.mono)
	if sn.Offline == nil || sn.OfflineAnswerBy != nil || sn.OfflineElapsedSec < frozen+100 {
		t.Fatalf("after yes: %+v elapsed %d (was %d)", sn.Offline, sn.OfflineElapsedSec, frozen)
	}
	if w, ok := f.shown[WinOffline]; !ok || w.Buttons[0] != "Pause" {
		t.Fatalf("running window %+v", f.shown)
	}
}

// Tray icons follow the round-3 colour rule; the tooltip leads with what's left.
func TestR3TrayStates(t *testing.T) {
	now := start
	tp := func(d time.Duration) *time.Time { x := now.Add(d); return &x }
	base := core.Snapshot{Now: now, LimitMin: 30, OffLeftMin: 18, PassesPerDay: 3, PassesUsed: 1, Ms: map[core.Bucket]int64{core.BStudy: 3 * 3600_000}}
	off := &core.Offline{Active: true, Subject: "Quant"}
	cases := []struct {
		name string
		act  core.Bucket
		mod  func(s *core.Snapshot)
		want string
		tip  string
	}{
		{"study", core.BStudy, nil, TrayStudy, "18 min off-task left"},
		{"off-task", core.BOffTask, nil, TrayOffTask, "18 min off-task left"},
		{"near", core.BOffTask, func(s *core.Snapshot) { s.OffLeftMin = 9 }, TrayNear, "9 min off-task left"},
		{"away", core.BAway, nil, TrayAway, ""},
		{"blocked", core.BOffTask, func(s *core.Snapshot) { s.Blocking, s.BlockReason, s.OffLeftMin = true, "limit", 0 }, TrayBlock, "0 min off-task left"},
		{"focus", core.BOffTask, func(s *core.Snapshot) {
			s.Blocking, s.BlockReason, s.FocusUntil = true, "focus", tp(37*time.Minute+15*time.Second)
		}, TrayFocus, "37:15 left"},
		{"pass", core.BOffTask, func(s *core.Snapshot) { s.PassUntil, s.PassLeftSec = tp(204*time.Second), 204 }, TrayPass, "Pass 03:24 left · 2 passes left"},
		{"offline", core.BStudy, func(s *core.Snapshot) { s.Offline, s.OfflineElapsedSec = off, 2700 }, TrayOffline, "45:00 so far"},
		{"check", core.BAway, func(s *core.Snapshot) { s.Offline, s.OfflineAnswerBy = off, tp(15*time.Minute) }, TrayCheck, "Still studying Quant?"},
	}
	for _, c := range cases {
		sn := base
		if c.mod != nil {
			c.mod(&sn)
		}
		icon, tip := trayState(core.Action{Bucket: c.act}, sn, ist)
		if icon != c.want || !strings.Contains(tip, c.tip) {
			t.Errorf("%s: %s %q, want %s with %q", c.name, icon, tip, c.want, c.tip)
		}
	}
}

// "Back to <page>": the block's primary button names the last study page and opens it.
func TestR3BackToPage(t *testing.T) {
	for _, c := range []struct {
		bi   core.BlockInfo
		want string
	}{
		{core.BlockInfo{BackURL: "https://www.khanacademy.org/math/x", BackTitle: "Profit and loss"}, "Back to Profit and loss"},
		{core.BlockInfo{BackURL: "https://www.khanacademy.org/math/x"}, "Back to khanacademy.org"},
		{core.BlockInfo{BackURL: "https://claude.ai/artifact/1", BackTitle: "A very long page title that goes on and on and on"}, "Back to A very long page title that goe…"},
		{core.BlockInfo{}, "Back to study"},
		{core.BlockInfo{BackURL: "file:///C:/x.pdf", BackTitle: "x"}, "Back to study"},
		{core.BlockInfo{BackURL: "javascript:alert(1)", BackTitle: "x"}, "Back to study"},
	} {
		if got := backLabel(c.bi); got != c.want {
			t.Errorf("backLabel(%+v) = %q, want %q", c.bi, got, c.want)
		}
	}
	dir, store := setup(t)
	st := core.NewState(core.DayKey(start, 4, ist))
	st.EnforceEarly = true
	st.Settings.Active.LimitMin = 1
	st.LastStudyURL, st.LastStudyTitle = "https://www.khanacademy.org/math/x", "Profit and loss"
	if err := store.SaveState(*st); err != nil {
		t.Fatal(err)
	}
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	f.fg = core.Window{Exe: "wordpad.exe", Title: "x - WordPad", Hwnd: 9}
	run(a, f, 2*time.Minute+30*time.Second)
	w, ok := f.shown["block"]
	if !ok {
		t.Fatal("no block")
	}
	if w.Buttons[0] != "Back to Profit and loss" || w.Styles[0] != "primary" {
		t.Fatalf("block buttons %v %v", w.Buttons, w.Styles)
	}
	a.OnButton("block", 0, "")
	if len(f.urls) != 1 || f.urls[0] != "https://www.khanacademy.org/math/x" {
		t.Fatalf("opened %v", f.urls)
	}
	if len(f.opened) != 0 {
		t.Fatal("Back to the page must not open Study Guard")
	}
}
