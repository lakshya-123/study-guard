package agent

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"studyguard/core"
)

// B8, B12 and remind-mode over: essential time has its own neutral icon (never the paused one), the
// practice day a shield, over the limit in remind mode is amber with "nothing is blocked", and every
// duration in the tooltip is written as the screens write it ("1h 13m").
func TestR5TrayStates(t *testing.T) {
	base := core.Snapshot{Now: start, LimitMin: 30, OffUsedMin: 12, OffLeftMin: 18, PassesPerDay: 2, Mode: core.ModeBlock,
		Ms: map[core.Bucket]int64{core.BStudy: 5 * 3600_000}}
	limit := core.BlockInfo{Reason: "limit", EndsText: "until 4\u00a0AM"}
	cases := []struct {
		name string
		act  core.Bucket
		mod  func(s *core.Snapshot)
		want string
		tip  string
	}{
		{"essential, time left", core.BEssential, nil, TrayEssential, "Studied 5h 00m · Off-task 12 of 30 min used"},
		{"not known yet", "", nil, TrayEssential, "12 of 30"},
		{"practice day, own window", core.BEssential, func(s *core.Snapshot) { s.WatchOnly, s.OffUsedMin = true, 73 }, TrayPractice, "Practice day · 1h 13m would have counted"},
		{"over in remind mode by 73 min", core.BOffTask, func(s *core.Snapshot) { s.Mode, s.OffUsedMin, s.OffLeftMin = core.ModeRemind, 103, 0 },
			TrayOver, "Study Guard\n1h 13m over the off-task limit · nothing is blocked\nStudied 5h 00m · Off-task 103 of 30 min used"},
		{"over in remind mode, essential", core.BEssential, func(s *core.Snapshot) { s.Mode, s.OffUsedMin, s.OffLeftMin = core.ModeRemind, 34, 0 },
			TrayOver, "4 min over the off-task limit · nothing is blocked"},
	}
	for _, c := range cases {
		sn := base
		if c.mod != nil {
			c.mod(&sn)
		}
		icon, tip := trayState(core.Action{Bucket: c.act}, sn, limit, ist)
		if icon != c.want || !strings.Contains(tip, c.tip) {
			t.Errorf("%s: %s %q, want %s with %q", c.name, icon, tip, c.want, c.tip)
		}
		if icon == TrayIdle {
			t.Errorf("%s: the paused icon outside paused", c.name)
		}
		if len([]rune(tip)) > 127 {
			t.Errorf("%s: tooltip too long for Windows: %q", c.name, tip)
		}
		for _, bad := range []string{"73 min", "+4", "4m "} {
			if strings.Contains(tip, bad) {
				t.Errorf("%s: %q breaks the duration rule in %q", c.name, bad, tip)
			}
		}
	}
	if minWord(73) != "1h 13m" || minWord(1) != "1 min" || minWord(45) != "45 min" {
		t.Errorf("minWord: %q %q %q", minWord(73), minWord(1), minWord(45))
	}
}

