// Package agent runs Study Guard: the once-a-second loop, saving, and what the screens and buttons do.
// Windows specifics come in through Platform, so the loop can be tested anywhere.
package agent

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"studyguard/core"
	"studyguard/server"
)

// Version of Study Guard.
const Version = "1.1.0"

// Win is a window Study Guard shows itself.
type Win struct {
	Name       string
	Title      string
	Stats      []Stat // key numbers, shown large under the title
	Body       string
	Buttons    []string
	Styles     []string // per button: "primary" (one at most), "secondary", "quiet" (a text button), "danger"
	State      string   // the colour of the window's bar: "block" (red), "focus", "offline", "offline-check", "away", "warn"
	Esc        string   // the button Esc presses, only where that is the safe choice ("" = none)
	Edit       bool
	Emph       string // a line in bold just above the text box (the sentence to type)
	Note       string // a small text-3 line under the numbers (the page "Back to ..." opens)
	EnableAt   time.Time
	ExpireAt   time.Time
	FullScreen bool
	OverHwnd   uint64
}

// Stat is a key number in a window: "Studied today" / "4h 59m".
type Stat struct {
	Label, Value string
	Tone         string // "study", "accent", "warn", "block", "muted", "frozen" or "" (plain)
}

// Platform is what the operating system gives the loop.
type Platform interface {
	Mono() time.Duration
	Now() time.Time
	Observe() (locked bool, idle time.Duration, fg core.Window, audio []core.AudioProc)
	TakeResumed() bool
	Minimize(hwnd uint64)
	Show(w Win)
	Hide(name string)
	Notify(title, text string, warn bool)
	SetTray(icon, tip string)
	SetMute(key string, mute bool)
	OpenApp(url string)
	// OpenURL opens a web page (the last study page) in Chrome, or the default browser.
	OpenURL(url string)
	OnScreen() bool // this account's session is the one on the screen
	TryDataLock() bool
	ReleaseDataLock()
	// Boot names this Windows boot ("" when unknown) and gives the time since it, sleep included.
	Boot() (id string, since time.Duration)
	// UnmuteProgram gives back sound to sessions of a program that an earlier run muted and never unmuted.
	UnmuteProgram(exe string)
	// SyncSound waits (briefly) until the mute changes asked for so far are applied.
	SyncSound()
}

// Button numbers OnButton gets besides the buttons themselves.
const (
	ButtonTimeout = -1 // the window closed by itself (ExpireAt)
	ButtonClosed  = -2 // the person closed the window (close box, Alt+F4)
)

// Agent ties the engine, the store, the server and the platform together.
type Agent struct {
	P       Platform
	Store   *core.FileStore
	Loc     *time.Location
	Srv     *server.Server
	Log     *log.Logger
	DataDir string
	ExtDir  string
	// MutedFile keeps the sound sessions this agent muted, so a crash or kill can't leave them muted.
	MutedFile string
	// Clock is the real time for things that don't count (debouncing). Tests may replace it.
	Clock func() time.Time
	// Scan lists study-folder files; it runs on its own goroutine. Tests may replace it.
	Scan func(folders []string) map[string]bool

	mu          sync.Mutex
	E           *core.Engine
	holding     bool
	offScreen   bool
	offScreenAt time.Duration
	saveMu      sync.Mutex
	lastSave    time.Time
	dirty       atomic.Bool
	blockHideAt time.Duration
	lastWins    map[string]bool
	files       map[string]bool
	lastBucket  core.Bucket
	lastPrompt  int64
	// awayPick: the away question whose subject step is open ("What did you study?"), 0 when none;
	// awaySubs: the subjects that step shows, by button number less one.
	awayPick    int64
	awaySubs    []string
	stop        chan struct{}
	openedSetup bool

	// study-folder scan, run off the loop (only the loop goroutine touches these, except scanOut)
	scanning bool
	scanAt   time.Time
	scanKey  string
	scanOut  chan scanResult

	// sound this agent muted: session key -> program file name (only the loop goroutine touches it)
	mutedSet     map[string]string
	soundChecked bool

	openMu   sync.Mutex
	lastOpen time.Time
	backURL  atomic.Value // string: where the block's "Back to ..." button goes (set by the loop, read by OnButton)
}

type scanResult struct {
	key   string
	files map[string]bool
}

// New makes an agent. Call Start, then Loop.
func New(p Platform, store *core.FileStore, loc *time.Location, lg *log.Logger, dataDir, extDir string) *Agent {
	if loc == nil {
		loc = time.Local
	}
	if lg == nil {
		lg = log.New(os.Stderr, "", log.LstdFlags)
	}
	return &Agent{P: p, Store: store, Loc: loc, Log: lg, DataDir: dataDir, ExtDir: extDir, lastWins: map[string]bool{}, stop: make(chan struct{}),
		MutedFile: filepath.Join(dataDir, "muted.json"), Clock: time.Now, Scan: func(f []string) map[string]bool { return scanStudyFolders(f, 5000, 50000, 2*time.Minute) },
		scanOut: make(chan scanResult, 1), mutedSet: map[string]string{}}
}

// Engine returns the engine in use, or nil while another account holds the data.
func (a *Agent) Engine() *core.Engine {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.E
}

