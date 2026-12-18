//go:build windows

// StudyGuard.exe: the Study Guard program that runs in each Windows account.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"studyguard/agent"
	"studyguard/core"
	"studyguard/server"
	"studyguard/win"
)

// testAnySession is set only in the test build made by the Windows check run (go build -ldflags "-X main.testAnySession=1"),
// where the program runs in a session that isn't the one on the screen.
var testAnySession string

// UninstallSentence must be typed to remove Study Guard.
const UninstallSentence = "I am removing Study Guard on purpose"

func main() {
	confirm := flag.Bool("confirm-uninstall", false, "ask before removing Study Guard")
	open := flag.Bool("open", false, "open the Study Guard window")
	version := flag.Bool("version", false, "print the version")
	flag.Parse()
	if *version {
		fmt.Println(agent.Version)
		return
	}
	if *confirm {
		os.Exit(confirmUninstall())
	}

	sid := win.SessionID()
	if !win.SingleInstance(fmt.Sprintf(`Global\StudyGuardAgent-%d`, sid)) {
		// Already running in this account. At sign-in the Run key and the watchdog can both start it: exit
		// without a word. Only the Start menu shortcut (--open) asks for the running copy's window.
		if *open {
			openRunning(sid)
		}
		return
	}

	dataDir, aliveDir := paths()
	lg := openLog(dataDir)
	lg.Printf("Study Guard %s starting in session %d, data in %s", agent.Version, sid, dataDir)

	store := &core.FileStore{Dir: dataDir, AliveDir: aliveDir}
	p := &plat{start: win.TickMs()}
	a := agent.New(p, store, time.Local, lg, dataDir, "")
	a.MutedFile = filepath.Join(dataDir, "muted-"+safe(os.Getenv("USERNAME"))+".json")
	p.audio = win.StartAudio()
	p.ui = win.StartUI(win.Icons(), a.OnMenu, func(bool) { p.resumed.Store(true) }, a.OnButton)
	win.MenuStatus = func() string {
		e := a.Engine()
		if e == nil {
			return "Study Guard: another account is counting"
		}
		sn := e.Snap(p.Mono())
		return fmt.Sprintf("Studied %s · Off-task %d of %d min", hm(sn.Ms[core.BStudy]), core.FloorMin(sn.OffUsedMs), sn.LimitMin)
	}

	srv := &server.Server{Get: a.Engine, Mono: p.Mono}
	peers := &win.PeerCheck{Lookup: win.PortOwnerExe, ServerPort: func() int { return srv.Port }, Log: lg}
	srv.Hooks = server.Hooks{
		// Browser reports are taken only from chrome.exe (the program owning the other end of the
		// connection). Any error while checking allows the report and is logged once.
		CheckPeer: peers.Allow,
		OnChange:  a.Changed,
		OnProblem: a.SaveProblem,
		Problems:  a.Problems,
		Info: func() map[string]any {
			return map[string]any{
				"version": agent.Version, "dataDir": dataDir, "session": sid,
				"serviceRunning": serviceAlive(aliveDir), "chromeFound": win.ChromePath() != "",
				"incognitoOff": win.ChromePolicy("IncognitoModeAvailability") == 1,
				"guestOff":     win.ChromePolicy("BrowserGuestModeEnabled") == 0,
				"addPersonOff": win.ChromePolicy("BrowserAddPersonEnabled") == 0,
				"extensionDir": extensionDir(),
			}
		},
	}
	p.seen = &agent.PageSeen{}
	p.log = lg
	if ln, err := listenFirst(server.Ports); err != nil {
		lg.Printf("couldn't open the local page: %v", err)
		p.ui.Notify("Study Guard can't open its window", "Another program is using its ports. Counting still works. Restart the laptop to fix the window.", true)
	} else {
		srv.ListenOn(ln)
		a.Srv = srv
		// The same server as srv.Serve, with PageSeen around it so the app window's launcher can tell a page
		// that loaded from a window that stayed blank (N1).
		hs := &http.Server{Handler: p.seen.Wrap(srv.Handler()), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second}
		go func() {
			if err := hs.Serve(ln); err != nil {
				lg.Printf("local page stopped: %v", err)
			}
		}()
		lg.Printf("window at %s", srv.URL(""))
	}

	done := make(chan struct{})
	go func() {
		runtime.LockOSThread() // the data lock belongs to this thread
		defer close(done)
		m, err := win.NewMutex(`Global\StudyGuardData`)
		if err != nil {
			lg.Printf("data lock: %v", err)
		}
		p.data = m
		a.Loop()
	}()
	// stopAndWait ends the loop, which saves, gives back muted sound and releases the data lock.
	stopAndWait := func(why string, limit time.Duration) {
		lg.Printf("%s: saving and stopping", why)
		a.Stop()
		select {
		case <-done:
		case <-time.After(limit):
			lg.Printf("%s: the loop didn't stop within %s", why, limit)
		}
	}
	// The installer (or an administrator) can ask this copy to quit cleanly before replacing it.
	if err := win.WatchQuit(win.QuitEventName(sid), func() { stopAndWait("asked to quit", 5*time.Second) }); err != nil {
		lg.Printf("quit event: %v", err)
	}
	// Signing out or shutting down: save when Windows asks, stop (and unmute) when it really ends.
	p.ui.OnEndSession(a.SaveNow, func() { stopAndWait("Windows is ending the session", 4*time.Second) })
	if *open {
		time.Sleep(1500 * time.Millisecond)
		a.OnMenu(agent.MenuOpen)
	}
	<-done
	p.ui.RemoveTray()
	time.Sleep(200 * time.Millisecond) // let the window thread remove the icon
}

