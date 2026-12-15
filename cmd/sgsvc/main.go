//go:build windows

// sgsvc.exe: the Study Guard watchdog service.
// It writes a heartbeat every 10 seconds while someone is signed in and using the laptop,
// so time when StudyGuard.exe was closed counts as untracked, and it starts StudyGuard.exe again when it is closed.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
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
	kernel32                = windows.NewLazySystemDLL("kernel32.dll")
	pWTSGetActiveConsoleSID = kernel32.NewProc("WTSGetActiveConsoleSessionId")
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
	log   *log.Logger
	alive string
	exe   string
}

// Execute is called by the Windows service manager.
func (w *watch) Execute(args []string, req <-chan svc.ChangeRequest, st chan<- svc.Status) (bool, uint32) {
	st <- svc.Status{State: svc.StartPending}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { w.run(stop); close(done) }()
	st <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for c := range req {
		switch c.Cmd {
		case svc.Interrogate:
			st <- c.CurrentStatus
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
			if usable {
				if err := core.AppendHeartbeat(w.alive, now); err != nil {
					w.log.Printf("heartbeat: %v", err)
				}
			}
			running := agentRunning(sid)
			if l.Due(now, sid, usable, running) {
				w.log.Printf("StudyGuard.exe is not running for %s; starting it", userOf(sid))
				if err := startAsUser(sid, w.exe); err != nil {
					w.log.Printf("couldn't start it: %v", err)
				}
			}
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
