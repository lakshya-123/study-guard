package win

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// fakeChrome plays Chrome for AppLauncher: a clock that moves only when the launcher sleeps, a list of
// windows, and what happens at each launch.
type fakeChrome struct {
	now      time.Time
	running  bool
	wins     []ChromeWin
	next     uintptr
	closed   []uintptr
	calls    []string
	seenAt   time.Time // the page's script was asked for at this time (zero: never)
	onApp    func(f *fakeChrome)
	onTab    func(f *fakeChrome)
	appErr   error
	logLines []string
}

func (f *fakeChrome) launcher(chrome string) *AppLauncher {
	return &AppLauncher{
		Chrome:   chrome,
		Running:  func() bool { return f.running },
		PreStart: func() bool { f.calls = append(f.calls, "prestart"); f.running = true; return true },
		StartApp: func(u string) error {
			f.calls = append(f.calls, "app "+u)
			if f.appErr != nil {
				return f.appErr
			}
			if f.onApp != nil {
				f.onApp(f)
			}
			return nil
		},
		StartTab: func(u string) error {
			f.calls = append(f.calls, "tab "+u)
			if f.onTab != nil {
				f.onTab(f)
			}
			return nil
		},
		Default:  func(u string) { f.calls = append(f.calls, "default "+u) },
		Windows:  func() []ChromeWin { return append([]ChromeWin(nil), f.wins...) },
		Close:    func(h uintptr) { f.closed = append(f.closed, h) },
		PageSeen: func(t time.Time) bool { return !f.seenAt.IsZero() && !f.seenAt.Before(t) && !f.now.Before(f.seenAt) },
		Now:      func() time.Time { return f.now },
		Sleep:    func(d time.Duration) { f.now = f.now.Add(d) },
		Log:      func(format string, a ...any) { f.logLines = append(f.logLines, fmt.Sprintf(format, a...)) },
	}
}

func (f *fakeChrome) open(title string) uintptr {
	f.next++
	f.wins = append(f.wins, ChromeWin{Hwnd: 100 + f.next, Title: title})
	return 100 + f.next
}

const testURL = "http://127.0.0.1:47615/#today"

func newFake() *fakeChrome {
	return &fakeChrome{now: time.Date(2026, 12, 18, 20, 46, 0, 0, time.Local), running: true}
}

func TestOpenAppLoadsByScript(t *testing.T) {
	f := newFake()
	f.onApp = func(f *fakeChrome) {
		f.open("127.0.0.1_/")
		f.seenAt = f.now.Add(400 * time.Millisecond)
	}
	got := f.launcher(`C:\chrome.exe`).Open(testURL)
	if got != LaunchApp {
		t.Fatalf("got %q, want app; log %v", got, f.logLines)
	}
	if len(f.calls) != 1 || len(f.closed) != 0 {
		t.Fatalf("calls %v closed %v", f.calls, f.closed)
	}
	if !strings.Contains(strings.Join(f.logLines, "\n"), "script") {
		t.Fatalf("log should say why: %v", f.logLines)
	}
}

func TestOpenAppLoadsByTitle(t *testing.T) {
	f := newFake()
	f.wins = []ChromeWin{{Hwnd: 1, Title: "YouTube - Google Chrome"}}
	var h uintptr
	f.onApp = func(f *fakeChrome) { h = f.open("127.0.0.1_/") }
	l := f.launcher(`C:\chrome.exe`)
	l.PageSeen = nil
	// the title turns into the page's after a second
	steps := 0
	l.Sleep = func(d time.Duration) {
		f.now = f.now.Add(d)
		steps++
		if steps == 7 {
			for i := range f.wins {
				if f.wins[i].Hwnd == h {
					f.wins[i].Title = "Study Guard"
				}
			}
		}
	}
	if got := l.Open(testURL); got != LaunchApp {
		t.Fatalf("got %q; log %v", got, f.logLines)
	}
}

// The bug as seen: Chrome already running (a YouTube window), the app window opens and keeps the
// placeholder title. After 3 s it is closed and the page opens in a normal tab, which loads.
func TestOpenAppBlankFallsBackToTab(t *testing.T) {
	f := newFake()
	f.wins = []ChromeWin{{Hwnd: 1, Title: "YouTube - Google Chrome"}, {Hwnd: 2, Title: "127.0.0.1_/"}} // an old blank one is not ours to close
	var blank uintptr
	f.onApp = func(f *fakeChrome) { blank = f.open("127.0.0.1_/") }
	f.onTab = func(f *fakeChrome) {
		f.wins[0].Title = "Study Guard - Google Chrome"
	}
	start := f.now
	got := f.launcher(`C:\chrome.exe`).Open(testURL)
	if got != LaunchTab {
		t.Fatalf("got %q; log %v", got, f.logLines)
	}
	if len(f.closed) != 1 || f.closed[0] != blank {
		t.Fatalf("closed %v, want only the new blank window %d", f.closed, blank)
	}
	if want := []string{"app " + testURL, "tab " + testURL}; strings.Join(f.calls, "|") != strings.Join(want, "|") {
		t.Fatalf("calls %v", f.calls)
	}
	if took := f.now.Sub(start); took < 3*time.Second || took > 3500*time.Millisecond {
		t.Fatalf("gave up after %s, want about 3 s", took)
	}
	if !strings.Contains(strings.Join(f.logLines, "\n"), "placeholder") {
		t.Fatalf("log should name the placeholder title: %v", f.logLines)
	}
}

