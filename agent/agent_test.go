package agent

import (
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"studyguard/core"
	"studyguard/server"
)

// fakeLock is the shared data lock between two pretend accounts.
type fakeLock struct {
	mu    sync.Mutex
	owner string
}

type fake struct {
	name     string
	lock     *fakeLock
	mono     time.Duration
	wall     time.Time
	onScreen bool
	locked   bool
	idle     time.Duration
	fg       core.Window
	audio    []core.AudioProc
	resumed  bool
	panicOn  bool
	bootID   string
	bootAt   time.Duration // SinceBoot = mono + bootAt

	mu sync.Mutex // OpenApp and SetMute may come from other goroutines

	shown     map[string]Win
	minimized []uint64
	notes     []string
	muted     map[string]bool
	tray      string
	tips      []string
	opened    []string
	urls      []string
	texts     []string
	unmuteExe []string
	syncs     int
}

func newFake(name string, l *fakeLock, start time.Time) *fake {
	return &fake{name: name, lock: l, mono: time.Minute, wall: start, onScreen: true, shown: map[string]Win{}, muted: map[string]bool{}}
}

func (f *fake) Mono() time.Duration { return f.mono }
func (f *fake) Now() time.Time      { return f.wall }
func (f *fake) Observe() (bool, time.Duration, core.Window, []core.AudioProc) {
	if f.panicOn {
		panic("pretend Windows call failed")
	}
	return f.locked, f.idle, f.fg, f.audio
}
func (f *fake) TakeResumed() bool { r := f.resumed; f.resumed = false; return r }
func (f *fake) Minimize(h uint64) { f.minimized = append(f.minimized, h) }
func (f *fake) Show(w Win)        { f.shown[w.Name] = w }
func (f *fake) Hide(name string)  { delete(f.shown, name) }
func (f *fake) Notify(title, text string, warn bool) {
	f.notes = append(f.notes, title)
	f.texts = append(f.texts, text)
}
func (f *fake) SetTray(icon, tip string) { f.tray = icon; f.tips = append(f.tips, tip) }
func (f *fake) SetMute(k string, m bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.muted[k] = m
}
func (f *fake) OpenURL(url string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.urls = append(f.urls, url)
}
func (f *fake) OpenApp(url string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, url)
}
func (f *fake) Boot() (string, time.Duration) { return f.bootID, f.mono + f.bootAt }
func (f *fake) UnmuteProgram(exe string)      { f.unmuteExe = append(f.unmuteExe, exe) }
func (f *fake) SyncSound()                    { f.syncs++ }
func (f *fake) OnScreen() bool                { return f.onScreen }
func (f *fake) TryDataLock() bool {
	f.lock.mu.Lock()
	defer f.lock.mu.Unlock()
	if f.lock.owner == "" || f.lock.owner == f.name {
		f.lock.owner = f.name
		return true
	}
	return false
}
func (f *fake) ReleaseDataLock() {
	f.lock.mu.Lock()
	defer f.lock.mu.Unlock()
	if f.lock.owner == f.name {
		f.lock.owner = ""
	}
}

var ist = time.FixedZone("IST", 5*3600+1800)

// A Monday, 10 AM in India.
var start = time.Date(2026, 12, 14, 10, 0, 0, 0, ist)

func quiet() *log.Logger { return log.New(io.Discard, "", 0) }

func setup(t *testing.T) (string, *core.FileStore) {
	dir := t.TempDir()
	return dir, &core.FileStore{Dir: filepath.Join(dir, "data"), AliveDir: filepath.Join(dir, "alive")}
}

// run moves both clocks and steps the agent once a second.
func run(a *Agent, f *fake, d time.Duration) {
	for s := time.Duration(0); s < d; s += time.Second {
		f.mono += time.Second
		f.wall = f.wall.Add(time.Second)
		if f.idle > 0 || f.locked {
			f.idle += time.Second
		}
		a.Step()
	}
}

// enforcing saves a state that blocks from the start, with a small limit.
func enforcing(t *testing.T, store *core.FileStore, limit int) {
	st := core.NewState(core.DayKey(start, 4, ist))
	st.EnforceEarly = true
	st.Settings.Active.LimitMin = limit
	if err := store.SaveState(*st); err != nil {
		t.Fatal(err)
	}
}

