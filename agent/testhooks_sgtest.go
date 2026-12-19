//go:build sgtest

// The screenshot test build (go build -tags sgtest). It puts the running program into named states
// ("scenarios") so every screen can be photographed in every state that matters. Nothing here is in the
// real program: agent/testhooks_release.go and server/testhooks_release.go stand in for it there.
//
// A scenario is made by the real engine, not drawn: a few days of made-up laptop use are fed to
// core.Engine through its own API (Tick with made-up observations and a made-up clock that ends at the real
// time now, Browser reports, AnswerAway, StartFocus, StartOffline, EditSettings, RequestPass, ConfirmPass,
// and a restart with watchdog heartbeats for untracked and lost time). The engine that comes out is then
// handed to the running agent, which carries on with a made-up window in front (also through the real
// engine), so the tray, the native windows and the screens show what they would show.
//
// Control (local only, see server/testhooks_sgtest.go):
//
//	GET  /api/test/scenarios           the scenario names
//	POST /api/test/scenario {"name":…}  switch to a scenario (waits up to 8 s, then answers "running")
//	GET  /api/test/status              the last switch: running, done or error
//	POST /api/test/fg {"fg":…}          what is in front from now on (see fgPresets); "chrome-ext" is the
//	                                   real Chrome for Testing as its extension reports it (for the pill shots)
//	GET  /api/test/state               a short summary: buckets, blocking, windows shown, tray icon
//	POST /api/test/realopen {"on":…}    whether Study Guard's pages really open in Chrome (off by default), so
//	                                   a click on the tray icon can be photographed the way a person sees it
package agent

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"studyguard/core"
	"studyguard/server"
)

// TestHooksOn turns the test hooks on. Only cmd/studyguard's sgtest build (and the tests here) set it.
var TestHooksOn bool

// ---------- made-up activity ----------

// actv is one thing the person is doing on the laptop.
type actv struct {
	// Kind: web (Chrome with a made-up extension report), chrome-ext (Chrome in front, showing the tab the
	// real extension reports: no made-up report), chrome-noext, sg-window, app, locked; "" = keep what was
	// in front.
	Kind  string
	URL   string
	Title string
	Exe   string
	Path  string
	Idle  bool // no keyboard or mouse input since idleFrom
}

const chromePath = `C:\Program Files\Google\Chrome\Application\chrome.exe`

func web(url, title string) actv { return actv{Kind: "web", URL: url, Title: title} }
func app(exe, path, title string) actv {
	return actv{Kind: "app", Exe: exe, Path: path, Title: title}
}

var idle = actv{Idle: true}

var (
	artQuant   = web("https://claude.ai/artifact/7f3c2a91-quant", "Profit and loss: 40 practice questions")
	artEnglish = web("https://claude.ai/artifact/0b6e44d2-english", "Reading comprehension drill: 6 passages")
	artDI      = web("https://claude.ai/artifact/c1d9e7a0-di", "Data interpretation: bar and pie charts")
	ncertMaths = web("https://ncert.nic.in/textbook.php?lemh1=7-13", "NCERT Class 12 Maths Chapter 7: Integrals")
	gemReason  = web("https://gemini.google.com/app/4a1f0c", "Syllogism shortcuts - Gemini")
	hindu      = web("https://www.thehindu.com/opinion/editorial/a-pause-with-a-purpose/article6871.ece", "A pause with a purpose - The Hindu editorial")
	testbookIT = web("https://testbook.com/ibps-so/tests/it-officer-mock-6", "IBPS SO IT Officer mock test 6: DBMS and operating system")
	gaWeb      = web("https://www.adda247.com/jobs/banking-awareness-capsule/", "Banking awareness capsule: current affairs December")
	googleQ    = web("https://www.google.com/search?q=compound+interest+formula", "compound interest formula - Google Search")
	youtube    = web("https://www.youtube.com/watch?v=Xq3j9", "India vs Australia, 3rd ODI highlights - YouTube")
	instagram  = web("https://www.instagram.com/", "Instagram")
	wikipedia  = web("https://en.wikipedia.org/wiki/Reserve_Bank_of_India", "Reserve Bank of India - Wikipedia")
	claudeChat = web("https://claude.ai/chat/91d2", "Weekend plans - Claude")
	stackover  = web("https://stackoverflow.com/questions/1234/normal-forms", "Normal forms in DBMS - Stack Overflow")
	vlc        = app("vlc.exe", `C:\Program Files\VideoLAN\VLC\vlc.exe`, "Movie.mkv - VLC media player")
	calc       = app("CalculatorApp.exe", `C:\Program Files\WindowsApps\Microsoft.WindowsCalculator_11.2405.2.0_x64__8wekyb3d8bbwe\CalculatorApp.exe`, "Calculator")
	explorer   = app("explorer.exe", `C:\Windows\explorer.exe`, "Downloads")
	notepad    = app("notepad.exe", `C:\Windows\System32\notepad.exe`, "formulas.txt - Notepad")
	sumatra    = app("SumatraPDF.exe", `C:\Users\Lakshya\AppData\Local\SumatraPDF\SumatraPDF.exe`, "Polity notes.pdf - SumatraPDF")
	sgNoExt    = actv{Kind: "chrome-noext", Title: "Study Guard"}
	// sgWindow is Study Guard's own app window (the Setup page the first run opens), before the extension
	// is connected. It has a window handle, so the engine claims it after AppOpened, as it does for the
	// real window: Essential, never Chrome off-task.
	sgWindow = actv{Kind: "sg-window", Title: "Study Guard"}
	// chromeExt is Chrome in front with whatever tab the real extension (in the capture script's Chrome for
	// Testing) says is focused, so the tray shows what that page counts as. With a made-up program in front
	// instead, the tray showed that program (Calculator: the essential dot) beside a live YouTube page.
	chromeExt = actv{Kind: "chrome-ext"}
	locked    = actv{Kind: "locked"}
)

