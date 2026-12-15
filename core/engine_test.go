package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var ist = func() *time.Location {
	l, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		return time.FixedZone("IST", 5*3600+1800)
	}
	return l
}()

type sim struct {
	t      *testing.T
	e      *Engine
	mono   time.Duration
	wall   time.Time
	idle   time.Duration
	active bool // keyboard/mouse in use
	locked bool
	fg     Window
	tabs   []Tab
	audio  []AudioProc
	ext    bool
	beats  []Heartbeat
	store  *FileStore
	boot   string        // Windows boot ID passed to the engine
	since  time.Duration // time since boot, sleep included
	last   Action
	dec    []TabDecision
	notes  []Note
}

func newSim(t *testing.T, start time.Time, enforce bool) *sim {
	dir := t.TempDir()
	fs := &FileStore{Dir: filepath.Join(dir, "data"), AliveDir: filepath.Join(dir, "alive")}
	s := &sim{t: t, wall: start, mono: 100 * time.Second, active: true, ext: true, store: fs, boot: "boot-1", since: time.Hour}
	st := NewState(DayKey(start, 4, ist))
	st.EnforceEarly = enforce
	s.e = NewEngine(st, ist, s.hb, fs)
	s.e.Rand = func() float64 { return 0.5 }
	s.tick(0)
	return s
}

// offsetForTest: the clock offset the engine uses (trusted = Windows clock + offset).
func (e *Engine) offsetForTest() time.Duration {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.offset
}

func (s *sim) hb(from, to time.Time) []Heartbeat {
	var out []Heartbeat
	for _, b := range s.beats {
		if b.T.After(from) && !b.T.After(to) {
			out = append(out, b)
		}
	}
	return out
}

// beat adds the watchdog's heartbeats every 10 s in (from, from+d] with the given agent flag.
func (s *sim) beat(from time.Time, d time.Duration, agent string) {
	for i := time.Duration(1); i*HeartbeatEvery <= d; i++ {
		s.beats = append(s.beats, Heartbeat{T: from.Add(i * HeartbeatEvery), Agent: agent, OffSec: -1})
	}
}

// sleep: the laptop sleeps (or the agent is frozen) for d without a resume signal.
func (s *sim) sleep(d time.Duration) {
	s.mono += d
	s.wall = s.wall.Add(d)
	s.since += d
	s.idle += d
}

// restart: StudyGuard.exe stopped and started again after `down` in the same Windows boot, from the saved state.
func (s *sim) restart(down time.Duration) {
	st := s.e.StateCopy()
	s.wall = s.wall.Add(down)
	s.since += down
	s.idle += down
	s.mono = time.Second
	s.e = NewEngine(&st, ist, s.hb, s.store)
	s.e.Rand = func() float64 { return 0.5 }
	s.tick(0)
}

func (s *sim) chrome(url, title string) {
	s.fg = Window{Exe: "chrome.exe", Title: title + " - Google Chrome", Hwnd: 1}
	s.tabs = []Tab{{ID: 1, WindowID: 1, URL: url, Title: title, Active: true, Visible: true}}
}

func (s *sim) app(exe, title string) { s.fg = Window{Exe: exe, Title: title, Hwnd: 2} }

func (s *sim) tick(d time.Duration) Action {
	s.mono += d
	s.wall = s.wall.Add(d)
	s.since += d
	if s.active {
		s.idle = 0
	} else {
		s.idle += d
	}
	if s.ext && !s.locked {
		fw := 0
		if strings.EqualFold(s.fg.Exe, "chrome.exe") {
			fw = 1
		}
		s.dec = s.e.Browser(BrowserReport{FocusedWindow: fw, Tabs: s.tabs}, s.mono)
	}
	s.last = s.e.Tick(Obs{Mono: s.mono, Wall: s.wall, Locked: s.locked, IdleFor: s.idle, Fg: s.fg, Audio: s.audio, BootID: s.boot, SinceBoot: s.since})
	s.notes = append(s.notes, s.last.Notes...)
	return s.last
}

func (s *sim) run(d time.Duration) {
	for i := time.Duration(0); i < d; i += time.Second {
		s.tick(time.Second)
	}
}

func (s *sim) min(b Bucket) float64 { return float64(s.e.S.Day.Ms[b]) / 60000 }

