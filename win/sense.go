//go:build windows

package win

import (
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Foreground is the window in front: its program file name (lower case), full program path, title,
// handle and process.
type Foreground struct {
	Exe   string
	Path  string
	Title string
	Hwnd  uintptr
	Pid   uint32
}

func windowText(h uintptr) string {
	n := call(pGetWindowTextLengthW, h)
	if n == 0 {
		return ""
	}
	if n > 2048 {
		n = 2048
	}
	buf := make([]uint16, n+1)
	call(pGetWindowTextW, h, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return windows.UTF16ToString(buf)
}

func windowPid(h uintptr) uint32 {
	var pid uint32
	call(pGetWindowThreadProcessId, h, uintptr(unsafe.Pointer(&pid)))
	return pid
}

func className(h uintptr) string {
	buf := make([]uint16, 256)
	n := call(pGetClassNameW, h, uintptr(unsafe.Pointer(&buf[0])), 256)
	return windows.UTF16ToString(buf[:n])
}

// ImagePath returns the full path of a process's program file (QueryFullProcessImageNameW, Win32 form such
// as C:\Windows\System32\notepad.exe), or "" when Windows won't say.
func ImagePath(pid uint32) string {
	if pid == 0 {
		return ""
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if call(pQueryFullProcessImageNameW, uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))) == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// ExeName is the lower-case file name of a program path.
func ExeName(path string) string {
	if path == "" {
		return ""
	}
	return strings.ToLower(filepath.Base(path))
}

// ExeOf returns the program file name of a process, lower case, or "" when Windows won't say.
func ExeOf(pid uint32) string { return ExeName(ImagePath(pid)) }

var (
	enumMu sync.Mutex
	enumSt childSearch
	enumCb = syscall.NewCallback(func(h, lp uintptr) uintptr {
		if p := windowPid(h); p != 0 && p != enumSt.host {
			enumSt.pid = p
			return 0
		}
		return 1
	})
)

type childSearch struct{ host, pid uint32 }

// GetForeground reads the window in front. Store apps sit inside ApplicationFrameHost; their real program is found from the child window.
func GetForeground() Foreground {
	h := call(pGetForegroundWindow)
	if h == 0 {
		return Foreground{}
	}
	pid := windowPid(h)
	path := ImagePath(pid)
	f := Foreground{Hwnd: h, Pid: pid, Title: windowText(h), Exe: ExeName(path), Path: path}
	if f.Exe == "applicationframehost.exe" {
		enumMu.Lock()
		enumSt = childSearch{host: pid}
		call(pEnumChildWindows, h, enumCb, 0)
		child := enumSt.pid
		enumMu.Unlock()
		if child != 0 {
			if p := ImagePath(child); p != "" {
				f.Exe, f.Path, f.Pid = ExeName(p), p, child
			}
		}
	}
	return f
}

type lastInputInfo struct {
	Size uint32
	Time uint32
}

// IdleMs is the time since the last keyboard or mouse input.
func IdleMs() uint64 {
	li := lastInputInfo{Size: 8}
	if call(pGetLastInputInfo, uintptr(unsafe.Pointer(&li))) == 0 {
		return 0
	}
	now := uint32(call(pGetTickCount))
	return uint64(now - li.Time) // wraps correctly every 49 days
}

// SessionID is this process's Windows session.
func SessionID() uint32 {
	var s uint32
	call(pProcessIdToSessionId, uintptr(windows.GetCurrentProcessId()), uintptr(unsafe.Pointer(&s)))
	return s
}

// ActiveConsoleSession is the session on the screen now (0xFFFFFFFF when none).
func ActiveConsoleSession() uint32 { return uint32(call(pWTSGetActiveConsoleSessionId)) }

// DesktopLocked: the lock screen, sign-in screen, or a UAC prompt is in front, or another account is on the screen.
func DesktopLocked() bool {
	if ActiveConsoleSession() != SessionID() {
		return true
	}
	const desktopSwitch = 0x0100
	h := call(pOpenInputDesktop, 0, 0, desktopSwitch)
	if h == 0 {
		return true
	}
	defer call(pCloseDesktop, h)
	buf := make([]uint16, 128)
	var need uint32
	const uoiName = 2
	if call(pGetUserObjectInformationW, h, uoiName, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2), uintptr(unsafe.Pointer(&need))) == 0 {
		return false
	}
	return !strings.EqualFold(windows.UTF16ToString(buf), "Default")
}

// Minimize sends a window to the taskbar.
func Minimize(h uintptr) {
	if h != 0 && call(pIsWindow, h) != 0 {
		call(pShowWindow, h, swForceMin)
	}
}

// IsOurWindow tells whether a window belongs to this process.
func IsOurWindow(h uintptr) bool { return windowPid(h) == windows.GetCurrentProcessId() }
