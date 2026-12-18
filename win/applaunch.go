package win

// This file has no build tag: the decision of when Study Guard's window counts as loaded, and what to do
// when it doesn't load, is plain Go and tested on any OS. chrome.go fills in the Windows parts.

import (
	"strings"
	"time"
)

// ChromeWin is a top-level Chrome window: its handle and title.
type ChromeWin struct {
	Hwnd  uintptr
	Title string
}

// AppLauncher opens Study Guard's page in its own Chrome window and checks that the page really loaded.
//
// The blank window (#9, N1): a Chrome --app window can stay white with Chrome's made-up app name as its
// title ("127.0.0.1_/") when its page never commits. The screenshot run shows the same thing for
// Wikipedia in a freshly started Chrome ("Untitled" for 25 s) while an address handed to a Chrome that is
// already running loads at once. Whatever the cause on a given laptop, Study Guard no longer trusts the
// launch: after opening the window it waits for a sign that the page loaded (the page asked for its
// script, or the new window carries the page's title). With no sign within Wait after the window shows,
// it closes the blank window it made and opens the page in a normal Chrome tab, and if that shows no sign
// either, in the default browser. Every step is logged.
type AppLauncher struct {
	Chrome   string                 // chrome.exe; "" = not found
	Running  func() bool            // is a Chrome browser process already up?
	PreStart func() bool            // start Chrome with no window and wait until it is up (true = it is up)
	StartApp func(url string) error // chrome.exe --app=url
	StartTab func(url string) error // chrome.exe url (a normal tab in the running Chrome)
	Default  func(url string)       // the default browser
	Windows  func() []ChromeWin     // visible top-level Chrome windows
	Close    func(hwnd uintptr)     // asks a window to close
	PageSeen func(since time.Time) bool
	Now      func() time.Time
	Sleep    func(time.Duration)
	Log      func(format string, args ...any)

	Appear time.Duration // how long Chrome may take to show the new window (cold start)
	Wait   time.Duration // after it shows (or Appear runs out), how long the page may take to load
	Poll   time.Duration
}

// Launch outcomes (also the log's words).
const (
	LaunchApp     = "app window loaded"
	LaunchTab     = "app window stayed blank; opened a normal Chrome tab"
	LaunchDefault = "opened the default browser"
)

func (l *AppLauncher) logf(format string, args ...any) {
	if l.Log != nil {
		l.Log(format, args...)
	}
}

func (l *AppLauncher) durations() (appear, wait, poll time.Duration) {
	appear, wait, poll = l.Appear, l.Wait, l.Poll
	if appear <= 0 {
		appear = 8 * time.Second
	}
	if wait <= 0 {
		wait = 3 * time.Second
	}
	if poll <= 0 {
		poll = 150 * time.Millisecond
	}
	return
}

// Open opens url and returns what happened (one of the Launch* words).
func (l *AppLauncher) Open(url string) string {
	if l.Chrome == "" || l.StartApp == nil {
		l.logf("app window: Chrome not found; opening %s in the default browser", url)
		l.Default(url)
		return LaunchDefault
	}
	if l.Running != nil && !l.Running() && l.PreStart != nil {
		up := l.PreStart()
		l.logf("app window: Chrome wasn't running; started it first (up: %v)", up)
	}
	before := l.titles()
	start := l.Now()
	if err := l.StartApp(url); err != nil {
		l.logf("app window: chrome --app failed (%v); opening the default browser", err)
		l.Default(url)
		return LaunchDefault
	}
	ok, blank, why := l.watch(start, before, true)
	if ok {
		l.logf("app window: loaded (%s) after %s", why, l.Now().Sub(start).Round(10*time.Millisecond))
		return LaunchApp
	}
	l.logf("app window: no sign of the page after %s (%s); closing %d blank window(s) and opening a normal tab",
		l.Now().Sub(start).Round(10*time.Millisecond), why, len(blank))
	for _, h := range blank {
		if l.Close != nil {
			l.Close(h)
		}
	}
	if l.StartTab != nil {
		before := l.titles()
		tabAt := l.Now()
		if err := l.StartTab(url); err == nil {
			if ok, _, why := l.watch(tabAt, before, false); ok {
				l.logf("app window: the normal tab loaded (%s)", why)
				return LaunchTab
			}
			l.logf("app window: the normal tab showed no sign either; opening the default browser")
		} else {
			l.logf("app window: chrome %s failed (%v); opening the default browser", url, err)
		}
	}
	l.Default(url)
	return LaunchDefault
}

