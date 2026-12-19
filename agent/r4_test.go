package agent

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"studyguard/core"
)

func lastTip(f *fake) string {
	if len(f.tips) == 0 {
		return ""
	}
	return f.tips[len(f.tips)-1]
}

// Round 4, item 1: the tray covers every state, and the tooltip follows the day's state in the same words
// as the menu ("12 of 30 min used").
func TestR4TrayStates(t *testing.T) {
	now := start
	tp := func(d time.Duration) *time.Time { x := now.Add(d); return &x }
	base := core.Snapshot{Now: now, LimitMin: 30, OffUsedMin: 12, OffLeftMin: 18, PassesPerDay: 2, PassesUsed: 1, Mode: core.ModeBlock,
		Ms: map[core.Bucket]int64{core.BStudy: 5 * 3600_000}}
	limit := core.BlockInfo{Reason: "limit", EndsText: "until 4\u00a0AM"}
	cases := []struct {
		name     string
		act      core.Bucket
		mod      func(s *core.Snapshot)
		want     string
		tip, not string
	}{
		{"away question", core.BStudy, func(s *core.Snapshot) {
			s.Prompt = &core.AwayPrompt{ID: 1, Ms: 13 * 60000, Until: time.Date(2026, 12, 14, 21, 11, 0, 0, ist)}
		}, TrayAsk, "Were you studying? Answer by 9:11\u00a0PM", ""},
		{"near on a study page", core.BStudy, func(s *core.Snapshot) { s.OffUsedMin, s.OffLeftMin = 24, 6 }, TrayStudy + DotNear, "Off-task 24 of 30 min used", "left"},
		{"near, essential", core.BEssential, func(s *core.Snapshot) { s.OffUsedMin, s.OffLeftMin = 24, 6 }, TrayNear, "24 of 30", ""},
		{"near, off-task", core.BOffTask, func(s *core.Snapshot) { s.OffUsedMin, s.OffLeftMin = 24, 6 }, TrayNear, "24 of 30", ""},
		{"over in remind mode, studying", core.BStudy, func(s *core.Snapshot) { s.Mode, s.OffUsedMin, s.OffLeftMin = core.ModeRemind, 34, 0 }, TrayStudy + DotOver, "4 min over the off-task limit · nothing is blocked\nStudied 5h 00m · Off-task 34 of 30 min used", ""},
		{"over in remind mode, off-task", core.BOffTask, func(s *core.Snapshot) { s.Mode, s.OffUsedMin, s.OffLeftMin = core.ModeRemind, 34, 0 }, TrayOver, "4 min over", ""},
		{"over in remind mode, away", core.BAway, func(s *core.Snapshot) { s.Mode, s.OffUsedMin, s.OffLeftMin = core.ModeRemind, 30, 0 }, TrayAway + DotOver, "Off-task limit reached · nothing is blocked", ""},
		{"practice day", core.BOffTask, func(s *core.Snapshot) { s.WatchOnly, s.OffUsedMin, s.OffLeftMin = true, 9, 21 }, TrayOffTask, "Practice day · 9 min would have counted", "of 30"},
		{"practice day past the limit", core.BStudy, func(s *core.Snapshot) { s.WatchOnly, s.OffUsedMin, s.OffLeftMin = true, 73, 0 }, TrayStudy, "1h 13m would have counted", "73 min"},
		{"blocked", core.BOffTask, func(s *core.Snapshot) { s.Blocking, s.BlockReason, s.OffUsedMin, s.OffLeftMin = true, "limit", 30, 0 }, TrayBlock, "Off-task blocked until 4\u00a0AM", "0 min off-task"},
		{"pass", core.BOffTask, func(s *core.Snapshot) {
			s.Blocking, s.OffUsedMin, s.OffLeftMin, s.PassUntil, s.PassLeftSec = false, 30, 0, tp(237*time.Second), 237
		}, TrayPass, "Pass 3:57 left · 1 pass left", "03:57"},
	}
	for _, c := range cases {
		sn := base
		if c.mod != nil {
			c.mod(&sn)
		}
		icon, tip := trayState(core.Action{Bucket: c.act}, sn, limit, ist)
		if icon != c.want || !strings.Contains(tip, c.tip) || (c.not != "" && strings.Contains(tip, c.not)) {
			t.Errorf("%s: %s %q, want %s with %q (and no %q)", c.name, icon, tip, c.want, c.tip, c.not)
		}
		if !strings.HasPrefix(tip, "Study Guard\n") || len([]rune(tip)) > 127 {
			t.Errorf("%s: tooltip %q", c.name, tip)
		}
		if strings.Contains(tip, "off-task left") {
			t.Errorf("%s: old framing in %q", c.name, tip)
		}
	}
}