func near(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if got < want-tol || got > want+tol {
		t.Fatalf("%s: got %.2f, want %.2f (±%.2f)", what, got, want, tol)
	}
}

var day2 = time.Date(2026, 12, 15, 9, 0, 0, 0, ist)

func TestStudyAndOffTask(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Trigonometry - NCERT Maths")
	s.run(10 * time.Minute)
	s.chrome("https://www.youtube.com/watch?v=x", "Funny video")
	s.run(5 * time.Minute)
	s.app("calculatorapp.exe", "Calculator")
	s.run(2 * time.Minute)
	near(t, "study", s.min(BStudy), 10, 0.05)
	near(t, "offtask", s.min(BOffTask), 5, 0.05)
	near(t, "essential", s.min(BEssential), 2, 0.05)
	if s.e.S.Day.SubjectMs["Maths"] < 9*60000 {
		t.Fatalf("subject not guessed: %v", s.e.S.Day.SubjectMs)
	}
}

func TestLimitBlocksAndWatchOnlyDay(t *testing.T) {
	// Install day: nothing is blocked.
	s := newSim(t, day2, false)
	s.chrome("https://www.youtube.com/", "YouTube")
	s.run(40 * time.Minute)
	if s.last.BlockFg || s.dec[0].Do == "block" {
		t.Fatal("blocked on the watch-only day")
	}
	if s.dec[0].Do != "strip" {
		t.Fatalf("want strip, got %+v", s.dec[0])
	}
	// Next day: blocks after 30 minutes.
	s2 := newSim(t, day2, true)
	s2.chrome("https://www.youtube.com/", "YouTube")
	s2.run(29 * time.Minute)
	if s2.dec[0].Do == "block" {
		t.Fatal("blocked too early")
	}
	s2.run(61 * time.Second)
	if s2.dec[0].Do != "block" {
		t.Fatalf("not blocked after the limit: %+v", s2.dec[0])
	}
	// Study sites stay open.
	s2.chrome("https://claude.ai/artifact/abc", "Notes")
	s2.tick(time.Second)
	if s2.dec[0].Do != "ok" || s2.last.BlockFg {
		t.Fatalf("study blocked: %+v %+v", s2.dec[0], s2.last)
	}
	// Off-task programs get the block screen.
	s2.app("vlc.exe", "movie.mkv")
	s2.tick(time.Second)
	if s2.last.BlockFg {
		t.Fatal("blocked in its first second in front (2 s debounce)")
	}
	s2.tick(time.Second)
	if !s2.last.BlockFg || s2.last.Overlay != "block" {
		t.Fatalf("program not blocked: %+v", s2.last)
	}
	found := false
	for _, n := range s2.notes {
		if n.Key == "left10" {
			found = true
		}
	}
	if !found {
		t.Fatal("no 10-minute warning")
	}
}

func TestRemindModeNeverBlocks(t *testing.T) {
	s := newSim(t, day2, true)
	st := s.e.S.Settings.Active
	st.Mode = ModeRemind
	s.e.S.Settings.Active = st // set directly: test of behaviour, not of the edit rules
	s.e.rebuild()
	s.app("vlc.exe", "movie")
	s.run(45 * time.Minute)
	if s.last.BlockFg {
		t.Fatal("remind mode blocked")
	}
}

func TestIdleBecomesAway(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Polity notes")
	s.run(20 * time.Minute)
	s.active = false
	s.run(15 * time.Minute) // first 5 idle minutes are moved back to away
	near(t, "study", s.min(BStudy), 20, 0.05)
	near(t, "away", s.min(BAway), 15, 0.05)
}

func TestStudyVideoWhileIdleStaysStudy(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Lecture")
	s.tabs[0].VideoPlaying, s.tabs[0].Audible = true, true
	s.active = false
	s.run(30 * time.Minute)
	near(t, "study", s.min(BStudy), 30, 0.05)
}

func TestOffTaskSoundBehindStudy(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.tabs = append(s.tabs, Tab{ID: 2, WindowID: 1, URL: "https://www.youtube.com/watch?v=1", Title: "Song", Audible: true})
	s.run(5 * time.Minute)
	near(t, "offtask", s.min(BOffTask), 5, 0.05)
	s.tabs = s.tabs[:1]
	s.audio = []AudioProc{{Key: "spotify", Exe: "spotify.exe", Title: "Spotify"}}
	s.run(31 * time.Minute)
	if len(s.e.muted) == 0 {
		t.Fatal("off-task sound not muted once the limit was used")
	}
	s.audio = nil
	s.tick(time.Second)
}