// awayAfter studies (or not) in Anki for 10 minutes, walks away for 15 and comes back with the question up.
func awayAfter(t *testing.T, title string) (*Agent, *fake) {
	dir, store := setup(t)
	studyApp(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	f.fg = core.Window{Exe: "anki.exe", Title: title, Hwnd: 3}
	run(a, f, 10*time.Minute)
	f.idle = time.Second
	run(a, f, 15*time.Minute)
	f.idle = 0
	run(a, f, 2*time.Second)
	if _, ok := f.shown[WinAway]; !ok {
		t.Fatal("no away question")
	}
	return a, f
}

// B13: the native away "Yes" records a subject. With an obvious one (studied right before) the window
// names it and Yes records it in one click; "Another subject…" opens the subject step, where a pill
// answers and Back returns to the question.
func TestR5NativeAwaySubject(t *testing.T) {
	a, f := awayAfter(t, "Quant percentage deck - Anki")
	w := f.shown[WinAway]
	if !strings.Contains(w.Body, "Offline study in Quant, the subject you studied last") || len(w.Buttons) != 3 || w.Buttons[2] != "Another subject…" || w.Styles[2] != "link" {
		t.Fatalf("away window %q %q %q", w.Body, w.Buttons, w.Styles)
	}
	before := a.Engine().Snap(f.mono)
	a.OnButton(WinAway, 0, "") // one click
	run(a, f, time.Second)
	sn := a.Engine().Snap(f.mono)
	if sn.Prompt != nil || subjectMs(sn, "Quant")-subjectMs(before, "Quant") < 14*60000 {
		t.Fatalf("Yes didn't record the time away under Quant: %+v", sn.Subjects)
	}

	// Another subject…, Back, then a pill.
	a, f = awayAfter(t, "Quant percentage deck - Anki")
	a.OnButton(WinAway, 2, "")
	run(a, f, time.Second)
	ws, ok := f.shown[WinAwaySubject]
	if !ok || ws.Title != "What did you study?" || ws.Buttons[0] != "Back" || ws.Esc != "Back" {
		t.Fatalf("subject step %+v", ws)
	}
	if ws.Buttons[1] != "Quant" || ws.Buttons[len(ws.Buttons)-1] != "General" {
		t.Fatalf("subjects %q: the obvious one first, General last", ws.Buttons)
	}
	for i := 1; i < len(ws.Buttons); i++ {
		if ws.Styles[i] != "chip" {
			t.Fatalf("subject %q style %q", ws.Buttons[i], ws.Styles[i])
		}
	}
	a.OnButton(WinAwaySubject, 0, "") // Back
	run(a, f, time.Second)
	if _, ok := f.shown[WinAway]; !ok || a.Engine().Snap(f.mono).Prompt == nil {
		t.Fatal("Back didn't return to the question")
	}
	a.OnButton(WinAway, 2, "")
	run(a, f, time.Second)
	ws = f.shown[WinAwaySubject]
	pick := -1
	for i, b := range ws.Buttons {
		if b == "Reasoning" {
			pick = i
		}
	}
	before = a.Engine().Snap(f.mono)
	a.OnButton(WinAwaySubject, pick, "")
	run(a, f, time.Second)
	sn = a.Engine().Snap(f.mono)
	if sn.Prompt != nil || subjectMs(sn, "Reasoning")-subjectMs(before, "Reasoning") < 14*60000 {
		t.Fatalf("the pill didn't record under Reasoning: %+v", sn.Subjects)
	}
	if _, ok := f.shown[WinAwaySubject]; ok {
		t.Fatal("subject step still up")
	}

	// No obvious subject (General before): the plain question; Yes opens the subject step; closing the
	// question answers No.
	a, f = awayAfter(t, "Anki")
	if w := f.shown[WinAway]; len(w.Buttons) != 2 {
		t.Fatalf("buttons %q", w.Buttons)
	}
	a.OnButton(WinAway, 0, "")
	run(a, f, time.Second)
	if _, ok := f.shown[WinAwaySubject]; !ok {
		t.Fatal("Yes without an obvious subject didn't ask for one")
	}
	a.OnButton(WinAwaySubject, ButtonClosed, "")
	run(a, f, time.Second)
	before = a.Engine().Snap(f.mono)
	a.OnButton(WinAway, ButtonClosed, "")
	run(a, f, time.Second)
	if sn := a.Engine().Snap(f.mono); sn.Prompt != nil || sn.Ms[core.BStudy]-before.Ms[core.BStudy] > 5000 {
		t.Fatal("closing the question didn't answer No")
	}
}

func subjectMs(sn core.Snapshot, sub string) int64 {
	for _, it := range sn.Subjects {
		if it.Label == sub {
			return it.Ms
		}
	}
	return 0
}
