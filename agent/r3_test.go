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