func TestExtensionMissingAndUnseenWindows(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.ext = false
	s.run(5 * time.Minute)
	near(t, "offtask when the extension is off", s.min(BOffTask), 5, 0.15)
	s.ext = true
	// An Incognito / other-profile window: title doesn't match the focused tab.
	s.fg.Title = "Something else - Google Chrome"
	s.run(5 * time.Minute)
	near(t, "unseen window is off-task", s.min(BOffTask), 10, 0.2)
}

func TestUnknownProgramGrace(t *testing.T) {
	s := newSim(t, day2, true)
	s.fg = Window{Exe: "", Title: "?"}
	s.run(5 * time.Minute)
	near(t, "essential during grace", s.min(BEssential), 2, 0.05)
	near(t, "offtask after", s.min(BOffTask), 3, 0.05)
}

func TestClockChangeDoesNotChangeTotals(t *testing.T) {
	s := newSim(t, day2, true)
	s.app("vlc.exe", "movie")
	s.run(10 * time.Minute)
	s.wall = s.wall.Add(-3 * time.Hour) // set the clock back
	s.run(10 * time.Minute)
	s.wall = s.wall.Add(26 * time.Hour) // and forward past tomorrow's 4 AM
	s.run(10 * time.Minute)
	near(t, "offtask", s.min(BOffTask), 30, 0.1)
	if s.e.S.Day.ClockChanges != 2 {
		t.Fatalf("clock changes: %d", s.e.S.Day.ClockChanges)
	}
	if s.e.S.Day.Day != DayKey(day2, 4, ist) {
		t.Fatal("day changed because of a clock change")
	}
}

func TestGapWithHeartbeatsIsUntracked(t *testing.T) {
	s := newSim(t, day2, true)
	s.app("winword.exe", "doc")
	s.run(time.Minute)
	// The agent was killed for 20 minutes while the service saw the session usable and no agent.
	s.beat(s.wall, 20*time.Minute, HBDown)
	s.restart(20 * time.Minute)
	near(t, "untracked", s.min(BUntracked), 20, 0.2)
	if !s.last.SaveNow {
		t.Fatal("a gap booking didn't ask for an immediate save")
	}
	// Sleep: no heartbeats, nothing counted.
	s.sleep(2 * time.Hour)
	s.tick(time.Second)
	near(t, "untracked after sleep", s.min(BUntracked), 20, 0.2)
	// Locked or at the sign-in screen: not counted either.
	s.beat(s.wall, 10*time.Minute, HBNone)
	s.restart(10 * time.Minute)
	near(t, "untracked after a locked gap", s.min(BUntracked), 20, 0.2)
}

func TestDayRollAndPendingSettings(t *testing.T) {
	s := newSim(t, time.Date(2026, 12, 15, 23, 0, 0, 0, ist), true)
	n := s.e.S.Settings.Active
	n.LimitMin = 60 // looser: waits for tomorrow
	s.e.EditSettings(n)
	if s.e.S.Settings.Active.LimitMin != 30 || s.e.S.Settings.Pending == nil {
		t.Fatal("looser change applied at once")
	}
	n2 := s.e.S.Settings.Chosen()
	n2.PassesPerDay = 1 // stricter: now
	s.e.EditSettings(n2)
	if s.e.S.Settings.Active.PassesPerDay != 1 {
		t.Fatal("stricter change not applied")
	}
	s.app("vlc.exe", "x")
	s.run(5*time.Hour + time.Minute) // past 4 AM
	if s.e.S.Day.Day != "2026-12-16" {
		t.Fatalf("day did not roll: %s", s.e.S.Day.Day)
	}
	if s.e.S.Settings.Active.LimitMin != 60 || s.e.S.Settings.Pending != nil {
		t.Fatal("pending settings not applied on the new day")
	}
	d, ok := s.store.LoadDay("2026-12-15")
	if !ok {
		t.Fatal("old day not archived")
	}
	if d.Ms[BOffTask] < 4*3600000 {
		t.Fatalf("archived totals wrong: %v", d.Ms)
	}
}

