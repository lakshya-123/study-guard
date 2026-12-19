package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// reviewSums adds a review's rows up per bucket, in ms.
func reviewSums(rows []ReviewRow) map[Bucket]int64 {
	out := map[Bucket]int64{}
	for _, r := range rows {
		out[r.Bucket] += r.Ms
	}
	return out
}

// B15: Review your day lists PDF files (as the Record does) and its rows add up to the day's totals: no
// file time goes missing, so the screen never has to invent an "Other" row or round a site up.
func TestR6ReviewListsFilesAndAddsUp(t *testing.T) {
	s := newSim(t, day2, false)
	s.chrome("https://claude.ai/artifact/abc", "Polity notes · Claude")
	s.run(50*time.Minute + 20*time.Second)
	s.app("SumatraPDF.exe", "Polity notes.pdf - SumatraPDF")
	s.run(12*time.Minute + 10*time.Second)
	s.app("explorer.exe", "Downloads")
	s.run(2 * time.Minute)
	s.chrome("https://www.youtube.com/watch?v=x", "Video - YouTube")
	s.run(3 * time.Minute)
	rows := s.e.DayReview()
	var pdf *ReviewRow
	for i, r := range rows {
		if r.Kind == ItemFile {
			pdf = &rows[i]
		}
		if r.Seconds != r.Ms/1000 {
			t.Errorf("row %+v: seconds aren't ms rounded down", r)
		}
	}
	if pdf == nil {
		t.Fatalf("no PDF row in the review: %+v", rows)
	}
	if pdf.Display != "Polity notes.pdf" || pdf.Bucket != BStudy || pdf.CanMarkStudy || pdf.Ms < 12*60000 {
		t.Errorf("PDF row %+v", *pdf)
	}
	if pdf.Why == "" {
		t.Errorf("PDF row has no reason")
	}
	sums := reviewSums(rows)
	d := s.e.S.Day
	for _, b := range []Bucket{BStudy, BEssential, BOffTask} {
		if sums[b] != d.Ms[b] {
			t.Errorf("%s rows add up to %d ms, the day has %d ms (%+v)", b, sums[b], d.Ms[b], rows)
		}
	}
}

// B15: past ReviewMaxRows rows, the rest of each bucket is one "more" row that keeps the sums.
func TestR6ReviewCapKeepsTotals(t *testing.T) {
	s := newSim(t, day2, false)
	d := &s.e.S.Day
	want := map[Bucket]int64{}
	for i := 0; i < 260; i++ {
		k := ItemKey(BOffTask, ItemSite, fmt.Sprintf("site%03d.example", i))
		d.Items[k] = int64(1000 + i*1500)
		want[BOffTask] += d.Items[k]
	}
	for i := 0; i < 30; i++ {
		k := ItemKey(BStudy, ItemFile, fmt.Sprintf("notes %02d.pdf", i))
		d.Items[k] = int64(500 + i*700) // some under a second: still counted
		want[BStudy] += d.Items[k]
	}
	rows := s.e.DayReview()
	if len(rows) > ReviewMaxRows {
		t.Fatalf("%d rows, want at most %d", len(rows), ReviewMaxRows)
	}
	sums := reviewSums(rows)
	for b, w := range want {
		if sums[b] != w {
			t.Errorf("%s: rows add up to %d ms, want %d", b, sums[b], w)
		}
	}
	more := 0
	for _, r := range rows {
		if r.Kind == ItemMore {
			more++
			if r.Count < 1 || r.CanMarkStudy || r.Name != "" || r.Display != fmt.Sprintf("%d more items", r.Count) {
				t.Errorf("more row %+v", r)
			}
		}
	}
	if more == 0 {
		t.Error("no \"more\" row for the items past the limit")
	}
	// A normal day (a few dozen items) has no "more" row.
	s2 := newSim(t, day2, false)
	for i := 0; i < 40; i++ {
		s2.e.S.Day.Items[ItemKey(BOffTask, ItemSite, fmt.Sprintf("s%02d.example", i))] = 60000
	}
	for _, r := range s2.e.DayReview() {
		if r.Kind == ItemMore {
			t.Fatalf("a 40-item day got a more row: %+v", r)
		}
	}
}

