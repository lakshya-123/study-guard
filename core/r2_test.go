package core

import (
	"strings"
	"testing"
	"time"
)

// #12: one rounding source for every Go text.
func TestFloorMinAndFmtMin(t *testing.T) {
	cases := []struct {
		ms   int64
		min  int
		text string
	}{
		{0, 0, "0 min"}, {-5000, 0, "0 min"}, {59999, 0, "0 min"}, {60000, 1, "1 min"}, {45*60000 + 59999, 45, "45 min"},
		{60 * 60000, 60, "1h 00m"}, {(4*60+59)*60000 + 59999, 299, "4h 59m"}, {12 * 3600000, 720, "12h 00m"},
	}
	for _, c := range cases {
		if got := FloorMin(c.ms); got != c.min {
			t.Errorf("FloorMin(%d) = %d, want %d", c.ms, got, c.min)
		}
		if got := FmtMin(c.ms); got != c.text {
			t.Errorf("FmtMin(%d) = %q, want %q", c.ms, got, c.text)
		}
	}
	// left = floor(limit) - floor(used), never below 0
	if got := LeftMin(30, 29*60000+59000); got != 1 {
		t.Errorf("LeftMin = %d, want 1", got)
	}
	if got := LeftMin(30, 31*60000); got != 0 {
		t.Errorf("LeftMin over = %d, want 0", got)
	}
	if got := FmtDur(40 * time.Second); got != "less than a minute" {
		t.Errorf("FmtDur(40s) = %q", got)
	}
	if got := FmtDur(6*time.Minute + 59*time.Second); got != "6 min" {
		t.Errorf("FmtDur(6m59s) = %q", got)
	}
}

// #12/#16: the record's events use the 12-hour clock and whole minutes, never "20:05" or "6m0s".
func TestEventsPlainClockAndMinutes(t *testing.T) {
	s := newSim(t, time.Date(2026, 12, 15, 20, 5, 0, 0, ist), true)
	s.app("calculatorapp.exe", "Calculator")
	s.run(10 * time.Second)
	s.wall = s.wall.Add(6 * time.Minute) // a clock change
	s.tick(time.Second)
	evs := s.e.Snap(s.mono).Events
	found := false
	for _, ev := range evs {
		if strings.Contains(ev, "clock changed") {
			found = true
			if !strings.HasPrefix(ev, "8:05 PM ") || !strings.Contains(ev, "6 min") || strings.Contains(ev, "m0s") {
				t.Fatalf("event not in plain words: %q", ev)
			}
		}
	}
	if !found {
		t.Fatalf("no clock event: %v", evs)
	}
}

// The API contract: floored minutes the screens show as they are.
func TestSnapshotMinutes(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Trigonometry - NCERT Maths")
	s.run(10*time.Minute + 30*time.Second)
	s.chrome("https://www.youtube.com/watch?v=x", "Funny video")
	s.run(5*time.Minute + 40*time.Second)
	sn := s.e.Snap(s.mono)
	if sn.StudyMin != 10 || sn.OffUsedMin != 5 || sn.OffLeftMin != 25 {
		t.Fatalf("studyMin %d offUsedMin %d offLeftMin %d, want 10 5 25", sn.StudyMin, sn.OffUsedMin, sn.OffLeftMin)
	}
	if sn.PassLeftSec != 0 || sn.OfflineElapsedSec != 0 || sn.OfflineAnswerBy != nil {
		t.Fatalf("pass/offline fields set with no pass or offline study: %+v", sn)
	}
	w := s.e.Week(7)
	if got := w[len(w)-1].StudyMin; got != sn.StudyMin {
		t.Fatalf("week today %d != studyMin %d", got, sn.StudyMin)
	}
	// Over the limit: left is 0, never negative.
	s.run(30 * time.Minute)
	if sn := s.e.Snap(s.mono); sn.OffLeftMin != 0 || sn.OffUsedMin < 30 {
		t.Fatalf("over the limit: %d used %d left", sn.OffUsedMin, sn.OffLeftMin)
	}
}

