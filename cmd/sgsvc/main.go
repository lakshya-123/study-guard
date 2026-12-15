//go:build windows

// sgsvc.exe: the Study Guard watchdog service.
// Every 10 seconds while someone is signed in and using the screen it writes a heartbeat line that says
// whether StudyGuard.exe was up, hung, down or not expected (heartbeat line v2), so the program can tell its
// own faults from time it was closed. It starts StudyGuard.exe again when it is closed, restarts it when it
// stops answering (at most 3 times an hour), and says so once a day when the program file is missing.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"

	"studyguard/core"
)

const serviceName = "StudyGuardWatch"

var (
	wtsapi                  = windows.NewLazySystemDLL("wtsapi32.dll")
	pWTSQuerySessionInfo    = wtsapi.NewProc("WTSQuerySessionInformationW")
	pWTSFreeMemory          = wtsapi.NewProc("WTSFreeMemory")
	pWTSSendMessage         = wtsapi.NewProc("WTSSendMessageW")
	kernel32                = windows.NewLazySystemDLL("kernel32.dll")
	pWTSGetActiveConsoleSID = kernel32.NewProc("WTSGetActiveConsoleSessionId")
	pGetTickCount64         = kernel32.NewProc("GetTickCount64")
	pQueryUnbiasedIntTime   = kernel32.NewProc("QueryUnbiasedInterruptTime")
)

func main() {
	dir := filepath.Join(os.Getenv("ProgramData"), "StudyGuard")
	os.MkdirAll(dir, 0o755)
	lg := openLog(filepath.Join(dir, "service.log"))
	w := &watch{log: lg, alive: filepath.Join(dir, "alive"), exe: agentPath()}
	if len(os.Args) > 1 && os.Args[1] == "--console" {
		lg.SetOutput(os.Stderr)
		w.run(make(chan struct{}))
		return
	}
	isSvc, err := svc.IsWindowsService()
	if err != nil || !isSvc {
		fmt.Println("sgsvc.exe is the Study Guard watchdog service. It is started by Windows, not by hand.")
		return
	}
	if err := svc.Run(serviceName, w); err != nil {
		lg.Printf("service stopped: %v", err)
	}
}

func openLog(name string) *log.Logger {
	if st, err := os.Stat(name); err == nil && st.Size() > 2<<20 {
		os.Rename(name, name+".old")
	}
	f, err := os.OpenFile(name, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return log.New(os.Stderr, "", log.LstdFlags)
	}
	return log.New(f, "", log.LstdFlags)
}

func agentPath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "StudyGuard.exe")
}

type watch struct {
	log    *log.Logger
	alive  string
	exe    string
	asleep atomic.Bool // set between Windows' suspend and resume notices
}

// Power broadcast event types (only the type is read; the event data is never touched).
const (
	pbtAPMSuspend         = 0x4
	pbtAPMResumeSuspend   = 0x7
	pbtAPMResumeAutomatic = 0x12
)

// Execute is called by the Windows service manager.
func (w *watch) Execute(args []string, req <-chan svc.ChangeRequest, st chan<- svc.Status) (bool, uint32) {
	st <- svc.Status{State: svc.StartPending}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { w.run(stop); close(done) }()
	st <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown | svc.AcceptPowerEvent}
	for c := range req {
		switch c.Cmd {
		case svc.Interrogate:
			st <- c.CurrentStatus
		case svc.PowerEvent:
			switch c.EventType {
			case pbtAPMSuspend:
				w.asleep.Store(true)
			case pbtAPMResumeSuspend, pbtAPMResumeAutomatic:
				w.asleep.Store(false)
			}
		case svc.Stop, svc.Shutdown:
			w.log.Printf("stopping (%v)", c.Cmd)
			st <- svc.Status{State: svc.StopPending}
			close(stop)
			<-done
			return false, 0
		}
	}
	return false, 0
}

