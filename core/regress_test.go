package core

// Regression tests from the 1.0 review (QA's adversarial suite and the engineering review), ported to the
// 1.1 engine. Where PLAN.md changed the expected behaviour, the test says so.

import (
	"testing"
	"time"
)

func blocked(s *sim) bool { on, _ := s.e.blocking(s.e.trusted); return on }

// restartIn: like s.restart, but Windows now reports another time zone (a zone change, or a reboot).
// newBoot starts a new Windows boot, where the saved clock anchor no longer applies.
func restartIn(s *sim, loc *time.Location, down time.Duration, newBoot bool) {
	st := s.e.StateCopy()
	s.wall = s.wall.Add(down)
	s.idle += down
	if newBoot {
		s.boot += "x"
		s.since = 30 * time.Second
	} else {
		s.since += down
	}
	s.mono = time.Second
	s.e = NewEngine(&st, loc, s.hb, s.store)
	s.e.Rand = func() float64 { return 0.5 }
	s.tick(0)
}

// QA 1. Clock moved forward while running, then StudyGuard.exe is killed and restarted by the watchdog in
// the same Windows boot: the saved anchor keeps the trusted time, so no new day and the block stays.
func TestRegressClockForwardThenRestart(t *testing.T) {
	s := newSim(t, time.Date(2026, 12, 15, 21, 0, 0, 0, ist), true)
	s.app("vlc.exe", "movie")
	s.run(31 * time.Minute)
	if !blocked(s) {
		t.Fatal("precondition: should be blocked")
	}
	day := s.e.S.Day.Day
	s.wall = s.wall.Add(8 * time.Hour) // clock set to 5:31 AM tomorrow
	s.run(10 * time.Second)
	if s.e.S.Day.Day != day {
		t.Fatal("precondition: running engine should ignore the change")
	}
	s.restart(40 * time.Second)
	s.run(5 * time.Second)
	if s.e.S.Day.Day != day {
		t.Errorf("clock-forward + restart started a new day %s (was %s)", s.e.S.Day.Day, day)
	}
	if !blocked(s) {
		t.Errorf("clock-forward + restart lifted the block: off-task used %d ms", s.e.S.Day.OffUsedMs())
	}
}

// A3: the clock is moved forward while Study Guard is stopped (killed), then it starts again in the same boot.
func TestRegressClockForwardWhileStopped(t *testing.T) {
	s := newSim(t, time.Date(2026, 12, 15, 21, 0, 0, 0, ist), true)
	s.app("vlc.exe", "movie")
	s.run(31 * time.Minute)
	day := s.e.S.Day.Day
	st := s.e.StateCopy()
	s.wall = s.wall.Add(8*time.Hour + time.Minute) // killed, clock moved, a minute later started again
	s.since += time.Minute
	s.mono = time.Second
	s.e = NewEngine(&st, ist, s.hb, s.store)
	s.tick(0)
	s.run(5 * time.Second)
	if s.e.S.Day.Day != day || !blocked(s) {
		t.Errorf("clock moved while stopped: day %s (was %s), blocked=%v", s.e.S.Day.Day, day, blocked(s))
	}
	if s.e.S.Day.ClockChanges == 0 {
		t.Error("the clock change while stopped wasn't recorded")
	}
}

// Without a boot ID (the agent can't read it) the Windows clock is taken as it is: 1.0 behaviour (PLAN A3).
func TestRegressNoBootIDKeepsOldBehaviour(t *testing.T) {
	s := newSim(t, time.Date(2026, 12, 15, 21, 0, 0, 0, ist), true)
	s.boot = ""
	s.app("vlc.exe", "movie")
	s.run(time.Minute)
	st := s.e.StateCopy()
	s.wall = s.wall.Add(2 * time.Hour)
	s.mono = time.Second
	s.e = NewEngine(&st, ist, s.hb, s.store)
	s.tick(0)
	if d := s.e.Trusted().Sub(s.wall); d > time.Second || d < -time.Second {
		t.Errorf("without a boot ID trusted time is %s off the Windows clock", d)
	}
}