func TestSnapshotPassLeftSec(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://www.youtube.com/watch?v=x", "Funny video")
	s.run(31 * time.Minute)
	if _, err := s.e.RequestPass(); err != nil {
		t.Fatal(err)
	}
	s.run(time.Duration(s.e.set().PassWaitSec)*time.Second + time.Second)
	if _, err := s.e.ConfirmPass(s.e.PassSentence()); err != nil {
		t.Fatal(err)
	}
	want := s.e.set().PassMin * 60
	if got := s.e.Snap(s.mono).PassLeftSec; got != want {
		t.Fatalf("passLeftSec %d, want %d", got, want)
	}
	s.run(61 * time.Second)
	if got := s.e.Snap(s.mono).PassLeftSec; got != want-61 {
		t.Fatalf("passLeftSec after 61 s: %d, want %d", got, want-61)
	}
	s.run(time.Duration(want) * time.Second)
	if got := s.e.Snap(s.mono).PassLeftSec; got != 0 {
		t.Fatalf("passLeftSec after the pass: %d", got)
	}
}

// #8: while the offline check waits, the snapshot says by when to answer; elapsed offline study is given.
func TestSnapshotOfflineElapsedAndAnswerBy(t *testing.T) {
	s := newSim(t, day2, true)
	s.app("calculatorapp.exe", "Calculator")
	s.active = false
	s.run(2 * time.Minute)
	if err := s.e.StartOffline("Quant"); err != nil {
		t.Fatal(err)
	}
	s.run(10*time.Minute + 30*time.Second)
	sn := s.e.Snap(s.mono)
	if sn.OfflineElapsedSec < 629 || sn.OfflineElapsedSec > 631 {
		t.Fatalf("offlineElapsedSec %d, want 630", sn.OfflineElapsedSec)
	}
	if sn.OfflineAnswerBy != nil {
		t.Fatal("answer-by set before the check")
	}
	next := s.e.S.Offline.NextCheck
	s.run(next.Sub(s.e.Trusted()) + 30*time.Second)
	sn = s.e.Snap(s.mono)
	if sn.OfflineAnswerBy == nil || !sn.OfflineAnswerBy.Equal(next.Add(OfflineGrace)) {
		t.Fatalf("offlineAnswerBy %v, want %v", sn.OfflineAnswerBy, next.Add(OfflineGrace))
	}
	// Waiting for the answer doesn't add to the elapsed offline study.
	el := sn.OfflineElapsedSec
	s.run(time.Minute)
	if got := s.e.Snap(s.mono).OfflineElapsedSec; got != el {
		t.Fatalf("elapsed grew while the check waited: %d -> %d", el, got)
	}
	if err := s.e.ConfirmOffline(); err != nil {
		t.Fatal(err)
	}
	s.run(time.Minute)
	sn = s.e.Snap(s.mono)
	if sn.OfflineAnswerBy != nil || sn.OfflineElapsedSec != el+60 {
		t.Fatalf("after answering: answerBy %v elapsed %d (want %d)", sn.OfflineAnswerBy, sn.OfflineElapsedSec, el+60)
	}
	s.e.StopOffline()
	if sn := s.e.Snap(s.mono); sn.OfflineElapsedSec != 0 {
		t.Fatal("elapsed kept after stopping")
	}
}

// #13: a day's bar is study only (away and essential time aren't stacked on it), floored, with goal met.
func TestWeekBarsStudyOnly(t *testing.T) {
	s := newSim(t, time.Date(2026, 12, 15, 22, 0, 0, 0, ist), true)
	s.chrome("https://claude.ai/artifact/abc", "Trigonometry - NCERT Maths")
	s.run(61*time.Minute + 59*time.Second)
	s.app("calculatorapp.exe", "Calculator")
	s.run(20 * time.Minute)
	s.active = false
	s.run(30 * time.Minute)
	s.active = true
	s.run(5 * time.Hour) // past 4 AM: the day is archived
	w := s.e.Week(7)
	var past DaySummary
	for _, d := range w {
		if d.Day == "2026-12-15" {
			past = d
		}
	}
	if !past.Saved || past.StudyMin != 61 {
		t.Fatalf("yesterday's bar: %+v, want 61 study minutes", past)
	}
	if past.GoalMet {
		t.Fatal("goal met with 61 minutes")
	}
}

