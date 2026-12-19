package agent

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"studyguard/core"
)

// fakeClock is the real-time clock the agent uses for debouncing and scan timing.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// Ported from the QA review (/tmp/qa-review/agent/qa_test.go): switching Windows accounts restarts
// counting, which used to forget a clock change seen while running. With the boot anchor it can't.
func TestQAHandoverKeepsClockChange(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 30)
	lock := &fakeLock{}
	fa := newFake("a", lock, start)
	fb := newFake("b", lock, start)
	fa.bootID, fb.bootID = "bootid:41", "bootid:41" // one laptop, one boot
	fa.bootAt, fb.bootAt = time.Hour, time.Hour
	fb.onScreen = false
	data := filepath.Join(dir, "data")
	a := New(fa, store, ist, quiet(), data, "")
	b := New(fb, store, ist, quiet(), data, "")
	fa.fg = core.Window{Exe: "vlc.exe", Title: "movie", Hwnd: 1}
	fb.fg = fa.fg
	step := func(d time.Duration) {
		for s := time.Duration(0); s < d; s += time.Second {
			for _, f := range []*fake{fa, fb} {
				f.mono += time.Second
				f.wall = f.wall.Add(time.Second)
			}
			a.Step()
			b.Step()
		}
	}
	step(31 * time.Minute)
	day := a.Engine().Snap(fa.mono).Day
	if !a.Engine().Snap(fa.mono).Blocking {
		t.Fatal("precondition: blocked")
	}
	fa.wall = fa.wall.Add(24 * time.Hour) // clock forward a day (the Windows clock is shared by both accounts)
	fb.wall = fb.wall.Add(24 * time.Hour)
	step(10 * time.Second)
	fa.onScreen, fb.onScreen = false, true // switch user
	step(30 * time.Second)
	sn := b.Engine().Snap(fb.mono)
	if sn.Day != day || !sn.Blocking {
		t.Errorf("after clock-forward + account switch: day %s (was %s), blocking %v, off-task used %d s", sn.Day, day, sn.Blocking, sn.OffUsedMs/1000)
	}
}

func TestBootIDReachesTheEngine(t *testing.T) {
	dir, store := setup(t)
	f := newFake("a", &fakeLock{}, start)
	f.bootID, f.bootAt = "bootid:7", 5*time.Minute
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	run(a, f, 3*time.Second)
	st := a.Engine().StateCopy()
	if st.ClockBoot != "bootid:7" || st.ClockTickMs != (f.mono+f.bootAt).Milliseconds() {
		t.Fatalf("saved boot anchor = %q %d", st.ClockBoot, st.ClockTickMs)
	}
}

// Time booked from the watchdog's heartbeats is saved on the same tick (Action.SaveNow), so a kill right
// after can't book the gap twice.
func TestGapBookingIsSavedAtOnce(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	data := filepath.Join(dir, "data")
	a := New(f, store, ist, quiet(), data, "")
	f.fg = core.Window{Exe: "calc.exe", Title: "Calculator", Hwnd: 3}
	run(a, f, time.Minute)
	// Another account comes to the screen: this agent hands over and stops counting.
	f.onScreen = false
	run(a, f, 5*time.Second)
	if a.Engine() != nil {
		t.Fatal("precondition: handed over")
	}
	// Two minutes the watchdog saw the session usable without Study Guard.
	for i := 0; i < 12; i++ {
		f.mono += 10 * time.Second
		f.wall = f.wall.Add(10 * time.Second)
		if err := core.AppendHeartbeatV2(store.AliveDir, core.Heartbeat{T: f.wall, Agent: core.HBDown, OffSec: -1}); err != nil {
			t.Fatal(err)
		}
	}
	f.onScreen = true
	a.lastSave = time.Now() // nothing time-based would save now
	a.dirty.Store(false)
	f.mono += time.Second
	f.wall = f.wall.Add(time.Second)
	a.Step()
	st, ok := store.LoadState()
	if !ok {
		t.Fatal("no saved state")
	}
	if st.Day.Ms[core.BUntracked] < 100*1000 {
		t.Fatalf("saved untracked = %d ms right after the gap was booked, want about 120 s", st.Day.Ms[core.BUntracked])
	}
}

