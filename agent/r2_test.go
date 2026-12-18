package agent

import (
	"path/filepath"
	"testing"
	"time"

	"studyguard/core"
)

// #4: the Setup window the agent opens on the first run counts as Study Guard's own (Essential), not as
// "Chrome · Off-task", although the extension isn't connected yet.
func TestSetupWindowIsOursBeforeExtension(t *testing.T) {
	dir, store := setup(t)
	core.MarkInstalled(store.AliveDir, start.Add(-time.Minute))
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	run(a, f, 2*time.Second)
	if len(f.opened) != 1 {
		t.Fatalf("opened = %v", f.opened)
	}
	f.fg = core.Window{Exe: "chrome.exe", Title: "Study Guard", Hwnd: 11, Pid: 4321}
	run(a, f, 3*time.Minute)
	sn := a.Engine().Snap(f.mono)
	if sn.Ms[core.BOffTask] != 0 || sn.Current.Now.Label != "Study Guard" || sn.Current.Bucket != core.BEssential {
		t.Fatalf("Study Guard's own window: off-task %d ms, now %+v (%s)", sn.Ms[core.BOffTask], sn.Current.Now, sn.Current.Bucket)
	}
}

// #12: the offline window's minutes are the snapshot's offlineElapsedSec, floored, like the screens.
func TestOfflineWindowMinutesMatchSnapshot(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	run(a, f, time.Second)
	if err := a.Engine().StartOffline("Physics"); err != nil {
		t.Fatal(err)
	}
	f.fg = core.Window{Exe: "studyguard.exe", Title: "Offline study", Hwnd: 5}
	f.idle = 2 * time.Minute
	run(a, f, 7*time.Minute+50*time.Second)
	sn := a.Engine().Snap(f.mono)
	want := clockDur(time.Duration(sn.OfflineElapsedSec) * time.Second)
	if w := f.shown["offline"]; len(w.Stats) == 0 || w.Stats[0].Value != want {
		t.Fatalf("offline window stats %+v, want clock %q", w.Stats, want)
	}
}