// #11: "This is study" is never offered for a site an off-task rule covers.
func TestCanMarkStudyFlags(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://www.youtube.com/watch?v=x", "Funny video")
	s.tabs = append(s.tabs, Tab{ID: 2, WindowID: 1, URL: "https://example.com/page", Title: "Example"},
		Tab{ID: 3, WindowID: 1, URL: "https://claude.ai/artifact/abc", Title: "Notes"})
	s.run(31 * time.Minute)
	byID := map[int]TabDecision{}
	for _, d := range s.dec {
		byID[d.ID] = d
	}
	if byID[1].CanMarkStudy || !byID[2].CanMarkStudy || byID[3].CanMarkStudy {
		t.Fatalf("tab flags: youtube %v example %v claude artifact %v", byID[1].CanMarkStudy, byID[2].CanMarkStudy, byID[3].CanMarkStudy)
	}
	if bi := s.e.BlockInfoFor(s.wall, "www.youtube.com"); bi.Reason != "limit" || bi.CanMarkStudy {
		t.Fatalf("block info for youtube: %+v", bi)
	}
	if bi := s.e.BlockInfoFor(s.wall, "https://example.com/x"); !bi.CanMarkStudy {
		t.Fatalf("block info for example.com: %+v", bi)
	}
	if bi := s.e.BlockInfoFor(s.wall, ""); bi.CanMarkStudy {
		t.Fatal("canMarkStudy with no site")
	}
	s.app("vlc.exe", "movie")
	s.run(10 * time.Second)
	s.chrome("https://example.com/page", "Example")
	s.run(10 * time.Second)
	rows := s.e.DayReview()
	got := map[string]bool{}
	for _, r := range rows {
		got[r.Name] = r.CanMarkStudy
	}
	if got["youtube.com"] || !got["example.com"] {
		t.Fatalf("review rows: %+v", rows)
	}
	sn := s.e.Snap(s.mono)
	has := map[string]bool{}
	for _, x := range sn.NoStudyMark {
		has[x] = true
	}
	if !has["youtube.com"] || has["example.com"] {
		t.Fatalf("noStudyMark: %v", sn.NoStudyMark)
	}
	if s.e.MarkSite("youtube.com", true, s.wall) == nil {
		t.Fatal("youtube marked as study")
	}
}

// The strip's pass text uses whole minutes and the clock, never "4:59".
func TestPassStripText(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://www.youtube.com/watch?v=x", "Funny video")
	s.run(31 * time.Minute)
	s.e.RequestPass()
	s.run(61 * time.Second)
	if _, err := s.e.ConfirmPass(s.e.PassSentence()); err != nil {
		t.Fatal(err)
	}
	s.run(30 * time.Second)
	ends := clockAt(s.e.S.PassUntil, ist)
	if got, want := s.dec[0].Text, "Pass: 04:31 left, ends "+ends; got != want {
		t.Fatalf("strip %q, want %q", got, want)
	}
}

// Shared rule 1: "left" = floor(limit) - floor(used) in every text, like offLeftMin.
func TestStripLeftUsesSameRule(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://www.youtube.com/watch?v=x", "Funny video")
	s.run(12*time.Minute + 30*time.Second)
	sn := s.e.Snap(s.mono)
	want := "Off-task: 18 min left today"
	if s.dec[0].Text != want || sn.OffLeftMin != 18 {
		t.Fatalf("strip %q (want %q), offLeftMin %d", s.dec[0].Text, want, sn.OffLeftMin)
	}
}