// take loads the saved state and starts counting. Called when this agent gets the data lock.
func (a *Agent) take() {
	now := a.P.Now()
	st, ok := a.Store.LoadState()
	fresh, missing := false, false
	if !ok {
		st = core.NewState(core.DayKey(now, core.DefaultSettings().DayStartHour, a.Loc))
		fresh = true
		// The saved record is gone but Study Guard was installed more than a day ago:
		// no second watch-only day.
		if t, ok := core.InstalledAt(a.Store.AliveDir); ok && now.Sub(t) > 20*time.Hour {
			st.EnforceEarly = true
			missing = true
			a.Log.Printf("saved state missing (installed %s): starting fresh with blocking on", t.Format(time.RFC3339))
		} else {
			a.Log.Printf("no saved state: first run, watch-only day %s", st.InstallDay)
		}
	}
	e := core.NewEngine(st, a.Loc, a.Store.Heartbeats, a.Store)
	if missing {
		e.Note("the saved record was missing, so counting started fresh; blocking stays on")
	}
	if a.files != nil {
		e.SetStudyFiles(a.files)
	}
	if a.Srv != nil {
		e.SetUIPorts([]int{a.Srv.Port})
	}
	a.mu.Lock()
	a.E = e
	a.holding = true
	a.mu.Unlock()
	if fresh && !missing && !a.openedSetup {
		a.openedSetup = true
		a.openApp(a.url("#setup"))
	}
}

// release saves, gives back any sound it muted and stops counting, so another account's Study Guard can
// take over (or the program can exit).
func (a *Agent) release() {
	a.save(true)
	a.unmuteAll()
	a.mu.Lock()
	a.holding = false
	a.E = nil
	a.mu.Unlock()
	a.P.ReleaseDataLock()
}

func (a *Agent) save(force bool) {
	e := a.Engine()
	if e == nil {
		return
	}
	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	if !force && !a.dirty.Load() && time.Since(a.lastSave) < 30*time.Second {
		return
	}
	if err := a.Store.SaveState(e.StateCopy()); err != nil {
		a.Log.Printf("save failed: %v", err)
		return
	}
	a.dirty.Store(false)
	a.lastSave = time.Now()
}

// Changed marks the state to be saved soon.
func (a *Agent) Changed() { a.dirty.Store(true) }

// SaveNow saves at once. Safe from any goroutine (Windows asking whether it may shut down calls it).
func (a *Agent) SaveNow() { a.save(true) }

// Stop ends the loop after saving.
func (a *Agent) Stop() {
	select {
	case <-a.stop:
	default:
		close(a.stop)
	}
}

// Loop runs until Stop. Must run on one OS thread (the data lock belongs to the thread that took it).
func (a *Agent) Loop() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		a.Step()
		select {
		case <-a.stop:
			if a.holding {
				a.release()
			}
			return
		case <-t.C:
		}
	}
}

// Step is one second of work. It never panics.
func (a *Agent) Step() {
	defer func() {
		if r := recover(); r != nil {
			a.Log.Printf("tick failed: %v\n%s", r, debug.Stack())
		}
	}()
	a.testHook()
	if !a.soundChecked {
		a.soundChecked = true
		a.restoreSound()
	}
	onScreen := a.P.OnScreen()
	if !a.holding {
		if !onScreen {
			a.P.SetTray(TrayIdle, TipPaused)
			return
		}
		if !a.P.TryDataLock() {
			a.P.SetTray(TrayIdle, "Study Guard\nPaused: waiting for the other Windows account to hand over")
			return
		}
		a.take()
	} else if !onScreen {
		if !a.offScreen {
			a.offScreen, a.offScreenAt = true, a.P.Mono()
		} else if a.P.Mono()-a.offScreenAt > 3*time.Second {
			a.Log.Printf("another account is on the screen: handing over")
			a.release()
			a.offScreen = false
			return
		}
	} else {
		a.offScreen = false
	}
	a.takeScan()
	locked, idle, fg, audio := a.P.Observe()
	if !onScreen {
		locked = true
	}
	boot, since := a.P.Boot()
	obs := core.Obs{Mono: a.P.Mono(), Wall: a.P.Now(), Resumed: a.P.TakeResumed(), Locked: locked, IdleFor: idle, Fg: fg, Audio: audio,
		BootID: boot, SinceBoot: since}
	e := a.Engine()
	act := e.Tick(obs)
	sn := a.apply(e, act, fg, audio)
	a.startScan(sn.Settings.StudyFolders)
	a.save(act.SaveNow)
}

func (a *Agent) url(page string) string {
	if a.Srv == nil {
		return "http://127.0.0.1:47615/" + page
	}
	return a.Srv.URL(page)
}

