package core

// Tests for the Study Guard 1.1 core items (see review/PLAN.md). Each test names its item.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func hasNote(notes []Note, key string) int {
	n := 0
	for _, x := range notes {
		if x.Key == key {
			n++
		}
	}
	return n
}

// ---------- A1: our own faults ----------

func TestA1StallIsFaultWithinAllowance(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.run(time.Minute)
	// Twenty 50-second stalls: the first 15 minutes are not counted, the rest is untracked.
	for i := 0; i < 20; i++ {
		s.tick(50 * time.Second)
		s.run(10 * time.Second)
	}
	near(t, "fault", float64(s.e.S.Day.FaultMs)/60000, 15, 0.01)
	near(t, "untracked beyond the allowance", s.min(BUntracked), 20*50.0/60-15, 0.05)
	snap := s.e.Snap(s.mono)
	if snap.FaultMs != s.e.S.Day.FaultMs {
		t.Errorf("snapshot fault %d", snap.FaultMs)
	}
}

func TestA1LongInProcessGapNotCounted(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.run(time.Minute)
	s.tick(10 * time.Minute) // asleep with no resume signal (Modern Standby)
	if s.e.S.Day.Ms[BUntracked] != 0 || s.e.S.Day.FaultMs != 0 {
		t.Errorf("a long gap in a running process was counted: %v fault %d", s.e.S.Day.Ms, s.e.S.Day.FaultMs)
	}
	s.locked = true
	s.tick(30 * time.Second) // a stall while locked isn't anything
	if s.e.S.Day.FaultMs != 0 {
		t.Errorf("a stall while locked was booked as a fault")
	}
}

func TestA1RestartGapByAgentFlag(t *testing.T) {
	for _, c := range []struct {
		agent           string
		untracked, flt  float64
		saveNow, booked bool
	}{
		{HBUp, 0, 10, true, true},
		{HBHung, 0, 10, true, true},
		{HBDown, 10, 0, true, true},
		{"", 10, 0, true, true}, // 1.0 watchdog lines
		{HBNone, 0, 0, false, false},
	} {
		s := newSim(t, day2, true)
		s.chrome("https://claude.ai/artifact/abc", "Notes")
		s.run(time.Minute)
		s.beat(s.wall, 10*time.Minute, c.agent)
		s.restart(10 * time.Minute)
		near(t, "untracked "+c.agent, s.min(BUntracked), c.untracked, 0.2)
		near(t, "fault "+c.agent, float64(s.e.S.Day.FaultMs)/60000, c.flt, 0.2)
		if s.last.SaveNow != c.saveNow {
			t.Errorf("%q: SaveNow %v", c.agent, s.last.SaveNow)
		}
		s.tick(time.Second)
		if s.last.SaveNow {
			t.Errorf("%q: SaveNow on the next tick too", c.agent)
		}
	}
}

func TestA1RestartGapAcrossDayStart(t *testing.T) {
	s := newSim(t, time.Date(2026, 12, 16, 3, 40, 0, 0, ist), true)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.run(10 * time.Minute) // 3:50
	s.beat(s.wall, 30*time.Minute, HBDown)
	s.restart(30 * time.Minute) // 4:20
	old, ok := s.store.LoadDay("2026-12-15")
	if !ok {
		t.Fatal("old day not archived")
	}
	near(t, "old day untracked", float64(old.Ms[BUntracked])/60000, 10, 0.2)
	near(t, "new day untracked", s.min(BUntracked), 20, 0.2)
	if s.e.S.Day.Day != "2026-12-16" {
		t.Errorf("day %s", s.e.S.Day.Day)
	}
}

func TestA1FaultAllowanceCountsGapsAndStalls(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.run(time.Minute)
	s.beat(s.wall, 12*time.Minute, HBHung)
	s.restart(12 * time.Minute)
	near(t, "fault after the restart", float64(s.e.S.Day.FaultMs)/60000, 12, 0.2)
	f0 := s.e.S.Day.FaultMs
	s.run(time.Minute)
	for i := 0; i < 4; i++ { // 200 s of stalls with 180 s of allowance left
		s.tick(50 * time.Second)
		s.tick(time.Second)
	}
	if s.e.S.Day.FaultMs != int64(FaultAllowance/time.Millisecond) {
		t.Errorf("fault %d, want the whole allowance", s.e.S.Day.FaultMs)
	}
	near(t, "untracked past the allowance", float64(s.e.S.Day.Ms[BUntracked])/1000, float64(200000-(int64(FaultAllowance/time.Millisecond)-f0))/1000, 0.5)
}