func TestFirstRunCountsAndSaves(t *testing.T) {
	dir, store := setup(t)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	os.MkdirAll(a.DataDir, 0o755)
	f.fg = core.Window{Exe: "wordpad.exe", Title: "notes.rtf - WordPad", Hwnd: 7}
	run(a, f, 3*time.Minute)
	sn := a.Engine().Snap(f.mono)
	if !sn.WatchOnly {
		t.Fatal("first day should be watch-only")
	}
	if got := sn.OffUsedMs / 1000; got < 170 || got > 181 {
		t.Fatalf("off-task seconds = %d, want about 180", got)
	}
	if len(f.shown) != 0 || len(f.minimized) != 0 {
		t.Fatal("nothing may be blocked on the watch-only day")
	}
	if f.tray != "offtask" {
		t.Fatalf("tray = %q", f.tray)
	}
	a.save(true)
	if _, ok := store.LoadState(); !ok {
		t.Fatal("state not saved")
	}
}

func TestBlockScreenAndMinimize(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 1)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	f.fg = core.Window{Exe: "wordpad.exe", Title: "x - WordPad", Hwnd: 9}
	f.audio = []core.AudioProc{{Key: "s1", Pid: 5, Exe: "vlc.exe"}}
	run(a, f, 90*time.Second)
	w, ok := f.shown["block"]
	if !ok {
		t.Fatal("block screen not shown after the limit")
	}
	if !w.FullScreen || w.OverHwnd != 9 || !strings.Contains(w.Title, "used up") {
		t.Fatalf("block window = %+v", w)
	}
	if len(f.minimized) == 0 || f.minimized[len(f.minimized)-1] != 9 {
		t.Fatal("off-task window not minimized")
	}
	if !f.muted["s1"] {
		t.Fatal("off-task sound not muted while blocking")
	}
	if f.tray != "block" {
		t.Fatalf("tray = %q", f.tray)
	}
	// Back to a study program: the block screen goes away within a few seconds.
	f.fg = core.Window{Exe: "calc.exe", Title: "Calculator", Hwnd: 3}
	run(a, f, 5*time.Second)
	if _, ok := f.shown["block"]; ok {
		t.Fatal("block screen stayed over a study program")
	}
	// Our own window in front is never minimized.
	n := len(f.minimized)
	f.fg = core.Window{Exe: "StudyGuard.exe", Title: "Study Guard", Hwnd: 4}
	run(a, f, 3*time.Second)
	for _, h := range f.minimized[n:] {
		if h == 4 {
			t.Fatal("minimized Study Guard's own window")
		}
	}
	// Buttons: "Open Study Guard" opens the window.
	a.OnButton("block", 1, "")
	if len(f.opened) == 0 {
		t.Fatal("button didn't open Study Guard")
	}
}

func TestHandoverBetweenAccounts(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	lock := &fakeLock{}
	fa := newFake("a", lock, start)
	fb := newFake("b", lock, start)
	fb.onScreen = false
	data := filepath.Join(dir, "data")
	a := New(fa, store, ist, quiet(), data, "")
	b := New(fb, store, ist, quiet(), data, "")
	fa.fg = core.Window{Exe: "wordpad.exe", Title: "x - WordPad", Hwnd: 1}
	fb.fg = core.Window{Exe: "wordpad.exe", Title: "y - WordPad", Hwnd: 2}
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
	step(5 * time.Minute)
	if a.Engine() == nil || b.Engine() != nil {
		t.Fatal("account A should hold the data, B should wait")
	}
	// Switch user: B is on the screen now.
	fa.onScreen, fb.onScreen = false, true
	step(30 * time.Second)
	if a.Engine() != nil || b.Engine() == nil {
		t.Fatal("handover didn't happen")
	}
	step(5 * time.Minute)
	sn := b.Engine().Snap(fb.mono)
	// A: 5 min. B: 5 min 30 s on the screen, less the few handover seconds (counted as away by A).
	// Nothing lost or counted twice.
	got := sn.OffUsedMs / 1000
	if got < 620 || got > 631 {
		t.Fatalf("off-task seconds after handover = %d, want 620 to 631", got)
	}
	if sn.Ms[core.BUntracked] > 5000 {
		t.Fatalf("handover booked %d ms untracked", sn.Ms[core.BUntracked])
	}
	// And back again.
	fa.onScreen, fb.onScreen = true, false
	step(30 * time.Second)
	if a.Engine() == nil || b.Engine() != nil {
		t.Fatal("handover back didn't happen")
	}
	if a.Engine().Snap(fa.mono).OffUsedMs < sn.OffUsedMs {
		t.Fatal("A lost B's counting")
	}
}