func TestOfflineWindowTexts(t *testing.T) {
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
	run(a, f, 7*time.Minute)
	w := f.shown["offline"]
	// The time so far is the window's big clock (it used to be "7 min so far" in the body).
	if len(w.Stats) != 1 || w.Stats[0].Label != "So far" ||
		(!strings.HasPrefix(w.Stats[0].Value, "7:") && !strings.HasPrefix(w.Stats[0].Value, "6:")) {
		t.Fatalf("offline stats = %+v, want the time so far as a clock", w.Stats)
	}
	// No check is due: no "Still studying" and no primary button, just Pause and Stop (N2).
	if w.State != "offline" || strings.Join(w.Buttons, "|") != "Pause|Stop" || strings.Join(w.Styles, "|") != "secondary|secondary" {
		t.Fatalf("offline window = %+v", w)
	}
	// At the check: the answer is due OfflineGrace (15 min) after the check time, and the window says so.
	nc := a.Engine().Snap(f.mono).Offline.NextCheck
	run(a, f, nc.Sub(f.wall)+5*time.Second)
	w = f.shown[WinOfflineCheck]
	if _, still := f.shown[WinOffline]; still {
		t.Fatal("the timer window stays up beside the check")
	}
	due := core.FmtClock(nc.Add(core.OfflineGrace), ist)
	if !strings.HasPrefix(w.Title, "Still studying") || !strings.Contains(w.Body, "Answer by "+due) {
		t.Fatalf("check window = %q / %q, want the answer due at %s", w.Title, w.Body, due)
	}
	if w.State != "offline-check" || strings.Join(w.Buttons, "|") != "Yes, still studying|No, I stopped" || w.Styles[0] != "primary" || w.Esc != "" {
		t.Fatalf("check window = %+v", w)
	}
	// Closing the check answers nothing: it keeps waiting.
	a.OnButton(WinOfflineCheck, ButtonClosed, "")
	run(a, f, time.Second)
	if sn := a.Engine().Snap(f.mono); sn.Offline == nil || sn.OfflineAnswerBy == nil {
		t.Fatalf("closing the check: %+v", sn.Offline)
	}
	// Closing the running timer's window pauses it; it never stops it.
	if err := a.Engine().ConfirmOffline(); err != nil {
		t.Fatal(err)
	}
	run(a, f, time.Second)
	a.OnButton(WinOffline, ButtonClosed, "")
	run(a, f, time.Second)
	sn := a.Engine().Snap(f.mono)
	if sn.Offline == nil || !sn.Offline.Paused {
		t.Fatalf("closing the offline window: %+v, want paused", sn.Offline)
	}
	// Closing it again while paused does nothing.
	a.OnButton(WinOfflinePaused, ButtonClosed, "")
	if a.Engine().Snap(f.mono).Offline == nil {
		t.Fatal("closing the paused window stopped the timer")
	}
}

func TestClosingAwayPromptAnswersNo(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	f.fg = core.Window{Exe: "calc.exe", Title: "Calculator", Hwnd: 3}
	run(a, f, time.Minute)
	f.idle = time.Second
	run(a, f, 20*time.Minute)
	f.idle = 0
	run(a, f, 2*time.Second)
	if _, ok := f.shown["away"]; !ok {
		t.Fatal("no prompt")
	}
	due := a.Engine().Snap(f.mono).Prompt.Until.In(ist).Format("3:04\u00a0PM")
	found := false
	for _, x := range f.texts {
		if strings.Contains(x, "by "+due) {
			found = true
		}
	}
	if !found {
		t.Fatalf("notice texts %q don't give the answer time %s", f.texts, due)
	}
	before := a.Engine().Snap(f.mono).Ms[core.BStudy]
	a.OnButton("away", ButtonClosed, "")
	run(a, f, time.Second)
	sn := a.Engine().Snap(f.mono)
	if sn.Prompt != nil {
		t.Fatal("closing the prompt didn't answer it")
	}
	if sn.Ms[core.BStudy]-before > 5000 {
		t.Fatal("closing the prompt counted the time away as study")
	}
}

func TestBlockWindowSaysTheTrueEnd(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 1)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	f.fg = core.Window{Exe: "wordpad.exe", Title: "x - WordPad", Hwnd: 9}
	run(a, f, 90*time.Second)
	w, ok := f.shown["block"]
	if !ok {
		t.Fatal("no block screen")
	}
	ends := a.Engine().BlockInfo(f.wall).EndsText
	if ends == "" || !strings.Contains(w.Body, "blocked "+ends+".") {
		t.Fatalf("block body %q doesn't say %q", w.Body, ends)
	}
	if !strings.Contains(w.Body, "until 4\u00a0AM") || strings.Contains(w.Body, "4:00") {
		t.Fatalf("block body %q: the limit ends at the 4\u00a0AM day start", w.Body)
	}
}