// checkRecordMatches: the record (PastDay for today) adds up exactly to the summary, by bucket, by study
// site and by subject, and runs up to the last tick.
func checkRecordMatches(t *testing.T, e *Engine, what string) {
	t.Helper()
	d, err := e.PastDay(e.S.Day.Day)
	if err != nil {
		t.Fatal(err)
	}
	byB := map[Bucket]int64{}
	byLabel := map[string]int64{}
	bySubj := map[string]int64{}
	var last time.Time
	for _, sg := range d.Segments {
		byB[sg.Bucket] += sg.Ms
		if sg.Bucket == BStudy {
			byLabel[sg.Label] += sg.Ms
			bySubj[sg.Subject] += sg.Ms
		}
		if sg.End.After(last) {
			last = sg.End
		}
	}
	for _, b := range []Bucket{BStudy, BEssential, BOffTask, BAway, BUntracked} {
		if byB[b] != e.S.Day.Ms[b] {
			t.Fatalf("%s: record %s = %d ms, summary %d ms", what, b, byB[b], e.S.Day.Ms[b])
		}
	}
	for k, v := range e.S.Day.StudyTop {
		if byLabel[k] != v {
			t.Fatalf("%s: record study %q = %d ms, summary %d ms", what, k, byLabel[k], v)
		}
	}
	for k, v := range e.S.Day.SubjectMs {
		if bySubj[k] != v {
			t.Fatalf("%s: record subject %q = %d ms, summary %d ms", what, k, bySubj[k], v)
		}
	}
	if len(e.Recent) > 0 && !last.Equal(e.Recent[len(e.Recent)-1].End) {
		t.Fatalf("%s: record ends %v, last counted %v", what, last, e.Recent[len(e.Recent)-1].End)
	}
}

// #7: the record includes the last hour and its per-site totals equal the summary at any moment.
func TestRecordIncludesLastHourAndMatchesSummary(t *testing.T) {
	s := newSim(t, time.Date(2026, 12, 15, 18, 0, 0, 0, ist), true)
	s.chrome("https://claude.ai/artifact/abc", "Trigonometry - NCERT Maths")
	s.run(54 * time.Minute)
	s.chrome("https://www.youtube.com/watch?v=x", "Funny video")
	s.run(3*time.Minute + 500*time.Millisecond)
	s.chrome("https://claude.ai/artifact/abc", "Trigonometry - NCERT Maths")
	s.run(46 * time.Minute)
	checkRecordMatches(t, s.e, "after 1h 43m")
	d, _ := s.e.PastDay(s.e.S.Day.Day)
	var claude int64
	for _, sg := range d.Segments {
		if sg.Label == "claude.ai" && sg.Bucket == BStudy {
			claude += sg.Ms
		}
	}
	if claude != 100*60000 {
		t.Fatalf("claude.ai in the record: %d ms, want 100 min", claude)
	}
	// Idle time taken back as away, and away time answered as study, keep the books equal.
	s.active = false
	s.run(12 * time.Minute)
	s.active = true
	s.tick(time.Second)
	checkRecordMatches(t, s.e, "after idle")
	if s.last.Prompt == nil {
		t.Fatal("no away prompt")
	}
	if err := s.e.AnswerAway(s.last.Prompt.ID, true); err != nil {
		t.Fatal(err)
	}
	checkRecordMatches(t, s.e, "after answering yes")
	s.run(2 * time.Hour)
	checkRecordMatches(t, s.e, "two hours on")
	// After a restart the saved record still matches.
	s.restart(10 * time.Second)
	s.run(time.Minute)
	checkRecordMatches(t, s.e, "after a restart")
}

// AnswerAway splitting an away stretch keeps both parts in the record.
func TestAnswerAwayPartialKeepsRest(t *testing.T) {
	s := newSim(t, day2, true)
	s.app("calculatorapp.exe", "Calculator")
	s.run(time.Minute)
	s.active = false
	s.run(10 * time.Minute)
	s.active = true
	s.tick(time.Second)
	p := s.last.Prompt
	if p == nil {
		t.Fatal("no prompt")
	}
	// Make the away record longer than the prompt (as when an earlier away stretch merged into it).
	for i := range s.e.Recent {
		if s.e.Recent[i].Bucket == BAway {
			s.e.Recent[i].Ms += 30000
			s.e.book(rec{Ms: 30000, Bucket: BAway}, 1)
			break
		}
	}
	checkRecordMatches(t, s.e, "before")
	if err := s.e.AnswerAway(p.ID, true); err != nil {
		t.Fatal(err)
	}
	checkRecordMatches(t, s.e, "after a partial answer")
}

