//go:build windows

package win

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// OpenApp opens a page of Study Guard in its own Chrome window, or the default browser when Chrome isn't found.
//
// Blank window (#9): when chrome.exe starts with the page as the very first navigation of a new browser
// process, Chrome can show the app window before its first tab is ready and never commit that navigation:
// the window stays white and keeps the made-up app name ("127.0.0.1_/") as its title. A URL handed to a
// Chrome that is already running always loads. So when no Chrome is running yet, start the browser first
// with no window, wait (at most a few seconds) until it is up, and then hand it the app window.
func OpenApp(url string) {
	c := ChromePath()
	if c == "" {
		Open(url)
		return
	}
	if !chromeUp(c) {
		pre := exec.Command(c, "--no-startup-window")
		if pre.Start() == nil {
			go pre.Wait()
			for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline) && !chromeUp(c); {
				time.Sleep(100 * time.Millisecond)
			}
			time.Sleep(300 * time.Millisecond) // let it finish starting before it takes the hand-off
		}
	}
	cmd := exec.Command(c, "--app="+url, "--window-size=1180,760")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: false}
	if cmd.Start() == nil {
		go cmd.Wait()
		return
	}
	Open(url)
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