func TestFocusBlockWindowSaysWhenItEnds(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	run(a, f, time.Second)
	until, err := a.Engine().StartFocus(30)
	if err != nil {
		t.Fatal(err)
	}
	f.fg = core.Window{Exe: "wordpad.exe", Title: "x - WordPad", Hwnd: 9}
	run(a, f, 10*time.Second)
	w := f.shown["block"]
	want := until.In(ist).Format("3:04\u00a0PM")
	if !strings.Contains(w.Body, "focus block ends at "+want) || strings.Contains(w.Body, "4:00\u00a0AM") {
		t.Fatalf("focus block body = %q, want the end %s", w.Body, want)
	}
}

// studyApp saves an enforcing state where anki.exe is a study program.
func studyApp(t *testing.T, store *core.FileStore, limit int) {
	st := core.NewState(core.DayKey(start, 4, ist))
	st.EnforceEarly = true
	st.Settings.Active.LimitMin = limit
	st.Settings.Active.Rules = append(st.Settings.Active.Rules, core.Rule{ID: "anki", Kind: core.KindApp, Pattern: "anki.exe", Cat: core.CatStudy, Enabled: true})
	if err := store.SaveState(*st); err != nil {
		t.Fatal(err)
	}
}

func TestTrayStates(t *testing.T) {
	dir, store := setup(t)
	studyApp(t, store, 15)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	f.fg = core.Window{Exe: "anki.exe", Title: "Anki", Hwnd: 3}
	run(a, f, 3*time.Second)
	if f.tray != TrayStudy {
		t.Fatalf("studying: tray %q", f.tray)
	}
	f.fg = core.Window{Exe: "wordpad.exe", Title: "x - WordPad", Hwnd: 9}
	run(a, f, time.Minute)
	if f.tray != TrayOffTask {
		t.Fatalf("off-task, 14 min left: tray %q", f.tray)
	}
	run(a, f, 5*time.Minute)
	if f.tray != TrayNear {
		t.Fatalf("off-task, under 10 min left: tray %q", f.tray)
	}
	f.fg = core.Window{Exe: "anki.exe", Title: "Anki", Hwnd: 3}
	run(a, f, 2*time.Second)
	if f.tray != TrayStudy+DotNear {
		t.Fatalf("back to study near the limit: tray %q (want green with the amber corner dot)", f.tray)
	}
	f.fg = core.Window{Exe: "wordpad.exe", Title: "x - WordPad", Hwnd: 9}
	run(a, f, 10*time.Minute)
	if f.tray != TrayBlock {
		t.Fatalf("blocked: tray %q", f.tray)
	}
	// Another account in front: grey.
	f.onScreen = false
	run(a, f, 8*time.Second)
	if f.tray != TrayIdle {
		t.Fatalf("handed over: tray %q", f.tray)
	}
}

func TestTrayMenuRoutesAndNoDoubleWindow(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	clk := &fakeClock{t: time.Date(2026, 12, 14, 4, 0, 0, 0, time.UTC)}
	a.Clock = clk.Now
	run(a, f, time.Second)
	a.OnMenu(MenuFocus)
	a.OnMenu(MenuOffline) // within 3 s: no second Chrome window
	clk.Add(time.Second)
	a.OnMenu(MenuOpen)
	if len(f.opened) != 1 || !strings.HasSuffix(f.opened[0], "#focus") {
		t.Fatalf("opened = %v", f.opened)
	}
	clk.Add(3 * time.Second)
	a.OnMenu(MenuOffline)
	if len(f.opened) != 2 || !strings.HasSuffix(f.opened[1], "#offline") {
		t.Fatalf("opened = %v", f.opened)
	}
}

func TestNoticesAreShortAndKind(t *testing.T) {
	long := strings.Repeat("word ", 80)
	title, text, warn := notice(core.Note{Key: "goal", Title: strings.Repeat("T", 100), Text: long})
	if len([]rune(title)) > 63 || len([]rune(text)) > 255 || warn {
		t.Fatalf("goal notice: %d/%d chars, warn %v", len([]rune(title)), len([]rune(text)), warn)
	}
	if !strings.HasSuffix(text, "…") {
		t.Fatalf("cut text doesn't end with …: %q", text)
	}
	for _, k := range []string{"offtask-sound", "still-watching", "offline-check", "goal"} {
		if _, _, w := notice(core.Note{Key: k, Title: "x", Text: "y"}); w {
			t.Errorf("%s shown as a warning", k)
		}
	}
	if _, _, w := notice(core.Note{Key: "used", Title: "x", Text: "y"}); !w {
		t.Error("used-up notice should be a warning")
	}
	if _, x, _ := notice(core.Note{Key: "offline-stop", Title: "Offline study stopped", Text: "z"}); !strings.Contains(x, "Start it again") {
		t.Errorf("offline-stop text = %q", x)
	}
	if got := clip("short", 63); got != "short" {
		t.Fatalf("clip changed a short text: %q", got)
	}
}