func TestAwayPromptButton(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	f.fg = core.Window{Exe: "calc.exe", Title: "Calculator", Hwnd: 3}
	run(a, f, time.Minute)
	// Walk away for 20 minutes.
	f.idle = time.Second
	run(a, f, 20*time.Minute)
	f.idle = 0
	run(a, f, 2*time.Second)
	w, ok := f.shown["away"]
	if !ok {
		t.Fatal("no 'were you studying' prompt after 20 minutes away")
	}
	if w.ExpireAt.IsZero() {
		t.Fatal("prompt has no time limit")
	}
	before := a.Engine().Snap(f.mono).Ms[core.BStudy]
	a.OnButton("away", 0, "")
	run(a, f, time.Second)
	// No study before the time away: "Yes" asks for the subject, and a subject's pill answers.
	ws, ok := f.shown[WinAwaySubject]
	if !ok {
		t.Fatal("no subject step after Yes")
	}
	pick := -1
	for i, b := range ws.Buttons {
		if b == "Quant" {
			pick = i
		}
	}
	if pick < 1 {
		t.Fatalf("subject step buttons %q", ws.Buttons)
	}
	a.OnButton(WinAwaySubject, pick, "")
	run(a, f, time.Second)
	sn := a.Engine().Snap(f.mono)
	if sn.Ms[core.BStudy]-before < 15*60000 {
		t.Fatalf("yes didn't turn the away time into study: +%d ms", sn.Ms[core.BStudy]-before)
	}
	if _, ok := f.shown["away"]; ok {
		t.Fatal("prompt still shown after answering")
	}
}

func TestOfflineWindowButtons(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	run(a, f, time.Second)
	if err := a.Engine().StartOffline("Physics"); err != nil {
		t.Fatal(err)
	}
	// The buttons are pressed in Study Guard's own window.
	f.fg = core.Window{Exe: "studyguard.exe", Title: "Offline study", Hwnd: 5}
	f.idle = time.Second
	run(a, f, 5*time.Second)
	if _, ok := f.shown["offline"]; !ok {
		t.Fatal("offline window not shown")
	}
	a.OnButton(WinOffline, 0, "") // Pause
	run(a, f, time.Second)
	if w := f.shown[WinOfflinePaused]; !strings.Contains(w.Title, "paused") {
		t.Fatalf("not paused: %+v", w)
	}
	a.OnButton(WinOfflinePaused, 0, "") // Resume
	run(a, f, time.Second)
	if _, ok := f.shown[WinOffline]; !ok {
		t.Fatal("not running again")
	}
	a.OnButton(WinOffline, 1, "") // Stop
	run(a, f, time.Second)
	if len(f.shown[WinOffline].Title)+len(f.shown[WinOfflinePaused].Title)+len(f.shown[WinOfflineCheck].Title) > 0 {
		t.Fatal("offline window still shown after stop")
	}
	if a.Engine().Snap(f.mono).Offline != nil {
		t.Fatal("offline timer still running")
	}
}

func TestPanicInWindowsCallIsSurvived(t *testing.T) {
	dir, store := setup(t)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	f.panicOn = true
	run(a, f, 3*time.Second)
	f.panicOn = false
	run(a, f, 3*time.Second)
	if a.Engine() == nil {
		t.Fatal("agent stopped after a failed call")
	}
}

func TestStudyFolderScan(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "NCERT", "Class 11"), 0o755)
	os.WriteFile(filepath.Join(dir, "NCERT", "Class 11", "Physics Part 1.PDF"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "NCERT", "song.mp3"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "notes.md"), []byte("x"), 0o644)
	got := ScanStudyFolders([]string{dir, filepath.Join(dir, "missing"), ""}, 100)
	if !got["physics part 1.pdf"] || !got["notes.md"] || got["song.mp3"] {
		t.Fatalf("scan = %v", got)
	}
	if n := len(ScanStudyFolders([]string{dir}, 1)); n != 1 {
		t.Fatalf("limit not kept: %d", n)
	}
}

