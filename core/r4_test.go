package core

import (
	"strings"
	"testing"
	"time"
)

// Round 4, item 6: countdowns have no leading zero on the minutes.
func TestR4CountdownNoLeadingZero(t *testing.T) {
	for d, want := range map[time.Duration]string{
		3*time.Minute + time.Second: "3:01", 57 * time.Second: "0:57", 12*time.Minute + 5*time.Second: "12:05",
		time.Hour + 2*time.Minute + 3*time.Second: "1:02:03",
	} {
		if got := FmtCountdown(d); got != want {
			t.Errorf("FmtCountdown(%v) = %q, want %q", d, got, want)
		}
	}
}

// B1: on the practice day, Chrome time before the extension connects has its own Review row (which can't
// be marked), so the Review adds up to the legend.
func TestR4ReviewListsChromeWithoutExtension(t *testing.T) {
	s := newSim(t, day2, false)
	s.ext = false
	s.app("explorer.exe", "Downloads")
	s.run(90 * time.Second)
	s.fg = Window{Exe: "chrome.exe", Title: "New Tab - Google Chrome", Hwnd: 9}
	s.run(3 * time.Minute)
	rows := s.e.DayReview()
	var sum int64
	var chrome *ReviewRow
	for i, r := range rows {
		sum += r.Seconds
		if r.Kind == ItemChrome && r.Bucket == BOffTask {
			chrome = &rows[i]
		}
	}
	if chrome == nil {
		t.Fatalf("no Chrome row in the Review: %+v", rows)
	}
	if chrome.Display != "Chrome (other pages)" || chrome.Name != ChromeItem || chrome.CanMarkStudy {
		t.Fatalf("Chrome row %+v: want \"Chrome (other pages)\" that can't be marked", *chrome)
	}
	d := s.e.S.Day
	total := (d.Ms[BOffTask] + d.Ms[BEssential] + d.Ms[BStudy]) / 1000
	if sum < total-2 || sum > total {
		t.Fatalf("Review adds up to %d s, the day's study, essential and off-task to %d s (%+v)", sum, total, rows)
	}
	for _, x := range s.e.Snap(s.mono).NoStudyMark {
		if x == ChromeItem {
			t.Fatalf("Chrome's own row leaked into noStudyMark")
		}
	}
	if err := s.e.MarkSite("Chrome", true, s.wall); err == nil {
		t.Fatalf("Chrome itself could be marked as study")
	}
}

// B1: Study Guard's own window has a row too, never markable, and studyguard.exe can never be marked.
func TestR4ReviewOwnWindowNotMarkable(t *testing.T) {
	s := newSim(t, day2, false)
	s.e.SetUIPorts([]int{47615})
	s.ext = false
	s.e.AppOpened(s.mono)
	s.fg = Window{Exe: "chrome.exe", Title: "Study Guard", Hwnd: 55}
	s.run(2 * time.Minute)
	found := false
	for _, r := range s.e.DayReview() {
		if r.Name == OursItem {
			found = true
			if r.CanMarkStudy || r.Bucket != BEssential || r.Display != "Study Guard" {
				t.Fatalf("own window row %+v", r)
			}
		}
	}
	if !found {
		t.Fatalf("no row for Study Guard's own window: %+v", s.e.DayReview())
	}
	if s.e.CanMarkStudy("studyguard.exe") {
		t.Fatalf("studyguard.exe can be marked as study")
	}
}

func titleSum(d DayState, label string) int64 {
	var n int64
	for _, x := range d.Titles {
		if x.Label == label {
			n += x.Ms
		}
	}
	return n
}

// B2: time later moved to Away is taken off the page titles too, so titles never add up to more than
// their site.
func TestR4TitlesLoseTimeMovedToAway(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Profit and loss: 40 practice questions")
	s.run(20 * time.Minute)
	s.active = false // reading on, then walked away: the idle part turns into Away
	s.run(12 * time.Minute)
	s.active = true
	s.run(time.Minute)
	d := s.e.S.Day
	site := d.StudyTop["claude.ai"]
	if site == 0 {
		for k, v := range d.StudyTop {
			t.Logf("study top %q %d", k, v)
		}
		t.Fatal("no claude.ai study time")
	}
	titles := titleSum(d, "claude.ai")
	if titles == 0 {
		t.Fatalf("no titles logged: %+v", d.Titles)
	}
	if titles > site {
		t.Fatalf("titles %d ms > claude.ai %d ms after time moved to Away", titles, site)
	}
	if d.Ms[BAway] == 0 {
		t.Fatalf("nothing moved to Away")
	}
	if titles < site-2000 {
		t.Fatalf("titles %d ms, claude.ai %d ms: titles lost more than was moved", titles, site)
	}
}

