//go:build windows

package win

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// ChromePath finds chrome.exe, or returns "".
func ChromePath() string {
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		k, err := registry.OpenKey(root, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\chrome.exe`, registry.QUERY_VALUE)
		if err == nil {
			v, _, err := k.GetStringValue("")
			k.Close()
			if err == nil && v != "" {
				if _, err := os.Stat(v); err == nil {
					return v
				}
			}
		}
	}
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
		p := filepath.Join(os.Getenv(env), "Google", "Chrome", "Application", "chrome.exe")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// OpenApp opens a page of Study Guard in its own Chrome window, checks that the page loaded and falls back to
// a normal tab, then the default browser, when it didn't (see AppLauncher). seen reports whether the page
// asked the server for its script since a time (nil: only the window title is watched); log gets each step.
//
// When no Chrome is running yet, the browser is started first with no window, because the very first
// navigation of a new Chrome process is the one seen staying blank; an address handed to a Chrome that is
// already running loads at once.
func OpenApp(url string, seen func(time.Time) bool, log func(string, ...any)) string {
	c := ChromePath()
	l := &AppLauncher{
		Chrome:  c,
		Running: func() bool { return chromeUp(c) },
		PreStart: func() bool {
			pre := exec.Command(c, "--no-startup-window")
			if pre.Start() != nil {
				return false
			}
			go pre.Wait()
			for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline) && !chromeUp(c); {
				time.Sleep(100 * time.Millisecond)
			}
			time.Sleep(300 * time.Millisecond) // let it finish starting before it takes the hand-off
			return chromeUp(c)
		},
		StartApp: func(u string) error { return startChrome(c, "--app="+u, "--window-size=1180,760") },
		StartTab: func(u string) error { return startChrome(c, u) },
		Default:  Open,
		Windows:  func() []ChromeWin { return chromeWindows(c) },
		Close:    func(h uintptr) { call(pPostMessageW, h, wmClose, 0, 0) },
		PageSeen: seen,
		Now:      time.Now,
		Sleep:    time.Sleep,
		Log:      log,
	}
	return l.Open(url)
}

func startChrome(c string, args ...string) error {
	cmd := exec.Command(c, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: false}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

var (
	pEnumWindows = user32.NewProc("EnumWindows")
	topMu        sync.Mutex
	topList      []uintptr
	// one callback for the life of the program (Windows callbacks are never freed)
	topCb = syscall.NewCallback(func(h, _ uintptr) uintptr {
		if len(topList) < 4096 {
			topList = append(topList, h)
		}
		return 1
	})
)

// chromeWindows: the visible top-level browser windows (class Chrome_WidgetWin_1, with a title) of this chrome.exe.
func chromeWindows(chromePath string) []ChromeWin {
	topMu.Lock()
	topList = topList[:0]
	call(pEnumWindows, topCb, 0)
	hs := append([]uintptr(nil), topList...)
	topMu.Unlock()
	var out []ChromeWin
	pids := map[uint32]bool{}
	for _, h := range hs {
		if call(pIsWindowVisible, h) == 0 || className(h) != "Chrome_WidgetWin_1" {
			continue
		}
		t := windowText(h)
		if t == "" {
			continue
		}
		pid := windowPid(h)
		ok, known := pids[pid]
		if !known {
			ok = strings.EqualFold(filepath.Clean(ImagePath(pid)), filepath.Clean(chromePath))
			pids[pid] = ok
		}
		if ok {
			out = append(out, ChromeWin{Hwnd: h, Title: t})
		}
	}
	return out
}

var pFindWindowExW = user32.NewProc("FindWindowExW")

// chromeUp: is a browser process of this chrome.exe running? Every Chrome browser process owns one
// message-only window of class Chrome_MessageWindow (the one a second chrome.exe hands its command line to).
func chromeUp(chromePath string) bool {
	const hwndMessage = ^uintptr(2) // HWND_MESSAGE, (HWND)-3
	cls, err := windows.UTF16PtrFromString("Chrome_MessageWindow")
	if err != nil {
		return false
	}
	var h uintptr
	for i := 0; i < 64; i++ {
		h = call(pFindWindowExW, hwndMessage, h, uintptr(unsafe.Pointer(cls)), 0)
		if h == 0 {
			return false
		}
		if strings.EqualFold(filepath.Clean(ImagePath(windowPid(h))), filepath.Clean(chromePath)) {
			return true
		}
	}
	return false
}

// ChromePolicy reads a number from Chrome's machine policies (-1 when it isn't set).
func ChromePolicy(name string) int {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Policies\Google\Chrome`, registry.QUERY_VALUE)
	if err != nil {
		return -1
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(name)
	if err != nil {
		return -1
	}
	return int(v)
}

// OpenURL opens a web page (http or https only) in Chrome, or in the default browser when Chrome isn't found.
func OpenURL(u string) {
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return
	}
	if c := ChromePath(); c != "" && startChrome(c, u) == nil {
		return
	}
	Open(u)
}