// #6: every stretch in the record says why it was counted that way.
func TestWhyOnEveryRecord(t *testing.T) {
	s := newSim(t, time.Date(2026, 12, 15, 9, 0, 0, 0, ist), true)
	s.e.SetUIPorts([]int{47615})
	steps := []func(){
		func() { s.chrome("https://claude.ai/artifact/abc", "Trigonometry - NCERT Maths") },
		func() { s.chrome("https://www.youtube.com/watch?v=x", "Funny video") },
		func() { s.chrome("https://www.thehindu.com/opinion/", "Editorial") },
		func() { s.chrome("https://example.com/", "Example") },
		func() { s.chrome("chrome://newtab/", "New Tab") },
		func() { s.chrome("about:blank", ""); s.fg.Title = "" },
		func() { s.chrome("http://127.0.0.1:47615/#today", "Study Guard") },
		func() { s.app("calculatorapp.exe", "Calculator") },
		func() { s.fg = Window{Exe: "explorer.exe", Path: `C:\Windows\explorer.exe`, Title: "Files", Hwnd: 3} },
		func() { s.app("notepad.exe", "notes") },
		func() { s.fg = Window{Hwnd: 4} },                                            // Windows didn't say which program
		func() { s.chrome("https://claude.ai/artifact/abc", "Notes"); s.tabs = nil }, // the extension sees no tab
	}
	for _, f := range steps {
		f()
		s.run(3 * time.Minute)
	}
	// The extension stops: a short grace, then off-task.
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.ext = false
	s.run(time.Minute)
	s.ext = true
	// Away, then "yes, I was studying".
	s.app("calculatorapp.exe", "Calculator")
	s.active = false
	s.run(12 * time.Minute)
	s.active = true
	s.tick(time.Second)
	if p := s.last.Prompt; p != nil {
		s.e.AnswerAway(p.ID, true)
	}
	// Offline study, through its check.
	s.active = false
	s.e.StartOffline("Quant")
	s.run(62 * time.Minute)
	s.e.ConfirmOffline()
	s.run(time.Minute)
	s.e.StopOffline()
	s.active = true
	// Study Guard stops for a while.
	s.beat(s.wall, 5*time.Minute, HBDown)
	s.restart(5 * time.Minute)
	s.run(time.Minute)

	d, _ := s.e.PastDay(s.e.S.Day.Day)
	kinds := map[Bucket]bool{}
	for _, sg := range d.Segments {
		kinds[sg.Bucket] = true
		if strings.TrimSpace(sg.Why) == "" {
			t.Errorf("no WHY: %s %q (%s)", sg.Bucket, sg.Label, sg.Subject)
		}
	}
	for _, b := range []Bucket{BStudy, BEssential, BOffTask, BAway} {
		if !kinds[b] {
			t.Errorf("scenario has no %s time", b)
		}
	}
	// Spot checks of the wording.
	want := map[string]string{"claude.ai": "matches claude.ai/artifact/*", "Away": "no keyboard or mouse for 5 min", "Study Guard": "Study Guard's own window"}
	for _, sg := range d.Segments {
		if w, ok := want[sg.Label]; ok && sg.Bucket != BOffTask && sg.Why != w {
			t.Errorf("%s: WHY %q, want %q", sg.Label, sg.Why, w)
		}
	}
}

// appWindow: Study Guard's own Chrome --app window in front (no " - Google Chrome" in its title).
func (s *sim) appWindow(hwnd uint64, title string) {
	s.fg = Window{Exe: "chrome.exe", Title: title, Hwnd: hwnd, Pid: 900}
	s.tabs = []Tab{{ID: 7, WindowID: 1, URL: "http://127.0.0.1:47615/#offline", Title: title, Active: true, Visible: true}}
}

// #5: starting offline study from the Study Guard window (Chrome --app) doesn't pause the timer.
func TestOfflineNotPausedFromStudyGuardAppWindow(t *testing.T) {
	for _, ext := range []bool{true, false} {
		s := newSim(t, day2, true)
		s.e.SetUIPorts([]int{47615})
		s.ext = ext
		s.e.AppOpened(s.mono)
		s.tick(time.Second)
		s.appWindow(77, "Study Guard")
		s.run(5 * time.Second)
		if err := s.e.StartOffline("Quant"); err != nil {
			t.Fatal(err)
		}
		s.run(3 * time.Minute) // typing and clicking in the Study Guard window
		if s.e.S.Offline.Paused {
			t.Fatalf("ext %v: offline study paused by the Study Guard window", ext)
		}
		if got := s.e.Snap(s.mono).OfflineElapsedSec; got < 179 {
			t.Fatalf("ext %v: offline study counted %d s, want 180", ext, got)
		}
		// Another program pauses it, as before.
		s.app("notepad.exe", "notes")
		s.run(2 * time.Second)
		if !s.e.S.Offline.Paused {
			t.Fatalf("ext %v: using another program didn't pause offline study", ext)
		}
	}
}