// fgPresets are what POST /api/test/fg can put in front.
var fgPresets = map[string]actv{
	"study":        artQuant,
	"newspaper":    hindu,
	"offtask-web":  youtube,
	"offtask-app":  vlc,
	"essential":    calc,
	"explorer":     explorer,
	"chrome-noext": sgNoExt,
	"chrome-ext":   chromeExt,
	"idle":         idle,
	"locked":       locked,
}

// sgWindowHwnd is the made-up handle of Study Guard's own window in the first-run scenario.
const sgWindowHwnd = 0x5A6E

type obs struct {
	locked bool
	idle   time.Duration
	fg     core.Window
	rep    *core.BrowserReport
}

func obsFor(a actv, now, idleFrom time.Time) obs {
	o := obs{}
	if a.Idle && !idleFrom.IsZero() && now.After(idleFrom) {
		o.idle = now.Sub(idleFrom)
	}
	switch a.Kind {
	case "locked":
		o.locked = true
		o.idle = 0
	case "web":
		o.fg = core.Window{Exe: "chrome.exe", Path: chromePath, Title: a.Title + " - Google Chrome", Pid: 4242}
		o.rep = &core.BrowserReport{FocusedWindow: 1, Version: Version, Tabs: []core.Tab{
			{ID: 11, WindowID: 1, URL: a.URL, Title: a.Title, Active: true, Visible: true},
		}}
	case "chrome-noext":
		o.fg = core.Window{Exe: "chrome.exe", Path: chromePath, Title: a.Title, Pid: 4242}
	case "chrome-ext":
		// The title is the focused tab's (filled in by testPlat.Observe): Windows' title of that Chrome window.
		o.fg = core.Window{Exe: "chrome.exe", Path: chromePath, Title: a.Title, Pid: 4242}
	case "sg-window":
		o.fg = core.Window{Exe: "chrome.exe", Path: chromePath, Title: a.Title, Pid: 4242, Hwnd: sgWindowHwnd}
	case "app":
		o.fg = core.Window{Exe: a.Exe, Path: a.Path, Title: a.Title, Pid: 5150}
	}
	return o
}

// ---------- the made-up clock ----------

// sim drives an engine through made-up time. Its monotonic clock is the agent's, shifted so that the made-up
// wall time now0 is the agent's mono m0: when the run catches up with the real time, the agent's own ticks
// carry on from it without a gap.
type sim struct {
	e        *core.Engine
	loc      *time.Location
	arch     core.Archive
	t        time.Time
	now0     time.Time
	m0       time.Duration
	cur      actv
	idleFrom time.Time
	resumed  bool
	answer   bool // answer "were you studying?" with yes on the next active tick
	ticks    int
	rnd      float64 // what Engine.Rand returns (offline check times)
}

const simStep = 5 * time.Second

func (s *sim) mono() time.Duration { return s.m0 + s.t.Sub(s.now0) }

func (s *sim) tick() error {
	o := obsFor(s.cur, s.t, s.idleFrom)
	if o.rep != nil {
		s.e.Browser(*o.rep, s.mono())
	}
	s.e.Tick(core.Obs{Mono: s.mono(), Wall: s.t, Resumed: s.resumed, Locked: o.locked, IdleFor: o.idle, Fg: o.fg})
	s.resumed = false
	s.ticks++
	if s.answer && !s.cur.Idle && s.cur.Kind != "locked" {
		s.answer = false
		p := s.e.Snap(s.mono()).Prompt
		if p == nil {
			return fmt.Errorf("at %s: no \"were you studying?\" question to answer", s.t.Format("15:04"))
		}
		if err := s.e.AnswerAway(p.ID, true); err != nil {
			return err
		}
	}
	return nil
}