// QA 2. Time zone changed in Windows, then a restart: the zone of the study day stays until the next day.
func TestRegressTimeZoneChangeThenRestart(t *testing.T) {
	s := newSim(t, time.Date(2026, 12, 15, 20, 0, 0, 0, ist), true)
	s.app("vlc.exe", "movie")
	s.run(31 * time.Minute)
	day := s.e.S.Day.Day
	kiribati := time.FixedZone("UTC+14", 14*3600) // 20:31 IST = 05:01 next day in UTC+14
	restartIn(s, kiribati, 40*time.Second, false)
	s.run(5 * time.Second)
	if s.e.S.Day.Day != day || !blocked(s) {
		t.Errorf("time zone change + restart: day %s (was %s), blocked=%v", s.e.S.Day.Day, day, blocked(s))
	}
	// Even after a reboot (no anchor), the frozen zone keeps the day.
	restartIn(s, kiribati, time.Minute, true)
	s.run(5 * time.Second)
	if s.e.S.Day.Day != day {
		t.Errorf("time zone change + reboot: day %s (was %s)", s.e.S.Day.Day, day)
	}
	// The new zone applies from the next day start, in the old zone: 4 AM IST.
	s.run(8 * time.Hour)
	if s.e.S.Day.Day == day {
		t.Errorf("still on %s after the next day start", day)
	}
}

// QA 3. A one-time forward clock error that NTP then corrects. Changed for 1.1: within the same Windows boot
// the anchor keeps the time Study Guard trusted (it can't tell a correction from a change made to cheat);
// after a reboot the Windows clock is taken again. QA's test restarted without boot information, which
// stands for a new boot here.
func TestRegressForwardClockErrorForgottenAfterReboot(t *testing.T) {
	real := time.Date(2026, 12, 15, 9, 0, 0, 0, ist)
	s := newSim(t, real.Add(5*time.Hour+30*time.Minute), true) // boots 5h30 ahead
	s.app("explorer.exe", "x")
	s.run(2 * time.Minute)
	s.wall = s.wall.Add(-(5*time.Hour + 30*time.Minute)) // NTP fixes the clock
	s.run(2 * time.Minute)
	restartIn(s, ist, 72*time.Hour, true) // three days later, after a reboot
	s.run(2 * time.Second)
	if skew := s.e.trusted.Sub(s.wall); skew > time.Minute {
		t.Errorf("trusted time is still %s ahead of the corrected clock three days later", skew.Round(time.Minute))
	}
}

// QA 4. Idle exactly at the 5:00 mark.
func TestRegressIdleExactlyFiveMinutes(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Polity notes")
	s.run(10 * time.Minute)
	s.active = false
	s.run(5*time.Minute - time.Second)
	if s.last.Bucket != BStudy {
		t.Fatalf("away before 5:00: %s", s.last.Bucket)
	}
	s.run(time.Second)
	if s.last.Bucket != BAway {
		t.Fatalf("not away at exactly 5:00: %s", s.last.Bucket)
	}
	near(t, "study", s.min(BStudy), 10, 0.02)
	near(t, "away", s.min(BAway), 5, 0.02)
}

// QA 5. Limit exactly 30:00 (the block comes after the 2 s debounce from when the program came to front).
func TestRegressLimitExactly30(t *testing.T) {
	s := newSim(t, day2, true)
	s.app("vlc.exe", "movie")
	s.run(30*time.Minute - time.Second)
	if s.last.BlockFg {
		t.Fatalf("blocked at %d ms", s.e.S.Day.OffUsedMs())
	}
	s.run(time.Second)
	if s.e.S.Day.OffUsedMs() != 30*60000 {
		t.Fatalf("used %d", s.e.S.Day.OffUsedMs())
	}
	if !s.last.BlockFg {
		t.Fatal("not blocked at exactly 30:00")
	}
}

