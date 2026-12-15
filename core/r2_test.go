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