func TestR4BookTitleDropsEmpty(t *testing.T) {
	var d DayState
	bookTitle(&d, "claude.ai", "A", 5000)
	bookTitle(&d, "claude.ai", "A", -5000)
	bookTitle(&d, "claude.ai", "B", -10) // nothing to take back: no negative entry
	if len(d.Titles) != 0 {
		t.Fatalf("titles %+v, want none", d.Titles)
	}
}

// B5: one reason for Not tracked in every Go text.
func TestR4NotTrackedOneReason(t *testing.T) {
	if !strings.Contains(LabelNotTracked, "wasn't running") || strings.Contains(LabelNotTracked, "couldn't see") {
		t.Fatalf("label %q", LabelNotTracked)
	}
	if DisplayLabel(legacyNotTracked) != LabelNotTracked {
		t.Fatalf("old saved label shows as %q", DisplayLabel(legacyNotTracked))
	}
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.run(time.Minute)
	for i := 0; i < 20; i++ {
		s.tick(50 * time.Second)
		s.run(10 * time.Second)
	}
	s.beat(s.wall, 20*time.Minute, HBDown)
	s.restart(20 * time.Minute)
	n := 0
	for _, r := range s.e.recordSegments() {
		if r.Bucket == BUntracked {
			n++
			if !strings.Contains(r.Why, NotTrackedWhy) || strings.Contains(r.Why, "couldn't see") {
				t.Errorf("Not tracked reason %q", r.Why)
			}
		}
	}
	if n == 0 {
		t.Fatal("no Not tracked time made")
	}
	for _, ev := range s.e.S.Day.Events {
		if strings.Contains(ev, "couldn't see") {
			t.Errorf("event with the other reason: %q", ev)
		}
	}
}

// Item 10: "Yes, I was studying" can carry a subject, recorded as offline study's subject is.
func TestR4AwaySubject(t *testing.T) {
	away := func(t *testing.T) (*sim, int64) {
		s := newSim(t, day2, true)
		s.app("calculatorapp.exe", "Calculator")
		s.run(time.Minute)
		s.active = false
		s.run(10 * time.Minute)
		s.active = true
		s.tick(time.Second)
		if s.last.Prompt == nil {
			t.Fatal("no prompt")
		}
		return s, s.last.Prompt.ID
	}
	s, id := away(t)
	if err := s.e.AnswerAwaySubject(id, true, "  quant "); err != nil {
		t.Fatal(err)
	}
	if got := s.e.S.Day.SubjectMs["Quant"]; got < 9*60000 {
		t.Fatalf("Quant got %d ms, want the away time", got)
	}
	if _, ok := s.e.S.Day.SubjectMs[SelfSubject]; ok {
		t.Fatalf("a chosen subject still counted under %q", SelfSubject)
	}
	checkRecordMatches(t, s.e, "after a yes with a subject")

	s, id = away(t)
	if err := s.e.AnswerAwaySubject(id, true, "Static GK flashcards"); err != nil {
		t.Fatal(err)
	}
	if s.e.S.Day.SubjectMs["Static GK flashcards"] == 0 {
		t.Fatalf("free-text subject not recorded: %+v", s.e.S.Day.SubjectMs)
	}

	s, id = away(t)
	if err := s.e.AnswerAwaySubject(id, true, strings.Repeat("x", 41)); err != ErrSubjectLong {
		t.Fatalf("41 characters: %v", err)
	}
	if err := s.e.AnswerAwaySubject(id, true, "bad\x07bell"); err == nil {
		t.Fatal("control character accepted")
	}
	if s.e.Snap(s.mono).Prompt == nil {
		t.Fatal("a refused subject used up the question")
	}
	if err := s.e.AnswerAwaySubject(id, true, strings.Repeat("ü", 40)); err != nil {
		t.Fatalf("40 characters refused: %v", err)
	}

	s, id = away(t)
	if err := s.e.AnswerAwaySubject(id, true, ""); err != nil {
		t.Fatal(err)
	}
	if s.e.S.Day.SubjectMs[SelfSubject] == 0 {
		t.Fatal("no subject: want the old self-reported subject")
	}
	s, id = away(t)
	if err := s.e.AnswerAwaySubject(id, false, strings.Repeat("x", 99)); err != nil {
		t.Fatalf("a No with a subject: %v", err)
	}
}