// QA 6. Sleep across 4 AM: books split, nothing lost.
func TestRegressSleepAcross4AM(t *testing.T) {
	s := newSim(t, time.Date(2026, 12, 16, 3, 40, 0, 0, ist), true)
	s.chrome("https://claude.ai/artifact/abc", "Maths")
	s.run(10 * time.Minute) // to 3:50
	s.sleep(30 * time.Minute)
	s.active = true
	s.run(10 * time.Minute)
	old, ok := s.store.LoadDay("2026-12-15")
	if !ok {
		t.Fatal("old day not archived")
	}
	near(t, "old day study", float64(old.Ms[BStudy])/60000, 10, 0.05)
	near(t, "new day study", s.min(BStudy), 10, 0.05)
	if s.e.S.Day.Ms[BUntracked] != 0 || old.Ms[BUntracked] != 0 {
		t.Fatal("sleep booked as untracked")
	}
}

// QA 7. Dozing off just before 4 AM: the idle minutes before 4 AM move to away in the archived day too.
func TestRegressIdleStartsBefore4AM(t *testing.T) {
	s := newSim(t, time.Date(2026, 12, 16, 3, 30, 0, 0, ist), true)
	s.chrome("https://claude.ai/artifact/abc", "Maths")
	s.run(27 * time.Minute) // last input 3:57
	s.active = false
	s.run(10 * time.Minute) // away detected at 4:02
	old, _ := s.store.LoadDay("2026-12-15")
	near(t, "old day study (idle 3:57-4:00 should be away)", float64(old.Ms[BStudy])/60000, 27, 0.1)
	near(t, "old day away", float64(old.Ms[BAway])/60000, 3, 0.1)
	var tl int64
	for _, sg := range old.Segments {
		if sg.Bucket == BStudy {
			tl += sg.End.Sub(sg.Start).Milliseconds()
		}
	}
	near(t, "old day timeline study", float64(tl)/60000, 27, 0.1)
}

// QA 8. A study lecture watched hands-off stays study when it ends (A2).
func TestRegressLectureEndsAfterIdleViewing(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Quant lecture")
	s.tabs[0].VideoPlaying, s.tabs[0].Audible = true, true
	s.active = false
	s.run(30 * time.Minute)
	near(t, "study while playing", s.min(BStudy), 30, 0.05)
	s.tabs[0].VideoPlaying, s.tabs[0].Audible = false, false // lecture ends
	s.run(2 * time.Second)
	near(t, "study after the lecture ended", s.min(BStudy), 30, 0.1)
	s.run(10 * time.Minute)
	near(t, "study after the lecture ended and he left", s.min(BStudy), 30, 0.1)
	near(t, "away after the lecture", s.min(BAway), 10, 0.1)
}

// QA 9. Same, when the extension stops reporting mid-video.
func TestRegressExtensionStopsMidVideo(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Quant lecture")
	s.tabs[0].VideoPlaying, s.tabs[0].Audible = true, true
	s.active = false
	s.run(20 * time.Minute)
	s.ext = false
	s.run(10 * time.Second)
	near(t, "study kept after the extension went quiet", s.min(BStudy), 20, 0.2)
}

// QA 10. Past the limit, opening Chrome on a study page: the 6 s grace (A4) lets the first report arrive.
func TestRegressChromeOpenedPastLimitIsNotMinimized(t *testing.T) {
	s := newSim(t, day2, true)
	s.app("vlc.exe", "movie")
	s.run(31 * time.Minute)
	s.app("explorer.exe", "Files")
	s.ext = false // Chrome closed: no reports
	s.run(time.Minute)
	s.chrome("https://claude.ai/artifact/abc", "NCERT Maths")
	a := s.tick(time.Second)
	if a.BlockFg {
		t.Errorf("Chrome minimized and covered on start-up while opening a study page (reason %q, why %q)", a.BlockReason, a.Now.Why)
	}
	s.tick(time.Second)
	s.ext = true
	s.run(5 * time.Second)
	if s.last.BlockFg || s.last.Bucket != BStudy {
		t.Errorf("after the first report: %+v", s.last)
	}
}

