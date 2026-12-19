package agent

import (
	"strings"
	"testing"
	"time"

	"studyguard/core"
)

// Round 6: the Paused tooltip's line is short enough that Windows never wraps it to a lone word, and the
// menu's status line says the same.
func TestR6PausedTooltipShort(t *testing.T) {
	lines := strings.Split(TipPaused, "\n")
	if len(lines) != 2 || lines[0] != "Study Guard" || lines[1] != "Paused: another Windows account is using it" {
		t.Fatalf("paused tooltip %q", TipPaused)
	}
	// The round-5 line of 52 characters wrapped; the longest lines that didn't were 50.
	if n := len([]rune(lines[1])); n > 45 {
		t.Errorf("paused line is %d characters", n)
	}
	if got := strings.ReplaceAll(strings.TrimPrefix(TipPaused, "Study Guard\n"), "\n", " · "); got != lines[1] {
		t.Errorf("menu status %q", got)
	}
}

// Round 6: off-task when nothing can be blocked (the practice day, remind mode, over the limit or not) never
// gets the red block icon, and clock times in the tooltip keep a no-break space before AM/PM.
func TestR6TrayNoRedNothingBlocked(t *testing.T) {
	base := core.Snapshot{Now: start, LimitMin: 30, OffUsedMin: 12, OffLeftMin: 18, PassesPerDay: 2, Mode: core.ModeRemind,
		Ms: map[core.Bucket]int64{core.BStudy: 5 * 3600_000}}
	for _, c := range []struct {
		name string
		mod  func(s *core.Snapshot)
	}{
		{"remind, time left", nil},
		{"remind, near", func(s *core.Snapshot) { s.OffUsedMin, s.OffLeftMin = 25, 5 }},
		{"remind, over", func(s *core.Snapshot) { s.OffUsedMin, s.OffLeftMin = 40, 0 }},
		{"practice day", func(s *core.Snapshot) { s.WatchOnly, s.Mode, s.OffUsedMin = true, core.ModeBlock, 61 }},
	} {
		sn := base
		if c.mod != nil {
			c.mod(&sn)
		}
		for _, b := range []core.Bucket{core.BOffTask, core.BEssential, core.BStudy} {
			icon, _ := trayState(core.Action{Bucket: b}, sn, core.BlockInfo{}, ist)
			if strings.HasPrefix(icon, TrayBlock) {
				t.Errorf("%s, %s in front: red block icon %q", c.name, b, icon)
			}
		}
	}
	fu := start.Add(38 * time.Minute)
	sn := base
	sn.Mode, sn.FocusUntil = core.ModeBlock, &fu
	_, tip := trayState(core.Action{Bucket: core.BStudy}, sn, core.BlockInfo{}, ist)
	if !strings.Contains(tip, "until 10:38\u00a0AM") {
		t.Errorf("focus tooltip %q: want the clock time joined to AM by a no-break space", tip)
	}
}