func (a *Agent) apply(e *core.Engine, act core.Action, fg core.Window, audio []core.AudioProc) core.Snapshot {
	if len(act.Notes) > 0 {
		a.Changed()
	}
	for _, n := range act.Notes {
		title, text, warn := notice(n)
		a.P.Notify(title, text, warn)
	}
	a.applyMute(act, audio)

	// Block screen over the off-task program.
	wins := map[string]bool{}
	sn := e.Snap(a.P.Mono())
	if act.BlockFg {
		if !isOurExe(fg.Exe) {
			a.P.Minimize(act.FgHwnd)
		}
		a.P.Show(a.blockWin(act, sn, e.BlockInfo(a.P.Now())))
		wins["block"] = true
		a.blockHideAt = a.P.Mono() + 2*time.Second
	} else if a.lastWins["block"] && a.P.Mono() < a.blockHideAt {
		wins["block"] = true // keep it a moment so it doesn't flicker
	}

	// Offline timer window.
	switch act.Overlay {
	case "offline", "offline-check":
		if sn.Offline != nil {
			w := a.offlineWin(sn, act.Overlay == "offline-check")
			a.P.Show(w)
			wins[w.Name] = true
		}
	}

	// "Were you studying?" after time away.
	if sn.Prompt != nil {
		if sn.Prompt.ID != a.lastPrompt {
			a.lastPrompt = sn.Prompt.ID
			a.P.Notify("Were you studying?", fmt.Sprintf("Answer in the Study Guard window by %s.", a.clock(sn.Prompt.Until)), false)
		}
		if a.awayPick == sn.Prompt.ID {
			a.P.Show(a.awaySubjectWin(sn))
			wins[WinAwaySubject] = true
		} else {
			a.P.Show(a.awayWin(sn))
			wins[WinAway] = true
		}
	} else {
		a.awayPick = 0
	}

	for name := range a.lastWins {
		if !wins[name] {
			a.P.Hide(name)
		}
	}
	a.lastWins = wins

	// Tray icon.
	if a.offScreen {
		// Another account is on the screen: paused from the first tick, not "away" for the few seconds
		// before the hand-over.
		a.P.SetTray(TrayIdle, TipPaused)
	} else {
		icon, tip := trayState(act, sn, e.BlockInfo(a.P.Now()), a.Loc)
		a.P.SetTray(icon, tip)
	}
	if act.Bucket != a.lastBucket {
		a.lastBucket = act.Bucket
		a.Changed()
	}
	return sn
}

// clock is a time on the 12-hour clock without ":00" for whole hours: "4 AM", "9:27 PM".
func (a *Agent) clock(t time.Time) string { return core.FmtClock(t, a.Loc) }

// ---------- Study Guard's own windows ----------
//
// Each window has one primary button (the good choice), a bar coloured by what it is about (red only
// when something is blocked), and its key number shown large. Button numbers stay as OnButton expects;
// the window puts the primary on the right.

// blockWin is the full-screen block over an off-task program. It has the extension block page's layout and
// words: the headline, a body of at most two lines, "Studied today" and "Back at 4 AM" (or the focus
// countdown) in boxes, the last study page's title on a small line under them, and "Back to <its site>"
// as the primary button.
func (a *Agent) blockWin(act core.Action, sn core.Snapshot, bi core.BlockInfo) Win {
	r := act.BlockReason
	left := sn.PassesPerDay - sn.PassesUsed
	if left < 0 {
		left = 0
	}
	passOK := r != "focus" && r != "night" && sn.PassesPerDay > 0
	studied := Stat{Label: "Studied today", Value: fmtMin(sn.Ms[core.BStudy]), Tone: "study"}
	var stats []Stat
	switch {
	case r == "focus" && sn.FocusUntil != nil:
		stats = []Stat{{Label: "Left in this block", Value: clockDur(sn.FocusUntil.Sub(sn.Now)), Tone: "accent"}, studied}
	default:
		stats = []Stat{studied}
		if at := clockIn(bi.EndsText); at != "" {
			stats = append(stats, Stat{Label: "Back at", Value: at})
		}
	}
	state := "block"
	if r == "focus" {
		state = "focus" // a focus block is chosen and good: indigo, not red
	}
	a.backURL.Store(safeBackURL(bi.BackURL))
	back := backLabel(bi)
	return Win{Name: "block", FullScreen: true, OverHwnd: act.FgHwnd, State: state, Title: blockTitle(r), Stats: stats,
		Body: blockBody(shortLabel(labelOf(act)), r, bi.EndsText, passOK && left > 0, left), Note: backNote(bi),
		Buttons: []string{back, "Open Study Guard"}, Styles: []string{"primary", "secondary"}, Esc: back}
}

// backLabel names the primary button of a block: "Back to <site>" ("Back to claude.ai"), else "Back to
// study". The page's own title goes on the small line under the numbers (backNote), never in the button,
// so the button is never cut.
func backLabel(bi core.BlockInfo) string {
	if safeBackURL(bi.BackURL) == "" {
		return "Back to study"
	}
	if u, err := url.Parse(bi.BackURL); err == nil && u.Hostname() != "" {
		h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		if r := []rune(h); len(r) > 22 { // so "Back to ..." beside "Open Study Guard" is never cut
			h = string(r[:21]) + "…"
		}
		return "Back to " + h
	}
	return "Back to study"
}

// backNote is the page "Back to ..." opens, by its title, for the small line under the numbers ("" when
// there is no page or no title). The window cuts it with "…" to fit its one line.
func backNote(bi core.BlockInfo) string {
	if safeBackURL(bi.BackURL) == "" {
		return ""
	}
	return strings.Join(strings.Fields(bi.BackTitle), " ")
}

// shortLabel keeps a program or site name short enough for the block's two-line body.
func shortLabel(s string) string {
	if r := []rune(s); len(r) > 30 {
		return strings.TrimSpace(string(r[:29])) + "…"
	}
	return s
}

// safeBackURL: the address only when it is a web page (http or https), else "".
func safeBackURL(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return ""
	}
	return u.String()
}

// The offline timer's three windows. Each has its own name, so a button press always means what the
// window that was pressed showed, even if the timer changed state a moment before (N2).
const (
	WinOffline       = "offline"        // the timer running: Pause, Stop
	WinOfflinePaused = "offline-paused" // paused: Resume, Stop
	WinOfflineCheck  = "offline-check"  // the check: Yes, still studying / No, I stopped
)