func TestPasses(t *testing.T) {
	s := newSim(t, day2, true)
	if _, err := s.e.RequestPass(); err != ErrPassNeeded {
		t.Fatalf("pass allowed when nothing is blocked: %v", err)
	}
	s.app("vlc.exe", "x")
	s.run(31 * time.Minute)
	if _, err := s.e.RequestPass(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.e.ConfirmPass(s.e.PassSentence()); err != ErrPassWait {
		t.Fatalf("wait not enforced: %v", err)
	}
	// Setting the clock forward doesn't shorten the wait.
	s.wall = s.wall.Add(10 * time.Minute)
	s.run(30 * time.Second)
	if _, err := s.e.ConfirmPass(s.e.PassSentence()); err != ErrPassWait {
		t.Fatalf("clock change skipped the wait: %v", err)
	}
	s.run(31 * time.Second)
	if _, err := s.e.ConfirmPass("i am choosing distraction"); err != ErrSentence {
		t.Fatalf("wrong sentence accepted: %v", err)
	}
	if _, err := s.e.ConfirmPass("  I am choosing distraction over IBPS SO. "); err != nil {
		t.Fatal(err)
	}
	s.tick(time.Second)
	if s.last.BlockFg {
		t.Fatal("blocked during a pass")
	}
	s.run(5 * time.Minute)
	if !s.last.BlockFg {
		t.Fatal("not blocked after the pass ended")
	}
	// Second pass, then none left.
	s.e.RequestPass()
	s.run(61 * time.Second)
	if _, err := s.e.ConfirmPass(s.e.PassSentence()); err != nil {
		t.Fatal(err)
	}
	s.run(6 * time.Minute)
	if _, err := s.e.RequestPass(); err != ErrNoPasses {
		t.Fatalf("third pass: %v", err)
	}
}

func TestFocusBlock(t *testing.T) {
	s := newSim(t, day2, true)
	if _, err := s.e.StartFocus(0); err != nil {
		t.Fatal(err)
	}
	s.app("vlc.exe", "x")
	s.run(2 * time.Second) // A5: covered after 2 s in front
	if !s.last.BlockFg {
		t.Fatal("focus block didn't block")
	}
	if _, err := s.e.RequestPass(); err != ErrPassFocus {
		t.Fatalf("pass during focus: %v", err)
	}
	if _, err := s.e.StartFocus(0); err != ErrFocusOn {
		t.Fatal("second focus block started")
	}
	s.run(50 * time.Minute)
	s.app("vlc.exe", "x")
	s.tick(time.Second)
	if s.last.BlockFg && s.e.S.Day.OffUsedMs() < 30*60000 {
		t.Fatal("still blocked after the focus block")
	}
}

func TestNewspaperCap(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://www.thehindu.com/opinion/editorial/x", "Editorial")
	s.run(70 * time.Minute)
	near(t, "study", s.min(BStudy), 60, 0.05)
	near(t, "offtask", s.min(BOffTask), 10, 0.05)
	if s.e.S.Day.SubjectMs["Newspaper"] < 59*60000 {
		t.Fatal("newspaper subject missing")
	}
}

func TestAwayPromptYes(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.run(10 * time.Minute)
	s.active = false
	s.run(20 * time.Minute)
	s.active = true
	a := s.tick(time.Second)
	if a.Prompt == nil {
		t.Fatal("no prompt")
	}
	if err := s.e.AnswerAway(a.Prompt.ID, true); err != nil {
		t.Fatal(err)
	}
	near(t, "study incl. self-reported", s.min(BStudy), 30, 0.1)
	near(t, "away", s.min(BAway), 0, 0.1)
	if s.e.S.Day.SelfMs < 19*60000 {
		t.Fatal("self-reported not marked")
	}
	if err := s.e.AnswerAway(a.Prompt.ID, true); err != ErrPromptGone {
		t.Fatal("answered twice")
	}
}

func TestAwayPromptExpires(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.active = false
	s.run(10 * time.Minute)
	s.active = true
	a := s.tick(time.Second)
	if a.Prompt == nil {
		t.Fatal("no prompt")
	}
	s.run(9 * time.Minute)
	if s.e.Snap(s.mono).Prompt == nil {
		t.Fatal("prompt gone before 10 minutes (A11)")
	}
	s.run(61 * time.Second)
	if err := s.e.AnswerAway(a.Prompt.ID, true); err != ErrPromptGone {
		t.Fatal("late answer accepted")
	}
	// Long absences get no prompt.
	s.active = false
	s.run(50 * time.Minute)
	s.active = true
	if s.tick(time.Second).Prompt != nil {
		t.Fatal("prompt after 50 minutes")
	}
}

func TestOffline(t *testing.T) {
	s := newSim(t, day2, true)
	s.app("studyguard.exe", "Offline study")
	if err := s.e.StartOffline("Reasoning"); err != nil {
		t.Fatal(err)
	}
	s.active = false
	s.run(59 * time.Minute)
	near(t, "offline study", s.min(BStudy), 59, 0.05)
	s.run(5 * time.Minute) // check missed: away
	near(t, "after missed check", s.min(BStudy), 60, 0.05)
	s.e.ConfirmOffline()
	s.run(30 * time.Minute)
	near(t, "after check", s.min(BStudy), 90, 0.1)
	// Using another program pauses the timer and counts normally.
	s.active = true
	s.app("vlc.exe", "movie")
	s.run(2 * time.Minute)
	if !s.e.S.Offline.Paused {
		t.Fatal("offline not paused")
	}
	near(t, "movie off-task", s.min(BOffTask), 2, 0.05)
	s.e.StopOffline()
	// No answer for 75 minutes (check at 60, 15 min to answer): stops by itself.
	s.app("studyguard.exe", "Offline study")
	s.e.StartOffline("GA")
	s.active = false
	s.run(76 * time.Minute)
	if s.e.S.Offline.Active {
		t.Fatal("offline didn't stop")
	}
}

func TestSettingsSetupDayImmediate(t *testing.T) {
	s := newSim(t, day2, false)
	n := s.e.S.Settings.Active
	n.LimitMin = 90
	s.e.EditSettings(n)
	if s.e.S.Settings.Active.LimitMin != 90 {
		t.Fatal("setup day change waited")
	}
}

func TestStoreRoundTripAndBackup(t *testing.T) {
	s := newSim(t, day2, true)
	s.chrome("https://claude.ai/artifact/abc", "Notes")
	s.run(3 * time.Minute)
	if err := s.store.SaveState(s.e.StateCopy()); err != nil {
		t.Fatal(err)
	}
	if err := s.store.SaveState(s.e.StateCopy()); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(s.store.Dir, "state.json"), []byte("{broken"), 0o644)
	st, ok := s.store.LoadState()
	if !ok {
		t.Fatal("backup not used")
	}
	if st.Day.Ms[BStudy] < 2*60000 {
		t.Fatal("lost totals")
	}
	e2 := NewEngine(st, ist, nil, s.store)
	e2.Tick(Obs{Mono: time.Second, Wall: s.wall.Add(time.Second), Fg: s.fg})
	if e2.S.Day.Ms[BStudy] != st.Day.Ms[BStudy] {
		t.Fatal("restart changed totals")
	}
}

func TestHeartbeatFiles(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 12, 15, 23, 59, 0, 0, time.UTC)
	for i := 0; i < 20; i++ {
		if i%2 == 0 {
			AppendHeartbeat(dir, base.Add(time.Duration(i)*10*time.Second)) // a 1.0 watchdog's line
		} else {
			AppendHeartbeatV2(dir, Heartbeat{T: base.Add(time.Duration(i) * 10 * time.Second), Agent: HBUp, OffSec: 120, Day: "2026-12-15"})
		}
	}
	fs := &FileStore{AliveDir: dir}
	got := fs.Heartbeats(base.Add(-time.Second), base.Add(200*time.Second))
	if len(got) != 20 {
		t.Fatalf("got %d heartbeats across midnight", len(got))
	}
	if got[0].Agent != "" || got[0].OffSec != -1 || got[1].Agent != HBUp || got[1].OffSec != 120 || got[1].Day != "2026-12-15" {
		t.Fatalf("parsed %+v %+v", got[0], got[1])
	}
	PruneHeartbeats(dir, base.AddDate(0, 0, 30), 7)
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatal("not pruned")
	}
}