// ---------- A2: study video ----------

func TestA2AudioAloneDoesNotKeepStudy(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Quant lecture")
	s.tabs[0].Audible = true // sound, but no playing video
	s.active = false
	s.run(10 * time.Minute)
	near(t, "study", s.min(BStudy), 0, 0.05)
	near(t, "away", s.min(BAway), 10, 0.05)
}

func TestA2StudyVideoCappedAt90Minutes(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Quant lecture")
	s.tabs[0].VideoPlaying, s.tabs[0].Audible = true, true
	s.active = false
	s.run(100 * time.Minute)
	near(t, "study", s.min(BStudy), 90, 0.05)
	near(t, "away", s.min(BAway), 10, 0.05)
	if n := hasNote(s.notes, "still-watching"); n != 1 {
		t.Errorf("still-watching notes: %d", n)
	}
}

// ---------- A4: Chrome grace ----------

func TestA4ChromeGraceThenCharged(t *testing.T) {
	s := newSim(t, day2, true)
	s.app("vlc.exe", "movie")
	s.run(31 * time.Minute)
	s.app("explorer.exe", "Files")
	s.ext = false // Chrome closed
	s.run(time.Minute)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	for i := 0; i < 5; i++ {
		if a := s.tick(time.Second); a.BlockFg || a.Bucket == BOffTask {
			t.Fatalf("second %d: Chrome charged or blocked inside the 6 s grace: %+v", i+1, a)
		}
	}
	s.run(5 * time.Second)
	if !s.last.BlockFg {
		t.Fatalf("an unreported Chrome wasn't blocked after the grace: %+v", s.last)
	}
	if hasNote(s.notes, "ext") != 1 {
		t.Errorf("ext notes: %d", hasNote(s.notes, "ext"))
	}
	// Switching away and back right after doesn't buy a new grace.
	s.app("explorer.exe", "Files")
	s.tick(time.Second)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.tick(time.Second)
	if s.last.Bucket != BOffTask {
		t.Errorf("grace given again within a minute: %+v", s.last)
	}
}

// ---------- A5: Windows essentials ----------

func TestA5WindowsEssentials(t *testing.T) {
	c := Classifier{S: DefaultSettings()}
	for _, x := range []struct{ exe, path string }{
		{"SecHealthUI.exe", `C:\Program Files\WindowsApps\Microsoft.SecHealthUI_1000\SecHealthUI.exe`},
		{"smartscreen.exe", `C:\Windows\System32\smartscreen.exe`},
		{"SnippingTool.exe", `C:\Program Files\WindowsApps\Microsoft.ScreenSketch_11\SnippingTool\SnippingTool.exe`},
		{"ScreenClippingHost.exe", `C:\Windows\SystemApps\ScreenClipping\ScreenClippingHost.exe`},
		{"MusNotificationUx.exe", `C:\Windows\System32\MusNotificationUx.exe`},
		{"musnotification.exe", `C:\Windows\System32\musnotification.exe`},
		{"explorer.exe", `C:\Windows\explorer.exe`},
		{"explorer.exe", ""}, // the agent couldn't read the path
	} {
		if v := c.ClassifyAppAt(x.exe, x.path, "x"); v.Cat != CatEssential {
			t.Errorf("%s at %q is %s", x.exe, x.path, v.Cat)
		}
	}
}

// ---------- A9: watch-only length ----------