// offlineWin is the offline study timer, its check, or the paused timer. While the check waits, the time
// so far stands still (the engine counts nothing until the answer) and the window says so.
func (a *Agent) offlineWin(sn core.Snapshot, check bool) Win {
	o := sn.Offline
	so := Stat{Label: "So far", Value: clockDur(offlineElapsed(sn)), Tone: "study"}
	switch {
	case o.Paused:
		so.Tone = "muted"
		return Win{Name: WinOfflinePaused, State: "offline", Stats: []Stat{so}, Title: "Offline study paused: " + o.Subject,
			Body:    "Resume when you're back with your books.",
			Buttons: []string{"Resume", "Stop"}, Styles: []string{"primary", "secondary"}}
	case check:
		by := o.NextCheck.Add(core.OfflineGrace)
		if sn.OfflineAnswerBy != nil {
			by = *sn.OfflineAnswerBy
		}
		so.Tone = "frozen" // the time so far stands still while the check waits: #9AA4AE, as the web shows it
		return Win{Name: WinOfflineCheck, State: "offline-check", Stats: []Stat{so}, Title: "Still studying " + o.Subject + "?",
			Body: fmt.Sprintf("The timer waits for your answer. Answer by %s, or it stops.\nIf you stopped, the %s counted so far stays.",
				a.clock(by), minWord(offlineMinutes(sn))),
			Buttons: []string{"Yes, still studying", "No, I stopped"}, Styles: []string{"primary", "secondary"}}
	}
	return Win{Name: WinOffline, State: "offline", Stats: []Stat{so}, Title: "Offline study: " + o.Subject,
		Body:    fmt.Sprintf("Next check at about %s. If you use the laptop, the timer pauses.", a.clock(o.NextCheck)),
		Buttons: []string{"Pause", "Stop"}, Styles: []string{"secondary", "secondary"}} // right-aligned [Pause] [Stop]
}

// The away question's two windows: the question, and its subject step.
const (
	WinAway        = "away"         // Yes, I was studying / No, I was on a break (/ Another subject…)
	WinAwaySubject = "away-subject" // Back, then one pill per subject
)

// awayWin asks whether time away from the laptop was study. When the subject is obvious (the one studied
// right before the time away) the window names it and "Yes" records it in one click, with "Another
// subject…" for the odd time it was something else; otherwise "Yes" opens the subject step. Either way the
// time is recorded under a subject, as on the web.
func (a *Agent) awayWin(sn core.Snapshot) Win {
	p := sn.Prompt
	w := Win{Name: WinAway, State: "away", Title: "Were you studying while away?", ExpireAt: p.Until,
		Stats: []Stat{{Label: "Away for", Value: minWord(int(p.Ms / 60000))}},
		Body: "Books and paper count as Offline study, marked as your own report. Breaks don't use your off-task time.\n" +
			fmt.Sprintf("Answer by %s.", a.clock(p.Until)),
		Buttons: []string{"Yes, I was studying", "No, I was on a break"}, Styles: []string{"primary", "secondary"}}
	if p.Subject != "" {
		w.Body = fmt.Sprintf("A yes counts it as Offline study in %s, the subject you studied last. Breaks don't use your off-task time.\nAnswer by %s.",
			p.Subject, a.clock(p.Until))
		w.Buttons = append(w.Buttons, "Another subject…")
		w.Styles = append(w.Styles, "link")
	}
	return w
}

// awaySubjectWin is the subject step: one pill per subject (today's first, then the rest, General last);
// a press records the time away under it. "Back" returns to the question.
func (a *Agent) awaySubjectWin(sn core.Snapshot) Win {
	p := sn.Prompt
	a.awaySubs = awaySubjects(sn)
	w := Win{Name: WinAwaySubject, State: "away", Title: "What did you study?", ExpireAt: p.Until,
		Stats:   []Stat{{Label: "Away for", Value: minWord(int(p.Ms / 60000))}},
		Body:    fmt.Sprintf("It counts as Offline study, marked as your own report.\nAnswer by %s.", a.clock(p.Until)),
		Buttons: []string{"Back"}, Styles: []string{"secondary"}, Esc: "Back"}
	for _, sub := range a.awaySubs {
		w.Buttons = append(w.Buttons, sub)
		w.Styles = append(w.Styles, "chip")
	}
	return w
}

// awaySubjects: the subjects to pick from: today's by time, then the keyword subjects, General last (at
// most 10, no repeats).
func awaySubjects(sn core.Snapshot) []string {
	seen := map[string]bool{core.SelfSubject: true, "": true}
	var out []string
	add := func(x string) {
		x = strings.Join(strings.Fields(x), " ")
		if !seen[x] && len([]rune(x)) <= core.MaxSubjectLen && len(out) < 10 {
			seen[x] = true
			out = append(out, x)
		}
	}
	if sn.Prompt != nil {
		add(sn.Prompt.Subject)
	}
	for _, it := range sn.Subjects {
		if it.Label != "General" {
			add(it.Label)
		}
	}
	var keys []string
	for k := range sn.Settings.Keywords {
		if k != "General" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		add(k)
	}
	if len(out) == 10 {
		out = out[:9]
	}
	seen["General"] = false
	add("General")
	return out
}

// clockDur is core.FmtCountdown: "3:01" or "37:15" (m:ss) under an hour, "1:05:12" from an hour.
func clockDur(d time.Duration) string { return core.FmtCountdown(d) }

// clockIn finds the clock time at the end of an "until ..." text ("until 4 AM" -> "4 AM").
// The time and its AM/PM are joined by core.ClockSep (a no-break space), or by a space in older texts; the
// answer always uses core.ClockSep.
func clockIn(ends string) string {
	f := strings.Fields(strings.ReplaceAll(ends, core.ClockSep, " "))
	if n := len(f); n >= 2 && (f[n-1] == "AM" || f[n-1] == "PM") && strings.Trim(f[n-2], "0123456789:") == "" && f[n-2] != "" {
		return f[n-2] + core.ClockSep + f[n-1]
	}
	return ""
}

