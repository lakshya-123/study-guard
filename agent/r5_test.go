package agent

import (
	"strings"
	"testing"

	"studyguard/core"
)

// B8, B12 and remind-mode over: essential time has its own neutral icon (never the paused one), the
// practice day a shield, over the limit in remind mode is amber with "nothing is blocked", and every
// duration in the tooltip is written as the screens write it ("1h 13m").
func TestR5TrayStates(t *testing.T) {
	base := core.Snapshot{Now: start, LimitMin: 30, OffUsedMin: 12, OffLeftMin: 18, PassesPerDay: 2, Mode: core.ModeBlock,
		Ms: map[core.Bucket]int64{core.BStudy: 5 * 3600_000}}
	limit := core.BlockInfo{Reason: "limit", EndsText: "until 4 AM"}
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