func (s *sim) set(a actv) {
	if a.Idle {
		if a.Kind == "" {
			k := s.cur
			k.Idle = true
			a = k
		}
		if !s.cur.Idle || s.idleFrom.IsZero() {
			s.idleFrom = s.t
		}
	} else {
		s.idleFrom = time.Time{}
	}
	s.cur = a
}

// run runs activity a for d, one tick every simStep.
func (s *sim) run(a actv, d time.Duration) error {
	s.set(a)
	end := s.t.Add(d)
	for s.t.Before(end) {
		step := simStep
		if r := end.Sub(s.t); r < step {
			step = r
		}
		s.t = s.t.Add(step)
		if err := s.tick(); err != nil {
			return err
		}
	}
	return nil
}

// jump moves the clock without counting (the laptop was asleep).
func (s *sim) jump(to time.Time) {
	if to.After(s.t) {
		s.t = to
		s.resumed = true
	}
}

// restart: Study Guard stops for hung+down (the watchdog writes "hung" heartbeats, then "down" ones), then a
// new program starts from the saved state and books the gap from those heartbeats.
func (s *sim) restart(hung, down time.Duration) error {
	st := s.e.StateCopy()
	from := s.t
	var beats []core.Heartbeat
	for x := core.HeartbeatEvery; x <= hung+down; x += core.HeartbeatEvery {
		ag := core.HBDown
		if x <= hung {
			ag = core.HBHung
		}
		beats = append(beats, core.Heartbeat{T: from.Add(x), Agent: ag, OffSec: -1})
	}
	hb := func(a, b time.Time) []core.Heartbeat {
		var out []core.Heartbeat
		for _, h := range beats {
			if h.T.After(a) && !h.T.After(b) {
				out = append(out, h)
			}
		}
		return out
	}
	e := core.NewEngine(&st, s.loc, hb, s.arch)
	e.Rand = s.e.Rand
	s.e = e
	s.t = from.Add(hung + down)
	return s.tick()
}

// ---------- plans ----------

// phase is one step of a plan: an activity for a while, or something done at that moment.
type phase struct {
	a      actv
	d      time.Duration
	answer bool             // after this idle stretch, answer "were you studying?" with yes
	call   func(*sim) error // done at this moment
	hung   time.Duration    // with down: Study Guard stops for this long (see sim.restart)
	down   time.Duration
}

func min_(m float64) time.Duration { return time.Duration(m * float64(time.Minute)) }

func do(a actv, m float64) phase  { return phase{a: a, d: min_(m)} }
func at(f func(*sim) error) phase { return phase{call: f} }

func (p phase) wall() time.Duration {
	if p.call != nil {
		return 0
	}
	return p.d + p.hung + p.down
}

func runPlan(s *sim, plan []phase) error {
	for _, p := range plan {
		switch {
		case p.call != nil:
			if err := p.call(s); err != nil {
				return err
			}
		case p.hung > 0 || p.down > 0:
			if err := s.restart(p.hung, p.down); err != nil {
				return err
			}
		default:
			if err := s.run(p.a, p.d); err != nil {
				return err
			}
			if p.answer {
				s.answer = true
			}
		}
	}
	return nil
}

func planWall(plan []phase) time.Duration {
	var d time.Duration
	for _, p := range plan {
		d += p.wall()
	}
	return d
}

// squeeze shortens the activity in a plan to fit `room` (when the day is still young), keeping its order.
func squeeze(plan []phase, room time.Duration) ([]phase, bool) {
	w := planWall(plan)
	if w <= room || room <= 0 {
		return plan, false
	}
	f := float64(room) / float64(w)
	out := make([]phase, len(plan))
	for i, p := range plan {
		p.d = time.Duration(float64(p.d) * f).Round(simStep)
		p.hung = time.Duration(float64(p.hung) * f).Round(core.HeartbeatEvery)
		p.down = time.Duration(float64(p.down) * f).Round(core.HeartbeatEvery)
		out[i] = p
	}
	return out, true
}

var studyActs = []actv{artQuant, ncertMaths, gemReason, hindu, artEnglish, testbookIT, artDI, gaWeb}
var offActs = []actv{youtube, instagram, vlc}
var essActs = []actv{googleQ, calc, explorer, notepad}