// minWord writes whole minutes the one way every duration is written: "1 min", "45 min", "1h 13m".
func minWord(m int) string { return core.FmtMin(int64(m) * 60000) }

// offlineMinutes: minutes of offline study counted since the timer started, floored, from the same
// number the screens show (Snapshot.OfflineElapsedSec).
func offlineMinutes(sn core.Snapshot) int { return core.FloorMin(offlineElapsed(sn).Milliseconds()) }

// offlineElapsed: offline study counted since the timer started (pauses left out), as the engine reports it.
func offlineElapsed(sn core.Snapshot) time.Duration {
	if sn.Offline == nil {
		return 0
	}
	return time.Duration(sn.OfflineElapsedSec) * time.Second
}

// notice turns an engine note into a short, kind Windows notification.
func notice(n core.Note) (title, text string, warn bool) {
	title, text = n.Title, n.Text
	switch n.Key {
	case "used", "ext", "ext-first":
		warn = true
	case "offline-stop":
		text = "There was no answer to the check, so the timer stopped. Start it again from Study Guard when you're back."
	case "offline-check":
		if text == "" {
			text = "Answer in Study Guard, or the offline timer stops."
		}
	case "goal":
		if title == "" {
			title = "Study goal reached"
		}
	}
	return clip(title, 63), clip(text, 255), warn
}

// clip shortens s to at most n UTF-16 units (what a Windows notification holds), ending with "…".
func clip(s string, n int) string {
	units := 0
	for i, r := range s {
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		if units+w > n-1 && i+len(string(r)) < len(s) {
			return strings.TrimRight(s[:i], " ") + "…"
		}
		units += w
	}
	return s
}

func isOurExe(x string) bool {
	x = strings.ToLower(x)
	return x == "studyguard.exe" || x == "sgsvc.exe"
}

func labelOf(a core.Action) string {
	if a.Now.Label != "" {
		return core.DisplayLabel(a.Now.Label)
	}
	return "This program"
}

// blockTitle: the same headlines as the extension's block page.
func blockTitle(r string) string {
	switch r {
	case "focus":
		return "A focus block is on"
	case "night":
		return "Night lock is on"
	}
	return "Off-task time is used up for today"
}

// blockBody is the block's text, at most two lines: what is blocked, until when (from the engine's
// BlockInfo.EndsText: "until 4 AM", "until the focus block ends at 3:30 PM", ...), and where a pass is when
// one is left: "VLC media player is blocked until 4 AM. 2 passes left in Study Guard."
func blockBody(label, r, ends string, passLeft bool, left int) string {
	if ends == "" {
		switch r {
		case "focus":
			ends = "until the focus block ends"
		case "night":
			ends = "until the night lock ends"
		default:
			ends = "for now"
		}
	}
	head := label + " is blocked " + ends + "."
	switch {
	case r == "focus":
		return head + " Passes don't work during it."
	case r == "night":
		return head + " Study sites and programs still work."
	case passLeft:
		// "2 passes left in Study Guard." The window keeps each sentence on its own line, never an orphan.
		return head + " " + strings.ToUpper(passWord(left)[:1]) + passWord(left)[1:] + " in Study Guard."
	}
	return head + " Study sites and programs still work."
}

// Tray icon states (the names win's tray tiles use), coloured by the round-5 rule: red only when something
// is blocked; indigo for focus; amber for a pass, away, a question waiting, the last 10 minutes and the limit
// passed in remind mode (nothing is blocked); green for study. No two states share an icon.
const (
	TrayIdle      = "app"       // grey with pause bars: starting, paused (another account is using Study Guard)
	TrayEssential = "essential" // a dark dot on a light grey badge: essential or not-yet-known time (counts for nothing)
	TrayPractice  = "practice"  // a white shield on a grey badge: the practice day, nothing study or off-task in front
	TrayStudy     = "study"     // green
	TrayOffline   = "offline"   // green, offline timer running
	TrayCheck     = "check"     // amber: the offline check waits for an answer
	TrayAsk       = "ask"       // amber "?": "Were you studying?" waits for an answer
	TrayOffTask   = "offtask"   // grey with a white dot: off-task, time left
	TrayNear      = "near"      // amber "!": off-task within 10 minutes of the limit
	TrayOver      = "over"      // amber "!!": off-task past the limit in remind mode (nothing is blocked)
	TrayPass      = "pass"      // amber hourglass: a pass is running
	TrayAway      = "away"      // amber: away
	TrayFocus     = "focus"     // indigo: a focus block
	TrayBlock     = "block"     // red: blocked
)

// Corner dots on another state's icon (icon + dot, e.g. "study+near"): amber when 10 minutes or less of
// off-task time are left, a solid darker amber with a white keyline when the limit is passed in remind mode
// (nothing is blocked), whatever is in front.
const (
	DotNear = "+near"
	DotOver = "+over"
)

// TipPaused is the tray tooltip while another Windows account is using Study Guard. Its second line is
// short enough that the tooltip never wraps it to a lone word ("...using Study" / "Guard", round 5).
const TipPaused = "Study Guard\nPaused: another Windows account is using it"