func (w *watch) run(stop <-chan struct{}) {
	w.log.Printf("watchdog running; heartbeats in %s", w.alive)
	t := time.NewTicker(core.HeartbeatEvery)
	defer t.Stop()
	if err := core.MarkInstalled(w.alive, time.Now()); err != nil {
		w.log.Printf("install mark: %v", err)
	}
	markFile := filepath.Join(w.alive, "service")
	noticeFile := filepath.Join(w.alive, "notice-missing")
	boot := time.Now().Add(-tickCount())
	if b, err := os.ReadFile(markFile); err == nil {
		if prev, ok := parseSvcMark(b); ok {
			if gap, ok := stoppedWhileSignedIn(prev, time.Now(), boot); ok {
				w.log.Printf("the watchdog was not running for %s (since %s) while someone was signed in", gap.Round(time.Second), prev.T.Format(time.DateTime))
			}
		}
	}
	var mon monitor
	if b, err := os.ReadFile(noticeFile); err == nil {
		mon.noticeDay = strings.TrimSpace(string(b))
	}
	client := newInfoClient()
	urls := infoURLs()
	var l core.Launcher
	lastPrune := time.Time{}
	lastState := ""
	for {
		func() {
			defer func() {
				if r := recover(); r != nil {
					w.log.Printf("watch step failed: %v", r)
				}
			}()
			now := time.Now()
			sid := activeConsole()
			user, locked := userOf(sid), sessionLocked(sid)
			usable := sid != 0xFFFFFFFF && user != "" && !locked
			if state := fmt.Sprintf("screen session %d, user %q, locked %v", sid, user, locked); state != lastState {
				w.log.Printf("%s", state)
				lastState = state
			}
			running := sid != 0xFFFFFFFF && agentRunning(sid)
			_, serr := os.Stat(w.exe)
			p := probe{Session: sid, User: user, Usable: usable, Asleep: w.asleep.Load(), Running: running,
				ExeMissing: w.exe == "" || errors.Is(serr, os.ErrNotExist)}
			if usable && running {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				p.Info = probeInfo(ctx, client, urls, sid)
				cancel()
			}
			d := mon.step(now, unbiased(), p)
			for _, m := range d.Logs {
				w.log.Printf("%s", m)
			}
			if d.Beat != nil {
				// TODO(merge): core.AppendHeartbeatV2(w.alive, core.Heartbeat{T: d.Beat.T, Agent: d.Beat.Agent, OffSec: d.Beat.OffSec, Day: d.Beat.Day})
				if err := appendHeartbeatV2(w.alive, *d.Beat); err != nil {
					w.log.Printf("heartbeat: %v", err)
				}
			}
			if d.NotifyMissing {
				if err := notifyMissing(sid, w.exe); err != nil {
					w.log.Printf("couldn't show the missing-file notice: %v", err)
				}
				os.WriteFile(noticeFile, []byte(mon.noticeDay+"\n"), 0o644)
			}
			if d.Restart {
				w.restartHung(sid)
				running = agentRunning(sid)
			}
			if l.Due(now, sid, usable, running) && !p.ExeMissing {
				w.log.Printf("StudyGuard.exe is not running for %s; starting it", user)
				if err := startAsUser(sid, w.exe); err != nil {
					w.log.Printf("couldn't start it: %v", err)
				}
			}
			os.WriteFile(markFile, []byte(svcMark{T: now, Usable: usable, Boot: boot}.String()), 0o644)
			if now.Sub(lastPrune) > 6*time.Hour {
				core.PruneHeartbeats(w.alive, now, 20)
				lastPrune = now
			}
		}()
		select {
		case <-stop:
			return
		case <-t.C:
		}
	}
}

// tickCount is the time since boot, sleep included.
func tickCount() time.Duration {
	r, _, _ := pGetTickCount64.Call()
	return time.Duration(r) * time.Millisecond
}

// unbiased is the time since boot without sleep, so a sleep isn't mistaken for a watchdog stall.
func unbiased() time.Duration {
	var v uint64
	if r, _, _ := pQueryUnbiasedIntTime.Call(uintptr(unsafe.Pointer(&v))); r == 0 {
		return tickCount()
	}
	return time.Duration(v) * 100
}

// restartHung ends every StudyGuard.exe in the session and starts it again.
func (w *watch) restartHung(sid uint32) {
	n := killAgents(sid, w.log)
	for i := 0; i < 50 && agentRunning(sid); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if agentRunning(sid) {
		w.log.Printf("ended %d copies of StudyGuard.exe but its lock is still held; the normal start check will retry", n)
		return
	}
	if err := startAsUser(sid, w.exe); err != nil {
		w.log.Printf("couldn't start it again: %v", err)
		return
	}
	w.log.Printf("ended %d hung copies of StudyGuard.exe and started it again", n)
}

func killAgents(sid uint32, lg *log.Logger) int {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		lg.Printf("process list: %v", err)
		return 0
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	n := 0
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if !strings.EqualFold(windows.UTF16ToString(pe.ExeFile[:]), "StudyGuard.exe") {
			continue
		}
		var s uint32
		if windows.ProcessIdToSessionId(pe.ProcessID, &s) != nil || s != sid {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pe.ProcessID)
		if err != nil {
			lg.Printf("open StudyGuard.exe %d: %v", pe.ProcessID, err)
			continue
		}
		if err := windows.TerminateProcess(h, 1); err != nil {
			lg.Printf("end StudyGuard.exe %d: %v", pe.ProcessID, err)
		} else {
			n++
		}
		windows.CloseHandle(h)
	}
	return n
}