// The off-task sound notice reaches Windows as a plain (not warning) notification.
func TestSoundNoticeShown(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	f.fg = core.Window{Exe: "calc.exe", Title: "Calculator", Hwnd: 3}
	f.audio = []core.AudioProc{{Key: "s1", Pid: 5, Exe: "vlc.exe"}}
	run(a, f, 5*time.Second)
	found := false
	for _, n := range f.notes {
		if n == "Sound counts as off-task" {
			found = true
		}
	}
	if !found {
		t.Fatalf("notes = %v", f.notes)
	}
}

// E4: the study-folder scan runs on its own goroutine; a folder that hangs never holds up a tick.
func TestStudyFolderScanOffTheLoop(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	clk := &fakeClock{t: time.Date(2026, 12, 14, 4, 0, 0, 0, time.UTC)}
	a.Clock = clk.Now
	release := make(chan struct{})
	var mu sync.Mutex
	var calls [][]string
	a.Scan = func(folders []string) map[string]bool {
		mu.Lock()
		calls = append(calls, folders)
		mu.Unlock()
		<-release // a network folder that doesn't answer
		return map[string]bool{"physics part 1.pdf": true}
	}
	for i := 0; i < 5; i++ {
		t0 := time.Now()
		run(a, f, time.Second)
		if d := time.Since(t0); d > 2*time.Second { // a hung scan would block for good; 2 s leaves room for a busy CI machine
			t.Fatalf("a tick took %v while the scan hung", d)
		}
	}
	// The scan's goroutine may not have run yet on a busy machine: wait for it a moment.
	n := 0
	for wait := time.Now().Add(2 * time.Second); time.Now().Before(wait); time.Sleep(5 * time.Millisecond) {
		mu.Lock()
		n = len(calls)
		mu.Unlock()
		if n > 0 {
			break
		}
	}
	if n != 1 {
		t.Fatalf("scans started = %d, want 1 (no second scan while one runs)", n)
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for a.files == nil && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		run(a, f, time.Second)
	}
	if !a.files["physics part 1.pdf"] {
		t.Fatalf("scan result not taken: %v", a.files)
	}
	count := func() (int, []string) {
		mu.Lock()
		defer mu.Unlock()
		if len(calls) == 0 {
			return 0, nil
		}
		return len(calls), calls[len(calls)-1]
	}
	waitFor := func(want int) {
		deadline := time.Now().Add(2 * time.Second)
		for {
			if n, _ := count(); n >= want || time.Now().After(deadline) {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
	// Changing the study folders starts a new scan at once (the loop passes the folders it sees each tick).
	folder := t.TempDir()
	a.startScan([]string{folder})
	waitFor(2)
	if n, last := count(); n != 2 || len(last) != 1 || last[0] != folder {
		t.Fatalf("after a folder change: %d scans, last %v", n, last)
	}
	// Let the loop settle on the folders in the settings (none here), then: no rescan within 5 minutes.
	for i := 0; i < 200 && (a.scanning || a.scanKey != ""); i++ {
		run(a, f, time.Second)
		time.Sleep(time.Millisecond)
	}
	n0, _ := count()
	run(a, f, 10*time.Second)
	if n, _ := count(); n != n0 {
		t.Fatalf("rescanned within 5 minutes: %d -> %d", n0, n)
	}
	clk.Add(6 * time.Minute)
	run(a, f, time.Second)
	waitFor(n0 + 1)
	if n, _ := count(); n != n0+1 {
		t.Fatalf("scans = %d, want a rescan after 5 minutes (%d)", n, n0+1)
	}
	// Let the last scan finish before the test ends.
	for i := 0; i < 200 && a.scanning; i++ {
		run(a, f, time.Second)
		time.Sleep(time.Millisecond)
	}
}

func TestScanStopsAtEntryCap(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 50; i++ {
		os.WriteFile(filepath.Join(dir, "junk"+string(rune('a'+i%26))+string(rune('a'+i/26))+".bin"), []byte("x"), 0o644)
	}
	os.WriteFile(filepath.Join(dir, "zz-last.pdf"), []byte("x"), 0o644)
	if got := scanStudyFolders([]string{dir}, 100, 10, time.Minute); got["zz-last.pdf"] {
		t.Fatal("entry cap not kept")
	}
	if got := scanStudyFolders([]string{dir}, 100, 1000, time.Minute); !got["zz-last.pdf"] {
		t.Fatal("file missed without a cap")
	}
}

// E2: sound muted while blocking is given back on exit, and after a kill on the next start.
func TestMutedSoundGivenBackAfterKill(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 1)
	data := filepath.Join(dir, "data")
	os.MkdirAll(data, 0o755)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), data, "")
	f.fg = core.Window{Exe: "wordpad.exe", Title: "x - WordPad", Hwnd: 9}
	f.audio = []core.AudioProc{{Key: "s1", Pid: 5, Exe: "VLC.exe"}}
	run(a, f, 90*time.Second)
	if !f.muted["s1"] {
		t.Fatal("precondition: muted")
	}
	if _, err := os.Stat(a.MutedFile); err != nil {
		t.Fatalf("muted set not saved: %v", err)
	}
	// Killed: no release. The next run (same session) starts.
	f2 := newFake("a", &fakeLock{}, f.wall)
	f2.muted["s1"] = true
	b := New(f2, store, ist, quiet(), data, "")
	run(b, f2, time.Second)
	if f2.muted["s1"] {
		t.Fatal("the session the last run muted is still muted")
	}
	if len(f2.unmuteExe) != 1 || f2.unmuteExe[0] != "vlc.exe" {
		t.Fatalf("unmute by program = %v", f2.unmuteExe)
	}
	if _, err := os.Stat(b.MutedFile); !os.IsNotExist(err) {
		t.Fatalf("old muted record not cleared: %v", err)
	}
}