// titles: the Chrome windows showing now, by handle.
func (l *AppLauncher) titles() map[uintptr]string {
	m := map[uintptr]string{}
	if l.Windows != nil {
		for _, w := range l.Windows() {
			m[w.Hwnd] = w.Title
		}
	}
	return m
}

// watch waits for a sign that the page loaded after start. With newWindow it first waits (at most Appear)
// for a Chrome window that wasn't there before, then Wait more for the sign; only new windows count. Without
// it (a tab handed to the running Chrome) it waits Wait, and a window counts when its title turns into the
// page's. It returns whether a sign came, the new windows still showing the blank placeholder title, and why
// it decided.
func (l *AppLauncher) watch(start time.Time, before map[uintptr]string, newWindow bool) (bool, []uintptr, string) {
	appear, wait, poll := l.durations()
	var shownAt time.Time
	if !newWindow {
		shownAt = start
	}
	var blank []uintptr
	for {
		now := l.Now()
		if l.PageSeen != nil && l.PageSeen(start) {
			return true, nil, "the page asked for its script"
		}
		blank = blank[:0]
		if l.Windows != nil {
			for _, w := range l.Windows() {
				old, had := before[w.Hwnd]
				if newWindow && had {
					continue
				}
				if !newWindow && had && LoadedTitle(old) {
					continue // was showing our page before: proves nothing
				}
				if newWindow && shownAt.IsZero() {
					shownAt = now
				}
				switch {
				case LoadedTitle(w.Title):
					return true, nil, "the window shows the page's title"
				case PlaceholderTitle(w.Title):
					blank = append(blank, w.Hwnd)
				}
			}
		}
		switch {
		case shownAt.IsZero() && now.Sub(start) >= appear:
			return false, blank, "no new Chrome window showed"
		case !shownAt.IsZero() && now.Sub(shownAt) >= wait:
			if len(blank) > 0 {
				return false, blank, "the window kept Chrome's placeholder title"
			}
			return false, blank, "the page never asked for its script"
		}
		l.Sleep(poll)
	}
}

// LoadedTitle: the title of a Chrome window showing Study Guard's page ("Study Guard", "Today · Study Guard",
// or a normal tab "Study Guard - Google Chrome").
func LoadedTitle(t string) bool {
	t = strings.TrimSpace(t)
	for _, suf := range []string{" - Google Chrome for Testing", " - Google Chrome", " - Chromium"} {
		t = strings.TrimSuffix(t, suf)
	}
	const name = "Study Guard"
	if t == name {
		return true
	}
	for _, sep := range []string{" · ", " - ", " – ", " — ", " | ", ": "} {
		if strings.HasPrefix(t, name+sep) || strings.HasSuffix(t, sep+name) {
			return true
		}
	}
	return false
}

// PlaceholderTitle: the title Chrome gives our window before its page commits: the app name made from the
// address ("127.0.0.1_/") or the bare address ("127.0.0.1:47615/#today").
func PlaceholderTitle(t string) bool {
	t = strings.TrimSpace(t)
	t = strings.TrimPrefix(t, "http://")
	for _, host := range []string{"127.0.0.1", "localhost"} {
		if rest, ok := strings.CutPrefix(t, host); ok {
			return rest == "" || rest[0] == '_' || rest[0] == ':' || rest[0] == '/'
		}
	}
	return false
}