// QA 11. Two Chrome profiles both with the extension: the one with focus keeps its tab.
func TestRegressTwoReportersInterleave(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "NCERT Maths")
	s.ext = false // drive reports by hand
	for i := 0; i < 600; i++ {
		s.e.Browser(BrowserReport{FocusedWindow: 1, Tabs: s.tabs}, s.mono)
		if i%2 == 1 {
			s.e.Browser(BrowserReport{FocusedWindow: 0, Tabs: []Tab{{ID: 50, WindowID: 7, URL: "https://www.google.com/", Title: "Google", Active: true}}}, s.mono)
		}
		s.tick(time.Second)
	}
	near(t, "study with two reporting profiles", s.min(BStudy), 10, 0.2)
}

// QA 12. Muted off-task video in picture-in-picture while a study page is in front. Changed for 1.1:
// per A8 the extension reports a PiP video as visible, so the test sends Visible: true.
func TestRegressMutedPictureInPicture(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.tabs = append(s.tabs, Tab{ID: 2, WindowID: 1, URL: "https://www.youtube.com/watch?v=cricket", Title: "Live cricket", VideoPlaying: true, Visible: true})
	s.run(5 * time.Minute)
	near(t, "offtask for muted PiP", s.min(BOffTask), 5, 0.1)
}

// QA 13. Newspaper cap reset by deleting and re-adding the same rule in one save (A7).
func TestRegressCapResetByReAdd(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://www.thehindu.com/opinion/editorial/x", "Editorial")
	s.run(61 * time.Minute)
	n := s.e.S.Settings.Chosen()
	rules := []Rule{}
	for _, r := range n.Rules {
		if r.ID == "thehindu" {
			r.ID = "" // what the UI's "Add site" row sends
		}
		rules = append(rules, r)
	}
	n.Rules = rules
	s.e.EditSettings(n)
	before := s.min(BStudy)
	s.run(5 * time.Minute)
	near(t, "extra newspaper study after re-adding the rule", s.min(BStudy)-before, 0, 0.05)
}

// QA 14. Removing an off-task override that sits inside a broader study rule waits until tomorrow (A7).
func TestRegressRemovingOverrideWaits(t *testing.T) {
	s := newSim(t, day2, false) // setup day: everything applies now
	n := s.e.S.Settings.Chosen()
	n.Rules = append(n.Rules,
		Rule{ID: "wiki", Kind: KindSite, Pattern: "*.wikipedia.org/*", Cat: CatStudy, Enabled: true},
		Rule{ID: "wiki-cricket", Kind: KindSite, Pattern: "*.wikipedia.org/wiki/cricket*", Cat: CatOffTask, Enabled: true})
	s.e.EditSettings(n)
	s.e.EnforceNow()
	s.e.S.InstallDay = "2000-01-01" // not the setup day any more
	s.e.S.InstalledAt = time.Time{}
	for _, disable := range []bool{false, true} {
		n2 := s.e.S.Settings.Active
		keep := []Rule{}
		for _, r := range n2.Rules {
			if r.ID == "wiki-cricket" {
				if !disable {
					continue
				}
				r.Enabled = false
			}
			keep = append(keep, r)
		}
		n2.Rules = keep
		s.e.EditSettings(n2)
		if v := s.e.cls.ClassifyURL("https://en.wikipedia.org/wiki/Cricket_World_Cup", "Cricket"); v.Cat != CatOffTask {
			t.Errorf("disable=%v: removing an off-task override applied at once: cricket page is now %s", disable, v.Cat)
		}
		if s.e.S.Settings.Pending == nil {
			t.Errorf("disable=%v: the change wasn't kept for tomorrow", disable)
		}
	}
}

// QA 15. Settings change during a focus block: switching to remind mode must not end blocking today.
func TestRegressSettingsLooserDuringFocus(t *testing.T) {
	s := newSim(t, day2, true)
	s.e.StartFocus(50)
	n := s.e.S.Settings.Chosen()
	n.Mode = ModeRemind
	n.LimitMin = 240
	s.e.EditSettings(n)
	s.app("vlc.exe", "x")
	s.tick(time.Second)
	s.tick(time.Second) // 2 s debounce
	if !s.last.BlockFg {
		t.Fatal("looser settings ended the focus block")
	}
}