// One reason per item: Review your day gives each row the engine's reason, the same words as the Record's
// stretches of that item; File Explorer is "part of Windows", youtube.com "on your off-task list".
func TestR6OneReasonPerItem(t *testing.T) {
	s := newSim(t, day2, false)
	s.app("explorer.exe", "Downloads")
	s.run(2 * time.Minute)
	s.chrome("https://www.youtube.com/watch?v=x", "Video - YouTube")
	s.run(3 * time.Minute)
	s.chrome("https://en.wikipedia.org/wiki/X", "X - Wikipedia")
	s.run(2 * time.Minute)
	why := map[string]string{}
	for _, r := range s.e.DayReview() {
		why[r.Name] = r.Why
	}
	for name, w := range map[string]string{"explorer.exe": WhyWindows, "youtube.com": WhyOffTaskList, "en.wikipedia.org": WhyNotListed} {
		if why[name] != w {
			t.Errorf("%s: review reason %q, want %q", name, why[name], w)
		}
	}
	if WhyWindows != "part of Windows" || WhyOffTaskList != "on your off-task list" {
		t.Errorf("reason wording changed: %q, %q", WhyWindows, WhyOffTaskList)
	}
	// The Record's stretches give the same words.
	segs := s.e.Snap(s.mono).Timeline
	seen := map[string]string{}
	for _, g := range segs {
		seen[g.Label] = g.Why
	}
	if seen["explorer"] != WhyWindows || seen["youtube.com"] != WhyOffTaskList {
		t.Errorf("record reasons %+v", seen)
	}
	// A day saved before the change: its old wording is shown as today's, in the review and the Record.
	s2 := newSim(t, day2, false)
	k := ItemKey(BEssential, ItemApp, "explorer.exe")
	s2.e.S.Day.Items[k] = 60000
	s2.e.S.Day.Segments = append(s2.e.S.Day.Segments, Segment{Start: s2.wall.Add(-time.Minute), End: s2.wall, Bucket: BEssential, Label: "explorer", Why: "Essential: part of Windows", Ms: 60000})
	k2 := ItemKey(BOffTask, ItemSite, "youtube.com")
	s2.e.S.Day.Items[k2] = 60000
	s2.e.S.Day.ItemWhy[k2] = "on your list as off-task"
	for _, r := range s2.e.DayReview() {
		if r.Name == "explorer.exe" && r.Why != WhyWindows {
			t.Errorf("old explorer reason shown as %q", r.Why)
		}
	}
	if CanonWhy("on your list as off-task") != WhyOffTaskList || CanonWhy("Essential: part of Windows") != WhyWindows {
		t.Error("CanonWhy doesn't map the old wording")
	}
	for _, g := range s2.e.Snap(s2.mono).Timeline {
		if g.Label == "explorer" && g.Why != WhyWindows {
			t.Errorf("old record reason shown as %q", g.Why)
		}
	}
}

// B16: "A PDF named after a subject counts as study" is a setting (pdfNameStudy), on by default and for
// installs from before it; off is stricter and applies at once, on waits for tomorrow (at once on the
// practice day).
func TestR6PdfNameSetting(t *testing.T) {
	if !DefaultSettings().PdfNameStudy {
		t.Fatal("pdfNameStudy is off by default")
	}
	c := Classifier{S: DefaultSettings()}
	if v := c.ClassifyAppAt("SumatraPDF.exe", "", "Polity notes.pdf - SumatraPDF"); v.Cat != CatStudy || v.RuleID != "pdfname" {
		t.Fatalf("on: %+v", v)
	}
	c.S.PdfNameStudy = false
	if v := c.ClassifyAppAt("SumatraPDF.exe", "", "Polity notes.pdf - SumatraPDF"); v.Cat == CatStudy {
		t.Fatalf("off, still study: %+v", v)
	}
	// Folders and "Any PDF" don't depend on it.
	c.S.AnyPdfStudy = true
	if v := c.ClassifyAppAt("SumatraPDF.exe", "", "Polity notes.pdf - SumatraPDF"); v.Cat != CatStudy {
		t.Fatalf("off with any PDF on: %+v", v)
	}

	// JSON without the field (an older saved state, an older page) reads as on.
	var old Settings
	if err := json.Unmarshal([]byte(`{"limitMin":30,"anyPdfStudy":false}`), &old); err != nil || !old.PdfNameStudy {
		t.Fatalf("missing field read as %v (%v)", old.PdfNameStudy, err)
	}
	var off Settings
	if err := json.Unmarshal([]byte(`{"pdfNameStudy":false}`), &off); err != nil || off.PdfNameStudy {
		t.Fatalf("explicit false read as %v (%v)", off.PdfNameStudy, err)
	}
	b, _ := json.Marshal(DefaultSettings())
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if m["pdfNameStudy"] != true {
		t.Fatalf("pdfNameStudy not in the JSON: %s", b)
	}

	// Stricter now, looser tomorrow.
	on := DefaultSettings()
	offS := on
	offS.PdfNameStudy = false
	st := Edit(SettingsState{Active: on}, offS, "2026-12-19", false)
	if st.Active.PdfNameStudy || st.Pending != nil {
		t.Fatalf("switching off waits: %+v pending %v", st.Active.PdfNameStudy, st.Pending)
	}
	st = Edit(st, on, "2026-12-19", false)
	if st.Active.PdfNameStudy || st.Pending == nil || !st.Pending.PdfNameStudy || st.PendingFromDay != "2026-12-20" {
		t.Fatalf("switching on applied at once: active %v pending %+v", st.Active.PdfNameStudy, st.Pending)
	}
	st = Edit(SettingsState{Active: offS}, on, "2026-12-19", true)
	if !st.Active.PdfNameStudy || st.Pending != nil {
		t.Fatal("practice day: switching on didn't apply at once")
	}
}

// B16: a state saved before the setting (no pdfNameStudy in its settings) keeps the PDF-name rule on,
// today's and tomorrow's settings alike.
func TestR6PdfNameSettingOldState(t *testing.T) {
	dir := t.TempDir()
	fs := &FileStore{Dir: dir}
	st := NewState("2026-12-19")
	p := DefaultSettings()
	p.LimitMin = 20
	st.Settings.Pending, st.Settings.PendingFromDay = &p, "2026-12-20"
	b, _ := json.Marshal(st)
	var raw map[string]any
	_ = json.Unmarshal(b, &raw)
	sett := raw["settings"].(map[string]any)
	for _, k := range []string{"active", "pending"} {
		delete(sett[k].(map[string]any), "pdfNameStudy")
	}
	b, _ = json.Marshal(raw)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	got, ok := fs.LoadState()
	if !ok {
		t.Fatal("state didn't load")
	}
	if !got.Settings.Active.PdfNameStudy || got.Settings.Pending == nil || !got.Settings.Pending.PdfNameStudy {
		t.Fatalf("old state: active %v pending %+v", got.Settings.Active.PdfNameStudy, got.Settings.Pending)
	}
}