// Paused wins from the first tick: another account on the screen never shows "away" first.
func TestR4PausedTrayFirstTick(t *testing.T) {
	dir, store := setup(t)
	studyApp(t, store, 30)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	f.fg = core.Window{Exe: "anki.exe", Title: "Anki", Hwnd: 3}
	run(a, f, 3*time.Second)
	f.onScreen = false
	f.tips = nil
	for i := 0; i < 8; i++ {
		run(a, f, time.Second)
		if f.tray != TrayIdle || lastTip(f) != TipPaused {
			t.Fatalf("tick %d off screen: %s %q, want paused", i+1, f.tray, lastTip(f))
		}
	}
	if !strings.Contains(TipPaused, "Paused: another Windows account is using it") {
		t.Fatalf("paused tooltip %q", TipPaused)
	}
}

func menuTexts(items []MenuItem) []string {
	var out []string
	for _, m := range items {
		if m.Sep {
			out = append(out, "-")
		} else {
			out = append(out, m.Text)
		}
	}
	return out
}

// Item 2: menu items named like the app's tabs, "Open Study Guard" bold; while blocked no focus block,
// and "Use a pass (2 left)" when passes remain.
func TestR4TrayMenu(t *testing.T) {
	dir, store := setup(t)
	studyApp(t, store, 2)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	f.fg = core.Window{Exe: "anki.exe", Title: "Anki", Hwnd: 3}
	run(a, f, 3*time.Second)
	items := a.Menu()
	got := strings.Join(menuTexts(items[1:]), "|")
	if want := "-|Open Study Guard|Start a focus block…|Offline study…|-|Today|Week|Record|Rules|-|Setup|Help"; got != want {
		t.Fatalf("menu %s\nwant %s", got, want)
	}
	if !items[0].Grayed || items[0].Text != usedLine(a.Engine().Snap(f.mono)) {
		t.Fatalf("status line %+v, want the tooltip's numbers %q", items[0], usedLine(a.Engine().Snap(f.mono)))
	}
	defaults := 0
	for _, m := range items {
		if m.Default {
			defaults++
			if m.ID != MenuOpen || m.Text != "Open Study Guard" {
				t.Fatalf("default item %+v", m)
			}
		}
	}
	if defaults != 1 {
		t.Fatalf("%d default items", defaults)
	}

	// Blocked: no focus block; a pass when one is left.
	f.fg = core.Window{Exe: "wordpad.exe", Title: "x - WordPad", Hwnd: 9}
	run(a, f, 3*time.Minute)
	if sn := a.Engine().Snap(f.mono); !sn.Blocking {
		t.Fatal("not blocked")
	}
	got = strings.Join(menuTexts(a.Menu()), "|")
	if strings.Contains(got, "Start a focus block") || !strings.Contains(got, "|Open Study Guard|Use a pass (2 left)|Offline study…|") {
		t.Fatalf("blocked menu %s", got)
	}
	if !strings.HasPrefix(got, "Off-task blocked until 4\u00a0AM · Studied") {
		t.Fatalf("blocked status line %s", got)
	}
	f.opened = nil
	a.OnMenu(MenuPass)
	if len(f.opened) != 1 || !strings.HasSuffix(f.opened[0], "#pass") {
		t.Fatalf("Use a pass opened %v", f.opened)
	}
	// No passes left: no pass item.
	e := a.Engine()
	e.S.Day.PassesUsed = e.S.Settings.Active.PassesPerDay
	if got := strings.Join(menuTexts(a.Menu()), "|"); strings.Contains(got, "Use a pass") || strings.Contains(got, "focus block") {
		t.Fatalf("blocked, no passes: %s", got)
	}
}