// QA 16. Pass then focus: the focus block wins at once and the pass doesn't come back.
func TestRegressPassThenFocus(t *testing.T) {
	s := newSim(t, day2, true)
	s.app("vlc.exe", "x")
	s.run(31 * time.Minute)
	s.e.RequestPass()
	s.run(61 * time.Second)
	if _, err := s.e.ConfirmPass(s.e.PassSentence()); err != nil {
		t.Fatal(err)
	}
	s.tick(time.Second)
	if s.last.BlockFg {
		t.Fatal("blocked in pass")
	}
	s.e.StartFocus(10)
	s.tick(time.Second)
	if !s.last.BlockFg || s.last.BlockReason != "focus" {
		t.Fatalf("focus didn't override the pass: %+v", s.last)
	}
	s.run(11 * time.Minute)
	if !s.last.BlockFg || s.last.BlockReason != "limit" {
		t.Fatalf("after focus: %+v", s.last)
	}
}

// QA 17. A 1-second pop-up from an off-task program past the limit isn't covered (A5 debounce).
func TestRegressOneSecondPopupPastLimit(t *testing.T) {
	s := newSim(t, day2, true)
	s.app("vlc.exe", "x")
	s.run(31 * time.Minute)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.run(10 * time.Second)
	s.app("onedrive.exe", "OneDrive")
	if a := s.tick(time.Second); a.BlockFg {
		t.Errorf("1-second pop-up triggered minimize + full-screen block")
	}
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	if a := s.tick(time.Second); a.BlockFg {
		t.Errorf("blocked back on the study page")
	}
	// A real off-task program staying in front is still covered after 2 s.
	s.app("vlc.exe", "x")
	s.tick(time.Second)
	s.tick(time.Second)
	if !s.last.BlockFg {
		t.Error("an off-task program in front for 2 s wasn't covered")
	}
}

// QA 18. chrome://dino (the built-in game) isn't essential; only the listed chrome:// pages are.
func TestRegressChromeDinoIsNotEssential(t *testing.T) {
	c := Classifier{S: DefaultSettings()}
	if v := c.ClassifyURL("chrome://dino/", "chrome://dino"); v.Cat == CatEssential {
		t.Errorf("chrome://dino counts as %s: an unlimited game", v.Cat)
	}
	for _, u := range []string{"chrome://newtab/", "chrome://downloads/", "chrome://settings/privacy", "chrome://extensions/"} {
		if v := c.ClassifyURL(u, ""); v.Cat != CatEssential {
			t.Errorf("%s is %s, want essential", u, v.Cat)
		}
	}
}

// QA 19. An empty tab title never matches a Chrome window title (B1).
func TestRegressEmptyTabTitleMatchesNothing(t *testing.T) {
	if ChromeTitleMatches("YouTube - Google Chrome", "") {
		t.Errorf("an empty tab title matches any Chrome window")
	}
}

// QA 20. A 6 s stall of the agent while studying isn't charged against the limit (A1): it is our fault,
// counted as not tracked within the daily allowance.
func TestRegressSixSecondStallNotCharged(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.run(time.Minute)
	s.beats = append(s.beats, Heartbeat{T: s.wall.Add(3 * time.Second), Agent: HBUp, OffSec: -1})
	s.sleep(6 * time.Second)
	s.idle = 0
	s.tick(0)
	if u := s.e.S.Day.Ms[BUntracked]; u > 0 {
		t.Errorf("a 6 s stall while studying booked %d ms untracked (counts against the 30 min)", u)
	}
	if f := s.e.S.Day.FaultMs; f < 5000 || f > 7000 {
		t.Errorf("stall fault time %d ms, want about 6 s", f)
	}
}

