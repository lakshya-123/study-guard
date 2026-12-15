// Package agent runs Study Guard: the once-a-second loop, saving, and what the screens and buttons do.
// Windows specifics come in through Platform, so the loop can be tested anywhere.
package agent

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"studyguard/core"
	"studyguard/server"
)

// Version of Study Guard.
const Version = "1.0.0"

// Win is a window Study Guard shows itself.
type Win struct {
	Name       string
	Title      string
	Body       string
	Buttons    []string
	Edit       bool
	EnableAt   time.Time
	ExpireAt   time.Time
	FullScreen bool
	OverHwnd   uint64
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
	OnScreen() bool // this account's session is the one on the screen
	TryDataLock() bool
	ReleaseDataLock()
}

// Agent ties the engine, the store, the server and the platform together.
type Agent struct {
	P       Platform
	Store   *core.FileStore
	Loc     *time.Location
	Srv     *server.Server
	Log     *log.Logger
	DataDir string
	ExtDir  string

	mu          sync.Mutex
	E           *core.Engine
	holding     bool
	offScreen   bool
	offScreenAt time.Duration
	lastSave    time.Time
	dirty       atomic.Bool
	blockHideAt time.Duration
	lastWins    map[string]bool
	lastFiles   time.Time
	files       map[string]bool
	lastBucket  core.Bucket
	lastPrompt  int64
	stop        chan struct{}
	openedSetup bool
}

// New makes an agent. Call Start, then Loop.
func New(p Platform, store *core.FileStore, loc *time.Location, lg *log.Logger, dataDir, extDir string) *Agent {
	if loc == nil {
		loc = time.Local
	}
	if lg == nil {
		lg = log.New(os.Stderr, "", log.LstdFlags)
	}
	return &Agent{P: p, Store: store, Loc: loc, Log: lg, DataDir: dataDir, ExtDir: extDir, lastWins: map[string]bool{}, stop: make(chan struct{})}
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
		a.P.OpenApp(a.url("#help"))
	}
}