func TestR4MenuRoutes(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	clk := &fakeClock{t: time.Date(2026, 12, 14, 4, 0, 0, 0, time.UTC)}
	a.Clock = clk.Now
	run(a, f, time.Second)
	for id, want := range map[int]string{MenuToday: "#today", MenuWeek: "#week", MenuCheck: "#check", MenuSettings: "#rules", MenuSetup: "#setup", MenuHelp: "#help", MenuPass: "#pass"} {
		clk.Add(5 * time.Second)
		f.opened = nil
		a.OnMenu(id)
		if len(f.opened) != 1 || !strings.HasSuffix(f.opened[0], want) {
			t.Errorf("menu %d opened %v, want %s", id, f.opened, want)
		}
	}
}

// Item 3: "Back to <site>" with the page title on the small line; the body is short.
func TestR4BlockWindowTexts(t *testing.T) {
	bi := core.BlockInfo{BackURL: "https://claude.ai/artifact/91d2", BackTitle: "  Profit and loss:   40 practice questions "}
	if got := backLabel(bi); got != "Back to claude.ai" {
		t.Errorf("button %q", got)
	}
	if got := backNote(bi); got != "Profit and loss: 40 practice questions" {
		t.Errorf("note %q", got)
	}
	if got := backLabel(core.BlockInfo{BackURL: "https://www.a-very-long-study-site-name.example.org/x"}); len([]rune(got)) > len("Back to ")+22 || !strings.HasSuffix(got, "…") {
		t.Errorf("long host %q", got)
	}
	if backNote(core.BlockInfo{BackURL: "javascript:x", BackTitle: "t"}) != "" {
		t.Error("a note for a page that can't be opened")
	}
	for _, c := range []struct {
		r, ends string
		pass    bool
		left    int
		want    string
	}{
		{"limit", "until 4\u00a0AM", true, 2, "VLC media player is blocked until 4\u00a0AM. 2 passes left in Study Guard."},
		{"limit", "until 4\u00a0AM", false, 0, "VLC media player is blocked until 4\u00a0AM. Study sites and programs still work."},
		{"focus", "until the focus block ends at 3:30\u00a0PM", false, 2, "VLC media player is blocked until the focus block ends at 3:30\u00a0PM. Passes don't work during it."},
		{"night", "until the night lock ends at 5\u00a0AM", false, 2, "VLC media player is blocked until the night lock ends at 5\u00a0AM. Study sites and programs still work."},
	} {
		if got := blockBody("VLC media player", c.r, c.ends, c.pass, c.left); got != c.want {
			t.Errorf("%s: %q\nwant %q", c.r, got, c.want)
		}
	}
	if got := shortLabel(strings.Repeat("x", 50)); len([]rune(got)) > 30 {
		t.Errorf("label %q", got)
	}
}

// Item 5: the offline timer's footer is [Pause] [Stop], both secondary, and the number is "So far".
func TestR4OfflineFooter(t *testing.T) {
	dir, store := setup(t)
	enforcing(t, store, 120)
	f := newFake("a", &fakeLock{}, start)
	a := New(f, store, ist, quiet(), filepath.Join(dir, "data"), "")
	run(a, f, time.Second)
	if err := a.Engine().StartOffline("Quant"); err != nil {
		t.Fatal(err)
	}
	f.idle = time.Second
	run(a, f, 2*time.Minute)
	w := f.shown[WinOffline]
	if strings.Join(w.Buttons, "|") != "Pause|Stop" || strings.Join(w.Styles, "|") != "secondary|secondary" || w.Stats[0].Label != "So far" {
		t.Fatalf("offline window %+v", w)
	}
	if strings.HasPrefix(w.Stats[0].Value, "0") && len(w.Stats[0].Value) == 5 {
		t.Fatalf("clock %q has a leading zero", w.Stats[0].Value)
	}
}