// QA 21. Changed for 1.1: hand-editing state.json is not prevented (B3 deferred the mirror; he's admin),
// but the off-task minutes used today come back from the watchdog's heartbeat copies on the next start.
func TestRegressStateFileEditRestoresOffTaskUsed(t *testing.T) {
	s := newSim(t, day2, true)
	s.app("vlc.exe", "x")
	s.run(31 * time.Minute)
	day := s.e.S.Day.Day
	used := s.e.S.Day.OffUsedMs() / 1000
	s.beats = append(s.beats, Heartbeat{T: s.wall.Add(-5 * time.Second), Agent: HBUp, OffSec: int(used), Day: day})
	st := s.e.StateCopy()
	st.Day.Ms[BOffTask] = 0 // the edit
	if err := s.store.SaveState(st); err != nil {
		t.Fatal(err)
	}
	loaded, ok := s.store.LoadState()
	if !ok {
		t.Fatal("load")
	}
	s.mono = time.Second
	s.e = NewEngine(loaded, ist, s.hb, s.store)
	s.tick(0)
	s.tick(time.Second)
	s.tick(time.Second)
	if !s.last.BlockFg {
		t.Errorf("hand-edited state.json lifted the block (off-task used now %d ms)", s.e.S.Day.OffUsedMs())
	}
	if s.e.S.Day.OffUsedMs() < used*1000 {
		t.Errorf("off-task used %d ms, want at least %d", s.e.S.Day.OffUsedMs(), used*1000)
	}
}

// QA 22. Lock screen and resume flag.
func TestRegressLockAndResume(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.run(time.Minute)
	s.locked = true
	s.audio = []AudioProc{{Key: "sp", Exe: "spotify.exe"}}
	s.run(10 * time.Minute)
	s.locked, s.audio = false, nil
	near(t, "study", s.min(BStudy), 1, 0.02)
	near(t, "offtask while locked", s.min(BOffTask), 0, 0.02)
	s.wall = s.wall.Add(2 * time.Hour)
	s.since += 2 * time.Hour
	s.mono += time.Second
	s.last = s.e.Tick(Obs{Mono: s.mono, Wall: s.wall, Resumed: true, Fg: s.fg, BootID: s.boot, SinceBoot: s.since})
	if s.e.S.Day.ClockChanges != 0 {
		t.Errorf("a resume was booked as a clock change")
	}
	near(t, "study after resume", s.min(BStudy), 1, 0.05)
}

// Engineering review: a 20-second stall of the agent's own loop (no sleep, no restart) while the watchdog
// heartbeats isn't charged as untracked.
func TestRegressStallNotUntracked(t *testing.T) {
	s := newSim(t, time.Date(2026, 12, 15, 10, 0, 0, 0, ist), true)
	s.chrome("https://claude.ai/artifacts/x", "NCERT notes")
	s.run(time.Minute)
	s.beat(s.wall, 20*time.Second, HBUp)
	s.tick(20 * time.Second)
	if s.e.S.Day.Ms[BUntracked] > 0 {
		t.Errorf("stall of a running agent booked %d ms untracked (off-task)", s.e.S.Day.Ms[BUntracked])
	}
	near(t, "fault", float64(s.e.S.Day.FaultMs)/60000, 20.0/60, 0.02)
}

// Engineering review: the wall clock is set forward 10 h while the agent runs; the agent restarts 2 h later in
// the same boot. Changed for 1.1: the restart now passes the boot hint (PLAN A3), so the heartbeats written
// with the skewed clock are mapped back and nothing is booked twice.
func TestRegressClockForwardThenRestartNoDoubleBooking(t *testing.T) {
	s := newSim(t, time.Date(2026, 12, 15, 10, 0, 0, 0, ist), true)
	s.chrome("https://claude.ai/artifacts/x", "NCERT notes")
	s.tick(time.Second)
	s.wall = s.wall.Add(10 * time.Hour)
	s.tick(time.Second)
	for i := 0; i < 720; i++ { // 2 h, the watchdog beats every 10 s with the skewed clock
		s.beat(s.wall, 10*time.Second, HBUp)
		for j := 0; j < 10; j++ {
			s.tick(time.Second)
		}
	}
	tot := func() int64 {
		var n int64
		for _, v := range s.e.S.Day.Ms {
			n += v
		}
		return n
	}
	before := tot()
	s.restart(time.Second)
	if s.e.S.Day.Ms[BUntracked] > 0 {
		t.Errorf("restart after a clock change booked %v untracked on top of time already counted", time.Duration(s.e.S.Day.Ms[BUntracked])*time.Millisecond)
	}
	if d := tot() - before; d > 3000 {
		t.Errorf("restart added %d ms", d)
	}
}