func TestA9WatchOnlyFromInstallTime(t *testing.T) {
	s := newSim(t, time.Date(2026, 12, 15, 2, 0, 0, 0, ist), false) // installed at 2 AM
	if !s.e.watchOnly() {
		t.Fatal("not watch-only at install")
	}
	s.sleep(2*time.Hour + time.Minute)
	s.tick(time.Second) // 4:01 AM: a new day, but only 2 h after install
	if s.e.S.Day.Day != "2026-12-15" || !s.e.watchOnly() {
		t.Fatalf("day %s watch-only %v: the first day after a 2\u00a0AM install must still be watch-only", s.e.S.Day.Day, s.e.watchOnly())
	}
	s.sleep(24 * time.Hour)
	s.tick(time.Second) // 4:01 AM the day after: 26 h after install
	if s.e.watchOnly() {
		t.Fatalf("still watch-only on %s", s.e.S.Day.Day)
	}
	// Installed at 7 AM: the next 4 AM is 21 h later, so blocking starts then.
	s2 := newSim(t, time.Date(2026, 12, 15, 7, 0, 0, 0, ist), false)
	s2.sleep(21*time.Hour + time.Minute)
	s2.tick(time.Second) // 4:01 AM, 21 h after install
	if s2.e.watchOnly() {
		t.Fatal("a 7\u00a0AM install still watch-only the next morning")
	}
}

// ---------- A10: off-task sound note ----------

func TestA10OffTaskSoundNote(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.audio = []AudioProc{{Key: "sp", Exe: "spotify.exe", Title: "Spotify"}}
	s.run(3 * time.Minute)
	if n := hasNote(s.notes, "offtask-sound"); n != 1 {
		t.Fatalf("offtask-sound notes: %d", n)
	}
	near(t, "offtask", s.min(BOffTask), 3, 0.05)
}

// ---------- A12: offline check ----------

func TestA12OfflineCheckRandomNoteGrace(t *testing.T) {
	for _, c := range []struct {
		r   float64
		min time.Duration
	}{{0, 45 * time.Minute}, {0.5, 60 * time.Minute}, {0.9999, 75 * time.Minute}} {
		s := newSim(t, day2, true)
		s.e.Rand = func() float64 { return c.r }
		s.app("studyguard.exe", "Offline study")
		start := s.e.Trusted()
		if err := s.e.StartOffline("GA"); err != nil {
			t.Fatal(err)
		}
		if d := s.e.S.Offline.NextCheck.Sub(start); d < c.min-time.Second || d > c.min+time.Second {
			t.Errorf("r=%v: check after %s, want %s", c.r, d, c.min)
		}
	}
	s := newSim(t, day2, true)
	s.app("studyguard.exe", "Offline study")
	s.e.StartOffline("GA")
	s.active = false
	s.run(60*time.Minute + 2*time.Second)
	if hasNote(s.notes, "offline-check") != 1 || s.last.Overlay != "offline-check" {
		t.Fatalf("check note %d, overlay %q", hasNote(s.notes, "offline-check"), s.last.Overlay)
	}
	s.run(14 * time.Minute)
	if !s.e.S.Offline.Active {
		t.Fatal("stopped inside the 15-minute grace")
	}
	if hasNote(s.notes, "offline-check") != 1 {
		t.Error("the check note repeated")
	}
	s.run(2 * time.Minute)
	if s.e.S.Offline.Active {
		t.Fatal("not stopped after the grace")
	}
	near(t, "study (no back-fill for the check wait)", s.min(BStudy), 60, 0.05)
}

// ---------- B2 / C3: Claude page titles ----------

func TestB2ClaudeTitlesLogged(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Polity: Fundamental Rights")
	s.run(3 * time.Minute)
	s.chrome("https://claude.ai/artifact/def", "Cricket quiz")
	s.run(2 * time.Minute)
	got := map[string]int64{}
	for _, x := range s.e.S.Day.Titles {
		got[x.Title] = x.Ms
	}
	near(t, "polity title", float64(got["Polity: Fundamental Rights"])/60000, 3, 0.05)
	near(t, "quiz title", float64(got["Cricket quiz"])/60000, 2, 0.05)
	for _, r := range DefaultRules() {
		if strings.HasPrefix(r.ID, "claude-") && r.Cat == CatStudy && !r.LogTitles {
			t.Errorf("%s doesn't save titles", r.ID)
		}
	}
}

// ---------- B3: off-task used restored from heartbeats ----------