// usedLine is the one way the tray (tooltip and menu) words the day's numbers: "Studied 5h 00m · Off-task
// 12 of 30 min used", the same "12 of 30 min used" as the Today screen.
func usedLine(sn core.Snapshot) string {
	studied := "Studied " + fmtMin(sn.Ms[core.BStudy])
	if sn.LimitMin <= 0 {
		return studied + " · Off-task " + minWord(sn.OffUsedMin)
	}
	return fmt.Sprintf("%s · Off-task %d of %d min used", studied, sn.OffUsedMin, sn.LimitMin)
}

// overRemind: remind mode (nothing is blocked) and the off-task limit is used up or passed.
func overRemind(sn core.Snapshot) bool {
	return !sn.WatchOnly && sn.LimitMin > 0 && sn.Mode == core.ModeRemind && sn.OffUsedMin >= sn.LimitMin
}

// trayState picks the tray icon and its tooltip, by the day's state first and then by what is in front.
// The tooltip's first line after "Study Guard" says the state; the numbers line is usedLine, as in the menu.
func trayState(act core.Action, sn core.Snapshot, bi core.BlockInfo, loc *time.Location) (string, string) {
	const head = "Study Guard\n"
	used := usedLine(sn)
	over := overRemind(sn)
	near := !sn.WatchOnly && !over && sn.LimitMin > 0 && sn.OffLeftMin <= 10
	dot := ""
	switch {
	case over:
		dot = DotOver
	case near:
		dot = DotNear
	}
	switch {
	case sn.Blocking && sn.BlockReason != "focus":
		ends := bi.EndsText
		if ends == "" {
			ends = "for now"
		}
		return TrayBlock, head + "Off-task blocked " + ends + "\n" + used
	case sn.FocusUntil != nil:
		return TrayFocus, head + fmt.Sprintf("Focus block: %s left, until %s", core.FmtCountdown(sn.FocusUntil.Sub(sn.Now)), core.FmtClock(*sn.FocusUntil, loc)) + "\n" + used
	case sn.Prompt != nil:
		return TrayAsk, head + "Were you studying? Answer by " + core.FmtClock(sn.Prompt.Until, loc) + "\n" + used
	case sn.Offline != nil && sn.OfflineAnswerBy != nil:
		return TrayCheck, head + fmt.Sprintf("Still studying %s? Answer by %s", sn.Offline.Subject, core.FmtClock(*sn.OfflineAnswerBy, loc)) + "\n" + used
	case sn.Offline != nil && !sn.Offline.Paused:
		return TrayOffline + dot, head + fmt.Sprintf("Offline study: %s · %s so far", sn.Offline.Subject, core.FmtCountdown(time.Duration(sn.OfflineElapsedSec)*time.Second)) + "\n" + used
	case sn.PassUntil != nil:
		left := max(0, sn.PassesPerDay-sn.PassesUsed)
		return TrayPass, head + fmt.Sprintf("Pass %s left · %s", core.FmtCountdown(time.Duration(sn.PassLeftSec)*time.Second), passWord(left)) + "\n" + used
	case sn.WatchOnly:
		// The practice day: nothing counts against the limit, so no near or over marks.
		tip := head + "Practice day · " + minWord(sn.OffUsedMin) + " would have counted\nStudied " + fmtMin(sn.Ms[core.BStudy])
		switch act.Bucket {
		case core.BStudy:
			return TrayStudy, tip
		case core.BOffTask:
			return TrayOffTask, tip
		case core.BAway, core.BOff:
			return TrayAway, tip
		}
		return TrayPractice, tip
	}
	tip := head + used
	if over {
		// Amber, never red: in remind mode nothing is blocked, and the tooltip says so.
		tip = head + overLine(sn) + "\n" + used
	}
	switch act.Bucket {
	case core.BStudy:
		return TrayStudy + dot, tip // green with the corner dot: the limit is close (or passed) even while studying
	case core.BAway, core.BOff:
		if over {
			return TrayAway + DotOver, tip
		}
		return TrayAway, tip // amber already: an amber dot wouldn't show
	}
	// Off-task, essential, anything else.
	switch {
	case over:
		return TrayOver, tip
	case near:
		return TrayNear, tip
	case act.Bucket == core.BOffTask:
		return TrayOffTask, tip
	}
	return TrayEssential, tip // essential or not known yet: a neutral dot, never the paused icon
}

// overLine words the limit passed in remind mode: "4 min over the off-task limit · nothing is blocked",
// "1h 13m over ...", or "Off-task limit reached · nothing is blocked" at exactly the limit.
func overLine(sn core.Snapshot) string {
	if n := sn.OffUsedMin - sn.LimitMin; n > 0 {
		return minWord(n) + " over the off-task limit · nothing is blocked"
	}
	return "Off-task limit reached · nothing is blocked"
}

// MenuItem is one line of the tray menu.
type MenuItem struct {
	ID      int // 0 for the status line and separators
	Text    string
	Default bool // drawn bold: what a click on the icon does
	Grayed  bool
	Sep     bool
}

