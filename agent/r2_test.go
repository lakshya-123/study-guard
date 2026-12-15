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