func TestB3RestoreOffUsedFromHeartbeats(t *testing.T) {
	s := newSim(t, day2, true)
	s.app("vlc.exe", "x")
	s.run(10 * time.Minute)
	day := s.e.S.Day.Day
	s.beats = append(s.beats,
		Heartbeat{T: s.wall.Add(-20 * time.Second), Agent: HBUp, OffSec: 400, Day: day},
		Heartbeat{T: s.wall.Add(-10 * time.Second), Agent: HBUp, OffSec: 600, Day: day},
		Heartbeat{T: s.wall.Add(-15 * time.Second), Agent: HBUp, OffSec: 5000, Day: "2026-12-14"}) // another day: ignored
	st := s.e.StateCopy()
	st.Day.Ms[BOffTask] = 60000 // edited down to 1 minute
	s.mono = time.Second
	s.e = NewEngine(&st, ist, s.hb, s.store)
	s.tick(0)
	near(t, "off-task used after restart", float64(s.e.S.Day.OffUsedMs())/60000, 10, 0.05)
	if !s.last.SaveNow {
		t.Error("restored time wasn't saved at once")
	}
	// It only ever raises the number.
	s.restart(time.Second)
	near(t, "off-task used after a second restart", float64(s.e.S.Day.OffUsedMs())/60000, 10, 0.05)
	if info := s.e.Info(); info.Day != day || info.OffSec != int(s.e.S.Day.OffUsedMs()/1000) || info.Tick.IsZero() {
		t.Errorf("info %+v", info)
	}
}

// ---------- B4: built-in essentials only from Windows' folders ----------

func TestB4RenamedProgramsAreNotEssential(t *testing.T) {
	t.Setenv("SystemRoot", `C:\Windows`)
	t.Setenv("WINDIR", `C:\Windows`)
	c := Classifier{S: DefaultSettings()}
	for _, p := range []string{
		`C:\Users\him\Downloads\explorer.exe`,
		`C:\Windows\..\Users\him\explorer.exe`,
		`D:\Windows\explorer.exe`,
		`\\?\C:\Users\him\Games\explorer.exe`,
	} {
		if v := c.ClassifyAppAt("explorer.exe", p, "Game"); v.Cat != CatOffTask {
			t.Errorf("explorer.exe at %s is %s", p, v.Cat)
		}
	}
	if v := c.ClassifyAppAt("explorer.exe", `\\?\C:\WINDOWS\explorer.exe`, "x"); v.Cat != CatEssential {
		t.Errorf("real explorer.exe is %s", v.Cat)
	}
	// Study Guard's own windows count as ours only from its own folder.
	if isOursAt("studyguard.exe", `C:\Users\him\Desktop\studyguard.exe`) {
		t.Error("a renamed program counts as Study Guard")
	}
	if !isOursAt("studyguard.exe", `C:\Program Files\Study Guard\StudyGuard.exe`) {
		t.Error("Study Guard's own exe not recognised")
	}
	// In the engine, the sensed window's path decides.
	s := newSim(t, day2, true)
	s.fg = Window{Exe: "explorer.exe", Path: `C:\Users\him\Downloads\explorer.exe`, Title: "Game", Hwnd: 3}
	s.run(time.Minute)
	near(t, "renamed game", s.min(BOffTask), 1, 0.05)
}

// ---------- B7 / C1 / C4: default rules ----------

func TestB7C1DefaultRules(t *testing.T) {
	c := Classifier{S: DefaultSettings()}
	for u, want := range map[string]Category{
		"https://www.thehindu.com/opinion/editorial/x":                CatStudy,
		"https://www.thehindu.com/entertainment/movies/x":             CatOffTask,
		"https://www.thehindu.com/life-and-style/fashion/x":           CatOffTask,
		"https://indianexpress.com/section/entertainment/bollywood/x": CatOffTask,
		"https://indianexpress.com/section/lifestyle/x":               CatOffTask,
		"https://indianexpress.com/section/sports/cricket/x":          CatStudy, // sport is in the GA syllabus
		"https://www.bhaskar.com/entertainment/bollywood/x":           CatOffTask,
		"https://www.jagran.com/entertainment/x":                      CatOffTask,
		"https://testbook.com/ibps-so/test-series":                    CatStudy,
		"https://www.oliveboard.in/x":                                 CatStudy,
		"https://www.adda247.com/x":                                   CatStudy,
		"https://www.ibps.in/crp-specialist-officers/":                CatEssential,
		"https://ssc.gov.in/login":                                    CatEssential,
		"https://www.google.com/search?q=repo+rate":                   CatEssential,
		"https://www.google.co.in/search?q=repo+rate":                 CatEssential,
		"https://www.youtube.com/watch?v=x":                           CatOffTask,
		"https://claude.ai/chat/123":                                  CatOffTask,
		"https://www.google.com/":                                     CatOffTask,
		"https://www.amarujala.com/india-news/x":                      CatOffTask, // Hindi papers start off
	} {
		if v := c.ClassifyURL(u, "x"); v.Cat != want {
			t.Errorf("%s: %s, want %s", u, v.Cat, want)
		}
	}
	if v := c.ClassifyApp("notepad.exe", "notes.txt - Notepad"); v.Cat != CatEssential {
		t.Errorf("notepad: %s", v.Cat)
	}
}