// pastDay: a plausible earlier day from 7 AM: study blocks, short off-task breaks, essential bits and
// longer breaks away. Off-task time follows study and is never followed by idle time, so idle correction
// doesn't move it.
func pastDay(seed, studyMin, offMin, awayMin int) []phase {
	r := rand.New(rand.NewPCG(uint64(seed), 11))
	var out []phase
	study, off, away, k, paper := 0, 0, 0, seed, 0
	for study < studyMin {
		b := 35 + r.IntN(40)
		if b > studyMin-study {
			b = studyMin - study
		}
		a := studyActs[k%len(studyActs)]
		if a == hindu {
			// The newspaper counts as study for 60 minutes a day.
			if paper+b > 50 {
				a = artQuant
			} else {
				paper += b
			}
		}
		out = append(out, do(a, float64(b)))
		study += b
		k++
		if away < awayMin && k%2 == 0 {
			w := 8 + r.IntN(30)
			if w > awayMin-away {
				w = awayMin - away
			}
			if w >= 6 {
				out = append(out, do(idle, float64(w)))
			}
			away += w
		}
		out = append(out, do(essActs[k%len(essActs)], float64(2+r.IntN(4))))
		if off < offMin {
			o := 2 + r.IntN(7)
			if o > offMin-off {
				o = offMin - off
			}
			out = append(out, do(offActs[k%len(offActs)], float64(o)))
			off += o
		}
	}
	return out
}

// history: six earlier days (the first one the watch-only day after installing).
var history = [][4]int{
	// seed, study, off-task, away (minutes)
	{1, 410, 24, 55},
	{2, 560, 31, 75},
	{3, 615, 17, 60},
	{4, 470, 28, 95},
	{5, 705, 11, 50},
	{6, 650, 22, 70},
}

// today's normal day, before its last stretch: about 5 h of study with 20 min of it self-reported,
// off-task time (offA on YouTube, offB in VLC, offC on Instagram), essential time, a lunch break away,
// and Study Guard stopping for 9 minutes (6 its own fault, 3 untracked).
func normalDay(offA, offB, offC float64) []phase {
	p := []phase{
		do(artQuant, 55),
		do(googleQ, 4),
		do(ncertMaths, 50),
		{a: idle, d: min_(20), answer: true}, // solving on paper; "yes, I was studying"
		do(gemReason, 45),
		do(youtube, offA),
		do(hindu, 40),
		do(calc, 6),
		do(testbookIT, 45),
		do(idle, 35), // lunch, the question goes unanswered
		do(vlc, offB),
		{hung: 6 * time.Minute, down: 3 * time.Minute},
		do(artEnglish, 35),
		do(explorer, 8),
	}
	if offC > 0 {
		p = append(p, do(instagram, offC))
	}
	return p
}

func withTail(p []phase, tail ...phase) []phase { return append(append([]phase(nil), p...), tail...) }

// remindMode switches the made-up person's settings to "remind" (nothing is ever blocked) at once, as if
// they had chosen it days ago: the engine is made again from its state, like a restart with no gap.
func remindMode() phase {
	return at(func(s *sim) error {
		st := s.e.StateCopy()
		st.Settings.Active.Mode = core.ModeRemind
		e := core.NewEngine(&st, s.loc, nil, s.arch)
		e.Rand = s.e.Rand
		s.e = e
		if s.e.StateCopy().Settings.Active.Mode != core.ModeRemind {
			return errors.New("remind mode didn't stick")
		}
		return nil
	})
}

func setRand(f float64) phase {
	return at(func(s *sim) error { s.rnd = f; return nil })
}

// ---------- scenarios ----------

type scenario struct {
	name    string
	about   string
	history bool // six earlier days are made first
	plan    func() []phase
	paused  bool // afterwards another Windows account "holds" the data: the screens answer 503
	problem string
}