// release saves and stops counting, so another account's Study Guard can take over.
func (a *Agent) release() {
	a.save(true)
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
	onScreen := a.P.OnScreen()
	if !a.holding {
		if !onScreen {
			a.P.SetTray("away", "Study Guard: another account is using the laptop")
			return
		}
		if !a.P.TryDataLock() {
			a.P.SetTray("away", "Study Guard: waiting for the other account to hand over")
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
	a.scanFiles(false)
	locked, idle, fg, audio := a.P.Observe()
	if !onScreen {
		locked = true
	}
	obs := core.Obs{Mono: a.P.Mono(), Wall: a.P.Now(), Resumed: a.P.TakeResumed(), Locked: locked, IdleFor: idle, Fg: fg, Audio: audio}
	e := a.Engine()
	act := e.Tick(obs)
	a.apply(e, act, fg)
	a.save(false)
}

func (a *Agent) url(page string) string {
	if a.Srv == nil {
		return "http://127.0.0.1:47615/" + page
	}
	return a.Srv.URL(page)
}

func (a *Agent) apply(e *core.Engine, act core.Action, fg core.Window) {
	if len(act.Notes) > 0 {
		a.Changed()
	}
	for _, n := range act.Notes {
		a.P.Notify(n.Title, n.Text, n.Key == "used" || n.Key == "ext" || n.Key == "ext-first")
	}
	for _, k := range act.Mute {
		a.P.SetMute(k, true)
	}
	for _, k := range act.Unmute {
		a.P.SetMute(k, false)
	}
	if len(act.Mute) > 0 {
		a.Log.Printf("muted %d sound session(s) from off-task programs", len(act.Mute))
	}

	// Block screen over the off-task program.
	wins := map[string]bool{}
	if act.BlockFg {
		if !isOurExe(fg.Exe) {
			a.P.Minimize(act.FgHwnd)
		}
		a.P.Show(Win{Name: "block", FullScreen: true, OverHwnd: act.FgHwnd, Title: blockTitle(act.BlockReason),
			Body:    fmt.Sprintf("%s is off-task. Study sites and programs still work.\n%s", labelOf(act), blockHint(act.BlockReason)),
			Buttons: []string{"Back to study", "Open Study Guard"}})
		wins["block"] = true
		a.blockHideAt = a.P.Mono() + 2*time.Second
	} else if a.lastWins["block"] && a.P.Mono() < a.blockHideAt {
		wins["block"] = true // keep it a moment so it doesn't flicker
	}

	// Offline timer window.
	sn := e.Snap(a.P.Mono())
	switch act.Overlay {
	case "offline", "offline-check":
		if sn.Offline != nil {
			o := sn.Offline
			title := "Offline study: " + o.Subject
			body := fmt.Sprintf("Started at %s. Next check at %s.\nUsing another program pauses the timer.", o.Started.In(a.Loc).Format("3:04 PM"), o.NextCheck.In(a.Loc).Format("3:04 PM"))
			if act.Overlay == "offline-check" {
				title = "Still studying " + o.Subject + "?"
				body = fmt.Sprintf("Answer by %s, or the timer stops.", o.NextCheck.Add(10*time.Minute).In(a.Loc).Format("3:04 PM"))
			}
			if o.Paused {
				title = "Offline study paused: " + o.Subject
				body = "Resume when you're back with your books."
			}
			btn := []string{"I'm still studying", "Pause", "Stop"}
			if o.Paused {
				btn = []string{"Resume", "Stop"}
			}
			a.P.Show(Win{Name: "offline", Title: title, Body: body, Buttons: btn})
			wins["offline"] = true
		}
	}

	// "Were you studying?" after time away.
	if sn.Prompt != nil {
		if sn.Prompt.ID != a.lastPrompt {
			a.lastPrompt = sn.Prompt.ID
			a.P.Notify("Were you studying?", "Answer in the Study Guard window within a minute.", false)
		}
		a.P.Show(Win{Name: "away", Title: "Were you studying while away?", ExpireAt: sn.Prompt.Until,
			Body:    fmt.Sprintf("You were away for %d minutes. If you were reading or solving on paper, that time can count as study, marked as your own report.", sn.Prompt.Ms/60000),
			Buttons: []string{"Yes, I was studying", "No"}})
		wins["away"] = true
	}

	for name := range a.lastWins {
		if !wins[name] {
			a.P.Hide(name)
		}
	}
	a.lastWins = wins

	// Tray icon.
	icon, tip := trayState(act, sn)
	a.P.SetTray(icon, tip)
	if act.Bucket != a.lastBucket {
		a.lastBucket = act.Bucket
		a.Changed()
	}
}

func isOurExe(x string) bool {
	x = strings.ToLower(x)
	return x == "studyguard.exe" || x == "sgsvc.exe"
}

func labelOf(a core.Action) string {
	if a.Now.Label != "" {
		return a.Now.Label
	}
	return "This program"
}

func blockTitle(r string) string {
	switch r {
	case "focus":
		return "You're in a focus block"
	case "night":
		return "Night lock is on"
	}
	return "Off-task time is used up for today"
}

func blockHint(r string) string {
	switch r {
	case "focus":
		return "It ends at the time shown in Study Guard. Passes don't work during it."
	case "night":
		return "It ends in the morning."
	}
	return "It resets at 4 AM. A pass, if you have one left, is in Study Guard."
}

func trayState(act core.Action, sn core.Snapshot) (string, string) {
	studied := fmtMin(sn.Ms[core.BStudy])
	off := fmtMin(sn.OffUsedMs)
	tip := fmt.Sprintf("Study Guard\nStudied %s · Off-task %s of %d min", studied, off, sn.LimitMin)
	switch {
	case sn.Offline != nil:
		return "offline", tip
	case sn.Blocking:
		return "block", tip
	case act.Bucket == core.BStudy:
		return "study", tip
	case act.Bucket == core.BOffTask:
		return "offtask", tip
	case act.Bucket == core.BAway || act.Bucket == core.BOff:
		return "away", tip
	}
	return "app", tip
}

func fmtMin(ms int64) string {
	m := ms / 60000
	if m < 60 {
		return fmt.Sprintf("%d min", m)
	}
	return fmt.Sprintf("%dh %02dm", m/60, m%60)
}

// OnMenu handles the tray menu.
func (a *Agent) OnMenu(id int) {
	switch id {
	case MenuOpen:
		a.P.OpenApp(a.url(""))
	case MenuFocus:
		a.P.OpenApp(a.url("#today"))
	case MenuOffline:
		a.P.OpenApp(a.url("#today"))
	case MenuCheck:
		a.P.OpenApp(a.url("#check"))
	case MenuSettings:
		a.P.OpenApp(a.url("#settings"))
	case MenuHelp:
		a.P.OpenApp(a.url("#help"))
	}
}

// Menu item IDs (the same numbers the Windows tray uses).
const (
	MenuOpen = 100 + iota
	MenuFocus
	MenuOffline
	MenuCheck
	MenuSettings
	MenuHelp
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
		if i == 1 {
			a.P.OpenApp(a.url(""))
		}
		a.P.Hide("block")
	case "away":
		sn := e.Snap(a.P.Mono())
		if sn.Prompt != nil && i >= 0 {
			if err := e.AnswerAway(sn.Prompt.ID, i == 0); err != nil {
				a.P.Notify("Study Guard", err.Error(), false)
			}
		}
		a.P.Hide("away")
	case "offline":
		sn := e.Snap(a.P.Mono())
		if sn.Offline == nil {
			a.P.Hide("offline")
			return
		}
		if sn.Offline.Paused {
			switch i {
			case 0:
				e.PauseOffline(false)
			case 1:
				e.StopOffline()
				a.P.Hide("offline")
			}
			return
		}
		switch i {
		case 0:
			e.ConfirmOffline()
		case 1:
			e.PauseOffline(true)
		case 2:
			e.StopOffline()
			a.P.Hide("offline")
		}
	}
}

// ---------- study files ----------

func (a *Agent) scanFiles(force bool) {
	e := a.Engine()
	if e == nil {
		return
	}
	if !force && time.Since(a.lastFiles) < 5*time.Minute && a.files != nil {
		return
	}
	a.lastFiles = time.Now()
	s := e.Snap(a.P.Mono()).Settings
	files := ScanStudyFolders(s.StudyFolders, 5000)
	a.files = files
	e.SetStudyFiles(files)
}

// ScanStudyFolders lists document file names (lower case) in the study folders, up to max files.
func ScanStudyFolders(folders []string, max int) map[string]bool {
	out := map[string]bool{}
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
			if len(out) >= max {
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