// ---------- C2: MarkSite ----------

func TestC2MarkSiteNotStudyAppliesAtOnce(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://www.ncert.nic.in/textbook.php", "NCERT")
	s.run(time.Minute)
	if err := s.e.MarkSite("www.ncert.nic.in", false, s.wall); err != nil {
		t.Fatal(err)
	}
	s.run(time.Minute)
	near(t, "offtask after marking not study", s.min(BOffTask), 1, 0.05)
	if err := s.e.MarkSite("vlc", false, s.wall); err != ErrMarkWhat {
		t.Errorf("bad name: %v", err)
	}
}

func TestC2MarkSiteStudy(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://www.mockbank.org/test/1", "Mock test")
	s.run(time.Minute)
	near(t, "offtask before", s.min(BOffTask), 1, 0.05)
	if err := s.e.MarkSite("https://www.mockbank.org/test/1", true, s.wall); err != nil {
		t.Fatal(err)
	}
	s.run(time.Minute)
	near(t, "essential today", s.min(BEssential), 1, 0.05)
	near(t, "no refund", s.min(BOffTask), 1, 0.05)
	if r := s.e.DayReview(); len(r) == 0 || r[0].Name != "mockbank.org" || !r[0].Marked {
		t.Errorf("review: %+v", r)
	}
	if snap := s.e.Snap(s.mono); snap.MarksLeft != MaxMarksPerDay-1 || len(snap.Marked) != 1 {
		t.Errorf("marks left %d, marked %v", snap.MarksLeft, snap.Marked)
	}
	// Tomorrow it is study.
	s.sleep(20 * time.Hour)
	s.active = true
	s.run(time.Minute)
	if s.e.S.Day.Day != "2026-12-16" {
		t.Fatalf("day %s", s.e.S.Day.Day)
	}
	near(t, "study tomorrow", s.min(BStudy), 1, 0.05)
}

func TestC2MarkSiteRefusals(t *testing.T) {
	s := newSim(t, day2, true)
	if err := s.e.MarkSite("m.youtube.com", true, s.wall); err == nil {
		t.Error("YouTube marked as study")
	}
	if err := s.e.MarkSite("claude.ai", true, s.wall); err == nil {
		t.Error("Claude chat marked as study")
	}
	if err := s.e.MarkSite("testbook.com", true, s.wall); err == nil {
		t.Error("a study site marked again")
	}
	for i, h := range []string{"a.com", "b.com", "c.com"} {
		if err := s.e.MarkSite(h, true, s.wall); err != nil {
			t.Fatalf("mark %d: %v", i, err)
		}
	}
	if err := s.e.MarkSite("d.com", true, s.wall); err != ErrMarkLimit {
		t.Errorf("fourth mark: %v", err)
	}
	// On the watch-only first day it is study at once and not limited.
	w := newSim(t, day2, false)
	for _, h := range []string{"a.com", "b.com", "c.com", "d.com"} {
		if err := w.e.MarkSite(h, true, w.wall); err != nil {
			t.Fatalf("watch-only mark %s: %v", h, err)
		}
	}
	if v := w.e.cls.ClassifyURL("https://d.com/x", ""); v.Cat != CatStudy {
		t.Errorf("watch-only mark is %s", v.Cat)
	}
}

// ---------- C5: goal note ----------