func TestOpenAppTabAlsoBlankUsesDefaultBrowser(t *testing.T) {
	f := newFake()
	f.onApp = func(f *fakeChrome) { f.open("127.0.0.1_/") }
	got := f.launcher(`C:\chrome.exe`).Open(testURL)
	if got != LaunchDefault {
		t.Fatalf("got %q; log %v", got, f.logLines)
	}
	if f.calls[len(f.calls)-1] != "default "+testURL {
		t.Fatalf("calls %v", f.calls)
	}
}

// A slow cold start: the window takes 5 s to show, then loads in 1 s. No fallback.
func TestOpenAppSlowWindowIsWaitedFor(t *testing.T) {
	f := newFake()
	f.running = false
	l := f.launcher(`C:\chrome.exe`)
	l.PageSeen = nil
	t0 := f.now
	l.Sleep = func(d time.Duration) {
		f.now = f.now.Add(d)
		el := f.now.Sub(t0)
		if el >= 5*time.Second && len(f.wins) == 0 {
			f.open("127.0.0.1:47615/#today")
		}
		if el >= 6*time.Second && len(f.wins) == 1 {
			f.wins[0].Title = "Study Guard"
		}
	}
	if got := l.Open(testURL); got != LaunchApp {
		t.Fatalf("got %q; log %v", got, f.logLines)
	}
	if f.calls[0] != "prestart" {
		t.Fatalf("Chrome wasn't running: it should be started first; calls %v", f.calls)
	}
}

func TestOpenAppNoWindowAtAll(t *testing.T) {
	f := newFake()
	f.onTab = func(f *fakeChrome) { f.seenAt = f.now.Add(time.Second) }
	got := f.launcher(`C:\chrome.exe`).Open(testURL)
	if got != LaunchTab {
		t.Fatalf("got %q; log %v", got, f.logLines)
	}
	if !strings.Contains(strings.Join(f.logLines, "\n"), "no new Chrome window") {
		t.Fatalf("log: %v", f.logLines)
	}
}

func TestOpenAppNoChromeOrStartFails(t *testing.T) {
	f := newFake()
	if got := f.launcher("").Open(testURL); got != LaunchDefault || f.calls[0] != "default "+testURL {
		t.Fatalf("no Chrome: %q %v", got, f.calls)
	}
	f = newFake()
	f.appErr = errors.New("access denied")
	if got := f.launcher(`C:\chrome.exe`).Open(testURL); got != LaunchDefault {
		t.Fatalf("start failed: %q %v", got, f.calls)
	}
}

// A script request from before the launch (an older Study Guard tab) is no sign for the new window.
func TestOpenAppOldPageIsNoSign(t *testing.T) {
	f := newFake()
	f.seenAt = f.now.Add(-time.Minute)
	f.wins = []ChromeWin{{Hwnd: 1, Title: "Study Guard - Google Chrome"}}
	f.onApp = func(f *fakeChrome) { f.open("127.0.0.1_/") }
	if got := f.launcher(`C:\chrome.exe`).Open(testURL); got == LaunchApp {
		t.Fatalf("an old page counted as the new window loading; log %v", f.logLines)
	}
}

func TestTitleForms(t *testing.T) {
	for _, c := range []struct {
		t            string
		loaded, held bool
	}{
		{"Study Guard", true, false},
		{"Today · Study Guard", true, false},
		{"Study Guard - Google Chrome", true, false},
		{"Study Guard - Google Chrome for Testing", true, false},
		{"127.0.0.1_/", false, true},
		{"127.0.0.1:47615/#today", false, true},
		{"http://localhost:47616/", false, true},
		{"localhost_/", false, true},
		{"YouTube - Google Chrome", false, false},
		{"127.0.0.10 notes", false, false},
		{"Not Study Guard really", false, false},
	} {
		if LoadedTitle(c.t) != c.loaded || PlaceholderTitle(c.t) != c.held {
			t.Errorf("%q: loaded %v placeholder %v, want %v %v", c.t, LoadedTitle(c.t), PlaceholderTitle(c.t), c.loaded, c.held)
		}
	}
}