// listenFirst takes the first free port on 127.0.0.1 (as server.Listen does).
func listenFirst(ports []int) (net.Listener, error) {
	var last error
	for _, port := range ports {
		ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err == nil {
			return ln, nil
		}
		last = err
	}
	return nil, last
}

// hm is the one duration rule: "4h 59m", "45 min", "0 min".
func hm(ms int64) string { return core.FmtMin(ms) }

// paths picks the shared data folder, falling back to this account's own folder when it can't be written.
func paths() (string, string) {
	base := filepath.Join(os.Getenv("ProgramData"), "StudyGuard")
	data := filepath.Join(base, "data")
	alive := filepath.Join(base, "alive")
	if os.MkdirAll(data, 0o755) == nil {
		test := filepath.Join(data, fmt.Sprintf(".write-test-%d", os.Getpid()))
		if os.WriteFile(test, []byte("ok"), 0o644) == nil {
			os.Remove(test)
			return data, alive
		}
	}
	own := filepath.Join(os.Getenv("LocalAppData"), "StudyGuard")
	os.MkdirAll(filepath.Join(own, "data"), 0o755)
	return filepath.Join(own, "data"), alive
}

func openLog(dir string) *log.Logger {
	name := filepath.Join(dir, "agent-"+safe(os.Getenv("USERNAME"))+".log")
	if st, err := os.Stat(name); err == nil && st.Size() > 2<<20 {
		os.Rename(name, name+".old")
	}
	f, err := os.OpenFile(name, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return log.New(io.Discard, "", 0)
	}
	return log.New(f, "", log.LstdFlags)
}

func safe(s string) string {
	b := strings.Builder{}
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "user"
	}
	return b.String()
}

func serviceAlive(aliveDir string) bool {
	f := filepath.Join(aliveDir, time.Now().UTC().Format("20060102")+".log")
	st, err := os.Stat(f)
	return err == nil && time.Since(st.ModTime()) < 30*time.Second
}

func extensionDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "extension")
}

// openRunning finds the Study Guard already running in this session and opens its window. The running
// copy may still be starting (its page listens only after its window thread is up), so it keeps asking
// for 5 seconds.
func openRunning(sid uint32) {
	c := &http.Client{Timeout: 2 * time.Second}
	get := func(u string) (map[string]any, error) {
		r, err := c.Get(u)
		if err != nil {
			return nil, err
		}
		defer r.Body.Close()
		var info map[string]any
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&info); err != nil {
			return nil, err
		}
		return info, nil
	}
	if u := agent.FindRunning(sid, []int{47615, 47616, 47617}, get, 10, 500*time.Millisecond, time.Sleep); u != "" {
		win.OpenApp(u, nil, func(f string, a ...any) {})
		return
	}
	win.MessageBox("Study Guard", "Study Guard is running, but its window couldn't be found. Use the tray icon near the clock.", 0x40)
}

// confirmUninstall: a 60-second wait and a typed sentence. Returns 0 to go ahead, 2 to keep Study Guard.
func confirmUninstall() int {
	win.NoTray = true
	res := make(chan int, 1)
	var u *win.UI
	u = win.StartUI(win.Icons(), nil, nil, func(name string, i int, text string) {
		if i == 0 {
			if normalize(text) != normalize(UninstallSentence) {
				u.Show(uninstallWindow("That doesn't match. Type the sentence exactly, then press Remove.", time.Time{}))
				return
			}
			res <- 0
			return
		}
		res <- 2
	})
	u.Show(uninstallWindow("", time.Now().Add(60*time.Second)))
	select {
	case r := <-res:
		u.Hide("uninstall")
		return r
	case <-time.After(15 * time.Minute):
		return 2
	}
}