var scenarios = []scenario{
	{name: "first-run", about: "Just installed: watch-only day, nothing set up, the Chrome extension not connected yet; Study Guard's own window in front",
		plan: func() []phase {
			// The first run opens Study Guard's window (Setup), as the real program does: AppOpened, then
			// that window in front.
			return []phase{do(explorer, 1.5), at(func(s *sim) error { s.e.AppOpened(s.mono()); return nil }), do(sgWindow, 2.5)}
		}},
	{name: "watch-only-review", about: "Watch-only first day after about 4.5 hours of mixed use, so Review your day has rows",
		plan: func() []phase {
			return []phase{do(artQuant, 40), do(youtube, 12), do(gemReason, 30), do(googleQ, 5), do(wikipedia, 15), do(hindu, 25),
				do(calc, 4), do(instagram, 8), do(vlc, 10), do(testbookIT, 35), do(idle, 15), do(notepad, 6), do(claudeChat, 10),
				do(ncertMaths, 30), do(sumatra, 12), do(stackover, 6), do(artDI, 10)}
		}},
	{name: "normal-day", about: "About 5 h of study (20 min self-reported), 12 of 30 off-task minutes used (3 untracked), away, essential and lost time, a week of history",
		history: true, problem: "The calculator counted as essential while I used it for a quant mock test. Should it count as study?",
		plan: func() []phase { return withTail(normalDay(5, 4, 0), do(artQuant, 10)) }},
	{name: "near-limit", about: "24 of 30 off-task minutes used", history: true,
		plan: func() []phase { return withTail(normalDay(9, 6, 6), do(artQuant, 10)) }},
	{name: "blocked", about: "All 30 off-task minutes used: off-task sites and programs are blocked until 4 AM", history: true,
		plan: func() []phase { return withTail(normalDay(11, 8, 8), do(artQuant, 10)) }},
	{name: "focus-block", about: "A 50-minute focus block started 12 minutes ago", history: true,
		plan: func() []phase {
			return withTail(normalDay(5, 4, 0), do(artQuant, 8), at(func(s *sim) error { _, err := s.e.StartFocus(50); return err }), do(artDI, 12))
		}},
	{name: "offline-timer", about: "Offline study (Quant) running for 35 minutes; next check in about 25 minutes", history: true,
		plan: func() []phase {
			return withTail(normalDay(5, 4, 0), do(artQuant, 5), do(idle, 2), setRand(0.5),
				at(func(s *sim) error { return s.e.StartOffline("Quant") }), do(idle, 35))
		}},
	{name: "offline-check", about: "Offline study (Quant) for 50 minutes; its hourly \"still studying?\" check is showing", history: true,
		plan: func() []phase {
			return withTail(normalDay(5, 4, 0), do(artQuant, 5), do(idle, 2), setRand(0),
				at(func(s *sim) error { return s.e.StartOffline("Quant") }), do(idle, 50))
		}},
	{name: "away-prompt", about: "Back after 13 minutes away: \"Were you studying while away?\" is showing", history: true,
		plan: func() []phase { return withTail(normalDay(5, 4, 0), do(artQuant, 5), do(idle, 13), do(artQuant, 0.5)) }},
	{name: "pending-settings", about: "Looser settings saved today wait for tomorrow (limit 30 to 45 min, 3 passes, Wikipedia as study)", history: true,
		plan: func() []phase {
			return withTail(normalDay(5, 4, 0), do(artQuant, 5), at(func(s *sim) error {
				n := s.e.StateCopy().Settings.Active
				n.LimitMin, n.PassesPerDay = 45, 3
				n.Rules = append(n.Rules, core.Rule{Kind: core.KindSite, Pattern: "*.wikipedia.org/*", Cat: core.CatStudy, Enabled: true, Note: "Added today"})
				st := s.e.EditSettings(n)
				if st.Pending == nil {
					return errors.New("the looser settings didn't wait for tomorrow")
				}
				return nil
			}), do(artQuant, 5))
		}},
	{name: "goal-reached", about: "12 h 40 min of study: the 12-hour goal is reached", history: true,
		plan: func() []phase { return withTail(pastDay(9, 750, 14, 45), do(artQuant, 10)) }},
	{name: "pass-open", about: "Limit used up, then a 5-minute pass opened a minute ago", history: true,
		plan: func() []phase {
			return withTail(normalDay(11, 8, 8), do(artQuant, 6),
				at(func(s *sim) error { _, err := s.e.RequestPass(); return err }), do(artQuant, 1.25),
				at(func(s *sim) error { _, err := s.e.ConfirmPass(s.e.PassSentence()); return err }), do(artQuant, 1))
		}},
	{name: "over-limit-remind", about: "Remind mode (nothing is blocked): all 30 off-task minutes used and 4 more", history: true,
		plan: func() []phase {
			return withTail(append([]phase{remindMode()}, normalDay(11, 8, 12)...), do(artQuant, 10))
		}},
	{name: "paused", about: "Another Windows account holds Study Guard's data: the screens say it is paused (503)", history: true, paused: true,
		plan: func() []phase { return withTail(normalDay(5, 4, 0), do(artQuant, 10)) }},
}

func findScenario(name string) (scenario, bool) {
	for _, sc := range scenarios {
		if sc.name == name {
			return sc, true
		}
	}
	return scenario{}, false
}