// Menu is the tray menu as it is now: the numbers line (worded as the tooltip), then items named like the
// app's tabs ("Start a focus block…" opens a confirmation, as "Offline study…" does). While off-task
// things are blocked there is no "Start a focus block…"; there is "Use a pass
// (2 left)" instead, when the block is the used-up limit and passes remain.
func (a *Agent) Menu() []MenuItem {
	status := strings.ReplaceAll(strings.TrimPrefix(TipPaused, "Study Guard\n"), "\n", " · ")
	focusOK, passLeft := true, 0
	if e := a.Engine(); e != nil {
		sn := e.Snap(a.P.Mono())
		_, tip := trayState(sn.Current, sn, e.BlockInfo(a.P.Now()), a.Loc)
		status = strings.ReplaceAll(strings.TrimPrefix(tip, "Study Guard\n"), "\n", " · ")
		focusOK = !sn.Blocking && sn.FocusUntil == nil
		if sn.Blocking && sn.BlockReason == "limit" && sn.PassUntil == nil {
			passLeft = max(0, sn.PassesPerDay-sn.PassesUsed)
		}
	}
	items := []MenuItem{{Text: status, Grayed: true}, {Sep: true}, {ID: MenuOpen, Text: "Open Study Guard", Default: true}}
	if passLeft > 0 {
		items = append(items, MenuItem{ID: MenuPass, Text: fmt.Sprintf("Use a pass (%d left)", passLeft)})
	}
	if focusOK {
		items = append(items, MenuItem{ID: MenuFocus, Text: "Start a focus block…"})
	}
	return append(items,
		MenuItem{ID: MenuOffline, Text: "Offline study…"},
		MenuItem{Sep: true},
		MenuItem{ID: MenuToday, Text: "Today"},
		MenuItem{ID: MenuWeek, Text: "Week"},
		MenuItem{ID: MenuCheck, Text: "Record"},
		MenuItem{ID: MenuSettings, Text: "Rules"},
		MenuItem{Sep: true},
		MenuItem{ID: MenuSetup, Text: "Setup"},
		MenuItem{ID: MenuHelp, Text: "Help"},
	)
}

func passWord(n int) string {
	switch n {
	case 0:
		return "no passes left"
	case 1:
		return "1 pass left"
	}
	return fmt.Sprintf("%d passes left", n)
}

// fmtMin is core.FmtMin: one rounding rule (whole minutes, rounded down) for every number shown.
func fmtMin(ms int64) string { return core.FmtMin(ms) }

// OnMenu handles the tray menu.
func (a *Agent) OnMenu(id int) {
	switch id {
	case MenuOpen:
		a.openApp(a.url(""))
	case MenuFocus:
		a.openApp(a.url("#focus"))
	case MenuOffline:
		a.openApp(a.url("#offline"))
	case MenuPass:
		a.openApp(a.url("#pass")) // the app opens its pass flow (as #focus opens the focus dialog)
	case MenuToday:
		a.openApp(a.url("#today"))
	case MenuWeek:
		a.openApp(a.url("#week"))
	case MenuCheck:
		a.openApp(a.url("#check"))
	case MenuSettings:
		a.openApp(a.url("#rules"))
	case MenuSetup:
		a.openApp(a.url("#setup"))
	case MenuHelp:
		a.openApp(a.url("#help"))
	}
}

// openApp opens a Study Guard page in Chrome, unless a page was opened in the last 3 seconds
// (a double click on the tray or a repeated menu choice then doesn't open a second window).
func (a *Agent) openApp(url string) {
	now := a.Clock()
	a.openMu.Lock()
	recent := !a.lastOpen.IsZero() && now.Sub(a.lastOpen) < 3*time.Second && !now.Before(a.lastOpen)
	if !recent {
		a.lastOpen = now
	}
	a.openMu.Unlock()
	if recent {
		return
	}
	// The engine takes the Chrome window that now opens with our title as Study Guard's own: Essential,
	// and it never pauses offline study, even before the extension is connected. Told first: OpenApp waits
	// (a few seconds) until the page has loaded, and the window shows meanwhile.
	if e := a.Engine(); e != nil {
		e.AppOpened(a.P.Mono())
	}
	// On its own goroutine: the launcher may wait several seconds for the page, and the caller is the
	// counting loop (first run) or the tray's message loop, neither of which may stall.
	spawn(func() { a.P.OpenApp(url) })
}

// spawn runs f on its own goroutine (tests replace it to run f at once).
var spawn = func(f func()) { go f() }

// Menu item IDs (MenuOpen is also what a click on the tray icon sends).
const (
	MenuOpen = 100 + iota
	MenuFocus
	MenuOffline
	MenuCheck    // Record
	MenuSettings // Rules
	MenuHelp
	MenuToday
	MenuWeek
	MenuSetup
	MenuPass // Use a pass (shown only while blocked with passes left)
)