func TestC5GoalReachedNote(t *testing.T) {
	s := newSim(t, day2, true)
	s.e.S.Settings.Active.StudyGoalMin = 2
	s.e.rebuild()
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.run(5 * time.Minute)
	if hasNote(s.notes, "goal") != 1 {
		t.Errorf("goal notes: %d", hasNote(s.notes, "goal"))
	}
}

// ---------- D5: pace text ----------

func TestD5PaceText(t *testing.T) {
	s := newSim(t, time.Date(2026, 12, 15, 20, 0, 0, 0, ist), true)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.run(60 * time.Minute) // 1 h by 9 PM, 2 h left of a 12 h goal
	p := s.e.pace(s.e.Trusted())
	if p.Reachable || p.BestMin != 60+120 || p.AimMin != 150 {
		t.Errorf("pace %+v", p)
	}
	want := "1h 00m studied. Your goal of 12h 00m can't be reached today: the best possible by 11\u00a0PM is 3h 00m. Aim for 2h 30m."
	if p.Text != want {
		t.Errorf("text %q\nwant %q", p.Text, want)
	}
}

// ---------- BlockInfo ----------

func TestBlockInfo(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.run(time.Minute)
	if bi := s.e.BlockInfo(s.wall); bi.Reason != "other" || bi.BackURL != "https://claude.ai/artifact/abc" {
		t.Errorf("not blocked: %+v", bi)
	}
	s.app("vlc.exe", "x")
	s.run(31 * time.Minute)
	if bi := s.e.BlockInfo(s.wall); bi.Reason != "limit" || bi.EndsText != "until 4\u00a0AM" {
		t.Errorf("limit: %+v", bi)
	}
	f := newSim(t, day2, true)
	f.e.StartFocus(30)
	f.tick(time.Second)
	if bi := f.e.BlockInfo(f.wall); bi.Reason != "focus" || bi.EndsText != "until the focus block ends at 9:30\u00a0AM" {
		t.Errorf("focus: %+v", bi)
	}
}

// ---------- DayReview ----------

func TestDayReviewRows(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://www.youtube.com/watch?v=x", "Video")
	s.run(3 * time.Minute)
	s.chrome("https://testbook.com/x", "Mock")
	s.run(2 * time.Minute)
	s.app("calculatorapp.exe", "Calculator")
	s.run(time.Minute)
	r := s.e.DayReview()
	if len(r) != 3 {
		t.Fatalf("rows %+v", r)
	}
	if r[0].Name != "youtube.com" || r[0].Kind != ItemSite || r[0].Bucket != BOffTask || r[0].Seconds < 175 {
		t.Errorf("row 0 %+v", r[0])
	}
	if r[1].Name != "testbook.com" || r[1].Bucket != BStudy {
		t.Errorf("row 1 %+v", r[1])
	}
	if r[2].Name != "calculatorapp.exe" || r[2].Kind != ItemApp || r[2].Bucket != BEssential {
		t.Errorf("row 2 %+v", r[2])
	}
}

// ---------- migration ----------