// build makes the scenario's engine with the made-up day ending at now0 (agent mono m0). It returns the
// simulation, with the engine and what is in front at the end.
func build(sc scenario, loc *time.Location, arch core.Archive, now0 time.Time, m0 time.Duration) (*sim, string, error) {
	set := core.DefaultSettings()
	today := core.DayKey(now0, set.DayStartHour, loc)
	dayStart := core.DayStart(today, set.DayStartHour, loc)
	plan := sc.plan()
	note := ""
	room := now0.Sub(dayStart) - 20*time.Minute
	if p, sq := squeeze(plan, room); sq {
		plan = p
		note = fmt.Sprintf("the plan was squeezed to fit %s since the day started", room.Round(time.Minute))
	}
	start := now0.Add(-planWall(plan))
	s := &sim{loc: loc, arch: arch, now0: now0, m0: m0, rnd: 0.5}
	rnd := func() float64 { return s.rnd }
	if sc.history {
		first := core.DayKey(dayStart.AddDate(0, 0, -len(history)).Add(time.Hour), set.DayStartHour, loc)
		st := core.NewState(first)
		s.e = core.NewEngine(st, loc, nil, arch)
		s.e.Rand = rnd
		day := first
		for i, h := range history {
			seven := core.DayStart(day, set.DayStartHour, loc).Add(3 * time.Hour)
			if i == 0 {
				// The first tick ever, at 7 AM on the day Study Guard was installed.
				s.t, s.cur = seven, explorer
				if err := s.tick(); err != nil {
					return nil, "", err
				}
			} else {
				s.jump(seven)
			}
			if err := runPlan(s, pastDay(h[0], h[1], h[2], h[3])); err != nil {
				return nil, "", fmt.Errorf("day %s: %v", day, err)
			}
			s.cur = locked
			day = core.NextDay(day)
		}
		s.jump(start)
	} else {
		st := core.NewState(today)
		s.e = core.NewEngine(st, loc, nil, arch)
		s.e.Rand = rnd
		s.t = start
		s.cur = plan[0].a
		if err := s.tick(); err != nil {
			return nil, "", err
		}
	}
	if err := runPlan(s, plan); err != nil {
		return nil, "", fmt.Errorf("today: %v", err)
	}
	return s, note, nil
}

// ---------- the control ----------

// TestStatus is the last scenario switch.
type TestStatus struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	State  string `json:"state"` // queued, running, done, error
	Error  string `json:"error,omitempty"`
	Note   string `json:"note,omitempty"`
	TookMs int64  `json:"tookMs"`
	Ticks  int    `json:"ticks"`
}

type testReq struct {
	id   int64
	name string
	done chan struct{}
}

type testCtl struct {
	mu        sync.Mutex
	a         *Agent
	real      Platform
	once      sync.Once
	reqs      chan testReq
	seq       int64
	status    TestStatus
	scenario  string
	cur       actv
	hasCur    bool
	idleFrom  time.Time
	offScreen bool
	shown     map[string]Win
	tray      string
	tip       string
	notes     []string
	opened    []string
	realOpen  bool // OpenApp really opens Chrome (POST /api/test/realopen), for the tray's own path
}

func newTestCtl() *testCtl {
	return &testCtl{reqs: make(chan testReq, 1), shown: map[string]Win{}}
}

var testc = newTestCtl()

// testHook runs at the start of every loop step (on the loop goroutine).
func (a *Agent) testHook() {
	if !TestHooksOn {
		return
	}
	t := testc
	t.once.Do(func() {
		t.a, t.real = a, a.P
		a.P = &testPlat{Platform: a.P, t: t}
		a.openedSetup = true // no Chrome window on the first run: the scripts take the pictures
		server.TestControl = t.control
		a.Log.Printf("test hooks on: %d scenarios", len(scenarios))
	})
	select {
	case r := <-t.reqs:
		t.run(r)
		close(r.done)
	default:
	}
}

