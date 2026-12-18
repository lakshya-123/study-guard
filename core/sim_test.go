package core

import (
	"math/rand"
	"os"
	"strconv"
	"testing"
	"time"
)

// TestRandomDays drives the engine with random use, clock changes, sleeps, crashes and button presses,
// and checks that the books always balance. SG_SIM_SEEDS raises the number of runs.
func TestRandomDays(t *testing.T) {
	seeds := 40
	if v, err := strconv.Atoi(os.Getenv("SG_SIM_SEEDS")); err == nil && v > 0 {
		seeds = v
	}
	urls := []struct{ u, title string }{
		{"https://claude.ai/artifact/a1", "NCERT Maths Ch 3 Trigonometry"},
		{"https://claude.ai/new", "New chat"},
		{"https://gemini.google.com/app/1", "Profit and loss doubts"},
		{"https://www.thehindu.com/opinion/editorial/", "Editorial"},
		{"https://www.youtube.com/watch?v=z", "Music"},
		{"https://www.instagram.com/", "Instagram"},
		{"chrome://newtab/", "New Tab"},
		{"file:///C:/Users/L/Desktop/Study/quant.pdf", "quant.pdf"},
		{"https://ncert.nic.in/textbook.php", "NCERT"},
	}
	apps := []Window{{Exe: "vlc.exe", Title: "movie"}, {Exe: "calculatorapp.exe", Title: "Calculator"}, {Exe: "explorer.exe", Title: "Files"},
		{Exe: "acrord32.exe", Title: "reasoning.pdf - Adobe"}, {Exe: "", Title: ""}, {Exe: "studyguard.exe", Title: "Study Guard"}, {Exe: "notepad.exe", Title: "x"},
		{Exe: "chrome.exe", Title: "Study Guard"}} // Study Guard's own --app window
	totalTicks := 0
	for seed := 1; seed <= seeds; seed++ {
		r := rand.New(rand.NewSource(int64(seed)))
		start := time.Date(2026, 12, 15, r.Intn(24), r.Intn(60), 0, 0, ist)
		s := newSim(t, start, r.Intn(3) > 0)
		var expectCounted int64 // ms of tracked time we fed (unlocked, no gap)
		var gapMax int64        // upper bound for untracked
		lastTrusted := s.e.S.LastTrusted
		lastDay := s.e.S.Day.Day
		lastTickMono := s.mono
		var maxIdle, lastStudy int64
		end := s.since + time.Duration(24+r.Intn(48))*time.Hour
		for s.since < end {
			// change what's happening
			switch r.Intn(14) {
			case 0, 1, 2, 3:
				u := urls[r.Intn(len(urls))]
				s.chrome(u.u, u.title)
				if r.Intn(5) == 0 {
					s.tabs = append(s.tabs, Tab{ID: 9, WindowID: 1, URL: "https://www.youtube.com/watch?v=q", Title: "bg", Audible: r.Intn(2) == 0, VideoPlaying: r.Intn(2) == 0, Visible: r.Intn(2) == 0})
				}
				if r.Intn(8) == 0 {
					s.fg.Title = "Incognito tab - Google Chrome"
				}
			case 4, 5:
				w := apps[r.Intn(len(apps))]
				w.Hwnd = 5
				s.fg = w
			case 6:
				s.active = !s.active
			case 7:
				s.locked = r.Intn(3) == 0
			case 8:
				s.ext = r.Intn(4) > 0
			case 9:
				if r.Intn(2) == 0 {
					s.audio = []AudioProc{{Key: "sp", Exe: "spotify.exe", Title: "Spotify"}}
				} else {
					s.audio = nil
				}
			case 10:
				switch r.Intn(9) {
				case 0:
					s.e.RequestPass()
				case 1:
					s.e.ConfirmPass(s.e.PassSentence())
				case 2:
					s.e.StartFocus(r.Intn(90))
				case 3:
					s.e.StartOffline("Quant")
				case 4:
					s.e.ConfirmOffline()
				case 5:
					s.e.StopOffline()
				case 6:
					if s.last.Prompt != nil {
						s.e.AnswerAway(s.last.Prompt.ID, r.Intn(2) == 0)
					}
				case 7:
					n := s.e.S.Settings.Chosen()
					n.LimitMin = r.Intn(300) - 20
					n.PassesPerDay = r.Intn(6)
					n.IdleMin = r.Intn(40)
					n.Mode = []string{ModeBlock, ModeRemind, "junk"}[r.Intn(3)]
					n.NightEnabled = r.Intn(2) == 0
					n.EarnedEnabled = r.Intn(2) == 0
					n.DayStartHour = r.Intn(30) - 3
					s.e.EditSettings(n)
				case 8:
					s.e.EnforceNow()
				}
			case 11: // clock change
				s.wall = s.wall.Add(time.Duration(r.Intn(48*60)-24*60) * time.Minute)
			case 12: // sleep, a crash and restart, or a stall of our own loop
				d := time.Duration(1+r.Intn(180)) * time.Minute
				switch r.Intn(3) {
				case 0: // asleep or frozen: not counted
					s.sleep(d)
				case 1: // StudyGuard.exe stops; the watchdog keeps beating; it starts again in the same boot
					from := s.wall
					s.beat(from, d, []string{HBUp, HBHung, HBDown, HBNone, ""}[r.Intn(5)])
					gapMax += d.Milliseconds() + 10000
					s.restart(d)
					lastTickMono = s.mono
				case 2:
					st := time.Duration(6+r.Intn(55)) * time.Second
					s.mono += st
					s.wall = s.wall.Add(st)
					s.since += st
					s.idle += st
					gapMax += st.Milliseconds()
				}
			case 13:
				s.e.AppOpened(s.mono)
				s.e.Snap(s.mono)
				s.e.Week(7)
			}
			steps := 1 + r.Intn(900)
			for i := 0; i < steps; i++ {
				s.tick(time.Second)
				totalTicks++
				if !s.locked && s.mono-lastTickMono == time.Second {
					expectCounted += 1000
				}
				lastTickMono = s.mono
				if s.e.S.LastTrusted.Before(lastTrusted) {
					t.Fatalf("seed %d: trusted time went back", seed)
				}
				lastTrusted = s.e.S.LastTrusted
				if s.e.S.Day.Day < lastDay {
					t.Fatalf("seed %d: day went back", seed)
				}
				if s.e.S.Day.Day != lastDay {
					maxIdle, lastStudy = 0, 0
				}
				lastDay = s.e.S.Day.Day
				// Idle correction never takes back more study than the idle limit.
				if im := int64(s.e.set().IdleMin) * 60000; im > maxIdle {
					maxIdle = im
				}
				if st := s.e.S.Day.Ms[BStudy]; st < lastStudy-maxIdle-2000 {
					t.Fatalf("seed %d: study dropped by %d ms (idle limit %d ms)", seed, lastStudy-st, maxIdle)
				}
				lastStudy = s.e.S.Day.Ms[BStudy]
				if s.e.S.Day.FaultMs > FaultAllowance.Milliseconds() {
					t.Fatalf("seed %d: our-fault time %d ms over the allowance", seed, s.e.S.Day.FaultMs)
				}
				if s.e.S.Day.PassesUsed > 5 {
					t.Fatalf("seed %d: passes %d", seed, s.e.S.Day.PassesUsed)
				}
			}
			for _, m := range []map[string]int64{s.e.S.Day.SubjectMs, s.e.S.Day.RuleMs, s.e.S.Day.StudyTop, s.e.S.Day.OffTop} {
				for k, v := range m {
					if v < 0 {
						t.Fatalf("seed %d: negative %s=%d", seed, k, v)
					}
				}
			}
			for b, v := range s.e.S.Day.Ms {
				if v < 0 {
					t.Fatalf("seed %d: negative bucket %s", seed, b)
				}
			}
			// The record (with the last hour) adds up exactly to the summary at any moment.
			checkRecordMatches(t, s.e, "seed "+strconv.Itoa(seed))
		}
		// Balance: everything counted on every day equals what we fed.
		var counted, untracked int64
		days := map[string]DayState{s.e.S.Day.Day: s.e.S.Day}
		for _, d := range s.store.Days() {
			if _, ok := days[d]; !ok {
				dd, _ := s.store.LoadDay(d)
				days[d] = dd
			}
		}
		for _, d := range days {
			for _, b := range []Bucket{BStudy, BEssential, BOffTask, BAway} {
				counted += d.Ms[b]
			}
			untracked += d.Ms[BUntracked]
			if d.FaultMs > FaultAllowance.Milliseconds() {
				t.Fatalf("seed %d: day %s our-fault time %d ms", seed, d.Day, d.FaultMs)
			}
			if d.SelfMs > d.Ms[BStudy] {
				t.Fatalf("seed %d: self-reported more than study", seed)
			}
		}
		// The first tick of a new day after a roll can't lose or add time; allow 1 s per roll for rounding.
		if diff := counted - expectCounted; diff < -int64(len(days))*1000 || diff > int64(len(days))*1000 {
			t.Fatalf("seed %d: counted %d ms, fed %d ms (diff %d)", seed, counted, expectCounted, diff)
		}
		if untracked > gapMax {
			t.Fatalf("seed %d: untracked %d > possible %d", seed, untracked, gapMax)
		}
	}
	t.Logf("%d runs, %d ticks", seeds, totalTicks)
}
