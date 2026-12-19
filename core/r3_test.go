package core

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// N3: the two kinds of gap have one name each. "Study Guard was off" is only the uncharged fault time;
// charged time is "Not tracked".
func TestR3GapNames(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.run(time.Minute)
	for i := 0; i < 20; i++ { // 20 stalls of 50 s: 15 min fault, the rest charged
		s.tick(50 * time.Second)
		s.run(10 * time.Second)
	}
	s.beat(s.wall, 20*time.Minute, HBDown)
	s.restart(20 * time.Minute)
	var off, untr int
	for _, r := range s.e.recordSegments() {
		switch r.Bucket {
		case BOff:
			if r.Label != "Locked or asleep" && r.Label != "" {
				off++
				if r.Label != LabelWasOff || !strings.Contains(r.Why, "not charged") {
					t.Errorf("fault record %q / %q", r.Label, r.Why)
				}
			}
		case BUntracked:
			untr++
			if r.Label != LabelNotTracked || strings.Contains(r.Label+r.Why, "was off for") {
				t.Errorf("charged record %q / %q", r.Label, r.Why)
			}
		}
	}
	if off == 0 || untr == 0 {
		t.Fatalf("want both kinds: fault %d, charged %d", off, untr)
	}
	ev := strings.Join(s.e.S.Day.Events, "\n")
	if !strings.Contains(ev, "Not tracked for") || !strings.Contains(ev, "Counted as off-task") {
		t.Errorf("events don't name the charged gap: %s", ev)
	}
	for _, line := range s.e.S.Day.Events {
		if strings.Contains(line, "was off") && !strings.Contains(line, "Not charged") {
			t.Errorf("'was off' used for charged time: %q", line)
		}
		if strings.Contains(line, "not running") {
			t.Errorf("old name: %q", line)
		}
	}
}

func TestR3DisplayName(t *testing.T) {
	for in, want := range map[string]string{
		"vlc.exe": "VLC media player", "VLC.EXE": "VLC media player", "vlc": "VLC media player",
		"CalculatorApp.exe": "Calculator", "calculatorapp": "Calculator", "notepad.exe": "Notepad",
		"explorer.exe": "File Explorer", "msedge.exe": "Microsoft Edge", "chrome.exe": "Google Chrome",
		"WINWORD.EXE": "Word", "excel.exe": "Excel", "POWERPNT.EXE": "PowerPoint", "AcroRd32.exe": "Adobe Acrobat",
		"Acrobat.exe": "Adobe Acrobat", "Code.exe": "Visual Studio Code", "WhatsApp.exe": "WhatsApp",
		"Telegram.exe": "Telegram", "Spotify.exe": "Spotify", "Zoom.exe": "Zoom", "ms-teams.exe": "Microsoft Teams",
		"steam.exe": "Steam", `C:\Program Files\VideoLAN\VLC\vlc.exe`: "VLC media player",
		"anydesk.exe": "Anydesk", "myGame.exe": "MyGame", "ünicode.exe": "Ünicode", "": "", ".exe": ".exe",
	} {
		if got := DisplayName(in); got != want {
			t.Errorf("DisplayName(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"vlc": "VLC media player", "Playing: vlc": "Playing: VLC media player", "calculatorapp": "Calculator",
		"youtube.com": "youtube.com", "notes.pdf": "notes.pdf", "Away": "Away", "Empty tab": "Empty tab",
		"Chrome page: settings": "Chrome page: settings", "Study Guard": "Study Guard", "anydesk": "Anydesk",
		"Offline (self-reported)": "Offline (self-reported)", "": "",
	} {
		if got := DisplayLabel(in); got != want {
			t.Errorf("DisplayLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestR3ClockAndCountdown(t *testing.T) {
	for m, want := range map[int]string{0: "12\u00a0AM", 4 * 60: "4\u00a0AM", 12 * 60: "12\u00a0PM", 21*60 + 27: "9:27\u00a0PM", 9*60 + 5: "9:05\u00a0AM", -60: "11\u00a0PM", 24*60 + 30: "12:30\u00a0AM"} {
		if got := FmtClockMin(m); got != want {
			t.Errorf("FmtClockMin(%d) = %q, want %q", m, got, want)
		}
	}
	if got := FmtClock(time.Date(2026, 12, 18, 4, 0, 0, 0, ist), ist); got != "4\u00a0AM" {
		t.Errorf("FmtClock = %q", got)
	}
	for d, want := range map[time.Duration]string{0: "0:00", 3*time.Minute + 24*time.Second: "3:24", 37*time.Minute + 15*time.Second + 999*time.Millisecond: "37:15",
		59*time.Minute + 59*time.Second: "59:59", time.Hour: "1:00:00", time.Hour + 5*time.Minute + 12*time.Second: "1:05:12", -time.Minute: "0:00", 3*time.Minute + time.Second: "3:01"} {
		if got := FmtCountdown(d); got != want {
			t.Errorf("FmtCountdown(%v) = %q, want %q", d, got, want)
		}
	}
}

// N10: the API lists carry a display name next to each program name; the old fields stay as they were.
func TestR3DisplayFields(t *testing.T) {
	s := newSim(t, day2, true)
	s.app("vlc.exe", "film")
	s.run(3 * time.Minute)
	s.chrome("https://www.youtube.com/watch?v=1", "Video")
	s.run(2 * time.Minute)
	s.app("vlc.exe", "film")
	s.run(time.Minute)
	sn := s.e.Snap(s.mono)
	var found bool
	for _, it := range sn.OffTop {
		if it.Label == "vlc" {
			found = true
			if it.Display != "VLC media player" {
				t.Errorf("off-task top item %+v", it)
			}
		}
		if it.Label == "youtube.com" && it.Display != "youtube.com" {
			t.Errorf("site item %+v", it)
		}
	}
	if !found {
		t.Fatalf("vlc not in the off-task list: %+v", sn.OffTop)
	}
	if sn.Current.Now.Label != "vlc" || sn.Current.Now.Display != "VLC media player" {
		t.Errorf("current %+v", sn.Current.Now)
	}
	tlOK := false
	for _, sg := range sn.Timeline {
		if sg.Label == "vlc" {
			tlOK = sg.Display == "VLC media player"
		}
	}
	if !tlOK {
		t.Errorf("timeline lacks the display name: %+v", sn.Timeline)
	}
	rowOK := false
	for _, r := range s.e.DayReview() {
		if r.Kind == ItemApp && r.Name == "vlc.exe" {
			rowOK = r.Display == "VLC media player"
		}
		if r.Kind == ItemSite && r.Display != r.Name {
			t.Errorf("site row %+v", r)
		}
	}
	if !rowOK {
		t.Errorf("review rows: %+v", s.e.DayReview())
	}
	d, err := s.e.PastDay(sn.Day)
	if err != nil || d.Names["vlc"] != "VLC media player" {
		t.Fatalf("PastDay names %v (%v)", d.Names, err)
	}
	if s.e.S.Day.Names != nil {
		t.Fatal("names must not be saved with the day")
	}
	for _, sg := range s.e.S.Day.Segments {
		if sg.Display != "" {
			t.Fatal("display must not be saved with the day")
		}
	}
	b, _ := json.Marshal(sn)
	for _, f := range []string{`"label":"vlc"`, `"display":"VLC media player"`} {
		if !strings.Contains(string(b), f) {
			t.Errorf("snapshot JSON lacks %s", f)
		}
	}
}