func (t *testCtl) control(op, method string, body map[string]any) (any, error) {
	switch op {
	case "scenarios":
		out := make([]map[string]string, 0, len(scenarios))
		for _, sc := range scenarios {
			out = append(out, map[string]string{"name": sc.name, "about": sc.about})
		}
		return out, nil
	case "status":
		t.mu.Lock()
		defer t.mu.Unlock()
		return t.status, nil
	case "state":
		return t.state(), nil
	case "scenario":
		if method != "POST" {
			return nil, errors.New("POST a scenario name")
		}
		name, _ := body["name"].(string)
		if _, ok := findScenario(name); !ok {
			return nil, fmt.Errorf("no scenario %q", name)
		}
		t.mu.Lock()
		t.seq++
		r := testReq{id: t.seq, name: name, done: make(chan struct{})}
		t.status = TestStatus{ID: r.id, Name: name, State: "queued"}
		t.mu.Unlock()
		select {
		case t.reqs <- r:
		default:
			return nil, errors.New("another scenario is still being made")
		}
		select {
		case <-r.done:
		case <-time.After(8 * time.Second):
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		return t.status, nil
	case "realopen":
		if method != "POST" {
			return nil, errors.New("POST {\"on\": true|false}")
		}
		on, _ := body["on"].(bool)
		t.mu.Lock()
		t.realOpen = on
		t.mu.Unlock()
		return map[string]bool{"on": on}, nil
	case "fg":
		if method != "POST" {
			return nil, errors.New("POST what is in front")
		}
		name, _ := body["fg"].(string)
		a, ok := fgPresets[name]
		if !ok {
			names := make([]string, 0, len(fgPresets))
			for k := range fgPresets {
				names = append(names, k)
			}
			sort.Strings(names)
			return nil, fmt.Errorf("fg is one of %s", strings.Join(names, ", "))
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		if a.Idle {
			k := t.cur
			k.Idle = true
			a = k
			if !t.cur.Idle || t.idleFrom.IsZero() {
				t.idleFrom = t.real.Now().Add(-6 * time.Minute) // away at once
			}
		} else {
			t.idleFrom = time.Time{}
		}
		t.cur, t.hasCur = a, true
		return map[string]string{"fg": name}, nil
	}
	return nil, fmt.Errorf("no test operation %q", op)
}

func (t *testCtl) state() map[string]any {
	t.mu.Lock()
	wins := map[string]string{}
	for k, w := range t.shown {
		wins[k] = w.Title
	}
	out := map[string]any{"scenario": t.scenario, "tray": t.tray, "tip": t.tip, "windows": wins, "fg": t.cur,
		"notifications": append([]string(nil), t.notes...), "opened": append([]string(nil), t.opened...)}
	t.mu.Unlock()
	if e := t.a.Engine(); e != nil {
		sn := e.Snap(t.real.Mono())
		out["day"], out["now"], out["watchOnly"], out["blocking"], out["blockReason"] = sn.Day, sn.Now, sn.WatchOnly, sn.Blocking, sn.BlockReason
		out["studyMin"], out["offUsedMin"], out["limitMin"] = sn.Ms[core.BStudy]/60000, sn.OffUsedMs/60000, sn.LimitMin
		out["minutes"] = map[string]int64{"study": sn.Ms[core.BStudy] / 60000, "offtask": sn.Ms[core.BOffTask] / 60000, "untracked": sn.Ms[core.BUntracked] / 60000,
			"essential": sn.Ms[core.BEssential] / 60000, "away": sn.Ms[core.BAway] / 60000, "self": sn.SelfMs / 60000, "fault": sn.FaultMs / 60000}
		out["current"] = fmt.Sprintf("%s: %s (%s)", sn.Current.Bucket, sn.Current.Now.Label, sn.Current.Now.Why)
		out["extConnected"], out["prompt"], out["offline"], out["focusUntil"], out["passUntil"], out["pending"] = sn.ExtConnected, sn.Prompt != nil, sn.Offline, sn.FocusUntil, sn.PassUntil, sn.Pending != nil
	} else {
		out["engine"] = "none (paused: another account holds the data)"
	}
	return out
}

// run makes a scenario and hands it to the agent (on the loop goroutine).
func (t *testCtl) run(r testReq) {
	a := t.a
	began := time.Now()
	t.mu.Lock()
	t.status.State = "running"
	t.mu.Unlock()
	fail := func(err error) {
		a.Log.Printf("test scenario %s: %v", r.name, err)
		t.mu.Lock()
		t.status.State, t.status.Error, t.status.TookMs = "error", err.Error(), time.Since(began).Milliseconds()
		t.mu.Unlock()
	}
	defer func() {
		if p := recover(); p != nil {
			fail(fmt.Errorf("panic: %v", p))
		}
	}()
	sc, _ := findScenario(r.name)
	os.RemoveAll(filepath.Join(a.Store.Dir, "days"))
	os.Remove(filepath.Join(a.DataDir, "problems.jsonl"))
	s, note, err := build(sc, a.Loc, a.Store, t.real.Now(), t.real.Mono())
	if err != nil {
		fail(err)
		return
	}
	// Catch up with the real clock (making the day took a moment).
	for i := 0; i < 100; i++ {
		gap := t.real.Now().Sub(s.t)
		if gap < time.Second {
			break
		}
		if gap > simStep {
			gap = simStep
		}
		s.t = s.t.Add(gap)
		if err := s.tick(); err != nil {
			fail(err)
			return
		}
	}
	if !a.holding && !a.P.TryDataLock() {
		fail(errors.New("couldn't take the data lock"))
		return
	}
	e := s.e
	if a.files != nil {
		e.SetStudyFiles(a.files)
	}
	if a.Srv != nil {
		e.SetUIPorts([]int{a.Srv.Port})
	}
	for name := range a.lastWins {
		a.P.Hide(name)
	}
	a.lastWins = map[string]bool{}
	a.mu.Lock()
	a.E, a.holding = e, true
	a.mu.Unlock()
	a.offScreen = false
	a.Changed()
	if sc.problem != "" {
		if err := a.SaveProblem(sc.problem); err != nil {
			a.Log.Printf("test scenario %s: %v", sc.name, err)
		}
	}
	t.mu.Lock()
	t.cur, t.hasCur, t.idleFrom, t.offScreen, t.scenario = s.cur, true, s.idleFrom, sc.paused, sc.name
	t.notes, t.opened = nil, nil
	t.status.State, t.status.Note, t.status.Ticks, t.status.TookMs = "done", note, s.ticks, time.Since(began).Milliseconds()
	t.mu.Unlock()
	a.Log.Printf("test scenario %s ready (%d made-up ticks, %s)", sc.name, s.ticks, time.Since(began).Round(time.Millisecond))
}

// testPlat stands in for the platform: what is in front comes from the scenario, and the runner's own sound,
// windows and browser are left alone.
type testPlat struct {
	Platform
	t *testCtl
}

func (p *testPlat) Observe() (bool, time.Duration, core.Window, []core.AudioProc) {
	t := p.t
	t.mu.Lock()
	cur, ok, idleFrom := t.cur, t.hasCur, t.idleFrom
	t.mu.Unlock()
	if !ok {
		return p.Platform.Observe()
	}
	if cur.Kind == "chrome-ext" {
		cur.Title = ""
		if e := t.a.Engine(); e != nil {
			if title, ok := e.FocusedTabTitle(); ok {
				cur.Title = title + " - Google Chrome"
			}
		}
	}
	o := obsFor(cur, p.Platform.Now(), idleFrom)
	// The tray's own path (POST /api/test/realopen) opened a real Study Guard window: report the real
	// Chrome window in front, as the real program would, so the picture shows Study Guard's own window
	// (claimed as Essential after AppOpened). The scenario still decides idle and locked.
	t.mu.Lock()
	real := t.realOpen && len(t.opened) > 0
	t.mu.Unlock()
	if real {
		if _, _, fg, _ := p.Platform.Observe(); fg.Hwnd != 0 && strings.EqualFold(fg.Exe, "chrome.exe") {
			o.fg = fg
		}
	}
	if o.rep != nil {
		if e := t.a.Engine(); e != nil {
			e.Browser(*o.rep, p.Platform.Mono())
		}
	}
	return o.locked, o.idle, o.fg, nil
}

func (p *testPlat) OnScreen() bool {
	p.t.mu.Lock()
	off := p.t.offScreen
	p.t.mu.Unlock()
	return !off && p.Platform.OnScreen()
}

func (p *testPlat) OpenURL(string) {}
func (p *testPlat) OpenApp(url string) {
	p.t.mu.Lock()
	p.t.opened = append(p.t.opened, url)
	real := p.t.realOpen
	p.t.mu.Unlock()
	if real {
		p.Platform.OpenApp(url)
	}
}

func (p *testPlat) Show(w Win) {
	p.t.mu.Lock()
	p.t.shown[w.Name] = w
	p.t.mu.Unlock()
	p.Platform.Show(w)
}

func (p *testPlat) Hide(name string) {
	p.t.mu.Lock()
	delete(p.t.shown, name)
	p.t.mu.Unlock()
	p.Platform.Hide(name)
}

func (p *testPlat) SetTray(icon, tip string) {
	p.t.mu.Lock()
	p.t.tray, p.t.tip = icon, tip
	p.t.mu.Unlock()
	p.Platform.SetTray(icon, tip)
}

func (p *testPlat) Notify(title, text string, warn bool) {
	p.t.mu.Lock()
	if len(p.t.notes) < 50 {
		p.t.notes = append(p.t.notes, title+": "+text)
	}
	p.t.mu.Unlock()
	p.Platform.Notify(title, text, warn)
}

// The made-up windows aren't real: nothing to minimise, and the runner's sound is left alone.
func (p *testPlat) Minimize(uint64)      {}
func (p *testPlat) SetMute(string, bool) {}
func (p *testPlat) UnmuteProgram(string) {}
func (p *testPlat) SyncSound()           {}
