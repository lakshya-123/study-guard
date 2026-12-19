package agent

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"studyguard/core"
)

// The native windows (round 2 redesign): one primary button, a bar coloured by meaning (red only for a
// block), the key number shown large, Esc only where it is the safe choice.

func primaryOf(t *testing.T, w Win) string {
	t.Helper()
	p := ""
	for i, s := range w.Styles {
		if s == "primary" {
			if p != "" {
				t.Fatalf("%s: two primary buttons %v", w.Name, w.Styles)
			}
			p = w.Buttons[i]
		}
	}
	if len(w.Styles) != len(w.Buttons) {
		t.Fatalf("%s: %d styles for %d buttons", w.Name, len(w.Styles), len(w.Buttons))
	}
	return p
}

func TestLimitBlockWindow(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 1)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	f.fg = core.Window{Exe: "anki.exe", Title: "Anki", Hwnd: 3}
	run(a, f, time.Minute)
	f.fg = core.Window{Exe: "wordpad.exe", Title: "x - WordPad", Hwnd: 9}
	run(a, f, 90*time.Second)
	w, ok := f.shown["block"]
	if !ok {
		t.Fatal("no block screen")
	}
	if w.State != "block" || primaryOf(t, w) != "Back to study" || w.Esc != "Back to study" || w.Buttons[0] != "Back to study" {
		t.Fatalf("block window = %+v", w)
	}
	if w.Title != "Off-task time is used up for today" {
		t.Fatalf("title %q", w.Title)
	}
	if len(w.Stats) != 2 || w.Stats[0].Label != "Studied today" || w.Stats[0].Tone != "study" {
		t.Fatalf("stats %+v", w.Stats)
	}
	sn := a.Engine().Snap(f.mono)
	if want := fmtMin(sn.Ms[core.BStudy]); w.Stats[0].Value != want {
		t.Fatalf("studied %q, want %q (floored, as everywhere)", w.Stats[0].Value, want)
	}
	// The second number is when the block ends, as on the extension's block page; passes are in the text.
	if w.Stats[1].Label != "Back at" || w.Stats[1].Value != "4\u00a0AM" {
		t.Fatalf("back-at stat %+v", w.Stats[1])
	}
	if left := sn.PassesPerDay - sn.PassesUsed; left > 0 && !strings.Contains(w.Body, " "+strconv.Itoa(left)+" pass") {
		t.Fatalf("body %q should say a pass is left", w.Body)
	}
	if !strings.HasPrefix(w.Body, "WordPad is blocked until 4\u00a0AM.") {
		t.Fatalf("body %q: friendly program name", w.Body)
	}
	if strings.Contains(w.Body, "if you have one left") {
		t.Fatalf("vague pass hint still in %q", w.Body)
	}
}

func TestFocusBlockWindowIsNotRed(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	run(a, f, time.Second)
	if _, err := a.Engine().StartFocus(30); err != nil {
		t.Fatal(err)
	}
	f.fg = core.Window{Exe: "wordpad.exe", Title: "x - WordPad", Hwnd: 9}
	run(a, f, 10*time.Second)
	w := f.shown["block"]
	if w.State != "focus" {
		t.Fatalf("focus block state %q, want focus (indigo), never red", w.State)
	}
	if len(w.Stats) < 1 || w.Stats[0].Tone != "accent" || !strings.HasPrefix(w.Stats[0].Value, "29:") {
		t.Fatalf("focus countdown %+v, want 29:xx", w.Stats)
	}
	if primaryOf(t, w) != "Back to study" {
		t.Fatal("primary")
	}
}

func TestAwayWindow(t *testing.T) {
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
	w, ok := f.shown["away"]
	if !ok {
		t.Fatal("no prompt")
	}
	if w.State != "away" || w.Buttons[0] != "Yes, I was studying" || w.Buttons[1] != "No, I was on a break" || primaryOf(t, w) != "Yes, I was studying" {
		t.Fatalf("away window %+v", w)
	}
	// Esc must not answer: "No" loses study, "Yes" would count a break as study.
	if w.Esc != "" {
		t.Fatalf("Esc answers the away prompt (%q)", w.Esc)
	}
	ms := a.Engine().Snap(f.mono).Prompt.Ms
	if len(w.Stats) != 1 || w.Stats[0].Value != minWord(int(ms/60000)) || !strings.Contains(w.Body, "Breaks don't use your off-task time") {
		t.Fatalf("away stats %+v body %q", w.Stats, w.Body)
	}
}

func TestPausedOfflineWindow(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	run(a, f, time.Second)
	if err := a.Engine().StartOffline("Physics"); err != nil {
		t.Fatal(err)
	}
	f.fg = core.Window{Exe: "studyguard.exe", Title: "Offline study", Hwnd: 5}
	f.idle = time.Second
	run(a, f, 3*time.Minute)
	clock := f.shown["offline"].Stats[0].Value
	a.OnButton(WinOffline, 0, "") // Pause
	run(a, f, 2*time.Minute)
	w := f.shown[WinOfflinePaused]
	if w.Buttons[0] != "Resume" || w.Styles[0] != "primary" || w.Styles[1] != "secondary" || w.Stats[0].Tone != "muted" {
		t.Fatalf("paused window %+v", w)
	}
	if w.Stats[0].Value < clock || !strings.HasPrefix(w.Stats[0].Value, "3:") {
		t.Fatalf("paused clock %q (was %q): it must stand still while paused", w.Stats[0].Value, clock)
	}
	if w.Esc != "" {
		t.Fatal("Esc on the offline window")
	}
}

func TestClockTexts(t *testing.T) {
	for d, want := range map[time.Duration]string{0: "0:00", 59 * time.Second: "0:59", 3*time.Minute + 24*time.Second: "3:24", 35*time.Minute + 12*time.Second + 900*time.Millisecond: "35:12",
		time.Hour + 5*time.Minute + 2*time.Second: "1:05:02", -time.Second: "0:00"} {
		if got := clockDur(d); got != want {
			t.Errorf("clockDur(%v) = %q, want %q", d, got, want)
		}
	}
	for in, want := range map[string]string{"until 4:00\u00a0AM": "4:00\u00a0AM", "until 4\u00a0AM": "4\u00a0AM", "until the focus block ends at 3:30\u00a0PM": "3:30\u00a0PM", "": "", "for now": "", "until AM": ""} {
		if got := clockIn(in); got != want {
			t.Errorf("clockIn(%q) = %q, want %q", in, got, want)
		}
	}
}