// OnButton handles buttons in Study Guard's own windows. -1 means the window timed out.
func (a *Agent) OnButton(name string, i int, text string) {
	e := a.Engine()
	if e == nil {
		return
	}
	defer a.Changed()
	switch name {
	case "block":
		switch i {
		case 0: // Back to <the last study page>
			if u, _ := a.backURL.Load().(string); u != "" {
				a.P.OpenURL(u)
			}
		case 1:
			a.openApp(a.url(""))
		}
		a.P.Hide("block")
	case WinAway:
		sn := e.Snap(a.P.Mono())
		a.P.Hide(WinAway)
		if sn.Prompt == nil {
			return
		}
		var err error
		switch {
		case i == 0 && sn.Prompt.Subject != "": // Yes: the subject studied last, in one click
			err = e.AnswerAwaySubject(sn.Prompt.ID, true, sn.Prompt.Subject)
		case i == 0 || i == 2: // Yes without an obvious subject, or Another subject…: the subject step
			a.awayPick = sn.Prompt.ID
		case i == 1 || i == ButtonClosed: // No; closing the window answers "No" too
			err = e.AnswerAway(sn.Prompt.ID, false)
		} // a window that timed out answers nothing
		if err != nil {
			a.P.Notify("Study Guard", err.Error(), false)
		}
	case WinAwaySubject:
		sn := e.Snap(a.P.Mono())
		a.P.Hide(WinAwaySubject)
		if sn.Prompt == nil || sn.Prompt.ID != a.awayPick {
			a.awayPick = 0
			return
		}
		switch {
		case i >= 1 && i-1 < len(a.awaySubs): // a subject: Yes, under it
			if err := e.AnswerAwaySubject(sn.Prompt.ID, true, a.awaySubs[i-1]); err != nil {
				a.P.Notify("Study Guard", err.Error(), false)
			}
			a.awayPick = 0
		case i == 0 || i == ButtonClosed: // Back (or closed): the question again
			a.awayPick = 0
		} // timed out: the question has gone too
	case WinOffline, WinOfflinePaused, WinOfflineCheck:
		sn := e.Snap(a.P.Mono())
		if sn.Offline == nil {
			a.P.Hide(name)
			return
		}
		switch name {
		case WinOffline: // closing the window pauses the timer; only Stop stops it
			switch i {
			case 0, ButtonClosed:
				e.PauseOffline(true)
			case 1:
				e.StopOffline()
			}
		case WinOfflinePaused:
			switch i {
			case 0:
				e.PauseOffline(false)
			case 1:
				e.StopOffline()
			}
		case WinOfflineCheck: // closing it answers nothing: the check keeps waiting until its time is up
			switch i {
			case 0:
				e.ConfirmOffline()
			case 1:
				e.StopOffline() // the time counted up to the check stays
			}
		}
		a.P.Hide(name)
	}
}

// ---------- study files ----------

// startScan starts a study-folder scan on its own goroutine every 5 minutes, and at once when the
// folders change. A slow network or USB folder never holds up the once-a-second loop.
func (a *Agent) startScan(folders []string) {
	if a.scanning {
		return
	}
	key := strings.Join(folders, "\x00")
	now := a.Clock()
	if a.files != nil && key == a.scanKey && now.Sub(a.scanAt) < 5*time.Minute && !now.Before(a.scanAt) {
		return
	}
	a.scanning, a.scanAt, a.scanKey = true, now, key
	dirs := append([]string(nil), folders...)
	scan := a.Scan
	out := a.scanOut
	go func() {
		var files map[string]bool
		defer func() {
			if r := recover(); r != nil {
				files = map[string]bool{}
			}
			out <- scanResult{key: key, files: files}
		}()
		files = scan(dirs)
	}()
}

// takeScan hands a finished scan to the engine (on the loop goroutine).
func (a *Agent) takeScan() {
	select {
	case r := <-a.scanOut:
		a.scanning = false
		if r.files == nil {
			r.files = map[string]bool{}
		}
		a.files = r.files
		if e := a.Engine(); e != nil {
			e.SetStudyFiles(r.files)
		}
		if r.key != a.scanKey {
			a.scanAt = time.Time{} // the folders changed while it ran: scan again
		}
	default:
	}
}

// ScanStudyFolders lists document file names (lower case) in the study folders, up to max files.
func ScanStudyFolders(folders []string, max int) map[string]bool {
	return scanStudyFolders(folders, max, 50000, 2*time.Minute)
}

// scanStudyFolders stops after maxFiles documents, maxEntries files and folders looked at, or after limit.
func scanStudyFolders(folders []string, maxFiles, maxEntries int, limit time.Duration) map[string]bool {
	out := map[string]bool{}
	deadline := time.Now().Add(limit)
	seen := 0
	exts := map[string]bool{".pdf": true, ".epub": true, ".djvu": true, ".docx": true, ".pptx": true, ".txt": true, ".md": true}
	for _, root := range folders {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		depthBase := strings.Count(filepath.Clean(root), string(filepath.Separator))
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			seen++
			if len(out) >= maxFiles || seen > maxEntries || (seen%256 == 0 && time.Now().After(deadline)) {
				return fs.SkipAll
			}
			if d.IsDir() {
				if strings.Count(filepath.Clean(p), string(filepath.Separator))-depthBase > 6 {
					return fs.SkipDir
				}
				return nil
			}
			if exts[strings.ToLower(filepath.Ext(d.Name()))] {
				out[strings.ToLower(d.Name())] = true
			}
			return nil
		})
	}
	return out
}

// ---------- problem reports ----------

// Problem is a saved report.
type Problem struct {
	Time string `json:"time"`
	Text string `json:"text"`
	Now  string `json:"now"`
}

// SaveProblem adds a report to problems.jsonl in the data folder, with what Study Guard was counting at that moment.
func (a *Agent) SaveProblem(text string) error {
	e := a.Engine()
	now := ""
	if e != nil {
		sn := e.Snap(a.P.Mono())
		now = fmt.Sprintf("%s: %s (%s)", sn.Current.Bucket, sn.Current.Now.Label, sn.Current.Now.Why)
	}
	p := Problem{Time: a.P.Now().In(a.Loc).Format("2006-01-02 15:04"), Text: text, Now: now}
	b, _ := json.Marshal(p)
	f, err := os.OpenFile(filepath.Join(a.DataDir, "problems.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("couldn't save the report: %v", err)
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

// Problems returns the last 20 reports, newest first.
func (a *Agent) Problems() ([]map[string]any, error) {
	b, err := os.ReadFile(filepath.Join(a.DataDir, "problems.jsonl"))
	if err != nil {
		return []map[string]any{}, nil
	}
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) == nil {
			out = append(out, m)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if len(out) > 20 {
		out = out[:20]
	}
	return out, nil
}