func TestMigrateV1MergesDefaultsWithoutLoosening(t *testing.T) {
	st := NewState("2026-12-15")
	st.Version = 1
	st.InstallDay = "2026-12-01"
	st.InstalledAt = time.Time{}
	st.LastTrusted = day2.Add(-time.Hour)
	set := DefaultSettings()
	set.Rules = v1DefaultRules()
	for i := range set.Rules {
		if set.Rules[i].ID == "youtube" {
			set.Rules[i].Note = "my own note" // changed by him: never touched
		}
	}
	set.Rules = append(set.Rules, Rule{ID: "mine", Kind: KindSite, Pattern: "*.mysite.in/*", Cat: CatStudy, Enabled: true})
	set.LimitMin = 20
	st.Settings = SettingsState{Active: set.Normalize()}
	dir := t.TempDir()
	fs := &FileStore{Dir: filepath.Join(dir, "data"), AliveDir: filepath.Join(dir, "alive")}
	e := NewEngine(st, ist, nil, fs)
	e.Tick(Obs{Mono: time.Second, Wall: day2})
	if e.S.Version != StateVersion {
		t.Fatalf("version %d", e.S.Version)
	}
	a := e.S.Settings.Active
	if a.LimitMin != 20 {
		t.Errorf("limit %d", a.LimitMin)
	}
	c := Classifier{S: a}
	// Tighter now: newspaper entertainment pages are off-task today.
	if v := c.ClassifyURL("https://www.thehindu.com/entertainment/x", ""); v.Cat != CatOffTask {
		t.Errorf("entertainment today: %s", v.Cat)
	}
	// Looser waits: Google Search and the mock sites only from tomorrow.
	if v := c.ClassifyURL("https://www.google.com/search?q=x", ""); v.Cat != CatOffTask {
		t.Errorf("google search today: %s", v.Cat)
	}
	if e.S.Settings.Pending == nil {
		t.Fatal("nothing pending")
	}
	p := Classifier{S: *e.S.Settings.Pending}
	if v := p.ClassifyURL("https://www.google.com/search?q=x", ""); v.Cat != CatEssential {
		t.Errorf("google search tomorrow: %s", v.Cat)
	}
	if v := p.ClassifyURL("https://testbook.com/x", ""); v.Cat != CatStudy {
		t.Errorf("testbook tomorrow: %s", v.Cat)
	}
	for _, r := range e.S.Settings.Pending.Rules {
		switch r.ID {
		case "youtube":
			if r.Note != "my own note" {
				t.Errorf("his youtube rule changed: %+v", r)
			}
		case "claude-artifact":
			if !r.LogTitles {
				t.Error("claude titles off")
			}
		}
	}
	if p.ClassifyURL("https://www.mysite.in/x", "").Cat != CatStudy {
		t.Error("his own rule lost")
	}
	// The watch-only period is never longer than in 1.0.
	if e.S.InstalledAt.IsZero() || e.watchOnly() {
		t.Errorf("installed at %v, watch-only %v", e.S.InstalledAt, e.watchOnly())
	}
	// Once.
	before := len(e.S.Day.Events)
	e.migrate()
	if len(e.S.Day.Events) != before {
		t.Error("migrated twice")
	}
}

// ---------- heartbeat lines ----------

func TestHeartbeatLines(t *testing.T) {
	hb := Heartbeat{T: time.Unix(1765800000, 0), Agent: HBHung, OffSec: 1234, Day: "2026-12-15"}
	if l := hb.Line(); l != "1765800000 hung 1234 2026-12-15" {
		t.Errorf("line %q", l)
	}
	got, ok := ParseHeartbeat(hb.Line())
	if !ok || !got.T.Equal(hb.T) || got.Agent != HBHung || got.OffSec != 1234 || got.Day != "2026-12-15" {
		t.Errorf("parse %+v %v", got, ok)
	}
	old, ok := ParseHeartbeat("1765800000")
	if !ok || old.Agent != "" || old.OffSec != -1 || old.Day != "" {
		t.Errorf("v1 line %+v %v", old, ok)
	}
	for _, bad := range []string{"", "x", "-5 up 1 2026-12-15"} {
		if _, ok := ParseHeartbeat(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
	// A damaged field doesn't lose the beat: it reads as unknown.
	if h, ok := ParseHeartbeat("1765800000 sleepy -5 15-12-2026"); !ok || h.Agent != "" || h.OffSec != -1 || h.Day != "" {
		t.Errorf("damaged fields: %+v %v", h, ok)
	}
	if h, _ := ParseHeartbeat(Heartbeat{T: hb.T, Agent: HBDown, OffSec: -1}.Line()); h.Agent != HBDown || h.OffSec != -1 || h.Day != "" {
		t.Errorf("unknown off/day round trip: %+v", h)
	}
	dir := t.TempDir()
	if err := AppendHeartbeatV2(dir, hb); err != nil {
		t.Fatal(err)
	}
	fs := &FileStore{Dir: dir, AliveDir: dir}
	if b := fs.Heartbeats(hb.T.Add(-time.Second), hb.T); len(b) != 1 || b[0].Agent != HBHung {
		t.Errorf("read back %+v", b)
	}
	if _, err := os.Stat(filepath.Join(dir, hb.T.UTC().Format("20060102")+".log")); err != nil {
		t.Errorf("file: %v", err)
	}
}