// uninstallWindow: the sentence to type stands on its own line in bold, just above the box; the window
// grows to fit all of it (at any text size). "Keep it" is the primary button (right, and what Esc
// presses); "Remove" is a red outline on the left that counts down ("Remove in 57 s") before it wakes.
func uninstallWindow(problem string, enableAt time.Time) win.Window {
	body := "Removing Study Guard stops all tracking and blocking. If this is a weak moment, keep it.\nTo remove it, type this sentence in the box, then press Remove:"
	if problem != "" {
		body = problem
	}
	return win.Window{Name: "uninstall", State: win.StateWarn, Title: "Remove Study Guard?", Body: body, Emph: UninstallSentence,
		Buttons: []string{"Remove", "Keep it"}, Styles: []string{win.StyleDanger, win.StylePrimary}, Esc: "Keep it", Edit: true, EnableAt: enableAt}
}

func normalize(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.Trim(strings.TrimSpace(s), ".!"))), " ")
}

// plat is the Windows side of agent.Platform.
type plat struct {
	start   uint64
	ui      *win.UI
	audio   *win.Audio
	data    *win.Mutex
	resumed atomic.Bool
	seen    *agent.PageSeen
	log     *log.Logger
}

func (p *plat) Mono() time.Duration { return time.Duration(win.TickMs()-p.start) * time.Millisecond }
func (p *plat) Now() time.Time      { return time.Now() }

func (p *plat) Observe() (bool, time.Duration, core.Window, []core.AudioProc) {
	locked := win.DesktopLocked()
	idle := time.Duration(win.IdleMs()) * time.Millisecond
	f := win.GetForeground()
	fg := core.Window{Exe: f.Exe, Path: f.Path, Title: f.Title, Hwnd: uint64(f.Hwnd), Pid: f.Pid}
	var au []core.AudioProc
	if p.audio != nil {
		for _, s := range p.audio.Sessions() {
			au = append(au, core.AudioProc{Key: s.Key, Pid: s.Pid, Exe: s.Exe, Path: s.Path})
		}
	}
	return locked, idle, fg, au
}

func (p *plat) TakeResumed() bool { return p.resumed.Swap(false) }
func (p *plat) Minimize(h uint64) {
	if h != 0 && !win.IsOurWindow(uintptr(h)) {
		win.Minimize(uintptr(h))
	}
}
func (p *plat) Show(w agent.Win) {
	var stats []win.Stat
	for _, s := range w.Stats {
		stats = append(stats, win.Stat{Label: s.Label, Value: s.Value, Tone: s.Tone})
	}
	p.ui.Show(win.Window{Name: w.Name, Title: w.Title, Stats: stats, Body: w.Body, Emph: w.Emph, Buttons: w.Buttons, Styles: w.Styles,
		State: w.State, Esc: w.Esc, Edit: w.Edit, EnableAt: w.EnableAt, ExpireAt: w.ExpireAt, FullScreen: w.FullScreen, OverHwnd: uintptr(w.OverHwnd)})
}
func (p *plat) Hide(name string)                     { p.ui.Hide(name) }
func (p *plat) Notify(title, text string, warn bool) { p.ui.Notify(title, text, warn) }
func (p *plat) SetTray(icon, tip string)             { p.ui.SetTray(icon, tip) }
func (p *plat) SetMute(key string, mute bool) {
	if p.audio != nil {
		p.audio.SetMute(key, mute)
	}
}
func (p *plat) OpenURL(url string) { win.OpenURL(url) }
func (p *plat) OpenApp(url string) {
	var seen func(time.Time) bool
	if p.seen != nil {
		seen = p.seen.Since
	}
	logf := func(string, ...any) {}
	if p.log != nil {
		logf = p.log.Printf
	}
	win.OpenApp(url, seen, logf)
}
func (p *plat) Boot() (string, time.Duration) {
	return win.BootID(), win.SinceBoot()
}
func (p *plat) UnmuteProgram(exe string) {
	if p.audio != nil {
		p.audio.UnmuteProgram(exe)
	}
}
func (p *plat) SyncSound() {
	if p.audio != nil {
		p.audio.Sync(2 * time.Second)
	}
}
func (p *plat) OnScreen() bool {
	return testAnySession == "1" || win.SessionID() == win.ActiveConsoleSession()
}
func (p *plat) TryDataLock() bool { return p.data == nil || p.data.TryLock() }
func (p *plat) ReleaseDataLock() {
	if p.data != nil {
		p.data.Unlock()
	}
}