// notifyMissing shows a plain message box on the person's screen without waiting for it.
func notifyMissing(sid uint32, exe string) error {
	title := "Study Guard is not running"
	msg := "Study Guard's program file is missing:\r\n" + exe + "\r\n\r\n" +
		"Antivirus programs sometimes move new programs into quarantine. Until the file is back, Study Guard is not counting or blocking.\r\n\r\n" +
		"To fix it, open Windows Security > Virus & threat protection > Protection history and restore StudyGuard.exe, or install Study Guard again.\r\n\r\n" +
		"This message is shown once a day."
	t16, _ := windows.UTF16FromString(title)
	m16, _ := windows.UTF16FromString(msg)
	const mbOK, mbIconWarning = 0x0, 0x30
	var resp uint32
	r, _, err := pWTSSendMessage.Call(0, uintptr(sid),
		uintptr(unsafe.Pointer(&t16[0])), uintptr((len(t16)-1)*2),
		uintptr(unsafe.Pointer(&m16[0])), uintptr((len(m16)-1)*2),
		mbOK|mbIconWarning, 0, uintptr(unsafe.Pointer(&resp)), 0)
	if r == 0 {
		return err
	}
	return nil
}

func activeConsole() uint32 {
	r, _, _ := pWTSGetActiveConsoleSID.Call()
	return uint32(r)
}

func agentRunning(sid uint32) bool {
	name := fmt.Sprintf(`Global\StudyGuardAgent-%d`, sid)
	const synchronize = 0x00100000
	h, err := windows.OpenMutex(synchronize, false, windows.StringToUTF16Ptr(name))
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	return true
}

const (
	wtsUserName      = 5
	wtsSessionInfoEx = 25
	currentServer    = 0
)

func querySession(sid uint32, class uintptr) ([]byte, bool) {
	var buf *byte
	var n uint32
	r, _, _ := pWTSQuerySessionInfo.Call(currentServer, uintptr(sid), class, uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&n)))
	if r == 0 || buf == nil {
		return nil, false
	}
	defer pWTSFreeMemory.Call(uintptr(unsafe.Pointer(buf)))
	out := make([]byte, n)
	copy(out, unsafe.Slice(buf, n))
	return out, true
}

func userOf(sid uint32) string {
	b, ok := querySession(sid, wtsUserName)
	if !ok || len(b) < 2 {
		return ""
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return strings.TrimSpace(windows.UTF16ToString(u))
}

// sessionLocked reads WTSINFOEXW level 1. The union after Level is 8-byte
// aligned (it holds LARGE_INTEGER fields), so the level-1 data starts at
// offset 8: SessionId (8), SessionState (12), SessionFlags (16).
// SessionFlags is WTS_SESSIONSTATE_LOCK (0), WTS_SESSIONSTATE_UNLOCK (1)
// or WTS_SESSIONSTATE_UNKNOWN (-1). Anything we can't read counts as unlocked,
// because the agent itself also counts the lock screen as Off.
func sessionLocked(sid uint32) bool {
	b, ok := querySession(sid, wtsSessionInfoEx)
	if !ok {
		return false
	}
	return lockedFromInfoEx(b, sid)
}

// startAsUser starts StudyGuard.exe on the signed-in person's desktop.
func startAsUser(sid uint32, exe string) error {
	if exe == "" {
		return fmt.Errorf("StudyGuard.exe not found")
	}
	if _, err := os.Stat(exe); err != nil {
		return err
	}
	var tok windows.Token
	if err := windows.WTSQueryUserToken(sid, &tok); err != nil {
		return fmt.Errorf("user token: %w", err)
	}
	defer tok.Close()
	var env *uint16
	if err := windows.CreateEnvironmentBlock(&env, tok, false); err != nil {
		return fmt.Errorf("environment: %w", err)
	}
	defer windows.DestroyEnvironmentBlock(env)
	si := &windows.StartupInfo{Desktop: windows.StringToUTF16Ptr(`winsta0\default`)}
	si.Cb = uint32(unsafe.Sizeof(*si))
	var pi windows.ProcessInformation
	cmd := windows.StringToUTF16Ptr(`"` + exe + `"`)
	const createUnicodeEnvironment, createNoWindow = 0x00000400, 0x08000000
	err := windows.CreateProcessAsUser(tok, nil, cmd, nil, nil, false, createUnicodeEnvironment|createNoWindow, env, windows.StringToUTF16Ptr(filepath.Dir(exe)), si, &pi)
	if err != nil {
		return fmt.Errorf("start: %w", err)
	}
	windows.CloseHandle(pi.Thread)
	windows.CloseHandle(pi.Process)
	return nil
}
