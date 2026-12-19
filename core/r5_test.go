package core

import (
	"strings"
	"testing"
	"time"
)

// B7: Study Guard's own window is filed as Study Guard (kind "ours"), never as a Chrome row, with the
// reason "Study Guard's own window · always essential" — the Chrome app window, its pages in a tab, the
// extension's pages and studyguard.exe's own windows alike.
func TestR5OwnWindowIsOurs(t *testing.T) {
	s := newSim(t, day2, false)
	s.e.SetUIPorts([]int{47615})
	s.ext = false
	s.e.AppOpened(s.mono)
	s.fg = Window{Exe: "chrome.exe", Title: "Study Guard", Hwnd: 55}
	s.run(3 * time.Minute)
	v := s.last.Now
	if v.Kind != ItemOurs || v.Name != OursItem || v.Cat != CatEssential || v.Why != "Study Guard's own window · always essential" {
		t.Fatalf("own window verdict %+v", v)
	}
	var row *ReviewRow
	rows := s.e.DayReview()
	for i, r := range rows {
		if r.Kind == ItemChrome && r.Name == OursItem {
			t.Fatalf("own window filed as a Chrome row: %+v", r)
		}
		if r.Kind == ItemOurs {
			row = &rows[i]
		}
	}
	if row == nil || row.Name != OursItem || row.Display != "Study Guard" || row.Bucket != BEssential || row.CanMarkStudy {
		t.Fatalf("own window row %+v in %+v", row, rows)
	}
	if err := s.e.MarkSite(OursItem, true, s.wall); err == nil {
		t.Fatal("Study Guard's own window could be marked as study")
	}
	ours := false
	for _, x := range s.e.Snap(s.mono).NoStudyMark {
		if x == ChromeItem {
			t.Fatalf("noStudyMark lists Chrome: %v", s.e.Snap(s.mono).NoStudyMark)
		}
		ours = ours || x == OursItem
	}
	if !ours {
		t.Fatalf("noStudyMark lacks Study Guard: %v", s.e.Snap(s.mono).NoStudyMark)
	}

	c := Classifier{S: DefaultSettings(), UIPorts: []int{47615}}
	for _, v := range []Verdict{
		c.ClassifyURL("http://127.0.0.1:47615/#today", "Today · Study Guard"),
		c.ClassifyURL("chrome-extension://"+ExtensionID+"/block.html", "Blocked"),
		c.ClassifyAppAt("StudyGuard.exe", `C:\Program Files\Study Guard\StudyGuard.exe`, "Remove Study Guard?"),
	} {
		if v.Kind != ItemOurs || v.Name != OursItem || v.Cat != CatEssential || v.Why != WhyOurs {
			t.Errorf("verdict %+v, want Study Guard's own window", v)
		}
	}
}

// B7: a day booked before round 5 (the own window as a Chrome row) shows one "ours" row.
func TestR5OldChromeOwnRowBecomesOurs(t *testing.T) {
	s := newSim(t, day2, false)
	s.e.S.Day.Items[ItemKey(BEssential, ItemChrome, OursItem)] = 120000
	s.e.S.Day.Items[ItemKey(BEssential, ItemOurs, OursItem)] = 60000
	n := 0
	for _, r := range s.e.DayReview() {
		if r.Name == OursItem {
			n++
			if r.Kind != ItemOurs || r.Seconds != 180 {
				t.Fatalf("row %+v, want one ours row of 180 s", r)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d own-window rows, want 1", n)
	}
}

// PDF readers: a PDF from a study folder, or one named after a study subject, counts as study; any other
// PDF does not (unless "any PDF counts as study" is on).
func TestR5PdfReaders(t *testing.T) {
	c := Classifier{S: DefaultSettings(), StudyFiles: map[string]bool{"chapter 4 notes.pdf": true}}
	cases := []struct {
		exe, title string
		study      bool
		subject    string
	}{
		{"SumatraPDF.exe", "Polity notes.pdf - SumatraPDF", true, "GA"},
		{"AcroRd32.exe", "Quant percentage drill.pdf - Adobe Acrobat Reader (64-bit)", true, "Quant"},
		{"sumatrapdf.exe", "chapter 4 notes.pdf - [3/40] - SumatraPDF", true, ""},
		{"Acrobat.exe", "Electricity bill March.pdf - Adobe Acrobat", false, ""},
		{"SumatraPDF.exe", "Holiday photos.pdf - SumatraPDF", false, ""},
		{"SumatraPDF.exe", "SumatraPDF", false, ""},
		{"vlc.exe", "Polity notes.pdf - VLC media player", false, ""}, // not a PDF reader
	}
	for _, k := range cases {
		v := c.ClassifyAppAt(k.exe, "", k.title)
		if (v.Cat == CatStudy) != k.study {
			t.Errorf("%s %q: %+v, want study=%v", k.exe, k.title, v, k.study)
			continue
		}
		if k.subject != "" && v.Subject != k.subject {
			t.Errorf("%q: subject %q, want %q", k.title, v.Subject, k.subject)
		}
		if k.study && strings.TrimSpace(v.Why) == "" {
			t.Errorf("%q: no reason", k.title)
		}
	}
	if got := pdfName("Polity notes.pdf - SumatraPDF"); got != "Polity notes.pdf" {
		t.Errorf("pdfName = %q", got)
	}
	// "Any PDF counts as study" still makes every PDF study.
	c.S.AnyPdfStudy = true
	if v := c.ClassifyAppAt("SumatraPDF.exe", "", "Holiday photos.pdf - SumatraPDF"); v.Cat != CatStudy {
		t.Errorf("any PDF on: %+v", v)
	}
}

// B13: the away question carries the subject studied right before the time away, so a native "Yes" can
// record it in one click; none after General-only or non-study time.
func TestR5AwayPromptSubject(t *testing.T) {
	for _, c := range []struct {
		title, want string
		app         bool
	}{
		{"Profit and loss: quant practice set", "Quant", false},
		{"Untitled notes", "", false}, // General
		{"", "", true},                // an essential program only
	} {
		s := newSim(t, day2, true)
		if c.app {
			s.app("explorer.exe", "Downloads")
		} else {
			s.chrome("https://claude.ai/artifact/abc", c.title)
		}
		s.run(10 * time.Minute)
		s.active = false
		s.run(13 * time.Minute)
		s.active = true
		a := s.tick(time.Second)
		if a.Prompt == nil {
			t.Fatalf("%q: no prompt", c.title)
		}
		if a.Prompt.Subject != c.want {
			t.Errorf("%q: prompt subject %q, want %q", c.title, a.Prompt.Subject, c.want)
		}
		if c.want != "" {
			if err := s.e.AnswerAwaySubject(a.Prompt.ID, true, a.Prompt.Subject); err != nil {
				t.Fatal(err)
			}
			if s.e.S.Day.SubjectMs[c.want] < 22*60000 {
				t.Errorf("%q: %s has %d ms after the yes", c.title, c.want, s.e.S.Day.SubjectMs[c.want])
			}
		}
	}
}

// Over the limit in remind mode, nothing is blocked, and the words say so ("4 min over", "1h 13m over").
func TestR5RemindOverText(t *testing.T) {
	for over, want := range map[int]string{0: "Off-task limit reached · nothing is blocked", 4: "4 min over your off-task limit · nothing is blocked",
		73: "1h 13m over your off-task limit · nothing is blocked"} {
		if got := remindOverText(over); got != want {
			t.Errorf("remindOverText(%d) = %q, want %q", over, got, want)
		}
	}
}