// #4: Study Guard's own window is Essential, never "Chrome · Off-task", also before the extension connects
// and long after the window opened.
func TestStudyGuardWindowEssentialWithoutExtension(t *testing.T) {
	s := newSim(t, day2, false)
	s.e.SetUIPorts([]int{47615})
	s.ext = false
	s.e.AppOpened(s.mono)
	s.fg = Window{Exe: "chrome.exe", Title: "127.0.0.1:47615/#setup", Hwnd: 55} // still loading
	s.run(2 * time.Second)
	s.fg.Title = "Setup · Study Guard"
	s.run(10 * time.Minute)
	s.app("notepad.exe", "notes")
	s.run(time.Hour)
	s.fg = Window{Exe: "chrome.exe", Title: "Study Guard", Hwnd: 55}
	s.run(10 * time.Minute)
	if off := s.e.S.Day.Ms[BOffTask]; off != 0 {
		t.Fatalf("Study Guard's window charged %d ms off-task", off)
	}
	if v := s.last.Now; v.Label != "Study Guard" || v.Cat != CatEssential || v.Why != WhyOurs {
		t.Fatalf("verdict %+v", v)
	}
	for _, n := range s.notes {
		if n.Key == "ext-first" || n.Key == "ext" {
			t.Fatalf("extension notice over Study Guard's own window: %+v", n)
		}
	}
}

// What is NOT Study Guard's window: those stay as before.
func TestNotOurWindow(t *testing.T) {
	cases := []struct {
		name   string
		ext    bool
		opened bool
		fg     Window
		url    string
	}{
		// A site titled "Study Guard" in a normal tab: the extension's URL decides.
		{"site titled Study Guard", true, true, Window{Exe: "chrome.exe", Title: "Study Guard", Hwnd: 9}, "https://www.youtube.com/watch?v=x"},
		// Another local page.
		{"other local port", true, false, Window{Exe: "chrome.exe", Title: "Dev server - Google Chrome", Hwnd: 9}, "http://127.0.0.1:8080/"},
		{"our port, not our page", true, false, Window{Exe: "chrome.exe", Title: "api - Google Chrome", Hwnd: 9}, "http://127.0.0.1:47615/api/snap"},
		// Without the extension: a normal tab titled "Study Guard", and an app-like title nobody opened.
		{"normal tab, no extension", false, true, Window{Exe: "chrome.exe", Title: "Study Guard - Google Chrome", Hwnd: 9}, ""},
		{"not opened by us, no extension", false, false, Window{Exe: "chrome.exe", Title: "Study Guard", Hwnd: 9}, ""},
		{"other program titled Study Guard", true, true, Window{Exe: "notepad2.exe", Title: "Study Guard", Hwnd: 9}, ""},
	}
	for _, c := range cases {
		s := newSim(t, day2, true)
		s.e.SetUIPorts([]int{47615})
		s.ext = c.ext
		if c.opened {
			s.e.AppOpened(s.mono)
		}
		s.fg = c.fg
		s.tabs = nil
		if c.url != "" {
			ttl := strings.TrimSuffix(c.fg.Title, " - Google Chrome")
			s.tabs = []Tab{{ID: 1, WindowID: 1, URL: c.url, Title: ttl, Active: true, Visible: true}}
		}
		s.active = false
		s.e.StartOffline("Quant")
		s.active = true
		s.run(3 * time.Second)
		if !s.e.S.Offline.Paused {
			t.Errorf("%s: counted as Study Guard's window (offline study not paused)", c.name)
		}
	}
	// Study Guard's page in a normal Chrome tab, with the extension: ours.
	s := newSim(t, day2, true)
	s.e.SetUIPorts([]int{47615})
	s.chrome("http://127.0.0.1:47615/#today", "Study Guard")
	s.e.StartOffline("Quant")
	s.run(time.Minute)
	if s.e.S.Offline.Paused {
		t.Error("Study Guard's page in a normal tab paused offline study")
	}
}