func TestStopGivesBackSound(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 1)
	data := filepath.Join(dir, "data")
	os.MkdirAll(data, 0o755)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), data, "")
	f.fg = core.Window{Exe: "wordpad.exe", Title: "x - WordPad", Hwnd: 9}
	f.audio = []core.AudioProc{{Key: "s1", Pid: 5, Exe: "vlc.exe"}}
	run(a, f, 90*time.Second)
	if !f.muted["s1"] {
		t.Fatal("precondition: muted")
	}
	// Loop: Stop from another goroutine (the quit event or Windows shutting down).
	done := make(chan struct{})
	go func() { a.Loop(); close(done) }()
	time.Sleep(20 * time.Millisecond)
	a.Stop()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("loop didn't stop")
	}
	f.mu.Lock()
	m := f.muted["s1"]
	f.mu.Unlock()
	if m || f.syncs == 0 {
		t.Fatalf("after stop: muted %v, sound syncs %d", m, f.syncs)
	}
	if _, err := os.Stat(a.MutedFile); !os.IsNotExist(err) {
		t.Fatal("muted record left after a clean stop")
	}
	if _, ok := store.LoadState(); !ok {
		t.Fatal("not saved on stop")
	}
}

// Windows asking to shut down saves from the window thread while the loop runs (race-clean).
func TestSaveNowFromAnotherGoroutine(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	run(a, f, time.Second)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			a.SaveNow()
		}
	}()
	run(a, f, 20*time.Second)
	wg.Wait()
}

func TestFindRunning(t *testing.T) {
	answers := map[string]map[string]any{
		"http://127.0.0.1:47615/api/info": {"session": float64(2)}, // another account's copy
		"http://127.0.0.1:47616/api/info": {"session": float64(1)},
	}
	tries := 0
	get := func(u string) (map[string]any, error) {
		if tries < 3 { // still starting: nothing listens yet
			return nil, errors.New("refused")
		}
		if m, ok := answers[u]; ok {
			return m, nil
		}
		return nil, errors.New("refused")
	}
	sleep := func(time.Duration) { tries++ }
	got := FindRunning(1, []int{47615, 47616, 47617}, get, 10, 500*time.Millisecond, sleep)
	if got != "http://127.0.0.1:47616/" {
		t.Fatalf("found %q", got)
	}
	tries = 0
	if got := FindRunning(3, []int{47615, 47616, 47617}, get, 4, time.Millisecond, sleep); got != "" {
		t.Fatalf("found %q for a session with no copy", got)
	}
	if tries != 3 {
		t.Fatalf("waited %d times, want 3 (between 4 tries)", tries)
	}
}