func TestProblemReports(t *testing.T) {
	dir, store := setup(t)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	os.MkdirAll(a.DataDir, 0o755)
	run(a, f, time.Second)
	for i := 0; i < 25; i++ {
		if err := a.SaveProblem("counted wrong " + string(rune('a'+i))); err != nil {
			t.Fatal(err)
		}
	}
	ps, _ := a.Problems()
	if len(ps) != 20 || !strings.HasSuffix(ps[0]["text"].(string), "y") {
		t.Fatalf("problems = %d, newest %v", len(ps), ps[0]["text"])
	}
}

func TestDeletedRecordGivesNoFreeDay(t *testing.T) {
	dir, store := setup(t)
	core.MarkInstalled(store.AliveDir, start.Add(-48*time.Hour))
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	run(a, f, 2*time.Second)
	sn := a.Engine().Snap(f.mono)
	if sn.WatchOnly {
		t.Fatal("deleting the record gave a new watch-only day")
	}
	if len(f.opened) != 0 {
		t.Fatal("setup page opened for an old install")
	}
	found := false
	for _, ev := range sn.Events {
		if strings.Contains(ev, "missing") {
			found = true
		}
	}
	if !found {
		t.Fatal("the record doesn't say the data went missing")
	}
}

func TestFirstRunOpensSetup(t *testing.T) {
	dir, store := setup(t)
	core.MarkInstalled(store.AliveDir, start.Add(-time.Minute))
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	run(a, f, 2*time.Second)
	if !a.Engine().Snap(f.mono).WatchOnly {
		t.Fatal("first day should be watch-only")
	}
	if len(f.opened) != 1 || !strings.HasSuffix(f.opened[0], "#setup") {
		t.Fatalf("opened = %v", f.opened)
	}
}

// The local page and the Chrome extension call in from other threads while the agent counts and hands over.
func TestConcurrentPageCallsDuringHandover(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	var monoMu sync.Mutex
	mono := func() time.Duration { monoMu.Lock(); defer monoMu.Unlock(); return f.mono }
	srv := &server.Server{Get: a.Engine, Mono: mono}
	if err := srv.Listen(); err != nil {
		t.Skip("no local port:", err)
	}
	a.Srv = srv
	go srv.Serve()
	defer srv.Close()
	base := strings.TrimSuffix(srv.URL(""), "/")
	done := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c := &http.Client{Timeout: 2 * time.Second}
			for {
				select {
				case <-done:
					return
				default:
				}
				var r *http.Response
				var err error
				switch i {
				case 0:
					r, err = c.Get(base + "/api/snap")
				case 1:
					req, _ := http.NewRequest("POST", base+"/ext/report", strings.NewReader(`{"focusedWindow":1,"tabs":[{"id":1,"windowId":1,"url":"https://ncert.nic.in/","title":"NCERT","active":true,"visible":true}]}`))
					req.Header.Set("Origin", "chrome-extension://"+core.ExtensionID)
					r, err = c.Do(req)
				case 2:
					req, _ := http.NewRequest("POST", base+"/api/pass/request", strings.NewReader("{}"))
					req.Header.Set("Origin", base)
					req.Header.Set("X-SG", "1")
					r, err = c.Do(req)
				case 3:
					r, err = c.Get(base + "/api/week?n=7")
				}
				if err == nil {
					io.Copy(io.Discard, r.Body)
					r.Body.Close()
					if r.StatusCode >= 500 && r.StatusCode != 503 {
						t.Errorf("status %d", r.StatusCode)
					}
				}
			}
		}(i)
	}
	for s := 0; s < 400; s++ {
		monoMu.Lock()
		f.mono += time.Second
		f.wall = f.wall.Add(time.Second)
		f.onScreen = (s/50)%2 == 0 // hand over and back every 50 seconds
		monoMu.Unlock()
		a.Step()
	}
	close(done)
	wg.Wait()
}
